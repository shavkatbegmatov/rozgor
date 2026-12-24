import { describe, expect, it } from 'vitest';
import type { Transaction } from '../../../../api/types';
import { makeAccount } from '../../../../test/fixtures';
import { gridRows, loaded, ME, NOW, TZ, tx } from '../../model/testkit';
import type { TableSheet } from '../files/readTable';
import { accountOfCard, cardPairs, markMoves, moveOffer, otherCards, ownMoves, timedRows } from './ownMoves';
import type { NewRowPlan } from './plan';
import { initialLayout } from './layout';
import { isLive, parseStatement, type LiveRow } from './rows';
import { categoryTarget, transferTarget, type Target } from './targets';

const MIN = 60_000;
const side = (source: number, minute: number, delta: number) => ({ source, at: minute * MIN, delta: BigInt(delta) });

describe('cardPairs', () => {
  it('pairs money out with the same amount in on another card within two minutes, either way', () => {
    const own = [side(1, 0, -100), side(2, 10, 250), side(3, 20, -300)];
    const other = [side(7, 2, 100), side(8, 9, -250), side(9, 23, 300)];
    expect(cardPairs(own, [[], other])).toEqual([
      { source: 1, card: 1, other: 7, at: 2 * MIN },
      { source: 2, card: 1, other: 8, at: 9 * MIN },
    ]);
  });

  it('never pairs rows of one card, of one direction, or of other amounts', () => {
    expect(cardPairs([side(1, 0, -100), side(2, 0, 100)], [[side(7, 0, -100)], [side(8, 0, 101)]])).toEqual([{ source: 2, card: 0, other: 7, at: 0 }]);
    expect(cardPairs([side(1, 0, -100), side(2, 1, 100)], [[]])).toEqual([]);
    expect(cardPairs([side(1, 0, 0)], [[side(7, 0, 0)]])).toEqual([]);
  });

  it('pairs equal moves in time order when there are as many of each', () => {
    const pairs = cardPairs([side(1, 0, -100), side(2, 1, -100)], [[side(7, 1, 100), side(8, 2, 100)]]);
    expect(pairs.map((p) => [p.source, p.other])).toEqual([
      [1, 7],
      [2, 8],
    ]);
  });

  it('leaves alone what could go more than one way', () => {
    // Two payments, one of them to the other card: which one, nothing says.
    expect(cardPairs([side(1, 0, -100), side(2, 1, -100)], [[side(7, 1, 100)]])).toEqual([]);
    // One payment, two cards that received as much.
    expect(cardPairs([side(1, 0, -100)], [[side(7, 0, 100)], [side(8, 1, 100)]])).toEqual([]);
    // Two payments, two cards that received as much: which went where, nothing says.
    expect(cardPairs([side(1, 0, -100), side(2, 1, -100)], [[side(7, 0, 100)], [side(8, 1, 100)]])).toEqual([]);
    // Two other cards sent as much: only one of them to this card. Reached through each other.
    expect(cardPairs([side(1, 0, 100)], [[side(7, 1, -100)], [side(8, 3, 100)]])).toEqual([]);
    // Another card's own pair is no concern of this one.
    expect(cardPairs([side(1, 50, -100)], [[side(7, 0, -100)], [side(8, 0, 100)]])).toEqual([]);
  });
});

const COLUMNS = ['sana', 'vaqt', 'summa', 'valyuta', 'qoldiq', 'izoh'];
const sheet = (card: string | null, rows: [string, string, string, string][]): TableSheet => {
  const table = [COLUMNS, ...rows.map(([day, time, amount, note]) => [day, time, amount, 'UZS', '', note])];
  return { name: `*${card}`, rows: table, lines: table.map((_, i) => i + 1), truncated: false, chat: { card, unread: [], other: 0, signless: 0, repeated: 0 } };
};
const CTX = { currency: 'UZS', timezone: TZ, now: NOW };
const SHEETS = [
  sheet('1111', [
    ['2026-11-02', '10:00', '-500000.00', 'PAY'],
    ['2026-11-03', '10:00', '-20000.00', 'PAY'],
    ['2026-11-04', '10:00', '70000.00', 'PAY'],
    ['2026-11-05', '10:00', '-90000.00', 'PAY'],
  ]),
  sheet('2222', [['2026-11-02', '10:01', '500000.00', 'PAY']]),
  sheet('3333', [['2026-11-04', '09:59', '-70000.00', 'PAY']]),
  sheet('4444', [['2026-11-05', '10:00', '90000.00', 'PAY']]),
];
const card = (id: number, cardLast4: string, patch = {}) => makeAccount({ id, name: `K${id}`, type: 'card', cardLast4, ...patch });
const accounts = [card(1, '1111'), card(2, '2222'), card(3, '3333')];

function find(
  rows: readonly Transaction[] = [],
  patch: { accounts?: typeof accounts; statement?: (typeof accounts)[number]; period?: { from: string; to: string }; sheets?: TableSheet[]; fresh?: number[] } = {},
) {
  const sheets = patch.sheets ?? SHEETS;
  const cards = otherCards(sheets, 0, CTX);
  const parsed = parseStatement(
    sheets[0]!.rows,
    { ...initialLayout(sheets[0]!.rows), dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map() },
    CTX,
  );
  const live = parsed.rows.filter(isLive);
  const pairs = cardPairs(timedRows(parsed), cards.map((c) => timedRows(c.parsed)));
  const base = { period: patch.period ?? { from: '2026-11-01', to: '2026-11-30' }, rows: gridRows(loaded(rows)), window: 3 as const, timezone: TZ, myMemberId: ME };
  const fresh = patch.fresh ? live.filter((r) => patch.fresh!.includes(r.source)) : live;
  return { live, own: ownMoves(pairs, cards, fresh, patch.accounts ?? accounts, patch.statement ?? accounts[0]!, base) };
}

