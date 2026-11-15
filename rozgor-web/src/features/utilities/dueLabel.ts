import type { MessageKey, Params } from '../../i18n';
import { formatDay } from '../../lib/dateLabels';

type T = (key: MessageKey, params?: Params) => string;

/** "Muddati 3 kun oʻtdi", "Bugun", "Ertaga", "3 kundan keyin", or the date further out. */
export function dueLabel(t: T, days: number, dueOn: string, today: string): string {
  if (days < 0) return t('due.overdue', { days: -days });
  if (days === 0) return t('due.today');
  if (days === 1) return t('due.tomorrow');
  if (days <= 7) return t('due.inDays', { days });
  return t('due.on', { date: formatDay(t, dueOn, today) });
}
