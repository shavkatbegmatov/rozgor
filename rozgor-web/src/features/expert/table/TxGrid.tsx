/**
 * The virtualised transactions grid (WAI-ARIA grid pattern). One tab stop: the grid itself, with the
 * cursor cell named by `aria-activedescendant`; arrows move, Enter/F2 or typing edits, Space checks
 * the row. Only the rows in view (plus a few) are in the DOM: row i sits at header + i × rowHeight,
 * all integers, so the maths stays exact at any length. The header sticks to the top, the selection,
 * status and date columns stick to the left. Group headers and a reconciliation's checkpoint lines are
 * lines across the grid: the cursor stops on them, Enter acts on them.
 */
import { memo, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type DragEvent, type KeyboardEvent, type PointerEvent, type ReactNode } from 'react';
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, CircleCheck, Flag } from 'lucide-react';
import type { AccountCheckpoint } from '../../../api/types';
import type { ViewItem, GroupInfo, SortColumn, SortKey } from '../model/arrange';
import { groupLabel, type ArrangeContext } from '../model/arrange';
import { weekStart } from '../model/period';
import { COLUMN, clampWidth, type ColumnId, type LaidColumn } from '../model/columns';
import type { GridRow } from '../model/draft';
import { globalAction, gridAction, type GridAction } from '../model/keys';
import type { RowMarks } from '../model/marks';
import { px, type Scale } from '../model/layout';
import { canEdit, readOnlyReason } from '../model/rules';
import type { RowError } from '../model/saveErrors';
import { FIELD_PATCH, type EditField, type FieldValue, type RowKey } from '../model/types';
import { pageRows, scrollLeftFor, scrollTopFor, visibleRange } from '../model/virtual';
import { formatDay, formatMonth } from '../../../lib/dateLabels';
import { shiftDay } from '../../../lib/dates';
import { formatMoney } from '../../../lib/money';
import type { ProjectedBalance } from '../model/balances';
import { BalanceCellView, CellContent, CheckpointBadge, MarkCell, StatusIcon } from './cells';
import { checkpointWhen, markTitle } from './markText';
import { STATUS_LABEL, rowStatus } from './status';
import { CellEditor, type CommitResult, type Move } from './editors';
import { cellText, statedBalanceText, type FormatContext } from './format';
import { isLineKey, itemKey, moveCursor, tabCursor, type Cursor, type CursorKey } from './navigation';
import type { ChoiceItem } from '../ui/Combobox';
import { Checkbox } from '../ui/primitives';
import { cx } from '../ui/cx';

export interface EditState {
  key: RowKey;
  col: ColumnId;
  seed: string | null;
}

export type SelectMode = 'move' | 'extend' | 'toggle';

/** What the grid asks of the screen besides moving the cursor. */
export type GridCommand = Exclude<GridAction, { type: 'move' } | { type: 'page' } | { type: 'edge' } | { type: 'tab' }>;

export interface TxGridProps {
  items: readonly ViewItem[];
  index: ReadonlyMap<CursorKey, number>;
  columns: readonly LaidColumn[];
  scale: Scale;
  rowHeight: number;
  headerHeight: number;
  compact: boolean;
  sort: readonly SortKey[];
  /**
   * A fixed order (reconciliation: time, because the balance runs in it). Only `cols` toggle its
   * direction (through `onSort`); the other headers are not sortable and say why (`hint`).
   */
  sortLock?: SortLock | null;
  cursor: Cursor | null;
  checked: ReadonlySet<RowKey>;
  allChecked: boolean | 'mixed';
  editing: EditState | null;
  errors: ReadonlyMap<RowKey, RowError>;
  locked: boolean;
  fmt: FormatContext;
  arrangeCtx: ArrangeContext;
  today: string;
  myMemberId: number;
  label: string;
  empty: ReactNode;
  choicesFor: (row: GridRow, field: EditField) => readonly ChoiceItem[];
  onCursor: (next: Cursor, mode: SelectMode) => void;
  onCommand: (command: GridCommand) => void;
  onToggleCheck: (key: RowKey, range: boolean) => void;
  onToggleAll: () => void;
  onToggleGroup: (groupKey: string) => void;
  /** The header's checkbox: checks the group's rows, or unchecks them when all are checked. */
  onCheckGroup: (keys: readonly RowKey[]) => void;
  onSort: (col: SortColumn, additive: boolean) => void;
  onResize: (col: ColumnId, width: number) => void;
  onMoveColumn: (col: ColumnId, before: ColumnId | null) => void;
  onCommit: (key: RowKey, field: EditField, value: FieldValue, move: Move) => CommitResult;
  onCancelEdit: (reason: 'escape' | 'blur', error?: string) => void;
  onMoveAfterEdit: (move: Move) => void;
  gridRef: (el: HTMLDivElement | null) => void;
  /** Ctrl+V on the grid while no cell is being edited: the clipboard's text. */
  onPaste: (text: string) => void;
  /** Post-transaction balances (and optional Reconcile checkpoints in the account's currency). */
  balances?: ReadonlyMap<RowKey, ProjectedBalance> | null;
  checkpoints?: ReadonlyMap<RowKey, CheckpointMark> | null;
  balanceCurrency?: string;
  /** The grid's inner width, whenever it changes (the screen fits a reconciliation's columns to it). */
  onMeasure?: (width: number) => void;
  /** A row's reconciliation marks (the same object while the row and what it is judged by stay). */
  marksOf: (row: GridRow) => RowMarks;
  /** A checkpoint line: picked by a click or Enter (the panel shows it); the one picked now. */
  onPickCheckpoint?: (id: number) => void;
  pickedCheckpoint?: number | null;
}

