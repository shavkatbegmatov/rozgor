import type { uz } from './uz';
import { uzCore } from './uz.core';
import type { Locale } from '../api/types';
import { inflectRu, inflectUz, inflectUzCyrl, pluralRu, type GrammaticalCase } from './grammar';

export type MessageKey = keyof typeof uz;
export type Dictionary = Record<MessageKey, string>;
export type Params = Record<string, string | number>;
/**
 * Dictionaries per locale. Feature areas that load lazily keep their own strings in their chunk and
 * pass `uz` merged with them (see features/utilities/i18n.ts); the main dictionary stays small.
 */
export type Dictionaries<K extends string = MessageKey> = Record<Locale, Partial<Record<K, string>>> & {
  uz: Partial<Record<K, string>>;
};

/**
 * Languages (CLAUDE.md, "Tillar"). `uz` (Latin) is the source: it starts with the initial-bundle
 * strings and the rest (uz.more.ts, the areas' strings) is merged in when a lazy screen loads.
 * `ru` stays empty until the Russian pack — every Russian string, one lazy chunk (ru.ts) — is
 * loaded for a user who chose it. `uz-Cyrl` is never written: its texts are generated from `uz` on
 * use (translit.ts, a lazy chunk too); an entry put there would override the generated text.
 * Every missing text falls back to `uz`.
 */
export const dictionaries: Record<Locale, Partial<Dictionary>> = {
  uz: { ...uzCore },
  'uz-Cyrl': {},
  ru: {},
};

/** Merges a lazily loaded part of a dictionary (idempotent). */
export function addStrings(locale: Locale, strings: Partial<Dictionary>): void {
  Object.assign(dictionaries[locale], strings);
}

export const DEFAULT_LOCALE: Locale = 'uz';
export const LOCALES: readonly Locale[] = ['uz', 'uz-Cyrl', 'ru'];

// ── Language packs ──────────────────────────────────────────────────────────

let toCyrillic: ((s: string) => string) | null = null;
const cyrillicCache = new Map<string, string>();
const ready = new Set<Locale>(['uz']);
const failed = new Set<Locale>();
const loading = new Map<Locale, Promise<void>>();
const listeners = new Set<() => void>();

/** True once a language can render: its pack is loaded (or failed to: it then shows `uz`). */
export function localeReady(locale: Locale): boolean {
  return ready.has(locale) || failed.has(locale);
}

/** Subscribes to pack loads (useSyncExternalStore). */
export function onLocaleChange(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/**
 * Loads what a language needs beyond `uz`: the Russian pack, or the transliterator for uz-Cyrl. A
 * failed load (offline, a deploy replaced the chunk) leaves the language showing `uz` texts and is
 * tried again on the next call.
 */
export function loadLocale(locale: Locale): Promise<void> {
  if (ready.has(locale)) return Promise.resolve();
  let pending = loading.get(locale);
  if (!pending) {
    const load =
      locale === 'ru'
        ? import('./ru').then((m) => addStrings('ru', m.ru))
        : import('./translit').then((m) => {
            toCyrillic = m.translit;
          });
    pending = load
      .then(
        () => {
          ready.add(locale);
          failed.delete(locale);
        },
        () => {
          failed.add(locale);
        },
      )
      .finally(() => {
        loading.delete(locale);
        listeners.forEach((listener) => listener());
      });
    loading.set(locale, pending);
  }
  return pending;
}

function cyrillic(text: string): string | undefined {
  if (!toCyrillic) return undefined;
  let out = cyrillicCache.get(text);
  if (out === undefined) {
    out = toCyrillic(text);
    cyrillicCache.set(text, out);
  }
  return out;
}

// ── Rendering ───────────────────────────────────────────────────────────────

/**
 * Case endings by the language of the template that is actually rendered (not the user's locale:
 * a text missing in the locale falls back to Uzbek-Latin text, which needs Uzbek-Latin endings).
 * Russian inflects only month names (`{month|gen}`); names of people never get an ending there.
 */
const INFLECTORS: Record<Locale, (name: string, grammaticalCase: GrammaticalCase) => string | null> = {
  uz: inflectUz,
  'uz-Cyrl': inflectUzCyrl,
  ru: inflectRu,
};

/** `{name}` or `{name|dat}` / `{name|abl}` / `{month|gen}` (the value in that grammatical case). */
const SLOT = /\{(\w+)(?:\|(dat|abl|gen))?\}/g;
/** `{count:one|few|many}`: the word form for the number in `count` (Russian plural rules). */
const PLURAL = /\{(\w+):([^{}]*)\}/g;

/** The template of key and its language: the locale's own, uz-Cyrl generated from uz, else uz. */
function lookup<K extends string>(locale: Locale, key: K, dicts: Dictionaries<K>): [string, Locale] | undefined {
  const own = dicts[locale]?.[key];
  if (own !== undefined) return [own, locale];
  const source = dicts.uz[key] ?? (dictionaries.uz as Partial<Record<string, string>>)[key];
  if (source === undefined) return undefined;
  const generated = locale === 'uz-Cyrl' ? cyrillic(source) : undefined;
  return generated !== undefined ? [generated, 'uz-Cyrl'] : [source, 'uz'];
}

/**
 * Renders `key` in `locale`, falling back to `uz`. A template with case slots (`{creditor|dat}`)
 * whose name the template's language cannot inflect (the other script, an emoji at the end, …) is
 * replaced by the same language's `<key>.plain` variant: a sentence that needs no ending.
 */
export function translate<K extends string = MessageKey>(
  locale: Locale,
  key: K,
  params?: Params,
  dicts: Dictionaries<K> = dictionaries as Dictionaries<K>,
): string {
  const found = lookup(locale, key, dicts);
  if (!found) return key;
  let [template] = found;
  const lang = found[1];
  if (!params) return template;
  const has = (name: string) => Object.prototype.hasOwnProperty.call(params, name);
  const inflected = (value: string, c: GrammaticalCase) => INFLECTORS[lang](value, c);

  const needsPlain = [...template.matchAll(SLOT)].some(
    ([, name, c]) => c !== undefined && has(name!) && inflected(String(params[name!]), c as GrammaticalCase) === null,
  );
  if (needsPlain) {
    const plain = lookup(locale, `${key}.plain` as K, dicts);
    if (plain && plain[1] === lang) template = plain[0];
  }
  return template
    .replace(PLURAL, (match, name: string, forms: string) => {
      if (!has(name)) return match;
      const list = forms.split('|');
      const n = Number(params[name]);
      return list[Math.min(Number.isFinite(n) ? pluralRu(n) : list.length - 1, list.length - 1)] ?? match;
    })
    .replace(SLOT, (match, name: string, c: GrammaticalCase | undefined) => {
      if (!has(name)) return match;
      const value = String(params[name]);
      return c ? (inflected(value, c) ?? value) : value;
    });
}

export function isLocale(value: unknown): value is Locale {
  return typeof value === 'string' && (LOCALES as readonly string[]).includes(value);
}
