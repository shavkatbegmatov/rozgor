import { describe, expect, it } from 'vitest';
import {
  dayKey,
  monthBounds,
  monthOf,
  occurredAtForDay,
  parseDayKey,
  parseMonthKey,
  safeTimezone,
  shiftDay,
  shiftMonth,
  timeOfDay,
  weekday,
  zonedToUtc,
} from './dates';

const TASHKENT = 'Asia/Tashkent'; // UTC+5, no DST

describe('dayKey in the household zone', () => {
  it('keeps 23:30 Tashkent on the same local day (18:30 UTC)', () => {
    expect(dayKey('2026-11-14T18:30:00Z', TASHKENT)).toBe('2026-11-14');
    expect(timeOfDay('2026-11-14T18:30:00Z', TASHKENT)).toBe('23:30');
  });

  it('moves 00:30 Tashkent to the next local day although UTC is still the 14th', () => {
    expect(dayKey('2026-11-14T19:30:00Z', TASHKENT)).toBe('2026-11-15');
    expect(dayKey('2026-11-14T19:30:00Z', 'UTC')).toBe('2026-11-14');
  });

  it('works for zones west of UTC', () => {
    expect(dayKey('2026-11-15T03:00:00Z', 'America/New_York')).toBe('2026-11-14');
  });

  it('falls back to Tashkent for an unknown zone', () => {
    expect(safeTimezone('Mars/Olympus')).toBe(TASHKENT);
    expect(safeTimezone(null)).toBe(TASHKENT);
    expect(dayKey('2026-11-14T19:30:00Z', 'Mars/Olympus')).toBe('2026-11-15');
  });
});

describe('monthBounds', () => {
  it('computes [from, to) of a month in Tashkent as UTC instants', () => {
    expect(monthBounds({ year: 2026, month: 11 }, TASHKENT)).toEqual({
      from: '2026-10-31T19:00:00.000Z',
      to: '2026-11-30T19:00:00.000Z',
    });
  });

  it('includes a 23:30 transaction on the last day of the month', () => {
    const { from, to } = monthBounds({ year: 2026, month: 11 }, TASHKENT);
    const lastEvening = Date.parse('2026-11-30T18:30:00Z'); // 30 Nov 23:30 Tashkent
    const nextMidnight = Date.parse('2026-11-30T19:00:00Z'); // 1 Dec 00:00 Tashkent
    expect(lastEvening >= Date.parse(from) && lastEvening < Date.parse(to)).toBe(true);
    expect(nextMidnight < Date.parse(to)).toBe(false);
  });

  it('rolls over the year', () => {
    expect(monthBounds({ year: 2026, month: 12 }, TASHKENT)).toEqual({
      from: '2026-11-30T19:00:00.000Z',
      to: '2026-12-31T19:00:00.000Z',
    });
  });

  it('follows daylight saving time changes', () => {
    // Berlin: UTC+1 in winter, UTC+2 in summer (DST starts 29 March 2026).
    expect(monthBounds({ year: 2026, month: 3 }, 'Europe/Berlin')).toEqual({
      from: '2026-02-28T23:00:00.000Z',
      to: '2026-03-31T22:00:00.000Z',
    });
  });

  it('differs between zones for the same calendar month', () => {
    expect(monthBounds({ year: 2026, month: 11 }, 'UTC').from).toBe('2026-11-01T00:00:00.000Z');
    expect(monthBounds({ year: 2026, month: 11 }, 'America/New_York').from).toBe('2026-11-01T04:00:00.000Z');
  });
});

describe('month and day helpers', () => {
  it('monthOf uses the zone', () => {
    expect(monthOf(new Date('2026-11-30T19:30:00Z'), TASHKENT)).toEqual({ year: 2026, month: 12 });
    expect(monthOf(new Date('2026-11-30T19:30:00Z'), 'UTC')).toEqual({ year: 2026, month: 11 });
  });

  it('shiftMonth and shiftDay cross year and month ends', () => {
    expect(shiftMonth({ year: 2026, month: 1 }, -1)).toEqual({ year: 2025, month: 12 });
    expect(shiftMonth({ year: 2026, month: 11 }, 2)).toEqual({ year: 2027, month: 1 });
    expect(shiftDay('2026-03-01', -1)).toBe('2026-02-28');
    expect(shiftDay('2024-02-28', 1)).toBe('2024-02-29');
    expect(shiftDay('2026-12-31', 1)).toBe('2027-01-01');
  });

  it('parses keys strictly', () => {
    expect(parseDayKey('2026-02-30')).toBeNull();
    expect(parseDayKey('2026-11-14')).toEqual({ year: 2026, month: 11, day: 14 });
    expect(parseMonthKey('2026-13')).toBeNull();
    expect(parseMonthKey('2026-01')).toEqual({ year: 2026, month: 1 });
    expect(weekday('2026-11-14')).toBe(6); // Saturday
  });

  it('zonedToUtc converts local wall time', () => {
    expect(zonedToUtc(2026, 11, 14, 23, 30, TASHKENT).toISOString()).toBe('2026-11-14T18:30:00.000Z');
  });
});

describe('occurredAtForDay', () => {
  const now = new Date('2026-11-14T18:30:00Z'); // 23:30 in Tashkent

  it('uses the current instant for today', () => {
    expect(occurredAtForDay('2026-11-14', TASHKENT, now)).toBe(now.toISOString());
  });

  it('uses local noon for other days, which stays on that local day', () => {
    const iso = occurredAtForDay('2026-11-13', TASHKENT, now);
    expect(iso).toBe('2026-11-13T07:00:00.000Z');
    expect(dayKey(iso, TASHKENT)).toBe('2026-11-13');
  });
});