export interface SortLock {
  cols: readonly ColumnId[];
  dir: 'asc' | 'desc';
  /** On the headers that cannot sort now. */
  hint: string;
  /** On the headers that toggle the direction. */
  toggleHint: string;
}

export interface CheckpointMark {
  bank: bigint;
  diff: bigint | null;
}

interface Geometry {
  widths: number[];
  lefts: number[];
  total: number;
  frozen: number;
}

/** Drawn widths: unscaled × scale; the note column takes the room left over. */
function geometry(columns: readonly LaidColumn[], scale: Scale, available: number): Geometry {
  const widths = columns.map((c) => px(c.width, scale));
  const sum = widths.reduce((a, b) => a + b, 0);
  const flex = columns.findIndex((c) => c.def.flex);
  if (flex >= 0 && sum < available) widths[flex]! += available - sum;
  const lefts: number[] = [];
  let x = 0;
  for (const w of widths) {
    lefts.push(x);
    x += w;
  }
  const frozen = columns.reduce((n, c, i) => (c.def.frozen ? n + widths[i]! : n), 0);
  return { widths, lefts, total: x, frozen };
}

const FALLBACK = { width: 1200, height: 800 };

export function TxGrid(props: TxGridProps) {
  const { items, index, columns, scale, rowHeight, headerHeight, cursor, editing, gridRef, onCursor, onCommand } = props;
  const gridId = useId().replace(/:/g, '');
  const scroller = useRef<HTMLDivElement | null>(null);
  const [view, setView] = useState({ scrollTop: 0, scrollLeft: 0, ...FALLBACK });
  const viewRef = useRef(view);
  const onMeasureRef = useRef(props.onMeasure);
  useLayoutEffect(() => {
    viewRef.current = view;
    onMeasureRef.current = props.onMeasure;
  });

  const setScroller = useCallback(
    (el: HTMLDivElement | null) => {
      scroller.current = el;
      gridRef(el);
    },
    [gridRef],
  );

  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const measure = () => {
      setView((v) => ({ ...v, width: el.clientWidth || FALLBACK.width, height: el.clientHeight || FALLBACK.height }));
      onMeasureRef.current?.(el.clientWidth || FALLBACK.width);
    };
    measure();
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(measure) : null;
    observer?.observe(el);
    return () => observer?.disconnect();
  }, []);

  // One pixel short of the measured width: clientWidth is rounded, and a fractional overflow would
  // still bring up a horizontal scrollbar.
  const geo = useMemo(() => geometry(columns, scale, view.width - 1), [columns, scale, view.width]);
  const vertical = { scrollTop: view.scrollTop, height: view.height, header: headerHeight, row: rowHeight };
  const { start, end } = visibleRange(vertical, items.length, 8);

  // Keep the cursor in view when it moves (not when the user scrolls away from it).
  const cursorKey = cursor?.key;
  const cursorCol = cursor?.col;
  const cursorShown = cursorKey !== undefined && index.has(cursorKey);
  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el || cursorKey === undefined) return;
    const i = index.get(cursorKey);
    if (i === undefined) return;
    const v = viewRef.current;
    const top = scrollTopFor(i, { scrollTop: el.scrollTop, height: v.height, header: headerHeight, row: rowHeight });
    if (top !== el.scrollTop) el.scrollTop = top;
    const c = columns.findIndex((col) => col.def.id === cursorCol);
    if (c >= 0 && !isLineKey(cursorKey)) {
      const left = scrollLeftFor(geo.lefts[c]!, geo.widths[c]!, geo.frozen, el.scrollLeft, v.width, !!columns[c]!.def.frozen);
      if (left !== el.scrollLeft) el.scrollLeft = left;
    }
    // A jump to a row hidden by filters lands once the cleared filters show it (`cursorShown`).
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only a cursor move scrolls
  }, [cursorKey, cursorCol, rowHeight, cursorShown]);

  // Editing ended: the grid takes the focus back (unless the user clicked somewhere else).
  const wasEditing = useRef(false);
  useEffect(() => {
    if (editing) {
      wasEditing.current = true;
      return;
    }
    if (!wasEditing.current) return;
    wasEditing.current = false;
    const active = document.activeElement;
    if (!active || active === document.body || scroller.current?.contains(active)) scroller.current?.focus({ preventScroll: true });
  }, [editing]);

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.target !== e.currentTarget || editing) return;
    if (globalAction(e, false)) return;
    const action = gridAction(e);
    if (!action) return;
    let next: Cursor | null;
    let mode: SelectMode = 'move';
    switch (action.type) {
      case 'move':
        next = moveCursor(items, index, columns, cursor, action.dRow, action.dCol);
        if (action.extend && action.dRow !== 0) mode = 'extend';
        break;
      case 'page': {
        const rows = pageRows({ height: viewRef.current.height, header: headerHeight, row: rowHeight });
        next = moveCursor(items, index, columns, cursor, action.dir * rows, 0);
        if (action.extend) mode = 'extend';
        break;
      }
      case 'edge':
        next = action.grid
          ? moveCursor(items, index, columns, cursor, action.edge === 'start' ? -Infinity : Infinity, action.edge === 'start' ? -Infinity : Infinity)
          : moveCursor(items, index, columns, cursor, 0, action.edge === 'start' ? -Infinity : Infinity);
        if (action.extend && action.grid) mode = 'extend';
        break;
      case 'tab':
        if (!cursor) return;
        next = tabCursor(items, index, columns, cursor, action.dir);
        if (!next) return; // let Tab leave the grid
        break;
      default:
        e.preventDefault();
        onCommand(action);
        return;
    }
    e.preventDefault();
    if (next) onCursor(next, mode);
  };

  const headerRow = (
    <HeaderRow
      columns={columns}
      geo={geo}
      height={headerHeight}
      sort={props.sort}
      sortLock={props.sortLock ?? null}
      allChecked={props.allChecked}
      onToggleAll={props.onToggleAll}
      onSort={props.onSort}
      onResize={props.onResize}
      onMoveColumn={props.onMoveColumn}
      scale={scale}
      fmt={props.fmt}
    />
  );

  const rows: ReactNode[] = [];
  for (let i = start; i < end; i++) {
    const item = items[i]!;
    const top = headerHeight + i * rowHeight;
    const key = itemKey(item);
    const isCursorRow = cursor?.key === key;
    if (item.kind === 'group') {
      rows.push(
        <GroupRow
          key={key}
          id={`${gridId}-${key}`}
          rowIndex={i + 2}
          group={item.group}
          collapsed={item.collapsed}
          top={top}
          height={rowHeight}
          width={geo.total}
          colCount={columns.length}
          isCursor={isCursorRow}
          ctx={props.arrangeCtx}
          fmt={props.fmt}
          today={props.today}
          onToggle={props.onToggleGroup}
          checkedCount={item.group.keys.reduce((n, k) => (props.checked.has(k) ? n + 1 : n), 0)}
          onCheck={props.onCheckGroup}
          locked={props.locked}
          onPointer={(mode) => onCursor({ key, col: cursor?.col ?? columns[0]!.def.id }, mode)}
        />,
      );
      continue;
    }
    if (item.kind === 'checkpoint') {
      rows.push(
        <CheckpointLine
          key={key}
          id={`${gridId}-${key}`}
          rowIndex={i + 2}
          checkpoint={item.checkpoint}
          currency={props.balanceCurrency ?? ''}
          top={top}
          height={rowHeight}
          width={geo.total}
          colCount={columns.length}
          isCursor={isCursorRow}
          picked={props.pickedCheckpoint === item.checkpoint.id}
          fmt={props.fmt}
          today={props.today}
          onPointer={(mode) => onCursor({ key, col: cursor?.col ?? columns[0]!.def.id }, mode)}
          onPick={() => props.onPickCheckpoint?.(item.checkpoint.id)}
        />,
      );
      continue;
    }
    const row = item.row;
    rows.push(
      <DataRow
        key={key}
        gridId={gridId}
        row={row}
        rowIndex={i + 2}
        top={top}
        height={rowHeight}
        columns={columns}
        geo={geo}
        cursorCol={isCursorRow ? (cursor?.col ?? null) : null}
        checked={props.checked.has(row.key)}
        editing={editing?.key === row.key ? editing : null}
        error={props.errors.get(row.key) ?? null}
        locked={props.locked}
        compact={props.compact}
        fmt={props.fmt}
        myMemberId={props.myMemberId}
        choicesFor={props.choicesFor}
        onCursor={onCursor}
        onCommand={onCommand}
        onToggleCheck={props.onToggleCheck}
        onCommit={props.onCommit}
        onCancelEdit={props.onCancelEdit}
        onMoveAfterEdit={props.onMoveAfterEdit}
        balance={props.balances?.get(row.key) ?? null}
        checkpoint={props.checkpoints?.get(row.key) ?? null}
        balanceCurrency={props.balanceCurrency ?? ''}
        marks={props.marksOf(row)}
        today={props.today}
      />,
    );
  }

  const activeId = cursor && !editing && index.has(cursor.key) ? (isLineKey(cursor.key) ? `${gridId}-${cursor.key}` : `${gridId}-${cursor.key}-${cursor.col}`) : undefined;

  return (
    <div
      ref={setScroller}
      role="grid"
      aria-label={props.label}
      aria-rowcount={items.length + 1}
      aria-colcount={columns.length}
      aria-multiselectable="true"
      aria-activedescendant={activeId}
      aria-readonly={props.locked || undefined}
      tabIndex={0}
      onKeyDown={onKeyDown}
      onPaste={(e) => {
        // Only the grid itself: a cell editor pastes into its own field.
        if (e.target !== e.currentTarget || editing || props.locked) return;
        const text = e.clipboardData.getData('text/plain');
        if (!text) return;
        e.preventDefault();
        props.onPaste(text);
      }}
      onFocus={(e) => {
        if (e.target === e.currentTarget && !cursor && items.length > 0) onCursor(moveCursor(items, index, columns, null, 0, 0)!, 'move');
      }}
      onScroll={(e) => {
        const el = e.currentTarget;
        setView((v) => (v.scrollTop === el.scrollTop && v.scrollLeft === el.scrollLeft ? v : { ...v, scrollTop: el.scrollTop, scrollLeft: el.scrollLeft }));
      }}
      className={cx('relative h-full min-h-0 overflow-auto bg-surface outline-none', props.compact ? 'text-[0.8125rem]' : 'text-sm')}
    >
      <div style={{ width: geo.total, height: headerHeight + items.length * rowHeight, position: 'relative' }}>
        {headerRow}
        <div role="rowgroup">{rows}</div>
      </div>
      {items.length === 0 ? <div className="absolute inset-x-0" style={{ top: headerHeight }}>{props.empty}</div> : null}
    </div>
  );
}

