/**
 * The mock's "odatdagidan koʻp" (getUnusualSpending), budget suggestions and «Yil yakuni»
 * (getYearSummary) follow the contract: each rule as a pure function, and the endpoint over the seeded
 * household (shape, validation, roles). The Analytics tests rely on what the seed gives with this clock.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FetchLike } from './client';
import { createMockFetch, type MockOptions } from './mock';
import {
  baselineMonthsOf,
  budgetSuggestions,
  prevYearDay,
  roundUpTwoDigits,
  unusualSpending,
  YEAR_MAX_BIGGEST,
  YEAR_MAX_CATEGORIES,
  yearSummary,
  type SuggestExpense,
  type UnusualExpense,
  type YearRow,
} from './mockPlanning';
import type { components } from './schema';
import { makeCategory } from '../test/fixtures';

type S = components['schemas'];

const MONTH = '2026-11';
const [AUG, SEP, OCT] = ['2026-08', '2026-09', '2026-10'];
const BASELINE = [AUG, SEP, OCT];

const row = (month: string, categoryId: number | null, amountMinor: number, over: Partial<UnusualExpense> = {}): UnusualExpense => ({
  month,
  day: 10,
  currency: 'UZS',
  categoryId,
  amountMinor,
  secret: false,
  ...over,
});
/** The same amount in each of the three months before November. */
const everyMonth = (categoryId: number, amountMinor: number, over: Partial<UnusualExpense> = {}) => BASELINE.map((m) => row(m, categoryId, amountMinor, over));

