/**
 * The workbench's draft: staged changes over the saved transactions, with undo/redo. Pure and
 * framework-free; the screen keeps a DraftState in a reducer and renders `deriveRows`.
 *
 * Model
 *   server   the saved rows as last loaded (id → Transaction)
 *   entries  one per touched row (RowKey →):
 *              server entry  { base, patch, deleted } — `base` is the saved version the change was
 *                            made on (its `updatedAt` is what the save sends as `expectedUpdatedAt`)
 *              new entry     { clientId, values } — a row created in the draft (phase 2)
 *   undo/redo  commands; a command records, per row it touched, the entry before and after. A bulk
 *            action is one command, so one undo reverts it whole.
 *
 * Invariants (kept by `normalize`, applied to every entry a command, undo, redo or refetch writes):
 *   - a patch value equal to the saved value is not a change: it is dropped; a server entry that is
 *     neither deleted nor changes anything disappears. So typing the old value back clears the cell,
 *     and a refetch that brings a value the draft already had settles that change by itself.
 *   - the received amount of a same-currency transfer is never patched (it follows the amount).
 *   - an entry whose row is no longer loaded is dropped (deleted elsewhere, or moved out of the period).
 *   - rebase: when the saved row changed under a pending entry (`updatedAt` differs from the base),
 *     the entry moves onto the new version by itself if the other change touched none of the fields
 *     this entry changes (the money fields — amount, received amount, accounts — count as one); else
 *     the row is in conflict ("boshqa joyda oʻzgardi"): the user keeps theirs or re-applies theirs.
 *     A row staged for deletion is always a conflict when it changed: deleting something that just
 *     changed needs a second look.
 */
import type { Transaction } from '../../../api/types';
import { dayKey, shiftDay } from '../../../lib/dates';
import { checkValue, fieldValue, isCrossCurrency, isFeeRow, isLinkedRow, isSealed, type RulesContext, type ValueError } from './rules';
import {
  MONEY_FIELDS,
  PATCH_FIELDS,
  idOfKey,
  newKey,
  patchValue,
  serverKey,
  type EditField,
  type FieldValue,
  type NewType,
  type NewValues,
  type Patch,
  type PatchField,
  type RowKey,
} from './types';

export interface ServerEntry {
  readonly kind: 'server';
  readonly id: number;
  readonly base: Transaction;
  readonly patch: Patch;
  readonly deleted: boolean;
  /** Rows staged by one split or merge share a bundle: they are always saved together. */
  readonly bundle?: string;
}

export interface NewEntry {
  readonly kind: 'new';
  readonly clientId: string;
  readonly values: NewValues;
  /** Creation order within the draft (stable display and operation order). */
  readonly seq: number;
  readonly bundle?: string;
}

export type Entry = ServerEntry | NewEntry;

export type CommandKind = 'edit' | 'bulk' | 'fill' | 'delete' | 'restore' | 'revert' | 'discard' | 'resolve' | 'add' | 'paste' | 'split' | 'merge' | 'dedupe';

export interface Change {
  readonly key: RowKey;
  readonly before: Entry | null;
  readonly after: Entry | null;
}

export interface Command {
  readonly kind: CommandKind;
  readonly changes: readonly Change[];
  /** Given by the screen to a gesture whose toast offers Undo: that Undo takes back this command only. */
  readonly id?: number;
}

/** What a builder proposes; the entry before is recorded when the reducer applies it. */
export interface Proposal {
  readonly kind: CommandKind;
  readonly changes: readonly { readonly key: RowKey; readonly after: Entry | null }[];
  readonly id?: number;
}

/** What the last refetch did to the draft (the screen tells the user once per `seq`). */
export interface RebaseReport {
  readonly seq: number;
  /** Changed or deleted rows that are no longer loaded: their changes are gone. */
  readonly dropped: number;
  /** Rows that became conflicts with this refetch. */
  readonly conflicts: number;
}

export interface DraftState {
  readonly server: ReadonlyMap<number, Transaction>;
  readonly entries: ReadonlyMap<RowKey, Entry>;
  readonly undo: readonly Command[];
  readonly redo: readonly Command[];
  readonly nextSeq: number;
  readonly rebase: RebaseReport | null;
}

export type DraftAction =
  | { type: 'server'; rows: readonly Transaction[] }
  | { type: 'apply'; proposal: Proposal }
  /** `id`: undo only if that command is the next one to undo (a toast's Undo); otherwise nothing. */
  | { type: 'undo'; id?: number }
  | { type: 'redo' }
  /**
   * The batch was written. `written`: the rows as the batch left them; `removed`: ids the batch
   * deleted or that disappeared during it (a fee deleted with its transfer). `keys`: the draft rows
   * that were sent — the rest of the draft stays (a part was saved); without it the draft starts over.
   * Either way the undo history ends here: it described the draft before the save.
   */
  | { type: 'saved'; written: readonly Transaction[]; removed: readonly number[]; keys?: readonly RowKey[] }
  | { type: 'restore'; state: DraftState };

/** Undo depth. Older commands fall off; the draft itself is unaffected. */
export const UNDO_LIMIT = 200;

