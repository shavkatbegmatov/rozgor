import { useMemo } from 'react';
import { dictionaries, translate, type Dictionaries, type MessageKey, type Params } from '../../i18n';
import { useT } from '../../i18n/context';
import type { Locale } from '../../api/types';
import { uzExpert } from './strings';

/**
 * Expert mode's strings live in its lazy chunk (strings.ts) and are merged over the main dictionary,
 * like the other lazy areas (features/pocket/i18n.ts). Russian comes with the ru pack.
 */
export type ExpertKey = MessageKey | keyof typeof uzExpert;
export type ExpertT = (key: ExpertKey, params?: Params) => string;

const DICTS: Dictionaries<ExpertKey> = {
  uz: { ...dictionaries.uz, ...uzExpert },
  'uz-Cyrl': dictionaries['uz-Cyrl'], // live: generated from uz on use
  ru: dictionaries.ru, // live: the Russian pack (with ruExpert) is merged in when it loads
};

export function translateExpert(locale: Locale, key: ExpertKey, params?: Params): string {
  return translate<ExpertKey>(locale, key, params, DICTS);
}

/** `const { t } = useExpertT(); t('expert.title')` — like useT, with expert mode's strings too. */
export function useExpertT(): { t: ExpertT; locale: Locale } {
  const { locale } = useT();
  return useMemo(() => ({ t: (key: ExpertKey, params?: Params) => translateExpert(locale, key, params), locale }), [locale]);
}
