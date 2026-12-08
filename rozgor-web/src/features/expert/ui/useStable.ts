import { useCallback, useLayoutEffect, useRef } from 'react';

/**
 * A handler with one identity for the component's whole life that always runs the latest `fn` — for
 * the props of memoised children (the grid's rows), so a re-render of the screen does not redraw
 * every row just because its handlers were created anew. Call it from events only: during render it
 * would still run the previous render's function.
 */
export function useStable<A extends unknown[], R>(fn: (...args: A) => R): (...args: A) => R {
  const ref = useRef(fn);
  useLayoutEffect(() => {
    ref.current = fn;
  });
  return useCallback((...args: A) => ref.current(...args), []);
}
