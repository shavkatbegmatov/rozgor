/**
 * In-memory fake of the API contract for `VITE_API_MOCK=1` development and for tests.
 * Imported dynamically behind a build-time constant in main.tsx, so it is absent from production
 * bundles (verified by searching dist/ for its strings after `npm run build`).
 *
 * Behaviour:
 *  - starts signed out; config has a bot and dev login enabled
 *  - login links carry a random two-digit matchCode and approve on the 3rd poll
 *    (append `?mock-login=reject` — cancelled or wrong number — or `expire` to the page URL)
 *  - Telegram auth accepts any non-empty initData
 *  - `seeded: true` (dev default; `?mock-seed=empty` turns it off) gives a lived-in household:
 *    five members, UZS and USD accounts, six weeks of transactions; otherwise the user has no
 *    households and onboarding is reachable
 *  - `role` (`?mock-role=adult|proxy|viewer`) sets the signed-in user's role in that household
 *  - ledger rules follow the contract closely enough to exercise the UI: role table (opening /
 *    adjustment rows need owner/adult), clientId idempotency and 409 conflict, transfer/currency rules
 *    (moving a transaction to another currency needs the amount), archived accounts and categories
 *    (archiving a parent archives its children), household limits (409 limit_reached), last_owner, invites
 *  - `latencyMs` may be a function of the request, so tests can stagger responses (e.g. a mutation
 *    answers at once while some refetches arrive before others)
 */
import { can, type Capability } from '../features/households/permissions';
import type { components } from './schema';

type S = components['schemas'];
type Role = S['Role'];
type Body = Record<string, unknown>;

export interface MockRequestInfo {
  method: string;
  /** Path without the query string, e.g. `/api/v1/households/100/transactions/5`. */
  path: string;
}

export interface MockOptions {
  /** Fixed delay per response, or a function of the request to stagger responses. */
  latencyMs?: number | ((request: MockRequestInfo) => number);
  seeded?: boolean;
  role?: Exclude<Role, 'child'>;
  signedIn?: boolean;
  now?: () => Date;
}

interface Ledger {
  accounts: S['Account'][];
  categories: S['Category'][];
  txs: S['Transaction'][];
  invites: (S['Invite'] & { revoked: boolean })[];
  clientIds: Map<string, number>;
}

function json(status: number, body: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
  });
}

function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}

const notFound = () => error(404, 'not_found', 'Topilmadi');
const invalid = (field: string, reason = 'invalid') =>
  error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields: { [field]: reason } });
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');

const delay = (ms: number) => new Promise((r) => setTimeout(r, ms));
const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);
const isStr = (v: unknown): v is string => typeof v === 'string';

/** The contract's "Chegaralar". */
const LIMITS = { accounts: 100, categories: 300, members: 50, invites: 20, txAmount: 10_000_000_000_000, balance: 9_000_000_000_000_000 };
const limitReached = (what: string) => error(409, 'limit_reached', 'Chegara', { limit: what });
const outOfRange = (field: string) => invalid(field, 'out_of_range');

function toHousehold(detail: S['HouseholdDetail']): S['Household'] {
  const { members, ...rest } = detail;
  return { ...rest, memberCount: members.length };
}

/** Deterministic PRNG (mulberry32) so the seeded household looks the same on every reload. */
function prng(seed: number) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const TASHKENT_OFFSET_MS = 5 * 3600_000; // UTC+5, no DST

const DEFAULT_EXPENSE: [string, string, string, string[]?][] = [
  ['food', 'Oziq-ovqat', 'basket', ['Bozor', 'Supermarket', 'Non va sut']],
  ['cafe', 'Kafe va restoran', 'restaurant'],
  ['transport', 'Transport', 'bus', ['Taksi', 'Yoqilgʻi']],
  ['utilities', 'Kommunal', 'bolt', ['Gaz', 'Elektr']],
  ['internet', 'Aloqa va internet', 'wifi'],
  ['home', 'Uy-roʻzgʻor', 'home'],
  ['clothes', 'Kiyim-kechak', 'shirt'],
  ['health', 'Salomatlik', 'health'],
  ['kids', 'Bolalar', 'baby'],
  ['education', 'Taʼlim', 'education'],
  ['celebrations', 'Toʻy va marosimlar', 'party'],
  ['gifts', 'Sovgʻalar', 'gift'],
  ['charity', 'Xayriya', 'charity'],
  ['fun', 'Dam olish', 'fun'],
  ['beauty', 'Goʻzallik', 'beauty'],
  ['credit', 'Kredit va qarz', 'credit'],
  ['other', 'Boshqa', 'more'],
];
const DEFAULT_INCOME: [string, string, string][] = [
  ['salary', 'Ish haqi', 'salary'],
  ['business', 'Biznes', 'business'],
  ['pension', 'Pensiya', 'pension'],
  ['gift_income', 'Sovgʻa', 'gift'],
  ['other_income', 'Boshqa daromad', 'more'],
];

