import { useQuery, type QueryClient } from '@tanstack/react-query';
import { useApi } from './ApiContext';
import { unwrap } from './errors';
import { ledgerKeys } from './ledger';

/**
 * Reads of the planning area that Home needs (budgets for "bugun yana … sarflash mumkin", the
 * month-end forecast, «Yaqin toʻlovlar», the rates for "≈ … soʻm"), so they ship in the initial
 * bundle; the rest lives in features/planning/api.ts.
 *
 * Budgets, goals and analytics are computed from postings and balances, so their keys live under
 * ['ledger', hid, …]: the ledger refresh after any transaction write covers them too.
 */
export const planKeys = {
  all: (hid: number) => [...ledgerKeys.all(hid), 'plan'] as const,
  /** Every budget list (any month, with or without the archived ones). */
  budgetLists: (hid: number) => [...ledgerKeys.all(hid), 'plan', 'budgets'] as const,
  budgets: (hid: number, month: string, archived = false) => [...ledgerKeys.all(hid), 'plan', 'budgets', month, archived] as const,
  /** Suggestions from the three months before `month` (the current one): a new month asks afresh. */
  budgetSuggestions: (hid: number, month: string) => [...ledgerKeys.all(hid), 'plan', 'budgetSuggestions', month] as const,
  goals: (hid: number, archived: boolean) => [...ledgerKeys.all(hid), 'plan', 'goals', archived] as const,
  monthly: (hid: number, from: string, to: string) => [...ledgerKeys.all(hid), 'plan', 'monthly', from, to] as const,
  breakdown: (hid: number, by: string, from: string, to: string) => [...ledgerKeys.all(hid), 'plan', 'breakdown', by, from, to] as const,
  unusual: (hid: number, month: string) => [...ledgerKeys.all(hid), 'plan', 'unusual', month] as const,
  year: (hid: number, year: number) => [...ledgerKeys.all(hid), 'plan', 'year', year] as const,
  /** «Oila boyligi»: the last `months` month-ends (balances and debts — both under the ledger prefix). */
  netWorth: (hid: number, months: number) => [...ledgerKeys.all(hid), 'plan', 'netWorth', months] as const,
  /** The current month's forecast (the server's "today"; no parameters). */
  forecast: (hid: number) => [...ledgerKeys.all(hid), 'plan', 'forecast'] as const,
  /** «Yaqin toʻlovlar», every window (Home's week and the screen's choice). */
  upcomingAll: (hid: number) => [...ledgerKeys.all(hid), 'plan', 'upcoming'] as const,
  /** «Yaqin toʻlovlar» from the server's today through `days − 1` days on. */
  upcoming: (hid: number, days: number) => [...ledgerKeys.all(hid), 'plan', 'upcoming', days] as const,
  chat: (hid: number) => ['chat', hid] as const,
  rates: ['rates'] as const,
};

/**
 * Budgets with their spending in `month` (YYYY-MM, household zone). The server returns active
 * budgets only unless `includeArchived` is asked for (the Budgets screen does, to offer restoring).
 */
export function useBudgets(hid: number, month: string, enabled = true, includeArchived = false) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.budgets(hid, month, includeArchived),
    queryFn: async () =>
      unwrap(
        await client.GET('/api/v1/households/{householdId}/budgets', {
          params: { path: { householdId: hid }, query: includeArchived ? { month, includeArchived } : { month } },
        }),
      ).items,
    staleTime: 15_000,
    enabled,
  });
}

/** Latest Central Bank rates (soʻm per unit, decimal strings). Display only; fetched when a screen needs them. */
export function useRates(enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.rates,
    queryFn: async () => unwrap(await client.GET('/api/v1/rates')),
    staleTime: 60 * 60_000,
    enabled,
  });
}

/**
 * Where this month's spending is heading (getSpendingForecast): spent, a pace for the days left and
 * the known payments still due, per currency. Any reader of the ledger; never asked for a child.
 */
export function useSpendingForecast(hid: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.forecast(hid),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/budgets/forecast', { params: { path: { householdId: hid } } })),
    staleTime: 30_000,
    enabled,
  });
}

/**
 * Marks the forecast stale after a write outside the ledger that changes it: a general limit, a
 * recurring rule, a utility service or a decision on a family circle's payment of a bill.
 * Transaction writes need nothing more — the ledger refresh covers it.
 */
export function refreshForecast(queryClient: QueryClient, hid: number) {
  return queryClient.invalidateQueries({ queryKey: planKeys.forecast(hid) });
}

/**
 * «Yaqin toʻlovlar» (listUpcomingPayments): what falls due from today through `days − 1` days on and
 * what is overdue — recurring rules, utility bills, debts, pocket money, gap rounds. Home asks for a
 * week, the screen for its chosen window. Any reader of the ledger; never asked for a child (403).
 */
export function useUpcomingPayments(hid: number, days: number, enabled = true) {
  const { client } = useApi();
  return useQuery({
    queryKey: planKeys.upcoming(hid, days),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}/upcoming', { params: { path: { householdId: hid }, query: { days } } })),
    staleTime: 30_000,
    // Another window keeps the list on screen until its own arrives — never another household's.
    placeholderData: (previous, previousQuery) => (previousQuery?.queryKey[1] === hid ? previous : undefined),
    enabled,
  });
}

/**
 * Marks «Yaqin toʻlovlar» stale after a write outside the ledger that changes it: a recurring rule, a
 * utility service, a decision on a family circle's payment of a bill, a pocket-money rule, a gap.
 * Without `hid` (a circle write: which of the user's households it touches is not known there) every
 * household's list. Transaction and debt writes need nothing more — the ledger refresh covers it.
 */
export function refreshUpcoming(queryClient: QueryClient, hid?: number) {
  if (hid !== undefined) return queryClient.invalidateQueries({ queryKey: planKeys.upcomingAll(hid) });
  return queryClient.invalidateQueries({ predicate: ({ queryKey: k }) => k[0] === 'ledger' && k[2] === 'plan' && k[3] === 'upcoming' });
}
