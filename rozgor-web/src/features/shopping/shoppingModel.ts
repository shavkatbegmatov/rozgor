import type { Account, Category, ShoppingItem, ShoppingList } from '../../api/types';

/**
 * «Oilaviy xarid roʻyxati», the pure part (contract: getShoppingList … clearShoppingItems). No React,
 * no network: the screen and the mock server (src/api/mockShopping.ts) both use these rules, so the
 * client and the fake agree with the server on what a title is and when two titles are "the same".
 *
 * - A title: whitespace at the edges dropped, runs of whitespace inside collapsed to one space (the
 *   server's definition of whitespace: Go `unicode.IsSpace`); at most 80 characters (code points);
 *   no control characters.
 * - The key two titles are compared by: lower case, and the apostrophe look-alikes (ʻ ʼ ‘ ’ ' `) as
 *   one — «Gʻisht», «g'isht» and «G`isht» are one thing on the list.
 * - The input field: «non, sut, tuxum» is three things — commas, semicolons and new lines separate
 *   them; a comma between two digits («1,5 kg») does not. At most 50 things per submit.
 */

export const TITLE_MAX = 80;
export const TITLES_PER_ADD = 50;
/** Things on the list (open and bought; done ones do not count). */
export const LIST_MAX = 200;
/** Things recorded or cleared in one go. */
export const ITEMS_PER_RECORD = 100;
export const NOTE_MAX = 500;

// Go's unicode.IsSpace (JS's \s differs: it has U+FEFF and lacks U+0085).
const SPACES = /[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+/g;
const CONTROL = /\p{Cc}/u;
const APOSTROPHES = /[\u02bb\u02bc\u2018\u2019'`]/g;

/** Length in characters (code points), as the server and JSON Schema count it. */
export const charCount = (s: string): number => [...s].length;

/** A title as the server stores it: trimmed, inner whitespace collapsed to one space. */
export function normalizeTitle(raw: string): string {
  // Not String.trim(): it also drops U+FEFF, which the server keeps.
  const collapsed = raw.replace(SPACES, ' ');
  const start = collapsed.startsWith(' ') ? 1 : 0;
  const end = collapsed.endsWith(' ') ? collapsed.length - 1 : collapsed.length;
  return collapsed.slice(start, Math.max(start, end));
}

/** The comparison key of a title: normalised, lower case, every apostrophe form as ' (as the server keys it). */
export function titleKey(raw: string): string {
  return normalizeTitle(raw).toLowerCase().replace(APOSTROPHES, "'");
}

export type TitleProblem = 'required' | 'too_long' | 'invalid';

/** What is wrong with one (normalised) title, or null. */
export function titleProblem(title: string): TitleProblem | null {
  if (title === '') return 'required';
  if (charCount(title) > TITLE_MAX) return 'too_long';
  if (CONTROL.test(title)) return 'invalid';
  return null;
}

const isDigit = (ch: string | undefined) => ch !== undefined && ch >= '0' && ch <= '9';

/** Splits the field's text at commas (not «1,5»), semicolons and line breaks. */
function splitRaw(text: string): string[] {
  const parts: string[] = [];
  let current = '';
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]!;
    const separator = ch === ';' || ch === '\n' || ch === '\r' || (ch === ',' && !(isDigit(text[i - 1]) && isDigit(text[i + 1])));
    if (separator) {
      parts.push(current);
      current = '';
    } else current += ch;
  }
  parts.push(current);
  return parts;
}

export type SplitResult =
  | { ok: true; titles: string[] }
  | { ok: false; reason: 'empty' }
  | { ok: false; reason: 'too_many'; count: number }
  | { ok: false; reason: 'too_long' | 'invalid'; title: string };

/**
 * The field's text as the titles to send: normalised, empties dropped, repeats (by key) dropped — the
 * server would fold them anyway, and they must not count towards the 50.
 */
