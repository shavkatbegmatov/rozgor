import { describe, expect, it } from 'vitest';
import type { Transaction } from '../../api/types';
import { groupByDay } from './grouping';
import { hasFilters, historyFiltersToParams, parseHistoryFilters, toApiFilters } from './historyFilters';
import { makeTx } from '../../test/fixtures';

const tx = (occurredAt: string, type: Transaction['type'], amountMinor: number, currency = 'UZS'): Transaction =>
  makeTx({
    type,
    occurredAt,
    amountMinor,
    currency,
    toAccountId: type === 'transfer' ? 2 : null,
    toAmountMinor: type === 'transfer' ? amountMinor : null,
    toCurrency: type === 'transfer' ? currency : null,
  });

describe('groupByDay', () => {
  it('groups by the household day: 23:30 and 00:30 Tashkent land on different days', () => {
    const items = [
      tx('2026-11-14T19:30:00Z', 'expense', 1_000_000), // 15 Nov 00:30 Tashkent
      tx('2026-11-14T18:30:00Z', 'expense', 2_000_000), // 14 Nov 23:30 Tashkent
      tx('2026-11-14T05:00:00Z', 'income', 50_000_000), // 14 Nov 10:00
    ];
    const groups = groupByDay(items, 'Asia/Tashkent');
    expect(groups.map((g) => [g.day, g.items.length])).toEqual([
      ['2026-11-15', 1],
      ['2026-11-14', 2],
    ]);
    // In UTC all three are on the 14th.
    expect(groupByDay(items, 'UTC').map((g) => g.day)).toEqual(['2026-11-14']);
  });

  it('totals expense and income per currency, never mixing currencies or counting transfers', () => {
    const items = [
      tx('2026-11-14T10:00:00Z', 'expense', 1_500_000),
      tx('2026-11-14T09:00:00Z', 'expense', 4_500, 'USD'),
      tx('2026-11-14T08:00:00Z', 'expense', 500_000),
      tx('2026-11-14T07:00:00Z', 'transfer', 9_000_000),
      tx('2026-11-14T06:00:00Z', 'adjustment', -100_000),
      tx('2026-11-14T05:00:00Z', 'income', 2_000),
    ];
    const [group] = groupByDay(items, 'Asia/Tashkent');
    expect(Object.fromEntries(group!.totals.expense)).toEqual({ UZS: 2_000_000n, USD: 4_500n });
    expect(Object.fromEntries(group!.totals.income)).toEqual({ UZS: 2_000n });
  });

  it('debt movements are not spending; debt_charge counts under its category kind', () => {
    const items = [
      makeTx({ type: 'debt_out', amountMinor: 7_000_000, debtId: 1 }),
      makeTx({ type: 'debt_in', amountMinor: 3_000_000, debtId: 1 }),
      makeTx({ type: 'debt_charge', accountId: null, categoryId: 50, amountMinor: 400_000, debtId: 2 }),
      makeTx({ type: 'debt_charge', accountId: null, categoryId: 60, amountMinor: 90_000, debtId: 2 }),
    ];
    const kinds: Record<number, 'expense' | 'income'> = { 50: 'expense', 60: 'income' };
    const [group] = groupByDay(items, 'Asia/Tashkent', (id) => (id === null ? undefined : kinds[id]));
    expect(Object.fromEntries(group!.totals.expense)).toEqual({ UZS: 400_000n });
    expect(Object.fromEntries(group!.totals.income)).toEqual({ UZS: 90_000n });
    // Without a category lookup nothing is guessed.
    const [bare] = groupByDay(items, 'Asia/Tashkent');
    expect(bare!.totals.expense.size + bare!.totals.income.size).toBe(0);
  });
});

describe('history filters in the URL', () => {
  it('parses known params and ignores junk', () => {
    const params = new URLSearchParams('type=expense&account=5&category=x&member=-1&month=2026-11&q=%20non%20&extra=1');
    expect(parseHistoryFilters(params)).toEqual({ type: 'expense', accountId: 5, month: { year: 2026, month: 11 }, q: 'non' });
    expect(parseHistoryFilters(new URLSearchParams('type=bogus&month=2026-13'))).toEqual({});
  });

  it('round-trips and turns the month into zone bounds for the API', () => {
    const filters = { type: 'income' as const, categoryId: 9, memberId: 2, month: { year: 2026, month: 11 } };
    expect(parseHistoryFilters(historyFiltersToParams(filters))).toEqual(filters);
    expect(toApiFilters(filters, 'Asia/Tashkent')).toEqual({
      type: 'income',
      categoryId: 9,
      memberId: 2,
      from: '2026-10-31T19:00:00.000Z',
      to: '2026-11-30T19:00:00.000Z',
    });
    expect(hasFilters({})).toBe(false);
  });
});
