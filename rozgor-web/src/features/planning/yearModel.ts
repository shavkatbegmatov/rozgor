import type { YearCurrency, YearSummary } from '../../api/types';
import { formatDay } from '../../lib/dateLabels';
import { compareMonth, type YearMonth } from '../../lib/dates';
import { toMinor } from '../../lib/money';
import { analyticsView, barHeight, floorPercent } from './analyticsModel';
import type { PT } from './i18n';
import { YEAR_MIN } from './yearWindow';

export { YEAR_MIN, yearCardYear } from './yearWindow';

/**
 * «Yil yakuni» (`getYearSummary`): everything the screen shows beyond the server's figures, pure and
 * per currency (amounts in different currencies are never added together). Money and percentages are
 * integer arithmetic on BigInt minor units; nothing here goes through a float.
 */

const minor = (v: number | bigint) => toMinor(v) ?? 0n;
const pad2 = (n: number) => String(n).padStart(2, '0');
const abs = (v: bigint) => (v < 0n ? -v : v);

// ── Years ──────────────────────────────────────────────────────────────────

/** The year of a local day key (YYYY-MM-DD, household zone). */
export const yearOf = (dayKey: string): number => Number(dayKey.slice(0, 4));

/**
 * `?year=` → the year to show: four digits, from 2000 to the current year. Anything else — missing,
 * malformed, in the future, before 2000 — is the current year (the contract would answer 422).
 */
export function parseYearParam(param: string | null, current: number): number {
  if (!param || !/^\d{4}$/.test(param)) return current;
  const year = Number(param);
  return year >= YEAR_MIN && year <= current ? year : current;
}

/** Where ‹ and › lead; null at the contract's ends (2000, the current year). */
export function yearSteps(year: number, current: number): { prev: number | null; next: number | null } {
  return { prev: year > YEAR_MIN ? year - 1 : null, next: year < current ? year + 1 : null };
}

/**
 * The last day the server will count (`throughDate`): 31 December of a past year, today in the current
 * one. Lets the period line stand before the answer arrives (the answer's own date wins once it is there).
 */
export function throughDateOf(year: number, todayKey: string): string {
  return year < yearOf(todayKey) ? `${year}-12-31` : todayKey;
}

/**
 * "1-yanvar – 31-dekabr" for a finished year, "1-yanvar – 14-dekabr" for the current one (up to today).
 * Without the year: the switcher above it names the year.
 */
export function periodLabel(t: PT, summary: Pick<YearSummary, 'year' | 'throughDate'>): string {
  return rangeLabel(t, `${summary.year}-01-01`, summary.throughDate);
}

/** The same days of the year before (`prev…` figures): "1-yanvar – 14-dekabr". */
export function comparedLabel(t: PT, summary: Pick<YearSummary, 'year' | 'prevThroughDate'>): string {
  return rangeLabel(t, `${summary.year - 1}-01-01`, summary.prevThroughDate);
}

/**
 * What the figures are compared with, in one line. A year before that was not recorded, or only in
 * part (`prevRecorded`: started half-way, history still being entered), is not compared with at all:
 * the line says why.
 */
export function comparedLine(t: PT, summary: Pick<YearSummary, 'year' | 'complete' | 'prevThroughDate' | 'prevRecorded'>): string {
  const year = summary.year - 1;
  if (!summary.prevRecorded) return t(summary.complete ? 'year.notComparedWhole' : 'year.notCompared', { year });
  return summary.complete ? t('year.comparedWhole', { year }) : t('year.compared', { year, period: comparedLabel(t, summary) });
}

function rangeLabel(t: PT, from: string, to: string): string {
  // formatDay drops the year when "today" is in the same year: each end is its own "today".
  // On 1 January the period is that one day.
  if (from === to) return formatDay(t, to, to);
  return t('year.period', { from: formatDay(t, from, from), to: formatDay(t, to, to) });
}

// ── Currencies ─────────────────────────────────────────────────────────────

/** The household's base currency first, then the others alphabetically (the server sends A–Z). */
export function orderCurrencies<T extends { currency: string }>(items: readonly T[], base: string): T[] {
  const rank = (currency: string) => (currency === base ? 0 : 1);
  return [...items].sort((a, b) => rank(a.currency) - rank(b.currency) || (a.currency < b.currency ? -1 : a.currency > b.currency ? 1 : 0));
}

// ── Months ─────────────────────────────────────────────────────────────────

export interface YearMonthBar {
  /** YYYY-MM */
  key: string;
  month: YearMonth;
  expense: bigint;
  income: bigint;
  /** 0–100 relative to the largest expense or income of this currency's year; never 0 for a positive value. */
  expenseHeight: number;
  incomeHeight: number;
  /** After `throughDate`: not lived yet (always zero) — drawn dimmed. */
  future: boolean;
  /** Analytics can open this month (the bar links there): not in the future and at most 24 months back. */
  linkable: boolean;
}

/**
 * Analytics opens a month only within its widest window (24 months up to `now`): the same rule it
 * applies itself (`analyticsView`), so a bar never links to a page that would show another month.
 */
export function opensInAnalytics(month: YearMonth, now: YearMonth): boolean {
  if (compareMonth(month, now) > 0) return false;
  const view = analyticsView(now, null, month);
  return view.tooOld === null && compareMonth(view.month, month) === 0;
}

