/**
 * «Tez yozish»: the new-expense form's buttons for the member's most frequent "category + account"
 * pairs (contract: listFrequentExpenses). A tap fills both; the user types only the amount. Pure
 * functions — the strip (QuickEntryStrip.tsx) only renders what these return.
 *
 * The server already leaves out archived categories and accounts, but the lists it is compared with
 * may be newer (or older) than its answer: every pair is checked again against the form's own
 * lookups, so a button never fills something the form would refuse.
 */
import type { Account, Category, FrequentExpense } from '../../api/types';
import type { Lookups } from './lookups';

/** The contract's maximum: the strip never grows beyond one short row. */
export const QUICK_MAX = 6;

export interface QuickItem {
  categoryId: number;
  accountId: number;
  icon: Category['icon'];
  /** The category's name; a subcategory whose name another category shares also names its parent. */
  category: string;
  /** The account's name; when another account has the same name, also whose it is. */
  account: string;
}

type QuickLookups = Pick<Lookups, 'accounts' | 'categories' | 'account' | 'category' | 'member'>;

/**
 * The strip belongs to a new, plain expense only: never when editing, never on a draft from a bank
 * message or a receipt, never on a payment opened from a utility service (its category is the
 * service's). The type is checked separately: switching to expense shows it, switching away hides it.
 */
export function quickEntryOffered(form: { editing: boolean; prefilled: boolean; linkedServiceId: number | null | undefined }): boolean {
  return !form.editing && !form.prefilled && (form.linkedServiceId ?? null) === null;
}

const sameName = (a: string, b: string) => a.trim().toLocaleLowerCase() === b.trim().toLocaleLowerCase();

/** An expense category the form's category grid offers: active, not "Sirli xarajat", its parent active too. */
export function quickCategoryUsable(category: Category | undefined, lookups: Pick<Lookups, 'category'>): category is Category {
  if (!category || category.archived || category.kind !== 'expense' || category.systemKey === 'secret') return false;
  if (category.parentId === null) return true;
  const parent = lookups.category(category.parentId);
  return !!parent && !parent.archived && parent.kind === 'expense';
}

/** An account the form's account chips offer: visible to the member (in the list) and not archived. */
export function quickAccountUsable(account: Account | undefined): account is Account {
  return !!account && !account.archived;
}

function categoryLabel(category: Category, lookups: QuickLookups): string {
  const parent = lookups.category(category.parentId);
  if (!parent) return category.name;
  const shared = lookups.categories.some(
    (c) => c.id !== category.id && c.kind === 'expense' && !c.archived && sameName(c.name, category.name),
  );
  return shared ? `${parent.name} · ${category.name}` : category.name;
}

function accountLabel(account: Account, lookups: QuickLookups): string {
  // Every member's wallet is "Naqd pul": the owner tells them apart (a shared account has none).
  const shared = lookups.accounts.some((a) => a.id !== account.id && !a.archived && sameName(a.name, account.name));
  const owner = shared ? lookups.member(account.ownerMemberId)?.displayName : undefined;
  return owner ? `${account.name} · ${owner}` : account.name;
}

/** The server's pairs that the form can use, in the server's order, at most six. */
export function quickEntryItems(frequent: readonly FrequentExpense[], lookups: QuickLookups): QuickItem[] {
  const seen = new Set<string>();
  const out: QuickItem[] = [];
  for (const pair of frequent) {
    if (out.length >= QUICK_MAX) break;
    const key = `${pair.categoryId}:${pair.accountId}`;
    if (seen.has(key)) continue;
    const category = lookups.category(pair.categoryId);
    const account = lookups.account(pair.accountId);
    if (!quickCategoryUsable(category, lookups) || !quickAccountUsable(account)) continue;
    seen.add(key);
    out.push({
      categoryId: category.id,
      accountId: account.id,
      icon: category.icon,
      category: categoryLabel(category, lookups),
      account: accountLabel(account, lookups),
    });
  }
  return out;
}

/** The button whose pair the form holds right now is shown pressed. */
export function quickItemPressed(item: Pick<QuickItem, 'categoryId' | 'accountId'>, state: { categoryId: number | null; accountId: number | null }): boolean {
  return item.categoryId === state.categoryId && item.accountId === state.accountId;
}
