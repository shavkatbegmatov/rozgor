import { describe, expect, it } from 'vitest';
import { decodeText, parseDelimited } from './csv';
import { MAX_TABLE_COLS, MAX_TABLE_ROWS, readTableFile, readTableText } from './readTable';

const HEADER = 'Дата;Сумма;Остаток;Описание';

/** windows-1251 for ASCII and the basic Cyrillic alphabet (enough for synthetic fixtures). */
function cp1251(text: string): Uint8Array {
  return Uint8Array.from([...text], (ch) => {
    const c = ch.charCodeAt(0);
    if (c < 0x80) return c;
    if (c >= 0x410 && c <= 0x44f) return c - 0x410 + 0xc0;
    if (c === 0x401) return 0xa8;
    if (c === 0x451) return 0xb8;
    throw new Error(`not in the fixture encoder: ${ch}`);
  });
}

function utf16(text: string, order: 'le' | 'be', bom: boolean): Uint8Array {
  const out: number[] = bom ? (order === 'le' ? [0xff, 0xfe] : [0xfe, 0xff]) : [];
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    out.push(...(order === 'le' ? [c & 0xff, c >> 8] : [c >> 8, c & 0xff]));
  }
  return Uint8Array.from(out);
}

const utf8 = (text: string) => new TextEncoder().encode(text);
const limits = (rows: number, cols: number) => ({ rows, cols });

describe('decodeText', () => {
  const text = `${HEADER}\r\n12.11.2026;-150000,50;1250000,00;Oʻzbekcha izoh\r\n`;

  it('follows a BOM', () => {
    expect(decodeText(Uint8Array.from([0xef, 0xbb, 0xbf, ...utf8(text)]))).toBe(text);
    expect(decodeText(utf16(text, 'le', true))).toBe(text);
    expect(decodeText(utf16(text, 'be', true))).toBe(text);
  });

  it('recognises UTF-16 without a BOM by its NUL bytes', () => {
    expect(decodeText(utf16(text, 'le', false))).toBe(text);
    expect(decodeText(utf16(text, 'be', false))).toBe(text);
  });

  it('reads strict UTF-8, and windows-1251 when the bytes are not UTF-8', () => {
    expect(decodeText(utf8(text))).toBe(text);
    const legacy = `${HEADER}\n12.11.2026;150000,00;Ёлка;Перевод\n`;
    expect(decodeText(cp1251(legacy))).toBe(legacy);
  });
});

describe('parseDelimited', () => {
  it('reads each delimiter', () => {
    const want = [
      ['a', 'b', 'c'],
      ['1', '2', '3'],
    ];
    for (const d of ['\t', ';', ',', '|']) expect(parseDelimited(`a${d}b${d}c\n1${d}2${d}3\n`, limits(10, 10)).rows).toEqual(want);
  });

  it('prefers the delimiter that is consistent, and ; over , when both are', () => {
    const bank = [HEADER, '12.11.2026;-150000,50;1250000,00;Kafe', '13.11.2026;2000000,00;3250000,00;Oylik, noyabr'].join('\n');
    expect(parseDelimited(bank, limits(10, 10)).rows[1]).toEqual(['12.11.2026', '-150000,50', '1250000,00', 'Kafe']);
    expect(parseDelimited('a;b,c', limits(10, 10)).rows).toEqual([['a', 'b,c']]);
    const commas = ['date,amount,note', '2026-11-12,150.50,"Lunch; office"', '2026-11-13,20.00,Taxi'].join('\n');
    expect(parseDelimited(commas, limits(10, 10)).rows[1]).toEqual(['2026-11-12', '150.50', 'Lunch; office']);
  });

  it('finds the table under title lines without delimiters', () => {
    const text = ['Vipiska', 'Davr: noyabr 2026', '', 'Sana\tSumma\tIzoh', '12.11.2026\t150 000,00\tKafe', '13.11.2026\t-5 000,00\tTaksi'].join('\r\n');
    expect(parseDelimited(text, limits(10, 10)).rows).toEqual([
      ['Vipiska', '', ''],
      ['Davr: noyabr 2026', '', ''],
      ['Sana', 'Summa', 'Izoh'],
      ['12.11.2026', '150 000,00', 'Kafe'],
      ['13.11.2026', '-5 000,00', 'Taksi'],
    ]);
  });

  it('lets an Excel sep= line decide, and drops it', () => {
    expect(parseDelimited('sep=,\na;b,c\n', limits(10, 10)).rows).toEqual([['a;b', 'c']]);
    expect(parseDelimited('"sep=|"\r\nx|y;z\r\n', limits(10, 10)).rows).toEqual([['x', 'y;z']]);
  });

  it('reads quoted cells with delimiters, line breaks and doubled quotes', () => {
    const text = 'a;b;c\r\n"1;2";"two\r\nlines";"say ""hi"""\r\n"";x;"tail"end\r\n';
    expect(parseDelimited(text, limits(10, 10)).rows).toEqual([
      ['a', 'b', 'c'],
      ['1;2', 'two\r\nlines', 'say "hi"'],
      ['', 'x', 'tailend'],
    ]);
  });

  it('accepts CR, LF and CRLF rows, and a last row without a break', () => {
    expect(parseDelimited('a;b\rc;d\ne;f\r\ng;h', limits(10, 10)).rows).toEqual([
      ['a', 'b'],
      ['c', 'd'],
      ['e', 'f'],
      ['g', 'h'],
    ]);
  });

  it('takes the formula guard off', () => {
    expect(parseDelimited("'=SUM(A1);'+5;'-5;'@x;'plain;'\n", limits(10, 10)).rows).toEqual([['=SUM(A1)', '+5', '-5', '@x', "'plain", "'"]]);
  });

  it('is a one-column table without any delimiter', () => {
    expect(parseDelimited('Sana\n12.11.2026\n\n13.11.2026', limits(10, 10)).rows).toEqual([['Sana'], ['12.11.2026'], ['13.11.2026']]);
  });

  it('drops empty rows and trailing empty columns, and keeps whitespace inside cells', () => {
    expect(parseDelimited('a; b ;;\n;;;\n  ;  ;;\nc;;;\n', limits(10, 10)).rows).toEqual([
      ['a', ' b '],
      ['c', ''],
    ]);
  });

  it('cuts at the limits and says so', () => {
    const cut = parseDelimited('1;2;3\n\n4;5;6\n7;8;9\n', limits(2, 2));
    expect(cut).toEqual({ rows: [['1', '2'], ['4', '5']], lines: [1, 3], truncated: true });
    expect(parseDelimited('1;2;;\n4;5;;\n', limits(2, 2)).truncated).toBe(false);
    expect(parseDelimited('1;2\n4;5\n\n\n', limits(2, 2)).truncated).toBe(false);
  });

  it('numbers each kept row as the file does: blank records counted, a quoted line break once, sep= not', () => {
    // A blank record and a title above the header, a blank one between rows, a CRLF file.
    const text = '\r\nKoʻchirma;;\r\n\r\nsana;summa;izoh\r\n03.12.2026;-1000;"ikki\r\nqator"\r\n;;\r\n04.12.2026;500;x\r\n';
    const read = parseDelimited(text, limits(10, 10));
    expect(read.rows.map((r) => r[0])).toEqual(['Koʻchirma', 'sana', '03.12.2026', '04.12.2026']);
    expect(read.lines).toEqual([2, 4, 5, 7]);
    // Excel hides its sep= directive, so the header is row 1 there and here.
    expect(parseDelimited('sep=;\n\nsana;summa\n1;2\n', limits(10, 10)).lines).toEqual([2, 3]);
    // Without any line break at the end, and with the last row cut by the limit.
    expect(parseDelimited('a\n\nb\n\n\nc', limits(10, 10)).lines).toEqual([1, 3, 6]);
    expect(parseDelimited('a\n\nb\n\n\nc', limits(2, 10)).lines).toEqual([1, 3]);
  });
});

