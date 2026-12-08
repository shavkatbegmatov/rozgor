/**
 * "Ilova bilan solishtirish": statement rows against the ledger rows of the same account. Pure and
 * deterministic; a multiset matching — a ledger row matches at most one statement row and the other
 * way round.
 *
 *   pass 1   same calendar day, exactly the same signed effect; the nearest time first.
 *   pass 2   within ±`window` days, the same effect; the nearest day first, a tie to the earlier
 *            ledger row (then the nearest time). Shown as "sanasi k kun farq qiladi"; the user may
 *            undo such a match ("Mos emas": `rejected`), after which both sides take no part in
 *            passes 2 and 3 and fall into "Yangi" / "Faqat ilovada".
 *   pass 3   groups: ≥ 2 unmatched ledger rows with the identical moment whose effects sum to the
 *            statement row (a split expense, a transfer with its fee), within the same window.
 *   differs  a suggestion, not a match: on one day, in one direction, exactly one unmatched
 *            statement row and exactly one unmatched ledger row, and that one is "plain" (its amount
 *            can take the statement's — the caller says which rows are).
 * Statement rows are taken in bank order, so every tie is broken the same way on every run; the
 * matches come back in that order too.
 */
import { parseDayKey } from '../../../../lib/dates';
import type { RowKey } from '../../model/types';

export interface StmtItem {
  source: number;
  /** Position in bank order. */
  pos: number;
  at: number;
  day: string;
  delta: bigint;
}

export interface LedgerItem {
  key: RowKey;
  at: number;
  day: string;
  delta: bigint;
}

export type Window = 0 | 1 | 3 | 5;
export const WINDOWS: readonly Window[] = [0, 1, 3, 5];
export const DEFAULT_WINDOW: Window = 3;

export interface Match {
  source: number;
  keys: RowKey[];
  pass: 1 | 2 | 3;
  /** Ledger day − statement day (0 in pass 1). */
  days: number;
}

export interface MatchResult {
  matches: Match[];
  /** Statement rows left unmatched (bank order). */
  stmt: StmtItem[];
  /** Ledger rows left unmatched (by time). */
  ledger: LedgerItem[];
}

/** The key of a loose match the user undid. */
export const rejectKey = (source: number, key: RowKey) => `${source}|${key}`;

const dayNumber = (day: string) => {
  const p = parseDayKey(day)!;
  return Date.UTC(p.year, p.month - 1, p.day) / 86_400_000;
};

const byLedger = (a: LedgerItem, b: LedgerItem) => a.at - b.at || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0);

