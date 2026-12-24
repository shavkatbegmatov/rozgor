/**
 * Durable account checkpoints (`listAccountCheckpoints` and the rest) and the account's opening
 * balance, for the workbench only (a lazy chunk: nothing here reaches the initial bundle). They live
 * under ['ledger', hid, …] like everything money touches: a save, a correction or a checkpoint change
 * anywhere refreshes them — and a checkpoint change refreshes the rows (their marks), the accounts
 * (`reconciledUntil`) and the statement too.
 */
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import { useCallback, useMemo } from 'react';
import { useApi } from '../../../api/ApiContext';
import { ApiError, unwrap } from '../../../api/errors';
import { ledgerKeys } from '../../../api/ledger';
import type { AccountCheckpoint, AccountCheckpointCreate, AccountCheckpointUpdate, Transaction, TransactionBatchResult } from '../../../api/types';

type Client = ReturnType<typeof useApi>['client'];

export const checkpointKeys = {
  list: (hid: number, accountId: number) => [...ledgerKeys.all(hid), 'checkpoints', accountId] as const,
  detail: (hid: number, accountId: number, id: number) => [...ledgerKeys.all(hid), 'checkpoint', accountId, id] as const,
  opening: (hid: number, accountId: number) => [...ledgerKeys.all(hid), 'opening', accountId] as const,
  before: (hid: number, accountId: number, before: string) => [...ledgerKeys.all(hid), 'rowsBefore', accountId, before] as const,
};

/** One account's checkpoints, oldest first (`listAccountCheckpoints`). */
function listQuery(client: Client, hid: number, accountId: number) {
  return {
    queryKey: checkpointKeys.list(hid, accountId),
    queryFn: async ({ signal }: { signal: AbortSignal }): Promise<AccountCheckpoint[]> =>
      unwrap(await client.GET('/api/v1/households/{householdId}/accounts/{accountId}/checkpoints', { params: { path: { householdId: hid, accountId } }, signal })).items,
  };
}

const NO_LISTS: ReadonlyMap<number, AccountCheckpoint[]> = new Map();

/**
 * The checkpoint lists of these accounts, read together (pass a stable array): empty until they are
 * in; when the set changes, the previous lists stay until the new ones arrive. Each list is the same
 * cached query the panel reads. (One query over `fetchQuery`, not `useQueries`: that would move the
 * library's multi-query observer into the chunk the first screen loads.)
 */
export function useCheckpointLists(hid: number, accountIds: readonly number[]): ReadonlyMap<number, AccountCheckpoint[]> {
  const { client } = useApi();
  const queryClient = useQueryClient();
  const lists = useQuery({
    queryKey: [...ledgerKeys.all(hid), 'checkpointLists', accountIds],
    queryFn: async (): Promise<ReadonlyMap<number, AccountCheckpoint[]>> =>
      new Map(await Promise.all(accountIds.map(async (id) => [id, await queryClient.fetchQuery(listQuery(client, hid, id))] as const))),
    enabled: accountIds.length > 0,
    placeholderData: keepPreviousData,
  });
  return (accountIds.length > 0 ? lists.data : undefined) ?? NO_LISTS;
}

/** One account's list with its loading state, for the reconciliation panel. */
export function useCheckpointList(hid: number, accountId: number) {
  const { client } = useApi();
  return useQuery(listQuery(client, hid, accountId));
}

/** A checkpoint's interval in detail (what changed since it was reconciled, the unmarked rows). */
export function useCheckpointDetail(hid: number, accountId: number, id: number | null, enabled: boolean) {
  const { client } = useApi();
  return useQuery({
    queryKey: checkpointKeys.detail(hid, accountId, id ?? 0),
    queryFn: async ({ signal }) =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/accounts/{accountId}/checkpoints/{checkpointId}', {
          params: { path: { householdId: hid, accountId, checkpointId: id ?? 0 } },
          signal,
        }),
      ),
    enabled: enabled && id !== null,
  });
}

