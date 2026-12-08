/**
 * "Boʻlish" and "Birlashtirish": one plain expense or income into parts, several into one. Each is
 * one draft command (one undo), and its rows share a bundle: they are always saved together.
 *
 * Plain   an expense or income with nothing linked: no debt, utility, recurring rule, receipt,
 *         transfer fee (`relatedId`) or pending confirmation, not secret, not deleted or in conflict.
 *         Anything else keeps its meaning only whole (the full form handles it).
 * Split   parts of the same kind and account at the same moment; each part ≥ 1 minor unit and the
 *         parts add up to the original exactly. Equal and percent shares are integer maths (BigInt):
 *         every part but the last is rounded down, the last absorbs the rest. The original becomes
 *         part 1, the others are created. The account's balance does not change.
 * Merge   ≥ 2 plain rows of the same type and account (so the same currency). The kept row — the
 *         saved row with the smallest id, or, among draft-only rows, the one created first — takes
 *         the total, the chosen date, category, member and note; the others are deleted (a draft
 *         row simply leaves the draft).
 * Both work on rows that exist only in the draft: then they rewrite the draft's creations.
 */
import { MAX_AMOUNT, MAX_NOTE, isSealed, type RulesContext } from '../model/rules';
import { deletedEntry, effectiveOf, normalize, withPatch, type Built, type DraftState, type Entry, type GridRow, type NewEntry, type NewRowContext } from '../model/draft';
import { newKey, type NewValues, type RowKey } from '../model/types';

export type PlainBlock = 'deleted' | 'conflict' | 'type' | 'sealed' | 'secret' | 'debt' | 'utility' | 'recurring' | 'receipt' | 'related' | 'pending' | 'incomplete';

/** Why a row is not plain (null: it is). */
export function plainBlock(row: GridRow, myMemberId: number): PlainBlock | null {
  const tx = row.tx;
  if (row.deleted || row.cascade) return 'deleted';
  if (row.conflict) return 'conflict';
  if (tx.type !== 'expense' && tx.type !== 'income') return 'type';
  if (isSealed(tx, myMemberId)) return 'sealed';
  if (tx.secret) return 'secret';
  if (tx.debtId !== null) return 'debt';
  if (tx.utilityServiceId !== null) return 'utility';
  if (tx.recurringRuleId !== null) return 'recurring';
  if (tx.receiptRef !== null) return 'receipt';
  if (tx.relatedId !== null) return 'related';
  if (tx.confirmStatus === 'pending') return 'pending';
  if (tx.amountMinor < 1 || tx.accountId === null || tx.categoryId === null) return 'incomplete';
  return null;
}

export type SplitBlock = PlainBlock | 'small';

export function splitBlock(row: GridRow, myMemberId: number): SplitBlock | null {
  return plainBlock(row, myMemberId) ?? (row.tx.amountMinor < 2 ? 'small' : null);
}

// ── Shares ──────────────────────────────────────────────────────────────────

/** `total` into `n` parts: all but the last rounded down, the last takes the rest. */
export function equalParts(total: number, n: number): number[] {
  const t = BigInt(total);
  const each = t / BigInt(n);
  return Array.from({ length: n }, (_, i) => Number(i < n - 1 ? each : t - each * BigInt(n - 1)));
}

/** A typed percent ("33", "33,33", "12.5%") in basis points (hundredths of a percent); null: invalid. */
export function parsePercent(text: string): bigint | null {
  const m = /^(\d{1,3})(?:[.,](\d{1,2}))?\s*%?$/.exec(text.trim());
  if (!m) return null;
  const bp = BigInt(m[1]!) * 100n + BigInt((m[2] ?? '').padEnd(2, '0') || '0');
  return bp <= 10_000n ? bp : null;
}

/** Shares in basis points → amounts (the last part takes the rest); null when they do not make 100 %. */
export function percentParts(total: number, shares: readonly bigint[]): number[] | null {
  if (shares.length === 0 || shares.reduce((a, b) => a + b, 0n) !== 10_000n) return null;
  const t = BigInt(total);
  const parts = shares.slice(0, -1).map((bp) => (t * bp) / 10_000n);
  parts.push(t - parts.reduce((a, b) => a + b, 0n));
  return parts.map(Number);
}

