import { useInfiniteQuery, useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from './ApiContext';
import { unwrap } from './errors';
import { queryKeys } from './queries';
import { abandonable } from '../offline/server';
import type {
  Account,
  AccountCreate,
  AccountUpdate,
  AddMemberBody,
  Category,
  CategoryCreate,
  CategoryUpdate,
  CreateInviteBody,
  HouseholdDetail,
  InviteCreated,
  Member,
  Transaction,
  TransactionBalanceSet,
  TransactionCreate,
  TransactionListQuery,
  TransactionUpdate,
  UpdateHouseholdBody,
  UpdateMemberBody,
} from './types';

/**
 * Everything that money touches lives under ['ledger', householdId, …], so one invalidation after a
 * write refreshes balances, history and summaries together.
 */
export type TransactionFilters = Omit<TransactionListQuery, 'cursor' | 'limit'>;

export const ledgerKeys = {
  all: (hid: number) => ['ledger', hid] as const,
  accounts: (hid: number) => ['ledger', hid, 'accounts'] as const,
  categories: (hid: number) => ['ledger', hid, 'categories'] as const,
  txList: (hid: number, filters: TransactionFilters, limit: number) => ['ledger', hid, 'tx', 'list', filters, limit] as const,
  tx: (hid: number, id: number) => ['ledger', hid, 'tx', 'one', id] as const,
  summary: (hid: number, from: string, to: string) => ['ledger', hid, 'summary', from, to] as const,
  invites: (hid: number) => ['invites', hid] as const,
};

const hidParams = (householdId: number) => ({ path: { householdId } });

/**
 * Refreshes everything money touches after a write. Deliberately NOT returned from a mutation's
 * `onSuccess`: TanStack Query awaits a returned promise before it calls the caller's per-call
 * callbacks, and those run only while the calling component is still mounted. A refetch that lands
 * first can remount or replace that component (the edit form is keyed by the transaction, a deleted
 * transaction's screen would 404), and the "go back" after saving would be lost. So the caller acts
 * on the server's answer right away, and the refresh happens in the background.
 */
function refreshLedger(queryClient: QueryClient, hid: number, skip?: readonly unknown[]) {
  void queryClient.invalidateQueries({
    queryKey: ledgerKeys.all(hid),
    ...(skip ? { predicate: (q) => !keyStartsWith(q.queryKey, skip) } : {}),
  });
}

function keyStartsWith(key: readonly unknown[], prefix: readonly unknown[]) {
  return prefix.every((part, i) => key[i] === part);
}

/**
 * Transactions deleted in this session, per QueryClient: their detail query must never run again
 * (it would 404 and replace the screen the user is leaving with "Topilmadi").
 */
const deletedTransactions = new WeakMap<QueryClient, Set<string>>();
const deletedKey = (hid: number, id: number) => `${hid}:${id}`;

export function isTransactionDeleted(queryClient: QueryClient, hid: number, id: number): boolean {
  return deletedTransactions.get(queryClient)?.has(deletedKey(hid, id)) ?? false;
}

function markTransactionDeleted(queryClient: QueryClient, hid: number, id: number) {
  let set = deletedTransactions.get(queryClient);
  if (!set) deletedTransactions.set(queryClient, (set = new Set()));
  set.add(deletedKey(hid, id));
}

// ── Reads ──────────────────────────────────────────────────────────────────

/** All accounts including archived ones (needed to label old transactions); screens filter. */
export function useAccounts(hid: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: ledgerKeys.accounts(hid),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/accounts', {
          params: { ...hidParams(hid), query: { includeArchived: true } },
        }),
      ).items,
    staleTime: 15_000,
  });
}

export function useCategories(hid: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: ledgerKeys.categories(hid),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/categories', {
          params: { ...hidParams(hid), query: { includeArchived: true } },
        }),
      ).items,
    staleTime: 60_000,
  });
}

export const PAGE_SIZE = 50;

