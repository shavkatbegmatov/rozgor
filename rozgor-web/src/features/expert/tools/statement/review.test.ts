import { describe, expect, it } from 'vitest';
import { buildAddRows, buildStageDelete } from '../../model/draft';
import { accounts, apply, categories, gridRows, loaded, ME, rulesContext, TZ, tx } from '../../model/testkit';
import { newKey, serverKey } from '../../model/types';
import { rejectKey } from './match';
import { planNewRow } from './plan';
import { review, type ReviewInput } from './review';
import { parseStatement } from './rows';
import { buildCategoryIndex } from './suggest';
import { transferTarget } from './targets';

// A synthetic card statement (account 2) and the workbench's rows of November.
const NOW = new Date('2026-11-20T09:00:00Z');
const table = [
  ['Sana', 'Vaqt', 'Summa', 'Qoldiq', 'Izoh'],
  ['15.10.2026', '11:00', '50000', '1000000', 'Qaytim'], // outside the period
  ['01.11.2026', '10:00', '-45000', '955000', 'Korzinka'], // matches t_a, 2 minutes apart
  ['02.11.2026', '12:00', '200000', '1155000', 'Maosh'], // matches t_b a day later
  ['03.11.2026', '09:00', '-15000', '1140000', 'Taksi'], // new (its twin is staged for deletion)
  ['04.11.2026', '18:00', '-10500', '1129500', 'Non'], // amount differs from t_d
  ['05.11.2026', '08:00', '5000', '1134500', 'Qaytarildi'], // matches a draft row
];
const parsed = parseStatement(
  table,
  { headerRow: 0, mapping: ['date', 'time', 'amount', 'balance', 'note'], dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map() },
  { currency: 'UZS', timezone: TZ, now: NOW },
);

const a = tx({ type: 'expense', accountId: 2, amountMinor: 4_500_000, occurredAt: '2026-11-01T04:58:00Z' });
const b = tx({ type: 'income', accountId: 2, amountMinor: 20_000_000, categoryId: 20, occurredAt: '2026-11-03T06:00:00Z' });
const c = tx({ type: 'expense', accountId: 2, amountMinor: 1_500_000, occurredAt: '2026-11-03T04:00:00Z' });
const d = tx({ type: 'expense', accountId: 2, amountMinor: 1_000_000, occurredAt: '2026-11-04T13:00:00Z' });
const e = tx({ type: 'expense', accountId: 2, amountMinor: 700_000, occurredAt: '2026-11-05T10:00:00Z' });
const adj = tx({ type: 'adjustment', accountId: 2, amountMinor: 100, categoryId: null, occurredAt: '2026-11-02T10:00:00Z' });
const other = tx({ type: 'expense', accountId: 1, amountMinor: 1_500_000, occurredAt: '2026-11-03T04:00:00Z' });

let state = loaded([a, b, c, d, e, adj, other]);
state = apply(state, buildStageDelete(state, [serverKey(c.id)], rulesContext()));
state = apply(state, buildAddRows(state, [{ clientId: 'r1', values: { type: 'income', amountMinor: 500_000, accountId: 2, categoryId: 20, occurredAt: '2026-11-05T03:00:00.000Z' } }], 'add'));
const rows = gridRows(state);

function run(patch: Partial<ReviewInput> = {}) {
  return review({ parsed, period: { from: '2026-11-01', to: '2026-11-30' }, rows, accountId: 2, window: 3, rejected: new Set(), decisions: new Map(), filled: new Set(), fillNote: 'Yoʻq amal', timezone: TZ, myMemberId: ME, ...patch });
}

