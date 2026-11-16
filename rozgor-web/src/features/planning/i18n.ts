import { useMemo } from 'react';
import { dictionaries, translate, type Dictionaries, type MessageKey, type Params } from '../../i18n';
import { useT } from '../../i18n/context';
import { uzPlan } from './strings';

/**
 * The planning area's own strings live in its lazy chunk (strings.ts), merged over the main
 * dictionary, exactly like the utilities area (features/utilities/i18n.ts).
 */
export type PlanKey = MessageKey | keyof typeof uzPlan;
export type PT = (key: PlanKey, params?: Params) => string;

const DICTS: Dictionaries<PlanKey> = {
  uz: { ...dictionaries.uz, ...uzPlan },
  'uz-Cyrl': dictionaries['uz-Cyrl'], // live: generated from uz on use
  ru: dictionaries.ru, // live: the Russian pack is merged in when it loads
};

export function translatePlan(locale: Parameters<typeof translate>[0], key: PlanKey, params?: Params): string {
  return translate<PlanKey>(locale, key, params, DICTS);
}

/** `const { t } = usePt(); t('budget.title')` — like useT, with the planning strings too. */
export function usePt(): { t: PT } {
  const { locale } = useT();
  return useMemo(() => ({ t: (key: PlanKey, params?: Params) => translatePlan(locale, key, params) }), [locale]);
}
