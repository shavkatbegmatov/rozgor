import { useSyncExternalStore } from 'react';

/**
 * Whether the offline entry form is open. While it is, the app started offline does not switch to
 * the signed-in app under the user's fingers when the connection comes back (App.tsx).
 */
let editing = false;
const listeners = new Set<() => void>();

export function setOfflineEditing(value: boolean): void {
  if (editing === value) return;
  editing = value;
  listeners.forEach((l) => l());
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export function useOfflineEditing(): boolean {
  return useSyncExternalStore(
    subscribe,
    () => editing,
    () => false,
  );
}