export const EMPTY_DRAFT: DraftState = {
  server: new Map(),
  entries: new Map(),
  undo: [],
  redo: [],
  nextSeq: 1,
  rebase: null,
};

// ── Equality and normalisation ──────────────────────────────────────────────

function savedStatedBalance(tx: Transaction): number | null {
  const b = tx.balances.find((x) => x.accountId === tx.accountId) ?? tx.balances[0];
  return b?.statedBalanceMinor ?? null;
}

/** Two values of a field mean the same: instants are compared as instants. */
export function sameValue(field: PatchField, a: unknown, b: unknown): boolean {
  if (field === 'occurredAt' && typeof a === 'string' && typeof b === 'string') return Date.parse(a) === Date.parse(b);
  return (a ?? null) === (b ?? null);
}

function patchKeys(patch: Patch): PatchField[] {
  return PATCH_FIELDS.filter((f) => patch[f] !== undefined);
}

function samePatch(a: Patch, b: Patch): boolean {
  const ka = patchKeys(a);
  const kb = patchKeys(b);
  return ka.length === kb.length && ka.every((f) => sameValue(f, a[f], b[f]));
}

function sameValues(a: NewValues, b: NewValues): boolean {
  const ka = Object.keys(a) as (keyof NewValues)[];
  const kb = Object.keys(b) as (keyof NewValues)[];
  return ka.length === kb.length && ka.every((k) => a[k] === b[k]);
}

export function entryEquals(a: Entry | null, b: Entry | null): boolean {
  if (a === b) return true;
  if (!a || !b || a.kind !== b.kind) return false;
  if (a.bundle !== b.bundle) return false;
  if (a.kind === 'server' && b.kind === 'server') {
    return a.id === b.id && a.deleted === b.deleted && a.base.updatedAt === b.base.updatedAt && samePatch(a.patch, b.patch);
  }
  if (a.kind === 'new' && b.kind === 'new') return a.clientId === b.clientId && a.seq === b.seq && sameValues(a.values, b.values);
  return false;
}

/** Fields whose saved value differs between two versions of a row. */
function changedBetween(a: Transaction, b: Transaction): PatchField[] {
  return PATCH_FIELDS.filter((f) =>
    f === 'statedBalanceMinor' ? savedStatedBalance(a) !== savedStatedBalance(b) : !sameValue(f, a[f], b[f]),
  );
}

/** Their change and mine touch the same field (the money fields count as one). */
function overlaps(theirs: readonly PatchField[], mine: readonly PatchField[]): boolean {
  if (theirs.some((f) => MONEY_FIELDS.has(f)) && mine.some((f) => MONEY_FIELDS.has(f))) return true;
  return theirs.some((f) => mine.includes(f));
}

/** The module header's invariants, for one entry against the saved rows. */
export function normalize(entry: Entry | null, server: ReadonlyMap<number, Transaction>): Entry | null {
  if (!entry || entry.kind === 'new') return entry;
  const saved = server.get(entry.id);
  if (!saved) return null;
  const patch: Patch = {};
  for (const f of patchKeys(entry.patch)) {
    if (f === 'toAmountMinor' && !isCrossCurrency(saved)) continue;
    const against = f === 'statedBalanceMinor' ? savedStatedBalance(saved) : saved[f];
    if (!sameValue(f, entry.patch[f], against)) (patch as Record<PatchField, unknown>)[f] = entry.patch[f];
  }
  let base = entry.base;
  if (base.updatedAt !== saved.updatedAt && !entry.deleted && !overlaps(changedBetween(base, saved), patchKeys(patch))) base = saved;
  // A row of a split or merge stays with its bundle even when it changes nothing by itself.
  if (!entry.deleted && patchKeys(patch).length === 0 && !entry.bundle) return null;
  const next: ServerEntry = { kind: 'server', id: entry.id, base, patch, deleted: entry.deleted, ...(entry.bundle ? { bundle: entry.bundle } : {}) };
  return entryEquals(entry, next) ? entry : next;
}

export function isConflict(entry: Entry | null | undefined, server: ReadonlyMap<number, Transaction>): boolean {
  if (!entry || entry.kind !== 'server') return false;
  const saved = server.get(entry.id);
  return !!saved && saved.updatedAt !== entry.base.updatedAt;
}

// ── Reducer ─────────────────────────────────────────────────────────────────

function withEntry(entries: Map<RowKey, Entry>, key: RowKey, entry: Entry | null) {
  if (entry) entries.set(key, entry);
  else entries.delete(key);
}

function countConflicts(state: Pick<DraftState, 'entries' | 'server'>): Set<RowKey> {
  const keys = new Set<RowKey>();
  for (const [key, entry] of state.entries) if (isConflict(entry, state.server)) keys.add(key);
  return keys;
}

/** Applies one side of a command's changes; returns the effective changes (no-ops left out). */
function replay(state: DraftState, changes: readonly Change[], side: 'before' | 'after') {
  const entries = new Map(state.entries);
  for (const change of changes) withEntry(entries, change.key, normalize(change[side], state.server));
  return entries;
}

