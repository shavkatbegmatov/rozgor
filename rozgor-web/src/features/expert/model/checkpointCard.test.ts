import { describe, expect, it } from 'vitest';
import type { AccountCheckpoint, AccountCheckpointChange, AccountCheckpointDetail } from '../../../api/types';
import { CARD_LIST_CAP, culprits, isBoundaryMove, needsDetail, unmarkedMatters } from './checkpointCard';

type Marks = AccountCheckpoint['interval']['marks'];
type Lists = Pick<AccountCheckpointDetail, 'changes' | 'changesTruncated' | 'unmarkedTransactionIds' | 'unmarkedTruncated'>;

const NO_MARKS: Marks = { ok: 0, changed: 0, moved: 0, deleted: 0, unmarked: 0 };

function checkpoint(marks: Partial<Marks>, reconciledAt: string | null = null): AccountCheckpoint {
  return {
    id: 7,
    accountId: 1,
    at: '2026-11-30T18:59:59.999Z',
    balanceMinor: 0,
    note: '',
    createdBy: 1,
    createdAt: '2026-12-01T09:00:00Z',
    reconciledAt,
    reconciledBy: reconciledAt === null ? null : 1,
    ledgerBalanceMinor: 0,
    diffMinor: 0,
    status: reconciledAt === null ? 'balanced' : 'reconciled',
    interval: { from: null, count: 0, inMinor: 0, outMinor: 0, ledgerDeltaMinor: 0, statedDeltaMinor: 0, diffMinor: 0, marks: { ...NO_MARKS, ...marks } },
  };
}

const AT = '2026-11-10T07:00:00Z';

/** A change of one transaction; `moved` keeps the row in place unless `current` says otherwise. */
function change(state: AccountCheckpointChange['state'], id: number | null, current: string | null = AT): AccountCheckpointChange {
  return {
    state,
    transactionId: id,
    confirmedAmountMinor: -694_000,
    confirmedOccurredAt: AT,
    currentAmountMinor: state === 'deleted' ? null : state === 'changed' ? -700_000 : -694_000,
    currentOccurredAt: state === 'deleted' ? null : current,
  };
}

const lists = (changes: AccountCheckpointChange[], unmarked: number[] = [], cut: Partial<Pick<Lists, 'changesTruncated' | 'unmarkedTruncated'>> = {}): Lists => ({
  changes,
  changesTruncated: cut.changesTruncated ?? false,
  unmarkedTransactionIds: unmarked,
  unmarkedTruncated: cut.unmarkedTruncated ?? false,
});

const range = (from: number, n: number) => Array.from({ length: n }, (_, i) => from + i);

describe('isBoundaryMove', () => {
  it('is a moved mark whose row sits where it was confirmed', () => {
    expect(isBoundaryMove(change('moved', 1))).toBe(true);
    // The same instant written differently is still the same instant.
    expect(isBoundaryMove(change('moved', 1, '2026-11-10T12:00:00+05:00'))).toBe(true);
  });

  it('is not a row that really moved, nor a change or a deletion', () => {
    expect(isBoundaryMove(change('moved', 1, '2026-11-12T07:00:00Z'))).toBe(false);
    expect(isBoundaryMove(change('changed', 1))).toBe(false);
    expect(isBoundaryMove(change('deleted', null))).toBe(false);
  });
});

describe('culprits: a checkpoint that split a reconciled interval', () => {
  it('names none of the rows the boundary moved past — it only counts them', () => {
    const c = checkpoint({ moved: 192 });
    const view = culprits(c, lists(range(1, 192).map((id) => change('moved', id))));
    expect(view.listed).toEqual([]);
    expect(view.more).toBe(0);
    expect(view.boundary).toBe(192);
    // Nothing to pin: nothing happened to those rows.
    expect(view.ids).toEqual([]);
  });

  it('still names what really changed among them, and only that', () => {
    const c = checkpoint({ moved: 4, changed: 1, deleted: 1 });
    const real = change('moved', 3, '2026-11-11T07:00:00Z');
    const view = culprits(c, lists([change('moved', 1), change('changed', 2), real, change('moved', 4), change('deleted', null)]));
    expect(view.listed.map((ch) => [ch.state, ch.transactionId])).toEqual([
      ['changed', 2],
      ['moved', 3],
      ['deleted', null],
    ]);
    expect(view.boundary).toBe(2);
    expect(view.ids).toEqual([2, 3]);
  });
});

