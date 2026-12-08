/**
 * Every transaction of the period, read page after page (`listTransactions`, 100 at a time, one
 * request after another — the server is small). Lives under ['ledger', hid, …] like everything money
 * touches, so a write anywhere in the app refreshes it. The previous rows stay on screen while a
 * refetch or a new period loads. More than MAX_ROWS rows is refused: the period must be narrowed.
 */
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useApi } from '../../../api/ApiContext';
import { unwrap } from '../../../api/errors';
import { ledgerKeys } from '../../../api/ledger';
import type { Transaction, TransactionPage } from '../../../api/types';

export const PAGE_LIMIT = 100;
export const MAX_ROWS = 20_000;

/** Thrown when the period holds more than MAX_ROWS transactions. */
export class TooManyRowsError extends Error {
  constructor() {
    super('too_many_rows');
    this.name = 'TooManyRowsError';
  }
}

export const expertKey = (hid: number, from: string, to: string) => [...ledgerKeys.all(hid), 'expert', from, to] as const;

export function useExpertData(hid: number, bounds: { from: string; to: string }) {
  const { client } = useApi();
  const [loaded, setLoaded] = useState(0);
  const query = useQuery({
    queryKey: expertKey(hid, bounds.from, bounds.to),
    queryFn: async ({ signal }) => {
      const rows: Transaction[] = [];
      let cursor: string | null = null;
      setLoaded(0);
      do {
        if (signal.aborted) throw new DOMException('aborted', 'AbortError');
        const page: TransactionPage = unwrap(
          await client.GET('/api/v1/households/{householdId}/transactions', {
            params: { path: { householdId: hid }, query: { from: bounds.from, to: bounds.to, limit: PAGE_LIMIT, ...(cursor ? { cursor } : {}) } },
            signal,
          }),
        );
        rows.push(...page.items);
        if (rows.length > MAX_ROWS) throw new TooManyRowsError();
        setLoaded(rows.length);
        cursor = page.nextCursor ?? null;
      } while (cursor);
      return rows;
    },
    placeholderData: keepPreviousData,
    staleTime: 30_000,
    retry: (count, error) => !(error instanceof TooManyRowsError) && count < 1,
  });
  return { ...query, loaded };
}
