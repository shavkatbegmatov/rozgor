/**
 * "Boshlangʻich qoldiq" against the statement. Pure.
 *
 * An account's opening balance stands where the account was opened in the app. When older history is
 * entered from a statement, rows land before it and every one of them moves the current balance —
 * although the opening amount already had them in it. So the opening balance goes to the statement's
 * start, with the balance the bank had there; every later balance then follows from the rows.
 *
 *   start     00:00 of the first statement row's day inside the period (the first by time): the
 *             account's rows of that day all come after it.
 *   amount    the balance right before that row, by time as the ledger counts: a row that happened
 *             earlier but was booked later is taken in, since only its own month will enter it.
 *   none      the opening balance already stands before the first row, or there is nothing to state.
 *   earlier   the account has other rows before the start: the opening balance belongs before them,
 *             and what it was there the statement does not say.
 *   unknown   the statement cannot tell the balance there: no usable balances, or a gap right at the
 *             first row (chain.ts, `balanceAt`).
 *   plan      create (the account has none), update, or delete (the bank's balance there is zero, and
 *             an opening balance is never zero).
 */
import type { Transaction } from '../../../../api/types';
import { dayKey, parseDayKey, shiftDay, zonedToUtc } from '../../../../lib/dates';
import { balanceAt, type Chain } from './chain';

export interface OpeningInput {
  /** Live statement rows inside the period, and all of them, in bank order. */
  inPeriod: readonly { source: number; at: number; delta: bigint }[];
  live: readonly { source: number; at: number; delta: bigint }[];
  chain: Chain;
  timezone: string;
  /** The account's opening balance row. */
  current: Pick<Transaction, 'occurredAt' | 'amountMinor'> | null;
  /** The account has another row before the start. */
  earlier: boolean;
}

export type OpeningCheck =
  | { state: 'none' | 'earlier' | 'unknown' }
  | {
      state: 'plan';
      op: 'create' | 'update' | 'delete';
      /** The new moment (ISO, UTC) and amount. */
      at: string;
      amount: bigint;
      /** Time between the period's last row and the old opening balance that this period does not enter. */
      hole: boolean;
    };

const NONE: OpeningCheck = { state: 'none' };

/** 00:00 of the first in-period row's day, the household's zone; null without rows. */
export function openingStart(inPeriod: readonly { at: number }[], timezone: string): string | null {
  if (inPeriod.length === 0) return null;
  const first = inPeriod.reduce((a, r) => Math.min(a, r.at), Infinity);
  const p = parseDayKey(dayKey(new Date(first), timezone))!;
  return zonedToUtc(p.year, p.month, p.day, 0, 0, timezone).toISOString();
}

/** The opening balance stands after the statement's first row (or there is none): it may have to move. */
export function openingMayMove(inPeriod: readonly { at: number }[], current: Pick<Transaction, 'occurredAt'> | null): boolean {
  if (inPeriod.length === 0) return false;
  return current === null || Date.parse(current.occurredAt) >= inPeriod.reduce((a, r) => Math.min(a, r.at), Infinity);
}

export function checkOpening(input: OpeningInput): OpeningCheck {
  const { inPeriod, live, chain, timezone, current } = input;
  if (!openingMayMove(inPeriod, current)) return NONE;
  // Without an opening balance, rows before the start simply mean the account's history goes on.
  if (input.earlier) return current ? { state: 'earlier' } : NONE;
  const first = inPeriod.reduce((a, r) => Math.min(a, r.at), Infinity);
  const found = chain.present && chain.usable ? balanceAt(live, chain, first) : null;
  if (!found) return current ? { state: 'unknown' } : NONE;
  const amount = found.bank + found.late;
  const at = openingStart(inPeriod, timezone)!;
  if (!current) return amount === 0n ? NONE : { state: 'plan', op: 'create', at, amount, hole: false };
  const old = Date.parse(current.occurredAt);
  return { state: 'plan', op: amount === 0n ? 'delete' : 'update', at, amount, hole: leavesHole(inPeriod, live, old, timezone) };
}

/** Rows (or days) between the period's last row and the old opening balance that stay out this time. */
function leavesHole(inPeriod: OpeningInput['inPeriod'], live: OpeningInput['live'], old: number, timezone: string): boolean {
  const last = inPeriod.reduce((a, r) => Math.max(a, r.at), -Infinity);
  const inside = new Set(inPeriod.map((r) => r.source));
  if (live.some((r) => !inside.has(r.source) && r.at > last && r.at < old)) return true;
  // The statement itself ends before the old opening balance: whole days in between are unknown.
  const end = live.reduce((a, r) => Math.max(a, r.at), -Infinity);
  return end < old && shiftDay(dayKey(new Date(end), timezone), 1) < dayKey(new Date(old), timezone);
}
