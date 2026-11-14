import { useMemo } from 'react';
import { useAccounts, useCategories } from '../../api/ledger';
import type { Account, Category, Member, Transaction } from '../../api/types';
import type { MessageKey, Params } from '../../i18n';
import { useCurrentHousehold, useMembers } from '../households/current';

export interface Lookups {
  accounts: Account[];
  categories: Category[];
  members: Member[];
  account: (id: number | null | undefined) => Account | undefined;
  category: (id: number | null | undefined) => Category | undefined;
  member: (id: number | null | undefined) => Member | undefined;
  isPending: boolean;
  error: unknown;
}

type T = (key: MessageKey, params?: Params) => string;

/** "Oziq-ovqat · Bozor", "Oʻtkazma", "Boshlangʻich qoldiq", … */
export function transactionTitle(tx: Transaction, lookups: Pick<Lookups, 'category'>, t: T): string {
  if (tx.type === 'transfer') return t('tx.type.transfer');
  if (tx.type === 'opening') return t('tx.type.opening');
  if (tx.type === 'adjustment') return t('tx.type.adjustment');
  const category = lookups.category(tx.categoryId);
  if (!category) return t(tx.type === 'expense' ? 'tx.type.expense' : 'tx.type.income');
  const parent = lookups.category(category.parentId);
  return parent ? `${parent.name} · ${category.name}` : category.name;
}

function indexById<T extends { id: number }>(items: readonly T[]) {
  const map = new Map<number, T>();
  for (const item of items) map.set(item.id, item);
  return (id: number | null | undefined) => (id === null || id === undefined ? undefined : map.get(id));
}

/** Accounts, categories and members of the current household, with id lookups for rendering rows. */
export function useLookups(): Lookups {
  const { household } = useCurrentHousehold();
  const accounts = useAccounts(household.id);
  const categories = useCategories(household.id);
  const { members, isPending: membersPending } = useMembers();
  return useMemo(() => {
    const a = accounts.data ?? [];
    const c = categories.data ?? [];
    return {
      accounts: a,
      categories: c,
      members,
      account: indexById(a),
      category: indexById(c),
      member: indexById(members),
      isPending: accounts.isPending || categories.isPending || membersPending,
      error: accounts.error ?? categories.error ?? null,
    };
  }, [accounts.data, categories.data, members, accounts.isPending, categories.isPending, membersPending, accounts.error, categories.error]);
}
