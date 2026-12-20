import { beforeAll, describe, expect, it } from 'vitest';
import type { NetWorth, NetWorthMonth, NetWorthPosition } from '../../api/types';
import { loadLocale } from '../../i18n';
import { translatePlan, type PT } from './i18n';
import {
  approxOf,
  axisLabels,
  barsOf,
  breakdownOf,
  changeBetween,
  changesOf,
  compactAmount,
  currentPoint,
  DEFAULT_WINDOW,
  fromTop,
  labelStep,
  netOf,
  niceScale,
  parseWindowParam,
  pickCurrency,
  pickMonth,
} from './netWorthModel';

const tUz: PT = (key, params) => translatePlan('uz', key, params);
const tRu: PT = (key, params) => translatePlan('ru', key, params);
const NBSP = '\u00a0';
const MINUS = '\u2212';

const position = (currency: string, over: Partial<NetWorthPosition> = {}): NetWorthPosition => {
  const byType = { cash: 0, card: 0, deposit: 0, ewallet: 0, other: 0, ...over.byType };
  const accountsMinor = byType.cash + byType.card + byType.deposit + byType.ewallet + byType.other;
  const receivableMinor = over.receivableMinor ?? 0;
  const payableMinor = over.payableMinor ?? 0;
  return { currency, byType, accountsMinor, receivableMinor, payableMinor, netMinor: accountsMinor + receivableMinor - payableMinor };
};

const point = (month: string, positions: NetWorthPosition[], over: Partial<NetWorthMonth> = {}): NetWorthMonth => ({
  month,
  date: `${month}-28`,
  complete: true,
  ratesDate: null,
  rates: {},
  positions,
  ...over,
});

/** A window of `nets` (UZS minor units), oldest first; the last month is the current one. */
function window(nets: number[], currencies = ['UZS']): NetWorth {
  const months = nets.map((net, i) => {
    const month = `2026-${String(12 - nets.length + 1 + i).padStart(2, '0')}`;
    return point(
      month,
      currencies.map((c) => position(c, { byType: { cash: net, card: 0, deposit: 0, ewallet: 0, other: 0 } })),
      i === nets.length - 1 ? { complete: false, date: '2026-12-21' } : {},
    );
  });
  return { asOf: '2026-12-21', currencies, months };
}

describe('the view in the URL', () => {
  it('?months= is 6, 12 or 24; anything else is 12', () => {
    expect(DEFAULT_WINDOW).toBe(12);
    expect(parseWindowParam('6')).toBe(6);
    expect(parseWindowParam('12')).toBe(12);
    expect(parseWindowParam('24')).toBe(24);
    for (const bad of [null, '', '1', '7', '18', '25', '06', '6.0', ' 6', '-6', 'abc']) expect(parseWindowParam(bad)).toBe(12);
  });

  it('?month= picks a month of the window; anything else (or a month outside it) is today', () => {
    const nw = window([1, 2, 3]);
    expect(currentPoint(nw)?.month).toBe('2026-12');
    expect(pickMonth(nw, '2026-11')?.month).toBe('2026-11');
    expect(pickMonth(nw, '2026-10')?.month).toBe('2026-10');
    for (const bad of [null, '', '2026-09', '2027-01', 'x']) expect(pickMonth(nw, bad)?.month).toBe('2026-12');
    expect(pickMonth({ months: [] }, '2026-11')).toBeNull();
  });

  it('?currency= picks one the answer has; otherwise the first (soʻm, as the server orders them)', () => {
    const nw = { currencies: ['UZS', 'EUR', 'USD'] };
    expect(pickCurrency(nw, 'USD')).toBe('USD');
    expect(pickCurrency(nw, 'usd')).toBe('UZS');
    expect(pickCurrency(nw, null)).toBe('UZS');
    expect(pickCurrency({ currencies: ['USD'] }, 'UZS')).toBe('USD');
    expect(pickCurrency({ currencies: [] }, null)).toBeNull();
  });
});

