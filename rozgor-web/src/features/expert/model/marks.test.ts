import { describe, expect, it } from 'vitest';
import type { AccountCheckpoint, Transaction } from '../../../api/types';
import { buildMerge, buildSplit } from '../tools/splitMerge';
import { buildAdd, buildFill, buildNote, buildSet, buildShiftDays, buildToggleDelete, type DraftState, type GridRow } from './draft';
import {
  checkpointAt,
  checkpointDayTime,
  checkpointRefs,
  checkpointsIn,
  dayTimeAt,
  intervalPeriod,
  markFacet,
  markImpact,
  rowMarks,
  touchedAccounts,
  type MarkContext,
  type RowMarks,
} from './marks';
import { ME, accounts, apply, gridRows, loaded, rulesContext, tx } from './testkit';

// Asia/Tashkent is UTC+5: local midnight of the 6th is 19:00Z on the 5th.
const C1 = { id: 501, at: '2026-11-05T19:00:00Z', reconciled: true }; // account 1, end of 05.11
const C2 = { id: 502, at: '2026-11-12T19:00:00Z', reconciled: false }; // account 1, end of 12.11
const C3 = { id: 503, at: '2026-11-08T19:00:00Z', reconciled: true }; // account 2, end of 08.11

function context(known = true): MarkContext {
  const refs = (list: typeof C1[]) => list.map((c) => ({ id: c.id, at: Date.parse(c.at), reconciled: c.reconciled }));
  const until: Record<number, string> = { 1: C1.at, 2: C3.at };
  return {
    checkpoints: known ? new Map([[1, refs([C1, C2])], [2, refs([C3])]]) : new Map(),
    reconciledUntil: (id) => (until[id] ? Date.parse(until[id]) : null),
  };
}

const mark = (accountId: number, checkpointId: number, amountMinor: number, occurredAt: string, state: 'ok' | 'changed' | 'moved' = 'ok') => ({ accountId, checkpointId, state, amountMinor, occurredAt });

const AT_A = '2026-11-03T05:00:00Z';
const a = tx({ type: 'expense', amountMinor: 100_000, accountId: 1, occurredAt: AT_A, reconciled: [mark(1, C1.id, -100_000, AT_A)] });
const half = tx({
  type: 'transfer',
  amountMinor: 50_000,
  accountId: 2,
  toAccountId: 1,
  toAmountMinor: 50_000,
  toCurrency: 'UZS',
  categoryId: null,
  occurredAt: '2026-11-04T05:00:00Z',
  reconciled: [mark(1, C1.id, 50_000, '2026-11-04T05:00:00Z')],
});
const both = tx({
  type: 'transfer',
  amountMinor: 20_000,
  accountId: 2,
  toAccountId: 1,
  toAmountMinor: 20_000,
  toCurrency: 'UZS',
  categoryId: null,
  occurredAt: '2026-11-04T06:00:00Z',
  reconciled: [mark(1, C1.id, 20_000, '2026-11-04T06:00:00Z'), mark(2, C3.id, -20_000, '2026-11-04T06:00:00Z')],
});
const changed = tx({ type: 'expense', amountMinor: 7_000, accountId: 1, occurredAt: '2026-11-02T05:00:00Z', reconciled: [mark(1, C1.id, -6_000, '2026-11-02T05:00:00Z', 'changed')] });
const moved = tx({ type: 'expense', amountMinor: 8_000, accountId: 1, occurredAt: '2026-11-04T07:00:00Z', reconciled: [mark(1, 499, -8_000, '2026-11-04T07:00:00Z', 'moved')] });
const plain = tx({ type: 'expense', amountMinor: 9_000, accountId: 1, occurredAt: '2026-11-03T08:00:00Z' });

const base = loaded([a, half, both, changed, moved, plain]);
const rowOf = (state: DraftState, t: Transaction | string): GridRow => gridRows(state).find((r) => r.key === (typeof t === 'string' ? t : `t${t.id}`))!;
const reading = (m: RowMarks) => {
  switch (m.kind) {
    case 'none':
    case 'ok':
      return m.kind;
    case 'partial':
      return `partial ${m.missing.join(',')}`;
    case 'broken':
      return `broken ${m.broken.map((b) => b.why).join(',')}`;
    case 'warn':
      return ['warn', ...m.losses.map((l) => l.why), ...m.enters.map((id) => `enters ${id}`)].join(' ');
  }
};

