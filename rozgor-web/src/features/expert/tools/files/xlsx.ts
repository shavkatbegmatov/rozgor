/**
 * An XLSX workbook → its worksheets as text tables. Reads only `xl/workbook.xml`, its relationships,
 * the shared strings and styles (both optional) and the worksheets; never fetches or evaluates
 * anything from the file (formulas give their cached value).
 *
 *   parts     Sheets in workbook order, hidden ones included, chart sheets skipped; a relationship
 *             target may be absolute (`/xl/…`) or relative to `xl/`. A missing workbook,
 *             relationship or sheet part, malformed XML or a DOCTYPE is corrupt. The declared sizes of
 *             everything read must fit `MAX_INFLATED_BYTES`, and inflating holds to them (zip.ts).
 *   XML       DOMParser, elements matched by local name, so a prefix (`x:row`) changes nothing.
 *   rows      Each kept row's number is its `r` (as Excel shows it), else the one after the previous row.
 *   cells     Position from `r` (sparse rows and columns), else the next column. Shared, rich-text and
 *             inline strings (phonetic runs left out), `_xHHHH_` escapes decoded; booleans TRUE/FALSE;
 *             errors as written; numbers as decimal strings and dates as text (number.ts), chosen by
 *             the cell's style (`cellXfs[s].numFmtId`) and the workbook's 1900/1904 system.
 */

import { builtinDateKind, formatDateKind, isoToDate, normalizeNumber, serialToDate, type DateKind } from './number';
import { TableBuilder, type Limits, type Table } from './table';
import { ReadError, type Budget, type Zip, type ZipEntry } from './zip';

/** Everything inflated from one workbook together (zip-bomb guard). */
export const MAX_INFLATED_BYTES = 100 * 1024 * 1024;

export interface Sheet extends Table {
  name: string;
}

interface Cells {
  strings: string[];
  kinds: DateKind[];
  date1904: boolean;
}

const corrupt = () => new ReadError('corrupt');

/** The workbook's non-empty sheets. `namedXlsx`: the file name says XLSX (a zip without a workbook is then corrupt). */
export async function readXlsx(zip: Zip, limits: Limits, namedXlsx: boolean): Promise<Sheet[]> {
  const workbookEntry = zip.get('xl/workbook.xml');
  if (!workbookEntry) {
    // XLSB, ODS (and EPUB), or another zip altogether.
    if (zip.get('xl/workbook.bin') || zip.get('mimetype')) throw new ReadError('unsupported');
    const xlsxLike = namedXlsx || [...zip.entries.keys()].some((k) => k.startsWith('xl/'));
    throw new ReadError(xlsxLike ? 'corrupt' : 'unsupported');
  }
  const relsEntry = zip.get('xl/_rels/workbook.xml.rels');
  if (!relsEntry) throw corrupt();
  const budget: Budget = { left: MAX_INFLATED_BYTES };
  const workbook = await readXml(zip, workbookEntry, budget);
  const rels = await readXml(zip, relsEntry, budget);
  if (workbook.documentElement.localName !== 'workbook') throw corrupt();

  const targets = new Map<string, { type: string; path: string }>();
  for (const rel of children(rels.documentElement, 'Relationship')) {
    const id = rel.getAttribute('Id');
    const target = rel.getAttribute('Target');
    if (id && target && rel.getAttribute('TargetMode') !== 'External') targets.set(id, { type: rel.getAttribute('Type') ?? '', path: resolvePart(target) });
  }
  const byType = (suffix: string) => [...targets.values()].find((t) => t.type.endsWith(suffix))?.path;
  const stringsEntry = zip.get(byType('/sharedStrings') ?? 'xl/sharedStrings.xml');
  const stylesEntry = zip.get(byType('/styles') ?? 'xl/styles.xml');

  const parts: { name: string; entry: ZipEntry }[] = [];
  const list = first(workbook, 'sheets');
  for (const sheet of list ? children(list, 'sheet') : []) {
    const id = [...sheet.attributes].find((a) => a.localName === 'id' && a.namespaceURI)?.value;
    const target = id === undefined ? undefined : targets.get(id);
    if (!target) throw corrupt();
    if (!target.type.endsWith('/worksheet')) continue;
    const entry = zip.get(target.path);
    if (!entry) throw corrupt();
    parts.push({ name: sheet.getAttribute('name') ?? '', entry });
  }
  const declared = [stringsEntry, stylesEntry, ...parts.map((p) => p.entry)].reduce((n, e) => n + (e?.size ?? 0), 0);
  if (declared > budget.left) throw corrupt();

  const date1904 = /^(?:1|true)$/.test(first(workbook, 'workbookPr')?.getAttribute('date1904') ?? '');
  const strings = stringsEntry ? children((await readXml(zip, stringsEntry, budget)).documentElement, 'si').map(richText) : [];
  const kinds = stylesEntry ? readStyles(await readXml(zip, stylesEntry, budget)) : [];
  const cells: Cells = { strings, kinds, date1904 };
  const sheets: Sheet[] = [];
  for (const { name, entry } of parts) {
    const table = readSheet(await readXml(zip, entry, budget), cells, limits);
    if (table.rows.length > 0) sheets.push({ name, ...table });
  }
  return sheets;
}

// ── XML ─────────────────────────────────────────────────────────────────────

/** A DOCTYPE in the prolog: no spreadsheet part has one, and entity tricks start there. */
const DOCTYPE = /^\s*(?:<\?[\s\S]*?\?>\s*|<!--[\s\S]*?-->\s*)*<!DOCTYPE/;

