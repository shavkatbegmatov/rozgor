import { describe, expect, it } from 'vitest';
import type { StatementRule } from '../../../../api/types';
import { buildAddRows, draftReducer, type DraftState, type ServerEntry } from '../../model/draft';
import { compileOps } from '../../model/ops';
import { newRowIssue } from '../../model/rules';
import { accounts, categories, ME, rulesContext, loaded, apply, tx } from '../../model/testkit';
import { serverKey } from '../../model/types';
import { fillSource } from './fills';
import { buildStatementEdits, memberFor, notePickKey, planNewRow, type NewRowOptions } from './plan';
import type { LiveRow } from './rows';
import { buildRuleIndex } from './rules';
import { buildCategoryIndex } from './suggest';
import { categoryTarget as cat, transferTarget as move } from './targets';

const category = (id: number | null | undefined) => categories.find((c) => c.id === id);
const accountOf = (id: number | null | undefined) => accounts.find((a) => a.id === id);
const index = buildCategoryIndex([tx({ type: 'expense', note: 'Korzinka 5', categoryId: 11 })], category);

function live(source: number, delta: bigint, note: string): LiveRow {
  return { source, text: {}, day: '2026-11-03', time: '09:00', at: Date.parse('2026-11-03T04:00:00Z'), delta, balance: null, note, errors: {}, excluded: false, flipped: false };
}

// The statement is of the card (account 2, UZS): Naqd (1) is the one account a row may be a transfer
// with — Dollar (3) is in another currency, Eski karta (4) is archived.
function options(patch: Partial<NewRowOptions> = {}): NewRowOptions {
  return {
    account: { id: 2, ownerMemberId: null, currency: 'UZS' },
    myMemberId: ME,
    isMember: (id) => id === 1 || id === 2,
    index,
    category,
    accountOf,
    rowPicks: new Map(),
    notePicks: new Map(),
    defaults: { expense: 12, income: 20 },
    ...patch,
  };
}

describe('planNewRow', () => {
  it('an expense from money out, category from history', () => {
    expect(planNewRow(live(4, -1_500_000n, 'Korzinka 9'), options())).toEqual({
      source: 4,
      kind: 'expense',
      from: 'history',
      target: cat(11),
      values: { type: 'expense', amountMinor: 1_500_000, accountId: 2, occurredAt: '2026-11-03T04:00:00.000Z', memberId: ME, note: 'Korzinka 9', categoryId: 11 },
    });
  });

  it('an income from money in, the default category', () => {
    expect(planNewRow(live(5, 700n, 'Qaytim'), options())).toMatchObject({ kind: 'income', from: 'default', target: cat(20), values: { type: 'income', amountMinor: 700, categoryId: 20 } });
  });

  it('a row pick beats a note pick, which beats history', () => {
    expect(planNewRow(live(4, -1n, 'Korzinka'), options({ notePicks: new Map([[notePickKey('expense', 'korzinka'), cat(12)]]) }))).toMatchObject({ from: 'note', values: { categoryId: 12 } });
    expect(planNewRow(live(4, -1n, 'Korzinka'), options({ rowPicks: new Map([[4, cat(10)]]), notePicks: new Map([[notePickKey('expense', 'korzinka'), cat(12)]]) }))).toMatchObject({
      from: 'row',
      values: { categoryId: 10 },
    });
  });

  it('never a category that cannot be chosen; none at all leaves the row not ready', () => {
    const plan = planNewRow(live(4, -1n, 'Boshqa'), options({ rowPicks: new Map([[4, cat(13)]]), defaults: { expense: null, income: null } }));
    expect(plan.from).toBeNull();
    expect(plan.target).toBeNull();
    expect(plan.values.categoryId).toBeUndefined();
  });

  it('writes for the account owner while a member', () => {
    expect(memberFor({ ownerMemberId: 2 }, ME, () => true)).toBe(2);
    expect(memberFor({ ownerMemberId: 9 }, ME, () => false)).toBe(ME);
    expect(memberFor({ ownerMemberId: null }, ME, () => true)).toBe(ME);
  });
});

