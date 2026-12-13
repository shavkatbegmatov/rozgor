/**
 * The mock's shopping list follows the contract (getShoppingList … clearShoppingItems): the
 * suggestion rule as a pure function, and the endpoints — roles, normalising and folding titles,
 * validation, the limit, marking, renaming, deleting, recording (through createTransaction, with its
 * replay and 409 items_changed) and clearing.
 */
import { describe, expect, it } from 'vitest';
import type { FetchLike } from './client';
import { createMockFetch, type MockOptions } from './mock';
import { frequentTitles, type ShoppingRow } from './mockShopping';
import { titleKey } from '../features/shopping/shoppingModel';
import type { ShoppingItem, ShoppingList, Transaction } from './types';

const NOW = new Date('2026-11-15T07:00:00Z');
const daysAgo = (days: number) => new Date(NOW.getTime() - days * 864e5).toISOString();
const UUID = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;

// ── The suggestion rule ────────────────────────────────────────────────────

let rowId = 1;
const done = (title: string, days: number, over: Partial<ShoppingRow> = {}): ShoppingRow => ({
  id: rowId++,
  title,
  key: titleKey(title),
  addedBy: 1,
  createdAt: daysAgo(days + 1),
  boughtBy: 1,
  boughtAt: daysAgo(days),
  doneAt: daysAgo(days),
  recordTxId: null,
  recordedBy: null,
  ...over,
});
const onList = (title: string) => done(title, 0, { doneAt: null, boughtAt: null, boughtBy: null });

describe('«Tez-tez olinadi»: the rule', () => {
  it('done at least twice in the last 90 days, grouped by key; the latest one names it', () => {
    const rows = [done('guruch', 5), done('Guruch', 2), done('Olma', 4), done('Asal', 95), done('asal', 100), done('Un', 89), done('un', 3)];
    expect(frequentTitles(rows, NOW)).toEqual(['Guruch', 'un']);
  });

  it('apostrophe look-alikes and case are one thing', () => {
    expect(frequentTitles([done('Yogʻ', 3), done("yog'", 2), done('YOG`', 1)], NOW)).toEqual(['YOG`']);
  });

  it('not what is on the list now', () => {
    expect(frequentTitles([done('Non', 3), done('Non', 2), onList('non'), done('Sut', 3), done('Sut', 4)], NOW)).toEqual(['Sut']);
  });

  it('order: count, then the latest done, then the key; at most 12', () => {
    const rows = [
      done('Shakar', 10), done('Shakar', 12),
      done('Qatiq', 10), done('Qatiq', 11),
      done('Non', 20), done('Non', 21), done('Non', 22),
      done('Olma', 3), done('Olma', 40),
    ];
    expect(frequentTitles(rows, NOW)).toEqual(['Non', 'Olma', 'Qatiq', 'Shakar']);
    const many = Array.from({ length: 15 }, (_, i) => [done(`narsa ${i}`, i + 1), done(`narsa ${i}`, 50)]).flat();
    expect(frequentTitles(many, NOW)).toEqual(Array.from({ length: 12 }, (_, i) => `narsa ${i}`));
  });
});

// ── The endpoints ──────────────────────────────────────────────────────────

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

/** A new household of my own: an empty list, a cash account and the standard categories. */
async function fresh() {
  const fetch = createMockFetch({ latencyMs: 0, seeded: false, signedIn: true, now: () => NOW });
  const household = (await call(fetch, 'POST', '/api/v1/households', { name: 'Uy' })).body as { id: number; myMemberId: number };
  const hid = household.id;
  const cash = ((await call(fetch, 'GET', `/api/v1/households/${hid}/accounts`)).body!.items as { id: number }[])[0]!;
  const categories = (await call(fetch, 'GET', `/api/v1/households/${hid}/categories`)).body!.items as { id: number; systemKey: string | null; kind: string }[];
  const food = categories.find((c) => c.systemKey === 'food')!;
  const income = categories.find((c) => c.kind === 'income')!;
  const path = `/api/v1/households/${hid}/shopping`;
  const list = async () => (await call(fetch, 'GET', path)).body as unknown as ShoppingList;
  const add = (titles: unknown) => call(fetch, 'POST', `${path}/items`, { titles });
  const added = async (titles: string[]) => ((await add(titles)).body as { items: ShoppingItem[] }).items;
  const patch = (id: number, body: unknown) => call(fetch, 'PATCH', `${path}/items/${id}`, body);
  const record = (body: Record<string, unknown>) => call(fetch, 'POST', `${path}/record`, { amountMinor: 5_000_000, accountId: cash.id, categoryId: food.id, clientId: UUID(1), ...body });
  return { fetch, hid, me: household.myMemberId, cash, food, income, path, list, add, added, patch, record };
}

