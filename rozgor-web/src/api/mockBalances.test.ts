/**
 * Mock post-transaction balances behave like the contract: running balance per account,
 * stated balance comparison, 5-state derivation (auto, matched, verified, mismatch, broken),
 * and PUT .../balances/:accountId + PATCH clearing.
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

async function setup(options: MockOptions = {}) {
  const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, now: () => new Date(Date.now()), ...options });
  const me = await call<{ households: { id: number }[] }>(fetch, 'GET', '/api/v1/me');
  const base = `/api/v1/households/${me.body.households[0]!.id}`;
  const categories = (await call<{ items: S['Category'][] }>(fetch, 'GET', `${base}/categories`)).body.items.filter((c) => !c.archived && c.systemKey !== 'secret');
  const expenseCat = categories.find((c) => c.kind === 'expense')!.id;
  const incomeCat = categories.find((c) => c.kind === 'income')!.id;
  const accA = (await call<S['Account']>(fetch, 'POST', `${base}/accounts`, { name: 'Karta', type: 'card', currency: 'UZS' })).body;
  const accB = (await call<S['Account']>(fetch, 'POST', `${base}/accounts`, { name: 'Naqd', type: 'cash', currency: 'UZS' })).body;
  return { fetch, base, expenseCat, incomeCat, accA, accB };
}

describe('mock post-transaction balances', () => {
  it('computes running balances, derives matched/mismatch/verified/broken, and clears stated balance', async () => {
    const m = await setup();

    const inc = await call<Tx>(m.fetch, 'POST', `${m.base}/transactions`, {
      type: 'income',
      amountMinor: 500_000,
      accountId: m.accA.id,
      categoryId: m.incomeCat,
      occurredAt: '2026-11-10T10:00:00Z',
    });
    expect(inc.status).toBe(201);
    expect(inc.body.balances).toMatchObject([
      { accountId: m.accA.id, balanceAfterMinor: 500_000, status: 'auto', statedBalanceMinor: null, diffMinor: null },
    ]);

    const exp = await call<Tx>(m.fetch, 'POST', `${m.base}/transactions`, {
      type: 'expense',
      amountMinor: 120_000,
      accountId: m.accA.id,
      categoryId: m.expenseCat,
      occurredAt: '2026-11-11T10:00:00Z',
      statedBalanceMinor: 380_000,
      statedBalanceSource: 'bank',
    });
    expect(exp.status).toBe(201);
    expect(exp.body.balances[0]).toMatchObject({
      accountId: m.accA.id,
      balanceAfterMinor: 380_000,
      status: 'matched',
      statedBalanceMinor: 380_000,
      statedSource: 'bank',
      diffMinor: 0,
    });

    const xfer = await call<Tx>(m.fetch, 'POST', `${m.base}/transactions`, {
      type: 'transfer',
      amountMinor: 100_000,
      accountId: m.accA.id,
      toAccountId: m.accB.id,
      occurredAt: '2026-11-12T10:00:00Z',
      statedBalanceMinor: 275_000,
      toStatedBalanceMinor: 100_000,
      statedBalanceSource: 'manual',
    });
    expect(xfer.status).toBe(201);
    expect(xfer.body.balances).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ accountId: m.accA.id, balanceAfterMinor: 280_000, status: 'mismatch', diffMinor: -5_000 }),
        expect.objectContaining({ accountId: m.accB.id, balanceAfterMinor: 100_000, status: 'matched', diffMinor: 0 }),
      ]),
    );

    // Verify exp, then edit inc to shift running balance and make exp become 'broken'.
    const ver = await call<Tx>(m.fetch, 'PUT', `${m.base}/transactions/${exp.body.id}/balances/${m.accA.id}`, { verified: true });
    expect(ver.status).toBe(200);
    expect(ver.body.balances[0]).toMatchObject({ status: 'verified', verifiedBalanceMinor: 380_000, verifiedVia: 'row' });

    await call<Tx>(m.fetch, 'PATCH', `${m.base}/transactions/${inc.body.id}`, { amountMinor: 600_000 });
    const afterEdit = await call<Tx>(m.fetch, 'GET', `${m.base}/transactions/${exp.body.id}`);
    expect(afterEdit.body.balances[0]).toMatchObject({
      balanceAfterMinor: 480_000,
      status: 'broken',
      diffMinor: -100_000,
    });

    // Clear stated balance on xfer's source account and unverify exp.
    const cleared = await call<Tx>(m.fetch, 'PATCH', `${m.base}/transactions/${xfer.body.id}`, { statedBalanceMinor: null });
    expect(cleared.body.balances.find((b) => b.accountId === m.accA.id)).toMatchObject({
      statedBalanceMinor: null,
      status: 'auto',
      diffMinor: null,
    });
    const unver = await call<Tx>(m.fetch, 'PUT', `${m.base}/transactions/${exp.body.id}/balances/${m.accA.id}`, { verified: false });
    expect(unver.body.balances[0]).toMatchObject({ status: 'mismatch', verifiedAt: null });
  });
});