describe('culprits: a short list', () => {
  it(`names at most ${CARD_LIST_CAP} changes and counts the rest; the grid gets all of them`, () => {
    const c = checkpoint({ changed: 30 }, '2026-12-01T10:00:00Z');
    const view = culprits(c, lists(range(1, 30).map((id) => change('changed', id))));
    expect(view.listed).toHaveLength(CARD_LIST_CAP);
    expect(view.listed[0]!.transactionId).toBe(1);
    expect(view.more).toBe(30 - CARD_LIST_CAP);
    expect(view.ids).toEqual(range(1, 30));
  });

  it('counts the rest after leaving out the boundary moves', () => {
    const c = checkpoint({ changed: 12, moved: 50 });
    const changes = [...range(1, 50).map((id) => change('moved', id)), ...range(100, 12).map((id) => change('changed', id))];
    const view = culprits(c, lists(changes), 10);
    expect(view.listed.map((ch) => ch.transactionId)).toEqual(range(100, 10));
    expect(view.more).toBe(2);
    expect(view.boundary).toBe(50);
  });

  it('says when the server cut its list', () => {
    const c = checkpoint({ changed: 250 }, '2026-12-01T10:00:00Z');
    expect(culprits(c, lists(range(1, 200).map((id) => change('changed', id)), [], { changesTruncated: true })).changesTruncated).toBe(true);
  });
});

describe('culprits: unmarked rows', () => {
  it('are noise in a fresh interval: never reconciled, no marks at all', () => {
    const c = checkpoint({ unmarked: 203 });
    expect(unmarkedMatters(c)).toBe(false);
    expect(needsDetail(c)).toBe(false);
    const view = culprits(c, lists([], range(1, 200), { unmarkedTruncated: true }));
    expect(view.unmarked).toBeNull();
    expect(view.unmarkedTruncated).toBe(false);
    expect(view.ids).toEqual([]);
  });

  it('are what broke a reconciled checkpoint', () => {
    const c = checkpoint({ ok: 40, unmarked: 3 }, '2026-12-01T10:00:00Z');
    expect(needsDetail(c)).toBe(true);
    const view = culprits(c, lists([], [5, 6, 7]));
    expect(view.unmarked).toBe(3);
    expect(view.ids).toEqual([5, 6, 7]);
  });

  it('matter once the interval carries marks, even before this checkpoint is reconciled', () => {
    // Rows added to a stretch an earlier checkpoint had checked.
    const c = checkpoint({ moved: 20, unmarked: 2 });
    expect(unmarkedMatters(c)).toBe(true);
    const view = culprits(c, lists(range(1, 20).map((id) => change('moved', id)), [30, 31]));
    expect(view.unmarked).toBe(2);
    expect(view.ids).toEqual([30, 31]);
  });

  it('count every unmarked row, not only the ones the detail lists', () => {
    const c = checkpoint({ ok: 1, unmarked: 211 }, '2026-12-01T10:00:00Z');
    const view = culprits(c, lists([], range(1, 200), { unmarkedTruncated: true }));
    expect(view.unmarked).toBe(211);
    expect(view.unmarkedTruncated).toBe(true);
  });
});

describe('needsDetail', () => {
  it('reads the detail only when there is something to name', () => {
    expect(needsDetail(checkpoint({}))).toBe(false);
    expect(needsDetail(checkpoint({ ok: 10 }, '2026-12-01T10:00:00Z'))).toBe(false);
    expect(needsDetail(checkpoint({ changed: 1 }))).toBe(true);
    expect(needsDetail(checkpoint({ moved: 1 }))).toBe(true);
    expect(needsDetail(checkpoint({ deleted: 1 }))).toBe(true);
  });
});
