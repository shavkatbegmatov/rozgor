/**
 * Durable checkpoints ("Nazorat nuqtasi") proposed from the statement's own balances. Pure: the zone
 * and "now" are parameters. Only offered when the balance chain is usable; every balance below is the
 * bank's word (carried through rows with an empty balance cell).
 *
 *   opening   the balance before the earliest statement row in the period, at that row's moment (a
 *             checkpoint counts the rows strictly before its instant); without times, at 00:00 of
 *             its day — the made-up noon moment would cut the day's ledger rows in two.
 *   months    optionally, at 00:00 of each 1st inside the span (household zone): the balance after
 *             the last row before it.
 *   closing   the balance after the latest row: at its moment + 1 s with times, else 00:00 of the next
 *             day; never later than now (then: now, when that is still after the row).
 *   clean     each only where the statement's rows — those outside the period too — fall wholly on
 *             either side of the instant: with a row booked later than it happened across it, the
 *             bank's balance there and the ledger's, which goes by time, are two different figures. The
 *             same goes for the few rows a balance is off for (chain.ts, `Chain.pairs`).
 *   breaks    a break of the chain spoils nothing but the place it is in: no checkpoint falls inside a
 *             gap (chain.ts, `balanceAt`), and the interval that holds the gap shows the difference
 *             while every other interval is still proved on its own.
 * Nothing is proposed later than now. An existing checkpoint at the same instant is "exists" when its
 * balance agrees and a conflict when it does not; neither is ever written over.
 */
import type { AccountCheckpoint } from '../../../../api/types';
import { dayKey, parseDayKey, shiftDay, zonedToUtc } from '../../../../lib/dates';
import { monthStart } from '../../model/period';
import { balanceAt, type Chain } from './chain';

export type ProposalKind = 'opening' | 'month' | 'closing';
export type ProposalStatus = 'new' | 'exists' | 'conflict';

export interface CheckpointProposal {
  kind: ProposalKind;
  /** The instant (ISO, UTC). */
  at: string;
  balance: bigint;
  status: ProposalStatus;
  /** The checkpoint already there (exists / conflict). */
  existing?: { id: number; balanceMinor: number };
}

export interface ProposalInput {
  /** Live statement rows inside the period, in bank order. */
  rows: readonly { source: number; at: number; delta: bigint }[];
  /** Every live statement row, in bank order. */
  live: readonly { source: number; at: number; delta: bigint }[];
  /** The balance chain over `live`. */
  chain: Pick<Chain, 'after' | 'breaks' | 'pairs'>;
  timed: boolean;
  monthStarts: boolean;
  timezone: string;
  now: Date;
  existing: readonly Pick<AccountCheckpoint, 'id' | 'at' | 'balanceMinor'>[];
}

/** Month starts are offered by default when the span is longer than this. */
export const MONTHS_FROM_DAYS = 45;

const DAY_MS = 86_400_000;

/** The span is long enough for month-start checkpoints to be on by default. */
export function monthStartsByDefault(rows: readonly { at: number }[]): boolean {
  if (rows.length < 2) return false;
  return rows[rows.length - 1]!.at - rows[0]!.at > MONTHS_FROM_DAYS * DAY_MS;
}

const midnight = (day: string, timezone: string) => {
  const p = parseDayKey(day)!;
  return zonedToUtc(p.year, p.month, p.day, 0, 0, timezone).getTime();
};

export function proposeCheckpoints(input: ProposalInput): CheckpointProposal[] {
  const { rows, live, chain, timezone } = input;
  if (rows.length === 0) return [];
  const now = Math.floor(input.now.getTime() / 1000) * 1000;
  const raw: { kind: ProposalKind; at: number; balance: bigint }[] = [];
  const first = rows.reduce((a, r) => Math.min(a, r.at), Infinity);
  const last = rows.reduce((a, r) => Math.max(a, r.at), -Infinity);
  const add = (kind: ProposalKind, at: number) => {
    const found = balanceAt(live, chain, at);
    if (found && !found.crossed) raw.push({ kind, at, balance: found.bank });
  };

  // Without times a row's moment is made up (noon and a second per row): the day boundary is the
  // honest instant, the same one the closing and month starts use.
  add('opening', input.timed ? first : midnight(dayKey(new Date(first), timezone), timezone));

  if (input.monthStarts) {
    const firstDay = dayKey(new Date(first), timezone);
    const lastDay = dayKey(new Date(last), timezone);
    const p = parseDayKey(firstDay)!;
    for (let m = p.month + 1; ; m++) {
      const day = monthStart(p.year, m);
      if (day > lastDay) break;
      const at = midnight(day, timezone);
      if (at > first && at <= last) add('month', at);
    }
  }

  const closing = input.timed ? last + 1000 : midnight(shiftDay(dayKey(new Date(last), timezone), 1), timezone);
  if (closing <= now) add('closing', closing);
  else if (now > last) add('closing', now);

  const byAt = new Map(input.existing.map((c) => [Date.parse(c.at), c] as const));
  const seen = new Set<number>();
  const out: CheckpointProposal[] = [];
  for (const r of raw) {
    if (r.at > now || seen.has(r.at)) continue;
    seen.add(r.at);
    const there = byAt.get(r.at);
    const status: ProposalStatus = !there ? 'new' : BigInt(there.balanceMinor) === r.balance ? 'exists' : 'conflict';
    out.push({ kind: r.kind, at: new Date(r.at).toISOString(), balance: r.balance, status, ...(there ? { existing: { id: there.id, balanceMinor: there.balanceMinor } } : {}) });
  }
  return out;
}

/** A checkpoint note within the contract's 200 characters. */
export function clipNote(text: string, max = 200): string {
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}
