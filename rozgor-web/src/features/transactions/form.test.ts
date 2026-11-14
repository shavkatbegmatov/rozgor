import { describe, expect, it } from 'vitest';
import type { Account, Category, Transaction } from '../../api/types';
import { buildCreateBody, buildUpdateBody, currencyMoved, stateFromTransaction, toCurrencyMoved, validateTxForm, type TxContext, type TxFormState } from './form';

const account = (id: number, currency: string, extra: Partial<Account> = {}): Account => ({
  id,
  name: `A${id}`,
  type: 'cash',
  currency,
  ownerMemberId: 1,
  cardLast4: null,
  balanceMinor: 0,
  sortOrder: id,
  archived: false,
  createdAt: '2026-01-01T00:00:00Z',
  ...extra,
});
const category = (id: number, kind: 'expense' | 'income', extra: Partial<Category> = {}): Category => ({
  id,
  kind,
  parentId: null,
  name: `C${id}`,
  icon: 'tag',
  systemKey: null,
  sortOrder: id,
  archived: false,
  ...extra,
});

const now = new Date('2026-11-14T18:30:00Z'); // 23:30 in Tashkent
const ctx: TxContext = {
  accounts: [account(1, 'UZS'), account(2, 'UZS'), account(3, 'USD'), account(4, 'UZS', { archived: true })],
  categories: [category(10, 'expense'), category(11, 'income'), category(12, 'expense', { archived: true })],
  fallbackCurrency: 'UZS',
  timezone: 'Asia/Tashkent',
  now,
};
const base: TxFormState = {
  type: 'expense',
  amount: '150 000',
  toAmount: '',
  categoryId: 10,
  accountId: 1,
  toAccountId: null,
  day: '2026-11-14',
  memberId: 7,
  note: '',
};
const errorsOf = (patch: Partial<TxFormState>) => validateTxForm({ ...base, ...patch }, ctx).errors;

describe('transaction form — expense and income', () => {
  it('builds the minimal expense: amount → category → save', () => {
    const { body, errors } = buildCreateBody(base, ctx, 'uuid-1');
    expect(errors).toEqual({});
    expect(body).toEqual({
      type: 'expense',
      amountMinor: 15_000_000,
      accountId: 1,
      categoryId: 10,
      memberId: 7,
      occurredAt: now.toISOString(),
      clientId: 'uuid-1',
    });
  });

  it('requires a positive, well-formed amount', () => {
    expect(errorsOf({ amount: '' })).toEqual({ amount: 'required' });
    expect(errorsOf({ amount: '0' })).toEqual({ amount: 'positive' });
    expect(errorsOf({ amount: '-5' })).toEqual({ amount: 'invalid' });
    expect(errorsOf({ amount: '1.250.000' })).toEqual({ amount: 'invalid' });
    expect(errorsOf({ amount: '12,345' })).toEqual({ amount: 'too_precise' });
  });

  it('requires a category of the same kind, not archived', () => {
    expect(errorsOf({ categoryId: null })).toEqual({ category: 'required' });
    expect(errorsOf({ categoryId: 11 })).toEqual({ category: 'kind_mismatch' });
    expect(errorsOf({ categoryId: 12 })).toEqual({ category: 'archived' });
    expect(errorsOf({ type: 'income', categoryId: 11 })).toEqual({});
  });

  it('requires an active account', () => {
    expect(errorsOf({ accountId: null })).toEqual({ account: 'required' });
    expect(errorsOf({ accountId: 4 })).toEqual({ account: 'archived' });
  });

  it('refuses future days and over-long notes', () => {
    expect(errorsOf({ day: '2026-11-15' })).toEqual({ day: 'future' });
    expect(errorsOf({ note: 'x'.repeat(501) })).toEqual({ note: 'too_long' });
  });

  it('sends an earlier day as local noon and trims the note', () => {
    const { body } = buildCreateBody({ ...base, day: '2026-11-13', note: '  non, sut ' }, ctx, 'u');
    expect(body?.occurredAt).toBe('2026-11-13T07:00:00.000Z');
    expect(body?.note).toBe('non, sut');
  });

  it('reads the amount in the account currency (USD cents)', () => {
    const { body } = buildCreateBody({ ...base, accountId: 3, amount: '12,5' }, ctx, 'u');
    expect(body?.amountMinor).toBe(1250);
  });
});

describe('transaction form — transfer', () => {
  const transfer: TxFormState = { ...base, type: 'transfer', categoryId: null, accountId: 1, toAccountId: 2 };

  it('same currency: no category, no second amount', () => {
    const { body, errors } = buildCreateBody(transfer, ctx, 'u');
    expect(errors).toEqual({});
    expect(body).toMatchObject({ type: 'transfer', amountMinor: 15_000_000, accountId: 1, toAccountId: 2 });
    expect(body).not.toHaveProperty('categoryId');
    expect(body).not.toHaveProperty('toAmountMinor');
  });

  it('requires a different destination account', () => {
    expect(validateTxForm({ ...transfer, toAccountId: null }, ctx).errors).toEqual({ toAccount: 'required' });
    expect(validateTxForm({ ...transfer, toAccountId: 1 }, ctx).errors).toEqual({ toAccount: 'same_account' });
    expect(validateTxForm({ ...transfer, toAccountId: 4 }, ctx).errors).toEqual({ toAccount: 'archived' });
  });

  it('cross-currency: the arrived amount is required and read in the destination currency', () => {
    const usd = { ...transfer, accountId: 3, toAccountId: 1, amount: '100' };
    expect(validateTxForm(usd, ctx).errors).toEqual({ toAmount: 'required' });
    expect(validateTxForm({ ...usd, toAmount: '0' }, ctx).errors).toEqual({ toAmount: 'positive' });
    expect(validateTxForm({ ...usd, toAmount: 'abc' }, ctx).errors).toEqual({ toAmount: 'invalid' });
    const { body } = buildCreateBody({ ...usd, toAmount: '1 268 000' }, ctx, 'u');
    expect(body).toMatchObject({ amountMinor: 10_000, accountId: 3, toAccountId: 1, toAmountMinor: 126_800_000 });
  });
});

