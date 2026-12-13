import { useMemo } from 'react';
import { dictionaries, translate, type Dictionaries, type MessageKey, type Params } from '../../i18n';
import { useT } from '../../i18n/context';
import { uzShop } from './strings';

/** Shopping list strings live in the screen's lazy chunk (strings.ts), merged over the main dictionary. */
export type ShopKey = MessageKey | keyof typeof uzShop;
export type ShopT = (key: ShopKey, params?: Params) => string;

const DICTS: Dictionaries<ShopKey> = {
  uz: { ...dictionaries.uz, ...uzShop },
  'uz-Cyrl': dictionaries['uz-Cyrl'], // live: generated from uz on use
  ru: dictionaries.ru, // live: the Russian pack (with ruShop) is merged in when it loads
};

/** `const { t } = useShopT(); t('shop.title')` — like useT, with the shopping list strings too. */
export function useShopT(): { t: ShopT } {
  const { locale } = useT();
  return useMemo(() => ({ t: (key: ShopKey, params?: Params) => translate<ShopKey>(locale, key, params, DICTS) }), [locale]);
}
