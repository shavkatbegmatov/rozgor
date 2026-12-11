/**
 * The mock's listFrequentExpenses follows the contract: the rule as a pure function (window, own
 * rows only, exclusions, minimum, order, maximum, a child's wallet), and the endpoint (roles, a new
 * household's own expenses).
 */
import { describe, expect, it } from 'vitest';
import type { FetchLike } from './client';
import { createMockFetch, type MockOptions } from './mock';
import { frequentExpenses, type FrequentInput } from './mockFrequent';
import { makeAccount, makeCategory, makeTx } from '../test/fixtures';
import type { Transaction } from './types';

const NOW = new Date('2026-11-15T07:00:00Z');
const ME = 7;
const daysAgo = (days: number, hours = 0) => new Date(NOW.getTime() - days * 864e5 - hours * 3600_000).toISOString();

const accounts = [makeAccount({ id: 1, name: 'Naqd pul' }), makeAccount({ id: 2, name: 'Humo' }), makeAccount({ id: 3, name: 'Eski karta', archived: true })];
const categories = [
  makeCategory({ id: 10, kind: 'expense', name: 'Oziq-ovqat' }),
  makeCategory({ id: 11, kind: 'expense', name: 'Taksi' }),
  makeCategory({ id: 12, kind: 'expense', name: 'Kafe' }),
  makeCategory({ id: 13, kind: 'expense', name: 'Jurnallar', archived: true }),
  makeCategory({ id: 14, kind: 'expense', name: 'Sirli xarajat', systemKey: 'secret', archived: true }),
  makeCategory({ id: 20, kind: 'income', name: 'Ish haqi' }),
];

/** An expense of mine `days` ago (several of them: one per entry in `days`). */
const spent = (categoryId: number, accountId: number, days: number[], over: Partial<Transaction> = {}) =>
  days.map((d) => makeTx({ type: 'expense', categoryId, accountId, createdBy: ME, memberId: ME, occurredAt: daysAgo(d), ...over }));

const run = (txs: Transaction[], over: Partial<FrequentInput> = {}) => frequentExpenses({ txs, accounts, categories, memberId: ME, now: NOW, ...over });

describe('frequent expenses: the rule', () => {
  it('counts "category + account" pairs; a pair seen once is not returned', () => {
    expect(run([...spent(10, 1, [1, 2, 3]), ...spent(11, 1, [4, 5]), ...spent(12, 2, [6])])).toEqual([
      { categoryId: 10, accountId: 1, count: 3 },
      { categoryId: 11, accountId: 1, count: 2 },
    ]);
  });

  it('the same category from two accounts is two pairs', () => {
    expect(run([...spent(10, 1, [1, 2]), ...spent(10, 2, [3, 4, 5])])).toEqual([
      { categoryId: 10, accountId: 2, count: 3 },
      { categoryId: 10, accountId: 1, count: 2 },
    ]);
  });

  it('only what the member recorded themselves, whoever the expense is for', () => {
    const others = spent(11, 1, [1, 2, 3], { createdBy: 8, memberId: ME });
    const forOthers = spent(12, 1, [1, 2], { memberId: 8 });
    expect(run([...others, ...forOthers])).toEqual([{ categoryId: 12, accountId: 1, count: 2 }]);
  });

  it('the last 90 days only', () => {
    const old = spent(11, 1, [91, 120]);
    const recent = spent(10, 1, [1, 89.9]);
    expect(run([...old, ...recent])).toEqual([{ categoryId: 10, accountId: 1, count: 2 }]);
    // One inside, one outside: not a pair any more.
    expect(run(spent(10, 1, [10, 90.5]))).toEqual([]);
  });

  it('order: count, then the latest use, then categoryId and accountId', () => {
    const txs = [
      ...spent(12, 2, [30, 31]), // 2, latest 30 days ago
      ...spent(11, 1, [5, 6]), // 2, latest 5 days ago
      ...spent(10, 2, [20, 21, 22]), // 3
      ...spent(12, 1, [5, 7]), // 2, latest 5 days ago, like Taksi — categoryId decides
      ...spent(11, 2, [5, 8]), // 2, latest 5 days ago, Taksi again — accountId decides
    ];
    expect(run(txs).map((p) => [p.categoryId, p.accountId, p.count])).toEqual([
      [10, 2, 3],
      [11, 1, 2],
      [11, 2, 2],
      [12, 1, 2],
      [12, 2, 2],
    ]);
  });

  it('at most six: the most used, then the most recently used', () => {
    // Nine pairs, each twice; pair i was last used i + 1 days ago.
    const pairs = [10, 11, 12].flatMap((c) => [1, 2, 4].map((a) => [c, a] as const));
    const txs = pairs.flatMap(([c, a], i) => spent(c, a, [i + 1, 40]));
    expect(run(txs, { accounts: [...accounts, makeAccount({ id: 4, name: 'Uzcard' })] })).toEqual(
      pairs.slice(0, 6).map(([categoryId, accountId]) => ({ categoryId, accountId, count: 2 })),
    );
  });

  it.each<[string, Partial<Transaction>]>([
    ['income', { type: 'income', categoryId: 20 }],
    ['a secret expense (stored sealed)', { secret: true, categoryId: 14 }],
    ['a secret expense flagged', { secret: true }],
    ['a fee', { relatedId: 500 }],
    ['a utility payment', { utilityServiceId: 5, utilityPeriod: '2026-11' }],
    ['a recurring rule’s payment', { recurringRuleId: 6 }],
    ['an expense lent to a member (debt)', { debtId: 9, debtDeltaMinor: 100 }],
    ['a system row', { source: 'system' }],
    ['an archived category', { categoryId: 13 }],
    ['an archived account', { accountId: 3 }],
    ['no category', { categoryId: null }],
  ])('leaves out %s', (_, over) => {
    expect(run(spent(10, 1, [1, 2, 3], over))).toEqual([]);
  });

  it('a bot or a bank-message expense counts like one from the app', () => {
    expect(run([...spent(10, 1, [1], { source: 'bot' }), ...spent(10, 1, [2], { source: 'app' })])).toEqual([{ categoryId: 10, accountId: 1, count: 2 }]);
  });

  it('leaves out the expenses paySharedUtility wrote for the circle', () => {
    const txs = spent(10, 1, [1, 2, 3]);
    expect(new Set(txs.map((tx) => tx.id)).size).toBe(3);
    expect(run(txs, { circlePayments: new Set([txs[0]!.id]) })).toEqual([{ categoryId: 10, accountId: 1, count: 2 }]);
    expect(run(txs, { circlePayments: new Set([txs[0]!.id, txs[1]!.id]) })).toEqual([]);
  });

  it('a child: only their own wallet', () => {
    const txs = [...spent(10, 1, [1, 2]), ...spent(11, 2, [1, 2, 3])];
    expect(run(txs, { visibleAccounts: new Set([1]) })).toEqual([{ categoryId: 10, accountId: 1, count: 2 }]);
  });
});

