/**
 * Meter quantities and tiered tariffs.
 *
 * A meter value is not money: the contract sends it as a JSON number with up to three decimals.
 * Here every quantity becomes an exact BigInt count of thousandths ("milli"), so consumption and
 * tier boundaries never drift (0.1 + 0.2 stays 0.3). A cost is quantity × unit price: computed
 * exactly in thousandths of a minor unit and rounded once, half up, to whole minor units at the end
 * — the same single rounding the server applies (CLAUDE.md: the result is rounded to minor units and
 * only ever shown, never written to the ledger). The client uses it for the live preview only; the
 * saved figures come from the server's UtilityStatus.
 */
import type { TariffTier } from '../../api/types';
import { minorToNumber, parseAmount, minorToInput, type AmountError } from '../../lib/amount';

export const MILLI = 1000n;
const NBSP = String.fromCharCode(0x00a0);
const MINUS = String.fromCharCode(0x2212);

/** API number → exact thousandths (rounded to the contract's three decimals); null for NaN/∞. */
export function toMilli(value: number | null | undefined): bigint | null {
  if (value === null || value === undefined || !Number.isFinite(value)) return null;
  // toFixed(3) yields the decimal digits of the nearest thousandth (exact up to 1e21).
  const text = Math.abs(value).toFixed(3);
  const [int = '0', frac = '000'] = text.split('.');
  const milli = BigInt(int) * MILLI + BigInt(frac.padEnd(3, '0'));
  return value < 0 ? -milli : milli;
}

/** Thousandths → the JSON number the API expects (the nearest double prints back exactly). */
export function milliToNumber(milli: bigint): number {
  return Number(milli) / 1000;
}

export type QuantityError = 'empty' | 'invalid' | 'too_precise' | 'too_large';
export type QuantityResult = { ok: true; milli: bigint } | { ok: false; error: QuantityError };

/** Reasonable ceiling for a meter or a tier boundary (a 9-digit counter is already unusual). */
const MAX_QUANTITY_MILLI = 1_000_000_000_000n * MILLI;

/** "12 345,678", "12345.6", ",5" → thousandths. Negative values are not meter readings. */
export function parseQuantity(text: string): QuantityResult {
  const compact = text.replace(/\s+/g, '');
  if (!compact) return { ok: false, error: 'empty' };
  const m = /^(\d*)(?:[.,](\d*))?$/.exec(compact);
  if (!m || (!m[1] && !m[2])) return { ok: false, error: 'invalid' };
  const frac = m[2] ?? '';
  if (frac.length > 3) return { ok: false, error: 'too_precise' };
  const milli = BigInt(m[1] || '0') * MILLI + BigInt(frac.padEnd(3, '0'));
  if (milli > MAX_QUANTITY_MILLI) return { ok: false, error: 'too_large' };
  return { ok: true, milli };
}

function group(digits: string, separator: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, separator);
}

/** Thousandths → "12 345,6" (no-break grouping, decimal comma, trailing zeros dropped). */
export function formatQuantity(milli: bigint, options: { maxFraction?: number } = {}): string {
  const negative = milli < 0n;
  let abs = negative ? -milli : milli;
  const maxFraction = options.maxFraction ?? 3;
  if (maxFraction < 3) {
    const step = 10n ** BigInt(3 - maxFraction);
    abs = ((abs + step / 2n) / step) * step;
  }
  const int = group((abs / MILLI).toString(), NBSP);
  const frac = (abs % MILLI).toString().padStart(3, '0').slice(0, maxFraction).replace(/0+$/, '');
  return `${negative ? MINUS : ''}${int}${frac ? ',' + frac : ''}`;
}

/** Thousandths → editable text ("12345,6"): no grouping, so typing next to it stays simple. */
export function quantityToInput(milli: bigint): string {
  return formatQuantity(milli).replace(new RegExp(NBSP, 'g'), '');
}

/** Live input filter for a quantity field: refuses letters, a second separator, a fourth decimal. */
export function filterQuantityInput(raw: string): string | null {
  const text = raw.replace(/\s+/g, '');
  if (!text) return '';
  if (!/^\d*(?:[.,]\d{0,3})?$/.test(text)) return null;
  return text.replace('.', ',');
}

/** Integer division of non-negative BigInts, rounding half up. */
export function divRoundHalfUp(numerator: bigint, divisor: bigint): bigint {
  return (numerator * 2n + divisor) / (2n * divisor);
}

// ── Tariff ─────────────────────────────────────────────────────────────────

export interface TierLine {
  /** Index of the tier in the tariff. */
  index: number;
  /** The tier's range in thousandths: (from, to]; `to` null for the open last tier. */
  fromMilli: bigint;
  toMilli: bigint | null;
  /** How much of the consumption falls into this tier. */
  quantityMilli: bigint;
  priceMinor: bigint;
  /** This line's cost, rounded to whole minor units (display only; the total is rounded once). */
  costMinor: bigint;
}

export interface TariffCost {
  totalMinor: bigint;
  lines: TierLine[];
}