describe('unusual spending: the rule', () => {
  it('the three months before, oldest first, across a year', () => {
    expect(baselineMonthsOf('2026-11')).toEqual(BASELINE);
    expect(baselineMonthsOf('2026-02')).toEqual(['2025-11', '2025-12', '2026-01']);
  });

  it('a category at least 30 % above usual: amount, usual, floored percent', () => {
    // Usual total 200 000 a month: the excess must be at least 10 000.
    const base = [...everyMonth(2, 100_000), ...everyMonth(1, 100_000), row(MONTH, 2, 100_000)];
    expect(unusualSpending([...base, row(MONTH, 1, 130_000)], MONTH, null)).toEqual([{ categoryId: 1, currency: 'UZS', amountMinor: 130_000, usualMinor: 100_000, percent: 30 }]);
    expect(unusualSpending([...base, row(MONTH, 1, 129_999)], MONTH, null)).toEqual([]);
    expect(unusualSpending([...base, row(MONTH, 1, 250_001)], MONTH, null)[0]!.percent).toBe(150);
  });

  it('the excess must be at least 5 % of the usual total of the currency', () => {
    // Usual total 1 100 000 a month: 5 % is 55 000.
    const base = [...everyMonth(2, 1_000_000), ...everyMonth(1, 100_000)];
    expect(unusualSpending([...base, row(MONTH, 1, 155_000)], MONTH, null).map((x) => x.categoryId)).toEqual([1]);
    expect(unusualSpending([...base, row(MONTH, 1, 154_999)], MONTH, null)).toEqual([]);
  });

  it('usual is the three months` sum ÷ 3, rounded half up', () => {
    const background = everyMonth(2, 10_000);
    const one = unusualSpending([...background, row(AUG, 1, 100_000), row(SEP, 1, 100_000), row(OCT, 1, 100_001), row(MONTH, 1, 200_000)], MONTH, null);
    expect(one[0]).toMatchObject({ usualMinor: 100_000, percent: 100 });
    const two = unusualSpending([...background, row(AUG, 1, 100_000), row(SEP, 1, 100_001), row(OCT, 1, 100_001), row(MONTH, 1, 200_000)], MONTH, null);
    expect(two[0]).toMatchObject({ usualMinor: 100_001, percent: 99 });
  });

  it('spending in at least two of the three months; a month without it still counts in the average', () => {
    const background = everyMonth(2, 10_000);
    expect(unusualSpending([...background, row(OCT, 1, 300_000), row(MONTH, 1, 500_000)], MONTH, null)).toEqual([]);
    expect(unusualSpending([...background, row(SEP, 1, 150_000), row(OCT, 1, 150_000), row(MONTH, 1, 500_000)], MONTH, null)).toEqual([
      { categoryId: 1, currency: 'UZS', amountMinor: 500_000, usualMinor: 100_000, percent: 400 },
    ]);
  });

  it('a currency is compared only when each of the three whole months has an expense in it', () => {
    const usd = (month: string, categoryId: number, amountMinor: number, day = 10) => row(month, categoryId, amountMinor, { currency: 'USD', day });
    // No dollar expense in August: dollars are not compared at all.
    expect(unusualSpending([usd(SEP, 1, 100), usd(OCT, 1, 100), usd(MONTH, 1, 1_000)], MONTH, null)).toEqual([]);
    // Days 1–5: August's dollar expense on the 20th is outside the compared days, but August is covered.
    const covered = [usd(AUG, 9, 50, 20), usd(SEP, 1, 300, 3), usd(OCT, 1, 300, 3), usd(MONTH, 1, 1_000, 4)];
    expect(unusualSpending(covered, MONTH, 5)).toEqual([{ categoryId: 1, currency: 'USD', amountMinor: 1_000, usualMinor: 200, percent: 400 }]);
  });

  it('the current month: only days 1–N of every month count', () => {
    const rows = [
      ...everyMonth(2, 10_000, { day: 2 }),
      ...everyMonth(1, 100_000, { day: 5 }),
      ...everyMonth(1, 900_000, { day: 20 }), // after day 10 in the earlier months: not compared
      row(MONTH, 1, 200_000, { day: 10 }),
      row(MONTH, 1, 5_000_000, { day: 11 }), // a dated-ahead expense after today: not compared
    ];
    expect(unusualSpending(rows, MONTH, 10)).toEqual([{ categoryId: 1, currency: 'UZS', amountMinor: 200_000, usualMinor: 100_000, percent: 100 }]);
  });

  it('the secret category is never returned, but it is part of the usual total', () => {
    const rows = [...everyMonth(1, 100_000), ...everyMonth(99, 100_000, { secret: true }), row(MONTH, 99, 900_000, { secret: true }), row(MONTH, 1, 120_000 + 10_000)];
    // Usual total 200 000 with the secret: 5 % is 10 000, the 30 000 excess is enough.
    expect(unusualSpending(rows, MONTH, null).map((x) => x.categoryId)).toEqual([1]);
    // Usual total 2 100 000 with a heavy secret: 5 % is 105 000, the excess is not.
    const heavy = [...everyMonth(1, 100_000), ...everyMonth(99, 2_000_000, { secret: true }), row(MONTH, 1, 130_000)];
    expect(unusualSpending(heavy, MONTH, null)).toEqual([]);
  });

  it('rows without a category and rows of other months are ignored', () => {
    const rows = [...everyMonth(1, 100_000), ...everyMonth(2, 100_000), row(AUG, null, 9_000_000), row(MONTH, null, 5_000_000), row('2026-07', 1, 9_000_000), row(MONTH, 1, 200_000)];
    expect(unusualSpending(rows, MONTH, null)).toEqual([{ categoryId: 1, currency: 'UZS', amountMinor: 200_000, usualMinor: 100_000, percent: 100 }]);
  });

  it('a category`s month is netted first: more refunded than spent counts as no spending', () => {
    const rows = [...everyMonth(2, 10_000), row(AUG, 1, 100_000), row(SEP, 1, 100_000), row(OCT, 1, 100_000), row(OCT, 1, -150_000), row(MONTH, 1, 200_000)];
    // October nets to −50 000 → 0: usual (100 000 + 100 000 + 0) ÷ 3 = 66 667.
    expect(unusualSpending(rows, MONTH, null)).toEqual([{ categoryId: 1, currency: 'UZS', amountMinor: 200_000, usualMinor: 66_667, percent: 199 }]);
  });

  it('at most five per currency; currency A–Z, then the largest excess (then the smaller category id)', () => {
    const rows: UnusualExpense[] = [];
    for (let id = 1; id <= 7; id++) {
      rows.push(...everyMonth(id, 100_000), row(MONTH, id, 200_000 + id * 10_000));
      rows.push(...everyMonth(id, 100, { currency: 'EUR' }), row(MONTH, id, id === 3 ? 300 : 200, { currency: 'EUR' }));
    }
    const items = unusualSpending(rows, MONTH, null);
    expect(items.map((x) => `${x.currency}:${x.categoryId}`)).toEqual(['EUR:3', 'EUR:1', 'EUR:2', 'EUR:4', 'EUR:5', 'UZS:7', 'UZS:6', 'UZS:5', 'UZS:4', 'UZS:3']);
  });
});

const NOW = new Date('2026-11-15T07:00:00Z');

