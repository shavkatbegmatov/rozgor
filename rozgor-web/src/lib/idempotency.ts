import { useRef } from 'react';
import { uuid } from './uuid';

/**
 * The `clientId` of a create form. A retry of the very same request keeps its key (a lost answer
 * then never writes twice); once the user changes anything after a failure, the request is a new
 * one and gets a new key — the server would otherwise hand back the earlier, different record.
 */
export function useIdempotencyKey() {
  const last = useRef<{ fingerprint: string; key: string } | null>(null);
  return {
    /** The key for this body (without its `clientId`). */
    keyFor(body: unknown): string {
      const fingerprint = JSON.stringify(body);
      if (last.current?.fingerprint !== fingerprint) last.current = { fingerprint, key: uuid() };
      return last.current.key;
    },
    /** After a success, or when the server refused the key (409): the next attempt starts fresh. */
    reset(): void {
      last.current = null;
    },
  };
}
