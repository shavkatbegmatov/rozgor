import { ApiError } from '../api/errors';
import type { MessageKey } from '../i18n';

const BY_CODE: Partial<Record<string, MessageKey>> = {
  rate_limited: 'error.rate_limited',
  household_limit: 'error.household_limit',
  validation_failed: 'error.validation_failed',
  not_found: 'error.not_found',
  telegram_not_configured: 'error.telegram_not_configured',
  user_blocked: 'error.user_blocked',
  forbidden: 'error.forbidden',
  conflict: 'error.conflict',
  last_owner: 'error.last_owner',
  currency_mismatch: 'error.currency_mismatch',
  archived: 'error.archived',
  limit_reached: 'error.limit_reached',
};

/** Maps any thrown value to a dictionary key. The server's `message` is not shown verbatim. */
export function errorKey(error: unknown): MessageKey {
  if (error instanceof ApiError) return BY_CODE[error.code] ?? 'error.generic';
  if (error instanceof TypeError) return 'error.network'; // fetch() network failure
  return 'error.generic';
}
