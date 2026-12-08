import { describe, expect, it } from 'vitest';
import { toTsv, text, amount } from '../../model/tsv';
import { normName, parseAmountText, parseCurrencyCell, parseDateCell, parseTimeCell, parseTsv, parseTypeCell, secondsOfCell, slashOrder, toMinor } from './cells';

const minor = (s: string, exponent = 2) => {
  const a = parseAmountText(s);
  if (!a.ok) return a.error;
  const m = toMinor(a, exponent);
  return m.ok ? m.minor : m.error;
};

describe('parseTsv', () => {
  it('reads quoted cells, CRLF and LF, and drops empty rows', () => {
    const { rows } = parseTsv('a\tb\r\n"x\ty"\t"say ""hi"""\n\n"two\nlines"\t\n');
    expect(rows).toEqual([
      ['a', 'b'],
      ['x\ty', 'say "hi"'],
      ['two\nlines', ''],
    ]);
  });

  it('reads back what the grid copies, formula guard included', () => {
    const tsv = toTsv([
      [text('Izoh'), text('Summa')],
      [text('=SUM(A1)'), amount(-15_000_050, 'UZS')],
      [text('tab\there'), amount(100, 'USD')],
    ]);
    expect(parseTsv(tsv).rows).toEqual([
      ['Izoh', 'Summa'],
      ['=SUM(A1)', '-150000,50'],
      ['tab\there', '1,00'],
    ]);
  });

  it('pads short rows and stops at the line limit', () => {
    expect(parseTsv('a\tb\tc\nd').rows).toEqual([
      ['a', 'b', 'c'],
      ['d', '', ''],
    ]);
    const many = Array.from({ length: 2100 }, (_, i) => String(i)).join('\n');
    const read = parseTsv(many);
    expect(read.rows).toHaveLength(2000);
    expect(read.truncated).toBe(true);
  });
});

describe('normName', () => {
  it('ignores case, apostrophe spelling, spaces and the owner separator', () => {
    const want = "naqd pul · o'g'il";
    for (const s of ['Naqd pul · Oʻgʻil', 'naqd  pul - O‘g’il', 'NAQD PUL (O`g`il)', 'Naqd pul | Oʼgʼil']) expect(normName(s)).toBe(want);
    expect(normName('Oziq-ovqat')).toBe('oziq-ovqat');
  });
});

describe('dates', () => {
  it('reads the usual formats, with or without a time', () => {
    expect(parseDateCell('12.11.2026', null)).toEqual({ ok: true, day: '2026-11-12', time: null });
    expect(parseDateCell('2.1.26', null)).toEqual({ ok: true, day: '2026-01-02', time: null });
    expect(parseDateCell('2026-11-12', null)).toEqual({ ok: true, day: '2026-11-12', time: null });
    expect(parseDateCell('12-11-2026', null)).toEqual({ ok: true, day: '2026-11-12', time: null });
    expect(parseDateCell('12.11.2026 9:05', null)).toEqual({ ok: true, day: '2026-11-12', time: '09:05' });
    expect(parseDateCell('2026-11-12T14:30:15', null)).toEqual({ ok: true, day: '2026-11-12', time: '14:30' });
  });

  it('rejects impossible dates and times', () => {
    expect(parseDateCell('31.11.2026', null)).toEqual({ ok: false, error: 'invalid' });
    expect(parseDateCell('29.02.2026', null)).toEqual({ ok: false, error: 'invalid' });
    expect(parseDateCell('12.11.2026 24:00', null)).toEqual({ ok: false, error: 'invalid' });
    expect(parseDateCell('kecha', null)).toEqual({ ok: false, error: 'invalid' });
  });

  it('never guesses the order of slashed dates', () => {
    expect(parseDateCell('03/04/2026', null)).toEqual({ ok: false, error: 'ambiguous' });
    expect(parseDateCell('03/04/2026', 'dmy')).toMatchObject({ day: '2026-04-03' });
    expect(parseDateCell('03/04/2026', 'mdy')).toMatchObject({ day: '2026-03-04' });
    // Self-evident either way.
    expect(parseDateCell('25/04/2026', null)).toMatchObject({ day: '2026-04-25' });
    expect(parseDateCell('04/25/2026', null)).toMatchObject({ day: '2026-04-25' });
  });

  it('takes the order of a column from its own evidence, or asks', () => {
    expect(slashOrder(['03/04/2026', '25/04/2026'])).toEqual({ order: 'dmy', ambiguous: false, conflict: false });
    expect(slashOrder(['03/04/2026', '04/25/2026'])).toEqual({ order: 'mdy', ambiguous: false, conflict: false });
    expect(slashOrder(['03/04/2026', '05/06/2026'])).toEqual({ order: null, ambiguous: true, conflict: false });
    expect(slashOrder(['25/04/2026', '04/25/2026'])).toEqual({ order: null, ambiguous: false, conflict: true });
    expect(slashOrder(['12.11.2026'])).toEqual({ order: null, ambiguous: false, conflict: false });
  });

  it('reads times', () => {
    expect(parseTimeCell('9:05')).toBe('09:05');
    expect(parseTimeCell('23:59:59')).toBe('23:59');
    expect(parseTimeCell('24:00')).toBeNull();
    expect(parseTimeCell('9.05')).toBeNull();
  });
});

