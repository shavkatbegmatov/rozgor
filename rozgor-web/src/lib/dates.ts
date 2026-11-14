/**
 * Calendar maths in a household's IANA time zone, using only Intl (no date library).
 * The API stores UTC instants; "which day" and "which month" always depend on the household zone:
 * 23:30 in Tashkent on 14 November is 18:30 UTC — still the 14th — while 00:30 on the 15th is
 * 19:30 UTC on the 14th.
 */

export const DEFAULT_TIMEZONE = 'Asia/Tashkent';

export interface YearMonth {
  year: number;
  /** 1–12 */
  month: number;
}

interface Parts {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  second: number;
}

const formatters = new Map<string, Intl.DateTimeFormat>();

function formatter(timeZone: string): Intl.DateTimeFormat {
  let f = formatters.get(timeZone);
  if (!f) {
    f = new Intl.DateTimeFormat('en-US', {
      timeZone,
      hourCycle: 'h23',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    });
    formatters.set(timeZone, f);
  }
  return f;
}

/** A zone the runtime knows, or the default (a bad zone from the server must not crash the UI). */
export function safeTimezone(timeZone: string | null | undefined): string {
  if (!timeZone) return DEFAULT_TIMEZONE;
  try {
    formatter(timeZone);
    return timeZone;
  } catch {
    return DEFAULT_TIMEZONE;
  }
}

export function zonedParts(date: Date, timeZone: string): Parts {
  const out: Record<string, number> = {};
  for (const p of formatter(safeTimezone(timeZone)).formatToParts(date)) {
    if (p.type !== 'literal') out[p.type] = Number(p.value);
  }
  return {
    year: out.year ?? 1970,
    month: out.month ?? 1,
    day: out.day ?? 1,
    hour: (out.hour ?? 0) % 24,
    minute: out.minute ?? 0,
    second: out.second ?? 0,
  };
}

/** Zone offset (ms, east positive) at a given instant. */
function offsetAt(instant: number, timeZone: string): number {
  const p = zonedParts(new Date(instant), timeZone);
  const asUtc = Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second);
  return asUtc - Math.floor(instant / 1000) * 1000;
}

/** Local wall time in `timeZone` → the UTC instant. Handles DST gaps by re-checking the offset. */
export function zonedToUtc(year: number, month: number, day: number, hour: number, minute: number, timeZone: string): Date {
  const guess = Date.UTC(year, month - 1, day, hour, minute);
  const first = offsetAt(guess, timeZone);
  let instant = guess - first;
  const second = offsetAt(instant, timeZone);
  if (second !== first) instant = guess - second;
  return new Date(instant);
}

const pad = (n: number, width = 2) => String(n).padStart(width, '0');

/** "YYYY-MM-DD" of the instant, in the zone. */
export function dayKey(instant: Date | string, timeZone: string): string {
  const p = zonedParts(typeof instant === 'string' ? new Date(instant) : instant, timeZone);
  return `${pad(p.year, 4)}-${pad(p.month)}-${pad(p.day)}`;
}

export function parseDayKey(key: string): { year: number; month: number; day: number } | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key);
  if (!m) return null;
  const year = Number(m[1]);
  const month = Number(m[2]);
  const day = Number(m[3]);
  const check = new Date(Date.UTC(year, month - 1, day));
  if (check.getUTCFullYear() !== year || check.getUTCMonth() !== month - 1 || check.getUTCDate() !== day) return null;
  return { year, month, day };
}

/** Calendar arithmetic on a day key (zone-free: a day key is already local). */
export function shiftDay(key: string, delta: number): string {
  const p = parseDayKey(key);
  if (!p) return key;
  const d = new Date(Date.UTC(p.year, p.month - 1, p.day + delta));
  return `${pad(d.getUTCFullYear(), 4)}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
}

/** 0 = Sunday … 6 = Saturday, for a day key. */
export function weekday(key: string): number {
  const p = parseDayKey(key);
  return p ? new Date(Date.UTC(p.year, p.month - 1, p.day)).getUTCDay() : 0;
}

export function monthOf(instant: Date, timeZone: string): YearMonth {
  const p = zonedParts(instant, timeZone);
  return { year: p.year, month: p.month };
}

export function shiftMonth(ym: YearMonth, delta: number): YearMonth {
  const index = ym.year * 12 + (ym.month - 1) + delta;
  return { year: Math.floor(index / 12), month: (index % 12) + 1 };
}

export function compareMonth(a: YearMonth, b: YearMonth): number {
  return a.year * 12 + a.month - (b.year * 12 + b.month);
}

export function monthKey(ym: YearMonth): string {
  return `${pad(ym.year, 4)}-${pad(ym.month)}`;
}

export function parseMonthKey(key: string | null | undefined): YearMonth | null {
  const m = key ? /^(\d{4})-(\d{2})$/.exec(key) : null;
  if (!m) return null;
  const month = Number(m[2]);
  return month >= 1 && month <= 12 ? { year: Number(m[1]), month } : null;
}

/** `[from, to)` of a calendar month in the zone, as RFC 3339 UTC strings for `from`/`to` query params. */
export function monthBounds(ym: YearMonth, timeZone: string): { from: string; to: string } {
  const next = shiftMonth(ym, 1);
  return {
    from: zonedToUtc(ym.year, ym.month, 1, 0, 0, timeZone).toISOString(),
    to: zonedToUtc(next.year, next.month, 1, 0, 0, timeZone).toISOString(),
  };
}

/** "HH:MM" local time of the instant. */
export function timeOfDay(instant: Date | string, timeZone: string): string {
  const p = zonedParts(typeof instant === 'string' ? new Date(instant) : instant, timeZone);
  return `${pad(p.hour)}:${pad(p.minute)}`;
}

/**
 * `occurredAt` for a chosen day: today → now (keeps the real order of today's entries); any other
 * day → 12:00 local, a time that can never fall onto a neighbouring day in any zone.
 */
export function occurredAtForDay(key: string, timeZone: string, now: Date = new Date()): string {
  if (key === dayKey(now, timeZone)) return now.toISOString();
  const p = parseDayKey(key);
  if (!p) return now.toISOString();
  return zonedToUtc(p.year, p.month, p.day, 12, 0, timeZone).toISOString();
}
