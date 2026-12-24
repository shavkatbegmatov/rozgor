/**
 * "Bank koʻchirmasi", what a break of the balance chain means for the ledger. Pure.
 *
 *   returns   two breaks that undo each other close by (`returningPairs`): the bank's balance was off
 *             for a few rows and came back — a message came late, or money was held and let go. The
 *             sum over the two is zero, so nothing is missing from the total and nothing is to be
 *             added or left out. In between, the bank's balance and the ledger's are two figures.
 *   missing   any other "gap": the statement lacks an operation the bank's own balance has. Its amount
 *             is known exactly (or the sum of several), its moment only as between two rows. A row can
 *             stand in for it (`fillRow`) — only when the user asks, or when the app already has it.
 *
 * A made-up row goes right before the row that does not follow, in the bank's order and by time, so
 * the chain holds through it and every later step (matching, planning, checkpoints, the opening
 * balance) treats it as any other row. It states no balance: the bank never stated one there. Its
 * `source` is negative — no row of the sheet has such a number — and names the break it stands for.
 */
import { dayKey } from '../../../../lib/dates';
import type { ChainBreak } from './chain';
import type { LiveRow } from './rows';

/** Two breaks belong together only this close: rows apart, and time apart. */
export const RETURN_ROWS = 15;
export const RETURN_MS = 3 * 86_400_000;

export const fillSource = (breakSource: number) => -1 - breakSource;
export const isFill = (source: number) => source < 0;
/** The row of the break a made-up row stands for. */
export const filledBreak = (source: number) => -1 - source;

export interface ReturningPair {
  /** The rows of the two breaks, in bank order. */
  first: number;
  second: number;
  /** What the bank's balance is off by from the first to right before the second. */
  diff: bigint;
}

/** Breaks that undo each other, the nearest taken first; each break in one pair at most. */
export function returningPairs(rows: readonly { source: number; at: number }[], breaks: readonly ChainBreak[]): ReturningPair[] {
  const position = new Map(rows.map((r, i) => [r.source, i] as const));
  const at = breaks.map((b) => position.get(b.source)!);
  const near: { a: number; b: number; apart: number }[] = [];
  breaks.forEach((first, a) => {
    for (let b = a + 1; b < breaks.length && at[b]! - at[a]! <= RETURN_ROWS; b++) {
      const second = breaks[b]!;
      // A direction read wrong is a fix of its own, and two declined payments are no gap at all.
      if (first.kind === 'reversed' || second.kind === 'reversed' || (first.kind !== 'gap' && second.kind !== 'gap')) continue;
      if (first.diff + second.diff !== 0n || Math.abs(rows[at[b]!]!.at - rows[at[a]!]!.at) > RETURN_MS) continue;
      near.push({ a, b, apart: at[b]! - at[a]! });
    }
  });
  near.sort((x, y) => x.apart - y.apart || x.a - y.a);
  const taken = new Set<number>();
  const pairs: ReturningPair[] = [];
  for (const { a, b } of near) {
    if (taken.has(a) || taken.has(b)) continue;
    taken.add(a).add(b);
    pairs.push({ first: breaks[a]!.source, second: breaks[b]!.source, diff: breaks[a]!.diff });
  }
  return pairs.sort((x, y) => position.get(x.first)! - position.get(y.first)!);
}

/** Rows between the two breaks of a pair: the balance the bank states after them is not the ledger's. */
export function rowsOff(rows: readonly { source: number }[], pairs: readonly ReturningPair[]): Set<number> {
  const position = new Map(rows.map((r, i) => [r.source, i] as const));
  const off = new Set<number>();
  for (const p of pairs) for (let i = position.get(p.first)!; i < position.get(p.second)!; i++) off.add(rows[i]!.source);
  return off;
}

const SECOND = 1000;

/**
 * The row standing in for a gap: `row` is the one that does not follow, `before` the one the bank has
 * right before it. The last whole second before the row (rows of one minute stand a second apart: then
 * a millisecond before it); a row booked late has no such moment, and it goes right after `before`.
 */
export function fillRow(gap: ChainBreak, row: LiveRow, before: LiveRow, note: string, timezone: string): LiveRow {
  const at = row.at <= before.at ? before.at + 1 : row.at - SECOND > before.at ? row.at - SECOND : row.at - 1;
  return {
    source: fillSource(gap.source),
    text: {},
    day: dayKey(new Date(at), timezone),
    // Shown with a time where its neighbour is: "between these two", to the minute.
    time: row.time,
    at,
    delta: gap.diff,
    balance: null,
    note,
    errors: {},
    excluded: false,
    flipped: false,
  };
}

/** The rows with the made-up ones right before the rows they belong to. */
export function withFills(rows: readonly LiveRow[], fills: ReadonlyMap<number, LiveRow>): LiveRow[] {
  if (fills.size === 0) return [...rows];
  return rows.flatMap((r) => {
    const fill = fills.get(fillSource(r.source));
    return fill ? [fill, r] : [r];
  });
}
