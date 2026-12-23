/// <reference types="node" />
import { crc32, deflateRawSync } from 'node:zlib';
import { describe, expect, it, vi } from 'vitest';
import { MAX_FILE_BYTES, readTableFile, type ReadTableResult } from './readTable';
import { MAX_INFLATED_BYTES, readXlsx } from './xlsx';
import { Zip } from './zip';

// ── A test-only zip writer ──────────────────────────────────────────────────

interface Part {
  name: string;
  data: string | Uint8Array;
  /** Stored (method 0) instead of deflated. */
  store?: boolean;
  /** Declared uncompressed size, when it should lie. */
  size?: number;
  flags?: number;
  method?: number;
}

function zip(parts: Part[]): Uint8Array<ArrayBuffer> {
  const enc = new TextEncoder();
  const chunks: Uint8Array[] = [];
  const central: Uint8Array[] = [];
  let offset = 0;
  for (const p of parts) {
    const raw = typeof p.data === 'string' ? enc.encode(p.data) : p.data;
    const body = p.store ? raw : new Uint8Array(deflateRawSync(raw));
    const name = enc.encode(p.name);
    const method = p.method ?? (p.store ? 0 : 8);
    const fields = (v: DataView, at: number) => {
      v.setUint16(at, 20, true);
      v.setUint16(at + 2, p.flags ?? 0x800, true);
      v.setUint16(at + 4, method, true);
      v.setUint32(at + 10, crc32(raw), true);
      v.setUint32(at + 14, body.length, true);
      v.setUint32(at + 18, p.size ?? raw.length, true);
      v.setUint16(at + 22, name.length, true);
    };
    const local = new Uint8Array(30 + name.length + body.length);
    const lv = new DataView(local.buffer);
    lv.setUint32(0, 0x04034b50, true);
    fields(lv, 4);
    local.set(name, 30);
    local.set(body, 30 + name.length);
    const entry = new Uint8Array(46 + name.length);
    const cv = new DataView(entry.buffer);
    cv.setUint32(0, 0x02014b50, true);
    cv.setUint16(4, 20, true);
    fields(cv, 6);
    cv.setUint32(42, offset, true);
    entry.set(name, 46);
    chunks.push(local);
    central.push(entry);
    offset += local.length;
  }
  const size = central.reduce((n, c) => n + c.length, 0);
  const end = new Uint8Array(22);
  const ev = new DataView(end.buffer);
  ev.setUint32(0, 0x06054b50, true);
  ev.setUint16(8, parts.length, true);
  ev.setUint16(10, parts.length, true);
  ev.setUint32(12, size, true);
  ev.setUint32(16, offset, true);
  const all = [...chunks, ...central, end];
  const out = new Uint8Array(all.reduce((n, c) => n + c.length, 0));
  let at = 0;
  for (const c of all) {
    out.set(c, at);
    at += c.length;
  }
  return out;
}

// ── Workbook fixtures (synthetic) ───────────────────────────────────────────

const MAIN = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main';
const R = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships';
const PKG = 'http://schemas.openxmlformats.org/package/2006/relationships';
const XML = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n';

interface SheetSpec {
  name: string;
  /** Inner XML of `<sheetData>`. */
  data: string;
  state?: string;
  /** Relationship target (default `worksheets/sheetN.xml`). */
  target?: string;
}

interface BookSpec {
  sheets: SheetSpec[];
  /** `<si>` elements. */
  strings?: string;
  /** Inner XML of `<styleSheet>`. */
  styles?: string;
  date1904?: boolean;
  /** Stored entries instead of deflated. */
  store?: boolean;
  extra?: Part[];
}

const sheetXml = (data: string) => `${XML}<worksheet xmlns="${MAIN}" xmlns:r="${R}"><dimension ref="A1"/><sheetData>${data}</sheetData></worksheet>`;

