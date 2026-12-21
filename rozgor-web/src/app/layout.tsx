import { lazy, Suspense, useContext, useEffect, useState, type ReactNode } from 'react';
import { Link, NavLink, Outlet, useLocation, useNavigate } from 'react-router';
import { ArrowLeft, ClockArrowDown, House, Plus, Settings, Wallet } from 'lucide-react';
import { useShell } from '../shell/ShellContext';
import { useT } from '../i18n/context';
import { CurrentHouseholdContext } from '../features/households/current';
import { AppErrorBoundary } from './ErrorBoundary';
import { iconButton, isTabRoot, useGoBack } from './navigation';
import { OfflineBar } from '../offline/OfflineBar';
import { ToastHost } from '../ui/Toast';

// Lazy-loaded so phones, Telegram Mini App and the initial bundle never pay for desktop sidebar icons/strings.
const DesktopSidebar = lazy(() =>
  Promise.all([import('./DesktopSidebar'), import('../i18n/more')]).then(([m]) => ({ default: m.DesktopSidebar })),
);

function isEditableTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  const tag = target.tagName;
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable;
}

/** True only on real ≥ 1024 px viewports; false on phones, Telegram Mini App and JSDOM tests. */
function useIsDesktop(): boolean {
  const query = '(min-width: 1024px)';
  const [desktop, setDesktop] = useState(() => {
    try {
      return typeof window !== 'undefined' && typeof window.matchMedia === 'function' && window.matchMedia(query).matches;
    } catch {
      return false;
    }
  });
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mql = window.matchMedia(query);
    const onChange = () => setDesktop(mql.matches);
    mql.addEventListener?.('change', onChange);
    return () => mql.removeEventListener?.('change', onChange);
  }, []);
  return desktop;
}

/**
 * Centred, safe-area aware column on phones and Telegram Mini App; on desktop browsers (`lg:`)
 * adult screens expand into a wider layout with a fixed lazy-loaded left sidebar while keeping DOM
 * order content-first. The child app (features/kids) brings its own tab bar and tab roots.
 */
