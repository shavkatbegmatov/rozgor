import { useQuery } from '@tanstack/react-query';
import { useApi } from './ApiContext';
import { unwrap } from './errors';
import { ledgerKeys } from './ledger';

/**
 * Reads of the utilities area (properties, services with their status, recurring rules). Kept apart
 * from the mutations (features/utilities/mutations.ts) because Home and the transaction form use
 * these, and they ship in the initial bundle; everything else loads with the utilities screens.
 *
 * The keys live under ['ledger', hid, …]: a payment recorded anywhere changes a service's status
 * (paid this month) and a rule's next due date, and the ledger refresh after any write covers them.
 */
export const utilityKeys = {
  all: (hid: number) => [...ledgerKeys.all(hid), 'util'] as const,
  properties: (hid: number) => [...ledgerKeys.all(hid), 'util', 'properties'] as const,
  services: (hid: number) => [...ledgerKeys.all(hid), 'util', 'services'] as const,
  readings: (hid: number, serviceId: number) => [...ledgerKeys.all(hid), 'util', 'readings', serviceId] as const,
  rules: (hid: number) => [...ledgerKeys.all(hid), 'util', 'rules'] as const,
};

const hidParams = (householdId: number) => ({ path: { householdId } });

/** All properties, archived included (an old service still needs its property's name); screens filter. */
export function useProperties(hid: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: utilityKeys.properties(hid),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/properties', { params: { ...hidParams(hid), query: { includeArchived: true } } }))
        .items,
    staleTime: 60_000,
    enabled,
  });
}

/** All services with their server-computed status, archived included. */
export function useUtilityServices(hid: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: utilityKeys.services(hid),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/utility-services', { params: { ...hidParams(hid), query: { includeArchived: true } } }),
      ).items,
    staleTime: 30_000,
    enabled,
  });
}

/** Recurring rules, archived included (the server orders them by next due date). */
export function useRecurringRules(hid: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: utilityKeys.rules(hid),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/recurring', { params: { ...hidParams(hid), query: { includeArchived: true } } }))
        .items,
    staleTime: 30_000,
    enabled,
  });
}
