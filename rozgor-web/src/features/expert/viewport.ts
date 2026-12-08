/**
 * The viewport width, as a React store. Kept apart from the workbench (it ships in the initial bundle:
 * the History and Settings entry points need it) and free of other imports.
 */
import { useSyncExternalStore } from 'react';

/** Narrowest viewport the workbench opens in (CSS px); model/layout.ts re-exports it. */
export const MIN_VIEWPORT = 1100;

function subscribe(onChange: () => void) {
  window.addEventListener('resize', onChange);
  return () => window.removeEventListener('resize', onChange);
}

const width = () => window.innerWidth;
const wide = () => window.innerWidth >= MIN_VIEWPORT;

/** The viewport's CSS width, updated on resize. */
export function useViewportWidth(): number {
  return useSyncExternalStore(subscribe, width, () => 0);
}

/** Wide enough for the workbench (re-renders only when that changes). */
export function useWideEnough(): boolean {
  return useSyncExternalStore(subscribe, wide, () => false);
}
