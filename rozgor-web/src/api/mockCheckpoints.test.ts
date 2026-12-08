/**
 * The mock's account checkpoints behave like the contract says: interval arithmetic, every status and
 * mark state, the errors and roles, and the batch's opening balance (the workbench tests rely on it).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FetchLike } from './client';
import { createMockFetch, type MockOptions } from './mock';
import type { components } from './schema';

type S = components['schemas'];
type Tx = S['Transaction'];

const NOW = new Date('2026-11-15T07:00:00Z');

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

async function call<T = Record<string, unknown>>(fetch: FetchLike, method: string, path: string, body?: unknown) {
  const res = await fetch(new Request(`http://app.test${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body) }));
  return { status: res.status, body: (res.status === 204 ? null : await res.json()) as T };
}

/**
 * A seeded household with a fresh account "Test" holding three movements:
 *   01.11 income +500 000, 03.11 expense −120 000, 06.11 expense −30 000.
 */
async function setup(options: MockOptions = {}) {
  const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, now: () => new Date(Date.now()), ...options });
  const me = await call<{ households: { id: number }[] }>(fetch, 'GET', '/api/v1/me');
  const base = `/api/v1/households/${me.body.households[0]!.id}`;
  const categories = (await call<{ items: S['Category'][] }>(fetch, 'GET', `${base}/categories`)).body.items.filter((c) => !c.archived && c.systemKey !== 'secret');
  const expenseCat = categories.find((c) => c.kind === 'expense')!.id;
  const incomeCat = categories.find((c) => c.kind === 'income')!.id;
  return { fetch, base, expenseCat, incomeCat };
}

async function withAccount(options: MockOptions = {}) {
  const m = await setup(options);
  const account = (await call<S['Account']>(m.fetch, 'POST', `${m.base}/accounts`, { name: 'Test', type: 'cash', currency: 'UZS' })).body;
  const add = async (type: 'income' | 'expense', amountMinor: number, occurredAt: string) =>
    (await call<Tx>(m.fetch, 'POST', `${m.base}/transactions`, { type, amountMinor, accountId: account.id, categoryId: type === 'income' ? m.incomeCat : m.expenseCat, occurredAt })).body;
  const income = await add('income', 500_000, '2026-11-01T09:00:00Z');
  const grocery = await add('expense', 120_000, '2026-11-03T09:00:00Z');
  const taxi = await add('expense', 30_000, '2026-11-06T09:00:00Z');
  const path = `${m.base}/accounts/${account.id}/checkpoints`;
  const create = (at: string, balanceMinor: number, extra: Record<string, unknown> = {}) => call<S['AccountCheckpoint']>(m.fetch, 'POST', path, { at, balanceMinor, ...extra });
  const list = async () => (await call<{ items: S['AccountCheckpoint'][] }>(m.fetch, 'GET', path)).body.items;
  const one = async (id: number) => (await call<S['AccountCheckpointDetail']>(m.fetch, 'GET', `${path}/${id}`)).body;
  const reconcile = (id: number) => call<S['AccountCheckpoint']>(m.fetch, 'POST', `${path}/${id}/reconcile`);
  const tx = async (id: number) => (await call<Tx>(m.fetch, 'GET', `${m.base}/transactions/${id}`)).body;
  const patchTx = (id: number, patch: Record<string, unknown>) => call<Tx>(m.fetch, 'PATCH', `${m.base}/transactions/${id}`, patch);
  const accountNow = async () => (await call<{ items: S['Account'][] }>(m.fetch, 'GET', `${m.base}/accounts`)).body.items.find((a) => a.id === account.id)!;
  return { ...m, account, add, income, grocery, taxi, path, create, list, one, reconcile, tx, patchTx, accountNow };
}