export function draftReducer(state: DraftState, action: DraftAction): DraftState {
  switch (action.type) {
    case 'server': {
      const server = new Map(action.rows.map((tx) => [tx.id, tx] as const));
      const before = countConflicts(state);
      const entries = new Map<RowKey, Entry>();
      let dropped = 0;
      const broken = new Set<string>();
      for (const [key, entry] of state.entries) {
        const next = normalize(entry, server);
        if (next) entries.set(key, next);
        else if (entry.kind === 'server' && !server.has(entry.id)) {
          dropped++;
          if (entry.bundle) broken.add(entry.bundle);
        }
      }
      // A split or merge that lost a row (deleted elsewhere, moved out of the period) goes whole.
      for (const [key, entry] of entries) {
        if (entry.bundle && broken.has(entry.bundle)) {
          entries.delete(key);
          dropped++;
        }
      }
      const after = countConflicts({ entries, server });
      const conflicts = [...after].filter((k) => !before.has(k)).length;
      return { ...state, server, entries, rebase: { seq: (state.rebase?.seq ?? 0) + 1, dropped, conflicts } };
    }
    case 'apply': {
      const entries = new Map(state.entries);
      const changes: Change[] = [];
      let nextSeq = state.nextSeq;
      for (const { key, after } of action.proposal.changes) {
        const before = entries.get(key) ?? null;
        const next = normalize(after, state.server);
        if (entryEquals(before, next)) continue;
        withEntry(entries, key, next);
        if (next?.kind === 'new') nextSeq = Math.max(nextSeq, next.seq + 1);
        changes.push({ key, before, after: next });
      }
      if (changes.length === 0) return state;
      const command: Command = action.proposal.id === undefined ? { kind: action.proposal.kind, changes } : { kind: action.proposal.kind, changes, id: action.proposal.id };
      const undo = [...state.undo, command].slice(-UNDO_LIMIT);
      return { ...state, entries, undo, redo: [], nextSeq };
    }
    case 'undo':
    case 'redo': {
      // Commands a refetch has made empty (their rows settled or gone) are dropped on the way, so
      // one press always changes something — and `canUndo`/`canRedo` say whether one will.
      const from = action.type === 'undo' ? 'undo' : 'redo';
      const to = action.type === 'undo' ? 'redo' : 'undo';
      const side = action.type === 'undo' ? 'before' : 'after';
      const stack = [...state[from]];
      while (stack.length > 0) {
        const command = stack.pop()!;
        if (isNoop(state, command, side)) continue;
        if (action.type === 'undo' && action.id !== undefined && command.id !== action.id) return state;
        return { ...state, entries: replay(state, command.changes, side), [from]: stack, [to]: [...state[to], command] };
      }
      return stack.length === state[from].length ? state : { ...state, [from]: stack };
    }
    case 'saved': {
      const server = new Map(state.server);
      const removed = new Set(action.removed);
      for (const id of removed) server.delete(id);
      // The server deletes a transfer's fee, or an expense's cashback, with it.
      for (const [id, tx] of server) if (tx.relatedId !== null && removed.has(tx.relatedId)) server.delete(id);
      for (const tx of action.written) server.set(tx.id, tx);
      // The rest of the draft (a part was saved) stays, checked against the rows as they are now.
      const sent = action.keys ? new Set(action.keys) : null;
      const entries = new Map<RowKey, Entry>();
      if (sent) {
        for (const [key, entry] of state.entries) {
          if (sent.has(key)) continue;
          const next = normalize(entry, server);
          if (next) entries.set(key, next);
        }
      }
      // The last rebase report stays (already told): its seq keeps counting for the next refetch.
      return { ...EMPTY_DRAFT, server, entries, nextSeq: state.nextSeq, rebase: state.rebase };
    }
    case 'restore':
      return action.state;
  }
}

/** Applying this side of the command would change nothing now. */
function isNoop(state: DraftState, command: Command, side: 'before' | 'after'): boolean {
  return command.changes.every((c) => entryEquals(normalize(c[side], state.server), state.entries.get(c.key) ?? null));
}

// ── Reading the draft ───────────────────────────────────────────────────────

export function hasChanges(state: DraftState): boolean {
  return state.entries.size > 0;
}

/** An undo would change the draft (commands a refetch emptied do not count). */
export function canUndo(state: DraftState): boolean {
  return state.undo.some((command) => !isNoop(state, command, 'before'));
}

export function canRedo(state: DraftState): boolean {
  return state.redo.some((command) => !isNoop(state, command, 'after'));
}

/** The id of the command the next undo would take back (undefined: none, or one without an id). */
export function topUndoId(state: DraftState): number | undefined {
  for (let i = state.undo.length - 1; i >= 0; i--) {
    const command = state.undo[i]!;
    if (!isNoop(state, command, 'before')) return command.id;
  }
  return undefined;
}

/** How many rows a proposal changes, and how — for the toast of a gesture that touches several. */
export interface Summary {
  /** Saved rows whose values change. */
  edited: number;
  /** New rows that appear. */
  added: number;
  /** Saved rows marked for deletion. */
  deleted: number;
  /** Saved rows no longer marked for deletion. */
  restored: number;
  /** Unsaved new rows taken out of the draft (nothing to delete on the server). */
  removedNew: number;
  /** Saved rows back to their saved values. */
  reverted: number;
}

