/**
 * A layer anchored to an element: menus, the period picker, a cell editor's list. Rendered into
 * <body> with fixed positioning, so the grid's scrolling box never clips it. Below the anchor, or
 * above it when there is no room; kept inside the viewport. Closes on a press outside and on Escape
 * (focus goes back to the anchor). It sits above dialogs (a list inside a dialog stays visible), and
 * an open layer takes Escape first (`data-layer`: a dialog leaves it alone).
 */
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { cx } from './cx';

const MARGIN = 8;

export function Floating({
  anchor,
  open,
  onClose,
  children,
  className,
  align = 'start',
  matchWidth = false,
  offset = 4,
  label,
  role = 'dialog',
  id,
  restoreFocus = true,
  dismissable = true,
}: {
  anchor: HTMLElement | null;
  open: boolean;
  onClose: () => void;
  children: ReactNode;
  className?: string;
  align?: 'start' | 'end';
  matchWidth?: boolean;
  offset?: number;
  label?: string;
  role?: 'dialog' | 'menu' | 'listbox' | 'presentation';
  id?: string;
  restoreFocus?: boolean;
  /** false: no Escape or outside-press handling (the owner handles its keys itself). */
  dismissable?: boolean;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ top: number; left: number; minWidth?: number; maxHeight: number } | null>(null);
  const close = useRef(onClose);
  useLayoutEffect(() => {
    close.current = onClose;
  });

  useLayoutEffect(() => {
    if (!open || !anchor) return;
    const place = () => {
      const a = anchor.getBoundingClientRect();
      const el = ref.current;
      const w = el?.offsetWidth ?? 0;
      const h = el?.offsetHeight ?? 0;
      const vw = window.innerWidth;
      const vh = window.innerHeight;
      const below = vh - a.bottom - offset - MARGIN;
      const above = a.top - offset - MARGIN;
      const up = h > below && above > below;
      const top = up ? Math.max(MARGIN, a.top - offset - h) : a.bottom + offset;
      let left = align === 'end' ? a.right - w : a.left;
      left = Math.max(MARGIN, Math.min(left, vw - w - MARGIN));
      setPos({ top, left, minWidth: matchWidth ? a.width : undefined, maxHeight: Math.max(160, up ? above : below) });
    };
    place();
    // Again once the content has its size (the first pass measured an unpositioned layer).
    const frame = requestAnimationFrame(place);
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [open, anchor, align, matchWidth, offset]);

  useEffect(() => {
    if (!open || !dismissable) return;
    const onPointer = (e: PointerEvent) => {
      const target = e.target as Node;
      if (ref.current?.contains(target) || anchor?.contains(target)) return;
      close.current();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.stopPropagation();
      close.current();
      if (restoreFocus) anchor?.focus();
    };
    document.addEventListener('pointerdown', onPointer, true);
    document.addEventListener('keydown', onKey, true);
    return () => {
      document.removeEventListener('pointerdown', onPointer, true);
      document.removeEventListener('keydown', onKey, true);
    };
  }, [open, anchor, restoreFocus, dismissable]);

  if (!open) return null;
  return createPortal(
    <div
      ref={ref}
      id={id}
      data-layer=""
      role={role}
      aria-label={label}
      style={{ position: 'fixed', top: pos?.top ?? -9999, left: pos?.left ?? -9999, minWidth: pos?.minWidth, maxHeight: pos?.maxHeight }}
      className={cx('z-[70] overflow-auto rounded-xl border border-line bg-surface text-ink shadow-[0_8px_30px_rgb(0_0_0/0.14)]', className)}
    >
      {children}
    </div>,
    document.body,
  );
}
