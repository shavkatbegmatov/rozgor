/**
 * Pocket money (choʻntak puli): which accounts may give and receive it, where a rule stands today,
 * and the rule form's request bodies — pure functions, unit-tested without rendering. They mirror
 * createPocketMoneyRule / updatePocketMoneyRule in the contract.
 */
import type { Account, Member, PocketFrequency, PocketMoneyRule, PocketMoneyRuleInput, PocketMoneyRulePatch } from '../../api/types';
import { minorToInput, minorToNumber, parseAmount, type AmountError } from '../../lib/amount';
import { parseDayKey } from '../../lib/dates';
import { daysBetween } from '../utilities/due';
import { firstDueOn, isoWeekday, nextDueAfter, type Schedule } from '../utilities/recurring';

/** A child member's active account: where pocket money goes. */
export interface ChildWallet {
  account: Account;
  child: Member;
}

const childIds = (members: readonly Member[]) => new Set(members.filter((m) => m.role === 'child').map((m) => m.id));

/** Active accounts owned by a member with the role `child` (contract: `toAccountId`). */
export function childWallets(accounts: readonly Account[], members: readonly Member[]): ChildWallet[] {
  const byId = new Map(members.filter((m) => m.role === 'child').map((m) => [m.id, m]));
  const out: ChildWallet[] = [];
  for (const account of accounts) {
    const child = account.ownerMemberId === null ? undefined : byId.get(account.ownerMemberId);
    if (child && !account.archived) out.push({ account, child });
  }
  return out;
}

/**
 * Accounts pocket money may come from: active, the household's or a grown-up's (never a child's
 * wallet), in `currency` when one is given (both accounts are in one currency).
 */
export function sourceAccounts(accounts: readonly Account[], members: readonly Member[], currency: string | null): Account[] {
  const children = childIds(members);
  return accounts.filter((a) => !a.archived && (a.ownerMemberId === null || !children.has(a.ownerMemberId)) && (currency === null || a.currency === currency));
}

export function pocketSchedule(rule: Pick<PocketMoneyRule, 'frequency' | 'weekday' | 'dayOfMonth' | 'nextDueOn'>): Schedule {
  return {
    frequency: rule.frequency,
    weekday: rule.weekday ?? isoWeekday(rule.nextDueOn),
    dayOfMonth: rule.dayOfMonth ?? Math.min(parseDayKey(rule.nextDueOn)?.day ?? 1, 28),
    month: 1,
  };
}

/** The due date after the rule's current one (what "Oʻtkazish" and "Oʻtkazib yuborish" move it to). */
export function pocketNextAfter(rule: Pick<PocketMoneyRule, 'frequency' | 'nextDueOn' | 'dayOfMonth'>): string {
  return nextDueAfter(rule);
}

/**
 * Where a rule stands: archived, paused, ended (past its end date), no longer a child's wallet (it
 * cannot be paid), due (the date has come — pay or skip it), or upcoming.
 */
export type PocketState = 'archived' | 'paused' | 'ended' | 'no_child' | 'due' | 'upcoming';

export function pocketState(rule: PocketMoneyRule, today: string): PocketState {
  if (rule.archived) return 'archived';
  if (rule.paused) return 'paused';
  if (rule.ended) return 'ended';
  if (rule.childMemberId === null) return 'no_child';
  return daysBetween(today, rule.nextDueOn) <= 0 ? 'due' : 'upcoming';
}

const ORDER: Record<PocketState, number> = { due: 0, upcoming: 1, no_child: 2, paused: 3, ended: 4, archived: 5 };

/** Due first, then by next due date; paused and ended after the running ones, archived last. */
export function sortPocketRules(rules: readonly PocketMoneyRule[], today: string): PocketMoneyRule[] {
  return [...rules].sort((a, b) => ORDER[pocketState(a, today)] - ORDER[pocketState(b, today)] || (a.nextDueOn < b.nextDueOn ? -1 : a.nextDueOn > b.nextDueOn ? 1 : a.id - b.id));
}

// ── Rule form ──────────────────────────────────────────────────────────────

export const NOTE_MAX = 300;

export interface PocketFormState {
  toAccountId: number | null;
  accountId: number | null;
  amount: string;
  frequency: PocketFrequency;
  /** weekly: 1 = Monday … 7 = Sunday */
  weekday: number;
  /** monthly: 1–28 (null until picked) */
  dayOfMonth: number | null;
  startsOn: string;
  /** '' = no end */
  endsOn: string;
  note: string;
}

export type PocketField = 'wallet' | 'source' | 'amount' | 'day' | 'startsOn' | 'endsOn' | 'note';
export type PocketErrorCode = 'required' | 'invalid' | 'too_precise' | 'too_large' | 'positive' | 'ends_before' | 'too_long';
export type PocketErrors = Partial<Record<PocketField, PocketErrorCode>>;

const amountCode = (e: AmountError): PocketErrorCode => (e === 'empty' ? 'required' : e === 'negative' ? 'invalid' : e);