describe('changes', () => {
  const since = point('2026-11', []);

  it('up and down by the difference, with a whole percent from 1 % when the earlier net was positive', () => {
    expect(changeBetween(1_250n, 1_000n, since)).toEqual({ kind: 'up', amount: 250n, percent: 25, since });
    expect(changeBetween(800n, 1_000n, since)).toEqual({ kind: 'down', amount: 200n, percent: 20, since });
    // Truncated, never rounded up; below 1 % — no percent.
    expect(changeBetween(1_019n, 1_000n, since)).toMatchObject({ percent: 1 });
    expect(changeBetween(1_009n, 1_000n, since)).toMatchObject({ kind: 'up', amount: 9n, percent: null });
    expect(changeBetween(1_000n, 1_000n, since)).toEqual({ kind: 'same', since });
  });

  it('no percent from zero or from a debt', () => {
    expect(changeBetween(500n, 0n, since)).toMatchObject({ kind: 'up', amount: 500n, percent: null });
    expect(changeBetween(-100n, -500n, since)).toMatchObject({ kind: 'up', amount: 400n, percent: null });
    expect(changeBetween(-600n, 200n, since)).toMatchObject({ kind: 'down', amount: 800n, percent: 400 });
  });

  it('against last month-end and the first month of the window; none for a window of one, one for two', () => {
    const nw = window([10_000, 12_000, 11_000, 15_000]);
    const { prev, first } = changesOf(nw, 'UZS');
    expect(prev).toMatchObject({ kind: 'up', amount: 4_000n, percent: 36, since: { month: '2026-11' } });
    expect(first).toMatchObject({ kind: 'up', amount: 5_000n, percent: 50, since: { month: '2026-09' } });
    expect(changesOf(window([5]), 'UZS')).toEqual({ prev: null, first: null });
    expect(changesOf(window([5, 7]), 'UZS')).toMatchObject({ prev: { kind: 'up' }, first: null });
  });

  it('a currency missing from a point counts as zero', () => {
    const nw: NetWorth = {
      asOf: '2026-12-21',
      currencies: ['UZS', 'USD'],
      months: [point('2026-11', [position('UZS')]), point('2026-12', [position('UZS'), position('USD', { byType: { cash: 300, card: 0, deposit: 0, ewallet: 0, other: 0 } })], { complete: false })],
    };
    expect(netOf(nw.months[0]!, 'USD')).toBe(0n);
    expect(changesOf(nw, 'USD').prev).toMatchObject({ kind: 'up', amount: 300n, percent: null });
  });
});

describe('breakdown', () => {
  it('account types with money only, in the accounts screen order; debts as the server gives them', () => {
    const p = position('UZS', { byType: { cash: 500, card: 2_000, deposit: 0, ewallet: -50, other: 0 }, receivableMinor: 300, payableMinor: 1_000 });
    expect(breakdownOf(p)).toEqual({
      types: [
        { type: 'cash', amount: 500n },
        { type: 'card', amount: 2_000n },
        { type: 'ewallet', amount: -50n },
      ],
      accounts: 2_450n,
      receivable: 300n,
      payable: 1_000n,
      net: 1_750n,
    });
    expect(breakdownOf(position('UZS')).types).toEqual([]);
  });
});

