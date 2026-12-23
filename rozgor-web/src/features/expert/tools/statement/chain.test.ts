import { describe, expect, it } from 'vitest';
import { buildChain, heldLinks, isChainUsable, outOfTime, type ChainRow } from './chain';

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
