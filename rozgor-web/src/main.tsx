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
import { stripSensitiveQuery } from './offline/strip';
import { startTheme } from './theme/theme';

async function boot() {
  // Shared text never stays in the address bar (it arrives by POST to the service worker now).
  stripSensitiveQuery();
  // The service worker is registered after the first paint, from its own small chunk.
  if (import.meta.env.PROD) void import('./offline/swRegister').then((m) => m.registerServiceWorker()).catch(() => undefined);
  const launch = detectLaunch(window.location, safeSessionStorage());
  // The colour theme: this device's choice in the browser shell; the Mini App follows Telegram's.
  startTheme(launch.shell);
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
    // ?mock-seed=empty → no households (onboarding); ?mock-role=adult|proxy|viewer|child → your role
    // (child: you are Sardor in the Karimovs' household); ?mock-second=adult → with child, also the
    // owner of a second household of your own.
    const query = new URLSearchParams(window.location.search);
    const role = query.get('mock-role');
    fetchImpl = createMockFetch({
      seeded: query.get('mock-seed') !== 'empty',
      role: role === 'adult' || role === 'proxy' || role === 'viewer' || role === 'child' ? role : 'owner',
      secondHousehold: query.get('mock-second') === 'adult',
      smartSeed: true,
      secretSeed: true,
      yearSeed: true,
      netWorthSeed: true,
      upcomingSeed: true,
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
