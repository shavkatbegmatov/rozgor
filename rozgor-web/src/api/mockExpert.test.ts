/** The mock's expert-mode endpoints behave like the contract says (the screen tests rely on it). */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { FetchLike } from './client';
import { createMockFetch, type MockOptions } from './mock';

const NOW = new Date('2026-11-15T07:00:00Z');

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW });
});
afterEach(() => {
  vi.useRealTimers();
});

type Row = Record<string, unknown> & { id: number; updatedAt: string };

async function call(fetch: FetchLike, method: string, path: string, body?: unknown) {
  const res = await fetch(new Request(`http://app.test${path}`, { method, body: body === undefined ? undefined : JSON.stringify(body) }));
  return { status: res.status, body: res.status === 204 ? null : ((await res.json()) as Record<string, unknown>) };
}

async function setup(options: MockOptions = {}) {
  // A clock that moves on with every call, so each write gets its own `updatedAt`.
  let tick = 0;
  const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, now: () => new Date(NOW.getTime() + tick++ * 1000), ...options });
  const me = await call(fetch, 'GET', '/api/v1/me');
  const hid = (me.body!.households as { id: number }[])[0]!.id;
  const base = `/api/v1/households/${hid}`;
  const txs = async () => (await call(fetch, 'GET', `${base}/transactions?limit=100`)).body!.items as Row[];
  const batch = (operations: unknown[]) => call(fetch, 'POST', `${base}/transactions/batch`, { operations });
  return { fetch, base, txs, batch };
}

const plainExpenses = (rows: Row[]) => rows.filter((r) => r.type === 'expense' && r.relatedId === null && !r.secret && r.debtId === null);

