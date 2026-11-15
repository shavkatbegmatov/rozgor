import { useSyncExternalStore } from 'react';

/**
 * The service-worker update state the UI shows (OfflineBar). Kept apart from the registration code
 * (swRegister.ts), which is loaded only after the first paint.
 *   waiting — a new version is installed and waits for "Yangilash"
 *   reload  — a new version took over in another tab: this one must reload
 */
export type UpdateState = 'none' | 'waiting' | 'reload';

let state: UpdateState = 'none';
let apply: (() => void) | null = null;
const listeners = new Set<() => void>();

export function setUpdateState(next: UpdateState, onApply: (() => void) | null): void {
  state = next;
  apply = onApply;
  listeners.forEach((l) => l());
}

/** "Yangilash" / "Qayta yuklash". */
export function applyUpdate(): void {
  apply?.();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useUpdateState(): UpdateState {
  return useSyncExternalStore(
    subscribe,
    () => state,
    () => 'none',
  );
}