describe('readTableText', () => {
  it('keeps at most MAX_TABLE_ROWS rows and MAX_TABLE_COLS columns', () => {
    const rows = Array.from({ length: MAX_TABLE_ROWS + 1 }, (_, i) => `${i}\tx`).join('\n');
    const read = readTableText(rows);
    expect(read.rows).toHaveLength(MAX_TABLE_ROWS);
    expect(read.rows.at(-1)).toEqual([String(MAX_TABLE_ROWS - 1), 'x']);
    expect(read.truncated).toBe(true);

    const wide = readTableText(Array.from({ length: MAX_TABLE_COLS + 1 }, (_, i) => `c${i}`).join(';'));
    expect(wide.rows[0]).toHaveLength(MAX_TABLE_COLS);
    expect(wide.truncated).toBe(true);
    expect(readTableText('a;b')).toEqual({ name: '', rows: [['a', 'b']], lines: [1], truncated: false });
  });
});

describe('readTableFile with text', () => {
  const file = (bytes: Uint8Array, name = 'statement.csv') => new File([bytes as Uint8Array<ArrayBuffer>], name);

  it('reads a windows-1251 export with a Cyrillic header', async () => {
    const bytes = cp1251(`${HEADER}\r\n12.11.2026;-150000,50;1250000,00;Оплата\r\n`);
    expect(await readTableFile(file(bytes))).toEqual({
      ok: true,
      kind: 'csv',
      sheets: [{ name: '', rows: [HEADER.split(';'), ['12.11.2026', '-150000,50', '1250000,00', 'Оплата']], lines: [1, 2], truncated: false }],
    });
  });

  it('reads UTF-8 with a BOM and UTF-16 LE', async () => {
    const text = `${HEADER}\n12.11.2026;1,00;2,00;x\n`;
    for (const bytes of [Uint8Array.from([0xef, 0xbb, 0xbf, ...utf8(text)]), utf16(text, 'le', true), utf16(text, 'le', false)]) {
      const read = await readTableFile(file(bytes));
      expect(read.ok && read.sheets[0]!.rows[0]).toEqual(HEADER.split(';'));
    }
  });

  it('is empty without a non-empty row', async () => {
    for (const text of ['', '﻿', ' \r\n;;\r\n\t\n']) expect(await readTableFile(file(utf8(text)))).toEqual({ ok: false, error: 'empty' });
  });

  it('refuses HTML and XML saved as a spreadsheet', async () => {
    expect(await readTableFile(file(utf8('<html><table><tr><td>1</td></tr></table></html>'), 'statement.xls'))).toEqual({ ok: false, error: 'unsupported' });
    expect(await readTableFile(file(utf8('﻿<?xml version="1.0"?><Workbook/>'), 'statement.xml'))).toEqual({ ok: false, error: 'unsupported' });
  });
});
