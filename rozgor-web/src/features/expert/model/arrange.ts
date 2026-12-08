/**
 * Sorting, grouping and totals of the filtered rows.
 *
 * Sort: any number of levels (shift-click adds one); stable; ties go newest first (by time, then by
 * load order). Text compares by the user's language; empty values go last in both directions.
 * Amounts sort by the value shown: spending negative, income positive.
 *
 * Group: by day, week (from Monday), month, category, account or member. Date groups follow the date
 * order of the primary sort (newest first unless it sorts by date ascending); the others go by name,
 * the "none" group last. Each group carries money out and money in per currency — currencies are
 * never added together. Rows staged for deletion are left out of every total.
 */
import type { Account, AccountCheckpoint, Member, Transaction, TransactionType } from '../../../api/types';
import { dayKey, timeOfDay } from '../../../lib/dates';
import { txDirection } from '../../transactions/lookups';
import type { ColumnId } from './columns';
import type { GridRow } from './draft';
import { weekStart } from './period';
import type { RowKey } from './types';
import type { QueryContext, Source } from './filter';

export type SortDir = 'asc' | 'desc';
export type SortColumn = Exclude<ColumnId, 'select' | 'status' | 'links' | 'balance' | 'mark'>;
export interface SortKey {
  col: SortColumn;
  dir: SortDir;
}
export const DEFAULT_SORT: readonly SortKey[] = [{ col: 'date', dir: 'desc' }];
export const MAX_SORT_LEVELS = 4;

export type GroupBy = 'none' | 'day' | 'week' | 'month' | 'category' | 'account' | 'member';
export const GROUP_BYS: readonly GroupBy[] = ['none', 'day', 'week', 'month', 'category', 'account', 'member'];

export interface ArrangeContext extends QueryContext {
  timezone: string;
  collator: Intl.Collator;
  typeLabel: (type: TransactionType) => string;
  sourceLabel: (source: Source) => string;
}

/** Header click: plain — sort by this column only (again: flip); shift — add or flip a level. */
export function toggleSort(sort: readonly SortKey[], col: SortColumn, additive: boolean): SortKey[] {
  const at = sort.findIndex((s) => s.col === col);
  const first: SortDir = col === 'date' || col === 'createdAt' || col === 'updatedAt' || col === 'amount' ? 'desc' : 'asc';
  if (!additive) {
    const current = sort.length === 1 ? sort[0] : undefined;
    return [{ col, dir: current?.col === col ? (current.dir === 'asc' ? 'desc' : 'asc') : first }];
  }
  if (at < 0) return [...sort, { col, dir: first }].slice(-MAX_SORT_LEVELS);
  return sort.map((s, i) => (i === at ? { col, dir: s.dir === 'asc' ? 'desc' : 'asc' } : s));
}

/** Which way money went, for the household (the sign the amount column shows). */
export function direction(tx: Transaction, ctx: Pick<QueryContext, 'category'>): 'in' | 'out' | 'none' {
  return txDirection(tx, ctx);
}

/** The amount as shown: out negative, in positive, a transfer as it is. */
export function signedAmount(tx: Transaction, ctx: Pick<QueryContext, 'category'>): number {
  const d = direction(tx, ctx);
  return d === 'out' ? -Math.abs(tx.amountMinor) : d === 'in' ? Math.abs(tx.amountMinor) : tx.amountMinor;
}

/**
 * Whose an account is, as people tell same-named accounts apart (every member's wallet is "Naqd pul"):
 * the owner's name for a personal account, null for a shared one.
 */
export function accountOwner(id: number | null | undefined, ctx: Pick<QueryContext, 'account' | 'member'>): string | null {
  const owner = ctx.account(id)?.ownerMemberId ?? null;
  return owner === null ? null : (ctx.member(owner)?.displayName ?? '…');
}

/** "Naqd pul · Jasur" for a personal account, "Roʻzgʻor uchun" for a shared one ('' when unknown). */
export function accountLabel(id: number | null | undefined, ctx: Pick<QueryContext, 'account' | 'member'>): string {
  const account = ctx.account(id);
  if (!account) return '';
  const owner = accountOwner(id, ctx);
  return owner ? `${account.name} · ${owner}` : account.name;
}

/** The same label from the lists themselves (where no lookups are at hand). */
export function accountLabelIn(account: Account, members: readonly Member[]): string {
  return accountLabel(account.id, { account: () => account, member: (id) => members.find((m) => m.id === id) });
}