describe('unusual spending: the endpoint', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  async function call<T>(fetch: FetchLike, path: string) {
    const res = await fetch(new Request(`http://app.test${path}`));
    return { status: res.status, body: (await res.json()) as T };
  }

  async function setup(options: MockOptions = {}) {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, ...options });
    const me = await call<{ households: { id: number }[] }>(fetch, '/api/v1/me');
    const base = `/api/v1/households/${me.body.households[0]!.id}`;
    return { fetch, base, get: <T = S['UnusualSpending']>(query: string) => call<T>(fetch, `${base}/analytics/unusual${query}`) };
  }

  it('the current month: days 1–15 against August–October; the seed`s household spent more on Uy-roʻzgʻor', async () => {
    const { fetch, base, get } = await setup();
    const { status, body } = await get('?month=2026-11');
    expect(status).toBe(200);
    expect(body).toMatchObject({ month: '2026-11', baselineMonths: ['2026-08', '2026-09', '2026-10'], throughDay: 15 });
    const categories = (await call<{ items: S['Category'][] }>(fetch, `${base}/categories`)).body.items;
    expect(body.items.map((x) => ({ ...x, name: categories.find((c) => c.id === x.categoryId)?.name }))).toEqual([
      { categoryId: expect.any(Number) as number, name: 'Uy-roʻzgʻor', currency: 'UZS', amountMinor: 75_300_000, usualMinor: 9_900_000, percent: 660 },
    ]);
  });

  it('a past month: whole months, `throughDay` null; October has nothing unusual', async () => {
    const { get } = await setup();
    expect((await get('?month=2026-10')).body).toEqual({ month: '2026-10', baselineMonths: ['2026-07', '2026-08', '2026-09'], throughDay: null, items: [] });
    const september = (await get('?month=2026-09')).body;
    expect(september.throughDay).toBeNull();
    expect(september.items).toHaveLength(2);
  });

  it('a future month is out of range; a malformed or missing month is invalid', async () => {
    const { get } = await setup();
    const fields = async (query: string) => {
      const r = await get<{ error: { code: string; details: { fields: Record<string, string> } } }>(query);
      return [r.status, r.body.error.code, r.body.error.details.fields];
    };
    expect(await fields('?month=2026-12')).toEqual([422, 'validation_failed', { month: 'out_of_range' }]);
    expect(await fields('?month=2026-13')).toEqual([422, 'validation_failed', { month: 'invalid' }]);
    expect(await fields('')).toEqual([422, 'validation_failed', { month: 'invalid' }]);
  });

  it('readers may ask, a child may not', async () => {
    expect((await (await setup({ role: 'viewer' })).get('?month=2026-11')).status).toBe(200);
    expect((await (await setup({ role: 'proxy' })).get('?month=2026-11')).status).toBe(200);
    expect((await (await setup({ role: 'child' })).get('?month=2026-11')).status).toBe(403);
  });
});

