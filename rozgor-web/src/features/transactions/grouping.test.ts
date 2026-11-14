import { describe, expect, it } from 'vitest';
import type { Transaction } from '../../api/types';
import { groupByDay } from './grouping';
import { hasFilters, historyFiltersToParams, parseHistoryFilters, toApiFilters } from './historyFilters';

let nextId = 1;
const tx = (occurredAt: string, type: Transaction['type'], amountMinor: number, currency = 'UZS'): Transaction => ({
  id: nextId++,
  type,
  occurredAt,
  amountMinor,
  currency,
  accountId: 1,
  toAccountId: type === 'transfer' ? 2 : null,
  toAmountMinor: type === 'transfer' ? amountMinor : null,
  toCurrency: type === 'transfer' ? currency : null,
  categoryId: null,
  memberId: 1,
  note: '',
  source: 'app',
  createdBy: 1,
  createdAt: occurredAt,
  updatedAt: occurredAt,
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
