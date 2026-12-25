import { describe, expect, it } from 'vitest';
import {
  UNDO_LIMIT,
  buildAdd,
  buildDiscard,
  buildFill,
  buildKeepTheirs,
  buildNote,
  buildReapply,
  buildRevert,
  buildSet,
  buildSetType,
  buildShiftDays,
  buildStageDelete,
  buildToggleDelete,
  canRedo,
  canUndo,
  deriveRows,
  draftCounts,
  draftReducer,
  editNote,
  entryEquals,
  hasChanges,
  isConflict,
  summarize,
  topUndoId,
  type DeriveCache,
  type DraftState,
} from './draft';
import { ME, NOW, apply, loaded, rulesContext, tx } from './testkit';
import { serverKey } from './types';

const ctx = rulesContext();
const rowCtx = { myMemberId: ME, now: () => NOW, account: ctx.account };
const rows = (state: DraftState, cache: DeriveCache = new Map()) => deriveRows(state, cache, rowCtx);
const rowOf = (state: DraftState, id: number) => rows(state).find((r) => r.id === id)!;
const k = serverKey;

describe('editing', () => {
  it('stages a change and shows it on the row', () => {
    const a = tx({ type: 'expense', amountMinor: 5_000_00 });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'amount', 7_000_00, ctx));
    expect(hasChanges(s)).toBe(true);
    const row = rowOf(s, a.id);
    expect(row.tx.amountMinor).toBe(7_000_00);
    expect(row.saved?.amountMinor).toBe(5_000_00);
    expect([...row.changed]).toEqual(['amountMinor']);
  });

  it('typing the saved value back clears the change', () => {
    const a = tx({ type: 'expense', note: 'non' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'sut', ctx));
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'non', ctx));
    expect(hasChanges(s)).toBe(false);
    expect(s.undo).toHaveLength(2);
  });

  it('a value equal to the saved one is not a command', () => {
    const a = tx({ type: 'expense', note: 'non' });
    const s = loaded([a]);
    const built = buildSet(s, [k(a.id)], 'note', 'non', ctx);
    expect(built.proposal).toBeNull();
    expect(built.applied).toBe(0);
  });

  it('compares instants, not their spelling', () => {
    const a = tx({ type: 'expense', occurredAt: '2026-11-14T10:00:00Z' });
    let s = loaded([a]);
    s = draftReducer(s, {
      type: 'apply',
      proposal: { kind: 'edit', changes: [{ key: k(a.id), after: { kind: 'server', id: a.id, base: a, patch: { occurredAt: '2026-11-14T10:00:00.000Z' }, deleted: false } }] },
    });
    expect(hasChanges(s)).toBe(false);
    expect(s.undo).toHaveLength(0);
  });

  it('moves the date keeping the time, and the time keeping the date (household zone)', () => {
    // 10:00Z = 15:00 in Tashkent.
    const a = tx({ type: 'expense', occurredAt: '2026-11-14T10:00:37Z' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'date', '2026-11-02', ctx));
    expect(rowOf(s, a.id).tx.occurredAt).toBe('2026-11-02T10:00:37.000Z');
    s = apply(s, buildSet(s, [k(a.id)], 'time', '23:30', ctx));
    expect(rowOf(s, a.id).tx.occurredAt).toBe('2026-11-02T18:30:00.000Z');
    // Typing the shown time again keeps the seconds of the saved instant.
    const b = tx({ type: 'expense', occurredAt: '2026-11-14T10:00:37Z' });
    const t = loaded([b]);
    expect(buildSet(t, [k(b.id)], 'time', '15:00', ctx).proposal).toBeNull();
  });

  it('refuses a date more than a day ahead', () => {
    // Now is 14:00 on 20 Nov in Tashkent; the row is at 10:00 local.
    const a = tx({ type: 'expense', occurredAt: '2026-11-14T05:00:00Z' });
    const s = loaded([a]);
    expect(buildSet(s, [k(a.id)], 'date', '2026-11-22', ctx).skipped).toEqual({ future: 1 });
    expect(buildSet(s, [k(a.id)], 'date', '2026-11-21', ctx).applied).toBe(1);
    expect(buildSet(s, [k(a.id)], 'time', '23:00', ctx).applied).toBe(1);
  });

  it('a same-currency transfer moves its received amount with the amount', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 2, amountMinor: 100_00, toAmountMinor: 100_00, toCurrency: 'UZS' });
    let s = loaded([t]);
    s = apply(s, buildSet(s, [k(t.id)], 'amount', 250_00, ctx));
    const row = rowOf(s, t.id);
    expect(row.tx.toAmountMinor).toBe(250_00);
    const entry = s.entries.get(k(t.id));
    expect(entry?.kind === 'server' && entry.patch).toEqual({ amountMinor: 250_00 });
    expect(buildSet(s, [k(t.id)], 'toAmount', 300_00, ctx).skipped).toEqual({ not_editable: 1 });
  });

  it('a cross-currency transfer edits its received amount separately', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 3, amountMinor: 1_280_000_00, toAmountMinor: 100_00, toCurrency: 'USD' });
    let s = loaded([t]);
    s = apply(s, buildSet(s, [k(t.id)], 'toAmount', 101_00, ctx));
    expect(rowOf(s, t.id).tx).toMatchObject({ amountMinor: 1_280_000_00, toAmountMinor: 101_00 });
    // The other side must keep its currency.
    expect(buildSet(s, [k(t.id)], 'toAccount', 2, ctx).skipped).toEqual({ currency: 1 });
    expect(buildSet(s, [k(t.id)], 'toAccount', 5, ctx).applied).toBe(1);
  });

  it('a transfer cannot go to the account it comes from', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 2, toAmountMinor: 100_000, toCurrency: 'UZS' });
    const s = loaded([t]);
    expect(buildSet(s, [k(t.id)], 'account', 2, ctx).skipped).toEqual({ same_account: 1 });
  });

  it('archived accounts and categories are not offered, the saved one stays acceptable', () => {
    const a = tx({ type: 'expense', accountId: 4, categoryId: 13 });
    let s = loaded([a]);
    const b = tx({ type: 'expense' });
    s = draftReducer(s, { type: 'server', rows: [a, b] });
    expect(buildSet(s, [k(b.id)], 'account', 4, ctx).skipped).toEqual({ archived: 1 });
    expect(buildSet(s, [k(b.id)], 'category', 13, ctx).skipped).toEqual({ archived: 1 });
    s = apply(s, buildSet(s, [k(a.id)], 'account', 1, ctx));
    s = apply(s, buildSet(s, [k(a.id)], 'account', 4, ctx));
    expect(hasChanges(s)).toBe(false);
  });

  it('never offers the secret category', () => {
    const a = tx({ type: 'expense' });
    const s = loaded([a]);
    expect(buildSet(s, [k(a.id)], 'category', 30, ctx).skipped).toEqual({ not_editable: 1 });
  });
});

