import type { LoginLink, LoginPollResult } from '../../api/types';
import { ApiError } from '../../api/errors';

/**
 * Browser login via the bot ("Telegram orqali kirish"), framework-free so it can be tested
 * with fake timers.
 *
 *   creating ─▶ waiting ─┬─▶ approved
 *                        ├─▶ rejected
 *                        └─▶ expired   (server says so, or the local countdown reaches zero)
 *   creating ─▶ error
 *
 * Polls are chained with setTimeout (never overlapping). Network errors while waiting are retried
 * on the next tick; 429 doubles the interval (capped).
 */
export type LoginState =
  | { status: 'creating' }
  | { status: 'waiting'; link: LoginLink; remainingMs: number }
  | { status: 'approved' }
  | { status: 'rejected' }
  | { status: 'expired' }
  | { status: 'error'; error: unknown };

export interface LoginFlowDeps {
  createLink(): Promise<LoginLink>;
  poll(pollToken: string): Promise<LoginPollResult>;
  onChange(state: LoginState): void;
  now?: () => number;
}

export interface LoginFlow {
  cancel(): void;
}

const MAX_INTERVAL_MS = 10_000;
const MIN_INTERVAL_MS = 500;
/** Contract: a login request lives 5 minutes. Used when expiresAt looks wrong (clock skew). */
const FALLBACK_TTL_MS = 5 * 60_000;

export function startLoginFlow(deps: LoginFlowDeps): LoginFlow {
  const now = deps.now ?? (() => Date.now());
  let cancelled = false;
  let pollTimer: ReturnType<typeof setTimeout> | undefined;
  let tickTimer: ReturnType<typeof setInterval> | undefined;

  const stop = () => {
    cancelled = true;
    clearTimeout(pollTimer);
    clearInterval(tickTimer);
  };
  const finish = (state: LoginState) => {
    if (cancelled) return;
    stop();
    deps.onChange(state);
  };

  deps.onChange({ status: 'creating' });

  void deps.createLink().then(
    (link) => {
      if (cancelled) return;
      const startedAt = now();
      const serverRemaining = Date.parse(link.expiresAt) - startedAt;
      // Trust the server's expiry unless the local clock is clearly off.
      const deadline =
        Number.isFinite(serverRemaining) && serverRemaining > 0 && serverRemaining <= 2 * FALLBACK_TTL_MS
          ? startedAt + serverRemaining
          : startedAt + FALLBACK_TTL_MS;
      let interval = Math.min(Math.max(link.pollIntervalMs || 2000, MIN_INTERVAL_MS), MAX_INTERVAL_MS);

      const emitWaiting = () => {
        const remainingMs = Math.max(0, deadline - now());
        if (remainingMs === 0) {
          finish({ status: 'expired' });
          return false;
        }
        deps.onChange({ status: 'waiting', link, remainingMs });
        return true;
      };

      const schedulePoll = () => {
        if (cancelled) return;
        pollTimer = setTimeout(() => void runPoll(), interval);
      };

      const runPoll = async () => {
        if (cancelled) return;
        try {
          const result = await deps.poll(link.pollToken);
          if (cancelled) return;
          if (result.status === 'pending') schedulePoll();
          else finish({ status: result.status });
        } catch (error) {
          if (cancelled) return;
          if (error instanceof ApiError && error.status === 429) {
            interval = Math.min(interval * 2, MAX_INTERVAL_MS);
          } else if (error instanceof ApiError && error.status >= 400 && error.status < 500) {
            finish({ status: 'error', error });
            return;
          }
          schedulePoll();
        }
      };

      if (!emitWaiting()) return;
      tickTimer = setInterval(emitWaiting, 1000);
      schedulePoll();
    },
    (error: unknown) => finish({ status: 'error', error }),
  );

  return { cancel: stop };
}

/** `m:ss` for the countdown. */
export function formatCountdown(ms: number): string {
  const total = Math.ceil(Math.max(0, ms) / 1000);
  const minutes = Math.floor(total / 60);
  const seconds = total % 60;
  return `${minutes}:${seconds.toString().padStart(2, '0')}`;
}
