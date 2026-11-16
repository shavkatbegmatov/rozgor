import { useMemo } from 'react';
import { dictionaries, translate, type Dictionaries, type MessageKey, type Params } from '../../i18n';
import { useT } from '../../i18n/context';
import { uzGift } from './strings';

/** The gift ledger's own strings live in its lazy chunk, merged over the main dictionary. */
export type GiftKey = MessageKey | keyof typeof uzGift;
export type GT = (key: GiftKey, params?: Params) => string;

const DICTS: Dictionaries<GiftKey> = {
  uz: { ...dictionaries.uz, ...uzGift },
  'uz-Cyrl': dictionaries['uz-Cyrl'], // live: generated from uz on use
  ru: dictionaries.ru, // live: the Russian pack is merged in when it loads
};

export function translateGift(locale: Parameters<typeof translate>[0], key: GiftKey, params?: Params): string {
  return translate<GiftKey>(locale, key, params, DICTS);
}

/** `const { t } = useGt(); t('gift.title')` — like useT, with the gift ledger strings too. */
export function useGt(): { t: GT } {
  const { locale } = useT();
  return useMemo(() => ({ t: (key: GiftKey, params?: Params) => translateGift(locale, key, params) }), [locale]);
}
