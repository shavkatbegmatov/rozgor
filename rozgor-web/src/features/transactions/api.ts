import { useQuery } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';

/**
 * Reads used only by the lazily loaded transaction form, so they stay out of the initial bundle.
 *
 * The frequent "category + account" pairs come from the member's own expenses, so the key lives
 * under ['ledger', hid, …]: the ledger refresh after any transaction write (create, edit, delete,
 * an offline replay) refreshes them too. Kept in react-query's memory only.
 */
export const frequentKey = (hid: number) => [...ledgerKeys.all(hid), 'frequent'] as const;

/**
 * The quick-entry pairs of the new-expense form (contract: listFrequentExpenses). Kept for half an
 * hour after the form closes (six small pairs): the next form shows them at once instead of pushing
 * the category grid down when the answer arrives; a stale copy is refreshed in the background.
 */
export function useFrequentExpenses(hid: number, enabled: boolean) {
  const { client } = useApi();
  return useQuery({
    queryKey: frequentKey(hid),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/frequent-expenses', { params: { path: { householdId: hid } } })).items,
    staleTime: 60_000,
    gcTime: 30 * 60_000,
    enabled,
  });
}
