import { describe, expect, it } from 'vitest';
import { makeAccount, makeCategory, makeTx } from '../../test/fixtures';
import type { Goal } from '../../api/types';
import { translate } from '../../i18n';
import { uz } from '../../i18n/uz';
import { buildChildBody, validateChildForm, type ChildFormState } from './childForm';
import { amountOnly, awaitingMoney, friendlyCategories, goalLine, isChildRoot, walletAmount, walletDirection, walletGoals, walletOf } from './model';

const NBSP = new RegExp(String.fromCharCode(0xa0), 'g');

const goal = (partial: Partial<Goal>): Goal => ({
  id: 1,
  title: 'Velosiped',
  icon: 'sport',
  targetMinor: 90_000_000,
  currency: 'UZS',
  accountId: 2,
  memberId: 7,
  targetOn: null,
  savedMinor: 12_000_000,
  percent: 13,
  monthlyNeededMinor: null,
  achieved: false,
  archived: false,
  createdAt: '2026-11-01T10:00:00Z',
  ...partial,
});

describe('goal maths and wording', () => {
  it('"Velosiped: 120 000 / 900 000 soʻm — yana 780 000 soʻm"', () => {
    const line = goalLine(goal({}));
    const text = translate('uz', 'kids.goal.progress', { title: 'Velosiped', saved: line.saved, target: line.target, left: line.left }, { uz, 'uz-Cyrl': {}, ru: {} });
    expect(text.replace(NBSP, ' ')).toBe('Velosiped: 120 000 / 900 000 soʻm — yana 780 000 soʻm');
    expect(line.achieved).toBe(false);
  });

  it('reached when saved covers the target (never a negative remainder)', () => {
    const line = goalLine(goal({ savedMinor: 95_000_000, percent: 100, achieved: true }));
    expect(line.achieved).toBe(true);
    expect(line.left.replace(NBSP, ' ')).toBe('0 soʻm');
  });

  it('the number alone keeps grouping and fractions', () => {
    expect(amountOnly(12_000_050, 'UZS').replace(NBSP, ' ')).toBe('120 000,50');
    expect(amountOnly(1_234, 'USD').replace(NBSP, ' ')).not.toContain('$');
  });

  it('only active goals on the child’s own accounts, unfinished first', () => {
    const wallet = walletOf([makeAccount({ id: 2, ownerMemberId: 7 }), makeAccount({ id: 3, ownerMemberId: 1 })], 7);
    const goals = [goal({ id: 1, achieved: true }), goal({ id: 2 }), goal({ id: 3, accountId: 3 }), goal({ id: 4, archived: true })];
    expect(walletGoals(goals, wallet).map((g) => g.id)).toEqual([2, 1]);
  });
});