/** Twelve bars, January first, whatever the server sent (a missing month is 0). */
export function monthBars(currency: Pick<YearCurrency, 'months'>, summary: Pick<YearSummary, 'year' | 'throughDate'>, now: YearMonth): YearMonthBar[] {
  const byKey = new Map(currency.months.map((m) => [m.month, m]));
  const through: YearMonth = { year: yearOf(summary.throughDate), month: Number(summary.throughDate.slice(5, 7)) };
  const cells = Array.from({ length: 12 }, (_, i) => {
    const month: YearMonth = { year: summary.year, month: i + 1 };
    const key = `${summary.year}-${pad2(i + 1)}`;
    const row = byKey.get(key);
    return { key, month, expense: row ? minor(row.expenseMinor) : 0n, income: row ? minor(row.incomeMinor) : 0n };
  });
  let max = 0n;
  for (const c of cells) {
    if (c.expense > max) max = c.expense;
    if (c.income > max) max = c.income;
  }
  return cells.map((c) => {
    const future = compareMonth(c.month, through) > 0;
    return {
      ...c,
      expenseHeight: barHeight(c.expense, max),
      incomeHeight: barHeight(c.income, max),
      future,
      linkable: !future && opensInAnalytics(c.month, now),
    };
  });
}

/** The month with the largest expense (the earlier one on a tie); null when nothing was spent. */
export function busiestMonth(bars: readonly YearMonthBar[]): YearMonthBar | null {
  let best: YearMonthBar | null = null;
  for (const bar of bars) if (bar.expense > 0n && (best === null || bar.expense > best.expense)) best = bar;
  return best;
}

// ── Change against last year ───────────────────────────────────────────────

/**
 * Against the same days of the year before: `up`/`down` with the whole percent of the change (truncated);
 * `same` when it is under 1 %; `new` when there was nothing before. null when there is nothing either
 * year — no chip at all.
 */
export type Change = { kind: 'up' | 'down'; percent: number } | { kind: 'same' } | { kind: 'new' };

export function changeOf(current: number | bigint, previous: number | bigint): Change | null {
  const now = minor(current);
  const before = minor(previous);
  if (before <= 0n) return now > 0n ? { kind: 'new' } : null;
  const diff = now - before;
  const percent = (abs(diff) * 100n) / before;
  if (percent === 0n) return { kind: 'same' };
  return { kind: diff > 0n ? 'up' : 'down', percent: Number(percent) };
}

export type ChangeTone = 'good' | 'warn' | 'neutral';

/** Spending more is the warning, spending less and earning more are good; the rest says nothing. */
export function changeTone(change: Change, metric: 'expense' | 'income'): ChangeTone {
  if (change.kind === 'up') return metric === 'expense' ? 'warn' : 'good';
  if (change.kind === 'down') return metric === 'expense' ? 'good' : 'neutral';
  return 'neutral';
}

// ── Savings ────────────────────────────────────────────────────────────────

/**
 * What the year left: `saved` (income above expense; `percent` — the server's share of income, null
 * without income), `overspent` (expense above income, by `amount`) or `even`.
 */
export type Savings =
  | { kind: 'saved'; amount: bigint; percent: number | null }
  | { kind: 'overspent'; amount: bigint }
  | { kind: 'even' }
  | { kind: 'none' };

/**
 * What the year left in a currency. 'none' when it had no income: a currency only spent from (a dollar
 * card, a family that records no income) has no "saved" to speak of — as in the bot's report.
 */
export function savingsOf(currency: Pick<YearCurrency, 'incomeMinor' | 'savedMinor' | 'savedPercent'>): Savings {
  if (minor(currency.incomeMinor) <= 0n) return { kind: 'none' };
  const saved = minor(currency.savedMinor);
  if (saved > 0n) return { kind: 'saved', amount: saved, percent: currency.savedPercent };
  if (saved < 0n) return { kind: 'overspent', amount: -saved };
  return { kind: 'even' };
}

// ── Categories and members ─────────────────────────────────────────────────

export interface YearCategoryRow {
  categoryId: number;
  amount: bigint;
  /** The server's share of the currency's expense (truncated; 0 for a sliver). */
  percent: number;
  /** Bar width 0–100 relative to the largest category; never 0. */
  width: number;
  change: Change | null;
  count: number;
}

/** The server's top categories in its order, with bar widths and (when `compared`) the change against last year. */
export function categoryRows(currency: Pick<YearCurrency, 'categories'>, compared: boolean): YearCategoryRow[] {
  const top = currency.categories.reduce((max, c) => (minor(c.amountMinor) > max ? minor(c.amountMinor) : max), 0n);
  return currency.categories.map((c) => {
    const amount = minor(c.amountMinor);
    return {
      categoryId: c.categoryId,
      amount,
      percent: c.percent,
      width: top > 0n && amount > 0n ? Math.max(1, Number((amount * 100n) / top)) : 0,
      change: compared ? changeOf(amount, c.prevAmountMinor) : null,
      count: c.count,
    };
  });
}

export interface YearMemberRow {
  memberId: number;
  expense: bigint;
  income: bigint;
  /** Share of the currency's expense, floored; the bar is that share (a share, not a ranking). */
  share: number;
}

export function memberRows(currency: Pick<YearCurrency, 'members' | 'expenseMinor'>): YearMemberRow[] {
  const total = minor(currency.expenseMinor);
  return currency.members.map((m) => {
    const expense = minor(m.expenseMinor);
    return { memberId: m.memberId, expense, income: minor(m.incomeMinor), share: floorPercent(expense, total) };
  });
}
