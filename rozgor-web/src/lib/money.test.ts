import { describe, expect, it } from 'vitest';
import { formatDirected, formatMoney, roundToWhole, sumByCurrency } from './money';

// Output uses U+00A0 (no-break space) between groups and before the symbol; normalised for readability.
const NBSP = String.fromCharCode(0x00a0);
const MINUS = String.fromCharCode(0x2212);
const plain = (s: string) => s.split(NBSP).join(' ');

describe('roundToWhole', () => {
  it('rounds half up to whole units of the currency, away from zero', () => {
    expect(roundToWhole(274_533_333n, 'UZS')).toBe(274_533_300n);
    expect(roundToWhole(274_533_350n, 'UZS')).toBe(274_533_400n);
    expect(roundToWhole(274_533_349n, 'UZS')).toBe(274_533_300n);
    expect(roundToWhole(1_950n, 'USD')).toBe(2_000n);
    expect(roundToWhole(-1_950n, 'USD')).toBe(-2_000n);
    expect(roundToWhole(0n, 'UZS')).toBe(0n);
  });

  it('leaves currencies without a fraction as they are', () => {
    expect(roundToWhole(12_345n, 'JPY')).toBe(12_345n);
  });
});

describe('formatMoney', () => {
  it('formats UZS tiyin as soʻm with grouped thousands', () => {
    expect(plain(formatMoney(125_000_000, 'UZS'))).toBe('1 250 000 soʻm');
    expect(formatMoney(125_000_000, 'UZS')).toBe(`1${NBSP}250${NBSP}000${NBSP}soʻm`);
  });

  it('shows tiyin only when present, with a decimal comma', () => {
    expect(plain(formatMoney(125_000_050, 'UZS'))).toBe('1 250 000,50 soʻm');
    expect(plain(formatMoney(5, 'UZS'))).toBe('0,05 soʻm');
    expect(plain(formatMoney(100, 'UZS', { fraction: 'always' }))).toBe('1,00 soʻm');
  });

  it('handles zero, small and negative amounts', () => {
    expect(plain(formatMoney(0, 'UZS'))).toBe('0 soʻm');
    expect(plain(formatMoney(99_900, 'UZS'))).toBe('999 soʻm');
    expect(plain(formatMoney(-1999, 'USD'))).toBe(`${MINUS}19,99 $`);
  });

  it('uses integer math: no float drift on large values', () => {
    // 9 007 199 254 740 991 is Number.MAX_SAFE_INTEGER; a float division would round.
    expect(plain(formatMoney(Number.MAX_SAFE_INTEGER, 'UZS'))).toBe('90 071 992 547 409,91 soʻm');
    expect(plain(formatMoney(12_345_678_901_234_567_890n, 'UZS'))).toBe('123 456 789 012 345 678,90 soʻm');
  });

  it('respects zero-exponent currencies and unknown codes', () => {
    expect(plain(formatMoney(1500, 'JPY'))).toBe('1 500 ¥');
    expect(plain(formatMoney(150, 'xyz'))).toBe('1,50 XYZ');
  });

  it('never throws: out-of-range numbers are shown rounded and marked approximate', () => {
    // 2^60 tiyin arrived as a JSON number: it is no longer exact, so no tiyin and a "≈".
    expect(plain(formatMoney(2 ** 60, 'UZS'))).toBe('≈11 529 215 046 068 470 soʻm');
    expect(plain(formatMoney(-(2 ** 60), 'UZS'))).toBe(`${MINUS}≈11 529 215 046 068 470 soʻm`);
    expect(plain(formatMoney(1.5, 'UZS'))).toBe('≈0 soʻm');
    expect(plain(formatMoney(Number.NaN, 'UZS'))).toBe('— soʻm');
    expect(plain(formatMoney(Number.POSITIVE_INFINITY, 'USD'))).toBe('— $');
    expect(plain(formatDirected(2 ** 60, 'UZS', 'out'))).toBe(`${MINUS}≈11 529 215 046 068 470 soʻm`);
    expect(() => formatDirected(Number.NaN, 'UZS', 'in')).not.toThrow();
  });

  it('sums by currency without throwing on odd input', () => {
    const totals = sumByCurrency([{ c: 'UZS', a: 2 ** 60 }, { c: 'UZS', a: 1 }, { c: 'USD', a: Number.NaN }], (x) => x.c, (x) => x.a);
    expect(totals.get('UZS')).toBe(2n ** 60n + 1n);
    expect(totals.get('USD')).toBe(0n);
  });
});