export function splitTitles(text: string): SplitResult {
  const titles: string[] = [];
  const seen = new Set<string>();
  for (const part of splitRaw(text)) {
    const title = normalizeTitle(part);
    if (title === '') continue;
    const problem = titleProblem(title);
    if (problem === 'too_long' || problem === 'invalid') return { ok: false, reason: problem, title };
    const key = titleKey(title);
    if (seen.has(key)) continue;
    seen.add(key);
    titles.push(title);
  }
  if (titles.length === 0) return { ok: false, reason: 'empty' };
  if (titles.length > TITLES_PER_ADD) return { ok: false, reason: 'too_many', count: titles.length };
  return { ok: true, titles };
}

// ── The list ───────────────────────────────────────────────────────────────

const byTime = (at: (i: ShoppingItem) => string) => (a: ShoppingItem, b: ShoppingItem) => {
  const ta = at(a);
  const tb = at(b);
  return ta < tb ? -1 : ta > tb ? 1 : a.id - b.id;
};

/**
 * The two sections in the server's order: to buy (by `createdAt`, then `id`), bought (by `boughtAt`,
 * then `id`). Sorted here as well, so an optimistic change shows in its place at once.
 */
export function sections(items: readonly ShoppingItem[]): { open: ShoppingItem[]; bought: ShoppingItem[] } {
  const open = items.filter((i) => i.boughtAt === null).sort(byTime((i) => i.createdAt));
  const bought = items.filter((i) => i.boughtAt !== null).sort(byTime((i) => i.boughtAt!));
  return { open, bought };
}

/** The list in the server's order (to buy, then bought). */
export function listOrder(items: readonly ShoppingItem[]): ShoppingItem[] {
  const { open, bought } = sections(items);
  return [...open, ...bought];
}

/** «Tez-tez olinadi» chips: the server leaves out what is on the list; so does a list changed since. */
export function suggestions(list: Pick<ShoppingList, 'items' | 'frequent'>): string[] {
  const onList = new Set(list.items.map((i) => titleKey(i.title)));
  return list.frequent.filter((title) => !onList.has(titleKey(title)));
}

/**
 * The note an expense gets when none is given (contract: recordShopping): the titles in list order,
 * joined with ", "; over 500 characters — the first 499 and "…".
 */
export function defaultNote(titles: readonly string[]): string {
  const note = titles.join(', ');
  const chars = [...note];
  return chars.length > NOTE_MAX ? `${chars.slice(0, NOTE_MAX - 1).join('')}…` : note;
}

// ── The record form ────────────────────────────────────────────────────────

/** An account the expense form can pick: not archived. */
export function usableAccount(accounts: readonly Account[], id: number | null | undefined): Account | undefined {
  return accounts.find((a) => a.id === id && !a.archived);
}

/** A category the expense form can pick: an expense one, not archived ("Sirli xarajat" is archived). */
export function usableCategory(categories: readonly Category[], id: number | null | undefined): Category | undefined {
  return categories.find((c) => c.id === id && c.kind === 'expense' && !c.archived);
}

/**
 * Account and category the record form opens with: the requester's last shopping expense's, each if
 * the form can still pick it; otherwise the account the expense form would preselect
 * (`fallbackAccountId`, transactions/accountMemory.ts) and the «Oziq-ovqat» system category.
 */
export function recordDefaults(
  lastRecord: ShoppingList['lastRecord'],
  accounts: readonly Account[],
  categories: readonly Category[],
  fallbackAccountId: number | null,
): { accountId: number | null; categoryId: number | null } {
  const account = usableAccount(accounts, lastRecord?.accountId) ?? usableAccount(accounts, fallbackAccountId);
  const food = categories.find((c) => c.systemKey === 'food' && c.kind === 'expense' && !c.archived);
  const category = usableCategory(categories, lastRecord?.categoryId) ?? food;
  return { accountId: account?.id ?? null, categoryId: category?.id ?? null };
}
