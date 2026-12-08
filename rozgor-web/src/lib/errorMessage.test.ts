import { describe, expect, it } from 'vitest';
import { ApiError } from '../api/errors';
import { uz } from '../i18n/uz';
import { errorKey, isOutOfRange, transactionErrorKey } from './errorMessage';

describe('errorKey', () => {
  it('maps the contract codes the UI must explain, including the new 409s', () => {
    expect(errorKey(new ApiError(409, 'limit_reached', 'x'))).toBe('error.limit_reached');
    expect(errorKey(new ApiError(409, 'conflict', 'x'))).toBe('error.conflict');
    expect(errorKey(new ApiError(422, 'currency_mismatch', 'x'))).toBe('error.currency_mismatch');
    expect(errorKey(new ApiError(422, 'archived', 'x'))).toBe('error.archived');
    expect(errorKey(new ApiError(500, 'something_new', 'x'))).toBe('error.generic');
    expect(errorKey(new TypeError('Failed to fetch'))).toBe('error.network');
    // Phase 2 limits: debts and counterparties are named too.
    expect(uz['error.limit_reached']).toMatch(/100 hisob, 300 toifa, 50 aʼzo, 20 amaldagi taklif, 300 qarz va 300 kontragent/);
  });

  it('a database clash (409 conflict, reason retry — e.g. removing a member) asks to try again, not to reload', () => {
    const clash = new ApiError(409, 'conflict', 'x', { reason: 'retry' });
    expect(errorKey(clash)).toBe('error.retry');
    expect(transactionErrorKey(clash)).toBe('error.retry');
    expect(uz['error.retry']).toMatch(/Qayta urinib koʻring\.$/);
    expect(errorKey(new ApiError(409, 'conflict', 'x', { reason: 'other' }))).toBe('error.conflict');
  });

  it('recognises 422 out_of_range from details.fields', () => {
    const overpaid = new ApiError(422, 'validation_failed', 'x', { fields: { amountMinor: 'out_of_range' } });
    expect(isOutOfRange(overpaid)).toBe(true);
    expect(errorKey(overpaid)).toBe('error.out_of_range');
    const other = new ApiError(422, 'validation_failed', 'x', { fields: { amountMinor: 'invalid' } });
    expect(isOutOfRange(other)).toBe(false);
    expect(errorKey(other)).toBe('error.validation_failed');
    expect(isOutOfRange(new ApiError(409, 'conflict', 'x'))).toBe(false);
  });
});