export function formSchedule(state: Pick<PocketFormState, 'frequency' | 'weekday' | 'dayOfMonth'>): Schedule {
  return { frequency: state.frequency, weekday: state.weekday, dayOfMonth: state.dayOfMonth ?? 1, month: 1 };
}

/**
 * The first due date the rule would get: the first date of the schedule on or after its start and
 * today (past periods are never asked for). null when that is after the end date.
 */
export function pocketFirstDue(state: Pick<PocketFormState, 'frequency' | 'weekday' | 'dayOfMonth' | 'startsOn' | 'endsOn'>, today: string): string | null {
  const from = parseDayKey(state.startsOn) && state.startsOn > today ? state.startsOn : today;
  const first = firstDueOn(formSchedule(state), from);
  return state.endsOn && first > state.endsOn ? null : first;
}

export function validatePocket(state: PocketFormState, currency: string): { errors: PocketErrors; amount: bigint | null } {
  const errors: PocketErrors = {};
  if (state.toAccountId === null) errors.wallet = 'required';
  if (state.accountId === null) errors.source = 'required';
  let amount: bigint | null = null;
  const parsed = parseAmount(state.amount, currency);
  if (!parsed.ok) errors.amount = amountCode(parsed.error);
  else if (parsed.minor <= 0n) errors.amount = 'positive';
  else amount = parsed.minor;
  if (state.frequency === 'monthly' && !(state.dayOfMonth !== null && Number.isInteger(state.dayOfMonth) && state.dayOfMonth >= 1 && state.dayOfMonth <= 28)) errors.day = 'required';
  if (!parseDayKey(state.startsOn)) errors.startsOn = 'invalid';
  if (state.endsOn) {
    if (!parseDayKey(state.endsOn)) errors.endsOn = 'invalid';
    else if (parseDayKey(state.startsOn) && state.endsOn < state.startsOn) errors.endsOn = 'ends_before';
  }
  if (state.note.trim().length > NOTE_MAX) errors.note = 'too_long';
  return { errors, amount };
}

/** Only the field the frequency uses is sent (the server drops the other one anyway). */
function scheduleFields(state: Pick<PocketFormState, 'frequency' | 'weekday' | 'dayOfMonth'>): Pick<PocketMoneyRuleInput, 'frequency' | 'weekday' | 'dayOfMonth'> {
  return state.frequency === 'weekly' ? { frequency: 'weekly', weekday: state.weekday } : { frequency: 'monthly', dayOfMonth: state.dayOfMonth ?? 1 };
}

export function buildPocketCreate(state: PocketFormState, currency: string): { errors: PocketErrors; body: PocketMoneyRuleInput | null } {
  const { errors, amount } = validatePocket(state, currency);
  if (Object.keys(errors).length > 0 || amount === null || state.accountId === null || state.toAccountId === null) return { errors, body: null };
  const body: PocketMoneyRuleInput = {
    accountId: state.accountId,
    toAccountId: state.toAccountId,
    amountMinor: minorToNumber(amount),
    ...scheduleFields(state),
    startsOn: state.startsOn,
    note: state.note.trim(),
  };
  if (state.endsOn) body.endsOn = state.endsOn;
  return { errors, body };
}

const sameSchedule = (a: Schedule, b: Schedule) => a.frequency === b.frequency && (a.frequency === 'weekly' ? a.weekday === b.weekday : a.dayOfMonth === b.dayOfMonth);

/** Only what changed (the server moves the next due date when the schedule changes). */
export function buildPocketPatch(original: PocketMoneyRule, state: PocketFormState): { errors: PocketErrors; body: PocketMoneyRulePatch | null } {
  const { errors, amount } = validatePocket(state, original.currency);
  if (Object.keys(errors).length > 0 || amount === null || state.accountId === null || state.toAccountId === null) return { errors, body: null };
  const body: PocketMoneyRulePatch = {};
  if (state.accountId !== original.accountId) body.accountId = state.accountId;
  if (state.toAccountId !== original.toAccountId) body.toAccountId = state.toAccountId;
  const amountMinor = minorToNumber(amount);
  if (amountMinor !== original.amountMinor) body.amountMinor = amountMinor;
  if (!sameSchedule(formSchedule(state), pocketSchedule(original))) Object.assign(body, scheduleFields(state));
  if (state.startsOn !== original.startsOn) body.startsOn = state.startsOn;
  const endsOn = state.endsOn || null;
  if (endsOn !== original.endsOn) body.endsOn = endsOn;
  const note = state.note.trim();
  if (note !== original.note) body.note = note;
  return { errors, body };
}

export function pocketFormFrom(rule: PocketMoneyRule): PocketFormState {
  const schedule = pocketSchedule(rule);
  return {
    toAccountId: rule.toAccountId,
    accountId: rule.accountId,
    amount: minorToInput(rule.amountMinor, rule.currency),
    frequency: rule.frequency,
    weekday: schedule.weekday,
    dayOfMonth: rule.frequency === 'monthly' ? schedule.dayOfMonth : null,
    startsOn: rule.startsOn,
    endsOn: rule.endsOn ?? '',
    note: rule.note,
  };
}
