import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useApi } from './ApiContext';
import { isUnauthorized, unwrap } from './errors';
import type { HouseholdDetail, Locale, MeResponse, User } from './types';
import { wipeOfflineData } from '../offline/wipe';
import { clearDrafts } from '../features/expert/data/logout';
import { isOnline } from '../offline/online';

export const queryKeys = {
  config: ['config'] as const,
  me: ['me'] as const,
  household: (id: number) => ['household', id] as const,
};

export function useConfig() {
  const { client } = useApi();
  return useQuery({
    queryKey: queryKeys.config,
    queryFn: async () => unwrap(await client.GET('/api/v1/config')),
    staleTime: Infinity,
  });
}

/** The session gate: `null` means "not signed in" (401), never an error. */
export function useMe() {
  const { client } = useApi();
  return useQuery<MeResponse | null>({
    queryKey: queryKeys.me,
    queryFn: async () => {
      try {
        return unwrap(await client.GET('/api/v1/me'));
      } catch (err) {
        if (isUnauthorized(err)) return null;
        throw err;
      }
    },
    staleTime: 30_000,
  });
}

export function useHousehold(id: number) {
  const { client } = useApi();
  return useQuery({
    queryKey: queryKeys.household(id),
    queryFn: async () =>
      unwrap(await client.GET('/api/v1/households/{householdId}', { params: { path: { householdId: id } } })),
    enabled: Number.isSafeInteger(id) && id > 0,
  });
}

export interface CreateHouseholdInput {
  name: string;
  displayName?: string;
}

export function useCreateHousehold() {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: CreateHouseholdInput): Promise<HouseholdDetail> =>
      unwrap(await client.POST('/api/v1/households', { body: input })),
    onSuccess: async (created) => {
      queryClient.setQueryData(queryKeys.household(created.id), created);
      await queryClient.invalidateQueries({ queryKey: queryKeys.me });
    },
  });
}

export function useUpdateMe() {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (patch: { locale?: Locale; timezone?: string; eveningReminderHour?: number | null }): Promise<User> =>
      unwrap(await client.PATCH('/api/v1/me', { body: patch })),
    onSuccess: (user) => {
      queryClient.setQueryData<MeResponse | null>(queryKeys.me, (prev) => (prev ? { ...prev, user } : prev));
    },
  });
}

export function useDevLogin() {
  const { client } = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: { telegramId: number; firstName: string }) =>
      unwrap(await client.POST('/api/v1/auth/dev', { body })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: queryKeys.me }),
  });
}

/**
 * Logout. The local part (session token, this user's data on the device, the query cache) always
 * happens at once; the server call is best effort — offline, or with no answer, the user is still
 * back at the login screen right away, never behind a spinner or a paused mutation. The caller
 * confirms losing unsent outbox items first (settings); `keepOutbox` keeps them on the device.
 */
export function useLogout() {
  const api = useApi();
  const queryClient = useQueryClient();
  return useMutation({
    networkMode: 'always',
    mutationFn: async (options: { keepOutbox?: boolean } = {}) => {
      const request = isOnline() ? api.client.POST('/api/v1/auth/logout').catch(() => null) : null;
      if (!request) {
        // Offline: the cookie / token is dropped locally; the server's session expires by itself.
        void api.client.POST('/api/v1/auth/logout').catch(() => null);
        return options;
      }
      const result = await request;
      // A 401 means the session is already gone, which is the goal anyway; a lost answer too.
      if (result && !result.response.ok && result.response.status !== 401 && result.response.status < 500) unwrap(result);
      return options;
    },
    onSuccess: (options) => {
      api.tokens.clear();
      wipeOfflineData(options);
      // Expert mode's unsaved draft (memory only) goes with the rest of the user's data.
      clearDrafts();
      // Keep the observed `me` query (set to null → session gate shows Login); drop user data.
      queryClient.setQueryData(queryKeys.me, null);
      const keep = new Set<unknown>([queryKeys.config[0], queryKeys.me[0]]);
      queryClient.removeQueries({ predicate: (q) => !keep.has(q.queryKey[0]) });
    },
  });
}