describe('budget suggestions: the rule', () => {
  const cats = [
    makeCategory({ id: 1, kind: 'expense', name: 'Oziq-ovqat' }),
    makeCategory({ id: 11, kind: 'expense', name: 'Bozor', parentId: 1 }),
    makeCategory({ id: 12, kind: 'expense', name: 'Eski', parentId: 1, archived: true }),
    makeCategory({ id: 2, kind: 'expense', name: 'Kafe' }),
    makeCategory({ id: 3, kind: 'expense', name: 'Jurnallar', archived: true }),
    makeCategory({ id: 4, kind: 'expense', name: 'Sirli xarajat', systemKey: 'secret', archived: true }),
  ];
  const ex = (month: string, categoryId: number | null, amountMinor: number, currency = 'UZS'): SuggestExpense => ({ month, currency, categoryId, amountMinor });
  /** The three months before November, oldest first. */
  const each = (categoryId: number | null, amounts: readonly [number, number, number], currency = 'UZS') => BASELINE.map((m, i) => ex(m, categoryId, amounts[i]!, currency));
  const run = (rows: SuggestExpense[], categories = cats) => budgetSuggestions(rows, BASELINE, categories);
  const keys = (items: S['BudgetSuggestion'][]) => items.map((x) => `${x.currency}:${x.categoryId ?? '-'}`);

  it('two significant digits, rounded up; below 100 unchanged', () => {
    const values = [0n, 99n, 100n, 101n, 994n, 999n, 1_001n, 274_533_333n, 280_000_000n, 10n ** 13n, 10n ** 13n + 1n];
    expect(values.map(roundUpTwoDigits)).toEqual([0n, 99n, 100n, 110n, 1_000n, 1_000n, 1_100n, 280_000_000n, 280_000_000n, 10n ** 13n, 11n * 10n ** 12n]);
  });

  it('an overall limit and the categories: the months, usual (÷ 3, half up) and the suggestion', () => {
    expect(run([...each(1, [100_000, 100_000, 100_001]), ...each(2, [50_000, 50_001, 50_001])])).toEqual([
      { categoryId: null, currency: 'UZS', monthsMinor: [150_000, 150_001, 150_002], usualMinor: 150_001, suggestedMinor: 160_000 },
      { categoryId: 1, currency: 'UZS', monthsMinor: [100_000, 100_000, 100_001], usualMinor: 100_000, suggestedMinor: 100_000 },
      { categoryId: 2, currency: 'UZS', monthsMinor: [50_000, 50_001, 50_001], usualMinor: 50_001, suggestedMinor: 51_000 },
    ]);
  });

  it('a category`s budget covers its subcategories, archived ones too; a subcategory is never an item', () => {
    const items = run([...each(2, [100_000, 100_000, 100_000]), ex(AUG, 11, 30_000), ex(SEP, 12, 30_000), ex(OCT, 1, 30_000)]);
    expect(keys(items)).toEqual(['UZS:-', 'UZS:2', 'UZS:1']);
    expect(items[2]).toMatchObject({ monthsMinor: [30_000, 30_000, 30_000], usualMinor: 30_000 });
  });

  it('"Sirli xarajat", archived categories and rows without a category count in the overall limit only', () => {
    const rows = [...each(2, [100_000, 100_000, 100_000]), ...each(4, [900_000, 900_000, 900_000]), ...each(3, [200_000, 200_000, 200_000]), ex(AUG, null, 50_000)];
    const items = run(rows);
    expect(keys(items)).toEqual(['UZS:-', 'UZS:2']);
    expect(items[0]!.monthsMinor).toEqual([1_250_000, 1_200_000, 1_200_000]);
  });

  it('a currency only when each of the three months has expense; a month netted to nothing does not count', () => {
    expect(run([ex(SEP, 2, 1_000, 'USD'), ex(OCT, 2, 1_000, 'USD')])).toEqual([]);
    expect(run([...each(2, [1_000, 1_000, 1_000], 'USD'), ex(AUG, 2, -1_000, 'USD')])).toEqual([]);
  });

  it('a month`s net refund is no spending: zero, never below', () => {
    const rows = [...each(2, [100_000, 100_000, 100_000]), ...each(1, [60_000, 60_000, 60_000]), ex(OCT, 1, -90_000)];
    expect(run(rows).find((x) => x.categoryId === 1)).toEqual({ categoryId: 1, currency: 'UZS', monthsMinor: [60_000, 60_000, 0], usualMinor: 40_000, suggestedMinor: 40_000 });
  });

  it('spending in at least two of the three months; the empty month still counts in the average', () => {
    const base = each(2, [100_000, 100_000, 100_000]);
    expect(keys(run([...base, ex(OCT, 1, 90_000)]))).toEqual(['UZS:-', 'UZS:2']);
    expect(run([...base, ex(SEP, 1, 45_000), ex(OCT, 1, 45_000)]).find((x) => x.categoryId === 1)).toMatchObject({ monthsMinor: [0, 45_000, 45_000], usualMinor: 30_000 });
  });

  it('a category`s three months are at least 3 % of the overall three months', () => {
    // Both overall sums are 1 000 000: 30 000 is exactly 3 %, 29 999 is not.
    expect(keys(run([...each(2, [323_334, 323_333, 323_333]), ...each(1, [10_000, 10_000, 10_000])]))).toEqual(['UZS:-', 'UZS:2', 'UZS:1']);
    expect(keys(run([...each(2, [323_335, 323_333, 323_333]), ...each(1, [10_000, 10_000, 9_999])]))).toEqual(['UZS:-', 'UZS:2']);
  });

  it('currency A–Z, the overall limit first, then the largest usual (then the smaller id); at most ten categories', () => {
    const many = Array.from({ length: 12 }, (_, i) => makeCategory({ id: 100 + i, kind: 'expense' }));
    // Usual 10 000 … 11 667 by i % 6: two categories share each value.
    const rows = [...many.flatMap((c, i) => each(c.id, [10_000 + (i % 6) * 1_000, 10_000, 10_000])), ...each(2, [5_000, 5_000, 5_000], 'EUR')];
    expect(keys(run(rows, [...cats, ...many]))).toEqual([
      'EUR:-', 'EUR:2', 'UZS:-', 'UZS:105', 'UZS:111', 'UZS:104', 'UZS:110', 'UZS:103', 'UZS:109', 'UZS:102', 'UZS:108', 'UZS:101', 'UZS:107',
    ]);
  });

  it('a suggestion above 10^13 is not returned and takes no place among the ten', () => {
    const many = Array.from({ length: 10 }, (_, i) => makeCategory({ id: 200 + i, kind: 'expense' }));
    const huge = 10_000_000_000_001; // usual 10^13 + 1 → 1.1 × 10^13
    const rows = [...each(2, [huge, huge, huge]), ...many.flatMap((c) => each(c.id, [500_000_000_000, 500_000_000_000, 500_000_000_000]))];
    // The overall limit (1.6 × 10^13) is over too.
    expect(keys(run(rows, [...cats, ...many]))).toEqual(many.map((c) => `UZS:${c.id}`));
  });

  it('rows of other months are ignored', () => {
    expect(keys(run([...each(2, [100_000, 100_000, 100_000]), ex('2026-07', 1, 9_000_000), ex(MONTH, 1, 9_000_000)]))).toEqual(['UZS:-', 'UZS:2']);
  });
});

