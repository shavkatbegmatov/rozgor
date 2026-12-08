/**
 * Spreadsheet numbers and dates as text. Pure; no float ever touches a value.
 *
 *   numbers   A cell's `<v>` text ("150000.10000000001", "1.5E5", "-0") becomes a plain decimal string:
 *             the exponent is applied by moving the point, the digits are rounded as a string to 15
 *             significant digits (what Excel displays; it hides the artefacts of binary storage), and
 *             trailing fractional zeros go. Negative zero is "0". Text that is not a number gives null.
 *   formats   Whether a number format shows a date, and whether it shows a time: built-in ids by
 *             table, custom codes by their tokens outside quotes and brackets ([h] [m] [s] are time).
 *   serials   A serial day number becomes "YYYY-MM-DD", "YYYY-MM-DD HH:MM:SS" (the format or the value
 *             has a time) or "HH:MM:SS" (below 1 with a time format), in integer arithmetic: seconds are
 *             rounded to the nearest one, with carry into the day. The 1900 system's phantom 29 Feb
 *             1900 (serial 60) is written as Excel shows it; the 1904 system is supported.
 */

/** 0: not a date; 1: a date; 2: a time, alone or with a date. */
export type DateKind = 0 | 1 | 2;

const NUM = /^([+-]?)(\d*)(?:\.(\d*))?(?:[eE]([+-]?\d{1,4}))?$/;
/** Doubles end near 1e±308: a longer expansion is not a value a spreadsheet stores. */
const MAX_POINT = 400;
const PRECISION = 15;

interface Decimal {
  negative: boolean;
  /** Significant digits, no leading or trailing zeros ('' for zero). */
  digits: string;
  /** Where the decimal point sits, counted from the start of `digits`. */
  point: number;
}

function decompose(text: string): Decimal | null {
  const m = NUM.exec(text.trim());
  if (!m) return null;
  const int = m[2] ?? '';
  const frac = m[3] ?? '';
  if (int === '' && frac === '') return null;
  let digits = int + frac;
  let point = int.length + (m[4] ? Number.parseInt(m[4], 10) : 0);
  const significant = digits.replace(/^0+/, '');
  point -= digits.length - significant.length;
  digits = significant.replace(/0+$/, '');
  if (digits.length > PRECISION) {
    const up = digits.charCodeAt(PRECISION) >= 0x35; // '5'
    digits = digits.slice(0, PRECISION);
    if (up) {
      const carried = increment(digits);
      if (carried.length > digits.length) point++;
      digits = carried;
    }
    digits = digits.replace(/0+$/, '');
  }
  if (digits !== '' && Math.abs(point) > MAX_POINT) return null;
  return { negative: m[1] === '-' && digits !== '', digits, point };
}

/** "1299" → "1300", "999" → "1000" (digit strings only). */
function increment(digits: string): string {
  let i = digits.length - 1;
  while (i >= 0 && digits[i] === '9') i--;
  if (i < 0) return `1${'0'.repeat(digits.length)}`;
  return digits.slice(0, i) + String.fromCharCode(digits.charCodeAt(i) + 1) + '0'.repeat(digits.length - i - 1);
}

function compose({ negative, digits, point }: Decimal): string {
  if (digits === '') return '0';
  let s: string;
  if (point <= 0) s = `0.${'0'.repeat(-point)}${digits}`;
  else if (point >= digits.length) s = digits + '0'.repeat(point - digits.length);
  else s = `${digits.slice(0, point)}.${digits.slice(point)}`;
  return negative ? `-${s}` : s;
}

/** A number cell's text as a plain decimal string (null: not a number). */
export function normalizeNumber(text: string): string | null {
  const d = decompose(text);
  return d ? compose(d) : null;
}

// ── Formats ─────────────────────────────────────────────────────────────────

/** Built-in number formats (ECMA-376 18.8.30, East Asian ids included). */
export function builtinDateKind(id: number): DateKind {
  if ((id >= 18 && id <= 22) || id === 32 || id === 33 || (id >= 45 && id <= 47)) return 2;
  if ((id >= 14 && id <= 17) || (id >= 27 && id <= 36) || (id >= 50 && id <= 58)) return 1;
  return 0;
}

