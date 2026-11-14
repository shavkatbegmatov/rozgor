import { useCallback, useEffect, type ReactNode } from 'react';
import { Link, Outlet, useLocation, useNavigate } from 'react-router';
import { ArrowLeft, Settings } from 'lucide-react';
import { useShell } from '../shell/ShellContext';
import { useT } from '../i18n/context';

const iconButton =
  'inline-flex size-11 items-center justify-center rounded-full text-ink hover:bg-surface-muted active:bg-surface-muted';

/** Centred, safe-area aware column. Mobile-first; on desktop the content stays readable. */
export function AppLayout() {
  return (
    <div className="min-h-dvh pt-safe pb-safe px-safe">
      <TelegramBackButton />
      <main className="mx-auto w-full max-w-lg pt-2 pb-10">
        <Outlet />
      </main>
    </div>
  );
}

/** Goes back in history, or home when this screen was opened directly (no history entry). */
function useGoBack() {
  const navigate = useNavigate();
  const { key } = useLocation();
  return useCallback(() => {
    if (key !== 'default') void navigate(-1);
    else void navigate('/', { replace: true });
  }, [key, navigate]);
}

/**
 * Screen title row. In the browser shell a back arrow is shown on inner screens; inside Telegram
 * the native BackButton does that job (see TelegramBackButton), so no in-page arrow.
 */
export function ScreenHeader({ title, back, showSettings }: { title?: ReactNode; back?: boolean; showSettings?: boolean }) {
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
      {title ? <h1 className="min-w-0 flex-1 truncate text-[22px] font-semibold tracking-tight">{title}</h1> : <span className="flex-1" />}
      {showSettings ? (
        <Link to="/settings" className={`-mr-2 ${iconButton}`} aria-label={t('nav.settings')}>
          <Settings size={22} aria-hidden="true" />
        </Link>
      ) : null}
    </header>
  );
}

/** Wires Telegram's native BackButton to router history: visible on every screen except home. */
function TelegramBackButton() {
  const { webApp } = useShell();
  const location = useLocation();
  const goBack = useGoBack();
  const isRoot = location.pathname === '/';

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