describe('bulk actions', () => {
  it('sets a category only where the kind matches, as one undoable step', () => {
    const e1 = tx({ type: 'expense', categoryId: 10 });
    const e2 = tx({ type: 'expense', categoryId: 11 });
    const inc = tx({ type: 'income', categoryId: 20 });
    const tr = tx({ type: 'transfer', accountId: 1, toAccountId: 2, toAmountMinor: 100_000, toCurrency: 'UZS' });
    let s = loaded([e1, e2, inc, tr]);
    const built = buildSet(s, [e1, e2, inc, tr].map((t) => k(t.id)), 'category', 12, ctx);
    expect(built.applied).toBe(2);
    expect(built.skipped).toEqual({ kind_mismatch: 1, not_editable: 1 });
    s = apply(s, built);
    expect(s.undo).toHaveLength(1);
    expect(s.undo[0]?.kind).toBe('bulk');
    expect(rowOf(s, e1.id).tx.categoryId).toBe(12);
    expect(rowOf(s, e2.id).tx.categoryId).toBe(12);
    s = draftReducer(s, { type: 'undo' });
    expect(hasChanges(s)).toBe(false);
  });

  it('a row already holding the value is neither applied nor skipped', () => {
    const e1 = tx({ type: 'expense', categoryId: 12 });
    const e2 = tx({ type: 'expense', categoryId: 10 });
    const built = buildSet(loaded([e1, e2]), [k(e1.id), k(e2.id)], 'category', 12, ctx);
    expect(built.applied).toBe(1);
    expect(built.skipped).toEqual({});
  });

  it('shifts dates keeping the time', () => {
    const a = tx({ type: 'expense', occurredAt: '2026-10-31T20:30:00Z' }); // 01:30 on 1 Nov in Tashkent
    let s = loaded([a]);
    s = apply(s, buildShiftDays(s, [k(a.id)], -1, ctx));
    expect(rowOf(s, a.id).tx.occurredAt).toBe('2026-10-30T20:30:00.000Z');
  });

  it('edits notes in four ways', () => {
    expect(editNote('non', 'replace', 'sut')).toBe('sut');
    expect(editNote('non', 'append', 'sut')).toBe('non sut');
    expect(editNote('', 'append', 'sut')).toBe('sut');
    expect(editNote('non', 'prepend', 'sut')).toBe('sut non');
    expect(editNote('Non va NON (2)', 'findReplace', 'sut', 'non')).toBe('sut va sut (2)');
    expect(editNote('a.b', 'findReplace', 'x', '.')).toBe('axb');
    expect(editNote('abc', 'findReplace', 'x', '')).toBe('abc');
    const a = tx({ type: 'expense', note: 'non' });
    const b = tx({ type: 'expense', note: 'x'.repeat(498) });
    const built = buildNote(loaded([a, b]), [k(a.id), k(b.id)], 'append', 'sut', '', ctx);
    expect(built.applied).toBe(1);
    expect(built.skipped).toEqual({ too_long: 1 });
  });

  it('fills down from the source row', () => {
    const a = tx({ type: 'expense', categoryId: 11 });
    const b = tx({ type: 'expense', categoryId: 10 });
    const c = tx({ type: 'income', categoryId: 20 });
    let s = loaded([a, b, c]);
    const built = buildFill(s, k(a.id), [k(a.id), k(b.id), k(c.id)], 'category', ctx);
    expect(built.applied).toBe(1);
    expect(built.skipped).toEqual({ kind_mismatch: 1 });
    s = apply(s, built);
    expect(s.undo[0]?.kind).toBe('fill');
    expect(rowOf(s, b.id).tx.categoryId).toBe(11);
  });

  it('does not edit a row staged for deletion', () => {
    const a = tx({ type: 'expense' });
    let s = loaded([a]);
    s = apply(s, buildToggleDelete(s, [k(a.id)], ctx));
    expect(buildSet(s, [k(a.id)], 'note', 'x', ctx).skipped).toEqual({ deleted: 1 });
  });
});