// ── Header ──────────────────────────────────────────────────────────────────

function HeaderRow({
  columns,
  geo,
  height,
  sort,
  sortLock,
  allChecked,
  onToggleAll,
  onSort,
  onResize,
  onMoveColumn,
  scale,
  fmt,
}: {
  columns: readonly LaidColumn[];
  geo: Geometry;
  height: number;
  sort: readonly SortKey[];
  sortLock: SortLock | null;
  allChecked: boolean | 'mixed';
  onToggleAll: () => void;
  onSort: (col: SortColumn, additive: boolean) => void;
  onResize: (col: ColumnId, width: number) => void;
  onMoveColumn: (col: ColumnId, before: ColumnId | null) => void;
  scale: Scale;
  fmt: FormatContext;
}) {
  const t = fmt.t;
  const [drop, setDrop] = useState<{ id: ColumnId; side: 'left' | 'right' } | null>(null);
  const resize = useRef<{ id: ColumnId; x: number; start: number } | null>(null);
  const movable = columns.filter((c) => !c.def.frozen).map((c) => c.def.id);

  const onDrop = (e: DragEvent, target: ColumnId) => {
    e.preventDefault();
    const dragged = e.dataTransfer.getData('text/x-expert-column') as ColumnId;
    setDrop(null);
    if (!dragged || !COLUMN[dragged] || dragged === target) return;
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const right = e.clientX > rect.left + rect.width / 2;
    const before = right ? (movable[movable.indexOf(target) + 1] ?? null) : target;
    onMoveColumn(dragged, before === dragged ? null : before);
  };

  return (
    <div role="rowgroup" className="sticky top-0 z-20" style={{ height, width: geo.total }}>
      <div role="row" aria-rowindex={1} className="flex h-full border-b border-line bg-surface-muted text-xs font-medium text-ink-muted">
        {columns.map((c, i) => {
          const id = c.def.id;
          const frozen = !!c.def.frozen;
          const locked = sortLock?.cols.includes(id) ?? false;
          const level = sortLock ? (locked ? 0 : -1) : sort.findIndex((s) => s.col === id);
          const dir = sortLock ? (locked ? sortLock.dir : null) : level >= 0 ? sort[level]!.dir : null;
          const sortable = sortLock ? locked : !!c.def.sortable;
          const title = t(`expert.col.${id}`);
          return (
            <div
              key={id}
              role="columnheader"
              aria-colindex={i + 1}
              aria-sort={level === 0 ? (dir === 'asc' ? 'ascending' : 'descending') : undefined}
              draggable={!frozen && !c.def.fixed}
              onDragStart={(e) => {
                e.dataTransfer.setData('text/x-expert-column', id);
                e.dataTransfer.effectAllowed = 'move';
              }}
              onDragOver={(e) => {
                if (frozen) return;
                e.preventDefault();
                const rect = e.currentTarget.getBoundingClientRect();
                const side = e.clientX > rect.left + rect.width / 2 ? 'right' : 'left';
                if (drop?.id !== id || drop.side !== side) setDrop({ id, side });
              }}
              onDragLeave={() => setDrop((d) => (d?.id === id ? null : d))}
              onDrop={(e) => onDrop(e, id)}
              style={{ width: geo.widths[i], left: frozen ? geo.lefts[i] : undefined }}
              className={cx(
                'relative flex shrink-0 items-center bg-surface-muted',
                frozen && 'sticky z-30',
                id === 'date' && 'border-r border-line',
                drop?.id === id && (drop.side === 'left' ? 'shadow-[inset_2px_0_0_var(--accent)]' : 'shadow-[inset_-2px_0_0_var(--accent)]'),
              )}
            >
              {id === 'select' ? (
                <span className="flex w-full justify-center">
                  <Checkbox aria-label={t('expert.grid.selectAll')} checked={allChecked === true} mixed={allChecked === 'mixed'} onChange={onToggleAll} />
                </span>
              ) : id === 'status' ? (
                <span className="sr-only">{title}</span>
              ) : id === 'mark' ? (
                <span className="flex w-full justify-center" title={title}>
                  <CircleCheck className="size-3.5" aria-hidden="true" />
                  <span className="sr-only">{title}</span>
                </span>
              ) : sortable ? (
                <button
                  type="button"
                  tabIndex={-1}
                  title={sortLock ? sortLock.toggleHint : t('expert.grid.sortHint', { key: 'Shift' })}
                  onClick={(e) => onSort(id as SortColumn, e.shiftKey)}
                  className={cx('flex h-full min-w-0 flex-1 items-center gap-1 px-2 hover:text-ink', c.def.align === 'end' && 'flex-row-reverse text-right')}
                >
                  <span className="truncate">{title}</span>
                  {dir ? (
                    <span className="inline-flex shrink-0 items-center text-accent">
                      {dir === 'asc' ? <ArrowUp className="size-3.5" aria-hidden="true" /> : <ArrowDown className="size-3.5" aria-hidden="true" />}
                      {!sortLock && sort.length > 1 ? <span className="text-[0.625rem] tabular">{level + 1}</span> : null}
                      <span className="sr-only">{t(dir === 'asc' ? 'expert.grid.sortedAsc' : 'expert.grid.sortedDesc')}</span>
                    </span>
                  ) : null}
                </button>
              ) : (
                <span title={sortLock && c.def.sortable ? sortLock.hint : undefined} className={cx('min-w-0 flex-1 truncate px-2', c.def.align === 'end' && 'text-right')}>
                  {title}
                </span>
              )}
              {!c.def.fixed ? (
                <span
                  aria-hidden="true"
                  title={t('expert.grid.resize', { name: title })}
                  className="absolute top-0 right-0 z-10 h-full w-1.5 cursor-col-resize touch-none hover:bg-accent/50"
                  draggable={false}
                  onDragStart={(e) => e.preventDefault()}
                  onPointerDown={(e: PointerEvent<HTMLSpanElement>) => {
                    e.preventDefault();
                    e.stopPropagation();
                    e.currentTarget.setPointerCapture(e.pointerId);
                    resize.current = { id, x: e.clientX, start: c.width };
                  }}
                  onPointerMove={(e) => {
                    const r = resize.current;
                    if (!r) return;
                    onResize(r.id, clampWidth(r.id, r.start + ((e.clientX - r.x) * 100) / scale));
                  }}
                  onPointerUp={() => {
                    resize.current = null;
                  }}
                  onDoubleClick={() => onResize(id, COLUMN[id].width)}
                />
              ) : null}
            </div>
          );
        })}
      </div>
    </div>
  );
}

