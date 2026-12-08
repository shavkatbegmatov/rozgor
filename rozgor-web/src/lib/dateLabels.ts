import type { MessageKey, Params } from '../i18n';
import { parseDayKey, shiftDay, weekday, type YearMonth } from './dates';

type T = (key: MessageKey, params?: Params) => string;

const MONTH_KEYS = [
  'month.1',
  'month.2',
  'month.3',
  'month.4',
  'month.5',
  'month.6',
  'month.7',
  'month.8',
  'month.9',
  'month.10',
  'month.11',
  'month.12',
] as const satisfies readonly MessageKey[];

const WEEKDAY_KEYS = [
  'weekday.0',
  'weekday.1',
  'weekday.2',
  'weekday.3',
  'weekday.4',
  'weekday.5',
  'weekday.6',
] as const satisfies readonly MessageKey[];

export function monthName(t: T, month: number): string {
  return t(MONTH_KEYS[(month - 1 + 12) % 12]!);
}

/** "shanba" for a day key (lower case: it follows a date). */
export function weekdayName(t: T, key: string): string {
  return t(WEEKDAY_KEYS[weekday(key)]!);
}

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** "14-noyabr" or, in another year, "2025-yil 14-noyabr". */
export function formatDay(t: T, key: string, todayKey: string): string {
  const p = parseDayKey(key);
  if (!p) return key;
  const params = { day: p.day, month: monthName(t, p.month), year: p.year };
  return p.year === parseDayKey(todayKey)?.year ? t('date.dayMonth', params) : t('date.dayMonthYear', params);
}

/** History day header: "Bugun", "Kecha", or "14-noyabr, shanba". */
export function formatDayHeading(t: T, key: string, todayKey: string): string {
  if (key === todayKey) return t('date.today');
  if (key === shiftDay(todayKey, -1)) return t('date.yesterday');
  return `${formatDay(t, key, todayKey)}, ${weekdayName(t, key)}`;
}

/** "Noyabr" in the current year, "Noyabr 2025" otherwise. */
export function formatMonth(t: T, ym: YearMonth, current: YearMonth): string {
  const name = capitalize(monthName(t, ym.month));
  return ym.year === current.year ? name : t('date.monthYear', { month: name, year: ym.year });
}
