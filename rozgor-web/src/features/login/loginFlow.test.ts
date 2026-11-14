import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '../../api/errors';
import type { LoginLink, LoginPollResult } from '../../api/types';
import { formatCountdown, startLoginFlow, type LoginState } from './loginFlow';

const T0 = Date.parse('2026-11-14T10:00:00Z');

function link(overrides: Partial<LoginLink> = {}): LoginLink {
  return {
    deepLink: 'https://t.me/rozgor_bot?start=login_abc',
    matchCode: '47',
    pollToken: 'poll-abc',
    expiresAt: new Date(T0 + 5 * 60_000).toISOString(),
    pollIntervalMs: 2000,
    ...overrides,
  };
}

function run(polls: (LoginPollResult | Error)[], linkValue = link()) {
  const states: LoginState[] = [];
  const poll = vi.fn(async () => {
    const next = polls.shift() ?? { status: 'pending' as const };
    if (next instanceof Error) throw next;
    return next;
  });
  const flow = startLoginFlow({
    createLink: vi.fn(async () => linkValue),
    poll,
    onChange: (s) => states.push(s),
  });
  const last = () => states[states.length - 1];
  return { states, poll, flow, last };
}

describe('login polling state machine', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(T0);
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('creating → waiting → (pending…) → approved, polling every pollIntervalMs', async () => {
    const { states, poll, last } = run([{ status: 'pending' }, { status: 'pending' }, { status: 'approved' }]);
    expect(states[0]).toEqual({ status: 'creating' });

    await vi.advanceTimersByTimeAsync(0);
    expect(last()).toMatchObject({ status: 'waiting', remainingMs: 300_000, link: { matchCode: '47' } });
    expect(poll).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(2000);
    expect(poll).toHaveBeenCalledTimes(1);
    expect(poll).toHaveBeenCalledWith('poll-abc');
    await vi.advanceTimersByTimeAsync(2000);
    expect(poll).toHaveBeenCalledTimes(2);
    expect(last()).toMatchObject({ status: 'waiting', remainingMs: 296_000 });
    await vi.advanceTimersByTimeAsync(2000);
    expect(last()).toEqual({ status: 'approved' });

    // Terminal: no more polls or ticks.
    await vi.advanceTimersByTimeAsync(20_000);
    expect(poll).toHaveBeenCalledTimes(3);
    expect(last()).toEqual({ status: 'approved' });
  });

  it('pending → rejected (cancelled or wrong number) is terminal; a retry is a fresh flow', async () => {
    const { last, poll } = run([{ status: 'pending' }, { status: 'rejected' }]);
    await vi.advanceTimersByTimeAsync(4000);
    expect(last()).toEqual({ status: 'rejected' });
    await vi.advanceTimersByTimeAsync(10_000);
    expect(poll).toHaveBeenCalledTimes(2);
  });

  it('pending → expired when the server says so', async () => {
    const { last } = run([{ status: 'pending' }, { status: 'expired' }]);
    await vi.advanceTimersByTimeAsync(4000);
    expect(last()).toEqual({ status: 'expired' });
  });

  it('expires locally when the countdown reaches zero, and stops polling', async () => {
    const { last, poll } = run([], link({ expiresAt: new Date(T0 + 5000).toISOString() }));
    await vi.advanceTimersByTimeAsync(0);
    expect(last()).toMatchObject({ status: 'waiting', remainingMs: 5000 });
    await vi.advanceTimersByTimeAsync(5000);
    expect(last()).toEqual({ status: 'expired' });
    const pollsAtExpiry = poll.mock.calls.length;
    await vi.advanceTimersByTimeAsync(10_000);
    expect(poll.mock.calls.length).toBe(pollsAtExpiry);
  });

  it('keeps polling through network errors and backs off on 429', async () => {
    const { last, poll } = run([
      new TypeError('Failed to fetch'),
      new ApiError(429, 'rate_limited', 'slow down'),
      { status: 'approved' },
    ]);
    await vi.advanceTimersByTimeAsync(2000); // network error
    await vi.advanceTimersByTimeAsync(2000); // 429 → interval 4000
    expect(poll).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(2000);
    expect(poll).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(2000);
    expect(poll).toHaveBeenCalledTimes(3);
    expect(last()).toEqual({ status: 'approved' });
  });

  it('reports an error when the link cannot be created', async () => {
    const states: LoginState[] = [];
    startLoginFlow({
      createLink: () => Promise.reject(new ApiError(503, 'telegram_not_configured', 'no bot')),
      poll: vi.fn(),
      onChange: (s) => states.push(s),
    });
    await vi.advanceTimersByTimeAsync(0);
    expect(states.at(-1)).toMatchObject({ status: 'error' });
  });

  it('cancel() stops everything', async () => {
    const { flow, poll, states } = run([]);
    await vi.advanceTimersByTimeAsync(0);
    flow.cancel();
    const count = states.length;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(poll).not.toHaveBeenCalled();
    expect(states.length).toBe(count);
  });
});

describe('formatCountdown', () => {
  it('formats m:ss and rounds up partial seconds', () => {
    expect(formatCountdown(300_000)).toBe('5:00');
    expect(formatCountdown(61_001)).toBe('1:02');
    expect(formatCountdown(9_000)).toBe('0:09');
    expect(formatCountdown(-5)).toBe('0:00');
  });
});
