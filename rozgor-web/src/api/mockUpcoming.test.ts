/**
 * The mock's «Yaqin toʻlovlar» (listUpcomingPayments) follows the contract: the rule as a pure function
 * over rows — each source, the order, the cap and the totals — and the endpoint over the seeded
 * household (the sources of the other mocks, validation, roles).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FetchLike } from './client';
import { createMockFetch, type MockOptions } from './mock';
import {
  monthsOf,
  parseUpcomingDays,
  upcomingPayments,
  type UpcomingDebt,
  type UpcomingDebtMove,
  type UpcomingGap,
  type UpcomingGapRound,
  type UpcomingInput,
  type UpcomingPocket,
  type UpcomingRule,
  type UpcomingService,
} from './mockUpcoming';
import type { components } from './schema';

type S = components['schemas'];

const TODAY = '2026-11-15';
const US = 1;
const run = (over: Partial<UpcomingInput>, days = 30, today = TODAY) =>
  upcomingPayments({ today, days, householdId: US, gapRows: true, rules: [], services: [], debts: [], debtMoves: [], pocket: [], gaps: [], ...over });
/** The rows as [dueOn, kind, id, direction, count, amount] — what each test checks. */
const rows = (r: S['UpcomingPayments']) => r.items.map((i) => [i.dueOn, i.kind, i.id, i.direction, i.count, i.amountMinor]);

const rule = (over: Partial<UpcomingRule> = {}): UpcomingRule => ({
  id: 10,
  title: 'Internet',
  kind: 'expense',
  currency: 'UZS',
  amountMinor: 1_000,
  frequency: 'monthly',
  dayOfMonth: 20,
  nextDueOn: '2026-11-20',
  utilityServiceId: null,
  paused: false,
  archived: false,
  lastPaymentMinor: null,
  ...over,
});
const service = (over: Partial<UpcomingService> = {}): UpcomingService => ({
  id: 20,
  name: 'Suv',
  propertyName: 'Uyimiz',
  currency: 'UZS',
  billingDay: 18,
  active: true,
  openMonths: new Set(['2026-11', '2026-12']),
  lastBillMinor: 3_000,
  ...over,
});
const debt = (over: Partial<UpcomingDebt> = {}): UpcomingDebt => ({
  id: 30,
  kind: 'external',
  direction: 'borrowed',
  currency: 'UZS',
  title: 'Kredit',
  openedOn: '2026-08-01',
  dueOn: null,
  planAmountMinor: 100,
  planDay: 10,
  closed: false,
  balanceMinor: 1_000,
  counterparty: 'Bank',
  ...over,
});
const move = (day: string, deltaMinor: number, debtId = 30): UpcomingDebtMove => ({ debtId, day, deltaMinor });
const pocket = (over: Partial<UpcomingPocket> = {}): UpcomingPocket => ({
  id: 40,
  currency: 'UZS',
  amountMinor: 500,
  frequency: 'weekly',
  dayOfMonth: null,
  nextDueOn: '2026-11-15',
  endsOn: null,
  paused: false,
  archived: false,
  childName: 'Sardor',
  payable: true,
  ...over,
});
const round = (n: number, dueOn: string, recipientHouseholdId: number, payments: UpcomingGapRound['payments'] = []): UpcomingGapRound => ({
  round: n,
  dueOn,
  recipientHouseholdId,
  recipientLabel: recipientHouseholdId === US ? 'Biz' : `Xonadon ${recipientHouseholdId}`,
  payers: 2,
  payments,
});
const gap = (rounds: UpcomingGapRound[], over: Partial<UpcomingGap> = {}): UpcomingGap => ({
  id: 50,
  circleId: 5,
  title: 'Gap',
  currency: 'UZS',
  contributionMinor: 700,
  rounds,
  ...over,
});

