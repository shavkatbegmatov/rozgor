import { useMemo } from 'react';
import { dictionaries, translate, type Dictionaries, type MessageKey, type Params } from '../../i18n';
import { useT } from '../../i18n/context';
import { uzUtil } from './strings';

/**
 * The utilities area's own strings live in its lazy chunk (strings.ts), merged over the main
 * dictionary: these screens can use every key of both, and the initial bundle carries none of them.
 * Other locales fall back exactly as in the main dictionary.
 */
export type UtilKey = MessageKey | keyof typeof uzUtil;
export type UT = (key: UtilKey, params?: Params) => string;

const DICTS: Dictionaries<UtilKey> = {
  uz: { ...dictionaries.uz, ...uzUtil },
  'uz-Cyrl': dictionaries['uz-Cyrl'], // live: generated from uz on use
  ru: dictionaries.ru, // live: the Russian pack is merged in when it loads
};

export function translateUtil(locale: Parameters<typeof translate>[0], key: UtilKey, params?: Params): string {
  return translate<UtilKey>(locale, key, params, DICTS);
}

/** `const { t } = useUt(); t('util.title')` — like useT, with the utilities strings too. */
export function useUt(): { t: UT } {
  const { locale } = useT();
  return useMemo(() => ({ t: (key: UtilKey, params?: Params) => translateUtil(locale, key, params) }), [locale]);
}