describe('review', () => {
  it('checks the chain over the whole statement and splits off what is outside the period', () => {
    const r = run();
    expect(r.chain).toMatchObject({ usable: true, breaks: [], opening: 95_000_000n, closing: 113_450_000n });
    expect(r.inPeriod.map((x) => x.source)).toEqual([2, 3, 4, 5, 6]);
    expect(r.outside).toEqual([{ month: '2026-10', count: 1 }]);
    expect(r.span).toEqual({ from: '2026-10-15', to: '2026-11-05' });
  });

  it('matches saved and draft rows, never a row staged for deletion or another account', () => {
    const r = run();
    expect(r.matches).toEqual([
      { source: 2, keys: [serverKey(a.id)], pass: 1, days: 0 },
      { source: 3, keys: [serverKey(b.id)], pass: 2, days: 1 },
      { source: 6, keys: ['nr1'], pass: 1, days: 0 },
    ]);
    expect(r.fresh.map((x) => x.source)).toEqual([4]);
    expect(r.onlyApp).toEqual([serverKey(e.id)]);
    expect(r.adjustments).toEqual([serverKey(adj.id)]);
    expect(r.ledgerCount).toBe(5);
  });

  it('holds an undecided amount pair apart, edits an accepted one, splits a rejected one', () => {
    expect(run().differs).toEqual([{ source: 5, key: serverKey(d.id), decision: null }]);
    const accepted = run({ decisions: new Map([[rejectKey(5, serverKey(d.id)), 'accept']]) });
    expect(accepted.amountEdits).toEqual([{ key: serverKey(d.id), amountMinor: 1_050_000 }]);
    expect(accepted.fresh.map((x) => x.source)).toEqual([4]);
    const rejected = run({ decisions: new Map([[rejectKey(5, serverKey(d.id)), 'reject']]) });
    expect(rejected.amountEdits).toEqual([]);
    expect(rejected.fresh.map((x) => x.source)).toEqual([4, 5]);
    expect(rejected.onlyApp).toEqual([serverKey(d.id), serverKey(e.id)]);
  });

  it('proposes the statement moments for matched rows', () => {
    expect(run().timeEdits).toEqual([
      { key: serverKey(a.id), occurredAt: '2026-11-01T05:00:00.000Z' },
      { key: serverKey(b.id), occurredAt: '2026-11-02T07:00:00.000Z' },
    ]);
  });

  it('an undone loose match puts both sides back', () => {
    const r = run({ rejected: new Set([rejectKey(3, serverKey(b.id))]) });
    expect(r.matches.map((m) => m.source)).toEqual([2, 6]);
    expect(r.fresh.map((x) => x.source)).toEqual([3, 4]);
    expect(r.onlyApp).toEqual([serverKey(b.id), serverKey(e.id)]);
  });

  it('a narrower window leaves the far row unmatched', () => {
    const r = run({ window: 0 });
    expect(r.fresh.map((x) => x.source)).toEqual([3, 4]);
  });
});