export function summarize(state: DraftState, proposal: Proposal | null): Summary {
  const s: Summary = { edited: 0, added: 0, deleted: 0, restored: 0, removedNew: 0, reverted: 0 };
  for (const { key, after } of proposal?.changes ?? []) {
    const before = state.entries.get(key) ?? null;
    const next = normalize(after, state.server);
    if (entryEquals(before, next)) continue;
    if (before?.kind === 'new' || next?.kind === 'new') {
      if (!before) s.added++;
      else if (!next) s.removedNew++;
      else s.edited++;
      continue;
    }
    const wasDeleted = before?.deleted ?? false;
    if (next?.deleted && !wasDeleted) s.deleted++;
    else if (wasDeleted && !next?.deleted) s.restored++;
    else if (!next) s.reverted++;
    else s.edited++;
  }
  return s;
}

/** The saved version of a row (null for a new row or a row not loaded). */
export function savedOf(state: DraftState, key: RowKey): Transaction | null {
  const id = idOfKey(key);
  return id === null ? null : (state.server.get(id) ?? null);
}

export interface NewRowContext {
  myMemberId: number;
  now: () => Date;
  account: RulesContext['account'];
}

/** A new row as the grid shows it, before the server has seen it. */
export function newRowTx(entry: NewEntry, ctx: NewRowContext): Transaction {
  const v = entry.values;
  const account = ctx.account(v.accountId);
  const to = v.type === 'transfer' ? ctx.account(v.toAccountId) : undefined;
  const at = v.occurredAt ?? ctx.now().toISOString();
  return {
    id: 0,
    type: v.type,
    occurredAt: at,
    amountMinor: v.amountMinor,
    currency: account?.currency ?? '',
    accountId: v.accountId ?? null,
    toAccountId: v.type === 'transfer' ? (v.toAccountId ?? null) : null,
    toAmountMinor: v.type === 'transfer' ? (to && account && to.currency !== account.currency ? (v.toAmountMinor ?? null) : v.amountMinor) : null,
    toCurrency: to?.currency ?? null,
    categoryId: v.type === 'transfer' ? null : (v.categoryId ?? null),
    memberId: v.memberId ?? ctx.myMemberId,
    note: v.note ?? '',
    source: 'app',
    createdBy: ctx.myMemberId,
    createdAt: at,
    updatedAt: at,
    debtId: null,
    debtDeltaMinor: null,
    relatedId: null,
    purpose: null,
    confirmStatus: 'none',
    confirmMemberId: null,
    utilityServiceId: null,
    utilityPeriod: null,
    recurringRuleId: null,
    receiptRef: null,
    receiptUrl: null,
    secret: false,
    secretUntil: null,
    reconciled: [],
    balances:
      v.accountId && v.statedBalanceMinor !== undefined
        ? [
            {
              accountId: v.accountId,
              currency: account?.currency ?? '',
              balanceAfterMinor: v.statedBalanceMinor,
              status: 'matched',
              statedBalanceMinor: v.statedBalanceMinor,
              statedSource: v.statedBalanceSource ?? 'manual',
              diffMinor: 0,
              verifiedAt: null,
              verifiedBy: null,
              verifiedBalanceMinor: null,
              verifiedVia: null,
            },
          ]
        : [],
  };
}

/** A saved row with its patch, and what follows from it (a fee follows its transfer's account). */
function patched(saved: Transaction, entry: ServerEntry | null, parent: Entry | null): Transaction {
  let tx = entry && patchKeys(entry.patch).length > 0 ? { ...saved, ...entry.patch } : saved;
  if (entry?.patch.statedBalanceMinor !== undefined) {
    const nextStated = entry.patch.statedBalanceMinor;
    tx = {
      ...tx,
      balances: saved.balances.map((b, i) => {
        if (i !== 0 && b.accountId !== tx.accountId) return b;
        if (nextStated === null) {
          return {
            ...b,
            statedBalanceMinor: null,
            statedSource: null,
            diffMinor: b.verifiedBalanceMinor !== null && b.verifiedBalanceMinor !== b.balanceAfterMinor ? b.verifiedBalanceMinor - b.balanceAfterMinor : null,
            status: b.verifiedAt ? (b.verifiedBalanceMinor === b.balanceAfterMinor ? 'verified' : 'broken') : 'auto',
          };
        }
        return {
          ...b,
          statedBalanceMinor: nextStated,
          statedSource: 'manual',
          diffMinor: nextStated - b.balanceAfterMinor,
          status: b.verifiedAt && b.verifiedBalanceMinor !== b.balanceAfterMinor ? 'broken' : nextStated !== b.balanceAfterMinor ? 'mismatch' : b.verifiedAt ? 'verified' : 'matched',
        };
      }),
    };
  }
  if (tx.type === 'transfer' && !isCrossCurrency(tx) && tx.toAmountMinor !== tx.amountMinor) tx = { ...tx, toAmountMinor: tx.amountMinor };
  if (isFeeRow(saved) && parent?.kind === 'server' && parent.patch.accountId !== undefined && tx.accountId !== parent.patch.accountId) {
    tx = { ...tx, accountId: parent.patch.accountId };
  }
  return tx;
}