export function createMockFetch(options: MockOptions = {}) {
  const latency = options.latencyMs ?? 250;
  const latencyFor = (request: Request) =>
    typeof latency === 'function' ? latency({ method: request.method.toUpperCase(), path: new URL(request.url).pathname }) : latency;
  const clock = options.now ?? (() => new Date());
  const nowIso = () => clock().toISOString();
  let nextId = 100;
  const id = () => nextId++;

  const state = {
    signedIn: options.signedIn ?? false,
    user: {
      id: 1,
      firstName: 'Dilnoza',
      lastName: 'Karimova',
      username: 'dilnoza',
      photoUrl: null,
      locale: 'uz',
      timezone: 'Asia/Tashkent',
      defaultHouseholdId: null,
    } as S['User'],
    households: [] as S['HouseholdDetail'][],
    ledgers: new Map<number, Ledger>(),
    links: new Map<string, { polls: number; expiresAt: number }>(),
  };

  const loginMode = typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('mock-login') : null;

  // ── Ledger helpers ───────────────────────────────────────────────────────

  function ledgerOf(hid: number): Ledger {
    let l = state.ledgers.get(hid);
    if (!l) {
      l = { accounts: [], categories: [], txs: [], invites: [], clientIds: new Map() };
      state.ledgers.set(hid, l);
    }
    return l;
  }

  function addDefaultCategories(hid: number) {
    const l = ledgerOf(hid);
    let order = 0;
    const push = (kind: S['CategoryKind'], key: string | null, name: string, icon: string, parentId: number | null) => {
      const c: S['Category'] = { id: id(), kind, parentId, name, icon, systemKey: key, sortOrder: order++, archived: false };
      l.categories.push(c);
      return c;
    };
    for (const [key, name, icon, children] of DEFAULT_EXPENSE) {
      const parent = push('expense', key, name, icon, null);
      for (const child of children ?? []) push('expense', null, child, icon, parent.id);
    }
    for (const [key, name, icon] of DEFAULT_INCOME) push('income', key, name, icon, null);
  }

  function addAccount(hid: number, a: Omit<S['Account'], 'id' | 'balanceMinor' | 'sortOrder' | 'archived' | 'createdAt'> & { archived?: boolean }) {
    const l = ledgerOf(hid);
    const account: S['Account'] = {
      ...a,
      id: id(),
      balanceMinor: 0,
      sortOrder: l.accounts.length,
      archived: a.archived ?? false,
      createdAt: nowIso(),
    };
    l.accounts.push(account);
    return account;
  }

  function balances(hid: number): Map<number, number> {
    const map = new Map<number, number>();
    const add = (accountId: number, amount: number) => map.set(accountId, (map.get(accountId) ?? 0) + amount);
    for (const tx of ledgerOf(hid).txs) {
      if (tx.type === 'expense') add(tx.accountId, -tx.amountMinor);
      else if (tx.type === 'income' || tx.type === 'opening' || tx.type === 'adjustment') add(tx.accountId, tx.amountMinor);
      else if (tx.type === 'transfer' && tx.toAccountId !== null) {
        add(tx.accountId, -tx.amountMinor);
        add(tx.toAccountId, tx.toAmountMinor ?? tx.amountMinor);
      }
    }
    return map;
  }

  function withBalance(hid: number, accounts: S['Account'][]): S['Account'][] {
    const b = balances(hid);
    return accounts.map((a) => ({ ...a, balanceMinor: b.get(a.id) ?? 0 }));
  }

  /** Balances after applying `next` (replacing `replaced`) must stay within ±9·10^15. */
  function checkBalances(hid: number, next: Pick<S['Transaction'], 'type' | 'amountMinor' | 'accountId' | 'toAccountId' | 'toAmountMinor'>, replaced: S['Transaction'] | null): Response | null {
    const b = balances(hid);
    const add = (id: number, amount: number) => b.set(id, (b.get(id) ?? 0) + amount);
    const apply = (tx: typeof next, sign: number) => {
      if (tx.type === 'expense') add(tx.accountId, -sign * tx.amountMinor);
      else if (tx.type === 'transfer' && tx.toAccountId !== null) {
        add(tx.accountId, -sign * tx.amountMinor);
        add(tx.toAccountId, sign * (tx.toAmountMinor ?? tx.amountMinor));
      } else add(tx.accountId, sign * tx.amountMinor);
    };
    if (replaced) apply(replaced, -1);
    apply(next, 1);
    for (const value of b.values()) if (Math.abs(value) > LIMITS.balance) return outOfRange('amountMinor');
    return null;
  }

  function insertTx(hid: number, tx: Omit<S['Transaction'], 'id' | 'createdAt' | 'updatedAt'>): S['Transaction'] {
    const record: S['Transaction'] = { ...tx, id: id(), createdAt: nowIso(), updatedAt: nowIso() };
    ledgerOf(hid).txs.push(record);
    return record;
  }

  function sortedTxs(hid: number): S['Transaction'][] {
    return [...ledgerOf(hid).txs].sort((a, b) =>
      a.occurredAt === b.occurredAt ? b.id - a.id : a.occurredAt < b.occurredAt ? 1 : -1,
    );
  }

  // ── Households ───────────────────────────────────────────────────────────

  function newMember(m: Partial<S['Member']> & Pick<S['Member'], 'displayName' | 'role'>): S['Member'] {
    return {
      id: id(),
      userId: null,
      isVirtual: true,
      isMe: false,
      username: null,
      photoUrl: null,
      joinedAt: nowIso(),
      ...m,
    };
  }

  function createHousehold(body: Body, role: Role = 'owner') {
    const name = isStr(body.name) ? body.name.trim() : '';
    if (!name || name.length > 80) return invalid('name');
    if (state.households.length >= 10) return error(409, 'household_limit', 'Limit');
    const hid = id();
    const me = newMember({
      userId: state.user.id,
      displayName: (isStr(body.displayName) && body.displayName.trim()) || state.user.firstName,
      role,
      isVirtual: false,
      isMe: true,
      username: state.user.username,
    });
    const detail: S['HouseholdDetail'] = {
      id: hid,
      name,
      baseCurrency: isStr(body.baseCurrency) ? body.baseCurrency : 'UZS',
      timezone: isStr(body.timezone) ? body.timezone : state.user.timezone,
      myRole: role,
      myMemberId: me.id,
      memberCount: 1,
      createdAt: nowIso(),
      members: [me],
    };
    state.households.push(detail);
    addDefaultCategories(hid);
    addAccount(hid, { name: 'Naqd pul', type: 'cash', currency: detail.baseCurrency, ownerMemberId: me.id, cardLast4: null });
    return detail;
  }

  function seed(myRole: Exclude<Role, 'child'>) {
    const detail = createHousehold({ name: 'Karimovlar oilasi', displayName: 'Dilnoza' }, myRole);
    if (detail instanceof Response) return;
    const hid = detail.id;
    const l = ledgerOf(hid);
    const me = detail.members[0]!;
    const jasur = newMember({ userId: 2, displayName: 'Jasur', role: myRole === 'owner' ? 'adult' : 'owner', isVirtual: false, username: 'jasur_k' });
    const bobur = newMember({ userId: 3, displayName: 'Bobur', role: 'proxy', isVirtual: false, username: 'bobur_97' });
    const onam = newMember({ displayName: 'Onam', role: 'adult' });
    const sardor = newMember({ displayName: 'Sardor', role: 'child' });
    detail.members.push(jasur, onam, sardor, bobur);
    detail.memberCount = detail.members.length;

    const cash = l.accounts[0]!;
    const humo = addAccount(hid, { name: 'Humo karta', type: 'card', currency: 'UZS', ownerMemberId: me.id, cardLast4: '4417' });
    const uzcard = addAccount(hid, { name: 'Uzcard', type: 'card', currency: 'UZS', ownerMemberId: jasur.id, cardLast4: '8812' });
    const jasurCash = addAccount(hid, { name: 'Naqd pul', type: 'cash', currency: 'UZS', ownerMemberId: jasur.id, cardLast4: null });
    const shared = addAccount(hid, { name: 'Roʻzgʻor uchun', type: 'cash', currency: 'UZS', ownerMemberId: null, cardLast4: null });
    const dollars = addAccount(hid, { name: 'Dollar jamgʻarma', type: 'cash', currency: 'USD', ownerMemberId: null, cardLast4: null });
    const onamCash = addAccount(hid, { name: 'Naqd pul', type: 'cash', currency: 'UZS', ownerMemberId: onam.id, cardLast4: null });
    const sardorCash = addAccount(hid, { name: 'Choʻntak puli', type: 'cash', currency: 'UZS', ownerMemberId: sardor.id, cardLast4: null });
    const visa = addAccount(hid, { name: 'Eski Visa', type: 'card', currency: 'USD', ownerMemberId: jasur.id, cardLast4: '1290', archived: true });
    l.categories.push({ id: id(), kind: 'expense', parentId: null, name: 'Jurnallar', icon: 'book', systemKey: null, sortOrder: 99, archived: true });

    const cat = (name: string) => l.categories.find((c) => c.name === name)!.id;
    const now = clock().getTime();
    const local = new Date(now + TASHKENT_OFFSET_MS);
    const todayStartUtc = Date.UTC(local.getUTCFullYear(), local.getUTCMonth(), local.getUTCDate()) - TASHKENT_OFFSET_MS;
    const at = (daysAgo: number, hour: number, minute = 0) => {
      const t = todayStartUtc - daysAgo * 864e5 + (hour * 60 + minute) * 60_000;
      return new Date(Math.min(t, now - 60_000)).toISOString();
    };
    const base = {
      toAccountId: null,
      toAmountMinor: null,
      toCurrency: null,
      categoryId: null,
      note: '',
      source: 'app' as const,
      createdBy: me.id,
    };
    const DAYS = 44;
    const opening = (a: S['Account'], amount: number) =>
      insertTx(hid, { ...base, type: 'opening', occurredAt: at(DAYS + 1, 9), amountMinor: amount, currency: a.currency, accountId: a.id, memberId: a.ownerMemberId ?? me.id, source: 'system' });
    opening(cash, 125_000_000);
    opening(humo, 480_000_000);
    opening(uzcard, 630_000_000);
    opening(jasurCash, 70_000_000);
    opening(shared, 200_000_000);
    opening(dollars, 120_000);
    opening(onamCash, 45_000_000);
    opening(sardorCash, 5_000_000);
    opening(visa, 3_550);

    const expense = (daysAgo: number, hour: number, minute: number, a: S['Account'], member: S['Member'], category: string, soum: number, note = '') =>
      insertTx(hid, { ...base, type: 'expense', occurredAt: at(daysAgo, hour, minute), amountMinor: soum * 100, currency: a.currency, accountId: a.id, categoryId: cat(category), memberId: member.id, note, source: daysAgo % 5 === 0 ? 'bot' : 'app' });
    const income = (daysAgo: number, a: S['Account'], member: S['Member'], category: string, soum: number, note = '') =>
      insertTx(hid, { ...base, type: 'income', occurredAt: at(daysAgo, 10), amountMinor: soum * 100, currency: a.currency, accountId: a.id, categoryId: cat(category), memberId: member.id, note });
    const transfer = (daysAgo: number, from: S['Account'], to: S['Account'], amount: number, toAmount: number, member: S['Member'], note = '') =>
      insertTx(hid, { ...base, type: 'transfer', occurredAt: at(daysAgo, 13), amountMinor: amount, currency: from.currency, accountId: from.id, toAccountId: to.id, toAmountMinor: toAmount, toCurrency: to.currency, memberId: member.id, note });

    const rnd = prng(42);
    const pick = <T,>(items: readonly T[]) => items[Math.floor(rnd() * items.length)]!;
    const round = (min: number, max: number, step = 1000) => Math.round((min + rnd() * (max - min)) / step) * step;
    const spenders: [S['Account'], S['Member']][] = [
      [cash, me],
      [humo, me],
      [uzcard, jasur],
      [jasurCash, jasur],
      [shared, bobur],
      [onamCash, onam],
    ];
    const daily: [string, number, number, string[]][] = [
      ['Bozor', 40_000, 260_000, ['Chorsu bozori', 'meva-sabzavot', '']],
      ['Non va sut', 8_000, 40_000, ['non, sut', 'qatiq', '']],
      ['Supermarket', 60_000, 420_000, ['Korzinka', 'Makro', '']],
      ['Kafe va restoran', 45_000, 320_000, ['tushlik', 'oila bilan kechki ovqat', '']],
      ['Taksi', 15_000, 60_000, ['Yandex Go', '']],
      ['Uy-roʻzgʻor', 25_000, 180_000, ['kir yuvish kukuni', '']],
      ['Salomatlik', 30_000, 250_000, ['dorixona', '']],
    ];

    for (let d = DAYS; d >= 0; d--) {
      const dayLocal = new Date(todayStartUtc + TASHKENT_OFFSET_MS - d * 864e5);
      const dom = dayLocal.getUTCDate();
      const count = 1 + Math.floor(rnd() * 3);
      for (let i = 0; i < count; i++) {
        const [category, min, max, notes] = pick(daily);
        const [account, member] = pick(spenders);
        expense(d, 8 + Math.floor(rnd() * 13), Math.floor(rnd() * 60), account, member, category, round(min, max), pick(notes));
      }
      if (dom === 5) income(d, uzcard, jasur, 'Ish haqi', 9_500_000, 'oylik');
      if (dom === 20) income(d, humo, me, 'Ish haqi', 6_200_000, 'oylik');
      if (dom === 12) income(d, onamCash, onam, 'Pensiya', 1_800_000);
      if (dom === 10) {
        expense(d, 11, 15, uzcard, jasur, 'Gaz', round(120_000, 260_000), 'Hududgaz');
        expense(d, 11, 20, uzcard, jasur, 'Elektr', round(90_000, 180_000), 'elektr energiya');
      }
      if (dom === 3) expense(d, 9, 0, humo, me, 'Aloqa va internet', 150_000, 'Uzonline');
      if (dayLocal.getUTCDay() === 1) transfer(d, uzcard, shared, 100_000_000, 100_000_000, jasur, 'haftalik roʻzgʻor puli');
      if (d === 18) expense(d, 15, 40, dollars, me, 'Sovgʻalar', 45, 'tugʻilgan kun sovgʻasi');
      if (d === 9) transfer(d, dollars, cash, 10_000, 126_800_000, me, 'dollar almashtirildi');
      if (d === 7) expense(d, 17, 5, sardorCash, sardor, 'Bolalar', 25_000, 'maktab oshxonasi');
      // 23:30 local: still the same local day although it is 18:30 UTC.
      if (d === 2) expense(d, 23, 30, cash, me, 'Non va sut', 12_000, 'kechki non');
    }
    insertTx(hid, { ...base, type: 'adjustment', occurredAt: at(6, 21), amountMinor: -1_500_000, currency: 'UZS', accountId: cash.id, memberId: me.id, note: 'hamyonni sanab chiqdim', source: 'app' });

    l.invites.push({ id: id(), role: 'viewer', memberId: null, expiresAt: new Date(now + 2 * 864e5).toISOString(), maxUses: 1, usedCount: 0, createdAt: nowIso(), revoked: false });
  }

  if (options.seeded) seed(options.role ?? 'owner');

  // ── Transaction validation (createTransaction / updateTransaction) ─────────

  type TxDraft = {
    type: S['TransactionType'];
    amountMinor: unknown;
    accountId: unknown;
    categoryId?: unknown;
    toAccountId?: unknown;
    toAmountMinor?: unknown;
    occurredAt?: unknown;
    memberId?: unknown;
    note?: unknown;
  };

  function checkTx(h: S['HouseholdDetail'], draft: TxDraft, original: S['Transaction'] | null): Response | Omit<S['Transaction'], 'id' | 'createdAt' | 'updatedAt' | 'source' | 'createdBy'> {
    const l = ledgerOf(h.id);
    const balanceEntry = draft.type === 'opening' || draft.type === 'adjustment';
    if (!isInt(draft.amountMinor) || (balanceEntry ? draft.amountMinor === 0 : draft.amountMinor < 1)) return invalid('amountMinor');
    if (Math.abs(draft.amountMinor) > LIMITS.txAmount) return outOfRange('amountMinor');
    const account = l.accounts.find((a) => a.id === draft.accountId);
    if (!account) return invalid('accountId', 'unknown');
    if (account.archived && account.id !== original?.accountId) return error(422, 'archived', 'Hisob arxivlangan');
    const occurredAt = draft.occurredAt === undefined ? nowIso() : draft.occurredAt;
    if (!isStr(occurredAt) || Number.isNaN(Date.parse(occurredAt))) return invalid('occurredAt');
    if (Date.parse(occurredAt) > clock().getTime() + 864e5) return invalid('occurredAt', 'future');
    const memberId = draft.memberId === undefined ? h.myMemberId : draft.memberId;
    if (!h.members.some((m) => m.id === memberId) && memberId !== original?.memberId) return invalid('memberId', 'unknown');
    const note = draft.note === undefined ? '' : draft.note;
    if (!isStr(note) || note.length > 500) return invalid('note');

    let categoryId: number | null = null;
    let toAccountId: number | null = null;
    let toAmountMinor: number | null = null;
    let toCurrency: string | null = null;
    if (draft.type === 'expense' || draft.type === 'income') {
      const category = l.categories.find((c) => c.id === draft.categoryId);
      if (!category || category.kind !== draft.type) return invalid('categoryId');
      if (category.archived && category.id !== original?.categoryId) return error(422, 'archived', 'Toifa arxivlangan');
      categoryId = category.id;
    } else if (draft.type === 'transfer') {
      const to = l.accounts.find((a) => a.id === draft.toAccountId);
      if (!to || to.id === account.id) return invalid('toAccountId');
      if (to.archived && to.id !== original?.toAccountId) return error(422, 'archived', 'Hisob arxivlangan');
      toAccountId = to.id;
      toCurrency = to.currency;
      if (to.currency !== account.currency) {
        if (!isInt(draft.toAmountMinor) || draft.toAmountMinor < 1) return error(422, 'currency_mismatch', 'Valyutalar har xil');
        toAmountMinor = draft.toAmountMinor;
      } else {
        if (draft.toAmountMinor !== undefined && draft.toAmountMinor !== draft.amountMinor) return invalid('toAmountMinor');
        toAmountMinor = draft.amountMinor;
      }
    }
    return {
      type: draft.type,
      occurredAt: new Date(occurredAt).toISOString(),
      amountMinor: draft.amountMinor,
      currency: account.currency,
      accountId: account.id,
      toAccountId,
      toAmountMinor,
      toCurrency,
      categoryId,
      memberId: memberId as number,
      note,
    };
  }

  // ── Router ───────────────────────────────────────────────────────────────

  function householdRoutes(h: S['HouseholdDetail'], rest: string, method: string, body: Body, url: URL): Response {
    const hid = h.id;
    const l = ledgerOf(hid);
    const need = (capability: Capability) => (can(h.myRole, capability) ? null : forbidden());
    let m: RegExpExecArray | null;

    if (rest === '' && method === 'GET') return json(200, { ...h, memberCount: h.members.length });
    if (rest === '' && method === 'PATCH') {
      const denied = need('household.manage');
      if (denied) return denied;
      if (body.name !== undefined) {
        if (!isStr(body.name) || !body.name.trim() || body.name.length > 80) return invalid('name');
        h.name = body.name.trim();
      }
      if (body.timezone !== undefined) {
        if (!isStr(body.timezone)) return invalid('timezone');
        h.timezone = body.timezone;
      }
      return json(200, h);
    }

    // Members
    if (rest === '/members' && method === 'POST') {
      const denied = need('household.manage');
      if (denied) return denied;
      if (h.members.length >= LIMITS.members) return limitReached('members');
      const name = isStr(body.displayName) ? body.displayName.trim() : '';
      if (!name || name.length > 60) return invalid('displayName');
      const role = body.role === undefined ? 'adult' : body.role;
      if (role !== 'adult' && role !== 'child') return invalid('role');
      const member = newMember({ displayName: name, role });
      h.members.push(member);
      h.memberCount = h.members.length;
      addAccount(hid, { name: 'Naqd pul', type: 'cash', currency: h.baseCurrency, ownerMemberId: member.id, cardLast4: null });
      return json(201, member);
    }
    if ((m = /^\/members\/(\d+)$/.exec(rest))) {
      const target = h.members.find((x) => x.id === Number(m![1]));
      if (!target) return notFound();
      const owners = h.members.filter((x) => x.role === 'owner').length;
      if (method === 'PATCH') {
        const denied = need('household.manage');
        if (denied) return denied;
        if (target.role === 'owner' && !target.isMe) return forbidden();
        if (body.displayName !== undefined) {
          if (!isStr(body.displayName) || !body.displayName.trim() || body.displayName.length > 60) return invalid('displayName');
        }
        if (body.role !== undefined) {
          const allowed: Role[] = target.isVirtual ? ['adult', 'child'] : ['owner', 'adult', 'viewer', 'proxy'];
          if (!allowed.includes(body.role as Role)) return invalid('role');
          if (target.role === 'owner' && body.role !== 'owner' && owners <= 1) return error(409, 'last_owner', 'Oxirgi boshliq');
        }
        if (isStr(body.displayName)) target.displayName = body.displayName.trim();
        if (body.role !== undefined) target.role = body.role as Role;
        if (target.isMe) h.myRole = target.role;
        return json(200, target);
      }
      if (method === 'DELETE') {
        if (!target.isMe) {
          const denied = need('household.manage');
          if (denied) return denied;
          if (target.role === 'owner') return forbidden();
        } else if (target.role === 'owner' && owners <= 1) {
          return error(409, 'last_owner', 'Oxirgi boshliq');
        }
        h.members = h.members.filter((x) => x.id !== target.id);
        h.memberCount = h.members.length;
        if (target.isMe) state.households = state.households.filter((x) => x.id !== hid);
        return json(204, undefined);
      }
    }

    // Invites
    if (rest === '/invites' || /^\/invites\/\d+$/.test(rest)) {
      const denied = need('household.manage');
      if (denied) return denied;
    }
    if (rest === '/invites' && method === 'GET') {
      const now = clock().getTime();
      const active = l.invites.filter((i) => !i.revoked && Date.parse(i.expiresAt) > now && i.usedCount < i.maxUses);
      return json(200, { items: active.map(({ revoked: _r, ...i }) => i) });
    }
    if (rest === '/invites' && method === 'POST') {
      const now = clock().getTime();
      if (l.invites.filter((i) => !i.revoked && Date.parse(i.expiresAt) > now && i.usedCount < i.maxUses).length >= LIMITS.invites) return limitReached('invites');
      if (body.role !== 'adult' && body.role !== 'viewer' && body.role !== 'proxy') return invalid('role');
      let memberId: number | null = null;
      if (body.memberId !== undefined) {
        const target = h.members.find((x) => x.id === body.memberId);
        if (!target || !target.isVirtual) return invalid('memberId');
        memberId = target.id;
      }
      const hours = body.expiresInHours === undefined ? 72 : body.expiresInHours;
      if (!isInt(hours) || hours < 1 || hours > 168) return invalid('expiresInHours');
      const maxUses = memberId !== null ? 1 : body.maxUses === undefined ? 1 : body.maxUses;
      if (!isInt(maxUses) || maxUses < 1 || maxUses > 20) return invalid('maxUses');
      const invite: Ledger['invites'][number] = {
        id: id(),
        role: body.role,
        memberId,
        expiresAt: new Date(clock().getTime() + hours * 3600_000).toISOString(),
        maxUses,
        usedCount: 0,
        createdAt: nowIso(),
        revoked: false,
      };
      l.invites.push(invite);
      const token = Math.random().toString(36).slice(2, 14);
      const { revoked: _r, ...rest2 } = invite;
      return json(201, { ...rest2, link: `https://t.me/rozgor_dev_bot?start=join_${token}` });
    }
    if ((m = /^\/invites\/(\d+)$/.exec(rest)) && method === 'DELETE') {
      const invite = l.invites.find((i) => i.id === Number(m![1]) && !i.revoked);
      if (!invite) return notFound();
      invite.revoked = true;
      return json(204, undefined);
    }

    // Everything below is the ledger: children (phase 1) have no access at all.
    const read = need('ledger.read');
    if (read) return read;

    // Accounts
    if (rest === '/accounts' && method === 'GET') {
      const includeArchived = url.searchParams.get('includeArchived') === 'true';
      const list = l.accounts.filter((a) => includeArchived || !a.archived).sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id);
      return json(200, { items: withBalance(hid, list) });
    }
    if (rest === '/accounts' && method === 'POST') {
      const denied = need('ledger.manage');
      if (denied) return denied;
      if (l.accounts.length >= LIMITS.accounts) return limitReached('accounts');
      const name = isStr(body.name) ? body.name.trim() : '';
      if (!name || name.length > 60) return invalid('name');
      const types = ['cash', 'card', 'deposit', 'ewallet', 'other'];
      if (!isStr(body.type) || !types.includes(body.type)) return invalid('type');
      const currency = body.currency === undefined ? h.baseCurrency : body.currency;
      if (!isStr(currency) || !/^[A-Z]{3}$/.test(currency)) return invalid('currency');
      const owner = body.ownerMemberId ?? null;
      if (owner !== null && !h.members.some((x) => x.id === owner)) return invalid('ownerMemberId');
      if (body.cardLast4 !== undefined && (body.type !== 'card' || !isStr(body.cardLast4) || !/^\d{4}$/.test(body.cardLast4))) return invalid('cardLast4');
      const opening = body.openingBalanceMinor === undefined ? 0 : body.openingBalanceMinor;
      if (!isInt(opening)) return invalid('openingBalanceMinor');
      const account = addAccount(hid, {
        name,
        type: body.type as S['AccountType'],
        currency,
        ownerMemberId: owner as number | null,
        cardLast4: isStr(body.cardLast4) ? body.cardLast4 : null,
      });
      if (opening !== 0) {
        insertTx(hid, { type: 'opening', occurredAt: nowIso(), amountMinor: opening, currency, accountId: account.id, toAccountId: null, toAmountMinor: null, toCurrency: null, categoryId: null, memberId: (owner as number | null) ?? h.myMemberId, note: '', source: 'system', createdBy: h.myMemberId });
      }
      return json(201, withBalance(hid, [account])[0]);
    }
    if ((m = /^\/accounts\/(\d+)(\/adjust)?$/.exec(rest))) {
      const account = l.accounts.find((a) => a.id === Number(m![1]));
      if (!account) return notFound();
      const denied = need('ledger.manage');
      if (denied) return denied;
      if (m[2] && method === 'POST') {
        if (!isInt(body.actualBalanceMinor)) return invalid('actualBalanceMinor');
        if (body.note !== undefined && (!isStr(body.note) || body.note.length > 500)) return invalid('note');
        const diff = body.actualBalanceMinor - (balances(hid).get(account.id) ?? 0);
        const transaction =
          diff === 0
            ? null
            : insertTx(hid, { type: 'adjustment', occurredAt: nowIso(), amountMinor: diff, currency: account.currency, accountId: account.id, toAccountId: null, toAmountMinor: null, toCurrency: null, categoryId: null, memberId: h.myMemberId, note: isStr(body.note) ? body.note : '', source: 'app', createdBy: h.myMemberId });
        return json(200, { account: withBalance(hid, [account])[0], transaction });
      }
      if (!m[2] && method === 'PATCH') {
        if (body.name !== undefined && (!isStr(body.name) || !body.name.trim() || body.name.length > 60)) return invalid('name');
        if (body.ownerMemberId !== undefined && body.ownerMemberId !== null && !h.members.some((x) => x.id === body.ownerMemberId)) return invalid('ownerMemberId');
        if (body.cardLast4 !== undefined && body.cardLast4 !== null && (account.type !== 'card' || !isStr(body.cardLast4) || !/^\d{4}$/.test(body.cardLast4))) return invalid('cardLast4');
        if (body.archived !== undefined && typeof body.archived !== 'boolean') return invalid('archived');
        if (isStr(body.name)) account.name = body.name.trim();
        if (body.ownerMemberId !== undefined) account.ownerMemberId = body.ownerMemberId as number | null;
        if (body.cardLast4 !== undefined) account.cardLast4 = body.cardLast4;
        if (isInt(body.sortOrder)) account.sortOrder = body.sortOrder;
        if (typeof body.archived === 'boolean') account.archived = body.archived;
        return json(200, withBalance(hid, [account])[0]);
      }
    }

    // Categories
    if (rest === '/categories' && method === 'GET') {
      const includeArchived = url.searchParams.get('includeArchived') === 'true';
      const kindOrder = (k: string) => (k === 'expense' ? 0 : 1);
      const list = l.categories
        .filter((c) => includeArchived || !c.archived)
        .sort((a, b) => kindOrder(a.kind) - kindOrder(b.kind) || a.sortOrder - b.sortOrder || a.id - b.id);
      return json(200, { items: list });
    }
    const checkParent = (parentId: unknown, kind: string, selfId?: number) => {
      if (parentId === undefined || parentId === null) return true;
      const parent = l.categories.find((c) => c.id === parentId);
      return !!parent && parent.parentId === null && parent.kind === kind && parent.id !== selfId;
    };
    if (rest === '/categories' && method === 'POST') {
      const denied = need('ledger.manage');
      if (denied) return denied;
      if (l.categories.length >= LIMITS.categories) return limitReached('categories');
      if (body.kind !== 'expense' && body.kind !== 'income') return invalid('kind');
      const name = isStr(body.name) ? body.name.trim() : '';
      if (!name || name.length > 60) return invalid('name');
      const icon = body.icon === undefined ? 'tag' : body.icon;
      if (!isStr(icon) || !/^[a-z0-9-]{1,40}$/.test(icon)) return invalid('icon');
      if (!checkParent(body.parentId, body.kind)) return invalid('parentId');
      const category: S['Category'] = { id: id(), kind: body.kind, parentId: (body.parentId as number | undefined) ?? null, name, icon, systemKey: null, sortOrder: l.categories.length, archived: false };
      l.categories.push(category);
      return json(201, category);
    }
    if ((m = /^\/categories\/(\d+)$/.exec(rest)) && method === 'PATCH') {
      const category = l.categories.find((c) => c.id === Number(m![1]));
      if (!category) return notFound();
      const denied = need('ledger.manage');
      if (denied) return denied;
      if (body.name !== undefined && (!isStr(body.name) || !body.name.trim() || body.name.length > 60)) return invalid('name');
      if (body.icon !== undefined && (!isStr(body.icon) || !/^[a-z0-9-]{1,40}$/.test(body.icon))) return invalid('icon');
      if (body.parentId !== undefined) {
        if (!checkParent(body.parentId, category.kind, category.id)) return invalid('parentId');
        if (body.parentId !== null && l.categories.some((c) => c.parentId === category.id)) return invalid('parentId', 'has_children');
      }
      if (body.archived !== undefined && typeof body.archived !== 'boolean') return invalid('archived');
      const parentId = body.parentId === undefined ? category.parentId : (body.parentId as number | null);
      const parent = l.categories.find((c) => c.id === parentId);
      // A subcategory cannot be restored (or stay active) under an archived parent.
      if (body.archived === false && parent?.archived) return error(422, 'archived', 'Ota toifa arxivlangan');
      if (isStr(body.name)) category.name = body.name.trim();
      if (isStr(body.icon)) category.icon = body.icon;
      if (body.parentId !== undefined) category.parentId = body.parentId as number | null;
      if (isInt(body.sortOrder)) category.sortOrder = body.sortOrder;
      if (typeof body.archived === 'boolean') {
        category.archived = body.archived;
        // Archiving a parent archives its children; restoring it does not restore them.
        if (body.archived) for (const c of l.categories) if (c.parentId === category.id) c.archived = true;
      }
      return json(200, category);
    }

    // Transactions
    if (rest === '/transactions' && method === 'GET') {
      const q = url.searchParams;
      const limit = q.has('limit') ? Number(q.get('limit')) : 50;
      if (!Number.isInteger(limit) || limit < 1 || limit > 100) return invalid('limit');
      const from = q.get('from');
      const to = q.get('to');
      const type = q.get('type');
      const accountId = q.has('accountId') ? Number(q.get('accountId')) : null;
      const categoryId = q.has('categoryId') ? Number(q.get('categoryId')) : null;
      const memberId = q.has('memberId') ? Number(q.get('memberId')) : null;
      const text = q.get('q')?.toLowerCase() ?? '';
      const categoryIds = categoryId === null ? null : new Set([categoryId, ...l.categories.filter((c) => c.parentId === categoryId).map((c) => c.id)]);
      let items = sortedTxs(hid).filter(
        (tx) =>
          (!from || Date.parse(tx.occurredAt) >= Date.parse(from)) &&
          (!to || Date.parse(tx.occurredAt) < Date.parse(to)) &&
          (!type || tx.type === type) &&
          (accountId === null || tx.accountId === accountId || tx.toAccountId === accountId) &&
          (categoryIds === null || (tx.categoryId !== null && categoryIds.has(tx.categoryId))) &&
          (memberId === null || tx.memberId === memberId) &&
          (!text || tx.note.toLowerCase().includes(text)),
      );
      const cursor = q.get('cursor');
      if (cursor) {
        const [occurredAt, lastId] = atob(cursor).split('|');
        if (!occurredAt || !lastId) return invalid('cursor');
        items = items.filter((tx) => tx.occurredAt < occurredAt || (tx.occurredAt === occurredAt && tx.id < Number(lastId)));
      }
      const page = items.slice(0, limit);
      const last = page[page.length - 1];
      const nextCursor = items.length > limit && last ? btoa(`${last.occurredAt}|${last.id}`) : null;
      return json(200, { items: page, nextCursor });
    }
    if (rest === '/transactions' && method === 'POST') {
      const denied = need('tx.write');
      if (denied) return denied;
      if (body.type !== 'expense' && body.type !== 'income' && body.type !== 'transfer') return invalid('type');
      const clientId = isStr(body.clientId) ? body.clientId : null;
      if (clientId !== null) {
        const existing = l.clientIds.get(clientId);
        const found = existing !== undefined ? l.txs.find((tx) => tx.id === existing) : undefined;
        if (found) {
          // Same key, different request (an edited retry): the client must use a new key.
          const to = l.accounts.find((a) => a.id === body.toAccountId);
          const sameTo = found.type !== 'transfer' || (found.toAccountId === body.toAccountId && found.toAmountMinor === (to && to.currency !== found.currency ? body.toAmountMinor : body.amountMinor));
          const same =
            found.type === body.type &&
            found.amountMinor === body.amountMinor &&
            found.accountId === body.accountId &&
            (found.categoryId ?? undefined) === body.categoryId &&
            sameTo;
          return same ? json(200, found) : error(409, 'conflict', 'clientId boshqa amalga tegishli');
        }
      }
      const checked = checkTx(h, body as TxDraft, null);
      if (checked instanceof Response) return checked;
      const balanceError = checkBalances(hid, checked, null);
      if (balanceError) return balanceError;
      const tx = insertTx(hid, { ...checked, source: 'app', createdBy: h.myMemberId });
      if (clientId !== null) l.clientIds.set(clientId, tx.id);
      return json(201, tx);
    }
    if ((m = /^\/transactions\/(\d+)$/.exec(rest))) {
      const tx = l.txs.find((x) => x.id === Number(m![1]));
      if (!tx) return notFound();
      if (method === 'GET') return json(200, tx);
      const denied = need('tx.write') ?? (tx.type === 'opening' || tx.type === 'adjustment' ? need('ledger.manage') : null);
      if (denied) return denied;
      if (method === 'DELETE') {
        l.txs = l.txs.filter((x) => x.id !== tx.id);
        return json(204, undefined);
      }
      if (method === 'PATCH') {
        if (Object.keys(body).length === 0) return invalid('body', 'empty');
        if (tx.type === 'opening' || tx.type === 'adjustment') {
          const extra = Object.keys(body).filter((k) => !['amountMinor', 'occurredAt', 'note'].includes(k));
          if (extra.length > 0) return invalid(extra[0]!, 'not_editable');
        }
        const merged: TxDraft = {
          type: tx.type,
          amountMinor: body.amountMinor ?? tx.amountMinor,
          accountId: body.accountId ?? tx.accountId,
          categoryId: body.categoryId ?? tx.categoryId,
          toAccountId: body.toAccountId ?? tx.toAccountId,
          toAmountMinor: body.toAmountMinor ?? (tx.type === 'transfer' && tx.currency !== tx.toCurrency ? tx.toAmountMinor : undefined),
          occurredAt: body.occurredAt ?? tx.occurredAt,
          memberId: body.memberId ?? tx.memberId,
          note: body.note ?? tx.note,
        };
        // Same-currency transfer: a new amount moves both sides.
        if (tx.type === 'transfer' && body.toAmountMinor === undefined) {
          const from = l.accounts.find((a) => a.id === merged.accountId);
          const to = l.accounts.find((a) => a.id === merged.toAccountId);
          if (from && to && from.currency === to.currency) merged.toAmountMinor = undefined;
          // A cross-currency destination whose currency changed: the old arrived amount means nothing.
          else if (from && to && to.currency !== tx.toCurrency) merged.toAmountMinor = undefined;
        }
        // Moved to an account in another currency: the amount does not convert by itself.
        const movedTo = l.accounts.find((a) => a.id === merged.accountId);
        if (movedTo && movedTo.currency !== tx.currency && body.amountMinor === undefined) {
          return error(422, 'currency_mismatch', 'Valyuta oʻzgardi: summa kerak');
        }
        const checked = checkTx(h, merged, tx);
        if (checked instanceof Response) return checked;
        const balanceError = checkBalances(hid, checked, tx);
        if (balanceError) return balanceError;
        Object.assign(tx, checked, { updatedAt: nowIso() });
        return json(200, tx);
      }
    }

    if (rest === '/summary' && method === 'GET') {
      const from = url.searchParams.get('from');
      const to = url.searchParams.get('to');
      if (!from || !to || Number.isNaN(Date.parse(from)) || Number.isNaN(Date.parse(to))) return invalid('from');
      const inRange = l.txs.filter(
        (tx) => (tx.type === 'expense' || tx.type === 'income') && Date.parse(tx.occurredAt) >= Date.parse(from) && Date.parse(tx.occurredAt) < Date.parse(to),
      );
      const totals = new Map<string, { currency: string; expenseMinor: number; incomeMinor: number }>();
      const byCategory = new Map<string, { categoryId: number; kind: S['CategoryKind']; currency: string; amountMinor: number; count: number }>();
      const byMember = new Map<string, { memberId: number; currency: string; expenseMinor: number; incomeMinor: number }>();
      for (const tx of inRange) {
        const kind = tx.type as S['CategoryKind'];
        const total = totals.get(tx.currency) ?? { currency: tx.currency, expenseMinor: 0, incomeMinor: 0 };
        if (kind === 'expense') total.expenseMinor += tx.amountMinor;
        else total.incomeMinor += tx.amountMinor;
        totals.set(tx.currency, total);
        const ck = `${tx.categoryId}:${tx.currency}`;
        const c = byCategory.get(ck) ?? { categoryId: tx.categoryId!, kind, currency: tx.currency, amountMinor: 0, count: 0 };
        c.amountMinor += tx.amountMinor;
        c.count += 1;
        byCategory.set(ck, c);
        const mk = `${tx.memberId}:${tx.currency}`;
        const mm = byMember.get(mk) ?? { memberId: tx.memberId, currency: tx.currency, expenseMinor: 0, incomeMinor: 0 };
        if (kind === 'expense') mm.expenseMinor += tx.amountMinor;
        else mm.incomeMinor += tx.amountMinor;
        byMember.set(mk, mm);
      }
      return json(200, {
        totals: [...totals.values()],
        byCategory: [...byCategory.values()].sort((a, b) => b.amountMinor - a.amountMinor),
        byMember: [...byMember.values()],
      });
    }

    return error(404, 'not_found', `mock: ${method} /households/${hid}${rest}`);
  }

  async function handle(request: Request): Promise<Response> {
    const url = new URL(request.url);
    const path = url.pathname;
    const method = request.method.toUpperCase();
    const body = method === 'GET' || method === 'HEAD' || method === 'DELETE' ? {} : ((await request.json().catch(() => ({}))) as Body);
    const authed = state.signedIn;

    if (method === 'GET' && path === '/healthz') return json(200, { status: 'ok', version: 'mock' });
    if (method === 'GET' && path === '/api/v1/config') {
      return json(200, { version: '0.1.0-mock', botUsername: 'rozgor_dev_bot', devLogin: true });
    }

    if (method === 'POST' && path === '/api/v1/auth/telegram') {
      if (typeof body.initData !== 'string' || !body.initData) return error(401, 'invalid_init_data', 'initData');
      state.signedIn = true;
      return json(200, { token: 'mock-token', expiresAt: new Date(Date.now() + 864e5).toISOString(), user: state.user });
    }
    if (method === 'POST' && path === '/api/v1/auth/login-links') {
      const token = `poll-${Math.random().toString(36).slice(2)}`;
      const expiresAt = Date.now() + (loginMode === 'expire' ? 8_000 : 5 * 60_000);
      state.links.set(token, { polls: 0, expiresAt });
      return json(201, {
        deepLink: `https://t.me/rozgor_dev_bot?start=login_${token.slice(5)}`,
        matchCode: String(10 + Math.floor(Math.random() * 90)),
        pollToken: token,
        expiresAt: new Date(expiresAt).toISOString(),
        pollIntervalMs: 2000,
      });
    }
    if (method === 'POST' && path === '/api/v1/auth/login-links/poll') {
      const link = state.links.get(String(body.pollToken));
      if (!link || link.expiresAt < Date.now()) return json(200, { status: 'expired' });
      link.polls += 1;
      if (link.polls < 3 || loginMode === 'expire') return json(200, { status: 'pending' });
      state.links.delete(String(body.pollToken));
      if (loginMode === 'reject') return json(200, { status: 'rejected' });
      state.signedIn = true;
      return json(200, { status: 'approved', user: state.user });
    }
    if (method === 'POST' && path === '/api/v1/auth/dev') {
      state.signedIn = true;
      if (typeof body.firstName === 'string' && body.firstName) state.user = { ...state.user, firstName: body.firstName };
      return json(200, { user: state.user });
    }
    if (method === 'POST' && path === '/api/v1/auth/logout') {
      if (!authed) return error(401, 'unauthorized', 'unauthorized');
      state.signedIn = false;
      return json(204, undefined);
    }

    if (!authed) return error(401, 'unauthorized', 'Kirish talab qilinadi');

    if (path === '/api/v1/me' && method === 'GET') {
      return json(200, { user: state.user, households: state.households.map(toHousehold) });
    }
    if (path === '/api/v1/me' && method === 'PATCH') {
      const next = { ...state.user };
      if (body.locale === 'uz' || body.locale === 'uz-Cyrl' || body.locale === 'ru') next.locale = body.locale;
      if (typeof body.timezone === 'string') next.timezone = body.timezone;
      if (body.defaultHouseholdId !== undefined) {
        if (body.defaultHouseholdId !== null && !state.households.some((h) => h.id === body.defaultHouseholdId)) return invalid('defaultHouseholdId');
        next.defaultHouseholdId = body.defaultHouseholdId as number | null;
      }
      state.user = next;
      return json(200, state.user);
    }
    if (path === '/api/v1/households' && method === 'GET') {
      return json(200, { items: state.households.map(toHousehold) });
    }
    if (path === '/api/v1/households' && method === 'POST') {
      const created = createHousehold(body);
      return created instanceof Response ? created : json(201, created);
    }
    const match = /^\/api\/v1\/households\/(\d+)(\/.*)?$/.exec(path);
    if (match) {
      const household = state.households.find((h) => h.id === Number(match[1]));
      if (!household) return notFound();
      return householdRoutes(household, match[2] ?? '', method, body, url);
    }
    return error(404, 'not_found', `mock: ${method} ${path}`);
  }

  return async (request: Request): Promise<Response> => {
    const ms = latencyFor(request);
    if (ms > 0) await delay(ms);
    return handle(request);
  };
}