describe('the days the statement covers', () => {
  // A statement of 3–7 December over the whole month: the app's rows before and after those days
  // are not "only in the app" (the statement says nothing of them), but may still match across the edge.
  const december = parseStatement(
    [
      ['Sana', 'Vaqt', 'Summa', 'Qoldiq', 'Izoh'],
      ['03.12.2026', '10:00', '-33000', '967000', 'Bozor'],
      ['05.12.2026', '12:00', '-20000', '947000', 'Dorixona'],
      ['07.12.2026', '18:00', '-77000', '870000', 'Kafe'],
    ],
    { headerRow: 0, mapping: ['date', 'time', 'amount', 'balance', 'note'], dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map() },
    { currency: 'UZS', timezone: TZ, now: new Date('2026-12-20T09:00:00Z') },
  );
  const early = tx({ type: 'expense', accountId: 2, amountMinor: 1_500_000, occurredAt: '2026-12-01T05:00:00Z' }); // before, unmatched
  const bozor = tx({ type: 'expense', accountId: 2, amountMinor: 3_300_000, occurredAt: '2026-12-02T05:00:00Z' }); // the 3rd's, a day early
  const dori = tx({ type: 'expense', accountId: 2, amountMinor: 2_000_000, occurredAt: '2026-12-05T07:00:00Z' }); // exact
  const inside = tx({ type: 'expense', accountId: 2, amountMinor: 900_000, occurredAt: '2026-12-06T06:00:00Z' }); // inside, unmatched
  const kafe = tx({ type: 'expense', accountId: 2, amountMinor: 7_700_000, occurredAt: '2026-12-09T08:00:00Z' }); // the 7th's, two days late
  const after = tx({ type: 'expense', accountId: 2, amountMinor: 400_000, occurredAt: '2026-12-08T08:00:00Z' }); // after, unmatched
  const late = tx({ type: 'expense', accountId: 2, amountMinor: 500_000, occurredAt: '2026-12-12T08:00:00Z' }); // beyond any window
  const adjIn = tx({ type: 'adjustment', accountId: 2, amountMinor: 100, categoryId: null, occurredAt: '2026-12-04T10:00:00Z' });
  const adjOut = tx({ type: 'adjustment', accountId: 2, amountMinor: 100, categoryId: null, occurredAt: '2026-12-20T05:00:00Z' });
  const decRows = gridRows(loaded([early, bozor, dori, inside, kafe, after, late, adjIn, adjOut]));
  const runDec = (patch: Partial<ReviewInput> = {}) =>
    review({ parsed: december, period: { from: '2026-12-01', to: '2026-12-31' }, rows: decRows, accountId: 2, window: 3, rejected: new Set(), decisions: new Map(), filled: new Set(), fillNote: 'Yoʻq amal', timezone: TZ, myMemberId: ME, ...patch });

  it('takes "only in the app" and the adjustments from the covered days alone', () => {
    const r = runDec();
    expect(r.covered).toEqual({ from: '2026-12-03', to: '2026-12-07' });
    expect(r.onlyApp).toEqual([serverKey(inside.id)]);
    expect(r.adjustments).toEqual([serverKey(adjIn.id)]);
    expect(r.ledgerCount).toBe(2);
  });

  it('still matches across both edges of the covered days, within the window', () => {
    const r = runDec();
    expect(r.matches.map((m) => [m.source, m.keys, m.pass])).toEqual([
      [1, [serverKey(bozor.id)], 2],
      [2, [serverKey(dori.id)], 1],
      [3, [serverKey(kafe.id)], 2],
    ]);
    expect(r.fresh).toEqual([]);
    expect(r.differs).toEqual([]);
  });

  it('with a narrower window the rows across the edge match nothing and are not "only in the app" either', () => {
    const r = runDec({ window: 1 });
    expect(r.matches.map((m) => m.source)).toEqual([1, 2]);
    expect(r.fresh.map((x) => x.source)).toEqual([3]);
    expect(r.onlyApp).toEqual([serverKey(inside.id)]);
    const same = runDec({ window: 0 });
    expect(same.matches.map((m) => m.source)).toEqual([2]);
    expect(same.fresh.map((x) => x.source)).toEqual([1, 3]);
    expect(same.onlyApp).toEqual([serverKey(inside.id)]);
  });

  it('an undone match across the edge leaves the app row out of "only in the app"', () => {
    const r = runDec({ rejected: new Set([rejectKey(3, serverKey(kafe.id))]) });
    expect(r.fresh.map((x) => x.source)).toEqual([3]);
    expect(r.onlyApp).toEqual([serverKey(inside.id)]);
  });

  it('covers nothing when no statement row is in the period', () => {
    const r = runDec({ period: { from: '2026-11-01', to: '2026-11-30' } });
    expect(r.covered).toBeNull();
    expect(r.onlyApp).toEqual([]);
    expect(r.adjustments).toEqual([]);
  });
});

describe('a transfer added from a statement, still in the draft', () => {
  // The card's statement (account 2) sends 150 000 to the cash account (1) on 3 November; the cash
  // account's own statement shows it arriving the next morning.
  const read = (row: string[]) =>
    parseStatement(
      [['Sana', 'Vaqt', 'Summa', 'Izoh'], row],
      { headerRow: 0, mapping: ['date', 'time', 'amount', 'note'], dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map() },
      { currency: 'UZS', timezone: TZ, now: NOW },
    );
  const cardStatement = read(['03.11.2026', '21:40', '-150000', 'P2P Naqd']);
  const cashStatement = read(['04.11.2026', '08:15', '150000', 'Karta']);
  const november = { from: '2026-11-01', to: '2026-11-30' };
  const reviewOf = (parsed: typeof cardStatement, accountId: number, rows: ReturnType<typeof gridRows>) =>
    review({ parsed, period: november, rows, accountId, window: 3, rejected: new Set(), decisions: new Map(), filled: new Set(), fillNote: 'Yoʻq amal', timezone: TZ, myMemberId: ME });

  // The row as the dialog adds it: planned as a transfer to the cash account and put into the draft.
  const before = reviewOf(cardStatement, 2, gridRows(loaded([])));
  const plan = planNewRow(before.fresh[0]!, {
    account: accounts.find((a) => a.id === 2)!,
    myMemberId: ME,
    isMember: () => true,
    index: buildCategoryIndex([], (id) => categories.find((c) => c.id === id)),
    category: (id) => categories.find((c) => c.id === id),
    accountOf: (id) => accounts.find((a) => a.id === id),
    rowPicks: new Map([[before.fresh[0]!.source, transferTarget(1)]]),
    notePicks: new Map(),
    defaults: { expense: null, income: null },
  });
  const state = apply(loaded([]), buildAddRows(loaded([]), [{ values: plan.values, clientId: 't1' }], 'paste'));
  const rows = gridRows(state);

  it('counts as present on the same statement: running the tool again adds nothing twice', () => {
    expect(before.fresh).toHaveLength(1);
    expect(plan.values).toMatchObject({ type: 'transfer', accountId: 2, toAccountId: 1 });
    const again = reviewOf(cardStatement, 2, rows);
    expect(again.matches).toEqual([{ source: 1, keys: [newKey('t1')], pass: 1, days: 0 }]);
    expect(again.fresh).toEqual([]);
    expect(again.onlyApp).toEqual([]);
  });

  it('is matched on the other account’s statement too (money in there, within the window)', () => {
    const other = reviewOf(cashStatement, 1, rows);
    expect(other.matches).toEqual([{ source: 1, keys: [newKey('t1')], pass: 2, days: -1 }]);
    expect(other.fresh).toEqual([]);
    expect(other.onlyApp).toEqual([]);
  });
});

