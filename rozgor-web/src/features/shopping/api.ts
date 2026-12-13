import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { ApiError, unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';
import { shoppingKeys } from '../../api/shopping';
import type { ShoppingItem, ShoppingList, ShoppingRecordInput, Transaction } from '../../api/types';
import { normalizeTitle } from './shoppingModel';

/**
 * Writes of the shopping list (the list screen's chunk only). Marking, renaming and deleting change
 * the cached list at once and put the thing back if the server says no; every write then refreshes
 * the list in the background — once the last of a quick series of taps has answered, so an earlier
 * refresh does not briefly undo a later tap. Recording also refreshes the ledger (balances, history,
 * summary, budgets, the forecast, quick entry all live under its prefix).
 */
const hidPath = (householdId: number) => ({ path: { householdId } });

/** Every shopping write shares it: the screen pauses polling while one is on its way. */
export const shoppingWriteKey = (hid: number) => [...shoppingKeys.all(hid), 'write'] as const;

/** A 409 `items_changed` (recordShopping, clearShoppingItems): the things that are no longer as sent. */
export function changedItemIds(error: unknown): number[] | null {
  if (!(error instanceof ApiError) || error.status !== 409 || error.code !== 'items_changed') return null;
  const ids = error.details?.itemIds;
  return Array.isArray(ids) ? ids.filter((id): id is number => typeof id === 'number') : [];
}

function patchList(queryClient: QueryClient, hid: number, change: (list: ShoppingList) => ShoppingList) {
  queryClient.setQueryData<ShoppingList>(shoppingKeys.list(hid), (old) => (old ? change(old) : old));
}

const withItem = (item: ShoppingItem) => (list: ShoppingList): ShoppingList =>
  list.items.some((i) => i.id === item.id) ? { ...list, items: list.items.map((i) => (i.id === item.id ? item : i)) } : { ...list, items: [...list.items, item] };

const withoutItems = (ids: readonly number[]) => (list: ShoppingList): ShoppingList => ({ ...list, items: list.items.filter((i) => !ids.includes(i.id)) });

/** The background refresh after a write — skipped while another shopping write is still pending (it refreshes). */
function refreshList(queryClient: QueryClient, hid: number) {
  if (queryClient.isMutating({ mutationKey: shoppingWriteKey(hid) }) <= 1) void queryClient.invalidateQueries({ queryKey: shoppingKeys.list(hid) });
}

export function useAddShoppingItems(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: shoppingWriteKey(hid),
    mutationFn: async (titles: string[]) =>
      unwrap(await client.POST('/api/v1/households/{householdId}/shopping/items', { params: hidPath(hid), body: { titles } })).items,
    onSuccess: (items) => {
      for (const item of items) patchList(queryClient, hid, withItem(item));
    },
    onSettled: () => refreshList(queryClient, hid),
  });
}

export interface ItemChange {
  id: number;
  title?: string;
  bought?: boolean;
}

/** Marks, unmarks or renames one thing; shown at once (`boughtBy` — me), put back on an error. */
export function useUpdateShoppingItem(hid: number, myMemberId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: shoppingWriteKey(hid),
    mutationFn: async ({ id, ...body }: ItemChange) =>
      unwrap(
        await client.PATCH('/api/v1/households/{householdId}/shopping/items/{itemId}', {
          params: { path: { householdId: hid, itemId: id } },
          body,
        }),
      ),
    onMutate: async (change) => {
      await queryClient.cancelQueries({ queryKey: shoppingKeys.list(hid) });
      const before = queryClient.getQueryData<ShoppingList>(shoppingKeys.list(hid))?.items.find((i) => i.id === change.id);
      if (before) {
        const after: ShoppingItem = { ...before };
        if (change.title !== undefined) after.title = normalizeTitle(change.title);
        if (change.bought === true && before.boughtAt === null) Object.assign(after, { boughtBy: myMemberId, boughtAt: new Date().toISOString() });
        if (change.bought === false) Object.assign(after, { boughtBy: null, boughtAt: null });
        patchList(queryClient, hid, withItem(after));
      }
      return { before };
    },
    onSuccess: (item) => patchList(queryClient, hid, withItem(item)),
    onError: (_error, _change, context) => {
      // Only this thing goes back: another tap meanwhile keeps its own change.
      if (context?.before) patchList(queryClient, hid, withItem(context.before));
    },
    onSettled: () => refreshList(queryClient, hid),
  });
}

/** Deletes one thing; gone at once, back on an error (a 404 — it was gone already — stays gone). */
export function useDeleteShoppingItem(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: shoppingWriteKey(hid),
    mutationFn: async (id: number) => {
      unwrap(
        await client.DELETE('/api/v1/households/{householdId}/shopping/items/{itemId}', {
          params: { path: { householdId: hid, itemId: id } },
        }),
      );
    },
    onMutate: async (id) => {
      await queryClient.cancelQueries({ queryKey: shoppingKeys.list(hid) });
      const before = queryClient.getQueryData<ShoppingList>(shoppingKeys.list(hid))?.items.find((i) => i.id === id);
      patchList(queryClient, hid, withoutItems([id]));
      return { before };
    },
    onError: (error, _id, context) => {
      const gone = error instanceof ApiError && error.status === 404;
      if (context?.before && !gone) patchList(queryClient, hid, withItem(context.before));
    },
    onSettled: () => refreshList(queryClient, hid),
  });
}

/** Records the bought things as one expense; the ledger refreshes in the background. */
export function useRecordShopping(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: shoppingWriteKey(hid),
    mutationFn: async (body: ShoppingRecordInput): Promise<Transaction> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/shopping/record', { params: hidPath(hid), body })),
    onSuccess: (_tx, body) => {
      patchList(queryClient, hid, withoutItems(body.itemIds));
      void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
    },
    onSettled: () => refreshList(queryClient, hid),
  });
}

/** Takes bought things off the list without an expense. */
export function useClearShopping(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: shoppingWriteKey(hid),
    mutationFn: async (itemIds: number[]) => {
      unwrap(await client.POST('/api/v1/households/{householdId}/shopping/clear', { params: hidPath(hid), body: { itemIds } }));
    },
    onSuccess: (_void, itemIds) => patchList(queryClient, hid, withoutItems(itemIds)),
    onSettled: () => refreshList(queryClient, hid),
  });
}
