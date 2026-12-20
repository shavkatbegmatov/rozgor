/**
 * The mock's «Oila boyligi» (getNetWorth) follows the contract: the rule as a pure function over rows,
 * and the endpoint over the seeded household (points in the household's zone, future-dated entries,
 * external debts only, rates, validation, roles).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FetchLike } from './client';
import { createMockFetch, type MockOptions } from './mock';
import { netWorth, orderNetWorthCurrencies, parseNetWorthMonths, type NetWorthInput, type NetWorthRow } from './mockNetWorth';
import type { components } from './schema';

type S = components['schemas'];

const row = (day: string, amountMinor: number, over: Partial<NetWorthRow> = {}): NetWorthRow => ({ day, currency: 'UZS', part: 'cash', amountMinor, ...over });
const noRates: NetWorthInput['ratesOn'] = () => null;
const run = (rows: NetWorthRow[], today: string, months: number, ratesOn = noRates) => netWorth({ rows, today, months, ratesOn });
const net = (nw: S['NetWorth'], currency = 'UZS') => nw.months.map((m) => m.positions.find((p) => p.currency === currency)?.netMinor);

describe('net worth: the rule', () => {
  it('?months=: absent — 12; 1–24; not an integer — invalid (an empty one too), out of range — out_of_range', () => {
    expect(parseNetWorthMonths(null)).toBe(12);
    expect(parseNetWorthMonths('1')).toBe(1);
    expect(parseNetWorthMonths('24')).toBe(24);
    expect(parseNetWorthMonths('+6')).toBe(6); // as Go's Atoi reads it
    expect(parseNetWorthMonths('06')).toBe(6);
    for (const bad of ['', 'abc', '6.5', '1e1', ' 6', '6 ', '0x10', '99999999999999999999']) expect(parseNetWorthMonths(bad)).toBe('invalid');
    for (const far of ['0', '25', '-1', '9223372036854775807']) expect(parseNetWorthMonths(far)).toBe('out_of_range');
  });

  it('a point per month, oldest first: past months at their last day, the current one today', () => {
    const nw = run([row('2026-01-01', 100)], '2026-03-15', 3);
    expect(nw.asOf).toBe('2026-03-15');
    expect(nw.months.map((m) => [m.month, m.date, m.complete])).toEqual([
      ['2026-01', '2026-01-31', true],
      ['2026-02', '2026-02-28', true],
      ['2026-03', '2026-03-15', false],
    ]);
    // Across a year, and 29 February.
    expect(run([], '2026-01-10', 3).months.map((m) => m.date)).toEqual(['2025-11-30', '2025-12-31', '2026-01-10']);
    expect(run([], '2024-03-01', 2).months.map((m) => m.date)).toEqual(['2024-02-29', '2024-03-01']);
    expect(run([], '2026-03-15', 1).months.map((m) => [m.month, m.complete])).toEqual([['2026-03', false]]);
  });

  it('a running total: history before the window counts, the last day of a month is in it, entries after today are in no point', () => {
    const rows = [row('2020-05-05', 1_000), row('2026-01-31', 10), row('2026-02-01', 200), row('2026-03-15', 3_000), row('2026-03-16', 40_000), row('2027-01-01', 500_000)];
    expect(net(run(rows, '2026-03-15', 3))).toEqual([1_010, 1_210, 4_210]);
  });

  it('per account type and debt direction: net = accounts + receivable − payable', () => {
    const rows = [
      row('2026-02-01', 500, { part: 'cash' }),
      row('2026-02-01', 2_000, { part: 'card' }),
      row('2026-02-01', 7_000, { part: 'deposit' }),
      row('2026-02-01', -50, { part: 'ewallet' }),
      row('2026-02-01', 40, { part: 'other' }),
      // Lent 300 (an account paid it out), borrowed 1 000 (an account received it), then 400 repaid.
      row('2026-02-10', -300, { part: 'card' }),
      row('2026-02-10', 300, { part: 'receivable' }),
      row('2026-02-11', 1_000, { part: 'cash' }),
      row('2026-02-11', 1_000, { part: 'payable' }),
      row('2026-02-20', -400, { part: 'cash' }),
      row('2026-02-20', -400, { part: 'payable' }),
    ];
    const [p] = run(rows, '2026-02-28', 1).months[0]!.positions;
    expect(p).toEqual({
      currency: 'UZS',
      netMinor: 9_490,
      accountsMinor: 9_790,
      receivableMinor: 300,
      payableMinor: 600,
      byType: { cash: 1_100, card: 1_700, deposit: 7_000, ewallet: -50, other: 40 },
    });
    // Lending and being repaid move money, not the net.
    expect(p!.netMinor).toBe(p!.accountsMinor + p!.receivableMinor - p!.payableMinor);
  });

  it('currencies: soʻm first, then A–Z; a currency at zero at every point is left out, one at zero at some is listed with zeros', () => {
    expect(orderNetWorthCurrencies(['USD', 'EUR', 'UZS', 'AED', 'USD'])).toEqual(['UZS', 'AED', 'EUR', 'USD']);
    const rows = [
      row('2026-01-05', 100, { currency: 'USD' }),
      row('2026-01-05', 5, { currency: 'EUR' }),
      row('2026-01-20', -5, { currency: 'EUR' }), // back to zero before January's end: never non-zero at a point
      row('2026-02-05', -100, { currency: 'USD' }), // zero from February on
      row('2026-01-05', 7, { currency: 'AED', part: 'cash' }),
      row('2026-01-05', -7, { currency: 'AED', part: 'card' }), // nets to zero but the parts do not
      row('2026-03-01', 1, { currency: 'UZS' }),
    ];
    const nw = run(rows, '2026-03-15', 3);
    expect(nw.currencies).toEqual(['UZS', 'AED', 'USD']);
    for (const m of nw.months) expect(m.positions.map((p) => p.currency)).toEqual(['UZS', 'AED', 'USD']);
    expect(net(nw, 'USD')).toEqual([100, 0, 0]);
    expect(net(nw, 'UZS')).toEqual([0, 0, 1]);
    expect(nw.months[0]!.positions[1]).toMatchObject({ netMinor: 0, accountsMinor: 0, byType: { cash: 7, card: -7 } });
    expect(run([], '2026-03-15', 3)).toMatchObject({ currencies: [], months: [{ positions: [] }, { positions: [] }, { positions: [] }] });
  });

  it('rates: the latest day not after the point, for the non-zero currencies other than soʻm that have one', () => {
    const rows = [row('2026-01-05', 100, { currency: 'USD' }), row('2026-02-05', -100, { currency: 'USD' }), row('2026-01-05', 10, { currency: 'EUR' }), row('2026-01-05', 1_000)];
    const ratesOn: NetWorthInput['ratesOn'] = (day) => (day < '2026-01-15' ? null : { date: day > '2026-03-14' ? '2026-03-14' : day, rates: { USD: '12000.00', UZS: '1', GBP: '16000' } });
    const nw = run(rows, '2026-03-15', 3, ratesOn);
    expect(nw.months.map((m) => [m.date, m.ratesDate, m.rates])).toEqual([
      ['2026-01-31', '2026-01-31', { USD: '12000.00' }], // EUR has no rate; UZS never; GBP is not held
      ['2026-02-28', '2026-02-28', {}], // USD is zero here
      ['2026-03-15', '2026-03-14', {}],
    ]);
    expect(run(rows, '2026-03-15', 3).months.every((m) => m.ratesDate === null && Object.keys(m.rates).length === 0)).toBe(true);
  });
});

// ── The endpoint ──────────────────────────────────────────────────────────────

const NOW = new Date('2026-12-20T07:00:00Z'); // 12:00 in Tashkent

describe('net worth: the endpoint', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  async function call<T>(fetch: FetchLike, method: string, path: string, body?: unknown) {
    const res = await fetch(new Request(`http://app.test${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body) }));
    return { status: res.status, body: (res.status === 204 ? null : await res.json()) as T };
  }

  async function setup(options: MockOptions = {}) {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, ...options });
    const me = await call<{ households: { id: number }[] }>(fetch, 'GET', '/api/v1/me');
    const base = `/api/v1/households/${me.body.households[0]!.id}`;
    const get = (query = '') => call<S['NetWorth']>(fetch, 'GET', `${base}/analytics/net-worth${query}`);
    const post = <T = Record<string, unknown>,>(path: string, body: unknown) => call<T>(fetch, 'POST', `${base}${path}`, body);
    const list = async <T,>(path: string) => (await call<{ items: T[] }>(fetch, 'GET', `${base}${path}`)).body.items;
    const categories = (await list<S['Category']>('/categories')).filter((c) => !c.archived && c.systemKey !== 'secret');
    const category = (kind: S['CategoryKind']) => categories.find((c) => c.kind === kind)!.id;
    return { fetch, base, get, post, list, category };
  }

  const at = (nw: S['NetWorth'], month: string, currency = 'UZS') => nw.months.find((m) => m.month === month)!.positions.find((p) => p.currency === currency)!;

  it('12 months by default, today the last; the current point is every account and external debt as it stands', async () => {
    const { get, list } = await setup();
    const { status, body } = await get();
    expect(status).toBe(200);
    expect(body.asOf).toBe('2026-12-20');
    expect(body.currencies).toEqual(['UZS', 'USD']);
    expect(body.months.map((m) => m.month)).toEqual(Array.from({ length: 12 }, (_, i) => `2026-${String(i + 1).padStart(2, '0')}`));
    expect(body.months.at(-1)).toMatchObject({ date: '2026-12-20', complete: false });
    expect(body.months.at(-2)).toMatchObject({ date: '2026-11-30', complete: true });

    // Accounts: every one, the archived Visa included, per currency.
    const accounts = await list<S['Account']>('/accounts?includeArchived=true');
    const now = body.months.at(-1)!;
    for (const p of now.positions) {
      expect(p.accountsMinor).toBe(accounts.filter((a) => a.currency === p.currency).reduce((s, a) => s + a.balanceMinor, 0));
      expect(Object.values(p.byType).reduce((s, v) => s + v, 0)).toBe(p.accountsMinor);
      expect(p.netMinor).toBe(p.accountsMinor + p.receivableMinor - p.payableMinor);
    }
    expect(at(body, '2026-12', 'USD').byType.card).toBe(3_550); // the archived Visa
    // External debts only: Aziz owes 1 500 000 soʻm and Sherzod 300 $; we owe the shop 270 000 and
    // the bank 13 550 000. Jasur's and Onam's (internal) are not counted.
    expect(now.positions.map((p) => [p.currency, p.receivableMinor, p.payableMinor])).toEqual([
      ['UZS', 150_000_000, 1_382_000_000],
      ['USD', 30_000, 0],
    ]);
  });

  it('?months= — 1 to 24; the rest is a validation error', async () => {
    const { get } = await setup();
    expect((await get('?months=1')).body.months.map((m) => m.month)).toEqual(['2026-12']);
    const long = (await get('?months=24')).body;
    expect(long.months).toHaveLength(24);
    expect(long.months[0]).toMatchObject({ month: '2025-01', date: '2025-01-31', complete: true });
    for (const [query, reason] of [
      ['?months=0', 'out_of_range'],
      ['?months=25', 'out_of_range'],
      ['?months=-3', 'out_of_range'],
      ['?months=', 'invalid'],
      ['?months=six', 'invalid'],
      ['?months=6.5', 'invalid'],
    ] as const) {
      const { status, body } = await get(query);
      expect(status, query).toBe(422);
      expect(body, query).toMatchObject({ error: { code: 'validation_failed', details: { fields: { months: reason } } } });
    }
  });

  it('a month ends at midnight in the household’s zone, not UTC; a future-dated entry is in no point', async () => {
    const { get, post, list, category } = await setup();
    const wallet = (await post<S['Account']>('/accounts', { name: 'Click', type: 'ewallet', currency: 'UZS' })).body;
    const before = (await get()).body;
    const income = (amountMinor: number, occurredAt: string) => post('/transactions', { type: 'income', amountMinor, accountId: wallet.id, categoryId: category('income'), occurredAt });
    // 23:59 on 30 November in Tashkent (18:59 UTC) — November; 00:30 on 1 December (19:30 UTC the day
    // before) — December; 07:00 tomorrow (02:00 UTC) — after today.
    expect((await income(1_000, '2026-11-30T18:59:00Z')).status).toBe(201);
    expect((await income(20_000, '2026-11-30T19:30:00Z')).status).toBe(201);
    expect((await income(300_000, '2026-12-21T02:00:00Z')).status).toBe(201);
    const after = (await get()).body;
    expect(at(after, '2026-10').netMinor).toBe(at(before, '2026-10').netMinor);
    expect(at(after, '2026-11').netMinor - at(before, '2026-11').netMinor).toBe(1_000);
    expect(at(after, '2026-11').byType.ewallet).toBe(1_000);
    expect(at(after, '2026-12').netMinor - at(before, '2026-12').netMinor).toBe(21_000);
    // The accounts list counts the future-dated income; today's point does not.
    const balance = (await list<S['Account']>('/accounts')).find((a) => a.id === wallet.id)!.balanceMinor;
    expect(balance).toBe(321_000);
    expect(at(after, '2026-12').byType.ewallet).toBe(21_000);
  });

  it('lending moves money into what is owed to us and leaves the net as it was', async () => {
    const { get, post, list } = await setup();
    const before = at((await get()).body, '2026-12');
    const cash = (await list<S['Account']>('/accounts')).find((a) => a.currency === 'UZS' && a.type === 'cash')!;
    const friend = (await post<S['Counterparty']>('/counterparties', { name: 'Nodir', kind: 'person' })).body;
    const debt = await post<S['Debt']>('/debts', {
      kind: 'external',
      direction: 'lent',
      counterpartyId: friend.id,
      currency: 'UZS',
      initial: { amountMinor: 50_000_000, accountId: cash.id, occurredAt: '2026-12-19T09:00:00Z' },
    });
    expect(debt.status).toBe(201);
    const after = at((await get()).body, '2026-12');
    expect(after.receivableMinor - before.receivableMinor).toBe(50_000_000);
    expect(after.accountsMinor - before.accountsMinor).toBe(-50_000_000);
    expect(after.netMinor).toBe(before.netMinor);
  });

  it('rates of each point’s day (the latest published not after it); none at all — null and {}', async () => {
    const seeded = (await (await setup()).get('?months=3')).body;
    expect(seeded.months.map((m) => [m.date, m.ratesDate, Object.keys(m.rates)])).toEqual([
      ['2026-10-31', '2026-10-31', []], // no dollars yet at the end of October: no rate for them
      ['2026-11-30', '2026-11-30', ['USD']],
      ['2026-12-20', '2026-12-19', ['USD']], // today's are not out yet
    ]);
    expect(seeded.months[1]!.rates.USD).toMatch(/^\d+\.\d+$/);
    const none = (await (await setup({ rates: 'none' })).get('?months=3')).body;
    expect(none.months.map((m) => [m.ratesDate, m.rates])).toEqual([
      [null, {}],
      [null, {}],
      [null, {}],
    ]);
  });

  it('any role that reads the ledger; a child gets 403, another household 404', async () => {
    for (const role of ['adult', 'proxy', 'viewer'] as const) expect((await (await setup({ role })).get()).status, role).toBe(200);
    expect((await (await setup({ role: 'child' })).get()).status).toBe(403);
    const { fetch } = await setup();
    expect((await call(fetch, 'GET', '/api/v1/households/987654/analytics/net-worth')).status).toBe(404);
  });
});