/** A row's current values: saved + draft (null when the key is unknown). */
export function effectiveOf(state: DraftState, key: RowKey, ctx: NewRowContext): Transaction | null {
  const entry = state.entries.get(key) ?? null;
  if (entry?.kind === 'new') return newRowTx(entry, ctx);
  const saved = savedOf(state, key);
  if (!saved) return null;
  const parent = saved.relatedId !== null ? (state.entries.get(serverKey(saved.relatedId)) ?? null) : null;
  return patched(saved, entry, parent);
}

export interface GridRow {
  readonly key: RowKey;
  readonly id: number | null;
  /** Current values, the draft included. */
  readonly tx: Transaction;
  readonly saved: Transaction | null;
  readonly entry: Entry | null;
  /** Fields whose current value differs from the saved one (a fee's account following its transfer too). */
  readonly changed: ReadonlySet<PatchField>;
  /** Staged for deletion itself. */
  readonly deleted: boolean;
  /** A linked row (a fee, a cashback) deleted together with its main row (no operation of its own). */
  readonly cascade: boolean;
  readonly isNew: boolean;
  readonly conflict: boolean;
}

export type DeriveCache = Map<RowKey, { saved: Transaction | null; entry: Entry | null; parent: Entry | null; row: GridRow }>;

const NO_FIELDS: ReadonlySet<PatchField> = new Set();

/**
 * The rows the grid shows: every saved row in load order, then the draft's new rows. A row whose
 * inputs (saved version, entry, its transfer's entry) are the same objects as last time is the same
 * GridRow object, so memoised rows and per-row caches stay valid across edits elsewhere.
 */
export function deriveRows(state: DraftState, cache: DeriveCache, ctx: NewRowContext): GridRow[] {
  const rows: GridRow[] = [];
  const seen = new Set<RowKey>();
  for (const saved of state.server.values()) {
    const key = serverKey(saved.id);
    seen.add(key);
    const entry = (state.entries.get(key) as ServerEntry | undefined) ?? null;
    const parent = saved.relatedId !== null ? (state.entries.get(serverKey(saved.relatedId)) ?? null) : null;
    const hit = cache.get(key);
    if (hit && hit.saved === saved && hit.entry === entry && hit.parent === parent) {
      rows.push(hit.row);
      continue;
    }
    const tx = patched(saved, entry, parent);
    const changed = new Set<PatchField>(PATCH_FIELDS.filter((f) => !sameValue(f, patchValue(tx, f), patchValue(saved, f))));
    const cascade = isLinkedRow(saved) && parent?.kind === 'server' && parent.deleted;
    const row: GridRow = {
      key,
      id: saved.id,
      tx,
      saved,
      entry,
      changed: changed.size > 0 ? changed : NO_FIELDS,
      deleted: entry?.deleted ?? false,
      cascade,
      isNew: false,
      conflict: !!entry && entry.base.updatedAt !== saved.updatedAt,
    };
    cache.set(key, { saved, entry, parent, row });
    rows.push(row);
  }
  const created = [...state.entries.values()].filter((e): e is NewEntry => e.kind === 'new').sort((a, b) => a.seq - b.seq);
  for (const entry of created) {
    const key = newKey(entry.clientId);
    seen.add(key);
    const hit = cache.get(key);
    if (hit && hit.entry === entry) {
      rows.push(hit.row);
      continue;
    }
    const row: GridRow = { key, id: null, tx: newRowTx(entry, ctx), saved: null, entry, changed: NO_FIELDS, deleted: false, cascade: false, isNew: true, conflict: false };
    cache.set(key, { saved: null, entry, parent: null, row });
    rows.push(row);
  }
  for (const key of cache.keys()) if (!seen.has(key)) cache.delete(key);
  return rows;
}

// ── Commands ────────────────────────────────────────────────────────────────

/** Why a row was left out of a bulk action. */
export type SkipReason = ValueError | 'deleted' | 'bundled';

export interface Built {
  /** null when nothing would change. */
  proposal: Proposal | null;
  /** Rows the action changes. */
  applied: number;
  /** Rows left out, by reason (rows already holding the value are neither). */
  skipped: Partial<Record<SkipReason, number>>;
  /** New rows whose amount was cleared: moved to an account in another currency (see `buildEdit`). */
  cleared?: number;
  /** New transfers whose received amount was cleared and must be typed again in the new currency. */
  clearedReceived?: number;
  /** A row asked for belonged to a split or merge, which went whole: all its rows, counted. */
  together?: number;
}

/**
 * Every row tied by a split or merge (`bundle`) to one of `keys`, the rows themselves included. A
 * bundle is only ever whole or gone: one row of it alone would lose money (a split's parts without
 * the shortened original) or count it twice (a merged sum next to the rows it absorbed).
 */
export function withBundles(state: Pick<DraftState, 'entries'>, keys: readonly RowKey[]): RowKey[] {
  const bundles = new Set<string>();
  for (const key of keys) {
    const bundle = state.entries.get(key)?.bundle;
    if (bundle) bundles.add(bundle);
  }
  if (bundles.size === 0) return [...keys];
  const all = new Set(keys);
  for (const [key, entry] of state.entries) if (entry.bundle && bundles.has(entry.bundle)) all.add(key);
  return [...all];
}

