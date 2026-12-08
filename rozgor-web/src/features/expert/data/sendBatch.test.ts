import { describe, expect, it } from 'vitest';
import { ApiError } from '../../../api/errors';
import { CLASH_BACKOFF_MS, sendBatch } from './sendBatch';

const ok = { results: [] };
const clash = () => new ApiError(409, 'conflict', 'band', { reason: 'retry' });

function scripted(answers: (Error | typeof ok)[]) {
  const calls: number[] = [];
  const waits: number[] = [];
  const post = () => {
    calls.push(calls.length);
    const next = answers.shift();
    if (!next || next instanceof Error) return Promise.reject(next ?? new Error('no more answers'));
    return Promise.resolve(next);
  };
  const wait = (ms: number) => {
    waits.push(ms);
    return Promise.resolve();
  };
  return { post, wait, calls, waits };
}

describe('sendBatch', () => {
  it('sends once when the server answers', async () => {
    const s = scripted([ok]);
    expect(await sendBatch(s.post, s.wait)).toEqual({ ok: true, result: ok, attempts: 1 });
    expect(s.waits).toEqual([]);
  });

  it('retries a clash after 300 ms and 1 s, then gives up', async () => {
    const s = scripted([clash(), clash(), ok]);
    expect(await sendBatch(s.post, s.wait)).toMatchObject({ ok: true, attempts: 3 });
    expect(s.waits).toEqual([...CLASH_BACKOFF_MS]);

    const never = scripted([clash(), clash(), clash(), ok]);
    const out = await sendBatch(never.post, never.wait);
    expect(out).toMatchObject({ ok: false, retried: false, attempts: 3 });
    expect(out.ok === false && out.error).toBeInstanceOf(ApiError);
  });

  it('sends once more when there was no answer, and says the outcome is unknown if that fails too', async () => {
    const s = scripted([new TypeError('Failed to fetch'), ok]);
    expect(await sendBatch(s.post, s.wait)).toMatchObject({ ok: true, attempts: 2 });

    const twice = scripted([new TypeError('Failed to fetch'), new ApiError(400, 'bad_request', 'x')]);
    expect(await sendBatch(twice.post, twice.wait)).toMatchObject({ ok: false, retried: true, attempts: 2 });
  });

  it('never retries an ordinary refusal', async () => {
    const s = scripted([new ApiError(409, 'transaction_changed', 'x', { index: 0 }), ok]);
    expect(await sendBatch(s.post, s.wait)).toMatchObject({ ok: false, retried: false, attempts: 1 });
    expect(s.calls).toHaveLength(1);
  });
});
