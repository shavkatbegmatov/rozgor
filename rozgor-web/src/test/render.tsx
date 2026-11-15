import type { ReactElement } from 'react';
import { render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { ApiContext } from '../api/ApiContext';
import { createApi, type FetchLike } from '../api/client';
import { createMockFetch, type MockOptions } from '../api/mock';
import { ShellContext, browserShell, type Shell } from '../shell/ShellContext';

/** Renders UI with the real API client over a fake fetch, a fresh QueryClient and a router. */
export function renderWithApp(ui: ReactElement, fetch: FetchLike, shell: Shell = browserShell, route = '/') {
  const api = createApi({
    shell: shell.kind,
    baseUrl: 'http://app.test',
    fetch,
    // Telegram shell: pretend a session token already exists, so requests skip the initData exchange.
    tokens: { get: () => (shell.kind === 'telegram' ? 'test-token' : null), set: () => {}, clear: () => {} },
  });
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
  const result = render(
    <ShellContext.Provider value={shell}>
      <ApiContext.Provider value={api}>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={[route]}>{ui}</MemoryRouter>
        </QueryClientProvider>
      </ApiContext.Provider>
    </ShellContext.Provider>,
  );
  return { ...result, queryClient };
}

export function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

export interface RecordedRequest {
  method: string;
  path: string;
  query: URLSearchParams;
  body: unknown;
  status: number;
  response: unknown;
}

/**
 * The seeded mock (signed in, no latency) wrapped so tests can inspect every request and response
 * status. `requests` is shared and grows as the UI talks to the "server".
 */
export function recordingMock(options: MockOptions = {}) {
  const inner = createMockFetch({ latencyMs: 0, seeded: true, signedIn: true, ...options });
  const requests: RecordedRequest[] = [];
  const fetch: FetchLike = async (request) => {
    const url = new URL(request.url);
    const text = request.method === 'GET' ? '' : await request.clone().text();
    const response = await inner(request);
    const responseText = response.status === 204 ? '' : await response.clone().text();
    requests.push({
      method: request.method,
      path: url.pathname,
      query: url.searchParams,
      body: text ? (JSON.parse(text) as unknown) : null,
      status: response.status,
      // Non-JSON bodies (the CSV export) are kept as text.
      response: responseText ? (response.headers.get('Content-Type')?.includes('json') ? (JSON.parse(responseText) as unknown) : responseText) : null,
    });
    return response;
  };
  const find = (method: string, pattern: RegExp) => requests.filter((r) => r.method === method && pattern.test(r.path));
  return { fetch, requests, find };
}