function tally(skipped: Partial<Record<SkipReason, number>>, reason: SkipReason) {
  skipped[reason] = (skipped[reason] ?? 0) + 1;
}

const TO_CREATE: Record<PatchField, keyof NewValues> = {
  occurredAt: 'occurredAt',
  amountMinor: 'amountMinor',
  toAmountMinor: 'toAmountMinor',
  categoryId: 'categoryId',
  accountId: 'accountId',
  toAccountId: 'toAccountId',
  memberId: 'memberId',
  note: 'note',
  statedBalanceMinor: 'statedBalanceMinor',
};

/**
 * The entry after merging `patch` into the row's current entry (`bundle`: tie it to a split or
 * merge). Null when the row is unknown.
 */
export function withPatch(state: DraftState, key: RowKey, patch: Patch, bundle?: string): Entry | null {
  const entry = state.entries.get(key) ?? null;
  const tie = bundle ?? entry?.bundle;
  if (entry?.kind === 'new') {
    const values = { ...entry.values } as Record<string, unknown>;
    for (const f of patchKeys(patch)) {
      if (f === 'statedBalanceMinor' && patch[f] === null) {
        delete values.statedBalanceMinor;
        delete values.statedBalanceSource;
      } else {
        values[TO_CREATE[f]] = patch[f];
        if (f === 'statedBalanceMinor' && patch[f] !== undefined && values.statedBalanceSource === undefined) {
          values.statedBalanceSource = 'manual';
        }
      }
    }
    return { ...entry, values: values as unknown as NewValues, ...(tie ? { bundle: tie } : {}) };
  }
  const saved = savedOf(state, key);
  if (!saved) return null;
  return { kind: 'server', id: saved.id, base: entry?.base ?? saved, patch: { ...entry?.patch, ...patch }, deleted: entry?.deleted ?? false, ...(tie ? { bundle: tie } : {}) };
}

/** The entry that stages the row for deletion (a new row: removed from the draft). */
export function deletedEntry(state: DraftState, key: RowKey, bundle?: string): Entry | null {
  const entry = state.entries.get(key) ?? null;
  if (entry?.kind === 'new') return null;
  const saved = savedOf(state, key);
  if (!saved) return null;
  const tie = bundle ?? entry?.bundle;
  return { kind: 'server', id: saved.id, base: entry?.base ?? saved, patch: entry?.patch ?? {}, deleted: true, ...(tie ? { bundle: tie } : {}) };
}

function proposal(kind: CommandKind, changes: { key: RowKey; after: Entry | null }[]): Proposal | null {
  return changes.length > 0 ? { kind, changes } : null;
}

/**
 * A new transfer whose two accounts share a currency has no received amount of its own (it is the
 * amount): one left from when they did not is dropped, so it is never sent.
 */
export function settleTransfer(entry: NewEntry, ctx: Pick<RulesContext, 'account'>): NewEntry {
  const v = entry.values;
  if (v.toAmountMinor === undefined) return entry;
  const from = ctx.account(v.accountId);
  const to = ctx.account(v.toAccountId);
  if (v.type === 'transfer' && !(from && to && from.currency === to.currency)) return entry;
  const values = { ...v };
  delete values.toAmountMinor;
  return { ...entry, values };
}

/**
 * Sets one field on rows, each value from `valueOf` (null: leave that row out). Rows that cannot take
 * it are skipped with the reason; a row staged for deletion is not edited.
 *
 * A saved row never changes currency (`checkValue`). A new row may — but its amount was typed in the
 * old currency: a gesture on several rows (`kind` other than 'edit') skips such rows ('currency'); one
 * row edited by hand takes the account and its amount is cleared (`cleared`, the screen says so with
 * Undo), so a sum is never silently read in another currency. A received amount goes the same way;
 * it is said (`clearedReceived`) only when the transfer still needs one — a receiving account in the
 * source's own currency simply makes it follow the amount.
 */
