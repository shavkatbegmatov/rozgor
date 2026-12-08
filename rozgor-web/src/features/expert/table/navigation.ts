/**
 * Moving the grid's cursor over the flat view (group headers and rows) and its columns. Pure: the
 * grid and the screen share it (keys, editors that move after saving, jumps from the side panel).
 */
import type { ViewItem } from '../model/arrange';
import type { ColumnId, LaidColumn } from '../model/columns';
import type { RowKey } from '../model/types';

/** A row's key, `g:<group key>` for a group header, or `c:<id>` for a checkpoint's line. */
export type CursorKey = string;

export interface Cursor {
  key: CursorKey;
  col: ColumnId;
}

export const groupCursorKey = (groupKey: string): CursorKey => `g:${groupKey}`;
export const isGroupKey = (key: CursorKey) => key.startsWith('g:');
export const checkpointCursorKey = (id: number): CursorKey => `c:${id}`;
export const isCheckpointKey = (key: CursorKey) => key.startsWith('c:');
/** A line across the grid (a group header, a checkpoint) — not a row, no cells. */
export const isLineKey = (key: CursorKey) => isGroupKey(key) || isCheckpointKey(key);

export function itemKey(item: ViewItem): CursorKey {
  switch (item.kind) {
    case 'group':
      return groupCursorKey(item.group.key);
    case 'checkpoint':
      return checkpointCursorKey(item.checkpoint.id);
    case 'row':
      return item.row.key;
  }
}

export function indexItems(items: readonly ViewItem[]): Map<CursorKey, number> {
  const map = new Map<CursorKey, number>();
  items.forEach((item, i) => map.set(itemKey(item), i));
  return map;
}

const clamp = (v: number, min: number, max: number) => Math.min(max, Math.max(min, v));

/** The cursor moved by rows and columns (±Infinity: to the edge). */
export function moveCursor(
  items: readonly ViewItem[],
  index: ReadonlyMap<CursorKey, number>,
  columns: readonly LaidColumn[],
  cursor: Cursor | null,
  dRow: number,
  dCol: number,
): Cursor | null {
  if (items.length === 0 || columns.length === 0) return null;
  const firstData = columns.find((c) => c.def.field)?.def.id ?? columns[0]!.def.id;
  if (!cursor) return { key: itemKey(items[0]!), col: firstData };
  const at = index.get(cursor.key) ?? 0;
  const colAt = Math.max(0, columns.findIndex((c) => c.def.id === cursor.col));
  const row = clamp(Number.isFinite(dRow) ? at + dRow : dRow > 0 ? items.length - 1 : 0, 0, items.length - 1);
  const col = clamp(Number.isFinite(dCol) ? colAt + dCol : dCol > 0 ? columns.length - 1 : 0, 0, columns.length - 1);
  return { key: itemKey(items[row]!), col: columns[col]!.def.id };
}

/** Tab: the next (or previous) column, wrapping onto the next row; null past the grid's ends. */
export function tabCursor(items: readonly ViewItem[], index: ReadonlyMap<CursorKey, number>, columns: readonly LaidColumn[], cursor: Cursor, dir: 1 | -1): Cursor | null {
  const at = index.get(cursor.key);
  if (at === undefined) return null;
  const colAt = columns.findIndex((c) => c.def.id === cursor.col);
  const nextCol = colAt + dir;
  if (nextCol >= 0 && nextCol < columns.length) return { key: cursor.key, col: columns[nextCol]!.def.id };
  const nextRow = at + dir;
  if (nextRow < 0 || nextRow >= items.length) return null;
  return { key: itemKey(items[nextRow]!), col: columns[dir === 1 ? 0 : columns.length - 1]!.def.id };
}

/** Row keys between two cursor keys in view order, both ends included (lines skipped). */
export function rangeKeys(items: readonly ViewItem[], index: ReadonlyMap<CursorKey, number>, from: CursorKey, to: CursorKey): RowKey[] {
  const a = index.get(from);
  const b = index.get(to);
  if (a === undefined || b === undefined) return [];
  const out: RowKey[] = [];
  for (let i = Math.min(a, b); i <= Math.max(a, b); i++) {
    const item = items[i]!;
    if (item.kind === 'row') out.push(item.row.key);
  }
  return out;
}