describe('planNewRow: a transfer', () => {
  it('money out goes from the account to the one picked; money in comes from it — no category, no received amount', () => {
    const out = planNewRow(live(4, -1_500_000n, 'P2P Naqd'), options({ rowPicks: new Map([[4, move(1)]]) }));
    expect(out).toEqual({
      source: 4,
      kind: 'expense',
      from: 'row',
      target: move(1),
      values: { type: 'transfer', amountMinor: 1_500_000, accountId: 2, toAccountId: 1, occurredAt: '2026-11-03T04:00:00.000Z', memberId: ME, note: 'P2P Naqd' },
    });
    const into = planNewRow(live(5, 700n, 'P2P Naqd'), options({ notePicks: new Map([[notePickKey('income', 'P2P Naqd'), move(1)]]) }));
    expect(into).toEqual({
      source: 5,
      kind: 'income',
      from: 'note',
      target: move(1),
      values: { type: 'transfer', amountMinor: 700, accountId: 1, toAccountId: 2, occurredAt: '2026-11-03T04:00:00.000Z', memberId: ME, note: 'P2P Naqd' },
    });
    // Complete as the workbench judges a new row: a same-currency transfer needs no received amount.
    for (const plan of [out, into]) expect(newRowIssue(plan.values, rulesContext())).toBeNull();
  });

  it('a row pick overrides a note pick both ways: an exception goes back to a category', () => {
    const notes = new Map([[notePickKey('expense', 'Click'), move(1)]]);
    expect(planNewRow(live(4, -1n, 'Click'), options({ notePicks: notes }))).toMatchObject({ from: 'note', target: move(1), values: { type: 'transfer' } });
    const back = planNewRow(live(4, -1n, 'Click'), options({ notePicks: notes, rowPicks: new Map([[4, cat(12)]]) }));
    expect(back).toMatchObject({ from: 'row', target: cat(12), values: { type: 'expense', accountId: 2, categoryId: 12 } });
    expect(back.values).not.toHaveProperty('toAccountId');
  });

  it('a transfer pick gone stale falls through like a category that cannot be chosen', () => {
    // Archived, another currency, the statement's own account, unknown.
    for (const id of [4, 3, 2, 99]) {
      expect(planNewRow(live(4, -1n, 'Korzinka'), options({ rowPicks: new Map([[4, move(id)]]) }))).toMatchObject({ from: 'history', target: cat(11), values: { type: 'expense' } });
      expect(planNewRow(live(4, -1n, 'Boshqa'), options({ notePicks: new Map([[notePickKey('expense', 'Boshqa'), move(id)]]) }))).toMatchObject({ from: 'default', target: cat(12) });
    }
  });

  it('history and the defaults never make a transfer', () => {
    // Card moves with this very note are in the history: still nothing is guessed.
    const moves = buildCategoryIndex([tx({ type: 'transfer', accountId: 2, toAccountId: 1, note: 'Click P2P', categoryId: null })], category);
    const plan = planNewRow(live(4, -1n, 'Click P2P'), options({ index: moves, defaults: { expense: null, income: null } }));
    expect(plan).toMatchObject({ target: null, from: null, values: { type: 'expense', accountId: 2 } });
    expect(planNewRow(live(4, -1n, 'Click P2P'), options({ index: moves }))).toMatchObject({ from: 'default', target: cat(12), values: { type: 'expense' } });
  });

  it('goes into the draft and into the batch as it is: creates with both accounts and nothing else', () => {
    const rows = [
      planNewRow(live(4, -1_500_000n, 'P2P Naqd'), options({ rowPicks: new Map([[4, move(1)]]) })),
      planNewRow(live(5, 700n, 'P2P Naqd'), options({ rowPicks: new Map([[5, move(1)]]) })),
      planNewRow(live(6, -2_000n, 'Korzinka'), options()),
    ].map((p, i) => ({ values: p.values, clientId: `c${i}` }));
    const state = apply(loaded([]), buildAddRows(loaded([]), rows, 'paste'));
    const compiled = compileOps(state, rulesContext());
    const common = { occurredAt: '2026-11-03T04:00:00.000Z', memberId: ME };
    expect(compiled).toMatchObject({ ok: true });
    expect(compiled.ok && compiled.operations).toEqual([
      { op: 'create', transaction: { type: 'transfer', amountMinor: 1_500_000, accountId: 2, toAccountId: 1, note: 'P2P Naqd', clientId: 'c0', ...common } },
      { op: 'create', transaction: { type: 'transfer', amountMinor: 700, accountId: 1, toAccountId: 2, note: 'P2P Naqd', clientId: 'c1', ...common } },
      { op: 'create', transaction: { type: 'expense', amountMinor: 2_000, accountId: 2, categoryId: 11, note: 'Korzinka', clientId: 'c2', ...common } },
    ]);
  });
});

