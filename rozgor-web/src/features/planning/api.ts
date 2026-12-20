import { useMemo } from 'react';
import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { unwrap } from '../../api/errors';
import { ledgerKeys } from '../../api/ledger';
import { planKeys, refreshForecast } from '../../api/planning';
import type { BreakdownBy, Budget, BudgetInput, BudgetPatch, Goal, GoalCreate, GoalUpdate, HouseholdChat, HouseholdChatPatch } from '../../api/types';
import type { ExportFormat } from './exportModel';

/**
 * Planning reads and writes used only by the lazily loaded planning screens. As everywhere else,
 * the refresh after a write is never returned from onSuccess: the caller acts on the server's answer
 * at once (closes a sheet, navigates), and the lists refetch in the background.
 */
const hidPath = (householdId: number) => ({ path: { householdId } });

function refreshPlan(queryClient: QueryClient, hid: number) {
  void queryClient.invalidateQueries({ queryKey: planKeys.all(hid) });
}

// ── Reads ──────────────────────────────────────────────────────────────────

export function useGoals(hid: number, includeArchived = false, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.goals(hid, includeArchived),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/goals', { params: { ...hidPath(hid), query: { includeArchived } } })).items,
    staleTime: 15_000,
    enabled,
  });
}

/** Expense and income per month and currency; months without transactions are absent. */
export function useMonthlyAnalytics(hid: number, from: string, to: string) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.monthly(hid, from, to),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/analytics/monthly', { params: { ...hidPath(hid), query: { from, to } } })).items,
    staleTime: 30_000,
  });
}

export function useBreakdown(hid: number, by: BreakdownBy, from: string, to: string) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.breakdown(hid, by, from, to),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/analytics/breakdown', { params: { ...hidPath(hid), query: { by, from, to } } })).items,
    staleTime: 30_000,
  });
}

/**
 * Categories spent clearly more than usual in `month` (YYYY-MM, household zone), compared with the three
 * months before (only days 1–N of each in the current month). Under planKeys, so any ledger write
 * refreshes it like the other analytics.
 */
export function useUnusualSpending(hid: number, month: string) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.unusual(hid, month),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/analytics/unusual', { params: { ...hidPath(hid), query: { month } } })),
    staleTime: 30_000,
  });
}

/**
 * «Yil yakuni»: one calendar year (household zone) — up to today for the current year — with the same
 * days of the year before for comparison. Under planKeys, so any ledger write refreshes it. Switching
 * years keeps the previous year on screen (marked as a placeholder) until the next one arrives, so the
 * page does not collapse into a spinner and jump; never across households.
 */
export function useYearSummary(hid: number, year: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.year(hid, year),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/analytics/year', { params: { ...hidPath(hid), query: { year } } })),
    placeholderData: (previous, previousQuery) => (previousQuery?.queryKey[1] === hid ? previous : undefined),
    staleTime: 30_000,
  });
}

/**
 * «Oila boyligi»: the household's accounts and external debts at the end of each of the last `months`
 * months (the current one up to today). Under planKeys, so a transaction, debt or account write
 * refreshes it (all three invalidate the ledger prefix). Another window keeps the previous one on
 * screen (marked as a placeholder) until it arrives; never across households.
 */
export function useNetWorth(hid: number, months: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.netWorth(hid, months),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/analytics/net-worth', { params: { ...hidPath(hid), query: { months } } })),
    placeholderData: (previous, previousQuery) => (previousQuery?.queryKey[1] === hid ? previous : undefined),
    staleTime: 30_000,
  });
}

/**
 * Budget suggestions from the three whole months before `month` — the current month (household zone);
 * the server reads the month itself, `month` only keys the cache so a new month asks afresh. Under
 * planKeys, so any ledger write refreshes it. A helper: the screen shows nothing while it loads or fails.
 */
export function useBudgetSuggestions(hid: number, month: string, enabled: boolean) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.budgetSuggestions(hid, month),
    queryFn: async () => unwrap(await client.GET('/api/v1/households/{householdId}/budgets/suggestions', { params: hidPath(hid) })),
    staleTime: 30_000,
    enabled,
  });
}

export function useHouseholdChat(hid: number, enabled: boolean) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.chat(hid),
    queryFn: async () => unwrap(await client.GET('/api/v1/households/{householdId}/chat', { params: hidPath(hid) })).chat,
    enabled,
  });
}

// ── Budgets ────────────────────────────────────────────────────────────────

export function useCreateBudget(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: BudgetInput): Promise<Budget> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/budgets', { params: hidPath(hid), body })),
    onSuccess: () => refreshPlan(queryClient, hid),
  });
}

