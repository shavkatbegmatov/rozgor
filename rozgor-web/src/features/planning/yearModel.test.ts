import { beforeAll, describe, expect, it } from 'vitest';
import type { YearCurrency, YearSummary } from '../../api/types';
import { loadLocale } from '../../i18n';
import { translatePlan, type PT } from './i18n';
import {
  busiestMonth,
  categoryRows,
  changeOf,
  changeTone,
  comparedLabel,
  comparedLine,
  memberRows,
  monthBars,
  opensInAnalytics,
  orderCurrencies,
  parseYearParam,
  periodLabel,
  savingsOf,
  throughDateOf,
  YEAR_MIN,
  yearCardYear,
  yearOf,
  yearSteps,
} from './yearModel';

const tUz: PT = (key, params) => translatePlan('uz', key, params);
const tRu: PT = (key, params) => translatePlan('ru', key, params);

const months = (year: number, cells: Record<number, [number, number]> = {}) =>
  Array.from({ length: 12 }, (_, i) => ({ month: `${year}-${String(i + 1).padStart(2, '0')}`, expenseMinor: cells[i + 1]?.[0] ?? 0, incomeMinor: cells[i + 1]?.[1] ?? 0 }));

const currency = (over: Partial<YearCurrency> = {}): YearCurrency => ({
  currency: 'UZS',
  expenseMinor: 0,
  incomeMinor: 0,
  savedMinor: 0,
  savedPercent: null,
  prevExpenseMinor: 0,
  prevIncomeMinor: 0,
  months: months(2026),
  categories: [],
  biggest: [],
  members: [],
  ...over,
});

describe('year: what it is compared with', () => {
  beforeAll(() => loadLocale('ru'));
  const line = (t: PT, over: Partial<YearSummary>) => comparedLine(t, { year: 2026, complete: true, prevThroughDate: '2025-12-31', prevRecorded: true, ...over });

  it('a recorded year: the whole of it, or the same days', () => {
    expect(line(tUz, {})).toBe('Solishtirish — 2025-yil bilan.');
    expect(line(tUz, { complete: false, prevThroughDate: '2025-10-15' })).toBe('Solishtirish — 2025-yilning shu kunlari bilan (1-yanvar – 15-oktabr).');
  });

  it('not recorded, or only in part: says why there is no comparison', () => {
    expect(line(tUz, { prevRecorded: false })).toBe('2025-yil toʻliq yozilmagan, shuning uchun solishtirilmadi.');
    expect(line(tRu, { prevRecorded: false })).toBe('2025 год записан не полностью, поэтому сравнения нет.');
    expect(line(tUz, { prevRecorded: false, complete: false })).toBe('2025-yilning shu davri toʻliq yozilmagan, shuning uchun solishtirilmadi.');
  });
});

describe('year: which one, and the switcher', () => {
  it('?year= is four digits from 2000 to the current year; anything else is the current year', () => {
    expect(parseYearParam(null, 2026)).toBe(2026);
    expect(parseYearParam('2025', 2026)).toBe(2025);
    expect(parseYearParam('2000', 2026)).toBe(2000);
    for (const bad of ['1999', '2027', '9999', 'abc', '', '20255', '2025.0', ' 2025', '-2025', '0x7E9']) expect(parseYearParam(bad, 2026)).toBe(2026);
  });

  it('‹ stops at 2000, › at the current year', () => {
    expect(YEAR_MIN).toBe(2000);
    expect(yearSteps(2026, 2026)).toEqual({ prev: 2025, next: null });
    expect(yearSteps(2000, 2026)).toEqual({ prev: null, next: 2001 });
    expect(yearSteps(2013, 2026)).toEqual({ prev: 2012, next: 2014 });
  });

  it('the last day counted: 31 December of a past year, today in the current one', () => {
    expect(yearOf('2026-12-14')).toBe(2026);
    expect(throughDateOf(2025, '2026-12-14')).toBe('2025-12-31');
    expect(throughDateOf(2026, '2026-12-14')).toBe('2026-12-14');
  });
});

describe('year: the period line', () => {
  beforeAll(async () => {
    await loadLocale('ru');
  });

  it('a whole year and the current one up to today, without the year (the switcher names it)', () => {
    expect(periodLabel(tUz, { year: 2025, throughDate: '2025-12-31' })).toBe('1-yanvar – 31-dekabr');
    expect(periodLabel(tUz, { year: 2026, throughDate: '2026-12-14' })).toBe('1-yanvar – 14-dekabr');
    expect(periodLabel(tRu, { year: 2026, throughDate: '2026-12-14' })).toBe('1 января – 14 декабря');
    // New Year's Day: one day, not a range from itself to itself.
    expect(periodLabel(tUz, { year: 2027, throughDate: '2027-01-01' })).toBe('1-yanvar');
    expect(comparedLabel(tRu, { year: 2027, prevThroughDate: '2026-01-01' })).toBe('1 января');
  });

  it('last year`s same days: 29 February has none, the server says 28 February', () => {
    expect(comparedLabel(tUz, { year: 2024, prevThroughDate: '2023-02-28' })).toBe('1-yanvar – 28-fevral');
    expect(comparedLabel(tRu, { year: 2027, prevThroughDate: '2026-03-05' })).toBe('1 января – 5 марта');
  });
});

