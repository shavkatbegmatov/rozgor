/**
 * "Bank koʻchirmasi", the review: the parsed statement against the workbench's rows of the account.
 * Pure — the rows come in with the draft applied (GridRow), so a row added or changed in the draft
 * counts as the ledger has it and a row staged for deletion matches nothing.
 *
 *   chain     over every live statement row (the statement's own arithmetic does not depend on what
 *             is loaded).
 *   period    the comparison covers only statement rows whose day is inside the loaded period; the
 *             rest are summarised by month ("davrdan tashqarida").
 *   covered   the first … last day of those rows ("Koʻchirma qamragan kunlar"). The statement says
 *             nothing about the other days of the period, so only a ledger row whose day lies inside
 *             the covered days can be "only in the app" — and only an opening balance or adjustment
 *             inside them is reported. Matching itself sees the ledger rows up to ±window days
 *             outside (a row booked on the 9th may be the bank's row of the 7th); rows farther out
 *             could match nothing and take no part.
 *   ledger    the account's rows in the period with an effect on it, except the opening balance and
 *             adjustments: a bank never lists those; they are reported apart.
 *   matched   (match.ts) — "Mos". A matched row whose moment differs from the statement's is a
 *             time edit: with times, to the statement's exact moment (synthetic seconds included, so
 *             a checkpoint put at a statement moment falls between the same rows on both sides);
 *             without times, only a row on another day, moved to the statement's day.
 *   differs   amount pairs (match.ts). Undecided: the statement row is neither new nor is the ledger
 *             row "only in the app". Accepted: an amount edit. Rejected ("Bu boshqa amal"): both
 *             fall back to "Yangi" and "Faqat ilovada". A pair lies on one statement day, so always
 *             inside the covered days.
 */
import type { Transaction } from '../../../../api/types';
import { dayKey, shiftDay } from '../../../../lib/dates';
import type { GridRow } from '../../model/draft';
import type { Period } from '../../model/period';
import { isCrossCurrency, isFeeRow, isSealed } from '../../model/rules';
import type { RowKey } from '../../model/types';
import { accountRows, draftDelta } from '../reconcile';
import { buildChain, outOfTime, type Chain } from './chain';
import { amountPairs, matchStatement, rejectKey, type LedgerItem, type Match, type StmtItem, type Window } from './match';
import { isLive, type LiveRow, type ParsedStatement } from './rows';

export type Decision = 'accept' | 'reject';

export interface ReviewInput {
  parsed: ParsedStatement;
  period: Period;
  rows: readonly GridRow[];
  accountId: number;
  window: Window;
  /** Loose matches the user undid ("Mos emas"), `rejectKey`. */
  rejected: ReadonlySet<string>;
  /** Amount pairs decided, by `rejectKey(source, key)`. */
  decisions: ReadonlyMap<string, Decision>;
  timezone: string;
  myMemberId: number;
}

export interface DiffView {
  source: number;
  key: RowKey;
  decision: Decision | null;
}

export type TimeEdit = { key: RowKey; occurredAt: string } | { key: RowKey; day: string };

export interface Review {
  /** Every live row (bank order). */
  live: LiveRow[];
  chain: Chain;
  /** Live rows whose stated balance the ledger, which goes by time, cannot be held to (chain.ts). */
  outOfTime: ReadonlySet<number>;
  inPeriod: LiveRow[];
  /** Live rows outside the period, by month ("YYYY-MM"), in order. */
  outside: { month: string; count: number }[];
  /** First and last day of the live rows. */
  span: { from: string; to: string } | null;
  /** First and last day of the live rows inside the period: the days the comparison speaks for. */
  covered: { from: string; to: string } | null;
  matches: Match[];
  /** "Yangi": statement rows with nothing in the ledger. */
  fresh: LiveRow[];
  /** "Faqat ilovada": ledger rows of the covered days with nothing in the statement (by time). */
  onlyApp: RowKey[];
  /** Opening balance and adjustment rows of the covered days. */
  adjustments: RowKey[];
  differs: DiffView[];
  timeEdits: TimeEdit[];
  amountEdits: { key: RowKey; amountMinor: number }[];
  /** Ledger rows of the covered days that took part. */
  ledgerCount: number;
}

/** A row whose amount may take the statement's: one plain movement of this account, mine to change. */
export function isPlain(row: GridRow, accountId: number, myMemberId: number): boolean {
  const tx = row.tx;
  if (row.deleted || row.cascade || row.conflict || row.entry?.bundle || isSealed(tx, myMemberId)) return false;
  if (tx.type === 'expense' || tx.type === 'income') return tx.accountId === accountId && !isFeeRow(tx);
  if (tx.type === 'transfer') return tx.accountId === accountId && tx.toAccountId !== accountId && !isCrossCurrency(tx);
  return false;
}

