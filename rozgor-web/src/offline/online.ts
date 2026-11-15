import { useSyncExternalStore } from 'react';

/**
 * Connection state from the browser (`navigator.onLine` and its events). "Online" can still mean a
 * connection that does not reach the server; callers treat a network failure the same way.
 */
export function isOnline(): boolean {
  return typeof navigator === 'undefined' || navigator.onLine !== false;
}

function subscribe(listener: () => void) {
  window.addEventListener('online', listener);
  window.addEventListener('offline', listener);
  return () => {
    window.removeEventListener('online', listener);
    window.removeEventListener('offline', listener);
  };
}

export function useOnline(): boolean {
  return useSyncExternalStore(subscribe, isOnline, () => true);
}