describe('upcoming payments: the rule', () => {
  it('?days=: absent — 30; 1–62; not an integer — invalid (an empty one too), out of range — out_of_range', () => {
    expect(parseUpcomingDays(null)).toBe(30);
    expect(parseUpcomingDays('1')).toBe(1);
    expect(parseUpcomingDays('62')).toBe(62);
    expect(parseUpcomingDays('+7')).toBe(7); // as Go's Atoi reads it
    for (const bad of ['', 'abc', '7.5', '1e1', ' 7', '0x10', '99999999999999999999']) expect(parseUpcomingDays(bad)).toBe('invalid');
    for (const far of ['0', '63', '-1', '9223372036854775807']) expect(parseUpcomingDays(far)).toBe('out_of_range');
  });

  it('the window: today through today + days − 1; the months it touches', () => {
    const r = run({}, 7);
    expect([r.today, r.through, r.days, r.items, r.more, r.currencies]).toEqual([TODAY, '2026-11-21', 7, [], 0, []]);
    expect(run({}, 1).through).toBe(TODAY);
    expect(monthsOf('2026-11-15', '2027-01-14')).toEqual(['2026-11', '2026-12', '2027-01']);
    expect(monthsOf('2026-11-15', '2026-11-15')).toEqual(['2026-11']);
  });

  describe('recurring', () => {
    it('dates before today collapse into one overdue row (the oldest, how many); each later date its own row', () => {
      const weekly = rule({ frequency: 'weekly', dayOfMonth: null, nextDueOn: '2026-11-01' });
      expect(rows(run({ rules: [weekly] }, 14))).toEqual([
        ['2026-11-01', 'recurring', 10, 'out', 2, 1_000],
        ['2026-11-15', 'recurring', 10, 'out', 1, 1_000],
        ['2026-11-22', 'recurring', 10, 'out', 1, 1_000],
      ]);
      const r = run({ rules: [weekly] }, 14);
      expect(r.items.map((i) => i.overdue)).toEqual([true, false, false]);
      // Overdue rows count every due date they stand for in the totals.
      expect(r.currencies).toEqual([{ currency: 'UZS', outMinor: 4_000, inMinor: 0, transferMinor: 0, unknownCount: 0 }]);
    });

    it('monthly from nextDueOn, its day kept; past `through` — nothing', () => {
      expect(rows(run({ rules: [rule()] }, 60))).toEqual([
        ['2026-11-20', 'recurring', 10, 'out', 1, 1_000],
        ['2026-12-20', 'recurring', 10, 'out', 1, 1_000],
      ]);
      expect(run({ rules: [rule({ nextDueOn: '2026-12-20' })] }, 30).items).toEqual([]);
    });

    it('income comes in; the amount is the rule’s, else its last payment’s, else unknown', () => {
      const r = run({
        rules: [
          rule({ id: 1, kind: 'income', amountMinor: null, lastPaymentMinor: 9_000 }),
          rule({ id: 2, amountMinor: null, lastPaymentMinor: 2_500 }),
          rule({ id: 3, amountMinor: null }),
          rule({ id: 4, amountMinor: 700, lastPaymentMinor: 2_500 }),
        ],
      });
      expect(rows(r)).toEqual([
        ['2026-11-20', 'recurring', 1, 'in', 1, 9_000],
        ['2026-11-20', 'recurring', 2, 'out', 1, 2_500],
        ['2026-11-20', 'recurring', 3, 'out', 1, null],
        ['2026-11-20', 'recurring', 4, 'out', 1, 700],
      ]);
      expect(r.currencies).toEqual([{ currency: 'UZS', outMinor: 3_200, inMinor: 9_000, transferMinor: 0, unknownCount: 1 }]);
      expect(r.items[0]).toMatchObject({ title: 'Internet', detail: null, circleId: null, round: null });
    });

    it('paused and archived rules are left out', () => {
      expect(run({ rules: [rule({ paused: true }), rule({ id: 11, archived: true })] }).items).toEqual([]);
    });
  });

  describe('utility', () => {
    it('one row per open bill month in the window, on its billing day; this month’s past day is overdue', () => {
      const r = run({ services: [service({ billingDay: 5 })] }, 30);
      expect(rows(r)).toEqual([
        ['2026-11-05', 'utility', 20, 'out', 1, 3_000],
        ['2026-12-05', 'utility', 20, 'out', 1, 3_000],
      ]);
      expect(r.items[0]).toMatchObject({ overdue: true, title: 'Suv', detail: 'Uyimiz' });
    });

    it('a paid month, a day after `through`, no billing day, an archived service — no row; amount unknown without a bill', () => {
      expect(rows(run({ services: [service({ openMonths: new Set(['2026-12']) })] }, 30))).toEqual([]);
      expect(rows(run({ services: [service({ billingDay: 16 })] }, 30))).toEqual([['2026-11-16', 'utility', 20, 'out', 1, 3_000]]);
      expect(run({ services: [service({ billingDay: null })] }).items).toEqual([]);
      expect(run({ services: [service({ active: false })] }).items).toEqual([]);
      expect(run({ services: [service({ lastBillMinor: null })] }, 7).items.map((i) => i.amountMinor)).toEqual([null]);
    });

    it('an active expense rule linked to the service stands for it; a paused one or an income one does not', () => {
      const linked = (over: Partial<UpcomingRule>) => run({ services: [service()], rules: [rule({ utilityServiceId: 20, ...over })] }, 7);
      expect(rows(linked({}))).toEqual([['2026-11-20', 'recurring', 10, 'out', 1, 1_000]]);
      expect(rows(linked({ paused: true }))).toEqual([['2026-11-18', 'utility', 20, 'out', 1, 3_000]]);
      expect(rows(linked({ kind: 'income' })).map((r) => r[1])).toEqual(['utility', 'recurring']);
    });
  });

  describe('debt', () => {
    // Plan dates: the 10th of each month after 1 August — 10 Aug, 10 Sep, 10 Oct, 10 Nov, 10 Dec …
    it('a plan: F is the last plan date before today; what was repaid since the plan day before F covers the oldest first', () => {
      // Nothing repaid: 10 Nov is overdue (count 1, never more), then 10 Dec; the months before F are not looked at.
      expect(rows(run({ debts: [debt()] }, 30))).toEqual([
        ['2026-11-10', 'debt', 30, 'out', 1, 100],
        ['2026-12-10', 'debt', 30, 'out', 1, 100],
      ]);
      // 150 repaid after 10 Oct (one of them dated ahead): 10 Nov covered, 10 Dec half.
      const moves = [move('2026-10-10', -40), move('2026-10-11', -100), move('2026-11-30', -50), move('2026-10-12', 300)];
      expect(rows(run({ debts: [debt({ balanceMinor: 850 })], debtMoves: moves }, 30))).toEqual([['2026-12-10', 'debt', 30, 'out', 1, 50]]);
      // Another debt's repayment does not count.
      expect(rows(run({ debts: [debt()], debtMoves: [move('2026-11-01', -100, 31)] }, 30)).map((r) => r[5])).toEqual([100, 100]);
    });

    it('a plan stops where the balance ends: the last date asks only what is left', () => {
      expect(rows(run({ debts: [debt({ balanceMinor: 130 })] }, 60))).toEqual([
        ['2026-11-10', 'debt', 30, 'out', 1, 100],
        ['2026-12-10', 'debt', 30, 'out', 1, 30],
      ]);
    });

    it('a plan date today is not before today: F is the month before; with no date before today, F is the first one', () => {
      const today = run({ debts: [debt()] }, 7, '2026-11-10');
      expect(rows(today)).toEqual([
        ['2026-10-10', 'debt', 30, 'out', 1, 100],
        ['2026-11-10', 'debt', 30, 'out', 1, 100],
      ]);
      // Opened on the plan day: plan dates are strictly after it.
      expect(run({ debts: [debt({ openedOn: '2026-11-10' })] }, 30, '2026-11-10').items).toEqual([]);
      expect(rows(run({ debts: [debt({ openedOn: '2026-11-10' })] }, 31, '2026-11-10'))).toEqual([['2026-12-10', 'debt', 30, 'out', 1, 100]]);
      expect(rows(run({ debts: [debt({ openedOn: '2026-11-09' })] }, 7, '2026-11-10'))).toEqual([['2026-11-10', 'debt', 30, 'out', 1, 100]]);
    });

    it('without a plan: the due date within the window, the whole balance; lent comes in; the due date of a plan debt is no row', () => {
      const plain = debt({ planAmountMinor: null, planDay: null, dueOn: '2026-11-01', direction: 'lent', title: '', counterparty: 'Aziz' });
      expect(rows(run({ debts: [plain] }))).toEqual([['2026-11-01', 'debt', 30, 'in', 1, 1_000]]);
      expect(run({ debts: [plain] }).items[0]).toMatchObject({ title: 'Aziz', detail: null, overdue: true });
      expect(run({ debts: [{ ...plain, dueOn: '2026-12-15' }] }).items).toEqual([]);
      expect(rows(run({ debts: [debt({ dueOn: '2026-11-16' })] }, 7))).toEqual([['2026-11-10', 'debt', 30, 'out', 1, 100]]);
    });

    it('closed, settled, internal or with neither plan nor due date — no row', () => {
      expect(run({ debts: [debt({ closed: true })] }).items).toEqual([]);
      expect(run({ debts: [debt({ balanceMinor: 0 })] }).items).toEqual([]);
      expect(run({ debts: [debt({ kind: 'internal', direction: null })] }).items).toEqual([]);
      expect(run({ debts: [debt({ planAmountMinor: null, planDay: null })] }).items).toEqual([]);
    });
  });

  describe('pocket money', () => {
    it('like a rule: overdue dates collapse, then each date; a transfer within the household; up to its end', () => {
      const r = run({ pocket: [pocket({ nextDueOn: '2026-11-08', endsOn: '2026-11-29' })] }, 30);
      expect(rows(r)).toEqual([
        ['2026-11-08', 'pocket', 40, 'transfer', 1, 500],
        ['2026-11-15', 'pocket', 40, 'transfer', 1, 500],
        ['2026-11-22', 'pocket', 40, 'transfer', 1, 500],
        ['2026-11-29', 'pocket', 40, 'transfer', 1, 500],
      ]);
      expect(r.items[0]).toMatchObject({ title: 'Sardor', overdue: true });
      expect(r.currencies[0]).toMatchObject({ outMinor: 0, transferMinor: 2_000 });
    });

    it('paused, archived, ended or not payable — no row', () => {
      for (const over of [{ paused: true }, { archived: true }, { endsOn: '2026-11-14' }, { payable: false }]) expect(run({ pocket: [pocket(over)] }).items).toEqual([]);
    });
  });

  describe('gap', () => {
    it('rounds another household receives and we have not paid: overdue ones collapse into the oldest, later ones each a row', () => {
      const g = gap([
        round(1, '2026-10-15', 2),
        round(2, '2026-11-01', 3, [{ fromHouseholdId: US, amountMinor: 700, rejected: true }]),
        round(3, '2026-11-15', 2),
        round(4, '2026-11-20', 3, [{ fromHouseholdId: US, amountMinor: 700, rejected: false }]),
        round(5, '2026-12-20', 2),
      ]);
      const r = run({ gaps: [g] }, 30);
      expect(r.items.map((i) => [i.dueOn, i.round, i.direction, i.count, i.amountMinor, i.detail, i.circleId])).toEqual([
        ['2026-10-15', 1, 'out', 2, 700, 'Xonadon 2', 5],
        ['2026-11-15', 3, 'out', 1, 700, 'Xonadon 2', 5],
      ]);
    });

    it('our round: the contribution × payers less the payments not rejected; nothing when all came; overdue, count 1', () => {
      const ours = (payments: UpcomingGapRound['payments'], dueOn = '2026-11-01') => run({ gaps: [gap([round(1, dueOn, US, payments)])] }).items;
      expect(ours([{ fromHouseholdId: 2, amountMinor: 700, rejected: false }, { fromHouseholdId: 3, amountMinor: 700, rejected: true }])).toMatchObject([
        { kind: 'gap', direction: 'in', amountMinor: 700, detail: null, overdue: true, count: 1, round: 1 },
      ]);
      expect(ours([], '2026-11-20')).toMatchObject([{ direction: 'in', amountMinor: 1_400, overdue: false }]);
      expect(
        ours([
          { fromHouseholdId: 2, amountMinor: 700, rejected: false },
          { fromHouseholdId: 3, amountMinor: 700, rejected: false },
        ]),
      ).toEqual([]);
    });

    it('only for an owner or adult', () => {
      expect(upcomingPayments({ today: TODAY, days: 30, householdId: US, gapRows: false, rules: [], services: [], debts: [], debtMoves: [], pocket: [], gaps: [gap([round(1, '2026-11-20', 2)])] }).items).toEqual(
        [],
      );
    });
  });

  it('order: date, then kind (recurring, utility, debt, pocket, gap), then id, then round', () => {
    const r = run({
      gaps: [gap([round(1, '2026-11-20', 2), round(2, '2026-11-20', 3)], { id: 1 })],
      pocket: [pocket({ id: 2, nextDueOn: '2026-11-20' })],
      debts: [debt({ id: 3, planAmountMinor: null, planDay: null, dueOn: '2026-11-20' })],
      services: [service({ id: 9, billingDay: 20, openMonths: new Set(['2026-11']) })],
      rules: [rule({ id: 8 }), rule({ id: 7 })],
    }, 7);
    expect(r.items.map((i) => [i.kind, i.id, i.round])).toEqual([
      ['recurring', 7, null],
      ['recurring', 8, null],
      ['utility', 9, null],
      ['debt', 3, null],
      ['pocket', 2, null],
      ['gap', 1, 1],
      ['gap', 1, 2],
    ]);
  });

  it('at most 200 rows; the rest in `more`, and still in the totals', () => {
    const many = Array.from({ length: 205 }, (_, i) => rule({ id: i + 1, amountMinor: i < 204 ? 1 : null }));
    const r = run({ rules: many }, 7);
    expect([r.items.length, r.more, r.items.at(-1)!.id]).toEqual([200, 5, 200]);
    expect(r.currencies).toEqual([{ currency: 'UZS', outMinor: 204, inMinor: 0, transferMinor: 0, unknownCount: 1 }]);
  });

  it('currencies never added: soʻm first, then A–Z; only currencies with rows', () => {
    const r = run({ rules: [rule({ id: 1, currency: 'USD' }), rule({ id: 2, currency: 'EUR', kind: 'income' }), rule({ id: 3 })] });
    expect(r.currencies.map((c) => [c.currency, c.outMinor, c.inMinor])).toEqual([
      ['UZS', 1_000, 0],
      ['EUR', 0, 1_000],
      ['USD', 1_000, 0],
    ]);
  });
});

