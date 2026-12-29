/**
 * A save larger than one batch: its parts one after another, each a batch of its own — written whole
 * or not at all. No React here: the screen says how a part is compiled and sent.
 *
 *   stops     at the first part that is not written. What is written stays, the rest is still in the
 *             draft, and `done` says how much that is.
 *   cuts      a part the server cannot write in its time ('busy', after `sendBatch`'s own retries) in
 *             half, and every part after it: the server will not be faster for the next one. Below
 *             LARGE_BATCH operations a part is cut no more, and "busy" is the answer.
 *   skips     a part that is empty by now: a refresh meanwhile took its rows out of the draft.
 *   gives up  sending when the screen is gone (Back, logout): the part on its way still settles.
 */
import { MAX_OPS, type CompileResult } from '../model/ops';
import type { RowKey } from '../model/types';

/** From this many operations, a "busy" answer means smaller parts: suggested, or taken by a save in parts. */
export const LARGE_BATCH = 100;

export type Compiled = Extract<CompileResult, { ok: true }>;
export type Refused = Extract<CompileResult, { ok: false }>;

/** One part: what is written before it, the whole, whether more follows, and whether it may still be cut. */
export interface PartRun {
  done: number;
  total: number;
  more: boolean;
  cut: boolean;
}

export type PartsEnd =
  | { end: 'written' | 'gone'; done: number }
  /** `send` said why. */
  | { end: 'stopped'; done: number }
  /** The part could not be compiled: the caller says why. */
  | { end: 'refused'; done: number; refused: Refused; run: PartRun };

export async function saveParts({
  parts,
  total,
  alive,
  compile,
  send,
  split,
  onProgress,
}: {
  parts: readonly RowKey[][];
  total: number;
  alive: () => boolean;
  /** The part as a batch, from the draft as it is now. */
  compile: (part: readonly RowKey[]) => CompileResult;
  /** True: written, and the draft settled. 'busy': nothing written, the server ran out of time. */
  send: (compiled: Compiled, run: PartRun) => Promise<boolean | 'busy'>;
  /** The rows still to be sent, cut into parts of at most `max`. */
  split: (keys: readonly RowKey[], max: number) => RowKey[][];
  onProgress: (progress: { done: number; total: number }) => void;
}): Promise<PartsEnd> {
  let queue = parts;
  let size = MAX_OPS;
  let done = 0;
  while (queue.length > 0) {
    if (!alive()) return { end: 'gone', done };
    onProgress({ done, total });
    const rest = queue.slice(1);
    const run: PartRun = { done, total, more: rest.length > 0, cut: size >= LARGE_BATCH };
    const compiled = compile(queue[0]!);
    if (!compiled.ok) {
      if (compiled.reason !== 'empty') return { end: 'refused', done, refused: compiled, run };
      queue = rest;
      continue;
    }
    const sent = await send(compiled, run);
    if (sent === 'busy') {
      size = Math.floor(size / 2);
      queue = split(queue.flat(), size);
      continue;
    }
    if (!sent) return { end: 'stopped', done };
    done += compiled.operations.length;
    queue = rest;
  }
  return { end: 'written', done };
}
