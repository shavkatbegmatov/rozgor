/**
 * «Yaqin toʻlovlar» (`listUpcomingPayments`) in the in-memory API fake: the contract's rule as a pure
 * function over plain rows, so the planning mock (mockPlanning.ts) and its tests share it. Loaded only
 * with mock.ts, so it never reaches a production bundle.
 *
 * The rule (docs/openapi.yaml, listUpcomingPayments), `through = today + days − 1`:
 * - `recurring` — an active rule (not archived, not paused), expense `out`, income `in`: its schedule's
 *   dates from `nextDueOn`; those before today are one overdue row (the oldest date, `count` — how many),
 *   every date from max(nextDueOn, today) through `through` its own row. Amount: the rule's, else its
 *   latest linked payment's, else null.
 * - `utility` — a service with a billing day, active, not linked to an active expense rule (that rule
 *   stands for it): one row per calendar month from today's month through `through`'s whose bill is
 *   open (the caller says which: the billing reminder's rule), on that month's billing day — overdue in
 *   the current month once the day has passed, none past `through`. Amount: what was paid for its latest
 *   bill month, else null. `detail` — the property.
 * - `debt` — an open external debt with a positive balance and a payment plan or a due date
 *   (`borrowed` — `out`, `lent` — `in`; `title` — the counterparty, `detail` — the debt's own title).
 *   With a plan (P, planDay): plan dates are each month's planDay strictly after `openedOn`; F — the
 *   last plan date before today, else the first plan date; R — the repayments (debtDeltaMinor < 0,
 *   future-dated ones too) dated strictly after the plan day a month before F. From F on, `left =
 *   balance + R`: `need = min(P, left)`, `left −= need`; min(R, need) of R covers that date (oldest
 *   first); an uncovered part > 0 is a row with that amount. Stops once `left` is zero or past
 *   `through`. Only F can be before today (overdue, count 1); the due date gives no row of its own.
 *   Without a plan: a due date on or before `through` is one row with the whole balance.
 * - `pocket` — an active (not paused, not archived, not ended) rule that can be paid (the caller says):
 *   `transfer`, dates as `recurring`, up to its end. Amount: the rule's; `title` — the child.
 * - `gap` — only for an owner or adult: each round of an open gap of the household due on or before
 *   `through`. Another household receives and this one has no non-rejected payment for it: `out`, the
 *   contribution, `detail` — the recipient's name in the circle; overdue rounds collapse into one row
 *   (the oldest's date, round and detail; `count`). This household receives: `in`, contribution ×
 *   payers − the non-rejected payments made to it; none at zero; `detail: null`.
 * Ordered by date, kind (recurring, utility, debt, pocket, gap), id, round; at most 200 rows, the rest
 * counted in `more`. `currencies` — over every row (the cut ones too): per direction the sum of
 * `amountMinor × count` of the known ones, and the number of rows without an amount; UZS first, then A–Z.
 * Arithmetic is BigInt; the answer carries plain numbers, as JSON does.
 */
import { dayInMonth } from '../features/utilities/due';
import { nextDueAfter } from '../features/utilities/recurring';
import { shiftDay } from '../lib/dates';
import type { ForecastRule } from './mockPlanning';
import type { components } from './schema';

type S = components['schemas'];
type Item = S['UpcomingPayment'];

/** Contract (`days`): 1–62, 30 when not given. */
export const UPCOMING_DAYS = { min: 1, max: 62, fallback: 30 } as const;
/** Contract: at most this many rows; the rest is counted in `more`. */
export const UPCOMING_MAX_ITEMS = 200;

/** Go's int on the server: a number beyond it does not parse at all. */
const INT64_MAX = 2n ** 63n - 1n;

/**
 * `?days=` → the window, or the contract's reason for a 422 (`days: invalid | out_of_range`). Absent —
 * the default; given, it must be an integer (an empty one is not), as Go's Atoi reads it.
 */
