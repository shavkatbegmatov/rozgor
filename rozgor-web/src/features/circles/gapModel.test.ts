import { describe, expect, it } from 'vitest';
import { buildGapCreate, canMove, defaultStart, moveInQueue, type GapFormState } from './gapModel';

const base: GapFormState = {
  title: 'Gap',
  householdId: 1,
  currency: 'UZS',
  contribution: '100 000',
  period: 'monthly',
  startsOn: '2026-11-20',
  remindDaysBefore: 3,
  note: '',
  queue: [1, 2, 3],
};

describe('gap form', () => {
  it('builds the request in minor units with the queue as ordered', () => {
    expect(buildGapCreate(base).body).toEqual({
      title: 'Gap',
      householdId: 1,
      currency: 'UZS',
      contributionMinor: 10_000_000,
      period: 'monthly',
      startsOn: '2026-11-20',
      remindDaysBefore: 3,
      queue: [1, 2, 3],
    });
  });

  it('a monthly gap falls on days 1–28 only; a weekly one on any day', () => {
    expect(buildGapCreate({ ...base, startsOn: '2026-11-29' }).errors).toEqual({ day: true });
    expect(buildGapCreate({ ...base, startsOn: '2026-11-29', period: 'weekly' }).body?.startsOn).toBe('2026-11-29');
  });

  it('needs a title, an amount, a date and two distinct households', () => {
    const { errors } = buildGapCreate({ ...base, title: ' ', contribution: '', startsOn: '', queue: [1] });
    expect(errors).toEqual({ title: true, contribution: true, startsOn: true, queue: true });
    expect(buildGapCreate({ ...base, queue: [1, 1] }).errors).toEqual({ queue: true });
  });

  it('offers today as the first due date, or the 1st of next month after the 28th', () => {
    expect(defaultStart('2026-11-15')).toBe('2026-11-15');
    expect(defaultStart('2026-11-29')).toBe('2026-12-01');
    expect(defaultStart('2026-12-31')).toBe('2027-01-01');
  });
});

describe('queue moves', () => {
  const free = [false, true, false, true, true];
  const queue = [10, 20, 30, 40, 50];

  it('jumps over locked places and never moves a locked one', () => {
    expect(moveInQueue(queue, free, 1, 1)).toEqual([10, 40, 30, 20, 50]);
    expect(moveInQueue(queue, free, 3, -1)).toEqual([10, 40, 30, 20, 50]);
    expect(moveInQueue(queue, free, 2, 1)).toEqual(queue);
    expect(moveInQueue(queue, free, 1, -1)).toEqual(queue);
  });

  it('says where a move is possible', () => {
    expect(canMove(free, 1, -1)).toBe(false);
    expect(canMove(free, 1, 1)).toBe(true);
    expect(canMove(free, 4, 1)).toBe(false);
    expect(canMove(free, 0, 1)).toBe(false);
  });
});
