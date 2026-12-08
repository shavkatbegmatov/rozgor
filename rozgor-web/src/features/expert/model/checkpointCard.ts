/**
 * What a checkpoint's card says about its interval's rows: which changes it names one by one, which
 * it only counts, and whether the unmarked rows are worth a word. Pure: the card only draws this.
 */
import type { AccountCheckpoint, AccountCheckpointChange, AccountCheckpointDetail } from '../../../api/types';

/** How many changes a side panel names; "Jadvalda koʻrsatish" pins all of them in the grid. */
export const CARD_LIST_CAP = 10;

/** The contract's limit on each of the detail's lists (`changes`, `unmarkedTransactionIds`). */
export const DETAIL_LIST_MAX = 200;

/**
 * A `moved` mark whose row sits exactly where it was confirmed: the interval's boundary moved (a
 * checkpoint was added, moved or deleted around it), not the row. Nothing happened to the row itself.
 */
export function isBoundaryMove(change: AccountCheckpointChange): boolean {
  return change.state === 'moved' && change.currentOccurredAt !== null && Date.parse(change.currentOccurredAt) === Date.parse(change.confirmedOccurredAt);
}

/**
 * Whether the unmarked rows mean anything. Before an interval's first marking every row is unmarked
 * by definition, so a count there is noise. It is information once the checkpoint is reconciled (an
 * unmarked row is then what broke it) or once the interval carries marks (rows were added to a stretch
 * that was checked before).
 */
export function unmarkedMatters(c: AccountCheckpoint): boolean {
  const m = c.interval.marks;
  return c.reconciledAt !== null || m.ok + m.changed + m.moved + m.deleted > 0;
}

/** The card has rows to name: the detail is worth reading. */
export function needsDetail(c: AccountCheckpoint): boolean {
  const m = c.interval.marks;
  return m.changed + m.moved + m.deleted > 0 || (m.unmarked > 0 && unmarkedMatters(c));
}

export interface CulpritsView {
  /** The changes named one by one: at most `cap`, in the server's (time) order. */
  listed: readonly AccountCheckpointChange[];
  /** Changes worth naming beyond `listed` (of the ones the detail carries). */
  more: number;
  /** Rows the boundary moved past (`isBoundaryMove`): counted, never named. */
  boundary: number;
  /** The interval's unmarked rows, or null when the count is noise (`unmarkedMatters`). */
  unmarked: number | null;
  /** Everything worth pinning in the grid: every named-worthy change and, when shown, the unmarked rows. */
  ids: readonly number[];
  /** The server cut its list of changes (at 200): `more` counts only what it sent. */
  changesTruncated: boolean;
  /** The server cut its list of unmarked rows (only said when the count is shown). */
  unmarkedTruncated: boolean;
}

type DetailLists = Pick<AccountCheckpointDetail, 'changes' | 'changesTruncated' | 'unmarkedTransactionIds' | 'unmarkedTruncated'>;

export function culprits(c: AccountCheckpoint, detail: DetailLists, cap = CARD_LIST_CAP): CulpritsView {
  const worth = detail.changes.filter((ch) => !isBoundaryMove(ch));
  const unmarked = c.interval.marks.unmarked > 0 && unmarkedMatters(c) ? c.interval.marks.unmarked : null;
  const ids = worth.flatMap((ch) => (ch.transactionId === null ? [] : [ch.transactionId]));
  if (unmarked !== null) ids.push(...detail.unmarkedTransactionIds);
  return {
    listed: worth.slice(0, cap),
    more: Math.max(0, worth.length - cap),
    boundary: detail.changes.length - worth.length,
    unmarked,
    ids,
    changesTruncated: detail.changesTruncated,
    unmarkedTruncated: unmarked !== null && detail.unmarkedTruncated,
  };
}
