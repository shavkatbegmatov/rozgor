/**
 * Pure helpers of xonadonlararo kommunal: labels of a payment and a month, the pay form's body, and
 * which error text a failed request shows.
 */
import { ApiError } from '../../api/errors';
import type { SharedUtilityPayment, SharedUtilityPaymentCreate } from '../../api/types';
import { minorToNumber, parseAmount } from '../../lib/amount';
import { monthName } from '../../lib/dateLabels';
import { parseDayKey } from '../../lib/dates';
import type { SharedKey, ST } from './i18n';

export const NOTE_MAX = 300;

/** The month before a YYYY-MM period. */
export function previousPeriod(period: string): string {
  const y = Number(period.slice(0, 4));
  const m = Number(period.slice(5, 7));
  return m === 1 ? `${y - 1}-12` : `${y}-${String(m - 1).padStart(2, '0')}`;
}

/** The earliest day a month's bill may be paid on: the first of the month before it (as the server checks). */
export function earliestPaidOn(period: string): string {
  return `${previousPeriod(period)}-01`;
}

/** "Noyabr" (with the year when it is not this year's) for a YYYY-MM period. */
export function periodLabel(t: ST, period: string, todayKey: string): string {
  const year = Number(period.slice(0, 4));
  const month = Number(period.slice(5, 7));
  const name = monthName(t, month);
  const label = name.charAt(0).toUpperCase() + name.slice(1);
  return year === parseDayKey(todayKey)?.year ? label : `${label} ${year}`;
}

export function statusText(t: ST, p: Pick<SharedUtilityPayment, 'confirmStatus' | 'payerLabel'>): string {
  const status = t(p.confirmStatus === 'confirmed' ? 'su.status.confirmed' : p.confirmStatus === 'rejected' ? 'su.status.rejected' : 'su.status.pending');
  return t('su.payment.by', { label: p.payerLabel, status });
}

export interface PayFormState {
  fromId: number | null;
  amount: string;
  period: string;
  accountId: number | null;
  /** null: the server's default («Ota-onaga yordam», opened on the first payment). */
  categoryId: number | null;
  paidOn: string;
  note: string;
}

export type PayErrors = Partial<Record<'from' | 'amount' | 'account' | 'note' | 'paidOn', true>>;

/** The request body (without `clientId`) or what is wrong; `today` is the payer's day key. */
export function buildPayBody(state: PayFormState, currency: string, today: string): { body: Omit<SharedUtilityPaymentCreate, 'clientId'> | null; errors: PayErrors } {
  const errors: PayErrors = {};
  if (state.fromId === null) errors.from = true;
  const amount = parseAmount(state.amount, currency);
  if (!amount.ok || amount.minor <= 0n) errors.amount = true;
  if (state.accountId === null) errors.account = true;
  if (state.note.length > NOTE_MAX) errors.note = true;
  if (!parseDayKey(state.paidOn) || state.paidOn > today || state.paidOn < earliestPaidOn(state.period)) errors.paidOn = true;
  if (Object.keys(errors).length > 0 || !amount.ok) return { body: null, errors };
  const body: Omit<SharedUtilityPaymentCreate, 'clientId'> = {
    fromHouseholdId: state.fromId!,
    amountMinor: minorToNumber(amount.minor),
    accountId: state.accountId!,
    period: state.period,
    paidOn: state.paidOn,
  };
  if (state.categoryId !== null) body.categoryId = state.categoryId;
  const note = state.note.trim();
  if (note) body.note = note;
  return { body, errors };
}

/** The text of a failed share, pay or decide request. */
export function sharedErrorKey(error: unknown): SharedKey {
  if (!(error instanceof ApiError)) return 'su.err.generic';
  const fields = (error.details as { fields?: Record<string, string> } | undefined)?.fields ?? {};
  const limit = (error.details as { limit?: string } | undefined)?.limit;
  switch (error.code) {
    case 'not_found':
      return 'su.err.gone';
    case 'forbidden':
      return 'su.err.forbidden';
    case 'conflict':
      return 'su.err.decided';
    case 'limit_reached':
      return limit === 'shared_utilities' ? 'su.err.sharedLimit' : 'su.err.pending';
    case 'currency_mismatch':
      return 'su.err.currency';
    case 'archived':
      return 'su.err.archived';
    case 'validation_failed':
      if (fields.amountMinor) return 'su.err.amount';
      if (fields.accountId) return 'su.err.account';
      if (fields.paidOn) return fields.paidOn === 'in_future' ? 'su.err.future' : 'su.err.paidOn';
      if (fields.period) return 'su.err.period';
      return 'su.err.generic';
  }
  return 'su.err.generic';
}
