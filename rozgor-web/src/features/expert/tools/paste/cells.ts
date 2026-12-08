/**
 * Reading pasted spreadsheet text, cell by cell. Pure and strict: a value that could mean two things
 * is never guessed silently.
 *
 *   text      TSV as Excel, Google Sheets and this grid's own Ctrl+C write it: tab-separated, CRLF or
 *             LF rows, a cell with a tab, line break or quote in double quotes (inner quotes doubled).
 *             The grid's formula guard (a leading `'` before = + - @) is taken off again.
 *   dates     dd.mm.yyyy, dd.mm.yy, dd-mm-yyyy, yyyy-mm-dd, and dd/mm/yyyy or mm/dd/yyyy — slashes
 *             only with a known order (from the column's own evidence, or the user's answer), with an
 *             optional time ("12.11.2026 14:30"). Two-digit years are 20yy.
 *   amounts   "150 000", "150 000,50", "1,234.56", "1.234,56", "150000.5", NBSP / thin spaces, a
 *             currency word or sign before or after ("150 000 soʻm", "$45", "45 USD"), a minus sign
 *             or accounting brackets. Digits stay a string until they become BigInt minor units: no
 *             float ever touches an amount. A lone separator followed by exactly three digits
 *             ("12,345") is read as grouping when the currency has fewer than three decimals (the
 *             only valid reading then); otherwise it is ambiguous.
 */

// ── TSV ─────────────────────────────────────────────────────────────────────

/** At most this many lines are read from one paste. */
export const MAX_PASTE_LINES = 2000;

const GUARDED = /^'[=+\-@]/;

/** Clipboard text → rows of cells (empty rows dropped, every row as long as the longest). */
export function parseTsv(text: string): { rows: string[][]; truncated: boolean } {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let quoted = false;
  let atCellStart = true;
  let truncated = false;
  const endCell = () => {
    row.push(GUARDED.test(cell) ? cell.slice(1) : cell);
    cell = '';
    atCellStart = true;
  };
  const endRow = () => {
    endCell();
    if (row.some((c) => c.trim() !== '')) rows.push(row);
    row = [];
  };
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]!;
    if (quoted) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          cell += '"';
          i++;
        } else quoted = false;
      } else cell += ch;
      continue;
    }
    if (ch === '"' && atCellStart) {
      quoted = true;
      atCellStart = false;
      continue;
    }
    atCellStart = false;
    if (ch === '\t') endCell();
    else if (ch === '\r' || ch === '\n') {
      if (ch === '\r' && text[i + 1] === '\n') i++;
      endRow();
      if (rows.length >= MAX_PASTE_LINES) {
        truncated = i < text.length - 1 && text.slice(i + 1).trim() !== '';
        row = [];
        cell = '';
        break;
      }
    } else cell += ch;
  }
  if (cell !== '' || row.length > 0) endRow();
  const width = rows.reduce((n, r) => Math.max(n, r.length), 0);
  for (const r of rows) while (r.length < width) r.push('');
  return { rows, truncated };
}

// ── Text ────────────────────────────────────────────────────────────────────

