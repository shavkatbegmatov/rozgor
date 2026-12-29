import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query';
import { ApiError, isUnauthorized } from '../api/errors';
import { queryKeys } from '../api/queries';
import { isServerDown } from '../offline/server';

export function createQueryClient(): QueryClient {
  const onError = (error: unknown) => {
    // Session lost mid-use (expired cookie, revoked session): drop back to the session gate.
    if (isUnauthorized(error)) queryClient.setQueryData(queryKeys.me, null);
  };
  const queryClient: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError }),
    mutationCache: new MutationCache({ onError }),
    defaultOptions: {
      queries: {
        // 4xx answers are final; retry network/5xx once — not while the server is known to be down
        // (what failed is asked for again when it is back: useRefetchOnRecovery).
        retry: (count, error) => !(error instanceof ApiError && error.status < 500) && count < 1 && !isServerDown(),
        refetchOnWindowFocus: false,
      },
      mutations: { retry: false },
    },
  });
  return queryClient;
}