describe('shopping list: roles', () => {
  it('owner, adult, proxy and viewer read; a child gets 403', async () => {
    for (const role of ['owner', 'adult', 'proxy', 'viewer'] as const) {
      const { fetch, hid } = await seeded({ role });
      const res = await call(fetch, 'GET', `/api/v1/households/${hid}/shopping`);
      expect(res.status, role).toBe(200);
    }
    const { fetch, hid } = await seeded({ role: 'child' });
    expect((await call(fetch, 'GET', `/api/v1/households/${hid}/shopping`)).status).toBe(403);
  });

  it('a viewer writes nothing (403 everywhere)', async () => {
    const { fetch, hid } = await seeded({ role: 'viewer' });
    const path = `/api/v1/households/${hid}/shopping`;
    const { items } = (await call(fetch, 'GET', path)).body as unknown as ShoppingList;
    const id = items[0]!.id;
    for (const [method, sub, body] of [
      ['POST', '/items', { titles: ['Non'] }],
      ['PATCH', `/items/${id}`, { bought: true }],
      ['DELETE', `/items/${id}`, undefined],
      ['POST', '/record', { itemIds: [id], amountMinor: 1, accountId: 1, categoryId: 1, clientId: UUID(9) }],
      ['POST', '/clear', { itemIds: [id] }],
    ] as const) {
      expect((await call(fetch, method, path + sub, body)).status, `${method} ${sub}`).toBe(403);
    }
  });
});

describe('shopping list: the seed', () => {
  it('things to buy by several members, two bought, suggestions, and my last record', async () => {
    const { fetch, hid } = await seeded();
    const list = (await call(fetch, 'GET', `/api/v1/households/${hid}/shopping`)).body as unknown as ShoppingList;
    const open = list.items.filter((i) => i.boughtAt === null);
    const bought = list.items.filter((i) => i.boughtAt !== null);
    expect(open.map((i) => i.title)).toEqual(['Sut', 'Kartoshka 3 kg', 'Piyoz', 'Kir yuvish kukuni', 'Choy']);
    expect(bought.map((i) => i.title)).toEqual(['Non', 'Tuxum (10 ta)']);
    expect(new Set(list.items.map((i) => i.addedBy)).size).toBe(4);
    expect(list.frequent).toEqual(['Guruch', 'Pomidor', 'Yogʻ', 'Qatiq', 'Shakar', 'Olma']);
    // The latest trip stands for a market expense of mine: the record form opens with its account and category.
    const categories = (await call(fetch, 'GET', `/api/v1/households/${hid}/categories`)).body!.items as { id: number; name: string }[];
    const accounts = (await call(fetch, 'GET', `/api/v1/households/${hid}/accounts`)).body!.items as { id: number }[];
    expect(['Bozor', 'Supermarket']).toContain(categories.find((c) => c.id === list.lastRecord?.categoryId)?.name);
    expect(accounts.some((a) => a.id === list.lastRecord?.accountId)).toBe(true);
  });
});