export function categoryLabel(id: number | null, ctx: Pick<QueryContext, 'category'>): string {
  const c = ctx.category(id);
  if (!c) return '';
  const parent = ctx.category(c.parentId);
  return parent ? `${parent.name} · ${c.name}` : c.name;
}

type Value = number | string | null;

function rawValue(row: GridRow, col: SortColumn, ctx: ArrangeContext): Value {
  const tx = row.tx;
  switch (col) {
    case 'date':
      return Date.parse(tx.occurredAt);
    case 'time':
      return timeOfDay(tx.occurredAt, ctx.timezone);
    case 'type':
      return ctx.typeLabel(tx.type);
    case 'category':
      return categoryLabel(tx.categoryId, ctx) || null;
    case 'amount':
      return signedAmount(tx, ctx);
    case 'account':
      return accountLabel(tx.accountId, ctx) || null;
    case 'toAccount':
      return accountLabel(tx.toAccountId, ctx) || null;
    case 'toAmount':
      return tx.toAmountMinor;
    case 'member':
      return ctx.member(tx.memberId)?.displayName ?? null;
    case 'note':
      return tx.note.trim() || null;
    case 'source':
      return ctx.sourceLabel(tx.source);
    case 'createdBy':
      return ctx.member(tx.createdBy)?.displayName ?? null;
    case 'createdAt':
      return row.isNew ? null : Date.parse(tx.createdAt);
    case 'updatedAt':
      return row.isNew ? null : Date.parse(tx.updatedAt);
  }
}

/**
 * Sort keys as numbers: text is ranked once per distinct value with the collator, so sorting
 * 20 000 rows compares numbers only. Empty values get NaN (placed last).
 */
function numericKeys(rows: readonly GridRow[], col: SortColumn, ctx: ArrangeContext): Float64Array {
  const raw = rows.map((r) => rawValue(r, col, ctx));
  const keys = new Float64Array(rows.length);
  const texts = [...new Set(raw.filter((v): v is string => typeof v === 'string'))].sort(ctx.collator.compare);
  const rank = new Map(texts.map((t, i) => [t, i] as const));
  raw.forEach((v, i) => {
    keys[i] = v === null ? NaN : typeof v === 'string' ? rank.get(v)! : v;
  });
  return keys;
}

export function sortRows(rows: readonly GridRow[], sort: readonly SortKey[], ctx: ArrangeContext): GridRow[] {
  const levels = sort.map((s) => ({ keys: numericKeys(rows, s.col, ctx), sign: s.dir === 'asc' ? 1 : -1 }));
  const time = rows.map((r) => Date.parse(r.tx.occurredAt));
  const order = rows.map((_, i) => i);
  order.sort((a, b) => {
    for (const { keys, sign } of levels) {
      const x = keys[a]!;
      const y = keys[b]!;
      if (x === y) continue;
      if (Number.isNaN(x)) return Number.isNaN(y) ? 0 : 1;
      if (Number.isNaN(y)) return -1;
      return (x - y) * sign;
    }
    return time[b]! - time[a]! || a - b;
  });
  return order.map((i) => rows[i]!);
}

/** The last sort, kept by the screen (like the derive cache) for `resortRows`. */
export interface SortCache {
  last: { input: readonly GridRow[]; output: readonly GridRow[]; sort: readonly SortKey[]; ctx: ArrangeContext } | null;
}

/**
 * `sortRows`, but an edit that cannot move a row keeps the last order: the same rows came in the same
 * order, and every row that changed kept its sort values and its time (the tie-break). A note typed
 * under a date sort then costs one pass over the rows instead of sorting the whole period again.
 */
export function resortRows(cache: SortCache, rows: readonly GridRow[], sort: readonly SortKey[], ctx: ArrangeContext): readonly GridRow[] {
  const last = cache.last;
  if (last && last.sort === sort && last.ctx === ctx && last.input.length === rows.length) {
    let changed = false;
    let same = true;
    for (let i = 0; i < rows.length && same; i++) {
      const before = last.input[i]!;
      const after = rows[i]!;
      if (before === after) continue;
      changed = true;
      same = before.key === after.key && before.tx.occurredAt === after.tx.occurredAt && sort.every((s) => Object.is(rawValue(before, s.col, ctx), rawValue(after, s.col, ctx)));
    }
    if (same && !changed) return last.output;
    if (same) {
      const byKey = new Map(rows.map((r) => [r.key, r] as const));
      const output = last.output.map((r) => byKey.get(r.key)!);
      cache.last = { input: rows, output, sort, ctx };
      return output;
    }
  }
  const output = sortRows(rows, sort, ctx);
  cache.last = { input: rows, output, sort, ctx };
  return output;
}

