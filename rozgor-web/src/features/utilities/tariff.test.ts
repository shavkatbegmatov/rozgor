import { describe, expect, it } from 'vitest';
import type { TariffTier } from '../../api/types';
import {
  consumptionMilli,
  dailyAverageMilli,
  draftFromTiers,
  filterQuantityInput,
  formatQuantity,
  milliToNumber,
  parseQuantity,
  tariffCost,
  tariffExample,
  tiersFromDraft,
  toMilli,
} from './tariff';

const NB = String.fromCharCode(0xa0);
const two: TariffTier[] = [
  { upTo: 200, priceMinor: 60_000 }, // 600 soʻm per kWh up to 200
  { upTo: null, priceMinor: 100_000 }, // 1 000 soʻm above
];

describe('quantities (thousandths, exact)', () => {
  it('API numbers ↔ thousandths', () => {
    expect(toMilli(12345.678)).toBe(12_345_678n);
    expect(toMilli(0.1 + 0.2)).toBe(300n); // the float noise is gone
    expect(toMilli(5)).toBe(5000n);
    expect(toMilli(null)).toBeNull();
    expect(toMilli(Number.NaN)).toBeNull();
    expect(milliToNumber(12_345_678n)).toBe(12345.678);
    expect(milliToNumber(300n)).toBe(0.3);
  });

  it('parses typed values with a comma or a dot and at most three decimals', () => {
    expect(parseQuantity('12 345,6')).toEqual({ ok: true, milli: 12_345_600n });
    expect(parseQuantity('12345.678')).toEqual({ ok: true, milli: 12_345_678n });
    expect(parseQuantity(',5')).toEqual({ ok: true, milli: 500n });
    expect(parseQuantity('')).toEqual({ ok: false, error: 'empty' });
    expect(parseQuantity('1,2345')).toEqual({ ok: false, error: 'too_precise' });
    expect(parseQuantity('1.2.3')).toEqual({ ok: false, error: 'invalid' });
    expect(parseQuantity('-5')).toEqual({ ok: false, error: 'invalid' });
  });

  it('formats with grouping and a decimal comma, trailing zeros dropped', () => {
    expect(formatQuantity(12_345_600n)).toBe(`12${NB}345,6`);
    expect(formatQuantity(5000n)).toBe('5');
    expect(formatQuantity(1_234n, { maxFraction: 2 })).toBe('1,23');
    expect(formatQuantity(1_235n, { maxFraction: 2 })).toBe('1,24');
  });

  it('live input filter refuses letters and a fourth decimal', () => {
    expect(filterQuantityInput('123.4')).toBe('123,4');
    expect(filterQuantityInput('12a')).toBeNull();
    expect(filterQuantityInput('1,2345')).toBeNull();
    expect(filterQuantityInput('')).toBe('');
  });

  it('consumption and per-day average', () => {
    expect(consumptionMilli(14_000_000n, 14_236_500n, false)).toBe(236_500n);
    expect(consumptionMilli(14_000_000n, 150_000n, true)).toBe(150_000n); // new meter: from zero
    expect(consumptionMilli(null, 150_000n, false)).toBeNull();
    expect(dailyAverageMilli(236_500n, 30)).toBe(7_883n); // 7.8833… rounded half up
    expect(dailyAverageMilli(1000n, 0)).toBeNull();
  });
});

