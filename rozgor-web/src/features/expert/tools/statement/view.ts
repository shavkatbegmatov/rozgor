/**
 * "Bank koʻchirmasi": what the dialog's parts share — the host's interface and text helpers. The
 * dialog only renders and dispatches; every decision is made in the pure modules next to it.
 */
import type { Account, Category, Member } from '../../../../api/types';
import { dayKey, timeOfDay } from '../../../../lib/dates';
import { formatDirected, formatMoney } from '../../../../lib/money';
import type { DraftState, GridRow, Proposal } from '../../model/draft';
import { formatDayInput } from '../../model/parse';
import type { Period } from '../../model/period';
import type { RulesContext } from '../../model/rules';
import type { RowKey } from '../../model/types';
import type { ExpertT } from '../../i18n';
import type { ChoiceItem } from '../../ui/Combobox';
import { lineOf, type StatementDoc } from './doc';
import { filledBreak, isFill } from './fills';

export interface StatementLookups {
  accounts: readonly Account[];
  categories: readonly Category[];
  members: readonly Member[];
  account: (id: number | null | undefined) => Account | undefined;
  category: (id: number | null | undefined) => Category | undefined;
  member: (id: number | null | undefined) => Member | undefined;
}

/** What the workbench gives the dialog, and what the dialog asks of it. */
export interface StatementHost {
  t: ExpertT;
  userId: number;
  hid: number;
  timezone: string;
  myMemberId: number;
  lookups: StatementLookups;
  /** Active accounts, labelled as in the workbench. */
  accountItems: readonly ChoiceItem[];
  categoryItems: (kind: 'expense' | 'income') => readonly ChoiceItem[];
  accountName: (id: number) => string;
  /** The workbench's rows, the draft applied. */
  rows: readonly GridRow[];
  draft: DraftState;
  rulesCtx: RulesContext;
  period: Period;
  /** The period's rows are still loading. */
  loading: boolean;
  /** A save is on its way: the draft holds still. */
  locked: boolean;
  /** Operations the draft holds now, and how many one save takes. */
  draftOps: number;
  maxOps: number;
  initialAccount: number | null;
  /** Applies a proposal as one command; its undo id, or null when the draft is held. */
  onApply: (proposal: Proposal) => number | null;
  /** Takes that command back; false when something was done after it. */
  onUndo: (id: number) => boolean;
  /** Rows were added to the draft: the grid selects them (the dialog keeps the focus). */
  onLand: (keys: readonly RowKey[]) => void;
  /** Closes the dialog and pins rows in the grid. */
  onPin: (label: string, keys: readonly RowKey[]) => void;
  /** Closes the dialog, changes the period (asking about unsaved changes) and comes back. */
  onPeriod: (next: Period) => void;
  onReconcile: (accountId: number) => void;
  onClose: () => void;
}

/** A command the dialog gave the draft, as its log shows it (newest first; this dialog session only). */
export interface LogEntry {
  seq: number;
  text: string;
  skipped: string | null;
  /** The draft's undo id (null: nothing was applied). */
  undo: number | null;
  undone: boolean;
  /** The decisions the command took away: they come back (merged into the current ones) with its undo. */
  restore?: { decisions: StatementDoc['decisions'] };
}

export const dayText = (day: string) => formatDayInput(day);

export function momentText(ms: number, timezone: string, withTime = true): string {
  const d = new Date(ms);
  return withTime ? `${formatDayInput(dayKey(d, timezone))} ${timeOfDay(d, timezone)}` : formatDayInput(dayKey(d, timezone));
}

export const money = (minor: bigint | number, currency: string) => formatMoney(minor, currency);

/** −150 000 soʻm / +150 000 soʻm: the direction without colour. */
export function signedMoney(delta: bigint, currency: string): string {
  return formatDirected(delta < 0n ? -delta : delta, currency, delta < 0n ? 'out' : 'in');
}

/** Rows shown at a time in a long list; "Yana N ta" shows more. */
export const PAGE = 150;

/** A statement row's name: its own number in the file, or the row a made-up one stands before. */
export function rowName(t: StatementHost['t'], doc: StatementDoc, source: number): string {
  return isFill(source) ? t('expert.stmt.fill.rowNo', { n: lineOf(doc, filledBreak(source)) }) : t('expert.stmt.rowNo', { n: lineOf(doc, source) });
}
