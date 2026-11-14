import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from './ApiContext';
import { ApiError, unwrap } from './errors';
import { ledgerKeys } from './ledger';
import type { Counterparty, CounterpartyPatch, Debt, DebtCreate, DebtListState, DebtUpdate, Transaction } from './types';

/**
 * Debts, counterparties and confirmation. Debt balances move with every transaction, so their keys
 * live under ['ledger', hid, …]: the ledger refresh after any write covers them too.
 */
export const debtKeys = {
  list: (hid: number, state: DebtListState) => [...ledgerKeys.all(hid), 'debts', state] as const,
  one: (hid: number, id: number) => [...ledgerKeys.all(hid), 'debt', id] as const,
  counterparties: (hid: number) => [...ledgerKeys.all(hid), 'counterparties'] as const,
};

const hidParams = (householdId: number) => ({ path: { householdId } });

/** Background refresh; never returned from onSuccess (see refreshLedger in ledger.ts). */
function refresh(queryClient: QueryClient, hid: number) {
  void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
}

export function useDebts(hid: number, state: DebtListState = 'open', enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: debtKeys.list(hid, state),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/debts', { params: { ...hidParams(hid), query: { state } } })).items,
    staleTime: 15_000,
    enabled,
  });
}

export function useDebt(hid: number, id: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: debtKeys.one(hid, id),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/debts/{debtId}', { params: { path: { householdId: hid, debtId: id } } }),
      ),
    enabled: Number.isSafeInteger(id) && id > 0,
  });
}

/** All counterparties, archived included (old debts still need their names). */
export function useCounterparties(hid: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: debtKeys.counterparties(hid),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/counterparties', {
          params: { ...hidParams(hid), query: { includeArchived: true } },
        }),
      ).items,
    staleTime: 60_000,
    enabled,
  });
}

/** Rename, change kind / phone / note, archive or restore a counterparty. */
export function useUpdateCounterparty(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: CounterpartyPatch }): Promise<Counterparty> =>
      unwrap(
        await client.PATCH('/api/v1/households/{householdId}/counterparties/{counterpartyId}', {
          params: { path: { householdId: hid, counterpartyId: id } },
          body,
        }),
      ),
    onSuccess: (saved) => {
      queryClient.setQueryData<Counterparty[]>(debtKeys.counterparties(hid), (list) => list?.map((c) => (c.id === saved.id ? saved : c)));
      refresh(queryClient, hid);
    },
  });
}

export function useCreateDebt(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: DebtCreate): Promise<Debt> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/debts', { params: hidParams(hid), body })),
    onSuccess: (debt) => {
      queryClient.setQueryData(debtKeys.one(hid, debt.id), debt);
      refresh(queryClient, hid);
    },
  });
}

export function useUpdateDebt(hid: number, id: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: DebtUpdate): Promise<Debt> =>
      unwrap(
        await client.PATCH('/api/v1/households/{householdId}/debts/{debtId}', {
          params: { path: { householdId: hid, debtId: id } },
          body,
        }),
      ),
    onSuccess: (debt) => {
      queryClient.setQueryData(debtKeys.one(hid, id), debt);
      refresh(queryClient, hid);
    },
  });
}

export function useConfirmTransaction(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, accept }: { id: number; accept: boolean }): Promise<Transaction> =>
      unwrap(
        await client.POST('/api/v1/households/{householdId}/transactions/{transactionId}/confirm', {
          params: { path: { householdId: hid, transactionId: id } },
          body: { accept },
        }),
      ),
    onSuccess: (tx) => {
      queryClient.setQueryData(ledgerKeys.tx(hid, tx.id), tx);
      refresh(queryClient, hid);
    },
    // 409: someone (or this user on another device, or in the bot) already decided it. What this
    // screen shows is stale: refetch so the item drops its buttons and shows what was decided.
    onError: (error) => {
      if (error instanceof ApiError && error.code === 'conflict') refresh(queryClient, hid);
    },
  });
}
