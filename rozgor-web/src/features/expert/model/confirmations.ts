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
 *
 * The same rule counts rows before they reach the draft (`newRowRequests`): a tool that adds many
 * transfers at once says what they will ask before it adds them.
 */
import type { Account, Member } from '../../../api/types';
import type { ExpertT } from '../i18n';
import { isConflict, type DraftState } from './draft';
import type { NewValues, PatchField, RowKey } from './types';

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

/**
 * Who a transfer into `toAccountId` written by `author` asks to confirm (null: nobody): the receiving
 * account's owner, when that is a real member other than the author — and other than me, since a change
 * I make as the one who would be asked confirms it at once.
 */
export function confirmTarget(toAccountId: number | null | undefined, author: number, ctx: ConfirmContext): number | null {
  if (toAccountId === null || toAccountId === undefined) return null;
  const owner = ctx.account(toAccountId)?.ownerMemberId ?? null;
  if (owner === null || owner === author || owner === ctx.myMemberId) return null;
  const member = ctx.member(owner);
  return member && !member.isVirtual ? owner : null;
}

function tally(asked: Iterable<number | null>, ctx: ConfirmContext): ConfirmNotice {
  const counts = new Map<number, number>();
  for (const id of asked) if (id !== null) counts.set(id, (counts.get(id) ?? 0) + 1);
  const byMember = [...counts].map(([memberId, count]) => ({ memberId, name: ctx.member(memberId)?.displayName ?? '…', count }));
  return { total: byMember.reduce((n, m) => n + m.count, 0), byMember };
}

/** `only`: the rows a partial save sends (default: the whole draft). */
export function confirmRequests(state: DraftState, ctx: ConfirmContext, only?: ReadonlySet<RowKey>): ConfirmNotice {
  const asked: (number | null)[] = [];
  for (const [key, entry] of state.entries) {
    if (only && !only.has(key)) continue;
    if (entry.kind === 'new') {
      if (entry.values.type === 'transfer') asked.push(confirmTarget(entry.values.toAccountId, ctx.myMemberId, ctx));
      continue;
    }
    if (entry.deleted || isConflict(entry, state.server)) continue;
    const saved = state.server.get(entry.id);
    if (!saved || saved.type !== 'transfer' || saved.debtId !== null) continue;
    if (!WHAT_IS_CONFIRMED.some((f) => entry.patch[f] !== undefined)) continue;
    asked.push(confirmTarget(entry.patch.toAccountId ?? saved.toAccountId, saved.createdBy, ctx));
  }
  return tally(asked, ctx);
}

/** What rows about to be created in the draft will ask once saved (I am their author). */
export function newRowRequests(rows: Iterable<NewValues>, ctx: ConfirmContext): ConfirmNotice {
  const asked: (number | null)[] = [];
  for (const v of rows) if (v.type === 'transfer') asked.push(confirmTarget(v.toAccountId, ctx.myMemberId, ctx));
  return tally(asked, ctx);
}

/** The notice as one sentence ("… 3 ta oʻtkazma …: Jasur — 2 ta, Malika — 1 ta"); null when nobody is asked. */
export function confirmNoticeText(t: ExpertT, notice: ConfirmNotice): string | null {
  if (notice.total === 0) return null;
  const names = notice.byMember.map((m) => t('expert.confirm.member', { name: m.name, count: m.count })).join(', ');
  return t('expert.confirm.notice', { count: notice.total, names });
}