export function useTransactionPages(hid: number, filters: TransactionFilters, limit = PAGE_SIZE) {
  const { client } = useApi();
  return useInfiniteQuery({
    queryKey: ledgerKeys.txList(hid, filters, limit),
    initialPageParam: null as string | null,
    queryFn: async ({ pageParam }) =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/transactions', {
          params: { ...hidParams(hid), query: { ...filters, limit, ...(pageParam ? { cursor: pageParam } : {}) } },
        }),
      ),
    getNextPageParam: (last) => last.nextCursor ?? undefined,
  });
}

/** Transactions linked to this one (`relatedId`), e.g. a transfer's fee; at most a few. */
export function useRelatedTransactions(hid: number, id: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: [...ledgerKeys.all(hid), 'tx', 'related', id] as const,
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/transactions', {
          params: { ...hidParams(hid), query: { relatedId: id, limit: 10 } },
        }),
      ).items,
    enabled: enabled && Number.isSafeInteger(id) && id > 0,
  });
}

export function useTransaction(hid: number, id: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useQuery({
    queryKey: ledgerKeys.tx(hid, id),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/transactions/{transactionId}', {
          params: { path: { householdId: hid, transactionId: id } },
        }),
      ),
    enabled: Number.isSafeInteger(id) && id > 0 && !isTransactionDeleted(queryClient, hid, id),
  });
}

export function useSummary(hid: number, from: string, to: string) {
  const { client } = useApi();
  return useQuery({
    queryKey: ledgerKeys.summary(hid, from, to),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/summary', {
          params: { ...hidParams(hid), query: { from, to } },
        }),
      ),
  });
}

// ── Transactions ───────────────────────────────────────────────────────────

export function useCreateTransaction(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: TransactionCreate): Promise<Transaction> => {
      const send = (signal?: AbortSignal) => client.POST('/api/v1/households/{householdId}/transactions', { params: hidParams(hid), body, signal });
      // With a clientId a repeat writes nothing twice, so the form need not wait for a dead server.
      return unwrap(await (body.clientId ? abandonable(send) : send()));
    },
    onSuccess: () => refreshLedger(queryClient, hid),
  });
}

export function useUpdateTransaction(hid: number, id: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: TransactionUpdate): Promise<Transaction> =>
      unwrap(
        await client.PATCH('/api/v1/households/{householdId}/transactions/{transactionId}', {
          params: { path: { householdId: hid, transactionId: id } },
          body,
        }),
      ),
    onSuccess: () => refreshLedger(queryClient, hid),
  });
}

export function useSetTransactionBalance(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ txId, accountId, body }: { txId: number; accountId: number; body: TransactionBalanceSet }): Promise<Transaction> =>
      unwrap(
        await client.PUT('/api/v1/households/{householdId}/transactions/{transactionId}/balances/{accountId}', {
          params: { path: { householdId: hid, transactionId: txId, accountId } },
          body,
        }),
      ),
    onSuccess: (updated, { txId }) => {
      queryClient.setQueryData(ledgerKeys.tx(hid, txId), updated);
      refreshLedger(queryClient, hid, ledgerKeys.tx(hid, txId));
    },
  });
}

export function useDeleteTransaction(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (id: number) => {
      unwrap(
        await client.DELETE('/api/v1/households/{householdId}/transactions/{transactionId}', {
          params: { path: { householdId: hid, transactionId: id } },
        }),
      );
    },
    onSuccess: (_void, id) => {
      // Order matters: mark first so any re-render creates a disabled query, then drop the cached one.
      markTransactionDeleted(queryClient, hid, id);
      void queryClient.cancelQueries({ queryKey: ledgerKeys.tx(hid, id) });
      queryClient.removeQueries({ queryKey: ledgerKeys.tx(hid, id) });
      refreshLedger(queryClient, hid, ledgerKeys.tx(hid, id));
      // A gift linked to the deleted transaction loses its link (gifts have their own key scope).
      void queryClient.invalidateQueries({ queryKey: ['gifts', hid] });
    },
  });
}

// ── Accounts ───────────────────────────────────────────────────────────────

export function useCreateAccount(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: AccountCreate): Promise<Account> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/accounts', { params: hidParams(hid), body })),
    onSuccess: () => refreshLedger(queryClient, hid),
  });
}

