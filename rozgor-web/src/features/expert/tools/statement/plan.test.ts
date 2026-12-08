import { describe, expect, it } from 'vitest';
import { draftReducer, type DraftState, type ServerEntry } from '../../model/draft';
import { categories, ME, rulesContext, loaded, tx } from '../../model/testkit';
import { serverKey } from '../../model/types';
import { buildStatementEdits, memberFor, notePickKey, planNewRow, type NewRowOptions } from './plan';
import type { LiveRow } from './rows';
import { buildCategoryIndex } from './suggest';

const category = (id: number | null | undefined) => categories.find((c) => c.id === id);
const index = buildCategoryIndex([tx({ type: 'expense', note: 'Korzinka 5', categoryId: 11 })], category);

function live(source: number, delta: bigint, note: string): LiveRow {
  return { source, text: {}, day: '2026-11-03', time: '09:00', at: Date.parse('2026-11-03T04:00:00Z'), delta, balance: null, note, errors: {}, excluded: false, flipped: false };
}

function options(patch: Partial<NewRowOptions> = {}): NewRowOptions {
  return {
    account: { id: 2, ownerMemberId: null },
    myMemberId: ME,
    isMember: (id) => id === 1 || id === 2,
    index,
    category,
    rowPicks: new Map(),
    notePicks: new Map(),
    defaults: { expense: 12, income: 20 },
    ...patch,
  };
}

describe('planNewRow', () => {
  it('an expense from money out, category from history', () => {
    expect(planNewRow(live(4, -1_500_000n, 'Korzinka 9'), options())).toEqual({
      source: 4,
      kind: 'expense',
      from: 'history',
      values: { type: 'expense', amountMinor: 1_500_000, accountId: 2, occurredAt: '2026-11-03T04:00:00.000Z', memberId: ME, note: 'Korzinka 9', categoryId: 11 },
    });
  });

  it('an income from money in, the default category', () => {
    expect(planNewRow(live(5, 700n, 'Qaytim'), options())).toMatchObject({ kind: 'income', from: 'default', values: { type: 'income', amountMinor: 700, categoryId: 20 } });
  });

  it('a row pick beats a note pick, which beats history', () => {
    expect(planNewRow(live(4, -1n, 'Korzinka'), options({ notePicks: new Map([[notePickKey('expense', 'korzinka'), 12]]) }))).toMatchObject({ from: 'note', values: { categoryId: 12 } });
    expect(planNewRow(live(4, -1n, 'Korzinka'), options({ rowPicks: new Map([[4, 10]]), notePicks: new Map([[notePickKey('expense', 'korzinka'), 12]]) }))).toMatchObject({ from: 'row', values: { categoryId: 10 } });
  });

  it('never a category that cannot be chosen; none at all leaves the row not ready', () => {
    const plan = planNewRow(live(4, -1n, 'Boshqa'), options({ rowPicks: new Map([[4, 13]]), defaults: { expense: null, income: null } }));
    expect(plan.from).toBeNull();
    expect(plan.values.categoryId).toBeUndefined();
  });

  it('writes for the account owner while a member', () => {
    expect(memberFor({ ownerMemberId: 2 }, ME, () => true)).toBe(2);
    expect(memberFor({ ownerMemberId: 9 }, ME, () => false)).toBe(ME);
    expect(memberFor({ ownerMemberId: null }, ME, () => true)).toBe(ME);
  });
});

describe('buildStatementEdits', () => {
  const plain = tx({ type: 'expense', accountId: 2, occurredAt: '2026-11-03T05:00:00Z' });
  const sealed = tx({ type: 'expense', accountId: 2, secret: true, createdBy: 2 });
  const bundled = tx({ type: 'expense', accountId: 2 });
  const deleted = tx({ type: 'expense', accountId: 2 });
  const changed = tx({ type: 'expense', accountId: 2 });

  function setup(): DraftState {
    let state = loaded([plain, sealed, bundled, deleted, changed]);
    const entries = new Map(state.entries);
    const entry = (t: typeof plain, extra: Partial<ServerEntry>): ServerEntry => ({ kind: 'server', id: t.id, base: t, patch: { note: 'x' }, deleted: false, ...extra });
    entries.set(serverKey(bundled.id), entry(bundled, { bundle: 'b1' }));
    entries.set(serverKey(deleted.id), entry(deleted, { deleted: true }));
    entries.set(serverKey(changed.id), entry(changed, {}));
    state = { ...state, entries };
    // `changed` gets another note elsewhere: its draft (a note too) becomes a conflict.
    return draftReducer(state, { type: 'server', rows: [plain, sealed, bundled, deleted, { ...changed, note: 'boshqa', updatedAt: '2026-11-15T00:00:00Z' }] });
  }

  it('sets the exact moment and counts what it leaves out', () => {
    const state = setup();
    const at = '2026-11-03T04:00:07.000Z';
    const built = buildStatementEdits(state, [plain, sealed, bundled, deleted, changed].map((t) => ({ key: serverKey(t.id), occurredAt: at })), rulesContext());
    expect(built.applied).toBe(1);
    expect(built.keys).toEqual([serverKey(plain.id)]);
    expect(built.skipped).toEqual({ sealed: 1, bundled: 1, deleted: 1, conflict: 1 });
    expect(built.proposal?.kind).toBe('bulk');
    expect(built.proposal?.changes[0]).toMatchObject({ key: serverKey(plain.id), after: { patch: { occurredAt: at } } });
  });

  it('moves to a day keeping the time; sets an amount; skips what already holds', () => {
    const state = setup();
    const moved = buildStatementEdits(state, [{ key: serverKey(plain.id), day: '2026-11-04' }], rulesContext());
    expect(moved.proposal?.changes[0]).toMatchObject({ after: { patch: { occurredAt: '2026-11-04T05:00:00.000Z' } } });
    const amount = buildStatementEdits(state, [{ key: serverKey(plain.id), amountMinor: 123 }], rulesContext());
    expect(amount.proposal?.changes[0]).toMatchObject({ after: { patch: { amountMinor: 123 } } });
    expect(buildStatementEdits(state, [{ key: serverKey(plain.id), occurredAt: plain.occurredAt }], rulesContext())).toMatchObject({ proposal: null, applied: 0, skipped: {} });
  });

  it('refuses a moment more than a day ahead', () => {
    const built = buildStatementEdits(setup(), [{ key: serverKey(plain.id), occurredAt: '2026-11-25T00:00:00.000Z' }], rulesContext());
    expect(built).toMatchObject({ proposal: null, skipped: { refused: 1 } });
  });
});