describe('a row in the mark column', () => {
  it.each([
    ['a row with every mark holding', a, 'ok'],
    ['a transfer checked on one side only', half, 'partial 2'],
    ['a transfer checked on both sides', both, 'ok'],
    ['the server says changed', changed, 'broken changed'],
    ['the server says moved (a finer checkpoint, not yet confirmed)', moved, 'broken moved'],
    ['no marks', plain, 'none'],
  ])('%s', (_, t, want) => {
    expect(reading(rowMarks(rowOf(base, t), context()))).toBe(want);
  });

  it('touches the accounts money moves on', () => {
    expect(touchedAccounts(half)).toEqual([2, 1]);
    expect(touchedAccounts(tx({ type: 'debt_charge', accountId: null }))).toEqual([]);
  });
});

describe('what a draft change costs', () => {
  const ctx = rulesContext();
  const k = `t${a.id}`;
  const cases: [string, (s: DraftState) => DraftState, string][] = [
    ['an amount', (s) => apply(s, buildSet(s, [k], 'amount', 120_000, ctx)), 'warn changed'],
    ['a category', (s) => apply(s, buildSet(s, [k], 'category', 12, ctx)), 'ok'],
    ['a note (bulk)', (s) => apply(s, buildNote(s, [k], 'replace', 'bozor', '', ctx)), 'ok'],
    ['a member', (s) => apply(s, buildSet(s, [k], 'member', 2, ctx)), 'ok'],
    ['a time on the same day', (s) => apply(s, buildSet(s, [k], 'time', '21:30', ctx)), 'ok'],
    ['a day inside the interval', (s) => apply(s, buildSet(s, [k], 'date', '2026-11-04', ctx)), 'ok'],
    ['a day across the checkpoint', (s) => apply(s, buildSet(s, [k], 'date', '2026-11-07', ctx)), 'warn moved'],
    ['a day past the last checkpoint', (s) => apply(s, buildSet(s, [k], 'date', '2026-11-14', ctx)), 'warn moved'],
    ['days shifted in bulk', (s) => apply(s, buildShiftDays(s, [k], 3, ctx)), 'warn moved'],
    // Account 2 is reconciled up to 08.11: the row now lands in its reconciled period, unmarked.
    ['the account', (s) => apply(s, buildSet(s, [k], 'account', 2, ctx)), 'warn changed enters 2'],
    ['a fill from another row', (s) => apply(s, buildFill(s, `t${plain.id}`, [k], 'amount', ctx)), 'warn changed'],
    ['a deletion', (s) => apply(s, buildToggleDelete(s, [k], ctx)), 'warn deleted'],
  ];
  it.each(cases)('%s', (_, change, want) => {
    expect(reading(rowMarks(rowOf(change(base), a), context()))).toBe(want);
  });

  it('a cross-currency transfer: the received amount is the receiving side’s mark, the sent one is not', () => {
    const cross = tx({
      type: 'transfer',
      amountMinor: 1_000,
      currency: 'USD',
      accountId: 3,
      toAccountId: 1,
      toAmountMinor: 125_000,
      toCurrency: 'UZS',
      categoryId: null,
      occurredAt: '2026-11-04T09:00:00Z',
      reconciled: [mark(1, C1.id, 125_000, '2026-11-04T09:00:00Z')],
    });
    const s0 = loaded([cross]);
    const received = apply(s0, buildSet(s0, [`t${cross.id}`], 'toAmount', 126_000, ctx));
    expect(reading(rowMarks(rowOf(received, cross), context()))).toBe('warn changed');
    const sent = apply(s0, buildSet(s0, [`t${cross.id}`], 'amount', 1_100, ctx));
    expect(reading(rowMarks(rowOf(sent, cross), context()))).toBe('partial 3');
  });

  it('the fee row of a transfer staged for deletion goes with it', () => {
    const row = { ...rowOf(base, a), cascade: true };
    expect(reading(rowMarks(row, context()))).toBe('warn deleted');
  });

  it('mends what the server calls broken when the draft puts it back', () => {
    const s = apply(base, buildSet(base, [`t${changed.id}`], 'amount', 6_000, ctx));
    expect(reading(rowMarks(rowOf(s, changed), context()))).toBe('ok');
  });

  it('while the account’s checkpoints load: a new time may have crossed one, the same time keeps the server’s word', () => {
    const later = apply(base, buildSet(base, [k], 'time', '21:30', ctx));
    expect(reading(rowMarks(rowOf(later, a), context(false)))).toBe('warn moved');
    const money = apply(base, buildSet(base, [k], 'amount', 90_000, ctx));
    expect(reading(rowMarks(rowOf(money, a), context(false)))).toBe('warn changed');
    // A mark that no longer holds is not a loss: the row reads as broken, the way it is now.
    const worse = apply(base, buildSet(base, [`t${moved.id}`], 'amount', 9_000, ctx));
    expect(reading(rowMarks(rowOf(worse, moved), context(false)))).toBe('broken changed');
    const note = apply(base, buildSet(base, [`t${moved.id}`], 'note', 'x', ctx));
    expect(reading(rowMarks(rowOf(note, moved), context(false)))).toBe('broken moved');
  });

  it('a new row in a reconciled interval enters it; elsewhere it does not', () => {
    const add = (s: DraftState, occurredAt: string, id: string) => apply(s, buildAdd(s, { type: 'expense', amountMinor: 1_000, accountId: 1, categoryId: 10, occurredAt, memberId: ME, note: '' }, id));
    let s = add(base, '2026-11-04T05:00:00Z', 'x');
    s = add(s, '2026-11-10T05:00:00Z', 'y');
    s = add(s, '2026-11-14T05:00:00Z', 'z');
    expect(['nx', 'ny', 'nz'].map((key) => reading(rowMarks(rowOf(s, key), context())))).toEqual(['warn enters 1', 'none', 'none']);
    // Without the list, `reconciledUntil` stands in.
    expect(['nx', 'ny'].map((key) => reading(rowMarks(rowOf(s, key), context(false))))).toEqual(['warn enters 1', 'none']);
    // An unmarked saved row moved into the reconciled period enters it too.
    const into = apply(base, buildSet(base, [`t${plain.id}`], 'account', 2, ctx));
    expect(reading(rowMarks(rowOf(into, plain), context()))).toBe('warn enters 2');
  });

  it('split: the kept part changes, the new parts enter the reconciled period', () => {
    const sctx = { ...ctx, account: (id: number | null | undefined) => accounts.find((x) => x.id === id) };
    const parts = [
      { amountMinor: 60_000, categoryId: 11, memberId: ME, note: '' },
      { amountMinor: 40_000, categoryId: 12, memberId: ME, note: '' },
    ];
    const s = apply(base, buildSplit(base, k, parts, ['p2'], 'b1', sctx)!);
    expect([reading(rowMarks(rowOf(s, a), context())), reading(rowMarks(rowOf(s, 'np2'), context()))]).toEqual(['warn changed', 'warn enters 1']);
  });

  it('merge: the kept row changes, the others are deleted', () => {
    const rows = [rowOf(base, a), rowOf(base, plain)];
    const s = apply(base, buildMerge(base, rows, { occurredAt: AT_A, categoryId: 10, memberId: ME, note: '' }, 'm1', ctx)!);
    const kept = a.id < plain.id ? a : plain;
    const gone = kept === a ? plain : a;
    expect(reading(rowMarks(rowOf(s, kept), context()))).toBe(kept === a ? 'warn changed' : 'warn enters 1');
    expect(rowOf(s, gone).deleted).toBe(true);
    expect(markImpact(gridRows(s), context())).toEqual({ losing: 1, entering: kept === a ? 0 : 1 });
  });

  it('counts the rows a save costs', () => {
    let s = apply(base, buildSet(base, [k], 'amount', 120_000, ctx));
    s = apply(s, buildToggleDelete(s, [`t${both.id}`], ctx));
    s = apply(s, buildSet(s, [`t${half.id}`], 'note', 'x', ctx));
    s = apply(s, buildAdd(s, { type: 'expense', amountMinor: 1_000, accountId: 1, categoryId: 10, occurredAt: '2026-11-04T05:00:00Z', memberId: ME, note: '' }, 'n'));
    expect(markImpact(gridRows(s), context())).toEqual({ losing: 2, entering: 1 });
    // A part: only its rows count.
    expect(markImpact(gridRows(s), context(), new Set([k]))).toEqual({ losing: 1, entering: 0 });
    expect(markImpact(gridRows(s), context(), new Set(['nn']))).toEqual({ losing: 0, entering: 1 });
  });

  it('a part that deletes a transfer takes its fee along', () => {
    const fee: GridRow = { ...rowOf(base, a), cascade: true, saved: { ...a, relatedId: both.id } };
    expect(markImpact([fee], context(), new Set([`t${both.id}`]))).toEqual({ losing: 1, entering: 0 });
    expect(markImpact([fee], context(), new Set([`t${half.id}`]))).toEqual({ losing: 0, entering: 0 });
  });
});

