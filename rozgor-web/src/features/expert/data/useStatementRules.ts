/**
 * "Izoh qoidalari" (`listStatementRules` and its writes) for the bank statement dialog. Only the
 * statement's lazy chunk imports this file, so nothing of it reaches the initial bundle.
 *
 * The rules live in the query cache only — never in browser storage — under their own key: they are
 * not money, so a save of the draft does not read them again. Logout drops every query but `config`
 * and `me` (api/queries.ts, `useLogout`), these with them. Each write puts the server's answer into
 * the cache; a refusal reads the list again (it may mean the list moved: a rule deleted elsewhere).
 */
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useMemo } from 'react';
import { useApi } from '../../../api/ApiContext';
import { ApiError, unwrap } from '../../../api/errors';
import type { StatementRule, StatementRuleInput, StatementRuleUpdate } from '../../../api/types';

export const statementRuleKeys = {
  list: (hid: number) => ['statementRules', hid] as const,
};

export function useStatementRules(hid: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: statementRuleKeys.list(hid),
    queryFn: async ({ signal }): Promise<StatementRule[]> =>
      unwrap(await client.GET('/api/v1/households/{householdId}/statement-rules', { params: { path: { householdId: hid } }, signal })).items,
  });
}

/** In id order, as the server lists them. */
const byId = (a: StatementRule, b: StatementRule) => a.id - b.id;

export interface StatementRuleActions {
  /** Adds a rule, or replaces the target of the same one (the server's upsert). */
  save: (body: StatementRuleInput) => Promise<StatementRule>;
  update: (id: number, body: StatementRuleUpdate) => Promise<StatementRule>;
  remove: (id: number) => Promise<void>;
}

export function useStatementRuleActions(hid: number): StatementRuleActions {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMemo(() => {
    const key = statementRuleKeys.list(hid);
    const put = (rule: StatementRule) => {
      queryClient.setQueryData<StatementRule[]>(key, (list) => [...(list ?? []).filter((r) => r.id !== rule.id), rule].sort(byId));
      return rule;
    };
    const refused = (error: unknown): never => {
      void queryClient.invalidateQueries({ queryKey: key });
      throw error;
    };
    const path = { householdId: hid };
    return {
      save: async (body) => {
        try {
          return put(unwrap(await client.POST('/api/v1/households/{householdId}/statement-rules', { params: { path }, body })));
        } catch (error) {
          return refused(error);
        }
      },
      update: async (id, body) => {
        try {
          return put(unwrap(await client.PATCH('/api/v1/households/{householdId}/statement-rules/{ruleId}', { params: { path: { ...path, ruleId: id } }, body })));
        } catch (error) {
          return refused(error);
        }
      },
      remove: async (id) => {
        const drop = () => queryClient.setQueryData<StatementRule[]>(key, (list) => list?.filter((r) => r.id !== id));
        try {
          unwrap(await client.DELETE('/api/v1/households/{householdId}/statement-rules/{ruleId}', { params: { path: { ...path, ruleId: id } } }));
          drop();
        } catch (error) {
          // Already gone (deleted elsewhere): what was asked for holds.
          if (error instanceof ApiError && error.status === 404) drop();
          else refused(error);
        }
      },
    };
  }, [client, queryClient, hid]);
}
