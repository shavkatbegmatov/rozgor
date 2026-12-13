import type { BreakdownRow, Category, MonthlyAnalyticsRow, UnusualCategory, UnusualSpending } from '../../api/types';
import { compareMonth, monthKey, parseDayKey, parseMonthKey, shiftDay, shiftMonth, weekday, type YearMonth } from '../../lib/dates';
import { toMinor } from '../../lib/money';

/**
 * Analytics, per currency throughout: amounts in different currencies are never added together.
 * Percentages are floored like the server's (`Budget.percent`, `Goal.percent`), with integers only.
 */
export function floorPercent(part: bigint, total: bigint): number {
  if (total <= 0n || part <= 0n) return 0;
  return Number((part * 100n) / total);
}

const minor = (v: number | bigint) => toMinor(v) ?? 0n;
const desc = (a: bigint, b: bigint) => (b > a ? 1 : b < a ? -1 : 0);

// ── Months ─────────────────────────────────────────────────────────────────

/** The `count` months ending with `now` (household zone), oldest first. */
export function monthRange(now: YearMonth, count: number): YearMonth[] {
  return Array.from({ length: count }, (_, i) => shiftMonth(now, i - count + 1));
}

export interface MonthPoint {
  month: YearMonth;
  key: string;
  expense: bigint;
  income: bigint;
  /** Bar heights 0–100 relative to the largest value of this currency's series; never 0 for a non-zero value. */
  expenseHeight: number;
  incomeHeight: number;
}

export interface MonthSeries {
  currency: string;
  points: MonthPoint[];
  totalExpense: bigint;
  totalIncome: bigint;
}

/** A bar's height 0–100 relative to `max`; never 0 for a positive value (it would look like nothing). */
export const barHeight = (value: bigint, max: bigint) => (value <= 0n || max <= 0n ? 0 : Math.max(2, Number((value * 100n) / max)));

/**
 * One series per currency over exactly `months` (missing months — the server omits them — are 0;
 * rows outside the range are ignored). Currencies in order of first appearance.
 */
export function monthlySeries(rows: readonly MonthlyAnalyticsRow[], months: readonly YearMonth[]): MonthSeries[] {
  const keys = months.map(monthKey);
  const inRange = new Set(keys);
  const byCurrency = new Map<string, Map<string, { expense: bigint; income: bigint }>>();
  for (const row of rows) {
    if (!inRange.has(row.month)) continue;
    const map = byCurrency.get(row.currency) ?? new Map<string, { expense: bigint; income: bigint }>();
    byCurrency.set(row.currency, map);
    const cell = map.get(row.month) ?? { expense: 0n, income: 0n };
    cell.expense += minor(row.expenseMinor);
    cell.income += minor(row.incomeMinor);
    map.set(row.month, cell);
  }
  return [...byCurrency].map(([currency, map]) => {
    let max = 0n;
    for (const cell of map.values()) {
      if (cell.expense > max) max = cell.expense;
      if (cell.income > max) max = cell.income;
    }
    const points = months.map((month, i) => {
      const cell = map.get(keys[i]!) ?? { expense: 0n, income: 0n };
      return { month, key: keys[i]!, expense: cell.expense, income: cell.income, expenseHeight: barHeight(cell.expense, max), incomeHeight: barHeight(cell.income, max) };
    });
    return {
      currency,
      points,
      totalExpense: points.reduce((s, p) => s + p.expense, 0n),
      totalIncome: points.reduce((s, p) => s + p.income, 0n),
    };
  });
}

/** Totals of one month per currency (for the period header and its "≈ soʻm" line). */
export function monthTotals(series: readonly MonthSeries[], key: string): { currency: string; expense: bigint; income: bigint }[] {
  return series
    .map((s) => {
      const p = s.points.find((x) => x.key === key);
      return { currency: s.currency, expense: p?.expense ?? 0n, income: p?.income ?? 0n };
    })
    .filter((x) => x.expense > 0n || x.income > 0n);
}

export function isMonthInRange(month: YearMonth, months: readonly YearMonth[]): boolean {
  return months.length > 0 && compareMonth(month, months[0]!) >= 0 && compareMonth(month, months[months.length - 1]!) <= 0;
}

/** Window lengths of the monthly chart; 24 is the contract's limit for `analytics/monthly`. */
export const WINDOWS = [6, 12, 24] as const;
export type Window = (typeof WINDOWS)[number];

