import { readOutbox, wipeOutbox } from './outbox';
import { clearSessionMarker, wipeSnapshot } from './snapshot';

/** The service worker's caches are named `rozgor-shell-<version>` (src/sw/logic.ts). */
export const SHELL_CACHE_PREFIX = 'rozgor-shell-';

/**
 * Logout: the user's data on this device goes — the outbox (only after the user confirmed losing
 * what was not sent, see settings), the snapshot and the session marker. The app-shell cache stays:
 * it holds no user data, and the next offline start needs it.
 */
export function wipeOfflineData(options: { keepOutbox?: boolean } = {}): void {
  if (!options.keepOutbox) wipeOutbox();
  wipeSnapshot();
  clearSessionMarker();
}

/** Items of `userId` not yet on the server (queued or failed). */
export function unsentCount(userId?: number): number {
  const data = readOutbox();
  return userId === undefined || data.userId === userId ? data.items.length : 0;
}

/** Items left on this device by another user than `userId` (an expired session, then a new sign-in). */
export function foreignUnsentCount(userId: number): number {
  const data = readOutbox();
  return data.items.length > 0 && data.userId !== userId ? data.items.length : 0;
}
