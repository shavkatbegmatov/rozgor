/**
 * What became of a batch that did not come back written — refused, or sent a second time after an
 * answer was lost: each update and delete it carried, judged by the rows as they are now. The screen
 * uses it to say exactly what could not be applied and why, and to claim "saved" only when every
 * change of the batch is in place as it was sent.
 *
 * Creates cannot be checked this way (a saved row does not show the `clientId` it was created with);
 * they need no check either: sending one again never writes it twice.
 */
import type { Transaction, TransactionBatchOperation } from '../../../api/types';
import { sameValue } from './draft';
import { PATCH_FIELDS, patchValue, type PatchField } from './types';

/** How a row stands now: found (in the period's list or outside it), gone (404), or not known. */
export type RowNow = { readonly tx: Transaction; readonly listed: boolean } | 'gone' | 'unknown';

export type Fate =
  /** Untouched since the draft saw it: the change simply was not applied. */
  | 'pending'
  /** The row already is what the operation asked for (an earlier attempt went through). */
  | 'asSent'
  /** Changed elsewhere, to something else. */
  | 'changed'
  /** An update of a row that was deleted elsewhere. */
  | 'deleted'
  /** The row is no longer in the period (changed elsewhere to another date). */
  | 'moved'
  /** Not in the period's list, and not looked up. */
  | 'unknown';

export type FateCounts = Record<Fate, number>;

export interface BatchCheck {
  /** Per update or delete, by transaction id. */
  readonly fates: ReadonlyMap<number, Fate>;
  readonly counts: FateCounts;
  /** Updates and deletes in the batch. */
  readonly checked: number;
  readonly creates: number;
  /** There was something to check, and every update and delete is in place as sent. */
  readonly applied: boolean;
}

const noteText = (v: unknown) => (typeof v === 'string' ? v.trim() : '');

/** The server trims notes; everything else must be the value that was sent. */
function sameSent(field: PatchField, sent: unknown, now: unknown): boolean {
  if (field === 'note') return noteText(sent) === noteText(now);
  return sameValue(field, sent, now);
}

function patchInPlace(patch: Record<string, unknown>, tx: Transaction): boolean {
  return PATCH_FIELDS.every((f) => patch[f] === undefined || sameSent(f, patch[f], patchValue(tx, f)));
}

export function fateOf(op: Exclude<TransactionBatchOperation, { op: 'create' }>, now: RowNow): Fate {
  if (now === 'unknown') return 'unknown';
  if (now === 'gone') return op.op === 'delete' ? 'asSent' : 'deleted';
  const { tx, listed } = now;
  if (op.op === 'update' && patchInPlace(op.patch, tx)) return 'asSent';
  if (!listed) return 'moved';
  return tx.updatedAt === op.expectedUpdatedAt ? 'pending' : 'changed';
}

export function checkBatch(operations: readonly TransactionBatchOperation[], now: (id: number) => RowNow): BatchCheck {
  const fates = new Map<number, Fate>();
  const counts: FateCounts = { pending: 0, asSent: 0, changed: 0, deleted: 0, moved: 0, unknown: 0 };
  let creates = 0;
  for (const op of operations) {
    if (op.op === 'create') {
      creates++;
      continue;
    }
    const fate = fateOf(op, now(op.id));
    fates.set(op.id, fate);
    counts[fate]++;
  }
  const checked = fates.size;
  return { fates, counts, checked, creates, applied: checked > 0 && counts.asSent === checked };
}

/** Ids of the updates and deletes whose rows are not in the period's list (to be looked up one by one). */
export function unlisted(operations: readonly TransactionBatchOperation[], listed: ReadonlyMap<number, Transaction>): number[] {
  const ids: number[] = [];
  for (const op of operations) if (op.op !== 'create' && !listed.has(op.id)) ids.push(op.id);
  return ids;
}
