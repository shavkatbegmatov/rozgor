/**
 * Arrow keys in a picker laid out as columns (of possibly different lengths): up and down within a
 * column, left and right to the same row of the next column (its last row when it is shorter).
 * Disabled cells are stepped over; when nothing is enabled that way the position stays. No wrapping:
 * an edge is an edge.
 */
export interface Pos {
  col: number;
  row: number;
}

const STEPS: Record<string, [number, number]> = {
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
};

export const samePos = (a: Pos, b: Pos) => a.col === b.col && a.row === b.row;

/** The cell an arrow key leads to (possibly `at` itself), or null for any other key. */
export function rove(lengths: readonly number[], at: Pos, key: string, enabled: (p: Pos) => boolean): Pos | null {
  const step = STEPS[key];
  if (!step) return null;
  const [dc, dr] = step;
  if (dc !== 0) {
    for (let col = at.col + dc; col >= 0 && col < lengths.length; col += dc) {
      const p = { col, row: Math.min(at.row, lengths[col]! - 1) };
      if (enabled(p)) return p;
    }
    return at;
  }
  for (let row = at.row + dr; row >= 0 && row < lengths[at.col]!; row += dr) {
    const p = { col: at.col, row };
    if (enabled(p)) return p;
  }
  return at;
}

/** The first enabled cell, column by column (null: none). */
export function firstEnabled(lengths: readonly number[], enabled: (p: Pos) => boolean): Pos | null {
  for (let col = 0; col < lengths.length; col++) {
    for (let row = 0; row < lengths[col]!; row++) if (enabled({ col, row })) return { col, row };
  }
  return null;
}
