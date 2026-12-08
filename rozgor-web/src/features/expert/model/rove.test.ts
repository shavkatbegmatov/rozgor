import { describe, expect, it } from 'vitest';
import { firstEnabled, rove, type Pos } from './rove';

const all = () => true;
const at = (col: number, row: number): Pos => ({ col, row });

describe('arrow keys in a picker of columns', () => {
  // The presets: columns of 5, 5 and 6.
  const presets = [5, 5, 6];

  it.each<[string, Pos, string, Pos | null]>([
    ['down a column', at(0, 0), 'ArrowDown', at(0, 1)],
    ['up a column', at(2, 3), 'ArrowUp', at(2, 2)],
    ['right to the same row', at(0, 2), 'ArrowRight', at(1, 2)],
    ['left to the same row', at(2, 4), 'ArrowLeft', at(1, 4)],
    ['into a shorter column: its last row', at(2, 5), 'ArrowLeft', at(1, 4)],
    ['no wrapping at the bottom', at(2, 5), 'ArrowDown', at(2, 5)],
    ['no wrapping at the top', at(1, 0), 'ArrowUp', at(1, 0)],
    ['no wrapping at the right', at(2, 1), 'ArrowRight', at(2, 1)],
    ['no wrapping at the left', at(0, 3), 'ArrowLeft', at(0, 3)],
    ['any other key: not ours', at(0, 0), 'Enter', null],
    ['PageDown: not ours', at(0, 0), 'PageDown', null],
  ])('%s', (_, from, key, to) => {
    expect(rove(presets, from, key, all)).toEqual(to);
  });

  describe('a calendar with future months closed (today in February)', () => {
    // Column 0: quarters; 1–3: months. Open: Q1, January, February.
    const grid = [4, 4, 4, 4];
    const open = (p: Pos) => p.row === 0 && p.col <= 2;

    it.each<[string, Pos, string, Pos]>([
      ['right from January to February', at(1, 0), 'ArrowRight', at(2, 0)],
      ['right from February: March is closed, so it stays', at(2, 0), 'ArrowRight', at(2, 0)],
      ['down from January: every later month is closed', at(1, 0), 'ArrowDown', at(1, 0)],
      ['left from February to January', at(2, 0), 'ArrowLeft', at(1, 0)],
      ['up from a closed cell (the year changed under it) to an open one', at(1, 2), 'ArrowUp', at(1, 0)],
    ])('%s', (_, from, key, to) => {
      expect(rove(grid, from, key, open)).toEqual(to);
    });

    it('steps over closed cells to the next open one', () => {
      const gaps = (p: Pos) => p.col !== 2;
      expect(rove(grid, at(1, 1), 'ArrowRight', gaps)).toEqual(at(3, 1));
      expect(rove(grid, at(3, 1), 'ArrowLeft', gaps)).toEqual(at(1, 1));
    });

    it('the first open cell, column by column', () => {
      expect(firstEnabled(grid, open)).toEqual(at(0, 0));
      expect(firstEnabled(grid, (p) => p.col === 3 && p.row === 2)).toEqual(at(3, 2));
      expect(firstEnabled(grid, () => false)).toBeNull();
    });
  });
});
