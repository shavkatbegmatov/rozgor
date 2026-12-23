/**
 * A picked file or pasted text → rectangular tables of strings, for the bank statement import.
 * Never throws: every failure is one of `ReadTableError`; the UI maps the codes to texts.
 *
 *   dispatch  By content: the OLE signature is an old .xls (or, with an `EncryptedPackage` stream, a
 *             password-protected .xlsx); `%PDF` and binary data are unsupported; a zip is read as
 *             XLSX (xlsx.ts); text that starts with `{` is a Telegram chat export (telegram.ts); text
 *             that starts with `<` is unsupported (HTML or XML saved as ".xls"), a Telegram export in
 *             its HTML format named apart, as the same chat exported as JSON is read; anything else is
 *             delimited text (csv.ts). The name only breaks one tie: a zip without a workbook named
 *             .xlsx/.xlsm is corrupt rather than unsupported.
 *   limits    The file size is checked before reading (a chat export, wordier than a table, may be
 *             larger). Per sheet at most `MAX_TABLE_ROWS` non-empty
 *             rows and `MAX_TABLE_COLS` columns; anything cut sets `truncated` (table.ts).
 *   cells     Text exactly as a strict parser downstream needs it: numbers as decimal strings (never a
 *             float), dates as "YYYY-MM-DD", "YYYY-MM-DD HH:MM:SS" or "HH:MM:SS" (number.ts).
 *   lines     Each kept row's own row number in the file (table.ts), so the UI names rows as the
 *             spreadsheet does although empty rows are dropped: XLSX — the row's `r`; text — the
 *             record's ordinal (blank records counted; an Excel `sep=` line is not, as Excel hides it);
 *             a chat — the row's place in the table made of it (a message has no number to look up).
 */

import { decodeText, parseDelimited } from './csv';
import { TableBuilder } from './table';
import { readChatExport, type ChatInfo } from './telegram';
import { readXlsx } from './xlsx';
import { ReadError, Zip } from './zip';

export const MAX_FILE_BYTES = 10 * 1024 * 1024;
export const MAX_CHAT_BYTES = 50 * 1024 * 1024;
export const MAX_TABLE_ROWS = 20_000; // non-empty rows kept per sheet
export const MAX_TABLE_COLS = 64;

export type TableKind = 'csv' | 'xlsx' | 'chat';
export interface TableSheet {
  name: string; // sheet name; '' for csv / pasted text
  rows: string[][]; // rectangular: every row as long as the widest; fully empty rows dropped
  lines: number[]; // parallel to rows: each row's 1-based number in the file, as a spreadsheet shows it
  truncated: boolean; // more rows (or columns) existed than the limits keep
  chat?: ChatInfo; // a bank bot's chat: whose card the rows are, and the messages that gave none
}
export type ReadTableError =
  | 'too_large'
  | 'empty'
  | 'legacy_xls'
  | 'encrypted'
  | 'unsupported'
  | 'corrupt'
  | 'chat_large' // a chat export over its own limit
  | 'chat_html' // a Telegram export, but in its HTML format
  | 'not_chat' // JSON that is not one exported chat
  | 'chat_empty'; // a chat without a card operation
export type ReadTableResult = { ok: true; kind: TableKind; sheets: TableSheet[] } | { ok: false; error: ReadTableError };

const LIMITS = { rows: MAX_TABLE_ROWS, cols: MAX_TABLE_COLS };

const OLE = [0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1];
const PDF = [0x25, 0x50, 0x44, 0x46];
const ZIP = [0x50, 0x4b, 0x03, 0x04];
const EMPTY_ZIP = [0x50, 0x4b, 0x05, 0x06];
const UTF8_BOM = [0xef, 0xbb, 0xbf];
/** "EncryptedPackage" as an OLE directory entry name (UTF-16LE). */
const ENCRYPTED = [...'EncryptedPackage'].flatMap((ch) => [ch.charCodeAt(0), 0]);

const fail = (error: ReadTableError): ReadTableResult => ({ ok: false, error });

