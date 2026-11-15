import { useCallback } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { isUnauthorized, unwrap } from '../../api/errors';
import { queryKeys } from '../../api/queries';
import type { components } from '../../api/schema';

export type BankDraft = components['schemas']['BankDraft'];
export type ReceiptDraft = components['schemas']['ReceiptDraft'];

/**
 * The two parse calls, made directly (not through a mutation): the pasted text is sensitive, and a
 * mutation would keep it as its `variables` in the query client. It goes only into this request body
 * — never into a URL, storage or a log.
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
  const parseReceipt = useCallback(
    (text: string) =>
      guard(async () => unwrap(await client.POST('/api/v1/households/{householdId}/receipts/parse', { params: { path: { householdId: hid } }, body: { text } }))),
    [client, guard, hid],
  );
  return { parseBank, parseReceipt };
}
