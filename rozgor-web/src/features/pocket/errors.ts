import { ApiError } from '../../api/errors';
import { errorKey } from '../../lib/errorMessage';
import type { PocketKey } from './i18n';

/** 409 conflict `details.reason` of payPocketMoney / skipPocketMoney. */
const REASON: Record<string, PocketKey> = {
  moved: 'pocket.err.moved',
  paused: 'pocket.err.paused',
  archived: 'pocket.err.archived',
  ended: 'pocket.err.ended',
};

/**
 * `details.fields` reasons of the pocket-money endpoints (rozgor-api/internal/pocket), keyed
 * "field:reason". The mock (api/mockPocket.ts) answers with the same pairs.
 */
const FIELD_REASON: Record<string, PocketKey> = {
  'toAccountId:not_child': 'pocket.err.notChild',
  'toAccountId:same_account': 'pocket.err.sameAccount',
  'toAccountId:required': 'pocket.err.wallet',
  'accountId:invalid': 'pocket.err.sourceChild',
  'accountId:child_wallet': 'pocket.err.sourceChild',
  'accountId:required': 'pocket.err.source',
  'amountMinor:required': 'tx.err.amountRequired',
  'amountMinor:invalid': 'amount.err.positive',
  'amountMinor:out_of_range': 'amount.err.tooLarge',
  'weekday:required': 'util.err.weekdayRequired',
  'weekday:out_of_range': 'util.err.weekdayRequired',
  'dayOfMonth:required': 'util.err.dayRequired',
  'dayOfMonth:out_of_range': 'util.err.dayRange',
  'startsOn:out_of_range': 'pocket.err.date',
  'endsOn:out_of_range': 'pocket.err.endsBefore',
  'endsOn:invalid': 'pocket.err.endsBefore',
  'note:too_long': 'util.err.noteLong',
};

function fieldEntries(error: ApiError): [string, string][] {
  const fields = error.details?.fields;
  if (!fields || typeof fields !== 'object') return [];
  return Object.entries(fields as Record<string, unknown>).map(([k, v]) => [k, String(v)]);
}

/** A server error worded for pocket money; anything else falls back to the common texts. */
export function pocketErrorKey(error: unknown): PocketKey {
  if (error instanceof ApiError) {
    if (error.code === 'limit_reached') return 'pocket.err.limit';
    if (error.code === 'forbidden') return 'pocket.err.forbidden';
    if (error.code === 'currency_mismatch') return 'pocket.err.currency';
    if (error.code === 'conflict') {
      const reason = typeof error.details?.reason === 'string' ? REASON[error.details.reason] : undefined;
      return reason ?? 'pocket.err.moved';
    }
    if (error.code === 'validation_failed') {
      for (const [field, reason] of fieldEntries(error)) {
        const key = FIELD_REASON[`${field}:${reason}`];
        if (key) return key;
      }
    }
    if (error.code === 'archived') return 'tx.err.accountArchived';
  }
  return errorKey(error);
}
