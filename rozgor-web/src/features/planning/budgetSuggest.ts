/**
 * «Tarixdan taklif»: monthly limits suggested from the three whole months before the current one
 * (contract: listBudgetSuggestions). The server suggests whether or not a budget is already set; these
 * pure functions decide what the Budgets screen offers, how it is named and drawn, and plan and run
 * «Tanlanganlarni qoʻyish» — BudgetsScreen only renders what they return.
 *
 * Every item is checked again against the screen's own data, so a row never offers what the budget
 * form could not save:
 * - no active budget with the same key (the category, or the overall limit, and the currency); an
 *   archived one does not count — the server takes a new budget beside it;
 * - a category item names an active, top-level expense category that is not "Sirli xarajat";
 * - the currency is one the form offers (the household's own, or an active account's);
 * - three months and a positive amount the API can carry.
 */
import { ApiError } from '../../api/errors';
import type { Account, Budget, BudgetInput, BudgetSuggestion, Category } from '../../api/types';
import { parseMonthKey, type YearMonth } from '../../lib/dates';
import type { Lookups } from '../transactions/lookups';

/** The alert level a new budget starts with: the form's default, and every budget set from the suggestions. */
export const DEFAULT_ALERT_PERCENT = 80;

export interface SuggestionRow {
  /** `UZS:12`, or `UZS:all` for the overall limit — unique within the list. */
  key: string;
  categoryId: number | null;
  currency: string;
  /** Null for the overall limit. */
  category: Category | null;
  /** The category's name (told apart from a same-named one); null for the overall limit. */
  name: string | null;
  /** The three months' spending, oldest first, as the budget would have shown it. */
  months: readonly [bigint, bigint, bigint];
  usual: bigint;
  suggested: bigint;
  /** `suggested` as the JSON number createBudget takes. */
  suggestedMinor: number;
}

type CategoryLookups = Pick<Lookups, 'category' | 'categories'>;

export function suggestionKey(s: { categoryId: number | null; currency: string }): string {
  return `${s.currency}:${s.categoryId ?? 'all'}`;
}

/** The currencies the budget form offers: the household's own, then every active account's. */
export function budgetCurrencies(baseCurrency: string, accounts: readonly Account[]): string[] {
  return [...new Set([baseCurrency, ...accounts.filter((a) => !a.archived).map((a) => a.currency)])];
}

/** A category a suggested budget may be set on: active, top-level, expense, not "Sirli xarajat". */
export function suggestableCategory(category: Category | undefined): category is Category {
  return !!category && category.kind === 'expense' && category.parentId === null && !category.archived && category.systemKey !== 'secret';
}

const sameName = (a: string, b: string) => a.trim().toLocaleLowerCase() === b.trim().toLocaleLowerCase();

/**
 * A top-level category's name; when another active top-level expense category has the same name, its
 * first subcategories tell them apart ("Boshqa (Kitoblar, Jurnallar)"). Without any, the icon does.
 */
export function suggestionName(category: Category, lookups: CategoryLookups): string {
  const twin = lookups.categories.some((c) => c.id !== category.id && suggestableCategory(c) && sameName(c.name, category.name));
  if (!twin) return category.name;
  const children = lookups.categories.filter((c) => c.parentId === category.id && !c.archived).map((c) => c.name);
  if (children.length === 0) return category.name;
  return `${category.name} (${children.slice(0, 2).join(', ')}${children.length > 2 ? ', …' : ''})`;
}

const minorOf = (v: unknown): bigint | null => (typeof v === 'number' && Number.isSafeInteger(v) && v >= 0 ? BigInt(v) : null);

/**
 * What the Budgets screen offers, in the server's order (currency A–Z, the overall limit first, then the
 * largest usual spending): `budgets` are the screen's budgets (archived ones are ignored here).
 */
export function offeredSuggestions(
  items: readonly BudgetSuggestion[],
  context: { budgets: readonly Budget[]; lookups: CategoryLookups; currencies: readonly string[] },
): SuggestionRow[] {
  const taken = new Set(context.budgets.filter((b) => !b.archived).map(suggestionKey));
  const out: SuggestionRow[] = [];
  for (const item of items) {
    const key = suggestionKey(item);
    if (taken.has(key) || !context.currencies.includes(item.currency)) continue;
    const months = item.monthsMinor.map(minorOf);
    const usual = minorOf(item.usualMinor);
    const suggested = minorOf(item.suggestedMinor);
    if (months.length !== 3 || months.some((m) => m === null) || usual === null || suggested === null || suggested < 1n) continue;
    let category: Category | null = null;
    if (item.categoryId !== null) {
      const found = context.lookups.category(item.categoryId);
      if (!suggestableCategory(found)) continue;
      category = found;
    }
    taken.add(key); // a repeated key is offered once
    out.push({
      key,
      categoryId: item.categoryId,
      currency: item.currency,
      category,
      name: category ? suggestionName(category, context.lookups) : null,
      months: months as unknown as [bigint, bigint, bigint],
      usual,
      suggested,
      suggestedMinor: item.suggestedMinor,
    });
  }
  return out;
}

