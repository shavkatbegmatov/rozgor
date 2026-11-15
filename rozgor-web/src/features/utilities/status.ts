/**
 * What needs the household's attention for one service, from the server's UtilityStatus and the
 * service's billing and reading days. The server computes the numbers (consumption, expected cost,
 * prepaid balance, anomaly); this only decides what to point at, in order of urgency.
 */
import type { UtilityService } from '../../api/types';
import { shiftDay } from '../../lib/dates';
import { dayInMonth, servicePayState, type PayState } from './due';

/** A prepaid balance expected to last this many days or fewer is "running low". */
export const LOW_BALANCE_DAYS = 7;
/** A reading taken up to this many days before the reading day counts for it. */
export const READING_WINDOW_DAYS = 5;

export type Attention = 'pay_overdue' | 'pay_today' | 'pay_soon' | 'balance_low' | 'reading_due' | 'anomaly';

export interface ServiceState {
  pay: PayState;
  dueOn: string | null;
  days: number | null;
  readingDue: boolean;
  /** The reading day this reading is for (the latest one on or before today). */
  readingFor: string | null;
  lowBalance: boolean;
  anomaly: boolean;
  /** Most urgent first; empty when nothing needs doing. */
  attention: Attention[];
}

/**
 * Reading due: the service has a meter and a reading day, and no reading was taken for the latest
 * reading day that has come (counting READING_WINDOW_DAYS before it) — or none was ever taken.
 */
export function readingState(service: Pick<UtilityService, 'hasMeter' | 'readingDay' | 'status'>, today: string): { due: boolean; readingFor: string | null } {
  if (!service.hasMeter || !service.readingDay) return { due: false, readingFor: null };
  const day = Number(today.slice(8, 10));
  const readingFor = dayInMonth(today, service.readingDay, day >= service.readingDay ? 0 : -1);
  const last = service.status.lastReading?.readingOn ?? null;
  return { due: last === null || last < shiftDay(readingFor, -READING_WINDOW_DAYS), readingFor };
}

export function serviceState(service: UtilityService, today: string): ServiceState {
  const pay = servicePayState(service, today);
  const reading = readingState(service, today);
  const { prepaidDaysLeft, anomalyPercent } = service.status;
  const lowBalance = service.prepaid && prepaidDaysLeft !== null && prepaidDaysLeft <= LOW_BALANCE_DAYS;
  const anomaly = anomalyPercent !== null;
  const attention: Attention[] = [];
  if (pay.state === 'overdue') attention.push('pay_overdue');
  if (pay.state === 'today') attention.push('pay_today');
  if (lowBalance) attention.push('balance_low');
  if (pay.state === 'soon') attention.push('pay_soon');
  if (reading.due) attention.push('reading_due');
  if (anomaly) attention.push('anomaly');
  return { pay: pay.state, dueOn: pay.dueOn, days: pay.days, readingDue: reading.due, readingFor: reading.readingFor, lowBalance, anomaly, attention };
}

/** Urgent attention (red): money already late or running out; the rest is a gentle nudge. */
export function isUrgent(attention: Attention): boolean {
  return attention === 'pay_overdue' || attention === 'balance_low';
}