describe('deleting', () => {
  it('toggles: stages, then restores', () => {
    const a = tx({ type: 'expense' });
    const b = tx({ type: 'expense' });
    let s = loaded([a, b]);
    s = apply(s, buildToggleDelete(s, [k(a.id)], ctx));
    expect(rowOf(s, a.id).deleted).toBe(true);
    // Mixed selection: the rest is staged too.
    s = apply(s, buildToggleDelete(s, [k(a.id), k(b.id)], ctx));
    expect(draftCounts(s).deleted).toBe(2);
    s = apply(s, buildToggleDelete(s, [k(a.id), k(b.id)], ctx));
    expect(hasChanges(s)).toBe(false);
  });

  it('keeps the pending edit under a deletion', () => {
    const a = tx({ type: 'expense', note: '' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    s = apply(s, buildToggleDelete(s, [k(a.id)], ctx));
    s = apply(s, buildToggleDelete(s, [k(a.id)], ctx));
    expect(rowOf(s, a.id).tx.note).toBe('x');
  });

  it('cannot delete a secret sealed for me', () => {
    const sealed = tx({ type: 'expense', secret: true, createdBy: 2, categoryId: 30 });
    const s = loaded([sealed]);
    const built = buildToggleDelete(s, [k(sealed.id)], ctx);
    expect(built.proposal).toBeNull();
    expect(built.skipped).toEqual({ sealed: 1 });
    expect(buildSet(s, [k(sealed.id)], 'note', 'x', ctx).skipped).toEqual({ sealed: 1 });
  });

  it('my own secret stays editable', () => {
    const mine = tx({ type: 'expense', secret: true, createdBy: ME, categoryId: 12 });
    const s = loaded([mine]);
    expect(buildSet(s, [k(mine.id)], 'note', 'x', ctx).applied).toBe(1);
  });

  it('a fee goes with its transfer and follows its account', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 3, amountMinor: 1_280_000_00, toAmountMinor: 100_00, toCurrency: 'USD' });
    const fee = tx({ type: 'expense', accountId: 1, relatedId: t.id, amountMinor: 5_000_00 });
    let s = loaded([t, fee]);
    expect(buildSet(s, [k(fee.id)], 'account', 2, ctx).skipped).toEqual({ not_editable: 1 });
    s = apply(s, buildSet(s, [k(t.id)], 'account', 2, ctx));
    const feeRow = rowOf(s, fee.id);
    expect(feeRow.tx.accountId).toBe(2);
    expect([...feeRow.changed]).toEqual(['accountId']);
    expect(feeRow.entry).toBeNull();
    s = apply(s, buildToggleDelete(s, [k(t.id)], ctx));
    expect(rowOf(s, fee.id).cascade).toBe(true);
  });

  it('a cashback goes with its expense but keeps an account of its own', () => {
    const spent = tx({ type: 'expense', accountId: 1 });
    const back = tx({ type: 'income', accountId: 1, categoryId: 20, relatedId: spent.id });
    let s = loaded([spent, back]);
    s = apply(s, buildSet(s, [k(spent.id)], 'account', 2, ctx));
    expect(rowOf(s, back.id).tx.accountId).toBe(1);
    expect(buildSet(s, [k(back.id)], 'account', 2, ctx).applied).toBe(1);
    s = apply(s, buildToggleDelete(s, [k(spent.id)], ctx));
    expect(rowOf(s, back.id).cascade).toBe(true);
    expect(rowOf(s, back.id).deleted).toBe(false);
  });
});

