import { Fragment, useEffect, useMemo, useSyncExternalStore, type ReactNode } from 'react';
import type { Locale } from '../api/types';
import { Splash } from '../ui/Splash';
import { setActiveLocale } from './active';
import { I18nContext, type I18n } from './context';
import { loadLocale, localeReady, onLocaleChange, translate } from './index';

const HTML_LANG: Record<Locale, string> = { uz: 'uz', 'uz-Cyrl': 'uz-Cyrl', ru: 'ru' };

/**
 * Renders children in `locale`. A language other than `uz` needs its pack first (the Russian strings
 * or the Cyrillic transliterator, lazy chunks): until it is there the splash stays, so nothing shows
 * in the wrong language. A changed language re-mounts the tree, so every text, including amounts
 * formatted outside React's context (soʻm / сўм / сум), is redrawn.
 */
export function I18nProvider({ locale, children }: { locale: Locale; children: ReactNode }) {
  const ready = useSyncExternalStore(onLocaleChange, () => localeReady(locale));
  const value = useMemo<I18n>(() => ({ locale, t: (key, params) => translate(locale, key, params) }), [locale]);

  useEffect(() => {
    if (!ready) void loadLocale(locale);
  }, [locale, ready]);

  useEffect(() => {
    document.documentElement.lang = HTML_LANG[locale];
  }, [locale]);

  if (!ready) return <Splash />;
  setActiveLocale(locale); // before the children render; idempotent
  return (
    <I18nContext.Provider value={value}>
      <Fragment key={locale}>{children}</Fragment>
    </I18nContext.Provider>
  );
}
