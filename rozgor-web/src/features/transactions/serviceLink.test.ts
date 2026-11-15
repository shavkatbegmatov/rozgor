import { describe, expect, it } from 'vitest';
import type { UtilityService } from '../../api/types';
import { makeAccount, makeCategory, makeTx } from '../../test/fixtures';
import { buildCreateBody, buildUpdateBody, effectiveServiceId, mismatchedService, serviceOptions, stateFromTransactionWithMeaning, type TxContext, type TxFormState } from './form';

const svc = (id: number, categoryId: number | null) => ({ id, categoryId, name: `S${id}`, propertyId: 1 }) as UtilityService;

const ctx: TxContext = {
  accounts: [makeAccount({ id: 1 })],
  categories: [
    makeCategory({ id: 10, kind: 'expense', systemKey: 'utilities' }),
    makeCategory({ id: 11, kind: 'expense', parentId: 10, name: 'Elektr' }),
    makeCategory({ id: 12, kind: 'expense', systemKey: 'food' }),
    makeCategory({ id: 20, kind: 'income' }),
  ],
  fallbackCurrency: 'UZS',
  timezone: 'Asia/Tashkent',
  now: new Date('2026-11-15T07:00:00Z'),
  services: [svc(1, 10), svc(2, 10), svc(3, null), svc(4, 12)],
};
const base: TxFormState = { type: 'expense', amount: '172 000', toAmount: '', categoryId: 10, accountId: 1, toAccountId: null, day: '2026-11-15', memberId: 1, note: '' };

describe('linking an expense to a utility service', () => {
  it('offers the services paid from the picked category (or its parent); none for income', () => {
    expect(serviceOptions(base, ctx).map((s) => s.id)).toEqual([1, 2, 3]);
    expect(serviceOptions({ ...base, categoryId: 11 }, ctx).map((s) => s.id)).toEqual([1, 2, 3]); // a subcategory of Kommunal
    expect(serviceOptions({ ...base, categoryId: 12 }, ctx).map((s) => s.id)).toEqual([3, 4]);
    expect(serviceOptions({ ...base, categoryId: null }, ctx)).toEqual([]);
    expect(serviceOptions({ ...base, type: 'income', categoryId: 20 }, ctx)).toEqual([]);
    expect(serviceOptions(base, { ...ctx, services: undefined })).toEqual([]);
  });

  it('sends utilityServiceId and the month on create; a link is never dropped behind the user', () => {
    expect(buildCreateBody({ ...base, utilityServiceId: 2 }, ctx, 'k').body).toMatchObject({ categoryId: 10, utilityServiceId: 2, utilityPeriod: '2026-11' });
    expect(buildCreateBody({ ...base, utilityServiceId: 2, utilityPeriod: '2026-12' }, ctx, 'k').body).toMatchObject({ utilityServiceId: 2, utilityPeriod: '2026-12' });
    // Another category: the link stays (and is shown) until the user drops it; the screen asks.
    expect(effectiveServiceId({ ...base, categoryId: 12, utilityServiceId: 2 }, ctx)).toBe(2);
    expect(serviceOptions({ ...base, categoryId: 12, utilityServiceId: 2 }, ctx).map((s) => s.id)).toEqual([2, 3, 4]);
    expect(mismatchedService({ ...base, categoryId: 12, utilityServiceId: 2 }, ctx)?.id).toBe(2);
    expect(mismatchedService({ ...base, categoryId: 11, utilityServiceId: 2 }, ctx)).toBeNull();
    expect(buildCreateBody(base, ctx, 'k').body).not.toHaveProperty('utilityServiceId');
    expect(buildCreateBody(base, ctx, 'k').body).not.toHaveProperty('utilityPeriod');
  });

  it('editing: link, re-link, unlink (null); unchanged sends nothing', () => {
    const tx = makeTx({ type: 'expense', categoryId: 10, amountMinor: 17_200_000, occurredAt: '2026-11-15T07:00:00Z', utilityServiceId: 1, utilityPeriod: '2026-11' });
    const state = stateFromTransactionWithMeaning(tx, 'Asia/Tashkent', null);
    expect(state.utilityServiceId).toBe(1);
    expect(state.utilityPeriod).toBe('2026-11');
    expect(buildUpdateBody(tx, state, ctx).body).toEqual({});
    expect(buildUpdateBody(tx, { ...state, utilityServiceId: 2 }, ctx).body).toEqual({ utilityServiceId: 2 });
    expect(buildUpdateBody(tx, { ...state, utilityServiceId: null }, ctx).body).toEqual({ utilityServiceId: null });
    // Changing the category alone keeps the link (dropping it is a separate, confirmed step).
    expect(buildUpdateBody(tx, { ...state, categoryId: 12 }, ctx).body).toEqual({ categoryId: 12 });
    expect(buildUpdateBody(tx, { ...state, categoryId: 12 }, { ...ctx, services: undefined }).body).toEqual({ categoryId: 12 });
  });

  it('editing an expense linked across categories (a rule payment) keeps the link and shows it', () => {
    // Paid by a rule: category "food" (12), linked to service 1 whose category is Kommunal (10).
    const tx = makeTx({ type: 'expense', categoryId: 12, amountMinor: 17_200_000, occurredAt: '2026-11-15T07:00:00Z', note: '', utilityServiceId: 1, utilityPeriod: '2026-11' });
    const state = stateFromTransactionWithMeaning(tx, 'Asia/Tashkent', null);
    expect(serviceOptions(state, ctx).map((s) => s.id)).toContain(1);
    expect(effectiveServiceId(state, ctx)).toBe(1);
    expect(buildUpdateBody(tx, { ...state, note: 'kvitansiya' }, ctx).body).toEqual({ note: 'kvitansiya' });
  });

  it('the month a payment is for: sent with a new link, otherwise only when changed', () => {
    // November's bill paid on 31 October.
    const tx = makeTx({ type: 'expense', categoryId: 10, amountMinor: 17_200_000, occurredAt: '2026-10-31T07:00:00Z', utilityServiceId: 1, utilityPeriod: '2026-11' });
    const state = stateFromTransactionWithMeaning(tx, 'Asia/Tashkent', null);
    expect(buildUpdateBody(tx, state, ctx).body).toEqual({});
    expect(buildUpdateBody(tx, { ...state, utilityPeriod: '2026-10' }, ctx).body).toEqual({ utilityPeriod: '2026-10' });
    expect(buildUpdateBody(tx, { ...state, utilityServiceId: 2 }, ctx).body).toEqual({ utilityServiceId: 2 });
    const unlinked = makeTx({ type: 'expense', categoryId: 10, amountMinor: 17_200_000, occurredAt: '2026-10-31T07:00:00Z' });
    const s2 = stateFromTransactionWithMeaning(unlinked, 'Asia/Tashkent', null);
    expect(buildUpdateBody(unlinked, { ...s2, utilityServiceId: 2 }, ctx).body).toEqual({ utilityServiceId: 2, utilityPeriod: '2026-11' });
    // An old link without a period counts for the month it was paid in: unchanged, nothing sent.
    const old = makeTx({ type: 'expense', categoryId: 10, amountMinor: 17_200_000, occurredAt: '2026-10-05T07:00:00Z', utilityServiceId: 1, utilityPeriod: null });
    const s3 = stateFromTransactionWithMeaning(old, 'Asia/Tashkent', null);
    expect(s3.utilityPeriod).toBe('2026-10');
    expect(buildUpdateBody(old, s3, ctx).body).toEqual({});
  });
});