describe('≈ soʻm', () => {
  const usd = position('USD', { byType: { cash: 10_000, card: 0, deposit: 0, ewallet: 0, other: 0 } });
  const uzs = position('UZS', { byType: { cash: 500_000_00, card: 0, deposit: 0, ewallet: 0, other: 0 } });

  it('the point’s own rates and date: every currency’s net in soʻm, exactly', () => {
    const p = point('2026-11', [uzs, usd], { ratesDate: '2026-11-29', rates: { USD: '12734.56' } });
    // 500 000 + 100 × 12 734,56 = 1 773 456 soʻm.
    expect(approxOf(p)).toEqual({ amount: 1_773_456_00n, date: '2026-11-29' });
  });

  it('none for soʻm alone, without a rate day, or when a currency with money has no rate', () => {
    expect(approxOf(point('2026-11', [uzs], { ratesDate: '2026-11-29' }))).toBeNull();
    expect(approxOf(point('2026-11', [uzs, usd], { rates: { USD: '12734.56' } }))).toBeNull();
    expect(approxOf(point('2026-11', [uzs, usd], { ratesDate: '2026-11-29', rates: {} }))).toBeNull();
  });

  it('a currency at zero is left out (the server sends no rate for it)', () => {
    const p = point('2026-11', [uzs, position('USD')], { ratesDate: '2026-11-29', rates: {} });
    expect(approxOf(p)).toBeNull(); // soʻm alone after all
    const eur = position('EUR', { byType: { cash: 100, card: 0, deposit: 0, ewallet: 0, other: 0 } });
    expect(approxOf(point('2026-11', [uzs, position('USD'), eur], { ratesDate: '2026-11-29', rates: { EUR: '13802.12' } }))).toEqual({
      amount: 513_802_00n, // 500 000 + 1 × 13 802,12 soʻm
      date: '2026-11-29',
    });
  });

  it('a foreign currency alone still gets its soʻm', () => {
    expect(approxOf(point('2026-11', [position('UZS'), usd], { ratesDate: '2026-11-29', rates: { USD: '12734.56' } }))).toEqual({ amount: 1_273_456_00n, date: '2026-11-29' });
  });
});