/** A custom format code: date tokens (d m y), time tokens (h s, [h] [m] [s]) outside literals. */
export function formatDateKind(code: string): DateKind {
  let tokens = '';
  let elapsed = false;
  for (let i = 0; i < code.length; i++) {
    const ch = code[i]!;
    if (ch === '"') {
      const end = code.indexOf('"', i + 1);
      if (end < 0) break;
      i = end;
    } else if (ch === '\\' || ch === '_' || ch === '*') i++;
    else if (ch === '[') {
      const end = code.indexOf(']', i + 1);
      if (end < 0) break;
      if (/^(?:h+|m+|s+)$/i.test(code.slice(i + 1, end))) elapsed = true;
      i = end;
    } else tokens += ch;
  }
  if (/^\s*general\s*$/i.test(tokens)) return 0;
  if (elapsed || /[hs]/i.test(tokens)) return 2;
  return /[dmy]/i.test(tokens) ? 1 : 0;
}

// ── Dates ───────────────────────────────────────────────────────────────────

const DAY = 86_400n;
/** 9999-12-31, Excel's last date (1900 system). */
const MAX_SERIAL = 2_958_465n;

const pad = (n: number | bigint, width = 2) => String(n).padStart(width, '0');

function clock(seconds: bigint): string {
  return `${pad(seconds / 3600n)}:${pad((seconds / 60n) % 60n)}:${pad(seconds % 60n)}`;
}

/**
 * A serial day number as a date (null: not one — negative, beyond 9999, or day 0 of the 1900
 * system without a time format; the caller then shows the number).
 */
export function serialToDate(text: string, date1904: boolean, timeFormat: boolean): string | null {
  const d = decompose(text);
  if (!d || d.negative) return null;
  const intDigits = d.point <= 0 ? '' : d.digits.slice(0, d.point).padEnd(d.point, '0');
  const fracDigits = d.point >= d.digits.length ? '' : d.point < 0 ? '0'.repeat(-d.point) + d.digits : d.digits.slice(d.point);
  const whole = BigInt(intDigits || '0');
  if (whole > MAX_SERIAL) return null;
  const scale = 10n ** BigInt(fracDigits.length);
  const fracSeconds = (BigInt(fracDigits || '0') * DAY * 2n + scale) / (2n * scale);
  const total = whole * DAY + fracSeconds;
  const days = total / DAY;
  const seconds = total % DAY;
  if (whole === 0n && timeFormat) return clock(seconds);
  let day: string;
  if (date1904) day = civil(Date.UTC(1904, 0, 1), days);
  else if (days === 0n) return null;
  else if (days === 60n) day = '1900-02-29';
  else day = civil(Date.UTC(1899, 11, 31), days > 60n ? days - 1n : days);
  return timeFormat || seconds !== 0n ? `${day} ${clock(seconds)}` : day;
}

function civil(epoch: number, days: bigint): string {
  const date = new Date(epoch + Number(days) * 86_400_000);
  return `${pad(date.getUTCFullYear(), 4)}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())}`;
}

const ISO = /^(\d{4}-\d{2}-\d{2})(?:T(\d{2}):(\d{2})(?::(\d{2}))?(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?$/;
const ISO_TIME = /^T?(\d{2}):(\d{2})(?::(\d{2}))?(?:\.\d+)?$/;

/** A `t="d"` cell (ISO 8601) in the same output shape as a serial (the text itself if it is not ISO). */
export function isoToDate(text: string, timeFormat: boolean): string {
  const s = text.trim();
  const m = ISO.exec(s);
  if (m) {
    const time = `${m[2] ?? '00'}:${m[3] ?? '00'}:${m[4] ?? '00'}`;
    return timeFormat || time !== '00:00:00' ? `${m[1]} ${time}` : m[1]!;
  }
  const t = ISO_TIME.exec(s);
  return t ? `${t[1]}:${t[2]}:${t[3] ?? '00'}` : text;
}