function book(spec: BookSpec): Part[] {
  const rels: string[] = [];
  const parts: Part[] = [{ name: '[Content_Types].xml', data: `${XML}<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>` }];
  const sheets = spec.sheets.map((s, i) => {
    const target = s.target ?? `worksheets/sheet${i + 1}.xml`;
    rels.push(`<Relationship Id="rId${i + 1}" Type="${R}/worksheet" Target="${target}"/>`);
    parts.push({ name: new URL(target, 'file:///xl/').pathname.slice(1), data: sheetXml(s.data) });
    return `<sheet name="${s.name}" sheetId="${i + 1}"${s.state ? ` state="${s.state}"` : ''} r:id="rId${i + 1}"/>`;
  });
  if (spec.strings !== undefined) {
    rels.push(`<Relationship Id="rIdS" Type="${R}/sharedStrings" Target="sharedStrings.xml"/>`);
    parts.push({ name: 'xl/sharedStrings.xml', data: `${XML}<sst xmlns="${MAIN}">${spec.strings}</sst>` });
  }
  if (spec.styles !== undefined) {
    rels.push(`<Relationship Id="rIdT" Type="${R}/styles" Target="styles.xml"/>`);
    parts.push({ name: 'xl/styles.xml', data: `${XML}<styleSheet xmlns="${MAIN}">${spec.styles}</styleSheet>` });
  }
  parts.push(
    {
      name: 'xl/workbook.xml',
      data: `${XML}<workbook xmlns="${MAIN}" xmlns:r="${R}"><workbookPr${spec.date1904 ? ' date1904="1"' : ''}/><sheets>${sheets.join('')}</sheets></workbook>`,
    },
    { name: 'xl/_rels/workbook.xml.rels', data: `${XML}<Relationships xmlns="${PKG}">${rels.join('')}</Relationships>` },
    ...(spec.extra ?? []),
  );
  return spec.store ? parts.map((p) => ({ ...p, store: true })) : parts;
}

const file = (bytes: Uint8Array<ArrayBuffer>, name = 'statement.xlsx') => new File([bytes], name);
const read = (parts: Part[], name?: string) => readTableFile(file(zip(parts), name));

function rowsOf(result: ReadTableResult, sheet = 0): string[][] {
  if (!result.ok) throw new Error(`expected a table, got ${result.error}`);
  expect(result.kind).toBe('xlsx');
  return result.sheets[sheet]!.rows;
}

/** Number formats: 0 General, 1 built-in 14 (date), 2 custom date, 3 built-in 22 (date+time), 4 built-in 20 (time), 5 custom "#,##0.00", 6 custom with time. */
const STYLES =
  '<numFmts count="3"><numFmt numFmtId="164" formatCode="dd\\.mm\\.yyyy"/><numFmt numFmtId="165" formatCode="#,##0.00\\ &quot;soʻm&quot;"/><numFmt numFmtId="166" formatCode="dd/mm/yyyy\\ hh:mm"/></numFmts>' +
  '<cellStyleXfs count="1"><xf numFmtId="14"/></cellStyleXfs>' +
  '<cellXfs count="7"><xf numFmtId="0"/><xf numFmtId="14" applyNumberFormat="1"/><xf numFmtId="164"/><xf numFmtId="22"/><xf numFmtId="20"/><xf numFmtId="165"/><xf numFmtId="166"/></cellXfs>' +
  '<dxfs count="1"><dxf><numFmt numFmtId="165" formatCode="yyyy"/></dxf></dxfs>';

// ── Cells ───────────────────────────────────────────────────────────────────

