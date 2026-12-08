import { describe, expect, it } from 'vitest';
import type { AccountCheckpoint } from '../../../api/types';
import { amountStats, arrange, flowTotals, resortRows, sortRows, toggleSort, withCheckpoints, type ArrangeContext, type SortCache, type SortKey, type ViewItem } from './arrange';
import { buildToggleDelete } from './draft';
import { apply, gridRows, loaded, queryContext, rulesContext, tx } from './testkit';
import { serverKey as k } from './types';

const ctx: ArrangeContext = {
  ...queryContext,
  timezone: 'Asia/Tashkent',
  collator: new Intl.Collator('uz', { sensitivity: 'base', numeric: true }),
  typeLabel: (t) => t,
  sourceLabel: (s) => s,
};

// Newest first, as the API lists them.
const a = tx({ type: 'expense', occurredAt: '2026-11-16T07:00:00Z', categoryId: 12, amountMinor: 300, note: 'b' });
const b = tx({ type: 'income', occurredAt: '2026-11-15T07:00:00Z', categoryId: 20, amountMinor: 1000, note: '' });
const c = tx({ type: 'expense', occurredAt: '2026-11-15T07:00:00Z', categoryId: 11, amountMinor: 500, note: 'a' });
const d = tx({ type: 'expense', occurredAt: '2026-11-09T19:30:00Z', currency: 'USD', accountId: 3, categoryId: 11, amountMinor: 700, note: 'c' });
const t = tx({ type: 'transfer', occurredAt: '2026-11-01T07:00:00Z', accountId: 1, toAccountId: 2, amountMinor: 900, toAmountMinor: 900, toCurrency: 'UZS', categoryId: null });
const rows = gridRows(loaded([a, b, c, d, t]));
const ids = (list: readonly { id: number | null }[]) => list.map((r) => r.id);
const sorted = (sort: SortKey[]) => ids(sortRows(rows, sort, ctx));

