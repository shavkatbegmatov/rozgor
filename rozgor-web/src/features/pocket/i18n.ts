import { useMemo } from 'react';
import { dictionaries, translate, type Dictionaries, type MessageKey, type Params } from '../../i18n';
import { useT } from '../../i18n/context';
import { uzUtil } from '../utilities/strings';
import { uzPocket } from './strings';

/**
 * The pocket-money screens' strings live in their lazy chunk (strings.ts), merged over the main
 * dictionary together with the utilities area's schedule words (weekly / monthly, "Har hafta, …"),
 * exactly like features/utilities/i18n.ts.
 */
export type PocketKey = MessageKey | keyof typeof uzUtil | keyof typeof uzPocket;
export type PocketT = (key: PocketKey, params?: Params) => string;

const DICTS: Dictionaries<PocketKey> = {
  uz: { ...dictionaries.uz, ...uzUtil, ...uzPocket },
  'uz-Cyrl': dictionaries['uz-Cyrl'], // live: generated from uz on use
  ru: dictionaries.ru, // live: the Russian pack (with ruPocket) is merged in when it loads
};

export function translatePocket(locale: Parameters<typeof translate>[0], key: PocketKey, params?: Params): string {
  return translate<PocketKey>(locale, key, params, DICTS);
}

/** `const { t } = usePocketT(); t('pocket.title')` — like useT, with the pocket-money strings too. */
export function usePocketT(): { t: PocketT } {
  const { locale } = useT();
  return useMemo(() => ({ t: (key: PocketKey, params?: Params) => translatePocket(locale, key, params) }), [locale]);
}
