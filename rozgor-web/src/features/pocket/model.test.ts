import { describe, expect, it } from 'vitest';
import type { Account, Member, PocketMoneyRule } from '../../api/types';
import { buildPocketCreate, buildPocketPatch, childWallets, pocketFirstDue, pocketFormFrom, pocketState, sourceAccounts, type PocketFormState } from './model';

const member = (id: number, role: Member['role']): Member => ({ id, userId: null, displayName: `m${id}`, role, isVirtual: true, isMe: false, username: null, photoUrl: null, joinedAt: '2026-01-01T00:00:00Z' });
const account = (id: number, ownerMemberId: number | null, extra: Partial<Account> = {}): Account => ({
  id,
  name: `a${id}`,
  type: 'cash',
  currency: 'UZS',
  ownerMemberId,
  cardLast4: null,
  balanceMinor: 0,
  sortOrder: id,
  allowNegative: false,
  archived: false,
  createdAt: '2026-01-01T00:00:00Z',
  reconciledUntil: null,
  ...extra,
});

const members = [member(1, 'owner'), member(2, 'child'), member(3, 'adult')];
const accounts = [account(10, 1), account(11, 2), account(12, null), account(13, 3, { currency: 'USD' }), account(14, 2, { archived: true })];

const rule: PocketMoneyRule = {
  id: 7,
  accountId: 10,
  toAccountId: 11,
  childMemberId: 2,
  amountMinor: 5_000_000,
  currency: 'UZS',
  frequency: 'weekly',
  weekday: 7,
  dayOfMonth: null,
  startsOn: '2026-11-01',
  endsOn: null,
  nextDueOn: '2026-11-15',
  note: 'haftalik',
  paused: false,
  archived: false,
  ended: false,
  lastPaidOn: '2026-11-08',
  createdBy: 1,
  dueCount: 1,
  latestDueOn: '2026-11-15',
};

describe('pocket money model', () => {
  it('wallets are active child accounts; sources never a child’s, in the currency asked', () => {
    expect(childWallets(accounts, members).map((w) => w.account.id)).toEqual([11]);
    expect(sourceAccounts(accounts, members, 'UZS').map((a) => a.id)).toEqual([10, 12]);
    expect(sourceAccounts(accounts, members, null).map((a) => a.id)).toEqual([10, 12, 13]);
  });

  it('where a rule stands', () => {
    expect(pocketState(rule, '2026-11-15')).toBe('due');
    expect(pocketState(rule, '2026-11-20')).toBe('due'); // overdue is still payable
    expect(pocketState(rule, '2026-11-14')).toBe('upcoming');
    expect(pocketState({ ...rule, childMemberId: null }, '2026-11-15')).toBe('no_child');
    expect(pocketState({ ...rule, paused: true }, '2026-11-15')).toBe('paused');
    expect(pocketState({ ...rule, ended: true }, '2026-11-15')).toBe('ended');
    expect(pocketState({ ...rule, archived: true, paused: true }, '2026-11-15')).toBe('archived');
  });

  it('the first due date: not before the start or today, none after the end', () => {
    const s = { frequency: 'monthly' as const, weekday: 1, dayOfMonth: 5, startsOn: '2026-11-15', endsOn: '' };
    expect(pocketFirstDue(s, '2026-11-15')).toBe('2026-12-05');
    expect(pocketFirstDue({ ...s, startsOn: '2026-10-01' }, '2026-11-15')).toBe('2026-12-05');
    expect(pocketFirstDue({ ...s, startsOn: '2027-01-10' }, '2026-11-15')).toBe('2027-02-05');
    expect(pocketFirstDue({ ...s, endsOn: '2026-11-30' }, '2026-11-15')).toBeNull();
    // 28 is the last day offered: every month has it (February too).
    expect(pocketFirstDue({ ...s, dayOfMonth: 28, startsOn: '2027-02-01' }, '2026-11-15')).toBe('2027-02-28');
  });

  it('create body: only the day field the frequency uses; validation', () => {
    const state: PocketFormState = { toAccountId: 11, accountId: 10, amount: '50 000', frequency: 'weekly', weekday: 3, dayOfMonth: 12, startsOn: '2026-11-15', endsOn: '', note: ' ' };
    expect(buildPocketCreate(state, 'UZS').body).toEqual({ accountId: 10, toAccountId: 11, amountMinor: 5_000_000, frequency: 'weekly', weekday: 3, startsOn: '2026-11-15', note: '' });
    expect(buildPocketCreate({ ...state, frequency: 'monthly' }, 'UZS').body).toMatchObject({ frequency: 'monthly', dayOfMonth: 12 });
    expect(buildPocketCreate({ ...state, frequency: 'monthly', dayOfMonth: null }, 'UZS').errors).toEqual({ day: 'required' });
    expect(buildPocketCreate({ ...state, toAccountId: null, amount: '' }, 'UZS').errors).toEqual({ wallet: 'required', amount: 'required' });
    expect(buildPocketCreate({ ...state, endsOn: '2026-11-01' }, 'UZS').errors).toEqual({ endsOn: 'ends_before' });
  });

  it('patch: only what changed; an end date cleared is null', () => {
    const state = pocketFormFrom({ ...rule, endsOn: '2026-12-31' });
    expect(buildPocketPatch({ ...rule, endsOn: '2026-12-31' }, state).body).toEqual({});
    expect(buildPocketPatch({ ...rule, endsOn: '2026-12-31' }, { ...state, endsOn: '', amount: '60 000' }).body).toEqual({ endsOn: null, amountMinor: 6_000_000 });
    expect(buildPocketPatch(rule, { ...state, endsOn: '', frequency: 'monthly', dayOfMonth: 1 }).body).toEqual({ frequency: 'monthly', dayOfMonth: 1 });
  });
});