/**
 * Several budgets in a row («Tanlanganlarni qoʻyish»): the same createBudget call, one budget at a time,
 * but without a refresh after each one — the caller refreshes the budget lists once, at the end.
 */
export function useBudgetWriter(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMemo(
    () => ({
      create: async (body: BudgetInput): Promise<Budget> =>
        unwrap(await client.POST('/api/v1/households/{householdId}/budgets', { params: hidPath(hid), body })),
      /**
       * Refetches every budget list (any month) and the forecast (it compares with the general limit);
       * settles, never rejects, when the ones on screen are back.
       */
      refresh: async (): Promise<void> => {
        await Promise.all([queryClient.invalidateQueries({ queryKey: planKeys.budgetLists(hid) }), refreshForecast(queryClient, hid)]);
      },
    }),
    [client, queryClient, hid],
  );
}

export function useUpdateBudget(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: BudgetPatch }): Promise<Budget> =>
      unwrap(await client.PATCH('/api/v1/households/{householdId}/budgets/{budgetId}', { params: { path: { householdId: hid, budgetId: id } }, body })),
    onSuccess: () => refreshPlan(queryClient, hid),
  });
}

// ── Goals ──────────────────────────────────────────────────────────────────

export function useCreateGoal(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: GoalCreate): Promise<Goal> =>
      unwrap(await client.POST('/api/v1/households/{householdId}/goals', { params: hidPath(hid), body })),
    onSuccess: (goal) => {
      queryClient.setQueryData<Goal[]>(planKeys.goals(hid, false), (list) => (list ? [...list.filter((g) => g.id !== goal.id), goal] : list));
      // A new savings account may have been opened with it: accounts refresh too.
      void queryClient.invalidateQueries({ queryKey: ledgerKeys.all(hid) });
    },
  });
}

export function useUpdateGoal(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: number; body: GoalUpdate }): Promise<Goal> =>
      unwrap(await client.PATCH('/api/v1/households/{householdId}/goals/{goalId}', { params: { path: { householdId: hid, goalId: id } }, body })),
    onSuccess: (goal) => {
      for (const archived of [false, true]) {
        queryClient.setQueryData<Goal[]>(planKeys.goals(hid, archived), (list) =>
          list ? list.map((g) => (g.id === goal.id ? goal : g)).filter((g) => archived || !g.archived) : list,
        );
      }
      refreshPlan(queryClient, hid);
    },
  });
}

// ── Telegram group ─────────────────────────────────────────────────────────

export function useUpdateHouseholdChat(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: HouseholdChatPatch): Promise<HouseholdChat> =>
      unwrap(await client.PATCH('/api/v1/households/{householdId}/chat', { params: hidPath(hid), body })),
    onSuccess: (chat) => queryClient.setQueryData(planKeys.chat(hid), chat),
  });
}

export function useUnlinkHouseholdChat(hid: number) {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      unwrap(await client.DELETE('/api/v1/households/{householdId}/chat', { params: hidPath(hid) }));
    },
    onSuccess: () => queryClient.setQueryData(planKeys.chat(hid), null),
  });
}

// ── Exports ────────────────────────────────────────────────────────────────

/** The transactions of `[from, to)` as an Excel or CSV Blob (the session travels as usual: cookie or Bearer). */
export function useFetchTransactions(hid: number) {
  const { client } = useApi();
  return async (from: string, to: string, format: ExportFormat): Promise<Blob> => {
    const params = { ...hidPath(hid), query: { from, to } };
    return unwrap(
      format === 'xlsx'
        ? await client.GET('/api/v1/households/{householdId}/export/transactions.xlsx', { params, parseAs: 'blob' })
        : await client.GET('/api/v1/households/{householdId}/export/transactions.csv', { params, parseAs: 'blob' }),
    );
  };
}

/**
 * Asks the bot to send the same file to the user as a document (202: queued; 503: the bot is not
 * configured; 429: asked too often). The answer has no body worth reading.
 */
export function useSendTransactions(hid: number) {
  const { client } = useApi();
  return async (from: string, to: string, format: ExportFormat): Promise<void> => {
    unwrap(
      await client.POST('/api/v1/households/{householdId}/export/transactions/send', { params: hidPath(hid), body: { from, to, format }, parseAs: 'text' }),
    );
  };
}

export function useFetchHouseholdCopy(hid: number) {
  const { client } = useApi();
  return async (): Promise<Blob> =>
    unwrap(await client.GET('/api/v1/households/{householdId}/export/household.json', { params: hidPath(hid), parseAs: 'blob' }));
}
