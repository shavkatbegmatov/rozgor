/**
 * Reconciliation marks and durable checkpoints in the workbench (contract: `Transaction.reconciled`,
 * `Account.reconciledUntil`, `AccountCheckpoint`).
 *
 * A mark is the server's record that a checkpoint confirmed a row's effect on one account: the effect
 * (signed) and the time as they were then. The server says how each mark stands now; the draft is
 * judged here the way the server will judge it after the save:
 *
 *   changed  the row's effect on the account differs from the confirmed one (amount, account, a
 *            transfer's received amount; the row no longer touches the account);
 *   moved    the effect is the same, but the row is no longer in the interval of the checkpoint that
 *            marked it: its covering checkpoint (the account's first one after its time) is another
 *            one, or there is none. Moving the row in time does it — so does a checkpoint added inside
 *            a reconciled interval, with no edit at all; reconciling the covering one re-homes it;
 *   deleted  the row, or the transfer its fee goes with, is staged for deletion.
 *
 * Only a change of money, account or time can cost a mark; a category, note or member change cannot.
 * Every draft path (a cell, the bulk panel, fill, paste, split, merge, duplicates, delete) ends in a
 * GridRow, so this one reading of a row covers them all. A row the draft creates — or changes — in the
 * interval of a reconciled checkpoint lands in a reconciled period: it will be unmarked there, and the
 * checkpoint broken. All of it is a soft warning: nothing is refused.
 */
import type { AccountCheckpoint, Transaction, TransactionReconciledMark } from '../../../api/types';
import { dayKey, parseDayKey, shiftDay, timeOfDay, zonedToUtc } from '../../../lib/dates';
import type { GridRow } from './draft';
import { MAX_DAYS, periodDays, type Period } from './period';
import { MONEY_FIELDS, serverKey, type PatchField, type RowKey } from './types';

export type Mark = TransactionReconciledMark;
export type Loss = 'changed' | 'moved' | 'deleted';

/** What a row does to the account's balance, in minor units (the ledger's posting signs). */
export function accountDelta(tx: Transaction, accountId: number): bigint {
  const amount = BigInt(tx.amountMinor);
  switch (tx.type) {
    case 'expense':
    case 'debt_out':
      return tx.accountId === accountId ? -amount : 0n;
    case 'income':
    case 'debt_in':
    case 'opening':
    case 'adjustment':
      return tx.accountId === accountId ? amount : 0n;
    case 'transfer':
      if (tx.accountId === accountId) return -amount;
      if (tx.toAccountId === accountId) return BigInt(tx.toAmountMinor ?? tx.amountMinor);
      return 0n;
    case 'debt_charge':
    case 'debt_opening':
      return 0n;
  }
}

/** The accounts a row moves money on (a debt charge or a debt's opening moves none). */
export function touchedAccounts(tx: Transaction): number[] {
  if (tx.type === 'debt_charge' || tx.type === 'debt_opening' || tx.accountId === null) return [];
  return tx.type === 'transfer' && tx.toAccountId !== null && tx.toAccountId !== tx.accountId ? [tx.accountId, tx.toAccountId] : [tx.accountId];
}

/** A checkpoint as the marks see it: which one, when (ms), and whether it is reconciled. */
export interface CheckpointRef {
  id: number;
  at: number;
  reconciled: boolean;
}

/**
 * What the grid knows of the accounts' checkpoints: each account's list by time — absent while it
 * loads — and each account's `reconciledUntil` (ms, or null), which stands in for a missing list.
 */
export interface MarkContext {
  checkpoints: ReadonlyMap<number, readonly CheckpointRef[]>;
  reconciledUntil: (accountId: number) => number | null;
}

/** The checkpoint covering a time: the first one after it (null: past the last one). */
export function covering(list: readonly CheckpointRef[], t: number): CheckpointRef | null {
  return list.find((c) => c.at > t) ?? null;
}

const TIME_FIELDS: ReadonlySet<PatchField> = new Set([...MONEY_FIELDS, 'occurredAt']);

/** The draft changes what a mark is about: the money, an account or the time — or deletes the row. */
export function draftMoves(row: GridRow): boolean {
  if (row.deleted || row.cascade) return true;
  for (const f of row.changed) if (TIME_FIELDS.has(f)) return true;
  return false;
}