describe('undo and redo', () => {
  it('walks commands back and forth; a new command clears redo', () => {
    const a = tx({ type: 'expense', note: '' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'bir', ctx));
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'ikki', ctx));
    s = draftReducer(s, { type: 'undo' });
    expect(rowOf(s, a.id).tx.note).toBe('bir');
    s = draftReducer(s, { type: 'undo' });
    expect(hasChanges(s)).toBe(false);
    expect(draftReducer(s, { type: 'undo' })).toBe(s);
    s = draftReducer(s, { type: 'redo' });
    s = draftReducer(s, { type: 'redo' });
    expect(rowOf(s, a.id).tx.note).toBe('ikki');
    s = draftReducer(s, { type: 'undo' });
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'uch', ctx));
    expect(s.redo).toHaveLength(0);
    expect(draftReducer(s, { type: 'redo' })).toBe(s);
  });

  it('discarding everything is one undoable step', () => {
    const a = tx({ type: 'expense' });
    const b = tx({ type: 'expense' });
    let s = loaded([a, b]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    s = apply(s, buildToggleDelete(s, [k(b.id)], ctx));
    s = apply(s, buildDiscard(s));
    expect(hasChanges(s)).toBe(false);
    s = draftReducer(s, { type: 'undo' });
    expect(draftCounts(s)).toMatchObject({ changed: 1, deleted: 1 });
  });

  it('reverts one row', () => {
    const a = tx({ type: 'expense' });
    const b = tx({ type: 'expense' });
    let s = loaded([a, b]);
    s = apply(s, buildSet(s, [k(a.id), k(b.id)], 'note', 'x', ctx));
    s = apply(s, buildRevert(s, [k(a.id)]));
    expect(rowOf(s, a.id).changed.size).toBe(0);
    expect(rowOf(s, b.id).tx.note).toBe('x');
  });

  it('keeps at most UNDO_LIMIT commands', () => {
    const a = tx({ type: 'expense' });
    let s = loaded([a]);
    for (let i = 0; i < UNDO_LIMIT + 5; i++) s = apply(s, buildSet(s, [k(a.id)], 'note', `n${i}`, ctx));
    expect(s.undo).toHaveLength(UNDO_LIMIT);
  });

  it('undo after a refetch lands on the current saved version', () => {
    const a = tx({ type: 'expense', note: '', amountMinor: 100 });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    // Someone else changed the amount: no overlap, the change rebases.
    const a2 = { ...a, amountMinor: 200, updatedAt: '2026-11-15T10:00:00Z' };
    s = draftReducer(s, { type: 'server', rows: [a2] });
    s = draftReducer(s, { type: 'undo' });
    expect(hasChanges(s)).toBe(false);
    s = draftReducer(s, { type: 'redo' });
    expect(isConflict(s.entries.get(k(a.id)), s.server)).toBe(false);
    expect(rowOf(s, a.id).tx).toMatchObject({ note: 'x', amountMinor: 200 });
  });
});

