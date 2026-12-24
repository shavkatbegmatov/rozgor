import { describe, expect, it } from 'vitest';
import { TZ } from '../../model/testkit';
import { buildChain, type BreakKind, type ChainBreak } from './chain';
import { filledBreak, fillRow, fillSource, isFill, returningPairs, RETURN_MS, RETURN_ROWS, rowsOff, withFills } from './fills';
import type { LiveRow } from './rows';

const HOUR = 3_600_000;
const START = Date.parse('2026-11-03T05:00:00Z');
const row = (source: number, at: number, delta = -100n, balance: bigint | null = null): LiveRow => ({
  source,
  text: {},
  day: '2026-11-03',
  time: '10:00',
  at,
  delta,
  balance,
  note: '',
  errors: {},
  excluded: false,
  flipped: false,
});
const brk = (source: number, diff: bigint, kind: BreakKind = 'gap'): ChainBreak => ({ source, prevSource: source - 1, stated: 0n, expected: -diff, diff, kind });
/** Rows an hour apart, numbered from 1. */
const hourly = (n: number) => Array.from({ length: n }, (_, i) => ({ source: i + 1, at: START + i * HOUR }));

describe('returningPairs', () => {
  it('pairs breaks that undo each other, the nearest first and each once', () => {
    const pairs = returningPairs(hourly(12), [brk(2, -50n), brk(3, -50n), brk(5, 50n), brk(9, 20n), brk(11, 50n)]);
    expect(pairs).toEqual([
      { first: 2, second: 11, diff: -50n },
      { first: 3, second: 5, diff: -50n },
    ]);
  });

  it('takes a payment told of late for one: no effect here, a gap there', () => {
    expect(returningPairs(hourly(6), [brk(2, -50n), brk(4, 50n, 'no_effect')])).toHaveLength(1);
    expect(returningPairs(hourly(6), [brk(2, 50n, 'no_effect'), brk(4, -50n)])).toHaveLength(1);
    // Two declined payments, or a direction read wrong, are not one.
    expect(returningPairs(hourly(6), [brk(2, -50n, 'no_effect'), brk(4, 50n, 'no_effect')])).toEqual([]);
    expect(returningPairs(hourly(6), [brk(2, -50n, 'reversed'), brk(4, 50n)])).toEqual([]);
  });

  it('only close together, in rows and in time', () => {
    const rows = hourly(40);
    expect(returningPairs(rows, [brk(2, -50n), brk(2 + RETURN_ROWS, 50n)])).toHaveLength(1);
    expect(returningPairs(rows, [brk(2, -50n), brk(3 + RETURN_ROWS, 50n)])).toEqual([]);
    const apart = (ms: number) => [{ source: 1, at: START }, { source: 2, at: START }, { source: 3, at: START + ms }];
    expect(returningPairs(apart(RETURN_MS), [brk(2, -50n), brk(3, 50n)])).toHaveLength(1);
    expect(returningPairs(apart(RETURN_MS + 1), [brk(2, -50n), brk(3, 50n)])).toEqual([]);
  });

  it('marks the rows in between, from the first break to right before the second', () => {
    expect([...rowsOff(hourly(6), [{ first: 2, second: 5, diff: -50n }])]).toEqual([2, 3, 4]);
  });
});

describe('fillRow', () => {
  const fill = (rowAt: number, beforeAt: number) => fillRow(brk(8, -3_000n), row(8, rowAt), row(7, beforeAt), 'Yoʻq amal', TZ);

  it('stands right before the row that does not follow', () => {
    const f = fill(START + HOUR, START);
    expect(f).toMatchObject({ source: fillSource(8), delta: -3_000n, balance: null, note: 'Yoʻq amal', at: START + HOUR - 1000 });
    expect([isFill(f.source), filledBreak(f.source), isFill(0)]).toEqual([true, 8, false]);
    expect(isFill(fillSource(0))).toBe(true);
  });

  it('strictly between the two rows even a second apart', () => {
    const at = fill(START + 1000, START).at;
    expect(at > START && at < START + 1000).toBe(true);
  });

  it('after the row before it when the next one was booked late', () => {
    expect(fill(START - 5 * HOUR, START).at).toBe(START + 1);
    expect(fill(START, START).at).toBe(START + 1);
  });

  it('takes the day of its own moment', () => {
    // 00:00 in Tashkent: a second before it is the day before.
    expect(fill(Date.parse('2026-11-04T19:00:00Z'), START).day).toBe('2026-11-04');
    expect(fill(Date.parse('2026-11-04T19:00:01Z'), START).day).toBe('2026-11-05');
  });

  it('closes the break in the chain', () => {
    const rows = [row(1, START, -100n, 900n), row(2, START + HOUR, -100n, null), row(3, START + 2 * HOUR, -100n, 650n), row(4, START + 3 * HOUR, -50n, 600n)];
    const [gap] = buildChain(rows).breaks;
    expect(gap).toMatchObject({ source: 3, diff: -50n });
    const f = fillRow(gap!, rows[2]!, rows[1]!, '', TZ);
    const filled = withFills(rows, new Map([[f.source, f]]));
    expect(filled.map((r) => r.source)).toEqual([1, 2, f.source, 3, 4]);
    const chain = buildChain(filled);
    expect(chain.breaks).toEqual([]);
    expect(chain.after.get(f.source)).toBe(750n);
    expect(withFills(rows, new Map())).toEqual(rows);
  });
});
