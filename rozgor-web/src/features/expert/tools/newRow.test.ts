import { describe, expect, it } from 'vitest';
import { makeAccount } from '../../../test/fixtures';
import { accounts, ME, members, NOW, TZ, tx } from '../model/testkit';
import { newRowValues, type NewRowPrefillContext } from './newRow';

const ctx: NewRowPrefillContext = {
  timezone: TZ,
  now: () => NOW,
  myMemberId: ME,
  accounts,
  member: (id) => members.find((m) => m.id === id),
};

describe('newRowValues', () => {
  it('takes the day, account and member of the focused row; another day starts at 12:00 local', () => {
    const from = tx({ type: 'income', accountId: 2, memberId: 2, occurredAt: '2026-11-14T15:30:00Z', amountMinor: 500 });
    expect(newRowValues(from, ctx)).toEqual({
      type: 'expense',
      amountMinor: 0,
      accountId: 2,
      memberId: 2,
      note: '',
      occurredAt: '2026-11-14T07:00:00.000Z',
    });
  });

  it('with nothing focused: today at the current time, me, my first active account', () => {
    const mine = [...accounts, makeAccount({ id: 9, name: 'Mening kartam', ownerMemberId: ME, sortOrder: 0 })];
    expect(newRowValues(null, { ...ctx, accounts: mine })).toMatchObject({ accountId: 9, memberId: ME, occurredAt: NOW.toISOString() });
    // Nobody's account is mine: the first active one by order.
    expect(newRowValues(null, ctx).accountId).toBe(1);
  });

  it('never starts from an archived account or a member who is gone', () => {
    const from = tx({ type: 'expense', accountId: 4, memberId: 77 });
    const values = newRowValues(from, ctx);
    expect(values.accountId).toBe(1);
    expect(values.memberId).toBe(ME);
  });

  it('a transfer gives its source account, not where the money went', () => {
    expect(newRowValues(tx({ type: 'transfer', accountId: 2, toAccountId: 1 }), ctx).accountId).toBe(2);
  });
});
