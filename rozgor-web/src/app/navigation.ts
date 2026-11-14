import { useCallback } from 'react';
import { useLocation, useNavigate } from 'react-router';

/** Top-level tab destinations: no back button there (browser arrow or Telegram BackButton). */
export const TAB_ROOTS = ['/', '/history', '/accounts', '/settings'] as const;

export function isTabRoot(pathname: string): boolean {
  return (TAB_ROOTS as readonly string[]).includes(pathname.replace(/\/+$/, '') || '/');
}

/** Goes back in history, or to `fallback` when this screen was opened directly (no history entry). */
export function useGoBack(fallback = '/') {
  const navigate = useNavigate();
  const { key } = useLocation();
  return useCallback(() => {
    if (key !== 'default') void navigate(-1);
    else void navigate(fallback, { replace: true });
  }, [key, navigate, fallback]);
}

export const iconButton =
  'inline-flex size-11 items-center justify-center rounded-full text-ink hover:bg-surface-muted active:bg-surface-muted';
