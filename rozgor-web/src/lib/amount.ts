/**
 * Turning what a person types into integer minor units, and back.
 *
 * Only string and BigInt arithmetic: no float ever touches an amount. Ambiguous input is rejected,
 * never guessed: "1.250.000" or "1,250,000" (dots/commas as thousand separators) are errors, and so
 * is "1.250" for a two-decimal currency (three fraction digits).
 *
 * Accepted:
 *   "150000", "150 000", "1 250 000,50", "12.5", ",5", "12,", "-3 000" (when negatives are allowed)
 * Grouping uses spaces (any Unicode space) in groups of exactly three; the decimal separator is
 * either "," or "." and appears at most once.
 */
import { currencyInfo, toMinor } from './money';

export type AmountError = 'empty' | 'invalid' | 'too_precise' | 'too_large' | 'negative';
export type AmountResult = { ok: true; minor: bigint } | { ok: false; error: AmountError };

export interface AmountOptions {
  /** Opening balances and balance adjustments may be negative; transactions may not. */
  allowNegative?: boolean;
}

/** The API carries amounts as JSON integers: they must stay exact as JS numbers. */
export const MAX_MINOR = BigInt(Number.MAX_SAFE_INTEGER);

const MINUS_SIGNS = new Set(['-', '−']);
// One space-like separator between groups: ASCII space, NBSP, thin space, narrow NBSP.
const STRICT = /^(\d{1,3}(?:[ \u00a0\u2009\u202f]\d{3})+|\d+)?(?:[.,](\d*))?$/;

function stripSign(text: string): { negative: boolean; rest: string } {
  const first = text.charAt(0);
  if (MINUS_SIGNS.has(first)) return { negative: true, rest: text.slice(1).trimStart() };
  return { negative: false, rest: text };
}

/** Parses a typed amount into minor units of `currency`. */
export function parseAmount(text: string, currency: string, options: AmountOptions = {}): AmountResult {
  const trimmed = text.trim();
  if (!trimmed) return { ok: false, error: 'empty' };
  const { negative, rest } = stripSign(trimmed);
  if (negative && !options.allowNegative) return { ok: false, error: 'negative' };

  const match = STRICT.exec(rest);
  if (!match || !rest) return { ok: false, error: 'invalid' };
  const intPart = match[1];
  const fracPart = match[2];
  if (intPart === undefined && !fracPart) return { ok: false, error: 'invalid' };

  const { exponent } = currencyInfo(currency);
  const frac = fracPart ?? '';
  if (frac.length > exponent) return { ok: false, error: 'too_precise' };

  const intDigits = (intPart ?? '0').replace(/\D/g, '') || '0';
  const scale = 10n ** BigInt(exponent);
  const minor = BigInt(intDigits) * scale + (exponent > 0 ? BigInt(frac.padEnd(exponent, '0')) : 0n);
  if (minor > MAX_MINOR) return { ok: false, error: 'too_large' };
  return { ok: true, minor: negative ? -minor : minor };
}

/** BigInt minor units → the JSON number the API expects. Throws outside the safe range. */
export function minorToNumber(minor: bigint): number {
  if (minor > MAX_MINOR || minor < -MAX_MINOR) throw new RangeError('amount out of range');
  return Number(minor);
}

const GROUP = ' ';

function group(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, GROUP);
}

/**
 * Live formatting for an amount field. Returns the text to show, or `null` when the keystroke
 * must be refused (a letter, a second separator, too many decimals, too large).
 *
 * Whitespace is regrouped (so deleting a digit in the middle keeps groups of three), the decimal
 * separator becomes ",", and leading zeros are dropped.
 */
export function formatAmountInput(raw: string, currency: string, options: AmountOptions = {}): string | null {
  const compact = raw.replace(/\s+/g, '');
  if (!compact) return '';
  const { negative, rest } = stripSign(compact);
  if (negative && !options.allowNegative) return null;
  if (!rest) return negative ? '-' : '';

  const m = /^(\d*)(?:([.,])(\d*))?$/.exec(rest);
  if (!m) return null;
  const { exponent } = currencyInfo(currency);
  const hasSeparator = m[2] !== undefined;
  const frac = m[3] ?? '';
  if (hasSeparator && exponent === 0) return null;
  if (frac.length > exponent) return null;

  let intDigits = (m[1] ?? '').replace(/^0+(?=\d)/, '');
  if (!intDigits && hasSeparator) intDigits = '0';
  const text = `${negative ? '-' : ''}${group(intDigits)}${hasSeparator ? ',' + frac : ''}`;

  const parsed = parseAmount(text, currency, options);
  if (!parsed.ok && parsed.error === 'too_large') return null;
  return text;
}

/** Minor units → editable text ("150 000", "12,50", "-3 000"); the fraction only when non-zero. */
export function minorToInput(minor: number | bigint, currency: string): string {
  const value = toMinor(minor) ?? 0n;
  const negative = value < 0n;
  const abs = negative ? -value : value;
  const { exponent } = currencyInfo(currency);
  const scale = 10n ** BigInt(exponent);
  const major = group((abs / scale).toString());
  const fraction = abs % scale;
  const fractionText = exponent > 0 && fraction !== 0n ? ',' + fraction.toString().padStart(exponent, '0') : '';
  return `${negative ? '-' : ''}${major}${fractionText}`;
}

/** Number of digits before `caret` — used to keep the caret in place after regrouping. */
export function digitsBefore(text: string, caret: number): number {
  let count = 0;
  for (let i = 0; i < Math.min(caret, text.length); i++) if (/[\d,.-]/.test(text.charAt(i))) count++;
  return count;
}

/** Caret index in `text` after `count` significant characters (inverse of digitsBefore). */
export function caretAfterDigits(text: string, count: number): number {
  if (count <= 0) return 0;
  let seen = 0;
  for (let i = 0; i < text.length; i++) {
    if (/[\d,.-]/.test(text.charAt(i))) seen++;
    if (seen === count) return i + 1;
  }
  return text.length;
}
