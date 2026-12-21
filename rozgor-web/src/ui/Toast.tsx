import { useEffect, useSyncExternalStore } from 'react';
import { Link } from 'react-router';
import { CheckCircle2, X } from 'lucide-react';
import { useT } from '../i18n/context';
import { dismissToast, getToastSnapshot, subscribeToast } from '../lib/toast';

export function ToastHost({ hasBottomBar }: { hasBottomBar: boolean }) {
  const { t } = useT();
  const item = useSyncExternalStore(subscribeToast, getToastSnapshot, () => null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && getToastSnapshot()) dismissToast();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  if (!item) return null;
  return (
    <div
      aria-live="polite"
      aria-atomic="true"
      className={`pointer-events-none fixed inset-x-0 z-50 flex justify-center px-4 ${
        hasBottomBar ? 'bottom-[calc(4.75rem+var(--inset-bottom))] lg:bottom-6' : 'bottom-[calc(1rem+var(--inset-bottom))]'
      }`}
    >
      <div className="pointer-events-auto animate-sheet-up flex w-full max-w-md items-center gap-2.5 rounded-2xl bg-ink px-4 py-3 text-[14px] text-page shadow-lg shadow-black/20">
        <CheckCircle2 size={18} className="shrink-0 text-accent" aria-hidden="true" />
        <span className="min-w-0 flex-1 truncate font-medium">{item.text}</span>
        {item.action ? (
          <Link
            to={item.action.to}
            onClick={dismissToast}
            className="shrink-0 rounded-lg px-2 py-1 text-[13px] font-semibold text-accent hover:bg-white/10"
          >
            {item.action.label}
          </Link>
        ) : null}
        <button
          type="button"
          onClick={dismissToast}
          aria-label={t('common.close')}
          className="-mr-1 inline-flex size-7 shrink-0 items-center justify-center rounded-full text-page/70 hover:bg-white/10 hover:text-page"
        >
          <X size={16} aria-hidden="true" />
        </button>
      </div>
    </div>
  );
}