export function matchStatement(stmt: readonly StmtItem[], ledger: readonly LedgerItem[], window: Window, rejected: ReadonlySet<string>): MatchResult {
  const matches: Match[] = [];
  const usedStmt = new Set<number>();
  const usedKey = new Set<RowKey>();
  // Sides of an undone loose match stay out of the loose passes.
  const bannedStmt = new Set<number>();
  const bannedKey = new Set<RowKey>();
  for (const k of rejected) {
    const at = k.indexOf('|');
    bannedStmt.add(Number(k.slice(0, at)));
    bannedKey.add(k.slice(at + 1));
  }
  const sortedLedger = [...ledger].sort(byLedger);
  const dayNo = new Map<string, number>();
  const dn = (day: string) => {
    let n = dayNo.get(day);
    if (n === undefined) {
      n = dayNumber(day);
      dayNo.set(day, n);
    }
    return n;
  };

  // Pass 1: same day, same effect, nearest time.
  const bucket = new Map<string, LedgerItem[]>();
  for (const l of sortedLedger) {
    const k = `${l.day}|${l.delta}`;
    const list = bucket.get(k);
    if (list) list.push(l);
    else bucket.set(k, [l]);
  }
  const pairs1: { s: StmtItem; l: LedgerItem; dt: number }[] = [];
  for (const s of stmt) {
    for (const l of bucket.get(`${s.day}|${s.delta}`) ?? []) pairs1.push({ s, l, dt: Math.abs(s.at - l.at) });
  }
  pairs1.sort((a, b) => a.dt - b.dt || a.s.pos - b.s.pos || byLedger(a.l, b.l));
  for (const { s, l } of pairs1) {
    if (usedStmt.has(s.source) || usedKey.has(l.key)) continue;
    usedStmt.add(s.source);
    usedKey.add(l.key);
    matches.push({ source: s.source, keys: [l.key], pass: 1, days: 0 });
  }

  // Pass 2: within the window, nearest day, tie to the earlier ledger row.
  if (window > 0) {
    const byDelta = new Map<string, LedgerItem[]>();
    for (const l of sortedLedger) {
      if (usedKey.has(l.key) || bannedKey.has(l.key)) continue;
      const k = String(l.delta);
      const list = byDelta.get(k);
      if (list) list.push(l);
      else byDelta.set(k, [l]);
    }
    const pairs2: { s: StmtItem; l: LedgerItem; dd: number; dt: number }[] = [];
    for (const s of stmt) {
      if (usedStmt.has(s.source) || bannedStmt.has(s.source)) continue;
      const sd = dn(s.day);
      for (const l of byDelta.get(String(s.delta)) ?? []) {
        const dd = dn(l.day) - sd;
        if (dd !== 0 && Math.abs(dd) <= window) pairs2.push({ s, l, dd, dt: Math.abs(s.at - l.at) });
      }
    }
    pairs2.sort((a, b) => Math.abs(a.dd) - Math.abs(b.dd) || a.s.pos - b.s.pos || byLedger(a.l, b.l));
    for (const { s, l, dd } of pairs2) {
      if (usedStmt.has(s.source) || usedKey.has(l.key)) continue;
      usedStmt.add(s.source);
      usedKey.add(l.key);
      matches.push({ source: s.source, keys: [l.key], pass: 2, days: dd });
    }
  }

  // Pass 3: groups of ledger rows at one moment that sum to the statement row.
  const groups = new Map<number, LedgerItem[]>();
  for (const l of sortedLedger) {
    if (usedKey.has(l.key) || bannedKey.has(l.key)) continue;
    const list = groups.get(l.at);
    if (list) list.push(l);
    else groups.set(l.at, [l]);
  }
  const candidates = [...groups.values()].filter((g) => g.length >= 2);
  if (candidates.length > 0) {
    for (const s of stmt) {
      if (usedStmt.has(s.source) || bannedStmt.has(s.source)) continue;
      const sd = dn(s.day);
      const near = candidates
        .map((g) => ({ g, dd: dn(g[0]!.day) - sd }))
        .filter(({ dd }) => Math.abs(dd) <= window)
        .sort((a, b) => Math.abs(a.dd) - Math.abs(b.dd) || a.g[0]!.at - b.g[0]!.at);
      for (const { g, dd } of near) {
        const free = g.filter((l) => !usedKey.has(l.key));
        const subset = summingSubset(free, s.delta);
        if (!subset) continue;
        usedStmt.add(s.source);
        for (const l of subset) usedKey.add(l.key);
        matches.push({ source: s.source, keys: subset.map((l) => l.key), pass: 3, days: dd });
        break;
      }
    }
  }

  const position = new Map(stmt.map((s) => [s.source, s.pos] as const));
  matches.sort((a, b) => position.get(a.source)! - position.get(b.source)!);
  return {
    matches,
    stmt: stmt.filter((s) => !usedStmt.has(s.source)),
    ledger: sortedLedger.filter((l) => !usedKey.has(l.key)),
  };
}

/** A subset of ≥ 2 rows (all of them first, then the largest) whose effects sum to `target`. */
function summingSubset(rows: readonly LedgerItem[], target: bigint): LedgerItem[] | null {
  if (rows.length < 2) return null;
  const sum = (list: readonly LedgerItem[]) => list.reduce((s, l) => s + l.delta, 0n);
  if (sum(rows) === target) return [...rows];
  if (rows.length > 8) return null;
  let best: LedgerItem[] | null = null;
  for (let mask = 1; mask < 1 << rows.length; mask++) {
    const pick = rows.filter((_, i) => mask & (1 << i));
    if (pick.length < 2 || pick.length === rows.length) continue;
    if (sum(pick) === target && (!best || pick.length > best.length)) best = pick;
  }
  return best;
}

export interface DiffPair {
  source: number;
  key: RowKey;
}

/**
 * "Summasi farq qiladi": per day and direction, exactly one unmatched statement row and exactly one
 * unmatched ledger row, which is plain.
 */
export function amountPairs(stmt: readonly StmtItem[], ledger: readonly LedgerItem[], plain: (key: RowKey) => boolean): DiffPair[] {
  const side = (delta: bigint) => (delta < 0n ? '-' : '+');
  const count = <T>(items: readonly T[], keyOf: (t: T) => string) => {
    const map = new Map<string, T[]>();
    for (const item of items) {
      const k = keyOf(item);
      const list = map.get(k);
      if (list) list.push(item);
      else map.set(k, [item]);
    }
    return map;
  };
  const s = count(stmt, (x) => `${x.day}${side(x.delta)}`);
  const l = count(ledger, (x) => `${x.day}${side(x.delta)}`);
  const pairs: DiffPair[] = [];
  for (const item of stmt) {
    const k = `${item.day}${side(item.delta)}`;
    const mine = s.get(k)!;
    const theirs = l.get(k);
    if (mine.length === 1 && theirs?.length === 1 && plain(theirs[0]!.key) && theirs[0]!.delta !== item.delta) pairs.push({ source: item.source, key: theirs[0]!.key });
  }
  return pairs;
}
