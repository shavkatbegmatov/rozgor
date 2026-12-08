import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Account, AccountStatement, Transaction } from '../../../api/types';
import { createMockFetch } from '../../../api/mock';
import { buildAdd, buildSet, buildToggleDelete, type DraftState } from '../model/draft';
import { apply, gridRows, loaded, rulesContext, tx } from '../model/testkit';
import { accountDelta } from '../model/marks';
import { adjustmentTarget, checkCheckpoints, reconcile } from './reconcile';

const NOW = new Date('2026-11-15T07:00:00Z');

describe('accountDelta against the mock ledger', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'], now: NOW });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('every seeded row moves every account exactly as the statement says, and the running balance matches', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true });
    const get = async <T,>(path: string) => (await (await fetch(new Request(`http://app.test${path}`))).json()) as T;
    const me = await get<{ households: { id: number }[] }>('/api/v1/me');
    const base = `/api/v1/households/${me.households[0]!.id}`;
    const txs: Transaction[] = [];
    let cursor: string | null = null;
    do {
      const page: { items: Transaction[]; nextCursor?: string | null } = await get(`${base}/transactions?limit=100${cursor ? `&cursor=${cursor}` : ''}`);
      txs.push(...page.items);
      cursor = page.nextCursor ?? null;
    } while (cursor);
    const accounts = (await get<{ items: Account[] }>(`${base}/accounts`)).items;
    const from = new Date(Math.min(...txs.map((t) => Date.parse(t.occurredAt))) - 86_400_000).toISOString();
    const to = new Date(NOW.getTime() + 2 * 86_400_000).toISOString();
    const types = new Set<string>();
    let lines = 0;
    for (const account of accounts) {
      const statement = await get<AccountStatement>(`${base}/accounts/${account.id}/statement?from=${from}&to=${to}`);
      for (const line of statement.lines) {
        const row = txs.find((t) => t.id === line.transactionId)!;
        expect(accountDelta(row, account.id), `${row.type} #${row.id}`).toBe(BigInt(line.amountMinor));
        types.add(row.type);
        lines++;
      }
      // Rows the statement leaves out do not touch the account.
      for (const row of txs) if (!statement.lines.some((l) => l.transactionId === row.id)) expect(accountDelta(row, account.id)).toBe(0n);
      const rec = reconcile(gridRows(loaded(txs)), account.id, statement);
      expect(rec.draftTouches).toBe(false);
      expect(rec.unmatched).toBe(0);
      for (const line of statement.lines) expect(rec.balances.get(`t${line.transactionId}`)).toEqual({ value: BigInt(line.balanceMinor), projected: false });
      expect(account.balanceMinor).toBe(statement.closingBalanceMinor);
    }
    expect(lines).toBeGreaterThan(50);
    // The seed covers the kinds that move money.
    for (const type of ['expense', 'income', 'transfer']) expect(types.has(type)).toBe(true);
  });

  it('covers every type by the posting table', () => {
    const at = (type: Transaction['type'], extra: Partial<Transaction> = {}) => tx({ type, amountMinor: 500, accountId: 1, ...extra });
    expect(accountDelta(at('expense'), 1)).toBe(-500n);
    expect(accountDelta(at('income'), 1)).toBe(500n);
    expect(accountDelta(at('opening', { amountMinor: -70 }), 1)).toBe(-70n);
    expect(accountDelta(at('adjustment', { amountMinor: 70 }), 1)).toBe(70n);
    expect(accountDelta(at('debt_out'), 1)).toBe(-500n);
    expect(accountDelta(at('debt_in'), 1)).toBe(500n);
    expect(accountDelta(at('debt_charge', { accountId: null }), 1)).toBe(0n);
    expect(accountDelta(at('debt_opening', { accountId: null }), 1)).toBe(0n);
    const cross = at('transfer', { toAccountId: 3, toAmountMinor: 4, toCurrency: 'USD' });
    expect([accountDelta(cross, 1), accountDelta(cross, 3), accountDelta(cross, 2)]).toEqual([-500n, 4n, 0n]);
  });
});

/** A statement as the server would write it for the saved rows. */
function statementOf(state: DraftState, accountId: number, opening = 1_000_000) {
  let balance = BigInt(opening);
  const lines = [...state.server.values()]
    .filter((t) => accountDelta(t, accountId) !== 0n)
    .sort((a, b) => Date.parse(a.occurredAt) - Date.parse(b.occurredAt) || a.id - b.id)
    .map((t) => {
      balance += accountDelta(t, accountId);
      return { transactionId: t.id, occurredAt: t.occurredAt, amountMinor: Number(accountDelta(t, accountId)), balanceMinor: Number(balance) };
    });
  return { openingBalanceMinor: opening, closingBalanceMinor: Number(balance), lines };
}

