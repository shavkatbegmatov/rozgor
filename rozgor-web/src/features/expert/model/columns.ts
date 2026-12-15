/**
 * The grid's columns. Widths are in unscaled CSS pixels (the screen multiplies by the UI scale), so a
 * saved width means the same at every scale. The first three columns are frozen (they stay put while
 * the rest scrolls sideways) and cannot be hidden or moved; date can be resized. A tool's column
 * ("Qoldiq" of the reconciliation) is shown only while its tool is on, right after the amount, and is
 * not in the columns menu. "Tekshirilgan" (reconciliation marks) is an ordinary column, except that
 * the reconciliation shows it after "Qoldiq" even when it is turned off.
 */
import { px, type Scale } from './layout';
import type { EditField } from './types';

export type ColumnId =
  | 'select'
  | 'status'
  | 'date'
  | 'time'
  | 'type'
  | 'category'
  | 'amount'
  | 'balance'
  | 'mark'
  | 'account'
  | 'toAccount'
  | 'toAmount'
  | 'member'
  | 'note'
  | 'links'
  | 'source'
  | 'createdBy'
  | 'createdAt'
  | 'updatedAt';

export type Tier = 'compact' | 'standard' | 'wide';

export const FIELD_COLUMN: Record<EditField, ColumnId> = {
  date: 'date',
  time: 'time',
  amount: 'amount',
  toAmount: 'toAmount',
  category: 'category',
  account: 'account',
  toAccount: 'toAccount',
  member: 'member',
  note: 'note',
  statedBalance: 'balance',
};

export interface ColumnDef {
  readonly id: ColumnId;
  /** Default width, unscaled px. */
  readonly width: number;
  readonly min: number;
  readonly frozen?: boolean;
  /** Not resizable, hideable or movable (selection, status). */
  readonly fixed?: boolean;
  readonly align?: 'end' | 'center';
  /** The cell edits this field. */
  readonly field?: EditField;
  readonly sortable: boolean;
  /** Takes the room left over (at least its width). */
  readonly flex?: boolean;
  /** Shown by default only when there is room for it. */
  readonly defaultFrom?: Tier;
  /** Hidden until the user turns it on. */
  readonly optional?: boolean;
  /** Shown only by a tool (not in the columns menu, never saved in the order). */
  readonly tool?: boolean;
}

export const COLUMNS: readonly ColumnDef[] = [
  { id: 'select', width: 36, min: 36, frozen: true, fixed: true, align: 'center', sortable: false },
  { id: 'status', width: 28, min: 28, frozen: true, fixed: true, align: 'center', sortable: false },
  { id: 'date', width: 92, min: 88, frozen: true, field: 'date', sortable: true },
  { id: 'time', width: 56, min: 52, field: 'time', sortable: true },
  { id: 'type', width: 84, min: 72, sortable: true },
  { id: 'category', width: 146, min: 110, field: 'category', sortable: true },
  { id: 'amount', width: 124, min: 100, align: 'end', field: 'amount', sortable: true },
  { id: 'balance', width: 148, min: 110, align: 'end', field: 'statedBalance', sortable: false },
  { id: 'mark', width: 30, min: 30, align: 'center', sortable: false, defaultFrom: 'standard' },
  { id: 'account', width: 118, min: 96, field: 'account', sortable: true },
  { id: 'toAccount', width: 118, min: 96, field: 'toAccount', sortable: true },
  { id: 'toAmount', width: 124, min: 96, align: 'end', field: 'toAmount', sortable: true, optional: true },
  { id: 'member', width: 84, min: 80, field: 'member', sortable: true },
  // Flex: it takes whatever is left, so its own width only decides what fits without scrolling sideways.
  { id: 'note', width: 140, min: 140, field: 'note', sortable: true, flex: true },
  { id: 'links', width: 72, min: 64, sortable: false, defaultFrom: 'standard' },
  { id: 'source', width: 76, min: 60, sortable: true, defaultFrom: 'wide' },
  { id: 'createdBy', width: 116, min: 80, sortable: true, defaultFrom: 'wide' },
  { id: 'createdAt', width: 132, min: 100, sortable: true, defaultFrom: 'wide' },
  { id: 'updatedAt', width: 132, min: 100, sortable: true, defaultFrom: 'wide' },
];

export const COLUMN = Object.fromEntries(COLUMNS.map((c) => [c.id, c])) as Record<ColumnId, ColumnDef>;
export const COLUMN_IDS: readonly ColumnId[] = COLUMNS.map((c) => c.id);
const FROZEN: readonly ColumnId[] = COLUMNS.filter((c) => c.frozen).map((c) => c.id);
const MAX_WIDTH = 640;

const TIER_RANK: Record<Tier, number> = { compact: 0, standard: 1, wide: 2 };

