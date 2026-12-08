/** State of the workbench's one toast: show replaces, dismiss clears. */
import { useCallback, useState } from 'react';

export type ToastTone = 'info' | 'success' | 'error';

export interface ToastMessage {
  id: number;
  text: string;
  tone: ToastTone;
  action?: { label: string; run: () => void };
}

/** `initial`: a message to show from the first render (e.g. "the draft was restored"). */
export function useToast(initial?: () => Omit<ToastMessage, 'id'> | null) {
  const [toast, setToast] = useState<ToastMessage | null>(() => {
    const first = initial?.();
    return first ? { ...first, id: 0 } : null;
  });
  const show = useCallback((text: string, tone: ToastTone = 'info', action?: ToastMessage['action']) => {
    setToast((prev) => ({ id: (prev?.id ?? 0) + 1, text, tone, action }));
  }, []);
  const dismiss = useCallback(() => setToast(null), []);
  return { toast, show, dismiss };
}
