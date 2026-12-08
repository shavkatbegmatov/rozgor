import { describe, expect, it } from 'vitest';
import { builtinDateKind, formatDateKind, isoToDate, normalizeNumber, serialToDate } from './number';

describe('normalizeNumber', () => {
  it('cleans the float artefacts of binary storage by rounding the string to 15 digits', () => {
    expect(normalizeNumber('150000.10000000001')).toBe('150000.1');
    expect(normalizeNumber('0.30000000000000004')).toBe('0.3');
    expect(normalizeNumber('1234.5600000000002')).toBe('1234.56');
    expect(normalizeNumber('2.6749999999999998')).toBe('2.675');
    expect(normalizeNumber('-99999.999999999985')).toBe('-100000');
    expect(normalizeNumber('0.99999999999999999')).toBe('1');
    expect(normalizeNumber('123456789012345678')).toBe('123456789012346000');
  });

  it('expands scientific notation with string arithmetic', () => {
    expect(normalizeNumber('1.5E5')).toBe('150000');
    expect(normalizeNumber('2.5E-3')).toBe('0.0025');
    expect(normalizeNumber('-1.25e2')).toBe('-125');
    expect(normalizeNumber('1E+21')).toBe('1000000000000000000000');
    expect(normalizeNumber('7.0000000000000007E-2')).toBe('0.07');
    expect(normalizeNumber('4.5658E4')).toBe('45658');
  });

  it('keeps exact values as written, drops zeros that carry nothing, and has no negative zero', () => {
    expect(normalizeNumber('150000')).toBe('150000');
    expect(normalizeNumber('-150000.5')).toBe('-150000.5');
    expect(normalizeNumber('00012.500')).toBe('12.5');
    expect(normalizeNumber('.5')).toBe('0.5');
    expect(normalizeNumber('5.')).toBe('5');
    expect(normalizeNumber('+7')).toBe('7');
    expect(normalizeNumber(' 42 ')).toBe('42');
    expect(normalizeNumber('-0')).toBe('0');
    expect(normalizeNumber('-0.000')).toBe('0');
    expect(normalizeNumber('-0E5')).toBe('0');
  });

  it('refuses what is not a number', () => {
    for (const s of ['', '-', '.', 'abc', '1e', '1,5', '1 000', '0x10', 'NaN', 'Infinity', '1E99999', '1E-999']) expect(normalizeNumber(s)).toBeNull();
  });
});

describe('date formats', () => {
  it('knows the built-in date and time ids', () => {
    expect(builtinDateKind(0)).toBe(0);
    expect(builtinDateKind(4)).toBe(0);
    expect(builtinDateKind(49)).toBe(0);
    for (const id of [14, 15, 16, 17, 27, 30, 36, 50, 57, 58]) expect(builtinDateKind(id)).toBe(1);
    for (const id of [18, 19, 20, 21, 22, 32, 33, 45, 46, 47]) expect(builtinDateKind(id)).toBe(2);
  });

  it('reads custom codes by their tokens outside literals and brackets', () => {
    expect(formatDateKind('dd.mm.yyyy')).toBe(1);
    expect(formatDateKind('yyyy-mm-dd;@')).toBe(1);
    expect(formatDateKind('[$-419]d mmmm yyyy')).toBe(1);
    expect(formatDateKind('dd/mm/yyyy hh:mm')).toBe(2);
    expect(formatDateKind('h:mm AM/PM')).toBe(2);
    expect(formatDateKind('[h]:mm:ss')).toBe(2);
    expect(formatDateKind('[mm]:ss')).toBe(2);
    expect(formatDateKind('General')).toBe(0);
    expect(formatDateKind('#,##0.00')).toBe(0);
    expect(formatDateKind('#,##0.00 "days"')).toBe(0);
    expect(formatDateKind('[Red]0.00;[Blue]-0.00')).toBe(0);
    expect(formatDateKind('0.00\\d')).toBe(0);
    expect(formatDateKind('_-* #,##0.00_-;\\-* #,##0.00_-;_-* "-"??_-;_-@_-')).toBe(0);
    expect(formatDateKind('#,##0 [$UZS]')).toBe(0);
  });
});

describe('serialToDate', () => {
  it('maps the 1900 system around the phantom leap day', () => {
    expect(serialToDate('1', false, false)).toBe('1900-01-01');
    expect(serialToDate('59', false, false)).toBe('1900-02-28');
    expect(serialToDate('60', false, false)).toBe('1900-02-29');
    expect(serialToDate('61', false, false)).toBe('1900-03-01');
    expect(serialToDate('45658', false, false)).toBe('2025-01-01');
    expect(serialToDate('46338', false, false)).toBe('2026-11-12');
    expect(serialToDate('2958465', false, false)).toBe('9999-12-31');
  });

  it('maps the 1904 system', () => {
    expect(serialToDate('0', true, false)).toBe('1904-01-01');
    expect(serialToDate('1', true, false)).toBe('1904-01-02');
    expect(serialToDate('44196', true, false)).toBe('2025-01-01');
  });

  it('adds the time when the format or the value has one, rounded to the second with carry', () => {
    expect(serialToDate('46338', false, true)).toBe('2026-11-12 00:00:00');
    expect(serialToDate('46338.5', false, false)).toBe('2026-11-12 12:00:00');
    expect(serialToDate('46338.604166666664', false, true)).toBe('2026-11-12 14:30:00');
    expect(serialToDate('46338.60417824074', false, true)).toBe('2026-11-12 14:30:01');
    expect(serialToDate('46338.999999', false, false)).toBe('2026-11-13');
    expect(serialToDate('4.6338604166666664E4', false, true)).toBe('2026-11-12 14:30:00');
  });

  it('gives a pure time of day for a serial below 1 with a time format', () => {
    expect(serialToDate('0.604166666666667', false, true)).toBe('14:30:00');
    expect(serialToDate('0.5', true, true)).toBe('12:00:00');
    expect(serialToDate('0', false, true)).toBe('00:00:00');
  });

  it('is not a date when Excel has none to show', () => {
    expect(serialToDate('-1', false, false)).toBeNull();
    expect(serialToDate('0', false, false)).toBeNull();
    expect(serialToDate('0.25', false, false)).toBeNull();
    expect(serialToDate('2958466', false, false)).toBeNull();
    expect(serialToDate('abc', false, false)).toBeNull();
  });
});

describe('isoToDate', () => {
  it('writes ISO cells in the serial output shape', () => {
    expect(isoToDate('2026-11-12T00:00:00', false)).toBe('2026-11-12');
    expect(isoToDate('2026-11-12', true)).toBe('2026-11-12 00:00:00');
    expect(isoToDate('2026-11-12T14:30:05Z', false)).toBe('2026-11-12 14:30:05');
    expect(isoToDate('2026-11-12T14:30:05.250+05:00', false)).toBe('2026-11-12 14:30:05');
    expect(isoToDate('14:30', true)).toBe('14:30:00');
    expect(isoToDate('soon', false)).toBe('soon');
  });
});