describe('shopping list: adding', () => {
  it('normalises titles, folds repeats (in the request and against the list) and answers in first-occurrence order', async () => {
    const s = await fresh();
    const first = await s.added(['  Non  ', 'Sut']);
    expect(first.map((i) => [i.title, i.addedBy, i.boughtAt])).toEqual([
      ['Non', s.me, null],
      ['Sut', s.me, null],
    ]);
    const second = await s.added(['Yogʻ', 'NON', "yog'", 'Choy   va  shakar']);
    expect(second.map((i) => i.title)).toEqual(['Yogʻ', 'Non', 'Choy va shakar']);
    expect(second[1]!.id).toBe(first[0]!.id);
    expect((await s.list()).items.map((i) => i.title)).toEqual(['Non', 'Sut', 'Yogʻ', 'Choy va shakar']);
  });

  it('a bought thing is on the list too: no new row', async () => {
    const s = await fresh();
    const [non] = await s.added(['Non']);
    await s.patch(non!.id, { bought: true });
    const again = await s.added(['non']);
    expect(again).toEqual([expect.objectContaining({ id: non!.id, boughtBy: s.me })]);
    expect((await s.list()).items).toHaveLength(1);
  });

  it('one bad title: 422 with titles.<n>, nothing added', async () => {
    const s = await fresh();
    const res = await s.add(['Non', '   ', 'x'.repeat(81), 'a\u0007b']);
    expect(res.status).toBe(422);
    expect(res.body).toMatchObject({ error: { code: 'validation_failed', details: { fields: { 'titles.1': 'required', 'titles.2': 'too_long', 'titles.3': 'invalid' } } } });
    expect((await s.list()).items).toEqual([]);
    // Not a list of strings: the body does not decode (400), as on the server.
    expect((await s.add(['Non', 5])).status).toBe(400);
    expect((await s.add([])).body).toMatchObject({ error: { details: { fields: { titles: 'required' } } } });
    expect((await s.add(Array.from({ length: 51 }, (_, i) => `n${i}`))).body).toMatchObject({ error: { details: { fields: { titles: 'too_many' } } } });
  });

  it('at most 200 things on the list (done ones not counted): 409 limit_reached, nothing added', async () => {
    const s = await fresh();
    for (let k = 0; k < 4; k++) await s.added(Array.from({ length: 50 }, (_, i) => `narsa ${k}-${i}`));
    expect((await s.list()).items).toHaveLength(200);
    const full = await s.add(['yana bitta', 'narsa 0-0']);
    expect(full.status).toBe(409);
    expect(full.body).toMatchObject({ error: { code: 'limit_reached', details: { limit: 'shopping_items' } } });
    expect((await s.list()).items).toHaveLength(200);
    // Already on the list: nothing new, so it fits.
    expect((await s.add(['narsa 0-0'])).status).toBe(200);
    // Clearing frees room.
    const ids = (await s.list()).items.slice(0, 2).map((i) => i.id);
    for (const id of ids) await s.patch(id, { bought: true });
    expect((await call(s.fetch, 'POST', `${s.path}/clear`, { itemIds: ids })).status).toBe(204);
    expect((await s.add(['yana bitta'])).status).toBe(200);
  });
});