/** A part's share of the total in basis points, rounded half up (what the percent view shows). */
export function shareOf(amountMinor: number, total: number): bigint {
  if (total <= 0) return 0n;
  const t = BigInt(total);
  return (BigInt(amountMinor) * 20_000n + t) / (2n * t);
}

/**
 * The amounts after part `i`'s percent is typed: that part becomes its share of the total (rounded
 * half up), and — unless it is the last — the last part takes what is left. Nothing else moves:
 * amounts are the truth, a percent is only a way to type one.
 */
export function withShare(amounts: readonly (number | null)[], i: number, bp: bigint, total: number): (number | null)[] {
  const next = [...amounts];
  next[i] = Number((BigInt(total) * bp * 2n + 10_000n) / 20_000n);
  const last = next.length - 1;
  if (i === last) return next;
  const others = next.slice(0, -1);
  if (others.some((a) => a === null)) return next;
  const rest = BigInt(total) - others.reduce<bigint>((s, a) => s + BigInt(a!), 0n);
  next[last] = rest > 0n ? Number(rest) : 0;
  return next;
}

// ── Split ───────────────────────────────────────────────────────────────────

export interface SplitPart {
  amountMinor: number;
  categoryId: number;
  memberId: number;
  note: string;
}

export type SplitError = { part: number; field: 'amount' | 'category' | 'member' | 'note' } | { part: null; field: 'total' | 'count' };

export function checkSplit(total: number, kind: 'expense' | 'income', parts: readonly SplitPart[], ctx: Pick<RulesContext, 'category' | 'member'>): SplitError | null {
  if (parts.length < 2) return { part: null, field: 'count' };
  for (let i = 0; i < parts.length; i++) {
    const p = parts[i]!;
    if (!Number.isSafeInteger(p.amountMinor) || p.amountMinor < 1) return { part: i, field: 'amount' };
    const c = ctx.category(p.categoryId);
    if (!c || c.archived || c.kind !== kind || c.systemKey === 'secret') return { part: i, field: 'category' };
    if (!ctx.member(p.memberId)) return { part: i, field: 'member' };
    if (p.note.length > MAX_NOTE) return { part: i, field: 'note' };
  }
  const sum = parts.reduce((s, p) => s + BigInt(p.amountMinor), 0n);
  return sum === BigInt(total) ? null : { part: null, field: 'total' };
}

/**
 * The split as one command: the row becomes part 1, parts 2… are created with its account and
 * moment. Null when the row cannot be split or the parts do not check out.
 */
export function buildSplit(
  state: DraftState,
  key: RowKey,
  parts: readonly SplitPart[],
  clientIds: readonly string[],
  bundle: string,
  ctx: RulesContext & NewRowContext,
): Built | null {
  const tx = effectiveOf(state, key, ctx);
  if (!tx || (tx.type !== 'expense' && tx.type !== 'income') || clientIds.length < parts.length - 1) return null;
  if (checkSplit(tx.amountMinor, tx.type, parts, ctx)) return null;
  const [first, ...rest] = parts;
  const changes: { key: RowKey; after: Entry | null }[] = [];
  // The moment too: a draft row without one would otherwise drift with "now" away from its parts.
  const patch = { occurredAt: tx.occurredAt, amountMinor: first!.amountMinor, categoryId: first!.categoryId, memberId: first!.memberId, note: first!.note };
  const updated = normalize(withPatch(state, key, patch, bundle), state.server);
  changes.push({ key, after: updated });
  rest.forEach((p, i) => {
    const values: NewValues = { type: tx.type as 'expense' | 'income', amountMinor: p.amountMinor, accountId: tx.accountId!, categoryId: p.categoryId, occurredAt: tx.occurredAt, memberId: p.memberId, note: p.note };
    const entry: NewEntry = { kind: 'new', clientId: clientIds[i]!, values, seq: state.nextSeq + i, bundle };
    changes.push({ key: newKey(clientIds[i]!), after: entry });
  });
  return { proposal: { kind: 'split', changes }, applied: changes.length, skipped: {} };
}

