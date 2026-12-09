import { describe, expect, it } from 'vitest';
import type { Member } from '../../../api/types';
import { makeAccount } from '../../../test/fixtures';
import { translateExpert, type ExpertT } from '../i18n';
import { buildAdd, buildSet, buildToggleDelete } from './draft';
import { confirmNoticeText, confirmRequests, confirmTarget, newRowRequests, type ConfirmContext } from './confirmations';
import { ME, apply, loaded, members, rulesContext, tx } from './testkit';
import type { NewValues } from './types';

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

describe('who a transfer asks', () => {
  it('the receiving account’s owner: a real member, not the author, not me', () => {
    expect(confirmTarget(6, ME, ctx)).toBe(2);
    expect(confirmTarget(6, 2, ctx)).toBeNull(); // the receiver wrote it
    expect(confirmTarget(1, 2, ctx)).toBeNull(); // into my account: a change of mine confirms it
    expect(confirmTarget(7, ME, ctx)).toBeNull(); // a virtual member
    expect(confirmTarget(2, ME, ctx)).toBeNull(); // a shared account
    expect(confirmTarget(null, ME, ctx)).toBeNull();
  });

  it('rows about to be added count by the same rule (I am their author)', () => {
    const rows: NewValues[] = [
      { type: 'transfer', amountMinor: 1000, accountId: 1, toAccountId: 6 },
      { type: 'transfer', amountMinor: 2000, accountId: 1, toAccountId: 6 },
      { type: 'transfer', amountMinor: 3000, accountId: 6, toAccountId: 1 }, // into mine
      { type: 'transfer', amountMinor: 4000, accountId: 1, toAccountId: 7 }, // a virtual member's
      { type: 'expense', amountMinor: 5000, accountId: 6, categoryId: 10 },
    ];
    expect(newRowRequests(rows, ctx)).toEqual({ total: 2, byMember: [{ memberId: 2, name: 'Jasur', count: 2 }] });
    expect(newRowRequests([], ctx)).toEqual({ total: 0, byMember: [] });
  });

  it('says it in one sentence, per member; nothing when nobody is asked', () => {
    const t: ExpertT = (key, params) => translateExpert('uz', key, params);
    const text = confirmNoticeText(t, {
      total: 3,
      byMember: [
        { memberId: 2, name: 'Jasur', count: 2 },
        { memberId: 5, name: 'Malika', count: 1 },
      ],
    });
    expect(text).toBe('Saqlangach 3 ta oʻtkazma tasdiqlash uchun yuboriladi: Jasur — 2 ta, Malika — 1 ta.');
    expect(confirmNoticeText(t, { total: 0, byMember: [] })).toBeNull();
  });
});
