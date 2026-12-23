/**
 * "Qoldiq zanjiri": the statement's own arithmetic. Pure.
 *
 * Rows come in ascending bank order, each with its signed effect (`delta`) and the balance the bank
 * stated after it (`balance`, null when the cell is empty). A link is a row with a stated balance
 * after an earlier one: it holds when `balance[i] = expected`, where `expected` is the last stated
 * balance carried forward by the effects in between. An empty balance cell checks nothing (the
 * expected value carries on). After a break the chain starts again from the stated value, so one
 * break never makes the rest look broken.
 *
 * A break is classified:
 *   no_effect  the balance did not move although the row has an amount — declined, pending or
 *              reversed by the bank: the row should be left out;
 *   reversed   the balance moved by −delta: the direction was read wrong;
 *   gap        anything else: an operation of `diff` is missing here, or an amount was misread.
 * The column is not a chain at all when breaks > max(3, 20 % of the links): it is then used for
 * nothing. `after` holds every row's balance after it, carried from the stated ones (back from the
 * first stated balance too): the opening (before the first row) and the closing (after the last).
 */

export type BreakKind = 'no_effect' | 'reversed' | 'gap';

export interface ChainRow {
  source: number;
  delta: bigint;
  balance: bigint | null;
}

export interface ChainBreak {
  /** The row whose stated balance does not follow. */
  source: number;
  /** The row with the previous stated balance (the anchor). */
  prevSource: number;
  stated: bigint;
  expected: bigint;
  /** stated − expected. */
  diff: bigint;
  kind: BreakKind;
}

export interface Chain {
  /** At least one stated balance. */
  present: boolean;
  links: number;
  held: number;
  breaks: ChainBreak[];
  /** Usable for anything: present and not too broken. */
  usable: boolean;
  /** Balance before the first row and after the last (null without any stated balance). */
  opening: bigint | null;
  closing: bigint | null;
  /** Each row's balance after it (anchored on the stated values). */
  after: Map<number, bigint>;
}

export function isChainUsable(links: number, breaks: number): boolean {
  return breaks <= Math.max(3, Math.floor(links * 0.2));
}

export function buildChain(rows: readonly ChainRow[]): Chain {
  const after = new Map<number, bigint>();
  const breaks: ChainBreak[] = [];
  const first = rows.findIndex((r) => r.balance !== null);
  if (first < 0) return { present: false, links: 0, held: 0, breaks, usable: false, opening: null, closing: null, after };
  let links = 0;
  let held = 0;
  // Back from the first stated balance.
  let carried = rows[first]!.balance!;
  for (let i = first; i >= 0; i--) {
    const row = rows[i]!;
    after.set(row.source, carried);
    carried -= row.delta;
  }
  const opening = carried;
  // Forward.
  let anchor = rows[first]!;
  let running = anchor.balance!;
  for (let i = first + 1; i < rows.length; i++) {
    const row = rows[i]!;
    const expected = running + row.delta;
    if (row.balance === null) {
      running = expected;
      after.set(row.source, running);
      continue;
    }
    links++;
    if (row.balance === expected) held++;
    else {
      const before = running;
      const kind: BreakKind = row.delta !== 0n && row.balance === before ? 'no_effect' : row.delta !== 0n && row.balance === before - row.delta ? 'reversed' : 'gap';
      breaks.push({ source: row.source, prevSource: anchor.source, stated: row.balance, expected, diff: row.balance - expected, kind });
    }
    running = row.balance;
    anchor = row;
    after.set(row.source, running);
  }
  return { present: true, links, held, breaks, usable: isChainUsable(links, breaks.length), opening, closing: running, after };
}

/**
 * The rows (in bank order) that do not stand in the same place by time: the bank booked one later than
 * it happened, or it happened while such a row was waiting. The ledger goes by time, so the balance the
 * bank states after such a row is not the ledger's balance after it, though both are right.
 */
export function outOfTime(rows: readonly { source: number; at: number }[]): Set<number> {
  const out = new Set<number>();
  let latest = -Infinity;
  for (const r of rows) {
    if (r.at < latest) out.add(r.source);
    latest = Math.max(latest, r.at);
  }
  let earliest = Infinity;
  for (let i = rows.length - 1; i >= 0; i--) {
    const r = rows[i]!;
    if (r.at > earliest) out.add(r.source);
    earliest = Math.min(earliest, r.at);
  }
  return out;
}

/** Links that hold when the rows are read in this order (for telling which way a file runs). */
export function heldLinks(rows: readonly { delta: bigint; balance: bigint | null }[]): number {
  let held = 0;
  let running: bigint | null = null;
  for (const row of rows) {
    if (running === null) {
      if (row.balance !== null) running = row.balance;
      continue;
    }
    const expected: bigint = running + row.delta;
    if (row.balance === null) running = expected;
    else {
      if (row.balance === expected) held++;
      running = row.balance;
    }
  }
  return held;
}
