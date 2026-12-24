/**
 * "Bank koʻchirmasi", the review: the parsed statement against the workbench's rows of the account.
 * Pure — the rows come in with the draft applied (GridRow), so a row added or changed in the draft
 * counts as the ledger has it and a row staged for deletion matches nothing.
 *
 *   chain     over every live statement row (the statement's own arithmetic does not depend on what
 *             is loaded).
 *   breaks    what each break of the period means (fills.ts): two that undo each other are left alone;
 *             a "gap" that is missing an operation takes a row in its place when the user asked for
 *             one (`filled`) or when the app has that operation already — an amount like it among the
 *             ledger rows no statement row matched. The rest of the review sees that row as any other:
 *             matched, or "Yangi". Statement rows are matched first, so it takes nothing from them.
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
import { isCrossCurrency, isFeeRow, isSealed, MAX_AMOUNT } from '../../model/rules';
import type { RowKey } from '../../model/types';
import { accountRows, draftDelta } from '../reconcile';
import { buildChain, outOfTime, type Chain, type ChainBreak } from './chain';
import { filledBreak, fillRow, fillSource, isFill, returningPairs, rowsOff, withFills } from './fills';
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
  /** Breaks the user wants a row in place of, by `ChainBreak.source`. */
  filled: ReadonlySet<number>;
  /** The note of such a row. */
  fillNote: string;
  timezone: string;
  myMemberId: number;
}

export interface DiffView {
  source: number;
  key: RowKey;
  decision: Decision | null;
}

/**
 *   open      nothing was done about it (`fillable`: a row may stand in for it);
 *   filled    a row stands in for it, among the new ones;
 *   app       the app has that operation;
 *   returns   undone by another break (`other`: that one's row).
 */
export interface BreakView extends ChainBreak {
  state: 'open' | 'filled' | 'app' | 'returns';
  fillable: boolean;
  other?: number;
}

export type TimeEdit = { key: RowKey; occurredAt: string } | { key: RowKey; day: string };

export interface Review {
  /** Every live row (bank order), the ones standing in for a break included. */
  live: LiveRow[];
  /** The chain over them. */
  chain: Chain;
  /** The statement's own breaks inside the period, and how many more there are outside it. */
  breaks: BreakView[];
  breaksOutside: number;
  /** Live rows whose stated balance the ledger, which goes by time, cannot be held to (chain.ts, fills.ts). */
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
  const stated = parsed.rows.filter(isLive);
  const own = buildChain(stated);
  const inside = (r: LiveRow) => r.day >= period.from && r.day <= period.to;
  const statedIn = stated.filter(inside);
  const months = new Map<string, number>();
  for (const r of stated) if (!inside(r)) months.set(r.day.slice(0, 7), (months.get(r.day.slice(0, 7)) ?? 0) + 1);
  const outside = [...months].sort(([a], [b]) => (a < b ? -1 : 1)).map(([month, count]) => ({ month, count }));
  const span = daySpan(stated);
  const covered = daySpan(statedIn);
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

  const item = (r: LiveRow, pos: number): StmtItem => ({ source: r.source, pos, at: r.at, day: r.day, delta: r.delta });
  const result = matchStatement(statedIn.map(item), ledger, input.window, input.rejected);

  // The breaks: what the app has of the missing operations, then what the user asked for.
  const pairs = own.usable ? returningPairs(stated, own.breaks) : [];
  const other = new Map(pairs.flatMap((p) => [[p.first, p.second] as const, [p.second, p.first] as const]));
  const position = new Map(stated.map((r, i) => [r.source, i] as const));
  const offered = new Map<number, LiveRow>();
  if (own.usable && covered) {
    for (const b of own.breaks) {
      if (b.kind !== 'gap' || other.has(b.source) || (b.diff < 0n ? -b.diff : b.diff) > BigInt(MAX_AMOUNT)) continue;
      const i = position.get(b.source)!;
      if (!inside(stated[i]!)) continue;
      const fill = fillRow(b, stated[i]!, stated[i - 1]!, input.fillNote, timezone);
      if (inCovered(fill.day)) offered.set(fill.source, fill);
    }
  }
  const had = matchStatement([...offered.values()].map(item), result.ledger, input.window, input.rejected);
  const inApp = new Set(had.matches.map((m) => m.source));
  const fills = new Map([...offered].filter(([source]) => inApp.has(source) || input.filled.has(filledBreak(source))));
  const live = withFills(stated, fills);
  const chain: Chain = fills.size > 0 ? buildChain(live) : own;
  if (pairs.length > 0) chain.pairs = pairs;
  const inPeriod = live.filter(inside);
  const mine = own.breaks.filter((b) => inside(stated[position.get(b.source)!]!));
  const breaks = mine.map((b): BreakView => {
    const source = fillSource(b.source);
    const partner = other.get(b.source);
    const state = partner !== undefined ? 'returns' : inApp.has(source) ? 'app' : fills.has(source) ? 'filled' : 'open';
    return { ...b, state, fillable: offered.has(source), ...(partner !== undefined ? { other: partner } : {}) };
  });
  const alike = amountPairs(result.stmt, had.ledger, (key) => isPlain(byKey.get(key)!, accountId, input.myMemberId));
  const differs: DiffView[] = alike.map((p) => ({ ...p, decision: input.decisions.get(rejectKey(p.source, p.key)) ?? null }));
  const heldStmt = new Set(differs.filter((d) => d.decision !== 'reject').map((d) => d.source));
  const isFresh = new Set([...result.stmt.filter((s) => !heldStmt.has(s.source)).map((s) => s.source), ...[...fills.keys()].filter((source) => !inApp.has(source))]);
  const heldKeys = new Set(differs.filter((d) => d.decision !== 'reject').map((d) => d.key));

  const bySource = new Map(inPeriod.map((r) => [r.source, r] as const));
  const order = new Map(inPeriod.map((r, i) => [r.source, i] as const));
  const matches = had.matches.length > 0 ? [...result.matches, ...had.matches].sort((x, y) => order.get(x.source)! - order.get(y.source)!) : result.matches;
  const timeEdits: TimeEdit[] = [];
  for (const m of matches) {
    const s = bySource.get(m.source)!;
    for (const key of m.keys) {
      const tx = byKey.get(key)!.tx;
      if (isFill(m.source)) {
        // Its moment is made up: a row of the app already between the same two rows stays where it is.
        const i = position.get(filledBreak(m.source))!;
        const now = Date.parse(tx.occurredAt);
        if (now > stated[i - 1]!.at && now < stated[i]!.at) continue;
      }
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
    breaks,
    breaksOutside: own.breaks.length - mine.length,
    outOfTime: pairs.length > 0 ? new Set([...outOfTime(live), ...rowsOff(live, pairs)]) : outOfTime(live),
    inPeriod,
    outside,
    span,
    covered,
    matches,
    fresh: inPeriod.filter((r) => isFresh.has(r.source)),
    onlyApp: had.ledger.filter((l) => inCovered(l.day) && !heldKeys.has(l.key)).map((l) => l.key),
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
