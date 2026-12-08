/**
 * Logout's way into expert mode. This file ships in the initial bundle (the logout mutation imports
 * it), so it holds nothing of the workbench: the lazy chunk registers what it keeps in memory when it
 * loads, and a session that never opened the workbench has nothing to forget.
 */
const forgetters = new Set<() => void>();

/** Called once by a module that keeps the user's data in memory. */
export function forgetOnLogout(forget: () => void): void {
  forgetters.add(forget);
}

/** Logout: nothing of the user's stays behind, the unsaved drafts and the tools' memory included. */
export function clearDrafts(): void {
  for (const forget of forgetters) forget();
}
