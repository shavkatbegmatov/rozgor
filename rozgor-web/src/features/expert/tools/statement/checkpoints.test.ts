import { describe, expect, it } from 'vitest';
import { clipNote, monthStartsByDefault, proposeCheckpoints, type ProposalInput } from './checkpoints';

const TZ = 'Asia/Tashkent';
const at = (s: string) => Date.parse(s);
const NOW = new Date('2026-11-20T09:00:00Z');

function input(patch: Partial<ProposalInput>): ProposalInput {
  return { rows: [], live: patch.rows ?? [], after: new Map(), timed: true, monthStarts: false, timezone: TZ, now: NOW, existing: [], ...patch };
}

// Three rows over two months; the balance after each.
const rows = [
  { source: 1, at: at('2026-09-30T05:00:00Z'), delta: -100n },
  { source: 2, at: at('2026-10-15T05:00:00Z'), delta: 50n },
  { source: 3, at: at('2026-11-02T05:00:00Z'), delta: -20n },
];
const after = new Map([
  [1, 900n],
  [2, 950n],
  [3, 930n],
]);

describe('proposeCheckpoints', () => {
  it('opening before the first row and closing one second after the last', () => {
    const list = proposeCheckpoints(input({ rows, after }));
    expect(list.map((p) => [p.kind, p.at, p.balance, p.status])).toEqual([
      ['opening', '2026-09-30T05:00:00.000Z', 1000n, 'new'],
      ['closing', '2026-11-02T05:00:01.000Z', 930n, 'new'],
    ]);
  });

  it('month starts at local midnight of the 1st, with the balance before it', () => {
    const list = proposeCheckpoints(input({ rows, after, monthStarts: true }));
    expect(list.filter((p) => p.kind === 'month').map((p) => [p.at, p.balance])).toEqual([
      ['2026-09-30T19:00:00.000Z', 900n], // 1 October 00:00 in Tashkent
      ['2026-10-31T19:00:00.000Z', 950n], // 1 November
    ]);
  });

  it('without times: the first day start and the next day start', () => {
    const list = proposeCheckpoints(input({ rows, after, timed: false }));
    expect(list.map((p) => [p.kind, p.at])).toEqual([
      ['opening', '2026-09-29T19:00:00.000Z'],
      ['closing', '2026-11-02T19:00:00.000Z'],
    ]);
  });

  it('never proposes a moment later than now', () => {
    const late = [{ source: 9, at: at('2026-11-20T07:00:00Z'), delta: -1n }];
    const list = proposeCheckpoints(input({ rows: late, after: new Map([[9, 5n]]), timed: false }));
    // The next day start is in the future: now (a whole second) takes its place.
    expect(list.map((p) => [p.kind, p.at])).toEqual([
      ['opening', '2026-11-19T19:00:00.000Z'],
      ['closing', '2026-11-20T09:00:00.000Z'],
    ]);
    const atNow = [{ source: 9, at: at('2026-11-20T09:00:00Z'), delta: -1n }];
    expect(proposeCheckpoints(input({ rows: atNow, after: new Map([[9, 5n]]) })).map((p) => p.kind)).toEqual(['opening']);
  });

  it('marks checkpoints already there: the same balance exists, another one conflicts', () => {
    const list = proposeCheckpoints(
      input({
        rows,
        after,
        existing: [
          { id: 7, at: '2026-09-30T10:00:00+05:00', balanceMinor: 1000 },
          { id: 8, at: '2026-11-02T05:00:01Z', balanceMinor: 999 },
        ],
      }),
    );
    expect(list.map((p) => [p.status, p.existing?.id])).toEqual([
      ['exists', 7],
      ['conflict', 8],
    ]);
  });

  describe('a row booked later than it happened', () => {
    // Bank order: 1, 2, late, 3 — "late" happened before 2.
    const late = { source: 9, at: at('2026-10-14T05:00:00Z'), delta: -10n };
    const live = [rows[0]!, rows[1]!, late, rows[2]!];
    const balances = new Map([
      [1, 900n],
      [2, 950n],
      [9, 940n],
      [3, 920n],
    ]);
    const propose = (patch: Partial<ProposalInput>) => proposeCheckpoints(input({ rows: live, live, after: balances, ...patch })).map((p) => [p.kind, p.at, p.balance]);

    it('changes nothing at an instant it does not cross', () => {
      expect(propose({ monthStarts: true })).toEqual([
        ['opening', '2026-09-30T05:00:00.000Z', 1000n],
        ['month', '2026-09-30T19:00:00.000Z', 900n],
        ['month', '2026-10-31T19:00:00.000Z', 940n],
        ['closing', '2026-11-02T05:00:01.000Z', 920n],
      ]);
    });

    it('closes after the latest row, not after the last one listed', () => {
      expect(propose({ rows: live.slice(0, 3), live: live.slice(0, 3) })).toEqual([
        ['opening', '2026-09-30T05:00:00.000Z', 1000n],
        ['closing', '2026-10-15T05:00:01.000Z', 940n],
      ]);
    });

    it('proposes nothing at an instant it crosses: the period’s edge falls between it and its booking', () => {
      // The period starts on 15 October: the late row of the 14th is outside, its effect is inside.
      expect(propose({ rows: [rows[1]!, rows[2]!] })).toEqual([['closing', '2026-11-02T05:00:01.000Z', 920n]]);
    });
  });

  it('is on by default for spans over 45 days', () => {
    expect(monthStartsByDefault([{ at: at('2026-09-01T05:00:00Z') }, { at: at('2026-11-02T05:00:00Z') }])).toBe(true);
    expect(monthStartsByDefault(rows)).toBe(false);
  });

  it('keeps a note within 200 characters', () => {
    expect(clipNote('x'.repeat(250))).toHaveLength(200);
    expect(clipNote('Koʻchirmadan: noyabr.csv')).toBe('Koʻchirmadan: noyabr.csv');
  });
});
