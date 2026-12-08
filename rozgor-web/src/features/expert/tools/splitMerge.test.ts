import { describe, expect, it } from 'vitest';
import { buildAdd, buildKeepTheirs, buildRevert, buildSet, buildStageDelete, buildToggleDelete, draftReducer, effectiveOf, type DraftState } from '../model/draft';
import { compileOps } from '../model/ops';
import { ME, NOW, accounts, apply, gridRows, loaded, rulesContext, tx } from '../model/testkit';
import {
  buildMerge,
  buildSplit,
  checkSplit,
  equalParts,
  joinNotes,
  mergeBlock,
  mergeKeeper,
  parsePercent,
  percentParts,
  splitBlock,
  type SplitPart,
} from './splitMerge';

const ctx = { ...rulesContext(), account: (id: number | null | undefined) => accounts.find((a) => a.id === id) };
const rowOf = (state: DraftState, key: string) => gridRows(state).find((r) => r.key === key)!;

describe('shares', () => {
  it('equal parts: the last absorbs the remainder, the sum is exact', () => {
    expect(equalParts(100_000, 3)).toEqual([33_333, 33_333, 33_334]);
    expect(equalParts(10_000_000_000_001, 2)).toEqual([5_000_000_000_000, 5_000_000_000_001]);
    expect(equalParts(5, 5)).toEqual([1, 1, 1, 1, 1]);
  });

  it('percent parts: basis points, integer maths, must make 100 %', () => {
    expect(parsePercent('33,33')).toBe(3333n);
    expect(parsePercent('12.5%')).toBe(1250n);
    expect(parsePercent('100')).toBe(10_000n);
    expect(parsePercent('100,01')).toBeNull();
    expect(parsePercent('1,234')).toBeNull();
    expect(percentParts(100_000, [3333n, 3333n, 3334n])).toEqual([33_330, 33_330, 33_340]);
    expect(percentParts(99_999, [5000n, 5000n])).toEqual([49_999, 50_000]);
    expect(percentParts(100, [5000n, 4000n])).toBeNull();
  });
});

describe('split', () => {
  const plain = () => tx({ type: 'expense', amountMinor: 100_000, accountId: 1, categoryId: 10, note: 'bozor', occurredAt: '2026-11-14T10:00:00Z' });

  it('only a plain expense or income, and says why not', () => {
    const cases = [
      [tx({ type: 'transfer', toAccountId: 2, toAmountMinor: 100_000, toCurrency: 'UZS' }), 'type'],
      [tx({ type: 'expense', debtId: 5 }), 'debt'],
      [tx({ type: 'expense', utilityServiceId: 5 }), 'utility'],
      [tx({ type: 'expense', recurringRuleId: 5 }), 'recurring'],
      [tx({ type: 'expense', receiptRef: 'r' }), 'receipt'],
      [tx({ type: 'expense', relatedId: 5 }), 'related'],
      [tx({ type: 'expense', confirmStatus: 'pending' }), 'pending'],
      [tx({ type: 'expense', secret: true, createdBy: ME }), 'secret'],
      [tx({ type: 'expense', secret: true, createdBy: 2 }), 'sealed'],
      [tx({ type: 'expense', amountMinor: 1 }), 'small'],
      [plain(), null],
    ] as const;
    for (const [row, reason] of cases) expect(splitBlock(gridRows(loaded([row]))[0]!, ME)).toBe(reason);
  });

  it('checks that the parts add up exactly and fit the kind', () => {
    const p = (amountMinor: number, categoryId = 10): SplitPart => ({ amountMinor, categoryId, memberId: ME, note: '' });
    expect(checkSplit(100, 'expense', [p(40), p(60)], ctx)).toBeNull();
    expect(checkSplit(100, 'expense', [p(40), p(59)], ctx)).toEqual({ part: null, field: 'total' });
    expect(checkSplit(100, 'expense', [p(100)], ctx)).toEqual({ part: null, field: 'count' });
    expect(checkSplit(100, 'expense', [p(0), p(100)], ctx)).toEqual({ part: 0, field: 'amount' });
    expect(checkSplit(100, 'expense', [p(40), p(60, 20)], ctx)).toEqual({ part: 1, field: 'category' });
    expect(checkSplit(100, 'expense', [p(40), p(60, 13)], ctx)).toEqual({ part: 1, field: 'category' });
  });

  it('is one command: the row becomes part 1, the rest are created and saved with it', () => {
    const row = plain();
    let state = loaded([row]);
    const parts: SplitPart[] = [
      { amountMinor: 60_000, categoryId: 11, memberId: ME, note: 'non' },
      { amountMinor: 40_000, categoryId: 12, memberId: 2, note: 'taksi' },
    ];
    state = apply(state, buildSplit(state, `t${row.id}`, parts, ['c1'], 'b1', ctx)!);
    const rows = gridRows(state);
    expect(rows.map((r) => [r.tx.amountMinor, r.tx.categoryId, r.tx.memberId, r.tx.note, r.tx.accountId, r.tx.occurredAt])).toEqual([
      [60_000, 11, ME, 'non', 1, row.occurredAt],
      [40_000, 12, 2, 'taksi', 1, row.occurredAt],
    ]);
    // Saved together: a part alone takes the whole bundle along.
    const compiled = compileOps(state, ctx, ['nc1']);
    expect(compiled.ok && compiled.operations.map((o) => o.op)).toEqual(['update', 'create']);
    // One undo takes it all back.
    state = draftReducer(state, { type: 'undo' });
    expect(state.entries.size).toBe(0);
  });

  it('a draft row is split in the draft', () => {
    let state = loaded([]);
    state = apply(state, buildAdd(state, { type: 'income', amountMinor: 900, accountId: 1, categoryId: 20, memberId: ME, note: '' }, 'n1'));
    const parts = equalParts(900, 3).map((amountMinor) => ({ amountMinor, categoryId: 20, memberId: ME, note: '' }));
    state = apply(state, buildSplit(state, 'nn1', parts, ['n2', 'n3'], 'b', ctx)!);
    const rows = gridRows(state);
    expect(rows.map((r) => [r.isNew, r.tx.amountMinor])).toEqual([
      [true, 300],
      [true, 300],
      [true, 300],
    ]);
    expect(new Set(rows.map((r) => r.tx.occurredAt)).size).toBe(1);
    expect(effectiveOf(state, 'nn1', { myMemberId: ME, now: () => new Date(NOW.getTime() + 3600_000), account: ctx.account })!.occurredAt).toBe(NOW.toISOString());
  });
});