describe('reconcile with a draft', () => {
  const a = tx({ type: 'expense', amountMinor: 100_000, accountId: 1, occurredAt: '2026-11-10T05:00:00Z' });
  const b = tx({ type: 'income', amountMinor: 300_000, accountId: 1, categoryId: 20, occurredAt: '2026-11-11T05:00:00Z' });
  const c = tx({ type: 'transfer', amountMinor: 50_000, accountId: 2, toAccountId: 1, toAmountMinor: 50_000, toCurrency: 'UZS', occurredAt: '2026-11-12T05:00:00Z' });
  const d = tx({ type: 'expense', amountMinor: 20_000, accountId: 2, occurredAt: '2026-11-12T06:00:00Z' });
  const base = loaded([d, c, b, a]);
  const statement = statementOf(base, 1);

  it('without a change in this account: the server’s values, in statement order', () => {
    const state = apply(base, buildSet(base, [`t${d.id}`], 'amount', 25_000, rulesContext())); // another account
    const rec = reconcile(gridRows(state), 1, statement);
    expect(rec.order).toEqual([`t${a.id}`, `t${b.id}`, `t${c.id}`]);
    expect(rec.draftTouches).toBe(false);
    expect([...rec.balances.values()].map((x) => [x.value, x.projected])).toEqual([
      [900_000n, false],
      [1_200_000n, false],
      [1_250_000n, false],
    ]);
  });

  it('projects the column from the draft; unchanged values stay the server’s', () => {
    let state = apply(base, buildSet(base, [`t${b.id}`], 'amount', 350_000, rulesContext()));
    state = apply(state, buildAdd(state, { type: 'expense', amountMinor: 10_000, accountId: 1, categoryId: 10, occurredAt: '2026-11-13T05:00:00Z', memberId: 1, note: '' }, 'z'));
    const rec = reconcile(gridRows(state), 1, statement);
    expect(rec.draftTouches).toBe(true);
    expect(rec.order).toEqual([`t${a.id}`, `t${b.id}`, `t${c.id}`, 'nz']);
    expect([...rec.order].map((k) => rec.balances.get(k))).toEqual([
      { value: 900_000n, projected: false },
      { value: 1_250_000n, projected: true },
      { value: 1_300_000n, projected: true },
      { value: 1_290_000n, projected: true },
    ]);
    expect(rec.projectedClosing).toBe(1_290_000n);
    // Deleting the transfer takes its effect out (its row stays in the list, struck through). Its
    // balance happens to equal the server's: shown as it is.
    state = apply(state, buildToggleDelete(state, [`t${c.id}`], rulesContext()));
    const after = reconcile(gridRows(state), 1, statement);
    expect([after.balances.get(`t${c.id}`), after.balances.get('nz')]).toEqual([
      { value: 1_250_000n, projected: false },
      { value: 1_240_000n, projected: true },
    ]);
  });

  it('a statement older than the saved rows (just after a save) is projected until it is read again', () => {
    // Saved and re-read: b is now 350 000 and a new expense exists, but the statement is the old one.
    const e = tx({ type: 'expense', amountMinor: 10_000, accountId: 1, occurredAt: '2026-11-13T05:00:00Z' });
    const saved = loaded([d, c, { ...b, amountMinor: 350_000 }, a, e]);
    const rec = reconcile(gridRows(saved), 1, statement);
    expect(rec.draftTouches).toBe(false);
    expect(rec.stale).toBe(true);
    expect(rec.unmatched).toBe(0);
    expect(rec.order).toEqual([`t${a.id}`, `t${b.id}`, `t${c.id}`, `t${e.id}`]);
    expect(rec.order.map((k) => rec.balances.get(k))).toEqual([
      { value: 900_000n, projected: false },
      { value: 1_250_000n, projected: true },
      { value: 1_300_000n, projected: true },
      { value: 1_290_000n, projected: true },
    ]);
    expect(rec.projectedClosing).toBe(1_290_000n);
    // A row the statement still lists was deleted: the list is out of date too.
    const deleted = reconcile(gridRows(loaded([d, c, b])), 1, statement);
    expect([deleted.stale, deleted.unmatched, deleted.projectedClosing]).toEqual([true, 1, 1_350_000n]);
    // Read again: nothing is projected any more.
    const fresh = reconcile(gridRows(saved), 1, statementOf(saved, 1));
    expect([fresh.stale, fresh.unmatched, fresh.projectedClosing]).toEqual([false, 0, null]);
    expect([...fresh.balances.values()].every((x) => !x.projected)).toBe(true);
  });

  it('checkpoints: the difference at each, the first interval where it changes, and hints', () => {
    const rows = gridRows(base);
    const rec = reconcile(rows, 1, statement);
    // The bank agrees after a, then is 300 000 lower after c: b was maybe never received — or entered as income twice.
    const checks = new Map([
      [`t${a.id}`, 900_000n],
      [`t${c.id}`, 950_000n],
    ]);
    const { results, first } = checkCheckpoints(rec, rows, checks);
    expect(results.map((r) => r.diff)).toEqual([0n, -300_000n]);
    expect(first).toEqual({ after: `t${a.id}`, upTo: `t${c.id}`, amount: -300_000n, keys: [`t${b.id}`, `t${c.id}`], hints: [{ key: `t${b.id}`, kind: 'equal' }] });
    // Half of it: the wrong direction.
    const half = checkCheckpoints(rec, rows, new Map([[`t${a.id}`, 1_100_000n]])).first!;
    expect(half).toMatchObject({ after: null, amount: 200_000n, hints: [{ key: `t${a.id}`, kind: 'half' }] });
    expect(checkCheckpoints(rec, rows, new Map([[`t${c.id}`, 1_250_000n]])).first).toBeNull();
    expect(adjustmentTarget(1_250_000, results)).toBe(950_000n);
    expect(adjustmentTarget(1_250_000, [])).toBeNull();
  });
});
