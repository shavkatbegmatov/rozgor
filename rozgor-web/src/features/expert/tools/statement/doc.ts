/**
 * "Bank koʻchirmasi", the user's work on one statement: the table as read, the columns, every
 * decision taken. It lives in memory only (data/statementMemory.ts) — never in browser storage, a
 * URL or a log — and is gone at logout or when the tab closes.
 *
 * Decisions are keyed by the statement row's source index (its row in the sheet), which never moves
 * while the same sheet is open; the ledger side by RowKey, which survives refetches. The user never
 * sees that index: a row is named by its own number in the file (`lineOf`).
 */
import type { DayOrder } from '../paste/cells';
import type { SignMode } from '../paste/importRows';
import type { TableSheet } from '../files/readTable';
import { initialLayout, type Mapping } from './layout';
import type { FreshView } from './freshGroups';
import { DEFAULT_WINDOW, type Window } from './match';
import type { Decision } from './review';
import type { RowEdits, WordDirection } from './rows';
import type { Target } from './targets';

export type Step = 'source' | 'columns' | 'review';

export interface StatementDoc {
  /** The file's name ('' for pasted text). */
  name: string;
  sheets: TableSheet[];
  sheet: number;
  accountId: number;
  headerRow: number | null;
  mapping: Mapping;
  dayOrder: DayOrder | null;
  sign: SignMode;
  edits: ReadonlyMap<number, RowEdits>;
  excluded: ReadonlySet<number>;
  flipped: ReadonlySet<number>;
  /** Directions chosen for the type column's words («Yoʻnalish soʻzlari»), by `typeKey`. */
  typeWords: ReadonlyMap<string, WordDirection>;
  window: Window;
  /** Loose matches undone ("Mos emas"). */
  rejected: ReadonlySet<string>;
  /** Breaks of the chain a row stands in for (fills.ts), by the row that does not follow. */
  filled: ReadonlySet<number>;
  /** Amount pairs decided. */
  decisions: ReadonlyMap<string, Decision>;
  /** New rows unchecked (not to be added). */
  skipped: ReadonlySet<number>;
  /** What one row becomes: a category or a transfer (targets.ts). */
  rowPicks: ReadonlyMap<number, Target>;
  /** What every row of a direction and note becomes (`notePickKey`). */
  notePicks: ReadonlyMap<string, Target>;
  /** How the new rows are listed (null: what suits their number, `defaultView`). */
  freshView: FreshView | null;
  /** Default categories by direction (never a transfer: plan.ts). */
  defaults: { expense: number | null; income: number | null };
  /** Month-start checkpoints (null: the default for the span). */
  monthStarts: boolean | null;
  step: Step;
  /** A decision was taken in the review: closing over it asks first. */
  touched: boolean;
}

/** The sheet with the most rows (the first of equals). */
export function largestSheet(sheets: readonly TableSheet[]): number {
  let best = 0;
  sheets.forEach((s, i) => {
    if (s.rows.length > (sheets[best]?.rows.length ?? 0)) best = i;
  });
  return best;
}

/**
 * The sheet to open for an account whose card ends in `card`: that card's own, when the table is a bank
 * bot's chat (one sheet per card); else the largest.
 */
export function sheetFor(sheets: readonly TableSheet[], card: string | null | undefined): number {
  const own = card ? sheets.findIndex((s) => s.chat?.card === card) : -1;
  return own >= 0 ? own : largestSheet(sheets);
}

/** The columns as found on a sheet; everything decided about rows starts over. */
export function withSheet(doc: StatementDoc, sheet: number): StatementDoc {
  const layout = initialLayout(doc.sheets[sheet]?.rows ?? []);
  return {
    ...doc,
    sheet,
    headerRow: layout.headerRow,
    mapping: layout.mapping,
    dayOrder: null,
    edits: new Map(),
    excluded: new Set(),
    flipped: new Set(),
    typeWords: new Map(),
    rejected: new Set(),
    filled: new Set(),
    decisions: new Map(),
    skipped: new Set(),
    rowPicks: new Map(),
    touched: false,
  };
}

export function newDoc(name: string, sheets: TableSheet[], account: { id: number; cardLast4?: string | null }, defaults: StatementDoc['defaults']): StatementDoc {
  const base: StatementDoc = {
    name,
    sheets,
    sheet: 0,
    accountId: account.id,
    headerRow: null,
    mapping: [],
    dayOrder: null,
    sign: 'negativeExpense',
    edits: new Map(),
    excluded: new Set(),
    flipped: new Set(),
    typeWords: new Map(),
    window: DEFAULT_WINDOW,
    rejected: new Set(),
    filled: new Set(),
    decisions: new Map(),
    skipped: new Set(),
    rowPicks: new Map(),
    notePicks: new Map(),
    freshView: null,
    defaults,
    monthStarts: null,
    step: 'columns',
    touched: false,
  };
  return withSheet(base, sheetFor(sheets, account.cardLast4));
}

/** The row's own 1-based number in the file (empty rows were dropped from the sheet, not from it). */
export function lineOf(doc: StatementDoc, source: number): number {
  return doc.sheets[doc.sheet]?.lines[source] ?? source + 1;
}

/** Toggles one member of a set, returning a new set. */
export function toggled<T>(set: ReadonlySet<T>, item: T, on: boolean): Set<T> {
  const next = new Set(set);
  if (on) next.add(item);
  else next.delete(item);
  return next;
}