describe('xlsx cells', () => {
  it('reads shared, rich-text and inline strings, phonetic runs left out, escapes decoded', async () => {
    const strings =
      '<si><t>Sana</t></si>' +
      '<si><r><rPr><b/></rPr><t>Oʻzbek</t></r><r><t xml:space="preserve"> matn</t></r><rPh sb="0" eb="1"><t>FURIGANA</t></rPh></si>' +
      '<si><t xml:space="preserve">  boʻsh joy  </t></si>' +
      '<si><t>A_x000D__x000A_B_x005F_x0041_</t></si>';
    const data =
      '<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c><c r="C1" t="s"><v>2</v></c><c r="D1" t="s"><v>3</v></c></row>' +
      '<row r="2"><c r="A2" t="inlineStr"><is><t>Inline</t></is></c><c r="B2" t="inlineStr"><is><r><t>Ri</t></r><r><t>ch</t></r></is></c><c r="C2" t="str"><f>A2&amp;"!"</f><v>Inline!</v></c><c r="D2" t="b"><v>1</v></c><c r="E2" t="b"><v>0</v></c><c r="F2" t="e"><v>#N/A</v></c></row>';
    expect(rowsOf(await read(book({ sheets: [{ name: 'S', data }], strings })))).toEqual([
      ['Sana', 'Oʻzbek matn', '  boʻsh joy  ', 'A\r\nB_x0041_', '', ''],
      ['Inline', 'Rich', 'Inline!', 'TRUE', 'FALSE', '#N/A'],
    ]);
  });

  it('writes numbers as decimal strings, never through a float', async () => {
    const data =
      '<row r="1"><c r="A1"><v>150000.10000000001</v></c><c r="B1"><v>0.30000000000000004</v></c><c r="C1" s="5"><v>1234.5600000000002</v></c><c r="D1"><v>1.5E5</v></c><c r="E1"><v>2.5E-3</v></c><c r="F1"><v>-0</v></c><c r="G1" t="n"><v>-150000.5</v></c></row>' +
      '<row r="2"><c r="A2"><f>SUM(A1:B1)</f><v>150000.40000000002</v></c><c r="B2"><f>NOW()</f></c><c r="C2" s="9"><v>7</v></c></row>';
    expect(rowsOf(await read(book({ sheets: [{ name: 'S', data }], styles: STYLES })))).toEqual([
      ['150000.1', '0.3', '1234.56', '150000', '0.0025', '0', '-150000.5'],
      ['150000.4', '', '7', '', '', '', ''],
    ]);
  });

  it('writes dates by the cell style: built-in, custom, date and time, time only', async () => {
    const data =
      '<row r="1"><c r="A1" s="1"><v>46338</v></c><c r="B1" s="2"><v>46338</v></c><c r="C1" s="3"><v>46338.604166666664</v></c><c r="D1" s="4"><v>0.604166666666667</v></c><c r="E1" s="6"><v>46338.5</v></c><c r="F1" s="1"><v>46338.75</v></c><c r="G1" s="0"><v>46338</v></c></row>' +
      '<row r="2"><c r="A2" s="1"><v>59</v></c><c r="B2" s="1"><v>60</v></c><c r="C2" s="1"><v>61</v></c><c r="D2" s="1" t="d"><v>2026-11-12T00:00:00</v></c><c r="E2" s="3" t="d"><v>2026-11-12T14:30:00</v></c><c r="F2" s="1"><v>-5</v></c></row>';
    expect(rowsOf(await read(book({ sheets: [{ name: 'S', data }], styles: STYLES })))).toEqual([
      ['2026-11-12', '2026-11-12', '2026-11-12 14:30:00', '14:30:00', '2026-11-12 12:00:00', '2026-11-12 18:00:00', '46338'],
      ['1900-02-28', '1900-02-29', '1900-03-01', '2026-11-12', '2026-11-12 14:30:00', '-5', ''],
    ]);
  });

  it('follows the 1904 date system', async () => {
    const data = '<row><c s="1"><v>44876</v></c><c s="1"><v>0</v></c></row>';
    expect(rowsOf(await read(book({ sheets: [{ name: 'S', data }], styles: STYLES, date1904: true })))).toEqual([['2026-11-12', '1904-01-01']]);
  });

  it('places cells by their reference: sparse rows and columns, sequential without one', async () => {
    const data =
      '<row r="2"><c r="C2"><v>1</v></c></row>' +
      '<row r="5"><c r="A5"><v>2</v></c><c><v>3</v></c><c r="E5"><v>4</v></c><c><v>5</v></c></row>' +
      '<row r="7"><c r="B7" s="1"/></row>' +
      '<row><c><v>6</v></c></row>';
    expect(rowsOf(await read(book({ sheets: [{ name: 'S', data }], styles: STYLES })))).toEqual([
      ['', '', '1', '', '', ''],
      ['2', '3', '', '', '4', '5'],
      ['6', '', '', '', '', ''],
    ]);
  });

  it('numbers each kept row by its r, and by position after the last known one', async () => {
    // Row 1 is blank (an empty styled cell), the title is on row 2, the header on row 4; the last
    // two rows have no r and follow row 9 (an empty row that still moves the count).
    const data =
      '<row r="1"><c r="A1" s="1"/></row>' +
      '<row r="2"><c r="A2" t="inlineStr"><is><t>Koʻchirma</t></is></c></row>' +
      '<row r="4"><c r="A4" t="inlineStr"><is><t>sana</t></is></c></row>' +
      '<row r="6"><c r="A6"><v>1</v></c></row>' +
      '<row r="9"/>' +
      '<row><c><v>2</v></c></row>' +
      '<row><c><v>3</v></c></row>';
    const result = await read(book({ sheets: [{ name: 'S', data }], styles: STYLES }));
    expect(rowsOf(result)).toEqual([['Koʻchirma'], ['sana'], ['1'], ['2'], ['3']]);
    expect(result.ok && result.sheets[0]!.lines).toEqual([2, 4, 6, 10, 11]);
  });

  it('cuts at the column and row limits and says so', async () => {
    const zipped = new Zip(zip(book({ sheets: [{ name: 'S', data: '<row><c r="A1"><v>1</v></c><c r="C1"><v>3</v></c></row><row><c r="A2"><v>2</v></c></row><row><c r="A3"><v>3</v></c></row>' }] })));
    expect(await readXlsx(zipped, { rows: 2, cols: 2 }, false)).toEqual([{ name: 'S', rows: [['1'], ['2']], lines: [1, 2], truncated: true }]);
    const wide = `<row><c r="A1"><v>1</v></c><c r="BM1"><v>65</v></c></row>`;
    const result = await read(book({ sheets: [{ name: 'S', data: wide }] }));
    expect(result.ok && result.sheets[0]).toEqual({ name: 'S', rows: [['1']], lines: [1], truncated: true });
  });
});