describe('refetch and rebase', () => {
  const later = '2026-11-16T08:00:00Z';

  it('moves a change onto a version that changed elsewhere in other fields', () => {
    const a = tx({ type: 'expense', note: 'eski', categoryId: 10 });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'category', 12, ctx));
    s = draftReducer(s, { type: 'server', rows: [{ ...a, note: 'yangi', updatedAt: later }] });
    const row = rowOf(s, a.id);
    expect(row.conflict).toBe(false);
    expect(row.tx).toMatchObject({ note: 'yangi', categoryId: 12 });
    expect(s.rebase).toMatchObject({ dropped: 0, conflicts: 0 });
  });

  it('settles a change the server already has', () => {
    const a = tx({ type: 'expense', note: 'eski' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'yangi', ctx));
    s = draftReducer(s, { type: 'server', rows: [{ ...a, note: 'yangi', updatedAt: later }] });
    expect(hasChanges(s)).toBe(false);
  });

  it('flags a change to the same field as a conflict, then resolves it either way', () => {
    const a = tx({ type: 'expense', note: 'eski' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'meniki', ctx));
    s = draftReducer(s, { type: 'server', rows: [{ ...a, note: 'ularniki', updatedAt: later }] });
    expect(rowOf(s, a.id).conflict).toBe(true);
    expect(rowOf(s, a.id).tx.note).toBe('meniki');
    expect(s.rebase).toMatchObject({ conflicts: 1 });
    expect(draftCounts(s).conflicts).toBe(1);

    const theirs = apply(s, buildKeepTheirs(s, [k(a.id)]));
    expect(hasChanges(theirs)).toBe(false);
    expect(rowOf(theirs, a.id).tx.note).toBe('ularniki');

    const mine = apply(s, buildReapply(s, [k(a.id)]));
    expect(rowOf(mine, a.id).conflict).toBe(false);
    expect(rowOf(mine, a.id).tx.note).toBe('meniki');
    expect(mine.entries.get(k(a.id))).toMatchObject({ base: { updatedAt: later } });
  });

  it('treats the money fields as one', () => {
    const a = tx({ type: 'expense', accountId: 1, amountMinor: 100 });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'amount', 300, ctx));
    s = draftReducer(s, { type: 'server', rows: [{ ...a, accountId: 2, updatedAt: later }] });
    expect(rowOf(s, a.id).conflict).toBe(true);
  });

  it('a deletion of a row that changed elsewhere needs a second look', () => {
    const a = tx({ type: 'expense', note: 'x' });
    let s = loaded([a]);
    s = apply(s, buildToggleDelete(s, [k(a.id)], ctx));
    s = draftReducer(s, { type: 'server', rows: [{ ...a, note: 'y', updatedAt: later }] });
    expect(rowOf(s, a.id).conflict).toBe(true);
    expect(rowOf(s, a.id).deleted).toBe(true);
  });

  it('drops changes of rows that are gone and reports them', () => {
    const a = tx({ type: 'expense' });
    const b = tx({ type: 'expense' });
    let s = loaded([a, b]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    s = apply(s, buildToggleDelete(s, [k(b.id)], ctx));
    const seq = s.rebase?.seq ?? 0;
    s = draftReducer(s, { type: 'server', rows: [a] });
    expect(draftCounts(s)).toMatchObject({ changed: 1, deleted: 0 });
    expect(s.rebase).toEqual({ seq: seq + 1, dropped: 1, conflicts: 0 });
  });

  it('a version change with no field change (a fee bumped by its transfer) rebases quietly', () => {
    const a = tx({ type: 'expense', note: '' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    s = draftReducer(s, { type: 'server', rows: [{ ...a, updatedAt: later }] });
    expect(rowOf(s, a.id).conflict).toBe(false);
  });
});

describe('saving and new rows', () => {
  it('takes the written rows and starts over', () => {
    const t = tx({ type: 'transfer', accountId: 1, toAccountId: 3, toAmountMinor: 100, toCurrency: 'USD' });
    const fee = tx({ type: 'expense', relatedId: t.id });
    const a = tx({ type: 'expense', note: '' });
    let s = loaded([t, fee, a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    s = apply(s, buildToggleDelete(s, [k(t.id)], ctx));
    s = draftReducer(s, { type: 'saved', written: [{ ...a, note: 'x', updatedAt: '2026-11-20T09:00:00Z' }], removed: [t.id] });
    expect(hasChanges(s)).toBe(false);
    expect(s.undo).toHaveLength(0);
    expect([...s.server.keys()]).toEqual([a.id]);
    expect(s.server.get(a.id)?.note).toBe('x');
  });

  it('adds rows created in the draft after the saved ones; deleting one removes it', () => {
    const a = tx({ type: 'expense' });
    let s = loaded([a]);
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 500, accountId: 1, categoryId: 10, note: 'yangi' }, 'c-1'));
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 700, accountId: 1, categoryId: 10 }, 'c-2'));
    const list = rows(s);
    expect(list.map((r) => r.key)).toEqual([k(a.id), 'nc-1', 'nc-2']);
    expect(list[1]).toMatchObject({ isNew: true, id: null, tx: { amountMinor: 500, currency: 'UZS', memberId: ME } });
    s = apply(s, buildSet(s, ['nc-1'], 'amount', 900, ctx));
    expect(rows(s)[1]?.tx.amountMinor).toBe(900);
    s = apply(s, buildToggleDelete(s, ['nc-1'], ctx));
    expect(rows(s).map((r) => r.key)).toEqual([k(a.id), 'nc-2']);
    expect(draftCounts(s).created).toBe(1);
  });
});