describe('the mark facet', () => {
  it('reads the server’s state (a row being edited does not jump)', () => {
    const s = apply(base, buildSet(base, [`t${a.id}`], 'amount', 1, rulesContext()));
    expect([a, half, changed, moved, plain].map((t) => markFacet(rowOf(s, t)))).toEqual(['reconciled', 'reconciled', 'changed', 'changed', 'unreconciled']);
  });
});

describe('checkpoint instants in the household zone', () => {
  it.each([
    ['2026-11-05', null, '2026-11-05T19:00:00.000Z'], // end of day: the next day's 00:00 (+05:00)
    ['2026-11-05', '', '2026-11-05T19:00:00.000Z'],
    ['2026-11-05', '14:30', '2026-11-05T09:30:00.000Z'],
    ['2026-11-05', '9:05', '2026-11-05T04:05:00.000Z'],
    ['2026-12-31', null, '2026-12-31T19:00:00.000Z'],
    ['2026-11-05', '24:00', null],
    ['2026-11-05', '12:60', null],
    ['2026-11-05', '12', null],
    ['2026-13-01', null, null],
  ])('%s %s → %s', (day, time, want) => {
    expect(checkpointAt(day, time, 'Asia/Tashkent')).toBe(want);
  });

  it('an opening balance without a time starts its day', () => {
    expect(dayTimeAt('2026-11-01', '', 'Asia/Tashkent', 'start')).toBe('2026-10-31T19:00:00.000Z');
    expect(dayTimeAt('2026-11-01', '08:15', 'Asia/Tashkent', 'start')).toBe('2026-11-01T03:15:00.000Z');
    expect(dayTimeAt('2026-11-01', '8 15', 'Asia/Tashkent', 'start')).toBeNull();
  });

  it('reads an instant back for editing: midnight is the end of the previous day', () => {
    expect(checkpointDayTime('2026-11-05T19:00:00Z', 'Asia/Tashkent')).toEqual({ day: '2026-11-05', time: null });
    expect(checkpointDayTime('2026-11-05T09:30:00Z', 'Asia/Tashkent')).toEqual({ day: '2026-11-05', time: '14:30' });
    // The same instant in another zone is another day.
    expect(checkpointDayTime('2026-11-05T19:00:00Z', 'Europe/Moscow')).toEqual({ day: '2026-11-05', time: '22:00' });
  });
});