// ── Rows ────────────────────────────────────────────────────────────────────

interface DataRowProps {
  gridId: string;
  row: GridRow;
  rowIndex: number;
  top: number;
  height: number;
  columns: readonly LaidColumn[];
  geo: Geometry;
  cursorCol: ColumnId | null;
  checked: boolean;
  editing: EditState | null;
  error: RowError | null;
  locked: boolean;
  compact: boolean;
  fmt: FormatContext;
  myMemberId: number;
  choicesFor: (row: GridRow, field: EditField) => readonly ChoiceItem[];
  onCursor: (next: Cursor, mode: SelectMode) => void;
  onCommand: (command: GridCommand) => void;
  onToggleCheck: (key: RowKey, range: boolean) => void;
  onCommit: (key: RowKey, field: EditField, value: FieldValue, move: Move) => CommitResult;
  onCancelEdit: (reason: 'escape' | 'blur', error?: string) => void;
  onMoveAfterEdit: (move: Move) => void;
  balance: ProjectedBalance | null;
  checkpoint: CheckpointMark | null;
  balanceCurrency: string;
  marks: RowMarks;
  today: string;
}

const DataRow = memo(function DataRow(p: DataRowProps) {
  const { row, fmt } = p;
  const status = rowStatus(row, !!p.error, p.myMemberId);
  const gone = row.deleted || row.cascade;
  const rowBg = gone ? 'bg-danger-soft' : p.checked ? 'bg-selected' : row.conflict ? 'bg-warning-soft' : 'bg-surface';
  return (
    <div
      role="row"
      aria-rowindex={p.rowIndex}
      aria-selected={p.checked}
      data-row-key={row.key}
      style={{ position: 'absolute', top: p.top, height: p.height, width: p.geo.total }}
      className={cx('flex border-b border-line/70', rowBg, !gone && !p.checked && !row.conflict && 'hover:bg-hover', p.cursorCol && !p.checked && !gone && 'bg-hover')}
    >
      {p.columns.map((c, i) => {
        const id = c.def.id;
        const field = c.def.field;
        const frozen = !!c.def.frozen;
        const isCursor = p.cursorCol === id;
        const isEditing = p.editing?.col === id && field !== undefined;
        const changed = field !== undefined && row.changed.has(FIELD_PATCH[field]);
        const editable = field !== undefined && !gone && !p.locked && canEdit(row.tx, field, p.myMemberId);
        const errorHere = p.error && (p.error.field === field || (p.error.field === 'date' && field === 'time'));
        const previous = changed && row.saved ? (id === 'balance' ? statedBalanceText(row.saved) : cellText(id, row.saved, fmt)) : null;
        const reason = field !== undefined ? readOnlyReason(row.tx, field, p.myMemberId) : null;
        const title = isEditing ? undefined : previous !== null ? fmt.t('expert.was', { value: previous || fmt.t('expert.empty') }) : reason && field ? fmt.t(`expert.readonly.${reason}`) : undefined;
        return (
          <div
            key={id}
            id={`${p.gridId}-${row.key}-${id}`}
            role="gridcell"
            aria-colindex={i + 1}
            aria-readonly={field !== undefined && !editable ? true : undefined}
            aria-invalid={errorHere ? true : undefined}
            title={title}
            onPointerDown={(e) => {
              if (isEditing) return;
              if (id === 'select') return;
              const mode: SelectMode = e.shiftKey ? 'extend' : e.ctrlKey || e.metaKey ? 'toggle' : 'move';
              if (e.shiftKey) e.preventDefault(); // no text selection
              p.onCursor({ key: row.key, col: id }, mode);
            }}
            onDoubleClick={() => {
              // A new row's type cycles (expense → income → transfer) by "edit" too.
              if (field !== undefined || (id === 'type' && row.isNew)) p.onCommand({ type: 'edit' });
            }}
            style={{ width: p.geo.widths[i], left: frozen ? p.geo.lefts[i] : undefined }}
            className={cx(
              'relative flex shrink-0 items-center overflow-hidden',
              frozen && 'sticky z-10 bg-inherit',
              id === 'date' && 'border-r border-line',
              id === 'select' || id === 'status' || id === 'mark' ? 'justify-center' : 'px-2',
              changed && 'bg-changed-soft font-medium',
              errorHere && 'shadow-[inset_0_0_0_2px_var(--danger)]',
              gone && id !== 'select' && id !== 'status' && id !== 'mark' && 'text-ink-muted line-through decoration-danger/60',
              isCursor && !isEditing && 'outline-2 -outline-offset-2 outline-accent',
              isEditing && 'z-20 overflow-visible bg-surface px-0 outline-2 -outline-offset-2 outline-accent',
              id === 'status' && row.conflict && 'shadow-[inset_3px_0_0_var(--warning)]',
            )}
          >
            {id === 'select' ? (
              <Checkbox
                aria-label={fmt.t('expert.grid.selectRow')}
                tabIndex={-1}
                checked={p.checked}
                onPointerDown={(e) => e.stopPropagation()}
                onClick={(e) => p.onToggleCheck(row.key, e.shiftKey)}
                onChange={() => undefined}
              />
            ) : id === 'status' ? (
              <StatusIcon status={status} label={status ? fmt.t(STATUS_LABEL[status]) : ''} />
            ) : id === 'mark' ? (
              <MarkCell marks={p.marks} title={markTitle(p.marks, fmt, p.today)} />
            ) : isEditing && field ? (
              <CellEditor
                tx={row.tx}
                field={field}
                seed={p.editing?.seed ?? null}
                timezone={fmt.timezone}
                choices={p.choicesFor(row, field)}
                t={fmt.t}
                onCommit={(value, move) => p.onCommit(row.key, field, value, move)}
                onCancel={p.onCancelEdit}
                onMove={p.onMoveAfterEdit}
              />
            ) : id === 'balance' ? (
              <BalanceCellView balance={p.balance} currency={p.balance?.currency ?? p.balanceCurrency} checkpoint={p.checkpoint} fmt={fmt} />
            ) : (
              <CellContent col={id} row={row} fmt={fmt} myMemberId={p.myMemberId} />
            )}
            {changed && !isEditing ? <span aria-hidden="true" className="absolute top-0 right-0 size-0 border-t-[6px] border-l-[6px] border-t-changed border-l-transparent" /> : null}
          </div>
        );
      })}
    </div>
  );
});