describe('review: breaks of the balance chain', () => {
  // −30 000 is missing before the fifth row; the bank held 7 000 at the second row and let it go at the fourth.
  const sheet = [
    ['Sana', 'Vaqt', 'Summa', 'Qoldiq', 'Izoh'],
    ['02.11.2026', '10:00', '-1000', '99000', 'Non'],
    ['03.11.2026', '10:00', '-1000', '91000', 'Sut'],
    ['03.11.2026', '15:00', '-1000', '90000', 'Tuz'],
    ['04.11.2026', '10:00', '-1000', '96000', 'Choy'],
    ['06.11.2026', '10:00', '-1000', '65000', 'Guruch'],
    ['07.11.2026', '10:00', '-1000', '64000', 'Yogʻ'],
    ['01.12.2026', '10:00', '-1000', '63000', 'Un'],
  ];
  const parsed = parseStatement(
    sheet,
    { headerRow: 0, mapping: ['date', 'time', 'amount', 'balance', 'note'], dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map() },
    { currency: 'UZS', timezone: TZ, now: new Date('2026-12-20T09:00:00Z') },
  );
  const at = (rows: Parameters<typeof loaded>[0], patch: Partial<ReviewInput> = {}) =>
    review({ parsed, period: { from: '2026-11-01', to: '2026-11-30' }, rows: gridRows(loaded(rows)), accountId: 2, window: 3, rejected: new Set(), decisions: new Map(), filled: new Set(), fillNote: 'Yoʻq amal', timezone: TZ, myMemberId: ME, ...patch });
  const missing = (occurredAt: string) => tx({ type: 'expense', accountId: 2, amountMinor: 3_000_000, note: 'Bozor', occurredAt });

  it('tells a missing operation from a balance that was off for a while', () => {
    const r = at([]);
    expect(r.breaks.map((b) => [b.source, b.state, b.diff, b.fillable, b.other])).toEqual([
      [2, 'returns', -700_000n, false, 4],
      [4, 'returns', 700_000n, false, 2],
      [5, 'open', -3_000_000n, true, undefined],
    ]);
    expect(r.breaksOutside).toBe(0);
    expect(r.fresh.map((x) => x.source)).toEqual([1, 2, 3, 4, 5, 6]);
    // The balances stated while it was off are not the ledger's, and the chain tells by how much.
    expect([...r.outOfTime]).toEqual([2, 3]);
    expect(r.chain.pairs).toEqual([{ first: 2, second: 4, diff: -700_000n }]);
  });

  it('puts a new row in place of a break the user asked about, and the chain holds through it', () => {
    const r = at([], { filled: new Set([5]) });
    expect(r.breaks.at(-1)).toMatchObject({ source: 5, state: 'filled' });
    expect(r.fresh.map((x) => x.source)).toEqual([1, 2, 3, 4, -6, 5, 6]);
    expect(r.inPeriod.map((x) => x.source)).toEqual([1, 2, 3, 4, -6, 5, 6]);
    expect(r.fresh[4]).toMatchObject({ delta: -3_000_000n, balance: null, note: 'Yoʻq amal', day: '2026-11-06', at: Date.parse('2026-11-06T04:59:59Z') });
    expect(r.chain.breaks.map((b) => b.source)).toEqual([2, 4]);
    expect(r.chain.after.get(-6)).toBe(6_600_000n);
    // The statement's days and its other rows are what they were.
    expect(r.span).toEqual({ from: '2026-11-02', to: '2026-12-01' });
    expect(r.outside).toEqual([{ month: '2026-12', count: 1 }]);
  });

  it('puts none for a break outside the period or one that another undoes', () => {
    const r = at([], { filled: new Set([2, 4, 5]), period: { from: '2026-11-01', to: '2026-11-05' } });
    expect(r.live.every((x) => x.source > 0)).toBe(true);
    expect(r.breaks.map((b) => b.source)).toEqual([2, 4]);
    expect(r.breaksOutside).toBe(1);
  });

  it('finds the missing operation in the app by itself, and does not offer it again', () => {
    const bozor = missing('2026-11-05T09:00:00Z');
    const r = at([bozor]);
    expect(r.breaks.at(-1)).toMatchObject({ source: 5, state: 'app' });
    expect(r.matches).toEqual([{ source: -6, keys: [serverKey(bozor.id)], pass: 2, days: -1 }]);
    expect(r.onlyApp).toEqual([]);
    expect(r.fresh.map((x) => x.source)).toEqual([1, 2, 3, 4, 5, 6]);
    // Between the same two rows already: its time stays the user's.
    expect(r.timeEdits).toEqual([]);
    // Asked for as well: still one operation.
    expect(at([bozor], { filled: new Set([5]) }).fresh.map((x) => x.source)).toEqual([1, 2, 3, 4, 5, 6]);
  });

  it('moves such an operation when it stands on the wrong side of a row, and lets the match go', () => {
    const late = missing('2026-11-06T09:00:00Z');
    expect(at([late]).timeEdits).toEqual([{ key: serverKey(late.id), occurredAt: '2026-11-06T04:59:59.000Z' }]);
    const other = missing('2026-11-05T09:00:00Z');
    const r = at([other], { rejected: new Set([rejectKey(-6, serverKey(other.id))]) });
    expect(r.breaks.at(-1)).toMatchObject({ state: 'open' });
    expect(r.onlyApp).toEqual([serverKey(other.id)]);
  });

  it('gives an operation of the app to a statement row before a missing one', () => {
    // A row of the statement for the same amount, a day away from the app's; the missing one is nearer.
    const twin = parseStatement(
      [...sheet.slice(0, 7), ['08.11.2026', '10:00', '-30000', '34000', 'Bozor']],
      { headerRow: 0, mapping: ['date', 'time', 'amount', 'balance', 'note'], dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map() },
      { currency: 'UZS', timezone: TZ, now: new Date('2026-12-20T09:00:00Z') },
    );
    const r = at([missing('2026-11-06T04:00:00Z')], { parsed: twin });
    expect(r.matches.map((m) => m.source)).toEqual([7]);
    expect(r.breaks.at(-1)).toMatchObject({ source: 5, state: 'open' });
  });

  it('offers no row that would fall outside the covered days, or one too large to be written', () => {
    const one = (rows: string[][]) =>
      parseStatement(
        [sheet[0]!, ...rows],
        { headerRow: 0, mapping: ['date', 'time', 'amount', 'balance', 'note'], dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map() },
        { currency: 'UZS', timezone: TZ, now: new Date('2026-12-20T09:00:00Z') },
      );
    // The period opens with the row that does not follow, at midnight: the missing one is a day earlier.
    const midnight = one([
      ['30.10.2026', '10:00', '-1000', '99000', 'Non'],
      ['01.11.2026', '00:00', '-1000', '68000', 'Sut'],
      ['02.11.2026', '10:00', '-1000', '67000', 'Tuz'],
    ]);
    const edge = at([], { parsed: midnight, filled: new Set([2]) });
    expect(edge.breaks).toMatchObject([{ source: 2, state: 'open', fillable: false }]);
    expect(edge.inPeriod.map((x) => x.source)).toEqual([2, 3]);
    // A balance read wrong by a few digits: 100 000 000 001 000 is no amount of an operation.
    const huge = one([
      ['02.11.2026', '10:00', '-1000', '99000', 'Non'],
      ['03.11.2026', '10:00', '-1000', '100000000099000', 'Sut'],
      ['04.11.2026', '10:00', '-1000', '100000000098000', 'Tuz'],
    ]);
    const r = at([], { parsed: huge, filled: new Set([2]) });
    expect(r.breaks).toMatchObject([{ source: 2, state: 'open', diff: 10_000_000_000_100_000n, fillable: false }]);
    expect(r.live.every((x) => x.source > 0)).toBe(true);
  });
});
