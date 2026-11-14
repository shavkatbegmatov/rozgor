import { describe, expect, it } from 'vitest';
import { ApiError } from '../api/errors';
import { uz } from '../i18n/uz';
import { errorKey } from './errorMessage';

describe('errorKey', () => {
  it('maps the contract codes the UI must explain, including the new 409s', () => {
    expect(errorKey(new ApiError(409, 'limit_reached', 'x'))).toBe('error.limit_reached');
    expect(errorKey(new ApiError(409, 'conflict', 'x'))).toBe('error.conflict');
    expect(errorKey(new ApiError(422, 'currency_mismatch', 'x'))).toBe('error.currency_mismatch');
    expect(errorKey(new ApiError(422, 'archived', 'x'))).toBe('error.archived');
    expect(errorKey(new ApiError(500, 'something_new', 'x'))).toBe('error.generic');
    expect(errorKey(new TypeError('Failed to fetch'))).toBe('error.network');
    expect(uz['error.limit_reached']).toMatch(/100 hisob, 300 toifa, 50 aʼzo va 20/);
  });
});
