export interface ToastItem {
  id: number;
  text: string;
  action?: { label: string; to: string };
}

let seq = 0;
let current: ToastItem | null = null;
let timer: ReturnType<typeof setTimeout> | null = null;
const listeners = new Set<() => void>();

function emit() {
  for (const fn of listeners) fn();
}

export function showToast(toast: Omit<ToastItem, 'id'>, durationMs = 3800): void {
  if (timer) clearTimeout(timer);
  current = { ...toast, id: ++seq };
  emit();
  timer = setTimeout(() => {
    current = null;
    timer = null;
    emit();
  }, durationMs);
}

export function dismissToast(): void {
  if (timer) {
    clearTimeout(timer);
    timer = null;
  }
  if (current) {
    current = null;
    emit();
  }
}

export function subscribeToast(cb: () => void): () => void {
  listeners.add(cb);
  return () => listeners.delete(cb);
}

export function getToastSnapshot(): ToastItem | null {
  return current;
}
