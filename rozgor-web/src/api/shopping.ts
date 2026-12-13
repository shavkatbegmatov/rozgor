import { useQuery } from '@tanstack/react-query';
import { useApi } from './ApiContext';
import { unwrap } from './errors';

/**
 * The household's shopping list, read by Home's card (so it ships in the initial bundle) and by the
 * list screen; the writes live in features/shopping/api.ts. Its own key prefix: the list is not money
 * (a ledger write does not change it), and only recording the bought things touches the ledger.
 * Logout drops it with every other household query.
 */
export const shoppingKeys = {
  all: (hid: number) => ['shopping', hid] as const,
  list: (hid: number) => ['shopping', hid, 'list'] as const,
};

/** How often the open list screen asks again: another member may be ticking things off in the shop. */
export const SHOPPING_POLL_MS = 15_000;

/**
 * `live` (the list screen, while it is visible): refetched every 15 s and on returning to the window.
 * Elsewhere (Home) it follows the app's defaults: no polling, no refetch on focus.
 */
export function useShoppingList(hid: number, { enabled = true, live = false }: { enabled?: boolean; live?: boolean } = {}) {
  const { client } = useApi();
  return useQuery({
    queryKey: shoppingKeys.list(hid),
    queryFn: async () => unwrap(await client.GET('/api/v1/households/{householdId}/shopping', { params: { path: { householdId: hid } } })),
    staleTime: 10_000,
    enabled,
    refetchInterval: live ? SHOPPING_POLL_MS : false,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: live,
  });
}
