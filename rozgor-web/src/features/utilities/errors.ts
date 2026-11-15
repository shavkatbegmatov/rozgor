import { ApiError } from '../../api/errors';
import { errorKey } from '../../lib/errorMessage';
import type { UtilKey } from './i18n';

export type UtilAction = 'property' | 'service' | 'reading' | 'photo' | 'rule' | 'pay' | 'skip';

const LIMIT: Partial<Record<UtilAction, UtilKey>> = {
  property: 'util.err.limitProperties',
  service: 'util.err.limitServices',
  rule: 'util.err.limitRules',
};

/**
 * `details.fields` reasons the server returns for the utilities endpoints and for a rule's payment
 * (rozgor-api/internal/utility, internal/meter/tariff.go, internal/ledger/recurring.go), keyed
 * "field:reason". The mock (api/mockUtilities.ts) answers with the same pairs.
 */
const FIELD_REASON: Record<string, UtilKey> = {
  // Readings
  'readingOn:in_future': 'util.err.readingFuture',
  'readingOn:out_of_range': 'util.err.readingDateOrder',
  'value:out_of_range': 'util.err.readingOutOfRange',
  'value:no_meter': 'util.err.noMeter',
  'value:required': 'util.reading.err.required',
  'balanceMinor:out_of_range': 'util.err.balanceRange',
  'note:too_long': 'util.err.noteLong',
  // Services
  'unit:has_readings': 'util.err.unitLocked',
  'tariff:open_end': 'util.err.tariffOpenEnd',
  'tariff:not_ascending': 'util.err.tariffOrder',
  'tariff:too_many': 'util.err.tariffTooMany',
  'tariff:out_of_range': 'util.err.tariffRange',
  'tariff:invalid': 'util.err.tariff',
  'categoryId:kind_mismatch': 'util.err.categoryKind',
  'readingDay:not_allowed': 'util.err.readingDayNoMeter',
  'readingDay:out_of_range': 'util.err.dayRange',
  'billingDay:out_of_range': 'util.err.dayRange',
  'name:too_long': 'util.err.tooLong',
  'name:required': 'util.err.required',
  'provider:too_long': 'util.err.tooLong',
  'accountNumber:too_long': 'util.err.tooLong',
  // Recurring rules
  'nextDueOn:not_on_schedule': 'util.err.notOnSchedule',
  'nextDueOn:out_of_range': 'util.err.notOnSchedule',
  'dayOfMonth:required': 'util.err.dayRequired',
  'dayOfMonth:out_of_range': 'util.err.dayRequired',
  'weekday:required': 'util.err.weekdayRequired',
  'month:required': 'util.err.monthRequired',
  'title:too_long': 'util.err.tooLong',
  'title:required': 'util.err.required',
  'amountMinor:out_of_range': 'amount.err.tooLarge',
  'amountMinor:invalid': 'amount.err.positive',
  'remindDaysBefore:out_of_range': 'util.err.remindRange',
  'kind:not_allowed': 'util.err.kindLocked',
  'utilityServiceId:not_allowed': 'util.err.serviceExpenseOnly',
  // A rule's payment
  'recurringRuleId:kind_mismatch': 'tx.err.kindMismatch',
  'utilityPeriod:not_allowed': 'util.err.periodNoService',
  'utilityPeriod:invalid': 'util.err.periodInvalid',
};

/** `422 archived`: which of the picked things is archived (details.fields {field: "archived"}). */
const ARCHIVED: Record<string, UtilKey> = {
  serviceId: 'util.err.serviceArchived',
  utilityServiceId: 'util.err.serviceArchived',
  propertyId: 'util.err.propertyArchived',
  categoryId: 'tx.err.categoryArchived',
  accountId: 'tx.err.accountArchived',
  recurringRuleId: 'util.err.ruleArchived',
};

function fieldEntries(error: ApiError): [string, string][] {
  const fields = error.details?.fields;
  if (!fields || typeof fields !== 'object') return [];
  return Object.entries(fields as Record<string, unknown>).map(([k, v]) => [k.split(/[.[]/)[0]!, String(v)]);
}

/** A server error worded for what the user was doing; anything else falls back to the common texts. */
export function utilErrorKey(error: unknown, action: UtilAction): UtilKey {
  if (error instanceof ApiError) {
    if (error.code === 'limit_reached') return LIMIT[action] ?? 'error.limit_reached';
    if (error.code === 'forbidden') return 'util.err.forbidden';
    if (error.code === 'conflict') {
      if (action === 'reading') return 'util.err.readingDuplicate';
      if (action === 'pay') return 'util.err.payConflict';
    }
    if (action === 'photo') {
      if (error.status === 404) return 'util.err.noPhoto';
      if (error.status === 503 || error.code === 'telegram_not_configured') return 'util.err.botOff';
    }
    if (error.code === 'validation_failed') {
      for (const [field, reason] of fieldEntries(error)) {
        const key = FIELD_REASON[`${field}:${reason}`];
        if (key) return key;
      }
    }
    if (error.code === 'archived') {
      for (const [field] of fieldEntries(error)) {
        const key = ARCHIVED[field];
        if (key) return key;
      }
      return 'util.err.archived';
    }
  }
  return errorKey(error);
}
