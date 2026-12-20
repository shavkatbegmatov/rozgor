import { useCallback } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { isUnauthorized, unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';
import { queryKeys } from '../../api/queries';
import type { components } from '../../api/schema';

export type BankDraft = components['schemas']['BankDraft'];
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
  return { parseBank, parseBankPdf, parseReceipt, fetchReceipt };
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