describe('planNewRow: a saved rule', () => {
  const lookups = { category, account: accountOf };
  const rule = (patch: Partial<StatementRule>): StatementRule => ({
    id: 1,
    kind: 'expense',
    match: 'exact',
    text: 'Click',
    accountId: null,
    categoryId: 10,
    transferAccountId: null,
    createdAt: '2026-11-01T00:00:00Z',
    updatedAt: '2026-11-01T00:00:00Z',
    ...patch,
  });
  const withRules = (rules: StatementRule[], patch: Partial<NewRowOptions> = {}) => options({ rules: buildRuleIndex(rules, { id: 2, currency: 'UZS' }, lookups), ...patch });

  it('comes after the picks and before history; carries its id', () => {
    const rules = [rule({ id: 7, text: 'Korzinka', categoryId: 10 })];
    expect(planNewRow(live(4, -1n, 'Korzinka 5'), withRules(rules))).toMatchObject({ from: 'rule', ruleId: 7, target: cat(10), values: { categoryId: 10 } });
    const note = planNewRow(live(4, -1n, 'Korzinka'), withRules(rules, { notePicks: new Map([[notePickKey('expense', 'Korzinka'), cat(12)]]) }));
    expect(note).toMatchObject({ from: 'note', target: cat(12) });
    expect(note).not.toHaveProperty('ruleId');
    expect(planNewRow(live(4, -1n, 'Korzinka'), withRules(rules, { rowPicks: new Map([[4, cat(12)]]) }))).toMatchObject({ from: 'row', target: cat(12) });
    // No rule of this direction: history as before, and no `ruleId`.
    const income = planNewRow(live(4, 1n, 'Korzinka'), withRules(rules));
    expect(income.from).toBe('default');
    expect(income).not.toHaveProperty('ruleId');
  });

  it('a row standing in for a break takes neither a rule nor history: its note is ours', () => {
    const rules = [rule({ id: 7, match: 'contains', text: 'korzin', categoryId: 10 })];
    const fill = live(fillSource(4), -1n, 'Korzinka 9');
    // The same note on a row of the bank: the rule, and without it history.
    expect(planNewRow(live(4, -1n, 'Korzinka 9'), withRules(rules))).toMatchObject({ from: 'rule', target: cat(10) });
    expect(planNewRow(live(4, -1n, 'Korzinka 9'), withRules([]))).toMatchObject({ from: 'history', target: cat(11) });
    expect(planNewRow(fill, withRules(rules))).toMatchObject({ from: 'default', target: cat(12) });
    expect(planNewRow(fill, withRules(rules, { defaults: { expense: null, income: null } }))).toMatchObject({ from: null, target: null });
    // The user's own picks reach it.
    expect(planNewRow(fill, withRules(rules, { notePicks: new Map([[notePickKey('expense', 'Korzinka'), cat(10)]]) }))).toMatchObject({ from: 'note', target: cat(10) });
    expect(planNewRow(fill, withRules(rules, { rowPicks: new Map([[fill.source, move(1)]]) }))).toMatchObject({ from: 'row', target: move(1) });
  });

  it('an unusable rule falls through to history', () => {
    // Archived category, a category of the other direction, a transfer rule of another account.
    for (const r of [rule({ text: 'Korzinka', categoryId: 13 }), rule({ text: 'Korzinka', categoryId: 20 }), rule({ text: 'Korzinka', categoryId: null, transferAccountId: 1, accountId: 5 })]) {
      expect(planNewRow(live(4, -1n, 'Korzinka'), withRules([r]))).toMatchObject({ from: 'history', target: cat(11) });
    }
  });

  it('a transfer rule makes a transfer in the statement’s direction', () => {
    const rules = [rule({ id: 3, text: 'P2P', accountId: 2, categoryId: null, transferAccountId: 1 }), rule({ id: 4, kind: 'income', text: 'P2P', accountId: 2, categoryId: null, transferAccountId: 1 })];
    expect(planNewRow(live(4, -500n, 'P2P'), withRules(rules))).toMatchObject({ from: 'rule', ruleId: 3, target: move(1), values: { type: 'transfer', accountId: 2, toAccountId: 1, amountMinor: 500 } });
    expect(planNewRow(live(5, 500n, 'P2P'), withRules(rules))).toMatchObject({ from: 'rule', ruleId: 4, target: move(1), values: { type: 'transfer', accountId: 1, toAccountId: 2, amountMinor: 500 } });
  });

  it('no rules (still loading or failed) plans as before', () => {
    expect(planNewRow(live(4, -1n, 'Korzinka 9'), options({ rules: null }))).toMatchObject({ from: 'history' });
  });

  it('attaches stated balance from bank when row.balance is present (primary or inbound transfer)', () => {
    const withBal = (source: number, delta: bigint, balance: bigint, note: string): LiveRow => ({ ...live(source, delta, note), balance });
    expect(planNewRow(withBal(4, -100_000n, 450_000n, 'Korzinka 9'), options()).values).toMatchObject({
      type: 'expense',
      statedBalanceMinor: 450_000,
      statedBalanceSource: 'bank',
    });
    expect(planNewRow(withBal(5, 250_000n, 700_000n, 'P2P Naqd'), options({ rowPicks: new Map([[5, move(1)]]) })).values).toMatchObject({
      type: 'transfer',
      accountId: 1,
      toAccountId: 2,
      toStatedBalanceMinor: 700_000,
      statedBalanceSource: 'bank',
    });
    expect(planNewRow(withBal(6, -50_000n, 650_000n, 'P2P Naqd'), options({ rowPicks: new Map([[6, move(1)]]) })).values).toMatchObject({
      type: 'transfer',
      accountId: 2,
      toAccountId: 1,
      statedBalanceMinor: 650_000,
      statedBalanceSource: 'bank',
    });
  });
});