describe('merge', () => {
  const at = (h: number) => `2026-11-14T0${h}:00:00Z`;

  it('needs ≥ 2 plain rows of one type and account', () => {
    const a = tx({ type: 'expense', accountId: 1, occurredAt: at(1) });
    const b = tx({ type: 'expense', accountId: 2, occurredAt: at(2) });
    const c = tx({ type: 'income', accountId: 1, categoryId: 20, occurredAt: at(3) });
    const d = tx({ type: 'expense', accountId: 1, debtId: 4, occurredAt: at(4) });
    const rows = gridRows(loaded([a, b, c, d]));
    const [ra, rb, rc, rd] = rows;
    expect(mergeBlock([ra!], ME)).toEqual({ reason: 'count' });
    expect(mergeBlock([ra!, rb!], ME)).toEqual({ reason: 'account' });
    expect(mergeBlock([ra!, rc!], ME)).toEqual({ reason: 'type' });
    expect(mergeBlock([ra!, rd!], ME)).toEqual({ reason: 'debt', key: rd!.key });
  });

  it('keeps the saved row with the smallest id, takes the total and deletes the rest, in one command', () => {
    const a = tx({ type: 'expense', amountMinor: 10_000, accountId: 1, note: 'non', occurredAt: at(3) });
    const b = tx({ type: 'expense', amountMinor: 25_000, accountId: 1, note: 'sut', occurredAt: at(1) });
    let state = loaded([b, a]);
    state = apply(state, buildAdd(state, { type: 'expense', amountMinor: 5_000, accountId: 1, categoryId: 10, memberId: ME, note: 'Non' }, 'x'));
    const rows = gridRows(state);
    const keeper = mergeKeeper(rows, state);
    expect(keeper.key).toBe(`t${Math.min(a.id, b.id)}`);
    // The kept row's note first (it is the later one here), then the others in time order; once each.
    expect(a.id).toBeLessThan(b.id);
    expect(joinNotes(rows, keeper)).toBe('non; sut');
    const plan = { occurredAt: at(1), categoryId: 12, memberId: 2, note: 'bozor' };
    state = apply(state, buildMerge(state, rows, plan, 'm1', ctx)!);
    const after = gridRows(state);
    const kept = after.find((r) => r.key === `t${Math.min(a.id, b.id)}`)!;
    expect([kept.tx.amountMinor, kept.tx.categoryId, kept.tx.memberId, kept.tx.note, kept.tx.occurredAt]).toEqual([40_000, 12, 2, 'bozor', plan.occurredAt]);
    expect(after.filter((r) => r.deleted).map((r) => r.key)).toEqual([`t${Math.max(a.id, b.id)}`]);
    expect(after.some((r) => r.isNew)).toBe(false);
    const compiled = compileOps(state, ctx, [kept.key]);
    expect(compiled.ok && compiled.operations.map((o) => o.op).sort()).toEqual(['delete', 'update']);
    state = draftReducer(state, { type: 'undo' });
    expect(gridRows(state).map((r) => r.tx.amountMinor)).toEqual([25_000, 10_000, 5_000]);
  });

  it('merges draft rows in the draft: the first created is kept', () => {
    let state = loaded([]);
    for (const id of ['p', 'q']) state = apply(state, buildAdd(state, { type: 'expense', amountMinor: 1_000, accountId: 1, categoryId: 10, memberId: ME, note: id }, id));
    const rows = gridRows(state);
    expect(mergeKeeper(rows, state).key).toBe('np');
    state = apply(state, buildMerge(state, rows, { occurredAt: NOW.toISOString(), categoryId: 10, memberId: ME, note: 'p; q' }, 'm', ctx)!);
    expect(gridRows(state).map((r) => [r.key, r.tx.amountMinor, r.tx.note])).toEqual([['np', 2_000, 'p; q']]);
    expect(rowOf(state, 'np').entry?.bundle).toBe('m');
  });
});

