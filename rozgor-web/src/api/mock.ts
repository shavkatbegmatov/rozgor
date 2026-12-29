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
 *  - phase 2: counterparties, external debts (balance = sum of linked `debtDeltaMinor`, never below
 *    zero → 422 out_of_range; closed → 422 archived; closing with a balance → 422 not_settled),
 *    internal debts opened by `internalDebt` on transfers / expenses, transfer fees (a linked
 *    `fees` expense deleted with its transfer), purposes, and confirmation (`pending` for a real
 *    member on the other side; confirm / reject by that member only, 409 once decided). The seed
 *    has debts of every kind, one transfer awaiting the signed-in user and one they authored
 *    that was rejected.
 *  - `debt_opening` (an old debt's starting balance: no account, no category, +balance), also from
 *    createDebt's `initial` without `accountId`; `rejectedMine` and `relatedId` list filters;
 *    updateTransaction's `purpose` (null clears), `internalDebt` (lend / repay / null unlinks; absent
 *    keeps the link and recalculates it) and `debtId` (move a movement to another external debt).
 *    Changing the loan link counts like amount or account: the other side is asked again.
 *    A transfer's fee moves with its source account; to another currency → 422 validation_failed
 *    (`accountId: fee_currency`). createDebt's `clientId`: a repeated key returns that debt with 200.
 *  - phase 3 (mockUtilities.ts): properties, utility services with status, meter readings, recurring
 *    rules, `utilityServiceId` / `recurringRuleId` on transactions and their list filters.
 *  - phase 4 (mockPlanning.ts): rates, budgets with their suggestions and the month-end forecast, goals, analytics,
 *    exports, the Telegram group, and eleven months of older history for the charts (balances unchanged).
 *  - phase 5 (mockCircles.ts): family circles, invites, shared pots with entries and positions, and
 *    the gift ledger.
 *  - pocket money (mockPocket.ts): recurring pocket-money rules for a child's wallet, one transfer
 *    per due date ("Oʻtkazish"), skip; the seed has a weekly rule for Sardor due today.
 *  - phase 6: `role: 'child'` (`?mock-role=child`) — the user is Sardor, a child in the Karimovs'
 *    household: a wallet and a "Kopilka" with the goal "Velosiped", entries of his own and one made
 *    by his mother, and pocket money from Jasur waiting for his "Oldim". `secondHousehold`
 *    (`?mock-second=adult`) makes him also the owner of a household of his own. The child sees only
 *    his own wallet (accounts he owns, transactions touching them, goals on them) and gets the
 *    contract's 403 / 404 / 422 for the rest. Smart entry (mockSmart.ts): bank-message and receipt
 *    drafts, `rememberPhrase`, `receiptRef` with `409 duplicate_receipt`; the seed has a taught
 *    merchant, a bank message already recorded and a receipt already recorded.
 *  - expert mode (mockExpert.ts): `applyTransactionBatch` (atomic, `expectedUpdatedAt` →
 *    `409 transaction_changed`, `details.index`), `getAccountStatement` and the statement's note
 *    rules (`…/statement-rules`: upsert, `409 rule_exists`, `409 limit_reached` at 500). No rule is
 *    seeded.
 *  - «Yaqin toʻlovlar» (mockUpcoming.ts): `listUpcomingPayments` over the rules, bills, debts, pocket
 *    money and gaps of the other mocks, computed on every read (child 403, gap rows for owner / adult).
 *  - quick entry (mockFrequent.ts): `listFrequentExpenses` over the ledger as stored (viewer 403, a
 *    child only their own wallet).
 *  - shopping list (mockShopping.ts): the household's shared list (viewer reads, child 403); recording
 *    the bought things writes one expense through createTransaction. The seed has things to buy, two
 *    bought, and earlier trips for the «Tez-tez olinadi» suggestions.
 */
import { can, type Capability } from '../features/households/permissions';
import { createCheckpointMock, type CheckpointRow, type MarkRow } from './mockCheckpoints';
import { createCirclesMock } from './mockCircles';
import { createExpertMock } from './mockExpert';
import { frequentExpenses } from './mockFrequent';
import { createPlanningMock } from './mockPlanning';
import { createPocketMock } from './mockPocket';
import { createShoppingMock } from './mockShopping';
import { createUtilitiesMock, periodOf } from './mockUtilities';
import { createSharedUtilitiesMock } from './mockSharedUtilities';
import { monthsOf, parseUpcomingDays, upcomingPayments } from './mockUpcoming';
import type { components } from './schema';
import { dayKey, shiftDay } from '../lib/dates';
import { receiptLinesFit } from '../lib/receipt';
import {
  BANK_SAMPLES,
  bankClientId,
  parseBankBalancesText,
  parseBankPdfBytes,
  parseBankText,
  parseReceiptLink,
  receiptContentOf,
  receiptItemsOf,
  receiptSample,
  receiptUrlOf,
  splitBankMessagesMock,
  suggestBankCategory,
  type ParsedBank,
} from './mockSmart';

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
  role?: Role;
  /** Phase 6, with `role: 'child'`: the user also owns a household of their own. */
  secondHousehold?: boolean;
  /**
   * Phase 6: seed a bank message and a receipt already recorded, and a taught merchant (dev mock: on;
   * tests: off unless asked, so the older phases' figures stay as they were).
   */
  smartSeed?: boolean;
  /**
   * Seed Jasur's secret expense (a gift for the user, sealed until ten days ahead): the user sees it
   * as "Sirli xarajat". Dev mock: on; tests: off unless asked (the other figures stay as they were).
   */
  secretSeed?: boolean;
  /**
   * «Yil yakuni»: older history back to 1 January of last year (incomes a tenth lower), so the year
   * screen has a previous year to compare with. Dev mock: on; tests: off unless asked (ids and figures
   * of everything else stay as they were).
   */
  yearSeed?: boolean;
  /**
   * «Oila boyligi»: a deposit fed every month (a flat's rent, with interest), dollars bought every
   * month, an old loan from a relative repaid and a colleague's debt, all before the recent weeks; the accounts' opening balances move to
   * the start of the history so every balance from the old opening day on stays as it was. Dev mock:
   * on; tests: off unless asked.
   */
  netWorthSeed?: boolean;
  /**
   * «Yaqin toʻlovlar»: one more recurring rule, a weekly one two due dates behind (an overdue row of
   * `count: 2`). The rest of that list — today's pocket money, open bills, the loan's plan, a lent
   * debt, the gap's rounds, an unknown amount — is in the main seed. Dev mock: on; tests: off unless asked.
   */
  upcomingSeed?: boolean;
  signedIn?: boolean;
  /** The signed-in user's language (users.locale). */
  locale?: S['Locale'];
  now?: () => Date;
  /** Phase 4: `none` — the server has no Central Bank rates yet (also `?mock-rates=none`). */
  rates?: 'seeded' | 'none';
  /**
   * Phase 5: `seeded` (default) — one circle of three households; `two` (also `?mock-circle=two`) —
   * the parents' household is the user's second household too; `none` — no circle.
   */
  circle?: 'seeded' | 'two' | 'none';
  /** Most transactions one checkpoint reconciliation marks (the contract's 20 000; tests lower it). */
  reconcileLimit?: number;
}

type DebtRow = Omit<S['Debt'], 'balanceMinor'>;

interface MockTxBalance {
  statedBalanceMinor: number | null;
  statedSource: S['TransactionBalanceSource'] | null;
  verifiedAt: string | null;
  verifiedBy: number | null;
  verifiedBalanceMinor: number | null;
}

interface Ledger {
  accounts: S['Account'][];
  categories: S['Category'][];
  txs: S['Transaction'][];
  invites: (S['Invite'] & { revoked: boolean })[];
  clientIds: Map<string, number>;
  /** createDebt clientId → debt id. */
  debtClientIds: Map<string, number>;
  counterparties: S['Counterparty'][];
  debts: DebtRow[];
  /** lend / repay of transactions linked to an internal debt (the API does not return it). */
  internalModes: Map<number, InternalMode>;
  /** rememberPhrase: merchant (lower case) → category. */
  phrases: Map<string, number>;
  /**
   * Secret expenses, as the server keeps them: the stored transaction is sealed (category "Sirli
   * xarajat", empty note) and the real category, note and reveal day live here, shown to the author only.
   */
  secrets: Map<number, { author: number; categoryId: number; note: string; until: string }>;
  /** receiptItems stored with a transaction (contract: listReceiptItems). */
  receiptItems: Map<number, S['ReceiptItem'][]>;
  /** Account checkpoints and the reconciliation marks they placed (mockCheckpoints.ts). */
  checkpoints: CheckpointRow[];
  marks: MarkRow[];
  /** Post-transaction stated/verified balances keyed by `${txId}:${accountId}`. */
  txBalances: Map<string, MockTxBalance>;
  /** The bank statement's note rules (mockExpert.ts), in id order. */
  statementRules: S['StatementRule'][];
  /** Personal phone notification ingest tokens (contract: listIngestTokens). */
  ingestTokens: S['IngestToken'][];
}

type InternalMode = 'lend' | 'repay';

type TxExtra =
  | 'debtId'
  | 'debtDeltaMinor'
  | 'relatedId'
  | 'purpose'
  | 'confirmStatus'
  | 'confirmMemberId'
  | 'utilityServiceId'
  | 'utilityPeriod'
  | 'recurringRuleId'
  | 'receiptRef'
  | 'receiptUrl'
  | 'secret'
  | 'secretUntil'
  | 'reconciled'
  | 'balances';
type TxInsert = Omit<S['Transaction'], 'id' | 'createdAt' | 'updatedAt' | TxExtra> & Partial<Pick<S['Transaction'], TxExtra>>;
const TX_DEFAULTS: Pick<S['Transaction'], TxExtra> = {
  debtId: null,
  debtDeltaMinor: null,
  relatedId: null,
  purpose: null,
  confirmStatus: 'none',
  confirmMemberId: null,
  utilityServiceId: null,
  utilityPeriod: null,
  recurringRuleId: null,
  receiptRef: null,
  receiptUrl: null,
  secret: false,
  secretUntil: null,
  // Stored rows carry none: the marks and balances are derived on read.
  reconciled: [],
  balances: [],
};

/** Account effects of one transaction (what its account postings do to balances). */
function accountEffects(tx: Pick<S['Transaction'], 'type' | 'amountMinor' | 'accountId' | 'toAccountId' | 'toAmountMinor'>): [number, number][] {
  if (tx.accountId === null) return []; // debt_charge, debt_opening: no account
  switch (tx.type) {
    case 'expense':
    case 'debt_out':
      return [[tx.accountId, -tx.amountMinor]];
    case 'transfer':
      return tx.toAccountId === null ? [] : [[tx.accountId, -tx.amountMinor], [tx.toAccountId, tx.toAmountMinor ?? tx.amountMinor]];
    case 'debt_charge':
      return [];
    default:
      return [[tx.accountId, tx.amountMinor]];
  }
}

const isDate = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(v));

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
const LIMITS = { accounts: 100, categories: 300, members: 50, invites: 20, debts: 300, counterparties: 300, txAmount: 10_000_000_000_000, balance: 9_000_000_000_000_000 };
/** `details.limit` names the limit and `details.max` says its value (the contract's "Chegaralar"). */
const limitReached = (what: Exclude<keyof typeof LIMITS, 'txAmount' | 'balance'>) => error(409, 'limit_reached', 'Chegara', { limit: what, max: LIMITS[what] });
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
  ['fees', 'Komissiya va xizmat haqi', 'bank'],
  ['other', 'Boshqa', 'more'],
  ['debt_writeoff', 'Qarzdan kechish', 'credit'],
];
const DEFAULT_INCOME: [string, string, string][] = [
  ['salary', 'Ish haqi', 'salary'],
  ['business', 'Biznes', 'business'],
  ['pension', 'Pensiya', 'pension'],
  ['gift_income', 'Sovgʻa', 'gift'],
  ['cashback', 'Keshbek', 'gift'],
  ['other_income', 'Boshqa daromad', 'more'],
  ['debt_forgiven', 'Kechilgan qarz', 'credit'],
];

