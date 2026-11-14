/**
 * Money formatting. Amounts arrive as integer minor units (tiyin for UZS, cents for USD) — the
 * contract never sends floats. All arithmetic here is BigInt; no floating point touches money.
 *
 *   formatMoney(125_000_000, 'UZS')  → "1 250 000 soʻm"
 *   formatMoney(125_000_050, 'UZS')  → "1 250 000,50 soʻm"
 *   formatMoney(-1999, 'USD')        → "−19,99 $"
 *
 * Separators follow Uzbek convention: groups of three split by a no-break space (U+00A0), decimal
 * comma, minus sign U+2212, symbol after the amount separated by a no-break space.
 */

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

export function currencyInfo(currency: string): CurrencyInfo {
  return CURRENCIES[currency.toUpperCase()] ?? { exponent: 2, symbol: currency.toUpperCase() };
}

function groupThousands(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, NBSP);
}

export function formatMoney(
  minorUnits: number | bigint,
  currency: string,
  options: FormatMoneyOptions = {},
): string {
  if (typeof minorUnits === 'number' && !Number.isSafeInteger(minorUnits)) {
    throw new RangeError(`formatMoney expects an integer number of minor units, got ${minorUnits}`);
  }
  const { exponent, symbol } = currencyInfo(currency);
  const value = BigInt(minorUnits);
  const negative = value < 0n;
  const abs = negative ? -value : value;
  const divisor = 10n ** BigInt(exponent);
  const major = abs / divisor;
  const minor = abs % divisor;

  let text = groupThousands(major.toString());
  if (exponent > 0 && (minor !== 0n || options.fraction === 'always')) {
    text += ',' + minor.toString().padStart(exponent, '0');
  }
  return `${negative ? MINUS : ''}${text}${NBSP}${symbol}`;
}
