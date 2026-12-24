/**
 * "Bank koʻchirmasi", the new rows by note («Izohlar boʻyicha»): a year of a card is a thousand rows
 * but a few dozen notes, so one target per note settles most of them. Pure; it only arranges what
 * plan.ts already decided — the picks are the same ones the row list makes (`notePicks`, `rowPicks`).
 *
 *   group    one direction and one note key (`notePickKey`): exactly the rows a note pick reaches.
 *            Rows whose note has no key (empty, or digits and signs only) share a group per direction,
 *            and it has no target of its own: nothing says such rows belong together.
 *   order    most rows first, then the larger sum, then the first in the statement — never by target,
 *            so a row does not move away under the user's hand when a target is picked.
 *   target   what the group's rows become, the ones picked by hand (`own`) aside. All the other
 *            sources look at the note, not the row, so the rest always agree.
 *   settled  a row whose target somebody or something named: a pick, a rule, history. The default
 *            category of the direction is a stopgap, not an answer.
 */
import { notePickKey, type NewRowPlan, type TargetFrom } from './plan';
import type { LiveRow } from './rows';
import { noteKey, type Kind } from './suggest';
import { sameTarget, type Target } from './targets';

export interface FreshGroup {
  key: string;
  kind: Kind;
  /** The note as the bank writes it most often (the first of equals). */
  note: string;
  /** False: rows without a note to go by; they are picked one by one. */
  named: boolean;
  /** Positions in the lists given, in their order. */
  at: number[];
  /** The rows' `source` numbers, in the same order. */
  sources: number[];
  total: bigint;
  /** The first and the last moment. */
  first: number;
  last: number;
  /** Rows with a pick of their own. */
  own: number;
  /** What the group becomes; null: nothing named, or rows picked by hand that differ. */
  target: Target | null;
  from: TargetFrom | null;
  /** The position whose plan shows `target` and `from`. */
  lead: number;
}

const settled = (plan: NewRowPlan) => plan.from !== null && plan.from !== 'default';
const size = (n: bigint) => (n < 0n ? -n : n);

export function freshGroups(rows: readonly LiveRow[], plans: readonly NewRowPlan[]): FreshGroup[] {
  const groups = new Map<string, FreshGroup>();
  const spellings = new Map<string, Map<string, number>>();
  plans.forEach((plan, i) => {
    const row = rows[i]!;
    const key = notePickKey(plan.kind, row.note);
    let group = groups.get(key);
    if (!group) {
      group = {
        key,
        kind: plan.kind,
        note: row.note,
        named: noteKey(row.note) !== '',
        at: [],
        sources: [],
        total: 0n,
        first: row.at,
        last: row.at,
        own: 0,
        target: null,
        from: null,
        lead: i,
      };
      groups.set(key, group);
      spellings.set(key, new Map());
    }
    group.at.push(i);
    group.sources.push(plan.source);
    group.total += row.delta;
    group.first = Math.min(group.first, row.at);
    group.last = Math.max(group.last, row.at);
    if (plan.from === 'row') group.own++;
    const seen = spellings.get(key)!;
    seen.set(row.note, (seen.get(row.note) ?? 0) + 1);
  });

  for (const group of groups.values()) {
    let most = 0;
    for (const [note, count] of spellings.get(group.key)!) if (count > most) [group.note, most] = [note, count];
    const rest = group.at.find((i) => plans[i]!.from !== 'row');
    group.lead = rest ?? group.at[0]!;
    const lead = plans[group.lead]!;
    if (rest !== undefined || group.at.every((i) => sameTarget(plans[i]!.target, lead.target))) {
      group.target = lead.target;
      group.from = lead.from;
    }
  }
  return [...groups.values()].sort(
    (a, b) => b.at.length - a.at.length || (size(b.total) === size(a.total) ? a.at[0]! - b.at[0]! : size(b.total) > size(a.total) ? 1 : -1),
  );
}

/**
 * A target picked for a whole group. Rows picked by hand keep their own target — unless every row of
 * the group has one, when the pick could otherwise change nothing.
 */
export function pickGroup(
  picks: { rowPicks: ReadonlyMap<number, Target>; notePicks: ReadonlyMap<string, Target> },
  group: Pick<FreshGroup, 'key' | 'sources' | 'own'>,
  target: Target,
): { rowPicks: Map<number, Target>; notePicks: Map<string, Target> } {
  const rowPicks = group.own === group.sources.length ? dropOwn(picks.rowPicks, group.sources) : new Map(picks.rowPicks);
  return { rowPicks, notePicks: new Map(picks.notePicks).set(group.key, target) };
}

/** The row picks without those of a group: its rows follow the note again. */
export function dropOwn(rowPicks: ReadonlyMap<number, Target>, sources: readonly number[]): Map<number, Target> {
  const next = new Map(rowPicks);
  for (const source of sources) next.delete(source);
  return next;
}

export interface FreshProgress {
  /** Rows to be added (not unchecked). */
  rows: number;
  /** Of those, rows whose target is settled. */
  settled: number;
  /** Groups with a row to be added that is not settled. */
  waiting: number;
}

export function freshProgress(groups: readonly FreshGroup[], plans: readonly NewRowPlan[], skipped: ReadonlySet<number>): FreshProgress {
  const out: FreshProgress = { rows: 0, settled: 0, waiting: 0 };
  for (const group of groups) {
    let open = false;
    for (const i of group.at) {
      const plan = plans[i]!;
      if (skipped.has(plan.source)) continue;
      out.rows++;
      if (settled(plan)) out.settled++;
      else open = true;
    }
    if (open) out.waiting++;
  }
  return out;
}

export type FreshView = 'rows' | 'notes';

/** From this many new rows on, the list opens by note. */
export const BY_NOTE_FROM = 40;

/**
 * The view a list opens with until the user picks one: by note when there are many rows and grouping
 * them helps (rows without a note stay rows, so a statement without notes opens as rows).
 */
export function defaultView(groups: readonly FreshGroup[]): FreshView {
  let rows = 0;
  let steps = 0;
  for (const g of groups) {
    rows += g.at.length;
    steps += g.named ? 1 : g.at.length;
  }
  return rows >= BY_NOTE_FROM && steps * 2 <= rows ? 'notes' : 'rows';
}
