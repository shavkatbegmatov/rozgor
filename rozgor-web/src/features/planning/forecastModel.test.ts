import { describe, expect, it } from 'vitest';
import type { ForecastCurrency } from '../../api/types';
import { basisNotes, forecastBar, paymentRows } from './forecastDetail';
import { approxMinor, forecastIn, forecastVerdict, percentOf } from './forecastModel';

const currency = (over: Partial<ForecastCurrency> = {}): ForecastCurrency => ({
  currency: 'UZS',
  basis: 'history',
  historyDays: 92,
  spentMinor: 0,
  dailyPaceMinor: 0,
  paceMinor: 0,
  upcomingMinor: 0,
  upcomingCount: 0,
  unknownCount: 0,
  upcoming: [],
  oneOffMinor: 0,
  oneOffCount: 0,
  projectedMinor: 0,
  budgetMinor: null,
  ...over,
});

describe('forecast: Home and the shared figures', () => {
  it('a forecast amount is shown in whole units, half up; a currency without minor units as it is', () => {
    expect(approxMinor(1_202_856_374, 'UZS')).toBe(1_202_856_400n);
    expect(approxMinor(1_202_856_349, 'UZS')).toBe(1_202_856_300n);
    expect(approxMinor(1_250, 'USD')).toBe(1_300n);
    expect(approxMinor(1_249, 'KRW')).toBe(1_249n);
  });

  it('the verdict compares in BigInt and names the rounded difference', () => {
    expect(forecastVerdict(1_202_856_374, 875_200_000, 'UZS')).toEqual({ kind: 'over', amountMinor: 327_656_400n });
    expect(forecastVerdict(600_000_000, 875_200_000, 'UZS')).toEqual({ kind: 'under', amountMinor: 275_200_000n });
    // Beyond 2^53: no float in between.
    expect(forecastVerdict(9_007_199_254_740_993n, 9_007_199_254_740_000n, 'KRW')).toEqual({ kind: 'over', amountMinor: 993n });
  });

  it('a difference that rounds to nothing is "even", never "≈ 0 oshadi"', () => {
    expect(forecastVerdict(875_200_049, 875_200_000, 'UZS')).toEqual({ kind: 'even' });
    expect(forecastVerdict(875_199_951, 875_200_000, 'UZS')).toEqual({ kind: 'even' });
    expect(forecastVerdict(875_200_050, 875_200_000, 'UZS')).toEqual({ kind: 'over', amountMinor: 100n });
  });

  it('percentOf: floored, within 0–100; nothing of an empty whole', () => {
    expect(percentOf(546_950_000, 875_200_000)).toBe(62);
    expect(percentOf(1_202_856_374, 875_200_000)).toBe(100);
    expect(percentOf(-5, 100)).toBe(0);
    expect(percentOf(5, 0)).toBe(0);
  });

  it('forecastIn picks the currency, if the server gave it', () => {
    const forecast = { month: '2026-11', today: '2026-11-15', daysInMonth: 30, daysLeft: 15, currencies: [currency({ currency: 'USD' }), currency()] };
    expect(forecastIn(forecast, 'UZS')?.currency).toBe('UZS');
    expect(forecastIn(forecast, 'EUR')).toBeUndefined();
    expect(forecastIn(undefined, 'UZS')).toBeUndefined();
  });
});

describe('forecast: the Budgets screen`s breakdown', () => {
  it('the bar: spent, pace and payments end to end over the projection when it is past the limit', () => {
    const bar = forecastBar(currency({ spentMinor: 546_950_000, paceMinor: 570_906_374, upcomingMinor: 85_000_000, budgetMinor: 875_200_000 }));
    expect(bar).toEqual({ spent: 45.47, pace: 47.46, upcoming: 7.07, limit: 72.76 });
    expect(bar.spent + bar.pace + bar.upcoming).toBeCloseTo(100, 6);
  });

  it('the bar: over the limit when the projection stays below it; without a limit, no tick', () => {
    expect(forecastBar(currency({ spentMinor: 250, paceMinor: 250, budgetMinor: 1_000 }))).toEqual({ spent: 25, pace: 25, upcoming: 0, limit: 100 });
    expect(forecastBar(currency({ spentMinor: 100, upcomingMinor: 300 })).limit).toBeNull();
    // A net refund or nothing at all draws nothing.
    expect(forecastBar(currency({ spentMinor: -300 }))).toEqual({ spent: 0, pace: 0, upcoming: 0, limit: null });
    expect(forecastBar(currency({ budgetMinor: 0 }))).toEqual({ spent: 0, pace: 0, upcoming: 0, limit: 0 });
  });

  it('payment rows: overdue and today marked, each to where it is managed; a weekly rule`s dates apart; how many more', () => {
    const { rows, more } = paymentRows(
      currency({
        upcomingCount: 13,
        upcoming: [
          { kind: 'recurring', id: 4, title: 'Mobil aloqa', dueOn: '2026-11-12', amountMinor: 5_000_000 },
          { kind: 'utility', id: 9, title: 'Sovuq suv', dueOn: '2026-11-15', amountMinor: null },
          { kind: 'recurring', id: 6, title: 'Sport', dueOn: '2026-11-17', amountMinor: 100 },
          { kind: 'recurring', id: 6, title: 'Sport', dueOn: '2026-11-24', amountMinor: 100 },
        ],
      }),
      '2026-11-15',
    );
    expect(rows.map((r) => [r.key, r.overdue, r.isToday, r.to, r.amountMinor])).toEqual([
      ['recurring:4:2026-11-12', true, false, '/recurring', 5_000_000n],
      ['utility:9:2026-11-15', false, true, '/utilities/services/9', null],
      ['recurring:6:2026-11-17', false, false, '/recurring', 100n],
      ['recurring:6:2026-11-24', false, false, '/recurring', 100n],
    ]);
    expect(more).toBe(9);
  });

  it('basis notes: one when every currency has the same basis, else one per currency', () => {
    expect(basisNotes([])).toEqual([]);
    expect(basisNotes([currency(), currency({ currency: 'USD' })])).toEqual([{ currency: null, basis: 'history' }]);
    expect(basisNotes([currency({ currency: 'USD', basis: 'month' }), currency()])).toEqual([
      { currency: 'USD', basis: 'month' },
      { currency: 'UZS', basis: 'history' },
    ]);
  });
});