/**
 * How a mark would stand if the row were saved as the draft has it (null: it holds). `savedAt` is the
 * row's time on the server: while the account's checkpoints load, an unchanged time keeps the server's
 * word and any other time may have left the interval.
 */
export function markAfter(mark: Mark, tx: Transaction, savedAt: string, gone: boolean, ctx: MarkContext): Loss | null {
  if (gone) return 'deleted';
  if (accountDelta(tx, mark.accountId) !== BigInt(mark.amountMinor)) return 'changed';
  const at = Date.parse(tx.occurredAt);
  const list = ctx.checkpoints.get(mark.accountId);
  if (list) return covering(list, at)?.id === mark.checkpointId ? null : 'moved';
  if (at !== Date.parse(savedAt)) return 'moved';
  return mark.state === 'moved' ? 'moved' : null;
}

/** The row's time falls in a reconciled checkpoint's interval of the account. */
export function inReconciled(accountId: number, at: number, ctx: MarkContext): boolean {
  const list = ctx.checkpoints.get(accountId);
  if (list) return covering(list, at)?.reconciled ?? false;
  const until = ctx.reconciledUntil(accountId);
  return until !== null && at < until;
}

export interface MarkLoss {
  mark: Mark;
  why: Loss;
}

/**
 * How a row reads in the "Tekshirilgan" column:
 *   none     not reconciled on any account;
 *   ok       every account it touches is reconciled, and every mark holds;
 *   partial  reconciled on some of its accounts only (a transfer checked on one side);
 *   broken   a mark no longer holds (changed, moved) — the server's verdict, which the draft keeps;
 *            all of them `moved` is the calm case: reconciling the covering checkpoint mends it;
 *   warn     the draft costs marks that hold now (`losses`), or the row lands in a reconciled period
 *            of an account it has no mark on (`enters`). The marks the draft would mend read as `ok`.
 */
export type RowMarks =
  | { kind: 'none' }
  | { kind: 'ok'; marks: readonly Mark[] }
  | { kind: 'partial'; marks: readonly Mark[]; missing: readonly number[] }
  | { kind: 'broken'; marks: readonly Mark[]; broken: readonly MarkLoss[] }
  | { kind: 'warn'; marks: readonly Mark[]; losses: readonly MarkLoss[]; enters: readonly number[] };

const NONE: RowMarks = { kind: 'none' };

export function rowMarks(row: GridRow, ctx: MarkContext): RowMarks {
  const marks = row.saved?.reconciled ?? [];
  const moves = row.isNew || draftMoves(row);
  if (marks.length === 0 && !moves) return NONE;
  const gone = row.deleted || row.cascade;
  const losses: MarkLoss[] = [];
  const broken: MarkLoss[] = [];
  for (const mark of marks) {
    // An untouched row: the server's word (the instants may still be loading).
    const after = moves ? markAfter(mark, row.tx, row.saved?.occurredAt ?? row.tx.occurredAt, gone, ctx) : mark.state === 'ok' ? null : mark.state;
    if (after === null) continue;
    if (mark.state === 'ok') losses.push({ mark, why: after });
    else broken.push({ mark, why: after });
  }
  const marked = new Set(marks.map((m) => m.accountId));
  const accounts = gone ? [] : touchedAccounts(row.tx);
  const at = Date.parse(row.tx.occurredAt);
  const enters = moves ? accounts.filter((id) => !marked.has(id) && inReconciled(id, at, ctx)) : [];
  if (losses.length > 0 || enters.length > 0) return { kind: 'warn', marks, losses, enters };
  if (broken.length > 0) return { kind: 'broken', marks, broken };
  if (marks.length === 0) return NONE;
  const missing = accounts.filter((id) => !marked.has(id));
  return missing.length > 0 ? { kind: 'partial', marks, missing } : { kind: 'ok', marks };
}

/** The facet a row falls in: the server's state of its marks (a row being edited does not jump). */
export type MarkFacet = 'reconciled' | 'unreconciled' | 'changed';
export const MARK_FACETS: readonly MarkFacet[] = ['reconciled', 'unreconciled', 'changed'];

export function markFacet(row: GridRow): MarkFacet {
  const marks = row.saved?.reconciled ?? [];
  if (marks.length === 0) return 'unreconciled';
  return marks.some((m) => m.state !== 'ok') ? 'changed' : 'reconciled';
}

