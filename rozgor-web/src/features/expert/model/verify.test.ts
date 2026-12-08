import { describe, expect, it } from 'vitest';
import type { TransactionBatchOperation } from '../../../api/types';
import { tx } from './testkit';
import { checkBatch, fateOf, unlisted, type RowNow } from './verify';

const V1 = '2026-11-14T10:00:05.000001Z';
const V2 = '2026-11-14T10:00:09.000002Z';

describe('what became of a batch that did not come back written', () => {
  const row = tx({ type: 'expense', note: 'eski', amountMinor: 5000, updatedAt: V1 });
  const update: TransactionBatchOperation = { op: 'update', id: row.id, expectedUpdatedAt: V1, patch: { note: 'yangi' } };
  const remove: TransactionBatchOperation = { op: 'delete', id: row.id, expectedUpdatedAt: V1 };
  const at = (over: Partial<typeof row>, listed = true): RowNow => ({ tx: { ...row, ...over }, listed });

  it('an update: untouched, in place as sent, changed elsewhere, deleted, moved out of the period', () => {
    expect(fateOf(update, at({}))).toBe('pending');
    expect(fateOf(update, at({ note: 'yangi', updatedAt: V2 }))).toBe('asSent');
    // The server trims notes: still what was sent.
    expect(fateOf({ ...update, patch: { note: ' yangi ' } }, at({ note: 'yangi', updatedAt: V2 }))).toBe('asSent');
    expect(fateOf(update, at({ note: 'boshqa', updatedAt: V2 }))).toBe('changed');
    expect(fateOf(update, 'gone')).toBe('deleted');
    expect(fateOf(update, at({ updatedAt: V2, occurredAt: '2026-03-01T07:00:00Z' }, false))).toBe('moved');
    // This very batch moved it out of the period: in place.
    expect(fateOf({ ...update, patch: { occurredAt: '2026-03-01T12:00:00+05:00' } }, at({ occurredAt: '2026-03-01T07:00:00Z', updatedAt: V2 }, false))).toBe('asSent');
    expect(fateOf(update, 'unknown')).toBe('unknown');
  });

  it('a delete: gone is in place; still there is untouched or changed', () => {
    expect(fateOf(remove, 'gone')).toBe('asSent');
    expect(fateOf(remove, at({}))).toBe('pending');
    expect(fateOf(remove, at({ amountMinor: 7000, updatedAt: V2 }))).toBe('changed');
    expect(fateOf(remove, at({}, false))).toBe('moved');
  });

  it('"applied" only when every update and delete is in place; creates are counted, not judged', () => {
    const other = tx({ type: 'expense', note: '', updatedAt: V1 });
    const ops: TransactionBatchOperation[] = [
      update,
      { op: 'delete', id: other.id, expectedUpdatedAt: V1 },
      { op: 'create', transaction: { type: 'expense', amountMinor: 100, clientId: 'c1' } },
    ];
    const now = (written: boolean) => (id: number): RowNow => (id === row.id ? at(written ? { note: 'yangi', updatedAt: V2 } : {}) : written ? 'gone' : { tx: other, listed: true });
    const done = checkBatch(ops, now(true));
    expect(done).toMatchObject({ applied: true, checked: 2, creates: 1, counts: { asSent: 2, pending: 0 } });
    const notYet = checkBatch(ops, now(false));
    expect(notYet).toMatchObject({ applied: false, counts: { pending: 2 } });
    // Only creates: nothing to judge, never "applied".
    expect(checkBatch([ops[2]!], now(true))).toMatchObject({ applied: false, checked: 0, creates: 1 });
  });

  it('rows to look up one by one: updates and deletes missing from the list', () => {
    const ops: TransactionBatchOperation[] = [update, { op: 'delete', id: 999, expectedUpdatedAt: V1 }, { op: 'create', transaction: { type: 'expense', amountMinor: 1, clientId: 'c' } }];
    expect(unlisted(ops, new Map([[row.id, row]]))).toEqual([999]);
  });
});
