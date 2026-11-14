import { createContext, useContext } from 'react';
import type { Locale } from '../api/types';
import { DEFAULT_LOCALE, translate, type MessageKey, type Params } from './index';

export interface I18n {
  locale: Locale;
  t: (key: MessageKey, params?: Params) => string;
}

export const I18nContext = createContext<I18n>({
  locale: DEFAULT_LOCALE,
  t: (key, params) => translate(DEFAULT_LOCALE, key, params),
});

/** `const { t } = useT(); t('login.title')` */
export function useT(): I18n {
  return useContext(I18nContext);
}
