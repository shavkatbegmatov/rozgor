/**
 * Recurring rules: schedules, the next due date, and the rule form and "Toʻladim" request bodies —
 * pure functions, unit-tested without rendering. Rules mirror createRecurringRule / createTransaction
 * (`recurringRuleId`) in the contract.
 */
import type { Account, Category, CategoryKind, RecurringFrequency, RecurringRule, RecurringRuleInput, RecurringRulePatch, TransactionCreate } from '../../api/types';
import { minorToInput, minorToNumber, parseAmount, type AmountError } from '../../lib/amount';
import { parseDayKey, shiftDay, weekday as weekdayOf } from '../../lib/dates';
import { dayInMonth } from './due';

/** ISO weekday (1 = Monday … 7 = Sunday) of a day key. */
export function isoWeekday(key: string): number {
  const d = weekdayOf(key);
  return d === 0 ? 7 : d;
}

export interface Schedule {
  frequency: RecurringFrequency;
  /** weekly: 1 = Monday … 7 = Sunday */
  weekday: number;
  /** monthly / yearly: 1–28 */
  dayOfMonth: number;
  /** yearly: 1–12 */
  month: number;
}

/** The first date on or after `today` that fits the schedule. */
export function firstDueOn(schedule: Schedule, today: string): string {
  if (schedule.frequency === 'weekly') {
    const delta = (schedule.weekday - isoWeekday(today) + 7) % 7;
    return shiftDay(today, delta);
  }
  if (schedule.frequency === 'monthly') {
    const thisMonth = dayInMonth(today, schedule.dayOfMonth);
    return thisMonth >= today ? thisMonth : dayInMonth(today, schedule.dayOfMonth, 1);
  }
  const p = parseDayKey(today)!;
  const thisYear = dayInMonth(today, schedule.dayOfMonth, schedule.month - p.month);
  return thisYear >= today ? thisYear : dayInMonth(today, schedule.dayOfMonth, schedule.month - p.month + 12);
}

/** The due date after the rule's current one (what "Toʻladim" and "Oʻtkazib yuborish" move it to). */
export function nextDueAfter(rule: Pick<RecurringRule, 'frequency' | 'nextDueOn' | 'dayOfMonth'>): string {
  if (rule.frequency === 'weekly') return shiftDay(rule.nextDueOn, 7);
  const day = rule.dayOfMonth ?? parseDayKey(rule.nextDueOn)?.day ?? 1;
  return dayInMonth(rule.nextDueOn, day, rule.frequency === 'monthly' ? 1 : 12);
}

export function scheduleOf(rule: Pick<RecurringRule, 'frequency' | 'weekday' | 'dayOfMonth' | 'month' | 'nextDueOn'>): Schedule {
  const p = parseDayKey(rule.nextDueOn);
  return {
    frequency: rule.frequency,
    weekday: rule.weekday ?? isoWeekday(rule.nextDueOn),
    dayOfMonth: rule.dayOfMonth ?? Math.min(p?.day ?? 1, 28),
    month: rule.month ?? p?.month ?? 1,
  };
}

// ── Rule form ──────────────────────────────────────────────────────────────

export interface RuleFormState {
  title: string;
  kind: CategoryKind;
  /** fixed amount, or "har safar har xil" (asked on every payment) */
  fixed: boolean;
  amount: string;
  accountId: number | null;
  categoryId: number | null;
  memberId: number | null;
  schedule: Schedule;
  remindDaysBefore: number;
  utilityServiceId: number | null;
}

export type RuleField = 'title' | 'amount' | 'category' | 'member' | 'day';
export type RuleErrorCode = 'required' | 'too_long' | 'kind_mismatch' | 'archived' | 'positive' | 'invalid' | 'too_precise' | 'too_large';
export type RuleErrors = Partial<Record<RuleField, RuleErrorCode>>;

export interface RuleContext {
  accounts: readonly Account[];
  categories: readonly Category[];
  baseCurrency: string;
  today: string;
}

export const TITLE_MAX = 80;

