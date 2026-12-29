/**
 * The draft as one `applyTransactionBatch` request. The server applies the operations in order, in
 * one database transaction, validating each against the state the previous ones left — so the order
 * matters, and it is deterministic:
 *
 *   1. updates of transfer fees (rows linked by `relatedId`) that move no debt: a transfer's update
 *      can touch its fee (the fee follows the account), which would make the fee's own
 *      `expectedUpdatedAt` stale if the fee came after it;
 *   2. then by effect on a debt's balance — first what increases one, then what leaves debts alone,
 *      last what decreases one. Every intermediate balance then lies between the start and the end
 *      (both valid), so a batch that only reorders repayments is never refused as an overpayment
 *      half-way;
 *   3. within each group: deletes, then updates, then creates (a create that reuses a receipt or a
 *      source of a deleted row comes after the delete);
 *   4. ties by transaction id, created rows by draft order.
 *
 * Updates send only the changed fields and `expectedUpdatedAt` = the version the change was made on;
 * deletes send `expectedUpdatedAt` too. A linked row (a transfer's fee, an expense's cashback) deleted
 * together with its main row gets no operation (the server deletes it), and a fee's account is never
 * sent (it follows the transfer). Creates never carry a receipt (`receiptRef`, `receiptItems`: the
 * batch refuses them — a receipt goes through the normal form).
 *
 * Saving a part: `only` limits the batch to some rows. What belongs together comes along — the other
 * rows of the same split or merge (`bundle`) and the rows linked to those in the part — so a part is
 * never half of one user action.
 *
 * More operations than one batch takes: `splitParts` cuts them into parts, sent one after another in
 * the order of the single batch they would have been (`order` of the `too_many` answer), so what holds
 * inside a batch — a debt that grows before it is repaid — holds from part to part.
 */
import type { TransactionBatchOperation, TransactionCreate, TransactionUpdate } from '../../../api/types';
import { isConflict, type DraftState, type Entry, type NewEntry, type ServerEntry } from './draft';
import { isCrossCurrency, isFeeRow, isLinkedRow, newRowIssue, type RulesContext } from './rules';
import { NEW_FIELDS, PATCH_FIELDS, newKey, serverKey, type EditField, type RowKey } from './types';

/** The contract's limits on one batch: operations, and the request body (2 MiB). */
export const MAX_OPS = 500;
export const MAX_BODY_BYTES = 2 * 1024 * 1024;

/**
 * A save asks first (counts per kind) when the batch deletes anything or has this many operations:
 * a large or destructive save is never one stray Ctrl+S away. Smaller drafts without deletions go
 * straight through.
 */
export const CONFIRM_OPS = 20;

export interface OpCounts {
  update: number;
  delete: number;
  create: number;
}

export function opCounts(operations: readonly TransactionBatchOperation[]): OpCounts {
  const counts: OpCounts = { update: 0, delete: 0, create: 0 };
  for (const o of operations) counts[o.op]++;
  return counts;
}

export function needsConfirm(counts: OpCounts): boolean {
  return counts.delete > 0 || counts.update + counts.delete + counts.create >= CONFIRM_OPS;
}

export type CompileResult =
  /** `keys`: the row of each operation; `sent`: every draft row the batch settles (a part's closure). */
  | { ok: true; operations: TransactionBatchOperation[]; keys: RowKey[]; sent: RowKey[]; bytes: number }
  | { ok: false; reason: 'empty' }
  | { ok: false; reason: 'conflicts'; count: number }
  | { ok: false; reason: 'incomplete'; key: RowKey; field: EditField; count: number }
  /** `order`: the row of each operation, in the order they would have been sent (see `splitParts`). */
  | { ok: false; reason: 'too_many'; count: number; counts: OpCounts; order: RowKey[] }
  | { ok: false; reason: 'too_large'; count: number; bytes: number };

type Planned = { op: TransactionBatchOperation; key: RowKey; group: number; kind: number; order: number };

const KIND_ORDER = { delete: 0, update: 1, create: 2 } as const;

