import { useContext, useEffect, type ReactNode } from 'react';
import { Link, NavLink, Outlet, useLocation } from 'react-router';
import { ArrowLeft, ClockArrowDown, House, Plus, Settings, Wallet } from 'lucide-react';
import { useShell } from '../shell/ShellContext';
import { useT } from '../i18n/context';
import { CurrentHouseholdContext } from '../features/households/current';
import { AppErrorBoundary } from './ErrorBoundary';
import { iconButton, isTabRoot, useGoBack } from './navigation';
import { OfflineBar } from '../offline/OfflineBar';
import { ToastHost } from '../ui/Toast';

/**
 * Centred, safe-area aware column. Mobile-first; on desktop the content stays readable. The child
 * app (features/kids) brings its own tab bar and tab roots.
 */
export function AppLayout({ tabBar, isRoot = isTabRoot }: { tabBar?: ReactNode; isRoot?: (pathname: string) => boolean }) {
  const { pathname } = useLocation();
  const current = useContext(CurrentHouseholdContext);
  const showTabs = isRoot(pathname);
  return (
    <div className="min-h-dvh pt-safe px-safe">
      <TelegramBackButton isRoot={isRoot} />
      <main className={`mx-auto w-full max-w-lg pt-2 ${showTabs ? 'pb-[calc(6rem+var(--inset-bottom))]' : 'pb-safe'}`}>
        <OfflineBar canQueue={current?.can('smart.entry') ?? false} userId={current?.me.user.id} />
        {/* A crash in one screen keeps the tab bar, and leaving the screen recovers. */}
        <AppErrorBoundary>
          <Outlet />
        </AppErrorBoundary>
      </main>
      {showTabs ? (tabBar ?? <TabBar />) : null}
      <ToastHost hasBottomBar={showTabs} />
    </div>
  );
}

const tabClass = ({ isActive }: { isActive: boolean }) =>
  'flex min-h-14 flex-1 flex-col items-center justify-center gap-0.5 text-[11px] font-medium ' +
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
    <div className="sticky bottom-0 z-30 -mx-4 mt-6 border-t border-line bg-page px-4 pt-3 pb-[max(0.75rem,var(--inset-bottom))]">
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