const monthsBack = (month: YearMonth, now: YearMonth) => (now.year - month.year) * 12 + (now.month - month.month);

/**
 * Which window and month Analytics shows. A requested month outside the chosen window widens it
 * (6 → 12 → 24) rather than being replaced; a month older than 24 months cannot be shown, so the
 * current month opens and `tooOld` says so. A future or missing month is the current one.
 */
export function analyticsView(now: YearMonth, rangeParam: string | null, requested: YearMonth | null): { range: Window; month: YearMonth; tooOld: YearMonth | null } {
  const chosen: Window = rangeParam === '24' ? 24 : rangeParam === '12' ? 12 : 6;
  if (!requested || compareMonth(requested, now) > 0) return { range: chosen, month: now, tooOld: null };
  const back = monthsBack(requested, now);
  const fits = WINDOWS.find((w) => w >= chosen && back < w);
  if (fits === undefined) return { range: chosen, month: now, tooOld: requested };
  return { range: fits, month: requested, tooOld: null };
}

// ── Breakdowns ─────────────────────────────────────────────────────────────

export interface ShareItem {
  key: string;
  amount: bigint;
  count: number;
  percent: number;
  /** 0–100 relative to the largest row, never 0 for a non-zero row. */
  width: number;
}

export interface ShareBlock {
  currency: string;
  kind: 'expense' | 'income';
  total: bigint;
  rows: ShareItem[];
}

function blocksOf(rows: readonly { key: string; currency: string; expense: bigint; income: bigint; count: number }[]): ShareBlock[] {
  const out: ShareBlock[] = [];
  for (const kind of ['expense', 'income'] as const) {
    const byCurrency = new Map<string, Map<string, { amount: bigint; count: number }>>();
    for (const r of rows) {
      const amount = kind === 'expense' ? r.expense : r.income;
      if (amount <= 0n) continue;
      const map = byCurrency.get(r.currency) ?? new Map<string, { amount: bigint; count: number }>();
      byCurrency.set(r.currency, map);
      const cell = map.get(r.key) ?? { amount: 0n, count: 0 };
      cell.amount += amount;
      cell.count += r.count;
      map.set(r.key, cell);
    }
    for (const [currency, map] of byCurrency) {
      const total = [...map.values()].reduce((s, c) => s + c.amount, 0n);
      const sorted = [...map].sort(([ka, a], [kb, b]) => desc(a.amount, b.amount) || ka.localeCompare(kb));
      const top = sorted[0]?.[1].amount ?? 0n;
      out.push({
        currency,
        kind,
        total,
        rows: sorted.map(([key, c]) => ({
          key,
          amount: c.amount,
          count: c.count,
          percent: floorPercent(c.amount, total),
          width: top > 0n ? Math.max(1, Number((c.amount * 100n) / top)) : 0,
        })),
      });
    }
  }
  return out;
}

const toCells = (rows: readonly BreakdownRow[], keyOf: (key: string) => string = (k) => k) =>
  rows.map((r) => ({ key: keyOf(r.key), currency: r.currency, expense: minor(r.expenseMinor), income: minor(r.incomeMinor), count: r.count }));

/**
 * By category, rolled up into the top-level category (History's category filter includes the
 * subcategories, so the number tapped equals the list it opens). Keys stay category ids.
 */
export function categoryShares(rows: readonly BreakdownRow[], categories: readonly Pick<Category, 'id' | 'parentId'>[]): ShareBlock[] {
  const parentOf = new Map<string, string>();
  for (const c of categories) if (c.parentId !== null) parentOf.set(String(c.id), String(c.parentId));
  return blocksOf(toCells(rows, (key) => parentOf.get(key) ?? key));
}

/** By member or by account type: the server's keys as they are. */
export function plainShares(rows: readonly BreakdownRow[]): ShareBlock[] {
  return blocksOf(toCells(rows));
}

// ── Odatdagidan koʻp ───────────────────────────────────────────────────────

export interface UnusualRow {
  categoryId: number;
  amount: bigint;
  usual: bigint;
  /** The server's floored percentage above usual (at least 30). */
  percent: number;
}

export interface UnusualBlock {
  currency: string;
  rows: UnusualRow[];
}

/**
 * The server's items as one block per currency, currencies in order of first appearance like the other
 * blocks (the server sends them A–Z); rows by the largest excess over usual first, as the contract orders
 * them (then the smaller category id, so equal rows keep a fixed place).
 */