describe('secondsOfCell', () => {
  it('reads seconds at the end of a time or date-time cell', () => {
    expect(secondsOfCell('10:15:30')).toBe(30);
    expect(secondsOfCell('2026-11-01 09:30:05')).toBe(5);
    expect(secondsOfCell('2026-11-01T09:30:05')).toBe(5);
    expect(secondsOfCell('10:15')).toBeNull();
    expect(secondsOfCell('01.11.2026')).toBeNull();
    expect(secondsOfCell('10:15:75')).toBeNaN();
  });
});

describe('amounts', () => {
  it('reads grouped, decimal and signed amounts as exact minor units', () => {
    expect(minor('150 000')).toBe(15_000_000n);
    expect(minor('150 000,50')).toBe(15_000_050n);
    expect(minor('150 000,5')).toBe(15_000_050n);
    expect(minor('1,234.56')).toBe(123_456n);
    expect(minor('1.234,56')).toBe(123_456n);
    expect(minor('1,234,567')).toBe(123_456_700n);
    expect(minor('150000.5')).toBe(15_000_050n);
    expect(minor('-3 000')).toBe(-300_000n);
    expect(minor('−3000')).toBe(-300_000n);
    expect(minor('(3 000)')).toBe(-300_000n);
    expect(minor('0,07')).toBe(7n);
    // Far beyond float precision: still exact.
    expect(minor('99 999 999 999,99')).toBe(9_999_999_999_999n);
  });

  it('takes the currency off either side and remembers it', () => {
    expect(parseAmountText('150 000 soʻm')).toMatchObject({ ok: true, int: '150000', currency: 'UZS' });
    expect(parseAmountText('150 000 сум')).toMatchObject({ currency: 'UZS' });
    expect(parseAmountText('$45.10')).toMatchObject({ int: '45', frac: '10', currency: 'USD' });
    expect(parseAmountText('-$45')).toMatchObject({ negative: true, currency: 'USD' });
    expect(parseAmountText('45 USD')).toMatchObject({ currency: 'USD' });
    expect(parseAmountText('1 200 ₽')).toMatchObject({ int: '1200', currency: 'RUB' });
  });

  it('reads a lone separator before three digits as grouping only where nothing else is valid', () => {
    expect(minor('12,345')).toBe(1_234_500n);
    expect(minor('12,345', 3)).toBe('ambiguous');
    expect(minor('0,345')).toBe('too_precise');
    expect(minor('150000.500')).toBe(15_000_050n);
    expect(minor('10,5', 0)).toBe('too_precise');
  });

  it('refuses what is not one amount', () => {
    for (const s of ['', 'abc', '1 23', '12 345,6 7', '1.2.3,4,5', '1,23,456', '12$34', '$', '--5']) expect(parseAmountText(s).ok, s).toBe(false);
  });

  it('reads currency cells', () => {
    expect(parseCurrencyCell('uzs')).toBe('UZS');
    expect(parseCurrencyCell('Soʻm')).toBe('UZS');
    expect(parseCurrencyCell('$')).toBe('USD');
    expect(parseCurrencyCell('dollar puli')).toBeNull();
  });
});

describe('types', () => {
  it('knows the three types in three languages, and refuses the rest', () => {
    expect(parseTypeCell('Xarajat')).toBe('expense');
    expect(parseTypeCell('Расход')).toBe('expense');
    expect(parseTypeCell('income')).toBe('income');
    expect(parseTypeCell('Oʻtkazma')).toBe('transfer');
    expect(parseTypeCell('Перевод')).toBe('transfer');
    expect(parseTypeCell('Qarz berish')).toBe('other');
    expect(parseTypeCell('Tuzatish')).toBe('other');
    expect(parseTypeCell('???')).toBeNull();
    expect(parseTypeCell('Харажат')).toBe('expense');
    expect(parseTypeCell('Чиқим', { expense: ['Чиқим'] })).toBe('expense');
  });
});
