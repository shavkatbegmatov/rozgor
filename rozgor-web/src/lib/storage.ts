/**
 * Storage access that never throws: private windows, blocked site data and some
 * embedded webviews make localStorage/sessionStorage throw on access. The app must keep working.
 */
export type StorageArea = 'local' | 'session';

function area(kind: StorageArea): Storage | null {
  try {
    return kind === 'local' ? window.localStorage : window.sessionStorage;
  } catch {
    return null;
  }
}

export function storageGet(kind: StorageArea, key: string): string | null {
  try {
    return area(kind)?.getItem(key) ?? null;
  } catch {
    return null;
  }
}

export function storageSet(kind: StorageArea, key: string, value: string): void {
  try {
    area(kind)?.setItem(key, value);
  } catch {
    // Quota exceeded or storage disabled: nothing to do.
  }
}

export function storageRemove(kind: StorageArea, key: string): void {
  try {
    area(kind)?.removeItem(key);
  } catch {
    // ignore
  }
}

export const STORAGE_KEYS = {
  householdId: 'rozgor.householdId',
  telegramToken: 'rozgor.tgToken',
  /** + `${householdId}.${type}` — the account last used for that transaction type. */
  lastAccountPrefix: 'rozgor.lastAccount.',
  /** Expert mode's view preferences on this device (density, scale, columns, panels) — never data. */
  expertView: 'rozgor.expert.view.v1',
  /**
   * The colour theme chosen on this device (src/theme): `light` or `dark`; absent — the system's.
   * public/theme-boot.js reads the same key before the first paint (theme-boot.test.ts checks it).
   * A device preference: logout leaves it.
   */
  theme: 'rozgor.theme',
} as const;
