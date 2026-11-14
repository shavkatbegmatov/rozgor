import { useCallback, useSyncExternalStore } from 'react';
import type { Household } from '../../api/types';
import { STORAGE_KEYS, storageGet, storageSet } from '../../lib/storage';

/**
 * The selected household id, persisted in localStorage (best-effort) and shared across screens.
 * A tiny external store instead of a state library: works without storage, too.
 */
let memoryValue: number | null = readStored();
const listeners = new Set<() => void>();

function readStored(): number | null {
  const raw = storageGet('local', STORAGE_KEYS.householdId);
  const id = raw ? Number(raw) : NaN;
  return Number.isSafeInteger(id) && id > 0 ? id : null;
}

export function setSelectedHouseholdId(id: number): void {
  memoryValue = id;
  storageSet('local', STORAGE_KEYS.householdId, String(id));
  listeners.forEach((l) => l());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** Pick the stored household if the user is still a member, otherwise the first one. */
export function resolveSelected(households: readonly Household[], storedId: number | null): Household | null {
  return households.find((h) => h.id === storedId) ?? households[0] ?? null;
}

export function useSelectedHousehold(households: readonly Household[]) {
  const storedId = useSyncExternalStore(subscribe, () => memoryValue);
  const selected = resolveSelected(households, storedId);
  const select = useCallback((id: number) => setSelectedHouseholdId(id), []);
  return { selected, select };
}
