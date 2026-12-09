/**
 * "Bank koʻchirmasi": what a new statement row becomes — an expense or income in a category, or a
 * transfer between the statement's account and another account of the household (a card-to-card move,
 * a cash withdrawal: money that stays in the household is neither spent nor earned). Pure.
 *
 *   transfer   only with an account that is active, not the statement's own and in its currency: a
 *              statement gives one amount, so a move between currencies (two amounts) stays manual.
 *              One predicate (`isTransferPartner`) decides it for the planner and the picker alike.
 *   choices    the picker's list for one direction: the transfer options first, then the categories.
 *              An item's `value` is its position in the list — a category and an account may share an
 *              id — and the target stands at the same position in `targets`.
 */
import type { Account } from '../../../../api/types';
import type { ChoiceItem } from '../../ui/choices';

export type Target = { kind: 'category'; id: number } | { kind: 'transfer'; accountId: number };

export const categoryTarget = (id: number): Target => ({ kind: 'category', id });
export const transferTarget = (accountId: number): Target => ({ kind: 'transfer', accountId });

export function sameTarget(a: Target | null | undefined, b: Target | null | undefined): boolean {
  if (!a || !b) return !a && !b;
  if (a.kind === 'category') return b.kind === 'category' && a.id === b.id;
  return b.kind === 'transfer' && a.accountId === b.accountId;
}

/** May a row of the statement's account be a transfer with `candidate`? */
export function isTransferPartner(candidate: Account | undefined, statement: Pick<Account, 'id' | 'currency'>): candidate is Account {
  return !!candidate && !candidate.archived && candidate.id !== statement.id && candidate.currency === statement.currency;
}

/** The accounts a row may be a transfer with, in the workbench's order (`sortOrder`, then id). */
export function transferPartners(accounts: readonly Account[], statement: Pick<Account, 'id' | 'currency'>): Account[] {
  return accounts.filter((a) => isTransferPartner(a, statement)).sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id);
}

export interface TargetChoices {
  items: ChoiceItem[];
  /** The target of each item, by position. */
  targets: Target[];
}

/**
 * The picker's list for one direction. `transfers` come labelled for that direction; `categories` are
 * the workbench's category items (their value is the category id). Headings only when both groups are
 * there: without a transfer the list is the plain category list it always was.
 */
export function targetChoices(
  transfers: readonly { accountId: number; label: string }[],
  categories: readonly ChoiceItem[],
  groups: { transfer: string; category: string },
): TargetChoices {
  const items: ChoiceItem[] = [];
  const targets: Target[] = [];
  for (const t of transfers) {
    items.push({ value: items.length, label: t.label, group: groups.transfer });
    targets.push(transferTarget(t.accountId));
  }
  const heading = transfers.length > 0 ? { group: groups.category } : {};
  for (const c of categories) {
    items.push({ ...c, value: items.length, ...heading });
    targets.push(categoryTarget(c.value));
  }
  return { items, targets };
}

/** The item standing for a target (null: none, or not in the list). */
export function choiceOf(choices: TargetChoices, target: Target | null): number | null {
  if (!target) return null;
  const at = choices.targets.findIndex((t) => sameTarget(t, target));
  return at < 0 ? null : at;
}
