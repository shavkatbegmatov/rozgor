import { useEffect, useId, useRef, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { useT } from '../i18n/context';
import { Button } from './Button';

/**
 * Bottom sheet on phones, centred card on wide screens. Modal: Escape and the backdrop close it,
 * focus moves inside on open and returns to the opener on close.
 */
export function Sheet({
  open,
  title,
  onClose,
  children,
  footer,
  role = 'dialog',
}: {
  open: boolean;
  title: ReactNode;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  role?: 'dialog' | 'alertdialog';
}) {
  const { t } = useT();
  const titleId = useId();
  const panel = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    if (!open) return;
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const node = panel.current;
    const first = node?.querySelector<HTMLElement>('[data-autofocus]') ?? node;
    first?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onCloseRef.current();
      }
    };
    document.addEventListener('keydown', onKey);
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.removeEventListener('keydown', onKey);
      document.body.style.overflow = previousOverflow;
      opener?.focus();
    };
  }, [open]);

  if (!open) return null;
  return (
    <div className="fixed inset-0 z-50 flex items-end justify-center sm:items-center">
      <div className="animate-fade-in absolute inset-0 bg-black/40" onClick={onClose} aria-hidden="true" />
      <div
        ref={panel}
        role={role}
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        className="animate-sheet-up relative flex max-h-[88dvh] w-full max-w-lg flex-col rounded-t-3xl bg-page shadow-2xl shadow-black/20 outline-none sm:rounded-3xl"
      >
        <div aria-hidden="true" className="mx-auto mt-2.5 h-1 w-10 shrink-0 rounded-full bg-line sm:hidden" />
        <div className="flex min-h-14 items-center gap-2 px-4 pt-1 sm:pt-2">
          <h2 id={titleId} className="min-w-0 flex-1 truncate text-[18px] font-semibold">
            {title}
          </h2>
          <button
            type="button"
            className="-mr-2 inline-flex size-11 items-center justify-center rounded-full text-ink-muted hover:bg-surface-muted"
            onClick={onClose}
            aria-label={t('common.close')}
          >
            <X size={22} aria-hidden="true" />
          </button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">{children}</div>
        {footer ? <div className="border-t border-line px-4 pt-3 pb-[max(1rem,var(--inset-bottom))]">{footer}</div> : null}
        {!footer ? <div className="pb-[var(--inset-bottom)]" /> : null}
      </div>
    </div>
  );
}

/** "Are you sure?" for irreversible actions. The confirm button is the danger style. */
export function ConfirmDialog({
  open,
  title,
  body,
  confirmLabel,
  onConfirm,
  onCancel,
  loading,
  error,
  cancelLabel,
}: {
  open: boolean;
  title: ReactNode;
  body?: ReactNode;
  confirmLabel: string;
  /** Default: "Bekor qilish". */
  cancelLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
  loading?: boolean;
  error?: string | null;
}) {
  const { t } = useT();
  return (
    <Sheet
      open={open}
      title={title}
      onClose={onCancel}
      role="alertdialog"
      footer={
        <div className="flex flex-col gap-2">
          <Button variant="danger" block loading={loading} onClick={onConfirm}>
            {confirmLabel}
          </Button>
          <Button variant="secondary" block onClick={onCancel} data-autofocus>
            {cancelLabel ?? t('common.cancel')}
          </Button>
        </div>
      }
    >
      {body ? <p className="text-ink-muted">{body}</p> : null}
      {error ? (
        <p role="alert" className="mt-3 text-[14px] text-danger">
          {error}
        </p>
      ) : null}
    </Sheet>
  );
}
