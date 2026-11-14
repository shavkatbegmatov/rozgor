import { useEffect, useMemo, type ReactNode } from 'react';
import type { Locale } from '../api/types';
import { I18nContext, type I18n } from './context';
import { translate } from './index';

const HTML_LANG: Record<Locale, string> = { uz: 'uz', 'uz-Cyrl': 'uz-Cyrl', ru: 'ru' };

export function I18nProvider({ locale, children }: { locale: Locale; children: ReactNode }) {
  const value = useMemo<I18n>(() => ({ locale, t: (key, params) => translate(locale, key, params) }), [locale]);

  useEffect(() => {
    document.documentElement.lang = HTML_LANG[locale];
  }, [locale]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}
