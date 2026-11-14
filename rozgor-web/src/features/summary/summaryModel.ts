import type { Category, CategoryKind, Summary } from '../../api/types';
import { toMinor } from '../../lib/money';

/** One contributor to a rolled-up parent row: the parent's own spending or one subcategory. */
export interface SharePart {
  categoryId: number;
  /** True for the parent category's own transactions (not a subcategory). */
  own: boolean;
  amount: bigint;
  count: number;
}

export interface ShareRow {
  key: string;
  /** Top-level category: tapping it opens History filtered by it, which includes its subcategories. */
  categoryId: number;
  /** Parent's own spending plus all its subcategories, exact (BigInt) within one currency. */
  amount: bigint;
  count: number;
  /** Whole percent of the currency total, rounded half up; computed with integers. */
  percent: number;
  /** Bar width 0–100 relative to the currency total (same as percent, but never 0 for a non-zero row). */
  width: number;
  /** Breakdown, largest first; empty when the parent has no subcategory spending in this currency. */
  parts: SharePart[];
}

export interface CurrencyBlock {
  currency: string;
  total: bigint;
  rows: ShareRow[];
}

/** Integer percentage: round(part * 100 / total), no floats. */
export function percentOf(part: bigint, total: bigint): number {
  if (total <= 0n) return 0;
  return Number((part * 200n + total) / (2n * total));
}

const desc = <T extends { amount: bigint }>(a: T, b: T) => (b.amount > a.amount ? 1 : b.amount < a.amount ? -1 : 0);

/**
 * byCategory rows of one kind, split per currency (never mixed). The server reports each subcategory
 * on its own line; here they are rolled up into their top-level parent, so the number shown equals
 * the History list the row opens (History's category filter includes subcategories). Ranked by the
 * rolled-up amount, with shares of that currency's total.
 */
export function categoryBlocks(
  summary: Summary,
  kind: CategoryKind,
  categories: readonly Pick<Category, 'id' | 'parentId'>[] = [],
): CurrencyBlock[] {
  const parentOf = new Map<number, number | null>();
  for (const c of categories) parentOf.set(c.id, c.parentId);
  const topOf = (id: number) => parentOf.get(id) ?? id;

  const byCurrency = new Map<string, Map<number, SharePart[]>>();
  for (const row of summary.byCategory) {
    if (row.kind !== kind) continue;
    const groups = byCurrency.get(row.currency) ?? new Map<number, SharePart[]>();
    byCurrency.set(row.currency, groups);
    const top = topOf(row.categoryId);
    const parts = groups.get(top) ?? [];
    groups.set(top, parts);
    parts.push({ categoryId: row.categoryId, own: row.categoryId === top, amount: toMinor(row.amountMinor) ?? 0n, count: row.count });
  }

  return [...byCurrency].map(([currency, groups]) => {
    const rolled = [...groups].map(([categoryId, parts]) => ({
      categoryId,
      parts,
      amount: parts.reduce((sum, p) => sum + p.amount, 0n),
      count: parts.reduce((sum, p) => sum + p.count, 0),
    }));
    const total = rolled.reduce((sum, r) => sum + r.amount, 0n);
    const rows = rolled.sort(desc).map((r) => {
      const percent = percentOf(r.amount, total);
      return {
        key: `${currency}:${r.categoryId}`,
        categoryId: r.categoryId,
        amount: r.amount,
        count: r.count,
        percent,
        width: r.amount > 0n ? Math.max(percent, 1) : 0,
        parts: r.parts.some((p) => !p.own) ? [...r.parts].sort(desc) : [],
      };
    });
    return { currency, total, rows };
  });
}

export interface MemberRow {
  memberId: number;
  expense: bigint;
  income: bigint;
  percent: number;
}

/** Who spent how much, per currency, ranked by expense. */
export function memberBlocks(summary: Summary): { currency: string; total: bigint; rows: MemberRow[] }[] {
  const byCurrency = new Map<string, Summary['byMember']>();
  for (const row of summary.byMember) {
    const list = byCurrency.get(row.currency) ?? [];
    list.push(row);
    byCurrency.set(row.currency, list);
  }
  return [...byCurrency].map(([currency, list]) => {
    const total = list.reduce((sum, r) => sum + (toMinor(r.expenseMinor) ?? 0n), 0n);
    const rows = list
      .map((r) => ({
        memberId: r.memberId,
        expense: toMinor(r.expenseMinor) ?? 0n,
        income: toMinor(r.incomeMinor) ?? 0n,
        percent: percentOf(toMinor(r.expenseMinor) ?? 0n, total),
      }))
      .sort((a, b) => (b.expense > a.expense ? 1 : b.expense < a.expense ? -1 : 0));
    return { currency, total, rows };
  });
}
