/**
 * Delimited text: bytes → text → table. Pure.
 *
 *   encoding   A BOM decides (UTF-8, UTF-16 LE/BE); without one, UTF-16 is recognised by its NUL
 *              bytes (ASCII in every other byte, and only there), then strict UTF-8 is tried, and
 *              anything else is read as windows-1251 — the usual encoding of local bank exports.
 *   delimiter  An Excel `sep=X` first line wins and is dropped. Otherwise tab, `;`, `,` or `|`: the one
 *              whose count outside quotes, over the first 50 non-blank lines, repeats on most lines;
 *              ties in that order (`;` before `,`: the comma is the decimal separator there). No
 *              delimiter at all is a one-column table.
 *   cells      RFC 4180: a cell that starts with `"` is quoted (doubled quotes inside; delimiters and
 *              line breaks are text); CR, LF and CRLF end rows. The formula guard this app's exports
 *              write (a leading `'` before = + - @, as in tools/paste/cells.ts) is taken off.
 *   lines      A row's number is its record's ordinal — blank records counted, a record with a quoted
 *              line break counted once — as a spreadsheet numbers the rows it opens. The `sep=` line
 *              is not counted: Excel reads it as a directive and does not show it.
 */

import { TableBuilder, type Limits, type Table } from './table';

const GUARDED = /^'[=+\-@]/;
const DELIMITERS = ['\t', ';', ',', '|'] as const;
const SAMPLE_LINES = 50;

/** The text of a file without a recognised binary signature. */
export function decodeText(bytes: Uint8Array): string {
  const [a, b, c] = bytes;
  if (a === 0xef && b === 0xbb && c === 0xbf) return new TextDecoder('utf-8').decode(bytes);
  if (a === 0xff && b === 0xfe) return new TextDecoder('utf-16le').decode(bytes);
  if (a === 0xfe && b === 0xff) return new TextDecoder('utf-16be').decode(bytes);
  const utf16 = guessUtf16(bytes);
  if (utf16) return new TextDecoder(utf16).decode(bytes);
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
  } catch {
    return new TextDecoder('windows-1251').decode(bytes);
  }
}

function guessUtf16(bytes: Uint8Array): 'utf-16le' | 'utf-16be' | null {
  const n = Math.min(bytes.length, 4096) & ~1;
  let even = 0;
  let odd = 0;
  for (let i = 0; i < n; i += 2) {
    if (bytes[i] === 0) even++;
    if (bytes[i + 1] === 0) odd++;
  }
  // Text has ASCII in it (digits, delimiters, line breaks): a NUL beside nearly each of them.
  const enough = Math.max(2, n / 20);
  if (odd >= enough && even * 50 <= odd) return 'utf-16le';
  if (even >= enough && odd * 50 <= even) return 'utf-16be';
  return null;
}

/** Text → table (`sep=` line, delimiter detection, quoting, formula guard, limits). */
export function parseDelimited(input: string, limits: Limits): Table {
  let text = input.charCodeAt(0) === 0xfeff ? input.slice(1) : input;
  let delimiter: string | null;
  const sep = /^"?sep=([^\r\n"])"?[ \t]*(?:\r\n|\n|\r|$)/i.exec(text);
  if (sep) {
    delimiter = sep[1]!;
    text = text.slice(sep[0].length);
  } else delimiter = detectDelimiter(text);

  const table = new TableBuilder(limits);
  let col = 0;
  let cell = '';
  let quoted = false;
  let atCellStart = true;
  const endCell = () => {
    table.put(col++, GUARDED.test(cell) ? cell.slice(1) : cell);
    cell = '';
    atCellStart = true;
  };
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]!;
    if (quoted) {
      if (ch !== '"') cell += ch;
      else if (text[i + 1] === '"') {
        cell += '"';
        i++;
      } else quoted = false;
      continue;
    }
    if (ch === '"' && atCellStart) {
      quoted = true;
      atCellStart = false;
    } else if (ch === delimiter) endCell();
    else if (ch === '\r' || ch === '\n') {
      if (ch === '\r' && text[i + 1] === '\n') i++;
      endCell();
      col = 0;
      if (!table.endRow()) return table.finish();
    } else {
      cell += ch;
      atCellStart = false;
    }
  }
  if (cell !== '' || col > 0) endCell();
  table.endRow();
  return table.finish();
}

/** The delimiter whose count (outside quotes, ≥ 1) is the same on the most sampled lines. */
function detectDelimiter(text: string): string | null {
  const lines: number[][] = [];
  let counts = [0, 0, 0, 0];
  let blank = true;
  let quoted = false;
  let atCellStart = true;
  const endLine = () => {
    if (!blank) lines.push(counts);
    counts = [0, 0, 0, 0];
    blank = true;
    atCellStart = true;
  };
  for (let i = 0; i < text.length && lines.length < SAMPLE_LINES; i++) {
    const ch = text[i]!;
    if (quoted) {
      if (ch === '"') {
        if (text[i + 1] === '"') i++;
        else quoted = false;
      }
      continue;
    }
    if (ch === '\r' || ch === '\n') {
      if (ch === '\r' && text[i + 1] === '\n') i++;
      endLine();
      continue;
    }
    const k = DELIMITERS.indexOf(ch as (typeof DELIMITERS)[number]);
    if (k >= 0) {
      counts[k] = (counts[k] ?? 0) + 1;
      atCellStart = true;
    } else {
      if (ch === '"' && atCellStart) quoted = true;
      atCellStart = false;
    }
    if (ch.trim() !== '') blank = false;
  }
  if (lines.length < SAMPLE_LINES) endLine();

  let best: string | null = null;
  let bestScore = 0;
  for (let k = 0; k < DELIMITERS.length; k++) {
    const seen = new Map<number, number>();
    let score = 0;
    for (const line of lines) {
      const n = line[k] ?? 0;
      if (n === 0) continue;
      const times = (seen.get(n) ?? 0) + 1;
      seen.set(n, times);
      score = Math.max(score, times);
    }
    if (score > bestScore) {
      best = DELIMITERS[k]!;
      bestScore = score;
    }
  }
  return best;
}
