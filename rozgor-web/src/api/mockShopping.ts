/**
 * «Oilaviy xarid roʻyxati» part of the in-memory API fake (see mock.ts): the household's shared
 * shopping list. Loaded only with mock.ts, so it never reaches a production bundle.
 *
 * Rules followed (contract: getShoppingList … clearShoppingItems; titles and keys —
 * features/shopping/shoppingModel.ts, the same functions the screen uses):
 * - Reading — anyone who reads the ledger (a child never gets here: mock.ts answers it 403);
 *   adding, marking, renaming, deleting, recording and clearing — owner, adult, proxy (403 otherwise).
 * - A thing is open (`boughtAt` null), bought, or done (recorded or cleared: off the list, 404 on
 *   access, kept for the suggestions). The list: open by `createdAt`, then `id`; then bought by
 *   `boughtAt`, then `id`. At most 200 things on the list (done ones not counted): more is
 *   `409 limit_reached` (`details.limit: shopping_items`) and nothing is added.
 * - Adding: 1–50 titles, normalised; a title already on the list (by key) or repeated in the request
 *   opens no new row; the answer has one thing per distinct key, in first-occurrence order. One bad
 *   title (`titles.<n>: required | too_long | invalid`) — nothing is added.
 * - Renaming to another thing's key — `422 title: duplicate`; an empty body — `422 body: required`.
 *   `bought: true` on a bought thing changes nothing (the first who marked it stays).
 * - Recording: one expense through createTransaction (mock.ts: its checks, answers and field names;
 *   the member is the requester); the things become done, unbought ones bought by the requester. The
 *   note, unless given: the titles in list order joined with ", " (over 500 characters: 499 and "…");
 *   "" — no note. A known `clientId` answers that transaction (200, or createTransaction's 409) and
 *   leaves the things alone; a thing no longer on the list — `409 items_changed`, `details.itemIds`,
 *   nothing written. Clearing: every thing on the list and bought, else `409 items_changed` with the
 *   others; no transaction.
 * - Suggestions (`frequent`): done in the last 90 days, by key, at least twice, not on the list now;
 *   by count, then the latest done, then the key (the contract leaves that tie open); at most 12; the
 *   title of the latest done one. `lastRecord`: the requester's latest recorded expense that still
 *   exists — its account and category as they are now.
 *
 * Seed (relative to now): five things to buy added by four members, two bought, and four earlier
 * trips (three recorded, one cleared) that give six suggestions. The latest recorded trip is linked to
 * an existing expense of the user's, so the record form opens with its account and category.
 */
import { can } from '../features/households/permissions';
import { ITEMS_PER_RECORD, LIST_MAX, TITLES_PER_ADD, defaultNote, listOrder, normalizeTitle, titleKey, titleProblem } from '../features/shopping/shoppingModel';
import type { components } from './schema';

type S = components['schemas'];
type Body = Record<string, unknown>;
type Item = S['ShoppingItem'];

export const FREQUENT_DAYS = 90;
export const FREQUENT_MIN = 2;
export const FREQUENT_MAX = 12;

export interface ShoppingMockDeps {
  clock: () => Date;
  /** A transaction of the household as stored (lastRecord: the recorded expense, unless deleted). */
  tx: (hid: number, id: number) => S['Transaction'] | undefined;
  /** The transaction an earlier request with this `clientId` wrote, if it still exists. */
  byClientId: (hid: number, clientId: string) => S['Transaction'] | undefined;
  /** createTransaction (mock.ts): writes the expense with its checks and answers. */
  createExpense: (h: S['HouseholdDetail'], body: Body) => Response;
}

/** A row as the server keeps it: the item, and when (and how) it left the list. */
export interface ShoppingRow extends Item {
  key: string;
  /** Recorded or cleared; null while on the list. */
  doneAt: string | null;
  /** The expense it was recorded with (null: cleared, or still on the list). */
  recordTxId: number | null;
  /** The member who recorded it (lastRecord is per member). */
  recordedBy: number | null;
}

/**
 * The «Tez-tez olinadi» rule over the stored rows (contract: getShoppingList `frequent`). Pure, so the
 * tests check it directly.
 */
