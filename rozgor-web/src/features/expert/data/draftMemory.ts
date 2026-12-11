/**
 * The unsaved draft survives leaving the workbench by the browser's Back button (which the app
 * cannot hold up) and coming back: it is kept in memory, per user and household, with its period.
 * Memory only — never storage: a draft holds financial data, and a reload or a new tab starts clean
 * (the `beforeunload` prompt warns first).
 */
import { draftReducer, type DraftAction, type DraftState } from '../model/draft';
import type { Period } from '../model/period';
import type { RowKey } from '../model/types';
import type { ToastTone } from '../ui/useToast';
import { clearDrafts, forgetOnLogout } from './logout';

interface Kept {
  period: Period;
  state: DraftState;
}

const kept = new Map<string, Kept>();
const keyOf = (userId: number, hid: number) => `${userId}:${hid}`;

export function keepDraft(userId: number, hid: number, period: Period, state: DraftState): void {
  if (state.entries.size > 0) kept.set(keyOf(userId, hid), { period, state });
  else kept.delete(keyOf(userId, hid));
}

/** The kept draft, removed from memory (the screen owns it from now on). */
export function takeDraft(userId: number, hid: number): Kept | null {
  const key = keyOf(userId, hid);
  const found = kept.get(key) ?? null;
  kept.delete(key);
  return found;
}

export function dropDraft(userId: number, hid: number): void {
  kept.delete(keyOf(userId, hid));
}

/**
 * A save outlives the screen that started it (Back while the batch is on its way): its result must
 * still reach the draft, wherever the draft is by then — the workbench open again (its owner), or
 * memory. Otherwise the kept draft would offer rows already written as unsaved.
 */
export type DraftOwner = (action: DraftAction, note?: { text: string; tone: ToastTone }) => void;
const owners = new Map<string, DraftOwner>();

/** The open workbench takes the draft's results; the returned function lets go. */
export function ownDraft(userId: number, hid: number, owner: DraftOwner): () => void {
  const key = keyOf(userId, hid);
  owners.set(key, owner);
  return () => {
    if (owners.get(key) === owner) owners.delete(key);
  };
}

/** Applies a save's result to the draft: through its owner if the workbench is open, else in memory. */
export function settleDraft(userId: number, hid: number, action: DraftAction, note?: { text: string; tone: ToastTone }): void {
  const owner = owners.get(keyOf(userId, hid));
  if (owner) return owner(action, note);
  const found = kept.get(keyOf(userId, hid));
  if (found) keepDraft(userId, hid, found.period, draftReducer(found.state, action));
}

const saving = new Map<string, Promise<unknown>>();

/** A save on its way: a workbench opened meanwhile waits for it before letting the draft change. */
export function trackSave(userId: number, hid: number, pending: Promise<unknown>): void {
  const key = keyOf(userId, hid);
  saving.set(key, pending);
  const done = () => {
    if (saving.get(key) === pending) saving.delete(key);
  };
  pending.then(done, done);
}

export function saveInFlight(userId: number, hid: number): Promise<unknown> | null {
  return saving.get(keyOf(userId, hid)) ?? null;
}

/**
 * What the tools remember while the app is open, per user and household (memory only, like the
 * draft): duplicate groups called "dublikat emas", recurring series called "bu emas", and
 * reconciliation checkpoints — the bank's balance after a row, per account.
 */
export interface ToolMemory {
  dismissed: ReadonlySet<string>;
  recurDismissed: ReadonlySet<string>;
  checkpoints: ReadonlyMap<number, ReadonlyMap<RowKey, bigint>>;
}

const EMPTY_TOOLS: ToolMemory = { dismissed: new Set(), recurDismissed: new Set(), checkpoints: new Map() };
const tools = new Map<string, ToolMemory>();

export function readTools(userId: number, hid: number): ToolMemory {
  return tools.get(keyOf(userId, hid)) ?? EMPTY_TOOLS;
}

export function writeTools(userId: number, hid: number, memory: ToolMemory): void {
  tools.set(keyOf(userId, hid), memory);
}

// Logout empties all of it. The logout mutation lives in the initial bundle and must not pull the
// draft model in, so it reaches this module only through the registry in ./logout.
forgetOnLogout(() => {
  kept.clear();
  tools.clear();
  owners.clear();
});

export { clearDrafts };