describe('account checkpoints (mock)', () => {
  it('states the interval arithmetic and the whole-history difference', async () => {
    const m = await withAccount();
    const a = await m.create('2026-11-05T00:00:00Z', 380_000);
    expect(a.status).toBe(201);
    expect(a.body).toMatchObject({
      status: 'balanced',
      reconciledAt: null,
      ledgerBalanceMinor: 380_000,
      diffMinor: 0,
      interval: { from: null, count: 2, inMinor: 500_000, outMinor: -120_000, ledgerDeltaMinor: 380_000, statedDeltaMinor: 380_000, diffMinor: 0, marks: { ok: 0, unmarked: 2 } },
    });
    const b = await m.create('2026-11-08T00:00:00Z', 340_000, { note: '  bank  ' });
    expect(b.body).toMatchObject({
      note: 'bank',
      status: 'open',
      ledgerBalanceMinor: 350_000,
      diffMinor: 10_000,
      interval: { from: '2026-11-05T00:00:00.000Z', count: 1, inMinor: 0, outMinor: -30_000, ledgerDeltaMinor: -30_000, statedDeltaMinor: -40_000, diffMinor: 10_000 },
    });
    // Ascending by time; a row exactly at a checkpoint's instant belongs to the next interval.
    await m.add('expense', 1_000, '2026-11-05T00:00:00Z');
    expect((await m.list()).map((c) => [c.id, c.interval.count])).toEqual([
      [a.body.id, 2],
      [b.body.id, 2],
    ]);
  });

  it('reconciles a balanced interval and marks its rows; refuses one that does not add up', async () => {
    const m = await withAccount();
    const a = (await m.create('2026-11-05T00:00:00Z', 380_000)).body;
    const b = (await m.create('2026-11-08T00:00:00Z', 340_000)).body;
    const done = await m.reconcile(a.id);
    expect(done).toMatchObject({ status: 200, body: { status: 'reconciled', reconciledBy: expect.any(Number) as number, interval: { marks: { ok: 2, unmarked: 0 } } } });
    expect(done.body.reconciledAt).not.toBeNull();
    expect((await m.tx(m.grocery.id)).reconciled).toEqual([{ accountId: m.account.id, checkpointId: a.id, state: 'ok', amountMinor: -120_000, occurredAt: m.grocery.occurredAt }]);
    expect((await m.tx(m.taxi.id)).reconciled).toEqual([]);
    expect((await m.accountNow()).reconciledUntil).toBe(a.at);

    const refused = await m.reconcile(b.id);
    expect(refused).toMatchObject({ status: 409, body: { error: { code: 'balance_mismatch', details: { ledgerDeltaMinor: -30_000, statedDeltaMinor: -40_000, diffMinor: 10_000 } } } });
    expect((await m.one(b.id)).reconciledAt).toBeNull();
  });

  it('derives every mark state: changed, back to ok, moved, deleted, unmarked', async () => {
    const m = await withAccount();
    const a = (await m.create('2026-11-05T00:00:00Z', 380_000)).body;
    await m.reconcile(a.id);

    // An amount change: the mark is changed, the checkpoint broken, the change listed.
    await m.patchTx(m.grocery.id, { amountMinor: 125_000 });
    expect((await m.tx(m.grocery.id)).reconciled[0]!.state).toBe('changed');
    let d = await m.one(a.id);
    expect(d).toMatchObject({ status: 'broken', interval: { diffMinor: -5_000, marks: { ok: 1, changed: 1 } } });
    expect(d.changes).toEqual([
      { state: 'changed', transactionId: m.grocery.id, confirmedAmountMinor: -120_000, confirmedOccurredAt: m.grocery.occurredAt, currentAmountMinor: -125_000, currentOccurredAt: m.grocery.occurredAt },
    ]);
    // Edited back: ok again, and reconciled again with nothing to do.
    await m.patchTx(m.grocery.id, { amountMinor: 120_000 });
    expect((await m.tx(m.grocery.id)).reconciled[0]!.state).toBe('ok');
    expect((await m.one(a.id)).status).toBe('reconciled');
    // A category change is not a change of the account's effect.
    await m.patchTx(m.grocery.id, { note: 'bozor' });
    expect((await m.one(a.id)).status).toBe('reconciled');

    // Moved across the checkpoint: same effect, another interval.
    const b = (await m.create('2026-11-10T00:00:00Z', 350_000)).body;
    await m.patchTx(m.grocery.id, { occurredAt: '2026-11-06T12:00:00Z' });
    expect((await m.tx(m.grocery.id)).reconciled[0]!.state).toBe('moved');
    d = await m.one(a.id);
    expect(d).toMatchObject({ status: 'broken', interval: { marks: { ok: 1, moved: 0 } } });
    // A moved row counts in the interval it is in now.
    expect((await m.one(b.id)).interval.marks).toMatchObject({ moved: 1, unmarked: 1 });
    await m.patchTx(m.grocery.id, { occurredAt: m.grocery.occurredAt });
    expect((await m.one(a.id)).status).toBe('reconciled');
    // Past the account's last checkpoint no checkpoint covers it: moved too.
    await m.patchTx(m.grocery.id, { occurredAt: '2026-11-12T09:00:00Z' });
    expect((await m.tx(m.grocery.id)).reconciled[0]!.state).toBe('moved');
    await m.patchTx(m.grocery.id, { occurredAt: m.grocery.occurredAt });
    await call(m.fetch, 'DELETE', `${m.path}/${b.id}`);

    // Deleted: a tombstone in the interval of its marked time.
    expect((await call(m.fetch, 'DELETE', `${m.base}/transactions/${m.grocery.id}`)).status).toBe(204);
    d = await m.one(a.id);
    expect(d).toMatchObject({ status: 'broken', interval: { count: 1, marks: { ok: 1, deleted: 1 } } });
    expect(d.changes).toEqual([{ state: 'deleted', transactionId: null, confirmedAmountMinor: -120_000, confirmedOccurredAt: m.grocery.occurredAt, currentAmountMinor: null, currentOccurredAt: null }]);

    // Reconciling again (after stating the balance anew) drops the tombstone.
    await call(m.fetch, 'PATCH', `${m.path}/${a.id}`, { balanceMinor: 500_000 });
    expect((await m.reconcile(a.id)).body).toMatchObject({ status: 'reconciled', interval: { marks: { ok: 1, deleted: 0 } } });

    // A new row in a reconciled interval: unmarked.
    const late = await m.add('expense', 7_000, '2026-11-02T10:00:00Z');
    expect(late.reconciled).toEqual([]);
    d = await m.one(a.id);
    expect(d).toMatchObject({ status: 'broken', interval: { marks: { unmarked: 1 } }, unmarkedTransactionIds: [late.id], unmarkedTruncated: false });
  });

  it('moves marks under a finer checkpoint without any edit, and re-homes them on reconciling it', async () => {
    const m = await withAccount();
    const a = (await m.create('2026-11-08T00:00:00Z', 350_000)).body;
    await m.reconcile(a.id);
    // A checkpoint inside the reconciled interval: the rows before it are now covered by it.
    const finer = (await m.create('2026-11-04T00:00:00Z', 380_000)).body;
    expect((await m.tx(m.income.id)).reconciled[0]!.state).toBe('moved');
    expect((await m.tx(m.taxi.id)).reconciled[0]!.state).toBe('ok');
    let [first, second] = await m.list();
    expect(first).toMatchObject({ id: finer.id, status: 'balanced', interval: { marks: { moved: 2, unmarked: 0, ok: 0 } } });
    // The old checkpoint keeps what is left of its interval, and it still adds up.
    expect(second).toMatchObject({ id: a.id, status: 'reconciled', interval: { count: 1, marks: { ok: 1 } } });
    const d = await m.one(finer.id);
    expect(d.changes.map((c) => [c.state, c.confirmedOccurredAt === c.currentOccurredAt])).toEqual([
      ['moved', true],
      ['moved', true],
    ]);
    // Reconciling the finer one re-homes the marks.
    expect((await m.reconcile(finer.id)).body.status).toBe('reconciled');
    expect((await m.tx(m.income.id)).reconciled).toEqual([{ accountId: m.account.id, checkpointId: finer.id, state: 'ok', amountMinor: 500_000, occurredAt: m.income.occurredAt }]);
    [first, second] = await m.list();
    expect([first!.status, second!.status]).toEqual(['reconciled', 'reconciled']);

    // Moving the previous checkpoint later moves the rows it now covers out of the next one's marks.
    await call(m.fetch, 'PATCH', `${m.path}/${finer.id}`, { at: '2026-11-07T00:00:00Z', balanceMinor: 350_000 });
    expect((await m.tx(m.taxi.id)).reconciled[0]!.state).toBe('moved');
  });

  it('refuses to reconcile an interval holding more transactions than the limit', async () => {
    const m = await withAccount({ reconcileLimit: 2 });
    const a = (await m.create('2026-11-08T00:00:00Z', 350_000)).body;
    expect(await m.reconcile(a.id)).toMatchObject({ status: 409, body: { error: { code: 'limit_reached', details: { limit: 'reconcile_transactions', max: 2 } } } });
    const finer = (await m.create('2026-11-04T00:00:00Z', 380_000)).body;
    expect((await m.reconcile(finer.id)).status).toBe(200);
    expect((await m.reconcile(a.id)).status).toBe(200);
  });

  it('withdraws a reconciliation when the instant or the balance changes, not for the note', async () => {
    const m = await withAccount();
    const a = (await m.create('2026-11-05T00:00:00Z', 380_000)).body;
    await m.reconcile(a.id);
    expect((await call<S['AccountCheckpoint']>(m.fetch, 'PATCH', `${m.path}/${a.id}`, { note: 'izoh' })).body).toMatchObject({ status: 'reconciled', note: 'izoh' });
    expect((await call<S['AccountCheckpoint']>(m.fetch, 'PATCH', `${m.path}/${a.id}`, { balanceMinor: 380_000 })).body.status).toBe('reconciled');
    const moved = await call<S['AccountCheckpoint']>(m.fetch, 'PATCH', `${m.path}/${a.id}`, { at: '2026-11-04T00:00:00Z' });
    expect(moved.body).toMatchObject({ status: 'balanced', reconciledAt: null, reconciledBy: null });
    expect((await m.tx(m.grocery.id)).reconciled).toEqual([]);
    expect((await m.accountNow()).reconciledUntil).toBeNull();
    // Unreconciling an unreconciled checkpoint changes nothing; deleting removes it.
    expect((await call(m.fetch, 'DELETE', `${m.path}/${a.id}/reconcile`)).status).toBe(200);
    await m.reconcile(a.id);
    expect((await call<S['AccountCheckpoint']>(m.fetch, 'DELETE', `${m.path}/${a.id}/reconcile`)).body.status).toBe('balanced');
    await m.reconcile(a.id);
    expect((await call(m.fetch, 'DELETE', `${m.path}/${a.id}`)).status).toBe(204);
    expect(await m.list()).toEqual([]);
    expect((await m.tx(m.grocery.id)).reconciled).toEqual([]);
  });

  it('answers with the contract’s errors', async () => {
    const m = await withAccount();
    const fields = (res: { body: unknown }) => (res.body as { error: { details?: { fields?: Record<string, string> } } }).error.details?.fields;
    expect(fields(await call(m.fetch, 'POST', m.path, { balanceMinor: 1 }))).toEqual({ at: 'required' });
    expect(fields(await call(m.fetch, 'POST', m.path, { at: '2026-11-05T00:00:00Z' }))).toEqual({ balanceMinor: 'required' });
    expect(fields(await m.create('2026-11-17T00:00:00Z', 1))).toEqual({ at: 'out_of_range' });
    expect(fields(await m.create('1800-01-01T00:00:00Z', 1))).toEqual({ at: 'out_of_range' });
    expect(fields(await m.create('2026-11-05T00:00:00Z', 9_000_000_000_000_001))).toEqual({ balanceMinor: 'out_of_range' });
    expect(fields(await m.create('2026-11-05T00:00:00Z', 1, { note: 'x'.repeat(201) }))).toEqual({ note: 'too_long' });
    expect((await call(m.fetch, 'POST', `${m.base}/accounts/999999/checkpoints`, { at: '2026-11-05T00:00:00Z', balanceMinor: 1 })).status).toBe(404);
    expect((await call(m.fetch, 'GET', `${m.path}/999999`)).status).toBe(404);
    await m.create('2026-11-05T00:00:00Z', 1);
    expect(await m.create('2026-11-05T05:00:00+05:00', 2)).toMatchObject({ status: 409, body: { error: { code: 'checkpoint_exists' } } });
    const [first] = await m.list();
    expect(fields(await call(m.fetch, 'PATCH', `${m.path}/${first!.id}`, {}))).toEqual({ body: 'required' });

    // An archived account: readable and editable, but no new checkpoint.
    await call(m.fetch, 'PATCH', `${m.base}/accounts/${m.account.id}`, { archived: true });
    expect((await m.list()).length).toBe(1);
    expect(await m.create('2026-11-06T00:00:00Z', 1)).toMatchObject({ status: 422, body: { error: { code: 'archived', details: { fields: { accountId: 'archived' } } } } });
    expect((await call(m.fetch, 'PATCH', `${m.path}/${first!.id}`, { note: 'arxiv' })).status).toBe(200);
  });

  it('allows at most 500 checkpoints per account', async () => {
    const m = await withAccount();
    for (let i = 0; i < 500; i++) expect((await m.create(new Date(Date.UTC(2026, 0, 1) + i * 3_600_000).toISOString(), i)).status).toBe(201);
    expect(await m.create('2026-11-14T00:00:00Z', 1)).toMatchObject({ status: 409, body: { error: { code: 'limit_reached', details: { limit: 'account_checkpoints', max: 500 } } } });
  });

  it('lets viewers read, owners and adults write, and hides everything from a child', async () => {
    const viewer = await setup({ role: 'viewer' });
    const accounts = (await call<{ items: S['Account'][] }>(viewer.fetch, 'GET', `${viewer.base}/accounts`)).body.items;
    const path = `${viewer.base}/accounts/${accounts[0]!.id}/checkpoints`;
    expect((await call(viewer.fetch, 'GET', path)).status).toBe(200);
    expect((await call(viewer.fetch, 'POST', path, { at: '2026-11-05T00:00:00Z', balanceMinor: 1 })).status).toBe(403);
    const proxy = await setup({ role: 'proxy' });
    expect((await call(proxy.fetch, 'POST', path.replace(viewer.base, proxy.base), { at: '2026-11-05T00:00:00Z', balanceMinor: 1 })).status).toBe(403);

    const child = await setup({ role: 'child' });
    const own = (await call<{ items: S['Account'][] }>(child.fetch, 'GET', `${child.base}/accounts`)).body.items;
    expect(own.every((a) => a.reconciledUntil === null)).toBe(true);
    expect((await call(child.fetch, 'GET', `${child.base}/accounts/${own[0]!.id}/checkpoints`)).status).toBe(403);
  });
});