/** A picked file. Decides by content (signature), the name only breaks ties. Never throws. */
export async function readTableFile(file: Blob & { name?: string }): Promise<ReadTableResult> {
  try {
    if (file.size > MAX_FILE_BYTES) {
      const json = isJson(new Uint8Array(await file.slice(0, 64).arrayBuffer()));
      if (!json || file.size > MAX_CHAT_BYTES) return fail(json ? 'chat_large' : 'too_large');
    }
    const bytes = new Uint8Array(await file.arrayBuffer());
    if (isJson(bytes)) return readChat(bytes);
    if (bytes.length > MAX_FILE_BYTES) return fail('too_large');
    if (bytes.length === 0) return fail('empty');
    if (startsWith(bytes, OLE)) return fail(contains(bytes, ENCRYPTED) ? 'encrypted' : 'legacy_xls');
    if (startsWith(bytes, PDF)) return fail('unsupported');
    if (startsWith(bytes, ZIP) || startsWith(bytes, EMPTY_ZIP)) {
      const sheets = await readXlsx(new Zip(bytes), LIMITS, /\.xls[xm]$/i.test(file.name ?? ''));
      return sheets.length > 0 ? { ok: true, kind: 'xlsx', sheets } : fail('empty');
    }
    const text = decodeText(bytes);
    if (isBinary(text)) return fail('unsupported');
    if (/^\s*</.test(text)) return fail(isTelegramHtml(text) ? 'chat_html' : 'unsupported');
    const table = parseDelimited(text, LIMITS);
    return table.rows.length > 0 ? { ok: true, kind: 'csv', sheets: [{ name: '', ...table }] } : fail('empty');
  } catch (e) {
    return fail(e instanceof ReadError ? e.code : 'corrupt');
  }
}

/** Pasted text: tab-, semicolon-, comma- or pipe-separated. */
export function readTableText(text: string): TableSheet {
  return { name: '', ...parseDelimited(text, LIMITS) };
}

/** JSON is always UTF-8; the browser's parser reports a broken file by throwing (→ corrupt). */
function readChat(bytes: Uint8Array): ReadTableResult {
  const read = readChatExport(JSON.parse(new TextDecoder().decode(bytes)), (rows) => {
    const table = new TableBuilder(LIMITS);
    for (const row of rows) {
      row.forEach((cell, col) => table.put(col, cell));
      if (!table.endRow()) break;
    }
    return table.finish();
  });
  return read.ok ? { ok: true, kind: 'chat', sheets: read.sheets } : fail(read.error);
}

/** Starts with `{` (a byte order mark and white space aside). */
function isJson(bytes: Uint8Array): boolean {
  let i = startsWith(bytes, UTF8_BOM) ? UTF8_BOM.length : 0;
  while (bytes[i] === 0x20 || (bytes[i]! >= 0x09 && bytes[i]! <= 0x0d)) i++;
  return bytes[i] === 0x7b;
}

/** messages.html of Telegram Desktop's export. */
function isTelegramHtml(text: string): boolean {
  const head = text.slice(0, 4096);
  return head.includes('page_wrap') && /chat_page|Exported Data/.test(head);
}

function startsWith(bytes: Uint8Array, sig: readonly number[]): boolean {
  return sig.every((b, i) => bytes[i] === b);
}

function contains(bytes: Uint8Array, needle: readonly number[]): boolean {
  const head = needle[0] ?? 0;
  for (let i = bytes.indexOf(head); i >= 0 && i + needle.length <= bytes.length; i = bytes.indexOf(head, i + 1)) {
    if (needle.every((b, j) => bytes[i + j] === b)) return true;
  }
  return false;
}

/** Control characters (other than tab, line breaks and form feed) or undecodable bytes in over 1% of the start. */
function isBinary(text: string): boolean {
  const n = Math.min(text.length, 65_536);
  let bad = 0;
  for (let i = 0; i < n; i++) {
    const c = text.charCodeAt(i);
    if (c < 0x09 || (c > 0x0d && c < 0x20) || (c >= 0x7f && c <= 0x9f) || c === 0xfffd) bad++;
  }
  return bad * 100 > n;
}
