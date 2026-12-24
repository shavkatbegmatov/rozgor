import { describe, expect, it } from 'vitest';
import { BY_NOTE_FROM, defaultView, dropOwn, freshGroups, freshProgress, pickGroup } from './freshGroups';
import { notePickKey, type NewRowPlan, type TargetFrom } from './plan';
import type { LiveRow } from './rows';
import { categoryTarget as cat, transferTarget as move, type Target } from './targets';

const T0 = Date.parse('2026-11-01T04:00:00Z');
const HOUR = 3_600_000;

/** A row and its plan: `[delta, note, target, from]`; the source is the position + 1 (row 0 is the header). */
type Spec = [delta: bigint, note: string, target?: Target | null, from?: TargetFrom | null];
function table(...specs: Spec[]): { rows: LiveRow[]; plans: NewRowPlan[] } {
  const rows = specs.map(([delta, note], i): LiveRow => ({
    source: i + 1, text: {}, day: '2026-11-01', time: '09:00', at: T0 + i * HOUR, delta, balance: null, note, errors: {}, excluded: false, flipped: false,
  }));
  const plans = specs.map(([delta, note, target = null, from = null], i): NewRowPlan => ({
    source: i + 1, kind: delta < 0n ? 'expense' : 'income', values: { type: delta < 0n ? 'expense' : 'income', amountMinor: Math.abs(Number(delta)), note }, target, from,
  }));
  return { rows, plans };
}
const groupsOf = (...specs: Spec[]) => {
  const { rows, plans } = table(...specs);
  return freshGroups(rows, plans);
};

describe('freshGroups', () => {
  it('puts the rows of one direction and note together, digits and case aside', () => {
    const groups = groupsOf([-100n, 'BOZOR 12'], [-50n, 'Taksi'], [-300n, 'Bozor 7'], [40n, 'Bozor 7'], [-5n, 'Bozor 7']);
    expect(groups.map((g) => [g.key, g.sources, g.total])).toEqual([
      [notePickKey('expense', 'bozor'), [1, 3, 5], -405n],
      [notePickKey('expense', 'taksi'), [2], -50n],
      [notePickKey('income', 'bozor'), [4], 40n],
    ]);
    // Named as the bank writes it most often; from the first moment to the last.
    expect(groups[0]).toMatchObject({ note: 'Bozor 7', named: true, at: [0, 2, 4], first: T0, last: T0 + 4 * HOUR });
  });

  it('of spellings used equally often, the first names the group', () => {
    expect(groupsOf([-1n, 'Bozor 1'], [-1n, 'Bozor 2'])[0]!.note).toBe('Bozor 1');
  });

  it('most rows first, then the larger sum, then the first in the statement', () => {
    const groups = groupsOf([-10n, 'a kichik'], [-10n, 'b kichik'], [-900n, 'katta'], [-1n, 'koʻp'], [-1n, 'koʻp'], [950n, 'kirim']);
    expect(groups.map((g) => g.note)).toEqual(['koʻp', 'kirim', 'katta', 'a kichik', 'b kichik']);
  });

  it('keeps rows with nothing to go by apart: a group per direction, not named', () => {
    const groups = groupsOf([-1n, ''], [-2n, '№ 12 345'], [3n, ''], [-4n, 'Non']);
    expect(groups.map((g) => [g.kind, g.named, g.sources])).toEqual([
      ['expense', false, [1, 2]],
      ['expense', true, [4]],
      ['income', false, [3]],
    ]);
  });

  it('shows what the rows not picked by hand become, and counts the picked ones', () => {
    const [group] = groupsOf([-1n, 'Non', move(1), 'row'], [-1n, 'Non', cat(11), 'history'], [-1n, 'Non', cat(11), 'history']);
    expect(group).toMatchObject({ target: cat(11), from: 'history', own: 1, lead: 1 });
  });

  it('every row picked by hand: the target they agree on, else none', () => {
    expect(groupsOf([-1n, 'Non', cat(11), 'row'], [-1n, 'Non', cat(11), 'row'])[0]).toMatchObject({ target: cat(11), from: 'row', own: 2, lead: 0 });
    expect(groupsOf([-1n, 'Non', cat(11), 'row'], [-1n, 'Non', cat(12), 'row'])[0]).toMatchObject({ target: null, from: null, own: 2 });
  });
});