// ── The endpoint ──────────────────────────────────────────────────────────────

/** 15 November 2026, 12:00 in Tashkent: the seed's states are known (see the probes below). */
const NOW = new Date('2026-11-15T07:00:00Z');

describe('upcoming payments: the endpoint', () => {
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
    return { get: (query = '') => call<S['UpcomingPayments']>(fetch, `${base}/upcoming${query}`) };
  }

  const lines = (r: S['UpcomingPayments']) => r.items.map((i) => [i.dueOn, i.kind, i.title, i.direction, i.count, i.amountMinor]);

  it('30 days by default, over the rules, bills, debts, pocket money and the gap of the seed', async () => {
    const { get } = await setup();
    const { status, body } = await get();
    expect(status).toBe(200);
    expect([body.today, body.through, body.days, body.more]).toEqual(['2026-11-15', '2026-12-14', 30, 0]);
    const week = (await get('?days=7')).body;
    expect(lines(week)).toEqual([
      // Overdue: the lent dollars, the mobile rule and the internet bill (the brother's payment is not confirmed yet).
      ['2026-11-07', 'debt', 'Sherzod', 'in', 1, 30_000],
      ['2026-11-12', 'recurring', 'Mobil aloqa', 'out', 1, 5_000_000],
      ['2026-11-12', 'utility', 'Internet', 'out', 1, null],
      // Today: the water bill, the loan's plan date (October's was repaid), Sardor's pocket money.
      ['2026-11-15', 'utility', 'Sovuq suv', 'out', 1, null],
      ['2026-11-15', 'debt', 'Hamkorbank', 'out', 1, 145_000_000],
      ['2026-11-15', 'pocket', 'Sardor', 'transfer', 1, 5_000_000],
      ['2026-11-17', 'recurring', 'Bogʻcha', 'out', 1, 80_000_000],
      ['2026-11-17', 'utility', 'Shirkat toʻlovi', 'out', 1, null],
      ['2026-11-17', 'debt', 'Aziz aka', 'in', 1, 150_000_000],
      ['2026-11-21', 'gap', 'Opa-singillar gapi', 'out', 1, 100_000_000],
    ]);
    expect(week.items.find((i) => i.kind === 'gap')).toMatchObject({ round: 2, detail: 'Akamlar' });
    expect(week.currencies).toEqual([
      { currency: 'UZS', outMinor: 330_000_000, inMinor: 150_000_000, transferMinor: 5_000_000, unknownCount: 3 },
      { currency: 'USD', outMinor: 0, inMinor: 30_000, transferMinor: 0, unknownCount: 0 },
    ]);
    // A paid bill (electricity, November) comes back for December, with what November’s cost.
    expect(body.items.filter((i) => i.title === 'Elektr').map((i) => [i.dueOn, i.amountMinor])).toEqual([['2026-12-10', 17_200_000]]);
  });

  it('the dev seed’s weekly rule two dates behind: one overdue row of two', async () => {
    const { get } = await setup({ upcomingSeed: true });
    const { body } = await get('?days=7');
    expect(lines(body).filter((l) => l[2] === 'Uy yordamchisi')).toEqual([
      ['2026-11-06', 'recurring', 'Uy yordamchisi', 'out', 2, 40_000_000],
      ['2026-11-20', 'recurring', 'Uy yordamchisi', 'out', 1, 40_000_000],
    ]);
  });

  it('?days= out of range or not a number — 422', async () => {
    const { get } = await setup();
    for (const [query, reason] of [
      ['?days=0', 'out_of_range'],
      ['?days=63', 'out_of_range'],
      ['?days=abc', 'invalid'],
      ['?days=', 'invalid'],
    ] as const) {
      const r = await get(query);
      expect(r.status).toBe(422);
      expect(r.body).toMatchObject({ error: { code: 'validation_failed', details: { fields: { days: reason } } } });
    }
  });

  it('roles: proxy and viewer read it without the gap rows; a child is refused', async () => {
    for (const role of ['proxy', 'viewer'] as const) {
      const { status, body } = await (await setup({ role })).get('?days=7');
      expect(status).toBe(200);
      expect(body.items.some((i) => i.kind === 'gap')).toBe(false);
      expect(body.items.length).toBe(9);
    }
    expect((await (await setup({ role: 'adult' })).get('?days=7')).body.items.some((i) => i.kind === 'gap')).toBe(true);
    expect((await (await setup({ role: 'child' })).get()).status).toBe(403);
  });
});
