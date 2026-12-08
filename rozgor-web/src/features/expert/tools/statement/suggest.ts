/**
 * A category for a statement row that will be added, from the rows already loaded. Pure.
 *
 *   history   loaded rows (saved and drafted) of the same type — expense or income — with a note and
 *             a category that may still be chosen: never an archived one, never the "Sirli xarajat"
 *             system category, never from a secret row (its category says nothing to anyone else).
 *   match     the most frequent category among rows whose normalised note equals this one; else among
 *             rows whose first two words (letters only) are the same. A tie goes to the category used
 *             most recently.
 *   otherwise null: the dialog's default for the type ("standart").
 */
import type { Category, Transaction } from '../../../../api/types';
import { normName } from '../paste/cells';

export type Kind = 'expense' | 'income';

/** A note for comparing: lower case, one apostrophe, one space, no digits or signs at the edges. */
export function noteKey(note: string): string {
  return normName(note)
    .replace(/[\d*#№]+/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

/** The first two words of letters ("payme korzinka"), or null when the note has none. */
export function wordsKey(note: string): string | null {
  const words = normName(note).match(/\p{L}+/gu) ?? [];
  return words.length === 0 ? null : words.slice(0, 2).join(' ');
}

interface Tally {
  count: number;
  last: number;
}

export interface CategoryIndex {
  byNote: Map<string, Map<number, Tally>>;
  byWords: Map<string, Map<number, Tally>>;
}

/** Usable as a suggestion: known, active, not the secret system category, of this kind. */
export function suggestable(category: Category | undefined, kind: Kind): boolean {
  return !!category && !category.archived && category.systemKey !== 'secret' && category.kind === kind;
}

export function buildCategoryIndex(rows: Iterable<Pick<Transaction, 'type' | 'note' | 'categoryId' | 'occurredAt' | 'secret'>>, category: (id: number) => Category | undefined): CategoryIndex {
  const index: CategoryIndex = { byNote: new Map(), byWords: new Map() };
  const add = (map: Map<string, Map<number, Tally>>, key: string, id: number, at: number) => {
    let tallies = map.get(key);
    if (!tallies) {
      tallies = new Map<number, Tally>();
      map.set(key, tallies);
    }
    const t = tallies.get(id);
    if (t) {
      t.count++;
      t.last = Math.max(t.last, at);
    } else tallies.set(id, { count: 1, last: at });
  };
  for (const tx of rows) {
    if ((tx.type !== 'expense' && tx.type !== 'income') || tx.secret || tx.categoryId === null || !tx.note.trim()) continue;
    if (!suggestable(category(tx.categoryId), tx.type)) continue;
    const at = Date.parse(tx.occurredAt);
    add(index.byNote, `${tx.type}|${noteKey(tx.note)}`, tx.categoryId, at);
    const words = wordsKey(tx.note);
    if (words) add(index.byWords, `${tx.type}|${words}`, tx.categoryId, at);
  }
  return index;
}

function top(tallies: Map<number, Tally> | undefined): number | null {
  if (!tallies) return null;
  let best: [number, Tally] | null = null;
  for (const entry of tallies) {
    const [id, t] = entry;
    if (!best || t.count > best[1].count || (t.count === best[1].count && (t.last > best[1].last || (t.last === best[1].last && id < best[0])))) best = entry;
  }
  return best?.[0] ?? null;
}

/** The suggested category for a row of this kind and note (null: none from history). */
export function suggestCategory(index: CategoryIndex, kind: Kind, note: string): number | null {
  if (!note.trim()) return null;
  const exact = top(index.byNote.get(`${kind}|${noteKey(note)}`));
  if (exact !== null) return exact;
  const words = wordsKey(note);
  return words ? top(index.byWords.get(`${kind}|${words}`)) : null;
}
