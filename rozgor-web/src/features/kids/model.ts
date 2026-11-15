/**
 * Children's mode (phase 6) — pure helpers, unit-tested without rendering. The server shows a child
 * only their own wallet (contract: "Bolalar rejimi"); these never widen that, they only arrange it.
 */
import type { Account, Category, CategoryKind, Goal, Member, Transaction } from '../../api/types';
import { currencyInfo, formatMoney, sumByCurrency } from '../../lib/money';
import { goalMissing } from '../planning/goalModel';

/** The member's own active accounts: the wallet (cash first, then by the household's order). */
export function walletOf(accounts: readonly Account[], memberId: number): Account[] {
  return accounts
    .filter((a) => a.ownerMemberId === memberId && !a.archived)
    .sort((a, b) => (a.type === 'cash' ? 0 : 1) - (b.type === 'cash' ? 0 : 1) || a.sortOrder - b.sortOrder || a.id - b.id);
}

export function walletTotals(wallet: readonly Account[]): Map<string, bigint> {
  return sumByCurrency(wallet, (a) => a.currency, (a) => a.balanceMinor);
}

/** Active goals on the member's own accounts; not yet reached first. */
export function walletGoals(goals: readonly Goal[], wallet: readonly Account[]): Goal[] {
  const own = new Set(wallet.map((a) => a.id));
  return goals.filter((g) => !g.archived && own.has(g.accountId)).sort((a, b) => Number(a.achieved) - Number(b.achieved) || a.id - b.id);
}

/** Which way money went for the child's wallet: in, out, or between their own accounts. */
export function walletDirection(tx: Transaction, own: ReadonlySet<number>): 'in' | 'out' | 'none' {
  const from = tx.accountId !== null && own.has(tx.accountId);
  const to = tx.toAccountId !== null && own.has(tx.toAccountId);
  switch (tx.type) {
    case 'expense':
    case 'debt_out':
      return 'out';
    case 'income':
    case 'debt_in':
      return 'in';
    case 'transfer':
      return from && to ? 'none' : to ? 'in' : 'out';
    default:
      return tx.amountMinor < 0 ? 'out' : 'in';
  }
}

/** The amount that reached the child's wallet (a transfer in another currency arrives as toAmount). */
export function walletAmount(tx: Transaction, own: ReadonlySet<number>): { amountMinor: number; currency: string } {
  if (tx.type === 'transfer' && tx.toAccountId !== null && own.has(tx.toAccountId) && !(tx.accountId !== null && own.has(tx.accountId))) {
    return { amountMinor: tx.toAmountMinor ?? tx.amountMinor, currency: tx.toCurrency ?? tx.currency };
  }
  return { amountMinor: Math.abs(tx.amountMinor), currency: tx.currency };
}

/** Pocket money waiting for the child's "Oldim / Olmadim": a pending transfer into their wallet. */
export function awaitingMoney(items: readonly Transaction[], myMemberId: number): Transaction[] {
  return items.filter((tx) => tx.confirmStatus === 'pending' && tx.confirmMemberId === myMemberId);
}

/** "120 000" — the number alone, for "120 000 / 900 000 soʻm". */
export function amountOnly(minor: number | bigint, currency: string): string {
  const text = formatMoney(minor, currency);
  const suffix = String.fromCharCode(0x00a0) + currencyInfo(currency).symbol;
  return text.endsWith(suffix) ? text.slice(0, -suffix.length) : text;
}

export interface GoalLine {
  saved: string;
  target: string;
  left: string;
  achieved: boolean;
  percent: number;
}

/** A goal in numbers: saved (number only), target and what is left (with the currency). */
export function goalLine(goal: Pick<Goal, 'savedMinor' | 'targetMinor' | 'currency' | 'percent' | 'achieved'>): GoalLine {
  const missing = goalMissing(goal);
  return {
    saved: amountOnly(goal.savedMinor, goal.currency),
    target: formatMoney(goal.targetMinor, goal.currency),
    left: formatMoney(missing, goal.currency),
    achieved: goal.achieved || missing === 0n,
    percent: Math.max(0, Math.min(100, goal.percent)),
  };
}

/**
 * The few categories a child picks from first, by the household's system keys; the rest are behind
 * "Hammasi". Categories the household renamed keep their key, so this survives renames.
 */
const FRIENDLY: Record<CategoryKind, readonly string[]> = {
  expense: ['food', 'cafe', 'transport', 'fun', 'education', 'gifts', 'clothes', 'other'],
  income: ['gift_income', 'other_income'],
};
export const FRIENDLY_COUNT = 6;

export function friendlyCategories(categories: readonly Category[], kind: CategoryKind): Category[] {
  const top = categories.filter((c) => c.kind === kind && c.parentId === null && !c.archived);
  const keys = FRIENDLY[kind];
  const picked = keys.map((k) => top.find((c) => c.systemKey === k)).filter((c): c is Category => !!c);
  const rest = top.filter((c) => !picked.includes(c));
  return [...picked, ...rest].slice(0, FRIENDLY_COUNT);
}

/** Members of the household who are children (real or virtual). */
export function childMembers(members: readonly Member[]): Member[] {
  return members.filter((m) => m.role === 'child');
}

/** The child's main wallet: their cash account, else their first one. */
export function mainWallet(accounts: readonly Account[], memberId: number): Account | undefined {
  return walletOf(accounts, memberId)[0];
}

/** The child app's tab destinations (no back button there). */
const CHILD_ROOTS = ['/', '/history', '/goal', '/settings'];
export function isChildRoot(pathname: string): boolean {
  return CHILD_ROOTS.includes(pathname.replace(/\/+$/, '') || '/');
}

/** Icons a child picks for a goal (the contract's IconKey set). */
export const KID_GOAL_ICONS = ['gift', 'sport', 'phone', 'book', 'education', 'plane', 'party', 'coins'] as const;
