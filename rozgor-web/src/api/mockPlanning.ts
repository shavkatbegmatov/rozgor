/**
 * Phase 4 part of the in-memory API fake (see mock.ts): Central Bank rates, budgets with their
 * spending, the suggestions from history (`budgetSuggestions`) and the month-end forecast
 * (`spendingForecast`), savings goals, analytics (monthly, breakdowns, "odatdagidan koʻp" —
 * `unusualSpending`, «Yil yakuni» — `yearSummary`, «Oila boyligi» — `netWorth` in mockNetWorth.ts),
 * exports and the household's Telegram group.
 * Loaded only with mock.ts, so it never reaches a production bundle.
 *
 * Rules followed: role table (budgets, their suggestions and goals for owner / adult, the forecast, exports
 * and analytics read by every reader, the full copy and the group by the owner), limits (100 active budgets, 50 goals →
 * 409 limit_reached), one active budget per category (or overall) and currency and one active goal
 * per account (409 conflict), budgets on expense categories only, a goal's account moved only within
 * its currency. Spending is recomputed from the transactions on every read, in the household zone:
 * expenses and expense-kind `debt_charge`; a category budget includes the subcategories.
 *
 * Seed (relative to today): rates for USD / EUR / RUB (`rates: 'none'` or `?mock-rates=none` — no
 * rates yet); an overall UZS limit with room left, a category over its limit, one past its alert level
 * and one well under; goals "Mashina" (USD, dated) and an achieved one on Sardor's pocket money;
 * a linked group; and eleven months of older history (before the main seed's opening balances, net
 * zero per account so every balance stays as it was) for the charts. That history and the main seed
 * spend differently enough that most months have a category or two "odatdagidan koʻp" (with the
 * tests' clock, 15 Nov 2026: Uy-roʻzgʻor in November, Taksi and Yoqilgʻi in September, nothing in October).
 * With that clock the suggestions are the overall UZS limit and seven categories; the overall limit and
 * three of them already have a budget, so the Budgets screen offers Transport, Salomatlik, Kommunal and
 * Bolalar. With `yearSeed` (dev mock) the history goes on back to 1 January of last year, incomes a
 * tenth lower, so «Yil yakuni» compares the current year with a full previous one.
 * The forecast reads the same ledger plus the utilities mock's rules and services (deps.forecastSources):
 * with the tests' clock it is UZS only, on the `history` basis, with the kindergarten and the mobile
 * rules (known amounts) and three open bills without a known amount among its payments.
 */
import { daysBetween } from '../features/utilities/due';
import { nextDueAfter } from '../features/utilities/recurring';
import { can, type Capability } from '../features/households/permissions';
import { dayKey, parseDayKey, shiftDay, shiftMonth, zonedToUtc } from '../lib/dates';
import { netWorth, parseNetWorthMonths, type NetWorthRow } from './mockNetWorth';
import type { components } from './schema';

type S = components['schemas'];
type Body = Record<string, unknown>;
type BudgetRow = Omit<S['Budget'], 'spentMinor' | 'remainingMinor' | 'percent' | 'safeToSpendTodayMinor'>;
type GoalRow = Omit<S['Goal'], 'savedMinor' | 'percent' | 'monthlyNeededMinor' | 'achieved'>;

export interface PlanningMockDeps {
  id: () => number;
  clock: () => Date;
  txs: (hid: number) => S['Transaction'][];
  categories: (hid: number) => S['Category'][];
  accounts: (hid: number) => S['Account'][];
  balance: (hid: number, accountId: number) => number;
  /** A transaction's effect on each account it touches (the ledger's own rule in mock.ts). */
  effects: (tx: S['Transaction']) => [number, number][];
  /** The household's debts, external and internal (for «Oila boyligi»: external ones only). */
  debts: (hid: number) => readonly Pick<S['Debt'], 'id' | 'kind' | 'direction' | 'currency'>[];
  addAccount: (hid: number, a: Pick<S['Account'], 'name' | 'type' | 'currency' | 'ownerMemberId' | 'cardLast4'>) => S['Account'];
  rates: 'seeded' | 'none';
  /** The month-end forecast's other inputs (utilities mock): the recurring rules and the services, `period` — the current month. */
  forecastSources: (h: S['HouseholdDetail'], period: string) => { rules: readonly ForecastRule[]; services: readonly ForecastService[] };
}

interface PlanState {
  budgets: BudgetRow[];
  goals: GoalRow[];
  chat: S['HouseholdChat'] | null;
}

const LIMITS = { budgets: 100, goals: 50, accounts: 100 };
/** The seeded Central Bank rates (soʻm per unit). */
const RATES = { USD: '12734.5600', EUR: '13802.1200', RUB: '131.4500' } as const;
const MAX_DAYS = 400;

function json(status: number, body: unknown, type = 'application/json'): Response {
  return new Response(body === undefined ? null : type === 'application/json' ? JSON.stringify(body) : (body as string), {
    status,
    headers: body === undefined ? {} : { 'Content-Type': type },
  });
}
function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}
const invalid = (field: string, reason = 'invalid') => error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields: { [field]: reason } });
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');
const notFound = () => error(404, 'not_found', 'Topilmadi');
/** `details.limit` names the limit and `details.max` says its value. */
const limitReached = (what: keyof typeof LIMITS) => error(409, 'limit_reached', 'Chegara', { limit: what, max: LIMITS[what] });
const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);
const isStr = (v: unknown): v is string => typeof v === 'string';
const isDate = (v: unknown): v is string => isStr(v) && /^\d{4}-\d{2}-\d{2}$/.test(v) && parseDayKey(v) !== null;
const isMonth = (v: unknown): v is string => isStr(v) && /^\d{4}-(0[1-9]|1[0-2])$/.test(v);
const ICON = /^[a-z0-9-]{1,40}$/;
const ACCOUNT_TYPES = ['cash', 'card', 'deposit', 'ewallet', 'other'];

const monthIndex = (key: string) => Number(key.slice(0, 4)) * 12 + Number(key.slice(5, 7)) - 1;

/**
 * One expense-category amount as `getUnusualSpending` sees it: local month and day (household zone),
 * currency and category; negative for a refund. Rows without a category are not expense legs: ignored.
 */
export interface UnusualExpense {
  month: string;
  day: number;
  currency: string;
  categoryId: number | null;
  amountMinor: number;
  /** In the "Sirli xarajat" system category: part of the totals and the coverage, never an item. */
  secret: boolean;
}

/** Contract (`getUnusualSpending`): at most this many items per currency. */
export const UNUSUAL_MAX_PER_CURRENCY = 5;

/** The three months before `month` (YYYY-MM), oldest first. */
export function baselineMonthsOf(month: string): string[] {
  const ym = { year: Number(month.slice(0, 4)), month: Number(month.slice(5, 7)) };
  return [-3, -2, -1].map((d) => {
    const m = shiftMonth(ym, d);
    return `${m.year}-${String(m.month).padStart(2, '0')}`;
  });
}

/**
 * The contract's rule for "odatdagidan koʻp", over plain expense rows (exact integer arithmetic):
 * - compared days: the whole month (`throughDay` null) or days 1–N of every month involved;
 * - a currency is compared only if each of the three previous months (whole months) has an expense in it;
 * - a category is returned when it had spending in at least two of the three months (compared days),
 *   `usual` = their sum ÷ 3 rounded half up is > 0, `amount` ≥ `usual` × 1.3, and the excess is at least
 *   5 % of the currency's usual total (the three months' sum ÷ 3, compared days, secret category included);
 * - the secret category is never returned; at most five per currency; currency A–Z, then largest excess
 *   (then the smaller category id, so the order is stable).
 * Like the server, a category's month is summed first and a net refund counts as no spending (0).
 */
