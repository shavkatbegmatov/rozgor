/**
 * The workbench's period: whole days in the household zone, both ends inclusive, kept in the URL as
 * `?from=YYYY-MM-DD&to=YYYY-MM-DD`. The API gets `[from 00:00, the day after to 00:00)` in the zone.
 * At most 400 days (the contract's limit for a statement; the list itself has none, but loading more
 * than a year into one grid is not what this screen is for).
 *
 * Everything here works on day keys that are already local to the household ("today" comes from
 * `todayIn`), so no unit boundary ever depends on the browser's own time zone.
 */
import { dayKey, parseDayKey, shiftDay, weekday, zonedToUtc } from '../../../lib/dates';

export const MAX_DAYS = 400;

export interface Period {
  /** First day, "YYYY-MM-DD" (local). */
  from: string;
  /** Last day, inclusive. */
  to: string;
}

export const samePeriod = (a: Period, b: Period) => a.from === b.from && a.to === b.to;

/** `inner` lies wholly inside `outer`. */
export const withinPeriod = (inner: Period, outer: Period) => inner.from >= outer.from && inner.to <= outer.to;

export const yearOf = (day: string) => Number(day.slice(0, 4));

const pad = (n: number) => String(n).padStart(2, '0');

/** The 1st of a month; `month` may run past 1–12 (13 is January of the next year). */
export function monthStart(year: number, month: number): string {
  const index = year * 12 + month - 1;
  return `${String(Math.floor(index / 12)).padStart(4, '0')}-${pad((index % 12) + 1)}-01`;
}

/** The first day of the month `months` after the month of `day` (0: its own month). */
function firstOfMonth(day: string, months = 0): string {
  const p = parseDayKey(day)!;
  return monthStart(p.year, p.month + months);
}

/** The last day of the month `months` after the month of `day`. */
function lastOfMonth(day: string, months = 0): string {
  return shiftDay(firstOfMonth(day, months + 1), -1);
}

const dayNumber = (day: string) => {
  const p = parseDayKey(day)!;
  return Date.UTC(p.year, p.month - 1, p.day) / 86_400_000;
};

/** Days in the period, both ends counted. */
export function periodDays(period: Period): number {
  return dayNumber(period.to) - dayNumber(period.from) + 1;
}

/** The day in the middle (the earlier one of two). A week's is its Thursday. */
export function middleDay(period: Period): string {
  return shiftDay(period.from, Math.floor((periodDays(period) - 1) / 2));
}

// ── Calendar units ──────────────────────────────────────────────────────────

/** Weeks run Monday to Sunday. */
export type Grain = 'day' | 'week' | 'month' | 'quarter' | 'year';
export const GRAINS: readonly Grain[] = ['day', 'week', 'month', 'quarter', 'year'];

/** The Monday of the week of a day. */
export function weekStart(day: string): string {
  return shiftDay(day, -((weekday(day) + 6) % 7));
}

/** The unit of `grain` that contains `day`. */
export function unitAt(grain: Grain, day: string): Period {
  switch (grain) {
    case 'day':
      return { from: day, to: day };
    case 'week': {
      const from = weekStart(day);
      return { from, to: shiftDay(from, 6) };
    }
    case 'month':
      return { from: firstOfMonth(day), to: lastOfMonth(day) };
    case 'quarter': {
      const p = parseDayKey(day)!;
      const from = monthStart(p.year, p.month - ((p.month - 1) % 3));
      return { from, to: lastOfMonth(from, 2) };
    }
    case 'year': {
      const year = yearOf(day);
      return { from: monthStart(year, 1), to: lastOfMonth(monthStart(year, 12)) };
    }
  }
}

/** The calendar unit the period is exactly, or null for any other range. */
export function grainOf(period: Period): Grain | null {
  return GRAINS.find((grain) => samePeriod(unitAt(grain, period.from), period)) ?? null;
}

/**
 * The unit of `grain` to show instead of `period`: the one with today when the period has today;
 * otherwise, zooming in (to a shorter unit), the one with the period's first day, and zooming out,
 * the one with its middle day — the unit that holds the period, or most of it when it straddles two
 * (a week belongs to the month and year of its Thursday).
 */
export function zoomPeriod(period: Period, grain: Grain, today: string): Period {
  if (period.from <= today && today <= period.to) return unitAt(grain, today);
  const first = unitAt(grain, period.from);
  return periodDays(first) < periodDays(period) ? first : unitAt(grain, middleDay(period));
}

/** How many whole calendar months the period is (from a 1st to a month's last day), or null. */
export function wholeMonths(period: Period): number | null {
  if (!period.from.endsWith('-01') || shiftDay(period.to, 1).slice(8) !== '01') return null;
  const a = parseDayKey(period.from)!;
  const b = parseDayKey(period.to)!;
  return (b.year - a.year) * 12 + (b.month - a.month) + 1;
}

/**
 * The previous (−1) or next (+1) period of the same shape: whole months (a month, a quarter, a year
 * among them) by as many months, anything else (a day, a week) by its number of days.
 */
