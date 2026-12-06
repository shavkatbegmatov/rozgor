import { ApiError } from '../../api/errors';
import { archivedCause, errorKey, isOutOfRange } from '../../lib/errorMessage';
import type { CircleKey } from './i18n';

export type CircleAction = 'circle' | 'label' | 'leave' | 'admin' | 'invite' | 'pot' | 'entry' | 'confirm' | 'gap' | 'gapPay';

function fieldNames(error: ApiError): string[] {
  const fields = error.details?.fields;
  return fields && typeof fields === 'object' ? Object.keys(fields) : [];
}

function hasReason(error: ApiError, reason: string): boolean {
  const fields = error.details?.fields;
  return !!fields && typeof fields === 'object' && Object.values(fields as Record<string, unknown>).includes(reason);
}

/**
 * A server error worded for what the user was doing (contract: 409 conflict / last_owner /
 * limit_reached, 422 archived / validation_failed / currency_mismatch); anything else falls back to
 * the common texts.
 */
export function circleErrorKey(error: unknown, action: CircleAction): CircleKey {
  if (error instanceof ApiError) {
    if (error.code === 'last_owner') return 'circle.err.lastAdmin';
    if (error.code === 'conflict') {
      if (action === 'leave') {
        // Contract: leaveCircle's details.reason.
        const reason = error.details?.reason;
        if (reason === 'has_entries') return 'circle.err.hasEntries';
        if (reason === 'custodian') return 'circle.err.custodian';
        if (reason === 'gap') return 'circle.err.gap';
        if (reason === 'unconfirmed_transfers') return 'circle.err.unconfirmed';
        return 'circle.err.openPosition';
      }
      if (action === 'confirm') return 'entry.err.changed';
      // Gaps: closing one half paid; reopening one whose household has left; a queue that moved
      // since the round was shown; a payment that is already there.
      if (action === 'gap') return error.details?.reason === 'unfinished' ? 'gap.err.unfinished' : 'gap.err.reopenLeft';
      if (action === 'gapPay') return error.details?.reason === 'recipient_changed' ? 'gap.err.recipientChanged' : 'gap.err.alreadyPaid';
      // Reopening a pot one of whose households has left the circle.
      if (action === 'pot') return 'pot.err.reopenLeft';
    }
    if (error.code === 'limit_reached') {
      // Contract: details.limit names the limit; the action is the fallback.
      const limit = error.details?.limit;
      if (limit === 'circles') return 'circle.err.limit';
      if (limit === 'circle_households') return 'circle.err.householdsLimit';
      if (limit === 'circle_invites') return 'circle.err.inviteLimit';
      if (limit === 'pots') return 'pot.err.limit';
      if (limit === 'pot_entries') return 'entry.err.limit';
      if (limit === 'pending_transfers') return 'entry.err.pendingLimit';
      if (action === 'circle') return 'circle.err.limit';
      if (action === 'invite') return 'circle.err.inviteLimit';
      if (action === 'pot') return 'pot.err.limit';
    }
    if (error.code === 'archived') {
      // By what the details name: the circle, the pot, or the `record`'s account or category.
      const fields = error.details?.fields;
      const names = fields && typeof fields === 'object' ? Object.keys(fields) : [];
      if (names.includes('circleId')) return 'circle.err.archived';
      if (names.includes('potId')) return 'pot.err.closed';
      if (names.includes('gapId')) return 'gap.err.closed';
      // The household's gap account itself (contract: GapRecord).
      if (names.includes('record') || names.includes('gapRecord')) return 'gap.err.ledgerArchived';
      const cause = archivedCause(error);
      if (cause === 'account') return 'tx.err.accountArchived';
      if (cause === 'category') return 'tx.err.categoryArchived';
      // Unknown: never suggest reopening a pot — the circle may be the archived one.
      return 'pot.err.archivedUnknown';
    }
    if (action === 'gap' && hasReason(error, 'out_of_range') && fieldNames(error).includes('contributionMinor')) return 'gap.err.total';
    if (isOutOfRange(error)) return action === 'entry' ? 'entry.err.outOfRange' : 'error.out_of_range';
    if (error.code === 'currency_mismatch') return 'entry.err.recordCurrency';
    if (error.code === 'validation_failed') {
      if (hasReason(error, 'has_entries')) return 'pot.err.memberHasEntries';
      // Gaps (contract: createGap, updateGap, createGapPayment).
      if (hasReason(error, 'locked')) return 'gap.err.queueLocked';
      if (hasReason(error, 'day_after_28')) return 'gap.err.day';
      if (hasReason(error, 'recipient')) return 'gap.err.recipient';
      if (hasReason(error, 'gap_account')) return 'gap.err.gapAccount';
      const names = fieldNames(error).map((n) => n.split(/[.[]/)[0]!);
      if (action === 'circle' && names.includes('name')) return 'circle.err.name';
      if (action === 'label' && names.includes('label')) return 'circle.err.label';
      if (action === 'pot' && names.includes('title')) return 'pot.err.title';
      if (action === 'pot' && names.includes('members')) return 'pot.err.members';
      if (action === 'entry' && names.includes('amountMinor')) return 'entry.err.amount';
      if (action === 'gap' && names.includes('title')) return 'gap.err.title';
      if (action === 'gap' && names.includes('queue')) return 'gap.err.queue';
      if (action === 'gap' && names.includes('contributionMinor')) return 'gap.err.contribution';
      if (action === 'gap' && names.includes('startsOn')) return 'gap.err.startsOn';
      if (names.includes('gapRecord') || (action === 'gapPay' && names.includes('record'))) return 'gap.err.recordAccount';
      if (names.includes('record')) return 'entry.err.record';
    }
  }
  return errorKey(error);
}