/** What a save would do to reconciliation: rows losing marks, rows landing in reconciled periods. */
export interface MarkImpact {
  losing: number;
  entering: number;
}

/**
 * Over the rows a save sends: all of them, or a part (`only`: the part's keys) — with the fee that
 * goes with a transfer the part deletes. A row the draft does not touch never counts.
 */
export function markImpact(rows: Iterable<GridRow>, ctx: MarkContext, only?: ReadonlySet<RowKey>): MarkImpact {
  const impact: MarkImpact = { losing: 0, entering: 0 };
  for (const row of rows) {
    if (only && !only.has(row.key) && !(row.cascade && row.saved?.relatedId != null && only.has(serverKey(row.saved.relatedId)))) continue;
    const m = rowMarks(row, ctx);
    if (m.kind !== 'warn') continue;
    if (m.losses.length > 0) impact.losing++;
    else impact.entering++;
  }
  return impact;
}

// ── Checkpoints ─────────────────────────────────────────────────────────────

/** Each account's checkpoints as `MarkContext` takes them. */
export function checkpointRefs(lists: ReadonlyMap<number, readonly AccountCheckpoint[]>): Map<number, CheckpointRef[]> {
  const out = new Map<number, CheckpointRef[]>();
  for (const [accountId, list] of lists) {
    out.set(
      accountId,
      list.map((c) => ({ id: c.id, at: Date.parse(c.at), reconciled: c.reconciledAt !== null })).sort((a, b) => a.at - b.at),
    );
  }
  return out;
}

/**
 * An instant from what the user types: a day and an optional "HH:MM" in the household's zone. Without
 * a time: the day's start, or its end (the next day's 00:00). Null when either does not parse.
 */
export function dayTimeAt(day: string, time: string | null, timezone: string, noTime: 'start' | 'end'): string | null {
  if (!parseDayKey(day)) return null;
  let at = { day, hour: 0, minute: 0 };
  if (time === null || time.trim() === '') {
    if (noTime === 'end') at = { ...at, day: shiftDay(day, 1) };
  } else {
    const m = /^(\d{1,2}):(\d{2})$/.exec(time.trim());
    if (!m || Number(m[1]) > 23 || Number(m[2]) > 59) return null;
    at = { ...at, hour: Number(m[1]), minute: Number(m[2]) };
  }
  const p = parseDayKey(at.day)!;
  return zonedToUtc(p.year, p.month, p.day, at.hour, at.minute, timezone).toISOString();
}

/**
 * A checkpoint's instant. Without a time it is the end of the day, so the balance covers every row of
 * that day (a checkpoint counts the rows strictly before it).
 */
export function checkpointAt(day: string, time: string | null, timezone: string): string | null {
  return dayTimeAt(day, time, timezone, 'end');
}

/** The inverse, for editing: midnight reads as the end of the previous day (no time). */
export function checkpointDayTime(at: string, timezone: string): { day: string; time: string | null } {
  const time = timeOfDay(at, timezone);
  const day = dayKey(at, timezone);
  return time === '00:00' ? { day: shiftDay(day, -1), time: null } : { day, time };
}

/**
 * The workbench period that shows a checkpoint's interval `[from, at)`: from the day of `from` to the
 * day of the last moment before `at`. An interval longer than the workbench holds (400 days; the
 * first checkpoint's runs from the beginning of history) keeps its end — the rows nearest the
 * checkpoint — and says it was cut.
 */
export function intervalPeriod(from: string | null, at: string, timezone: string): { period: Period; clamped: boolean } {
  const to = dayKey(new Date(Date.parse(at) - 1), timezone);
  const earliest = shiftDay(to, -(MAX_DAYS - 1));
  if (from === null) return { period: { from: earliest, to }, clamped: true };
  const start = dayKey(from, timezone);
  const period = { from: start <= to ? start : to, to };
  return periodDays(period) > MAX_DAYS ? { period: { from: earliest, to }, clamped: true } : { period, clamped: false };
}

/** The checkpoints that fall inside the loaded range `[from, to]` (bounds as the API takes them). */
export function checkpointsIn(list: readonly AccountCheckpoint[], bounds: { from: string; to: string }): AccountCheckpoint[] {
  const from = Date.parse(bounds.from);
  const to = Date.parse(bounds.to);
  return list.filter((c) => {
    const at = Date.parse(c.at);
    return at >= from && at <= to;
  });
}