/**
 * Cost of `consumptionMilli` under tiered prices: the first tier's price up to its `upTo`, the next
 * tier's price for the part above it, and so on; the last tier (`upTo: null`) takes the rest.
 * null when there is no tariff or the consumption is negative. A tariff whose last tier still has a
 * limit (not allowed by the contract) bills the remainder at that last price rather than dropping it.
 */
export function tariffCost(tiers: readonly TariffTier[], consumptionMilli: bigint): TariffCost | null {
  if (tiers.length === 0 || consumptionMilli < 0n) return null;
  const lines: TierLine[] = [];
  let remaining = consumptionMilli;
  let from = 0n;
  let exact = 0n; // thousandths of a minor unit
  for (let index = 0; index < tiers.length && remaining > 0n; index++) {
    const tier = tiers[index]!;
    const last = index === tiers.length - 1;
    const limit = last ? null : toMilli(tier.upTo);
    const width = limit === null ? remaining : limit - from;
    const quantity = width < remaining ? (width > 0n ? width : 0n) : remaining;
    const price = BigInt(tier.priceMinor);
    if (quantity > 0n) {
      exact += quantity * price;
      lines.push({ index, fromMilli: from, toMilli: limit, quantityMilli: quantity, priceMinor: price, costMinor: divRoundHalfUp(quantity * price, MILLI) });
      remaining -= quantity;
    }
    if (limit !== null && limit > from) from = limit;
  }
  return { totalMinor: divRoundHalfUp(exact, MILLI), lines };
}

/** Consumption between two readings: from zero after a meter replacement (`reset`). */
export function consumptionMilli(previousMilli: bigint | null, valueMilli: bigint, reset: boolean): bigint | null {
  if (reset) return valueMilli;
  if (previousMilli === null) return null;
  return valueMilli - previousMilli;
}

/** Per-day average in thousandths (rounded half up); null without a positive number of days. */
export function dailyAverageMilli(consumption: bigint, days: number): bigint | null {
  if (!Number.isInteger(days) || days <= 0 || consumption < 0n) return null;
  return divRoundHalfUp(consumption, BigInt(days));
}

// ── Tariff editor ──────────────────────────────────────────────────────────

export const MAX_TIERS = 6;

export interface TierDraft {
  /** "Up to" in units; ignored on the last tier (open-ended). */
  upTo: string;
  price: string;
}

export type TierErrorCode = 'required' | 'invalid' | 'too_precise' | 'too_large' | 'not_ascending' | 'zero';
export type TierErrors = { upTo?: TierErrorCode; price?: TierErrorCode }[];

const amountCode = (e: AmountError): TierErrorCode => (e === 'empty' ? 'required' : e === 'negative' ? 'invalid' : e);
const quantityCode = (e: QuantityError): TierErrorCode => (e === 'empty' ? 'required' : e);

/** The editor's rows → contract tiers, or per-row errors. An empty editor means "no tariff". */
export function tiersFromDraft(draft: readonly TierDraft[], currency: string): { errors: TierErrors; tiers: TariffTier[] | null } {
  const errors: TierErrors = draft.map(() => ({}));
  const tiers: TariffTier[] = [];
  let previous = 0n;
  draft.forEach((row, i) => {
    const last = i === draft.length - 1;
    const price = parseAmount(row.price, currency);
    if (!price.ok) errors[i]!.price = amountCode(price.error);
    let upTo: number | null = null;
    if (!last) {
      const q = parseQuantity(row.upTo);
      if (!q.ok) errors[i]!.upTo = quantityCode(q.error);
      else if (q.milli === 0n) errors[i]!.upTo = 'zero';
      else if (q.milli <= previous) errors[i]!.upTo = 'not_ascending';
      else {
        previous = q.milli;
        upTo = milliToNumber(q.milli);
      }
    }
    if (price.ok) tiers.push({ upTo, priceMinor: minorToNumber(price.minor) });
  });
  const failed = errors.some((e) => e.upTo || e.price);
  return { errors, tiers: failed ? null : tiers };
}

export function draftFromTiers(tiers: readonly TariffTier[], currency: string): TierDraft[] {
  return tiers.map((tier, i) => ({
    upTo: i < tiers.length - 1 ? quantityToInput(toMilli(tier.upTo) ?? 0n) : '',
    price: minorToInput(tier.priceMinor, currency),
  }));
}

/**
 * A worked example for the editor's explanation: a consumption a quarter above the first limit
 * (so at least two tiers are touched), or 100 units with a single price. null without a tariff.
 */
export function tariffExample(tiers: readonly TariffTier[]): { consumptionMilli: bigint; cost: TariffCost } | null {
  if (tiers.length === 0) return null;
  const first = tiers.length > 1 ? toMilli(tiers[0]!.upTo) : null;
  const consumption = first !== null && first > 0n ? divRoundHalfUp(first * 5n, 4n * MILLI) * MILLI : 100n * MILLI;
  const cost = tariffCost(tiers, consumption);
  return cost ? { consumptionMilli: consumption, cost } : null;
}
