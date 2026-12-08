/**
 * The workbench's period: whole days in the household zone, both ends inclusive, kept in the URL as
 * `?from=YYYY-MM-DD&to=YYYY-MM-DD`. The API gets `[from 00:00, the day after to 00:00)` in the zone.
 * At most 400 days (the contract's limit for a statement; the list itself has none, but loading more
 * than a year into one grid is not what this screen is for).
 */
import { dayKey, parseDayKey, shiftDay, zonedToUtc } from '../../../lib/dates';

export const MAX_DAYS = 400;

export type PresetId = 'thisMonth' | 'lastMonth' | 'last2' | 'last3' | 'quarter';
export const PRESETS: readonly PresetId[] = ['thisMonth', 'lastMonth', 'last2', 'last3', 'quarter'];
export const DEFAULT_PRESET: PresetId = 'last2';

export interface Period {
  /** First day, "YYYY-MM-DD" (local). */
  from: string;
  /** Last day, inclusive. */
  to: string;
}

const pad = (n: number) => String(n).padStart(2, '0');
const firstOf = (year: number, month: number) => {
  const index = year * 12 + month - 1;
  return `${String(Math.floor(index / 12)).padStart(4, '0')}-${pad((index % 12) + 1)}-01`;
};

/** The last day of the month `months` after the month of `day` (0: its own month). */
function lastOfMonth(day: string, months = 0): string {
  const p = parseDayKey(day)!;
  return shiftDay(firstOf(p.year, p.month + months + 1), -1);
}

/** The first day of the month `months` after the month of `day`. */
function firstOfMonth(day: string, months = 0): string {
  const p = parseDayKey(day)!;
  return firstOf(p.year, p.month + months);
}

export function presetPeriod(id: PresetId, today: string): Period {
  switch (id) {
    case 'thisMonth':
      return { from: firstOfMonth(today), to: lastOfMonth(today) };
    case 'lastMonth':
      return { from: firstOfMonth(today, -1), to: lastOfMonth(today, -1) };
    case 'last2':
      return { from: firstOfMonth(today, -1), to: lastOfMonth(today) };
    case 'last3':
      return { from: firstOfMonth(today, -2), to: lastOfMonth(today) };
    case 'quarter': {
      const p = parseDayKey(today)!;
      const start = p.month - ((p.month - 1) % 3);
      const from = firstOf(p.year, start);
      return { from, to: lastOfMonth(from, 2) };
    }
  }
}

/** The preset this period is today, or null for a custom range. */
export function matchPreset(period: Period, today: string): PresetId | null {
  return PRESETS.find((id) => {
    const p = presetPeriod(id, today);
    return p.from === period.from && p.to === period.to;
  }) ?? null;
}

const dayNumber = (day: string) => {
  const p = parseDayKey(day)!;
  return Date.UTC(p.year, p.month - 1, p.day) / 86_400_000;
};

/** Days in the period, both ends counted. */
export function periodDays(period: Period): number {
  return dayNumber(period.to) - dayNumber(period.from) + 1;
}

/** Whole calendar months: from the 1st to a month's last day. */
function monthsSpanned(period: Period): number | null {
  if (!period.from.endsWith('-01') || shiftDay(period.to, 1).slice(8) !== '01') return null;
  const a = parseDayKey(period.from)!;
  const b = parseDayKey(period.to)!;
  return (b.year - a.year) * 12 + (b.month - a.month) + 1;
}

/** The previous (−1) or next (+1) period of the same shape: whole months by months, else by days. */
export function stepPeriod(period: Period, direction: -1 | 1): Period {
  const months = monthsSpanned(period);
  if (months !== null) {
    const from = firstOfMonth(period.from, direction * months);
    return { from, to: lastOfMonth(from, months - 1) };
  }
  const days = periodDays(period) * direction;
  return { from: shiftDay(period.from, days), to: shiftDay(period.to, days) };
}

export type PeriodError = 'invalid' | 'order' | 'too_long';

export function checkPeriod(from: string, to: string): { ok: true; period: Period } | { ok: false; error: PeriodError } {
  if (!parseDayKey(from) || !parseDayKey(to)) return { ok: false, error: 'invalid' };
  if (from > to) return { ok: false, error: 'order' };
  const period = { from, to };
  if (periodDays(period) > MAX_DAYS) return { ok: false, error: 'too_long' };
  return { ok: true, period };
}

/** The period in the URL, or the default one when it is missing or invalid. */
export function periodFromParams(params: URLSearchParams, today: string): Period {
  const checked = checkPeriod(params.get('from') ?? '', params.get('to') ?? '');
  return checked.ok ? checked.period : presetPeriod(DEFAULT_PRESET, today);
}

/** `from`/`to` for the API: `[from 00:00, the day after to 00:00)` in the zone, as UTC instants. */
export function periodBounds(period: Period, timezone: string): { from: string; to: string } {
  const at = (day: string) => {
    const p = parseDayKey(day)!;
    return zonedToUtc(p.year, p.month, p.day, 0, 0, timezone).toISOString();
  };
  return { from: at(period.from), to: at(shiftDay(period.to, 1)) };
}

export function todayIn(now: Date, timezone: string): string {
  return dayKey(now, timezone);
}
