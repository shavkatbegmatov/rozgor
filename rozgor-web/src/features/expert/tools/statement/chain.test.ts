import { describe, expect, it } from 'vitest';
import { balanceAt, buildChain, heldLinks, isChainUsable, outOfTime, type ChainRow } from './chain';

const row = (source: number, delta: bigint, balance: bigint | null): ChainRow => ({ source, delta, balance });

describe('buildChain', () => {
  it('holds, with opening and closing', () => {
    const c = buildChain([row(1, -100n, 900n), row(2, 50n, 950n), row(3, -20n, 930n)]);
    expect(c).toMatchObject({ present: true, links: 2, held: 2, breaks: [], usable: true, opening: 1000n, closing: 930n });
    expect([...c.after]).toEqual([
      [1, 900n],
      [2, 950n],
      [3, 930n],
    ]);
  });

  it('carries over empty balance cells (they break nothing)', () => {
    const c = buildChain([row(1, -100n, null), row(2, -100n, 800n), row(3, 50n, null), row(4, 50n, 900n)]);
    expect(c).toMatchObject({ links: 1, held: 1, breaks: [], opening: 1000n, closing: 900n });
    expect(c.after.get(1)).toBe(900n);
    expect(c.after.get(3)).toBe(850n);
  });

  it('classifies breaks and starts again from the stated balance', () => {
    const c = buildChain([
      row(1, -100n, 900n),
      row(2, -50n, 900n), // did not move: declined
      row(3, -30n, 930n), // from 900 minus 30 is 870; it says 900 + 30: reversed
      row(4, -10n, 900n), // 930 − 10 = 920, says 900: 20 missing
      row(5, -10n, 890n), // holds again
    ]);
    expect(c.breaks.map((b) => [b.source, b.kind, b.diff])).toEqual([
      [2, 'no_effect', 50n],
      [3, 'reversed', 60n],
      [4, 'gap', -20n],
    ]);
    expect(c.breaks[2]).toMatchObject({ prevSource: 3, stated: 900n, expected: 920n });
    expect(c.held).toBe(1);
    expect(c.closing).toBe(890n);
  });

  it('is no chain without balances, or with too many breaks', () => {
    expect(buildChain([row(1, -1n, null)])).toMatchObject({ present: false, usable: false, opening: null });
    expect(isChainUsable(10, 3)).toBe(true);
    expect(isChainUsable(10, 4)).toBe(false);
    expect(isChainUsable(100, 20)).toBe(true);
    expect(isChainUsable(100, 21)).toBe(false);
  });
});

describe('balanceAt', () => {
  /** Rows at 1000, 2000 … ms ×10, unless a moment is given. */
  const at = (rows: [delta: bigint, balance: bigint | null, at?: number][]) => {
    const live = rows.map(([delta, balance, when], i) => ({ source: i + 1, delta, balance, at: when ?? (i + 1) * 10_000 }));
    const chain = buildChain(live);
    return (when: number) => balanceAt(live, chain, when);
  };

  it('counts the rows strictly before the instant', () => {
    const look = at([[-100n, 900n], [50n, 950n], [-20n, 930n]]);
    expect(look(5_000)).toEqual({ bank: 1000n, late: 0n, crossed: false });
    expect(look(10_000)?.bank).toBe(1000n);
    expect(look(10_001)?.bank).toBe(900n);
    expect(look(30_000)?.bank).toBe(950n);
    expect(look(99_000)?.bank).toBe(930n);
  });

  it('is told apart from the balance by time when a row was booked later than it happened', () => {
    // The third row happened before the second.
    const look = at([[-100n, 900n], [50n, 950n, 30_000], [-20n, 930n, 20_000], [-5n, 925n, 40_000]]);
    expect(look(25_000)).toEqual({ bank: 900n, late: -20n, crossed: true });
    expect(look(35_000)).toEqual({ bank: 930n, late: 0n, crossed: false });
  });

  it('knows what a balance that is off for a few rows is off by', () => {
    // The second row's balance has 7 taken out that the fourth gives back.
    const live = [
      { source: 1, delta: -1n, balance: 99n, at: 10_000 },
      { source: 2, delta: -1n, balance: 91n, at: 20_000 },
      { source: 3, delta: -1n, balance: 90n, at: 30_000 },
      { source: 4, delta: -1n, balance: 96n, at: 40_000 },
      { source: 5, delta: -1n, balance: 95n, at: 50_000 },
    ];
    const chain = { ...buildChain(live), pairs: [{ first: 2, second: 4, diff: -7n }] };
    const look = (when: number) => balanceAt(live, chain, when);
    expect(look(20_000)).toEqual({ bank: 99n, late: 0n, crossed: false });
    expect(look(20_500)).toEqual({ bank: 91n, late: 7n, crossed: true });
    expect(look(30_000)).toEqual({ bank: 91n, late: 7n, crossed: true });
    expect(look(30_500)).toEqual({ bank: 90n, late: 7n, crossed: true });
    expect(look(40_000)).toEqual({ bank: 90n, late: 7n, crossed: true });
    expect(look(40_500)).toEqual({ bank: 96n, late: 0n, crossed: false });
  });

  it('knows only the edges of a gap', () => {
    // −30 is missing between the second row and the third.
    const look = at([[-100n, 900n], [50n, 950n], [-20n, 900n], [-5n, 895n]]);
    expect(look(20_000)?.bank).toBe(900n);
    expect(look(21_000)?.bank).toBe(950n);
    expect(look(21_001)).toBeNull();
    expect(look(29_999)).toBeNull();
    expect(look(30_000)?.bank).toBe(920n);
    expect(look(30_001)?.bank).toBe(900n);
  });

  it('spreads a gap over the rows without a balance in it', () => {
    // The row in the middle states nothing: the missing −30 is before it or after it.
    const look = at([[-100n, 900n], [50n, null], [-20n, 900n]]);
    expect(look(11_000)?.bank).toBe(900n);
    expect(look(20_000)).toBeNull();
    expect(look(21_000)).toBeNull();
    expect(look(30_000)?.bank).toBe(920n);
  });

  it('is not in doubt at a row that moved nothing or was read the wrong way round', () => {
    const look = at([[-100n, 900n], [-50n, 900n], [-30n, 930n]]);
    expect(look(15_000)?.bank).toBe(900n);
    expect(look(25_000)?.bank).toBe(900n);
  });

  it('is null without rows or balances', () => {
    expect(balanceAt([], buildChain([]), 1)).toBeNull();
    expect(at([[-1n, null]])(1)).toBeNull();
  });
});

describe('outOfTime', () => {
  const at = (...times: number[]) => [...outOfTime(times.map((t, i) => ({ source: i + 1, at: t })))].sort((a, b) => a - b);

  it('names a row booked late and the ones that happened while it waited', () => {
    expect(at(10, 20, 30, 15, 40)).toEqual([2, 3, 4]);
  });

  it('names nothing in a file in time order, equal moments included', () => {
    expect(at(10, 20, 20, 30)).toEqual([]);
    expect(at()).toEqual([]);
  });
});

describe('heldLinks', () => {
  it('counts links that hold in the given order', () => {
    const rows = [
      { delta: -3n, balance: 94n },
      { delta: -2n, balance: 97n },
      { delta: -1n, balance: 99n },
    ];
    expect(heldLinks(rows)).toBe(0);
    expect(heldLinks([...rows].reverse())).toBe(2);
  });
});