describe('applyTransactionBatch (mock)', () => {
  it('applies updates and deletes in order and answers per operation', async () => {
    const m = await setup();
    const [a, b] = plainExpenses(await m.txs());
    const res = await m.batch([
      { op: 'update', id: a!.id, expectedUpdatedAt: a!.updatedAt, patch: { note: 'Ekspert' } },
      { op: 'delete', id: b!.id, expectedUpdatedAt: b!.updatedAt },
    ]);
    expect(res.status).toBe(200);
    expect(res.body).toMatchObject({ results: [{ id: a!.id, transaction: { id: a!.id, note: 'Ekspert' } }, { id: b!.id, transaction: null }] });
    const after = await m.txs();
    expect(after.find((r) => r.id === a!.id)?.note).toBe('Ekspert');
    expect(after.find((r) => r.id === b!.id)).toBeUndefined();
  });

  it('is all or nothing and names the failing operation', async () => {
    const m = await setup();
    const [a, b] = plainExpenses(await m.txs());
    const res = await m.batch([
      { op: 'update', id: a!.id, patch: { note: 'birinchi' } },
      { op: 'delete', id: b!.id },
      { op: 'update', id: a!.id + 100_000, patch: { note: 'x' } },
    ]);
    expect(res).toMatchObject({ status: 404, body: { error: { code: 'not_found', details: { index: 2 } } } });
    const after = await m.txs();
    expect(after.find((r) => r.id === a!.id)?.note).toBe(a!.note);
    expect(after.find((r) => r.id === b!.id)).toBeDefined();
  });

  it('refuses a stale version with 409 transaction_changed', async () => {
    const m = await setup();
    const [a] = plainExpenses(await m.txs());
    await call(m.fetch, 'PATCH', `${m.base}/transactions/${a!.id}`, { note: 'boshqa joyda' });
    const res = await m.batch([{ op: 'update', id: a!.id, expectedUpdatedAt: a!.updatedAt, patch: { note: 'meniki' } }]);
    expect(res).toMatchObject({ status: 409, body: { error: { code: 'transaction_changed', details: { index: 0, transactionId: a!.id } } } });
  });

  it('compares the version as the exact string the server gave (microseconds)', async () => {
    const m = await setup();
    const [a] = plainExpenses(await m.txs());
    expect(a!.updatedAt).toMatch(/\.\d{6}Z$/);
    const rebuilt = new Date(a!.updatedAt).toISOString();
    expect(Date.parse(rebuilt)).toBe(Date.parse(a!.updatedAt));
    expect((await m.batch([{ op: 'update', id: a!.id, expectedUpdatedAt: rebuilt, patch: { note: 'x' } }])).status).toBe(409);
    expect((await m.batch([{ op: 'update', id: a!.id, expectedUpdatedAt: a!.updatedAt, patch: { note: 'x' } }])).status).toBe(200);
  });

  it('passes an operation’s own error through with its index and field', async () => {
    const m = await setup();
    const [a, b] = plainExpenses(await m.txs());
    const res = await m.batch([
      { op: 'update', id: a!.id, patch: { note: 'ok' } },
      { op: 'update', id: b!.id, patch: { amountMinor: 0 } },
    ]);
    expect(res).toMatchObject({ status: 422, body: { error: { code: 'validation_failed', details: { index: 1, transactionId: b!.id, fields: { amountMinor: expect.any(String) as string } } } } });
    expect((await m.txs()).find((r) => r.id === a!.id)?.note).toBe(a!.note);
  });

  it('checks the batch itself', async () => {
    const m = await setup();
    const [a] = plainExpenses(await m.txs());
    expect(await m.batch([])).toMatchObject({ status: 422, body: { error: { details: { fields: { operations: 'out_of_range' } } } } });
    expect(
      await m.batch([
        { op: 'update', id: a!.id, patch: { note: '1' } },
        { op: 'delete', id: a!.id },
      ]),
    ).toMatchObject({ status: 422, body: { error: { details: { fields: { 'operations.1.id': 'duplicate' } } } } });
    const tooMany = Array.from({ length: 501 }, () => ({ op: 'delete', id: a!.id }));
    expect(await m.batch(tooMany)).toMatchObject({ status: 422, body: { error: { details: { fields: { operations: 'out_of_range' } } } } });
    expect(await call(m.fetch, 'POST', `${m.base}/transactions/batch`, {})).toMatchObject({ status: 422, body: { error: { details: { fields: { operations: 'required' } } } } });
    // Shape of one operation; none of these errors names an index.
    const shape = async (op: unknown) => {
      const res = await m.batch([op]);
      expect(res.status).toBe(422);
      const error = (res.body as { error: { details: { index?: number; fields: Record<string, string> } } }).error;
      expect(error.details.index).toBeUndefined();
      return error.details.fields;
    };
    const transaction = { clientId: 'c1', type: 'expense', amountMinor: 100, accountId: a!.accountId, categoryId: a!.categoryId, occurredAt: a!.occurredAt };
    expect(await shape({ id: a!.id })).toEqual({ 'operations.0.op': 'required' });
    expect(await shape({ op: 'move', id: a!.id })).toEqual({ 'operations.0.op': 'invalid' });
    expect(await shape({ op: 'update', patch: {} })).toEqual({ 'operations.0.id': 'required' });
    expect(await shape({ op: 'update', id: a!.id })).toEqual({ 'operations.0.patch': 'required' });
    expect(await shape({ op: 'delete', id: a!.id, patch: {} })).toEqual({ 'operations.0.patch': 'not_allowed' });
    expect(await shape({ op: 'delete', id: a!.id, transaction })).toEqual({ 'operations.0.transaction': 'not_allowed' });
    expect(await shape({ op: 'create' })).toEqual({ 'operations.0.transaction': 'required' });
    expect(await shape({ op: 'create', id: a!.id, transaction })).toEqual({ 'operations.0.id': 'not_allowed' });
    expect(await shape({ op: 'create', transaction, expectedUpdatedAt: a!.updatedAt })).toEqual({ 'operations.0.expectedUpdatedAt': 'not_allowed' });
    expect(await shape({ op: 'create', transaction: { ...transaction, receiptRef: 'r' } })).toEqual({ 'operations.0.transaction.receiptRef': 'not_allowed' });
    expect(await shape({ op: 'create', transaction: { ...transaction, receiptItems: [] } })).toEqual({ 'operations.0.transaction.receiptItems': 'not_allowed' });
    // The body is at most 2 MiB.
    const huge = await m.batch([{ op: 'update', id: a!.id, patch: { note: 'x'.repeat(2 * 1024 * 1024) } }]);
    expect(huge).toMatchObject({ status: 400, body: { error: { code: 'bad_request' } } });
  });

  it('answers each operation with the row as the whole batch left it', async () => {
    const m = await setup();
    const rows = await m.txs();
    const t = rows.find((r) => r.type === 'transfer' && rows.some((f) => f.relatedId === r.id))!;
    const fee = rows.find((f) => f.relatedId === t.id)!;
    const out = await m.batch([
      { op: 'update', id: fee.id, patch: { note: 'komissiya' } },
      { op: 'delete', id: t.id },
    ]);
    // The fee went with its transfer: its update's result is null.
    expect(out).toMatchObject({ status: 200, body: { results: [{ id: fee.id, transaction: null }, { id: t.id, transaction: null }] } });
  });

  it('is for owners and adults only', async () => {
    for (const role of ['proxy', 'viewer', 'child'] as const) {
      const m = await setup({ role });
      expect((await m.batch([{ op: 'delete', id: 1 }])).status).toBe(403);
    }
  });
});

