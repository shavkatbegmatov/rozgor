/**
 * Sends the outbox, one item at a time and in order, each with its own `clientId` — a replay that is
 * interrupted and run again (another tab, a lost answer, a timeout) still writes every transaction
 * once: the server answers a known key with the transaction it already has.
 *
 *   2xx                 → removed from the outbox
 *   401                 → the outbox pauses and the session gate asks the user to sign in again
 *   network, timeout, 5xx, 429 → stays queued; the round stops and is tried again later
 *   409 conflict        → this key was already saved with other values: kept, marked so (the
 *                         screen says "already saved differently" and points to the history)
 *   other 4xx           → stays in the outbox, marked failed with the reason (never dropped silently)
 *
 * Each item's state is read again right before it is sent (deleted or failed meanwhile → skipped);
 * a call while a round runs (a retry, a new item) makes that round go once more at its end.
 */
import type { QueryClient } from '@tanstack/react-query';
import type { Api } from '../api/client';
import { toApiError } from '../api/errors';
import { ledgerKeys } from '../api/ledger';
import { queryKeys } from '../api/queries';
import { pendingFor, readOutbox, removeItem, setPaused, updateItem } from './outbox';

export const REPLAY_TIMEOUT_MS = 15_000;

let running: Promise<void> | null = null;
let again = false;

export function replayOutbox(api: Api, queryClient: QueryClient, userId: number, timeoutMs = REPLAY_TIMEOUT_MS): Promise<void> {
  if (running) {
    again = true;
    return running;
  }
  running = (async () => {
    do {
      again = false;
      await round(api, queryClient, userId, timeoutMs);
    } while (again);
  })().finally(() => {
    running = null;
  });
  return running;
}

class Timeout extends Error {}

function withTimeout<T>(promise: Promise<T>, ms: number, controller: AbortController): Promise<T> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      controller.abort();
      reject(new Timeout('timeout'));
    }, ms);
    promise.then(
      (v) => {
        clearTimeout(timer);
        resolve(v);
      },
      (e: unknown) => {
        clearTimeout(timer);
        reject(e instanceof Error ? e : new Error(String(e)));
      },
    );
  });
}

async function round(api: Api, queryClient: QueryClient, userId: number, timeoutMs: number): Promise<'done' | 'stopped'> {
  const touched = new Set<number>();
  const tried = new Set<string>();
  try {
    for (;;) {
      const next = pendingFor(userId).find((i) => !tried.has(i.clientId));
      if (!next) return 'done';
      tried.add(next.clientId);
      // Right before sending: still there, still queued?
      const item = readOutbox().items.find((i) => i.clientId === next.clientId);
      if (!item || item.status !== 'queued') continue;
      const controller = new AbortController();
      let result;
      try {
        result = await withTimeout(
          api.client.POST('/api/v1/households/{householdId}/transactions', {
            params: { path: { householdId: item.householdId } },
            body: item.body,
            signal: controller.signal,
          }),
          timeoutMs,
          controller,
        );
      } catch {
        return 'stopped'; // no connection (or none that answers): keep everything, try later
      }
      const { status, ok } = result.response;
      if (ok) {
        removeItem(item.clientId);
        touched.add(item.householdId);
        continue;
      }
      if (status === 401) {
        setPaused(true);
        queryClient.setQueryData(queryKeys.me, null);
        return 'stopped';
      }
      if (status >= 500 || status === 429) return 'stopped';
      const error = toApiError(status, result.error);
      // Deleted while the request was out: nothing to mark.
      if (readOutbox().items.some((i) => i.clientId === item.clientId)) {
        updateItem(item.clientId, { status: 'failed', error: { status, code: error.code, ...(error.details ? { details: error.details } : {}) } });
      }
    }
  } finally {
    for (const hid of touched) void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
  }
}