/** −1, 0, +1: what the operation does to the balance of the debt the row is linked to. */
function debtEffect(entry: ServerEntry): number {
  const delta = entry.base.debtDeltaMinor;
  if (delta === null || delta === 0) return 0;
  if (entry.deleted) return -Math.sign(delta);
  const amount = entry.patch.amountMinor;
  if (amount === undefined) return 0;
  return Math.sign(delta) * Math.sign(amount - entry.base.amountMinor);
}

/** Group by debt effect: increase 1, none 2, decrease 3 (0 is reserved for fee updates). */
const effectGroup = (effect: number) => (effect > 0 ? 1 : effect < 0 ? 3 : 2);

function updatePatch(entry: ServerEntry): TransactionUpdate {
  const patch: TransactionUpdate = {};
  for (const f of PATCH_FIELDS) {
    if (entry.patch[f] === undefined) continue;
    if (f === 'accountId' && isFeeRow(entry.base)) continue;
    // A saved row keeps its currencies: a same-currency transfer's received amount is its amount.
    if (f === 'toAmountMinor' && !isCrossCurrency(entry.base)) continue;
    if (f === 'statedBalanceMinor') {
      patch.statedBalanceMinor = entry.patch.statedBalanceMinor;
      if (entry.patch.statedBalanceMinor !== null) patch.statedBalanceSource = 'manual';
      continue;
    }
    (patch as Record<string, unknown>)[f] = entry.patch[f];
  }
  return patch;
}

/** The draft rows each row takes along: its bundle, and the rows linked to it. One pass over the draft. */
function companions(state: DraftState): (key: RowKey) => readonly RowKey[] {
  const bundles = new Map<string, RowKey[]>();
  const linked = new Map<RowKey, RowKey[]>();
  const add = <K>(map: Map<K, RowKey[]>, at: K, key: RowKey) => {
    const list = map.get(at);
    if (list) list.push(key);
    else map.set(at, [key]);
  };
  for (const [key, entry] of state.entries) {
    if (entry.bundle) add(bundles, entry.bundle, key);
    if (entry.kind === 'server' && isLinkedRow(entry.base)) add(linked, serverKey(entry.base.relatedId), key);
  }
  return (key) => {
    const bundle = state.entries.get(key)?.bundle;
    return [...(bundle ? bundles.get(bundle)! : []), ...(linked.get(key) ?? [])];
  };
}

/** Every row of the part, with the rows that must be saved together with them (and with those). */
export function closure(state: DraftState, only: Iterable<RowKey>, along = companions(state)): Set<RowKey> {
  const keys = new Set([...only].filter((k) => state.entries.has(k)));
  // A set grows while it is walked: what a companion takes along comes too.
  for (const key of keys) for (const other of along(key)) keys.add(other);
  return keys;
}

/**
 * The batch for the whole draft, or for a part of it (`only`). `ctx` checks that every new row is
 * complete (a category, an account…) before anything is sent.
 */