export function ruleCurrency(state: Pick<RuleFormState, 'accountId'>, ctx: RuleContext, original?: RecurringRule | null): string {
  return ctx.accounts.find((a) => a.id === state.accountId)?.currency ?? original?.currency ?? ctx.baseCurrency;
}

const amountCode = (e: AmountError): RuleErrorCode => (e === 'empty' ? 'required' : e === 'negative' ? 'invalid' : e);

export function validateRuleForm(state: RuleFormState, ctx: RuleContext, original: RecurringRule | null = null): { errors: RuleErrors; amount: bigint | null } {
  const errors: RuleErrors = {};
  const title = state.title.trim();
  if (!title) errors.title = 'required';
  else if (title.length > TITLE_MAX) errors.title = 'too_long';
  let amount: bigint | null = null;
  if (state.fixed) {
    const parsed = parseAmount(state.amount, ruleCurrency(state, ctx, original));
    if (!parsed.ok) errors.amount = amountCode(parsed.error);
    else if (parsed.minor <= 0n) errors.amount = 'positive';
    else amount = parsed.minor;
  }
  const category = ctx.categories.find((c) => c.id === state.categoryId);
  if (!category) errors.category = 'required';
  else if (category.kind !== state.kind) errors.category = 'kind_mismatch';
  else if (category.archived && category.id !== original?.categoryId) errors.category = 'archived';
  if (state.memberId === null) errors.member = 'required';
  // Monthly / yearly: a real day 1–28, never a silent default.
  const { frequency, dayOfMonth } = state.schedule;
  if (frequency !== 'weekly' && !(Number.isInteger(dayOfMonth) && dayOfMonth >= 1 && dayOfMonth <= 28)) errors.day = 'required';
  return { errors, amount };
}

function scheduleFields(schedule: Schedule): Pick<RecurringRuleInput, 'frequency' | 'weekday' | 'dayOfMonth' | 'month'> {
  return {
    frequency: schedule.frequency,
    weekday: schedule.frequency === 'weekly' ? schedule.weekday : null,
    dayOfMonth: schedule.frequency === 'weekly' ? null : schedule.dayOfMonth,
    month: schedule.frequency === 'yearly' ? schedule.month : null,
  };
}

/** The new rule; `nextDueOn` is the first date on or after today that fits the schedule. */
export function buildRuleCreateBody(state: RuleFormState, ctx: RuleContext): { errors: RuleErrors; body: RecurringRuleInput | null } {
  const { errors, amount } = validateRuleForm(state, ctx);
  if (Object.keys(errors).length > 0 || state.categoryId === null || state.memberId === null) return { errors, body: null };
  return {
    errors,
    body: {
      title: state.title.trim(),
      kind: state.kind,
      amountMinor: amount === null ? null : minorToNumber(amount),
      accountId: state.accountId,
      categoryId: state.categoryId,
      memberId: state.memberId,
      ...scheduleFields(state.schedule),
      nextDueOn: firstDueOn(state.schedule, ctx.today),
      remindDaysBefore: state.remindDaysBefore,
      utilityServiceId: state.kind === 'expense' ? state.utilityServiceId : null,
    },
  };
}

const sameSchedule = (a: Schedule, b: Schedule) => {
  if (a.frequency !== b.frequency) return false;
  if (a.frequency === 'weekly') return a.weekday === b.weekday;
  if (a.frequency === 'monthly') return a.dayOfMonth === b.dayOfMonth;
  return a.dayOfMonth === b.dayOfMonth && a.month === b.month;
};

