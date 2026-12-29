import { lazy, Suspense, useContext, useState, type ReactNode } from 'react';
import { CurrentHouseholdContext } from '../features/households/current';
import { LoadingState } from '../ui/ErrorState';
import { isOnline, useOnline } from './online';

const OfflineHome = lazy(() => import('./OfflineScreens').then((m) => ({ default: m.OfflineHome })));
const OfflineEntryScreen = lazy(() => import('./OfflineScreens').then((m) => ({ default: m.OfflineEntryScreen })));

/**
 * Screens built on balances and history (home, history, accounts): without a connection, or with the
 * server not answering, they give way to a calm page that says so with what can still be done, instead of numbers that may be stale.
 */
export function OnlineOr({ children }: { children: ReactNode }) {
  const online = useOnline();
  const current = useContext(CurrentHouseholdContext);
  if (online) return children;
  return (
    <Suspense fallback={<LoadingState />}>
      <OfflineHome householdId={current?.household.id} />
    </Suspense>
  );
}

/**
 * The add screen: decided once, when it opens — offline, the short form that fills the outbox; online,
 * the full one (which itself queues a plain expense if the connection drops before saving). A form
 * being filled in is never swapped under the user's fingers.
 */
export function EntryOr({ children }: { children: ReactNode }) {
  const [online] = useState(isOnline);
  const current = useContext(CurrentHouseholdContext);
  if (online) return children;
  return (
    <Suspense fallback={<LoadingState />}>
      <OfflineEntryScreen householdId={current?.household.id} />
    </Suspense>
  );
}
