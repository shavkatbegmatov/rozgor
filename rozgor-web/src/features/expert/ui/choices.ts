/** The items a Combobox offers and how typing narrows them. */
import { normalizeText } from '../model/filter';

export interface ChoiceItem {
  value: number;
  label: string;
  /** Shown dimmed after the label (a parent category, a currency). */
  hint?: string;
  /** 1: a child category, indented. */
  depth?: number;
  /** A heading the item is listed under (consecutive items of one group form one run). */
  group?: string;
}

/** A run of consecutive items under one heading (`group` undefined: items without one). */
export interface ChoiceRun {
  group: string | undefined;
  /** Position of the run's first item in the list. */
  start: number;
  items: ChoiceItem[];
}

/** The list cut into runs of one group, in order: a group that comes back later is a new run. */
export function choiceRuns(items: readonly ChoiceItem[]): ChoiceRun[] {
  const runs: ChoiceRun[] = [];
  items.forEach((item, i) => {
    const last = runs[runs.length - 1];
    if (last && last.group === item.group) last.items.push(item);
    else runs.push({ group: item.group, start: i, items: [item] });
  });
  return runs;
}

export function filterChoices(items: readonly ChoiceItem[], query: string): ChoiceItem[] {
  const q = normalizeText(query.trim());
  if (!q) return [...items];
  return items.filter((i) => normalizeText(`${i.label} ${i.hint ?? ''}`).includes(q));
}

/** The one option typed text stands for: the only match, or the only exact label; else null. */
export function resolveTyped(items: readonly ChoiceItem[], query: string): ChoiceItem | null {
  const q = query.trim();
  if (!q) return null;
  const shown = filterChoices(items, q);
  if (shown.length === 1) return shown[0]!;
  const exact = shown.filter((i) => normalizeText(i.label) === normalizeText(q));
  return exact.length === 1 ? exact[0]! : null;
}
