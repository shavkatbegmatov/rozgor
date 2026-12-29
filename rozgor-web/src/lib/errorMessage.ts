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
  duplicate_receipt: 'error.duplicate_receipt',
  // Not from the contract: the proxy's answer while the server is down (api/errors.ts).
  unavailable: 'error.network',
};

/** `422 validation_failed` with a field whose reason is `reason` (contract: details.fields). */
export function hasFieldReason(error: unknown, reason: string): boolean {
  if (!(error instanceof ApiError) || error.code !== 'validation_failed') return false;
  const fields = error.details?.fields;
  return !!fields && typeof fields === 'object' && Object.values(fields).includes(reason);
}

/** Amount beyond a limit: a balance past ±9·10^15, or (debts) paying back more than is owed. */
export function isOutOfRange(error: unknown): boolean {
  return hasFieldReason(error, 'out_of_range');
}

/**
 * updateTransaction: a transfer with a fee moved to a source account in another currency
 * (`422 validation_failed`, `accountId: fee_currency`) — the fee has to be deleted first.
 */
export function isFeeCurrency(error: unknown): boolean {
  return hasFieldReason(error, 'fee_currency');
}

export type ArchivedCause = 'debt' | 'account' | 'category' | 'counterparty';

/**
 * What a `422 archived` is about, from the field the error details name (`details.fields` keys or
 * `details.field`): a closed debt, an archived account, category or counterparty. null when the
 * details do not say (the caller may then look at what the form picked).
 */
export function archivedCause(error: unknown): ArchivedCause | null {
  if (!(error instanceof ApiError) || error.code !== 'archived' || !error.details) return null;
  const { fields, field } = error.details;
  const names = [
    ...(fields && typeof fields === 'object' ? Object.keys(fields) : []),
    ...(typeof field === 'string' ? [field] : []),
  ];
  for (const name of names) {
    const leaf = name.split('.').pop() ?? name;
    if (leaf === 'debtId') return 'debt';
    if (leaf === 'accountId' || leaf === 'toAccountId') return 'account';
    if (leaf === 'categoryId') return 'category';
    if (leaf === 'counterpartyId') return 'counterparty';
  }
  return null;
}

const ARCHIVED_KEY: Record<ArchivedCause, MessageKey> = {
  debt: 'debt.err.closed',
  account: 'tx.err.accountArchived',
  category: 'tx.err.categoryArchived',
  counterparty: 'debt.err.counterpartyArchived',
};

/**
 * Wording for a `422 archived`: by the field in the details, else by what the form picked (a closed
 * debt, an archived account or category), else a text naming all the possibilities — never "the debt
 * is closed" when that is not known.
 */
export function archivedKey(
  error: unknown,
  picked: { debtClosed?: boolean; accountArchived?: boolean; categoryArchived?: boolean } = {},
  debtMovement = false,
): MessageKey {
  const cause =
    archivedCause(error) ??
    (picked.debtClosed ? 'debt' : picked.accountArchived ? 'account' : picked.categoryArchived ? 'category' : null);
  if (cause) return ARCHIVED_KEY[cause];
  return debtMovement ? 'debt.err.archivedUnknown' : 'tx.err.archived';
}

/**
 * Server errors on saving a transaction (the form and expert mode), worded for transactions; anything
 * else falls back to the generic texts.
 */
export function transactionErrorKey(
  error: unknown,
  debtMovement = false,
  picked: Parameters<typeof archivedKey>[1] = {},
): MessageKey {
  if (isFeeCurrency(error)) return 'tx.err.feeCurrency';
  if (error instanceof ApiError) {
    if (error.code === 'duplicate_receipt') return 'tx.err.duplicateReceipt';
    if (isRetryConflict(error)) return 'error.retry';
    if (error.code === 'conflict') return 'tx.err.conflict';
    if (error.code === 'currency_mismatch') return 'tx.err.currencyMismatch';
    if (error.code === 'archived') return archivedKey(error, picked, debtMovement);
    if (debtMovement && isOutOfRange(error)) return 'debt.err.overpayServer';
  }
  return errorKey(error);
}

/**
 * `409 conflict` with `details.reason: retry`: the write met another one in the database and nothing
 * was written — the same step can simply be tried again (no reload, nothing "changed").
 */
export function isRetryConflict(error: unknown): boolean {
  return error instanceof ApiError && error.status === 409 && error.code === 'conflict' && error.details?.reason === 'retry';
}

/** Maps any thrown value to a dictionary key. The server's `message` is not shown verbatim. */
export function errorKey(error: unknown): MessageKey {
  if (isRetryConflict(error)) return 'error.retry';
  if (isOutOfRange(error)) return 'error.out_of_range';
  if (isFeeCurrency(error)) return 'tx.err.feeCurrency';
  if (error instanceof ApiError) return BY_CODE[error.code] ?? 'error.generic';
  if (error instanceof TypeError) return 'error.network'; // fetch() network failure
  return 'error.generic';
}
