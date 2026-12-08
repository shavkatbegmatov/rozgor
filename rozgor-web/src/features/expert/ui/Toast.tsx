/**
 * One message at a time at the bottom of the workbench: what a save, an undo or a bulk action did.
 * A polite live region; errors are assertive. It goes away by itself unless it carries an action.
 */
import { useEffect } from 'react';
import { CircleAlert, CircleCheck, Info, X } from 'lucide-react';
import { cx } from './cx';
import type { ToastMessage } from './useToast';

export function ToastView({ toast, onDismiss, dismissLabel }: { toast: ToastMessage | null; onDismiss: () => void; dismissLabel: string }) {
  useEffect(() => {
    if (!toast) return;
    const handle = setTimeout(onDismiss, toast.tone === 'error' ? 12_000 : toast.action ? 10_000 : 6_000);
    return () => clearTimeout(handle);
  }, [toast, onDismiss]);
  const Icon = toast?.tone === 'error' ? CircleAlert : toast?.tone === 'success' ? CircleCheck : Info;
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-12 z-[55] flex justify-center px-6">
      <div role={toast?.tone === 'error' ? 'alert' : 'status'} aria-live={toast?.tone === 'error' ? 'assertive' : 'polite'} className="contents">
        {toast ? (
          <div
            key={toast.id}
            className="pointer-events-auto flex max-w-2xl items-start gap-3 rounded-xl border border-line bg-ink px-4 py-3 text-sm text-page shadow-xl"
          >
            <Icon className={cx('mt-0.5 size-4 shrink-0', toast.tone === 'error' && 'text-[color-mix(in_oklab,var(--danger)_60%,var(--page))]')} aria-hidden="true" />
            <p className="min-w-0 flex-1 leading-snug">{toast.text}</p>
            {toast.action ? (
              <button
                type="button"
                className="shrink-0 font-semibold underline-offset-2 hover:underline"
                onClick={() => {
                  // Dismissed first: the action may answer with a toast of its own.
                  const action = toast.action;
                  onDismiss();
                  action?.run();
                }}
              >
                {toast.action.label}
              </button>
            ) : null}
            <button type="button" aria-label={dismissLabel} className="-mr-1 shrink-0 opacity-70 hover:opacity-100" onClick={onDismiss}>
              <X className="size-4" aria-hidden="true" />
            </button>
          </div>
        ) : null}
      </div>
    </div>
  );
}
