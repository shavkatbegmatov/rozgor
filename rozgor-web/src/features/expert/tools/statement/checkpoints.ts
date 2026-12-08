/**
 * Durable checkpoints ("Nazorat nuqtasi") proposed from the statement's own balances. Pure: the zone
 * and "now" are parameters. Only offered when the balance chain is usable and has no open break, so
 * every balance below is the bank's word (carried through rows with an empty balance cell).
 *
 *   opening   the balance before the first statement row in the period, at that row's moment (a
 *             checkpoint counts the rows strictly before its instant); without times, at 00:00 of
 *             its day — the made-up noon moment would cut the day's ledger rows in two.
 *   months    optionally, at 00:00 of each 1st inside the span (household zone): the balance after
 *             the last row before it — only where the rows fall wholly on either side of it.
 *   closing   the balance after the last row: at its moment + 1 s with times, else 00:00 of the next
 *             day; never later than now (then: now, when that is still after the row).
 * Nothing is proposed later than now. An existing checkpoint at the same instant is "exists" when its
 * balance agrees and a conflict when it does not; neither is ever written over.
 */
import type { AccountCheckpoint } from '../../../../api/types';
import { dayKey, parseDayKey, shiftDay, zonedToUtc } from '../../../../lib/dates';
import { monthStart } from '../../model/period';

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
  /** Each row's balance after it (the chain's). */
  after: ReadonlyMap<number, bigint>;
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
  const { rows, after, timezone } = input;
  if (rows.length === 0) return [];
  const now = Math.floor(input.now.getTime() / 1000) * 1000;
  const raw: { kind: ProposalKind; at: number; balance: bigint }[] = [];
  const first = rows[0]!;
  const last = rows[rows.length - 1]!;
  const afterOf = (source: number) => after.get(source);

  // Without times a row's moment is made up (noon and a second per row): the day boundary is the
  // honest instant, the same one the closing and month starts use.
  const openingAfter = afterOf(first.source);
  const openingAt = input.timed ? first.at : midnight(dayKey(new Date(first.at), timezone), timezone);
  if (openingAfter !== undefined) raw.push({ kind: 'opening', at: openingAt, balance: openingAfter - first.delta });

  if (input.monthStarts) {
    const firstDay = dayKey(new Date(first.at), timezone);
    const lastDay = dayKey(new Date(last.at), timezone);
    const p = parseDayKey(firstDay)!;
    for (let m = p.month + 1; ; m++) {
      const day = monthStart(p.year, m);
      if (day > lastDay) break;
      const at = midnight(day, timezone);
      if (at <= first.at || at > last.at) continue;
      // The rows must fall wholly on either side of the instant (a file out of time order does not).
      const k = rows.findIndex((r) => r.at >= at);
      if (k <= 0 || rows.slice(0, k).some((r) => r.at >= at) || rows.slice(k).some((r) => r.at < at)) continue;
      const balance = afterOf(rows[k - 1]!.source);
      if (balance !== undefined) raw.push({ kind: 'month', at, balance });
    }
  }

  const closingBalance = afterOf(last.source);
  if (closingBalance !== undefined) {
    let at = input.timed ? last.at + 1000 : midnight(shiftDay(dayKey(new Date(last.at), timezone), 1), timezone);
    if (at > now) at = now > last.at ? now : Number.NaN;
    if (!Number.isNaN(at)) raw.push({ kind: 'closing', at, balance: closingBalance });
  }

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
