import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { unwrap } from '../../api/errors';
import { debtKeys } from '../../api/debts';
import { ledgerKeys } from '../../api/ledger';
import type { Gift, GiftInput } from '../../api/types';

/**
 * The gift ledger (lazy chunk). Gifts have their own key scope ['gifts', hid, …], so a ledger write
 * does not refetch every loaded page of the list; they refresh on gift writes, and when a linked
 * transaction is deleted (api/ledger.ts). A gift written with `record` also refreshes the ledger;
 * one with a new counterparty, the counterparties. Never awaited: the caller navigates at once.
 */
export const giftKeys = {
  all: (hid: number) => ['gifts', hid] as const,
  list: (hid: number, filter: GiftFilter) => ['gifts', hid, 'list', filter.counterpartyId ?? null, filter.q ?? ''] as const,
  one: (hid: number, id: number) => ['gifts', hid, 'one', id] as const,
};

export interface GiftFilter {
  counterpartyId?: number | null;
  /** Server-side search in names, occasions and notes; `totals` then cover exactly what matched. */
  q?: string;
}

function refreshGifts(queryClient: QueryClient, hid: number) {
  void queryClient.invalidateQueries({ queryKey: giftKeys.all(hid) });
}

/** Gifts newest first, 50 a page; every page carries `totals` for the whole filter (per currency). */
export function useGiftPages(hid: number, filter: GiftFilter = {}, enabled = true) {
  const { client } = useApi();
  const q = filter.q?.trim() ?? '';
  return useInfiniteQuery({
    queryKey: giftKeys.list(hid, { counterpartyId: filter.counterpartyId ?? null, q }),
    initialPageParam: null as string | null,
    queryFn: async ({ pageParam }) =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/gifts', {
          params: {
            path: { householdId: hid },
            query: {
              limit: 50,
              ...(filter.counterpartyId ? { counterpartyId: filter.counterpartyId } : {}),
              ...(q ? { q } : {}),
              ...(pageParam ? { cursor: pageParam } : {}),
            },
          },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    // While a new search runs, the previous results stay on screen.
    placeholderData: keepPreviousData,
    staleTime: 15_000,
    enabled,
  });
}

export function useGift(hid: number, id: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: giftKeys.one(hid, id),
    queryFn: async () => unwrap(await client.GET('/api/v1/households/{householdId}/gifts/{giftId}', { params: { path: { householdId: hid, giftId: id } } })),
    enabled: enabled && Number.isSafeInteger(id) && id > 0,
  });
}

/** Creating answers 200 when the `clientId` was already used for the same gift: `replayed`. */
export function useCreateGift(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: GiftInput): Promise<{ gift: Gift; replayed: boolean }> => {
      const result = await client.POST('/api/v1/households/{householdId}/gifts', { params: { path: { householdId: hid } }, body });
      return { gift: unwrap(result), replayed: result.response.status === 200 };
    },
    onSuccess: (_r, body) => {
      refreshGifts(queryClient, hid);
      if (body.record) void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
      else if (body.counterparty) void queryClient.invalidateQueries({ queryKey: debtKeys.counterparties(hid) });
    },
  });
}

export function useUpdateGift(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: GiftInput }): Promise<Gift> =>
      unwrap(await client.PATCH('/api/v1/households/{householdId}/gifts/{giftId}', { params: { path: { householdId: hid, giftId: id } }, body })),
    onSuccess: (gift, { body }) => {
      queryClient.setQueryData(giftKeys.one(hid, gift.id), gift);
      refreshGifts(queryClient, hid);
      if (body.counterparty) void queryClient.invalidateQueries({ queryKey: debtKeys.counterparties(hid) });
    },
  });
}

export function useDeleteGift(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      unwrap(await client.DELETE('/api/v1/households/{householdId}/gifts/{giftId}', { params: { path: { householdId: hid, giftId: id } } }));
    },
    onSuccess: (_v, id) => {
      // Everything but the deleted gift itself: the edit screen being left must not refetch it (404).
      const gone = giftKeys.one(hid, id);
      void queryClient.invalidateQueries({ queryKey: giftKeys.all(hid), predicate: (q) => !gone.every((part, i) => q.queryKey[i] === part) });
    },
  });
}