export function stepPeriod(period: Period, direction: -1 | 1): Period {
  const months = wholeMonths(period);
  if (months !== null) {
    const from = firstOfMonth(period.from, direction * months);
    return { from, to: lastOfMonth(from, months - 1) };
  }
  const days = periodDays(period) * direction;
  return { from: shiftDay(period.from, days), to: shiftDay(period.to, days) };
}

/** Stepping forward never goes past the unit that holds today: the next period would start after it. */
export function canStepForward(period: Period, today: string): boolean {
  return period.to < today;
}

// ── Presets ─────────────────────────────────────────────────────────────────

export type PresetId =
  | 'today'
  | 'thisWeek'
  | 'thisMonth'
  | 'quarter'
  | 'thisYear'
  | 'yesterday'
  | 'lastWeek'
  | 'lastMonth'
  | 'lastQuarter'
  | 'lastYear'
  | 'days7'
  | 'days30'
  | 'days90'
  | 'last2'
  | 'last3'
  | 'last12';

/**
 * How each preset is made from today. The current unit is whole (a row dated later today, or later
 * this month, is never hidden); "last N days" ends today; "last N months" is N whole months ending
 * with this one, so ‹ › step it by N months. `quarter` is this quarter (its id predates the others).
 */
const SPEC: Record<PresetId, { unit: Grain; back: 0 | 1 } | { days: number } | { months: number }> = {
  today: { unit: 'day', back: 0 },
  thisWeek: { unit: 'week', back: 0 },
  thisMonth: { unit: 'month', back: 0 },
  quarter: { unit: 'quarter', back: 0 },
  thisYear: { unit: 'year', back: 0 },
  yesterday: { unit: 'day', back: 1 },
  lastWeek: { unit: 'week', back: 1 },
  lastMonth: { unit: 'month', back: 1 },
  lastQuarter: { unit: 'quarter', back: 1 },
  lastYear: { unit: 'year', back: 1 },
  days7: { days: 7 },
  days30: { days: 30 },
  days90: { days: 90 },
  last2: { months: 2 },
  last3: { months: 3 },
  last12: { months: 12 },
};

export type PresetGroup = 'current' | 'previous' | 'recent';

/** The picker's columns; the rows of the first two line up by unit (today beside yesterday…). */
export const PRESET_GROUPS: readonly { id: PresetGroup; presets: readonly PresetId[] }[] = [
  { id: 'current', presets: ['today', 'thisWeek', 'thisMonth', 'quarter', 'thisYear'] },
  { id: 'previous', presets: ['yesterday', 'lastWeek', 'lastMonth', 'lastQuarter', 'lastYear'] },
  { id: 'recent', presets: ['days7', 'days30', 'days90', 'last2', 'last3', 'last12'] },
];

export const PRESETS: readonly PresetId[] = PRESET_GROUPS.flatMap((g) => g.presets);
export const DEFAULT_PRESET: PresetId = 'last2';

export const isPresetId = (value: unknown): value is PresetId => PRESETS.includes(value as PresetId);

export function presetPeriod(id: PresetId, today: string): Period {
  const spec = SPEC[id];
  if ('unit' in spec) {
    const unit = unitAt(spec.unit, today);
    return spec.back ? stepPeriod(unit, -1) : unit;
  }
  if ('days' in spec) return { from: shiftDay(today, 1 - spec.days), to: today };
  return { from: firstOfMonth(today, 1 - spec.months), to: lastOfMonth(today) };
}

/** The preset this period is today (the first in the picker's order when two coincide), or null. */
export function matchPreset(period: Period, today: string): PresetId | null {
  return PRESETS.find((id) => samePeriod(presetPeriod(id, today), period)) ?? null;
}

// ── Validation, the URL and the first period ───────────────────────────────

export type PeriodError = 'invalid' | 'order' | 'too_long';

export function checkPeriod(from: string, to: string): { ok: true; period: Period } | { ok: false; error: PeriodError } {
  if (!parseDayKey(from) || !parseDayKey(to)) return { ok: false, error: 'invalid' };
  if (from > to) return { ok: false, error: 'order' };
  const period = { from, to };
  if (periodDays(period) > MAX_DAYS) return { ok: false, error: 'too_long' };
  return { ok: true, period };
}

/** The period in the URL, or null when it is missing or invalid. */
export function periodFromParams(params: URLSearchParams): Period | null {
  const checked = checkPeriod(params.get('from') ?? '', params.get('to') ?? '');
  return checked.ok ? checked.period : null;
}

/** The period to fall back on: the remembered preset (resolved against today), else the default. */
export function homePeriod(remembered: PresetId | null, today: string): Period {
  return presetPeriod(remembered ?? DEFAULT_PRESET, today);
}

/** Where the workbench opens: the URL's period, else the kept draft's, else the home period. */
export function openingPeriod(params: URLSearchParams, kept: Period | null, remembered: PresetId | null, today: string): Period {
  return periodFromParams(params) ?? kept ?? homePeriod(remembered, today);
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
