import { useMemo } from 'react';
import { dictionaries, translate, type Dictionaries, type MessageKey, type Params } from '../../i18n';
import { useT } from '../../i18n/context';
import { uzShared } from './strings';

/** Shared utility strings live in this area's lazy chunks (strings.ts), merged over the main dictionary. */
export type SharedKey = MessageKey | keyof typeof uzShared;
export type ST = (key: SharedKey, params?: Params) => string;

const DICTS: Dictionaries<SharedKey> = {
  uz: { ...dictionaries.uz, ...uzShared },
  'uz-Cyrl': dictionaries['uz-Cyrl'], // live: generated from uz on use
  ru: dictionaries.ru, // live: the Russian pack (with ruShared) is merged in when it loads
};

/** `const { t } = useSt(); t('su.title')` — like useT, with the shared utility strings too. */
export function useSt(): { t: ST } {
  const { locale } = useT();
  return useMemo(() => ({ t: (key: SharedKey, params?: Params) => translate<SharedKey>(locale, key, params, DICTS) }), [locale]);
}
