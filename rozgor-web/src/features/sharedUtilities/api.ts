import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { ApiError, unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';
import { refreshForecast, refreshUpcoming } from '../../api/planning';
import type { ServiceCircleShare, SharedUtilitiesList, SharedUtilityPayment, SharedUtilityPaymentCreate } from '../../api/types';
import { utilityKeys } from '../../api/utilities';

/**
 * Xonadonlararo kommunal reads and writes (lazy chunks). The circle's list lives under
 * ['circles', id, 'shared-utilities']; a service's sharing under the household's ledger keys (so a
 * ledger refresh covers it, and a decision refreshes the service's status there too). A payment is
 * also an expense in the payer's ledger: that ledger is refreshed after paying.
 */
export const sharedKeys = {
  circle: (circleId: number) => ['circles', circleId, 'shared-utilities'] as const,
  service: (hid: number, serviceId: number) => [...utilityKeys.all(hid), 'circle-shares', serviceId] as const,
};

function refreshAfterDecision(queryClient: QueryClient, payment: SharedUtilityPayment) {
  void queryClient.invalidateQueries({ queryKey: sharedKeys.circle(payment.circleId) });
  // The service household's status (sharedPaidThisMonthMinor) and its sharing screen, and its
  // forecast and «Yaqin toʻlovlar»: a confirmed payment closes the month's bill there.
  void queryClient.invalidateQueries({ queryKey: utilityKeys.all(payment.serviceHouseholdId) });
  void refreshForecast(queryClient, payment.serviceHouseholdId);
  void refreshUpcoming(queryClient, payment.serviceHouseholdId);
}

export function useSharedUtilities(circleId: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: sharedKeys.circle(circleId),
    queryFn: async (): Promise<SharedUtilitiesList> =>
      unwrap(await client.GET('/api/v1/circles/{circleId}/shared-utilities', { params: { path: { circleId } } })),
    staleTime: 15_000,
    enabled,
  });
}

export function useServiceShares(hid: number, serviceId: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: sharedKeys.service(hid, serviceId),
    queryFn: async (): Promise<ServiceCircleShare[]> =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/utility-services/{serviceId}/circle-shares', {
          params: { path: { householdId: hid, serviceId } },
        }),
      ).items,
    staleTime: 15_000,
    enabled,
  });
}

/** Share (`shared: true`, optionally with `showAmount`) or stop sharing a service with a circle. */
export function useSetServiceShared(hid: number, serviceId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ circleId, shared, showAmount }: { circleId: number; shared: boolean; showAmount?: boolean }) => {
      const params = { params: { path: { householdId: hid, serviceId, circleId } } };
      if (shared) {
        unwrap(
          await client.PUT('/api/v1/households/{householdId}/utility-services/{serviceId}/circle-shares/{circleId}', {
            ...params,
            ...(showAmount !== undefined ? { body: { showAmount } } : {}),
          }),
        );
      } else unwrap(await client.DELETE('/api/v1/households/{householdId}/utility-services/{serviceId}/circle-shares/{circleId}', params));
    },
    onSettled: (_v, _e, { circleId }) => {
      void queryClient.invalidateQueries({ queryKey: sharedKeys.service(hid, serviceId) });
      void queryClient.invalidateQueries({ queryKey: sharedKeys.circle(circleId) });
    },
  });
}

export function usePaySharedUtility(circleId: number, shareId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    // 200 instead of 201: this `clientId` was saved before — the payment saved then comes back.
    mutationFn: async (body: SharedUtilityPaymentCreate): Promise<SharedUtilityPayment> =>
      unwrap(await client.POST('/api/v1/circles/{circleId}/shared-utilities/{shareId}/payments', { params: { path: { circleId, shareId } }, body })),
    onSuccess: (payment) => {
      void queryClient.invalidateQueries({ queryKey: sharedKeys.circle(circleId) });
      void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(payment.payerHouseholdId) });
    },
    onError: (error) => {
      if (error instanceof ApiError && (error.status === 404 || error.code === 'archived')) void queryClient.invalidateQueries({ queryKey: sharedKeys.circle(circleId) });
    },
  });
}

/** Withdraw a pending payment of mine: only the circle record goes, the expense stays in my ledger. */
export function useWithdrawUtilityPayment() {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (payment: SharedUtilityPayment) => {
      unwrap(
        await client.DELETE('/api/v1/circles/{circleId}/utility-payments/{paymentId}', {
          params: { path: { circleId: payment.circleId, paymentId: payment.id } },
        }),
      );
    },
    onSettled: (_r, _e, payment) => refreshAfterDecision(queryClient, payment),
  });
}

export function useDecideUtilityPayment() {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    // `updatedAt`: the payment as shown — decided elsewhere since (the bot, another adult) → 409.
    mutationFn: async ({ payment, accept }: { payment: SharedUtilityPayment; accept: boolean }): Promise<SharedUtilityPayment> =>
      unwrap(
        await client.POST('/api/v1/circles/{circleId}/utility-payments/{paymentId}/confirm', {
          params: { path: { circleId: payment.circleId, paymentId: payment.id } },
          body: { accept, updatedAt: payment.updatedAt },
        }),
      ),
    onSettled: (_r, _e, { payment }) => refreshAfterDecision(queryClient, payment),
  });
}
