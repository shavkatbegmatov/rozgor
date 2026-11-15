import type { Account, Goal, GoalCreate, GoalUpdate, AccountType } from '../../api/types';
import { minorToNumber, parseAmount } from '../../lib/amount';
import { parseDayKey } from '../../lib/dates';
import { toMinor } from '../../lib/money';

/**
 * Savings goals. The server computes saved (the linked account's balance, never below 0), the
 * floored percent, `achieved` and the monthly amount needed to make the date; this file only words
 * where a goal stands and builds the form's request bodies.
 */
export type GoalStatus =
  | { kind: 'achieved' }
  /** A date ahead: how much per month (server's figure). */
  | { kind: 'onTrack'; monthly: bigint; missing: bigint; dueOn: string }
  /** The date has passed and money is still missing. */
  | { kind: 'overdue'; missing: bigint; dueOn: string }
  | { kind: 'noDate'; missing: bigint };

export function goalMissing(goal: Pick<Goal, 'targetMinor' | 'savedMinor'>): bigint {
  const missing = (toMinor(goal.targetMinor) ?? 0n) - (toMinor(goal.savedMinor) ?? 0n);
  return missing > 0n ? missing : 0n;
}

export function goalStatus(goal: Goal, today: string): GoalStatus {
  const missing = goalMissing(goal);
  if (goal.achieved || missing === 0n) return { kind: 'achieved' };
  if (!goal.targetOn) return { kind: 'noDate', missing };
  if (goal.targetOn < today) return { kind: 'overdue', missing, dueOn: goal.targetOn };
  return { kind: 'onTrack', monthly: toMinor(goal.monthlyNeededMinor ?? missing) ?? missing, missing, dueOn: goal.targetOn };
}

/** Active goals first by what is still needed: unfinished (soonest date first, undated last), then achieved. */
export function sortGoals(goals: readonly Goal[]): Goal[] {
  const rank = (g: Goal) => (g.achieved ? 2 : g.targetOn ? 0 : 1);
  return [...goals].sort((a, b) => rank(a) - rank(b) || (a.targetOn ?? '').localeCompare(b.targetOn ?? '') || a.id - b.id);
}

/** Accounts that already carry an active goal (one active goal per account; contract: 409 conflict). */
export function accountsWithGoal(goals: readonly Goal[], except?: number): Set<number> {
  return new Set(goals.filter((g) => !g.archived && g.id !== except).map((g) => g.accountId));
}

// ── Form ───────────────────────────────────────────────────────────────────

export const GOAL_TITLE_MAX = 80;
export const ACCOUNT_NAME_MAX = 60;
export const GOAL_ICONS = ['car', 'home', 'party', 'education', 'plane', 'gift', 'health', 'baby', 'phone', 'sport', 'book', 'coins'] as const;

export interface GoalFormState {
  title: string;
  icon: string;
  target: string;
  /** YYYY-MM-DD or empty. */
  targetOn: string;
  memberId: number | null;
  accountMode: 'existing' | 'new';
  accountId: number | null;
  newName: string;
  newType: AccountType;
  newCurrency: string;
}

export type GoalField = 'title' | 'target' | 'targetOn' | 'account' | 'newName';
export type GoalErrors = Partial<Record<GoalField, string>>;

/** The currency the target is typed in: the picked account's, or the new account's. */
export function goalCurrency(state: GoalFormState, accounts: readonly Account[], fallback: string): string {
  if (state.accountMode === 'new') return state.newCurrency || fallback;
  return accounts.find((a) => a.id === state.accountId)?.currency ?? fallback;
}

function common(state: GoalFormState, currency: string): { errors: GoalErrors; target: number | null } {
  const errors: GoalErrors = {};
  const title = state.title.trim();
  if (!title) errors.title = 'required';
  else if (title.length > GOAL_TITLE_MAX) errors.title = 'too_long';
  const parsed = parseAmount(state.target, currency);
  const target = parsed.ok && parsed.minor > 0n ? minorToNumber(parsed.minor) : null;
  if (target === null) errors.target = parsed.ok ? 'positive' : parsed.error;
  if (state.targetOn && !parseDayKey(state.targetOn)) errors.targetOn = 'invalid';
  return { errors, target };
}

export function buildGoalCreate(state: GoalFormState, accounts: readonly Account[], baseCurrency: string): { body: GoalCreate | null; errors: GoalErrors } {
  const currency = goalCurrency(state, accounts, baseCurrency);
  const { errors, target } = common(state, currency);
  let account: Pick<GoalCreate, 'accountId' | 'newAccount'> = {};
  if (state.accountMode === 'existing') {
    if (state.accountId === null) errors.account = 'required';
    else account = { accountId: state.accountId };
  } else {
    const name = state.newName.trim();
    if (!name || name.length > ACCOUNT_NAME_MAX) errors.newName = 'required';
    else account = { newAccount: { name, type: state.newType, currency, ownerMemberId: state.memberId } };
  }
  if (Object.keys(errors).length > 0 || target === null) return { body: null, errors };
  return {
    body: {
      title: state.title.trim(),
      icon: state.icon,
      targetMinor: target,
      ...account,
      memberId: state.memberId,
      ...(state.targetOn ? { targetOn: state.targetOn } : {}),
    },
    errors,
  };
}

/** Only what changed; an empty object means "nothing to save". */
export function buildGoalPatch(original: Goal, state: GoalFormState, accounts: readonly Account[]): { body: GoalUpdate | null; errors: GoalErrors } {
  const { errors, target } = common(state, original.currency);
  if (state.accountId === null) errors.account = 'required';
  if (Object.keys(errors).length > 0 || target === null) return { body: null, errors };
  const body: GoalUpdate = {};
  if (state.title.trim() !== original.title) body.title = state.title.trim();
  if (state.icon !== original.icon) body.icon = state.icon;
  if (target !== original.targetMinor) body.targetMinor = target;
  if ((state.targetOn || null) !== original.targetOn) body.targetOn = state.targetOn || null;
  if (state.memberId !== original.memberId) body.memberId = state.memberId;
  if (state.accountId !== original.accountId && accounts.some((a) => a.id === state.accountId)) body.accountId = state.accountId!;
  return { body, errors };
}
