/**
 * A modal dialog: focus moves in (to the first action unless told otherwise), Tab stays inside,
 * Escape and the backdrop close it (the backdrop only when `backdropCloses`; a dialog holding work
 * turns it off and decides itself what Escape does), and focus returns to where it was.
 */
import { useEffect, useId, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { IconButton } from './primitives';
import { cx } from './cx';

// What Tab reaches: an element taken out of the Tab order (a radio group's other options, a hidden
// file input) is neither the first nor the last stop of the trap.
const FOCUSABLE = ['button:not([disabled])', '[href]', 'input:not([disabled])', 'select:not([disabled])', 'textarea:not([disabled])', '[tabindex]']
  .map((s) => `${s}:not([tabindex="-1"])`)
  .join(', ');

export function Dialog({
  open,
  title,
  onClose,
  children,
  footer,
  closeLabel,
  size = 'md',
  initialFocus,
  backdropCloses = true,
}: {
  open: boolean;
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  closeLabel: string;
  size?: 'md' | 'lg' | 'xl';
  /** A selector inside the dialog to focus first. */
  initialFocus?: string;
  /** A click on the backdrop closes the dialog (off for dialogs that hold work). */
  backdropCloses?: boolean;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const titleId = useId();
  const close = useRef(onClose);
  useEffect(() => {
    close.current = onClose;
  });

  useEffect(() => {
    if (!open) return;
    const previous = document.activeElement as HTMLElement | null;
    const el = ref.current;
    const first = (initialFocus ? el?.querySelector<HTMLElement>(initialFocus) : null) ?? el?.querySelector<HTMLElement>('[data-autofocus]') ?? el?.querySelector<HTMLElement>(FOCUSABLE);
    first?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        // A list or popover open inside the dialog closes first.
        if (document.querySelector('[data-layer]')) return;
        e.stopPropagation();
        e.preventDefault();
        close.current();
        return;
      }
      if (e.key !== 'Tab' || !el) return;
      const items = [...el.querySelectorAll<HTMLElement>(FOCUSABLE)];
      if (items.length === 0) return;
      const head = items[0]!;
      const tail = items[items.length - 1]!;
      if (e.shiftKey && document.activeElement === head) {
        e.preventDefault();
        tail.focus();
      } else if (!e.shiftKey && document.activeElement === tail) {
        e.preventDefault();
        head.focus();
      }
    };
    document.addEventListener('keydown', onKey, true);
    return () => {
      document.removeEventListener('keydown', onKey, true);
      previous?.focus?.();
    };
  }, [open, initialFocus]);

  if (!open) return null;
  return createPortal(
    <div className="fixed inset-0 z-[60] flex items-center justify-center bg-black/35 p-6" onPointerDown={(e) => backdropCloses && e.target === e.currentTarget && close.current()}>
      <div
        ref={ref}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        className={cx('flex max-h-[85vh] w-full flex-col overflow-hidden rounded-2xl border border-line bg-surface text-ink shadow-2xl', size === 'xl' ? 'max-w-[min(96vw,90rem)]' : size === 'lg' ? 'max-w-3xl' : 'max-w-md')}
      >
        <div className="flex items-center gap-3 border-b border-line px-5 py-3.5">
          <h2 id={titleId} className="min-w-0 flex-1 text-base font-semibold">
            {title}
          </h2>
          <IconButton label={closeLabel} onClick={() => close.current()} tabIndex={-1}>
            <X className="size-4" aria-hidden="true" />
          </IconButton>
        </div>
        <div className="min-h-0 flex-1 overflow-auto px-5 py-4 text-sm">{children}</div>
        {footer ? <div className="flex flex-wrap justify-end gap-2 border-t border-line bg-surface-muted/50 px-5 py-3">{footer}</div> : null}
      </div>
    </div>,
    document.body,
  );
}