describe('deriveRows', () => {
  it('reuses row objects whose inputs did not change', () => {
    const a = tx({ type: 'expense' });
    const b = tx({ type: 'expense' });
    let s = loaded([a, b]);
    const cache: DeriveCache = new Map();
    const first = rows(s, cache);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    const second = rows(s, cache);
    expect(second[1]).toBe(first[1]);
    expect(second[0]).not.toBe(first[0]);
  });
});

describe('undo/redo availability', () => {
  /** The same staged changes (by content, not by identity). */
  const sameDraft = (a: DraftState, b: DraftState) =>
    a.entries.size === b.entries.size && [...a.entries].every(([key, entry]) => entryEquals(entry, b.entries.get(key) ?? null));

  /** A small deterministic PRNG (mulberry32), so a failing sequence can be replayed. */
  function prng(seed: number) {
    let a = seed;
    return () => {
      a = (a + 0x6d2b79f5) | 0;
      let t = Math.imul(a ^ (a >>> 15), 1 | a);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }

  it('always says exactly whether pressing it would change the draft', () => {
    const base = [0, 1, 2, 3].map(() => tx({ type: 'expense', note: '' }));
    for (let seed = 1; seed <= 60; seed++) {
      const random = prng(seed);
      const pick = <T,>(list: readonly T[]): T => list[Math.floor(random() * list.length)]!;
      let server = base.map((t) => ({ ...t }));
      let s = loaded(server);
      for (let step = 0; step < 40; step++) {
        const roll = random();
        const row = pick(server);
        if (roll < 0.35) {
          const built = buildSet(s, [k(row.id)], 'note', pick(['a', 'b', '']), ctx);
          if (built.proposal) s = apply(s, built);
        } else if (roll < 0.45) {
          const built = buildToggleDelete(s, [k(row.id)], ctx);
          if (built.proposal) s = apply(s, built);
        } else if (roll < 0.6) {
          s = draftReducer(s, { type: 'undo' });
        } else if (roll < 0.72) {
          s = draftReducer(s, { type: 'redo' });
        } else if (roll < 0.9) {
          // Someone else saves a value (maybe the one the draft holds), or deletes the row.
          if (random() < 0.2 && server.length > 1) server = server.filter((t) => t.id !== row.id);
          else server = server.map((t) => (t.id === row.id ? { ...t, note: pick(['a', 'b', 'c']), updatedAt: `2026-11-20T09:00:0${step % 10}.${String(step).padStart(6, '0')}Z` } : t));
          s = draftReducer(s, { type: 'server', rows: server });
        } else {
          const written = server.filter(() => random() < 0.5);
          s = draftReducer(s, { type: 'saved', written, removed: [] });
        }
        const undone = draftReducer(s, { type: 'undo' });
        const redone = draftReducer(s, { type: 'redo' });
        expect(canUndo(s), `seed ${seed}, step ${step}: undo`).toBe(!sameDraft(undone, s));
        expect(canRedo(s), `seed ${seed}, step ${step}: redo`).toBe(!sameDraft(redone, s));
      }
    }
  });

  it('drops commands a refetch has settled instead of keeping a dead Undo', () => {
    const a = tx({ type: 'expense', note: '' });
    let s = loaded([a]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    expect(canUndo(s)).toBe(true);
    // The same value arrives from the server: the change has settled, nothing is left to undo.
    s = draftReducer(s, { type: 'server', rows: [{ ...a, note: 'x', updatedAt: '2026-11-20T09:00:00.000001Z' }] });
    expect(hasChanges(s)).toBe(false);
    expect(canUndo(s)).toBe(false);
    const after = draftReducer(s, { type: 'undo' });
    expect(after.undo).toHaveLength(0);
    expect(after.entries).toBe(s.entries);
  });
});

describe('saving', () => {
  it('a row that disappeared during the batch (null result) leaves the loaded rows', () => {
    const a = tx({ type: 'expense', note: '' });
    const b = tx({ type: 'expense', note: '' });
    let s = loaded([a, b]);
    s = apply(s, buildSet(s, [k(a.id), k(b.id)], 'note', 'x', ctx));
    s = draftReducer(s, { type: 'saved', written: [{ ...a, note: 'x', updatedAt: '2026-11-20T09:00:00.000002Z' }], removed: [b.id] });
    expect([...s.server.keys()]).toEqual([a.id]);
    expect(hasChanges(s)).toBe(false);
  });

  it('a saved part keeps the rest of the draft, checked against the new rows; history ends', () => {
    const a = tx({ type: 'expense', note: '' });
    const b = tx({ type: 'expense', note: '' });
    let s = loaded([a, b]);
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'x', ctx));
    s = apply(s, buildSet(s, [k(b.id)], 'note', 'y', ctx));
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 5, accountId: 1, categoryId: 10 }, 'c1'));
    const created = { ...tx({ type: 'expense', amountMinor: 5, accountId: 1, categoryId: 10 }) };
    s = draftReducer(s, { type: 'saved', written: [{ ...a, note: 'x', updatedAt: '2026-11-20T09:00:00.000003Z' }, created], removed: [], keys: [k(a.id), 'nc1'] });
    expect([...s.entries.keys()]).toEqual([k(b.id)]);
    expect(s.server.get(created.id)).toBeDefined();
    expect(s.undo).toHaveLength(0);
    expect(canUndo(s)).toBe(false);
  });
});