describe('a split or merge is whole or gone', () => {
  /** Every draft row of the bundle, or none: never some of them. */
  const wholeOrGone = (state: DraftState, bundle: string, size: number) => {
    const n = [...state.entries.values()].filter((e) => e.bundle === bundle).length;
    expect([0, size]).toContain(n);
    return n;
  };
  const at = (day: number) => `2026-11-${String(10 + day).padStart(2, '0')}T07:00:00Z`;

  function merged() {
    const a = tx({ type: 'expense', amountMinor: 10_000, accountId: 1, note: 'non', occurredAt: at(3) });
    const b = tx({ type: 'expense', amountMinor: 25_000, accountId: 1, note: 'sut', occurredAt: at(1) });
    let state = loaded([a, b]);
    state = apply(state, buildMerge(state, gridRows(state), { occurredAt: at(1), categoryId: 12, memberId: ME, note: 'bozor' }, 'm', ctx)!);
    const [keeper, gone] = a.id < b.id ? [a, b] : [b, a];
    return { state, keeper, gone, rows: [a, b] };
  }

  function split() {
    const row = tx({ type: 'expense', amountMinor: 30_000, accountId: 1, categoryId: 10, memberId: ME, note: 'bozor' });
    let state = loaded([row]);
    const parts: SplitPart[] = [
      { amountMinor: 10_000, categoryId: 10, memberId: ME, note: 'non' },
      { amountMinor: 20_000, categoryId: 12, memberId: ME, note: 'taksi' },
    ];
    state = apply(state, buildSplit(state, `t${row.id}`, parts, ['s1'], 'b', ctx)!);
    return { state, row };
  }

  it('taking back one row takes back the whole merge, and says how many rows went', () => {
    const { state, gone } = merged();
    expect(wholeOrGone(state, 'm', 2)).toBe(2);
    const built = buildRevert(state, [`t${gone.id}`]);
    expect(built.together).toBe(2);
    expect(wholeOrGone(apply(state, built), 'm', 2)).toBe(0);
  });

  it('a split part taken back takes the shortened original with it', () => {
    const { state, row } = split();
    expect(wholeOrGone(state, 'b', 2)).toBe(2);
    const after = apply(state, buildRevert(state, ['ns1']));
    expect(wholeOrGone(after, 'b', 2)).toBe(0);
    expect(effectiveOf(after, `t${row.id}`, ctx)!.amountMinor).toBe(30_000);
  });

  it('Delete and restore never pick one row out of a bundle', () => {
    const { state, keeper, gone } = merged();
    // The merged-away row cannot be restored on its own (its amount is in the keeper's sum)…
    const restore = buildToggleDelete(state, [`t${gone.id}`], ctx);
    expect(restore.proposal).toBeNull();
    expect(restore.skipped).toEqual({ bundled: 1 });
    // …nor the keeper deleted on its own; a split's new part is not removed alone either.
    expect(buildToggleDelete(state, [`t${keeper.id}`], ctx).skipped).toEqual({ bundled: 1 });
    expect(buildStageDelete(state, [`t${keeper.id}`], ctx).proposal).toBeNull();
    const s = split().state;
    expect(buildToggleDelete(s, ['ns1'], ctx)).toMatchObject({ proposal: null, skipped: { bundled: 1 } });
  });

  it('a conflict on one row: "keep theirs" drops the whole merge', () => {
    const { state, keeper, rows } = merged();
    const changed = { ...keeper, note: 'boshqa joyda', updatedAt: '2026-11-15T08:00:00.000001Z' };
    const rebased = draftReducer(state, { type: 'server', rows: rows.map((r) => (r.id === keeper.id ? changed : r)) });
    expect(wholeOrGone(rebased, 'm', 2)).toBe(2);
    const built = buildKeepTheirs(rebased, [`t${keeper.id}`]);
    expect(built.together).toBe(2);
    expect(wholeOrGone(apply(rebased, built), 'm', 2)).toBe(0);
  });

  it('a row of the bundle deleted elsewhere: the reload drops the whole bundle (and counts it)', () => {
    const { state, keeper } = merged();
    const rebased = draftReducer(state, { type: 'server', rows: [keeper] });
    expect(wholeOrGone(rebased, 'm', 2)).toBe(0);
    expect(rebased.rebase?.dropped).toBe(2);
  });

  it('a split original typed back to its own amount stays in the bundle', () => {
    const { state, row } = split();
    const after = apply(state, buildSet(state, [`t${row.id}`], 'amount', 30_000, ctx));
    expect(wholeOrGone(after, 'b', 2)).toBe(2);
  });
});