describe('pickGroup', () => {
  const note = notePickKey('expense', 'Non');
  it('sets the note’s target and leaves rows picked by hand as they are', () => {
    const picks = { rowPicks: new Map([[1, move(1)], [9, cat(5)]]), notePicks: new Map([['income|x', cat(20)]]) };
    const after = pickGroup(picks, { key: note, sources: [1, 2, 3], own: 1 }, cat(12));
    expect([...after.rowPicks]).toEqual([[1, move(1)], [9, cat(5)]]);
    expect([...after.notePicks]).toEqual([['income|x', cat(20)], [note, cat(12)]]);
    // The document's own maps are not touched.
    expect(picks.notePicks.size).toBe(1);
  });

  it('every row picked by hand: the pick replaces them all, and nobody else’s', () => {
    const picks = { rowPicks: new Map([[1, move(1)], [2, cat(11)], [9, cat(5)]]), notePicks: new Map<string, Target>() };
    const after = pickGroup(picks, { key: note, sources: [1, 2], own: 2 }, cat(12));
    expect([...after.rowPicks]).toEqual([[9, cat(5)]]);
    expect(after.notePicks.get(note)).toEqual(cat(12));
    expect(picks.rowPicks.size).toBe(3);
  });

  it('dropOwn lets a group’s rows follow the note again', () => {
    expect([...dropOwn(new Map([[1, cat(1)], [2, cat(2)], [3, cat(3)]]), [1, 3])]).toEqual([[2, cat(2)]]);
  });
});

describe('freshProgress', () => {
  const { rows, plans } = table(
    [-1n, 'Non', cat(11), 'history'], [-1n, 'Non', cat(11), 'history'],
    [-1n, 'Taksi', cat(12), 'default'], [-1n, 'Taksi', cat(12), 'row'],
    [5n, 'Kirim'],
    [-1n, 'Humo', move(1), 'rule'],
    [-1n, 'Dori', cat(12), 'note'],
  );
  const groups = freshGroups(rows, plans);

  it('a default category is not an answer; a pick, a rule and history are', () => {
    expect(freshProgress(groups, plans, new Set())).toEqual({ rows: 7, settled: 5, waiting: 2 });
  });

  it('rows left out neither count nor wait', () => {
    expect(freshProgress(groups, plans, new Set([1, 3, 5]))).toEqual({ rows: 4, settled: 4, waiting: 0 });
  });
});

describe('defaultView', () => {
  const many = (n: number, note: (i: number) => string): Spec[] => Array.from({ length: n }, (_, i) => [-1n, note(i)]);
  const letters = (i: number) => String.fromCharCode(97 + Math.floor(i / 26), 97 + (i % 26));

  it('by note from forty rows on, when notes repeat', () => {
    expect(defaultView(groupsOf(...many(BY_NOTE_FROM, (i) => (i % 2 ? 'Non' : 'Taksi'))))).toBe('notes');
    expect(defaultView(groupsOf(...many(BY_NOTE_FROM - 1, () => 'Non')))).toBe('rows');
  });

  it('as rows when grouping would not help: every note its own, or no notes at all', () => {
    expect(defaultView(groupsOf(...many(60, letters)))).toBe('rows');
    expect(defaultView(groupsOf(...many(60, () => '')))).toBe('rows');
    expect(defaultView([])).toBe('rows');
    // Exactly two rows a note on average still helps.
    expect(defaultView(groupsOf(...many(60, (i) => letters(i % 30))))).toBe('notes');
    expect(defaultView(groupsOf(...many(60, (i) => letters(i % 31))))).toBe('rows');
  });
});