// ── Groups ──────────────────────────────────────────────────────────────────

export interface Flow {
  out: bigint;
  in: bigint;
}

export interface GroupInfo {
  /** Unique within one grouping ("2026-11-14", "w2026-11-09", "2026-11", "c12", "c-" …). */
  key: string;
  by: Exclude<GroupBy, 'none'>;
  /** Day key, week's Monday, "YYYY-MM", or an id (null: none). */
  value: string | number | null;
  count: number;
  /** Per currency, in first-seen order. */
  totals: Map<string, Flow>;
  /** The group's rows, in order (a collapsed group is selected through its header). */
  keys: readonly RowKey[];
}

export type ViewItem = { kind: 'group'; group: GroupInfo; collapsed: boolean } | { kind: 'row'; row: GridRow } | { kind: 'checkpoint'; checkpoint: AccountCheckpoint };

/**
 * A reconciliation's rows (one account, in time order) with a line at each of the account's durable
 * checkpoints: a checkpoint closes the rows before its instant, so a row at the very instant comes
 * after the line. `checkpoints` ascending; `desc`: the rows run newest first, and so do the lines.
 */
export function withCheckpoints(rows: readonly GridRow[], checkpoints: readonly AccountCheckpoint[], desc: boolean): ViewItem[] {
  const items: ViewItem[] = [];
  const order = desc ? [...checkpoints].reverse() : checkpoints;
  let next = 0;
  for (const row of rows) {
    const t = Date.parse(row.tx.occurredAt);
    while (next < order.length && (desc ? Date.parse(order[next]!.at) > t : Date.parse(order[next]!.at) <= t)) items.push({ kind: 'checkpoint', checkpoint: order[next++]! });
    items.push({ kind: 'row', row });
  }
  while (next < order.length) items.push({ kind: 'checkpoint', checkpoint: order[next++]! });
  return items;
}

/** Money out and in per currency (staged deletions left out). */
export function flowTotals(rows: Iterable<GridRow>, ctx: Pick<QueryContext, 'category'>): Map<string, Flow> {
  const totals = new Map<string, Flow>();
  for (const row of rows) {
    if (row.deleted || row.cascade) continue;
    const d = direction(row.tx, ctx);
    if (d === 'none') continue;
    let flow = totals.get(row.tx.currency);
    if (!flow) totals.set(row.tx.currency, (flow = { out: 0n, in: 0n }));
    const amount = BigInt(Math.abs(row.tx.amountMinor));
    if (d === 'out') flow.out += amount;
    else flow.in += amount;
  }
  return totals;
}

function groupOf(row: GridRow, by: Exclude<GroupBy, 'none'>, ctx: ArrangeContext): { key: string; value: string | number | null } {
  const tx = row.tx;
  switch (by) {
    case 'day': {
      const day = dayKey(tx.occurredAt, ctx.timezone);
      return { key: day, value: day };
    }
    case 'week': {
      const monday = weekStart(dayKey(tx.occurredAt, ctx.timezone));
      return { key: `w${monday}`, value: monday };
    }
    case 'month': {
      const month = dayKey(tx.occurredAt, ctx.timezone).slice(0, 7);
      return { key: month, value: month };
    }
    case 'category':
      return { key: `c${tx.categoryId ?? '-'}`, value: tx.categoryId };
    case 'account':
      return { key: `a${tx.accountId ?? '-'}`, value: tx.accountId };
    case 'member':
      return { key: `m${tx.memberId ?? '-'}`, value: tx.memberId };
  }
}

export function groupLabel(group: Pick<GroupInfo, 'by' | 'value'>, ctx: ArrangeContext): string {
  if (group.value === null || typeof group.value === 'string') return group.value ?? '';
  switch (group.by) {
    case 'category':
      return categoryLabel(group.value, ctx);
    case 'account':
      return accountLabel(group.value, ctx);
    case 'member':
      return ctx.member(group.value)?.displayName ?? '';
    default:
      return String(group.value);
  }
}

/**
 * The flat list the grid renders: group headers and rows (rows of a collapsed group left out).
 * `rows` is already sorted.
 */