export function unusualSpending(rows: readonly UnusualExpense[], month: string, throughDay: number | null): S['UnusualCategory'][] {
  // Slot 0 — the month itself, 1–3 — the baseline months, oldest first.
  const slots = [month, ...baselineMonthsOf(month)];
  // Per slot, currency and category: the compared days and the whole month.
  const sums = new Map<string, { slot: number; currency: string; categoryId: number; secret: boolean; compared: bigint; whole: bigint }>();
  for (const r of rows) {
    const slot = slots.indexOf(r.month);
    if (slot < 0 || r.categoryId === null) continue;
    const key = `${slot}:${r.currency}:${r.categoryId}`;
    const sum = sums.get(key) ?? { slot, currency: r.currency, categoryId: r.categoryId, secret: r.secret, compared: 0n, whole: 0n };
    sums.set(key, sum);
    sum.whole += BigInt(r.amountMinor);
    if (throughDay === null || r.day <= throughDay) sum.compared += BigInt(r.amountMinor);
  }
  const covered = new Map<string, Set<number>>();
  const total = new Map<string, bigint>();
  const spent = new Map<string, { currency: string; categoryId: number; bySlot: bigint[] }>();
  for (const s of sums.values()) {
    const v = s.compared > 0n ? s.compared : 0n;
    if (s.slot > 0) {
      if (s.whole > 0n) covered.set(s.currency, (covered.get(s.currency) ?? new Set<number>()).add(s.slot));
      total.set(s.currency, (total.get(s.currency) ?? 0n) + v);
    }
    if (s.secret) continue;
    const key = `${s.currency}:${s.categoryId}`;
    const cell = spent.get(key) ?? { currency: s.currency, categoryId: s.categoryId, bySlot: [0n, 0n, 0n, 0n] };
    spent.set(key, cell);
    cell.bySlot[s.slot] = v;
  }
  const found: { item: S['UnusualCategory']; excess: bigint }[] = [];
  for (const c of spent.values()) {
    if ((covered.get(c.currency)?.size ?? 0) < 3) continue;
    const [amount, ...baseline] = c.bySlot as [bigint, bigint, bigint, bigint];
    if (baseline.filter((v) => v > 0n).length < 2) continue;
    const usual = (baseline.reduce((s, v) => s + v, 0n) + 1n) / 3n; // ÷ 3, half up: a remainder of 2 rounds up, 1 down
    if (usual <= 0n || amount * 10n < usual * 13n) continue;
    const excess = amount - usual;
    // excess ≥ 5 % × (total ÷ 3)  ⇔  excess × 60 ≥ total
    if (excess * 60n < (total.get(c.currency) ?? 0n)) continue;
    found.push({
      item: { categoryId: c.categoryId, currency: c.currency, amountMinor: Number(amount), usualMinor: Number(usual), percent: Number((excess * 100n) / usual) },
      excess,
    });
  }
  const order = <T extends string | bigint>(a: T, b: T) => (a < b ? -1 : a > b ? 1 : 0);
  found.sort((a, b) => order(a.item.currency, b.item.currency) || order(b.excess, a.excess) || a.item.categoryId - b.item.categoryId);
  const perCurrency = new Map<string, number>();
  return found
    .filter(({ item }) => {
      const n = (perCurrency.get(item.currency) ?? 0) + 1;
      perCurrency.set(item.currency, n);
      return n <= UNUSUAL_MAX_PER_CURRENCY;
    })
    .map(({ item }) => item);
}

/**
 * One expense amount as `listBudgetSuggestions` sees it: local month (household zone), currency and the
 * posting's own category (a subcategory too); negative for a refund.
 */
export interface SuggestExpense {
  month: string;
  currency: string;
  categoryId: number | null;
  amountMinor: number;
}

/** Contract (`listBudgetSuggestions`): at most this many category items per currency. */
export const SUGGEST_MAX_PER_CURRENCY = 10;
/** Contract: a suggestion above 10^13 is not returned (createBudget would not take it). */
const SUGGEST_MAX_MINOR = 10n ** 13n;

/** Rounded up to two significant digits; below 100 unchanged (274 533 333 → 280 000 000, 101 → 110, 994 → 1 000). */
export function roundUpTwoDigits(value: bigint): bigint {
  if (value < 100n) return value;
  let unit = 1n;
  while (value / unit >= 100n) unit *= 10n;
  return ((value + unit - 1n) / unit) * unit;
}

/**
 * The contract's rule for budget suggestions, over plain expense rows (exact integer arithmetic):
 * - a month's value is what the budget would show as spent that month: overall — every expense of the
 *   currency ("Sirli xarajat" too); a category — itself and its subcategories (archived ones too);
 *   summed first, a net refund counts as 0;
 * - a currency is offered only if each of the three months has expense (overall month > 0);
 * - one overall item per covered currency, and the top-level, active, non-secret expense categories with
 *   spending in at least two of the three months and a three-month sum of at least 3 % of the overall one;
 * - usual = sum ÷ 3 rounded half up, suggested = usual rounded up to two significant digits; an item
 *   above 10^13 is not returned (and does not take a place among the ten);
 * - currency A–Z, overall first, then the largest usual (then the smaller category id), at most ten
 *   categories per currency.
 */
export function budgetSuggestions(rows: readonly SuggestExpense[], baseline: readonly string[], categories: readonly S['Category'][]): S['BudgetSuggestion'][] {
  const byId = new Map(categories.map((c) => [c.id, c]));
  const topOf = (id: number | null) => {
    const c = id === null ? undefined : byId.get(id);
    return c ? (c.parentId ?? c.id) : null;
  };
  const offerable = (id: number) => {
    const c = byId.get(id);
    return !!c && c.kind === 'expense' && c.parentId === null && !c.archived && c.systemKey !== 'secret';
  };
  const overall = new Map<string, bigint[]>();
  const scoped = new Map<string, { currency: string; categoryId: number; months: bigint[] }>();
  for (const r of rows) {
    const slot = baseline.indexOf(r.month);
    if (slot < 0) continue;
    const months = overall.get(r.currency) ?? [0n, 0n, 0n];
    overall.set(r.currency, months);
    months[slot]! += BigInt(r.amountMinor);
    const top = topOf(r.categoryId);
    if (top === null || !offerable(top)) continue;
    const key = `${r.currency}:${top}`;
    const cell = scoped.get(key) ?? { currency: r.currency, categoryId: top, months: [0n, 0n, 0n] };
    scoped.set(key, cell);
    cell.months[slot]! += BigInt(r.amountMinor);
  }

  const clamp = (v: bigint) => (v > 0n ? v : 0n);
  const item = (currency: string, categoryId: number | null, raw: readonly bigint[]) => {
    const months = raw.map(clamp);
    const sum = months.reduce((s, v) => s + v, 0n);
    const usual = (sum + 1n) / 3n; // ÷ 3, half up: a remainder of 2 rounds up, 1 down
    const suggested = roundUpTwoDigits(usual);
    return { months, sum, usual, suggested, out: { categoryId, currency, monthsMinor: months.map(Number), usualMinor: Number(usual), suggestedMinor: Number(suggested) } };
  };
  const out: S['BudgetSuggestion'][] = [];
  for (const currency of [...overall.keys()].sort()) {
    const months = overall.get(currency)!;
    if (!months.every((v) => v > 0n)) continue;
    const all = item(currency, null, months);
    if (all.suggested <= SUGGEST_MAX_MINOR) out.push(all.out);
    const picked = [...scoped.values()]
      .filter((c) => c.currency === currency)
      .map((c) => item(currency, c.categoryId, c.months))
      // Spending in two of the three months, and at least 3 % of the overall three months.
      .filter((c) => c.months.filter((v) => v > 0n).length >= 2 && c.sum * 100n >= all.sum * 3n && c.suggested <= SUGGEST_MAX_MINOR)
      .sort((a, b) => (a.usual > b.usual ? -1 : a.usual < b.usual ? 1 : a.out.categoryId! - b.out.categoryId!));
    out.push(...picked.slice(0, SUGGEST_MAX_PER_CURRENCY).map((c) => c.out));
  }
  return out;
}

/**
 * One transaction's category amount as `getYearSummary` sees it: its local day (household zone), currency,
 * kind and category (with the top-level one it rolls up into). The mock's transactions carry one category
 * leg each, so a row is a transaction.
 */
export interface YearRow {
  id: number;
  occurredAt: string;
  day: string;
  currency: string;
  kind: 'expense' | 'income';
  categoryId: number;
  topCategoryId: number;
  /** In the "Sirli xarajat" system category (a sealed secret): counted in every total, never listed. */
  secret: boolean;
  memberId: number;
  amountMinor: number;
  note: string;
}

/** Contract (`getYearSummary`): at most this many categories and expenses per currency. */
export const YEAR_MAX_CATEGORIES = 10;
export const YEAR_MAX_BIGGEST = 5;

/** The same calendar day a year earlier; 29 February has none and becomes 28 February. */
export function prevYearDay(day: string): string {
  const md = day.slice(5);
  return `${Number(day.slice(0, 4)) - 1}-${md === '02-29' ? '02-28' : md}`;
}

/** Days from 1 January of `day`'s year through `day`, both included. */
function daysInto(day: string): number {
  const p = parseDayKey(day)!;
  return Math.round((Date.UTC(p.year, p.month - 1, p.day) - Date.UTC(p.year, 0, 1)) / 864e5) + 1;
}

/** Whole percent of `part` in `total`, truncated toward zero (BigInt division does exactly that). */
const truncPercent = (part: bigint, total: bigint) => Number((part * 100n) / total);

