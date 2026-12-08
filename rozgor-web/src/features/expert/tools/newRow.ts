/**
 * "Yangi qator": a row created in the draft, prefilled from the row the cursor is on — its day, its
 * account (the source account of a transfer) and its member — so a run of similar entries is typed
 * fast. An expense by default; its type can change (expense, income, transfer) while it is new.
 * The time follows the main form: today → now, another day → 12:00 local.
 */
import type { Account, Member, Transaction } from '../../../api/types';
import { dayKey, occurredAtForDay } from '../../../lib/dates';
import type { NewValues } from '../model/types';

export interface NewRowPrefillContext {
  timezone: string;
  now: () => Date;
  myMemberId: number;
  accounts: readonly Account[];
  member: (id: number | null | undefined) => Member | undefined;
}

/** An account to start with: the focused row's if active, else my first active one, else any. */
function startAccount(from: Transaction | null, ctx: NewRowPrefillContext): number | undefined {
  const active = ctx.accounts.filter((a) => !a.archived).sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id);
  const own = from?.accountId != null ? active.find((a) => a.id === from.accountId) : undefined;
  return (own ?? active.find((a) => a.ownerMemberId === ctx.myMemberId) ?? active[0])?.id;
}

export function newRowValues(from: Transaction | null, ctx: NewRowPrefillContext): NewValues {
  const now = ctx.now();
  const day = dayKey(from?.occurredAt ?? now, ctx.timezone);
  const memberId = from?.memberId != null && ctx.member(from.memberId) ? from.memberId : ctx.myMemberId;
  const accountId = startAccount(from, ctx);
  return {
    type: 'expense',
    amountMinor: 0,
    occurredAt: occurredAtForDay(day, ctx.timezone, now),
    memberId,
    note: '',
    ...(accountId !== undefined ? { accountId } : {}),
  };
}
