import { useSyncExternalStore } from 'react';
import { deviceOnline, isServerDown, subscribeServer } from './server';

/**
 *   offline — the device has no connection (`navigator.onLine` and its events)
 *   server  — it has one, but the server does not answer (server.ts); with a bad connection that
 *             looks the same from here, so the texts for it name both causes
 */
export type Connection = 'online' | 'offline' | 'server';

export function connection(): Connection {
  if (!deviceOnline()) return 'offline';
  return isServerDown() ? 'server' : 'online';
}

/** The server can be reached, as far as is known; callers still handle a request that fails. */
export function isOnline(): boolean {
  return connection() === 'online';
}

export function subscribeConnection(listener: () => void) {
  window.addEventListener('online', listener);
  window.addEventListener('offline', listener);
  const unsubscribe = subscribeServer(listener);
  return () => {
    window.removeEventListener('online', listener);
    window.removeEventListener('offline', listener);
    unsubscribe();
  };
}

export function useConnection(): Connection {
  return useSyncExternalStore(subscribeConnection, connection, () => 'online');
}

export function useOnline(): boolean {
  return useConnection() === 'online';
}