const ADJUSTING: ReadonlySet<Transaction['type']> = new Set(['opening', 'adjustment']);

export function review(input: ReviewInput): Review {
  const { parsed, period, accountId, timezone } = input;
  const live = parsed.rows.filter(isLive);
  const chain = buildChain(live.map((r) => ({ source: r.source, delta: r.delta, balance: r.balance })));
  const inPeriod = live.filter((r) => r.day >= period.from && r.day <= period.to);
  const months = new Map<string, number>();
  for (const r of live) if (r.day < period.from || r.day > period.to) months.set(r.day.slice(0, 7), (months.get(r.day.slice(0, 7)) ?? 0) + 1);
  const outside = [...months].sort(([a], [b]) => (a < b ? -1 : 1)).map(([month, count]) => ({ month, count }));
  const span = daySpan(live);
  const covered = daySpan(inPeriod);
  const inCovered = (day: string) => covered !== null && day >= covered.from && day <= covered.to;
  // What matching may reach: the covered days and the window around them.
  const reach = covered ? { from: shiftDay(covered.from, -input.window), to: shiftDay(covered.to, input.window) } : null;

  // The ledger side.
  const byKey = new Map<RowKey, GridRow>();
  const ledger: LedgerItem[] = [];
  const adjustments: RowKey[] = [];
  for (const row of accountRows(input.rows, accountId)) {
    if (row.deleted || row.cascade) continue;
    const delta = draftDelta(row, accountId);
    if (delta === 0n) continue;
    const day = dayKey(row.tx.occurredAt, timezone);
    if (day < period.from || day > period.to || !reach || day < reach.from || day > reach.to) continue;
    if (ADJUSTING.has(row.tx.type)) {
      if (inCovered(day)) adjustments.push(row.key);
      continue;
    }
    byKey.set(row.key, row);
    ledger.push({ key: row.key, at: Date.parse(row.tx.occurredAt), day, delta });
  }

  const stmt: StmtItem[] = inPeriod.map((r, pos) => ({ source: r.source, pos, at: r.at, day: r.day, delta: r.delta }));
  const result = matchStatement(stmt, ledger, input.window, input.rejected);
  const pairs = amountPairs(result.stmt, result.ledger, (key) => isPlain(byKey.get(key)!, accountId, input.myMemberId));
  const differs: DiffView[] = pairs.map((p) => ({ ...p, decision: input.decisions.get(rejectKey(p.source, p.key)) ?? null }));
  const heldStmt = new Set(differs.filter((d) => d.decision !== 'reject').map((d) => d.source));
  const heldKeys = new Set(differs.filter((d) => d.decision !== 'reject').map((d) => d.key));

  const bySource = new Map(inPeriod.map((r) => [r.source, r] as const));
  const timeEdits: TimeEdit[] = [];
  for (const m of result.matches) {
    const s = bySource.get(m.source)!;
    for (const key of m.keys) {
      const tx = byKey.get(key)!.tx;
      if (parsed.timed) {
        if (Date.parse(tx.occurredAt) !== s.at) timeEdits.push({ key, occurredAt: new Date(s.at).toISOString() });
      } else if (dayKey(tx.occurredAt, timezone) !== s.day) timeEdits.push({ key, day: s.day });
    }
  }

  const amountEdits = differs
    .filter((d) => d.decision === 'accept')
    .map((d) => {
      const delta = bySource.get(d.source)!.delta;
      return { key: d.key, amountMinor: Number(delta < 0n ? -delta : delta) };
    });

  return {
    live,
    chain,
    outOfTime: outOfTime(live),
    inPeriod,
    outside,
    span,
    covered,
    matches: result.matches,
    fresh: result.stmt.filter((s) => !heldStmt.has(s.source)).map((s) => bySource.get(s.source)!),
    onlyApp: result.ledger.filter((l) => inCovered(l.day) && !heldKeys.has(l.key)).map((l) => l.key),
    adjustments,
    differs,
    timeEdits,
    amountEdits,
    ledgerCount: ledger.filter((l) => inCovered(l.day)).length,
  };
}

function daySpan(rows: readonly LiveRow[]): { from: string; to: string } | null {
  if (rows.length === 0) return null;
  let from = rows[0]!.day;
  let to = from;
  for (const r of rows) {
    if (r.day < from) from = r.day;
    if (r.day > to) to = r.day;
  }
  return { from, to };
}