const APOSTROPHES = /[ʻʼ‘’`ʹ']/g;
const SPACES = /[\s\u00a0\u2007\u2009\u202f]+/g;
/** Separators people put between an account and its owner, or a parent and a child category. */
const SEPARATORS = /\s+[-–—|/]\s+|\s*[·•]\s*|\s*\(\s*|\s*\)\s*/g;

/** For comparing names: lower case, one apostrophe, one kind of space and separator. */
export function normName(text: string): string {
  return text
    .toLowerCase()
    .replace(APOSTROPHES, "'")
    .replace(SEPARATORS, ' · ')
    .replace(SPACES, ' ')
    .replace(/^[\s·]+|[\s·:*]+$/g, '')
    .trim();
}

// ── Dates and times ─────────────────────────────────────────────────────────

export type DayOrder = 'dmy' | 'mdy';
export type DateError = 'invalid' | 'ambiguous';
export type DateResult = { ok: true; day: string; time: string | null } | { ok: false; error: DateError };

const TIME = '(?:[ T]+(\\d{1,2}):(\\d{2})(?::(\\d{2}))?)?';
const ISO = new RegExp(`^(\\d{4})-(\\d{1,2})-(\\d{1,2})${TIME}$`);
const DOTTED = new RegExp(`^(\\d{1,2})[.-](\\d{1,2})[.-](\\d{4}|\\d{2})${TIME}$`);
const SLASHED = new RegExp(`^(\\d{1,2})/(\\d{1,2})/(\\d{4}|\\d{2})${TIME}$`);

const pad = (n: number) => String(n).padStart(2, '0');

function validDay(year: number, month: number, day: number): string | null {
  if (month < 1 || month > 12 || day < 1 || year < 1900 || year > 2999) return null;
  const last = new Date(Date.UTC(year, month, 0)).getUTCDate();
  return day <= last ? `${year}-${pad(month)}-${pad(day)}` : null;
}

function withTime(day: string | null, h: string | undefined, m: string | undefined): DateResult {
  if (!day) return { ok: false, error: 'invalid' };
  if (h === undefined) return { ok: true, day, time: null };
  const time = timeOf(Number(h), Number(m));
  return time ? { ok: true, day, time } : { ok: false, error: 'invalid' };
}

const fullYear = (y: string) => (y.length === 2 ? 2000 + Number(y) : Number(y));

/** Which order the slashed dates of a column need (null: no slashed date, or none tells). */
export function slashOrder(values: readonly string[]): { order: DayOrder | null; ambiguous: boolean; conflict: boolean } {
  let dmy = 0;
  let mdy = 0;
  let slashed = 0;
  for (const v of values) {
    const m = SLASHED.exec(v.trim());
    if (!m) continue;
    slashed++;
    const a = Number(m[1]);
    const b = Number(m[2]);
    if (a > 12 && b <= 12) dmy++;
    else if (b > 12 && a <= 12) mdy++;
  }
  if (dmy > 0 && mdy > 0) return { order: null, ambiguous: false, conflict: true };
  if (dmy > 0) return { order: 'dmy', ambiguous: false, conflict: false };
  if (mdy > 0) return { order: 'mdy', ambiguous: false, conflict: false };
  return { order: null, ambiguous: slashed > 0, conflict: false };
}

/** A date cell (with an optional time). `order`: how to read slashed dates (null: unknown). */
export function parseDateCell(text: string, order: DayOrder | null): DateResult {
  const s = text.trim().replace(SPACES, ' ');
  let m = ISO.exec(s);
  if (m) return withTime(validDay(Number(m[1]), Number(m[2]), Number(m[3])), m[4], m[5]);
  m = DOTTED.exec(s);
  if (m) return withTime(validDay(fullYear(m[3]!), Number(m[2]), Number(m[1])), m[4], m[5]);
  m = SLASHED.exec(s);
  if (m) {
    const a = Number(m[1]);
    const b = Number(m[2]);
    const year = fullYear(m[3]!);
    // Self-evident: only one reading is a date.
    const known: DayOrder | null = a > 12 ? 'dmy' : b > 12 ? 'mdy' : order;
    if (!known) return { ok: false, error: 'ambiguous' };
    return withTime(known === 'dmy' ? validDay(year, b, a) : validDay(year, a, b), m[4], m[5]);
  }
  return { ok: false, error: 'invalid' };
}

function timeOf(hour: number, minute: number): string | null {
  return hour <= 23 && minute <= 59 ? `${pad(hour)}:${pad(minute)}` : null;
}

/** "14:30", "9:05", "14:30:15" → "HH:MM" (null: not a time). */
export function parseTimeCell(text: string): string | null {
  const m = /^(\d{1,2}):(\d{2})(?::(\d{2}))?$/.exec(text.trim());
  return m ? timeOf(Number(m[1]), Number(m[2])) : null;
}

/**
 * The seconds written in a time cell or at the end of a date-time cell ("14:30:15", "2026-11-12
 * 14:30:15" → 15). Null when the cell has no seconds; NaN when they are written but out of range.
 * The readers above keep "HH:MM" only; this is for callers that need the exact second.
 */
export function secondsOfCell(text: string): number | null {
  const m = /(?:^|[ T])\d{1,2}:\d{2}:(\d{2})$/.exec(text.trim().replace(SPACES, ' '));
  if (!m) return null;
  const s = Number(m[1]);
  return s <= 59 ? s : Number.NaN;
}

// ── Amounts ─────────────────────────────────────────────────────────────────

/** Currency words and signs as people write them next to an amount. */
const CURRENCY_WORDS: readonly (readonly [RegExp, string])[] = [
  [/so'?m|сўм|сум|uzs/, 'UZS'],
  [/\$|usd|доллар/, 'USD'],
  [/€|eur|евро/, 'EUR'],
  [/₽|rub|руб\.?|р\./, 'RUB'],
  [/₸|kzt|тенге/, 'KZT'],
];
const CURRENCY_AT_EDGE = new RegExp(`^(?:${CURRENCY_WORDS.map(([r]) => r.source).join('|')})|(?:${CURRENCY_WORDS.map(([r]) => r.source).join('|')})$`);

/** A currency named in a cell ("UZS", "soʻm", "$", "руб.") — null when it is none of them. */
export function parseCurrencyCell(text: string): string | null {
  const s = normName(text);
  if (/^[a-z]{3}$/.test(s)) return s.toUpperCase();
  for (const [re, code] of CURRENCY_WORDS) if (new RegExp(`^(?:${re.source})$`).test(s)) return code;
  return null;
}

export type AmountError = 'invalid' | 'ambiguous';

/** An amount cell before its currency is known: sign, digits and how to read a lone separator. */
export type AmountText =
  | {
      ok: true;
      negative: boolean;
      /** Integer digits, no grouping. */
      int: string;
      /** Fraction digits ('' for none). */
      frac: string;
      /** "12,345": a lone separator before exactly three digits — grouping or a fraction. */
      lone3: boolean;
      /** A currency written in the cell. */
      currency: string | null;
    }
  | { ok: false; error: AmountError };

const GROUPED = (sep: string) => new RegExp(`^\\d{1,3}(?:\\${sep}\\d{3})+$`);

export function parseAmountText(text: string): AmountText {
  let s = text.trim().toLowerCase().replace(APOSTROPHES, "'").replace(SPACES, ' ');
  let negative = false;
  if (/^\(.*\)$/.test(s)) {
    negative = true;
    s = s.slice(1, -1).trim();
  }
  let currency: string | null = null;
  let signed = false;
  // A sign may stand before or after a currency sign: "-$45", "$-45", "45 $" — once.
  for (let pass = 0; pass < 2; pass++) {
    if (!signed && /^[-−–]/.test(s)) {
      negative = !negative;
      signed = true;
      s = s.slice(1).trim();
    }
    const edge = CURRENCY_AT_EDGE.exec(s);
    if (edge && !currency) {
      const word = edge[0];
      currency = CURRENCY_WORDS.find(([re]) => new RegExp(`^(?:${re.source})$`).test(word))?.[1] ?? null;
      s = (edge.index === 0 ? s.slice(word.length) : s.slice(0, edge.index)).trim();
    }
  }
  if (!/^[\d., ]+$/.test(s) || !/\d/.test(s)) return { ok: false, error: 'invalid' };
  // Spaces only between groups of three.
  const [whole] = s.split(/[.,](?=\d*$)/);
  if (/ /.test(s)) {
    const groups = (whole ?? '').split(' ');
    if (groups.slice(1).some((g) => !/^\d{3}$/.test(g)) || !/^\d{1,3}$/.test(groups[0] ?? '') || /[.,].* /.test(s)) return { ok: false, error: 'invalid' };
    s = s.replace(/ /g, '');
  }
  const commas = (s.match(/,/g) ?? []).length;
  const dots = (s.match(/\./g) ?? []).length;
  let int = s;
  let frac = '';
  let lone3 = false;
  if (commas > 0 && dots > 0) {
    const decimal = s.lastIndexOf(',') > s.lastIndexOf('.') ? ',' : '.';
    const group = decimal === ',' ? '.' : ',';
    const at = s.lastIndexOf(decimal);
    int = s.slice(0, at);
    frac = s.slice(at + 1);
    if (int.includes(decimal) || !GROUPED(group).test(int)) return { ok: false, error: 'invalid' };
    int = int.split(group).join('');
  } else if (commas + dots > 1) {
    const sep = commas > 0 ? ',' : '.';
    if (!GROUPED(sep).test(s)) return { ok: false, error: 'invalid' };
    int = s.split(sep).join('');
  } else if (commas + dots === 1) {
    const at = s.search(/[.,]/);
    int = s.slice(0, at);
    frac = s.slice(at + 1);
    lone3 = frac.length === 3 && /^[1-9]\d{0,2}$/.test(int);
  }
  if (!/^\d*$/.test(int) || !/^\d*$/.test(frac) || (int === '' && frac === '')) return { ok: false, error: 'invalid' };
  return { ok: true, negative, int: int.replace(/^0+(?=\d)/, '') || '0', frac, lone3, currency };
}

/** Minor units of an amount in a currency with `exponent` decimals (signed). */
export function toMinor(amount: Extract<AmountText, { ok: true }>, exponent: number): { ok: true; minor: bigint } | { ok: false; error: AmountError | 'too_precise' } {
  let { int, frac } = amount;
  if (amount.lone3) {
    if (exponent >= 3) return { ok: false, error: 'ambiguous' };
    int += frac;
    frac = '';
  }
  // Trailing zeros beyond the currency's decimals carry nothing ("150000.500" in soʻm).
  const trimmed = frac.length > exponent ? frac.slice(0, exponent) + frac.slice(exponent).replace(/0+$/, '') : frac;
  if (trimmed.length > exponent) return { ok: false, error: 'too_precise' };
  const scale = 10n ** BigInt(exponent);
  const minor = BigInt(int) * scale + (exponent > 0 ? BigInt(trimmed.padEnd(exponent, '0') || '0') : 0n);
  return { ok: true, minor: amount.negative ? -minor : minor };
}

// ── Types ───────────────────────────────────────────────────────────────────

export type PasteType = 'expense' | 'income' | 'transfer';

const TYPE_WORDS: Record<PasteType | 'other', readonly string[]> = {
  expense: ['xarajat', 'chiqim', 'расход', 'расходы', 'списание', 'expense', 'expenses', 'debit', 'харажат'],
  income: ['daromad', 'kirim', 'доход', 'доходы', 'поступление', 'приход', 'зачисление', 'income', 'credit', 'даромад'],
  transfer: ["o'tkazma", 'otkazma', 'перевод', 'transfer', 'ўтказма'],
  // Known, but never created from a paste.
  other: ['qarz', 'долг', 'debt', 'qoldiq', 'остаток', 'tuzatish', 'поправка', 'корректировка', 'adjustment', 'opening'],
};

/** A type word (`extra`: the current locale's own labels, e.g. Cyrillic Uzbek). */
export function parseTypeCell(text: string, extra: Partial<Record<PasteType, readonly string[]>> = {}): PasteType | 'other' | null {
  const s = normName(text);
  if (!s) return null;
  for (const type of ['expense', 'income', 'transfer'] as const) {
    if (TYPE_WORDS[type].includes(s) || (extra[type] ?? []).some((w) => normName(w) === s)) return type;
  }
  return TYPE_WORDS.other.some((w) => s === w || s.startsWith(`${w} `)) ? 'other' : null;
}
