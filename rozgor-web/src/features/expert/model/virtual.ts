/**
 * The virtual grid's maths. Coordinates are CSS pixels of the scroll container's content: the sticky
 * header occupies [0, header), body row i occupies [header + i·row, header + (i + 1)·row). At scroll
 * position s the header covers [s, s + header), so the body shows content [s + header, s + height).
 * Every height is an integer (layout.ts), so row i's top is exact at any count.
 */

export interface VerticalView {
  scrollTop: number;
  /** Height of the scroll container (header included). */
  height: number;
  header: number;
  row: number;
}

/** Rows [start, end) to render: the visible ones plus `overscan` on each side. */
export function visibleRange(view: VerticalView, count: number, overscan = 6): { start: number; end: number } {
  if (count <= 0 || view.row <= 0) return { start: 0, end: 0 };
  const body = Math.max(0, view.height - view.header);
  const first = Math.floor(Math.max(0, view.scrollTop) / view.row);
  const last = Math.ceil((Math.max(0, view.scrollTop) + body) / view.row);
  return { start: Math.min(count, Math.max(0, first - overscan)), end: Math.min(count, Math.max(0, last + overscan)) };
}

/** The nearest scroll position at which row `index` is wholly visible under the header. */
export function scrollTopFor(index: number, view: VerticalView): number {
  const top = index * view.row;
  const body = Math.max(view.row, view.height - view.header);
  if (top < view.scrollTop) return top;
  if (top + view.row > view.scrollTop + body) return top + view.row - body;
  return view.scrollTop;
}

/** Whole rows that fit under the header, less one (PageDown keeps one row of context). */
export function pageRows(view: Pick<VerticalView, 'height' | 'header' | 'row'>): number {
  return Math.max(1, Math.floor((view.height - view.header) / view.row) - 1);
}

/**
 * The nearest scroll position at which a column is wholly visible to the right of the frozen ones
 * (`left` and `width` in content px; a frozen column is always visible).
 */
export function scrollLeftFor(left: number, width: number, frozen: number, scrollLeft: number, viewport: number, isFrozen: boolean): number {
  if (isFrozen) return scrollLeft;
  if (left - frozen < scrollLeft) return Math.max(0, left - frozen);
  if (left + width > scrollLeft + viewport) return Math.min(left - frozen, left + width - viewport);
  return scrollLeft;
}
