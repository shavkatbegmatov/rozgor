import { uz } from './uz';
import type { Locale } from '../api/types';
import { inflectUz, type GrammaticalCase } from './grammar';

export type MessageKey = keyof typeof uz;
export type Dictionary = Record<MessageKey, string>;
export type Params = Record<string, string | number>;

/**
 * uz-Cyrl and ru are intentionally empty in Phase 0: every missing key falls back to `uz`.
 * Filling them later is a data change only.
 */
const dictionaries: Record<Locale, Partial<Dictionary>> = {
  uz,
  'uz-Cyrl': {},
  ru: {},
};

export const DEFAULT_LOCALE: Locale = 'uz';
export const LOCALES: readonly Locale[] = ['uz', 'uz-Cyrl', 'ru'];

/**
 * Case endings by the language of the template that is actually rendered (not the user's locale:
 * an empty dictionary falls back to Uzbek-Latin text, which needs Uzbek-Latin endings). A language
 * without an inflector here never gets an ending glued on.
 */
const INFLECTORS: Partial<Record<Locale, (name: string, grammaticalCase: GrammaticalCase) => string | null>> = {
  uz: inflectUz,
};

/** `{name}` or `{name|dat}` / `{name|abl}` (the name in that grammatical case). */
const SLOT = /\{(\w+)(?:\|(dat|abl))?\}/g;

/**
 * Renders `key` in `locale`, falling back to `uz`. A template with case slots (`{creditor|dat}`)
 * whose name the template's language cannot inflect (Cyrillic, an emoji at the end, …) is replaced
 * by the same dictionary's `<key>.plain` variant: a sentence that needs no ending.
 */
export function translate(locale: Locale, key: MessageKey, params?: Params, dicts = dictionaries): string {
  const own = dicts[locale]?.[key];
  const lang: Locale = own !== undefined ? locale : 'uz';
  const dict: Partial<Dictionary> = (own !== undefined ? dicts[locale] : dicts.uz) ?? uz;
  let template = own ?? dict[key] ?? uz[key];
  if (!params) return template;
  const inflect = INFLECTORS[lang];
  const inflected = (name: string, c: GrammaticalCase) => (inflect ? inflect(name, c) : null);

  const needsPlain = [...template.matchAll(SLOT)].some(
    ([, name, c]) => c !== undefined && Object.prototype.hasOwnProperty.call(params, name!) && inflected(String(params[name!]), c as GrammaticalCase) === null,
  );
  if (needsPlain) {
    const plain = dict[`${key}.plain` as MessageKey];
    if (plain !== undefined) template = plain;
  }
  return template.replace(SLOT, (match, name: string, c: GrammaticalCase | undefined) => {
    if (!Object.prototype.hasOwnProperty.call(params, name)) return match;
    const value = String(params[name]);
    return c ? (inflected(value, c) ?? value) : value;
  });
}

export function isLocale(value: unknown): value is Locale {
  return typeof value === 'string' && (LOCALES as readonly string[]).includes(value);
}