describe('sorting', () => {
  it('by date, newest first, ties in load order', () => {
    expect(sorted([{ col: 'date', dir: 'desc' }])).toEqual([a.id, b.id, c.id, d.id, t.id]);
    expect(sorted([{ col: 'date', dir: 'asc' }])).toEqual([t.id, d.id, b.id, c.id, a.id]);
  });

  it('by the amount as shown (spending negative)', () => {
    expect(sorted([{ col: 'amount', dir: 'asc' }])).toEqual([d.id, c.id, a.id, t.id, b.id]);
  });

  it('text by name with empty values last in both directions', () => {
    expect(sorted([{ col: 'note', dir: 'asc' }])).toEqual([c.id, a.id, d.id, b.id, t.id]);
    expect(sorted([{ col: 'note', dir: 'desc' }])).toEqual([d.id, a.id, c.id, b.id, t.id]);
    // Category path: "Maosh" < "Oziq-ovqat · Non" < "Transport", no category last.
    expect(sorted([{ col: 'category', dir: 'asc' }])).toEqual([b.id, c.id, d.id, a.id, t.id]);
  });

  it('by several levels', () => {
    expect(sorted([{ col: 'type', dir: 'asc' }, { col: 'amount', dir: 'desc' }])).toEqual([a.id, c.id, d.id, b.id, t.id]);
  });

  it('an edit that cannot move a row keeps the last order without sorting again', () => {
    let compares = 0;
    const counting: ArrangeContext = { ...ctx, collator: { compare: (x: string, y: string) => (compares++, ctx.collator.compare(x, y)) } as Intl.Collator };
    const sort: SortKey[] = [{ col: 'category', dir: 'asc' }];
    const cache: SortCache = { last: null };
    const first = resortRows(cache, rows, sort, counting);
    expect(ids(first)).toEqual(sorted(sort));
    expect(compares).toBeGreaterThan(0);

    compares = 0;
    const noted = rows.map((r) => (r.id === a.id ? { ...r, tx: { ...r.tx, note: 'zzz' } } : r));
    const next = resortRows(cache, noted, sort, counting);
    expect(compares).toBe(0);
    expect(ids(next)).toEqual(ids(first));
    expect(next.find((r) => r.id === a.id)!.tx.note).toBe('zzz');
    expect(resortRows(cache, noted, sort, counting)).toBe(next);
  });

  it('a changed sort value, time (the tie-break), set of rows or sort sorts again', () => {
    const sort: SortKey[] = [{ col: 'category', dir: 'asc' }];
    const cache: SortCache = { last: null };
    const check = (list: typeof rows, by = sort) => expect(ids(resortRows(cache, list, by, ctx))).toEqual(ids(sortRows(list, by, ctx)));
    check(rows);
    const recategorised = rows.map((r) => (r.id === a.id ? { ...r, tx: { ...r.tx, categoryId: 20 } } : r));
    check(recategorised);
    // c and d share a category: the newer goes first, so moving d's time swaps them.
    const retimed = recategorised.map((r) => (r.id === d.id ? { ...r, tx: { ...r.tx, occurredAt: '2026-11-20T07:00:00Z' } } : r));
    expect(ids(resortRows(cache, retimed, sort, ctx)).indexOf(d.id)).toBeLessThan(ids(resortRows(cache, retimed, sort, ctx)).indexOf(c.id));
    check(retimed);
    check(retimed.filter((r) => r.id !== b.id));
    check(retimed.filter((r) => r.id !== b.id), [{ col: 'amount', dir: 'asc' }]);
  });

  it('header clicks: flip, replace, add a level', () => {
    expect(toggleSort([{ col: 'date', dir: 'desc' }], 'date', false)).toEqual([{ col: 'date', dir: 'asc' }]);
    expect(toggleSort([{ col: 'date', dir: 'desc' }], 'note', false)).toEqual([{ col: 'note', dir: 'asc' }]);
    expect(toggleSort([{ col: 'date', dir: 'desc' }], 'amount', true)).toEqual([
      { col: 'date', dir: 'desc' },
      { col: 'amount', dir: 'desc' },
    ]);
    expect(toggleSort([{ col: 'date', dir: 'desc' }, { col: 'amount', dir: 'desc' }], 'amount', true)).toEqual([
      { col: 'date', dir: 'desc' },
      { col: 'amount', dir: 'asc' },
    ]);
  });
});

describe('grouping', () => {
  const byDate = sortRows(rows, [{ col: 'date', dir: 'desc' }], ctx);

  it('by day in the household zone, with totals per currency', () => {
    const items = arrange(byDate, 'day', new Set(), [{ col: 'date', dir: 'desc' }], ctx);
    const groups = items.filter((i) => i.kind === 'group').map((i) => i.kind === 'group' && i.group);
    // 19:30Z on 9 Nov is 00:30 on 10 Nov in Tashkent.
    expect(groups.map((g) => g && g.key)).toEqual(['2026-11-16', '2026-11-15', '2026-11-10', '2026-11-01']);
    const nov15 = groups[1];
    expect(nov15 && nov15.count).toBe(2);
    expect(nov15 && [...nov15.totals]).toEqual([['UZS', { out: 500n, in: 1000n }]]);
    // A transfer moves no money in or out of the household.
    expect(groups[3] && groups[3].totals.size).toBe(0);
    expect(items).toHaveLength(9);
  });

  it('follows an ascending date sort and hides collapsed groups’ rows', () => {
    const asc = sortRows(rows, [{ col: 'date', dir: 'asc' }], ctx);
    const items = arrange(asc, 'month', new Set(['2026-11']), [{ col: 'date', dir: 'asc' }], ctx);
    expect(items).toHaveLength(1);
    expect(items[0]).toMatchObject({ kind: 'group', collapsed: true, group: { key: '2026-11', count: 5 } });
  });

  it('weeks start on Monday', () => {
    const items = arrange(byDate, 'week', new Set(), [{ col: 'date', dir: 'desc' }], ctx);
    expect(items.filter((i) => i.kind === 'group').map((i) => i.kind === 'group' && i.group.key)).toEqual(['w2026-11-16', 'w2026-11-09', 'w2026-10-26']);
  });

  it('by category name, no category last, currencies kept apart', () => {
    const items = arrange(byDate, 'category', new Set(), [{ col: 'date', dir: 'desc' }], ctx);
    const groups = items.flatMap((i) => (i.kind === 'group' ? [i.group] : []));
    expect(groups.map((g) => g.value)).toEqual([20, 11, 12, null]);
    expect([...groups[1]!.totals]).toEqual([
      ['UZS', { out: 500n, in: 0n }],
      ['USD', { out: 700n, in: 0n }],
    ]);
  });
});