describe('tiered cost', () => {
  it('one tier only up to its limit, exactly at the boundary', () => {
    const cost = tariffCost(two, 200_000n)!;
    expect(cost.totalMinor).toBe(12_000_000n); // 200 × 600 soʻm = 120 000 soʻm
    expect(cost.lines).toHaveLength(1);
  });

  it('just above the boundary: the extra thousandth goes to the next tier', () => {
    const cost = tariffCost(two, 200_001n)!;
    expect(cost.lines.map((l) => l.quantityMilli)).toEqual([200_000n, 1n]);
    expect(cost.totalMinor).toBe(12_000_100n); // + 0.001 × 100 000 tiyin = 100 tiyin
  });

  it('the plain-words example: 250 kWh = 200 × 600 + 50 × 1 000 = 170 000 soʻm', () => {
    const cost = tariffCost(two, 250_000n)!;
    expect(cost.totalMinor).toBe(17_000_000n);
    expect(cost.lines).toEqual([
      { index: 0, fromMilli: 0n, toMilli: 200_000n, quantityMilli: 200_000n, priceMinor: 60_000n, costMinor: 12_000_000n },
      { index: 1, fromMilli: 200_000n, toMilli: null, quantityMilli: 50_000n, priceMinor: 100_000n, costMinor: 5_000_000n },
    ]);
  });

  it('fractions: no floating-point drift, one rounding half up at the end', () => {
    // 0.1 + 0.2 kWh at 1 tiyin per kWh would be 0.30000000000000004 with floats.
    expect(tariffCost([{ upTo: null, priceMinor: 1 }], toMilli(0.1 + 0.2)!)!.totalMinor).toBe(0n);
    // 1.005 units × 50 tiyin = 50.25 → 50; 1.01 × 50 = 50.5 → 51 (half up).
    expect(tariffCost([{ upTo: null, priceMinor: 50 }], 1_005n)!.totalMinor).toBe(50n);
    expect(tariffCost([{ upTo: null, priceMinor: 50 }], 1_010n)!.totalMinor).toBe(51n);
    // Three lines of 0.333 units each at 1 tiyin: rounded once (1), not per line (0 + 0 + 0).
    const thirds: TariffTier[] = [
      { upTo: 0.333, priceMinor: 1 },
      { upTo: 0.666, priceMinor: 1 },
      { upTo: null, priceMinor: 1 },
    ];
    expect(tariffCost(thirds, 999n)!.totalMinor).toBe(1n);
  });

  it('zero consumption costs nothing; negative or no tariff cannot be priced', () => {
    expect(tariffCost(two, 0n)).toEqual({ totalMinor: 0n, lines: [] });
    expect(tariffCost(two, -1n)).toBeNull();
    expect(tariffCost([], 1000n)).toBeNull();
  });

  it('several tiers', () => {
    const three: TariffTier[] = [
      { upTo: 100, priceMinor: 45_000 },
      { upTo: 300.5, priceMinor: 90_000 },
      { upTo: null, priceMinor: 150_000 },
    ];
    const cost = tariffCost(three, 400_000n)!;
    expect(cost.lines.map((l) => l.quantityMilli)).toEqual([100_000n, 200_500n, 99_500n]);
    expect(cost.totalMinor).toBe(4_500_000n + 18_045_000n + 14_925_000n);
  });

  it('a malformed last tier with a limit still bills the rest at its price', () => {
    expect(tariffCost([{ upTo: 10, priceMinor: 100 }], 15_000n)!.totalMinor).toBe(1500n);
  });
});

describe('tariff editor rows', () => {
  it('rows → ascending tiers with the last one open', () => {
    const { errors, tiers } = tiersFromDraft(
      [
        { upTo: '200', price: '600' },
        { upTo: 'ignored', price: '1 000' },
      ],
      'UZS',
    );
    expect(errors).toEqual([{}, {}]);
    expect(tiers).toEqual(two);
  });

  it('errors per row: missing price, missing or non-ascending limit, zero limit', () => {
    const { errors, tiers } = tiersFromDraft(
      [
        { upTo: '200', price: '' },
        { upTo: '150', price: '900' },
        { upTo: '0', price: '1 000' },
        { upTo: '', price: '1 200' },
      ],
      'UZS',
    );
    expect(tiers).toBeNull();
    expect(errors).toEqual([{ price: 'required' }, { upTo: 'not_ascending' }, { upTo: 'zero' }, {}]);
    expect(tiersFromDraft([{ upTo: '', price: '600' }, { upTo: '', price: '900' }], 'UZS').errors[0]).toEqual({ upTo: 'required' });
  });

  it('round trip and the worked example', () => {
    expect(draftFromTiers(two, 'UZS')).toEqual([
      { upTo: '200', price: '600' },
      { upTo: '', price: '1 000' },
    ]);
    const example = tariffExample(two)!;
    expect(example.consumptionMilli).toBe(250_000n);
    expect(example.cost.totalMinor).toBe(17_000_000n);
    expect(tariffExample([{ upTo: null, priceMinor: 250_000 }])!.consumptionMilli).toBe(100_000n);
    expect(tariffExample([])).toBeNull();
  });
});