describe('getAccountStatement (mock)', () => {
  it('gives the opening balance and a running balance per line', async () => {
    const m = await setup();
    const accounts = (await call(m.fetch, 'GET', `${m.base}/accounts`)).body!.items as (Row & { balanceMinor: number })[];
    const account = accounts[0]!;
    const from = '2026-10-01T00:00:00Z';
    const to = '2026-12-01T00:00:00Z';
    const res = await call(m.fetch, 'GET', `${m.base}/accounts/${account.id}/statement?from=${from}&to=${to}`);
    expect(res.status).toBe(200);
    const s = res.body as { openingBalanceMinor: number; closingBalanceMinor: number; lines: { amountMinor: number; balanceMinor: number; occurredAt: string }[] };
    let balance = s.openingBalanceMinor;
    for (const line of s.lines) {
      balance += line.amountMinor;
      expect(line.balanceMinor).toBe(balance);
    }
    expect(s.closingBalanceMinor).toBe(balance);
    expect(s.lines.map((l) => l.occurredAt)).toEqual([...s.lines.map((l) => l.occurredAt)].sort());
    // Nothing after the end of the period: the closing balance is today's balance.
    expect(s.closingBalanceMinor).toBe(account.balanceMinor);
  });

  it('limits the period and hides from a child', async () => {
    const m = await setup();
    const accounts = (await call(m.fetch, 'GET', `${m.base}/accounts`)).body!.items as Row[];
    const long = await call(m.fetch, 'GET', `${m.base}/accounts/${accounts[0]!.id}/statement?from=2025-01-01T00:00:00Z&to=2026-12-01T00:00:00Z`);
    expect(long).toMatchObject({ status: 422, body: { error: { details: { fields: { to: 'out_of_range' } } } } });
    const backwards = await call(m.fetch, 'GET', `${m.base}/accounts/${accounts[0]!.id}/statement?from=2026-11-01T00:00:00Z&to=2026-11-01T00:00:00Z`);
    expect(backwards).toMatchObject({ status: 422, body: { error: { details: { fields: { to: 'invalid' } } } } });
    // Order: the parameters' shape (422), then the account (404), then the range.
    expect(await call(m.fetch, 'GET', `${m.base}/accounts/999999/statement?from=bad&to=bad`)).toMatchObject({ status: 422, body: { error: { details: { fields: { from: 'invalid' } } } } });
    expect(await call(m.fetch, 'GET', `${m.base}/accounts/999999/statement?to=2026-11-01T00:00:00Z`)).toMatchObject({ status: 422, body: { error: { details: { fields: { from: 'required' } } } } });
    expect((await call(m.fetch, 'GET', `${m.base}/accounts/999999/statement?from=2026-11-02T00:00:00Z&to=2026-11-01T00:00:00Z`)).status).toBe(404);
    const child = await setup({ role: 'child' });
    const own = (await call(child.fetch, 'GET', `${child.base}/accounts`)).body!.items as Row[];
    expect((await call(child.fetch, 'GET', `${child.base}/accounts/${own[0]!.id}/statement?from=2026-10-01T00:00:00Z&to=2026-12-01T00:00:00Z`)).status).toBe(403);
  });
});

describe('household limits (mock)', () => {
  it('a refusal names the limit and its value (`details.limit`, `details.max`)', async () => {
    const m = await setup();
    const existing = ((await call(m.fetch, 'GET', `${m.base}/accounts?includeArchived=true`)).body!.items as Row[]).length;
    for (let i = existing; i < 100; i++) expect((await call(m.fetch, 'POST', `${m.base}/accounts`, { name: `Hisob ${i}`, type: 'cash' })).status).toBe(201);
    expect(await call(m.fetch, 'POST', `${m.base}/accounts`, { name: 'Ortiqcha', type: 'cash' })).toMatchObject({
      status: 409,
      body: { error: { code: 'limit_reached', details: { limit: 'accounts', max: 100 } } },
    });
  });
});
