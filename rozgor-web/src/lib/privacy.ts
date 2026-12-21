import { useSyncExternalStore } from 'react';

const KEY = 'rozgor.hideAmounts';
const listeners = new Set<() => void>();

function read(): boolean {
  try {
    return window.localStorage.getItem(KEY) === '1';
  } catch {
    return false;
  }
}

let hidden = false;
let initialized = false;

function snapshot(): boolean {
  if (!initialized) {
    initialized = true;
    hidden = read();
  }
  return hidden;
}

export function setAmountsHidden(next: boolean): void {
  initialized = true;
  hidden = next;
  try {
    if (next) window.localStorage.setItem(KEY, '1');
    else window.localStorage.removeItem(KEY);
  } catch {
    // Ignore storage quota / private-mode errors.
  }
  for (const fn of listeners) fn();
}

export const MASKED_AMOUNT = '••••••';

export function useAmountsHidden(): [boolean, () => void] {
  const value = useSyncExternalStore(
    (cb) => {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    snapshot,
    () => false,
  );
  return [value, () => setAmountsHidden(!value)];
}
