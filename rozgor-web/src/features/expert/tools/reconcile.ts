/**
 * "Qoldiqni solishtirish": one account's rows in time order with the balance after each, against the
 * bank's real balance.
 *
 * Balances  the server's account statement (`getAccountStatement` over the loaded period) is the
 *           truth for saved rows. While the draft changes this account, the column is projected in
 *           the browser — the statement's opening balance plus each row's effect as the draft has it
 *           — and a projected value that differs from the server's is marked preliminary; after a
 *           save the server's values return. The same projection covers a statement older than the
 *           rows (read just before a save, or before a row changed elsewhere): a saved row whose
 *           effect or moment the statement does not have, or a line with no loaded row.
 * Effect    the ledger's posting signs on the account (migrations 0002, 0003): expense (and a
 *           transfer's fee) −amount; income +amount; transfer −amount on the source, +received
 *           amount on the destination; opening / adjustment +amount (signed); debt_out −amount;
 *           debt_in +amount; debt_charge and debt_opening do not touch an account.
 * Order     as the statement: by `occurredAt`, then id; draft rows after saved ones at the same time.
 * Checkpoints  the bank's balance after a row ("tekshiruv nuqtasi"): the difference there; with
 *           several, the first interval where the difference changes, by how much, and rows in it
 *           whose effect equals that change (missing or entered twice) or half of it (the wrong
 *           direction). Kept in memory only.
 */
import type { AccountStatement, Transaction } from '../../../api/types';
import type { GridRow } from '../model/draft';
import type { RowKey } from '../model/types';

/** What a row does to the account's balance, in minor units. */
export function accountDelta(tx: Transaction, accountId: number): bigint {
  const amount = BigInt(tx.amountMinor);
  switch (tx.type) {
    case 'expense':
    case 'debt_out':
      return tx.accountId === accountId ? -amount : 0n;
    case 'income':
    case 'debt_in':
    case 'opening':
    case 'adjustment':
      return tx.accountId === accountId ? amount : 0n;
    case 'transfer':
      if (tx.accountId === accountId) return -amount;
      if (tx.toAccountId === accountId) return BigInt(tx.toAmountMinor ?? tx.amountMinor);
      return 0n;
    case 'debt_charge':
    case 'debt_opening':
      return 0n;
  }
}

const touches = (tx: Transaction | null, accountId: number) => !!tx && (tx.accountId === accountId || tx.toAccountId === accountId);

/** The row's effect as the draft has it (a row staged for deletion — or a fee going with it — has none). */
export function draftDelta(row: GridRow, accountId: number): bigint {
  return row.deleted || row.cascade ? 0n : accountDelta(row.tx, accountId);
}

export interface BalanceCell {
  /** The balance after this row. */
  value: bigint;
  /** Projected in the browser from the draft (differs from the server's, or the server has none yet). */
  projected: boolean;
}

export interface Reconciliation {
  accountId: number;
  /** Rows touching the account (now or as saved), in statement order. */
  order: RowKey[];
  balances: Map<RowKey, BalanceCell>;
  opening: bigint;
  /** The server's closing balance, and the projected one while the draft changes the account. */
  closing: bigint;
  projectedClosing: bigint | null;
  draftTouches: boolean;
  /** The statement and the loaded rows were read at different moments (balances projected meanwhile). */
  stale: boolean;
  /** Statement lines with no loaded row. */
  unmatched: number;
}

function sortKey(row: GridRow): [number, number, string] {
  return [Date.parse(row.tx.occurredAt), row.id ?? Number.MAX_SAFE_INTEGER, row.key];
}

/** The account's rows in statement order. */
export function accountRows(rows: readonly GridRow[], accountId: number): GridRow[] {
  return rows
    .filter((r) => touches(r.tx, accountId) || touches(r.saved, accountId))
    .sort((a, b) => {
      const [ta, ia, ka] = sortKey(a);
      const [tb, ib, kb] = sortKey(b);
      return ta - tb || ia - ib || (ka < kb ? -1 : ka > kb ? 1 : 0);
    });
}