/** The server's suggestion for the budget form's current choice (a category budget without a category has none). */
export function suggestionFor(
  items: readonly BudgetSuggestion[] | undefined,
  choice: { categoryId: number | null; currency: string },
): BudgetSuggestion | undefined {
  const key = suggestionKey(choice);
  return items?.find((s) => suggestionKey(s) === key && Number.isSafeInteger(s.suggestedMinor) && s.suggestedMinor > 0);
}

/** The three months the suggestions come from, oldest first; null if the server's list is unreadable. */
export function basisMonths(baselineMonths: readonly string[]): readonly [YearMonth, YearMonth, YearMonth] | null {
  const months = baselineMonths.map(parseMonthKey);
  if (months.length !== 3 || months.some((m) => m === null)) return null;
  return months as [YearMonth, YearMonth, YearMonth];
}

/**
 * The three months' bar heights, 0–100 of the tallest month. A month with any spending is at least a
 * sliver, so it never reads as an empty month.
 */
export function miniBars(months: readonly [bigint, bigint, bigint]): [number, number, number] {
  const max = months.reduce((m, v) => (v > m ? v : m), 0n);
  const bar = (v: bigint) => (v > 0n ? Math.max(8, Number((v * 100n) / max)) : 0);
  return [bar(months[0]), bar(months[1]), bar(months[2])];
}

/** The offered rows that are ticked: all of them, but the ones the user unticked. */
export function selectedRows(rows: readonly SuggestionRow[], unticked: ReadonlySet<string>): SuggestionRow[] {
  return rows.filter((r) => !unticked.has(r.key));
}

/** One createBudget body per ticked row, in the list's order. */
export function budgetBodies(rows: readonly SuggestionRow[]): BudgetInput[] {
  return rows.map((r) => ({ categoryId: r.categoryId, currency: r.currency, amountMinor: r.suggestedMinor, alertPercent: DEFAULT_ALERT_PERCENT }));
}

export interface BulkResult {
  created: number;
  /** Already set meanwhile (409 conflict): left as it is. */
  skipped: number;
  /** Why it stopped before the end (the household's budget limit, or any other error); null — it did not. */
  stopped: { error: unknown } | null;
}

/**
 * The keys of the rows a run dealt with — created, or found set already: the first `created + skipped`
 * of them, since a run goes in order and stops at the first other failure.
 */
export function dealtWith(rows: readonly SuggestionRow[], result: BulkResult): string[] {
  return rows.slice(0, result.created + result.skipped).map((r) => r.key);
}

/**
 * The keys dealt with that the server still offers: its lists are not back yet. A key it no longer
 * offers is forgotten, so the same key offered again later (its budget archived) is shown again.
 * Returns `dealt` itself when nothing is to be forgotten.
 */
export function stillOffered(dealt: ReadonlySet<string>, rows: readonly SuggestionRow[]): ReadonlySet<string> {
  const offered = new Set(rows.map((r) => r.key));
  const kept = [...dealt].filter((key) => offered.has(key));
  return kept.length === dealt.size ? dealt : new Set(kept);
}

/**
 * Creates the budgets one after another. A budget that appeared meanwhile (409 conflict) is skipped and
 * the rest go on; anything else — the household's limit (409 limit_reached) included — stops there.
 * What was created stays created. `onProgress` gets the number of budgets dealt with so far.
 */
export async function createInTurn(
  bodies: readonly BudgetInput[],
  create: (body: BudgetInput) => Promise<unknown>,
  onProgress?: (done: number) => void,
): Promise<BulkResult> {
  let created = 0;
  let skipped = 0;
  for (const [i, body] of bodies.entries()) {
    try {
      await create(body);
      created++;
    } catch (error) {
      if (!(error instanceof ApiError && error.status === 409 && error.code === 'conflict')) return { created, skipped, stopped: { error } };
      skipped++;
    }
    onProgress?.(i + 1);
  }
  return { created, skipped, stopped: null };
}
