import { describe, expect, it } from 'vitest';
import { amountPairs, matchStatement, rejectKey, type LedgerItem, type StmtItem } from './match';

const T = (day: string, hm = '12:00') => Date.parse(`${day}T${hm}:00+05:00`);
let pos = 0;
const s = (source: number, day: string, delta: bigint, hm?: string): StmtItem => ({ source, pos: pos++, at: T(day, hm), day, delta });
const l = (key: string, day: string, delta: bigint, hm?: string): LedgerItem => ({ key, at: T(day, hm), day, delta });

describe('matchStatement', () => {
  it('pass 1: same day and amount, nearest time; a multiset', () => {
    const r = matchStatement(
      [s(1, '2026-11-01', -100n, '09:00'), s(2, '2026-11-01', -100n, '18:00')],
      [l('t1', '2026-11-01', -100n, '17:00'), l('t2', '2026-11-01', -100n, '10:00'), l('t3', '2026-11-01', -100n, '12:00')],
      3,
      new Set(),
    );
    expect(r.matches).toEqual([
      { source: 1, keys: ['t2'], pass: 1, days: 0 },
      { source: 2, keys: ['t1'], pass: 1, days: 0 },
    ]);
    expect(r.ledger.map((x) => x.key)).toEqual(['t3']);
    expect(r.stmt).toEqual([]);
  });

  it('never matches a different sign', () => {
    const r = matchStatement([s(1, '2026-11-01', -100n)], [l('t1', '2026-11-01', 100n)], 3, new Set());
    expect(r.matches).toEqual([]);
  });

  it('pass 2: nearest day within the window, a tie to the earlier ledger row', () => {
    const r = matchStatement([s(1, '2026-11-05', -100n)], [l('t1', '2026-11-07', -100n), l('t2', '2026-11-03', -100n), l('t3', '2026-11-09', -100n)], 3, new Set());
    expect(r.matches).toEqual([{ source: 1, keys: ['t2'], pass: 2, days: -2 }]);
    expect(matchStatement([s(1, '2026-11-05', -100n)], [l('t3', '2026-11-09', -100n)], 3, new Set()).matches).toEqual([]);
    expect(matchStatement([s(1, '2026-11-05', -100n)], [l('t3', '2026-11-09', -100n)], 5, new Set()).matches).toHaveLength(1);
    expect(matchStatement([s(1, '2026-11-05', -100n)], [l('t1', '2026-11-06', -100n)], 0, new Set()).matches).toEqual([]);
  });

  it('an undone loose match keeps both sides out of passes 2 and 3', () => {
    const r = matchStatement([s(1, '2026-11-05', -100n)], [l('t1', '2026-11-06', -100n), l('t2', '2026-11-07', -100n)], 3, new Set([rejectKey(1, 't1')]));
    expect(r.matches).toEqual([]);
    expect(r.stmt.map((x) => x.source)).toEqual([1]);
    expect(r.ledger.map((x) => x.key)).toEqual(['t1', 't2']);
  });

  it('pass 3: ledger rows at one moment that sum to the statement row', () => {
    const r = matchStatement(
      [s(1, '2026-11-02', -1_050n)],
      [l('t1', '2026-11-02', -1_000n, '10:00'), l('t2', '2026-11-02', -50n, '10:00'), l('t3', '2026-11-02', -7n, '11:00')],
      3,
      new Set(),
    );
    expect(r.matches).toEqual([{ source: 1, keys: ['t1', 't2'], pass: 3, days: 0 }]);
    expect(r.ledger.map((x) => x.key)).toEqual(['t3']);
  });

  it('pass 3 takes a part of a group when the whole does not sum', () => {
    const r = matchStatement([s(1, '2026-11-02', -300n)], [l('a', '2026-11-02', -100n), l('b', '2026-11-02', -200n), l('c', '2026-11-02', -400n)], 3, new Set());
    expect(r.matches).toEqual([{ source: 1, keys: ['a', 'b'], pass: 3, days: 0 }]);
  });
});

describe('amountPairs', () => {
  it('pairs one with one on a day and side, only plain rows', () => {
    const stmt = [s(1, '2026-11-01', -105n), s(2, '2026-11-02', -10n), s(3, '2026-11-02', -20n), s(4, '2026-11-03', 50n)];
    const ledger = [l('t1', '2026-11-01', -100n), l('t2', '2026-11-02', -15n), l('t3', '2026-11-03', 40n)];
    expect(amountPairs(stmt, ledger, () => true)).toEqual([
      { source: 1, key: 't1' },
      { source: 4, key: 't3' },
    ]);
    expect(amountPairs(stmt, ledger, (key) => key !== 't1')).toEqual([{ source: 4, key: 't3' }]);
  });
});