describe('shopping list: marking, renaming, deleting', () => {
  it('bought: by the requester, now; again — unchanged; false — back to buy', async () => {
    const s = await fresh();
    const [non] = await s.added(['Non']);
    const bought = (await s.patch(non!.id, { bought: true })).body as unknown as ShoppingItem;
    expect(bought).toMatchObject({ boughtBy: s.me, boughtAt: NOW.toISOString() });
    expect((await s.patch(non!.id, { bought: true })).body).toEqual(bought);
    expect((await s.patch(non!.id, { bought: false })).body).toMatchObject({ boughtBy: null, boughtAt: null });
  });

  it('rename: the add rules, a duplicate key is 422, an empty body 422', async () => {
    const s = await fresh();
    const [non, sut] = await s.added(['Non', 'Sut']);
    expect((await s.patch(non!.id, { title: '  Qora   non ' })).body).toMatchObject({ title: 'Qora non' });
    expect((await s.patch(non!.id, { title: 'QORA NON' })).body).toMatchObject({ title: 'QORA NON' }); // its own key: fine
    expect((await s.patch(sut!.id, { title: 'qora non' })).body).toMatchObject({ error: { details: { fields: { title: 'duplicate' } } } });
    expect((await s.patch(sut!.id, { title: ' ' })).body).toMatchObject({ error: { details: { fields: { title: 'required' } } } });
    expect((await s.patch(sut!.id, { title: 'x'.repeat(81) })).body).toMatchObject({ error: { details: { fields: { title: 'too_long' } } } });
    expect((await s.patch(sut!.id, {})).body).toMatchObject({ error: { details: { fields: { body: 'required' } } } });
    expect((await s.patch(sut!.id, { title: 'Qatiq', bought: true })).body).toMatchObject({ title: 'Qatiq', boughtBy: s.me });
  });

  it('delete: gone from the list and never a suggestion; done or missing — 404', async () => {
    const s = await fresh();
    const [non] = await s.added(['Non']);
    expect((await call(s.fetch, 'DELETE', `${s.path}/items/${non!.id}`)).status).toBe(204);
    expect((await call(s.fetch, 'DELETE', `${s.path}/items/${non!.id}`)).status).toBe(404);
    expect((await s.patch(non!.id, { bought: true })).status).toBe(404);
    const [again] = await s.added(['Non']);
    await call(s.fetch, 'DELETE', `${s.path}/items/${again!.id}`);
    expect((await s.list()).frequent).toEqual([]);
  });
});