async function readXml(zip: Zip, entry: ZipEntry, budget: Budget): Promise<Document> {
  const bytes = await zip.read(entry, budget);
  const encoding = bytes[0] === 0xff && bytes[1] === 0xfe ? 'utf-16le' : bytes[0] === 0xfe && bytes[1] === 0xff ? 'utf-16be' : 'utf-8';
  const text = new TextDecoder(encoding).decode(bytes);
  if (DOCTYPE.test(text)) throw corrupt();
  const doc = new DOMParser().parseFromString(text, 'application/xml');
  if (doc.getElementsByTagNameNS('*', 'parsererror').length > 0) throw corrupt();
  return doc;
}

function first(root: Document | Element, name: string): Element | null {
  return root.getElementsByTagNameNS('*', name)[0] ?? null;
}

function children(parent: Element, name: string): Element[] {
  const out: Element[] = [];
  for (let el = parent.firstElementChild; el; el = el.nextElementSibling) if (el.localName === name) out.push(el);
  return out;
}

/** A relationship target as a zip entry name (relative ones are relative to `xl/`). */
function resolvePart(target: string): string {
  let t = target.replace(/\\/g, '/');
  try {
    t = decodeURIComponent(t);
  } catch {
    // Not percent-encoded after all.
  }
  const out: string[] = [];
  for (const seg of (t.startsWith('/') ? t : `xl/${t}`).split('/')) {
    if (seg === '..') out.pop();
    else if (seg !== '.' && seg !== '') out.push(seg);
  }
  return out.join('/');
}

// ── Strings and styles ──────────────────────────────────────────────────────

const unescapeX = (s: string) => s.replace(/_x([0-9A-Fa-f]{4})_/g, (_, hex: string) => String.fromCharCode(Number.parseInt(hex, 16)));

/** `<si>` / `<is>`: plain `<t>` or rich-text runs `<r><t>`; phonetic runs (`<rPh>`) are not text. */
function richText(el: Element): string {
  let s = '';
  for (let c = el.firstElementChild; c; c = c.nextElementSibling) {
    if (c.localName === 't') s += c.textContent;
    else if (c.localName === 'r') for (const t of children(c, 't')) s += t.textContent;
  }
  return unescapeX(s);
}

/** `cellXfs` index → whether its number format shows a date or time. */
function readStyles(doc: Document): DateKind[] {
  const custom = new Map<number, DateKind>();
  const fmts = first(doc, 'numFmts');
  for (const fmt of fmts ? children(fmts, 'numFmt') : []) {
    custom.set(Number.parseInt(fmt.getAttribute('numFmtId') ?? '', 10), formatDateKind(fmt.getAttribute('formatCode') ?? ''));
  }
  const xfs = first(doc, 'cellXfs');
  return (xfs ? children(xfs, 'xf') : []).map((xf) => {
    const id = Number.parseInt(xf.getAttribute('numFmtId') ?? '0', 10);
    return custom.get(id) ?? builtinDateKind(id);
  });
}

// ── Worksheets ──────────────────────────────────────────────────────────────

function readSheet(doc: Document, cells: Cells, limits: Limits): Table {
  const table = new TableBuilder(limits);
  const data = first(doc, 'sheetData');
  for (let row = data?.firstElementChild ?? null; row; row = row.nextElementSibling) {
    if (row.localName !== 'row') continue;
    let col = -1;
    for (let c = row.firstElementChild; c; c = c.nextElementSibling) {
      if (c.localName !== 'c') continue;
      col = columnOf(c.getAttribute('r')) ?? col + 1;
      table.put(col, cellText(c, cells));
    }
    // The row's own number (`r`, 1-based), else the one after the previous row.
    const r = Number.parseInt(row.getAttribute('r') ?? '', 10);
    if (!table.endRow(Number.isSafeInteger(r) && r > 0 ? r : undefined)) break;
  }
  return table.finish();
}

/** "C5" → 2 (null: no usable reference). */
function columnOf(ref: string | null): number | null {
  const m = ref ? /^([A-Za-z]{1,3})\d*$/.exec(ref) : null;
  if (!m) return null;
  let col = 0;
  for (const ch of m[1]!.toUpperCase()) col = col * 26 + ch.charCodeAt(0) - 64;
  return col - 1;
}

function cellText(c: Element, cells: Cells): string {
  let v: Element | null = null;
  let inline: Element | null = null;
  for (let el = c.firstElementChild; el; el = el.nextElementSibling) {
    if (el.localName === 'v') v = el;
    else if (el.localName === 'is') inline = el;
  }
  const raw = v?.textContent ?? '';
  const type = c.getAttribute('t') ?? 'n';
  if (type === 'inlineStr') return inline ? richText(inline) : unescapeX(raw);
  if (type === 'str') return unescapeX(raw);
  if (type === 'e') return raw;
  if (!v) return '';
  if (type === 's') {
    const i = /^\s*\d+\s*$/.test(raw) ? Number.parseInt(raw, 10) : -1;
    const s = cells.strings[i];
    if (s === undefined) throw corrupt();
    return s;
  }
  if (type === 'b') return /^\s*(?:1|true)\s*$/i.test(raw) ? 'TRUE' : /^\s*(?:0|false)\s*$/i.test(raw) ? 'FALSE' : raw;
  const kind = cells.kinds[Number.parseInt(c.getAttribute('s') ?? '0', 10)] ?? 0;
  if (type === 'd') return isoToDate(raw, kind === 2);
  if (kind !== 0) {
    const date = serialToDate(raw, cells.date1904, kind === 2);
    if (date !== null) return date;
  }
  return normalizeNumber(raw) ?? raw;
}
