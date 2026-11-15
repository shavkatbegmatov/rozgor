import { describe, expect, it } from 'vitest';
import { approxInSoum, needsApprox, parseRate } from './approx';

const RATES = { USD: '12734.5600', EUR: '13802.12', RUB: '131.45', KRW: '8.7712', JPY: '84.1' };
const m = (entries: [string, number | bigint][]) => new Map(entries);

describe('parseRate', () => {
  it('reads plain decimal strings exactly', () => {
    expect(parseRate('12734.5600')).toEqual({ digits: 127345600n, scale: 4 });
    expect(parseRate('131')).toEqual({ digits: 131n, scale: 0 });
    expect(parseRate('.5')).toEqual({ digits: 5n, scale: 1 });
    expect(parseRate('0.0094')).toEqual({ digits: 94n, scale: 4 });
  });

  it('rejects anything that is not a positive decimal', () => {
    for (const bad of ['', ' ', '0', '0.000', '-1', '1e3', '12,5', '1.2.3', 'abc', null, undefined]) expect(parseRate(bad), String(bad)).toBeNull();
  });
});

describe('approxInSoum (exact, rounded once to whole soʻm)', () => {
  it('converts one foreign amount', () => {
    // 1 000 $ × 12 734,56 = 12 734 560 soʻm → 1 273 456 000 tiyin.
    expect(approxInSoum(m([['USD', 100_000]]), RATES)).toBe(1_273_456_000n);
    // 0,01 $ = 127,3456 soʻm → 127 soʻm.
    expect(approxInSoum(m([['USD', 1]]), RATES)).toBe(12_700n);
  });

  it('sums several currencies over a common denominator before rounding', () => {
    // 1 250 000,50 soʻm + 10,00 $ (127 345,60) + 100,00 ₽ (13 145) + 0,50 € (6 901,06)
    // = 1 397 392,16 soʻm → 1 397 392 soʻm.
    const total = approxInSoum(m([['UZS', 125_000_050], ['USD', 1_000], ['RUB', 10_000], ['EUR', 50]]), RATES);
    expect(total).toBe(139_739_200n);
  });

  it('rounds halves away from zero, negatives too', () => {
    // 0,50 soʻm is a half: 0 + 0,50 → 1 soʻm; −0,50 → −1 soʻm.
    expect(approxInSoum(m([['UZS', 50]]), {})).toBe(100n);
    expect(approxInSoum(m([['UZS', -50]]), {})).toBe(-100n);
    expect(approxInSoum(m([['UZS', 1_000_000], ['USD', -100]]), RATES)).toBe(-273_500n);
  });

  it('respects currencies without minor units', () => {
    // 1 000 ₩ × 8,7712 = 8 771,2 soʻm → 8 771 soʻm.
    expect(approxInSoum(m([['KRW', 1_000]]), RATES)).toBe(877_100n);
  });

  it('stays exact for large amounts (beyond float precision)', () => {
    // 9·10^15 cents of dollars = 9·10^13 $ × 12 734,56.
    const total = approxInSoum(m([['USD', 9_000_000_000_000_000n]]), RATES);
    expect(total).toBe((9_000_000_000_000_000n * 127_345_600n / 1_000_000n) * 100n);
    // 90 071 992 547 409,91 soʻm + 127,3456 soʻm = 90 071 992 547 537,2556 → …537 soʻm.
    expect(approxInSoum(m([['UZS', 9_007_199_254_740_991n], ['USD', 1n]]), RATES)).toBe(90_071_992_547_537n * 100n);
  });

  it('gives nothing when any rate is missing or unusable', () => {
    expect(approxInSoum(m([['UZS', 100], ['GBP', 100]]), RATES)).toBeNull();
    expect(approxInSoum(m([['USD', 100]]), { USD: 'n/a' })).toBeNull();
    expect(approxInSoum(m([['USD', 100]]), {})).toBeNull();
    expect(approxInSoum(m([]), RATES)).toBeNull();
  });
});

describe('needsApprox', () => {
  it('only for amounts in more than one currency', () => {
    expect(needsApprox(['UZS'])).toBe(false);
    expect(needsApprox(['USD'])).toBe(false);
    expect(needsApprox(['UZS', 'UZS'])).toBe(false);
    expect(needsApprox(['UZS', 'USD'])).toBe(true);
  });
});
