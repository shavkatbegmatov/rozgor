/**
 * The small part of offline support that runs in the entry chunk: keeping the snapshots fresh,
 * starting the outbox replay (the replay itself is a lazy chunk), and the user check on sign-in.
 */
import { useEffect } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useApi } from '../api/ApiContext';
import { ledgerKeys } from '../api/ledger';
import type { Account, Category, MeResponse } from '../api/types';
import type { CurrentHousehold } from '../features/households/current';
import { isOnline, subscribeConnection } from './online';
import { isServerDown, subscribeServer } from './server';
import { pendingFor, readOutbox, setPaused } from './outbox';
import { pruneSnapshots, saveSnapshot, setSessionMarker, snapshotUserId, toSnapshot, wipeSnapshot } from './snapshot';

/**
 * Signed in as `userId`: another user's snapshots go (they hold no unsent data); another user's
 * outbox is NOT wiped here — the app asks first (ForeignOutboxGate). A 401 pause ends.
 */
export function claimForUser(userId: number, householdIds?: readonly number[]): void {
  const owner = snapshotUserId();
  if (owner !== null && owner !== userId) wipeSnapshot();
  else if (householdIds) pruneSnapshots(householdIds);
  setSessionMarker(userId);
  const outbox = readOutbox();
  if (outbox.paused && outbox.userId === userId) setPaused(false);
}

/**
 * Keeps the offline snapshot of the selected household in step with the accounts and categories
 * already in the query cache (no extra requests). Viewers never record, so they get none.
 */
export function useKeepSnapshot(me: MeResponse, current: CurrentHousehold): void {
  const queryClient = useQueryClient();
  const { household } = current;
  const writer = current.can('smart.entry');
  useEffect(() => {
    if (!writer) return;
    const hid = household.id;
    const save = () => {
      const accounts = queryClient.getQueryData<Account[]>(ledgerKeys.accounts(hid));
      const categories = queryClient.getQueryData<Category[]>(ledgerKeys.categories(hid));
      if (accounts && categories) saveSnapshot(toSnapshot(me.user, household, accounts, categories));
    };
    save();
    return queryClient.getQueryCache().subscribe((event) => {
      const key = event.query.queryKey as readonly unknown[];
      if (event.type === 'updated' && key[0] === 'ledger' && key[1] === hid) save();
    });
  }, [queryClient, me.user, household, writer]);
}

/**
 * The server answers again: whatever failed meanwhile is asked for again, the session check included —
 * a screen left open during an outage comes back by itself.
 */
export function useRefetchOnRecovery(): void {
  const queryClient = useQueryClient();
  useEffect(
    () =>
      subscribeServer(() => {
        if (!isServerDown()) void queryClient.refetchQueries({ type: 'active', predicate: (q) => q.state.status === 'error' });
      }),
    [queryClient],
  );
}

/**
 * Sends what waits in the outbox: on start, when the connection (or the server) comes back and when
 * the app is shown again. Only after the session is known (signed in as this user).
 */
export function useOutboxReplay(me: MeResponse, enabled: boolean): void {
  const api = useApi();
  const queryClient = useQueryClient();
  const userId = me.user.id;
  const households = me.households;
  useEffect(() => {
    claimForUser(
      userId,
      households.map((h) => h.id),
    );
  }, [userId, households]);
  useEffect(() => {
    if (!enabled) return;
    const run = () => {
      if (!isOnline() || pendingFor(userId).length === 0) return;
      void import('./replay').then((m) => m.replayOutbox(api, queryClient, userId)).catch(() => undefined);
    };
    const onVisible = () => {
      if (document.visibilityState === 'visible') run();
    };
    run();
    const unsubscribe = subscribeConnection(run);
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      unsubscribe();
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, [api, queryClient, userId, enabled]);
}
