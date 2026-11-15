/**
 * "≈ … soʻm": amounts in other currencies shown in soʻm at the Central Bank rate, for display only.
 * Nothing computed here is ever sent to the server, and ledger amounts are never converted.
 *
 * Exact arithmetic only: the rate arrives as a decimal string ("12734.5600" soʻm per one unit, the
 * nominal already applied), parsed into an integer and a power of ten; amounts are BigInt minor
 * units. A total is summed over a common denominator and rounded once, to whole soʻm.
 */
import { currencyInfo, toMinor } from './money';

export const APPROX_TARGET = 'UZS';

/** A decimal rate string as `digits / 10^scale`; null for anything else (empty, negative, "1e3", "12,5"). */
export function parseRate(rate: string | null | undefined): { digits: bigint; scale: number } | null {
  const m = typeof rate === 'string' ? /^(\d*)(?:\.(\d+))?$/.exec(rate.trim()) : null;
  if (!m || (!m[1] && !m[2])) return null;
  const fraction = m[2] ?? '';
  const digits = BigInt((m[1] || '0') + fraction);
  return digits > 0n ? { digits, scale: fraction.length } : null;
}

const pow10 = (n: number) => 10n ** BigInt(n);

/** Halves round away from zero. */
function divRound(numerator: bigint, denominator: bigint): bigint {
  const negative = numerator < 0n;
  const abs = negative ? -numerator : numerator;
  const q = (abs * 2n + denominator) / (2n * denominator);
  return negative ? -q : q;
}

/**
 * Per-currency amounts (minor units) → their approximate sum in soʻm, as tiyin rounded to whole soʻm.
 * null when any currency other than soʻm has no usable rate: a partial total would mislead.
 */
export function approxInSoum(amounts: ReadonlyMap<string, number | bigint>, rates: Readonly<Record<string, string>>): bigint | null {
  const targetExponent = currencyInfo(APPROX_TARGET).exponent;
  const terms: { numerator: bigint; exponent: number }[] = [];
  for (const [currency, amount] of amounts) {
    const minor = toMinor(amount);
    if (minor === null) return null;
    if (currency === APPROX_TARGET) {
      terms.push({ numerator: minor, exponent: targetExponent });
      continue;
    }
    const rate = parseRate(rates[currency]);
    if (!rate) return null;
    // minor / 10^e units × digits / 10^s soʻm per unit = minor·digits / 10^(e+s) soʻm.
    terms.push({ numerator: minor * rate.digits, exponent: currencyInfo(currency).exponent + rate.scale });
  }
  if (terms.length === 0) return null;
  const common = Math.max(...terms.map((t) => t.exponent));
  // Everything in soʻm × 10^common, summed exactly, then rounded once to whole soʻm.
  const total = terms.reduce((sum, t) => sum + t.numerator * pow10(common - t.exponent), 0n);
  return divRound(total, pow10(common)) * pow10(targetExponent);
}

/** Worth an approximate line: amounts in more than one currency (a single currency speaks for itself). */
export function needsApprox(currencies: Iterable<string>): boolean {
  return new Set(currencies).size > 1;
}
