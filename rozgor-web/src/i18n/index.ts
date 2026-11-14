import { uz } from './uz';
import type { Locale } from '../api/types';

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

export function translate(locale: Locale, key: MessageKey, params?: Params, dicts = dictionaries): string {
  const template = dicts[locale]?.[key] ?? uz[key];
  if (!params) return template;
  return template.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match,
  );
}

export function isLocale(value: unknown): value is Locale {
  return typeof value === 'string' && (LOCALES as readonly string[]).includes(value);
}