export function unusualBlocks(items: readonly UnusualCategory[]): UnusualBlock[] {
  const byCurrency = new Map<string, UnusualRow[]>();
  for (const item of items) {
    const rows = byCurrency.get(item.currency) ?? [];
    byCurrency.set(item.currency, rows);
    rows.push({ categoryId: item.categoryId, amount: minor(item.amountMinor), usual: minor(item.usualMinor), percent: item.percent });
  }
  return [...byCurrency].map(([currency, rows]) => ({
    currency,
    rows: rows.sort((a, b) => desc(a.amount - a.usual, b.amount - b.usual) || a.categoryId - b.categoryId),
  }));
}

/**
 * What the month was compared with, for the note under the section: the current month's days 1–N, or
 * the three whole months before a past month (the server's list, oldest first). Null when the list is
 * unreadable: no note rather than a wrong one.
 */
export type UnusualBasis = { kind: 'days'; throughDay: number } | { kind: 'months'; from: YearMonth; to: YearMonth };

export function unusualBasis(spending: Pick<UnusualSpending, 'baselineMonths' | 'throughDay'>): UnusualBasis | null {
  if (spending.throughDay !== null) return { kind: 'days', throughDay: spending.throughDay };
  const from = parseMonthKey(spending.baselineMonths[0]);
  const to = parseMonthKey(spending.baselineMonths[spending.baselineMonths.length - 1]);
  return from && to ? { kind: 'months', from, to } : null;
}

// ── Calendar ───────────────────────────────────────────────────────────────

export interface CalendarDay {
  day: string;
  /** 1–31 */
  date: number;
  expense: bigint;
  count: number;
  /** 0–4: none, light … heaviest (quarters of the month's heaviest day). */
  level: number;
  /** Bar height 0–100 relative to the heaviest day. */
  height: number;
}

export interface CalendarMonth {
  currency: string;
  /** Monday-first weeks; null pads the days of neighbouring months. */
  weeks: (CalendarDay | null)[][];
  max: bigint;
  /** Up to three heaviest days, heaviest first. */
  top: CalendarDay[];
}

export function daysOfMonth(month: YearMonth): string[] {
  const first = `${monthKey(month)}-01`;
  const out: string[] = [];
  for (let d = first; d.startsWith(monthKey(month)); d = shiftDay(d, 1)) out.push(d);
  return out;
}

/**
 * The day breakdown as a month calendar per currency (expense only: "heavy and light days"). Keys are
 * local dates from the server (household zone); keys outside `month` are ignored.
 */
export function calendarMonths(rows: readonly BreakdownRow[], month: YearMonth): CalendarMonth[] {
  const days = daysOfMonth(month);
  const inMonth = new Set(days);
  const byCurrency = new Map<string, Map<string, { expense: bigint; count: number }>>();
  for (const r of rows) {
    if (!inMonth.has(r.key)) continue;
    const map = byCurrency.get(r.currency) ?? new Map<string, { expense: bigint; count: number }>();
    byCurrency.set(r.currency, map);
    const cell = map.get(r.key) ?? { expense: 0n, count: 0 };
    cell.expense += minor(r.expenseMinor);
    cell.count += r.count;
    map.set(r.key, cell);
  }
  const out: CalendarMonth[] = [];
  for (const [currency, map] of byCurrency) {
    let max = 0n;
    for (const c of map.values()) if (c.expense > max) max = c.expense;
    if (max === 0n) continue;
    const cells: CalendarDay[] = days.map((day) => {
      const c = map.get(day) ?? { expense: 0n, count: 0 };
      const level = c.expense <= 0n ? 0 : Math.min(4, 1 + Number((c.expense * 4n - 1n) / max));
      return { day, date: parseDayKey(day)!.day, expense: c.expense, count: c.count, level, height: barHeight(c.expense, max) };
    });
    // Monday-first: weekday() is 0 = Sunday … 6 = Saturday.
    const lead = (weekday(days[0]!) + 6) % 7;
    const padded: (CalendarDay | null)[] = [...Array<null>(lead).fill(null), ...cells];
    while (padded.length % 7 !== 0) padded.push(null);
    const weeks: (CalendarDay | null)[][] = [];
    for (let i = 0; i < padded.length; i += 7) weeks.push(padded.slice(i, i + 7));
    const top = cells.filter((c) => c.expense > 0n).sort((a, b) => desc(a.expense, b.expense) || a.day.localeCompare(b.day)).slice(0, 3);
    out.push({ currency, weeks, max, top });
  }
  return out;
}
