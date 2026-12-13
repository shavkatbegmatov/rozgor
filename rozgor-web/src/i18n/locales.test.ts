import { beforeAll, describe, expect, it } from 'vitest';
import { dictionaries, loadLocale, localeReady, translate } from './index';
import { activeLocale, setActiveLocale } from './active';
import { formatMoney } from '../lib/money';
import { formatDay, formatDayHeading, formatMonth } from '../lib/dateLabels';
import { uzCore } from './uz.core';
import { uzMore } from './uz.more';
import { uzKids } from './uz.kids';
import { uzSmart } from './uz.smart';
import { uzOffline } from './uz.offline';
import { uzUtil } from '../features/utilities/strings';
import { uzPlan } from '../features/planning/strings';
import { uzCircle } from '../features/circles/strings';
import { uzGift } from '../features/gifts/strings';
import { uzPocket } from '../features/pocket/strings';
import { uzShared } from '../features/sharedUtilities/strings';
import { uzExpert } from '../features/expert/strings';
import { uzShop } from '../features/shopping/strings';
import { ruCore } from './ru.core';
import { ruMore } from './ru.more';
import { ruKids } from './ru.kids';
import { ruSmart } from './ru.smart';
import { ruOffline } from './ru.offline';
import { ruUtil } from '../features/utilities/strings.ru';
import { ruPlan } from '../features/planning/strings.ru';
import { ruCircle } from '../features/circles/strings.ru';
import { ruGift } from '../features/gifts/strings.ru';
import { ruPocket } from '../features/pocket/strings.ru';
import { ruShared } from '../features/sharedUtilities/strings.ru';
import { ruExpert } from '../features/expert/strings.ru';
import { ruShop } from '../features/shopping/strings.ru';
import { ru } from './ru';
import { translit } from './translit';
import { translateUtil } from '../features/utilities/i18n';
import type { MessageKey } from './index';

const parts: [string, Record<string, string>, Record<string, string>][] = [
  ['core', uzCore, ruCore],
  ['more', uzMore, ruMore],
  ['kids', uzKids, ruKids],
  ['smart', uzSmart, ruSmart],
  ['offline', uzOffline, ruOffline],
  ['utilities', uzUtil, ruUtil],
  ['planning', uzPlan, ruPlan],
  ['circles', uzCircle, ruCircle],
  ['gifts', uzGift, ruGift],
  ['pocket', uzPocket, ruPocket],
  ['sharedUtilities', uzShared, ruShared],
  ['expert', uzExpert, ruExpert],
  ['shopping', uzShop, ruShop],
];

/** Placeholder names of a template ({name}, {name|dat}, {count:a|b|c} all name their parameter). */
const names = (s: string) => [...new Set([...s.matchAll(/\{(\w+)(?:[|:][^{}]*)?\}/g)].map((m) => m[1]))].sort();

describe('Russian (CLAUDE.md, "Tillar": every uz key, the same placeholders)', () => {
  it.each(parts)('%s: the same keys as Uzbek', (_, uz, ruPart) => {
    expect(Object.keys(ruPart).sort()).toEqual(Object.keys(uz).sort());
  });

  it.each(parts)('%s: the same placeholders, well-formed plural and case slots', (_, uz, ruPart) => {
    const bad: string[] = [];
    for (const [key, text] of Object.entries(ruPart)) {
      if (text.trim() === '') bad.push(`${key}: empty`);
      if (names(text).join() !== names(uz[key] ?? '').join()) bad.push(`${key}: {${names(text).join()}} vs uz {${names(uz[key] ?? '').join()}}`);
      for (const [slot, name, c] of text.matchAll(/\{(\w+)\|(\w+)\}/g)) if (!(c === 'gen' && name === 'month')) bad.push(`${key}: ${slot}`);
      for (const [slot, , forms] of text.matchAll(/\{(\w+):([^{}]*)\}/g)) if (forms!.split('|').length !== 3) bad.push(`${key}: ${slot}`);
      if (/[ʻʼ]/.test(text.replace(/Roʻzgʻor/g, ''))) bad.push(`${key}: Uzbek letters left`);
    }
    expect(bad).toEqual([]);
  });

  it('the pack is all the parts', () => {
    expect(Object.keys(ru).length).toBe(parts.reduce((n, [, uz]) => n + Object.keys(uz).length, 0));
  });
});