function groupTitle(group: GroupInfo, ctx: ArrangeContext, fmt: FormatContext, today: string): string {
  if (group.value === null) return fmt.t('expert.group.noValue');
  const t = fmt.t;
  switch (group.by) {
    case 'day':
      return formatDay(t, String(group.value), today);
    case 'week': {
      const monday = String(group.value);
      return t('expert.range', { from: formatDay(t, monday, today), to: formatDay(t, shiftDay(weekStart(monday), 6), today) });
    }
    case 'month': {
      const [year, month] = String(group.value).split('-').map(Number);
      // Always with the year: a period can span two.
      return formatMonth(t, { year: year!, month: month! }, { year: 0, month: 0 });
    }
    default:
      return groupLabel(group, ctx) || t('expert.group.noValue');
  }
}

function GroupRow({
  id,
  rowIndex,
  group,
  collapsed,
  top,
  height,
  width,
  colCount,
  isCursor,
  ctx,
  fmt,
  today,
  onToggle,
  checkedCount,
  onCheck,
  locked,
  onPointer,
}: {
  id: string;
  rowIndex: number;
  group: GroupInfo;
  collapsed: boolean;
  top: number;
  height: number;
  width: number;
  colCount: number;
  isCursor: boolean;
  ctx: ArrangeContext;
  fmt: FormatContext;
  today: string;
  onToggle: (groupKey: string) => void;
  checkedCount: number;
  onCheck: (keys: readonly RowKey[]) => void;
  locked: boolean;
  onPointer: (mode: SelectMode) => void;
}) {
  const title = groupTitle(group, ctx, fmt, today);
  const all = checkedCount > 0 && checkedCount === group.count;
  const totals = [...group.totals].flatMap(([currency, flow]) => [
    ...(flow.out > 0n ? [{ key: `${currency}-out`, text: `−${formatMoney(flow.out, currency)}`, tone: '' }] : []),
    ...(flow.in > 0n ? [{ key: `${currency}-in`, text: `+${formatMoney(flow.in, currency)}`, tone: 'text-positive' }] : []),
  ]);
  return (
    <div role="row" aria-rowindex={rowIndex} aria-expanded={!collapsed} style={{ position: 'absolute', top, height, width }} className="flex border-b border-line bg-surface-muted">
      <div
        id={id}
        role="gridcell"
        aria-colindex={1}
        aria-colspan={colCount}
        onPointerDown={() => onPointer('move')}
        onClick={() => onToggle(group.key)}
        className={cx('sticky left-0 flex cursor-pointer items-center gap-2 px-2 text-sm', isCursor && 'outline-2 -outline-offset-2 outline-accent')}
        style={{ maxWidth: '100vw' }}
      >
        {/* The group's rows at once — for a collapsed group the only way to select them. */}
        <Checkbox
          aria-label={fmt.t('expert.group.select', { name: title })}
          checked={all}
          mixed={checkedCount > 0 && !all}
          disabled={locked}
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          onChange={() => onCheck(group.keys)}
        />
        {collapsed ? <ChevronRight className="size-4 shrink-0 text-ink-muted" aria-hidden="true" /> : <ChevronDown className="size-4 shrink-0 text-ink-muted" aria-hidden="true" />}
        <span className="font-semibold whitespace-nowrap">{title}</span>
        <span className="text-xs whitespace-nowrap text-ink-muted tabular">{fmt.t('expert.group.count', { count: group.count })}</span>
        {checkedCount > 0 ? (
          <span className="rounded-md bg-selected px-1.5 text-xs whitespace-nowrap text-accent tabular">{fmt.t('expert.group.checked', { count: checkedCount })}</span>
        ) : null}
        <span className="ml-3 flex items-center gap-3 text-[0.8125rem] whitespace-nowrap tabular">
          {totals.map((x) => (
            <span key={x.key} className={x.tone}>
              {x.text}
            </span>
          ))}
        </span>
        <span className="sr-only">{fmt.t('expert.group.toggle', { name: title })}</span>
      </div>
    </div>
  );
}


