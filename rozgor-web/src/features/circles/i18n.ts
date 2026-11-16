import { useMemo } from 'react';
import { dictionaries, translate, type Dictionaries, type MessageKey, type Params } from '../../i18n';
import { useT } from '../../i18n/context';
import { uzCircle } from './strings';

/**
 * The circle area's own strings live in its lazy chunk (strings.ts), merged over the main
 * dictionary, like the utilities and planning areas.
 */
export type CircleKey = MessageKey | keyof typeof uzCircle;
export type CT = (key: CircleKey, params?: Params) => string;

const DICTS: Dictionaries<CircleKey> = {
  uz: { ...dictionaries.uz, ...uzCircle },
  'uz-Cyrl': dictionaries['uz-Cyrl'], // live: generated from uz on use
  ru: dictionaries.ru, // live: the Russian pack is merged in when it loads
};

export function translateCircle(locale: Parameters<typeof translate>[0], key: CircleKey, params?: Params): string {
  return translate<CircleKey>(locale, key, params, DICTS);
}

/** `const { t } = useCt(); t('circle.title')` — like useT, with the circle strings too. */
export function useCt(): { t: CT } {
  const { locale } = useT();
  return useMemo(() => ({ t: (key: CircleKey, params?: Params) => translateCircle(locale, key, params) }), [locale]);
}