/**
 * The contract's «Yil yakuni» over plain rows (exact integer arithmetic):
 * - the period is 1 January → `throughDate` (local days, both included); `prev…` — 1 January of the year
 *   before → the same day of that year (29 February → 28 February);
 * - `prevRecorded`: that previous period has an expense, and so has each of its whole months (any
 *   currency) — a year recorded only in part is not compared with;
 * - a currency is returned only with category amounts in the period; currencies A–Z; months always 12;
 * - categories: top-level expense categories (subcategories rolled up), positive totals only, largest
 *   first (then the smaller id), ≤ 10; "Sirli xarajat" never listed but counted in the totals;
 *   `percent` truncated (0 when expense ≤ 0), `prevAmountMinor` never negative, `count` — transactions;
 * - biggest: ≤ 5 expenses, largest first, then the earlier one (time, then id); a sealed secret never;
 * - members: by the transaction's member, both zero omitted, expense desc then memberId;
 * - `savedPercent` truncated toward zero, null without positive income.
 */
export function yearSummary(rows: readonly YearRow[], year: number, throughDate: string): S['YearSummary'] {
  const from = `${year}-01-01`;
  const prevFrom = `${year - 1}-01-01`;
  const prevThroughDate = prevYearDay(throughDate);
  const current = rows.filter((r) => r.day >= from && r.day <= throughDate);
  const previous = rows.filter((r) => r.day >= prevFrom && r.day <= prevThroughDate);
  const spentIn = new Map<string, bigint>();
  for (const r of previous) {
    if (r.kind !== 'expense') continue;
    const key = `${r.day.slice(0, 7)} ${r.currency}`;
    spentIn.set(key, (spentIn.get(key) ?? 0n) + BigInt(r.amountMinor));
  }
  const recorded = new Set([...spentIn].filter(([, v]) => v > 0n).map(([key]) => Number(key.slice(5, 7))));
  // The whole months of the previous period: its last one counts only when it ends on its last day.
  const last = parseDayKey(prevThroughDate)!;
  const whole = last.day === new Date(Date.UTC(last.year, last.month, 0)).getUTCDate() ? last.month : last.month - 1;
  const prevRecorded = recorded.size > 0 && Array.from({ length: whole }, (_, i) => i + 1).every((m) => recorded.has(m));
  const currencies = [...new Set(current.map((r) => r.currency))].sort();
  const sum = (list: readonly YearRow[]) => list.reduce((s, r) => s + BigInt(r.amountMinor), 0n);

  const items = currencies.map((currency): S['YearCurrency'] => {
    const mine = current.filter((r) => r.currency === currency);
    const before = previous.filter((r) => r.currency === currency);
    const expenses = mine.filter((r) => r.kind === 'expense');
    const expense = sum(expenses);
    const income = sum(mine.filter((r) => r.kind === 'income'));
    const saved = income - expense;

    const months = Array.from({ length: 12 }, (_, i) => {
      const month = `${year}-${String(i + 1).padStart(2, '0')}`;
      const inMonth = mine.filter((r) => r.day.slice(0, 7) === month);
      return {
        month,
        expenseMinor: Number(sum(inMonth.filter((r) => r.kind === 'expense'))),
        incomeMinor: Number(sum(inMonth.filter((r) => r.kind === 'income'))),
      };
    });

    const byTop = new Map<number, { amount: bigint; count: number }>();
    for (const r of expenses) {
      if (r.secret) continue;
      const cell = byTop.get(r.topCategoryId) ?? { amount: 0n, count: 0 };
      cell.amount += BigInt(r.amountMinor);
      cell.count += 1;
      byTop.set(r.topCategoryId, cell);
    }
    const prevByTop = new Map<number, bigint>();
    for (const r of before) {
      if (r.kind === 'expense' && !r.secret) prevByTop.set(r.topCategoryId, (prevByTop.get(r.topCategoryId) ?? 0n) + BigInt(r.amountMinor));
    }
    const categories = [...byTop]
      .filter(([, c]) => c.amount > 0n)
      .sort(([ia, a], [ib, b]) => (b.amount > a.amount ? 1 : b.amount < a.amount ? -1 : ia - ib))
      .slice(0, YEAR_MAX_CATEGORIES)
      .map(([categoryId, c]) => {
        const prev = prevByTop.get(categoryId) ?? 0n;
        return {
          categoryId,
          amountMinor: Number(c.amount),
          percent: expense > 0n ? truncPercent(c.amount, expense) : 0,
          prevAmountMinor: Number(prev > 0n ? prev : 0n),
          count: c.count,
        };
      });

    const biggest = expenses
      .filter((r) => !r.secret)
      .sort((a, b) => b.amountMinor - a.amountMinor || Date.parse(a.occurredAt) - Date.parse(b.occurredAt) || a.id - b.id)
      .slice(0, YEAR_MAX_BIGGEST)
      .map((r) => ({ transactionId: r.id, occurredAt: r.occurredAt, amountMinor: r.amountMinor, categoryId: r.categoryId, memberId: r.memberId, note: r.note === '' ? null : r.note }));

    const byMember = new Map<number, { expense: bigint; income: bigint }>();
    for (const r of mine) {
      const cell = byMember.get(r.memberId) ?? { expense: 0n, income: 0n };
      if (r.kind === 'expense') cell.expense += BigInt(r.amountMinor);
      else cell.income += BigInt(r.amountMinor);
      byMember.set(r.memberId, cell);
    }
    const members = [...byMember]
      .filter(([, m]) => m.expense !== 0n || m.income !== 0n)
      .sort(([ia, a], [ib, b]) => (b.expense > a.expense ? 1 : b.expense < a.expense ? -1 : ia - ib))
      .map(([memberId, m]) => ({ memberId, expenseMinor: Number(m.expense), incomeMinor: Number(m.income) }));

    return {
      currency,
      expenseMinor: Number(expense),
      incomeMinor: Number(income),
      savedMinor: Number(saved),
      savedPercent: income > 0n ? truncPercent(saved, income) : null,
      prevExpenseMinor: Number(sum(before.filter((r) => r.kind === 'expense'))),
      prevIncomeMinor: Number(sum(before.filter((r) => r.kind === 'income'))),
      months,
      categories,
      biggest,
      members,
    };
  });

  return {
    year,
    throughDate,
    complete: throughDate === `${year}-12-31`,
    prevThroughDate,
    prevRecorded,
    days: daysInto(throughDate),
    entryDays: new Set(current.map((r) => r.day)).size,
    transactionCount: new Set(current.map((r) => r.id)).size,
    currencies: items,
  };
}

/**
 * One expense-kind transaction (`expense`, or a `debt_charge` to an expense category) as
 * `getSpendingForecast` reads it. The mock's transactions carry one expense leg each.
 */
export interface ForecastTx {
  /** Local day (household zone). */
  day: string;
  currency: string;
  /** Its expense amount in `currency`; negative for a refund. */
  amountMinor: number;
  recurringRuleId: number | null;
  utilityServiceId: number | null;
  /** The bill month (YYYY-MM) a utility payment is for. */
  utilityPeriod: string | null;
}

/** A recurring rule as the forecast reads it. */
export type ForecastRule = Pick<S['RecurringRule'], 'id' | 'title' | 'kind' | 'currency' | 'amountMinor' | 'frequency' | 'dayOfMonth' | 'nextDueOn' | 'utilityServiceId' | 'paused' | 'archived'> & {
  /** Its latest linked payment in its currency — by the due date it paid; null: none. */
  lastPaymentMinor: number | null;
};

/** A utility service as the forecast reads it. */
export interface ForecastService {
  id: number;
  name: string;
  currency: string;
  billingDay: number | null;
  /** Neither the service nor its property is archived. */
  active: boolean;
  /** A confirmed payment by another household of a family circle covers this month's bill. */
  sharedPaid: boolean;
}

export interface ForecastInput {
  /** Today in the household zone (YYYY-MM-DD). */
  today: string;
  txs: readonly ForecastTx[];
  rules: readonly ForecastRule[];
  services: readonly ForecastService[];
  /** Active overall monthly limits (`categoryId: null`): currency → amount. */
  budgets: ReadonlyMap<string, number>;
}

/** Contract (`getSpendingForecast`): the constants of the rule. */
export const FORECAST = {
  /** At most this many known payments listed per currency. */
  maxListed: 10,
  /** History days needed for the `history` basis. */
  minHistoryDays: 14,
  /** Days of the month needed for the `month` basis. */
  minMonthDays: 7,
  /** The history weighs like this many days of observation. */
  historyWeightDays: 7,
  /** Ordinary expenses needed before anything counts as a one-off. */
  oneOffMinCount: 20,
  /** A one-off is at least this many times the 90th percentile. */
  oneOffFactor: 4n,
} as const;

