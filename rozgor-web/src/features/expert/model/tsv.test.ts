import { describe, expect, it } from 'vitest';
import { amount, guardText, text, toTsv } from './tsv';

describe('TSV', () => {
  it('guards text that a spreadsheet would run, like the server CSV', () => {
    expect(guardText('=SUM(A1)')).toBe("'=SUM(A1)");
    expect(guardText('+998 90')).toBe("'+998 90");
    expect(guardText('-qarz')).toBe("'-qarz");
    expect(guardText('@me')).toBe("'@me");
    expect(guardText('\tx')).toBe("'\tx");
    expect(guardText('\rx')).toBe("'\rx");
    expect(guardText('non 2=2')).toBe('non 2=2');
  });

  it('never guards numbers', () => {
    expect(amount(-15_000_000, 'UZS')).toEqual({ kind: 'number', value: '-150000,00' });
    expect(amount(5, 'USD')).toEqual({ kind: 'number', value: '0,05' });
    expect(amount(-1250, 'KRW')).toEqual({ kind: 'number', value: '-1250' });
    expect(toTsv([[amount(-5, 'UZS')]])).toBe('-0,05');
  });

  it('quotes cells with tabs, line breaks and quotes', () => {
    expect(toTsv([[text('a\tb'), text('say "hi"'), text('one\ntwo')]])).toBe('"a\tb"\t"say ""hi"""\t"one\ntwo"');
    expect(toTsv([[text('=1\t2')]])).toBe(`"'=1\t2"`);
  });

  it('joins rows with CRLF', () => {
    expect(toTsv([[text('Sana'), text('Summa')], [text('2026-11-14'), amount(100, 'UZS')]])).toBe('Sana\tSumma\r\n2026-11-14\t1,00');
  });
});
