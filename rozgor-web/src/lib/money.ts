/**
 * Money formatting. Amounts arrive as integer minor units (tiyin for UZS, cents for USD) — the
 * contract never sends floats. All arithmetic here is BigInt; no floating point touches money.
 *
 *   formatMoney(125_000_000, 'UZS')  → "1 250 000 soʻm"
 *   formatMoney(125_000_050, 'UZS')  → "1 250 000,50 soʻm"
 *   formatMoney(-1999, 'USD')        → "−19,99 $"
 *
 * Separators follow Uzbek convention, which Russian shares: groups of three split by a no-break space
 * (U+00A0), decimal comma, minus sign U+2212, symbol after the amount separated by a no-break space.
 * Only the soʻm's name depends on the language: "soʻm", "сўм", "сум".
 */
import type { Locale } from '../api/types';
import { activeLocale } from '../i18n/active';

interface CurrencyInfo {
  /** Number of minor-unit digits (ISO 4217 exponent). */
  exponent: number;
  symbol: string;
}

const CURRENCIES: Record<string, CurrencyInfo> = {
  UZS: { exponent: 2, symbol: 'soʻm' },
  USD: { exponent: 2, symbol: '$' },
  EUR: { exponent: 2, symbol: '€' },
  RUB: { exponent: 2, symbol: '₽' },
  KZT: { exponent: 2, symbol: '₸' },
  GBP: { exponent: 2, symbol: '£' },
  CNY: { exponent: 2, symbol: '¥' },
  TRY: { exponent: 2, symbol: '₺' },
  KRW: { exponent: 0, symbol: '₩' },
  JPY: { exponent: 0, symbol: '¥' },
};

const NBSP = String.fromCharCode(0x00a0);
const MINUS = String.fromCharCode(0x2212);

export interface FormatMoneyOptions {
  /** `auto` (default) hides an all-zero fraction; `always` prints it. */
  fraction?: 'auto' | 'always';
}

/** The soʻm's name in the language shown (i18n/active.ts); other symbols are the same everywhere. */
const UZS_SYMBOL: Record<Locale, string> = { uz: 'soʻm', 'uz-Cyrl': 'сўм', ru: 'сум' };

export function currencyInfo(currency: string): CurrencyInfo {
  const code = currency.toUpperCase();
  if (code === 'UZS') return { exponent: 2, symbol: UZS_SYMBOL[activeLocale()] };
  return CURRENCIES[code] ?? { exponent: 2, symbol: code };
}

function groupThousands(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, NBSP);
}

/**
 * Number → BigInt minor units without ever throwing. Integers convert exactly (even beyond the safe
 * range, where the number itself is already imprecise); a fraction is truncated; NaN/±Infinity → null.
 */
export function toMinor(minorUnits: number | bigint): bigint | null {
  if (typeof minorUnits === 'bigint') return minorUnits;
  if (!Number.isFinite(minorUnits)) return null;
  return BigInt(Math.trunc(minorUnits));
}

/** True when a number can be shown exactly: a safe integer (BigInt is always exact). */
export function isExactMinor(minorUnits: number | bigint): boolean {
  return typeof minorUnits === 'bigint' || Number.isSafeInteger(minorUnits);
}

const APPROX = '≈';
const DASH = '—';

/**
 * Never throws: a rendering crash would blank the whole app. A number outside the safe integer range
 * (or with a fraction) is shown rounded to whole units with "≈"; NaN/Infinity as "—".
 */
export function formatMoney(
  minorUnits: number | bigint,
  currency: string,
  options: FormatMoneyOptions = {},
): string {
  const { exponent, symbol } = currencyInfo(currency);
  const value = toMinor(minorUnits);
  if (value === null) return `${DASH}${NBSP}${symbol}`;
  const exact = isExactMinor(minorUnits);
  const negative = value < 0n;
  const abs = negative ? -value : value;
  const divisor = 10n ** BigInt(exponent);
  let major = abs / divisor;
  const minor = abs % divisor;

  let text: string;
  if (!exact) {
    // The low digits are noise: round half up to whole units and mark it as approximate.
    if (minor * 2n >= divisor && exponent > 0) major += 1n;
    text = APPROX + groupThousands(major.toString());
  } else {
    text = groupThousands(major.toString());
    if (exponent > 0 && (minor !== 0n || options.fraction === 'always')) {
      text += ',' + minor.toString().padStart(exponent, '0');
    }
  }
  return `${negative ? MINUS : ''}${text}${NBSP}${symbol}`;
}

/**
 * Minor units rounded half up (away from zero) to whole units of the currency — for an average shown
 * next to exact amounts (e.g. "usual" spending), whose fraction would only be noise. Display only.
 */
export function roundToWhole(minorUnits: bigint, currency: string): bigint {
  const divisor = 10n ** BigInt(currencyInfo(currency).exponent);
  if (divisor === 1n) return minorUnits;
  const negative = minorUnits < 0n;
  const abs = negative ? -minorUnits : minorUnits;
  const rounded = ((abs + divisor / 2n) / divisor) * divisor;
  return negative ? -rounded : rounded;
}

/**
 * An amount with an explicit direction mark, so income and expense differ without colour:
 * `out` → "−150 000 soʻm", `in` → "+150 000 soʻm", `none` → as formatMoney (keeps its own sign).
 */
export function formatDirected(minorUnits: number | bigint, currency: string, direction: 'in' | 'out' | 'none'): string {
  if (direction === 'none') return formatMoney(minorUnits, currency);
  const value = toMinor(minorUnits);
  if (value === null) return formatMoney(minorUnits, currency);
  const abs = value < 0n ? -value : value;
  // Keep the approximate marker: format the original magnitude, not the converted BigInt.
  const magnitude = isExactMinor(minorUnits) ? abs : Math.abs(minorUnits as number);
  return `${direction === 'out' ? MINUS : '+'}${formatMoney(magnitude, currency)}`;
}

/** Sums integer amounts per currency (BigInt), keeping first-seen currency order. Never mixes currencies. */
export function sumByCurrency<T>(items: readonly T[], currencyOf: (item: T) => string, amountOf: (item: T) => number | bigint) {
  const totals = new Map<string, bigint>();
  for (const item of items) {
    const currency = currencyOf(item);
    totals.set(currency, (totals.get(currency) ?? 0n) + (toMinor(amountOf(item)) ?? 0n));
  }
  return totals;
}