export interface ColumnPrefs {
  /** Order of the movable columns (unknown ids ignored, missing ones appended in default order). */
  order: ColumnId[];
  /** Explicit show/hide; a column without an entry follows the default for the screen size. */
  visible: Partial<Record<ColumnId, boolean>>;
  /** Width overrides, unscaled px. */
  widths: Partial<Record<ColumnId, number>>;
}

export const DEFAULT_COLUMN_PREFS: ColumnPrefs = { order: [], visible: {}, widths: {} };

export function isDefaultVisible(def: ColumnDef, tier: Tier): boolean {
  if (def.optional) return false;
  return !def.defaultFrom || TIER_RANK[tier] >= TIER_RANK[def.defaultFrom];
}

export function isVisible(id: ColumnId, prefs: ColumnPrefs, tier: Tier): boolean {
  const def = COLUMN[id];
  if (def.frozen) return true;
  return prefs.visible[id] ?? isDefaultVisible(def, tier);
}

/** Movable columns in the user's order (a tool's column is not among them). */
export function movableOrder(prefs: ColumnPrefs): ColumnId[] {
  const movable = COLUMN_IDS.filter((id) => !COLUMN[id].frozen && !COLUMN[id].tool);
  const known = prefs.order.filter((id, i) => movable.includes(id) && prefs.order.indexOf(id) === i);
  return [...known, ...movable.filter((id) => !known.includes(id))];
}

export const clampWidth = (id: ColumnId, width: number) => Math.round(Math.min(MAX_WIDTH, Math.max(COLUMN[id].min, width)));

export interface LaidColumn {
  readonly def: ColumnDef;
  /** Index among the visible columns (aria-colindex − 1). */
  readonly index: number;
  /** Unscaled width. */
  readonly width: number;
}

/**
 * The visible columns, frozen first, with their unscaled widths (`balance`: always shown while
 * reconciling even if the user hid it, and `mark` right after it).
 */
export function layoutColumns(prefs: ColumnPrefs, tier: Tier, balance = false): LaidColumn[] {
  const ids = [...FROZEN, ...movableOrder(prefs).filter((id) => isVisible(id, prefs, tier))];
  if (balance) {
    const extra: ColumnId[] = [];
    if (!ids.includes('balance')) extra.push('balance');
    if (!ids.includes('mark')) extra.push('mark');
    if (extra.length > 0) {
      const at = ids.indexOf('balance') >= 0 ? ids.indexOf('balance') : ids.indexOf('amount');
      ids.splice(at < 0 ? ids.length : at + 1, 0, ...extra);
    }
  }
  return ids.map((id, index) => ({ def: COLUMN[id], index, width: clampWidth(id, prefs.widths[id] ?? COLUMN[id].width) }));
}

/** Moves a movable column before another one (or to the end). */
export function moveColumn(prefs: ColumnPrefs, id: ColumnId, before: ColumnId | null): ColumnPrefs {
  if (COLUMN[id].frozen || id === before) return prefs;
  const order = movableOrder(prefs).filter((c) => c !== id);
  const at = before === null ? order.length : order.indexOf(before);
  order.splice(at < 0 ? order.length : at, 0, id);
  return { ...prefs, order };
}

/** Moves a movable column one step left (−1) or right (+1) among all movable ones. */
export function nudgeColumn(prefs: ColumnPrefs, id: ColumnId, delta: -1 | 1): ColumnPrefs {
  const order = movableOrder(prefs);
  const from = order.indexOf(id);
  const to = from + delta;
  if (from < 0 || to < 0 || to >= order.length) return prefs;
  order.splice(from, 1);
  order.splice(to, 0, id);
  return { ...prefs, order };
}

/**
 * A reconciliation on a compact screen: columns that matter less there make room, in this order, so
 * that date, type, category, amount, the accounts, note and the balance fit without scrolling sideways.
 */
export const RECONCILE_DROP: readonly ColumnId[] = ['createdAt', 'updatedAt', 'createdBy', 'source', 'toAmount', 'links', 'time', 'member'];

/** Leaves out columns of `drop`, in order, until the rest fit in `available` (scaled px); re-indexed. */
export function fitColumns(columns: readonly LaidColumn[], available: number, scale: Scale, drop: readonly ColumnId[]): readonly LaidColumn[] {
  let ids = columns.map((c) => c.def.id);
  const width = (list: readonly ColumnId[]) => columns.filter((c) => list.includes(c.def.id)).reduce((sum, c) => sum + px(c.width, scale), 0);
  for (const id of drop) {
    if (width(ids) <= available) break;
    ids = ids.filter((c) => c !== id);
  }
  if (ids.length === columns.length) return columns;
  return columns.filter((c) => ids.includes(c.def.id)).map((c, index) => ({ ...c, index }));
}