export function reconcile(rows: readonly GridRow[], accountId: number, statement: Pick<AccountStatement, 'openingBalanceMinor' | 'closingBalanceMinor' | 'lines'>): Reconciliation {
  const ordered = accountRows(rows, accountId);
  const server = new Map(statement.lines.map((l) => [l.transactionId, BigInt(l.balanceMinor)] as const));
  const draftTouches = ordered.some((r) => {
    if (r.isNew) return draftDelta(r, accountId) !== 0n;
    if (!r.entry && !r.cascade) return false;
    const saved = r.saved ? accountDelta(r.saved, accountId) : 0n;
    return draftDelta(r, accountId) !== saved || (r.saved !== null && r.saved.occurredAt !== r.tx.occurredAt);
  });
  const lines = new Map(statement.lines.map((l) => [l.transactionId, l] as const));
  const loaded = new Set(ordered.map((r) => r.id));
  const unmatched = statement.lines.filter((l) => !loaded.has(l.transactionId)).length;
  const stale =
    unmatched > 0 ||
    ordered.some((r) => {
      if (!r.saved) return false;
      const want = accountDelta(r.saved, accountId);
      const line = lines.get(r.saved.id);
      if (!line) return want !== 0n;
      return BigInt(line.amountMinor) !== want || Date.parse(line.occurredAt) !== Date.parse(r.saved.occurredAt);
    });
  const project = draftTouches || stale;
  const balances = new Map<RowKey, BalanceCell>();
  const opening = BigInt(statement.openingBalanceMinor);
  let running = opening;
  for (const row of ordered) {
    const truth = row.id !== null ? server.get(row.id) : undefined;
    if (!project) {
      if (truth !== undefined) balances.set(row.key, { value: truth, projected: false });
      continue;
    }
    running += draftDelta(row, accountId);
    balances.set(row.key, { value: running, projected: truth === undefined || truth !== running });
  }
  const closing = BigInt(statement.closingBalanceMinor);
  return {
    accountId,
    order: ordered.map((r) => r.key),
    balances,
    opening,
    closing,
    projectedClosing: project && running !== closing ? running : null,
    draftTouches,
    stale,
    unmatched,
  };
}

// ── Checkpoints ─────────────────────────────────────────────────────────────

export interface CheckpointResult {
  key: RowKey;
  bank: bigint;
  /** The workbench's balance after the row (null: not known yet). */
  app: bigint | null;
  /** bank − app. */
  diff: bigint | null;
}

export interface Hint {
  key: RowKey;
  /** equal: the row's effect is the difference (missing or entered twice); half: it is half (the wrong direction). */
  kind: 'equal' | 'half';
}

export interface Discrepancy {
  /** The checkpoint before the interval (null: the start of the period). */
  after: RowKey | null;
  /** The checkpoint that ends it. */
  upTo: RowKey;
  /** How much the difference changed over the interval (bank − app). */
  amount: bigint;
  /** The interval's rows (after `after`, up to and with `upTo`). */
  keys: RowKey[];
  hints: Hint[];
}

const abs = (n: bigint) => (n < 0n ? -n : n);

export function checkCheckpoints(rec: Reconciliation, rows: readonly GridRow[], checkpoints: ReadonlyMap<RowKey, bigint>): { results: CheckpointResult[]; first: Discrepancy | null } {
  const position = new Map(rec.order.map((k, i) => [k, i] as const));
  const results = [...checkpoints]
    .filter(([key]) => position.has(key))
    .sort((a, b) => position.get(a[0])! - position.get(b[0])!)
    .map(([key, bank]): CheckpointResult => {
      const app = rec.balances.get(key)?.value ?? null;
      return { key, bank, app, diff: app === null ? null : bank - app };
    });
  const byKey = new Map(rows.map((r) => [r.key, r] as const));
  let previous: CheckpointResult | null = null;
  for (const cp of results) {
    if (cp.diff === null) return { results, first: null };
    const change = cp.diff - (previous?.diff ?? 0n);
    if (change !== 0n) {
      const from = previous ? position.get(previous.key)! + 1 : 0;
      const keys = rec.order.slice(from, position.get(cp.key)! + 1);
      const hints: Hint[] = [];
      for (const key of keys) {
        const row = byKey.get(key);
        if (!row) continue;
        const effect = abs(draftDelta(row, rec.accountId));
        if (effect === 0n) continue;
        if (effect === abs(change)) hints.push({ key, kind: 'equal' });
        else if (effect * 2n === abs(change)) hints.push({ key, kind: 'half' });
      }
      return { results, first: { after: previous?.key ?? null, upTo: cp.key, amount: change, keys, hints } };
    }
    previous = cp;
  }
  return { results, first: null };
}

/** The balance "Farqni toʻgʻrilash" sets: the current one moved by the latest checkpoint's difference. */
export function adjustmentTarget(currentBalance: number, results: readonly CheckpointResult[]): bigint | null {
  const last = results[results.length - 1];
  if (!last || last.diff === null || last.diff === 0n) return null;
  return BigInt(currentBalance) + last.diff;
}