describe('rows created in the draft', () => {
  it('switches type while new, dropping what no longer fits', () => {
    let s = loaded([]);
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 5, accountId: 1, categoryId: 10 }, 'c1'));
    s = apply(s, buildSetType(s, 'nc1', 'transfer'));
    expect(s.entries.get('nc1')).toMatchObject({ values: { type: 'transfer', amountMinor: 5, accountId: 1 } });
    expect((s.entries.get('nc1') as { values: object }).values).not.toHaveProperty('categoryId');
    s = apply(s, buildSet(s, ['nc1'], 'toAccount', 2, ctx));
    s = apply(s, buildSetType(s, 'nc1', 'income'));
    expect((s.entries.get('nc1') as { values: object }).values).not.toHaveProperty('toAccountId');
    expect(buildSetType(s, 'nc1', 'income').proposal).toBeNull();
    // A saved row's type never changes here.
    const a = tx({ type: 'expense' });
    expect(buildSetType(loaded([a]), k(a.id), 'income').proposal).toBeNull();
  });

  it('a new row may change its account to another currency; a saved row may not', () => {
    const a = tx({ type: 'expense', accountId: 1 });
    let s = loaded([a]);
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 5, accountId: 1, categoryId: 10 }, 'c1'));
    expect(buildSet(s, ['nc1'], 'account', 3, ctx).applied).toBe(1);
    expect(buildSet(s, [k(a.id)], 'account', 3, ctx).skipped).toEqual({ currency: 1 });
  });

  it('stages deletions without ever restoring, and skips sealed rows', () => {
    const a = tx({ type: 'expense' });
    const sealed = tx({ type: 'expense', secret: true, createdBy: 2 });
    let s = loaded([a, sealed]);
    s = apply(s, buildStageDelete(s, [k(a.id), k(sealed.id)], ctx));
    expect(s.entries.get(k(a.id))).toMatchObject({ deleted: true });
    const again = buildStageDelete(s, [k(a.id)], ctx);
    expect(again.proposal).toBeNull();
    expect(buildStageDelete(loaded([sealed]), [k(sealed.id)], ctx).skipped).toEqual({ sealed: 1 });
  });
});

