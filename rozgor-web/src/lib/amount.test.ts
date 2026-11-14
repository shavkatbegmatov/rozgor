import { describe, expect, it } from 'vitest';
import { caretAfterDigits, digitsBefore, formatAmountInput, MAX_MINOR, minorToInput, minorToNumber, parseAmount } from './amount';

const ok = (minor: bigint | number) => ({ ok: true, minor: BigInt(minor) });
const fail = (error: string) => ({ ok: false, error });

describe('parseAmount', () => {
  it('reads plain and grouped soʻm into tiyin', () => {
    expect(parseAmount('150000', 'UZS')).toEqual(ok(15_000_000));
    expect(parseAmount('150 000', 'UZS')).toEqual(ok(15_000_000));
    expect(parseAmount('1 250 000', 'UZS')).toEqual(ok(125_000_000));
    expect(parseAmount('  7 ', 'UZS')).toEqual(ok(700));
    expect(parseAmount('0', 'UZS')).toEqual(ok(0));
    expect(parseAmount('007', 'UZS')).toEqual(ok(700));
  });

  it('accepts any Unicode space as the group separator', () => {
    expect(parseAmount('1\u00a0250\u00a0000', 'UZS')).toEqual(ok(125_000_000));
    expect(parseAmount('1\u202f250\u2009000', 'UZS')).toEqual(ok(125_000_000));
  });

  it('reads a decimal comma or point', () => {
    expect(parseAmount('1 250 000,50', 'UZS')).toEqual(ok(125_000_050));
    expect(parseAmount('12.5', 'USD')).toEqual(ok(1250));
    expect(parseAmount('12,05', 'USD')).toEqual(ok(1205));
    expect(parseAmount('0,5', 'USD')).toEqual(ok(50));
    expect(parseAmount(',5', 'USD')).toEqual(ok(50));
    expect(parseAmount('12,', 'USD')).toEqual(ok(1200));
    expect(parseAmount('0.01', 'USD')).toEqual(ok(1));
  });

  it('rejects ambiguous separators instead of guessing', () => {
    expect(parseAmount('1.250.000', 'UZS')).toEqual(fail('invalid'));
    expect(parseAmount('1,250,000', 'UZS')).toEqual(fail('invalid'));
    expect(parseAmount('1 250,000.50', 'UZS')).toEqual(fail('invalid'));
    expect(parseAmount('1.250', 'UZS')).toEqual(fail('too_precise')); // three decimals: not a thousands dot
    expect(parseAmount('12.505', 'USD')).toEqual(fail('too_precise'));
  });

  it('rejects malformed groups', () => {
    expect(parseAmount('15 0000', 'UZS')).toEqual(fail('invalid'));
    expect(parseAmount('1 50 000', 'UZS')).toEqual(fail('invalid'));
    expect(parseAmount('1234 567', 'UZS')).toEqual(fail('invalid'));
    expect(parseAmount('150  000', 'UZS')).toEqual(fail('invalid'));
    expect(parseAmount(' 150 000 ', 'UZS')).toEqual(ok(15_000_000));
  });

  it('rejects garbage', () => {
    for (const text of ['abc', '12a', '1e5', '0x10', '+5', '5-', '.', ',', '--5', '1,2,3', 'Infinity', 'NaN', '٣', '１２', '12 soʻm', '$12']) {
      expect(parseAmount(text, 'UZS'), text).toMatchObject({ ok: false });
    }
  });

  it('distinguishes empty input', () => {
    expect(parseAmount('', 'UZS')).toEqual(fail('empty'));
    expect(parseAmount('   ', 'UZS')).toEqual(fail('empty'));
  });

  it('allows a minus only when asked (opening balance, adjustment)', () => {
    expect(parseAmount('-3 000', 'UZS')).toEqual(fail('negative'));
    expect(parseAmount('-3 000', 'UZS', { allowNegative: true })).toEqual(ok(-300_000));
    expect(parseAmount('−3 000,25', 'UZS', { allowNegative: true })).toEqual(ok(-300_025));
    expect(parseAmount('-', 'UZS', { allowNegative: true })).toEqual(fail('invalid'));
    expect(parseAmount('-0', 'UZS', { allowNegative: true })).toEqual(ok(0));
  });

  it('respects zero-exponent currencies', () => {
    expect(parseAmount('1 500', 'JPY')).toEqual(ok(1500));
    expect(parseAmount('1500,5', 'JPY')).toEqual(fail('too_precise'));
    expect(parseAmount('1500,', 'JPY')).toEqual(ok(1500));
  });

  it('is exact for large values and refuses what JSON numbers cannot carry', () => {
    // 90 071 992 547 409,91 soʻm = Number.MAX_SAFE_INTEGER tiyin.
    expect(parseAmount('90 071 992 547 409,91', 'UZS')).toEqual(ok(MAX_MINOR));
    expect(parseAmount('90071992547409,92', 'UZS')).toEqual(fail('too_large'));
    expect(parseAmount('999 999 999 999 999 999', 'UZS')).toEqual(fail('too_large'));
    expect(parseAmount('12 345 678 901,23', 'UZS')).toEqual(ok(1_234_567_890_123n));
    // A float would turn 0.29 * 100 into 28.999999999999996.
    expect(parseAmount('0,29', 'USD')).toEqual(ok(29));
    expect(parseAmount('1 234 567,89', 'USD')).toEqual(ok(123_456_789));
  });
});

