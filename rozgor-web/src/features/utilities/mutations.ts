import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { ApiError, unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';
import { refreshForecast, refreshUpcoming } from '../../api/planning';
import { utilityKeys } from '../../api/utilities';
import { nextDueAfter } from './recurring';
import type {
  MeterReading,
  MeterReadingInput,
  Property,
  PropertyInput,
  PropertyPatch,
  RecurringRule,
  RecurringRuleInput,
  RecurringRulePatch,
  Transaction,
  TransactionCreate,
  UtilityService,
  UtilityServiceInput,
  UtilityServicePatch,
} from '../../api/types';

/**
 * Writes of the utilities area (lazy: only the utilities screens load this). As everywhere else, the
 * refresh after a write is never returned from onSuccess: the caller acts on the server's answer at
 * once (navigates, closes a sheet), and the lists refetch in the background (see refreshLedger).
 */
function refresh(queryClient: QueryClient, hid: number) {
  void queryClient.invalidateQueries({ queryKey: utilityKeys.all(hid) });
  // Rules and billing days are the forecast's known payments and «Yaqin toʻlovlar»'s rows.
  void refreshForecast(queryClient, hid);
  void refreshUpcoming(queryClient, hid);
}

const replaceIn = <T extends { id: number }>(list: T[] | undefined, item: T) =>
  list ? (list.some((x) => x.id === item.id) ? list.map((x) => (x.id === item.id ? item : x)) : [...list, item]) : list;

export function useMeterReadings(hid: number, serviceId: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: utilityKeys.readings(hid, serviceId),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/utility-services/{serviceId}/readings', {
          params: { path: { householdId: hid, serviceId }, query: { limit: 120 } },
        }),
      ).items,
    enabled: enabled && Number.isSafeInteger(serviceId) && serviceId > 0,
  });
}

// ── Properties ─────────────────────────────────────────────────────────────

export function useCreateProperty(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: PropertyInput): Promise<Property> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/properties', { params: { path: { householdId: hid } }, body })),
    onSuccess: (saved) => {
      queryClient.setQueryData<Property[]>(utilityKeys.properties(hid), (list) => replaceIn(list, saved));
      refresh(queryClient, hid);
    },
  });
}

export function useUpdateProperty(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: PropertyPatch }): Promise<Property> =>
      unwrap(await client.PATCH('/api/v1/households/{householdId}/properties/{propertyId}', { params: { path: { householdId: hid, propertyId: id } }, body })),
    onSuccess: (saved) => {
      queryClient.setQueryData<Property[]>(utilityKeys.properties(hid), (list) => replaceIn(list, saved));
      refresh(queryClient, hid);
    },
  });
}

// ── Services ───────────────────────────────────────────────────────────────

export function useCreateService(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: UtilityServiceInput): Promise<UtilityService> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/utility-services', { params: { path: { householdId: hid } }, body })),
    onSuccess: (saved) => {
      queryClient.setQueryData<UtilityService[]>(utilityKeys.services(hid), (list) => replaceIn(list, saved));
      refresh(queryClient, hid);
    },
  });
}

export function useUpdateService(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: UtilityServicePatch }): Promise<UtilityService> =>
      unwrap(
        await client.PATCH('/api/v1/households/{householdId}/utility-services/{serviceId}', { params: { path: { householdId: hid, serviceId: id } }, body }),
      ),
    onSuccess: (saved) => {
      queryClient.setQueryData<UtilityService[]>(utilityKeys.services(hid), (list) => replaceIn(list, saved));
      refresh(queryClient, hid);
    },
  });
}

// ── Readings ───────────────────────────────────────────────────────────────

export function useSaveReading(hid: number, serviceId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number | null; body: MeterReadingInput }): Promise<MeterReading> =>
      unwrap(
        id === null
          ? await client.POST('/api/v1/households/{householdId}/utility-services/{serviceId}/readings', { params: { path: { householdId: hid, serviceId } }, body })
          : await client.PATCH('/api/v1/households/{householdId}/utility-services/{serviceId}/readings/{readingId}', {
              params: { path: { householdId: hid, serviceId, readingId: id } },
              body,
            }),
      ),
    onSuccess: (saved) => {
      queryClient.setQueryData<MeterReading[]>(utilityKeys.readings(hid, serviceId), (list) =>
        replaceIn(list, saved)?.sort((a, b) => (a.readingOn < b.readingOn ? 1 : a.readingOn > b.readingOn ? -1 : 0)),
      );
      refresh(queryClient, hid);
    },
  });
}