describe('an interval as a workbench period', () => {
  it.each([
    ['inside 400 days', '2026-11-05T19:00:00Z', '2026-11-12T19:00:00Z', { from: '2026-11-06', to: '2026-11-12' }, false],
    ['the first checkpoint: from the beginning, cut to 400 days', null, '2026-11-12T19:00:00Z', { from: '2025-10-09', to: '2026-11-12' }, true],
    ['longer than 400 days', '2024-01-01T00:00:00Z', '2026-11-12T19:00:00Z', { from: '2025-10-09', to: '2026-11-12' }, true],
    ['an instant inside a day', '2026-11-05T09:30:00Z', '2026-11-06T09:30:00Z', { from: '2026-11-05', to: '2026-11-06' }, false],
  ])('%s', (_, from, at, period, clamped) => {
    expect(intervalPeriod(from, at, 'Asia/Tashkent')).toEqual({ period, clamped });
  });
});

describe('checkpoints for the grid', () => {
  const cp = (id: number, at: string, reconciledAt: string | null = null) => ({ id, at, reconciledAt }) as AccountCheckpoint;
  it('sorts each account’s list and keeps whether it is reconciled', () => {
    const refs = checkpointRefs(new Map([[1, [cp(2, '2026-11-12T19:00:00Z'), cp(1, '2026-11-05T19:00:00Z', '2026-11-06T00:00:00Z')]]]));
    expect(refs.get(1)).toEqual([
      { id: 1, at: Date.parse('2026-11-05T19:00:00Z'), reconciled: true },
      { id: 2, at: Date.parse('2026-11-12T19:00:00Z'), reconciled: false },
    ]);
  });
  it('picks the ones inside the loaded range, both ends included', () => {
    const list = [cp(1, '2026-10-31T19:00:00Z'), cp(2, '2026-11-05T19:00:00Z'), cp(3, '2026-11-30T19:00:00Z')];
    expect(checkpointsIn(list, { from: '2026-10-31T19:00:00Z', to: '2026-11-30T18:59:59.999Z' }).map((c) => c.id)).toEqual([1, 2]);
  });
});
