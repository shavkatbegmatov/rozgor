/**
 * Client-side filtering and search over the loaded rows (all of them are in memory; 20 000 at most).
 * Filters combine with AND; the values inside one filter with OR. Search splits the query into words,
 * every word must occur in the row's text (note, category and its parent, accounts, member, the
 * amount's digits), case and apostrophe spelling ignored. Rows show their current (draft) values.
 * A tool may pin the grid to a set of rows (a duplicate group, a reconciliation interval). Rows created
 * in the draft are always shown (they are being filled in), except outside a pinned set.
 */
import type { Account, Category, Member, Transaction, TransactionBalanceStatus, TransactionType } from '../../../api/types';
import { parseAmount } from '../../../lib/amount';
import { currencyInfo } from '../../../lib/money';
import { BALANCE_STATUSES, balanceFacet, hasNegativeDebitBalance } from './balances';
import type { GridRow } from './draft';
import { markFacet, type MarkFacet } from './marks';
import { isFeeRow } from './rules';
import type { RowKey } from './types';

export type Source = Transaction['source'];
export type LinkKind = 'debt' | 'utility' | 'receipt' | 'recurring' | 'pending' | 'secret' | 'fee';
export const LINK_KINDS: readonly LinkKind[] = ['debt', 'utility', 'receipt', 'recurring', 'pending', 'secret', 'fee'];
export const SOURCES: readonly Source[] = ['app', 'bot', 'system'];
export const TYPES: readonly TransactionType[] = [
  'expense',
  'income',
  'transfer',
  'debt_out',
  'debt_in',
  'debt_charge',
  'debt_opening',
  'opening',
  'adjustment',
];

export type NoteFilter = 'any' | 'with' | 'without';

export interface Filters {
  types: TransactionType[];
  /** The row's account or the transfer's destination. */
  accounts: number[];
  /** A parent includes its children. */
  categories: number[];
  members: number[];
  /** Typed amounts (major units), compared with the row's amount in its own currency. */
  amountMin: string;
  amountMax: string;
  sources: Source[];
  changedOnly: boolean;
  /** Any touched non-overdraft (`!allowNegative`) account has balance < 0 after this row. */
  negativeOnly: boolean;
  note: NoteFilter;
  /** Any of. */
  links: LinkKind[];
  /** Reconciliation marks as the server has them (any of). */
  marks: MarkFacet[];
  /** Post-operation balance statuses (any of). */
  balanceStatuses: TransactionBalanceStatus[];
  search: string;
  /** Only these rows (set by a tool, with the words that say which). */
  pinned: { label: string; keys: readonly RowKey[] } | null;
}

export const EMPTY_FILTERS: Filters = {
  types: [],
  accounts: [],
  categories: [],
  members: [],
  amountMin: '',
  amountMax: '',
  sources: [],
  changedOnly: false,
  negativeOnly: false,
  note: 'any',
  links: [],
  marks: [],
  balanceStatuses: [],
  search: '',
  pinned: null,
};

/** Filters set in the rail (search is counted apart). */
export function activeFilterCount(f: Filters): number {
  return (
    (f.types.length > 0 ? 1 : 0) +
    (f.accounts.length > 0 ? 1 : 0) +
    (f.categories.length > 0 ? 1 : 0) +
    (f.members.length > 0 ? 1 : 0) +
    (f.amountMin.trim() || f.amountMax.trim() ? 1 : 0) +
    (f.sources.length > 0 ? 1 : 0) +
    (f.changedOnly ? 1 : 0) +
    (f.negativeOnly ? 1 : 0) +
    (f.note !== 'any' ? 1 : 0) +
    (f.links.length > 0 ? 1 : 0) +
    (f.marks.length > 0 ? 1 : 0) +
    (f.balanceStatuses.length > 0 ? 1 : 0) +
    (f.pinned ? 1 : 0)
  );
}

export interface QueryContext {
  account: (id: number | null | undefined) => Account | undefined;
  category: (id: number | null | undefined) => Category | undefined;
  member: (id: number | null | undefined) => Member | undefined;
}