describe('budget suggestions: the endpoint', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  async function setup(options: MockOptions = {}) {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, ...options });
    const get = async <T,>(path: string) => {
      const res = await fetch(new Request(`http://app.test${path}`));
      return { status: res.status, body: (await res.json()) as T };
    };
    const me = await get<{ households: { id: number }[] }>('/api/v1/me');
    const base = `/api/v1/households/${me.body.households[0]!.id}`;
    return { get, base };
  }

  it('the seeded household: August–October, the overall limit and seven categories — budgets already set included', async () => {
    const { get, base } = await setup();
    const { status, body } = await get<S['BudgetSuggestions']>(`${base}/budgets/suggestions`);
    expect(status).toBe(200);
    expect(body.baselineMonths).toEqual(BASELINE);
    const categories = (await get<{ items: S['Category'][] }>(`${base}/categories`)).body.items;
    const name = (id: number | null) => (id === null ? null : categories.find((c) => c.id === id)!.name);
    expect(body.items.map((x) => [x.currency, name(x.categoryId), x.suggestedMinor])).toEqual([
      ['UZS', null, 1_500_000_000],
      ['UZS', 'Oziq-ovqat', 620_000_000],
      ['UZS', 'Transport', 230_000_000],
      ['UZS', 'Kafe va restoran', 140_000_000],
      ['UZS', 'Salomatlik', 92_000_000],
      ['UZS', 'Kommunal', 82_000_000],
      ['UZS', 'Uy-roʻzgʻor', 65_000_000],
      ['UZS', 'Bolalar', 45_000_000],
    ]);
    expect(body.items[0]).toEqual({ categoryId: null, currency: 'UZS', monthsMinor: [2_019_900_000, 1_530_800_000, 809_700_000], usualMinor: 1_453_466_667, suggestedMinor: 1_500_000_000 });
    // The overall limit and three of these categories already have a budget: the server says so anyway.
    const budgets = (await get<{ items: S['Budget'][] }>(`${base}/budgets?month=2026-11`)).body.items;
    expect(budgets.map((b) => name(b.categoryId))).toEqual([null, 'Oziq-ovqat', 'Kafe va restoran', 'Uy-roʻzgʻor']);
  });

  it('like setting a budget: owner and adult; viewer, proxy and child get 403; another household 404', async () => {
    const status = async (options: MockOptions) => {
      const { get, base } = await setup(options);
      return (await get(`${base}/budgets/suggestions`)).status;
    };
    expect(await status({ role: 'adult' })).toBe(200);
    expect(await status({ role: 'viewer' })).toBe(403);
    expect(await status({ role: 'proxy' })).toBe(403);
    expect(await status({ role: 'child' })).toBe(403);
    const { get } = await setup();
    expect((await get('/api/v1/households/987654/budgets/suggestions')).status).toBe(404);
  });
});

// ── «Yil yakuni» ─────────────────────────────────────────────────────────────