// ── Merge ───────────────────────────────────────────────────────────────────

export type MergeBlock = { reason: 'count' | 'type' | 'account' | 'too_large' } | { reason: PlainBlock; key: RowKey };

export function mergeBlock(rows: readonly GridRow[], myMemberId: number): MergeBlock | null {
  if (rows.length < 2) return { reason: 'count' };
  for (const row of rows) {
    const block = plainBlock(row, myMemberId);
    if (block) return { reason: block, key: row.key };
  }
  const first = rows[0]!.tx;
  if (rows.some((r) => r.tx.type !== first.type)) return { reason: 'type' };
  if (rows.some((r) => r.tx.accountId !== first.accountId || r.tx.currency !== first.currency)) return { reason: 'account' };
  if (mergeTotal(rows) > MAX_AMOUNT) return { reason: 'too_large' };
  return null;
}

/** The row a merge keeps: the saved row with the smallest id; among draft rows, the first created. */
export function mergeKeeper(rows: readonly GridRow[], state: DraftState): GridRow {
  const seq = (r: GridRow) => {
    const e = state.entries.get(r.key);
    return e?.kind === 'new' ? e.seq : Number.MAX_SAFE_INTEGER;
  };
  return [...rows].sort((a, b) => (a.id ?? Number.MAX_SAFE_INTEGER) - (b.id ?? Number.MAX_SAFE_INTEGER) || seq(a) - seq(b))[0]!;
}

export function mergeTotal(rows: readonly GridRow[]): number {
  return Number(rows.reduce((s, r) => s + BigInt(r.tx.amountMinor), 0n));
}

/**
 * The merged row's note: the kept row's note first (it is the row that stays), then the others' in
 * time order — each note once, joined with "; ".
 */
export function joinNotes(rows: readonly GridRow[], keeper: GridRow): string {
  const seen = new Set<string>();
  const notes: string[] = [];
  const others = rows.filter((r) => r.key !== keeper.key).sort((a, b) => Date.parse(a.tx.occurredAt) - Date.parse(b.tx.occurredAt));
  for (const r of [keeper, ...others]) {
    const note = r.tx.note.trim();
    if (note && !seen.has(note.toLowerCase())) {
      seen.add(note.toLowerCase());
      notes.push(note);
    }
  }
  return notes.join('; ');
}

export interface MergePlan {
  occurredAt: string;
  categoryId: number;
  memberId: number;
  note: string;
}

export type MergeError = 'category' | 'member' | 'note' | 'future';

export function checkMerge(kind: 'expense' | 'income', plan: MergePlan, ctx: Pick<RulesContext, 'category' | 'member' | 'now'>): MergeError | null {
  const c = ctx.category(plan.categoryId);
  if (!c || c.archived || c.kind !== kind || c.systemKey === 'secret') return 'category';
  if (!ctx.member(plan.memberId)) return 'member';
  if (plan.note.length > MAX_NOTE) return 'note';
  if (Date.parse(plan.occurredAt) > ctx.now().getTime() + 24 * 3600_000) return 'future';
  return null;
}

/** The merge as one command: the kept row takes the total and the plan, the others are deleted. */
export function buildMerge(state: DraftState, rows: readonly GridRow[], plan: MergePlan, bundle: string, ctx: RulesContext): Built | null {
  if (mergeBlock(rows, ctx.myMemberId)) return null;
  const kind = rows[0]!.tx.type as 'expense' | 'income';
  if (checkMerge(kind, plan, ctx)) return null;
  const keeper = mergeKeeper(rows, state);
  const changes: { key: RowKey; after: Entry | null }[] = [
    {
      key: keeper.key,
      after: normalize(
        withPatch(state, keeper.key, { occurredAt: plan.occurredAt, amountMinor: mergeTotal(rows), categoryId: plan.categoryId, memberId: plan.memberId, note: plan.note }, bundle),
        state.server,
      ),
    },
  ];
  for (const row of rows) if (row.key !== keeper.key) changes.push({ key: row.key, after: deletedEntry(state, row.key, bundle) });
  return { proposal: { kind: 'merge', changes }, applied: changes.length, skipped: {} };
}
