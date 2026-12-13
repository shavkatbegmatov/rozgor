import type { ForecastCurrency, SpendingForecast } from '../../api/types';
import { roundToWhole, toMinor } from '../../lib/money';

/**
 * «Oy oxiri prognozi» as Home and the Budgets screen show it. The server computes every figure
 * (getSpendingForecast); this only compares and scales them, in BigInt. Home imports it, so it stays
 * small: what only the Budgets screen needs lives in forecastDetail.ts.
 *
 * A forecast is an estimate, so its amounts are shown in whole units ("≈ 12 028 564 soʻm"); what was
 * spent is a fact and is shown exactly.
 */

/** A forecast amount as shown: whole units (half up). */
export function approxMinor(minorUnits: number | bigint, currency: string): bigint {
  return roundToWhole(toMinor(minorUnits) ?? 0n, currency);
}

/**
 * Where the month ends against a limit, by the amounts as shown: over or under by the rounded
 * difference, `even` when that rounds to nothing (no "≈ 0 soʻm oshadi").
 */
export type ForecastVerdict = { kind: 'over' | 'under'; amountMinor: bigint } | { kind: 'even' };

export function forecastVerdict(projectedMinor: number | bigint, limitMinor: number | bigint, currency: string): ForecastVerdict {
  const diff = (toMinor(projectedMinor) ?? 0n) - (toMinor(limitMinor) ?? 0n);
  const shown = approxMinor(diff < 0n ? -diff : diff, currency);
  if (shown === 0n) return { kind: 'even' };
  return { kind: diff > 0n ? 'over' : 'under', amountMinor: shown };
}

/** `part` as a whole percentage of `whole` (floored), within 0–100; an empty whole is 0. */
export function percentOf(part: number | bigint, whole: number | bigint): number {
  const p = toMinor(part) ?? 0n;
  const w = toMinor(whole) ?? 0n;
  if (w <= 0n || p <= 0n) return 0;
  return p >= w ? 100 : Number((p * 100n) / w);
}

/** The forecast of one currency, if the server gave one. */
export function forecastIn(forecast: SpendingForecast | undefined, currency: string): ForecastCurrency | undefined {
  return forecast?.currencies.find((c) => c.currency === currency);
}