let yearId = 1000;
/** One category amount (a transaction) on a local day; UZS expense in category 10 unless told otherwise. */
const yr = (day: string, amountMinor: number, over: Partial<YearRow> = {}): YearRow => ({
  id: yearId++,
  occurredAt: `${day}T07:00:00Z`,
  day,
  currency: 'UZS',
  kind: 'expense',
  categoryId: 10,
  topCategoryId: 10,
  secret: false,
  memberId: 1,
  amountMinor,
  note: '',
  ...over,
});

describe('year summary: the rule', () => {
  it('1 January → throughDate; last year the same days, 29 February → 28 February', () => {
    expect(prevYearDay('2026-12-20')).toBe('2025-12-20');
    expect(prevYearDay('2024-02-29')).toBe('2023-02-28');
    const rows = [
      yr('2024-01-01', 100),
      yr('2024-02-29', 200),
      yr('2024-03-01', 400), // after the last counted day
      yr('2023-02-28', 30),
      yr('2023-03-01', 50), // last year, but after its matching day
      yr('2023-12-31', 800),
      yr('2022-12-31', 70),
    ];
    const s = yearSummary(rows, 2024, '2024-02-29');
    expect(s).toMatchObject({ year: 2024, throughDate: '2024-02-29', complete: false, prevThroughDate: '2023-02-28', days: 60, entryDays: 2, transactionCount: 2 });
    expect(s.currencies[0]).toMatchObject({ expenseMinor: 300, prevExpenseMinor: 30 });
  });

  it('a finished year is complete: 365 or 366 days', () => {
    expect(yearSummary([yr('2025-06-01', 1)], 2025, '2025-12-31')).toMatchObject({ complete: true, days: 365, prevThroughDate: '2024-12-31' });
    expect(yearSummary([], 2024, '2024-12-31')).toMatchObject({ complete: true, days: 366, entryDays: 0, transactionCount: 0, currencies: [] });
  });

  it('twelve months, zero after the last day; income and expense apart; saved and its share', () => {
    const c = yearSummary([yr('2026-01-15', 1_000), yr('2026-03-02', 500), yr('2026-03-20', 3_000, { kind: 'income', categoryId: 20, topCategoryId: 20 })], 2026, '2026-03-31').currencies[0]!;
    expect(c.months).toHaveLength(12);
    expect(c.months.slice(0, 4)).toEqual([
      { month: '2026-01', expenseMinor: 1_000, incomeMinor: 0 },
      { month: '2026-02', expenseMinor: 0, incomeMinor: 0 },
      { month: '2026-03', expenseMinor: 500, incomeMinor: 3_000 },
      { month: '2026-04', expenseMinor: 0, incomeMinor: 0 },
    ]);
    expect(c).toMatchObject({ expenseMinor: 1_500, incomeMinor: 3_000, savedMinor: 1_500, savedPercent: 50 });
  });

  it('savedPercent is truncated toward zero; null without positive income', () => {
    const over = yearSummary([yr('2026-01-02', 350), yr('2026-01-03', 300, { kind: 'income' })], 2026, '2026-12-31').currencies[0]!;
    expect([over.savedMinor, over.savedPercent]).toEqual([-50, -16]);
    expect(yearSummary([yr('2026-01-02', 100), yr('2026-01-03', 300, { kind: 'income' })], 2026, '2026-12-31').currencies[0]!.savedPercent).toBe(66);
    expect(yearSummary([yr('2026-01-02', 350)], 2026, '2026-12-31').currencies[0]!.savedPercent).toBeNull();
  });

  it('categories roll up into the top-level one; percent truncated; count — transactions; last year never negative', () => {
    const rows = [
      yr('2026-02-01', 600, { categoryId: 11, topCategoryId: 10 }),
      yr('2026-02-02', 400),
      yr('2026-02-03', 200, { categoryId: 30, topCategoryId: 30 }),
      yr('2025-02-03', 500, { categoryId: 11, topCategoryId: 10 }),
      yr('2025-02-04', -80, { categoryId: 30, topCategoryId: 30 }), // a refund last year
    ];
    expect(yearSummary(rows, 2026, '2026-12-31').currencies[0]!.categories).toEqual([
      { categoryId: 10, amountMinor: 1_000, percent: 83, prevAmountMinor: 500, count: 2 },
      { categoryId: 30, amountMinor: 200, percent: 16, prevAmountMinor: 0, count: 1 },
    ]);
  });

  it('positive categories only; at most ten, the largest first, then the smaller id', () => {
    const rows = [
      ...Array.from({ length: 12 }, (_, i) => yr('2026-05-01', i < 4 ? 100 : 200, { categoryId: i + 1, topCategoryId: i + 1 })),
      yr('2026-05-02', 50, { categoryId: 99, topCategoryId: 99 }),
      yr('2026-05-03', -50, { categoryId: 99, topCategoryId: 99 }),
    ];
    const categories = yearSummary(rows, 2026, '2026-12-31').currencies[0]!.categories;
    expect(categories).toHaveLength(YEAR_MAX_CATEGORIES);
    expect(categories.map((c) => c.categoryId)).toEqual([5, 6, 7, 8, 9, 10, 11, 12, 1, 2]);
  });

  it('"Sirli xarajat": in the totals and its member`s figure, never a category nor a biggest expense', () => {
    const c = yearSummary([yr('2026-04-01', 9_000, { categoryId: 77, topCategoryId: 77, secret: true, memberId: 2 }), yr('2026-04-02', 100)], 2026, '2026-12-31').currencies[0]!;
    expect(c.expenseMinor).toBe(9_100);
    expect(c.categories.map((x) => [x.categoryId, x.percent])).toEqual([[10, 1]]);
    expect(c.biggest.map((x) => x.amountMinor)).toEqual([100]);
    expect(c.members).toEqual([
      { memberId: 2, expenseMinor: 9_000, incomeMinor: 0 },
      { memberId: 1, expenseMinor: 100, incomeMinor: 0 },
    ]);
  });

  it('biggest: at most five expenses, the largest first, then the earlier (time, then id); an empty note is null', () => {
    const rows = [
      yr('2026-03-01', 500, { id: 9, occurredAt: '2026-03-01T10:00:00Z', note: 'kechki' }),
      yr('2026-03-01', 500, { id: 8, occurredAt: '2026-03-01T10:00:00Z' }),
      yr('2026-02-01', 500, { id: 20 }),
      yr('2026-01-01', 700, { id: 3, categoryId: 11, topCategoryId: 10 }),
      yr('2026-01-02', 100, { id: 4 }),
      yr('2026-01-03', 200, { id: 5 }),
      yr('2026-01-04', 300, { id: 6 }),
      yr('2026-01-05', 9_999, { id: 7, kind: 'income' }),
    ];
    const biggest = yearSummary(rows, 2026, '2026-12-31').currencies[0]!.biggest;
    expect(biggest).toHaveLength(YEAR_MAX_BIGGEST);
    expect(biggest.map((x) => x.transactionId)).toEqual([3, 20, 8, 9, 6]);
    expect(biggest[0]).toEqual({ transactionId: 3, occurredAt: '2026-01-01T07:00:00Z', amountMinor: 700, categoryId: 11, memberId: 1, note: null });
    expect(biggest[3]!.note).toBe('kechki');
  });

  it('members: both zero left out; expense desc, then member id', () => {
    const rows = [
      yr('2026-01-01', 100, { memberId: 3 }),
      yr('2026-01-02', 100, { memberId: 2 }),
      yr('2026-01-03', 500, { memberId: 4, kind: 'income' }),
      yr('2026-01-04', 40, { memberId: 5 }),
      yr('2026-01-05', -40, { memberId: 5 }),
    ];
    expect(yearSummary(rows, 2026, '2026-12-31').currencies[0]!.members).toEqual([
      { memberId: 2, expenseMinor: 100, incomeMinor: 0 },
      { memberId: 3, expenseMinor: 100, incomeMinor: 0 },
      { memberId: 4, expenseMinor: 0, incomeMinor: 500 },
    ]);
  });

  it('a currency only with amounts in the period, A–Z; days with entries and transactions across currencies', () => {
    const rows = [yr('2026-01-01', 100, { currency: 'USD' }), yr('2026-01-01', 100), yr('2026-01-02', 100, { currency: 'EUR' }), yr('2025-05-05', 100, { currency: 'RUB' })];
    const s = yearSummary(rows, 2026, '2026-12-31');
    expect(s.currencies.map((c) => c.currency)).toEqual(['EUR', 'USD', 'UZS']);
    expect(s).toMatchObject({ entryDays: 2, transactionCount: 3 });
  });
});