export function compileOps(state: DraftState, ctx: Pick<RulesContext, 'account' | 'category'>, only?: Iterable<RowKey>): CompileResult {
  const part = only ? closure(state, only) : null;
  const entries: [RowKey, Entry][] = [...state.entries].filter(([key]) => !part || part.has(key));
  const conflicts = entries.filter(([, e]) => isConflict(e, state.server)).length;
  if (conflicts > 0) return { ok: false, reason: 'conflicts', count: conflicts };

  const incomplete: { key: RowKey; field: EditField }[] = [];
  for (const [key, entry] of entries) {
    if (entry.kind !== 'new') continue;
    const field = newRowIssue(entry.values, ctx);
    if (field) incomplete.push({ key, field });
  }
  const firstIncomplete = incomplete[0];
  if (firstIncomplete) return { ok: false, reason: 'incomplete', ...firstIncomplete, count: incomplete.length };

  const deletedIds = new Set<number>();
  for (const [, entry] of entries) if (entry.kind === 'server' && entry.deleted) deletedIds.add(entry.id);

  const planned: Planned[] = [];
  for (const [, entry] of entries) {
    if (entry.kind === 'new') {
      planned.push(createOp(entry, ctx));
      continue;
    }
    // The server deletes a linked row with its main row.
    if (isLinkedRow(entry.base) && deletedIds.has(entry.base.relatedId)) continue;
    const key = serverKey(entry.id);
    const group = effectGroup(debtEffect(entry));
    if (entry.deleted) {
      planned.push({ op: { op: 'delete', id: entry.id, expectedUpdatedAt: entry.base.updatedAt }, key, group, kind: KIND_ORDER.delete, order: entry.id });
      continue;
    }
    const patch = updatePatch(entry);
    if (Object.keys(patch).length === 0) continue;
    const fee = isFeeRow(entry.base) && group === 2;
    planned.push({
      op: { op: 'update', id: entry.id, expectedUpdatedAt: entry.base.updatedAt, patch },
      key,
      group: fee ? 0 : group,
      kind: KIND_ORDER.update,
      order: entry.id,
    });
  }
  if (planned.length === 0) return { ok: false, reason: 'empty' };

  planned.sort((a, b) => a.group - b.group || a.kind - b.kind || a.order - b.order);
  const operations = planned.map((p) => p.op);
  if (planned.length > MAX_OPS) {
    return { ok: false, reason: 'too_many', count: planned.length, counts: opCounts(operations), order: planned.map((p) => p.key) };
  }
  const bytes = bodyBytes(operations);
  if (bytes > MAX_BODY_BYTES) return { ok: false, reason: 'too_large', count: planned.length, bytes };
  return { ok: true, operations, keys: planned.map((p) => p.key), sent: entries.map(([key]) => key), bytes };
}

/**
 * The next part that fits one batch: touched rows in `order`, each with what must come along, as
 * many as fit in `max` operations (each draft row is at most one operation).
 */
export function nextPart(state: DraftState, order: readonly RowKey[], max = MAX_OPS): RowKey[] {
  return splitParts(state, order, max, 1)[0] ?? [];
}

/**
 * The rows in `order`, each with what must come along, cut into parts of at most `max` draft rows (so
 * at most `max` operations). What belongs together is never cut: larger than `max` (a merge of
 * hundreds of rows), it is a part of its own — the save then says it does not fit. `limit`: how many
 * parts are wanted.
 */
export function splitParts(state: DraftState, order: readonly RowKey[], max = MAX_OPS, limit = Infinity): RowKey[][] {
  const along = companions(state);
  const taken = new Set<RowKey>();
  const parts: RowKey[][] = [];
  let part: RowKey[] = [];
  for (const key of order) {
    if (taken.has(key) || !state.entries.has(key)) continue;
    const added = [...closure(state, [key], along)].filter((k) => !taken.has(k));
    if (part.length > 0 && part.length + added.length > max) {
      parts.push(part);
      if (parts.length >= limit) return parts;
      part = [];
    }
    for (const k of added) {
      taken.add(k);
      part.push(k);
    }
  }
  if (part.length > 0) parts.push(part);
  return parts;
}

/** The request body's size in bytes, as it goes over the wire (UTF-8 JSON). */
export function bodyBytes(operations: readonly TransactionBatchOperation[]): number {
  return new TextEncoder().encode(JSON.stringify({ operations })).length;
}

function createOp(entry: NewEntry, ctx: Pick<RulesContext, 'account'>): Planned {
  // Only the whitelisted plain fields travel: a receipt never does (the contract refuses it).
  const transaction: TransactionCreate = { type: entry.values.type, amountMinor: entry.values.amountMinor, clientId: entry.clientId };
  for (const f of NEW_FIELDS) {
    const value = entry.values[f];
    if (value !== undefined) (transaction as Record<string, unknown>)[f] = value;
  }
  if (transaction.type !== 'transfer') {
    delete transaction.toAccountId;
    delete transaction.toAmountMinor;
    delete transaction.toStatedBalanceMinor;
  } else {
    delete transaction.categoryId;
    // Both accounts in one currency: the received amount is the amount, never a number of its own.
    if (ctx.account(transaction.accountId)?.currency === ctx.account(transaction.toAccountId)?.currency) delete transaction.toAmountMinor;
  }
  return {
    op: { op: 'create', transaction },
    key: newKey(entry.clientId),
    group: 2,
    kind: KIND_ORDER.create,
    order: entry.seq,
  };
}
