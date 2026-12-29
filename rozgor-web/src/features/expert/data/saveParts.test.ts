import { describe, expect, it } from 'vitest';
import type { CompileResult } from '../model/ops';
import { LARGE_BATCH, saveParts, type PartRun } from './saveParts';

const keys = (from: number, count: number) => Array.from({ length: count }, (_, i) => `n${from + i}`);
const cut = (list: readonly string[], max: number) => {
  const parts: string[][] = [];
  for (let i = 0; i < list.length; i += max) parts.push(list.slice(i, i + max));
  return parts;
};

/** A server that answers each batch by `answer`, and a draft whose rows are one operation each. */
function script(total: number, answer: (sent: readonly string[], run: PartRun) => boolean | 'busy', over: { compile?: (part: readonly string[]) => CompileResult | null; alive?: () => boolean } = {}) {
  const sent: { keys: string[]; run: PartRun }[] = [];
  const progress: number[] = [];
  const all = keys(0, total);
  const run = saveParts({
    parts: cut(all, 500),
    total,
    alive: over.alive ?? (() => true),
    compile: (part) =>
      over.compile?.(part) ?? { ok: true, operations: part.map((k) => ({ op: 'delete', id: Number(k.slice(1)), expectedUpdatedAt: 'v' })), keys: [...part], sent: [...part], bytes: 1 },
    send: (compiled, partRun) => {
      sent.push({ keys: compiled.sent, run: partRun });
      return Promise.resolve(answer(compiled.sent, partRun));
    },
    split: cut,
    onProgress: ({ done }) => progress.push(done),
  });
  return { run, sent, progress, all };
}

describe('saveParts', () => {
  it('sends every part once, in order, and says how far it is', async () => {
    const s = script(1100, () => true);
    expect(await s.run).toEqual({ end: 'written', done: 1100 });
    expect(s.sent.map((x) => x.keys.length)).toEqual([500, 500, 100]);
    expect(s.sent.flatMap((x) => x.keys)).toEqual(s.all);
    expect(s.sent.map((x) => x.run)).toEqual([
      { done: 0, total: 1100, more: true, cut: true },
      { done: 500, total: 1100, more: true, cut: true },
      { done: 1000, total: 1100, more: false, cut: true },
    ]);
    expect(s.progress).toEqual([0, 500, 1000]);
  });

  it('stops at the first part that is not written: later parts are never sent', async () => {
    const s = script(1600, (_, run) => run.done < 500);
    expect(await s.run).toEqual({ end: 'stopped', done: 500 });
    expect(s.sent).toHaveLength(2);
  });

  it('cuts a part the server has no time for, and the ones after it; what is written is not sent again', async () => {
    const s = script(1100, (sent) => (sent.length > 250 ? 'busy' : true));
    expect(await s.run).toEqual({ end: 'written', done: 1100 });
    expect(s.sent.map((x) => x.keys.length)).toEqual([500, 250, 250, 250, 250, 100]);
    expect(s.sent.slice(1).flatMap((x) => x.keys)).toEqual(s.all);

    // Slow only later: the first part stays written.
    let calls = 0;
    const late = script(1000, (sent) => (++calls > 1 && sent.length > 250 ? 'busy' : true));
    expect(await late.run).toEqual({ end: 'written', done: 1000 });
    expect(late.sent.map((x) => x.keys.length)).toEqual([500, 500, 250, 250]);
  });

  it('a server that stays busy is not asked for ever: small parts are cut no more', async () => {
    const s = script(600, (_, run) => (run.cut ? 'busy' : false));
    expect(await s.run).toEqual({ end: 'stopped', done: 0 });
    expect(s.sent.map((x) => x.keys.length)).toEqual([500, 250, 125, 62]);
    expect(s.sent.at(-1)!.run.cut).toBe(false);
    expect(s.sent.at(-1)!.keys.length).toBeLessThan(LARGE_BATCH);
  });

  it('skips a part whose rows left the draft meanwhile, and stops at one that cannot be compiled', async () => {
    const empty: CompileResult = { ok: false, reason: 'empty' };
    const s = script(1100, () => true, { compile: (part) => (part[0] === 'n500' ? empty : null) });
    expect(await s.run).toEqual({ end: 'written', done: 600 });
    expect(s.sent.map((x) => x.keys.length)).toEqual([500, 100]);

    const conflicts: CompileResult = { ok: false, reason: 'conflicts', count: 2 };
    const c = script(1100, () => true, { compile: (part) => (part[0] === 'n500' ? conflicts : null) });
    expect(await c.run).toEqual({ end: 'refused', done: 500, refused: conflicts, run: { done: 500, total: 1100, more: true, cut: true } });
    expect(c.sent).toHaveLength(1);
  });

  it('sends nothing more once the screen is gone', async () => {
    let here = true;
    const s = script(
      1100,
      () => {
        here = false;
        return true;
      },
      { alive: () => here },
    );
    expect(await s.run).toEqual({ end: 'gone', done: 500 });
    expect(s.sent).toHaveLength(1);
  });
});