describe('what a step does, and undoing exactly it', () => {
  it('counts edits, deletions, restorations, reverts and new rows added or removed', () => {
    const [a, b, c] = [tx({ type: 'expense', note: 'a' }), tx({ type: 'expense', note: 'b' }), tx({ type: 'expense', note: 'c' })];
    let s = loaded([a, b, c]);
    const note = buildNote(s, [k(a.id), k(b.id)], 'append', 'x', '', ctx);
    expect(summarize(s, note.proposal)).toMatchObject({ edited: 2, deleted: 0, added: 0 });
    s = apply(s, note);
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 500, accountId: 1, categoryId: 10 }, 'c-1'));

    // Delete on a selection with saved rows and a new row: two marked, one simply removed.
    const del = buildToggleDelete(s, [k(b.id), k(c.id), 'nc-1'], ctx);
    expect(summarize(s, del.proposal)).toEqual({ edited: 0, added: 0, deleted: 2, restored: 0, removedNew: 1, reverted: 0 });
    s = apply(s, del);
    expect(summarize(s, buildToggleDelete(s, [k(b.id), k(c.id)], ctx).proposal)).toMatchObject({ restored: 2, deleted: 0 });
    expect(summarize(s, buildRevert(s, [k(a.id)]).proposal)).toMatchObject({ reverted: 1 });
    expect(summarize(s, null)).toMatchObject({ edited: 0, deleted: 0 });
  });

  it('an undo with an id takes back that step only while it is the next one; otherwise nothing', () => {
    const [a, b] = [tx({ type: 'expense', note: 'a' }), tx({ type: 'expense', note: 'b' })];
    let s = loaded([a, b]);
    const bulk = buildNote(s, [k(a.id), k(b.id)], 'append', '!', '', ctx);
    s = draftReducer(s, { type: 'apply', proposal: { ...bulk.proposal!, id: 7 } });
    expect(topUndoId(s)).toBe(7);

    // Something else after it: Undo of step 7 would take back the wrong thing, so it does nothing.
    s = apply(s, buildSet(s, [k(a.id)], 'note', 'keyin', ctx));
    expect(topUndoId(s)).toBeUndefined();
    expect(draftReducer(s, { type: 'undo', id: 7 })).toBe(s);

    s = draftReducer(s, { type: 'undo' });
    expect(topUndoId(s)).toBe(7);
    s = draftReducer(s, { type: 'undo', id: 7 });
    expect(hasChanges(s)).toBe(false);
  });
});
