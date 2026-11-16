import type { Locale } from '../api/types';

/**
 * The language the app renders in now, for formatting that has no `t` at hand (formatMoney's soʻm /
 * сўм / сум). Set by I18nProvider before its children render; the app has one language at a time.
 */
let current: Locale = 'uz';

export const activeLocale = (): Locale => current;

export function setActiveLocale(locale: Locale): void {
  current = locale;
}