describe('year summary: the endpoint', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-20T07:00:00Z') });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  async function call<T>(fetch: FetchLike, path: string) {
    const res = await fetch(new Request(`http://app.test${path}`));
    return { status: res.status, body: (await res.json()) as T };
  }

  async function setup(options: MockOptions = {}) {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, ...options });
    const me = await call<{ households: { id: number }[] }>(fetch, '/api/v1/me');
    const base = `/api/v1/households/${me.body.households[0]!.id}`;
    return { get: <T = S['YearSummary']>(query: string) => call<T>(fetch, `${base}/analytics/year${query}`) };
  }
  const uzsOf = (s: S['YearSummary']) => s.currencies.find((c) => c.currency === 'UZS')!;

  it('the current year up to today, against the same days of last year (with yearSeed, a full one)', async () => {
    const { status, body } = await (await setup({ yearSeed: true })).get('?year=2026');
    expect(status).toBe(200);
    expect(body).toMatchObject({ year: 2026, throughDate: '2026-12-20', complete: false, prevThroughDate: '2025-12-20', days: 354 });
    expect(body.currencies.map((c) => c.currency)).toEqual(['USD', 'UZS']);
    const uzs = uzsOf(body);
    expect(uzs.months).toHaveLength(12);
    // Last year's incomes are a tenth lower in the seed.
    expect(uzs.prevIncomeMinor).toBeGreaterThan(0);
    expect(uzs.incomeMinor).toBeGreaterThan(uzs.prevIncomeMinor);
    expect(uzs.categories.length).toBeGreaterThan(5);
    expect(uzs.biggest).toHaveLength(YEAR_MAX_BIGGEST);
    expect(body.entryDays).toBeGreaterThan(300);
    // Without the older history the year before is empty: nothing to compare with.
    const plain = uzsOf((await (await setup()).get('?year=2026')).body);
    expect([plain.prevExpenseMinor, plain.prevIncomeMinor]).toEqual([0, 0]);
  });

  it('last year is whole: every month has income, compared with an empty 2024', async () => {
    const { body } = await (await setup({ yearSeed: true })).get('?year=2025');
    expect(body).toMatchObject({ year: 2025, throughDate: '2025-12-31', complete: true, prevThroughDate: '2024-12-31', days: 365 });
    const uzs = uzsOf(body);
    expect(uzs.months.every((m) => m.incomeMinor > 0 && m.expenseMinor > 0)).toBe(true);
    expect([uzs.prevExpenseMinor, uzs.prevIncomeMinor]).toEqual([0, 0]);
  });

  it('the sealed secret expense counts in the totals only', async () => {
    const plain = uzsOf((await (await setup({ yearSeed: true })).get('?year=2026')).body);
    const sealed = uzsOf((await (await setup({ yearSeed: true, secretSeed: true })).get('?year=2026')).body);
    expect(sealed.expenseMinor - plain.expenseMinor).toBe(75_000_000);
    expect(sealed.categories.map((c) => [c.categoryId, c.amountMinor])).toEqual(plain.categories.map((c) => [c.categoryId, c.amountMinor]));
    expect(sealed.biggest.map((x) => [x.amountMinor, x.note])).toEqual(plain.biggest.map((x) => [x.amountMinor, x.note]));
    const spent = (c: S['YearCurrency']) => c.members.reduce((s, m) => s + m.expenseMinor, 0);
    expect(spent(sealed) - spent(plain)).toBe(75_000_000);
  });

  it('2000 is the first year; a future or earlier year is out of range; a malformed or missing one is invalid', async () => {
    const { get } = await setup();
    expect((await get('?year=2000')).body).toMatchObject({ year: 2000, complete: true, currencies: [] });
    const fields = async (query: string) => {
      const r = await get<{ error: { code: string; details: { fields: Record<string, string> } } }>(query);
      return [r.status, r.body.error.code, r.body.error.details.fields];
    };
    expect(await fields('?year=2027')).toEqual([422, 'validation_failed', { year: 'out_of_range' }]);
    expect(await fields('?year=1999')).toEqual([422, 'validation_failed', { year: 'out_of_range' }]);
    expect(await fields('?year=abc')).toEqual([422, 'validation_failed', { year: 'invalid' }]);
    expect(await fields('?year=2026.5')).toEqual([422, 'validation_failed', { year: 'invalid' }]);
    expect(await fields('')).toEqual([422, 'validation_failed', { year: 'invalid' }]);
  });

  it('readers may ask, a child may not', async () => {
    expect((await (await setup({ role: 'viewer' })).get('?year=2026')).status).toBe(200);
    expect((await (await setup({ role: 'proxy' })).get('?year=2026')).status).toBe(200);
    expect((await (await setup({ role: 'child' })).get('?year=2026')).status).toBe(403);
  });
});