export function buildEdit(
  state: DraftState,
  keys: readonly RowKey[],
  field: EditField,
  valueOf: (tx: Transaction) => FieldValue | null,
  ctx: RulesContext,
  kind: CommandKind = keys.length > 1 ? 'bulk' : 'edit',
): Built {
  const changes: { key: RowKey; after: Entry | null }[] = [];
  const skipped: Partial<Record<SkipReason, number>> = {};
  let applied = 0;
  let cleared = 0;
  let clearedReceived = 0;
  for (const key of keys) {
    const tx = effectiveOf(state, key, ctx);
    if (!tx) continue;
    const entry = state.entries.get(key);
    if (entry?.kind === 'server' && entry.deleted) {
      tally(skipped, 'deleted');
      continue;
    }
    const value = valueOf(tx);
    if (value === null) continue;
    const result = checkValue(tx, savedOf(state, key), field, value, ctx);
    if (!result.ok) {
      tally(skipped, result.error);
      continue;
    }
    let patch = result.patch;
    // The received amount meant the old currency: it goes. Said when it has to be typed again.
    let dropReceived = false;
    let clearsAmount = false;
    let clearsReceived = false;
    if (entry?.kind === 'new' && (field === 'account' || field === 'toAccount')) {
      const was = field === 'account' ? tx.currency : tx.toCurrency;
      const next = ctx.account(value as number)?.currency;
      if (was && next && next !== was) {
        if (kind !== 'edit') {
          tally(skipped, 'currency');
          continue;
        }
        dropReceived = true;
        const hadReceived = entry.values.toAmountMinor !== undefined;
        if (field === 'account') {
          // The source account: the amount meant the old currency.
          patch = { ...patch, amountMinor: 0 };
          clearsAmount = entry.values.amountMinor !== 0;
          clearsReceived = hadReceived && next !== tx.toCurrency;
        } else {
          // The receiving account: into the source's own currency the received amount simply
          // follows the amount (nothing to type); into a third currency it must be typed again.
          clearsReceived = hadReceived && next !== tx.currency;
        }
      }
    }
    let after = normalize(withPatch(state, key, patch), state.server);
    if (after?.kind === 'new') {
      if (dropReceived && after.values.toAmountMinor !== undefined) {
        const values = { ...after.values };
        delete values.toAmountMinor;
        after = { ...after, values };
      }
      after = settleTransfer(after, ctx);
    }
    if (entryEquals(entry ?? null, after)) continue;
    changes.push({ key, after });
    applied++;
    if (clearsAmount) cleared++;
    else if (clearsReceived) clearedReceived++;
  }
  return { proposal: proposal(kind, changes), applied, skipped, ...(cleared > 0 ? { cleared } : {}), ...(clearedReceived > 0 ? { clearedReceived } : {}) };
}

/** One value for every row. */
export function buildSet(state: DraftState, keys: readonly RowKey[], field: EditField, value: FieldValue, ctx: RulesContext): Built {
  return buildEdit(state, keys, field, () => value, ctx);
}

/** Ctrl+D: the source row's value of the field into the targets. */
export function buildFill(state: DraftState, source: RowKey, targets: readonly RowKey[], field: EditField, ctx: RulesContext): Built {
  const tx = effectiveOf(state, source, ctx);
  const value = tx ? fieldValue(tx, field, ctx.timezone) : null;
  if (value === null) return { proposal: null, applied: 0, skipped: {} };
  return buildEdit(state, targets.filter((k) => k !== source), field, () => value, ctx, 'fill');
}

/** Moves each row's date by `days`, keeping its time. */
export function buildShiftDays(state: DraftState, keys: readonly RowKey[], days: number, ctx: RulesContext): Built {
  return buildEdit(state, keys, 'date', (tx) => shiftDay(dayKey(tx.occurredAt, ctx.timezone), days), ctx, 'bulk');
}

export type NoteMode = 'replace' | 'append' | 'prepend' | 'findReplace';

const escapeRegExp = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

/** The note after a bulk note action (find-and-replace ignores case; an empty find does nothing). */
export function editNote(note: string, mode: NoteMode, text: string, find = ''): string {
  switch (mode) {
    case 'replace':
      return text;
    case 'append':
      return note ? `${note} ${text}` : text;
    case 'prepend':
      return note ? `${text} ${note}` : text;
    case 'findReplace':
      return find ? note.replace(new RegExp(escapeRegExp(find), 'gi'), text) : note;
  }
}

export function buildNote(state: DraftState, keys: readonly RowKey[], mode: NoteMode, text: string, find: string, ctx: RulesContext): Built {
  return buildEdit(state, keys, 'note', (tx) => editNote(tx.note, mode, text, find), ctx, 'bulk');
}

/**
 * Delete toggles: when every deletable row among `keys` is already staged, they are restored;
 * otherwise the rest are staged too. A row sealed for me cannot be deleted; a new row is removed.
 * A row of a split or merge is neither deleted nor restored on its own ('bundled'): the split or
 * merge is taken back whole ("Bekor qilish" on any of its rows).
 */
export function buildToggleDelete(state: DraftState, keys: readonly RowKey[], ctx: Pick<RulesContext, 'myMemberId'>): Built {
  const skipped: Partial<Record<SkipReason, number>> = {};
  const deletable: RowKey[] = [];
  for (const key of keys) {
    const entry = state.entries.get(key);
    if (entry?.bundle) {
      tally(skipped, 'bundled');
      continue;
    }
    if (entry?.kind === 'new') {
      deletable.push(key);
      continue;
    }
    const saved = savedOf(state, key);
    if (!saved) continue;
    if (isSealed(saved, ctx.myMemberId)) tally(skipped, 'sealed');
    else deletable.push(key);
  }
  const isDeleted = (key: RowKey) => {
    const e = state.entries.get(key);
    return e?.kind === 'server' && e.deleted;
  };
  const restore = deletable.length > 0 && deletable.every(isDeleted);
  const changes: { key: RowKey; after: Entry | null }[] = [];
  for (const key of deletable) {
    const entry = state.entries.get(key) ?? null;
    if (entry?.kind === 'new') {
      changes.push({ key, after: null });
      continue;
    }
    if (isDeleted(key) === !restore) continue;
    const saved = savedOf(state, key)!;
    const after: ServerEntry = {
      kind: 'server',
      id: saved.id,
      base: entry?.kind === 'server' ? entry.base : saved,
      patch: entry?.kind === 'server' ? entry.patch : {},
      deleted: !restore,
      ...(entry?.bundle ? { bundle: entry.bundle } : {}),
    };
    changes.push({ key, after: normalize(after, state.server) });
  }
  return { proposal: proposal(restore ? 'restore' : 'delete', changes), applied: changes.length, skipped };
}

