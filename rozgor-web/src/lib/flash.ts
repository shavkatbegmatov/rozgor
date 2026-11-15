/**
 * One-shot notes handed from a screen to the one it navigates to (e.g. "this was already saved —
 * here is what was saved"), without router state, so "go back" can carry them too. Module memory
 * only: a reload drops them, which is fine for a notice.
 */
const notes = new Map<string, unknown>();

export function setFlash(key: string, value: unknown): void {
  notes.set(key, value);
}

/** Reads without removing (safe in a state initializer that may run twice); clear it in an effect. */
export function peekFlash<T>(key: string): T | undefined {
  return notes.get(key) as T | undefined;
}

export function clearFlash(key: string): void {
  notes.delete(key);
}
