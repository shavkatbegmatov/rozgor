import { describe, expect, it } from 'vitest';
import { ApiError, toApiError } from '../../../api/errors';
import { classifySaveError, isRetryClash, isUnknownOutcome } from './saveErrors';
import { tx } from './testkit';

const keys = ['t1', 't2', 't3'];
const expense = tx({ type: 'expense' });
const repay = tx({ type: 'debt_in', debtId: 4, debtDeltaMinor: -100 });
const rowOf = (key: string) => (key === 't3' ? repay : expense);

describe('classifySaveError', () => {
  it('maps an operation’s error to its row and cell', () => {
    const error = new ApiError(422, 'archived', 'x', { index: 1, transactionId: 2, fields: { 'operations.1.patch.categoryId': 'archived' } });
    expect(classifySaveError(error, keys, rowOf)).toEqual({ kind: 'row', error: { key: 't2', field: 'category', message: 'tx.err.categoryArchived' } });
  });

  it('words a debt overpayment as such', () => {
    const error = new ApiError(422, 'validation_failed', 'x', { index: 2, fields: { amountMinor: 'out_of_range' } });
    expect(classifySaveError(error, keys, rowOf)).toEqual({ kind: 'row', error: { key: 't3', field: 'amount', message: 'debt.err.overpayServer' } });
  });

  it('treats a version mismatch and a missing row as stale', () => {
    expect(classifySaveError(new ApiError(409, 'transaction_changed', 'x', { index: 0 }), keys, rowOf)).toEqual({ kind: 'stale', key: 't1', missing: false });
    expect(classifySaveError(new ApiError(404, 'not_found', 'x', { index: 2 }), keys, rowOf)).toEqual({ kind: 'stale', key: 't3', missing: true });
  });

  it('keeps batch-wide errors general', () => {
    expect(classifySaveError(new ApiError(403, 'forbidden', 'x'), keys, rowOf)).toEqual({ kind: 'general', message: 'error.forbidden' });
    expect(classifySaveError(new ApiError(422, 'validation_failed', 'x', { fields: { operations: 'out_of_range' } }), keys, rowOf)).toEqual({
      kind: 'general',
      message: 'error.out_of_range',
    });
    expect(classifySaveError(new TypeError('Failed to fetch'), keys, rowOf)).toEqual({ kind: 'network' });
  });

  it('tells a retryable clash from a version mismatch and a clientId clash', () => {
    const clash = new ApiError(409, 'conflict', 'x', { reason: 'retry' });
    expect(isRetryClash(clash)).toBe(true);
    expect(classifySaveError(clash, keys, rowOf)).toEqual({ kind: 'busy' });
    expect(isRetryClash(new ApiError(409, 'transaction_changed', 'x', { index: 0 }))).toBe(false);
    expect(isRetryClash(new ApiError(409, 'conflict', 'x', { index: 0 }))).toBe(false);
    expect(isUnknownOutcome(clash)).toBe(false);
  });

  it('knows when the outcome is unknown', () => {
    expect(isUnknownOutcome(new TypeError('Failed to fetch'))).toBe(true);
    // As the client builds them: a proxy's answer (a deploy in the middle of a save) and a bare 500.
    for (const status of [500, 502, 503, 504]) expect(isUnknownOutcome(toApiError(status, 'Bad Gateway')), String(status)).toBe(true);
    expect(classifySaveError(toApiError(502, 'Bad Gateway'), keys, rowOf)).toEqual({ kind: 'network' });
    expect(isUnknownOutcome(new ApiError(500, 'internal', 'boom', { index: 0 }))).toBe(false);
    expect(isUnknownOutcome(new ApiError(422, 'validation_failed', 'x'))).toBe(false);
  });
});
