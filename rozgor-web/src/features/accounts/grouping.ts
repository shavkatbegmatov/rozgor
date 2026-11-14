import type { Account, AccountType, Member } from '../../api/types';
import type { MessageKey } from '../../i18n';

export const ACCOUNT_TYPES: readonly AccountType[] = ['cash', 'card', 'deposit', 'ewallet', 'other'];

export const ACCOUNT_TYPE_LABEL: Record<AccountType, MessageKey> = {
  cash: 'account.type.cash',
  card: 'account.type.card',
  deposit: 'account.type.deposit',
  ewallet: 'account.type.ewallet',
  other: 'account.type.other',
};

/** Mine first, then shared, then other members' — the order people look for. Stable otherwise. */
export function sortAccountsForMe(accounts: readonly Account[], myMemberId: number): Account[] {
  const rank = (a: Account) => (a.ownerMemberId === myMemberId ? 0 : a.ownerMemberId === null ? 1 : 2);
  return [...accounts].sort((a, b) => rank(a) - rank(b));
}

export type AccountGroup =
  | { kind: 'mine'; accounts: Account[] }
  | { kind: 'shared'; accounts: Account[] }
  | { kind: 'member'; member: Member | null; memberId: number; accounts: Account[] };

/** Groups active accounts: mine, shared, then one group per other member (in member order). */
export function groupAccounts(accounts: readonly Account[], myMemberId: number, members: readonly Member[]): AccountGroup[] {
  const mine = accounts.filter((a) => a.ownerMemberId === myMemberId);
  const shared = accounts.filter((a) => a.ownerMemberId === null);
  const others = new Map<number, Account[]>();
  for (const a of accounts) {
    if (a.ownerMemberId === null || a.ownerMemberId === myMemberId) continue;
    const list = others.get(a.ownerMemberId) ?? [];
    list.push(a);
    others.set(a.ownerMemberId, list);
  }
  const order = (id: number) => {
    const index = members.findIndex((m) => m.id === id);
    return index === -1 ? Number.MAX_SAFE_INTEGER : index;
  };
  const groups: AccountGroup[] = [];
  if (mine.length) groups.push({ kind: 'mine', accounts: mine });
  if (shared.length) groups.push({ kind: 'shared', accounts: shared });
  for (const [memberId, list] of [...others].sort((a, b) => order(a[0]) - order(b[0]))) {
    groups.push({ kind: 'member', memberId, member: members.find((m) => m.id === memberId) ?? null, accounts: list });
  }
  return groups;
}
