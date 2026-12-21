import { useCallback } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { isUnauthorized, unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';
import { queryKeys } from '../../api/queries';
import type { components } from '../../api/schema';

export type BankDraft = components['schemas']['BankDraft'];
export type BankDraftBatch = components['schemas']['BankDraftBatch'];
export type CardBalanceDraft = components['schemas']['CardBalanceDraft'];
export type BankBalanceSyncDraft = components['schemas']['BankBalanceSyncDraft'];
export type IngestToken = components['schemas']['IngestToken'];
export type IngestTokenCreated = components['schemas']['IngestTokenCreated'];
export type ReceiptDraft = components['schemas']['ReceiptDraft'];
export type ReceiptContent = components['schemas']['ReceiptContent'];
export type ReceiptItem = components['schemas']['ReceiptItem'];
export type ReceiptItemInput = components['schemas']['ReceiptItemInput'];

/**
 * The parse calls, made directly (not through a mutation): the pasted text is sensitive, and a
 * mutation would keep it as its `variables` in the query client. It goes only into this request body
 * — never into a URL, storage or a log. `fetchReceipt` asks the tax system for a receipt's content
 * (only when the user presses the button; contract: fetchReceipt) — also a draft, nothing is written.
 */
export function useParsers(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  const guard = useCallback(
    async <T,>(call: () => Promise<T>): Promise<T> => {
      try {
        return await call();
      } catch (error) {
        // Session gone: back to the session gate, like every other request.
        if (isUnauthorized(error)) queryClient.setQueryData(queryKeys.me, null);
        throw error;
      }
    },
    [queryClient],
  );
  const parseBank = useCallback(
    (text: string) =>
      guard(async () =>
        unwrap(await client.POST('/api/v1/households/{householdId}/bank-messages/parse', { params: { path: { householdId: hid } }, body: { text } })),
      ),
    [client, guard, hid],
  );
  const parseBankBatch = useCallback(
    (text: string) =>
      guard(async () =>
        unwrap(await client.POST('/api/v1/households/{householdId}/bank-messages/parse-batch', { params: { path: { householdId: hid } }, body: { text } })),
      ),
    [client, guard, hid],
  );
  const parseBankBalances = useCallback(
    (text: string) =>
      guard(async () =>
        unwrap(await client.POST('/api/v1/households/{householdId}/bank-balances/parse', { params: { path: { householdId: hid } }, body: { text } })),
      ),
    [client, guard, hid],
  );
  const parseBankPdf = useCallback(
    (pdfBase64: string) =>
      guard(async () =>
        unwrap(
          await client.POST('/api/v1/households/{householdId}/bank-messages/parse-pdf', {
            params: { path: { householdId: hid } },
            body: { pdfBase64 },
          }),
        ),
      ),
    [client, guard, hid],
  );
  const parseReceipt = useCallback(
    (text: string) =>
      guard(async () => unwrap(await client.POST('/api/v1/households/{householdId}/receipts/parse', { params: { path: { householdId: hid } }, body: { text } }))),
    [client, guard, hid],
  );
  const fetchReceipt = useCallback(
    (receiptRef: string) =>
      guard(async () =>
        unwrap(await client.POST('/api/v1/households/{householdId}/receipts/fetch', { params: { path: { householdId: hid } }, body: { receiptRef } })),
      ),
    [client, guard, hid],
  );
  return { parseBank, parseBankBatch, parseBankBalances, parseBankPdf, parseReceipt, fetchReceipt };
}

const ingestKeys = (hid: number) => ['ingest-tokens', hid] as const;

export function useIngestTokens(hid: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: ingestKeys(hid),
    enabled,
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/ingest-tokens', { params: { path: { householdId: hid } } })).items,
  });
}

export function useCreateIngestToken(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (label: string): Promise<IngestTokenCreated> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/ingest-tokens', { params: { path: { householdId: hid } }, body: { label } })),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ingestKeys(hid) });
    },
  });
}

export function useRevokeIngestToken(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (tokenId: number) => {
      unwrap(await client.DELETE('/api/v1/households/{householdId}/ingest-tokens/{tokenId}', { params: { path: { householdId: hid, tokenId } } }));
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ingestKeys(hid) });
    },
  });
}

/** The receipt lines stored with a transaction (contract: listReceiptItems), under the ledger's keys. */
export function useReceiptItems(hid: number, transactionId: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: [...ledgerKeys.all(hid), 'receipt-items', transactionId] as const,
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/transactions/{transactionId}/receipt-items', {
          params: { path: { householdId: hid, transactionId } },
        }),
      ),
  });
}
