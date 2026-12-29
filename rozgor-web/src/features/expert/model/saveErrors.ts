/**
 * What a failed batch means for the user. The server applies nothing when one operation fails and
 * names it with `details.index` (and the field with `details.fields` / `details.field`), so the error
 * goes back to the row and the cell it came from; the draft stays as it was.
 */
import { ApiError, isNetworkError } from '../../../api/errors';
import type { ExpertKey } from '../i18n';
import { transactionErrorKey } from '../../../lib/errorMessage';
import type { EditField, RowKey, Transaction } from './types';

export interface RowError {
  key: RowKey;
  field: EditField | null;
  message: ExpertKey;
}

export type SaveFailure =
  /** Saved elsewhere meanwhile (409 `transaction_changed`) or gone (404): reload and rebase. */
  | { kind: 'stale'; key: RowKey | null; missing: boolean }
  /** One operation was refused: mark its row. */
  | { kind: 'row'; error: RowError }
  /** Not about one row (rights, batch limits, server trouble). */
  | { kind: 'general'; message: ExpertKey }
  /** No answer: the outcome is unknown. */
  | { kind: 'network' }
  /** A clash with another write in the database (409 `conflict`, `reason: retry`): nothing written. */
  | { kind: 'busy' };

const FIELD: Record<string, EditField> = {
  occurredAt: 'date',
  amountMinor: 'amount',
  toAmountMinor: 'toAmount',
  categoryId: 'category',
  accountId: 'account',
  toAccountId: 'toAccount',
  memberId: 'member',
  note: 'note',
};

/** The first field the error details name that is a cell of the grid. */
export function errorField(error: ApiError): EditField | null {
  const names: string[] = [];
  const { fields, field } = error.details ?? {};
  if (fields && typeof fields === 'object') names.push(...Object.keys(fields));
  if (typeof field === 'string') names.push(field);
  for (const name of names) {
    const leaf = name.split('.').pop() ?? name;
    const mapped = FIELD[leaf];
    if (mapped) return mapped;
  }
  return null;
}

const DEBT_TYPES: ReadonlySet<Transaction['type']> = new Set(['debt_out', 'debt_in', 'debt_charge', 'debt_opening']);

export function classifySaveError(error: unknown, keys: readonly RowKey[], rowOf: (key: RowKey) => Transaction | null): SaveFailure {
  if (isNetworkError(error)) return { kind: 'network' };
  if (!(error instanceof ApiError)) return { kind: 'general', message: 'error.generic' };
  if (isRetryClash(error)) return { kind: 'busy' };
  const index = error.details?.index;
  const key = typeof index === 'number' && Number.isInteger(index) ? (keys[index] ?? null) : null;
  if (error.status === 409 && error.code === 'transaction_changed') return { kind: 'stale', key, missing: false };
  if (key && error.status === 404) return { kind: 'stale', key, missing: true };
  if (!key) return { kind: 'general', message: transactionErrorKey(error) };
  const tx = rowOf(key);
  const debtMovement = !!tx && (DEBT_TYPES.has(tx.type) || tx.debtId !== null);
  return { kind: 'row', error: { key, field: errorField(error), message: transactionErrorKey(error, debtMovement) } };
}

/** Network errors, the proxy's 502–504 and 5xx answers with no body: the batch may or may not have been applied. */
export function isUnknownOutcome(error: unknown): boolean {
  return isNetworkError(error) || (error instanceof ApiError && error.status >= 500 && error.code === 'internal' && !error.details);
}

/**
 * 409 `conflict` with `details.reason: retry`: a deadlock or serialization clash with another write.
 * Nothing was written and the same request may go again (unlike `transaction_changed`, which needs a
 * reload, and a plain `conflict` — a create's `clientId` already used for something else).
 */
export function isRetryClash(error: unknown): boolean {
  return error instanceof ApiError && error.status === 409 && error.code === 'conflict' && error.details?.reason === 'retry';
}

const REFERENCES = new Set(['accountId', 'toAccountId', 'categoryId', 'memberId']);
const GONE = new Set(['archived', 'not_found']);

/**
 * The batch was refused because something a row points at is archived or gone (an account, a
 * category, a member): the lookups are out of date, and the pickers must stop offering it.
 */
export function refersToGone(error: unknown): boolean {
  if (!(error instanceof ApiError)) return false;
  if (error.code === 'archived') return true;
  const { fields, field } = error.details ?? {};
  if (fields && typeof fields === 'object') {
    for (const [name, reason] of Object.entries(fields as Record<string, unknown>)) {
      if (REFERENCES.has(name.split('.').pop() ?? name) && typeof reason === 'string' && GONE.has(reason)) return true;
    }
  }
  return error.code === 'not_found' && typeof field === 'string' && REFERENCES.has(field.split('.').pop() ?? field);
}
