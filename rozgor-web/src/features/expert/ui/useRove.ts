/**
 * Roving focus over a picker's grid of buttons (the moves are model/rove): the grid is one tab stop —
 * the cell last focused, else the chosen one, else the first enabled — and the arrows move the focus.
 * A cell that cannot be chosen stays focusable (`aria-disabled`), so focus is never lost when a cell
 * turns unavailable under it (the calendar's year changing).
 */
import { useRef, useState, type KeyboardEvent } from 'react';
import { firstEnabled, rove, samePos, type Pos } from '../model/rove';

const keyOf = (p: Pos) => `${p.col}:${p.row}`;

export function useRove(lengths: readonly number[], enabled: (p: Pos) => boolean, chosen: Pos | null) {
  const cells = useRef(new Map<string, HTMLElement>());
  const [focused, setFocused] = useState<Pos | null>(null);
  const exists = (p: Pos | null): p is Pos => p !== null && p.col < lengths.length && p.row < lengths[p.col]!;
  const stop = exists(focused) ? focused : exists(chosen) ? chosen : firstEnabled(lengths, enabled);

  return (p: Pos) => ({
    ref: (el: HTMLElement | null) => {
      if (el) cells.current.set(keyOf(p), el);
      else cells.current.delete(keyOf(p));
    },
    tabIndex: stop && samePos(stop, p) ? 0 : -1,
    onFocus: () => setFocused(p),
    onKeyDown: (e: KeyboardEvent) => {
      const next = rove(lengths, p, e.key, enabled);
      if (!next) return;
      e.preventDefault();
      cells.current.get(keyOf(next))?.focus();
    },
  });
}