export function frequentTitles(rows: readonly ShoppingRow[], now: Date): string[] {
  const since = now.getTime() - FREQUENT_DAYS * 864e5;
  const onList = new Set(rows.filter((r) => r.doneAt === null).map((r) => r.key));
  const groups = new Map<string, { count: number; latest: string; latestId: number; title: string }>();
  for (const r of rows) {
    if (r.doneAt === null || !(Date.parse(r.doneAt) >= since) || onList.has(r.key)) continue;
    const g = groups.get(r.key);
    if (!g) groups.set(r.key, { count: 1, latest: r.doneAt, latestId: r.id, title: r.title });
    else {
      g.count += 1;
      if (r.doneAt > g.latest || (r.doneAt === g.latest && r.id > g.latestId)) Object.assign(g, { latest: r.doneAt, latestId: r.id, title: r.title });
    }
  }
  return [...groups]
    .filter(([, g]) => g.count >= FREQUENT_MIN)
    .sort(([ka, a], [kb, b]) => b.count - a.count || (a.latest < b.latest ? 1 : a.latest > b.latest ? -1 : ka < kb ? -1 : ka > kb ? 1 : 0))
    .slice(0, FREQUENT_MAX)
    .map(([, g]) => g.title);
}

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}
function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}
const invalidFields = (fields: Record<string, string>) => error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields });
const invalid = (field: string, reason = 'invalid') => invalidFields({ [field]: reason });
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');
const notFound = () => error(404, 'not_found', 'Topilmadi');
const itemsChanged = (itemIds: number[]) => error(409, 'items_changed', 'Roʻyxat oʻzgargan', { itemIds });
const noContent = () => new Response(null, { status: 204 });
const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);
const isStr = (v: unknown): v is string => typeof v === 'string';
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

const itemOf = (r: ShoppingRow): Item => ({ id: r.id, title: r.title, addedBy: r.addedBy, createdAt: r.createdAt, boughtBy: r.boughtBy, boughtAt: r.boughtAt });

/** `itemIds` of recordShopping and clearShoppingItems: 1–100 distinct ids. */
function checkItemIds(value: unknown): Response | number[] {
  if (!Array.isArray(value) || value.length === 0) return invalid('itemIds', 'required');
  if (value.length > ITEMS_PER_RECORD) return invalid('itemIds', 'too_many');
  if (!value.every((v) => isInt(v) && v > 0) || new Set(value).size !== value.length) return invalid('itemIds');
  return value as number[];
}

export interface ShoppingSeed {
  household: S['HouseholdDetail'];
  me: number;
  jasur: number;
  onam: number;
  bobur: number;
  /** An existing expense of the user's, to stand for the latest recorded trip (or none). */
  lastExpense: S['Transaction'] | null;
}