describe('ownMoves', () => {
  it('names the account of the other side; a card no account claims is counted', () => {
    const { own } = find();
    expect([...own.moves]).toEqual([
      [1, { accountId: 2, at: Date.parse('2026-11-02T05:01:00Z') }],
      [3, { accountId: 3, at: Date.parse('2026-11-04T04:59:00Z') }],
    ]);
    expect(own.written.size).toBe(0);
    expect(own.unclaimed).toEqual([{ card: '4444', count: 1 }]);
  });

  it('does not offer a move whose other side the app has as an operation of its own', () => {
    const { own } = find([tx({ type: 'income', accountId: 2, amountMinor: 50_000_000, categoryId: 20, occurredAt: '2026-11-02T06:00:00Z' })]);
    expect([...own.moves.keys()]).toEqual([3]);
    expect([...own.written.keys()]).toEqual([1]);
  });

  it('nor one whose other side is past the edge of the period: the app’s rows there are not loaded', () => {
    const edge = [sheet('1111', [['2026-11-02', '00:00', '-500000.00', 'PAY']]), sheet('2222', [['2026-11-01', '23:59', '500000.00', 'PAY']])];
    expect(find([], { sheets: edge, period: { from: '2026-11-02', to: '2026-11-30' } }).own).toEqual({ moves: new Map(), written: new Map(), unclaimed: [] });
    expect(find([], { sheets: edge }).own.moves.size).toBe(1);
  });

  it('speaks of the new rows only', () => {
    const { own } = find([], { fresh: [2, 3] });
    expect([...own.moves.keys()]).toEqual([3]);
    expect(own.unclaimed).toEqual([]);
  });

  it('says nothing of the account’s own card when another card’s sheet is open', () => {
    // The first sheet opened for the account of the second card.
    const { own } = find([], { statement: accounts[1]! });
    expect([...own.moves.keys()]).toEqual([3]);
    expect(own.unclaimed).toEqual([{ card: '4444', count: 1 }]);
  });

  it('pairs no row without a time of its own', () => {
    const untimed = [sheet('1111', [['2026-11-02', '12:00', '-500000.00', 'PAY'], ['2026-11-03', '10:00', '-1000.00', 'PAY']]), sheet('2222', [['2026-11-02', '', '500000.00', 'PAY'], ['2026-11-03', '11:00', '-1000.00', 'PAY']])];
    expect(find([], { sheets: untimed }).own.moves.size).toBe(0);
  });

  it('reads the other cards only of a chat', () => {
    expect(otherCards(SHEETS, 0, CTX).map((c) => c.card)).toEqual(['2222', '3333', '4444']);
    const plain = SHEETS.map(({ chat: _chat, ...rest }) => rest);
    expect(otherCards(plain, 0, CTX)).toEqual([]);
  });
});

describe('accountOfCard', () => {
  it('is the one active account in the currency with that card', () => {
    const me = accounts[0]!;
    expect(accountOfCard('2222', accounts, me)?.id).toBe(2);
    expect(accountOfCard(null, accounts, me)).toBeUndefined();
    expect(accountOfCard('1111', accounts, me)).toBeUndefined();
    expect(accountOfCard('2222', [me, card(2, '2222', { archived: true })], me)).toBeUndefined();
    expect(accountOfCard('2222', [me, card(2, '2222', { currency: 'USD' })], me)).toBeUndefined();
    expect(accountOfCard('2222', [...accounts, card(9, '2222')], me)).toBeUndefined();
    // An archived twin does not stand in the way.
    expect(accountOfCard('2222', [...accounts, card(9, '2222', { archived: true })], me)?.id).toBe(2);
  });
});

describe('moveOffer', () => {
  const { live, own } = find();
  const plans = (targets: Record<number, Target>) =>
    live.map((r): NewRowPlan => ({ source: r.source, kind: r.delta < 0n ? 'expense' : 'income', values: {} as NewRowPlan['values'], target: targets[r.source] ?? null, from: null }));
  const offer = (targets: Record<number, Target>, picks: ReadonlyMap<number, Target> = new Map(), skipped: ReadonlySet<number> = new Set(), rows: readonly LiveRow[] = live) =>
    moveOffer(own.moves, rows, plans(targets), picks, skipped);

  it('offers rows whatever the note made of them, and sums them by account and direction', () => {
    expect(offer({ 1: categoryTarget(10) })).toEqual({
      pending: [1, 3],
      marked: [],
      accounts: [
        { accountId: 2, count: 1, out: -50_000_000n, in: 0n },
        { accountId: 3, count: 1, out: 0n, in: 7_000_000n },
      ],
    });
  });

  it('counts what is that transfer already; leaves out a row picked otherwise or unchecked', () => {
    expect(offer({ 1: transferTarget(2) })).toMatchObject({ pending: [3], marked: [1] });
    const other = categoryTarget(10);
    expect(offer({ 1: other }, new Map([[1, other]]), new Set([3]))).toEqual({ pending: [], marked: [], accounts: [] });
  });

  it('marks the pending rows and nothing else', () => {
    const picks = new Map([[2, categoryTarget(12)]]);
    expect([...markMoves(picks, own.moves, [1, 3])]).toEqual([
      [2, categoryTarget(12)],
      [1, transferTarget(2)],
      [3, transferTarget(3)],
    ]);
    expect(picks.size).toBe(1);
  });
});