export function createMockFetch(options: MockOptions = {}) {
  const latency = options.latencyMs ?? 250;
  const latencyFor = (request: Request) =>
    typeof latency === 'function' ? latency({ method: request.method.toUpperCase(), path: new URL(request.url).pathname }) : latency;
  const clock = options.now ?? (() => new Date());
  const nowIso = () => clock().toISOString();
  // A transaction's version as the server writes it: microseconds (PostgreSQL), so a value rebuilt
  // through a JavaScript Date (milliseconds) no longer matches. The extra digits count writes, so two
  // writes within one millisecond (a frozen test clock) are still two versions.
  let versions = 0;
  const versionIso = () => clock().toISOString().replace(/Z$/, `${String(++versions % 1000).padStart(3, '0')}Z`);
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
      locale: options.locale ?? 'uz',
      timezone: 'Asia/Tashkent',
      defaultHouseholdId: null,
      eveningReminderHour: null,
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
      l = { accounts: [], categories: [], txs: [], invites: [], clientIds: new Map(), debtClientIds: new Map(), counterparties: [], debts: [], internalModes: new Map(), phrases: new Map(), secrets: new Map(), receiptItems: new Map(), checkpoints: [], marks: [], txBalances: new Map(), statementRules: [], ingestTokens: [] };
      state.ledgers.set(hid, l);
    }
    return l;
  }

  const util = createUtilitiesMock({
    id,
    clock,
    txs: (hid) => ledgerOf(hid).txs,
    categories: (hid) => ledgerOf(hid).categories,
    accounts: (hid) => ledgerOf(hid).accounts,
    // `sharedUtil` is created below; this runs only on requests.
    sharedPaid: (hid, serviceId, period) => sharedUtil.sharedPaid(hid, serviceId, period),
  });

  // Pocket money (mockPocket.ts): a payment is an ordinary transfer, as the signed-in member.
  const pocket = createPocketMock({
    id,
    clock,
    accounts: (hid) => ledgerOf(hid).accounts,
    txs: (hid) => ledgerOf(hid).txs,
    transfer: (h, rule) =>
      insertTx(h.id, {
        type: 'transfer',
        occurredAt: nowIso(),
        amountMinor: rule.amountMinor,
        currency: rule.currency,
        accountId: rule.accountId,
        toAccountId: rule.toAccountId,
        toAmountMinor: rule.amountMinor,
        toCurrency: rule.currency,
        categoryId: null,
        memberId: h.myMemberId,
        note: rule.note,
        source: 'app',
        createdBy: h.myMemberId,
        purpose: 'allowance',
        confirmStatus: 'none',
        confirmMemberId: null,
      }),
  });

  // Shopping list (mockShopping.ts): recording goes through the createTransaction route below.
  const shopping = createShoppingMock({
    clock,
    tx: (hid, txId) => ledgerOf(hid).txs.find((tx) => tx.id === txId),
    byClientId: (hid, clientId) => {
      const l = ledgerOf(hid);
      const txId = l.clientIds.get(clientId);
      return txId === undefined ? undefined : l.txs.find((tx) => tx.id === txId);
    },
    createExpense: (h, body) => householdRoutes(h, '/transactions', 'POST', body, new URL('http://mock.test/')),
  });

  // Account checkpoints (mockCheckpoints.ts): derived from the ledger on every read.
  const checkpoints = createCheckpointMock({
    id,
    clock,
    reconcileLimit: options.reconcileLimit,
    store: (hid) => ledgerOf(hid),
    txs: (hid) => ledgerOf(hid).txs,
    accounts: (hid) => ledgerOf(hid).accounts,
    effects: accountEffects,
  });

  function runningLedgerBalances(hid: number): Map<string, number> {
    const l = ledgerOf(hid);
    const ordered = [...l.txs].sort((a, b) => Date.parse(a.occurredAt) - Date.parse(b.occurredAt) || a.id - b.id);
    const accBal = new Map<number, number>();
    const out = new Map<string, number>();
    for (const tx of ordered) {
      for (const [accId, delta] of accountEffects(tx)) {
        const next = (accBal.get(accId) ?? 0) + delta;
        accBal.set(accId, next);
        out.set(`${tx.id}:${accId}`, next);
      }
    }
    return out;
  }

  function deriveBalanceView(
    l: Ledger,
    tx: S['Transaction'],
    h: S['HouseholdDetail'],
    running: Map<string, number>,
    marks: readonly S['TransactionReconciledMark'][],
  ): S['TransactionAccountBalance'][] {
    const child = h.myRole === 'child';
    const own = new Set(l.accounts.filter((a) => a.ownerMemberId === h.myMemberId).map((a) => a.id));
    const legs: { accountId: number; currency: string }[] = [];
    if (tx.accountId !== null && (!child || own.has(tx.accountId))) {
      legs.push({ accountId: tx.accountId, currency: tx.currency });
    }
    if (tx.type === 'transfer' && tx.toAccountId !== null && tx.toAccountId !== tx.accountId && (!child || own.has(tx.toAccountId))) {
      legs.push({ accountId: tx.toAccountId, currency: tx.toCurrency ?? tx.currency });
    }
    return legs.map(({ accountId, currency }) => {
      const ledgerBal = running.get(`${tx.id}:${accountId}`) ?? 0;
      if (child) {
        return {
          accountId,
          currency,
          balanceAfterMinor: ledgerBal,
          status: 'auto',
          statedBalanceMinor: null,
          statedSource: null,
          diffMinor: null,
          verifiedAt: null,
          verifiedBy: null,
          verifiedBalanceMinor: null,
          verifiedVia: null,
        };
      }
      const stored = l.txBalances.get(`${tx.id}:${accountId}`);
      const cpMark = marks.find((m) => m.accountId === accountId);
      const hasStated = !!stored && stored.statedBalanceMinor !== null;
      const hasRowVer = !!stored && stored.verifiedAt !== null && stored.verifiedBalanceMinor !== null;
      const rowOK = hasRowVer && stored.verifiedBalanceMinor === ledgerBal;
      const rowBroken = hasRowVer && stored.verifiedBalanceMinor !== ledgerBal;
      const cpOK = !!cpMark && cpMark.state === 'ok';
      const cpBroken = !!cpMark && cpMark.state !== 'ok';
      const verifiedVia: S['TransactionBalanceVerifiedVia'] | null =
        (rowOK || rowBroken) && (cpOK || cpBroken) ? 'both' : rowOK || rowBroken ? 'row' : cpOK || cpBroken ? 'checkpoint' : null;
      const status: S['TransactionBalanceStatus'] =
        rowBroken || cpBroken
          ? 'broken'
          : hasStated && stored.statedBalanceMinor !== ledgerBal
            ? 'mismatch'
            : rowOK || cpOK
              ? 'verified'
              : hasStated
                ? 'matched'
                : 'auto';
      const diffMinor = hasStated
        ? stored.statedBalanceMinor! - ledgerBal
        : rowBroken
          ? stored.verifiedBalanceMinor! - ledgerBal
          : null;
      return {
        accountId,
        currency,
        balanceAfterMinor: ledgerBal,
        status,
        statedBalanceMinor: hasStated ? stored.statedBalanceMinor : null,
        statedSource: hasStated ? stored.statedSource : null,
        diffMinor,
        verifiedAt: hasRowVer ? stored.verifiedAt : null,
        verifiedBy: hasRowVer ? stored.verifiedBy : null,
        verifiedBalanceMinor: hasRowVer ? stored.verifiedBalanceMinor : null,
        verifiedVia,
      };
    });
  }

  /**
   * A transaction as the API returns it to this member: the real category, note and day of their own
   * secret expense, and the reconciliation marks + balances (row-level security hides marks/metadata from a child).
   */
  function presentFor(h: S['HouseholdDetail']) {
    const l = ledgerOf(h.id);
    const child = h.myRole === 'child';
    let running: Map<string, number> | null = null;
    return (tx: S['Transaction']): S['Transaction'] => {
      running ??= runningLedgerBalances(h.id);
      const d = l.secrets.get(tx.id);
      const reconciled = child ? [] : checkpoints.marksOf(h.id, tx);
      const balancesView = deriveBalanceView(l, tx, h, running, reconciled);
      return d && d.author === h.myMemberId
        ? { ...tx, categoryId: d.categoryId, note: d.note, secretUntil: d.until, reconciled, balances: balancesView }
        : { ...tx, reconciled, balances: balancesView };
    };
  }

  // Expert mode (mockExpert.ts): the batch runs through this router, all or nothing.
  const expert = createExpertMock({
    txs: (hid) => ledgerOf(hid).txs,
    accounts: (hid) => ledgerOf(hid).accounts,
    route: (h, rest, method, body, url) => householdRoutes(h, rest, method, body, url),
    opening: (h, body) => createOpening(h, body),
    present: (h, tx) => presentFor(h)(tx),
    snapshot: (hid) => {
      const l = ledgerOf(hid);
      const saved = structuredClone(l);
      const restoreUtilities = util.snapshot(hid);
      return () => {
        Object.assign(l, saved);
        restoreUtilities();
      };
    },
    effects: accountEffects,
    categories: (hid) => ledgerOf(hid).categories,
    rules: (hid) => ledgerOf(hid).statementRules,
    id,
    clock,
  });

  const ratesParam = typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('mock-rates') : null;
  const plan = createPlanningMock({
    id,
    clock,
    txs: (hid) => ledgerOf(hid).txs,
    categories: (hid) => ledgerOf(hid).categories,
    accounts: (hid) => withBalance(hid, ledgerOf(hid).accounts),
    balance: (hid, accountId) => balances(hid).get(accountId) ?? 0,
    effects: accountEffects,
    debts: (hid) => ledgerOf(hid).debts,
    addAccount: (hid, a) => addAccount(hid, a),
    rates: options.rates ?? (ratesParam === 'none' ? 'none' : 'seeded'),
    forecastSources: (h, period) => util.forecastSources(h, period),
  });

  const circleParam = typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('mock-circle') : null;
  const circleMode = options.circle ?? (circleParam === 'two' ? 'two' : circleParam === 'none' ? 'none' : 'seeded');
  /** An expense or income written into a household's ledger by a circle action (`record`, a shared utility payment). */
  const recordTx = (hid: number, tx: { type: 'expense' | 'income'; accountId: number; categoryId: number; amountMinor: number; currency: string; occurredOn: string; note: string }) => {
    const h = state.households.find((x) => x.id === hid)!;
    return insertTx(hid, {
      type: tx.type,
      occurredAt: `${tx.occurredOn}T07:00:00.000Z`,
      amountMinor: tx.amountMinor,
      currency: tx.currency,
      accountId: tx.accountId,
      toAccountId: null,
      toAmountMinor: null,
      toCurrency: null,
      categoryId: tx.categoryId,
      memberId: h.myMemberId,
      note: tx.note,
      source: 'app',
      createdBy: h.myMemberId,
    }).id;
  };
  const circles = createCirclesMock({
    id,
    clock,
    households: () => state.households,
    userName: () => state.user.firstName,
    accounts: (hid) => ledgerOf(hid).accounts,
    categories: (hid) => ledgerOf(hid).categories,
    counterparties: (hid) => ledgerOf(hid).counterparties,
    addCounterparty: (hid, c) => addCounterparty(hid, c),
    record: recordTx,
    openAccount: (hid, a) => addAccount(hid, { ...a, type: 'other', ownerMemberId: null, cardLast4: null }).id,
    transfer: (hid, tx) => {
      const h = state.households.find((x) => x.id === hid)!;
      return insertTx(hid, {
        type: 'transfer',
        occurredAt: `${tx.occurredOn}T07:00:00.000Z`,
        amountMinor: tx.amountMinor,
        currency: tx.currency,
        accountId: tx.fromAccountId,
        toAccountId: tx.toAccountId,
        toAmountMinor: tx.amountMinor,
        toCurrency: tx.currency,
        categoryId: null,
        memberId: h.myMemberId,
        note: tx.note,
        source: 'app',
        createdBy: h.myMemberId,
      }).id;
    },
    balance: (hid, accountId) => balances(hid).get(accountId) ?? 0,
  });
  const sharedUtil = createSharedUtilitiesMock({
    id,
    clock,
    households: () => state.households,
    userName: () => state.user.firstName,
    circle: circles.access.circle,
    circlesOf: circles.access.circlesOf,
    canAct: circles.access.canAct,
    service: (hid, serviceId) => {
      const h = state.households.find((x) => x.id === hid);
      return h ? util.serviceInfo(h, serviceId) : null;
    },
    accounts: (hid) => ledgerOf(hid).accounts,
    categories: (hid) => ledgerOf(hid).categories,
    record: recordTx,
  });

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

  /** The household's "Sirli xarajat" category (archived), created on first use as on the server. */
  function secretCategory(hid: number): S['Category'] {
    const l = ledgerOf(hid);
    let c = l.categories.find((x) => x.systemKey === 'secret');
    if (!c) {
      c = { id: id(), kind: 'expense', parentId: null, name: 'Sirli xarajat', icon: 'lock', systemKey: 'secret', sortOrder: 0, archived: true };
      l.categories.push(c);
    }
    return c;
  }

  /** A secret's reveal day: after today (Asia/Tashkent) and at most 366 days ahead. */
  function secretDayOk(day: string): boolean {
    const today = new Date(clock().getTime() + TASHKENT_OFFSET_MS).toISOString().slice(0, 10);
    const last = new Date(Date.parse(`${today}T00:00:00Z`) + 366 * 864e5).toISOString().slice(0, 10);
    return day > today && day <= last;
  }

  function addAccount(hid: number, a: Omit<S['Account'], 'id' | 'balanceMinor' | 'sortOrder' | 'allowNegative' | 'archived' | 'createdAt' | 'reconciledUntil'> & { allowNegative?: boolean; archived?: boolean }) {
    const l = ledgerOf(hid);
    const account: S['Account'] = {
      ...a,
      id: id(),
      balanceMinor: 0,
      // Derived on every read (withBalance).
      reconciledUntil: null,
      sortOrder: l.accounts.length,
      allowNegative: a.allowNegative ?? false,
      archived: a.archived ?? false,
      createdAt: nowIso(),
    };
    l.accounts.push(account);
    return account;
  }

  function balances(hid: number): Map<number, number> {
    const map = new Map<number, number>();
    for (const tx of ledgerOf(hid).txs) {
      for (const [accountId, amount] of accountEffects(tx)) map.set(accountId, (map.get(accountId) ?? 0) + amount);
    }
    return map;
  }

  function debtBalance(hid: number, debtId: number, except?: number): number {
    let sum = 0;
    for (const tx of ledgerOf(hid).txs) if (tx.debtId === debtId && tx.id !== except) sum += tx.debtDeltaMinor ?? 0;
    return sum;
  }

  function toDebt(hid: number, row: DebtRow): S['Debt'] {
    return { ...row, balanceMinor: debtBalance(hid, row.id) };
  }

  function withBalance(hid: number, accounts: S['Account'][]): S['Account'][] {
    const b = balances(hid);
    return accounts.map((a) => ({ ...a, balanceMinor: b.get(a.id) ?? 0, reconciledUntil: checkpoints.reconciledUntil(hid, a.id) }));
  }

  /** Balances after applying `next` (replacing `replaced`) must stay within ±9·10^15. */
  type Effective = Pick<S['Transaction'], 'type' | 'amountMinor' | 'accountId' | 'toAccountId' | 'toAmountMinor'>;
  function checkBalances(hid: number, next: Effective, replaced: S['Transaction'] | null, extra: Effective[] = []): Response | null {
    const b = balances(hid);
    const apply = (tx: Effective, sign: number) => {
      for (const [accountId, amount] of accountEffects(tx)) b.set(accountId, (b.get(accountId) ?? 0) + sign * amount);
    };
    if (replaced) apply(replaced, -1);
    apply(next, 1);
    for (const tx of extra) apply(tx, 1);
    for (const value of b.values()) if (Math.abs(value) > LIMITS.balance) return outOfRange('amountMinor');
    return null;
  }

  function insertTx(hid: number, tx: TxInsert): S['Transaction'] {
    const stamp = versionIso();
    const record: S['Transaction'] = { ...TX_DEFAULTS, ...tx, id: id(), createdAt: stamp, updatedAt: stamp };
    // The server builds the link to the tax site from the receipt reference.
    record.receiptUrl = receiptUrlOf(record.receiptRef);
    ledgerOf(hid).txs.push(record);
    return record;
  }

  /**
   * A batch create of `type: opening` (contract: TransactionBatchOpening): the account's opening
   * balance entered afterwards. Checks in the server's order; the member is the account's owner (a
   * shared account: the caller). One per account.
   */
  function applyMockBalanceMeta(
    h: S['HouseholdDetail'],
    tx: S['Transaction'],
    accountId: number,
    opts: {
      statedSet: boolean;
      statedValue: number | null;
      source?: unknown;
      verified?: boolean;
    },
  ): Response | null {
    const hid = h.id;
    const l = ledgerOf(hid);
    if (h.myRole === 'child') return forbidden();
    if (opts.verified !== undefined && !can(h.myRole, 'ledger.manage')) return forbidden();
    if (opts.statedSet && opts.statedValue !== null && (!isInt(opts.statedValue) || Math.abs(opts.statedValue) > LIMITS.balance)) {
      return outOfRange('statedBalanceMinor');
    }
    if (opts.source !== undefined && opts.source !== 'manual' && opts.source !== 'bank') return invalid('source');
    if (opts.source !== undefined && (!opts.statedSet || opts.statedValue === null)) return invalid('source', 'not_allowed');

    const key = `${tx.id}:${accountId}`;
    const old = l.txBalances.get(key);
    const next: MockTxBalance = old
      ? { ...old }
      : { statedBalanceMinor: null, statedSource: null, verifiedAt: null, verifiedBy: null, verifiedBalanceMinor: null };

    if (opts.statedSet) {
      if (opts.statedValue === null) {
        next.statedBalanceMinor = null;
        next.statedSource = null;
      } else {
        next.statedBalanceMinor = opts.statedValue;
        next.statedSource = opts.source === 'bank' ? 'bank' : 'manual';
      }
    }
    if (opts.verified !== undefined) {
      if (opts.verified) {
        const ledgerBal = runningLedgerBalances(hid).get(key) ?? 0;
        if (next.statedBalanceMinor !== null && next.statedBalanceMinor !== ledgerBal) {
          return error(409, 'balance_mismatch', 'Qoldiq mos kelmaydi', {
            ledgerDeltaMinor: ledgerBal,
            statedDeltaMinor: next.statedBalanceMinor,
            diffMinor: next.statedBalanceMinor - ledgerBal,
          });
        }
        next.verifiedAt = nowIso();
        next.verifiedBy = h.myMemberId;
        next.verifiedBalanceMinor = ledgerBal;
      } else {
        next.verifiedAt = null;
        next.verifiedBy = null;
        next.verifiedBalanceMinor = null;
      }
    }
    if (next.statedBalanceMinor === null && next.verifiedAt === null) l.txBalances.delete(key);
    else l.txBalances.set(key, next);
    return null;
  }

  function createOpening(h: S['HouseholdDetail'], body: Body): Response {
    const hid = h.id;
    const l = ledgerOf(hid);
    // The body's own checks (the handler's), then the service's.
    if (body.amountMinor === undefined) return invalid('amountMinor', 'required');
    if (body.accountId === undefined) return invalid('accountId', 'required');
    const clientId = isStr(body.clientId) && body.clientId !== '' ? body.clientId : null;
    const knownId = clientId === null ? undefined : l.clientIds.get(clientId);
    const prior = knownId === undefined ? undefined : l.txs.find((tx) => tx.id === knownId);
    if (prior) {
      const same = prior.type === 'opening' && prior.accountId === body.accountId && prior.amountMinor === body.amountMinor;
      return same ? json(200, presentFor(h)(prior)) : error(409, 'conflict', 'clientId boshqa amalga tegishli');
    }
    const refused = ['categoryId', 'toAccountId', 'toAmountMinor', 'debtId', 'internalDebt', 'feeMinor', 'purpose', 'memberId', 'utilityServiceId', 'utilityPeriod', 'recurringRuleId', 'recurringDueOn', 'rememberPhrase', 'secretUntil', 'toStatedBalanceMinor', 'toVerifyBalance'].find(
      (k) => body[k] !== undefined && body[k] !== null && body[k] !== false,
    );
    if (refused) return invalid(refused, 'not_allowed');
    if (!isInt(body.amountMinor) || body.amountMinor === 0) return invalid('amountMinor');
    if (Math.abs(body.amountMinor) > LIMITS.txAmount) return outOfRange('amountMinor');
    if (!isInt(body.accountId) || body.accountId <= 0) return invalid('accountId', 'required');
    let occurredAt = nowIso();
    if (body.occurredAt !== undefined) {
      if (!isStr(body.occurredAt) || Number.isNaN(Date.parse(body.occurredAt))) return invalid('occurredAt');
      occurredAt = new Date(body.occurredAt).toISOString();
      if (Date.parse(occurredAt) > clock().getTime() + 24 * 3600_000) return invalid('occurredAt', 'in_future');
    }
    const note = body.note === undefined ? '' : body.note;
    if (!isStr(note) || note.trim().length > 500) return invalid('note', isStr(note) ? 'too_long' : 'invalid');
    const account = l.accounts.find((a) => a.id === body.accountId);
    if (!account) return notFound();
    if (account.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { accountId: 'archived' } });
    if (l.txs.some((tx) => tx.type === 'opening' && tx.accountId === account.id)) return invalid('accountId', 'opening_exists');
    const fields = { type: 'opening' as const, amountMinor: body.amountMinor, accountId: account.id, toAccountId: null, toAmountMinor: null };
    const balanceError = checkBalances(hid, fields, null);
    if (balanceError) return balanceError;
    const tx = insertTx(hid, {
      ...fields,
      occurredAt,
      currency: account.currency,
      toCurrency: null,
      categoryId: null,
      memberId: account.ownerMemberId ?? h.myMemberId,
      note: note.trim(),
      source: 'app',
      createdBy: h.myMemberId,
    });
    if (clientId !== null) l.clientIds.set(clientId, tx.id);
    if (body.statedBalanceMinor !== undefined || body.verifyBalance === true) {
      const err = applyMockBalanceMeta(h, tx, account.id, {
        statedSet: body.statedBalanceMinor !== undefined,
        statedValue: body.statedBalanceMinor !== undefined ? (body.statedBalanceMinor as number) : null,
        source: body.statedBalanceSource,
        verified: body.verifyBalance === true ? true : undefined,
      });
      if (err) {
        l.txs = l.txs.filter((x) => x.id !== tx.id);
        return err;
      }
    }
    return json(201, presentFor(h)(tx));
  }

  function addCounterparty(hid: number, c: Omit<S['Counterparty'], 'id' | 'archived' | 'note'> & { note?: string }): S['Counterparty'] {
    const record: S['Counterparty'] = { note: '', ...c, id: id(), archived: false };
    ledgerOf(hid).counterparties.push(record);
    return record;
  }

  function addDebt(hid: number, d: Partial<DebtRow> & Pick<DebtRow, 'kind' | 'currency'>): DebtRow {
    const row: DebtRow = {
      id: id(),
      direction: null,
      counterpartyId: null,
      memberId: null,
      memberAId: null,
      memberBId: null,
      title: '',
      openedOn: nowIso().slice(0, 10),
      dueOn: null,
      planAmountMinor: null,
      planDay: null,
      closed: false,
      createdAt: nowIso(),
      ...d,
    };
    ledgerOf(hid).debts.push(row);
    return row;
  }

  /** The pair's internal debt in this currency (one row per pair and currency), created on first use. */
  function internalDebtFor(hid: number, m1: number, m2: number, currency: string): DebtRow {
    const [a, b] = m1 < m2 ? [m1, m2] : [m2, m1];
    const existing = ledgerOf(hid).debts.find((d) => d.kind === 'internal' && d.memberAId === a && d.memberBId === b && d.currency === currency);
    return existing ?? addDebt(hid, { kind: 'internal', memberAId: a, memberBId: b, currency });
  }

  /** Internal balance > 0 means B owes A. "debtor now owes creditor x more" as a signed delta. */
  const internalDelta = (debt: DebtRow, creditor: number, x: number) => (creditor === debt.memberAId ? x : -x);

  /** External debt: how a movement changes what is still owed (contract: createTransaction). */
  function externalDelta(debt: DebtRow, type: S['TransactionType'], amount: number, categoryKind?: S['CategoryKind']): number {
    const lent = debt.direction === 'lent';
    if (type === 'debt_opening') return amount; // what was already owed before the app
    if (type === 'debt_out') return lent ? amount : -amount;
    if (type === 'debt_in') return lent ? -amount : amount;
    // debt_charge: expense — nasiya purchase (+, borrowed) or write-off (−, lent);
    // income — forgiven by them (−, borrowed) or a surcharge (+, lent).
    if (categoryKind === 'expense') return lent ? -amount : amount;
    return lent ? amount : -amount;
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

    // ── Phase 2: debts, fees, confirmations ──
    const dayStr = (delta: number) => new Date(todayStartUtc + TASHKENT_OFFSET_MS + delta * 864e5).toISOString().slice(0, 10);
    const move = (debt: DebtRow, type: 'debt_out' | 'debt_in', daysAgo: number, a: S['Account'], soum: number, member: S['Member'] = me, note = '') =>
      insertTx(hid, { ...base, type, occurredAt: at(daysAgo, 12), amountMinor: soum * 100, currency: a.currency, accountId: a.id, memberId: member.id, note, debtId: debt.id, debtDeltaMinor: externalDelta(debt, type, soum * 100) });
    const charge = (debt: DebtRow, daysAgo: number, category: string, soum: number, note = '') => {
      const c = l.categories.find((x) => x.name === category)!;
      insertTx(hid, { ...base, type: 'debt_charge', occurredAt: at(daysAgo, 18), amountMinor: soum * 100, currency: debt.currency, accountId: null, categoryId: c.id, memberId: me.id, note, debtId: debt.id, debtDeltaMinor: externalDelta(debt, 'debt_charge', soum * 100, c.kind) });
    };

    const aziz = addCounterparty(hid, { name: 'Aziz aka', kind: 'person', phone: '+998901234567' });
    const sherzod = addCounterparty(hid, { name: 'Sherzod', kind: 'person', phone: null });
    const baraka = addCounterparty(hid, { name: 'Baraka doʻkoni', kind: 'shop', phone: null, note: 'mahalla doʻkoni' });
    const bank = addCounterparty(hid, { name: 'Hamkorbank', kind: 'bank', phone: null });
    const malika = addCounterparty(hid, { name: 'Malika opa', kind: 'person', phone: null });

    const azizDebt = addDebt(hid, { kind: 'external', direction: 'lent', counterpartyId: aziz.id, memberId: me.id, currency: 'UZS', title: 'Uy taʼmiri uchun', openedOn: dayStr(-20), dueOn: dayStr(2) });
    move(azizDebt, 'debt_out', 20, humo, 2_000_000);
    move(azizDebt, 'debt_in', 6, cash, 500_000, me, 'birinchi qismi');

    const sherzodDebt = addDebt(hid, { kind: 'external', direction: 'lent', counterpartyId: sherzod.id, memberId: me.id, currency: 'USD', openedOn: dayStr(-30), dueOn: dayStr(-8) });
    move(sherzodDebt, 'debt_out', 30, dollars, 300);

    const barakaDebt = addDebt(hid, { kind: 'external', direction: 'borrowed', counterpartyId: baraka.id, memberId: me.id, currency: 'UZS', title: 'Nasiya daftari', openedOn: dayStr(-14) });
    charge(barakaDebt, 12, 'Oziq-ovqat', 350_000, 'un, yogʻ');
    charge(barakaDebt, 4, 'Uy-roʻzgʻor', 120_000);
    move(barakaDebt, 'debt_out', 1, cash, 200_000);

    const loan = addDebt(hid, { kind: 'external', direction: 'borrowed', counterpartyId: bank.id, memberId: jasur.id, currency: 'UZS', title: 'Isteʼmol krediti', openedOn: dayStr(-40), dueOn: dayStr(330), planAmountMinor: 145_000_000, planDay: 15 });
    move(loan, 'debt_in', 40, uzcard, 15_000_000, jasur);
    move(loan, 'debt_out', 25, uzcard, 1_450_000, jasur, 'oylik toʻlov');

    const malikaDebt = addDebt(hid, { kind: 'external', direction: 'lent', counterpartyId: malika.id, memberId: me.id, currency: 'UZS', openedOn: dayStr(-35), closed: true });
    move(malikaDebt, 'debt_out', 35, cash, 300_000);
    move(malikaDebt, 'debt_in', 15, cash, 300_000);

    // Jasur lent me 300 000 soʻm (card to card): awaiting my confirmation.
    const pair = internalDebtFor(hid, me.id, jasur.id, 'UZS');
    const jasurLoan = insertTx(hid, {
      ...base, type: 'transfer', occurredAt: at(4, 19), amountMinor: 30_000_000, currency: 'UZS', accountId: uzcard.id, toAccountId: humo.id, toAmountMinor: 30_000_000, toCurrency: 'UZS',
      memberId: jasur.id, createdBy: jasur.id, note: 'qarzga', debtId: pair.id, debtDeltaMinor: internalDelta(pair, jasur.id, 30_000_000), confirmStatus: 'pending', confirmMemberId: me.id,
    });
    l.internalModes.set(jasurLoan.id, 'lend');
    // I paid for Onam's medicine: she owes me (virtual member, no confirmation).
    const onamPair = internalDebtFor(hid, me.id, onam.id, 'UZS');
    const medicine = insertTx(hid, {
      ...base, type: 'expense', occurredAt: at(3, 10), amountMinor: 18_000_000, currency: 'UZS', accountId: cash.id, categoryId: cat('Salomatlik'), memberId: onam.id,
      note: 'Onamning dorilari', debtId: onamPair.id, debtDeltaMinor: internalDelta(onamPair, me.id, 18_000_000),
    });
    l.internalModes.set(medicine.id, 'lend');
    // Household money I sent to Jasur: he rejected it (wrong card).
    insertTx(hid, {
      ...base, type: 'transfer', occurredAt: at(2, 9), amountMinor: 25_000_000, currency: 'UZS', accountId: humo.id, toAccountId: uzcard.id, toAmountMinor: 25_000_000, toCurrency: 'UZS',
      memberId: me.id, purpose: 'household', note: 'roʻzgʻorga', confirmStatus: 'rejected', confirmMemberId: jasur.id,
    });
    // Card-to-card with a fee.
    const feeTransfer = insertTx(hid, { ...base, type: 'transfer', occurredAt: at(5, 14), amountMinor: 100_000_000, currency: 'UZS', accountId: humo.id, toAccountId: shared.id, toAmountMinor: 100_000_000, toCurrency: 'UZS', memberId: me.id, purpose: 'household' });
    insertTx(hid, { ...base, type: 'expense', occurredAt: feeTransfer.occurredAt, amountMinor: 500_000, currency: 'UZS', accountId: humo.id, categoryId: l.categories.find((c) => c.systemKey === 'fees')!.id, memberId: me.id, relatedId: feeTransfer.id });

    l.invites.push({ id: id(), role: 'viewer', memberId: null, expiresAt: new Date(now + 2 * 864e5).toISOString(), maxUses: 1, usedCount: 0, createdAt: nowIso(), revoked: false });

    // ── Phase 3: properties, utility services, readings, recurring rules ──
    util.seed({
      upcoming: options.upcomingSeed ?? false,
      household: detail,
      me,
      jasur,
      humo,
      uzcard,
      cash,
      category: (key) => l.categories.find((c) => c.systemKey === key)!.id,
      pay: (serviceId, daysAgo, soum, account, member, note = '') =>
        void insertTx(hid, { ...base, type: 'expense', occurredAt: at(daysAgo, 10), amountMinor: soum * 100, currency: account.currency, accountId: account.id, categoryId: l.categories.find((c) => c.systemKey === 'utilities')!.id, memberId: member.id, note, utilityServiceId: serviceId, utilityPeriod: periodOf(at(daysAgo, 10), detail.timezone) }),
    });

    // ── Phase 4: older history, budgets, goals, the Telegram group ──
    plan.seed({
      household: detail,
      me,
      sardor,
      dollars,
      sardorCash,
      openingDaysAgo: DAYS + 1,
      earners: [
        { account: uzcard, member: jasur, incomeSoum: 9_500_000, day: 5, income: 'Ish haqi' },
        { account: humo, member: me, incomeSoum: 6_200_000, day: 20, income: 'Ish haqi' },
        { account: onamCash, member: onam, incomeSoum: 1_800_000, day: 12, income: 'Pensiya' },
      ],
      insert: (tx) =>
        void insertTx(hid, { ...base, type: tx.type, occurredAt: tx.occurredAt, amountMinor: tx.amountMinor, currency: tx.account.currency, accountId: tx.account.id, categoryId: cat(tx.category), memberId: tx.member.id, note: tx.note ?? '' }),
      rnd: prng(7),
      yearSeed: options.yearSeed ?? false,
      yearRnd: prng(2025),
    });

    // ── Phase 5: a family circle with shared pots, and the gift ledger ──
    const daysAgo = (n: number) => dayStr(-n);
    // ── Secret expense: Jasur's gift for the user, sealed for her ──
    if (options.secretSeed) {
      const gift = insertTx(hid, {
        ...base, type: 'expense', occurredAt: at(1, 18), amountMinor: 75_000_000, currency: 'UZS', accountId: uzcard.id,
        categoryId: secretCategory(hid).id, memberId: jasur.id, createdBy: jasur.id, secret: true,
      });
      l.secrets.set(gift.id, { author: jasur.id, categoryId: cat('Sovgʻalar'), note: 'Dilnozaga tugʻilgan kun sovgʻasi', until: dayStr(10) });
    }
    // ── Phase 6: a taught merchant, a bank message and a receipt already recorded ──
    if (options.smartSeed) seedSmart();
    function seedSmart() {
      l.phrases.set('korzinka chilonzor', cat('Supermarket'));
      const recorded = parseBankText(BANK_SAMPLES.recorded)!;
      const evos = insertTx(hid, { ...base, type: 'expense', occurredAt: recorded.occurredAt!, amountMinor: recorded.amountMinor, currency: 'UZS', accountId: humo.id, categoryId: cat('Kafe va restoran'), memberId: me.id, note: recorded.merchant ?? '' });
      l.clientIds.set(bankClientId(BANK_SAMPLES.recorded), evos.id);
      const receipt = parseReceiptLink(receiptSample(1))!;
      insertTx(hid, { ...base, type: 'expense', occurredAt: receipt.occurredAt, amountMinor: 8_650_000, currency: 'UZS', accountId: cash.id, categoryId: cat('Supermarket'), memberId: me.id, note: 'Korzinka', receiptRef: receipt.receiptRef });
    }

    if (circleMode !== 'none' && options.role !== 'child') {
      let parentsId = 9002;
      if (circleMode === 'two') {
        const second = createHousehold({ name: 'Ota-onam uyi', displayName: 'Dilnoza' }, 'owner');
        if (!(second instanceof Response)) parentsId = second.id;
      }
      circles.seed({ household: detail, parentsId, daysAgo, two: circleMode === 'two' });
      // Xonadonlararo kommunal: the parents' gas and power, and our internet that the brother paid.
      const circleId = circles.access.circlesOf(hid)[0]?.id;
      const internet = util.billedServices(hid).find((s) => s.kind === 'internet')?.id ?? null;
      if (circleId !== undefined) sharedUtil.seed({ circleId, ours: hid, parentsId, brother: 9001, ourService: internet, daysAgo });
    }
    circles.seedGifts(detail, daysAgo);
    // ── Pocket money: a weekly rule for Sardor, due today (last, so the older seeds keep their ids) ──
    pocket.seed({ household: detail, me, from: humo, to: sardorCash });
    // ── Shopping list: things to buy and earlier trips; the latest one stands for a recent market expense of mine ──
    const marketIds = [cat('Bozor'), cat('Supermarket')];
    const lastExpense =
      l.txs
        .filter((tx) => tx.type === 'expense' && tx.createdBy === me.id && tx.memberId === me.id && !tx.secret && marketIds.includes(tx.categoryId ?? 0))
        .filter((tx) => Date.parse(tx.occurredAt) <= now - 2 * 864e5)
        .sort((a, b) => (a.occurredAt < b.occurredAt ? 1 : -1))[0] ?? null;
    shopping.seed({ household: detail, me: me.id, jasur: jasur.id, onam: onam.id, bobur: bobur.id, lastExpense });
    // ── «Oila boyligi»: older savings and debts (last: the other seeds keep their ids and figures) ──
    if (options.netWorthSeed) seedNetWorth();

    function seedNetWorth() {
      const openedAt = at(DAYS + 1, 9);
      // What the older history moved on each account before the opening day (it stays as it was).
      const movedBefore = () => {
        const sums = new Map<number, number>();
        for (const tx of l.txs) {
          if (tx.type === 'opening' || tx.occurredAt >= openedAt) continue;
          for (const [accountId, amount] of accountEffects(tx)) sums.set(accountId, (sums.get(accountId) ?? 0) + amount);
        }
        return sums;
      };
      const seeded = movedBefore();
      // The day before the history's first day (the last two years; a stray old receipt of the smart
      // seed stays where it is): where the accounts' opening balances move to.
      const horizon = todayStartUtc - 731 * 864e5;
      const oldestMs = Math.min(...l.txs.map((tx) => Date.parse(tx.occurredAt)).filter((ms) => ms >= horizon));
      const start = Math.ceil((todayStartUtc - oldestMs) / 864e5) + 1;
      const domOf = (d: number) => new Date(todayStartUtc + TASHKENT_OFFSET_MS - d * 864e5).getUTCDate();
      const days: number[] = [];
      for (let d = start - 1; d >= DAYS + 2; d--) days.push(d);

      const deposit = addAccount(hid, { name: 'Omonat', type: 'deposit', currency: 'UZS', ownerMemberId: null, cardLast4: null });
      const rustam = addCounterparty(hid, { name: 'Rustam togʻa', kind: 'person', phone: null });
      const anvar = addCounterparty(hid, { name: 'Anvar', kind: 'person', phone: null, note: 'hamkasb' });

      // An old loan from a relative, entered as it stood before the app and repaid every 15th.
      const installments = days.filter((d) => domOf(d) === 15);
      const installment = 500_000;
      const rustamDebt = addDebt(hid, { kind: 'external', direction: 'borrowed', counterpartyId: rustam.id, memberId: jasur.id, currency: 'UZS', title: 'Uy uchun', openedOn: dayStr(-start), closed: installments.length > 0 });
      const owed = Math.max(1, installments.length) * installment * 100;
      insertTx(hid, { ...base, type: 'debt_opening', occurredAt: at(start, 10), amountMinor: owed, currency: 'UZS', accountId: null, memberId: jasur.id, note: 'avvaldan', debtId: rustamDebt.id, debtDeltaMinor: externalDelta(rustamDebt, 'debt_opening', owed) });

      let saved = 0;
      for (const d of days) {
        const dom = domOf(d);
        if (dom === 1 && saved > 0) {
          // The deposit's monthly interest (about 18 % a year), whole thousands.
          const interest = Math.round((saved * 0.015) / 100_000) * 100_000;
          if (interest > 0) {
            income(d, deposit, me, 'Boshqa daromad', interest / 100, 'omonat foizi');
            saved += interest;
          }
        }
        if (dom === 7) transfer(d, uzcard, dollars, 50_800_000, 4_000, jasur, 'dollar sotib olindi');
        if (dom === 15) move(rustamDebt, 'debt_out', d, uzcard, installment, jasur, 'Rustam togʻaga');
        if (dom === 22) {
          // The flat let out: its rent goes to the deposit.
          income(d, humo, me, 'Boshqa daromad', 2_500_000, 'kvartira ijarasi');
          transfer(d, humo, deposit, 250_000_000, 250_000_000, me, 'omonatga');
          saved += 250_000_000;
        }
      }

      // A colleague's loan, half of it back.
      if (start > 220) {
        const anvarDebt = addDebt(hid, { kind: 'external', direction: 'lent', counterpartyId: anvar.id, memberId: me.id, currency: 'UZS', openedOn: dayStr(-210) });
        move(anvarDebt, 'debt_out', 210, humo, 4_000_000);
        move(anvarDebt, 'debt_in', 95, humo, 2_000_000, me, 'yarmi');
      }

      // Every account with an opening balance keeps its balance from the old opening day on: the
      // opening moves to the start and takes in what the entries above moved before that day.
      const moved = movedBefore();
      for (const tx of l.txs) {
        if (tx.type !== 'opening' || tx.occurredAt !== openedAt || tx.accountId === null) continue;
        tx.occurredAt = at(start, 9);
        tx.amountMinor -= (moved.get(tx.accountId) ?? 0) - (seeded.get(tx.accountId) ?? 0);
      }
    }
  }

  /** Phase 6: the seeded user becomes Sardor, the child of the household (see the header). */
  function becomeChild() {
    const h = state.households[0]!;
    const hid = h.id;
    const l = ledgerOf(hid);
    const mother = h.members.find((m) => m.isMe)!;
    const sardor = h.members.find((m) => m.displayName === 'Sardor')!;
    const jasur = h.members.find((m) => m.displayName === 'Jasur')!;
    Object.assign(mother, { isMe: false, userId: 4 });
    Object.assign(sardor, { isMe: true, isVirtual: false, userId: state.user.id, username: 'sardor_k' });
    h.myRole = 'child';
    h.myMemberId = sardor.id;
    state.user = { ...state.user, firstName: 'Sardor', lastName: 'Karimov', username: 'sardor_k' };
    const wallet = l.accounts.find((a) => a.ownerMemberId === sardor.id)!;
    const uzcard = l.accounts.find((a) => a.ownerMemberId === jasur.id && a.type === 'card' && !a.archived)!;
    const kopilka = addAccount(hid, { name: 'Kopilka', type: 'cash', currency: 'UZS', ownerMemberId: sardor.id, cardLast4: null });
    const cat = (key: string) => l.categories.find((c) => c.systemKey === key)!.id;
    const ago = (days: number, hours = 2) => new Date(clock().getTime() - days * 864e5 - hours * 3600_000).toISOString();
    const mine = { toAccountId: null, toAmountMinor: null, toCurrency: null, categoryId: null, note: '', source: 'app' as const, memberId: sardor.id, createdBy: sardor.id, currency: 'UZS' };
    insertTx(hid, { ...mine, type: 'income', occurredAt: ago(10), amountMinor: 15_000_000, accountId: wallet.id, categoryId: cat('gift_income'), note: 'buvimdan' });
    insertTx(hid, { ...mine, type: 'transfer', occurredAt: ago(8), amountMinor: 12_000_000, accountId: wallet.id, toAccountId: kopilka.id, toAmountMinor: 12_000_000, toCurrency: 'UZS' });
    insertTx(hid, { ...mine, type: 'expense', occurredAt: ago(1), amountMinor: 800_000, accountId: wallet.id, categoryId: cat('cafe'), note: 'muzqaymoq' });
    insertTx(hid, {
      ...mine, type: 'transfer', occurredAt: ago(0, 1), amountMinor: 2_000_000, accountId: uzcard.id, toAccountId: wallet.id, toAmountMinor: 2_000_000, toCurrency: 'UZS',
      memberId: jasur.id, createdBy: jasur.id, purpose: 'allowance', note: 'haftalik', confirmStatus: 'pending', confirmMemberId: sardor.id,
    });
    plan.addGoal(hid, { title: 'Velosiped', icon: 'sport', targetMinor: 90_000_000, currency: 'UZS', accountId: kopilka.id, memberId: sardor.id, targetOn: null });
    if (options.secondHousehold) createHousehold({ name: 'Ijaradagi uy', displayName: 'Sardor' }, 'owner');
  }

  if (options.seeded) {
    const role = options.role ?? 'owner';
    seed(role === 'child' ? 'owner' : role);
    if (role === 'child') becomeChild();
  }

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
    debtId?: unknown;
    internalDebt?: unknown;
    purpose?: unknown;
  };
  type Checked = Omit<
    S['Transaction'],
    | 'id'
    | 'createdAt'
    | 'updatedAt'
    | 'source'
    | 'createdBy'
    | 'relatedId'
    | 'confirmStatus'
    | 'confirmMemberId'
    | 'utilityServiceId'
    | 'utilityPeriod'
    | 'recurringRuleId'
    | 'receiptRef'
    | 'receiptUrl'
    | 'secret'
    | 'secretUntil'
    | 'reconciled'
    | 'balances'
  > & {
    /** Who would have to confirm a transaction like this one (null: nobody). */
    confirmCandidate: number | null;
    /** Its link to an internal debt, if any. */
    internalMode: InternalMode | null;
  };

  const DEBT_TYPES: readonly S['TransactionType'][] = ['debt_out', 'debt_in', 'debt_charge', 'debt_opening'];
  const NO_ACCOUNT: readonly S['TransactionType'][] = ['debt_charge', 'debt_opening'];
  const PURPOSES = ['household', 'allowance', 'gift', 'other'];

  function checkTx(h: S['HouseholdDetail'], draft: TxDraft, original: S['Transaction'] | null): Response | Checked {
    const l = ledgerOf(h.id);
    const type = draft.type;
    const balanceEntry = type === 'opening' || type === 'adjustment';
    if (!isInt(draft.amountMinor) || (balanceEntry ? draft.amountMinor === 0 : draft.amountMinor < 1)) return invalid('amountMinor');
    const amount = draft.amountMinor;
    if (Math.abs(amount) > LIMITS.txAmount) return outOfRange('amountMinor');
    let account: S['Account'] | undefined;
    if (NO_ACCOUNT.includes(type)) {
      if (draft.accountId !== undefined && draft.accountId !== null) return invalid('accountId', 'not_allowed');
    } else {
      account = l.accounts.find((a) => a.id === draft.accountId);
      if (!account) return invalid('accountId', 'unknown');
      if (account.archived && account.id !== original?.accountId) return error(422, 'archived', 'Hisob arxivlangan');
    }
    const occurredAt = draft.occurredAt === undefined ? nowIso() : draft.occurredAt;
    if (!isStr(occurredAt) || Number.isNaN(Date.parse(occurredAt))) return invalid('occurredAt');
    if (Date.parse(occurredAt) > clock().getTime() + 864e5) return invalid('occurredAt', 'future');
    const memberId = draft.memberId === undefined ? h.myMemberId : draft.memberId;
    if (!h.members.some((m) => m.id === memberId) && memberId !== original?.memberId) return invalid('memberId', 'unknown');
    const note = draft.note === undefined ? '' : draft.note;
    if (!isStr(note) || note.length > 500) return invalid('note');
    const realOther = (mid: number | null | undefined) => {
      const m = h.members.find((x) => x.id === mid);
      return m && !m.isVirtual && m.id !== h.myMemberId ? m.id : null;
    };

    let categoryId: number | null = null;
    let category: S['Category'] | undefined;
    let toAccountId: number | null = null;
    let toAmountMinor: number | null = null;
    let toCurrency: string | null = null;
    let currency = account?.currency ?? '';
    let to: S['Account'] | undefined;
    if (type === 'expense' || type === 'income' || type === 'debt_charge') {
      category = l.categories.find((c) => c.id === draft.categoryId);
      if (!category || (type !== 'debt_charge' && category.kind !== type)) return invalid('categoryId');
      if (category.archived && category.id !== original?.categoryId) return error(422, 'archived', 'Toifa arxivlangan');
      categoryId = category.id;
    } else if (type === 'debt_opening') {
      if (draft.categoryId !== undefined && draft.categoryId !== null) return invalid('categoryId', 'not_allowed');
    } else if (type === 'transfer' && account) {
      to = l.accounts.find((a) => a.id === draft.toAccountId);
      if (!to || to.id === account.id) return invalid('toAccountId');
      if (to.archived && to.id !== original?.toAccountId) return error(422, 'archived', 'Hisob arxivlangan');
      toAccountId = to.id;
      toCurrency = to.currency;
      if (to.currency !== account.currency) {
        if (!isInt(draft.toAmountMinor) || draft.toAmountMinor < 1) return error(422, 'currency_mismatch', 'Valyutalar har xil');
        toAmountMinor = draft.toAmountMinor;
      } else {
        if (draft.toAmountMinor !== undefined && draft.toAmountMinor !== amount) return invalid('toAmountMinor');
        toAmountMinor = amount;
      }
    }

    let debtId: number | null = null;
    let debtDeltaMinor: number | null = null;
    let confirmCandidate: number | null = null;
    let internalMode: InternalMode | null = null;
    let purpose: S['Transaction']['purpose'] = original?.purpose ?? null;

    if (DEBT_TYPES.includes(type)) {
      if (draft.internalDebt !== undefined) return invalid('internalDebt', 'not_allowed');
      // Editing may move a movement to another external debt (`debtId`).
      const wanted = draft.debtId !== undefined ? draft.debtId : original ? original.debtId : undefined;
      const debt = l.debts.find((d) => d.id === wanted && d.kind === 'external');
      if (!debt) return invalid('debtId', 'unknown');
      if (debt.closed) return error(422, 'archived', 'Qarz yopilgan');
      if (account && account.currency !== debt.currency) return error(422, 'currency_mismatch', 'Qarz valyutasi boshqa');
      currency = debt.currency;
      debtId = debt.id;
      debtDeltaMinor = externalDelta(debt, type, amount, category?.kind);
      if (debtBalance(h.id, debt.id, original?.id) + debtDeltaMinor < 0) return outOfRange('amountMinor');
    } else {
      if (draft.debtId !== undefined) return invalid('debtId', 'not_allowed');
      // undefined: keep the link it has (recalculated below for the new accounts, member and amount);
      // null: unlink; lend / repay: link.
      const mode = draft.internalDebt === undefined ? (original ? (l.internalModes.get(original.id) ?? null) : null) : draft.internalDebt;
      if (mode !== null && mode !== 'lend' && mode !== 'repay') return invalid('internalDebt');
      if (mode !== null && type === 'transfer' && account && to) {
        const fromOwner = account.ownerMemberId;
        const toOwner = to.ownerMemberId;
        if (fromOwner === null || toOwner === null || fromOwner === toOwner) return invalid('internalDebt', 'owners');
        if (account.currency !== to.currency) return invalid('internalDebt', 'currency');
        const pair = internalDebtFor(h.id, fromOwner, toOwner, account.currency);
        debtId = pair.id;
        // lend: the receiver owes the sender more; repay: the sender owes the receiver less.
        debtDeltaMinor = mode === 'lend' ? internalDelta(pair, fromOwner, amount) : internalDelta(pair, toOwner, -amount);
        confirmCandidate = realOther(toOwner) ?? realOther(fromOwner);
        internalMode = mode;
      } else if (mode !== null && type === 'expense' && account) {
        if (mode !== 'lend') return invalid('internalDebt');
        const owner = account.ownerMemberId;
        if (owner === null || owner === memberId) return invalid('internalDebt', 'member');
        const pair = internalDebtFor(h.id, owner, memberId as number, account.currency);
        debtId = pair.id;
        debtDeltaMinor = internalDelta(pair, owner, amount);
        confirmCandidate = realOther(memberId as number);
        internalMode = mode;
      } else if (mode !== null) {
        return invalid('internalDebt');
      }
    }

    if (type === 'transfer' && to) {
      if (draft.purpose === null) purpose = null;
      else if (draft.purpose !== undefined) {
        if (!isStr(draft.purpose) || !PURPOSES.includes(draft.purpose)) return invalid('purpose');
        purpose = draft.purpose as S['Transaction']['purpose'];
      }
      confirmCandidate ??= realOther(to.ownerMemberId);
    } else if (draft.purpose !== undefined && draft.purpose !== null) {
      return invalid('purpose', 'transfer_only');
    }

    return {
      type,
      occurredAt: new Date(occurredAt).toISOString(),
      amountMinor: amount,
      currency,
      accountId: account?.id ?? null,
      toAccountId,
      toAmountMinor,
      toCurrency,
      categoryId,
      memberId: memberId as number,
      note,
      debtId,
      debtDeltaMinor,
      purpose,
      confirmCandidate,
      internalMode,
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
          const allowed: Role[] = target.isVirtual ? ['adult', 'child'] : ['owner', 'adult', 'viewer', 'proxy', 'child'];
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
        // Contract: what was still pending for the member is cancelled (nobody could decide it).
        for (const tx of l.txs) {
          if (tx.confirmStatus === 'pending' && tx.confirmMemberId === target.id) {
            tx.confirmStatus = 'none';
            tx.confirmMemberId = null;
            tx.updatedAt = versionIso();
          }
        }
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
      if (body.role !== 'adult' && body.role !== 'viewer' && body.role !== 'proxy' && body.role !== 'child') return invalid('role');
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

    // Everything below is the ledger. A child (phase 6) reaches only these, and only for their own
    // wallet (contract: "Bolalar rejimi"); everything else is 403.
    const child = h.myRole === 'child';
    const own = new Set(l.accounts.filter((a) => a.ownerMemberId === h.myMemberId).map((a) => a.id));
    // A secret expense: its author sees the real category, note and reveal day; everyone else the
    // sealed row as it is stored ("Sirli xarajat", no note, no day).
    const present = presentFor(h);
    const shown = (tx: S['Transaction']): S['Transaction'] => present(child ? { ...tx, debtId: null, debtDeltaMinor: null } : tx);
    const sealedByOther = (tx: S['Transaction']) => tx.secret && l.secrets.get(tx.id)?.author !== h.myMemberId;
    const visible = (tx: S['Transaction']) => !child || (tx.accountId !== null && own.has(tx.accountId)) || (tx.toAccountId !== null && own.has(tx.toAccountId));
    if (child) {
      const open =
        ((rest === '/accounts' || rest === '/categories' || rest === '/summary' || rest === '/frequent-expenses') && method === 'GET') ||
        rest === '/transactions' ||
        /^\/transactions\/\d+(\/confirm|\/receipt-items)?$/.test(rest) ||
        /^\/goals(\/\d+)?$/.test(rest) ||
        ((rest === '/bank-messages/parse' ||
          rest === '/bank-messages/parse-batch' ||
          rest === '/bank-messages/parse-pdf' ||
          rest === '/bank-balances/parse' ||
          rest === '/receipts/parse' ||
          rest === '/receipts/fetch') &&
          method === 'POST');
      if (!open) return forbidden();
    } else {
      const read = need('ledger.read');
      if (read) return read;
    }

    // Smart entry: drafts only, nothing is written (contract: parseBankMessage, parseBankPdf, parseReceipt).
    const buildBankDraft = (p: ParsedBank, keySource: string | null): S['BankDraft'] => {
      const accounts = withBalance(hid, l.accounts.filter((a) => !a.archived && (!child || own.has(a.id))));
      const matches = p.cardLast4 ? accounts.filter((a) => a.cardLast4 === p.cardLast4 && a.currency === p.currency) : [];
      const account = matches.length === 1 ? matches[0]! : null;
      const distinct = keySource !== null || p.occurredAt !== null || p.balanceAfterMinor !== null;
      const clientId = distinct ? bankClientId(keySource ?? `${p.type}|${p.amountMinor}|${p.currency}|${p.occurredAt ?? ''}|${p.cardLast4 ?? ''}`) : crypto.randomUUID();
      const knownId = distinct ? l.clientIds.get(clientId) : undefined;
      const existing = knownId === undefined ? undefined : l.txs.find((x) => x.id === knownId && x.createdBy === h.myMemberId);
      let possibleDuplicateId: number | null = null;
      if (!existing) {
        // The server's rule (internal/ledger/duplicate.go): within 5 minutes, or from the start of the
        // operation's day to 24 hours after it unless the entry has another balance from the bank.
        const target = p.occurredAt !== null ? new Date(p.occurredAt) : clock();
        const distance = (x: S['Transaction']) => Math.abs(Date.parse(x.occurredAt) - target.getTime());
        const otherOperation = (x: S['Transaction']) =>
          !child && [...l.txBalances].some(([key, b]) => (x.type === p.type ? key.startsWith(`${x.id}:`) : key === `${x.id}:${account?.id}`) && b.statedSource === 'bank' && b.statedBalanceMinor !== p.balanceAfterMinor);
        // Of the draft's type, or the same money moved the same way on the draft's own account.
        const sameMoney = (x: S['Transaction']) => {
          if (x.type === 'transfer' && p.type === 'income') return account !== null && x.toAccountId === account.id && x.toAmountMinor === p.amountMinor && x.toCurrency === p.currency;
          if (x.amountMinor !== p.amountMinor || x.currency !== p.currency) return false;
          return x.type === p.type || (account !== null && x.accountId === account.id && (p.type === 'expense' ? x.type === 'transfer' || x.type === 'debt_out' : x.type === 'debt_in'));
        };
        const onAccount = (x: S['Transaction']) => account !== null && (x.accountId === account.id || x.toAccountId === account.id);
        const candidates = l.txs
          .filter(
            (x) =>
              sameMoney(x) &&
              x.relatedId === null &&
              visible(x) &&
              (distance(x) <= 5 * 60_000 ||
                (dayKey(x.occurredAt, h.timezone) >= dayKey(target, h.timezone) &&
                  Date.parse(x.occurredAt) - target.getTime() <= 24 * 3_600_000 &&
                  !otherOperation(x))),
          )
          .sort((a, b) => Number(onAccount(b)) - Number(onAccount(a)) || distance(a) - distance(b) || a.id - b.id);
        possibleDuplicateId = candidates[0]?.id ?? null;
      }
      const remembered = p.merchant ? l.phrases.get(p.merchant.toLowerCase()) : undefined;
      const proposed = child
        ? { categoryId: null, categorySource: null, ruleTransferAccountId: null }
        : suggestBankCategory({
            merchant: p.merchant, kind: p.type, account, remembered,
            rules: h.myRole === 'owner' || h.myRole === 'adult' ? l.statementRules : [],
            categories: l.categories, accounts: l.accounts, txs: l.txs, now: clock(),
          });
      const after = account ? account.balanceMinor + (p.type === 'expense' ? -p.amountMinor : p.amountMinor) : 0;
      return {
        type: p.type,
        amountMinor: p.amountMinor,
        currency: p.currency,
        occurredAt: p.occurredAt,
        cardLast4: p.cardLast4,
        accountId: account?.id ?? null,
        merchant: p.merchant,
        ...proposed,
        cashbackMinor: child ? null : (p.cashbackMinor ?? null),
        feeMinor: p.feeMinor ?? null,
        balanceAfterMinor: p.balanceAfterMinor,
        balanceDiffMinor: account && p.balanceAfterMinor !== null && !existing ? p.balanceAfterMinor - after : null,
        clientId,
        existingTransactionId: existing?.id ?? null,
        possibleDuplicateId,
        suggestedTransfer: p.suggestedTransfer,
        directionAssumed: p.directionAssumed,
      };
    };
    const draftFromParsed = (p: ParsedBank, keySource: string | null) => json(200, buildBankDraft(p, keySource));
    if (rest === '/bank-messages/parse' && method === 'POST') {
      const denied = need('smart.entry');
      if (denied) return denied;
      if (!isStr(body.text) || body.text.length < 1 || body.text.length > 2000) return invalid('text');
      const p = parseBankText(body.text);
      if (!p) return invalid('text', 'unrecognized');
      const distinct = p.occurredAt !== null || p.balanceAfterMinor !== null;
      return draftFromParsed(p, distinct ? body.text : null);
    }
    if (rest === '/bank-messages/parse-batch' && method === 'POST') {
      const denied = need('smart.entry');
      if (denied) return denied;
      if (!isStr(body.text) || body.text.length < 1 || body.text.length > 12000) return invalid('text');
      const items: S['BankDraft'][] = [];
      let unrecognized = 0;
      for (const chunk of splitBankMessagesMock(body.text)) {
        const p = parseBankText(chunk);
        if (!p) {
          unrecognized++;
          continue;
        }
        const distinct = p.occurredAt !== null || p.balanceAfterMinor !== null;
        items.push(buildBankDraft(p, distinct ? chunk : null));
      }
      if (items.length === 0) return invalid('text', 'unrecognized');
      return json(200, { items, unrecognized });
    }
    if (rest === '/bank-balances/parse' && method === 'POST') {
      const denied = need('smart.entry');
      if (denied) return denied;
      if (!isStr(body.text) || body.text.length < 1 || body.text.length > 4000) return invalid('text');
      const cards = parseBankBalancesText(body.text);
      if (!cards) return invalid('text', 'unrecognized');
      const accounts = withBalance(hid, l.accounts.filter((a) => !a.archived && (!child || own.has(a.id))));
      return json(200, {
        cards: cards.map((c) => {
          const matches = accounts.filter((a) => a.cardLast4 === c.cardLast4 && a.currency === c.currency);
          const acc = matches.length === 1 ? matches[0]! : null;
          return {
            ...c,
            accountId: acc?.id ?? null,
            accountName: acc?.name ?? null,
            currentBalanceMinor: acc ? acc.balanceMinor : null,
            diffMinor: acc ? c.balanceMinor - acc.balanceMinor : null,
          };
        }),
      });
    }
    if (rest === '/ingest-tokens' && method === 'GET') {
      const denied = need('tx.write');
      if (denied) return denied;
      return json(200, { items: l.ingestTokens });
    }
    if (rest === '/ingest-tokens' && method === 'POST') {
      const denied = need('tx.write');
      if (denied) return denied;
      const label = isStr(body.label) ? body.label.trim() : '';
      if (!label || label.length > 60) return invalid('label');
      if (l.ingestTokens.length >= 5) return error(409, 'limit_reached', 'Bir xonadonda koʻpi bilan 5 ta faol telefon tokeni boʻlishi mumkin', { limit: 'ingest_tokens', max: 5 });
      const secret = `rzi_mock_${crypto.randomUUID().replace(/-/g, '')}`;
      const tok: S['IngestToken'] = { id: id(), label, tokenPrefix: secret.slice(0, 10), createdAt: nowIso(), lastUsedAt: null };
      l.ingestTokens.unshift(tok);
      return json(201, { ...tok, secret });
    }
    const revokeTok = /^\/ingest-tokens\/(\d+)$/.exec(rest);
    if (revokeTok && method === 'DELETE') {
      const denied = need('tx.write');
      if (denied) return denied;
      const tokId = Number(revokeTok[1]);
      const idx = l.ingestTokens.findIndex((t) => t.id === tokId);
      if (idx < 0) return notFound();
      l.ingestTokens.splice(idx, 1);
      return new Response(null, { status: 204 });
    }
    if (rest === '/bank-messages/parse-pdf' && method === 'POST') {
      const denied = need('smart.entry');
      if (denied) return denied;
      if (!isStr(body.pdfBase64) || body.pdfBase64.length < 1) return invalid('pdfBase64', 'required');
      if (body.pdfBase64.length > 3 * 1024 * 1024) return invalid('pdfBase64', 'too_long');
      let b64 = body.pdfBase64.trim();
      const idx = b64.indexOf(';base64,');
      if (b64.startsWith('data:') && idx >= 0) b64 = b64.slice(idx + 8);
      let rawStr: string;
      try {
        rawStr = atob(b64);
      } catch {
        return invalid('file');
      }
      if (rawStr.length === 0) return invalid('file', 'required');
      if (rawStr.length > 2 * 1024 * 1024) return invalid('file', 'too_large');
      const bytes = Uint8Array.from(rawStr, (c) => c.charCodeAt(0));
      const p = parseBankPdfBytes(bytes);
      if (!p) return invalid('file', 'unrecognized');
      const key = p.reference ? `pdf:${p.reference}` : p.occurredAt !== null ? `pdf:${p.amountMinor}:${p.currency}:${p.occurredAt}:${p.cardLast4 ?? ''}` : null;
      return draftFromParsed(p, key);
    }
    if (rest === '/receipts/parse' && method === 'POST') {
      const denied = need('smart.entry');
      if (denied) return denied;
      if (!isStr(body.text) || body.text.length < 1 || body.text.length > 600) return invalid('text');
      const p = parseReceiptLink(body.text);
      if (!p) return invalid('text', 'unrecognized');
      const dup = l.txs.find((x) => x.receiptRef === p.receiptRef);
      return json(200, { ...p, currency: 'UZS', duplicate: !!dup, existingTransactionId: dup && visible(dup) ? dup.id : null, fetchAvailable: true });
    }
    // Chekdagi mahsulotlar: a synthetic receipt for any reference (the /epi sample: the tax system
    // gives no usable answer). Nothing is written.
    if (rest === '/receipts/fetch' && method === 'POST') {
      const denied = need('smart.entry');
      if (denied) return denied;
      if (!isStr(body.receiptRef) || !/^[A-Za-z0-9]{1,40}:[0-9]{1,20}:[0-9]{14}:[0-9]{1,20}(:epi)?$/.test(body.receiptRef)) return invalid('receiptRef');
      const content = receiptContentOf(body.receiptRef);
      if (!content) return error(502, 'receipt_fetch_failed', 'Chek maʼlumotini olib boʻlmadi', { reason: 'unavailable' });
      return json(200, content);
    }

    const statement = expert.statement(h, rest, method, url);
    if (statement) return statement;
    const statementRules = expert.rules(h, rest, method, body);
    if (statementRules) return statementRules;
    const checkpointRoutes = checkpoints.routes(h, rest, method, body);
    if (checkpointRoutes) return checkpointRoutes;
    const sharedRoutes = sharedUtil.householdRoutes(h, rest, method, body);
    if (sharedRoutes) return sharedRoutes;
    const giftRoutes = circles.giftRoutes(h, rest, method, body, url);
    if (giftRoutes) return giftRoutes;
    const utilities = util.routes(h, rest, method, body, url);
    if (utilities) return utilities;
    const pocketMoney = pocket.routes(h, rest, method, body, url);
    if (pocketMoney) return pocketMoney;
    const shoppingRoutes = shopping.routes(h, rest, method, body);
    if (shoppingRoutes) return shoppingRoutes;
    const planning = plan.routes(h, rest, method, body, url, child ? own : undefined);
    if (planning) return planning;

    // Accounts
    if (rest === '/accounts' && method === 'GET') {
      const includeArchived = url.searchParams.get('includeArchived') === 'true';
      const list = l.accounts.filter((a) => (includeArchived || !a.archived) && (!child || own.has(a.id))).sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id);
      // Row-level security hides the checkpoints from a child.
      return json(200, { items: withBalance(hid, list).map((a) => (child ? { ...a, reconciledUntil: null } : a)) });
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
        allowNegative: typeof body.allowNegative === 'boolean' ? body.allowNegative : false,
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
        if (body.expectedBalanceMinor !== undefined && !isInt(body.expectedBalanceMinor)) return invalid('expectedBalanceMinor');
        const current = balances(hid).get(account.id) ?? 0;
        // The balance the client computed from moved meanwhile: nothing is written.
        if (body.expectedBalanceMinor !== undefined && body.expectedBalanceMinor !== current) return error(409, 'balance_changed', 'Balans oʻzgargan', { balanceMinor: current });
        const diff = body.actualBalanceMinor - current;
        const transaction =
          diff === 0
            ? null
            : insertTx(hid, { type: 'adjustment', occurredAt: nowIso(), amountMinor: diff, currency: account.currency, accountId: account.id, toAccountId: null, toAmountMinor: null, toCurrency: null, categoryId: null, memberId: h.myMemberId, note: isStr(body.note) ? body.note : '', source: 'app', createdBy: h.myMemberId });
        return json(200, { account: withBalance(hid, [account])[0], transaction: transaction ? presentFor(h)(transaction) : null });
      }
      if (!m[2] && method === 'PATCH') {
        if (body.name !== undefined && (!isStr(body.name) || !body.name.trim() || body.name.length > 60)) return invalid('name');
        if (body.ownerMemberId !== undefined && body.ownerMemberId !== null && !h.members.some((x) => x.id === body.ownerMemberId)) return invalid('ownerMemberId');
        if (body.cardLast4 !== undefined && body.cardLast4 !== null && (account.type !== 'card' || !isStr(body.cardLast4) || !/^\d{4}$/.test(body.cardLast4))) return invalid('cardLast4');
        if (body.archived !== undefined && typeof body.archived !== 'boolean') return invalid('archived');
        if (body.allowNegative !== undefined && typeof body.allowNegative !== 'boolean') return invalid('allowNegative');
        if (isStr(body.name)) account.name = body.name.trim();
        if (body.ownerMemberId !== undefined) account.ownerMemberId = body.ownerMemberId as number | null;
        if (body.cardLast4 !== undefined) account.cardLast4 = body.cardLast4;
        if (isInt(body.sortOrder)) account.sortOrder = body.sortOrder;
        if (typeof body.allowNegative === 'boolean') account.allowNegative = body.allowNegative;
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

    // «Yaqin toʻlovlar» (mockUpcoming.ts): every reader (the child was turned away above); gap rows
    // for an owner or adult only.
    if (rest === '/upcoming' && method === 'GET') {
      const days = parseUpcomingDays(url.searchParams.get('days'));
      if (typeof days === 'string') return invalid('days', days);
      const today = dayKey(clock(), h.timezone);
      return json(
        200,
        upcomingPayments({
          today,
          days,
          householdId: hid,
          gapRows: h.myRole === 'owner' || h.myRole === 'adult',
          rules: util.forecastSources(h, today.slice(0, 7)).rules,
          services: util.upcomingServices(h, monthsOf(today, shiftDay(today, days - 1))),
          debts: l.debts.map((d) => ({ ...d, balanceMinor: debtBalance(hid, d.id), counterparty: l.counterparties.find((c) => c.id === d.counterpartyId)?.name ?? '' })),
          debtMoves: l.txs.filter((tx) => tx.debtId !== null && tx.debtDeltaMinor).map((tx) => ({ debtId: tx.debtId!, day: dayKey(tx.occurredAt, h.timezone), deltaMinor: tx.debtDeltaMinor! })),
          pocket: pocket.upcomingRules(h),
          gaps: circles.upcomingGaps(hid),
        }),
      );
    }

    // Quick entry (mockFrequent.ts): whoever records transactions, and a child for their own wallet.
    if (rest === '/frequent-expenses' && method === 'GET') {
      const denied = child ? null : need('tx.write');
      if (denied) return denied;
      return json(200, {
        items: frequentExpenses({
          txs: l.txs,
          accounts: l.accounts,
          categories: l.categories,
          memberId: h.myMemberId,
          now: clock(),
          visibleAccounts: child ? own : undefined,
          circlePayments: sharedUtil.paymentTxIds(),
        }),
      });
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
      const debtId = q.has('debtId') ? Number(q.get('debtId')) : null;
      const awaitingMe = q.get('awaitingMe') === 'true';
      const rejectedMine = q.get('rejectedMine') === 'true';
      const relatedId = q.has('relatedId') ? Number(q.get('relatedId')) : null;
      const text = q.get('q')?.toLowerCase() ?? '';
      const categoryIds = categoryId === null ? null : new Set([categoryId, ...l.categories.filter((c) => c.parentId === categoryId).map((c) => c.id)]);
      let items = sortedTxs(hid).filter(
        (tx) =>
          visible(tx) &&
          (!from || Date.parse(tx.occurredAt) >= Date.parse(from)) &&
          (!to || Date.parse(tx.occurredAt) < Date.parse(to)) &&
          (!type || tx.type === type) &&
          (accountId === null || tx.accountId === accountId || tx.toAccountId === accountId) &&
          (categoryIds === null || (tx.categoryId !== null && categoryIds.has(tx.categoryId))) &&
          (memberId === null || tx.memberId === memberId) &&
          (debtId === null || (!child && tx.debtId === debtId)) &&
          (!awaitingMe || (tx.confirmStatus === 'pending' && tx.confirmMemberId === h.myMemberId)) &&
          (!rejectedMine || (tx.confirmStatus === 'rejected' && tx.createdBy === h.myMemberId)) &&
          (relatedId === null || tx.relatedId === relatedId) &&
          util.matchesFilters(tx, q) &&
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
      return json(200, { items: page.map(shown), nextCursor });
    }
    if (rest === '/transactions' && method === 'POST') {
      // The body's own check, before the role: an opening balance comes with its account (or in a
      // batch), an adjustment from adjustAccountBalance.
      if (body.type === 'opening' || body.type === 'adjustment') return invalid('type', 'not_allowed');
      if (child) {
        // Contract: a child records only plain movements of their own wallet, as themselves.
        if (body.type !== 'expense' && body.type !== 'income' && body.type !== 'transfer') return forbidden();
        if (['debtId', 'internalDebt', 'feeMinor', 'utilityServiceId', 'recurringRuleId', 'secretUntil', 'statedBalanceMinor', 'toStatedBalanceMinor', 'statedBalanceSource', 'verifyBalance', 'toVerifyBalance'].some((k) => body[k] !== undefined)) return forbidden();
        if (body.memberId !== undefined && body.memberId !== h.myMemberId) return forbidden();
        if (!own.has(body.accountId as number)) return invalid('accountId', 'not_found');
        if (body.type === 'transfer' && !own.has(body.toAccountId as number)) return invalid('toAccountId', 'not_found');
      } else {
        const denied = need('tx.write');
        if (denied) return denied;
      }
      const creatable = ['expense', 'income', 'transfer', 'debt_out', 'debt_in', 'debt_charge', 'debt_opening'];
      if (!isStr(body.type) || !creatable.includes(body.type)) return invalid('type');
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
            found.accountId === (body.accountId ?? null) &&
            (present(found).categoryId ?? undefined) === body.categoryId &&
            (found.type.startsWith('debt_') ? found.debtId === body.debtId : true) &&
            // The secret is part of the request: secret or not, and its day.
            (l.secrets.get(found.id)?.until ?? null) === ((body.secretUntil as string | undefined) ?? null) &&
            sameTo;
          return same ? json(200, present(found)) : error(409, 'conflict', 'clientId boshqa amalga tegishli');
        }
      }
      // Phase 3: a rule's due date already paid answers with that transaction.
      const linked = util.beforeCreate(h, body);
      if (linked instanceof Response) return linked;
      if ('existing' in linked) return json(200, linked.existing);
      if (body.type !== 'transfer' && body.feeMinor !== undefined) return invalid('feeMinor', 'transfer_only');
      if (child && (body.cashbackMinor !== undefined || body.cashbackAccountId !== undefined)) return forbidden();
      if (body.type !== 'expense' && (body.cashbackMinor !== undefined || body.cashbackAccountId !== undefined)) {
        return invalid(body.cashbackMinor !== undefined ? 'cashbackMinor' : 'cashbackAccountId', 'not_allowed');
      }
      if (body.cashbackAccountId !== undefined && body.cashbackMinor === undefined) {
        return invalid('cashbackAccountId', 'not_allowed');
      }
      // Phase 6: one receipt, one transaction in the household; a remembered phrase.
      if (body.receiptRef !== undefined) {
        if (body.type !== 'expense' || !isStr(body.receiptRef) || !/^[A-Za-z0-9]{1,40}:[0-9]{1,20}:[0-9]{14}:[0-9]{1,20}(:epi)?$/.test(body.receiptRef)) return invalid('receiptRef');
        const dup = l.txs.find((x) => x.receiptRef === body.receiptRef);
        if (dup) return error(409, 'duplicate_receipt', 'Chek allaqachon yozilgan', visible(dup) ? { transactionId: dup.id } : undefined);
      }
      let items: S['ReceiptItem'][] | null = null;
      if (body.receiptItems !== undefined) {
        if (body.receiptRef === undefined) return invalid('receiptItems', 'not_allowed');
        items = receiptItemsOf(body.receiptItems);
        if (!items) return invalid('receiptItems');
        if (!isInt(body.amountMinor) || !receiptLinesFit(body.amountMinor, items)) return invalid('receiptItems', 'lines_total');
      }
      if (body.rememberPhrase !== undefined) {
        if ((body.type !== 'expense' && body.type !== 'income') || !isStr(body.rememberPhrase) || !body.rememberPhrase.trim() || body.rememberPhrase.length > 60) return invalid('rememberPhrase');
      }
      if (body.feeMinor !== undefined && (!isInt(body.feeMinor) || body.feeMinor < 1 || body.feeMinor > LIMITS.txAmount)) return invalid('feeMinor');
      if (body.cashbackMinor !== undefined && (!isInt(body.cashbackMinor) || body.cashbackMinor < 1 || body.cashbackMinor > LIMITS.txAmount)) return invalid('cashbackMinor');
      // A secret expense: nothing linked that could tell what it was.
      const secretUntil = body.secretUntil;
      if (secretUntil !== undefined) {
        if (body.type !== 'expense' || ['receiptRef', 'internalDebt', 'utilityServiceId', 'utilityPeriod', 'recurringRuleId', 'cashbackMinor', 'cashbackAccountId'].some((k) => body[k] !== undefined)) {
          return invalid('secretUntil', 'not_allowed');
        }
        if (!isDate(secretUntil)) return invalid('secretUntil');
        if (!secretDayOk(secretUntil)) return outOfRange('secretUntil');
      }
      if (body.verifyBalance === true || body.toVerifyBalance === true) {
        const denied = need('ledger.manage');
        if (denied) return denied;
      }
      if (NO_ACCOUNT.includes(body.type as S['TransactionType']) && (body.statedBalanceMinor !== undefined || body.verifyBalance === true)) {
        return invalid(body.statedBalanceMinor !== undefined ? 'statedBalanceMinor' : 'verifyBalance', 'not_allowed');
      }
      if (body.type !== 'transfer' && (body.toStatedBalanceMinor !== undefined || body.toVerifyBalance === true)) {
        return invalid(body.toStatedBalanceMinor !== undefined ? 'toStatedBalanceMinor' : 'toVerifyBalance', 'not_allowed');
      }
      const checked = checkTx(h, body as TxDraft, null);
      if (checked instanceof Response) return checked;
      const { confirmCandidate, internalMode, ...fields } = checked;
      let cashback: Effective & { categoryId: number } | null = null;
      if (isInt(body.cashbackMinor)) {
        const cbAccountId = body.cashbackAccountId !== undefined ? body.cashbackAccountId : fields.accountId;
        if (!isInt(cbAccountId)) return invalid('cashbackAccountId');
        const cbAcc = l.accounts.find((a) => a.id === cbAccountId);
        if (!cbAcc) return invalid('cashbackAccountId', 'not_found');
        if (cbAcc.archived) return invalid('cashbackAccountId', 'archived');
        if (cbAcc.currency !== fields.currency) return invalid('cashbackAccountId', 'currency_mismatch');
        const cbCat = l.categories.find((c) => c.systemKey === 'cashback') ?? l.categories.find((c) => c.kind === 'income' && !c.archived)!;
        cashback = { type: 'income', amountMinor: body.cashbackMinor, accountId: cbAcc.id, toAccountId: null, toAmountMinor: null, categoryId: cbCat.id };
      }
      const fee = isInt(body.feeMinor) ? { type: 'expense' as const, amountMinor: body.feeMinor, accountId: fields.accountId, toAccountId: null, toAmountMinor: null } : null;
      const extraEffects: Effective[] = [];
      if (fee) extraEffects.push(fee);
      if (cashback) extraEffects.push(cashback);
      const balanceError = checkBalances(hid, fields, null, extraEffects);
      if (balanceError) return balanceError;
      const tx = insertTx(hid, {
        ...fields,
        source: 'app',
        createdBy: h.myMemberId,
        confirmStatus: confirmCandidate === null ? 'none' : 'pending',
        confirmMemberId: confirmCandidate,
        ...linked.link,
        receiptRef: isStr(body.receiptRef) ? body.receiptRef : null,
        // Stored sealed; the real category and note are kept for the author (l.secrets).
        ...(isStr(secretUntil) ? { categoryId: secretCategory(hid).id, note: '', secret: true } : {}),
      });
      if (isStr(secretUntil)) l.secrets.set(tx.id, { author: h.myMemberId, categoryId: fields.categoryId!, note: fields.note, until: secretUntil });
      else if (isStr(body.rememberPhrase) && !child && tx.categoryId !== null) l.phrases.set(body.rememberPhrase.trim().toLowerCase(), tx.categoryId);
      if (items && items.length > 0) l.receiptItems.set(tx.id, items);
      util.afterCreate(h, linked.rule, tx, linked.due);
      if (internalMode) l.internalModes.set(tx.id, internalMode);
      if (fee) {
        const feeCategory = l.categories.find((c) => c.systemKey === 'fees') ?? l.categories.find((c) => c.kind === 'expense')!;
        insertTx(hid, { ...fee, occurredAt: tx.occurredAt, currency: tx.currency, toCurrency: null, categoryId: feeCategory.id, memberId: tx.memberId, note: '', source: 'app', createdBy: h.myMemberId, relatedId: tx.id });
      }
      if (cashback) {
        insertTx(hid, {
          type: 'income',
          amountMinor: cashback.amountMinor,
          accountId: cashback.accountId,
          toAccountId: null,
          toAmountMinor: null,
          occurredAt: tx.occurredAt,
          currency: tx.currency,
          toCurrency: null,
          categoryId: cashback.categoryId,
          memberId: tx.memberId,
          note: tx.note,
          source: 'app',
          createdBy: h.myMemberId,
          relatedId: tx.id,
        });
      }
      if (clientId !== null) l.clientIds.set(clientId, tx.id);
      if (tx.accountId !== null && (body.statedBalanceMinor !== undefined || body.verifyBalance === true)) {
        const bErr = applyMockBalanceMeta(h, tx, tx.accountId, {
          statedSet: body.statedBalanceMinor !== undefined,
          statedValue: body.statedBalanceMinor !== undefined ? (body.statedBalanceMinor as number) : null,
          source: body.statedBalanceSource,
          verified: body.verifyBalance === true ? true : undefined,
        });
        if (bErr) {
          l.txs = l.txs.filter((x) => x.id !== tx.id && x.relatedId !== tx.id);
          return bErr;
        }
      }
      if (tx.toAccountId !== null && (body.toStatedBalanceMinor !== undefined || body.toVerifyBalance === true)) {
        const bErr = applyMockBalanceMeta(h, tx, tx.toAccountId, {
          statedSet: body.toStatedBalanceMinor !== undefined,
          statedValue: body.toStatedBalanceMinor !== undefined ? (body.toStatedBalanceMinor as number) : null,
          source: body.statedBalanceSource,
          verified: body.toVerifyBalance === true ? true : undefined,
        });
        if (bErr) {
          l.txs = l.txs.filter((x) => x.id !== tx.id && x.relatedId !== tx.id);
          l.txBalances.delete(`${tx.id}:${tx.accountId}`);
          return bErr;
        }
      }
      const presented = presentFor(h)(tx);
      return json(201, tx.receiptRef ? { ...presented, hasReceiptItems: l.receiptItems.has(tx.id) } : presented);
    }
    if ((m = /^\/transactions\/(\d+)\/receipt-items$/.exec(rest)) && method === 'GET') {
      const tx = l.txs.find((x) => x.id === Number(m![1]));
      if (!tx || !visible(tx)) return notFound();
      return json(200, { transactionId: tx.id, currency: tx.currency, items: l.receiptItems.get(tx.id) ?? [] });
    }
    if ((m = /^\/transactions\/(\d+)\/balances\/(\d+)$/.exec(rest)) && method === 'PUT') {
      const tx = l.txs.find((x) => x.id === Number(m![1]));
      const accountId = Number(m[2]);
      const acc = l.accounts.find((a) => a.id === accountId);
      if (!tx || !visible(tx) || !acc) return notFound();
      if (child) return forbidden();
      const denied = need('tx.write') ?? (tx.type === 'opening' || tx.type === 'adjustment' ? need('ledger.manage') : null);
      if (denied) return denied;
      if (body.statedBalanceMinor === undefined && body.verified === undefined) return invalid('body', 'required');
      if (tx.accountId !== accountId && tx.toAccountId !== accountId) return invalid('accountId');
      if (body.statedBalanceMinor !== undefined && body.statedBalanceMinor !== null && !isInt(body.statedBalanceMinor)) return invalid('statedBalanceMinor');
      if (body.verified !== undefined && typeof body.verified !== 'boolean') return invalid('verified');
      const err = applyMockBalanceMeta(h, tx, accountId, {
        statedSet: body.statedBalanceMinor !== undefined,
        statedValue: typeof body.statedBalanceMinor === 'number' ? body.statedBalanceMinor : null,
        source: body.source,
        verified: typeof body.verified === 'boolean' ? body.verified : undefined,
      });
      if (err) return err;
      const presented = presentFor(h)(tx);
      return json(200, tx.receiptRef ? { ...presented, hasReceiptItems: l.receiptItems.has(tx.id) } : presented);
    }
    if ((m = /^\/transactions\/(\d+)\/confirm$/.exec(rest)) && method === 'POST') {
      const tx = l.txs.find((x) => x.id === Number(m![1]));
      if (!tx || !visible(tx)) return notFound();
      if (typeof body.accept !== 'boolean') return invalid('accept');
      if (tx.confirmMemberId !== h.myMemberId) return forbidden();
      if (tx.confirmStatus !== 'pending') return error(409, 'conflict', 'Allaqachon hal qilingan');
      tx.confirmStatus = body.accept ? 'confirmed' : 'rejected';
      tx.updatedAt = versionIso();
      return json(200, presentFor(h)(tx));
    }
    if ((m = /^\/transactions\/(\d+)$/.exec(rest))) {
      const tx = l.txs.find((x) => x.id === Number(m![1]));
      if (!tx || !visible(tx)) return notFound();
      if (method === 'GET') return json(200, tx.receiptRef ? { ...shown(tx), hasReceiptItems: l.receiptItems.has(tx.id) } : shown(tx));
      const denied = child
        ? tx.createdBy === h.myMemberId && (tx.type === 'expense' || tx.type === 'income' || tx.type === 'transfer')
          ? null
          : forbidden()
        : (need('tx.write') ?? (tx.type === 'opening' || tx.type === 'adjustment' ? need('ledger.manage') : null));
      if (denied) return denied;
      // Until it opens, a secret expense is changed only by its author, who alone sets its day.
      if (sealedByOther(tx) || (method === 'PATCH' && body.secretUntil !== undefined && (child || tx.createdBy !== h.myMemberId))) return forbidden();
      if (child && method === 'PATCH') {
        if (['debtId', 'internalDebt', 'memberId', 'statedBalanceMinor', 'toStatedBalanceMinor', 'statedBalanceSource', 'balanceVerified', 'toBalanceVerified'].some((k) => body[k] !== undefined && (k !== 'memberId' || body[k] !== h.myMemberId))) return forbidden();
        if (body.accountId !== undefined && !own.has(body.accountId as number)) return invalid('accountId', 'not_found');
        if (body.toAccountId !== undefined && !own.has(body.toAccountId as number)) return invalid('toAccountId', 'not_found');
      }
      if (method === 'DELETE') {
        // A transfer's fee goes with it.
        const removed = new Set(l.txs.filter((x) => x.id === tx.id || x.relatedId === tx.id).map((x) => x.id));
        l.txs = l.txs.filter((x) => !removed.has(x.id));
        for (const k of [...l.txBalances.keys()]) if (removed.has(Number(k.split(':')[0]))) l.txBalances.delete(k);
        l.internalModes.delete(tx.id);
        l.secrets.delete(tx.id);
        return json(204, undefined);
      }
      if (method === 'PATCH') {
        if (Object.keys(body).length === 0) return invalid('body', 'empty');
        if (tx.type === 'opening' || tx.type === 'adjustment') {
          const extra = Object.keys(body).filter((k) => !['amountMinor', 'occurredAt', 'note', 'statedBalanceMinor', 'statedBalanceSource', 'balanceVerified'].includes(k));
          if (extra.length > 0) return invalid(extra[0]!, 'not_editable');
        }
        if (NO_ACCOUNT.includes(tx.type) && body.accountId !== undefined) return invalid('accountId', 'not_allowed');
        // The secret: kept, moved to another day, set now, or opened now (null).
        const secret = l.secrets.get(tx.id);
        const until = body.secretUntil === undefined ? (secret?.until ?? null) : (body.secretUntil as string | null);
        if (body.secretUntil !== undefined && body.secretUntil !== null) {
          // Only on creation: a secret's day may move, a plain expense is not sealed later.
          if (!secret) return invalid('secretUntil', 'not_allowed');
          if (!isDate(body.secretUntil)) return invalid('secretUntil');
          if (!secretDayOk(body.secretUntil)) return outOfRange('secretUntil');
        }
        if (until !== null && (tx.utilityServiceId !== null || tx.debtId !== null || tx.receiptRef !== null || tx.recurringRuleId !== null || tx.relatedId !== null)) {
          return invalid('secretUntil', 'not_allowed');
        }
        if (until !== null && ((body.utilityServiceId !== undefined && body.utilityServiceId !== null) || (body.internalDebt !== undefined && body.internalDebt !== null))) {
          return invalid(body.utilityServiceId !== undefined ? 'utilityServiceId' : 'internalDebt', 'not_allowed');
        }
        const current = present(tx); // the real category and note, for the author of a secret
        const merged: TxDraft = {
          // Absent: keep (purpose, loan link, debt); null clears the purpose or unlinks the loan.
          purpose: body.purpose,
          internalDebt: body.internalDebt,
          debtId: body.debtId,
          type: tx.type,
          amountMinor: body.amountMinor ?? tx.amountMinor,
          accountId: body.accountId ?? tx.accountId,
          categoryId: body.categoryId ?? current.categoryId,
          toAccountId: body.toAccountId ?? tx.toAccountId,
          toAmountMinor: body.toAmountMinor ?? (tx.type === 'transfer' && tx.currency !== tx.toCurrency ? tx.toAmountMinor : undefined),
          occurredAt: body.occurredAt ?? tx.occurredAt,
          memberId: body.memberId ?? tx.memberId,
          note: body.note ?? current.note,
        };
        // Same-currency transfer: a new amount moves both sides.
        if (tx.type === 'transfer' && body.toAmountMinor === undefined) {
          const from = l.accounts.find((a) => a.id === merged.accountId);
          const to = l.accounts.find((a) => a.id === merged.toAccountId);
          if (from && to && from.currency === to.currency) merged.toAmountMinor = undefined;
          // A cross-currency destination whose currency changed: the old arrived amount means nothing.
          else if (from && to && to.currency !== tx.toCurrency) merged.toAmountMinor = undefined;
        }
        // The fee moves with the source account, so it cannot go to another currency.
        const fee = tx.type === 'transfer' ? l.txs.find((x) => x.relatedId === tx.id) : undefined;
        const newSource = l.accounts.find((a) => a.id === merged.accountId);
        if (fee && newSource && newSource.currency !== fee.currency) return invalid('accountId', 'fee_currency');
        // Moved to an account in another currency: the amount does not convert by itself.
        const movedTo = l.accounts.find((a) => a.id === merged.accountId);
        if (movedTo && movedTo.currency !== tx.currency && body.amountMinor === undefined) {
          return error(422, 'currency_mismatch', 'Valyuta oʻzgardi: summa kerak');
        }
        const checked = checkTx(h, merged, current);
        if (checked instanceof Response) return checked;
        const { confirmCandidate, internalMode, ...fields } = checked;
        const balanceError = checkBalances(hid, fields, tx);
        if (balanceError) return balanceError;
        // Amount, account or debt (the loan link included) changed: the other side has to confirm again.
        const linkChanged = fields.debtId !== tx.debtId || internalMode !== (l.internalModes.get(tx.id) ?? null);
        const material =
          fields.amountMinor !== tx.amountMinor || fields.accountId !== tx.accountId || fields.toAccountId !== tx.toAccountId || fields.toAmountMinor !== tx.toAmountMinor || linkChanged;
        let { confirmStatus, confirmMemberId } = tx;
        if (material && confirmCandidate === null) {
          // Nobody left to ask (e.g. the loan to a member who uses the app was unlinked from an expense).
          if (confirmStatus !== 'none') [confirmStatus, confirmMemberId] = ['none', null];
        } else if (material && (confirmStatus !== 'none' || linkChanged)) {
          [confirmStatus, confirmMemberId] = ['pending', confirmCandidate];
        }
        const linkError = util.patchLink(h, tx, body);
        if (linkError) return linkError;
        if ((body.balanceVerified !== undefined || body.toBalanceVerified !== undefined) && !can(h.myRole, 'ledger.manage')) return forbidden();
        if (NO_ACCOUNT.includes(tx.type) && (body.statedBalanceMinor !== undefined || body.balanceVerified !== undefined)) {
          return invalid(body.statedBalanceMinor !== undefined ? 'statedBalanceMinor' : 'balanceVerified', 'not_allowed');
        }
        if (tx.type !== 'transfer' && (body.toStatedBalanceMinor !== undefined || body.toBalanceVerified !== undefined)) {
          return invalid(body.toStatedBalanceMinor !== undefined ? 'toStatedBalanceMinor' : 'toBalanceVerified', 'not_allowed');
        }
        for (const [fName, val] of [['statedBalanceMinor', body.statedBalanceMinor], ['toStatedBalanceMinor', body.toStatedBalanceMinor]] as const) {
          if (val !== undefined && val !== null && (!isInt(val) || Math.abs(val) > LIMITS.balance)) return outOfRange(fName);
        }
        if (body.statedBalanceSource !== undefined) {
          if (body.statedBalanceSource !== 'manual' && body.statedBalanceSource !== 'bank') return invalid('statedBalanceSource');
          if (body.statedBalanceMinor === undefined && body.toStatedBalanceMinor === undefined) return invalid('statedBalanceSource', 'not_allowed');
        }
        if (internalMode) l.internalModes.set(tx.id, internalMode);
        else l.internalModes.delete(tx.id);
        Object.assign(tx, fields, { confirmStatus, confirmMemberId, updatedAt: versionIso() });
        if (until !== null) {
          l.secrets.set(tx.id, { author: tx.createdBy, categoryId: tx.categoryId!, note: tx.note, until });
          Object.assign(tx, { categoryId: secretCategory(hid).id, note: '', secret: true });
        } else if (secret) {
          l.secrets.delete(tx.id);
          tx.secret = false;
        }
        if (fee && fee.accountId !== tx.accountId) Object.assign(fee, { accountId: tx.accountId, updatedAt: versionIso() });
        // Drop stale balance metadata if an account moved, then apply requested balance metadata.
        const keepAccs = new Set([tx.accountId, tx.toAccountId].filter((v): v is number => v !== null));
        for (const k of [...l.txBalances.keys()]) {
          const [idStr, accStr] = k.split(':');
          if (Number(idStr) === tx.id && !keepAccs.has(Number(accStr))) l.txBalances.delete(k);
        }
        if (tx.accountId !== null && (body.statedBalanceMinor !== undefined || body.balanceVerified !== undefined)) {
          const bErr = applyMockBalanceMeta(h, tx, tx.accountId, {
            statedSet: body.statedBalanceMinor !== undefined,
            statedValue: body.statedBalanceMinor === undefined ? null : (body.statedBalanceMinor as number | null),
            source: body.statedBalanceSource,
            verified: body.balanceVerified as boolean | undefined,
          });
          if (bErr) return bErr;
        }
        if (tx.toAccountId !== null && (body.toStatedBalanceMinor !== undefined || body.toBalanceVerified !== undefined)) {
          const bErr = applyMockBalanceMeta(h, tx, tx.toAccountId, {
            statedSet: body.toStatedBalanceMinor !== undefined,
            statedValue: body.toStatedBalanceMinor === undefined ? null : (body.toStatedBalanceMinor as number | null),
            source: body.statedBalanceSource,
            verified: body.toBalanceVerified as boolean | undefined,
          });
          if (bErr) return bErr;
        }
        return json(200, presentFor(h)(tx));
      }
    }

    // Counterparties
    const checkCounterparty = (input: Body, partial: boolean): Response | Partial<S['Counterparty']> => {
      const out: Partial<S['Counterparty']> = {};
      if (input.name !== undefined || !partial) {
        const name = isStr(input.name) ? input.name.trim() : '';
        if (!name || name.length > 80) return invalid('name');
        out.name = name;
      }
      if (input.kind !== undefined) {
        if (input.kind !== 'person' && input.kind !== 'shop' && input.kind !== 'bank' && input.kind !== 'other') return invalid('kind');
        out.kind = input.kind;
      } else if (!partial) out.kind = 'person';
      if (input.phone !== undefined) {
        if (input.phone !== null && (!isStr(input.phone) || !/^\+?[0-9]{7,15}$/.test(input.phone))) return invalid('phone');
        out.phone = input.phone;
      } else if (!partial) out.phone = null;
      if (input.note !== undefined) {
        if (!isStr(input.note) || input.note.length > 300) return invalid('note');
        out.note = input.note;
      } else if (!partial) out.note = '';
      return out;
    };
    if (rest === '/counterparties' && method === 'GET') {
      const includeArchived = url.searchParams.get('includeArchived') === 'true';
      const list = l.counterparties.filter((c) => includeArchived || !c.archived).sort((a, b) => a.name.localeCompare(b.name));
      return json(200, { items: list });
    }
    if (rest === '/counterparties' && method === 'POST') {
      const denied = need('tx.write');
      if (denied) return denied;
      if (l.counterparties.length >= LIMITS.counterparties) return limitReached('counterparties');
      const checked = checkCounterparty(body, false);
      if (checked instanceof Response) return checked;
      return json(201, addCounterparty(hid, checked as S['Counterparty']));
    }
    if ((m = /^\/counterparties\/(\d+)$/.exec(rest)) && method === 'PATCH') {
      const c = l.counterparties.find((x) => x.id === Number(m![1]));
      if (!c) return notFound();
      const denied = need('tx.write');
      if (denied) return denied;
      const checked = checkCounterparty(body, true);
      if (checked instanceof Response) return checked;
      if (body.archived !== undefined && typeof body.archived !== 'boolean') return invalid('archived');
      Object.assign(c, checked);
      if (typeof body.archived === 'boolean') c.archived = body.archived;
      return json(200, c);
    }

    // Debts
    if (rest === '/debts' && method === 'GET') {
      const st = url.searchParams.get('state') ?? 'open';
      if (st !== 'open' && st !== 'closed' && st !== 'all') return invalid('state');
      const list = l.debts.filter((d) => st === 'all' || (st === 'closed') === d.closed);
      return json(200, { items: list.map((d) => toDebt(hid, d)) });
    }
    if (rest === '/debts' && method === 'POST') {
      const denied = need('tx.write');
      if (denied) return denied;
      const debtClientId = isStr(body.clientId) ? body.clientId : null;
      const known = debtClientId !== null ? l.debts.find((d) => d.id === l.debtClientIds.get(debtClientId)) : undefined;
      if (known) return json(200, toDebt(hid, known));
      if (l.debts.length >= LIMITS.debts) return limitReached('debts');
      if (body.direction !== 'lent' && body.direction !== 'borrowed') return invalid('direction');
      const hasId = body.counterpartyId !== undefined;
      const hasNew = body.counterparty !== undefined;
      if (hasId === hasNew) return invalid('counterparty', 'exactly_one');
      let counterparty: S['Counterparty'] | undefined;
      let newCounterparty: Partial<S['Counterparty']> | null = null;
      if (hasId) {
        counterparty = l.counterparties.find((c) => c.id === body.counterpartyId);
        if (!counterparty) return invalid('counterpartyId', 'unknown');
        if (counterparty.archived) return error(422, 'archived', 'Kontragent arxivlangan');
      } else {
        if (l.counterparties.length >= LIMITS.counterparties) return limitReached('counterparties');
        const checked = checkCounterparty((body.counterparty ?? {}) as Body, false);
        if (checked instanceof Response) return checked;
        newCounterparty = checked;
      }
      const memberId = body.memberId === undefined ? h.myMemberId : body.memberId;
      if (!h.members.some((x) => x.id === memberId)) return invalid('memberId');
      if (body.title !== undefined && (!isStr(body.title) || body.title.length > 120)) return invalid('title');
      if (body.openedOn !== undefined && !isDate(body.openedOn)) return invalid('openedOn');
      if (body.dueOn !== undefined && !isDate(body.dueOn)) return invalid('dueOn');
      const planGiven = body.planAmountMinor !== undefined || body.planDay !== undefined;
      if (planGiven) {
        if (!isInt(body.planAmountMinor) || body.planAmountMinor < 1) return invalid('planAmountMinor');
        if (!isInt(body.planDay) || body.planDay < 1 || body.planDay > 28) return invalid('planDay');
      }
      const initial = body.initial as Body | undefined;
      let initialAccount: S['Account'] | undefined;
      if (initial !== undefined) {
        if (!isInt(initial.amountMinor) || initial.amountMinor < 1) return invalid('initial.amountMinor');
        if (initial.amountMinor > LIMITS.txAmount) return outOfRange('initial.amountMinor');
        // Without an account: an old debt, recorded as a debt_opening (no money moves).
        if (initial.accountId !== undefined) {
          initialAccount = l.accounts.find((a) => a.id === initial.accountId);
          if (!initialAccount) return invalid('initial.accountId');
          if (initialAccount.archived) return error(422, 'archived', 'Hisob arxivlangan');
        }
        if (initial.occurredAt !== undefined && (!isStr(initial.occurredAt) || Number.isNaN(Date.parse(initial.occurredAt)))) return invalid('initial.occurredAt');
        if (initial.note !== undefined && (!isStr(initial.note) || initial.note.length > 500)) return invalid('initial.note');
      }
      const currency = body.currency ?? initialAccount?.currency ?? h.baseCurrency;
      if (!isStr(currency) || !/^[A-Z]{3}$/.test(currency)) return invalid('currency');
      if (initialAccount && initialAccount.currency !== currency) return error(422, 'currency_mismatch', 'Hisob valyutasi boshqa');
      const type = body.direction === 'lent' ? ('debt_out' as const) : ('debt_in' as const);
      if (initialAccount && initial) {
        const balanceError = checkBalances(hid, { type, amountMinor: initial.amountMinor as number, accountId: initialAccount.id, toAccountId: null, toAmountMinor: null }, null);
        if (balanceError) return balanceError;
      }
      counterparty ??= addCounterparty(hid, newCounterparty as S['Counterparty']);
      const debt = addDebt(hid, {
        kind: 'external',
        direction: body.direction,
        counterpartyId: counterparty.id,
        memberId: memberId as number,
        currency,
        title: isStr(body.title) ? body.title : '',
        openedOn: isStr(body.openedOn) ? body.openedOn : nowIso().slice(0, 10),
        dueOn: isStr(body.dueOn) ? body.dueOn : null,
        planAmountMinor: planGiven ? (body.planAmountMinor as number) : null,
        planDay: planGiven ? (body.planDay as number) : null,
      });
      if (initial) {
        const amountMinor = initial.amountMinor as number;
        insertTx(hid, {
          type: initialAccount ? type : 'debt_opening',
          occurredAt: isStr(initial.occurredAt) ? new Date(initial.occurredAt).toISOString() : nowIso(),
          amountMinor,
          currency,
          accountId: initialAccount?.id ?? null,
          toAccountId: null,
          toAmountMinor: null,
          toCurrency: null,
          categoryId: null,
          memberId: memberId as number,
          note: isStr(initial.note) ? initial.note : '',
          source: 'app',
          createdBy: h.myMemberId,
          debtId: debt.id,
          debtDeltaMinor: amountMinor,
        });
      }
      if (debtClientId !== null) l.debtClientIds.set(debtClientId, debt.id);
      return json(201, toDebt(hid, debt));
    }
    if ((m = /^\/debts\/(\d+)$/.exec(rest))) {
      const debt = l.debts.find((d) => d.id === Number(m![1]));
      if (!debt) return notFound();
      if (method === 'GET') return json(200, toDebt(hid, debt));
      if (method === 'PATCH') {
        const denied = need('tx.write');
        if (denied) return denied;
        if (debt.kind !== 'external') return invalid('id', 'internal');
        if (Object.keys(body).length === 0) return invalid('body', 'empty');
        if (body.title !== undefined && (!isStr(body.title) || body.title.length > 120)) return invalid('title');
        if (body.memberId !== undefined && !h.members.some((x) => x.id === body.memberId)) return invalid('memberId');
        if (body.dueOn !== undefined && body.dueOn !== null && !isDate(body.dueOn)) return invalid('dueOn');
        const planAmount = body.planAmountMinor;
        const planDay = body.planDay;
        if ((planAmount === undefined) !== (planDay === undefined) || (planAmount === null) !== (planDay === null)) return invalid('planDay', 'together');
        if (planAmount !== undefined && planAmount !== null && (!isInt(planAmount) || planAmount < 1)) return invalid('planAmountMinor');
        if (planDay !== undefined && planDay !== null && (!isInt(planDay) || planDay < 1 || planDay > 28)) return invalid('planDay');
        if (body.closed !== undefined && typeof body.closed !== 'boolean') return invalid('closed');
        if (body.closed === true && debtBalance(hid, debt.id) !== 0) return invalid('closed', 'not_settled');
        if (isStr(body.title)) debt.title = body.title;
        if (isInt(body.memberId)) debt.memberId = body.memberId;
        if (body.dueOn !== undefined) debt.dueOn = body.dueOn;
        if (planAmount !== undefined) {
          debt.planAmountMinor = planAmount;
          debt.planDay = planDay as number | null;
        }
        if (typeof body.closed === 'boolean') debt.closed = body.closed;
        return json(200, toDebt(hid, debt));
      }
    }

    if (rest === '/summary' && method === 'GET') {
      const from = url.searchParams.get('from');
      const to = url.searchParams.get('to');
      if (!from || !to || Number.isNaN(Date.parse(from)) || Number.isNaN(Date.parse(to))) return invalid('from');
      // Expense and income, plus debt_charge under its category's kind (contract header).
      const kindOf = (tx: S['Transaction']): S['CategoryKind'] | null =>
        tx.type === 'expense' || tx.type === 'income'
          ? tx.type
          : tx.type === 'debt_charge'
            ? (l.categories.find((c) => c.id === tx.categoryId)?.kind ?? null)
            : null;
      const inRange = l.txs.filter((tx) => visible(tx) && kindOf(tx) !== null && Date.parse(tx.occurredAt) >= Date.parse(from) && Date.parse(tx.occurredAt) < Date.parse(to));
      const totals = new Map<string, { currency: string; expenseMinor: number; incomeMinor: number }>();
      const byCategory = new Map<string, { categoryId: number; kind: S['CategoryKind']; currency: string; amountMinor: number; count: number }>();
      const byMember = new Map<string, { memberId: number; currency: string; expenseMinor: number; incomeMinor: number }>();
      for (const tx of inRange) {
        const kind = kindOf(tx)!;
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

    if (path === '/api/v1/rates' && method === 'GET') return plan.rates(url);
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
      if (body.eveningReminderHour !== undefined) {
        const hour = body.eveningReminderHour;
        // Like the server: not an integer is a malformed body (400), an hour outside 0–23 is 422.
        if (hour !== null && !isInt(hour)) return error(400, 'bad_request', 'Soʻrov notoʻgʻri');
        if (hour !== null && (hour < 0 || hour > 23)) return invalid('eveningReminderHour', 'out_of_range');
        next.eveningReminderHour = hour;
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
    const sharedCircleRoutes = sharedUtil.circleRoutes(path, method, body);
    if (sharedCircleRoutes) return sharedCircleRoutes;
    const circleRoutes = circles.circleRoutes(path, method, body, url);
    if (circleRoutes) return circleRoutes;
    const match = /^\/api\/v1\/households\/(\d+)(\/.*)?$/.exec(path);
    if (match) {
      const household = state.households.find((h) => h.id === Number(match[1]));
      if (!household) return notFound();
      if (match[2] === '/transactions/batch' && method === 'POST') return expert.batch(household, body, url);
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
