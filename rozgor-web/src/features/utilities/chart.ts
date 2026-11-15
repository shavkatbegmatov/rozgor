/**
 * Consumption per period from a service's readings, for the CSS bar chart. Each period ends at a
 * reading and starts at the previous one (or at zero after a meter replacement).
 */
import type { MeterReading } from '../../api/types';
import { daysBetween } from './due';
import { consumptionMilli, dailyAverageMilli, toMilli } from './tariff';

/** Same threshold as the server's anomaly: the per-day use grew by at least this many percent. */
export const JUMP_PERCENT = 40n;

export interface ConsumptionPeriod {
  readingId: number;
  from: string;
  to: string;
  days: number;
  consumptionMilli: bigint;
  dailyMilli: bigint | null;
  /** Bar height, 0–100 (relative to the largest period shown). */
  percent: number;
  /** Per-day use at least JUMP_PERCENT above the previous period's. */
  jump: boolean;
  reset: boolean;
}

/** Periods oldest first, at most `limit` (the latest ones). Negative or undated gaps are skipped. */
export function consumptionPeriods(readings: readonly MeterReading[], limit = 12): ConsumptionPeriod[] {
  const sorted = [...readings].sort((a, b) => (a.readingOn < b.readingOn ? -1 : a.readingOn > b.readingOn ? 1 : a.id - b.id));
  const periods: Omit<ConsumptionPeriod, 'percent' | 'jump'>[] = [];
  for (let i = 1; i < sorted.length; i++) {
    const prev = sorted[i - 1]!;
    const cur = sorted[i]!;
    const value = toMilli(cur.value);
    if (value === null) continue;
    const consumption = consumptionMilli(toMilli(prev.value), value, cur.reset);
    const days = daysBetween(prev.readingOn, cur.readingOn);
    if (consumption === null || consumption < 0n || days <= 0) continue;
    periods.push({ readingId: cur.id, from: prev.readingOn, to: cur.readingOn, days, consumptionMilli: consumption, dailyMilli: dailyAverageMilli(consumption, days), reset: cur.reset });
  }
  const withJumps = periods.map((p, i) => {
    const before = periods[i - 1];
    const jump = !!before && before.dailyMilli !== null && before.dailyMilli > 0n && p.dailyMilli !== null && p.dailyMilli * 100n >= before.dailyMilli * (100n + JUMP_PERCENT);
    return { ...p, jump };
  });
  const shown = withJumps.slice(-limit);
  const max = shown.reduce((m, p) => (p.consumptionMilli > m ? p.consumptionMilli : m), 0n);
  return shown.map((p) => ({ ...p, percent: max === 0n ? 0 : Number((p.consumptionMilli * 1000n) / max) / 10 }));
}