describe('chart', () => {
  it('a bar per point in the chosen currency, oldest first; the current month is not complete', () => {
    const bars = barsOf(window([100, -50, 0]), 'UZS');
    expect(bars.map((b) => [b.key, b.value, b.complete])).toEqual([
      ['2026-10', 100n, true],
      ['2026-11', -50n, true],
      ['2026-12', 0n, false],
    ]);
    expect(bars[0]!.month).toEqual({ year: 2026, month: 10 });
  });

  it('nice ticks of 1, 2 or 5 × 10^k from zero', () => {
    // 96 million soʻm: 0, 20 … 100 million.
    expect(niceScale([30_179_500_00n, 96_000_000_00n], 100n)).toEqual({
      min: 0n,
      max: 100_000_000_00n,
      step: 20_000_000_00n,
      ticks: [0n, 20_000_000_00n, 40_000_000_00n, 60_000_000_00n, 80_000_000_00n, 100_000_000_00n],
    });
    expect(niceScale([7_00n, 3_00n], 100n).ticks).toEqual([0n, 2_00n, 4_00n, 6_00n, 8_00n]);
    expect(niceScale([45_000_00n], 100n).ticks).toEqual([0n, 10_000_00n, 20_000_00n, 30_000_00n, 40_000_00n, 50_000_00n]);
  });

  it('negative months go below zero, and zero is always a tick', () => {
    const s = niceScale([-3_500_000_00n, 9_000_000_00n], 100n);
    expect(s.ticks).toContain(0n);
    expect(s.min).toBeLessThanOrEqual(-3_500_000_00n);
    expect(s.max).toBeGreaterThanOrEqual(9_000_000_00n);
    expect(s.ticks.length).toBeLessThanOrEqual(7);
    expect(s).toEqual({ min: -5_000_000_00n, max: 10_000_000_00n, step: 5_000_000_00n, ticks: [-5_000_000_00n, 0n, 5_000_000_00n, 10_000_000_00n] });
  });

  it('all negative: zero on top', () => {
    const s = niceScale([-1_200_000_00n, -400_000_00n], 100n);
    expect(s).toEqual({ min: -1_500_000_00n, max: 0n, step: 500_000_00n, ticks: [-1_500_000_00n, -1_000_000_00n, -500_000_00n, 0n] });
    expect(fromTop(0n, s)).toBe(0);
    expect(fromTop(s.min, s)).toBe(1);
  });

  it('all zero: a single tick and no height', () => {
    expect(niceScale([0n, 0n, 0n], 100n)).toEqual({ min: 0n, max: 0n, step: 0n, ticks: [0n] });
    expect(niceScale([], 100n)).toEqual({ min: 0n, max: 0n, step: 0n, ticks: [0n] });
    expect(fromTop(0n, { min: 0n, max: 0n })).toBe(1);
  });

  it('never a step below one unit of the currency', () => {
    expect(niceScale([3n], 100n)).toEqual({ min: 0n, max: 100n, step: 100n, ticks: [0n, 100n] });
    expect(niceScale([-1n, 1n], 1n).step).toBe(1n);
  });

  it('positions between the top and the bottom of the axis', () => {
    const s = { min: -100n, max: 300n };
    expect(fromTop(300n, s)).toBe(0);
    expect(fromTop(0n, s)).toBe(0.75);
    expect(fromTop(-100n, s)).toBe(1);
  });

  it('compact axis labels in whole units, without the currency', () => {
    expect(compactAmount(tUz, 0n, 'UZS')).toBe('0');
    expect(compactAmount(tUz, 9_500_00n, 'UZS')).toBe(`9${NBSP}500`);
    expect(compactAmount(tUz, 500_000_00n, 'UZS')).toBe('500 ming');
    expect(compactAmount(tUz, 2_500_000_00n, 'UZS')).toBe('2,5 mln');
    expect(compactAmount(tUz, 100_000_000_00n, 'UZS')).toBe('100 mln');
    expect(compactAmount(tUz, -12_340_000_00n, 'UZS')).toBe(`${MINUS}12,34 mln`);
    expect(compactAmount(tUz, 1_500_000_000_00n, 'UZS')).toBe('1,5 mlrd');
    expect(compactAmount(tUz, 1_200_00n, 'USD')).toBe(`1${NBSP}200`);
    expect(compactAmount(tUz, 12_000n, 'JPY')).toBe('12 ming');
  });

  it('month names thin out on a narrow chart (counted back from the current month)', () => {
    expect(labelStep(6, 300)).toBe(1);
    expect(labelStep(12, 300)).toBe(2);
    expect(labelStep(12, 420)).toBe(1);
    expect(labelStep(24, 300)).toBe(3);
    expect(labelStep(24, 460)).toBe(2);
    expect(labelStep(24, 0)).toBe(1);
  });

  it('the year under the first named month and the first named one of each new year', () => {
    const months = (from: [number, number], count: number) =>
      Array.from({ length: count }, (_, i) => ({ month: { year: from[0] + Math.floor((from[1] - 1 + i) / 12), month: ((from[1] - 1 + i) % 12) + 1 } }));
    const every = axisLabels(months([2025, 11], 4), 1);
    expect(every).toEqual([
      { name: true, year: true }, // Nov 2025
      { name: true, year: false }, // Dec
      { name: true, year: true }, // Jan 2026
      { name: true, year: false },
    ]);
    // Every third from the current month back: Dec 2026, Sep, Jun, Mar, Dec 2025 …
    const thinned = axisLabels(months([2025, 1], 24), 3);
    expect(thinned.map((l, i) => (l.name ? i : null)).filter((i) => i !== null)).toEqual([2, 5, 8, 11, 14, 17, 20, 23]);
    expect(thinned.map((l, i) => (l.year ? i : null)).filter((i) => i !== null)).toEqual([2, 14]);
  });
});

describe('Russian', () => {
  beforeAll(async () => {
    await loadLocale('ru');
  });

  it('axis labels', () => {
    expect(compactAmount(tRu, 500_000_00n, 'UZS')).toBe('500 тыс.');
    expect(compactAmount(tRu, 2_500_000_00n, 'UZS')).toBe('2,5 млн');
    expect(compactAmount(tRu, 3_000_000_000_00n, 'UZS')).toBe('3 млрд');
  });
});