describe('year: currencies', () => {
  it('the household`s base currency first, then A–Z', () => {
    const list = [{ currency: 'EUR' }, { currency: 'USD' }, { currency: 'UZS' }];
    expect(orderCurrencies(list, 'UZS').map((c) => c.currency)).toEqual(['UZS', 'EUR', 'USD']);
    expect(orderCurrencies(list, 'USD').map((c) => c.currency)).toEqual(['USD', 'EUR', 'UZS']);
    expect(orderCurrencies([{ currency: 'USD' }, { currency: 'EUR' }], 'UZS').map((c) => c.currency)).toEqual(['EUR', 'USD']);
  });
});

describe('year: the twelve months', () => {
  const now = { year: 2026, month: 12 };

  it('expense and income scaled to the year`s largest of either; never 0 for a positive month', () => {
    const bars = monthBars(currency({ months: months(2026, { 1: [500, 1000], 2: [1, 0], 3: [250, 0] }) }), { year: 2026, throughDate: '2026-12-14' }, now);
    expect(bars).toHaveLength(12);
    expect(bars.slice(0, 4).map((b) => [b.key, b.expenseHeight, b.incomeHeight])).toEqual([
      ['2026-01', 50, 100],
      ['2026-02', 2, 0],
      ['2026-03', 25, 0],
      ['2026-04', 0, 0],
    ]);
    expect(bars[0]!.expense).toBe(500n);
  });

  it('always January to December, whatever the answer holds (a missing month is 0)', () => {
    const answer = [{ month: '2026-05', expenseMinor: 70, incomeMinor: 0 }, { month: '2026-02', expenseMinor: 30, incomeMinor: 5 }];
    const bars = monthBars(currency({ months: answer }), { year: 2026, throughDate: '2026-12-31' }, now);
    expect(bars.map((b) => b.month.month)).toEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);
    expect(bars.map((b) => Number(b.expense))).toEqual([0, 30, 0, 0, 70, 0, 0, 0, 0, 0, 0, 0]);
  });

  it('months after the last counted day are ahead; only what Analytics can show is a link', () => {
    const current = monthBars(currency(), { year: 2026, throughDate: '2026-10-15' }, { year: 2026, month: 10 });
    expect(current.map((b) => b.future)).toEqual([false, false, false, false, false, false, false, false, false, false, true, true]);
    expect(current.map((b) => b.linkable)).toEqual([true, true, true, true, true, true, true, true, true, true, false, false]);
    // From December 2026, Analytics reaches back to January 2025 (24 months), not to December 2024.
    expect(monthBars(currency({ months: months(2024) }), { year: 2024, throughDate: '2024-12-31' }, now).some((b) => b.linkable)).toBe(false);
    expect(monthBars(currency({ months: months(2025) }), { year: 2025, throughDate: '2025-12-31' }, now).every((b) => b.linkable)).toBe(true);
  });

  it('Analytics opens a month at most 24 months back and never a future one', () => {
    expect(opensInAnalytics({ year: 2026, month: 12 }, now)).toBe(true);
    expect(opensInAnalytics({ year: 2025, month: 1 }, now)).toBe(true);
    expect(opensInAnalytics({ year: 2024, month: 12 }, now)).toBe(false);
    expect(opensInAnalytics({ year: 2027, month: 1 }, now)).toBe(false);
  });

  it('the busiest month: the largest expense, the earlier one on a tie; none when nothing was spent', () => {
    const bars = monthBars(currency({ months: months(2026, { 3: [900, 0], 7: [900, 5000], 8: [100, 0] }) }), { year: 2026, throughDate: '2026-12-31' }, now);
    expect(busiestMonth(bars)?.key).toBe('2026-03');
    expect(busiestMonth(monthBars(currency({ months: months(2026, { 2: [0, 700] }) }), { year: 2026, throughDate: '2026-12-31' }, now))).toBeNull();
  });
});