export function linkKinds(tx: Transaction): LinkKind[] {
  const out: LinkKind[] = [];
  if (tx.debtId !== null) out.push('debt');
  if (tx.utilityServiceId !== null) out.push('utility');
  if (tx.receiptRef !== null) out.push('receipt');
  if (tx.recurringRuleId !== null) out.push('recurring');
  if (tx.confirmStatus === 'pending') out.push('pending');
  if (tx.secret) out.push('secret');
  if (isFeeRow(tx)) out.push('fee');
  return out;
}

/** A row the draft touches: changed, staged for deletion, new, or a fee going with its transfer. */
export const isTouched = (row: GridRow) => row.entry !== null || row.changed.size > 0 || row.cascade;

// ── Search ──────────────────────────────────────────────────────────────────

const APOSTROPHES = /[ʻʼ‘’`ʹ]/g;

/** Lower case, one apostrophe, digit groups joined ("150 000" → "150000"). */
export function normalizeText(text: string): string {
  return text
    .toLowerCase()
    .replace(APOSTROPHES, "'")
    .replace(/(\d)\s(?=\d)/g, '$1'); // \s covers the no-break and thin spaces of formatted numbers
}

export function searchTokens(query: string): string[] {
  return normalizeText(query).split(/\s+/).filter(Boolean);
}

/** The amount as searchable digits: "150000" and, with a fraction, "150000,5" / "150000.50". */
function amountText(minor: number | null, currency: string | null): string {
  if (minor === null) return '';
  const { exponent } = currencyInfo(currency ?? '');
  const abs = Math.abs(minor);
  const scale = 10 ** exponent;
  const fraction = abs % scale;
  const major = (abs - fraction) / scale;
  if (exponent === 0 || fraction === 0) return String(major);
  const f = String(fraction).padStart(exponent, '0');
  return `${major},${f} ${major}.${f}`;
}

/**
 * Text of a row for search, cached by the row's transaction object (a row that did not change keeps
 * its object, so typing in the search box never rebuilds the index). Create a new index when names
 * (accounts, categories, members) change.
 */
export function createSearchIndex(ctx: QueryContext): (tx: Transaction) => string {
  const cache = new WeakMap<Transaction, string>();
  return (tx) => {
    let text = cache.get(tx);
    if (text === undefined) {
      const category = ctx.category(tx.categoryId);
      const parent = ctx.category(category?.parentId);
      text = normalizeText(
        [
          tx.note,
          category?.name,
          parent?.name,
          ctx.account(tx.accountId)?.name,
          ctx.account(tx.toAccountId)?.name,
          ctx.member(tx.memberId)?.displayName,
          amountText(tx.amountMinor, tx.currency),
          amountText(tx.toAmountMinor, tx.toCurrency),
        ]
          .filter(Boolean)
          .join('\n'),
      );
      cache.set(tx, text);
    }
    return text;
  };
}

// ── Filtering ───────────────────────────────────────────────────────────────

type Predicate = (row: GridRow) => boolean;

/** Selected categories with the children of selected parents. */
export function expandCategories(selected: readonly number[], categories: readonly Category[]): Set<number> {
  const set = new Set(selected);
  for (const c of categories) if (c.parentId !== null && set.has(c.parentId)) set.add(c.id);
  return set;
}

function amountBound(text: string): ((currency: string) => bigint | null) | null {
  if (!text.trim()) return null;
  const memo = new Map<string, bigint | null>();
  return (currency) => {
    if (!memo.has(currency)) {
      const parsed = parseAmount(text, currency);
      memo.set(currency, parsed.ok ? parsed.minor : null);
    }
    return memo.get(currency) ?? null;
  };
}

/** One predicate for the whole filter set (null: everything passes). */
export function compileFilters(
  f: Filters,
  categories: readonly Category[],
  index: (tx: Transaction) => string,
  accounts: readonly Account[] = [],
): Predicate | null {
  const checks: Predicate[] = [];
  if (f.types.length > 0) {
    const set = new Set(f.types);
    checks.push((r) => set.has(r.tx.type));
  }
  if (f.accounts.length > 0) {
    const set = new Set(f.accounts);
    checks.push((r) => (r.tx.accountId !== null && set.has(r.tx.accountId)) || (r.tx.toAccountId !== null && set.has(r.tx.toAccountId)));
  }
  if (f.categories.length > 0) {
    const set = expandCategories(f.categories, categories);
    checks.push((r) => r.tx.categoryId !== null && set.has(r.tx.categoryId));
  }
  if (f.members.length > 0) {
    const set = new Set(f.members);
    checks.push((r) => r.tx.memberId !== null && set.has(r.tx.memberId));
  }
  const min = amountBound(f.amountMin);
  const max = amountBound(f.amountMax);
  if (min || max) {
    checks.push((r) => {
      const amount = BigInt(Math.abs(r.tx.amountMinor));
      const lo = min?.(r.tx.currency);
      const hi = max?.(r.tx.currency);
      return (lo === null || lo === undefined || amount >= lo) && (hi === null || hi === undefined || amount <= hi);
    });
  }
  if (f.sources.length > 0) {
    const set = new Set(f.sources);
    checks.push((r) => set.has(r.tx.source));
  }
  if (f.changedOnly) checks.push(isTouched);
  if (f.negativeOnly) {
    const byId = new Map(accounts.map((a) => [a.id, a] as const));
    checks.push((r) => hasNegativeDebitBalance(r, (id) => byId.get(id)));
  }
  if (f.note !== 'any') {
    const wanted = f.note === 'with';
    checks.push((r) => (r.tx.note.trim() !== '') === wanted);
  }
  if (f.links.length > 0) {
    const set = new Set(f.links);
    checks.push((r) => linkKinds(r.tx).some((k) => set.has(k)));
  }
  if (f.marks.length > 0) {
    const set = new Set(f.marks);
    checks.push((r) => set.has(markFacet(r)));
  }
  if (f.balanceStatuses.length > 0) {
    const set = new Set(f.balanceStatuses);
    checks.push((r) => set.has(balanceFacet(r)));
  }
  const tokens = searchTokens(f.search);
  if (tokens.length > 0) {
    checks.push((r) => {
      const text = index(r.tx);
      return tokens.every((t) => text.includes(t));
    });
  }
  const pinned = f.pinned ? new Set(f.pinned.keys) : null;
  if (checks.length === 0 && !pinned) return null;
  return (row) => (pinned ? pinned.has(row.key) : true) && (row.isNew || checks.every((check) => check(row)));
}

export function applyFilters(rows: readonly GridRow[], predicate: Predicate | null): readonly GridRow[] {
  return predicate ? rows.filter(predicate) : rows;
}

export interface Facets {
  types: Map<TransactionType, number>;
  accounts: Map<number, number>;
  categories: Map<number, number>;
  members: Map<number, number>;
  sources: Map<Source, number>;
  links: Map<LinkKind, number>;
  marks: Map<MarkFacet, number>;
  balanceStatuses: Map<TransactionBalanceStatus, number>;
  touched: number;
  negativeBalance: number;
}

const bump = <K>(map: Map<K, number>, key: K) => map.set(key, (map.get(key) ?? 0) + 1);

/** How many loaded rows carry each value (counted over all rows, not the filtered ones). */
export function facetCounts(rows: readonly GridRow[], accounts: readonly Account[] = []): Facets {
  const byId = new Map(accounts.map((a) => [a.id, a] as const));
  const f: Facets = { types: new Map(), accounts: new Map(), categories: new Map(), members: new Map(), sources: new Map(), links: new Map(), marks: new Map(), balanceStatuses: new Map(), touched: 0, negativeBalance: 0 };
  for (const row of rows) {
    const tx = row.tx;
    bump(f.types, tx.type);
    if (tx.accountId !== null) bump(f.accounts, tx.accountId);
    if (tx.toAccountId !== null && tx.toAccountId !== tx.accountId) bump(f.accounts, tx.toAccountId);
    if (tx.categoryId !== null) bump(f.categories, tx.categoryId);
    if (tx.memberId !== null) bump(f.members, tx.memberId);
    bump(f.sources, tx.source);
    for (const k of linkKinds(tx)) bump(f.links, k);
    if (!row.isNew) bump(f.marks, markFacet(row));
    bump(f.balanceStatuses, balanceFacet(row));
    if (isTouched(row)) f.touched++;
    if (hasNegativeDebitBalance(row, (id) => byId.get(id))) f.negativeBalance++;
  }
  return f;
}
export { BALANCE_STATUSES };
