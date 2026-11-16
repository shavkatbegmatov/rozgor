import { useMemo } from 'react';
import { useCounterparties, useDebts } from '../../api/debts';
import { useAccounts, useCategories } from '../../api/ledger';
import type { Account, Category, Counterparty, Debt, Member, Transaction } from '../../api/types';
import type { MessageKey, Params } from '../../i18n';
import { useT } from '../../i18n/context';
import { useCurrentHousehold, useMembers } from '../households/current';

export interface Lookups {
  accounts: Account[];
  categories: Category[];
  members: Member[];
  /** All debts (open and closed, external and internal); empty while loading. */
  debts: Debt[];
  account: (id: number | null | undefined) => Account | undefined;
  category: (id: number | null | undefined) => Category | undefined;
  member: (id: number | null | undefined) => Member | undefined;
  /** Debts and counterparties label debt movements; they load alongside and never block a screen. */
  debt: (id: number | null | undefined) => Debt | undefined;
  counterparty: (id: number | null | undefined) => Counterparty | undefined;
  /** Debts still loading (only screens that need a debt to start, like the edit form, wait for it). */
  debtsPending: boolean;
  isPending: boolean;
  error: unknown;
}

type T = (key: MessageKey, params?: Params) => string;

const DEBT_TITLE: Record<'debt_out' | 'debt_in', Record<'lent' | 'borrowed', MessageKey>> = {
  debt_out: { lent: 'debtTx.lentOut', borrowed: 'debtTx.borrowedOut' },
  debt_in: { lent: 'debtTx.lentIn', borrowed: 'debtTx.borrowedIn' },
};

function categoryName(tx: Transaction, lookups: Pick<Lookups, 'category'>): string | null {
  const category = lookups.category(tx.categoryId);
  if (!category) return null;
  const parent = lookups.category(category.parentId);
  return parent ? `${parent.name} · ${category.name}` : category.name;
}

/** The system category that holds sealed secret expenses ("Sirli xarajat"). */
export const SECRET_KEY = 'secret';

/**
 * A secret expense as everyone but its author sees it (contract: `secret`, no `secretUntil`): its
 * category is "Sirli xarajat" and its note is empty until the reveal. The author sees the real ones.
 */
export function sealedForMe(tx: Pick<Transaction, 'secret' | 'secretUntil'>): boolean {
  return tx.secret && tx.secretUntil === null;
}

/** "Oziq-ovqat · Bozor", "Oʻtkazma", "Qarz qaytarildi", "Nasiyaga xarid · Oziq-ovqat", … */
export function transactionTitle(tx: Transaction, lookups: Pick<Lookups, 'category' | 'debt'>, t: T): string {
  if (sealedForMe(tx)) return t('secret.title');
  if (tx.type === 'transfer') return t('tx.type.transfer');
  if (tx.type === 'opening') return t('tx.type.opening');
  if (tx.type === 'adjustment') return t('tx.type.adjustment');
  if (tx.type === 'debt_opening') return t('debtTx.opening');
  if (tx.type === 'debt_out' || tx.type === 'debt_in' || tx.type === 'debt_charge') {
    const direction = lookups.debt(tx.debtId)?.direction;
    if (!direction) return t(`tx.type.${tx.type}`);
    if (tx.type !== 'debt_charge') return t(DEBT_TITLE[tx.type][direction]);
    const kind = lookups.category(tx.categoryId)?.kind;
    if (kind === 'expense' && direction === 'borrowed') {
      const name = categoryName(tx, lookups);
      return name ? `${t('debtTx.purchase')} · ${name}` : t('debtTx.purchase');
    }
    if (kind === 'expense') return t('debtTx.writeOff');
    if (kind === 'income') return t(direction === 'borrowed' ? 'debtTx.forgiven' : 'debtTx.surcharge');
    return t('tx.type.debt_charge');
  }
  return categoryName(tx, lookups) ?? t(tx.type === 'expense' ? 'tx.type.expense' : 'tx.type.income');
}

/** Counted as spending (−) or income (+) in totals; debt_charge goes by its category. */
export function spendingKind(tx: Transaction, lookups: Pick<Lookups, 'category'>): 'expense' | 'income' | null {
  if (tx.type === 'expense' || tx.type === 'income') return tx.type;
  if (tx.type === 'debt_charge') return lookups.category(tx.categoryId)?.kind ?? null;
  return null;
}

/** Which way money went for the household: "−" left an account (or is spending), "+" arrived. */
export function txDirection(tx: Transaction, lookups: Pick<Lookups, 'category'>): 'in' | 'out' | 'none' {
  switch (tx.type) {
    case 'expense':
    case 'debt_out':
      return 'out';
    case 'income':
    case 'debt_in':
      return 'in';
    case 'debt_charge': {
      const kind = spendingKind(tx, lookups);
      return kind === 'expense' ? 'out' : kind === 'income' ? 'in' : 'none';
    }
    case 'transfer':
    case 'debt_opening': // no money moved: what was owed before the app
      return 'none';
    default:
      return tx.amountMinor < 0 ? 'out' : 'in';
  }
}

/** The other side of a debt: the counterparty's name, or the two members of an internal pair. */
export function debtPartyName(debt: Debt | undefined, lookups: Pick<Lookups, 'counterparty' | 'member'>): string {
  if (!debt) return '…';
  if (debt.kind === 'external') return lookups.counterparty(debt.counterpartyId)?.name ?? '…';
  return `${lookups.member(debt.memberAId)?.displayName ?? '…'} ↔ ${lookups.member(debt.memberBId)?.displayName ?? '…'}`;
}

function indexById<T extends { id: number }>(items: readonly T[]) {
  const map = new Map<number, T>();
  for (const item of items) map.set(item.id, item);
  return (id: number | null | undefined) => (id === null || id === undefined ? undefined : map.get(id));
}

/** Accounts, categories, members, debts and counterparties of the current household, with id lookups. */
export function useLookups(): Lookups {
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const readable = current.can('ledger.read');
  const accounts = useAccounts(hid);
  const categories = useCategories(hid);
  const debts = useDebts(hid, 'all', readable);
  const counterparties = useCounterparties(hid, readable);
  const { members, isPending: membersPending } = useMembers();
  const { t } = useT();
  return useMemo(() => {
    const a = accounts.data ?? [];
    // "Sirli xarajat" is named from the dictionary, like any other text of the app.
    const c = (categories.data ?? []).map((x) => (x.systemKey === SECRET_KEY ? { ...x, name: t('secret.title') } : x));
    return {
      accounts: a,
      categories: c,
      members,
      debts: debts.data ?? [],
      account: indexById(a),
      category: indexById(c),
      member: indexById(members),
      debt: indexById(debts.data ?? []),
      counterparty: indexById(counterparties.data ?? []),
      debtsPending: readable && debts.isPending,
      isPending: accounts.isPending || categories.isPending || membersPending,
      error: accounts.error ?? categories.error ?? null,
    };
  }, [accounts.data, categories.data, members, debts.data, counterparties.data, readable, debts.isPending, accounts.isPending, categories.isPending, membersPending, accounts.error, categories.error, t]);
}