describe('year: against last year', () => {
  it('up and down by the whole percent (truncated); under 1 % is the same; nothing before is new; nothing either year is no chip', () => {
    expect(changeOf(120, 100)).toEqual({ kind: 'up', percent: 20 });
    expect(changeOf(80, 100)).toEqual({ kind: 'down', percent: 20 });
    expect(changeOf(4, 3)).toEqual({ kind: 'up', percent: 33 });
    expect(changeOf(3, 7)).toEqual({ kind: 'down', percent: 57 });
    expect(changeOf(0, 100)).toEqual({ kind: 'down', percent: 100 });
    expect(changeOf(1_004, 1_000)).toEqual({ kind: 'same' });
    expect(changeOf(100, 100)).toEqual({ kind: 'same' });
    expect(changeOf(5, 0)).toEqual({ kind: 'new' });
    expect(changeOf(0, 0)).toBeNull();
    expect(changeOf(-5, 0)).toBeNull();
  });

  it('exact on amounts beyond float precision', () => {
    // 2^53 + 1 vs 2^53: a float would call it equal; one minor unit more is still "same" (under 1 %).
    expect(changeOf(2n ** 53n + 1n, 2n ** 53n)).toEqual({ kind: 'same' });
    expect(changeOf(10n ** 17n * 3n, 10n ** 17n)).toEqual({ kind: 'up', percent: 200 });
  });

  it('spending more warns, spending less and earning more are good; the rest is neutral', () => {
    expect(changeTone({ kind: 'up', percent: 5 }, 'expense')).toBe('warn');
    expect(changeTone({ kind: 'down', percent: 5 }, 'expense')).toBe('good');
    expect(changeTone({ kind: 'up', percent: 5 }, 'income')).toBe('good');
    expect(changeTone({ kind: 'down', percent: 5 }, 'income')).toBe('neutral');
    expect(changeTone({ kind: 'new' }, 'expense')).toBe('neutral');
    expect(changeTone({ kind: 'same' }, 'income')).toBe('neutral');
  });
});

describe('year: saved, categories, members', () => {
  it('saved with the server`s share of income; overspent by how much; even; nothing without income', () => {
    expect(savingsOf({ incomeMinor: 10_000, savedMinor: 1_500, savedPercent: 15 })).toEqual({ kind: 'saved', amount: 1_500n, percent: 15 });
    expect(savingsOf({ incomeMinor: 10_000, savedMinor: -2_000, savedPercent: -20 })).toEqual({ kind: 'overspent', amount: 2_000n });
    expect(savingsOf({ incomeMinor: 10_000, savedMinor: 0, savedPercent: 0 })).toEqual({ kind: 'even' });
    // A currency only spent from: no "expense exceeded income" (the bot's report says nothing either).
    expect(savingsOf({ incomeMinor: 0, savedMinor: -4_500, savedPercent: null })).toEqual({ kind: 'none' });
    expect(savingsOf({ incomeMinor: -100, savedMinor: -4_600, savedPercent: null })).toEqual({ kind: 'none' });
  });

  it('categories in the server`s order: bar relative to the largest, percent as sent, change against last year', () => {
    const rows = categoryRows(
      currency({
        categories: [
          { categoryId: 7, amountMinor: 800, percent: 61, prevAmountMinor: 1_000, count: 12 },
          { categoryId: 3, amountMinor: 400, percent: 30, prevAmountMinor: 0, count: 4 },
          { categoryId: 9, amountMinor: 2, percent: 0, prevAmountMinor: 2, count: 1 },
        ],
      }),
      true,
    );
    expect(rows.map((r) => [r.categoryId, r.width, r.percent, r.count])).toEqual([
      [7, 100, 61, 12],
      [3, 50, 30, 4],
      [9, 1, 0, 1],
    ]);
    expect(rows.map((r) => r.change)).toEqual([{ kind: 'down', percent: 20 }, { kind: 'new' }, { kind: 'same' }]);
  });

  it('last year recorded only in part: no category claims a change, or to be new', () => {
    const categories = [
      { categoryId: 7, amountMinor: 800, percent: 66, prevAmountMinor: 10, count: 12 },
      { categoryId: 3, amountMinor: 400, percent: 33, prevAmountMinor: 0, count: 4 },
    ];
    expect(categoryRows(currency({ categories }), false).map((r) => r.change)).toEqual([null, null]);
  });

  it('members: the share of the currency`s expense, floored; earning only — no share', () => {
    const rows = memberRows(
      currency({
        expenseMinor: 3_000,
        members: [
          { memberId: 2, expenseMinor: 2_000, incomeMinor: 9_000 },
          { memberId: 5, expenseMinor: 999, incomeMinor: 0 },
          { memberId: 4, expenseMinor: 1, incomeMinor: 0 },
          { memberId: 8, expenseMinor: 0, incomeMinor: 500 },
        ],
      }),
    );
    expect(rows.map((r) => [r.memberId, r.share, r.expense, r.income])).toEqual([
      [2, 66, 2_000n, 9_000n],
      [5, 33, 999n, 0n],
      [4, 0, 1n, 0n],
      [8, 0, 0n, 500n],
    ]);
  });
});

describe('year: the Home card`s season (household zone)', () => {
  it('15–31 December: the year that is ending; all of January: the one just finished; otherwise none', () => {
    expect(yearCardYear('2026-12-14')).toBeNull();
    expect(yearCardYear('2026-12-15')).toBe(2026);
    expect(yearCardYear('2026-12-31')).toBe(2026);
    expect(yearCardYear('2027-01-01')).toBe(2026);
    expect(yearCardYear('2027-01-31')).toBe(2026);
    expect(yearCardYear('2027-02-01')).toBeNull();
    expect(yearCardYear('2026-11-30')).toBeNull();
    expect(yearCardYear('2026-06-15')).toBeNull();
  });

  it('never a year the contract refuses: January 2000 offers nothing', () => {
    expect(yearCardYear('2000-01-10')).toBeNull();
    expect(yearCardYear('2001-01-10')).toBe(2000);
  });
});
