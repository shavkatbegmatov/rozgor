/**
 * Sending one batch, with the two retries the contract allows:
 *
 *   - `409 conflict`, `reason: retry` (a clash in the database, another batch of the household
 *     running, or the server's time limit — nothing was written): the identical request goes again
 *     after 300 ms and then 1 s;
 *   - no answer at all (network error, a bare 5xx): the batch may or may not have been written, and
 *     sending it once more is safe — every update and delete names the version it was made on, every
 *     create its `clientId`.
 *
 * No timeout and no abort: a large batch takes seconds, and an abandoned request may still be written.
 */
import type { TransactionBatchResult } from '../../../api/types';
import { isRetryClash, isUnknownOutcome } from '../model/saveErrors';

/** Waits before sending the same batch again after a clash. */
export const CLASH_BACKOFF_MS = [300, 1000] as const;

export type SendOutcome =
  | { ok: true; result: TransactionBatchResult; attempts: number }
  /** `retried`: an attempt got no answer, so the batch may have been written after all. */
  | { ok: false; error: unknown; retried: boolean; attempts: number };

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

export async function sendBatch(post: () => Promise<TransactionBatchResult>, wait: (ms: number) => Promise<void> = sleep): Promise<SendOutcome> {
  let clashes = 0;
  let retried = false;
  let attempts = 0;
  for (;;) {
    attempts++;
    try {
      return { ok: true, result: await post(), attempts };
    } catch (error) {
      if (isRetryClash(error) && clashes < CLASH_BACKOFF_MS.length) {
        await wait(CLASH_BACKOFF_MS[clashes++]!);
        continue;
      }
      if (isUnknownOutcome(error) && !retried) {
        retried = true;
        continue;
      }
      return { ok: false, error, retried, attempts };
    }
  }
}
