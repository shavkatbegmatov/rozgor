import { describe, expect, it } from 'vitest';
import type { Account, Category, Transaction } from '../../api/types';
import { makeDebt } from '../../test/fixtures';
import {
  buildCreateBody,
  buildUpdateBody,
  currencyMoved,
  expenseLoanOffered,
  loanOffered,
  purposeOffered,
  linkedLoan,
  loanOutcome,
  stateFromTransaction,
  stateFromTransactionWithMeaning,
  toCurrencyMoved,
  validateTxForm,
  type TxContext,
  type TxFormState,
} from './form';

const account = (id: number, currency: string, extra: Partial<Account> = {}): Account => ({
  id,
  name: `A${id}`,
  type: 'cash',
  currency,
  ownerMemberId: 1,
  cardLast4: null,
  balanceMinor: 0,
  sortOrder: id,
  allowNegative: false,
  archived: false,
  createdAt: '2026-01-01T00:00:00Z',
  reconciledUntil: null,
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
    debtId: null,
    debtDeltaMinor: null,
    relatedId: null,
    purpose: null,
    confirmStatus: 'none',
    confirmMemberId: null,
    utilityServiceId: null,
    utilityPeriod: null,
    recurringRuleId: null,
    receiptRef: null,
    receiptUrl: null,
    secret: false,
    secretUntil: null,
    reconciled: [],
    balances: [],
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

describe('transaction form — between family members (2-bosqich)', () => {
  // Accounts: 1, 2 owned by member 1; 5 owned by member 2; 6 shared; 7 member 2 in USD.
  const family: TxContext = {
    ...ctx,
    accounts: [account(1, 'UZS'), account(2, 'UZS'), account(5, 'UZS', { ownerMemberId: 2 }), account(6, 'UZS', { ownerMemberId: null }), account(7, 'USD', { ownerMemberId: 2 })],
  };
  const transfer: TxFormState = { ...base, type: 'transfer', categoryId: null, accountId: 1, toAccountId: 5, memberId: 1 };

  it('offers the purpose question only between two different members', () => {
    expect(purposeOffered(transfer, family)).toBe(true);
    expect(purposeOffered({ ...transfer, toAccountId: 2 }, family)).toBe(false); // same owner
    expect(purposeOffered({ ...transfer, toAccountId: 6 }, family)).toBe(false); // shared account
    expect(purposeOffered({ ...transfer, type: 'expense' }, family)).toBe(false);
  });

  it('loans need one currency on both sides', () => {
    expect(loanOffered(transfer, family)).toBe(true);
    expect(purposeOffered({ ...transfer, toAccountId: 7 }, family)).toBe(true);
    expect(loanOffered({ ...transfer, toAccountId: 7 }, family)).toBe(false);
  });

  it('sends a purpose, or internalDebt for lend / repay', () => {
    expect(buildCreateBody({ ...transfer, purpose: 'allowance' }, family, 'u').body).toMatchObject({ purpose: 'allowance' });
    const lend = buildCreateBody({ ...transfer, purpose: 'lend' }, family, 'u').body!;
    expect(lend).toMatchObject({ internalDebt: 'lend' });
    expect(lend).not.toHaveProperty('purpose');
    expect(buildCreateBody({ ...transfer, purpose: 'repay' }, family, 'u').body).toMatchObject({ internalDebt: 'repay' });
    expect(buildCreateBody(transfer, family, 'u').body).not.toHaveProperty('purpose');
  });

  it('drops a choice that no longer applies after the accounts changed', () => {
    const stale = buildCreateBody({ ...transfer, toAccountId: 2, purpose: 'gift' }, family, 'u').body!;
    expect(stale).not.toHaveProperty('purpose');
    expect(stale).not.toHaveProperty('internalDebt');
    const crossCurrency = buildCreateBody({ ...transfer, toAccountId: 7, toAmount: '10', purpose: 'lend' }, family, 'u').body!;
    expect(crossCurrency).not.toHaveProperty('internalDebt');
  });

  it('an optional fee in the source currency', () => {
    expect(buildCreateBody({ ...transfer, fee: '5 000' }, family, 'u').body).toMatchObject({ feeMinor: 500_000 });
    expect(buildCreateBody({ ...transfer, fee: '' }, family, 'u').body).not.toHaveProperty('feeMinor');
    expect(validateTxForm({ ...transfer, fee: '0' }, family).errors).toEqual({ fee: 'positive' });
    expect(validateTxForm({ ...transfer, fee: 'abc' }, family).errors).toEqual({ fee: 'invalid' });
    // Not on expenses.
    expect(buildCreateBody({ ...base, fee: '5 000' }, family, 'u').body).not.toHaveProperty('feeMinor');
  });

  it('"bu qarz" on an expense paid for another member than the account owner', () => {
    const forOther: TxFormState = { ...base, accountId: 1, memberId: 2, expenseLoan: true };
    expect(expenseLoanOffered(forOther, family)).toBe(true);
    expect(buildCreateBody(forOther, family, 'u').body).toMatchObject({ type: 'expense', memberId: 2, internalDebt: 'lend' });
    expect(expenseLoanOffered({ ...forOther, memberId: 1 }, family)).toBe(false); // own expense
    expect(expenseLoanOffered({ ...forOther, accountId: 6 }, family)).toBe(false); // shared account has no owner
    expect(buildCreateBody({ ...forOther, memberId: 1 }, family, 'u').body).not.toHaveProperty('internalDebt');
    expect(buildCreateBody({ ...forOther, expenseLoan: false }, family, 'u').body).not.toHaveProperty('internalDebt');
  });
});

describe('transaction form — editing debt movements', () => {
  const debtCtx: TxContext = { ...ctx, categories: [...ctx.categories, category(20, 'income', { systemKey: 'debt_forgiven' })] };
  const movement = (patch: Partial<Transaction>): Transaction => ({
    id: 90,
    type: 'debt_in',
    occurredAt: '2026-11-14T07:00:00Z',
    amountMinor: 5_000_000,
    currency: 'UZS',
    accountId: 1,
    toAccountId: null,
    toAmountMinor: null,
    toCurrency: null,
    categoryId: null,
    memberId: 7,
    note: '',
    source: 'app',
    createdBy: 7,
    createdAt: '2026-11-14T07:00:00Z',
    updatedAt: '2026-11-14T07:00:00Z',
    debtId: 3,
    debtDeltaMinor: -5_000_000,
    relatedId: null,
    purpose: null,
    confirmStatus: 'none',
    confirmMemberId: null,
    utilityServiceId: null,
    utilityPeriod: null,
    recurringRuleId: null,
    receiptRef: null,
    receiptUrl: null,
    secret: false,
    secretUntil: null,
    reconciled: [],
    balances: [],
    ...patch,
  });

  it('debt_in / debt_out: account in the debt currency, no category', () => {
    const tx = movement({});
    const state = stateFromTransaction(tx, 'Asia/Tashkent');
    expect(buildUpdateBody(tx, { ...state, amount: '60 000', accountId: 2 }, debtCtx).body).toEqual({ amountMinor: 6_000_000, accountId: 2 });
    expect(validateTxForm({ ...state, accountId: 3 }, debtCtx, tx).errors).toEqual({ account: 'currency' });
  });

  it('debt_charge: no account, category of the recorded kind', () => {
    const tx = movement({ type: 'debt_charge', accountId: null, categoryId: 20 });
    const state = stateFromTransaction(tx, 'Asia/Tashkent');
    expect(validateTxForm(state, debtCtx, tx).errors).toEqual({});
    expect(validateTxForm({ ...state, categoryId: 10 }, debtCtx, tx).errors).toEqual({ category: 'kind_mismatch' });
    expect(buildUpdateBody(tx, { ...state, amount: '40 000' }, debtCtx).body).toEqual({ amountMinor: 4_000_000 });
  });
});

describe('transaction form — editing what a transfer means', () => {
  // Accounts: 1, 2 owned by member 1; 5 owned by member 2; 7 member 2 in USD.
  const family: TxContext = {
    ...ctx,
    accounts: [account(1, 'UZS'), account(2, 'UZS'), account(5, 'UZS', { ownerMemberId: 2 }), account(7, 'USD', { ownerMemberId: 2 })],
  };
  const tx = (patch: Partial<Transaction>): Transaction => ({
    id: 91,
    type: 'transfer',
    occurredAt: '2026-11-14T07:00:00Z',
    amountMinor: 10_000_000,
    currency: 'UZS',
    accountId: 1,
    toAccountId: 5,
    toAmountMinor: 10_000_000,
    toCurrency: 'UZS',
    categoryId: null,
    memberId: 1,
    note: '',
    source: 'app',
    createdBy: 1,
    createdAt: '2026-11-14T07:00:00Z',
    updatedAt: '2026-11-14T07:00:00Z',
    debtId: null,
    debtDeltaMinor: null,
    relatedId: null,
    purpose: null,
    confirmStatus: 'none',
    confirmMemberId: null,
    utilityServiceId: null,
    utilityPeriod: null,
    recurringRuleId: null,
    receiptRef: null,
    receiptUrl: null,
    secret: false,
    secretUntil: null,
    reconciled: [],
    balances: [],
    ...patch,
  });
  const edit = (original: Transaction, loan: 'lend' | 'repay' | null, patch: Partial<TxFormState>) =>
    buildUpdateBody(original, { ...stateFromTransactionWithMeaning(original, 'Asia/Tashkent', loan), ...patch }, family, loan).body;

  it('nothing changed: nothing is sent', () => {
    expect(edit(tx({ purpose: 'household' }), null, {})).toEqual({});
    expect(edit(tx({ debtId: 3, debtDeltaMinor: 10_000_000 }), 'lend', {})).toEqual({});
  });

  it('a new purpose is sent alone; clearing it sends null', () => {
    expect(edit(tx({ purpose: 'household' }), null, { purpose: 'gift' })).toEqual({ purpose: 'gift' });
    expect(edit(tx({ purpose: 'household' }), null, { purpose: null })).toEqual({ purpose: null });
  });

  it('linking to a loan sends internalDebt (and clears an old purpose); unlinking sends null', () => {
    expect(edit(tx({}), null, { purpose: 'lend' })).toEqual({ internalDebt: 'lend' });
    expect(edit(tx({ purpose: 'household' }), null, { purpose: 'repay' })).toEqual({ internalDebt: 'repay', purpose: null });
    const linked = tx({ debtId: 3, debtDeltaMinor: 10_000_000 });
    expect(edit(linked, 'lend', { purpose: null })).toEqual({ internalDebt: null });
    expect(edit(linked, 'lend', { purpose: 'allowance' })).toEqual({ internalDebt: null, purpose: 'allowance' });
    expect(edit(linked, 'lend', { purpose: 'repay' })).toEqual({ internalDebt: 'repay' });
  });

  it('a loan link that is no longer possible is unlinked; a purpose that is no longer asked is kept', () => {
    const linked = tx({ debtId: 3, debtDeltaMinor: 10_000_000 });
    // Now to the sender's own account: no loan between members possible.
    expect(edit(linked, 'lend', { toAccountId: 2 })).toEqual({ toAccountId: 2, internalDebt: null });
    // Cross-currency: no loan either.
    expect(edit(linked, 'lend', { toAccountId: 7, toAmount: '10' })).toEqual({ toAccountId: 7, toAmountMinor: 1000, internalDebt: null });
    expect(edit(tx({ purpose: 'household' }), null, { toAccountId: 2 })).toEqual({ toAccountId: 2 });
  });

  it('an expense: "bu qarz" can be switched on or off', () => {
    const expense = tx({ type: 'expense', toAccountId: null, toAmountMinor: null, toCurrency: null, categoryId: 10, memberId: 2 });
    expect(edit(expense, null, { expenseLoan: true })).toEqual({ internalDebt: 'lend' });
    expect(edit({ ...expense, debtId: 4, debtDeltaMinor: 10_000_000 }, 'lend', { expenseLoan: false })).toEqual({ internalDebt: null });
    // Now for the owner themself: the loan cannot stay.
    expect(edit({ ...expense, debtId: 4, debtDeltaMinor: 10_000_000 }, 'lend', { memberId: 1 })).toEqual({ memberId: 1, internalDebt: null });
  });

  it('a linked transfer is "linked", never guessed as lend or repay', () => {
    const pair = { kind: 'internal' as const };
    // Whatever the pair balance is today, the link is just a link.
    expect(linkedLoan(tx({ debtId: 3, debtDeltaMinor: 10_000_000 }), pair)).toBe('lend');
    expect(linkedLoan(tx({}), undefined)).toBeNull();
    expect(linkedLoan(tx({ type: 'debt_in', debtId: 3 }), { kind: 'external' })).toBeNull();
  });

  it('A lends B 100, B repays 100: reopening the first transfer does not call it a repayment', () => {
    // Pair A = 1, B = 2 (> 0: B owes A). Transfer 1: member 1 → member 2, 100 000 (+). Transfer 2: back (−).
    const first = tx({ debtId: 3, debtDeltaMinor: 10_000_000 });
    const pairNow = { id: 3, kind: 'internal' as const, memberAId: 1, memberBId: 2, balanceMinor: 0, currency: 'UZS' };
    const loan = linkedLoan(first, pairNow);
    const state = stateFromTransactionWithMeaning(first, 'Asia/Tashkent', loan);
    // The old heuristic (balance now minus this delta = −100 000) said "repay".
    expect(state.purpose).not.toBe('repay');
    // What saving it as it is leaves: the pair at today's 0 (everything recorded later included).
    expect(loanOutcome(state, family, [makeDebt(pairNow)], first, loan)).toMatchObject({ memberAId: 1, memberBId: 2, balanceMinor: 0 });
    // Doubling it: B owes A 100 000 more than today.
    expect(loanOutcome({ ...state, amount: '200 000' }, family, [makeDebt(pairNow)], first, loan)).toMatchObject({ balanceMinor: 10_000_000 });
    // Saved unchanged: nothing to send.
    expect(edit(first, loan, {})).toEqual({});
  });

  it('a new loan transfer: the position after saving, from the pair balance (or zero for a new pair)', () => {
    const state = { ...stateFromTransaction(tx({}), 'Asia/Tashkent'), purpose: 'repay' as const };
    // Member 2 owes member 1 50 000 now; 1 sends 100 000 to 2 → 2 owes 150 000.
    const pair = makeDebt({ id: 3, kind: 'internal', memberAId: 1, memberBId: 2, balanceMinor: 5_000_000, currency: 'UZS' });
    expect(loanOutcome(state, family, [pair])).toMatchObject({ balanceMinor: 15_000_000 });
    // The pair stored the other way round (A = 2): the sender is B, so the balance goes down.
    const flipped = makeDebt({ id: 4, kind: 'internal', memberAId: 2, memberBId: 1, balanceMinor: 5_000_000, currency: 'UZS' });
    expect(loanOutcome(state, family, [flipped])).toMatchObject({ memberAId: 2, memberBId: 1, balanceMinor: -5_000_000 });
    expect(loanOutcome(state, family, [])).toMatchObject({ memberAId: 1, memberBId: 2, balanceMinor: 10_000_000 });
    expect(loanOutcome({ ...state, purpose: 'gift' }, family, [pair])).toBeNull();
  });

  it('debt_opening: no account and no category; only amount, date and note', () => {
    const opening = tx({ type: 'debt_opening', accountId: null, toAccountId: null, toAmountMinor: null, toCurrency: null, debtId: 3, debtDeltaMinor: 10_000_000 });
    const state = stateFromTransaction(opening, 'Asia/Tashkent');
    expect(validateTxForm(state, family, opening).errors).toEqual({});
    expect(buildUpdateBody(opening, { ...state, amount: '120 000' }, family).body).toEqual({ amountMinor: 12_000_000 });
  });
});

describe('transaction form — post-transaction balances', () => {
  it('validates and sends positive, zero, negative, bank, and verifyBalance fields on create', () => {
    expect(validateTxForm({ ...base, statedBalance: 'abc' }, ctx).errors).toEqual({ statedBalance: 'invalid' });
    expect(buildCreateBody({ ...base, statedBalance: '0', verifyBalance: true }, ctx, 'u').body).toMatchObject({
      statedBalanceMinor: 0,
      statedBalanceSource: 'manual',
      verifyBalance: true,
    });
    expect(buildCreateBody({ ...base, statedBalance: '-25 000', statedBalanceSource: 'bank' }, ctx, 'u').body).toMatchObject({
      statedBalanceMinor: -2_500_000,
      statedBalanceSource: 'bank',
    });
  });

  it('supports destination stated balance on transfers in destination currency', () => {
    const t = { ...base, type: 'transfer' as const, categoryId: null, accountId: 1, toAccountId: 3, toAmount: '10', toStatedBalance: '50.25' };
    expect(buildCreateBody(t, ctx, 'u').body).toMatchObject({
      toStatedBalanceMinor: 5025,
      statedBalanceSource: 'manual',
    });
    expect(validateTxForm({ ...t, toStatedBalance: 'nope' }, ctx).errors).toEqual({ toStatedBalance: 'invalid' });
  });

  it('prefills stated balances from transaction and clears/updates on edit (including opening)', () => {
    const orig: Transaction = {
      id: 60,
      type: 'opening',
      occurredAt: '2026-11-14T18:30:00Z',
      amountMinor: 10_000_000,
      currency: 'UZS',
      accountId: 1,
      toAccountId: null,
      toAmountMinor: null,
      toCurrency: null,
      categoryId: null,
      memberId: 1,
      note: '',
      source: 'app',
      createdBy: 1,
      createdAt: '2026-11-14T18:30:00Z',
      updatedAt: '2026-11-14T18:30:00Z',
      debtId: null,
      debtDeltaMinor: null,
      relatedId: null,
      purpose: null,
      confirmStatus: 'none',
      confirmMemberId: null,
      utilityServiceId: null,
      utilityPeriod: null,
      recurringRuleId: null,
      receiptRef: null,
      receiptUrl: null,
      secret: false,
      secretUntil: null,
      reconciled: [],
      balances: [
        {
          accountId: 1,
          currency: 'UZS',
          balanceAfterMinor: 10_000_000,
          status: 'mismatch',
          statedBalanceMinor: 9_000_000,
          statedSource: 'bank',
          diffMinor: -1_000_000,
          verifiedAt: null,
          verifiedBy: null,
          verifiedBalanceMinor: null,
          verifiedVia: null,
        },
      ],
    };
    const state = stateFromTransaction(orig, 'Asia/Tashkent');
    expect(state.statedBalance).toBe('90 000');
    expect(state.statedBalanceSource).toBe('bank');
    expect(buildUpdateBody(orig, state, ctx).body).toEqual({});
    expect(buildUpdateBody(orig, { ...state, statedBalance: '100 000', statedBalanceSource: 'manual' }, ctx).body).toEqual({
      statedBalanceMinor: 10_000_000,
      statedBalanceSource: 'manual',
    });
    expect(buildUpdateBody(orig, { ...state, statedBalance: '' }, ctx).body).toEqual({
      statedBalanceMinor: null,
    });
  });
});

describe('transaction form — cashback', () => {
  it('validates and sends cashbackMinor + cashbackAccountId for plain expenses only', () => {
    expect(buildCreateBody({ ...base, cashback: '1 500', cashbackAccountId: 2 }, ctx, 'u').body).toMatchObject({
      type: 'expense',
      amountMinor: 15_000_000,
      cashbackMinor: 150_000,
      cashbackAccountId: 2,
    });
    expect(validateTxForm({ ...base, cashback: '1500' }, ctx).errors).toEqual({ cashbackAccount: 'required' });
    expect(validateTxForm({ ...base, cashback: '1500', cashbackAccountId: 3 }, ctx).errors).toEqual({ cashbackAccount: 'currency' });
    expect(validateTxForm({ ...base, cashback: '1500', cashbackAccountId: 4 }, ctx).errors).toEqual({ cashbackAccount: 'archived' });
    expect(validateTxForm({ ...base, cashback: 'abc', cashbackAccountId: 2 }, ctx).errors).toEqual({ cashback: 'invalid' });
    expect(validateTxForm({ ...base, cashback: '0', cashbackAccountId: 2 }, ctx).errors).toEqual({ cashback: 'positive' });
    // Secret expense strips cashback fields and skips validation on them.
    const secretBody = buildCreateBody({ ...base, cashback: '1500', cashbackAccountId: 2, secretUntil: '2026-11-20' }, ctx, 'u');
    expect(secretBody.errors).toEqual({});
    expect(secretBody.body).not.toHaveProperty('cashbackMinor');
    expect(secretBody.body).not.toHaveProperty('cashbackAccountId');
  });
});