/**
 * Drops the draft of these rows (a new row goes away). A row of a split or merge takes the whole
 * split or merge with it (`together`: how many rows went).
 */
export function buildRevert(state: DraftState, keys: readonly RowKey[], kind: CommandKind = 'revert'): Built {
  const asked = keys.filter((k) => state.entries.has(k));
  const all = withBundles(state, asked);
  const changes = all.map((key) => ({ key, after: null }));
  return { proposal: proposal(kind, changes), applied: changes.length, skipped: {}, ...(all.length > asked.length ? { together: all.length } : {}) };
}

/** "Bekor qilish": the whole draft, as one command (so it can be undone). */
export function buildDiscard(state: DraftState): Built {
  return buildRevert(state, [...state.entries.keys()], 'discard');
}

/** Conflict: keep the version saved elsewhere (drop mine) — for a split or merge, all of it. */
export function buildKeepTheirs(state: DraftState, keys: readonly RowKey[]): Built {
  return buildRevert(state, keys.filter((k) => isConflict(state.entries.get(k), state.server)), 'resolve');
}

/** Conflict: put my change on top of the version saved elsewhere. */
export function buildReapply(state: DraftState, keys: readonly RowKey[]): Built {
  const changes: { key: RowKey; after: Entry | null }[] = [];
  for (const key of keys) {
    const entry = state.entries.get(key);
    if (!entry || entry.kind !== 'server' || !isConflict(entry, state.server)) continue;
    changes.push({ key, after: normalize({ ...entry, base: state.server.get(entry.id)! }, state.server) });
  }
  return { proposal: proposal('resolve', changes), applied: changes.length, skipped: {} };
}

/** A row created in the draft. `clientId` makes its create idempotent (a resent batch never doubles it). */
export function buildAdd(state: DraftState, values: NewValues, clientId: string): Built {
  return buildAddRows(state, [{ values, clientId }], 'add');
}

/** Several created rows as one command (an import is undone whole). */
export function buildAddRows(state: DraftState, rows: readonly { values: NewValues; clientId: string; bundle?: string }[], kind: CommandKind): Built {
  const changes = rows.map((row, i) => {
    const entry: NewEntry = { kind: 'new', clientId: row.clientId, values: row.values, seq: state.nextSeq + i, ...(row.bundle ? { bundle: row.bundle } : {}) };
    return { key: newKey(row.clientId), after: entry };
  });
  return { proposal: proposal(kind, changes), applied: changes.length, skipped: {} };
}

/**
 * A new row's type (expense, income, transfer) — only while it is new. What no longer fits goes:
 * a category of the other kind, the second account of a transfer.
 */
export function buildSetType(state: DraftState, key: RowKey, type: NewType): Built {
  const entry = state.entries.get(key);
  if (entry?.kind !== 'new' || entry.values.type === type) return { proposal: null, applied: 0, skipped: {} };
  const values: NewValues = { ...entry.values, type };
  if (type === 'transfer') delete values.categoryId;
  else {
    delete values.toAccountId;
    delete values.toAmountMinor;
    if (entry.values.type !== 'transfer') delete values.categoryId;
  }
  return { proposal: proposal('edit', [{ key, after: { ...entry, values } }]), applied: 1, skipped: {} };
}

/**
 * Stages rows for deletion (never restores; a new row leaves the draft). Rows sealed for me are
 * skipped, so are rows already staged.
 */
export function buildStageDelete(state: DraftState, keys: readonly RowKey[], ctx: Pick<RulesContext, 'myMemberId'>, kind: CommandKind = 'delete'): Built {
  const skipped: Partial<Record<SkipReason, number>> = {};
  const changes: { key: RowKey; after: Entry | null }[] = [];
  for (const key of keys) {
    const entry = state.entries.get(key);
    if (entry?.bundle) {
      tally(skipped, 'bundled');
      continue;
    }
    if (entry?.kind === 'new') {
      changes.push({ key, after: null });
      continue;
    }
    const saved = savedOf(state, key);
    if (!saved || (entry?.kind === 'server' && entry.deleted)) continue;
    if (isSealed(saved, ctx.myMemberId)) {
      tally(skipped, 'sealed');
      continue;
    }
    changes.push({ key, after: deletedEntry(state, key) });
  }
  return { proposal: proposal(kind, changes), applied: changes.length, skipped };
}

/** Counts for the draft's summary. */
export function draftCounts(state: DraftState): { changed: number; deleted: number; created: number; conflicts: number } {
  let changed = 0;
  let deleted = 0;
  let created = 0;
  let conflicts = 0;
  for (const entry of state.entries.values()) {
    if (entry.kind === 'new') created++;
    else if (entry.deleted) deleted++;
    else changed++;
    if (isConflict(entry, state.server)) conflicts++;
  }
  return { changed, deleted, created, conflicts };
}