/**
 * A reconciliation's line at one of the account's durable checkpoints: its instant, the bank's balance
 * and the app's, and its status. The rows above it (in time order) are the ones it counts.
 */
function CheckpointLine({
  id,
  rowIndex,
  checkpoint,
  currency,
  top,
  height,
  width,
  colCount,
  isCursor,
  picked,
  fmt,
  today,
  onPointer,
  onPick,
}: {
  id: string;
  rowIndex: number;
  checkpoint: AccountCheckpoint;
  currency: string;
  top: number;
  height: number;
  width: number;
  colCount: number;
  isCursor: boolean;
  picked: boolean;
  fmt: FormatContext;
  today: string;
  onPointer: (mode: SelectMode) => void;
  onPick: () => void;
}) {
  const t = fmt.t;
  const when = checkpointWhen(checkpoint.at, fmt, today);
  const status = t(`expert.cp.status.${checkpoint.status}`);
  return (
    <div role="row" aria-rowindex={rowIndex} style={{ position: 'absolute', top, height, width }} className={cx('flex border-y border-accent/40', picked ? 'bg-selected' : 'bg-accent-soft/60')}>
      <div
        id={id}
        role="gridcell"
        aria-colindex={1}
        aria-colspan={colCount}
        onPointerDown={() => onPointer('move')}
        onClick={onPick}
        className={cx('sticky left-0 flex cursor-pointer items-center gap-3 px-2 text-[0.8125rem] whitespace-nowrap', isCursor && 'outline-2 -outline-offset-2 outline-accent')}
        style={{ maxWidth: '100vw' }}
      >
        <Flag className="size-3.5 shrink-0 text-accent" aria-hidden="true" />
        <span className="font-semibold">{t('expert.cp.line', { date: when })}</span>
        <span className="text-ink-muted tabular">
          {t('expert.cp.stated')} <span className="font-medium text-ink">{formatMoney(checkpoint.balanceMinor, currency)}</span>
        </span>
        <span className="text-ink-muted tabular">
          {t('expert.cp.ledger')} <span className="font-medium text-ink">{formatMoney(checkpoint.ledgerBalanceMinor, currency)}</span>
        </span>
        {checkpoint.interval.diffMinor !== 0 ? (
          <span className="font-medium text-danger tabular">
            {t('expert.cp.diff')} {`${checkpoint.interval.diffMinor > 0 ? '+' : ''}${formatMoney(checkpoint.interval.diffMinor, currency)}`}
          </span>
        ) : null}
        <CheckpointBadge status={checkpoint.status} label={status} />
      </div>
    </div>
  );
}
