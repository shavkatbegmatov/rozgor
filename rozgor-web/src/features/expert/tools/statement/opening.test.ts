import { describe, expect, it } from 'vitest';
import { buildChain } from './chain';
import { checkOpening, type OpeningInput } from './opening';

const TZ = 'Asia/Tashkent';
type Row = [source: number, at: string, delta: bigint, balance: bigint | null];
const NOVEMBER: Row[] = [
  [1, '2026-11-01T04:00:00Z', -100n, 900n],
  [2, '2026-11-03T04:00:00Z', 50n, 950n],
  [3, '2026-11-20T04:00:00Z', -20n, 930n],
];
const opened = (occurredAt: string, amountMinor = 700) => ({ occurredAt, amountMinor });

/** Every row of the statement; the period takes the rows named by `inside` (default: all). */
function check(rows: Row[], patch: Partial<OpeningInput> = {}, inside: (source: number) => boolean = () => true) {
  const live = rows.map(([source, at, delta, balance]) => ({ source, at: Date.parse(at), delta, balance }));
  return checkOpening({ inPeriod: live.filter((r) => inside(r.source)), live, chain: buildChain(live), timezone: TZ, current: opened('2026-11-16T09:00:00Z'), earlier: false, ...patch });
}

describe('checkOpening', () => {
  it('moves an opening balance standing after the first row to that day’s start, with the bank’s balance there', () => {
    // 1 November 09:00 in Tashkent: the day begins at 19:00Z the evening before.
    expect(check(NOVEMBER)).toEqual({ state: 'plan', op: 'update', at: '2026-10-31T19:00:00.000Z', amount: 1000n, hole: false });
  });

  it('leaves one that already stands before the first row, and says nothing without rows', () => {
    expect(check(NOVEMBER, { current: opened('2026-10-31T19:00:00Z') })).toEqual({ state: 'none' });
    expect(check(NOVEMBER, { current: opened('2026-11-01T03:59:59Z') })).toEqual({ state: 'none' });
    expect(check(NOVEMBER, { current: opened('2026-11-01T04:00:00Z') }).state).toBe('plan');
    expect(check(NOVEMBER, {}, () => false)).toEqual({ state: 'none' });
  });

  it('keeps every later balance true: the opening, the rows and the gaps between them add up to the closing', () => {
    // The first two rows are outside the period; the second happened before the period but was booked in it.
    const rows: Row[] = [
      [1, '2026-10-30T04:00:00Z', -100n, 900n],
      [2, '2026-11-02T04:00:00Z', 50n, 950n],
      [3, '2026-10-31T04:00:00Z', -30n, 920n],
      [4, '2026-11-05T04:00:00Z', -20n, 900n],
    ];
    const plan = check(rows, {}, (s) => s === 2 || s === 4);
    // By time −30 comes before the period: 900 − 30, then +50 − 20 make the bank's 900.
    expect(plan).toMatchObject({ op: 'update', amount: 870n });
  });

  it('takes the balance right before the first row when a gap ends at it', () => {
    const rows: Row[] = [[0, '2026-10-20T04:00:00Z', -10n, 1500n], ...NOVEMBER];
    expect(check(rows, {}, (s) => s > 0)).toMatchObject({ op: 'update', amount: 1000n });
  });

  it('cannot tell without balances, with a useless column, or at a first row without a balance inside a gap', () => {
    const bare = NOVEMBER.map(([s, at, d]): Row => [s, at, d, null]);
    expect(check(bare)).toEqual({ state: 'unknown' });
    const noise = Array.from({ length: 12 }, (_, i): Row => [i + 1, `2026-11-${String(i + 1).padStart(2, '0')}T04:00:00Z`, -1n, BigInt(1000 + i * i * 7)]);
    expect(check(noise)).toEqual({ state: 'unknown' });
    const inGap: Row[] = [[0, '2026-10-20T04:00:00Z', -10n, 1500n], [1, '2026-11-01T04:00:00Z', -100n, null], ...NOVEMBER.slice(1)];
    expect(check(inGap, {}, (s) => s > 0)).toEqual({ state: 'unknown' });
    // An account without an opening balance is not bothered with it.
    expect(check(bare, { current: null })).toEqual({ state: 'none' });
    expect(check(inGap, { current: null }, (s) => s > 0)).toEqual({ state: 'none' });
  });

  it('does not put it between the account’s older rows', () => {
    expect(check(NOVEMBER, { earlier: true })).toEqual({ state: 'earlier' });
    // No opening balance and older rows: the history simply goes on.
    expect(check(NOVEMBER, { earlier: true, current: null })).toEqual({ state: 'none' });
  });

  it('adds one where there is none, and takes one away where the bank had nothing', () => {
    expect(check(NOVEMBER, { current: null })).toEqual({ state: 'plan', op: 'create', at: '2026-10-31T19:00:00.000Z', amount: 1000n, hole: false });
    const fromZero: Row[] = [[1, '2026-11-01T04:00:00Z', 500n, 500n]];
    expect(check(fromZero)).toMatchObject({ op: 'delete', amount: 0n });
    expect(check(fromZero, { current: null })).toEqual({ state: 'none' });
  });

  describe('a hole up to the old opening balance', () => {
    const hole = (rows: Row[], current: string, inside: (s: number) => boolean) => {
      const c = check(rows, { current: opened(current) }, inside);
      return c.state === 'plan' && c.hole;
    };

    it('statement rows between the period and the old place', () => {
      expect(hole(NOVEMBER, '2026-11-16T09:00:00Z', (s) => s === 1)).toBe(true);
      // The row after the old place does not matter: it was entered since.
      expect(hole(NOVEMBER, '2026-11-16T09:00:00Z', (s) => s < 3)).toBe(false);
    });

    it('a statement that ends days before it', () => {
      const early = NOVEMBER.slice(0, 2);
      expect(hole(early, '2026-11-16T09:00:00Z', () => true)).toBe(true);
      expect(hole(early, '2026-11-04T09:00:00Z', () => true)).toBe(false);
      expect(hole(early, '2026-11-05T09:00:00Z', () => true)).toBe(true);
    });
  });
});
