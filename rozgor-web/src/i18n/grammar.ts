/**
 * Grammar the dictionaries need per language (CLAUDE.md, "Tillar"). The Go side
 * (rozgor-api/internal/i18n) has the same rules; rozgor-api/internal/i18n/translit.json holds the
 * vectors both test suites check.
 *
 * Case endings for names inserted into sentences ("Dilnozaga", "Jasurdan"). Names are user-entered
 * or come from Telegram, so only the regular rules apply, and only to names written in the script
 * of the sentence that end in a letter: the dative is -ga, -ka after k, -qa after q (Cyrillic -га,
 * -ка, -қа); the ablative is always -dan (-дан). Anything else (the other script, an emoji or a
 * bracket at the end, digits) returns null: gluing an ending onto it would be wrong, so the caller
 * (translate) switches to a sentence that needs no ending.
 */

export type GrammaticalCase = 'dat' | 'abl' | 'gen';

/** Latin words separated by single spaces or hyphens; apostrophes (oʻ, gʻ, tutuq) inside words. */
const LATIN_NAME = /^[A-Za-z][A-Za-zʻʼ'`‘’]*(?:[ -][A-Za-z][A-Za-zʻʼ'`‘’]*)*$/;
/** The same for Uzbek Cyrillic. */
const CYRILLIC_NAME = /^[А-Яа-яЁёЎўҚқҒғҲҳ][А-Яа-яЁёЎўҚқҒғҲҳʼ]*(?:[ -][А-Яа-яЁёЎўҚқҒғҲҳ][А-Яа-яЁёЎўҚқҒғҲҳʼ]*)*$/;

export function uzInflectable(name: string): boolean {
  const n = name.trim();
  return n.length > 0 && LATIN_NAME.test(n) && /[A-Za-z]$/.test(n);
}

function inflect(n: string, grammaticalCase: GrammaticalCase, [ga, ka, qa, dan]: readonly string[]): string {
  const last = n.slice(-1).toLowerCase();
  let suffix = grammaticalCase === 'abl' ? dan! : last === ka![0] ? ka! : last === qa![0] ? qa! : ga!;
  // "JASUR" → "JASURGA": an all-caps name keeps its case.
  if (n.length > 1 && n === n.toUpperCase()) suffix = suffix.toUpperCase();
  return n + suffix;
}

/** The name with the Uzbek (Latin) ending, or null when the rules cannot inflect it safely. */
export function inflectUz(name: string, grammaticalCase: GrammaticalCase): string | null {
  const n = name.trim();
  if (grammaticalCase === 'gen' || !uzInflectable(n)) return null;
  return inflect(n, grammaticalCase, ['ga', 'ka', 'qa', 'dan']);
}

/** The same in Uzbek Cyrillic, for names written in Cyrillic ("Дилнозага"). */
export function inflectUzCyrl(name: string, grammaticalCase: GrammaticalCase): string | null {
  const n = name.trim();
  if (grammaticalCase === 'gen' || !CYRILLIC_NAME.test(n)) return null;
  return inflect(n, grammaticalCase, ['га', 'ка', 'қа', 'дан']);
}

export const dative = (name: string) => inflectUz(name, 'dat');
export const ablative = (name: string) => inflectUz(name, 'abl');

/**
 * Russian: only the genitive of a month name after a day number (`{month|gen}`: "ноябрь" →
 * "ноября", "май" → "мая", "март" → "марта"). Names of people are never inflected (null).
 */
export function inflectRu(word: string, grammaticalCase: GrammaticalCase): string | null {
  if (grammaticalCase !== 'gen' || !/^[а-яё]+$/i.test(word)) return null;
  if (/[ьй]$/.test(word)) return word.slice(0, -1) + 'я';
  return /[ая]$/.test(word) ? word : word + 'а';
}

/**
 * Index of the Russian plural form for n: 0 (one: 1, 21, 101), 1 (few: 2–4, 22–24; also a fraction),
 * 2 (many: 0, 5–20, 25–30, 111).
 */
export function pluralRu(n: number): number {
  if (!Number.isInteger(n)) return 1;
  const a = Math.abs(n);
  const d = a % 10;
  const h = a % 100;
  if (d === 1 && h !== 11) return 0;
  if (d >= 2 && d <= 4 && (h < 12 || h > 14)) return 1;
  return 2;
}
