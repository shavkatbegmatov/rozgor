import type { Circle, GapCreate, GapDetail, GapPeriod, GapRound, GapUpdate } from '../../api/types';
import { parseAmount, minorToNumber } from '../../lib/amount';
import { parseDayKey } from '../../lib/dates';
import { NOTE_MAX, TITLE_MAX } from './model';

/**
 * Pure rules of the gap (navbatli jamgʻarma) screens. Rounds, their states and who may pay or
 * decide always come from the server (contract: Gap, GapRound, GapPayment); the client only checks
 * a form before sending it and moves households in the queue.
 */

export const QUEUE_MIN = 2;
export const QUEUE_MAX = 30;
export const REMIND_MAX = 14;
/** A weekly gap's reminder comes after the previous round's due date (contract: 0–6). */
export const REMIND_MAX_WEEKLY = 6;
/** The reminder choices of the form (contract: 0–14 days before the due date, weekly 0–6). */
export const REMIND_OPTIONS = [0, 1, 2, 3, 5, 7, 14] as const;
/** The choices a period allows. */
export const remindOptions = (period: GapPeriod): number[] =>
  REMIND_OPTIONS.filter((d) => d <= (period === 'weekly' ? REMIND_MAX_WEEKLY : REMIND_MAX));
/** Monthly gaps fall on the same day every month: at most the 28th (every month has it). */
export const MONTHLY_DAY_MAX = 28;

export interface GapFormState {
  title: string;
  householdId: number | null;
  currency: string;
  contribution: string;
  period: GapPeriod;
  startsOn: string;
  remindDaysBefore: number;
  note: string;
  /** The receiving order: queue[k-1] receives round k. */
  queue: number[];
}

export type GapFormError = 'title' | 'contribution' | 'startsOn' | 'day' | 'queue' | 'note' | 'household';
export type GapErrors = Partial<Record<GapFormError, true>>;

/** The day of the month of a date key (0 when it is not a date). */
export const dayOf = (key: string) => parseDayKey(key)?.day ?? 0;

/** A new gap, or the reasons it cannot be sent yet. */
export function buildGapCreate(state: GapFormState): { body: GapCreate | null; errors: GapErrors } {
  const errors: GapErrors = {};
  const title = state.title.trim();
  if (!title || title.length > TITLE_MAX) errors.title = true;
  const parsed = parseAmount(state.contribution, state.currency);
  const amount = parsed.ok && parsed.minor >= 1n ? parsed.minor : null;
  if (amount === null) errors.contribution = true;
  if (!parseDayKey(state.startsOn)) errors.startsOn = true;
  else if (state.period === 'monthly' && dayOf(state.startsOn) > MONTHLY_DAY_MAX) errors.day = true;
  const unique = new Set(state.queue);
  if (state.queue.length < QUEUE_MIN || state.queue.length > QUEUE_MAX || unique.size !== state.queue.length) errors.queue = true;
  if (state.note.length > NOTE_MAX) errors.note = true;
  if (state.householdId === null) errors.household = true;
  if (Object.keys(errors).length > 0 || amount === null || state.householdId === null) return { body: null, errors };
  const body: GapCreate = {
    title,
    householdId: state.householdId,
    currency: state.currency,
    contributionMinor: minorToNumber(amount),
    period: state.period,
    startsOn: state.startsOn,
    remindDaysBefore: Math.max(0, Math.min(state.period === 'weekly' ? REMIND_MAX_WEEKLY : REMIND_MAX, state.remindDaysBefore)),
    queue: [...state.queue],
  };
  if (state.note.trim()) body.note = state.note.trim();
  return { body, errors };
}

/** The first due date offered: today, or the 1st of next month when today is past the 28th. */
export function defaultStart(today: string): string {
  const p = parseDayKey(today);
  if (!p || p.day <= MONTHLY_DAY_MAX) return today;
  return new Date(Date.UTC(p.year, p.month, 1)).toISOString().slice(0, 10);
}

/** The current receiving order of a gap. */
export const queueOf = (gap: Pick<GapDetail, 'rounds'>): number[] => gap.rounds.map((r) => r.recipientHouseholdId);

/** Positions (0-based) whose recipient may still change (contract: GapRound.locked). */
export const movable = (gap: Pick<GapDetail, 'rounds'>): boolean[] => gap.rounds.map((r) => !r.locked);

/**
 * Moves the household at `index` one place up (−1) or down (+1), past locked places only to the
 * nearest movable one: a locked round keeps its recipient. Returns the queue unchanged when there
 * is nowhere to go.
 */
export function moveInQueue(queue: readonly number[], free: readonly boolean[], index: number, dir: -1 | 1): number[] {
  if (!free[index]) return [...queue];
  let j = index + dir;
  while (j >= 0 && j < queue.length && !free[j]) j += dir;
  if (j < 0 || j >= queue.length) return [...queue];
  const next = [...queue];
  [next[index], next[j]] = [next[j]!, next[index]!];
  return next;
}

/** Can the household at `index` move in that direction at all? */
export function canMove(free: readonly boolean[], index: number, dir: -1 | 1): boolean {
  if (!free[index]) return false;
  for (let j = index + dir; j >= 0 && j < free.length; j += dir) if (free[j]) return true;
  return false;
}

/** Only what changed for updateGap's `queue`; null when the order is the same. */
export function queuePatch(gap: Pick<GapDetail, 'rounds'>, next: readonly number[]): GapUpdate | null {
  const now = queueOf(gap);
  return now.length === next.length && now.every((id, i) => id === next[i]) ? null : { queue: [...next] };
}

/** Edit the queue, close and reopen: the household that opened the gap, or the circle admin. */
export const canManageGap = (circle: Pick<Circle, 'iAmAdmin' | 'households'>, gap: Pick<GapDetail, 'createdByHouseholdId'>) =>
  circle.iAmAdmin || circle.households.some((h) => h.isMine && h.active && h.householdId === gap.createdByHouseholdId);

/**
 * Closing is possible when every round is fully paid, or nothing (not rejected) was paid yet — a
 * cancellation. In between the server refuses (409 `unfinished`): what the early recipients still
 * owe must not disappear.
 */
export const canClose = (gap: Pick<GapDetail, 'finished' | 'rounds'>) =>
  gap.finished || gap.rounds.every((r) => r.payments.every((p) => p.status === 'none' || p.status === 'rejected'));

/** The round shown first: the server's current round, else the last overdue one, else the last. */
export function focusRound(gap: Pick<GapDetail, 'rounds' | 'currentRound'>): GapRound | null {
  if (gap.currentRound !== null) return gap.rounds.find((r) => r.round === gap.currentRound) ?? null;
  return [...gap.rounds].reverse().find((r) => r.state === 'overdue') ?? gap.rounds.at(-1) ?? null;
}