describe('the child’s wallet', () => {
  const own = new Set([10, 11]);

  it('is their own active accounts, cash first', () => {
    const accounts = [
      makeAccount({ id: 11, ownerMemberId: 7, type: 'card', sortOrder: 0 }),
      makeAccount({ id: 10, ownerMemberId: 7, type: 'cash', sortOrder: 1 }),
      makeAccount({ id: 12, ownerMemberId: 7, archived: true }),
      makeAccount({ id: 13, ownerMemberId: 1 }),
    ];
    expect(walletOf(accounts, 7).map((a) => a.id)).toEqual([10, 11]);
  });

  it('pocket money from a parent comes in; between own accounts is neither in nor out', () => {
    const allowance = makeTx({ type: 'transfer', accountId: 99, toAccountId: 10, toAmountMinor: 2_000_000, toCurrency: 'UZS', amountMinor: 2_000_000 });
    expect(walletDirection(allowance, own)).toBe('in');
    expect(walletAmount(allowance, own)).toEqual({ amountMinor: 2_000_000, currency: 'UZS' });
    expect(walletDirection(makeTx({ type: 'transfer', accountId: 10, toAccountId: 11 }), own)).toBe('none');
    expect(walletDirection(makeTx({ type: 'expense', accountId: 10 }), own)).toBe('out');
    expect(walletDirection(makeTx({ type: 'income', accountId: 10 }), own)).toBe('in');
  });

  it('awaiting money: pending and addressed to this child only', () => {
    const mine = makeTx({ type: 'transfer', confirmStatus: 'pending', confirmMemberId: 7 });
    const other = makeTx({ type: 'transfer', confirmStatus: 'pending', confirmMemberId: 3 });
    const done = makeTx({ type: 'transfer', confirmStatus: 'confirmed', confirmMemberId: 7 });
    expect(awaitingMoney([mine, other, done], 7)).toEqual([mine]);
  });

  it('friendly categories: a few by system key first, at most six', () => {
    const cats = [
      makeCategory({ id: 1, kind: 'expense', systemKey: 'utilities', name: 'Kommunal' }),
      makeCategory({ id: 2, kind: 'expense', systemKey: 'food', name: 'Oziq-ovqat' }),
      makeCategory({ id: 3, kind: 'expense', systemKey: 'fun', name: 'Dam olish' }),
      makeCategory({ id: 4, kind: 'expense', systemKey: null, parentId: 2, name: 'Bozor' }),
      makeCategory({ id: 5, kind: 'expense', systemKey: 'cafe', name: 'Kafe', archived: true }),
      ...Array.from({ length: 6 }, (_, i) => makeCategory({ id: 20 + i, kind: 'expense', name: `T${i}` })),
    ];
    const picked = friendlyCategories(cats, 'expense');
    expect(picked.map((c) => c.id).slice(0, 2)).toEqual([2, 3]);
    expect(picked).toHaveLength(6);
    expect(picked.some((c) => c.parentId !== null || c.archived)).toBe(false);
  });

  it('the child app’s tab roots', () => {
    expect(isChildRoot('/')).toBe(true);
    expect(isChildRoot('/goal/')).toBe(true);
    expect(isChildRoot('/accounts')).toBe(false);
  });
});

describe('the child’s entry form rules', () => {
  const wallet = [makeAccount({ id: 10, ownerMemberId: 7 }), makeAccount({ id: 11, ownerMemberId: 7 })];
  const base: ChildFormState = { type: 'expense', amount: '8 000', categoryId: 5, accountId: 10, toAccountId: null, note: ' muzqaymoq ' };

  it('an expense from their own wallet, without member, debt, fee or utility link', () => {
    const { errors, amountMinor } = validateChildForm(base, wallet);
    expect(errors).toEqual({});
    const body = buildChildBody(base, amountMinor!, 'k', undefined, new Date('2026-11-15T10:00:00Z'));
    expect(body).toEqual({ type: 'expense', amountMinor: 800_000, accountId: 10, categoryId: 5, note: 'muzqaymoq', clientId: 'k', occurredAt: '2026-11-15T10:00:00.000Z' });
  });

  it('a transfer only between two different own accounts', () => {
    expect(validateChildForm({ ...base, type: 'transfer', toAccountId: 10 }, wallet).errors.toAccount).toBe('tx.err.sameAccount');
    expect(validateChildForm({ ...base, type: 'transfer', toAccountId: 99 }, wallet).errors.toAccount).toBe('tx.err.toAccountRequired');
    const ok = validateChildForm({ ...base, type: 'transfer', toAccountId: 11, categoryId: null }, wallet);
    expect(ok.errors).toEqual({});
    const body = buildChildBody({ ...base, type: 'transfer', toAccountId: 11 }, ok.amountMinor!, 'k');
    expect(body).toMatchObject({ toAccountId: 11 });
    expect(body).not.toHaveProperty('categoryId');
  });

  it('an account that is not theirs is not accepted; amount and category are required', () => {
    const { errors } = validateChildForm({ ...base, accountId: 99, amount: '', categoryId: null }, wallet);
    expect(errors).toEqual({ account: 'tx.err.accountRequired', amount: 'tx.err.amountRequired', category: 'tx.err.categoryRequired' });
  });

  it('a receipt only on an expense; a draft’s time and key are kept', () => {
    const draft = { receiptRef: 'EZ1:2:20261110183012', occurredAt: '2026-11-10T13:30:12.000Z', clientId: 'draft-key' };
    expect(buildChildBody(base, 1, draft.clientId, draft)).toMatchObject({ receiptRef: draft.receiptRef, occurredAt: draft.occurredAt, clientId: 'draft-key' });
    expect(buildChildBody({ ...base, type: 'income' }, 1, 'k', draft).receiptRef).toBeUndefined();
  });
});
