import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { BrowserRouter } from 'react-router';
import { QueryClientProvider } from '@tanstack/react-query';
import './index.css';
import { ApiContext } from './api/ApiContext';
import { createApi, type FetchLike } from './api/client';
import { App } from './app/App';
import { AppErrorBoundary } from './app/ErrorBoundary';
import { createQueryClient } from './app/queryClient';
import { I18nProvider } from './i18n/I18nProvider';
import { detectLaunch, safeSessionStorage } from './shell/detect';
import { browserShell, ShellContext, type Shell } from './shell/ShellContext';
import { createHaptics, initTelegramShell } from './shell/telegram';
import { loadTelegramSdk } from './shell/telegram-sdk';

async function boot() {
  const launch = detectLaunch(window.location, safeSessionStorage());
  let shell: Shell = browserShell;

  if (launch.shell === 'telegram') {
    // Only the Telegram shell ever loads telegram.org's script.
    const webApp = await loadTelegramSdk().catch((err: unknown) => {
      console.warn('[rozgor] Telegram SDK unavailable, continuing without it', err);
      return null;
    });
    if (webApp) initTelegramShell(webApp);
    else document.documentElement.dataset.shell = 'telegram';
    shell = { kind: 'telegram', webApp, haptic: createHaptics(webApp) };
  }

  let fetchImpl: FetchLike | undefined;
  // Statically false in production builds unless VITE_API_MOCK=1, so the mock is tree-shaken away.
  if (import.meta.env.VITE_API_MOCK === '1') {
    const { createMockFetch } = await import('./api/mock');
    // ?mock-seed=empty → no households (onboarding); ?mock-role=adult|proxy|viewer → your role.
    const query = new URLSearchParams(window.location.search);
    const role = query.get('mock-role');
    fetchImpl = createMockFetch({
      seeded: query.get('mock-seed') !== 'empty',
      role: role === 'adult' || role === 'proxy' || role === 'viewer' ? role : 'owner',
    });
  }

  const api = createApi({
    shell: shell.kind,
    baseUrl: window.location.origin,
    fetch: fetchImpl,
    // Prefer the SDK's value; fall back to the launch parameters if the SDK failed to load.
    getInitData: () => shell.webApp?.initData || launch.initData,
  });
  const queryClient = createQueryClient();

  const root = document.getElementById('root');
  if (!root) throw new Error('#root missing');
  createRoot(root).render(
    <StrictMode>
      <ShellContext.Provider value={shell}>
        <ApiContext.Provider value={api}>
          <QueryClientProvider client={queryClient}>
            <I18nProvider locale="uz">
              <BrowserRouter>
                <AppErrorBoundary>
                  <App />
                </AppErrorBoundary>
              </BrowserRouter>
            </I18nProvider>
          </QueryClientProvider>
        </ApiContext.Provider>
      </ShellContext.Provider>
    </StrictMode>,
  );
}

void boot();
