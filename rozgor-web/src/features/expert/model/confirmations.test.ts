import { describe, expect, it } from 'vitest';
import type { Member } from '../../../api/types';
import { makeAccount } from '../../../test/fixtures';
import { buildAdd, buildSet, buildToggleDelete } from './draft';
import { confirmRequests, type ConfirmContext } from './confirmations';
import { ME, apply, loaded, members, rulesContext, tx } from './testkit';

const virtual: Member = { ...members[1]!, id: 3, userId: null, displayName: 'Buvi', isVirtual: true, isMe: false };
const all = [...members, virtual];
const accounts = [
  makeAccount({ id: 1, name: 'Naqd', ownerMemberId: ME }),
  makeAccount({ id: 2, name: 'Umumiy' }),
  makeAccount({ id: 6, name: 'Naqd', ownerMemberId: 2 }),
  makeAccount({ id: 7, name: 'Naqd', ownerMemberId: 3 }),
];
const ctx: ConfirmContext = { myMemberId: ME, account: (id) => accounts.find((a) => a.id === id), member: (id) => all.find((m) => m.id === id) };
const rules = { ...rulesContext(), account: ctx.account };

describe('confirmRequests', () => {
  it('counts new transfers into a real other member’s account, per member', () => {
    let state = loaded([]);
    const transfer = (toAccountId: number, clientId: string) => buildAdd(state, { type: 'transfer', amountMinor: 1000, accountId: 1, toAccountId }, clientId);
    state = apply(state, transfer(6, 'a'));
    state = apply(state, transfer(6, 'b'));
    state = apply(state, transfer(7, 'c')); // a virtual member: nobody to ask
    state = apply(state, transfer(2, 'd')); // a shared account
    state = apply(state, buildAdd(state, { type: 'expense', amountMinor: 1000, accountId: 1, categoryId: 10 }, 'e'));
    expect(confirmRequests(state, ctx)).toEqual({ total: 2, byMember: [{ memberId: 2, name: 'Jasur', count: 2 }] });
  });

  it('counts a saved transfer only when what is confirmed changes, and not for its own receiver or author', () => {
    const toJasur = tx({ type: 'transfer', accountId: 1, toAccountId: 6, toAmountMinor: 100_000, toCurrency: 'UZS', createdBy: ME });
    const byJasur = tx({ type: 'transfer', accountId: 1, toAccountId: 6, toAmountMinor: 100_000, toCurrency: 'UZS', createdBy: 2 });
    const internal = tx({ type: 'transfer', accountId: 1, toAccountId: 6, toAmountMinor: 100_000, toCurrency: 'UZS', debtId: 77 });
    let state = loaded([toJasur, byJasur, internal]);
    state = apply(state, buildSet(state, [`t${toJasur.id}`], 'note', 'faqat izoh', rules));
    expect(confirmRequests(state, ctx).total).toBe(0);
    state = apply(state, buildSet(state, [`t${toJasur.id}`, `t${byJasur.id}`, `t${internal.id}`], 'amount', 120_000, rules));
    // byJasur: its receiver wrote it; internal: decided by the debt's sides.
    expect(confirmRequests(state, ctx)).toEqual({ total: 1, byMember: [{ memberId: 2, name: 'Jasur', count: 1 }] });
    state = apply(state, buildToggleDelete(state, [`t${toJasur.id}`], rules));
    expect(confirmRequests(state, ctx).total).toBe(0);
  });

  it('a partial save counts only the rows it sends', () => {
    let state = loaded([]);
    state = apply(state, buildAdd(state, { type: 'transfer', amountMinor: 1000, accountId: 1, toAccountId: 6 }, 'a'));
    state = apply(state, buildAdd(state, { type: 'transfer', amountMinor: 1000, accountId: 1, toAccountId: 6 }, 'b'));
    expect(confirmRequests(state, ctx, new Set(['na'])).total).toBe(1);
    expect(confirmRequests(state, ctx, new Set()).total).toBe(0);
  });
});
