/**
 * Confirmation requests a save will send. The server asks the receiver of a transfer to confirm it
 * (ledger.confirmTarget): the owner of the receiving account, when that is a real (not virtual)
 * member other than the transaction's author. Counted only where the loaded data tells for sure:
 *
 *   - a transfer created in the draft: author = me, so the receiving account's owner, if a real
 *     member other than me;
 *   - a saved transfer whose amount, accounts or received amount change (the server decides again
 *     only then): the receiving account's owner, if a real member other than the row's author and
 *     other than me (a change by the member who would be asked confirms it right away).
 *
 * Not counted, because the loaded rows cannot tell: an expense or transfer linked to an internal
 * debt (who is asked depends on the debt's two sides, which the workbench does not load).
 */
import type { Account, Member } from '../../../api/types';
import { isConflict, type DraftState } from './draft';
import type { PatchField, RowKey } from './types';

export interface ConfirmContext {
  myMemberId: number;
  account: (id: number | null | undefined) => Account | undefined;
  member: (id: number | null | undefined) => Member | undefined;
}

export interface ConfirmNotice {
  /** Transfers that will ask someone to confirm. */
  total: number;
  /** Per member, in the order first met. */
  byMember: { memberId: number; name: string; count: number }[];
}

const WHAT_IS_CONFIRMED: readonly PatchField[] = ['amountMinor', 'accountId', 'toAccountId', 'toAmountMinor'];

/** `only`: the rows a partial save sends (default: the whole draft). */
export function confirmRequests(state: DraftState, ctx: ConfirmContext, only?: ReadonlySet<RowKey>): ConfirmNotice {
  const counts = new Map<number, number>();
  const ask = (toAccountId: number | null | undefined, author: number) => {
    if (toAccountId === null || toAccountId === undefined) return;
    const owner = ctx.account(toAccountId)?.ownerMemberId ?? null;
    if (owner === null || owner === author || owner === ctx.myMemberId) return;
    const member = ctx.member(owner);
    if (!member || member.isVirtual) return;
    counts.set(owner, (counts.get(owner) ?? 0) + 1);
  };
  for (const [key, entry] of state.entries) {
    if (only && !only.has(key)) continue;
    if (entry.kind === 'new') {
      if (entry.values.type === 'transfer') ask(entry.values.toAccountId, ctx.myMemberId);
      continue;
    }
    if (entry.deleted || isConflict(entry, state.server)) continue;
    const saved = state.server.get(entry.id);
    if (!saved || saved.type !== 'transfer' || saved.debtId !== null) continue;
    if (!WHAT_IS_CONFIRMED.some((f) => entry.patch[f] !== undefined)) continue;
    ask(entry.patch.toAccountId ?? saved.toAccountId, saved.createdBy);
  }
  const byMember = [...counts].map(([memberId, count]) => ({ memberId, name: ctx.member(memberId)?.displayName ?? '…', count }));
  return { total: byMember.reduce((n, m) => n + m.count, 0), byMember };
}
