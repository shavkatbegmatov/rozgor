import type { ReactElement } from 'react';
import { render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { ApiContext } from '../api/ApiContext';
import { createApi, type FetchLike } from '../api/client';
import { ShellContext, browserShell, type Shell } from '../shell/ShellContext';

/** Renders UI with the real API client over a fake fetch, a fresh QueryClient and a router. */
export function renderWithApp(ui: ReactElement, fetch: FetchLike, shell: Shell = browserShell) {
  const api = createApi({
    shell: shell.kind,
    baseUrl: 'http://app.test',
    fetch,
    tokens: { get: () => null, set: () => {}, clear: () => {} },
  });
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const result = render(
    <ShellContext.Provider value={shell}>
      <ApiContext.Provider value={api}>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter>{ui}</MemoryRouter>
        </QueryClientProvider>
      </ApiContext.Provider>
    </ShellContext.Provider>,
  );
  return { ...result, queryClient };
}

export function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}