describe('formatAmountInput (live typing)', () => {
  const type = (text: string, currency = 'UZS', allowNegative = false) => formatAmountInput(text, currency, { allowNegative });

  it('groups digits as they are typed', () => {
    expect(type('1')).toBe('1');
    expect(type('1500')).toBe('1 500');
    expect(type('150000')).toBe('150 000');
    expect(type('1250000')).toBe('1 250 000');
  });

  it('regroups after a digit is deleted in the middle', () => {
    expect(type('150 00')).toBe('15 000');
    expect(type('1 25 000')).toBe('125 000');
  });

  it('turns a point into a comma and limits decimals to the currency exponent', () => {
    expect(type('12.')).toBe('12,');
    expect(type('12.5', 'USD')).toBe('12,5');
    expect(type('12,50', 'USD')).toBe('12,50');
    expect(type('12,505', 'USD')).toBeNull();
    expect(type(',')).toBe('0,');
    expect(type('1500,', 'JPY')).toBeNull();
  });

  it('refuses letters, a second separator and a misplaced minus', () => {
    expect(type('12a')).toBeNull();
    expect(type('1,2,')).toBeNull();
    expect(type('1.2.')).toBeNull();
    expect(type('-5')).toBeNull();
    expect(type('5-', 'UZS', true)).toBeNull();
  });

  it('keeps a leading minus when negatives are allowed', () => {
    expect(type('-', 'UZS', true)).toBe('-');
    expect(type('-1500', 'UZS', true)).toBe('-1 500');
  });

  it('drops leading zeros and refuses values past the safe range', () => {
    expect(type('000150')).toBe('150');
    expect(type('0')).toBe('0');
    expect(type('')).toBe('');
    expect(type('900719925474099')).toBeNull();
  });

  it('produces text that parseAmount accepts', () => {
    for (const raw of ['1', '12345', '1234567,5', '0,05', '999999999999']) {
      const text = type(raw)!;
      expect(parseAmount(text, 'UZS').ok, raw).toBe(true);
    }
  });
});

describe('minorToInput', () => {
  it('formats minor units for editing', () => {
    expect(minorToInput(15_000_000, 'UZS')).toBe('150 000');
    expect(minorToInput(125_000_050, 'UZS')).toBe('1 250 000,50');
    expect(minorToInput(1250, 'USD')).toBe('12,50');
    expect(minorToInput(5, 'USD')).toBe('0,05');
    expect(minorToInput(-300_000, 'UZS')).toBe('-3 000');
    expect(minorToInput(1500, 'JPY')).toBe('1 500');
  });

  it('round-trips through parseAmount', () => {
    for (const minor of [0, 1, 99, 100, 15_000_000, 125_000_050, Number.MAX_SAFE_INTEGER, -300_025]) {
      expect(parseAmount(minorToInput(minor, 'UZS'), 'UZS', { allowNegative: true })).toEqual(ok(minor));
    }
  });
});

describe('minorToNumber', () => {
  it('converts within the safe range and throws outside it', () => {
    expect(minorToNumber(15_000_000n)).toBe(15_000_000);
    expect(minorToNumber(-5n)).toBe(-5);
    expect(() => minorToNumber(MAX_MINOR + 1n)).toThrow(RangeError);
  });
});

describe('caret helpers', () => {
  it('keeps the caret after the same digit when grouping changes', () => {
    // Typing "0" at the end of "150" gives raw "1500" (caret 4) → shown "1 500", caret after the last digit.
    expect(caretAfterDigits('1 500', digitsBefore('1500', 4))).toBe(5);
    // Caret after "15" in raw "1500" → after "15" in "1 500" (index 3, past the space).
    expect(caretAfterDigits('1 500', digitsBefore('1500', 2))).toBe(3);
    expect(caretAfterDigits('1 500', 0)).toBe(0);
  });
});
