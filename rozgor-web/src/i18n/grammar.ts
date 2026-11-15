/**
 * Uzbek (Latin) case endings for names inserted into sentences ("Dilnozaga", "Jasurdan").
 *
 * Names are user-entered or come from Telegram, so only the regular rules apply, and only to names
 * written in Latin letters that end in a letter: the dative is -ga, -ka after k, -qa after q; the
 * ablative is always -dan. Anything else (Cyrillic, an emoji or a bracket at the end, digits, a
 * placeholder) returns null: gluing a Latin suffix onto it would be wrong, so the caller (translate)
 * switches to a sentence that needs no ending.
 */

export type GrammaticalCase = 'dat' | 'abl';

/** Latin words separated by single spaces or hyphens; apostrophes (oʻ, gʻ, tutuq) inside words. */
const LATIN_NAME = /^[A-Za-z][A-Za-zʻʼ'`‘’]*(?:[ -][A-Za-z][A-Za-zʻʼ'`‘’]*)*$/;

export function uzInflectable(name: string): boolean {
  const n = name.trim();
  return n.length > 0 && LATIN_NAME.test(n) && /[A-Za-z]$/.test(n);
}

/** The name with the Uzbek (Latin) ending, or null when the rules cannot inflect it safely. */
export function inflectUz(name: string, grammaticalCase: GrammaticalCase): string | null {
  const n = name.trim();
  if (!uzInflectable(n)) return null;
  const last = n.slice(-1).toLowerCase();
  let suffix = grammaticalCase === 'abl' ? 'dan' : last === 'k' ? 'ka' : last === 'q' ? 'qa' : 'ga';
  // "JASUR" → "JASURGA": an all-caps name keeps its case.
  if (n.length > 1 && n === n.toUpperCase()) suffix = suffix.toUpperCase();
  return n + suffix;
}

export const dative = (name: string) => inflectUz(name, 'dat');
export const ablative = (name: string) => inflectUz(name, 'abl');