export function parseUpcomingDays(raw: string | null): number | 'invalid' | 'out_of_range' {
  if (raw === null) return UPCOMING_DAYS.fallback;
  if (!/^[+-]?\d+$/.test(raw)) return 'invalid';
  const n = BigInt(raw);
  if (n > INT64_MAX || n < -INT64_MAX - 1n) return 'invalid';
  return n >= BigInt(UPCOMING_DAYS.min) && n <= BigInt(UPCOMING_DAYS.max) ? Number(n) : 'out_of_range';
}

/** A recurring rule with its latest linked payment: the month-end forecast's view of a rule, the same amount rule. */
export type UpcomingRule = ForecastRule;

export interface UpcomingService {
  id: number;
  name: string;
  propertyName: string;
  currency: string;
  billingDay: number | null;
  /** Neither the service nor its property is archived. */
  active: boolean;
  /** The bill months (YYYY-MM) of the window still open — nothing linked for them, no confirmed circle payment. */
  openMonths: ReadonlySet<string>;
  /** What was paid for its latest bill month, in its currency; null: nothing linked. */
  lastBillMinor: number | null;
}

export type UpcomingDebt = Pick<
  S['Debt'],
  'id' | 'kind' | 'direction' | 'currency' | 'title' | 'openedOn' | 'dueOn' | 'planAmountMinor' | 'planDay' | 'closed' | 'balanceMinor'
> & {
  /** The counterparty's name. */
  counterparty: string;
};

/** A change of what is owed on a debt (`debtDeltaMinor`), on the local day of its transaction. */
export interface UpcomingDebtMove {
  debtId: number;
  day: string;
  deltaMinor: number;
}

export type UpcomingPocket = Pick<S['PocketMoneyRule'], 'id' | 'currency' | 'amountMinor' | 'frequency' | 'dayOfMonth' | 'nextDueOn' | 'endsOn' | 'paused' | 'archived'> & {
  childName: string;
  /** The reminder's rule: the target is still an active child's account, the source active and not a child's. */
  payable: boolean;
};

export interface UpcomingGapRound {
  round: number;
  dueOn: string;
  recipientHouseholdId: number;
  /** The recipient's name in the circle. */
  recipientLabel: string;
  /** Households that pay this round (everyone but the recipient). */
  payers: number;
  /** Payments made for this round (one row per entry). */
  payments: readonly { fromHouseholdId: number; amountMinor: number; rejected: boolean }[];
}

/** An open gap of the household's (circle not archived, the household active in it and in the queue). */
export interface UpcomingGap {
  id: number;
  circleId: number;
  title: string;
  currency: string;
  contributionMinor: number;
  rounds: readonly UpcomingGapRound[];
}

export interface UpcomingInput {
  /** Today, local day key (YYYY-MM-DD, household zone). */
  today: string;
  days: number;
  householdId: number;
  /** The caller is an owner or adult of the household: only they get gap rows. */
  gapRows: boolean;
  rules: readonly UpcomingRule[];
  services: readonly UpcomingService[];
  debts: readonly UpcomingDebt[];
  debtMoves: readonly UpcomingDebtMove[];
  pocket: readonly UpcomingPocket[];
  gaps: readonly UpcomingGap[];
}

const KIND_ORDER: Record<Item['kind'], number> = { recurring: 0, utility: 1, debt: 2, pocket: 3, gap: 4 };
const cmp = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);
const min = (a: bigint, b: bigint) => (a < b ? a : b);

/** The calendar months (YYYY-MM) from `from`'s through `to`'s. */
export function monthsOf(from: string, to: string): string[] {
  const out: string[] = [];
  for (let day = `${from.slice(0, 7)}-01`; day <= to; day = dayInMonth(day, 1, 1)) out.push(day.slice(0, 7));
  return out;
}

/**
 * A schedule from `first` (every step moves on at least a week, so this ends): the dates before
 * `today` as one overdue row, then each date through `last`.
 */
