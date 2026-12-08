import { describe, expect, it } from 'vitest';
import type { Transaction } from '../../../api/types';
import { buildAdd, buildSet, buildToggleDelete } from '../model/draft';
import { ME, TZ, apply, gridRows, loaded, rulesContext, tx } from '../model/testkit';
import { DEFAULT_DUP_OPTIONS, findDuplicates, keepOnly } from './duplicates';

const ctx = { timezone: TZ, myMemberId: ME };
const day = (d: string, hhmm = '10:00') => new Date(`2026-11-${d}T${hhmm}:00+05:00`).toISOString();
const expense = (partial: Partial<Transaction> = {}) =>
  tx({ type: 'expense', amountMinor: 50_000, accountId: 1, categoryId: 10, occurredAt: day('12'), ...partial });

describe('findDuplicates', () => {
  it('groups the same type, amount, account and day; the window and options widen or narrow it', () => {
    const a = expense();
    const b = expense({ occurredAt: day('12', '18:00') });
    const c = expense({ occurredAt: day('13') });
    const otherAccount = expense({ accountId: 2 });
    const otherCategory = expense({ categoryId: 12 });
    const income = tx({ type: 'income', amountMinor: 50_000, accountId: 1, categoryId: 20, occurredAt: day('12') });
    const rows = gridRows(loaded([a, b, c, otherAccount, otherCategory, income]));
    const keys = (g: { keys: string[] }[]) => g.map((x) => x.keys);
    expect(keys(findDuplicates(rows, DEFAULT_DUP_OPTIONS, ctx))).toEqual([[`t${a.id}`, `t${otherCategory.id}`, `t${b.id}`]]);
    expect(keys(findDuplicates(rows, { ...DEFAULT_DUP_OPTIONS, sameCategory: true }, ctx))).toEqual([[`t${a.id}`, `t${b.id}`]]);
    expect(keys(findDuplicates(rows, { ...DEFAULT_DUP_OPTIONS, window: 1 }, ctx))[0]).toEqual([`t${a.id}`, `t${otherCategory.id}`, `t${b.id}`, `t${c.id}`]);
    expect(keys(findDuplicates(rows, { ...DEFAULT_DUP_OPTIONS, ignoreAccount: true }, ctx))[0]).toHaveLength(4);
  });

  it('a ±1 day window counts from the group’s first day: a daily habit is not one long group', () => {
    const rows = gridRows(loaded(['10', '11', '12', '13'].map((d) => expense({ occurredAt: day(d) }))));
    expect(findDuplicates(rows, { ...DEFAULT_DUP_OPTIONS, window: 1 }, ctx).map((g) => g.keys.length)).toEqual([2, 2]);
  });

  it('grades strong groups and says why', () => {
    const noted = [expense({ note: 'Non ' }), expense({ note: 'non', occurredAt: day('12', '19:00') })];
    const botApp = [expense({ amountMinor: 7, source: 'bot', occurredAt: day('12', '10:05') }), expense({ amountMinor: 7, source: 'app', occurredAt: day('12', '10:17') })];
    const weak = [expense({ amountMinor: 9 }), expense({ amountMinor: 9, source: 'bot', occurredAt: day('12', '15:00') })];
    const groups = findDuplicates(gridRows(loaded([...noted, ...botApp, ...weak])), DEFAULT_DUP_OPTIONS, ctx);
    expect(groups.map((g) => [g.strong, g.reasons])).toEqual([
      [true, [{ kind: 'same_note' }]],
      [true, [{ kind: 'bot_and_app', minutes: 12 }]],
      [false, [{ kind: 'basics' }]],
    ]);
    expect(groups[0]!.differs).toEqual(['time']);
  });

  it('keeps the row with links, then a note, then the oldest; never proposes a locked row', () => {
    const plain = expense({ createdAt: day('12', '09:00') });
    const noted = expense({ note: 'bozor', createdAt: day('12', '11:00') });
    const linked = expense({ utilityServiceId: 4, createdAt: day('12', '12:00') });
    expect(findDuplicates(gridRows(loaded([plain, noted, linked])), DEFAULT_DUP_OPTIONS, ctx)[0]!.keeper).toBe(`t${linked.id}`);
    expect(findDuplicates(gridRows(loaded([plain, noted])), DEFAULT_DUP_OPTIONS, ctx)[0]!.keeper).toBe(`t${noted.id}`);
    const older = expense({ createdAt: day('11') });
    expect(findDuplicates(gridRows(loaded([plain, older])), DEFAULT_DUP_OPTIONS, ctx)[0]!.keeper).toBe(`t${older.id}`);

    const sealed = expense({ secret: true, createdBy: 2 });
    const group = findDuplicates(gridRows(loaded([plain, noted, sealed])), DEFAULT_DUP_OPTIONS, ctx)[0]!;
    expect(group.keeper).toBe(`t${sealed.id}`);
    expect(group.locked).toEqual([`t${sealed.id}`]);
    expect(group.removable.sort()).toEqual([`t${plain.id}`, `t${noted.id}`].sort());
    expect(keepOnly(group, `t${plain.id}`)).toEqual([`t${noted.id}`]);
  });

  it('a transfer fee is never a candidate: two equal transfers’ equal fees are not a duplicate', () => {
    const transfer = (hhmm: string) => tx({ type: 'transfer', amountMinor: 1_000_000, accountId: 1, toAccountId: 2, categoryId: null, occurredAt: day('12', hhmm) });
    const t1 = transfer('10:00');
    const t2 = transfer('16:00');
    const fee = (of: Transaction) => expense({ amountMinor: 5_000, categoryId: 11, relatedId: of.id, occurredAt: of.occurredAt });
    const groups = findDuplicates(gridRows(loaded([t1, t2, fee(t1), fee(t2)])), DEFAULT_DUP_OPTIONS, ctx);
    expect(groups.map((g) => g.keys)).toEqual([[`t${t1.id}`, `t${t2.id}`]]);
    // Nor does a fee pair with a plain expense of the same amount.
    const plain = expense({ amountMinor: 5_000, categoryId: 11 });
    expect(findDuplicates(gridRows(loaded([fee(t1), plain])), DEFAULT_DUP_OPTIONS, ctx)).toEqual([]);
  });

  it('works on the draft: staged deletions drop out, new rows count, dismissed groups stay hidden', () => {
    const a = expense();
    const b = expense();
    let state = loaded([a, b]);
    expect(findDuplicates(gridRows(state), DEFAULT_DUP_OPTIONS, ctx)).toHaveLength(1);
    state = apply(state, buildToggleDelete(state, [`t${b.id}`], rulesContext()));
    expect(findDuplicates(gridRows(state), DEFAULT_DUP_OPTIONS, ctx)).toHaveLength(0);
    state = apply(state, buildAdd(state, { type: 'expense', amountMinor: 50_000, accountId: 1, categoryId: 10, occurredAt: day('12', '20:00') }, 'x'));
    const [group] = findDuplicates(gridRows(state), DEFAULT_DUP_OPTIONS, ctx);
    expect(group!.keys).toEqual([`t${a.id}`, 'nx']);
    expect(group!.keeper).toBe(`t${a.id}`);
    expect(findDuplicates(gridRows(state), DEFAULT_DUP_OPTIONS, ctx, new Set([group!.id]))).toHaveLength(0);
    // An edit that makes the amounts differ ends the group.
    state = apply(state, buildSet(state, ['nx'], 'amount', 60_000, rulesContext()));
    expect(findDuplicates(gridRows(state), DEFAULT_DUP_OPTIONS, ctx)).toHaveLength(0);
  });
});