export function arrange(
  rows: readonly GridRow[],
  by: GroupBy,
  collapsed: ReadonlySet<string>,
  sort: readonly SortKey[],
  ctx: ArrangeContext,
): ViewItem[] {
  if (by === 'none') return rows.map((row) => ({ kind: 'row', row }));
  const buckets = new Map<string, { info: Omit<GroupInfo, 'count' | 'totals' | 'keys'>; rows: GridRow[] }>();
  for (const row of rows) {
    const { key, value } = groupOf(row, by, ctx);
    let bucket = buckets.get(key);
    if (!bucket) buckets.set(key, (bucket = { info: { key, by, value }, rows: [] }));
    bucket.rows.push(row);
  }
  const list = [...buckets.values()];
  if (by === 'day' || by === 'week' || by === 'month') {
    const primary = sort[0];
    const asc = primary?.col === 'date' && primary.dir === 'asc';
    list.sort((a, b) => (a.info.key < b.info.key ? -1 : a.info.key > b.info.key ? 1 : 0) * (asc ? 1 : -1));
  } else {
    const labels = new Map(list.map((b) => [b.info.key, groupLabel(b.info, ctx)] as const));
    list.sort((a, b) => {
      if (a.info.value === null || b.info.value === null) return a.info.value === null ? (b.info.value === null ? 0 : 1) : -1;
      return ctx.collator.compare(labels.get(a.info.key)!, labels.get(b.info.key)!);
    });
  }
  const items: ViewItem[] = [];
  for (const bucket of list) {
    const group: GroupInfo = { ...bucket.info, count: bucket.rows.length, totals: flowTotals(bucket.rows, ctx), keys: bucket.rows.map((r) => r.key) };
    const isCollapsed = collapsed.has(group.key);
    items.push({ kind: 'group', group, collapsed: isCollapsed });
    if (!isCollapsed) for (const row of bucket.rows) items.push({ kind: 'row', row });
  }
  return items;
}

// ── Status bar ──────────────────────────────────────────────────────────────

/**
 * What a row is for the totals: spending, earning, or neither. Like the summary report: an expense, an
 * income, and a purchase on credit or a forgiven debt (`debt_charge`) by its category's kind.
 * Transfers, opening balances, adjustments and lending or repaying money move money without being
 * spending or earning: they are only counted.
 */
export function spendKind(tx: Transaction, ctx: Pick<QueryContext, 'category'>): 'expense' | 'income' | 'other' {
  if (tx.type === 'expense' || tx.type === 'income') return tx.type;
  if (tx.type === 'debt_charge') return ctx.category(tx.categoryId)?.kind ?? 'other';
  return 'other';
}

export interface CurrencyStat {
  currency: string;
  count: number;
  /** Spending (positive), and how many rows. */
  expense: bigint;
  expenseCount: number;
  income: bigint;
  incomeCount: number;
  /** Rows that are neither (transfers, balances, debts). */
  other: number;
}

export interface Stats {
  count: number;
  byCurrency: CurrencyStat[];
  /**
   * Only when every row is of one kind in one currency — an average of mixed rows means nothing.
   * Rounded half away from zero.
   */
  average: { kind: 'expense' | 'income'; currency: string; value: bigint } | null;
}

/** Totals per currency and kind (staged deletions left out); currencies are never added together. */
export function amountStats(rows: Iterable<GridRow>, ctx: Pick<QueryContext, 'category'>): Stats {
  const map = new Map<string, CurrencyStat>();
  let count = 0;
  for (const row of rows) {
    if (row.deleted || row.cascade) continue;
    count++;
    const { currency } = row.tx;
    let s = map.get(currency);
    if (!s) map.set(currency, (s = { currency, count: 0, expense: 0n, expenseCount: 0, income: 0n, incomeCount: 0, other: 0 }));
    s.count++;
    const kind = spendKind(row.tx, ctx);
    const amount = BigInt(Math.abs(row.tx.amountMinor));
    if (kind === 'expense') {
      s.expense += amount;
      s.expenseCount++;
    } else if (kind === 'income') {
      s.income += amount;
      s.incomeCount++;
    } else s.other++;
  }
  const byCurrency = [...map.values()];
  let average: Stats['average'] = null;
  const only = byCurrency.length === 1 ? byCurrency[0]! : null;
  if (only && only.other === 0 && (only.expenseCount === 0 || only.incomeCount === 0)) {
    const kind = only.expenseCount > 0 ? 'expense' : 'income';
    const n = BigInt(only.count);
    const sum = kind === 'expense' ? only.expense : only.income;
    average = { kind, currency: only.currency, value: (sum * 2n + n) / (2n * n) };
  }
  return { count, byCurrency, average };
}