// ── The endpoint ───────────────────────────────────────────────────────────

const BASE = 'http://app.test';

async function call(fetch: FetchLike, method: string, path: string, body?: unknown) {
  const res = await fetch(new Request(BASE + path, { method, headers: { 'Content-Type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body) }));
  return { status: res.status, body: res.status === 204 ? null : ((await res.json()) as Record<string, unknown>) };
}

async function seeded(options: MockOptions = {}) {
  const fetch = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, now: () => NOW, ...options });
  const me = (await call(fetch, 'GET', '/api/v1/me')).body as { households: { id: number }[] };
  return { fetch, hid: me.households[0]!.id };
}

describe('frequent expenses: the endpoint', () => {
  it('owner, adult and proxy get the pairs; a viewer gets 403', async () => {
    for (const role of ['owner', 'adult', 'proxy'] as const) {
      const { fetch, hid } = await seeded({ role });
      const res = await call(fetch, 'GET', `/api/v1/households/${hid}/frequent-expenses`);
      expect(res.status).toBe(200);
      const items = res.body!.items as { count: number }[];
      expect(items.length).toBeGreaterThan(0);
      expect(items.length).toBeLessThanOrEqual(6);
      expect(items.every((i) => i.count >= 2)).toBe(true);
    }
    const { fetch, hid } = await seeded({ role: 'viewer' });
    const denied = await call(fetch, 'GET', `/api/v1/households/${hid}/frequent-expenses`);
    expect(denied.status).toBe(403);
    expect(denied.body).toMatchObject({ error: { code: 'forbidden' } });
  });

  it('a child is allowed, and sees only what they recorded in their own wallet', async () => {
    const { fetch, hid } = await seeded({ role: 'child' });
    const path = `/api/v1/households/${hid}/frequent-expenses`;
    // The seed has one ice cream of his own: not a pair yet.
    expect(await call(fetch, 'GET', path)).toEqual({ status: 200, body: { items: [] } });
    const wallet = ((await call(fetch, 'GET', `/api/v1/households/${hid}/accounts`)).body!.items as { id: number; name: string }[]).find((a) => a.name === 'Choʻntak puli')!;
    const cafe = ((await call(fetch, 'GET', `/api/v1/households/${hid}/categories`)).body!.items as { id: number; systemKey: string | null }[]).find((c) => c.systemKey === 'cafe')!;
    const created = await call(fetch, 'POST', `/api/v1/households/${hid}/transactions`, { type: 'expense', amountMinor: 500_000, accountId: wallet.id, categoryId: cafe.id });
    expect(created.status).toBe(201);
    expect(await call(fetch, 'GET', path)).toEqual({ status: 200, body: { items: [{ categoryId: cafe.id, accountId: wallet.id, count: 2 }] } });
  });

  it('a new household: the member’s own expenses, as they are written and deleted', async () => {
    const fetch = createMockFetch({ latencyMs: 0, seeded: false, signedIn: true, now: () => NOW });
    const household = (await call(fetch, 'POST', '/api/v1/households', { name: 'Uy' })).body as { id: number };
    const hid = household.id;
    const path = `/api/v1/households/${hid}/frequent-expenses`;
    expect(await call(fetch, 'GET', path)).toEqual({ status: 200, body: { items: [] } });
    const cash = ((await call(fetch, 'GET', `/api/v1/households/${hid}/accounts`)).body!.items as { id: number }[])[0]!;
    const food = ((await call(fetch, 'GET', `/api/v1/households/${hid}/categories`)).body!.items as { id: number; systemKey: string | null }[]).find((c) => c.systemKey === 'food')!;
    const post = (over: Record<string, unknown> = {}) =>
      call(fetch, 'POST', `/api/v1/households/${hid}/transactions`, { type: 'expense', amountMinor: 1_000_000, accountId: cash.id, categoryId: food.id, ...over });
    const first = (await post()).body as { id: number };
    await post();
    await post({ secretUntil: '2026-11-20' }); // a secret expense is never counted
    expect((await call(fetch, 'GET', path)).body).toEqual({ items: [{ categoryId: food.id, accountId: cash.id, count: 2 }] });
    await call(fetch, 'DELETE', `/api/v1/households/${hid}/transactions/${first.id}`);
    expect((await call(fetch, 'GET', path)).body).toEqual({ items: [] });
  });
});
