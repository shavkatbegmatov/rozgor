import { describe, expect, it } from 'vitest';
import type { Summary } from '../../api/types';
import { categoryBlocks, memberBlocks, percentOf } from './summaryModel';

describe('summary model', () => {
  it('percentOf rounds half up with integers only', () => {
    expect(percentOf(1n, 3n)).toBe(33);
    expect(percentOf(2n, 3n)).toBe(67);
    expect(percentOf(1n, 200n)).toBe(1); // 0.5 → 1
    expect(percentOf(1n, 201n)).toBe(0);
    expect(percentOf(5n, 0n)).toBe(0);
  });

  const summary: Summary = {
    totals: [],
    byCategory: [
      { categoryId: 1, kind: 'expense', currency: 'UZS', amountMinor: 300, count: 3 },
      { categoryId: 2, kind: 'expense', currency: 'UZS', amountMinor: 700, count: 1 },
      { categoryId: 1, kind: 'expense', currency: 'USD', amountMinor: 50, count: 1 },
      { categoryId: 9, kind: 'income', currency: 'UZS', amountMinor: 5000, count: 1 },
    ],
    byMember: [
      { memberId: 1, currency: 'UZS', expenseMinor: 250, incomeMinor: 0 },
      { memberId: 2, currency: 'UZS', expenseMinor: 750, incomeMinor: 5000 },
    ],
  };

  it('ranks categories per currency without mixing currencies', () => {
    const blocks = categoryBlocks(summary, 'expense');
    expect(blocks.map((b) => [b.currency, b.total])).toEqual([
      ['UZS', 1000n],
      ['USD', 50n],
    ]);
    expect(blocks[0]!.rows.map((r) => [r.categoryId, r.percent])).toEqual([
      [2, 70],
      [1, 30],
    ]);
    expect(categoryBlocks(summary, 'income')[0]!.rows[0]!.percent).toBe(100);
  });

  it('rolls subcategories up into their parent, exactly and per currency, with a breakdown', () => {
    // 10 = Oziq-ovqat (parent), 11 / 12 its subcategories, 20 = Transport (no children).
    const categories = [
      { id: 10, parentId: null },
      { id: 11, parentId: 10 },
      { id: 12, parentId: 10 },
      { id: 20, parentId: null },
    ];
    const big = Number.MAX_SAFE_INTEGER; // the BigInt sum below is past the safe range: must stay exact
    const rolled: Summary = {
      totals: [],
      byCategory: [
        { categoryId: 20, kind: 'expense', currency: 'UZS', amountMinor: 900, count: 2 },
        { categoryId: 11, kind: 'expense', currency: 'UZS', amountMinor: 500, count: 1 },
        { categoryId: 10, kind: 'expense', currency: 'UZS', amountMinor: 100, count: 1 },
        { categoryId: 12, kind: 'expense', currency: 'UZS', amountMinor: 400, count: 4 },
        { categoryId: 11, kind: 'expense', currency: 'USD', amountMinor: big, count: 1 },
        { categoryId: 12, kind: 'expense', currency: 'USD', amountMinor: big, count: 1 },
      ],
      byMember: [],
    };
    const [uzs, usd] = categoryBlocks(rolled, 'expense', categories);
    expect(uzs!.total).toBe(1900n);
    expect(uzs!.rows.map((r) => [r.categoryId, r.amount, r.count, r.percent])).toEqual([
      [10, 1000n, 6, 53],
      [20, 900n, 2, 47],
    ]);
    expect(uzs!.rows[0]!.parts.map((p) => [p.categoryId, p.own, p.amount])).toEqual([
      [11, false, 500n],
      [12, false, 400n],
      [10, true, 100n],
    ]);
    expect(uzs!.rows[1]!.parts).toEqual([]);
    expect(usd!.rows).toHaveLength(1);
    expect(usd!.rows[0]!.amount).toBe(2n * BigInt(big));
  });

  it('ranks members by expense', () => {
    const [block] = memberBlocks(summary);
    expect(block!.rows.map((r) => [r.memberId, r.percent])).toEqual([
      [2, 75],
      [1, 25],
    ]);
  });
});