describe('checkpoint lines in a reconciliation', () => {
  const line = (id: number, at: string) => ({ id, at }) as AccountCheckpoint;
  const shape = (items: readonly ViewItem[]) => items.map((i) => (i.kind === 'checkpoint' ? `c${i.checkpoint.id}` : i.kind === 'row' ? i.row.id : 'g'));
  const asc = sortRows(rows, [{ col: 'date', dir: 'asc' }], ctx);
  // c1 between t and d; c2 exactly at b and c's time (a checkpoint counts the rows strictly before it); c3 after all.
  const lines = [line(1, '2026-11-05T00:00:00Z'), line(2, '2026-11-15T07:00:00Z'), line(3, '2026-11-20T00:00:00Z')];

  it('each line sits after the rows it counts, in time order', () => {
    expect(shape(withCheckpoints(asc, lines, false))).toEqual([t.id, 'c1', d.id, 'c2', ...ids(asc.slice(2, 4)), a.id, 'c3']);
  });

  it('flipped: newest first, each line above the rows it counts', () => {
    expect(shape(withCheckpoints([...asc].reverse(), lines, true))).toEqual(['c3', a.id, ...ids(asc.slice(2, 4)).reverse(), 'c2', d.id, 'c1', t.id]);
  });

  it('no rows: only the lines', () => {
    expect(shape(withCheckpoints([], lines, false))).toEqual(['c1', 'c2', 'c3']);
  });
});

describe('totals', () => {
  it('leave staged deletions out', () => {
    let s = loaded([a, b, c]);
    s = apply(s, buildToggleDelete(s, [k(c.id)], rulesContext()));
    expect([...flowTotals(gridRows(s), ctx)]).toEqual([['UZS', { out: 300n, in: 1000n }]]);
  });

  it('count, spending and earning per currency; transfers and balances only counted', () => {
    const stats = amountStats(rows, ctx);
    expect(stats.count).toBe(5);
    expect(stats.byCurrency).toEqual([
      { currency: 'UZS', count: 4, expense: 800n, expenseCount: 2, income: 1000n, incomeCount: 1, other: 1 },
      { currency: 'USD', count: 1, expense: 700n, expenseCount: 1, income: 0n, incomeCount: 0, other: 0 },
    ]);
    // Mixed kinds or currencies: no average.
    expect(stats.average).toBeNull();
  });

  it('an average only for one kind in one currency, rounded half away from zero', () => {
    const odd = gridRows(loaded([tx({ type: 'expense', amountMinor: 1 }), tx({ type: 'expense', amountMinor: 2 })]));
    expect(amountStats(odd, ctx).average).toEqual({ kind: 'expense', currency: 'UZS', value: 2n });
    const mixed = gridRows(loaded([tx({ type: 'expense', amountMinor: 1 }), tx({ type: 'transfer', amountMinor: 2, accountId: 1, toAccountId: 2 })]));
    expect(amountStats(mixed, ctx).average).toBeNull();
  });
});
