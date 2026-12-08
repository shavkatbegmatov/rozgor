/** The status column: one state per row, the most urgent first. */
import type { GridRow } from '../model/draft';
import { isSealed } from '../model/rules';
import type { ExpertKey } from '../i18n';

export type RowStatus = 'error' | 'conflict' | 'deleted' | 'cascade' | 'new' | 'changed' | 'locked' | null;

export function rowStatus(row: GridRow, hasError: boolean, myMemberId: number): RowStatus {
  if (hasError) return 'error';
  if (row.conflict) return 'conflict';
  if (row.deleted) return 'deleted';
  if (row.cascade) return 'cascade';
  if (row.isNew) return 'new';
  if (row.changed.size > 0) return 'changed';
  if (isSealed(row.tx, myMemberId)) return 'locked';
  return null;
}

export const STATUS_LABEL: Record<Exclude<RowStatus, null>, ExpertKey> = {
  error: 'expert.status.error',
  conflict: 'expert.status.conflict',
  deleted: 'expert.status.deleted',
  cascade: 'expert.status.cascade',
  new: 'expert.status.new',
  changed: 'expert.status.changed',
  locked: 'expert.status.locked',
};