export function createShoppingMock(deps: ShoppingMockDeps) {
  const rowsOf = new Map<number, ShoppingRow[]>();
  // Its own sequence: the seed adds no shared ids, so the older seeds keep theirs.
  let nextId = 70_000;
  const rows = (hid: number) => {
    let list = rowsOf.get(hid);
    if (!list) rowsOf.set(hid, (list = []));
    return list;
  };
  const nowIso = () => deps.clock().toISOString();
  const onList = (hid: number) => rows(hid).filter((r) => r.doneAt === null);
  const find = (hid: number, id: number) => onList(hid).find((r) => r.id === id);

  function list(h: S['HouseholdDetail']): S['ShoppingList'] {
    const all = rows(h.id);
    const records = all.filter((r) => r.recordedBy === h.myMemberId && r.recordTxId !== null).sort((a, b) => (a.doneAt! < b.doneAt! ? 1 : a.doneAt! > b.doneAt! ? -1 : b.id - a.id));
    let lastRecord: S['ShoppingList']['lastRecord'] = null;
    for (const r of records) {
      const tx = deps.tx(h.id, r.recordTxId!);
      if (tx && tx.accountId !== null && tx.categoryId !== null) {
        lastRecord = { accountId: tx.accountId, categoryId: tx.categoryId };
        break;
      }
    }
    return { items: listOrder(onList(h.id).map(itemOf)), frequent: frequentTitles(all, deps.clock()), lastRecord };
  }

  function add(h: S['HouseholdDetail'], body: Body): Response {
    const titles = body.titles ?? [];
    // Not a list of strings does not decode on the server: 400, as any malformed body.
    if (!Array.isArray(titles) || !titles.every(isStr)) return error(400, 'bad_request', 'Soʻrov notoʻgʻri');
    if (titles.length === 0) return invalid('titles', 'required');
    if (titles.length > TITLES_PER_ADD) return invalid('titles', 'too_many');
    const fields: Record<string, string> = {};
    const normalised = titles.map((raw, n) => {
      const title = normalizeTitle(raw);
      const problem = titleProblem(title);
      if (problem) fields[`titles.${n}`] = problem;
      return title;
    });
    if (Object.keys(fields).length > 0) return invalidFields(fields);
    const current = onList(h.id);
    const byKey = new Map(current.map((r) => [r.key, r]));
    const answer: ShoppingRow[] = [];
    const fresh: ShoppingRow[] = [];
    const at = nowIso();
    for (const title of normalised) {
      const key = titleKey(title);
      if (answer.some((r) => r.key === key)) continue;
      const existing = byKey.get(key);
      if (existing) {
        answer.push(existing);
        continue;
      }
      const row: ShoppingRow = { id: nextId++, title, key, addedBy: h.myMemberId, createdAt: at, boughtBy: null, boughtAt: null, doneAt: null, recordTxId: null, recordedBy: null };
      answer.push(row);
      fresh.push(row);
    }
    if (current.length + fresh.length > LIST_MAX) {
      nextId -= fresh.length;
      return error(409, 'limit_reached', 'Roʻyxat toʻlgan', { limit: 'shopping_items' });
    }
    rows(h.id).push(...fresh);
    return json(200, { items: answer.map(itemOf) });
  }

  function update(h: S['HouseholdDetail'], row: ShoppingRow, body: Body): Response {
    if (body.title === undefined && body.bought === undefined) return invalid('body', 'required');
    let title: string | undefined;
    if (body.title !== undefined) {
      if (!isStr(body.title)) return invalid('title');
      title = normalizeTitle(body.title);
      const problem = titleProblem(title);
      if (problem) return invalid('title', problem);
      const key = titleKey(title);
      if (onList(h.id).some((r) => r.key === key && r.id !== row.id)) return invalid('title', 'duplicate');
    }
    if (body.bought !== undefined && typeof body.bought !== 'boolean') return invalid('bought');
    if (title !== undefined) Object.assign(row, { title, key: titleKey(title) });
    if (body.bought === true && row.boughtAt === null) Object.assign(row, { boughtBy: h.myMemberId, boughtAt: nowIso() });
    if (body.bought === false) Object.assign(row, { boughtBy: null, boughtAt: null });
    return json(200, itemOf(row));
  }

  function record(h: S['HouseholdDetail'], body: Body): Response {
    const ids = checkItemIds(body.itemIds);
    if (ids instanceof Response) return ids;
    if (body.clientId === undefined) return invalid('clientId', 'required');
    if (!isStr(body.clientId) || !UUID.test(body.clientId)) return invalid('clientId');
    if (body.note !== undefined && !isStr(body.note)) return invalid('note');
    const clientId = body.clientId;
    const rowsNow = ids.map((id) => find(h.id, id));
    const titles = listOrder(rowsNow.filter((r): r is ShoppingRow => !!r)).map((i) => i.title);
    const expense: Body = {
      type: 'expense',
      amountMinor: body.amountMinor,
      accountId: body.accountId,
      categoryId: body.categoryId,
      note: isStr(body.note) ? body.note : defaultNote(titles),
      clientId,
      ...(body.occurredAt !== undefined ? { occurredAt: body.occurredAt } : {}),
    };
    // A repeat: createTransaction answers (200 or 409); the things are left alone.
    if (deps.byClientId(h.id, clientId)) return deps.createExpense(h, expense);
    const gone = ids.filter((_, n) => !rowsNow[n]);
    if (gone.length > 0) return itemsChanged(gone);
    const res = deps.createExpense(h, expense);
    if (res.status !== 201) return res;
    const tx = deps.byClientId(h.id, clientId)!;
    const at = nowIso();
    for (const row of rowsNow as ShoppingRow[]) {
      if (row.boughtAt === null) Object.assign(row, { boughtBy: h.myMemberId, boughtAt: at });
      Object.assign(row, { doneAt: at, recordTxId: tx.id, recordedBy: h.myMemberId });
    }
    return res;
  }

  function clear(h: S['HouseholdDetail'], body: Body): Response {
    const ids = checkItemIds(body.itemIds);
    if (ids instanceof Response) return ids;
    const found = ids.map((id) => find(h.id, id));
    const bad = ids.filter((_, n) => !found[n] || found[n].boughtAt === null);
    if (bad.length > 0) return itemsChanged(bad);
    const at = nowIso();
    for (const row of found as ShoppingRow[]) row.doneAt = at;
    return noContent();
  }

  return {
    /** The household's rows (tests and the seed). */
    rows,

    routes(h: S['HouseholdDetail'], rest: string, method: string, body: Body): Response | null {
      if (rest !== '/shopping' && !rest.startsWith('/shopping/')) return null;
      if (rest === '/shopping' && method === 'GET') return json(200, list(h));
      const write = (fn: () => Response) => (can(h.myRole, 'tx.write') ? fn() : forbidden());
      if (rest === '/shopping/items' && method === 'POST') return write(() => add(h, body));
      if (rest === '/shopping/record' && method === 'POST') return write(() => record(h, body));
      if (rest === '/shopping/clear' && method === 'POST') return write(() => clear(h, body));
      const m = /^\/shopping\/items\/(\d+)$/.exec(rest);
      if (m && (method === 'PATCH' || method === 'DELETE')) {
        return write(() => {
          const row = find(h.id, Number(m[1]));
          if (!row) return notFound();
          if (method === 'PATCH') return update(h, row, body);
          rows(h.id).splice(rows(h.id).indexOf(row), 1);
          return noContent();
        });
      }
      return notFound();
    },

    seed({ household, me, jasur, onam, bobur, lastExpense }: ShoppingSeed) {
      const now = deps.clock().getTime();
      const ago = (hours: number) => new Date(now - hours * 3600_000).toISOString();
      const put = (title: string, addedBy: number, createdHours: number, bought?: { by: number; hours: number }) =>
        rows(household.id).push({
          id: nextId++,
          title,
          key: titleKey(title),
          addedBy,
          createdAt: ago(createdHours),
          boughtBy: bought?.by ?? null,
          boughtAt: bought ? ago(bought.hours) : null,
          doneAt: null,
          recordTxId: null,
          recordedBy: null,
        });
      // Earlier trips: what was bought and then recorded (or cleared), `days` ago.
      const trip = (days: number, by: number, txId: number | null, titles: string[]) => {
        for (const title of titles) {
          const at = ago(days * 24 + 2);
          rows(household.id).push({
            id: nextId++,
            title,
            key: titleKey(title),
            addedBy: by,
            createdAt: ago(days * 24 + 30),
            boughtBy: by,
            boughtAt: at,
            doneAt: at,
            recordTxId: txId,
            recordedBy: txId === null ? null : by,
          });
        }
      };
      trip(24, me, null, ['Shakar', 'Un', 'Olma', 'Non', 'Sut']);
      trip(17, jasur, null, ['Yogʻ', 'Olma', 'Qatiq', 'Pomidor']);
      trip(10, jasur, null, ['Guruch', 'Shakar', 'Qatiq', 'Non']);
      trip(3, me, lastExpense?.id ?? null, ['Guruch', 'Yogʻ', 'Pomidor', 'Non', 'Sut']);
      // On the list now.
      put('Sut', me, 26);
      put('Non', onam, 22, { by: jasur, hours: 0.8 });
      put('Kartoshka 3 kg', jasur, 20);
      put('Tuxum (10 ta)', me, 6, { by: me, hours: 0.5 });
      put('Piyoz', onam, 5);
      put('Kir yuvish kukuni', bobur, 3);
      put('Choy', me, 0.7);
    },
  };
}
