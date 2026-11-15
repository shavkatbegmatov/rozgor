import type { RecurringRule } from '../../api/types';
import { monthName } from '../../lib/dateLabels';
import { ruleDue } from './due';
import { dueLabel } from './dueLabel';
import type { UT, UtilKey } from './i18n';
import { scheduleOf, type Schedule } from './recurring';

/** ISO weekday (1 = Monday … 7 = Sunday) → the dictionary's weekday names (0 = Sunday). */
export const ISO_WEEKDAY_KEY: Record<number, UtilKey> = {
  1: 'weekday.1',
  2: 'weekday.2',
  3: 'weekday.3',
  4: 'weekday.4',
  5: 'weekday.5',
  6: 'weekday.6',
  7: 'weekday.0',
};

/** "Har hafta, dushanba", "Har oy, 5-kuni", "Har yili, 1-sentabr". */
export function describeSchedule(t: UT, schedule: Schedule): string {
  if (schedule.frequency === 'weekly') return t('rec.every.week', { day: t(ISO_WEEKDAY_KEY[schedule.weekday] ?? 'weekday.1') });
  if (schedule.frequency === 'monthly') return t('rec.every.month', { day: schedule.dayOfMonth });
  return t('rec.every.year', { day: schedule.dayOfMonth, month: monthName(t, schedule.month) });
}

export function scheduleText(t: UT, rule: RecurringRule): string {
  return describeSchedule(t, scheduleOf(rule));
}

/** "Muddati 3 kun oʻtdi", "Bugun", "Ertaga", "3 kundan keyin", "20-dekabr", "Toʻxtatilgan". */
export function ruleDueText(t: UT, rule: RecurringRule, today: string): string {
  const { state, days } = ruleDue(rule, today);
  return state === 'paused' ? t('rec.paused') : dueLabel(t, days, rule.nextDueOn, today);
}