// ── Workbook structure ──────────────────────────────────────────────────────

describe('xlsx workbook', () => {
  it('keeps workbook order, includes hidden sheets, omits empty ones', async () => {
    const result = await read(
      book({
        sheets: [
          { name: 'Birinchi', data: '<row><c t="inlineStr"><is><t>1</t></is></c></row>', target: 'worksheets/sheet3.xml' },
          { name: 'Boʻsh', data: '<row r="1"><c r="A1" s="0"/></row><row><c t="inlineStr"><is><t>   </t></is></c></row>' },
          { name: 'Yashirin', data: '<row><c><v>2</v></c></row>', state: 'hidden', target: 'worksheets/sheet1.xml' },
        ],
      }),
    );
    expect(result.ok && result.sheets.map((s) => [s.name, s.rows])).toEqual([
      ['Birinchi', [['1']]],
      ['Yashirin', [['2']]],
    ]);
  });

  it('resolves absolute and relative relationship targets, in stored and deflated entries', async () => {
    for (const store of [false, true]) {
      const result = await read(
        book({
          store,
          sheets: [
            { name: 'A', data: '<row><c><v>1</v></c></row>', target: '/xl/worksheets/abs.xml' },
            { name: 'B', data: '<row><c><v>2</v></c></row>', target: './worksheets/../worksheets/rel.xml' },
          ],
        }),
      );
      expect(result.ok && result.sheets.map((s) => s.rows)).toEqual([[['1']], [['2']]]);
    }
  });

  it('matches elements by local name, so prefixed XML reads the same', async () => {
    const parts: Part[] = [
      {
        name: 'xl/workbook.xml',
        data: `${XML}<x:workbook xmlns:x="${MAIN}" xmlns:rel="${R}"><x:workbookPr/><x:sheets><x:sheet name="P" sheetId="1" rel:id="rId1"/></x:sheets></x:workbook>`,
      },
      {
        name: 'xl/_rels/workbook.xml.rels',
        data: `${XML}<Relationships xmlns="${PKG}"><Relationship Id="rId1" Type="${R}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="${R}/sharedStrings" Target="sharedStrings.xml"/><Relationship Id="rId3" Type="${R}/styles" Target="styles.xml"/></Relationships>`,
      },
      { name: 'xl/sharedStrings.xml', data: `${XML}<x:sst xmlns:x="${MAIN}"><x:si><x:r><x:t>Pre</x:t></x:r><x:r><x:t>fix</x:t></x:r></x:si></x:sst>` },
      { name: 'xl/styles.xml', data: `${XML}<x:styleSheet xmlns:x="${MAIN}"><x:cellXfs><x:xf numFmtId="0"/><x:xf numFmtId="14"/></x:cellXfs></x:styleSheet>` },
      {
        name: 'xl/worksheets/sheet1.xml',
        data: `${XML}<x:worksheet xmlns:x="${MAIN}"><x:sheetData><x:row r="1"><x:c r="A1" t="s"><x:v>0</x:v></x:c><x:c r="B1" s="1"><x:v>46338</x:v></x:c></x:row></x:sheetData></x:worksheet>`,
      },
    ];
    expect(rowsOf(await read(parts))).toEqual([['Prefix', '2026-11-12']]);
  });

  it('reads without shared strings or styles', async () => {
    expect(rowsOf(await read(book({ sheets: [{ name: 'S', data: '<row><c><v>46338</v></c></row>' }] })))).toEqual([['46338']]);
  });

  it('is empty when no sheet has a non-empty row', async () => {
    expect(await read(book({ sheets: [{ name: 'S', data: '' }] }))).toEqual({ ok: false, error: 'empty' });
  });
});