export function useDeleteReading(hid: number, serviceId: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (readingId: number) => {
      unwrap(
        await client.DELETE('/api/v1/households/{householdId}/utility-services/{serviceId}/readings/{readingId}', {
          params: { path: { householdId: hid, serviceId, readingId } },
        }),
      );
    },
    onSuccess: (_void, readingId) => {
      queryClient.setQueryData<MeterReading[]>(utilityKeys.readings(hid, serviceId), (list) => list?.filter((r) => r.id !== readingId));
      refresh(queryClient, hid);
    },
  });
}

/** The photo lives in Telegram; the bot sends it to the asking user (202). */
export function useSendReadingPhoto(hid: number, serviceId: number) {
  const { client } = useApi();
  return useMutation({
    mutationFn: async (readingId: number) => {
      unwrap(
        await client.POST('/api/v1/households/{householdId}/utility-services/{serviceId}/readings/{readingId}/send-photo', {
          params: { path: { householdId: hid, serviceId, readingId } },
        }),
      );
    },
  });
}

// ── Recurring rules ────────────────────────────────────────────────────────

export function useCreateRule(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: RecurringRuleInput): Promise<RecurringRule> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/recurring', { params: { path: { householdId: hid } }, body })),
    onSuccess: (saved) => {
      queryClient.setQueryData<RecurringRule[]>(utilityKeys.rules(hid), (list) => replaceIn(list, saved));
      refresh(queryClient, hid);
    },
  });
}

export function useUpdateRule(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: RecurringRulePatch }): Promise<RecurringRule> =>
      unwrap(await client.PATCH('/api/v1/households/{householdId}/recurring/{ruleId}', { params: { path: { householdId: hid, ruleId: id } }, body })),
    onSuccess: (saved) => {
      queryClient.setQueryData<RecurringRule[]>(utilityKeys.rules(hid), (list) => replaceIn(list, saved));
      refresh(queryClient, hid);
    },
  });
}

/**
 * "Oʻtkazib yuborish" for the due date the user saw (`dueOn`): the server skips only while the rule is
 * still on that date, so a second tap cannot skip the next period too.
 */
export function useSkipRule(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, dueOn }: { id: number; dueOn: string }): Promise<RecurringRule> =>
      unwrap(
        await client.POST('/api/v1/households/{householdId}/recurring/{ruleId}/skip', {
          params: { path: { householdId: hid, ruleId: id } },
          body: { dueOn },
        }),
      ),
    onSuccess: (saved) => {
      queryClient.setQueryData<RecurringRule[]>(utilityKeys.rules(hid), (list) => replaceIn(list, saved));
      refresh(queryClient, hid);
    },
  });
}

export interface RulePayment {
  transaction: Transaction;
  /** 200: this due date had been paid already (by anyone, or an earlier attempt) — nothing new was written. */
  alreadyPaid: boolean;
}

/** The rule as it is once `dueOn` is paid: moved one period on, unless it already moved past it. */
export function advancedRule(rule: RecurringRule, dueOn: string, paidAt: string): RecurringRule {
  return rule.nextDueOn === dueOn ? { ...rule, nextDueOn: nextDueAfter(rule), lastPaidAt: paidAt } : rule;
}

/**
 * "Toʻladim": the payment of a rule's due date. The body names the due date (`recurringDueOn`), and
 * on success the rule is moved on in the cache at once — the list never offers the same date again
 * while its refetch is on the way (or failed). A 409 (the date was skipped, or the rule changed)
 * refreshes the rules so the screen shows where the rule stands.
 */
export function usePayRule(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: TransactionCreate & { recurringRuleId: number; recurringDueOn: string }): Promise<RulePayment> => {
      const result = await client.POST('/api/v1/households/{householdId}/transactions', { params: { path: { householdId: hid } }, body });
      return { transaction: unwrap(result), alreadyPaid: result.response.status === 200 };
    },
    onSuccess: ({ transaction }, body) => {
      queryClient.setQueryData<RecurringRule[]>(utilityKeys.rules(hid), (list) =>
        list?.map((r) => (r.id === body.recurringRuleId ? advancedRule(r, body.recurringDueOn, transaction.createdAt) : r)),
      );
      void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
    },
    onError: (error) => {
      if (error instanceof ApiError && error.code === 'conflict') void queryClient.invalidateQueries({ queryKey: utilityKeys.rules(hid) });
    },
  });
}