describe('transaction form — editing', () => {
  const tx: Transaction = {
    id: 50,
    type: 'expense',
    occurredAt: '2026-11-14T18:30:00Z',
    amountMinor: 15_000_000,
    currency: 'UZS',
    accountId: 4, // archived since; the transaction may keep it
    toAccountId: null,
    toAmountMinor: null,
    toCurrency: null,
    categoryId: 12, // archived too
    memberId: 7,
    note: 'bozor',
    source: 'app',
    createdBy: 7,
    createdAt: '2026-11-14T18:30:00Z',
    updatedAt: '2026-11-14T18:30:00Z',
  };

  it('prefills from the transaction in the household zone', () => {
    expect(stateFromTransaction(tx, 'Asia/Tashkent')).toMatchObject({ amount: '150 000', day: '2026-11-14', note: 'bozor' });
  });

  it('sends only what changed, and accepts archived references it already had', () => {
    const state = stateFromTransaction(tx, 'Asia/Tashkent');
    expect(buildUpdateBody(tx, state, ctx)).toEqual({ errors: {}, body: {} });
    expect(buildUpdateBody(tx, { ...state, amount: '160 000', note: 'bozor, goʻsht' }, ctx).body).toEqual({
      amountMinor: 16_000_000,
      note: 'bozor, goʻsht',
    });
    expect(buildUpdateBody(tx, { ...state, day: '2026-11-12' }, ctx).body).toEqual({ occurredAt: '2026-11-12T07:00:00.000Z' });
  });

  it('opening/adjustment: signed amount, date and note only; zero is refused', () => {
    const opening: Transaction = { ...tx, type: 'opening', accountId: 1, categoryId: null, amountMinor: -500_000 };
    const state = stateFromTransaction(opening, 'Asia/Tashkent');
    expect(state.amount).toBe('-5 000');
    expect(buildUpdateBody(opening, { ...state, amount: '-6 000', memberId: 99, accountId: 2 }, ctx).body).toEqual({ amountMinor: -600_000 });
    expect(validateTxForm({ ...state, amount: '0' }, ctx, opening).errors).toEqual({ amount: 'nonzero' });
  });

  it('cross-currency transfer edit resends the arrived amount with a new source amount', () => {
    const t: Transaction = { ...tx, type: 'transfer', accountId: 3, currency: 'USD', amountMinor: 10_000, toAccountId: 1, toAmountMinor: 126_800_000, toCurrency: 'UZS', categoryId: null };
    const state = stateFromTransaction(t, 'Asia/Tashkent');
    expect(state.toAmount).toBe('1 268 000');
    expect(buildUpdateBody(t, { ...state, amount: '110' }, ctx).body).toEqual({ amountMinor: 11_000, toAmountMinor: 126_800_000 });
  });

  it('moving to an account in another currency always sends the amount, even with the same digits', () => {
    const state = stateFromTransaction({ ...tx, accountId: 1, categoryId: 10, amountMinor: 10_000 }, 'Asia/Tashkent');
    const original = { ...tx, accountId: 1, categoryId: 10, amountMinor: 10_000 };
    expect(currencyMoved(original, { ...state, accountId: 3 }, ctx)).toBe(true);
    expect(currencyMoved(original, { ...state, accountId: 2 }, ctx)).toBe(false);
    // "100" UZS → "100" USD: same number of minor units, different money.
    expect(buildUpdateBody(original, { ...state, accountId: 3 }, ctx).body).toEqual({ accountId: 3, amountMinor: 10_000 });
    expect(buildUpdateBody(original, { ...state, accountId: 2 }, ctx).body).toEqual({ accountId: 2 });
  });

  it('transfer: a new destination currency counts as moved and the arrived amount is sent', () => {
    const t: Transaction = { ...tx, type: 'transfer', accountId: 1, currency: 'UZS', amountMinor: 100_000, toAccountId: 2, toAmountMinor: 100_000, toCurrency: 'UZS', categoryId: null };
    const state = stateFromTransaction(t, 'Asia/Tashkent');
    expect(toCurrencyMoved(t, { ...state, toAccountId: 3 }, ctx)).toBe(true);
    expect(buildUpdateBody(t, { ...state, toAccountId: 3, toAmount: '' }, ctx).errors).toEqual({ toAmount: 'required' });
    expect(buildUpdateBody(t, { ...state, toAccountId: 3, toAmount: '7,90' }, ctx).body).toEqual({ toAccountId: 3, toAmountMinor: 790 });
  });
});