function scheduleRows(first: string, next: (due: string) => string, today: string, last: string, row: (dueOn: string, count: number) => Item): Item[] {
  const rows: Item[] = [];
  let behind = 0;
  for (let due = first; due <= last; due = next(due)) {
    if (due < today) behind += 1;
    else rows.push(row(due, 1));
  }
  // The oldest date is `first` itself: nothing before nextDueOn is owed.
  return behind > 0 ? [row(first, behind), ...rows] : rows;
}

export function upcomingPayments(input: UpcomingInput): S['UpcomingPayments'] {
  const { today, days } = input;
  const through = shiftDay(today, days - 1);
  const base = (dueOn: string) => ({ circleId: null, round: null, detail: null, dueOn, overdue: dueOn < today });
  const rows: Item[] = [];

  // Recurring rules.
  const activeRules = input.rules.filter((r) => !r.archived && !r.paused);
  for (const rule of activeRules) {
    const amountMinor = rule.amountMinor ?? rule.lastPaymentMinor;
    const next = (due: string) => nextDueAfter({ ...rule, nextDueOn: due });
    rows.push(
      ...scheduleRows(rule.nextDueOn, next, today, through, (dueOn, count) => ({
        ...base(dueOn),
        kind: 'recurring',
        id: rule.id,
        title: rule.title,
        direction: rule.kind === 'income' ? 'in' : 'out',
        currency: rule.currency,
        count,
        amountMinor,
      })),
    );
  }

  // Utility bills: an active expense rule linked to a service stands for it.
  const covered = new Set(activeRules.filter((r) => r.kind === 'expense' && r.utilityServiceId !== null).map((r) => r.utilityServiceId));
  for (const s of input.services) {
    if (!s.active || s.billingDay === null || covered.has(s.id)) continue;
    for (const month of monthsOf(today, through)) {
      const dueOn = `${month}-${String(s.billingDay).padStart(2, '0')}`;
      if (dueOn > through || !s.openMonths.has(month)) continue;
      rows.push({ ...base(dueOn), kind: 'utility', id: s.id, title: s.name, detail: s.propertyName, direction: 'out', currency: s.currency, count: 1, amountMinor: s.lastBillMinor });
    }
  }

  // External debts.
  for (const d of input.debts) {
    if (d.kind !== 'external' || d.closed || d.balanceMinor <= 0 || d.direction === null) continue;
    const row = (dueOn: string, amount: bigint): Item => ({
      ...base(dueOn),
      kind: 'debt',
      id: d.id,
      title: d.counterparty,
      detail: d.title === '' ? null : d.title,
      direction: d.direction === 'borrowed' ? 'out' : 'in',
      currency: d.currency,
      count: 1,
      amountMinor: Number(amount),
    });
    if (d.planAmountMinor !== null && d.planDay !== null) {
      const planDay = d.planDay;
      // Plan dates: each month's planDay strictly after openedOn.
      const firstPlan = dayInMonth(d.openedOn, planDay) > d.openedOn ? dayInMonth(d.openedOn, planDay) : dayInMonth(d.openedOn, planDay, 1);
      const beforeToday = dayInMonth(today, planDay) < today ? dayInMonth(today, planDay) : dayInMonth(today, planDay, -1);
      const f = beforeToday >= firstPlan ? beforeToday : firstPlan;
      const since = dayInMonth(f, planDay, -1);
      let repaid = input.debtMoves.filter((m) => m.debtId === d.id && m.deltaMinor < 0 && m.day > since).reduce((sum, m) => sum - BigInt(m.deltaMinor), 0n);
      let left = BigInt(d.balanceMinor) + repaid;
      const plan = BigInt(d.planAmountMinor);
      for (let due = f; left > 0n && due <= through; due = dayInMonth(due, planDay, 1)) {
        const need = min(plan, left);
        left -= need;
        const cover = min(repaid, need);
        repaid -= cover;
        if (need > cover) rows.push(row(due, need - cover));
      }
    } else if (d.dueOn !== null && d.dueOn <= through) {
      rows.push(row(d.dueOn, BigInt(d.balanceMinor)));
    }
  }

  // Pocket money.
  for (const p of input.pocket) {
    const ended = p.endsOn !== null && p.nextDueOn > p.endsOn;
    if (p.paused || p.archived || ended || !p.payable) continue;
    const last = p.endsOn !== null && p.endsOn < through ? p.endsOn : through;
    const next = (due: string) => nextDueAfter({ ...p, nextDueOn: due });
    rows.push(
      ...scheduleRows(p.nextDueOn, next, today, last, (dueOn, count) => ({
        ...base(dueOn),
        kind: 'pocket',
        id: p.id,
        title: p.childName,
        direction: 'transfer',
        currency: p.currency,
        count,
        amountMinor: p.amountMinor,
      })),
    );
  }

  // Gaps: owner and adult only.
  if (input.gapRows) {
    for (const g of input.gaps) {
      const gapRow = (r: UpcomingGapRound, direction: 'out' | 'in', amount: bigint, count: number): Item => ({
        ...base(r.dueOn),
        kind: 'gap',
        id: g.id,
        circleId: g.circleId,
        round: r.round,
        title: g.title,
        detail: direction === 'out' ? r.recipientLabel : null,
        direction,
        currency: g.currency,
        count,
        amountMinor: Number(amount),
      });
      const live = (r: UpcomingGapRound) => r.payments.filter((p) => !p.rejected);
      const rounds = [...g.rounds].filter((r) => r.dueOn <= through).sort((a, b) => cmp(a.dueOn, b.dueOn) || a.round - b.round);
      const toPay = rounds.filter((r) => r.recipientHouseholdId !== input.householdId && !live(r).some((p) => p.fromHouseholdId === input.householdId));
      const overdue = toPay.filter((r) => r.dueOn < today);
      if (overdue.length > 0) rows.push(gapRow(overdue[0]!, 'out', BigInt(g.contributionMinor), overdue.length));
      for (const r of toPay.filter((x) => x.dueOn >= today)) rows.push(gapRow(r, 'out', BigInt(g.contributionMinor), 1));
      for (const r of rounds.filter((x) => x.recipientHouseholdId === input.householdId)) {
        const expected = BigInt(g.contributionMinor) * BigInt(r.payers);
        const received = live(r).reduce((sum, p) => sum + BigInt(p.amountMinor), 0n);
        if (expected - received !== 0n) rows.push(gapRow(r, 'in', expected - received, 1));
      }
    }
  }

  rows.sort((a, b) => cmp(a.dueOn, b.dueOn) || KIND_ORDER[a.kind] - KIND_ORDER[b.kind] || a.id - b.id || (a.round ?? 0) - (b.round ?? 0));

  const totals = new Map<string, { out: bigint; in: bigint; transfer: bigint; unknown: number }>();
  for (const r of rows) {
    let t = totals.get(r.currency);
    if (!t) totals.set(r.currency, (t = { out: 0n, in: 0n, transfer: 0n, unknown: 0 }));
    if (r.amountMinor === null) t.unknown += 1;
    else t[r.direction] += BigInt(r.amountMinor) * BigInt(r.count);
  }
  const order = [...totals.keys()].sort((a, b) => (a === 'UZS' ? -1 : b === 'UZS' ? 1 : cmp(a, b)));

  return {
    today,
    through,
    days,
    items: rows.slice(0, UPCOMING_MAX_ITEMS),
    more: Math.max(0, rows.length - UPCOMING_MAX_ITEMS),
    currencies: order.map((currency) => {
      const t = totals.get(currency)!;
      return { currency, outMinor: Number(t.out), inMinor: Number(t.in), transferMinor: Number(t.transfer), unknownCount: t.unknown };
    }),
  };
}