describe('shopping list: recording', () => {
  it('one expense as the requester, default note in list order, things done (unbought ones bought by me)', async () => {
    const s = await fresh();
    const [non, sut, tuxum] = await s.added(['Non', 'Sut', 'Tuxum']);
    await s.patch(tuxum!.id, { bought: true });
    const res = await s.record({ itemIds: [tuxum!.id, non!.id] });
    expect(res.status).toBe(201);
    const tx = res.body as unknown as Transaction;
    expect(tx).toMatchObject({ type: 'expense', amountMinor: 5_000_000, accountId: s.cash.id, categoryId: s.food.id, memberId: s.me, createdBy: s.me, note: 'Non, Tuxum' });
    const list = await s.list();
    expect(list.items.map((i) => i.id)).toEqual([sut!.id]);
    expect(list.lastRecord).toEqual({ accountId: s.cash.id, categoryId: s.food.id });
    // A repeat with the same clientId: that transaction, 200, the list untouched.
    const replay = await s.record({ itemIds: [sut!.id] });
    expect(replay).toEqual({ status: 200, body: tx });
    expect((await s.list()).items.map((i) => i.id)).toEqual([sut!.id]);
    // The same key with other fields: createTransaction's 409.
    expect((await s.record({ itemIds: [sut!.id], amountMinor: 1 })).body).toMatchObject({ error: { code: 'conflict' } });
  });

  it('a thing no longer on the list: 409 items_changed with those ids, nothing written', async () => {
    const s = await fresh();
    const [non, sut] = await s.added(['Non', 'Sut']);
    await call(s.fetch, 'DELETE', `${s.path}/items/${sut!.id}`);
    const res = await s.record({ itemIds: [non!.id, sut!.id, 999_999] });
    expect(res.status).toBe(409);
    expect(res.body).toMatchObject({ error: { code: 'items_changed', details: { itemIds: [sut!.id, 999_999] } } });
    expect((await call(s.fetch, 'GET', `/api/v1/households/${s.hid}/transactions`)).body!.items).toEqual([]);
    expect((await s.list()).items.map((i) => i.id)).toEqual([non!.id]);
  });

  it('createTransaction’s checks and field names; nothing is done when they fail', async () => {
    const s = await fresh();
    const [non] = await s.added(['Non']);
    expect((await s.record({ itemIds: [non!.id], categoryId: s.income.id })).status).toBe(422);
    expect((await s.record({ itemIds: [non!.id], accountId: 999_999 })).status).toBeGreaterThanOrEqual(400);
    expect((await s.record({ itemIds: [non!.id], note: 'x'.repeat(501) })).body).toMatchObject({ error: { details: { fields: { note: 'invalid' } } } });
    expect((await s.list()).items).toHaveLength(1);
  });

  it('itemIds and clientId are checked', async () => {
    const s = await fresh();
    const [non] = await s.added(['Non']);
    const field = async (body: Record<string, unknown>) => ((await s.record(body)).body as { error: { details: { fields: Record<string, string> } } }).error.details.fields;
    expect(await field({ itemIds: [] })).toEqual({ itemIds: 'required' });
    expect(await field({ itemIds: Array.from({ length: 101 }, (_, i) => i + 1) })).toEqual({ itemIds: 'too_many' });
    expect(await field({ itemIds: [non!.id, non!.id] })).toEqual({ itemIds: 'invalid' });
    expect(await field({ itemIds: [non!.id], clientId: undefined })).toEqual({ clientId: 'required' });
    expect(await field({ itemIds: [non!.id], clientId: 'abc' })).toEqual({ clientId: 'invalid' });
  });

  it('note: "" — none; given — as is; long default — 499 characters and "…"', async () => {
    const s = await fresh();
    const [a] = await s.added(['Non']);
    expect(((await s.record({ itemIds: [a!.id], note: '' })).body as unknown as Transaction).note).toBe('');
    const [b] = await s.added(['Sut']);
    expect(((await s.record({ itemIds: [b!.id], note: 'Bozordan', clientId: UUID(2) })).body as unknown as Transaction).note).toBe('Bozordan');
    const long = await s.added(Array.from({ length: 10 }, (_, i) => `${i}${'x'.repeat(59)}`));
    const note = ((await s.record({ itemIds: long.map((i) => i.id), clientId: UUID(3) })).body as unknown as Transaction).note;
    expect([...note]).toHaveLength(500);
    expect(note.endsWith('…')).toBe(true);
  });

  it('lastRecord: mine only, and not once the expense is deleted', async () => {
    const s = await fresh();
    const [a, b] = await s.added(['Non', 'Sut']);
    const first = (await s.record({ itemIds: [a!.id] })).body as unknown as Transaction;
    const second = (await s.record({ itemIds: [b!.id], clientId: UUID(2) })).body as unknown as Transaction;
    expect((await s.list()).lastRecord).toEqual({ accountId: s.cash.id, categoryId: s.food.id });
    await call(s.fetch, 'DELETE', `/api/v1/households/${s.hid}/transactions/${second.id}`);
    expect((await s.list()).lastRecord).toEqual({ accountId: s.cash.id, categoryId: s.food.id });
    await call(s.fetch, 'DELETE', `/api/v1/households/${s.hid}/transactions/${first.id}`);
    expect((await s.list()).lastRecord).toBeNull();
  });
});

describe('shopping list: clearing', () => {
  it('bought things leave the list without a transaction and count for suggestions', async () => {
    const s = await fresh();
    for (let round = 0; round < 2; round++) {
      const [non, sut] = await s.added(['Non', 'Sut']);
      await s.patch(non!.id, { bought: true });
      const notBought = await call(s.fetch, 'POST', `${s.path}/clear`, { itemIds: [non!.id, sut!.id] });
      expect(notBought.status).toBe(409);
    expect(notBought.body).toMatchObject({ error: { code: 'items_changed', details: { itemIds: [sut!.id] } } });
      expect((await call(s.fetch, 'POST', `${s.path}/clear`, { itemIds: [non!.id] })).status).toBe(204);
      expect((await call(s.fetch, 'POST', `${s.path}/clear`, { itemIds: [non!.id] })).body).toMatchObject({ error: { code: 'items_changed', details: { itemIds: [non!.id] } } });
      await call(s.fetch, 'DELETE', `${s.path}/items/${sut!.id}`);
    }
    expect((await call(s.fetch, 'GET', `/api/v1/households/${s.hid}/transactions`)).body!.items).toEqual([]);
    expect(await s.list()).toEqual({ items: [], frequent: ['Non'], lastRecord: null });
  });
});