/** The account's opening balance row (at most one), whatever its date. */
export function useOpening(hid: number, accountId: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: checkpointKeys.opening(hid, accountId),
    queryFn: async ({ signal }): Promise<Transaction | null> =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/transactions', {
          params: { path: { householdId: hid }, query: { type: 'opening', accountId, limit: 1 } },
          signal,
        }),
      ).items[0] ?? null,
  });
}

/** Whether the account has any row before the moment, the loaded period's or not (null: not asked). */
export function useRowsBefore(hid: number, accountId: number, before: string | null) {
  const { client } = useApi();
  return useQuery({
    queryKey: checkpointKeys.before(hid, accountId, before ?? ''),
    queryFn: async ({ signal }): Promise<boolean> =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/transactions', {
          params: { path: { householdId: hid }, query: { accountId, to: before ?? '', limit: 1 } },
          signal,
        }),
      ).items.length > 0,
    enabled: before !== null,
  });
}

/** One batch operation on the account's opening balance row. */
export type OpeningOperation =
  | { op: 'create'; transaction: { type: 'opening'; accountId: number; amountMinor: number; occurredAt: string; clientId: string } }
  | { op: 'update'; id: number; expectedUpdatedAt: string; patch: { amountMinor: number; occurredAt: string } }
  | { op: 'delete'; id: number; expectedUpdatedAt: string };

/** Why an opening balance was not written because the data had moved on, or null for any other refusal. */
export function openingMoved(error: unknown): 'changed' | 'exists' | null {
  if (!(error instanceof ApiError)) return null;
  if (error.status === 409 && error.code === 'transaction_changed') return 'changed';
  return (error.details?.fields as Record<string, string> | undefined)?.accountId === 'opening_exists' ? 'exists' : null;
}

/**
 * The writes. Each answers with the server's result or throws its ApiError; after any answer —
 * success or refusal, which may mean the data moved — everything money touches is read again.
 */
export function useCheckpointActions(hid: number, accountId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  const refresh = useCallback(() => void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) }), [queryClient, hid]);
  return useMemo(() => {
    const path = { householdId: hid, accountId };
    const settled = async <T>(run: () => Promise<T>): Promise<T> => {
      try {
        return await run();
      } finally {
        refresh();
      }
    };
    return {
      create: (body: AccountCheckpointCreate) =>
        settled(async () => unwrap(await client.POST('/api/v1/households/{householdId}/accounts/{accountId}/checkpoints', { params: { path }, body }))),
      update: (id: number, body: AccountCheckpointUpdate) =>
        settled(async () =>
          unwrap(await client.PATCH('/api/v1/households/{householdId}/accounts/{accountId}/checkpoints/{checkpointId}', { params: { path: { ...path, checkpointId: id } }, body })),
        ),
      remove: (id: number) =>
        settled(async () => {
          unwrap(await client.DELETE('/api/v1/households/{householdId}/accounts/{accountId}/checkpoints/{checkpointId}', { params: { path: { ...path, checkpointId: id } } }));
        }),
      reconcile: (id: number) =>
        settled(async () =>
          unwrap(await client.POST('/api/v1/households/{householdId}/accounts/{accountId}/checkpoints/{checkpointId}/reconcile', { params: { path: { ...path, checkpointId: id } } })),
        ),
      unreconcile: (id: number) =>
        settled(async () =>
          unwrap(await client.DELETE('/api/v1/households/{householdId}/accounts/{accountId}/checkpoints/{checkpointId}/reconcile', { params: { path: { ...path, checkpointId: id } } })),
        ),
      /** The opening balance, written through the batch (the only way to create one). */
      opening: (operation: OpeningOperation) =>
        settled(
          async (): Promise<TransactionBatchResult> =>
            unwrap(await client.POST('/api/v1/households/{householdId}/transactions/batch', { params: { path: { householdId: hid } }, body: { operations: [operation] } })),
        ),
    };
  }, [client, hid, accountId, refresh]);
}
