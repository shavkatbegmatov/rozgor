import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { ApiError, unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';
import { refreshUpcoming } from '../../api/planning';
import type { PocketMoneyPayment, PocketMoneyRule, PocketMoneyRuleInput, PocketMoneyRulePatch } from '../../api/types';

/**
 * Pocket-money rules (lazy: only the pocket-money screens load this). The key lives under
 * ['ledger', hid, …], so the ledger refresh after any write (a transfer edited or deleted elsewhere)
 * also refreshes the rules, and a payment here refreshes accounts and transactions in one go.
 */
export const pocketKeys = {
  rules: (hid: number) => [...ledgerKeys.all(hid), 'pocket'] as const,
};

const replaceIn = (list: PocketMoneyRule[] | undefined, item: PocketMoneyRule) =>
  list ? (list.some((x) => x.id === item.id) ? list.map((x) => (x.id === item.id ? item : x)) : [...list, item]) : list;

function store(queryClient: QueryClient, hid: number, saved: PocketMoneyRule) {
  queryClient.setQueryData<PocketMoneyRule[]>(pocketKeys.rules(hid), (list) => replaceIn(list, saved));
  void queryClient.invalidateQueries({ queryKey: pocketKeys.rules(hid) });
  // A rule's amount, schedule and state are «Yaqin toʻlovlar»'s pocket-money rows.
  void refreshUpcoming(queryClient, hid);
}

/** All rules, archived included (the edit screen can bring one back); screens filter. */
export function usePocketRules(hid: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: pocketKeys.rules(hid),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/pocket-money', { params: { path: { householdId: hid }, query: { includeArchived: true } } })).items,
    staleTime: 30_000,
    enabled,
  });
}

export function useCreatePocketRule(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: PocketMoneyRuleInput): Promise<PocketMoneyRule> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/pocket-money', { params: { path: { householdId: hid } }, body })),
    onSuccess: (saved) => store(queryClient, hid, saved),
  });
}

export function useUpdatePocketRule(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: PocketMoneyRulePatch }): Promise<PocketMoneyRule> =>
      unwrap(await client.PATCH('/api/v1/households/{householdId}/pocket-money/{ruleId}', { params: { path: { householdId: hid, ruleId: id } }, body })),
    onSuccess: (saved) => store(queryClient, hid, saved),
  });
}

export interface PocketPayResult {
  payment: PocketMoneyPayment;
  /** 200: this due date had been paid already (by anyone, or an earlier tap) — nothing new was written. */
  alreadyPaid: boolean;
}

/**
 * "Oʻtkazish" for the due date the user saw (`dueOn`): the server writes one transfer for it, a repeat
 * returns that same transfer (200), and a date that was skipped or changed meanwhile is a 409. On
 * success the rule is replaced from the answer at once and the ledger (accounts, history) refreshes;
 * a 409 refreshes the rules so the screen shows where the rule stands. `skipEarlier` ("Faqat
 * oxirgisini"): `dueOn` is the rule's `latestDueOn` and the earlier due dates are skipped with it.
 */
export function usePayPocket(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, dueOn, skipEarlier = false }: { id: number; dueOn: string; skipEarlier?: boolean }): Promise<PocketPayResult> => {
      const result = await client.POST('/api/v1/households/{householdId}/pocket-money/{ruleId}/pay', {
        params: { path: { householdId: hid, ruleId: id } },
        body: skipEarlier ? { dueOn, skipEarlier } : { dueOn },
      });
      return { payment: unwrap(result), alreadyPaid: result.response.status === 200 };
    },
    onSuccess: ({ payment }) => {
      queryClient.setQueryData<PocketMoneyRule[]>(pocketKeys.rules(hid), (list) => replaceIn(list, payment.rule));
      void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
    },
    onError: (error) => {
      if (error instanceof ApiError && error.code === 'conflict') void queryClient.invalidateQueries({ queryKey: pocketKeys.rules(hid) });
    },
  });
}

/** "Oʻtkazib yuborish" for the due date the user saw: moves only while the rule is still on it. */
export function useSkipPocket(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, dueOn }: { id: number; dueOn: string }): Promise<PocketMoneyRule> =>
      unwrap(
        await client.POST('/api/v1/households/{householdId}/pocket-money/{ruleId}/skip', {
          params: { path: { householdId: hid, ruleId: id } },
          body: { dueOn },
        }),
      ),
    onSuccess: (saved) => store(queryClient, hid, saved),
    onError: (error) => {
      if (error instanceof ApiError && error.code === 'conflict') void queryClient.invalidateQueries({ queryKey: pocketKeys.rules(hid) });
    },
  });
}
