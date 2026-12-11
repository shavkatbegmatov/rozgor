/**
 * The mock's "odatdagidan koʻp" (getUnusualSpending) follows the contract: the rule itself as a pure
 * function, and the endpoint over the seeded household (shape, validation, roles). The Analytics tests
 * rely on what the seed gives with this clock.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FetchLike } from './client';
import { createMockFetch, type MockOptions } from './mock';
import { baselineMonthsOf, unusualSpending, type UnusualExpense } from './mockPlanning';
import type { components } from './schema';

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