const pad2 = (n: number) => String(n).padStart(2, '0');
/** `value / divisor` rounded half up; both non-negative, divisor > 0. */
const divHalfUp = (value: bigint, divisor: bigint) => (2n * value + divisor) / (2n * divisor);
const monthShift = (month: string, delta: number) => {
  const ym = shiftMonth({ year: Number(month.slice(0, 4)), month: Number(month.slice(5, 7)) }, delta);
  return `${ym.year}-${pad2(ym.month)}`;
};

type DatedPayment = S['ForecastPayment'] & { currency: string };

/**
 * Known payments in the rest of `month` (not paid yet; overdue and today's included), every currency:
 * - an expense rule, not archived, not paused: each date of its schedule from max(nextDueOn, the 1st)
 *   to the month's end; amount — the rule's, else its latest linked payment (`lastPaymentMinor`), else null;
 * - a service with a billing day whose bill of `month` is open (as the billing reminder: active, nothing
 *   linked for that bill month, no confirmed circle payment), unless an active expense rule is linked to
 *   it (that rule stands for it): this month's billing day; amount — what was paid for its latest bill
 *   month (in its currency), else null.
 * Ordered by date, a rule before a service, then id.
 */
function knownPayments(month: string, monthEnd: string, txs: readonly ForecastTx[], rules: readonly ForecastRule[], services: readonly ForecastService[]): DatedPayment[] {
  const monthStart = `${month}-01`;
  const items: DatedPayment[] = [];
  const active = rules.filter((r) => r.kind === 'expense' && !r.archived && !r.paused);
  for (const rule of active) {
    const amountMinor = rule.amountMinor ?? rule.lastPaymentMinor;
    // Every step moves at least a week on, so this ends.
    for (let due = rule.nextDueOn; due <= monthEnd; due = nextDueAfter({ ...rule, nextDueOn: due })) {
      if (due >= monthStart) items.push({ kind: 'recurring', id: rule.id, title: rule.title, dueOn: due, amountMinor, currency: rule.currency });
    }
  }
  const covered = new Set(active.map((r) => r.utilityServiceId).filter((id) => id !== null));
  for (const s of services) {
    if (!s.active || s.billingDay === null || s.sharedPaid || covered.has(s.id)) continue;
    const linked = txs.filter((tx) => tx.utilityServiceId === s.id);
    if (linked.some((tx) => tx.utilityPeriod === month)) continue;
    const own = linked.filter((tx) => tx.currency === s.currency && tx.utilityPeriod !== null);
    const lastBill = own.reduce<string | null>((max, tx) => (max === null || tx.utilityPeriod! > max ? tx.utilityPeriod : max), null);
    const amountMinor = lastBill === null ? null : Number(own.filter((tx) => tx.utilityPeriod === lastBill).reduce((sum, tx) => sum + BigInt(tx.amountMinor), 0n));
    items.push({ kind: 'utility', id: s.id, title: s.name, dueOn: `${month}-${pad2(s.billingDay)}`, amountMinor, currency: s.currency });
  }
  const kindRank = (p: DatedPayment) => (p.kind === 'recurring' ? 0 : 1);
  return items.sort((a, b) => (a.dueOn < b.dueOn ? -1 : a.dueOn > b.dueOn ? 1 : kindRank(a) - kindRank(b) || a.id - b.id));
}

/**
 * The contract's month-end forecast (`getSpendingForecast`), over plain rows (exact integer arithmetic).
 * `t` — today's day of the month, `D` — the month's days, `daysLeft = D − t`.
 * - spent: every expense of the month in the currency, future-dated ones too (the overall budget's spent);
 * - scheduled: linked to a recurring rule or a utility service — never in the pace;
 * - one-off: a non-scheduled transaction ≥ 4 × p90, p90 being the nearest-rank 90th percentile of the
 *   positive non-scheduled amounts from the history window's start through today; none below 20 of them;
 * - history: the three whole months before, counted from the currency's first expense day; ≥ 14 days →
 *   `history`, daily = (V + 7·h) ÷ (t + 7) with h = the history's ordinary expense ÷ its days; else `month`,
 *   daily = V ÷ t, the currency left out below day 7. V — the month's ordinary expense through today;
 *   a negative pace is 0; daily and pace (daily × daysLeft) each rounded half up from the exact fraction;
 * - a currency is returned with an expense this month, a known payment or an active overall limit;
 *   currencies A–Z, at most ten payments listed each.
 */
export function spendingForecast({ today, txs, rules, services, budgets }: ForecastInput): S['SpendingForecast'] {
  const month = today.slice(0, 7);
  const t = Number(today.slice(8, 10));
  const daysInMonth = Number(shiftDay(`${monthShift(month, 1)}-01`, -1).slice(8, 10));
  const daysLeft = daysInMonth - t;
  const monthStart = `${month}-01`;
  const monthEnd = `${month}-${pad2(daysInMonth)}`;
  const historyStart = `${monthShift(month, -3)}-01`;
  const historyEnd = shiftDay(monthStart, -1);
  const inMonth = (tx: ForecastTx) => tx.day >= monthStart && tx.day <= monthEnd;
  const plain = (tx: ForecastTx) => tx.recurringRuleId === null && tx.utilityServiceId === null;

  const payments = knownPayments(month, monthEnd, txs, rules, services);
  const currencies = new Set([...budgets.keys(), ...txs.filter(inMonth).map((tx) => tx.currency), ...payments.map((p) => p.currency)]);

  const out: S['ForecastCurrency'][] = [];
  for (const currency of [...currencies].sort()) {
    const mine = txs.filter((tx) => tx.currency === currency);
    const first = mine.reduce<string | null>((min, tx) => (min === null || tx.day < min ? tx.day : min), null);
    const from = first !== null && first > historyStart ? first : historyStart;
    const historyDays = first === null || from > historyEnd ? 0 : daysBetween(from, historyEnd) + 1;

    // The one-off threshold: 4 × the nearest-rank p90 (the ⌈0.9·n⌉-th smallest) of at least 20 amounts.
    const sample = mine
      .filter((tx) => plain(tx) && tx.amountMinor > 0 && tx.day >= historyStart && tx.day <= today)
      .map((tx) => BigInt(tx.amountMinor))
      .sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
    const threshold = sample.length >= FORECAST.oneOffMinCount ? FORECAST.oneOffFactor * sample[Math.floor((9 * sample.length + 9) / 10) - 1]! : null;

    let spent = 0n;
    let thisMonth = 0n;
    let history = 0n;
    let oneOff = 0n;
    let oneOffCount = 0;
    for (const tx of mine) {
      const amount = BigInt(tx.amountMinor);
      if (inMonth(tx)) spent += amount;
      if (!plain(tx)) continue;
      if (threshold !== null && amount >= threshold) {
        if (inMonth(tx)) {
          oneOff += amount;
          oneOffCount += 1;
        }
      } else if (inMonth(tx)) {
        if (tx.day <= today) thisMonth += amount;
      } else if (tx.day >= historyStart && tx.day <= historyEnd) history += amount;
    }

    let basis: S['ForecastCurrency']['basis'];
    let numerator: bigint;
    let denominator: bigint;
    if (historyDays >= FORECAST.minHistoryDays) {
      // (V + 7·H/hd) ÷ (t + 7) = (V·hd + 7·H) ÷ (hd·(t + 7)).
      basis = 'history';
      const weight = BigInt(FORECAST.historyWeightDays);
      numerator = thisMonth * BigInt(historyDays) + weight * history;
      denominator = BigInt(historyDays) * (BigInt(t) + weight);
    } else {
      if (t < FORECAST.minMonthDays) continue;
      basis = 'month';
      numerator = thisMonth;
      denominator = BigInt(t);
    }
    if (numerator < 0n) numerator = 0n;
    const pace = divHalfUp(numerator * BigInt(daysLeft), denominator);

    const listed = payments.filter((p) => p.currency === currency);
    const upcoming = listed.reduce((sum, p) => sum + BigInt(p.amountMinor ?? 0), 0n);
    out.push({
      currency,
      basis,
      historyDays: basis === 'history' ? historyDays : 0,
      spentMinor: Number(spent),
      dailyPaceMinor: Number(divHalfUp(numerator, denominator)),
      paceMinor: Number(pace),
      upcomingMinor: Number(upcoming),
      upcomingCount: listed.length,
      unknownCount: listed.filter((p) => p.amountMinor === null).length,
      upcoming: listed.slice(0, FORECAST.maxListed).map(({ kind, id, title, dueOn, amountMinor }) => ({ kind, id, title, dueOn, amountMinor })),
      oneOffMinor: Number(oneOff),
      oneOffCount,
      projectedMinor: Number(spent + pace + upcoming),
      budgetMinor: budgets.get(currency) ?? null,
    });
  }
  return { month, today, daysInMonth, daysLeft, currencies: out };
}