// ── Refusals ────────────────────────────────────────────────────────────────

describe('xlsx refusals', () => {
  const simple = () => book({ sheets: [{ name: 'S', data: '<row><c><v>1</v></c></row>' }], strings: '<si><t>x</t></si>' });
  const without = (name: string) => simple().filter((p) => p.name !== name);
  const replace = (name: string, data: string) => simple().map((p) => (p.name === name ? { ...p, data } : p));
  const corrupt = { ok: false, error: 'corrupt' };

  it('is corrupt when a required part is missing', async () => {
    expect(await read(without('xl/workbook.xml'))).toEqual(corrupt);
    expect(await read(without('xl/_rels/workbook.xml.rels'))).toEqual(corrupt);
    expect(await read(without('xl/worksheets/sheet1.xml'))).toEqual(corrupt);
  });

  it('is corrupt when XML is malformed, has a DOCTYPE, or a string index is out of range', async () => {
    expect(await read(replace('xl/workbook.xml', '<workbook><sheets>'))).toEqual(corrupt);
    expect(await read(replace('xl/worksheets/sheet1.xml', '<worksheet><sheetData><row><c></row></sheetData></worksheet>'))).toEqual(corrupt);
    expect(await read(replace('xl/sharedStrings.xml', `<!DOCTYPE sst [<!ENTITY a "aaaa">]><sst xmlns="${MAIN}"><si><t>&a;</t></si></sst>`))).toEqual(corrupt);
    expect(await read(replace('xl/worksheets/sheet1.xml', sheetXml('<row><c t="s"><v>7</v></c></row>')))).toEqual(corrupt);
  });

  it('is corrupt for Zip64, an encrypted entry or an unknown method', async () => {
    expect(await read(simple().map((p) => (p.name === 'xl/workbook.xml' ? { ...p, size: 0xffffffff } : p)))).toEqual(corrupt);
    expect(await read(simple().map((p) => (p.name === 'xl/worksheets/sheet1.xml' ? { ...p, flags: 0x801 } : p)))).toEqual(corrupt);
    expect(await read(simple().map((p) => (p.name === 'xl/worksheets/sheet1.xml' ? { ...p, method: 14 } : p)))).toEqual(corrupt);
    const truncated = zip(simple());
    expect(await readTableFile(file(truncated.slice(0, truncated.length - 30)))).toEqual(corrupt);
  });

  it('refuses by the declared sizes before inflating anything but the workbook', async () => {
    let inflated = 0;
    const Native = globalThis.DecompressionStream;
    vi.stubGlobal(
      'DecompressionStream',
      class extends Native {
        constructor(format: CompressionFormat) {
          super(format);
          inflated++;
        }
      },
    );
    try {
      // Each sheet alone fits the budget; together they do not.
      const half = MAX_INFLATED_BYTES / 2;
      const twoSheets = book({ sheets: [{ name: 'A', data: '' }, { name: 'B', data: '' }] }).map((p) => (p.name.startsWith('xl/worksheets/') ? { ...p, size: half } : p));
      expect(await read(twoSheets)).toEqual(corrupt);
      expect(inflated).toBe(2); // workbook.xml and its relationships
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('refuses a zip bomb by declared size and while inflating', async () => {
    const declared = simple().map((p) => (p.name === 'xl/worksheets/sheet1.xml' ? { ...p, size: MAX_INFLATED_BYTES } : p));
    expect(await read(declared)).toEqual(corrupt);
    // 8 MiB of padding that claims to be 2 KiB: inflating stops at the first byte too many.
    const padded = sheetXml(`<row><c><v>1</v></c></row>${' '.repeat(8 * 1024 * 1024)}`);
    const lying = simple().map((p) => (p.name === 'xl/worksheets/sheet1.xml' ? { ...p, data: padded, size: 2048 } : p));
    expect(await read(lying)).toEqual(corrupt);
    const short = simple().map((p) => (p.name === 'xl/worksheets/sheet1.xml' ? { ...p, size: 100_000 } : p));
    expect(await read(short)).toEqual(corrupt);
  });

  it('tells a zip that is not a spreadsheet from a broken one', async () => {
    const docx: Part[] = [{ name: 'word/document.xml', data: '<document/>' }];
    expect(await read(docx, 'letter.zip')).toEqual({ ok: false, error: 'unsupported' });
    expect(await read(docx, 'statement.xlsx')).toEqual(corrupt);
    const ods: Part[] = [{ name: 'mimetype', data: 'application/vnd.oasis.opendocument.spreadsheet', store: true }, { name: 'content.xml', data: '<x/>' }];
    expect(await read(ods, 'statement.xlsx')).toEqual({ ok: false, error: 'unsupported' });
    expect(await read([{ name: 'xl/workbook.bin', data: 'binary' }], 'statement.xlsb')).toEqual({ ok: false, error: 'unsupported' });
  });
});

// ── Dispatch by signature ───────────────────────────────────────────────────

describe('readTableFile signatures and size', () => {
  const ole = (extra: number[]) => Uint8Array.from([0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1, ...new Array<number>(504).fill(0), ...extra]);
  const utf16le = (s: string) => [...s].flatMap((ch) => [ch.charCodeAt(0), 0]);

  it('names an old .xls and a password-protected .xlsx', async () => {
    expect(await readTableFile(file(ole(utf16le('Workbook')), 'old.xls'))).toEqual({ ok: false, error: 'legacy_xls' });
    expect(await readTableFile(file(ole([...utf16le('EncryptionInfo'), 0, 0, ...utf16le('EncryptedPackage')])))).toEqual({ ok: false, error: 'encrypted' });
  });

  it('refuses PDF, images and binary data', async () => {
    const enc = new TextEncoder();
    expect(await readTableFile(file(enc.encode('%PDF-1.7\n1 0 obj\n<<>>\nendobj\n'), 'statement.pdf'))).toEqual({ ok: false, error: 'unsupported' });
    const png = Uint8Array.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 0x49, 0x48, 0x44, 0x52, 0, 0, 1, 0, 0, 0, 1, 0, 8, 6, 0, 0, 0]);
    expect(await readTableFile(file(png, 'scan.png'))).toEqual({ ok: false, error: 'unsupported' });
    const noise = Uint8Array.from({ length: 4096 }, (_, i) => (i * 7919 + 13) % 256);
    expect(await readTableFile(file(noise, 'statement.csv'))).toEqual({ ok: false, error: 'unsupported' });
  });

  it('refuses an oversized file before reading it', async () => {
    const huge = {
      size: MAX_FILE_BYTES + 1,
      name: 'big.csv',
      // Only its first bytes are looked at (a chat export may be larger: telegram.test.ts).
      slice: () => new Blob(['PK']),
      arrayBuffer: () => Promise.reject(new Error('must not be read')),
    } as unknown as Blob & { name: string };
    expect(await readTableFile(huge)).toEqual({ ok: false, error: 'too_large' });
    expect(await readTableFile(new Blob([new Uint8Array(MAX_FILE_BYTES + 1)]))).toEqual({ ok: false, error: 'too_large' });
  });

  it('decides by content, not by name', async () => {
    const xlsx = await readTableFile(file(zip(book({ sheets: [{ name: 'S', data: '<row><c><v>1</v></c></row>' }] })), 'statement.csv'));
    expect(xlsx.ok && xlsx.kind).toBe('xlsx');
    const csv = await readTableFile(file(new TextEncoder().encode('a;b\n1;2\n'), 'statement.xlsx'));
    expect(csv.ok && csv.kind).toBe('csv');
  });

  it('never throws, whatever the blob does', async () => {
    const broken = { size: 10, arrayBuffer: () => Promise.reject(new Error('gone')) } as unknown as Blob;
    expect(await readTableFile(broken)).toEqual({ ok: false, error: 'corrupt' });
  });
});