/** Only what changed; a changed schedule also moves the next due date to its first fitting day. */
export function buildRulePatch(original: RecurringRule, state: RuleFormState, ctx: RuleContext): { errors: RuleErrors; body: RecurringRulePatch | null } {
  const { errors, amount } = validateRuleForm(state, ctx, original);
  if (Object.keys(errors).length > 0 || state.categoryId === null || state.memberId === null) return { errors, body: null };
  const body: RecurringRulePatch = {};
  const title = state.title.trim();
  if (title !== original.title) body.title = title;
  if (state.kind !== original.kind) body.kind = state.kind;
  const amountMinor = amount === null ? null : minorToNumber(amount);
  if (amountMinor !== original.amountMinor) body.amountMinor = amountMinor;
  if (state.accountId !== original.accountId) body.accountId = state.accountId;
  if (state.categoryId !== original.categoryId) body.categoryId = state.categoryId;
  if (state.memberId !== original.memberId) body.memberId = state.memberId;
  if (!sameSchedule(state.schedule, scheduleOf(original))) {
    Object.assign(body, scheduleFields(state.schedule), { nextDueOn: firstDueOn(state.schedule, ctx.today) });
  }
  if (state.remindDaysBefore !== original.remindDaysBefore) body.remindDaysBefore = state.remindDaysBefore;
  const service = state.kind === 'expense' ? state.utilityServiceId : null;
  if (service !== original.utilityServiceId) body.utilityServiceId = service;
  return { errors, body };
}

export function ruleStateFrom(rule: RecurringRule): RuleFormState {
  return {
    title: rule.title,
    kind: rule.kind,
    fixed: rule.amountMinor !== null,
    amount: rule.amountMinor !== null ? minorToInput(rule.amountMinor, rule.currency) : '',
    accountId: rule.accountId,
    categoryId: rule.categoryId,
    memberId: rule.memberId,
    schedule: scheduleOf(rule),
    remindDaysBefore: rule.remindDaysBefore,
    utilityServiceId: rule.utilityServiceId,
  };
}

// ── "Toʻladim" ─────────────────────────────────────────────────────────────

export interface PayDraft {
  amount: string;
  accountId: number | null;
}

export type PayErrors = Partial<Record<'amount' | 'account', RuleErrorCode>>;

/** Prefill: the fixed amount (still editable — a price may change) and the rule's account if active. */
export function payDraftFor(rule: RecurringRule, accounts: readonly Account[]): PayDraft {
  const account = accounts.find((a) => a.id === rule.accountId && !a.archived);
  return { amount: rule.amountMinor !== null ? minorToInput(rule.amountMinor, rule.currency) : '', accountId: account?.id ?? null };
}

/** Accounts a payment of this rule can use: active, in the rule's currency. */
export function payAccounts(rule: RecurringRule, accounts: readonly Account[]): Account[] {
  return accounts.filter((a) => !a.archived && a.currency === rule.currency);
}

export type RulePayBody = TransactionCreate & { recurringRuleId: number; recurringDueOn: string };

/**
 * The transaction for the due date the user is looking at (`dueOn`, sent as `recurringDueOn`): the
 * server records it once — a repeat for that date returns the same transaction (200), a date that was
 * skipped or changed meanwhile is a 409 — and moves the rule on. `clientId` guards the retry of an
 * identical request. A rule tied to an active utility service (`linkService`) links the payment to it,
 * for the month of the due date.
 */
export function buildRulePayBody(
  rule: RecurringRule,
  draft: PayDraft,
  clientId: string,
  dueOn: string = rule.nextDueOn,
  linkService = true,
): { errors: PayErrors; body: RulePayBody | null } {
  const errors: PayErrors = {};
  const parsed = parseAmount(draft.amount, rule.currency);
  if (!parsed.ok) errors.amount = amountCode(parsed.error);
  else if (parsed.minor <= 0n) errors.amount = 'positive';
  if (draft.accountId === null) errors.account = 'required';
  if (!parsed.ok || parsed.minor <= 0n || draft.accountId === null) return { errors, body: null };
  const body: RulePayBody = {
    type: rule.kind,
    amountMinor: minorToNumber(parsed.minor),
    accountId: draft.accountId,
    categoryId: rule.categoryId,
    memberId: rule.memberId,
    recurringRuleId: rule.id,
    recurringDueOn: dueOn,
    clientId,
  };
  if (rule.kind === 'expense' && rule.utilityServiceId !== null && linkService) {
    body.utilityServiceId = rule.utilityServiceId;
    body.utilityPeriod = dueOn.slice(0, 7);
  }
  return { errors, body };
}