/** Contract: `qolgan summa ÷ qolgan toʻliq oylar, kamida 1 oy; yuqoriga yaxlitlangan`. */
export function fullMonthsBetween(today: string, target: string): number {
  const a = parseDayKey(today)!;
  const b = parseDayKey(target)!;
  let months = (b.year - a.year) * 12 + (b.month - a.month);
  if (b.day < a.day) months -= 1;
  return Math.max(1, months);
}

export function createPlanningMock(deps: PlanningMockDeps) {
  const states = new Map<number, PlanState>();
  /** Times of "send the CSV by bot" requests (contract: 3 a minute per user). */
  let botSends: number[] = [];
  const stateOf = (hid: number) => {
    let s = states.get(hid);
    if (!s) states.set(hid, (s = { budgets: [], goals: [], chat: null }));
    return s;
  };

  /** Expense or income kind of a transaction for budgets and analytics (contract: summary rules). */
  function kindOf(hid: number, tx: S['Transaction']): S['CategoryKind'] | null {
    if (tx.type === 'expense' || tx.type === 'income') return tx.type;
    if (tx.type === 'debt_charge') return deps.categories(hid).find((c) => c.id === tx.categoryId)?.kind ?? null;
    return null;
  }

  const today = (tz: string) => dayKey(deps.clock(), tz);

  function toBudget(h: S['HouseholdDetail'], row: BudgetRow, month: string): S['Budget'] {
    const ids = row.categoryId === null ? null : new Set([row.categoryId, ...deps.categories(h.id).filter((c) => c.parentId === row.categoryId).map((c) => c.id)]);
    let spent = 0;
    for (const tx of deps.txs(h.id)) {
      if (tx.currency !== row.currency || kindOf(h.id, tx) !== 'expense') continue;
      if (dayKey(tx.occurredAt, h.timezone).slice(0, 7) !== month) continue;
      if (ids && (tx.categoryId === null || !ids.has(tx.categoryId))) continue;
      spent += tx.amountMinor;
    }
    const remaining = row.amountMinor - spent;
    const now = today(h.timezone);
    let safe: number | null = null;
    if (row.categoryId === null && month === now.slice(0, 7)) {
      const p = parseDayKey(now)!;
      const last = Number(shiftDay(`${shiftMonthKey(month, 1)}-01`, -1).slice(8, 10));
      const daysLeft = last - p.day + 1;
      safe = remaining > 0 ? Math.floor(remaining / daysLeft) : 0;
    }
    return { ...row, spentMinor: spent, remainingMinor: remaining, percent: Math.floor((spent * 100) / row.amountMinor), safeToSpendTodayMinor: safe };
  }

  function shiftMonthKey(key: string, delta: number): string {
    const ym = shiftMonth({ year: Number(key.slice(0, 4)), month: Number(key.slice(5, 7)) }, delta);
    return `${ym.year}-${String(ym.month).padStart(2, '0')}`;
  }

  function toGoal(h: S['HouseholdDetail'], row: GoalRow): S['Goal'] {
    const saved = Math.max(0, deps.balance(h.id, row.accountId));
    const achieved = saved >= row.targetMinor;
    const missing = row.targetMinor - saved;
    return {
      ...row,
      savedMinor: saved,
      percent: Math.min(100, Math.floor((saved * 100) / row.targetMinor)),
      achieved,
      monthlyNeededMinor: achieved || !row.targetOn ? null : Math.ceil(missing / fullMonthsBetween(today(h.timezone), row.targetOn)),
    };
  }

  // ── Rates ────────────────────────────────────────────────────────────────

  /**
   * The Central Bank rates published on or before `day`: the same rates every day up to yesterday
   * (Tashkent), the latest day for anything later; none at all with `rates: 'none'`.
   */
  function ratesOn(day: string): { date: string; rates: Record<string, string> } | null {
    if (deps.rates === 'none') return null;
    const latest = shiftDay(dayKey(deps.clock(), 'Asia/Tashkent'), -1);
    return { date: day < latest ? day : latest, rates: { ...RATES } };
  }

  function rates(url: URL): Response {
    const asked = url.searchParams.get('date');
    const found = ratesOn(asked && isDate(asked) ? asked : '9999-12-31');
    return json(200, found ? { date: found.date, base: 'UZS', rates: found.rates } : { date: null, base: 'UZS', rates: {} });
  }

  // ── Routes ───────────────────────────────────────────────────────────────

  function range(url: URL): Response | { from: number; to: number } {
    const from = url.searchParams.get('from');
    const to = url.searchParams.get('to');
    if (!from || Number.isNaN(Date.parse(from))) return invalid('from');
    if (!to || Number.isNaN(Date.parse(to)) || Date.parse(to) <= Date.parse(from)) return invalid('to');
    if (Date.parse(to) - Date.parse(from) > MAX_DAYS * 864e5 + 3 * 3600_000) return invalid('to', 'out_of_range');
    return { from: Date.parse(from), to: Date.parse(to) };
  }

  /**
   * `ownAccounts` (phase 6): the caller is a child — only goals on these accounts exist for them,
   * they create and edit such goals themselves, and every other planning route is 403.
   */
  function routes(h: S['HouseholdDetail'], rest: string, method: string, body: Body, url: URL, ownAccounts?: ReadonlySet<number>): Response | null {
    const hid = h.id;
    const st = stateOf(hid);
    const need = (capability: Capability) => (can(h.myRole, capability) ? null : forbidden());
    let m: RegExpExecArray | null;
    const planning = /^\/(budgets|goals|analytics|export|chat)(\/|$)/.test(rest);
    if (!planning) return null;
    if (ownAccounts) {
      if (!/^\/goals(\/\d+)?$/.test(rest)) return forbidden();
    } else {
      const denied = need('ledger.read');
      if (denied) return denied;
    }
    const manageGoals = () => (ownAccounts ? null : need('plan.manage'));

    // Budgets
    if (rest === '/budgets' && method === 'GET') {
      const month = url.searchParams.get('month') ?? today(h.timezone).slice(0, 7);
      if (!isMonth(month)) return invalid('month');
      // Like the server: active budgets only, unless archived ones are asked for.
      const includeArchived = url.searchParams.get('includeArchived') === 'true';
      return json(200, { month, items: st.budgets.filter((b) => includeArchived || !b.archived).map((b) => toBudget(h, b, month)) });
    }
    if (rest === '/budgets/suggestions' && method === 'GET') {
      // Like setting a budget: owner and adult only. Existing budgets are not filtered out.
      const no = need('plan.manage');
      if (no) return no;
      const baselineMonths = baselineMonthsOf(today(h.timezone).slice(0, 7));
      const rows: SuggestExpense[] = deps
        .txs(hid)
        .filter((tx) => kindOf(hid, tx) === 'expense')
        .map((tx) => ({ month: dayKey(tx.occurredAt, h.timezone).slice(0, 7), currency: tx.currency, categoryId: tx.categoryId, amountMinor: tx.amountMinor }));
      return json(200, { baselineMonths, items: budgetSuggestions(rows, baselineMonths, deps.categories(hid)) });
    }
    if (rest === '/budgets/forecast' && method === 'GET') {
      // Like listBudgets: every reader (the child was turned away above).
      const todayKey = today(h.timezone);
      const txs: ForecastTx[] = deps
        .txs(hid)
        .filter((tx) => kindOf(hid, tx) === 'expense')
        .map((tx) => ({
          day: dayKey(tx.occurredAt, h.timezone),
          currency: tx.currency,
          amountMinor: tx.amountMinor,
          recurringRuleId: tx.recurringRuleId ?? null,
          utilityServiceId: tx.utilityServiceId ?? null,
          utilityPeriod: tx.utilityPeriod ?? null,
        }));
      const { rules, services } = deps.forecastSources(h, todayKey.slice(0, 7));
      const budgets = new Map(st.budgets.filter((b) => !b.archived && b.categoryId === null).map((b) => [b.currency, b.amountMinor]));
      return json(200, spendingForecast({ today: todayKey, txs, rules, services, budgets }));
    }
    if (rest === '/budgets' && method === 'POST') {
      const no = need('plan.manage');
      if (no) return no;
      const categoryId = body.categoryId ?? null;
      const currency = body.currency ?? h.baseCurrency;
      if (categoryId !== null) {
        const c = deps.categories(hid).find((x) => x.id === categoryId);
        if (!c) return invalid('categoryId');
        if (c.kind !== 'expense') return invalid('categoryId', 'kind_mismatch');
        if (c.archived) return error(422, 'archived', 'Toifa arxivlangan', { fields: { categoryId: 'archived' } });
      }
      if (!isStr(currency) || !/^[A-Z]{3}$/.test(currency)) return invalid('currency');
      if (!isInt(body.amountMinor) || body.amountMinor < 1) return invalid('amountMinor');
      const alert = body.alertPercent ?? 80;
      if (!isInt(alert) || alert < 50 || alert > 99) return invalid('alertPercent');
      const active = st.budgets.filter((b) => !b.archived);
      if (active.some((b) => b.categoryId === categoryId && b.currency === currency)) return error(409, 'conflict', 'Byudjet bor');
      if (active.length >= LIMITS.budgets) return limitReached('budgets');
      const row: BudgetRow = { id: deps.id(), categoryId: categoryId as number | null, currency, amountMinor: body.amountMinor, alertPercent: alert, archived: false };
      st.budgets.push(row);
      return json(201, toBudget(h, row, today(h.timezone).slice(0, 7)));
    }
    if ((m = /^\/budgets\/(\d+)$/.exec(rest)) && method === 'PATCH') {
      const row = st.budgets.find((b) => b.id === Number(m![1]));
      if (!row) return notFound();
      const no = need('plan.manage');
      if (no) return no;
      if (Object.keys(body).length === 0) return invalid('body', 'empty');
      if (body.amountMinor !== undefined && (!isInt(body.amountMinor) || body.amountMinor < 1)) return invalid('amountMinor');
      if (body.alertPercent !== undefined && (!isInt(body.alertPercent) || body.alertPercent < 50 || body.alertPercent > 99)) return invalid('alertPercent');
      if (body.archived !== undefined && typeof body.archived !== 'boolean') return invalid('archived');
      if (body.archived === false && row.archived) {
        const active = st.budgets.filter((b) => !b.archived);
        if (active.some((b) => b.categoryId === row.categoryId && b.currency === row.currency)) return error(409, 'conflict', 'Byudjet bor');
        if (active.length >= LIMITS.budgets) return limitReached('budgets');
      }
      if (isInt(body.amountMinor)) row.amountMinor = body.amountMinor;
      if (isInt(body.alertPercent)) row.alertPercent = body.alertPercent;
      if (typeof body.archived === 'boolean') row.archived = body.archived;
      return json(200, toBudget(h, row, today(h.timezone).slice(0, 7)));
    }

    // Goals
    if (rest === '/goals' && method === 'GET') {
      const includeArchived = url.searchParams.get('includeArchived') === 'true';
      return json(200, { items: st.goals.filter((g) => (includeArchived || !g.archived) && (!ownAccounts || ownAccounts.has(g.accountId))).map((g) => toGoal(h, g)) });
    }
    const checkGoalFields = (input: Body, partial: boolean): Response | null => {
      if (input.title !== undefined || !partial) {
        if (!isStr(input.title) || !input.title.trim()) return invalid('title', 'required');
        if (input.title.length > 80) return invalid('title', 'too_long');
      }
      if (input.icon !== undefined && (!isStr(input.icon) || !ICON.test(input.icon))) return invalid('icon');
      if (input.targetMinor !== undefined || !partial) {
        if (!isInt(input.targetMinor) || input.targetMinor < 1) return invalid('targetMinor');
      }
      if (input.targetOn !== undefined && !(input.targetOn === null && partial) && !isDate(input.targetOn)) return invalid('targetOn');
      if (input.memberId !== undefined && input.memberId !== null && !h.members.some((x) => x.id === input.memberId)) return invalid('memberId');
      return null;
    };
    if (rest === '/goals' && method === 'POST') {
      const no = manageGoals();
      if (no) return no;
      if (ownAccounts && body.newAccount !== undefined) return forbidden();
      if (ownAccounts && !ownAccounts.has(body.accountId as number)) return invalid('accountId', 'not_found');
      const bad = checkGoalFields(body, false);
      if (bad) return bad;
      if ((body.accountId === undefined) === (body.newAccount === undefined)) return invalid('accountId', 'exactly_one');
      if (st.goals.filter((g) => !g.archived).length >= LIMITS.goals) return limitReached('goals');
      let account: S['Account'] | undefined;
      if (body.accountId !== undefined) {
        account = deps.accounts(hid).find((a) => a.id === body.accountId);
        if (!account) return invalid('accountId');
        if (account.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { accountId: 'archived' } });
        if (st.goals.some((g) => !g.archived && g.accountId === account!.id)) return error(409, 'conflict', 'Hisobda maqsad bor');
      } else {
        const n = body.newAccount as Body;
        if (!n || !isStr(n.name) || !n.name.trim() || n.name.length > 60) return invalid('newAccount.name');
        const type = n.type ?? 'cash';
        if (!isStr(type) || !ACCOUNT_TYPES.includes(type)) return invalid('newAccount.type');
        const currency = n.currency ?? h.baseCurrency;
        if (!isStr(currency) || !/^[A-Z]{3}$/.test(currency)) return invalid('newAccount.currency');
        if (deps.accounts(hid).filter((a) => !a.archived).length >= LIMITS.accounts) return limitReached('accounts');
        account = deps.addAccount(hid, { name: n.name.trim(), type: type as S['AccountType'], currency, ownerMemberId: (n.ownerMemberId as number | null | undefined) ?? null, cardLast4: null });
      }
      const row: GoalRow = {
        id: deps.id(),
        title: (body.title as string).trim(),
        icon: isStr(body.icon) ? body.icon : 'coins',
        targetMinor: body.targetMinor as number,
        currency: account.currency,
        accountId: account.id,
        memberId: (body.memberId as number | null | undefined) ?? null,
        targetOn: isStr(body.targetOn) ? body.targetOn : null,
        archived: false,
        createdAt: deps.clock().toISOString(),
      };
      st.goals.push(row);
      return json(201, toGoal(h, row));
    }
    if ((m = /^\/goals\/(\d+)$/.exec(rest)) && method === 'PATCH') {
      const row = st.goals.find((g) => g.id === Number(m![1]));
      if (!row || (ownAccounts && !ownAccounts.has(row.accountId))) return notFound();
      const no = manageGoals();
      if (no) return no;
      if (ownAccounts && body.accountId !== undefined && !ownAccounts.has(body.accountId as number)) return invalid('accountId', 'not_found');
      if (Object.keys(body).length === 0) return invalid('body', 'empty');
      const bad = checkGoalFields(body, true);
      if (bad) return bad;
      const accountId = body.accountId ?? row.accountId;
      if (body.accountId !== undefined) {
        const account = deps.accounts(hid).find((a) => a.id === body.accountId);
        if (!account) return invalid('accountId');
        if (account.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { accountId: 'archived' } });
        if (account.currency !== row.currency) return invalid('accountId', 'currency_mismatch');
      }
      const willBeActive = body.archived === false || (body.archived === undefined && !row.archived);
      if (willBeActive && st.goals.some((g) => g.id !== row.id && !g.archived && g.accountId === accountId)) return error(409, 'conflict', 'Hisobda maqsad bor');
      if (body.archived === false && row.archived && st.goals.filter((g) => !g.archived).length >= LIMITS.goals) return limitReached('goals');
      if (isStr(body.title)) row.title = body.title.trim();
      if (isStr(body.icon)) row.icon = body.icon;
      if (isInt(body.targetMinor)) row.targetMinor = body.targetMinor;
      if (body.targetOn !== undefined) row.targetOn = body.targetOn as string | null;
      if (body.memberId !== undefined) row.memberId = body.memberId as number | null;
      if (isInt(body.accountId)) row.accountId = body.accountId;
      if (typeof body.archived === 'boolean') row.archived = body.archived;
      return json(200, toGoal(h, row));
    }

    // Analytics
    if (rest === '/analytics/monthly' && method === 'GET') {
      const from = url.searchParams.get('from');
      const to = url.searchParams.get('to');
      if (!isMonth(from)) return invalid('from');
      if (!isMonth(to) || monthIndex(to) < monthIndex(from) || monthIndex(to) - monthIndex(from) >= 24) return invalid('to');
      const cells = new Map<string, { month: string; currency: string; expenseMinor: number; incomeMinor: number }>();
      for (const tx of deps.txs(hid)) {
        const kind = kindOf(hid, tx);
        if (!kind) continue;
        const month = dayKey(tx.occurredAt, h.timezone).slice(0, 7);
        if (monthIndex(month) < monthIndex(from) || monthIndex(month) > monthIndex(to)) continue;
        const k = `${month}:${tx.currency}`;
        const cell = cells.get(k) ?? { month, currency: tx.currency, expenseMinor: 0, incomeMinor: 0 };
        if (kind === 'expense') cell.expenseMinor += tx.amountMinor;
        else cell.incomeMinor += tx.amountMinor;
        cells.set(k, cell);
      }
      return json(200, { items: [...cells.values()].sort((a, b) => a.month.localeCompare(b.month) || a.currency.localeCompare(b.currency)) });
    }
    if (rest === '/analytics/breakdown' && method === 'GET') {
      const by = url.searchParams.get('by');
      if (by !== 'category' && by !== 'member' && by !== 'accountType' && by !== 'day') return invalid('by');
      const r = range(url);
      if (r instanceof Response) return r;
      const accounts = deps.accounts(hid);
      const cells = new Map<string, { key: string; currency: string; expenseMinor: number; incomeMinor: number; count: number }>();
      for (const tx of deps.txs(hid)) {
        const kind = kindOf(hid, tx);
        const t = Date.parse(tx.occurredAt);
        if (!kind || t < r.from || t >= r.to) continue;
        const key =
          by === 'category'
            ? String(tx.categoryId)
            : by === 'member'
              ? String(tx.memberId)
              : by === 'day'
                ? dayKey(tx.occurredAt, h.timezone)
                : (accounts.find((a) => a.id === tx.accountId)?.type ?? 'none');
        const k = `${key}:${tx.currency}`;
        const cell = cells.get(k) ?? { key, currency: tx.currency, expenseMinor: 0, incomeMinor: 0, count: 0 };
        if (kind === 'expense') cell.expenseMinor += tx.amountMinor;
        else cell.incomeMinor += tx.amountMinor;
        cell.count += 1;
        cells.set(k, cell);
      }
      return json(200, { items: [...cells.values()] });
    }
    if (rest === '/analytics/unusual' && method === 'GET') {
      const month = url.searchParams.get('month');
      if (!isMonth(month)) return invalid('month');
      const todayKey = today(h.timezone);
      const current = todayKey.slice(0, 7);
      if (month > current) return invalid('month', 'out_of_range');
      const throughDay = month === current ? Number(todayKey.slice(8, 10)) : null;
      const secret = new Set(deps.categories(hid).filter((c) => c.systemKey === 'secret').map((c) => c.id));
      const rows: UnusualExpense[] = [];
      for (const tx of deps.txs(hid)) {
        if (kindOf(hid, tx) !== 'expense') continue;
        const local = dayKey(tx.occurredAt, h.timezone);
        rows.push({ month: local.slice(0, 7), day: Number(local.slice(8, 10)), currency: tx.currency, categoryId: tx.categoryId, amountMinor: tx.amountMinor, secret: tx.categoryId !== null && secret.has(tx.categoryId) });
      }
      return json(200, { month, baselineMonths: baselineMonthsOf(month), throughDay, items: unusualSpending(rows, month, throughDay) });
    }
    if (rest === '/analytics/year' && method === 'GET') {
      const raw = url.searchParams.get('year');
      if (raw === null || !/^\d{1,9}$/.test(raw)) return invalid('year');
      const year = Number(raw);
      const todayKey = today(h.timezone);
      const thisYear = Number(todayKey.slice(0, 4));
      if (year < 2000 || year > thisYear) return invalid('year', 'out_of_range');
      const categories = deps.categories(hid);
      const topOf = new Map(categories.map((c) => [c.id, c.parentId ?? c.id]));
      const secret = new Set(categories.filter((c) => c.systemKey === 'secret').map((c) => c.id));
      const rows: YearRow[] = [];
      for (const tx of deps.txs(hid)) {
        const kind = kindOf(hid, tx);
        if (!kind || tx.categoryId === null) continue;
        rows.push({
          id: tx.id,
          occurredAt: tx.occurredAt,
          day: dayKey(tx.occurredAt, h.timezone),
          currency: tx.currency,
          kind,
          categoryId: tx.categoryId,
          topCategoryId: topOf.get(tx.categoryId) ?? tx.categoryId,
          // Stored sealed (the real category waits in the secrets map): the summary never sees it.
          secret: secret.has(tx.categoryId),
          memberId: tx.memberId,
          amountMinor: tx.amountMinor,
          note: tx.note,
        });
      }
      return json(200, yearSummary(rows, year, year < thisYear ? `${year}-12-31` : todayKey));
    }
    if (rest === '/analytics/net-worth' && method === 'GET') {
      const months = parseNetWorthMonths(url.searchParams.get('months'));
      if (typeof months === 'string') return invalid('months', months);
      const accounts = new Map(deps.accounts(hid).map((a) => [a.id, a]));
      // Debts with a counterparty only: an internal one moves no money of the household.
      const external = new Map(deps.debts(hid).filter((d) => d.kind === 'external').map((d) => [d.id, d]));
      const rows: NetWorthRow[] = [];
      for (const tx of deps.txs(hid)) {
        const day = dayKey(tx.occurredAt, h.timezone);
        for (const [accountId, amountMinor] of deps.effects(tx)) {
          const account = accounts.get(accountId);
          if (account) rows.push({ day, currency: account.currency, part: account.type, amountMinor });
        }
        const debt = tx.debtId === null ? undefined : external.get(tx.debtId);
        if (debt && tx.debtDeltaMinor) rows.push({ day, currency: debt.currency, part: debt.direction === 'borrowed' ? 'payable' : 'receivable', amountMinor: tx.debtDeltaMinor });
      }
      return json(200, netWorth({ rows, today: today(h.timezone), months, ratesOn }));
    }

    // Exports
    if (rest === '/export/transactions.csv' && method === 'GET') {
      const r = range(url);
      if (r instanceof Response) return r;
      const accounts = deps.accounts(hid);
      const categories = deps.categories(hid);
      const cell = (v: string) => {
        const safe = /^[=+\-@]/.test(v) ? `'${v}` : v;
        return /[;"\n]/.test(safe) ? `"${safe.replace(/"/g, '""')}"` : safe;
      };
      const amount = (minor: number) => `${Math.trunc(minor / 100)},${String(Math.abs(minor % 100)).padStart(2, '0')}`;
      const lines = ['Sana;Turi;Summa;Valyuta;Hisob;Toifa;Kim;Izoh'];
      for (const tx of deps.txs(hid)) {
        const t = Date.parse(tx.occurredAt);
        if (t < r.from || t >= r.to) continue;
        lines.push(
          [
            dayKey(tx.occurredAt, h.timezone),
            tx.type,
            amount(tx.amountMinor),
            tx.currency,
            accounts.find((a) => a.id === tx.accountId)?.name ?? '',
            categories.find((c) => c.id === tx.categoryId)?.name ?? '',
            h.members.find((x) => x.id === tx.memberId)?.displayName ?? '',
            tx.note,
          ]
            .map(cell)
            .join(';'),
        );
      }
      return json(200, '﻿' + lines.join('\r\n') + '\r\n', 'text/csv; charset=utf-8');
    }
    if (rest === '/export/transactions.xlsx' && method === 'GET') {
      // A stand-in, not a workbook: the zip signature and the row count (the server writes the
      // real file; the UI only names and saves the bytes it gets).
      const r = range(url);
      if (r instanceof Response) return r;
      const n = deps.txs(hid).filter((tx) => Date.parse(tx.occurredAt) >= r.from && Date.parse(tx.occurredAt) < r.to).length;
      return json(200, `PK\x03\x04 rows=${n}`, 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet');
    }
    if (rest === '/export/transactions/send' && method === 'POST') {
      // Same range rules as the download; at most 3 requests a minute (the mock has one user).
      if (body.format !== undefined && body.format !== 'csv' && body.format !== 'xlsx') return invalid('format');
      const q = new URLSearchParams();
      if (isStr(body.from)) q.set('from', body.from);
      if (isStr(body.to)) q.set('to', body.to);
      const r = range(new URL(`http://x/?${q.toString()}`));
      if (r instanceof Response) return r;
      const nowMs = deps.clock().getTime();
      botSends = botSends.filter((at) => nowMs - at < 60_000);
      if (botSends.length >= 3) return error(429, 'rate_limited', 'Juda tez-tez');
      botSends.push(nowMs);
      return json(202, undefined);
    }
    if (rest === '/export/household.json' && method === 'GET') {
      const no = need('household.manage');
      if (no) return no;
      return json(200, {
        household: { name: h.name, baseCurrency: h.baseCurrency, timezone: h.timezone },
        members: h.members.map(({ id, displayName, role }) => ({ id, displayName, role })),
        accounts: deps.accounts(hid),
        categories: deps.categories(hid),
        transactions: deps.txs(hid),
        budgets: st.budgets,
        goals: st.goals,
      });
    }

    // Telegram group
    if (rest === '/chat' && method === 'GET') return json(200, { chat: st.chat });
    if (rest === '/chat' && method === 'PATCH') {
      const no = need('household.manage');
      if (no) return no;
      if (!st.chat) return notFound();
      if (Object.keys(body).length === 0) return invalid('body', 'empty');
      if (body.weeklyDigest !== undefined && typeof body.weeklyDigest !== 'boolean') return invalid('weeklyDigest');
      if (body.monthlyReport !== undefined && typeof body.monthlyReport !== 'boolean') return invalid('monthlyReport');
      st.chat = { ...st.chat, ...(typeof body.weeklyDigest === 'boolean' ? { weeklyDigest: body.weeklyDigest } : {}), ...(typeof body.monthlyReport === 'boolean' ? { monthlyReport: body.monthlyReport } : {}) };
      return json(200, st.chat);
    }
    if (rest === '/chat' && method === 'DELETE') {
      const no = need('household.manage');
      if (no) return no;
      if (!st.chat) return notFound();
      st.chat = null;
      return json(204, undefined);
    }
    return null;
  }

  // ── Seed ─────────────────────────────────────────────────────────────────

  interface SeedContext {
    household: S['HouseholdDetail'];
    me: S['Member'];
    sardor: S['Member'];
    dollars: S['Account'];
    sardorCash: S['Account'];
    /** Day offset of the main seed's opening balances: older history goes before them. */
    openingDaysAgo: number;
    /** Payers of the older history: account, member, monthly income (soʻm), its day of month and category. */
    earners: { account: S['Account']; member: S['Member']; incomeSoum: number; day: number; income: string }[];
    insert: (tx: { type: 'expense' | 'income'; occurredAt: string; amountMinor: number; account: S['Account']; member: S['Member']; category: string; note?: string }) => void;
    rnd: () => number;
    /**
     * «Yil yakuni» (MockOptions.yearSeed): a second, older stretch of history back to 1 January of last
     * year, with its own random stream (`yearRnd`) and incomes a tenth lower, so the year screen has a
     * full previous year to compare with. Without it everything else is exactly as it was.
     */
    yearSeed?: boolean;
    yearRnd?: () => number;
  }

  /** A stretch of older history, `first`…`last` days ago; `incomeScale` scales the incomes. */
  interface HistoryWindow {
    first: number;
    last: number;
    rnd: () => number;
    incomeScale: number;
  }

  /** Older history: incomes as they are, expenses scaled so that each payer's account ends where it started. */
  function seedHistory(ctx: SeedContext, window: HistoryWindow) {
    const tz = ctx.household.timezone;
    const todayKey = today(tz);
    const startOfDay = (key: string, hour: number, minute: number) => {
      const p = parseDayKey(key)!;
      return zonedToUtc(p.year, p.month, p.day, hour, minute, tz).toISOString();
    };
    const DAILY: [string, number][] = [
      ['Bozor', 3], ['Supermarket', 3], ['Non va sut', 2], ['Kafe va restoran', 2], ['Taksi', 2], ['Yoqilgʻi', 1], ['Uy-roʻzgʻor', 1], ['Salomatlik', 1], ['Kiyim-kechak', 1], ['Bolalar', 1],
    ];
    const weighted = DAILY.flatMap(([name, w]) => Array<string>(w).fill(name));
    const rnd = window.rnd;
    const pick = <T,>(list: readonly T[]) => list[Math.floor(rnd() * list.length)]!;
    const { first, last } = window;
    for (const earner of ctx.earners) {
      const planned: { day: string; hour: number; minute: number; weight: number; category: string; note: string }[] = [];
      const monthly = Math.round(earner.incomeSoum * window.incomeScale) * 100;
      let income = 0;
      for (let d = last; d >= first; d--) {
        const key = shiftDay(todayKey, -d);
        const dom = Number(key.slice(8, 10));
        const month = Number(key.slice(5, 7));
        if (dom === earner.day) {
          ctx.insert({ type: 'income', occurredAt: startOfDay(key, 10, 0), amountMinor: monthly, account: earner.account, member: earner.member, category: earner.income, note: 'oylik' });
          income += monthly;
        }
        if (rnd() < 0.55) planned.push({ day: key, hour: 9 + Math.floor(rnd() * 11), minute: Math.floor(rnd() * 60), weight: 1 + Math.floor(rnd() * 6), category: pick(weighted), note: '' });
        if (dom === 10) planned.push({ day: key, hour: 11, minute: 15, weight: month <= 3 || month >= 11 ? 6 : 3, category: 'Gaz', note: 'Hududgaz' });
        // Seasonal: a wedding in the family in June, school things in late August.
        if (month === 6 && dom === 14) planned.push({ day: key, hour: 16, minute: 0, weight: 40, category: 'Toʻy va marosimlar', note: 'toʻyona' });
        if (month === 8 && dom === 25) planned.push({ day: key, hour: 12, minute: 30, weight: 18, category: 'Taʼlim', note: 'maktab anjomlari' });
      }
      if (planned.length === 0 || income === 0) continue;
      const totalWeight = planned.reduce((s, p) => s + p.weight, 0);
      let spent = 0;
      planned.forEach((p, i) => {
        const amount = i === planned.length - 1 ? income - spent : Math.max(100_000, Math.round((income * p.weight) / totalWeight / 100_000) * 100_000);
        if (amount <= 0) return;
        spent += amount;
        ctx.insert({ type: 'expense', occurredAt: startOfDay(p.day, p.hour, p.minute), amountMinor: amount, account: earner.account, member: earner.member, category: p.category, note: p.note });
      });
    }
  }

  function seed(ctx: SeedContext) {
    const h = ctx.household;
    const hid = h.id;
    const st = stateOf(hid);
    seedHistory(ctx, { first: ctx.openingDaysAgo + 1, last: 335, rnd: ctx.rnd, incomeScale: 1 });
    if (ctx.yearSeed && ctx.yearRnd) {
      // Back to 1 January of last year: the whole previous year, whatever today is.
      const todayKey = today(h.timezone);
      const p = parseDayKey(todayKey)!;
      const daysBack = Math.round((Date.UTC(p.year, p.month - 1, p.day) - Date.UTC(p.year - 1, 0, 1)) / 864e5);
      if (daysBack > 335) seedHistory(ctx, { first: 336, last: daysBack, rnd: ctx.yearRnd, incomeScale: 0.9 });
    }

    const month = today(h.timezone).slice(0, 7);
    const categories = deps.categories(hid);
    const topOf = (id: number | null) => {
      const c = categories.find((x) => x.id === id);
      return c ? (c.parentId ?? c.id) : null;
    };
    // This month's UZS spending per top-level category, heaviest first.
    const spentBy = new Map<number, number>();
    let overall = 0;
    for (const tx of deps.txs(hid)) {
      if (tx.currency !== 'UZS' || kindOf(hid, tx) !== 'expense' || dayKey(tx.occurredAt, h.timezone).slice(0, 7) !== month) continue;
      overall += tx.amountMinor;
      const top = topOf(tx.categoryId);
      if (top !== null) spentBy.set(top, (spentBy.get(top) ?? 0) + tx.amountMinor);
    }
    const round = (v: number, up: boolean) => (up ? Math.ceil(v / 100_000) : Math.floor(v / 100_000)) * 100_000;
    const add = (categoryId: number | null, amountMinor: number, alertPercent = 80) =>
      st.budgets.push({ id: deps.id(), categoryId, currency: 'UZS', amountMinor: Math.max(100_000, amountMinor), alertPercent, archived: false });
    add(null, overall > 0 ? round(overall * 1.6, true) : 600_000_000);
    const ranked = [...spentBy].filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1]);
    const [over, alert, under] = ranked;
    if (over) add(over[0], round(over[1] * 0.8, false));
    if (alert) add(alert[0], round((alert[1] * 100) / 86, true));
    if (under) add(under[0], round(under[1] * 3, true));
    else add(categories.find((c) => c.systemKey === 'fun')!.id, 50_000_000);

    const target = shiftDay(today(h.timezone), 600);
    st.goals.push({ id: deps.id(), title: 'Mashina', icon: 'car', targetMinor: 800_000, currency: ctx.dollars.currency, accountId: ctx.dollars.id, memberId: null, targetOn: target, archived: false, createdAt: deps.clock().toISOString() });
    const pocket = Math.max(1, deps.balance(hid, ctx.sardorCash.id));
    st.goals.push({ id: deps.id(), title: 'Futbol toʻpi', icon: 'sport', targetMinor: pocket, currency: ctx.sardorCash.currency, accountId: ctx.sardorCash.id, memberId: ctx.sardor.id, targetOn: null, archived: false, createdAt: deps.clock().toISOString() });

    st.chat = { title: 'Karimovlar oilasi', weeklyDigest: true, monthlyReport: false, linkedAt: new Date(deps.clock().getTime() - 20 * 864e5).toISOString() };
  }

  /** Phase 6 seed: a goal added directly (the child's "Velosiped"). */
  function addGoal(hid: number, goal: Omit<GoalRow, 'id' | 'archived' | 'createdAt'>) {
    stateOf(hid).goals.push({ ...goal, id: deps.id(), archived: false, createdAt: deps.clock().toISOString() });
  }

  return { routes, rates, seed, addGoal };
}