describe('language packs', () => {
  beforeAll(async () => {
    await Promise.all([loadLocale('ru'), loadLocale('uz-Cyrl')]);
  });

  it('are loaded on demand and then ready', () => {
    expect(localeReady('ru') && localeReady('uz-Cyrl')).toBe(true);
    expect(dictionaries.ru['home.balance']).toBe(ruCore['home.balance']);
    expect(dictionaries['uz-Cyrl']).toEqual({}); // never stored
  });

  it('uz-Cyrl is generated from uz, placeholders untouched', () => {
    expect(translate('uz-Cyrl', 'home.balance')).toBe('Умумий баланс');
    expect(translate('uz-Cyrl', 'home.greeting', { name: 'Dilnoza' })).toBe('Ассалому алайкум, Dilnoza');
    expect(translate('uz-Cyrl', 'home.greeting')).toBe(translit(uzCore['home.greeting']));
  });

  it('uz-Cyrl: a Cyrillic name gets a Cyrillic ending, a Latin one the .plain sentence', () => {
    expect(translate('uz-Cyrl', 'internal.youOwe', { name: 'Бек', amount: '5' })).toBe('Сиз Бекка 5 қарздорсиз');
    expect(translate('uz-Cyrl', 'internal.youOwe', { name: 'Bek', amount: '5' })).toBe(
      translit(uzMore['internal.youOwe.plain']).replace('{amount}', '5').replace('{name}', 'Bek'),
    );
  });

  it('a lazy area (its own dictionary) is generated and translated too', () => {
    expect(translateUtil('uz-Cyrl', 'util.title')).toBe(translit(uzUtil['util.title']));
    expect(translateUtil('ru', 'util.title')).toBe(ruUtil['util.title']);
  });

  it('ru: plural forms by the number', () => {
    const t = (count: number) => translate('ru', 'home.members', { count });
    expect(ruMore['home.members']).toContain('{count:');
    expect([t(1), t(3), t(5), t(21), t(112)]).toEqual([
      '1 участник',
      '3 участника',
      '5 участников',
      '21 участник',
      '112 участников',
    ]);
  });

  it('ru: a missing text falls back to uz', () => {
    const key = 'home.balance' as MessageKey;
    const saved = dictionaries.ru[key];
    delete dictionaries.ru[key];
    expect(translate('ru', key)).toBe(uzCore['home.balance']);
    dictionaries.ru[key] = saved;
  });

  it('dates: the month after a day is genitive in Russian', () => {
    const t = (locale: 'uz' | 'uz-Cyrl' | 'ru') => (key: MessageKey, params?: Record<string, string | number>) => translate(locale, key, params);
    expect(formatDay(t('uz'), '2026-11-14', '2026-11-17')).toBe('14-noyabr');
    expect(formatDay(t('uz-Cyrl'), '2026-11-14', '2026-11-17')).toBe('14-ноябрь');
    expect(formatDay(t('ru'), '2026-11-14', '2026-11-17')).toBe('14 ноября');
    expect(formatDay(t('ru'), '2025-05-02', '2026-11-17')).toBe('2 мая 2025 г.');
    expect(formatDayHeading(t('ru'), '2026-11-14', '2026-11-17')).toBe('14 ноября, суббота');
    expect(formatDayHeading(t('uz-Cyrl'), '2026-11-14', '2026-11-17')).toBe('14-ноябрь, шанба');
    expect(formatMonth(t('ru'), { year: 2026, month: 3 }, { year: 2026, month: 11 })).toBe('Март');
  });

  it('money: the soʻm by the language shown, numbers alike', () => {
    const was = activeLocale();
    const amounts = (['uz', 'uz-Cyrl', 'ru'] as const).map((l) => {
      setActiveLocale(l);
      return formatMoney(125_000_050, 'UZS');
    });
    setActiveLocale(was);
    const nbsp = String.fromCharCode(0xa0);
    expect(amounts).toEqual(['soʻm', 'сўм', 'сум'].map((s) => ['1', '250', '000,50', s].join(nbsp)));
  });
});
