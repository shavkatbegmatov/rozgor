/**
 * A period in words. The title (the toolbar, the picker's header) names a calendar unit when the
 * period is one and always carries the year: "Dekabr 2026", "4-chorak 2026", "2026-yil", "2026-yil
 * 1–7-dekabr". The short dates beside a preset leave the year out (a preset is near today) except
 * for a whole year. Russian puts a month after a day number in the genitive ("1–7 декабря"); Uzbek
 * puts the year first. Pure: `t` is the only way into the dictionaries.
 */
import { monthName, weekdayName } from '../../../lib/dateLabels';
import { parseDayKey } from '../../../lib/dates';
import type { ExpertT } from '../i18n';
import { grainOf, wholeMonths, type Period } from './period';

type Day = { year: number; month: number; day: number };

/** "Dekabr": a month standing on its own (the dictionaries keep the lower case a date needs). */
export function monthLabel(t: ExpertT, month: number): string {
  const name = monthName(t, month);
  return name.charAt(0).toUpperCase() + name.slice(1);
}

export function periodTitle(t: ExpertT, period: Period): string {
  if (grainOf(period) !== 'quarter') return datesOf(t, period, true);
  const p = parseDayKey(period.from)!;
  return t('expert.period.quarterOf', { quarter: (p.month + 2) / 3, year: p.year });
}

export function presetDates(t: ExpertT, period: Period): string {
  return datesOf(t, period, false);
}

function datesOf(t: ExpertT, period: Period, withYear: boolean): string {
  const a = parseDayKey(period.from)!;
  const b = parseDayKey(period.to)!;
  const grain = grainOf(period);
  if (grain === 'year') return t('expert.period.year', { year: a.year });

  const dayMonth = (p: Day) => t(withYear ? 'date.dayMonthYear' : 'date.dayMonth', { day: p.day, month: monthName(t, p.month), year: p.year });
  if (grain === 'day') return t('expert.period.day', { date: dayMonth(a), weekday: weekdayName(t, period.from) });

  if (wholeMonths(period) !== null) {
    const first = monthLabel(t, a.month);
    const last = monthName(t, b.month);
    const withYearOf = (month: string, year: number) => (withYear ? t('date.monthYear', { month, year }) : month);
    if (a.year !== b.year) return t('expert.range', { from: withYearOf(first, a.year), to: withYearOf(last, b.year) });
    return withYearOf(a.month === b.month ? first : t('expert.range', { from: first, to: last }), a.year);
  }

  if (a.year !== b.year) return t('expert.range', { from: dayMonth(a), to: dayMonth(b) });
  if (a.month === b.month) {
    const params = { from: a.day, to: b.day, month: monthName(t, a.month), year: a.year };
    return t(withYear ? 'expert.period.daysOfMonthYear' : 'expert.period.daysOfMonth', params);
  }
  const short = (p: Day) => t('date.dayMonth', { day: p.day, month: monthName(t, p.month) });
  return withYear ? t('expert.period.daysOfYear', { from: short(a), to: short(b), year: a.year }) : t('expert.range', { from: short(a), to: short(b) });
}