describe('opening balance in a batch (mock)', () => {
  it('creates one per account, refuses a second, and keeps createTransaction closed', async () => {
    const m = await withAccount();
    const batch = (transaction: Record<string, unknown>) => call<{ results: { transaction: Tx }[] }>(m.fetch, 'POST', `${m.base}/transactions/batch`, { operations: [{ op: 'create', transaction }] });
    const opening = { type: 'opening', accountId: m.account.id, amountMinor: -250_000, occurredAt: '2026-10-31T19:00:00Z', clientId: 'open-1' };
    const done = await batch(opening);
    expect(done.status).toBe(200);
    expect(done.body.results[0]!.transaction).toMatchObject({ type: 'opening', amountMinor: -250_000, accountId: m.account.id, occurredAt: '2026-10-31T19:00:00.000Z', reconciled: [] });
    expect((await m.accountNow()).balanceMinor).toBe(350_000 - 250_000);
    // The same clientId answers with the same row; a second opening is refused.
    expect((await batch(opening)).body.results[0]!.transaction.id).toBe(done.body.results[0]!.transaction.id);
    expect(await batch({ ...opening, clientId: 'open-2' })).toMatchObject({ status: 422, body: { error: { details: { index: 0, fields: { accountId: 'opening_exists' } } } } });

    const fields = async (transaction: Record<string, unknown>) => ((await batch(transaction)).body as unknown as { error: { details: { fields: Record<string, string> } } }).error.details.fields;
    const fresh = (await call<S['Account']>(m.fetch, 'POST', `${m.base}/accounts`, { name: 'Yangi', type: 'cash', currency: 'UZS' })).body;
    const base = { type: 'opening', accountId: fresh.id, amountMinor: 1 };
    expect(await fields({ ...base, categoryId: m.expenseCat })).toEqual({ categoryId: 'not_allowed' });
    expect(await fields({ ...base, memberId: 1 })).toEqual({ memberId: 'not_allowed' });
    expect(await fields({ ...base, amountMinor: 0 })).toEqual({ amountMinor: 'invalid' });
    expect(await fields({ ...base, amountMinor: 10_000_000_000_001 })).toEqual({ amountMinor: 'out_of_range' });
    expect(await fields({ ...base, occurredAt: '2026-11-17T00:00:00Z' })).toEqual({ occurredAt: 'in_future' });
    expect(await fields({ type: 'opening', amountMinor: 1 })).toEqual({ accountId: 'required' });

    expect(await call(m.fetch, 'POST', `${m.base}/transactions`, { ...base, clientId: 'x' })).toMatchObject({ status: 422, body: { error: { details: { fields: { type: 'not_allowed' } } } } });
    expect(await call(m.fetch, 'POST', `${m.base}/transactions`, { ...base, type: 'adjustment' })).toMatchObject({ status: 422, body: { error: { details: { fields: { type: 'not_allowed' } } } } });

    await call(m.fetch, 'PATCH', `${m.base}/accounts/${fresh.id}`, { archived: true });
    expect(await batch(base)).toMatchObject({ status: 422, body: { error: { code: 'archived', details: { index: 0, fields: { accountId: 'archived' } } } } });
  });

  it('presents batch results with their marks', async () => {
    const m = await withAccount();
    const a = (await m.create('2026-11-05T00:00:00Z', 380_000)).body;
    await m.reconcile(a.id);
    const res = await call<{ results: { transaction: Tx }[] }>(m.fetch, 'POST', `${m.base}/transactions/batch`, {
      operations: [{ op: 'update', id: m.grocery.id, patch: { amountMinor: 121_000 } }],
    });
    expect(res.body.results[0]!.transaction.reconciled).toEqual([{ accountId: m.account.id, checkpointId: a.id, state: 'changed', amountMinor: -120_000, occurredAt: m.grocery.occurredAt }]);
  });
});