describe('planNewRow: the bank’s order is not the order in time', () => {
  it('leaves out the stated balance of such a row only, whatever the row becomes', () => {
    const row = { ...live(4, -100_000n, 'P2P Naqd'), balance: 450_000n };
    for (const rowPicks of [new Map(), new Map([[4, move(1)]])]) {
      expect(planNewRow(row, options({ rowPicks, outOfTime: new Set([5]) })).values).toMatchObject({ statedBalanceMinor: 450_000, statedBalanceSource: 'bank' });
      const { values } = planNewRow(row, options({ rowPicks, outOfTime: new Set([4]) }));
      expect(Object.keys(values).filter((k) => /stated/i.test(k))).toEqual([]);
      expect(values).toMatchObject({ amountMinor: 100_000, accountId: 2 });
    }
  });
});

describe('buildStatementEdits', () => {
  const plain = tx({ type: 'expense', accountId: 2, occurredAt: '2026-11-03T05:00:00Z' });
  const sealed = tx({ type: 'expense', accountId: 2, secret: true, createdBy: 2 });
  const bundled = tx({ type: 'expense', accountId: 2 });
  const deleted = tx({ type: 'expense', accountId: 2 });
  const changed = tx({ type: 'expense', accountId: 2 });

  function setup(): DraftState {
    let state = loaded([plain, sealed, bundled, deleted, changed]);
    const entries = new Map(state.entries);
    const entry = (t: typeof plain, extra: Partial<ServerEntry>): ServerEntry => ({ kind: 'server', id: t.id, base: t, patch: { note: 'x' }, deleted: false, ...extra });
    entries.set(serverKey(bundled.id), entry(bundled, { bundle: 'b1' }));
    entries.set(serverKey(deleted.id), entry(deleted, { deleted: true }));
    entries.set(serverKey(changed.id), entry(changed, {}));
    state = { ...state, entries };
    // `changed` gets another note elsewhere: its draft (a note too) becomes a conflict.
    return draftReducer(state, { type: 'server', rows: [plain, sealed, bundled, deleted, { ...changed, note: 'boshqa', updatedAt: '2026-11-15T00:00:00Z' }] });
  }

  it('sets the exact moment and counts what it leaves out', () => {
    const state = setup();
    const at = '2026-11-03T04:00:07.000Z';
    const built = buildStatementEdits(state, [plain, sealed, bundled, deleted, changed].map((t) => ({ key: serverKey(t.id), occurredAt: at })), rulesContext());
    expect(built.applied).toBe(1);
    expect(built.keys).toEqual([serverKey(plain.id)]);
    expect(built.skipped).toEqual({ sealed: 1, bundled: 1, deleted: 1, conflict: 1 });
    expect(built.proposal?.kind).toBe('bulk');
    expect(built.proposal?.changes[0]).toMatchObject({ key: serverKey(plain.id), after: { patch: { occurredAt: at } } });
  });

  it('moves to a day keeping the time; sets an amount; skips what already holds', () => {
    const state = setup();
    const moved = buildStatementEdits(state, [{ key: serverKey(plain.id), day: '2026-11-04' }], rulesContext());
    expect(moved.proposal?.changes[0]).toMatchObject({ after: { patch: { occurredAt: '2026-11-04T05:00:00.000Z' } } });
    const amount = buildStatementEdits(state, [{ key: serverKey(plain.id), amountMinor: 123 }], rulesContext());
    expect(amount.proposal?.changes[0]).toMatchObject({ after: { patch: { amountMinor: 123 } } });
    expect(buildStatementEdits(state, [{ key: serverKey(plain.id), occurredAt: plain.occurredAt }], rulesContext())).toMatchObject({ proposal: null, applied: 0, skipped: {} });
  });

  it('refuses a moment more than a day ahead', () => {
    const built = buildStatementEdits(setup(), [{ key: serverKey(plain.id), occurredAt: '2026-11-25T00:00:00.000Z' }], rulesContext());
    expect(built).toMatchObject({ proposal: null, skipped: { refused: 1 } });
  });
});
