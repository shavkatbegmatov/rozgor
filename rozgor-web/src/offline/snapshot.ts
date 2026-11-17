/**
 * The minimal local copy that lets the entry form work without a connection, one per household:
 * who is signed in, the household and the user's role in it, and the names of accounts and
 * categories. Deliberately no balances and no transactions (CLAUDE.md: financial data is not kept
 * offline) — `toSnapshot` copies named fields only, so a new field on Account can never slip in.
 *
 * Also the "session marker": the id of the user last known to be signed in on this device. The
 * offline app opens only for that user, and only while their session is not known to be gone.
 */
import type { Account, Category, Household, Locale, Role, User } from '../api/types';
import { STORAGE_KEYS, storageGet, storageRemove, storageSet } from '../lib/storage';

export const SNAPSHOT_KEY = 'rozgor.offline';
export const SESSION_MARKER_KEY = 'rozgor.session';

export type SnapAccount = Pick<Account, 'id' | 'name' | 'type' | 'currency' | 'ownerMemberId' | 'archived'>;
export type SnapCategory = Pick<Category, 'id' | 'name' | 'kind' | 'parentId' | 'icon' | 'archived' | 'sortOrder'>;

export interface OfflineSnapshot {
  v: 1;
  userId: number;
  firstName: string;
  locale: Locale;
  householdId: number;
  householdName: string;
  role: Role;
  memberId: number;
  baseCurrency: string;
  timezone: string;
  accounts: SnapAccount[];
  categories: SnapCategory[];
}

interface Store {
  v: 2;
  userId: number;
  byHousehold: Record<string, OfflineSnapshot>;
}

export function toSnapshot(user: User, household: Household, accounts: readonly Account[], categories: readonly Category[]): OfflineSnapshot {
  return {
    v: 1,
    userId: user.id,
    firstName: user.firstName,
    locale: user.locale,
    householdId: household.id,
    householdName: household.name,
    role: household.myRole,
    memberId: household.myMemberId,
    baseCurrency: household.baseCurrency,
    timezone: household.timezone,
    accounts: accounts.map((a) => ({ id: a.id, name: a.name, type: a.type, currency: a.currency, ownerMemberId: a.ownerMemberId, archived: a.archived })),
    categories: categories.map((c) => ({ id: c.id, name: c.name, kind: c.kind, parentId: c.parentId, icon: c.icon, archived: c.archived, sortOrder: c.sortOrder })),
  };
}

function readStore(): Store | null {
  const raw = storageGet('local', SNAPSHOT_KEY);
  if (!raw) return null;
  try {
    const value = JSON.parse(raw) as Store;
    return value && value.v === 2 && value.byHousehold && typeof value.userId === 'number' ? value : null;
  } catch {
    return null;
  }
}

function writeStore(store: Store | null) {
  if (!store || Object.keys(store.byHousehold).length === 0) storageRemove('local', SNAPSHOT_KEY);
  else {
    const raw = JSON.stringify(store);
    if (storageGet('local', SNAPSHOT_KEY) !== raw) storageSet('local', SNAPSHOT_KEY, raw);
  }
}

export function saveSnapshot(snapshot: OfflineSnapshot): void {
  const store = readStore();
  const base: Store = store && store.userId === snapshot.userId ? store : { v: 2, userId: snapshot.userId, byHousehold: {} };
  writeStore({ ...base, byHousehold: { ...base.byHousehold, [snapshot.householdId]: snapshot } });
}

/** The snapshot of one household; without an id, of the household selected on this device. */
export function readSnapshot(householdId?: number): OfflineSnapshot | null {
  const store = readStore();
  if (!store) return null;
  const id = householdId ?? Number(storageGet('local', STORAGE_KEYS.householdId));
  const byId = store.byHousehold[String(id)];
  if (byId) return byId;
  if (householdId !== undefined) return null;
  // Nothing selected yet: the only one there is.
  const all = Object.values(store.byHousehold);
  return all.length === 1 ? all[0]! : null;
}

export function snapshotUserId(): number | null {
  return readStore()?.userId ?? null;
}

/** The language of the user last signed in on this device (any of their snapshots), if kept. */
export function snapshotLocale(): Locale | null {
  const store = readStore();
  return (store && Object.values(store.byHousehold)[0]?.locale) ?? null;
}

/** A household left, or the role there changed: its snapshot goes. */
export function dropSnapshot(householdId: number): void {
  const store = readStore();
  if (!store || !store.byHousehold[String(householdId)]) return;
  const byHousehold = { ...store.byHousehold };
  delete byHousehold[String(householdId)];
  writeStore({ ...store, byHousehold });
}

/** Keeps only the households the user is still in. */
export function pruneSnapshots(householdIds: readonly number[]): void {
  const store = readStore();
  if (!store) return;
  const keep = new Set(householdIds.map(String));
  const byHousehold = Object.fromEntries(Object.entries(store.byHousehold).filter(([k]) => keep.has(k)));
  if (Object.keys(byHousehold).length !== Object.keys(store.byHousehold).length) writeStore({ ...store, byHousehold });
}

export function wipeSnapshot(): void {
  storageRemove('local', SNAPSHOT_KEY);
}

export function setSessionMarker(userId: number): void {
  if (storageGet('local', SESSION_MARKER_KEY) !== String(userId)) storageSet('local', SESSION_MARKER_KEY, String(userId));
}

export function sessionMarker(): number | null {
  const raw = storageGet('local', SESSION_MARKER_KEY);
  const id = raw ? Number(raw) : NaN;
  return Number.isSafeInteger(id) ? id : null;
}

export function clearSessionMarker(): void {
  storageRemove('local', SESSION_MARKER_KEY);
}