export function AppLayout({ tabBar, isRoot = isTabRoot }: { tabBar?: ReactNode; isRoot?: (pathname: string) => boolean }) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const { kind } = useShell();
  const current = useContext(CurrentHouseholdContext);
  const showTabs = isRoot(pathname);
  const desktop = useIsDesktop();
  const hasSidebar = desktop && kind === 'browser' && !tabBar && !!current && current.household.myRole !== 'child';
  const canWrite = current?.can('tx.write') ?? false;

  useEffect(() => {
    if (!hasSidebar) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented || isEditableTarget(e.target)) return;
      if (e.key === 'n' && canWrite && pathname !== '/tx/new') {
        e.preventDefault();
        void navigate('/tx/new');
      } else if (e.key === '/') {
        const search = document.querySelector<HTMLInputElement>('input[type="search"]');
        if (search) {
          e.preventDefault();
          search.focus();
        } else if (pathname !== '/history') {
          e.preventDefault();
          void navigate('/history');
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [hasSidebar, canWrite, pathname, navigate]);

  return (
    <div className={`min-h-dvh pt-safe px-safe ${hasSidebar ? 'lg:pl-[calc(16rem+1.5rem)] lg:pr-6' : ''}`}>
      <TelegramBackButton isRoot={isRoot} />
      <main
        className={`mx-auto w-full max-w-lg pt-2 ${hasSidebar ? 'lg:max-w-4xl lg:pt-6' : ''} ${
          showTabs ? `pb-[calc(6rem+var(--inset-bottom))] ${hasSidebar ? 'lg:pb-10' : ''}` : 'pb-safe lg:pb-10'
        }`}
      >
        <OfflineBar canQueue={current?.can('smart.entry') ?? false} userId={current?.me.user.id} />
        {/* A crash in one screen keeps the tab bar, and leaving the screen recovers. */}
        <AppErrorBoundary>
          <Outlet />
        </AppErrorBoundary>
      </main>
      {showTabs && !hasSidebar ? (tabBar ?? <TabBar />) : null}
      {hasSidebar ? (
        <Suspense fallback={null}>
          <DesktopSidebar />
        </Suspense>
      ) : null}
      <ToastHost hasBottomBar={showTabs && !hasSidebar} />
    </div>
  );
}

const tabClass = ({ isActive }: { isActive: boolean }) =>
  'flex min-h-14 flex-1 flex-col items-center justify-center gap-0.5 text-[11px] font-medium transition-colors ' +
  (isActive ? 'text-accent' : 'text-ink-muted');

/** Bottom navigation. The centre add button only appears for roles that may record transactions. */
export function TabBar() {
  const { t } = useT();
  const { haptic } = useShell();
  const current = useContext(CurrentHouseholdContext);
  const canWrite = current?.can('tx.write') ?? false;
  return (
    <nav
      aria-label={t('nav.label')}
      className="fixed inset-x-0 bottom-0 z-40 border-t border-line bg-surface pb-safe"
    >
      <div className="mx-auto flex max-w-lg items-stretch px-[max(0.5rem,var(--inset-left))]">
        <NavLink to="/" end className={tabClass}>
          <House size={22} aria-hidden="true" />
          {t('nav.home')}
        </NavLink>
        <NavLink to="/history" className={tabClass}>
          <ClockArrowDown size={22} aria-hidden="true" />
          {t('nav.history')}
        </NavLink>
        {canWrite ? (
          <div className="flex flex-1 items-center justify-center">
            <Link
              to="/tx/new"
              onClick={() => haptic('light')}
              aria-label={t('nav.add')}
              className="-mt-5 inline-flex size-14 items-center justify-center rounded-full bg-accent text-accent-ink shadow-lg shadow-black/15 active:brightness-95"
            >
              <Plus size={28} aria-hidden="true" />
            </Link>
          </div>
        ) : null}
        <NavLink to="/accounts" className={tabClass}>
          <Wallet size={22} aria-hidden="true" />
          {t('nav.accounts')}
        </NavLink>
        <NavLink to="/settings" className={tabClass}>
          <Settings size={22} aria-hidden="true" />
          {t('nav.settings')}
        </NavLink>
      </div>
    </nav>
  );
}

/**
 * Screen title row. In the browser shell a back arrow is shown on inner screens; inside Telegram
 * the native BackButton does that job (see TelegramBackButton), so no in-page arrow.
 */
export function ScreenHeader({
  title,
  back,
  actions,
  subtitle,
}: {
  title?: ReactNode;
  back?: boolean;
  actions?: ReactNode;
  subtitle?: ReactNode;
}) {
  const { kind } = useShell();
  const { t } = useT();
  const goBack = useGoBack();
  return (
    <header className="flex min-h-14 items-center gap-1 pb-2">
      {back && kind === 'browser' ? (
        <button type="button" className={`-ml-2 ${iconButton}`} onClick={goBack} aria-label={t('common.back')}>
          <ArrowLeft size={22} aria-hidden="true" />
        </button>
      ) : null}
      <div className="min-w-0 flex-1">
        {title ? <h1 className="truncate text-[22px] font-semibold tracking-tight">{title}</h1> : null}
        {subtitle ? <p className="truncate text-[14px] text-ink-muted">{subtitle}</p> : null}
      </div>
      {actions}
    </header>
  );
}

/**
 * Pinned to the bottom of a form screen, above the safe area: the primary action stays under the
 * thumb, and above the on-screen keyboard where the browser resizes the viewport.
 */
export function StickyActions({ children }: { children: ReactNode }) {
  return (
    <div className="sticky bottom-0 z-30 -mx-4 mt-6 border-t border-line bg-page px-4 pt-3 pb-[max(0.75rem,var(--inset-bottom))] lg:mx-0">
      {children}
    </div>
  );
}

/** Wires Telegram's native BackButton to router history: visible on every screen except tab roots. */
function TelegramBackButton({ isRoot: isRootPath }: { isRoot: (pathname: string) => boolean }) {
  const { webApp } = useShell();
  const location = useLocation();
  const goBack = useGoBack();
  const isRoot = isRootPath(location.pathname);

  useEffect(() => {
    if (!webApp || !webApp.isVersionAtLeast('6.1')) return;
    const button = webApp.BackButton;
    if (isRoot) {
      button.hide();
      return;
    }
    button.onClick(goBack);
    button.show();
    return () => {
      button.offClick(goBack);
    };
  }, [webApp, isRoot, goBack]);

  return null;
}