export function useUpdateAccount(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: AccountUpdate }): Promise<Account> =>
      unwrap(
        await client.PATCH('/api/v1/households/{householdId}/accounts/{accountId}', {
          params: { path: { householdId: hid, accountId: id } },
          body,
        }),
      ),
    onSuccess: () => refreshLedger(queryClient, hid),
  });
}

export function useAdjustAccount(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    /**
     * `expectedBalanceMinor`: the balance the target was computed from (a reconciliation). If the
     * account moved meanwhile the server writes nothing and answers `409 balance_changed`. A balance
     * counted by hand right now (the app's adjust screen) does not send it.
     */
    mutationFn: async ({ id, actualBalanceMinor, expectedBalanceMinor, note }: { id: number; actualBalanceMinor: number; expectedBalanceMinor?: number; note?: string }) =>
      unwrap(
        await client.POST('/api/v1/households/{householdId}/accounts/{accountId}/adjust', {
          params: { path: { householdId: hid, accountId: id } },
          body: { actualBalanceMinor, ...(expectedBalanceMinor !== undefined ? { expectedBalanceMinor } : {}), ...(note ? { note } : {}) },
        }),
      ),
    onSuccess: () => refreshLedger(queryClient, hid),
  });
}

// ── Categories ─────────────────────────────────────────────────────────────

export function useCreateCategory(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: CategoryCreate): Promise<Category> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/categories', { params: hidParams(hid), body })),
    onSuccess: () => refreshLedger(queryClient, hid),
  });
}

export function useUpdateCategory(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: CategoryUpdate }): Promise<Category> =>
      unwrap(
        await client.PATCH('/api/v1/households/{householdId}/categories/{categoryId}', {
          params: { path: { householdId: hid, categoryId: id } },
          body,
        }),
      ),
    onSuccess: () => refreshLedger(queryClient, hid),
  });
}

// ── Household, members, invites ────────────────────────────────────────────

async function refreshHousehold(queryClient: QueryClient, hid: number) {
  await Promise.all([
    queryClient.invalidateQueries({ queryKey: queryKeys.household(hid) }),
    queryClient.invalidateQueries({ queryKey: queryKeys.me }),
  ]);
}

export function useUpdateHousehold(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: UpdateHouseholdBody): Promise<HouseholdDetail> =>
      unwrap(await client.PATCH('/api/v1/households/{householdId}', { params: hidParams(hid), body })),
    onSuccess: (detail) => {
      queryClient.setQueryData(queryKeys.household(hid), detail);
      return queryClient.invalidateQueries({ queryKey: queryKeys.me });
    },
  });
}

export function useAddVirtualMember(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: AddMemberBody): Promise<Member> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/members', { params: hidParams(hid), body })),
    // A virtual member also gets a personal cash account.
    onSuccess: () => {
      refreshLedger(queryClient, hid);
      return refreshHousehold(queryClient, hid);
    },
  });
}

export function useUpdateMember(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: UpdateMemberBody }): Promise<Member> =>
      unwrap(
        await client.PATCH('/api/v1/households/{householdId}/members/{memberId}', {
          params: { path: { householdId: hid, memberId: id } },
          body,
        }),
      ),
    onSuccess: () => refreshHousehold(queryClient, hid),
  });
}

export function useRemoveMember(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (memberId: number) => {
      unwrap(
        await client.DELETE('/api/v1/households/{householdId}/members/{memberId}', {
          params: { path: { householdId: hid, memberId } },
        }),
      );
    },
    onSuccess: () => refreshHousehold(queryClient, hid),
  });
}

export function useInvites(hid: number, enabled: boolean) {
  const { client } = useApi();
  return useQuery({
    queryKey: ledgerKeys.invites(hid),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/invites', { params: hidParams(hid) })).items,
    enabled,
  });
}

export function useCreateInvite(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: CreateInviteBody): Promise<InviteCreated> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/invites', { params: hidParams(hid), body })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ledgerKeys.invites(hid) }),
  });
}

export function useRevokeInvite(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (inviteId: number) => {
      unwrap(
        await client.DELETE('/api/v1/households/{householdId}/invites/{inviteId}', {
          params: { path: { householdId: hid, inviteId } },
        }),
      );
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ledgerKeys.invites(hid) }),
  });
}
