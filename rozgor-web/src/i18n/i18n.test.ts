import { describe, expect, it } from 'vitest';
import { translate, type Dictionary } from './index';
import { uz } from './uz';
import { uzUtil } from '../features/utilities/strings';
import { uzPlan } from '../features/planning/strings';
import { uzExpert } from '../features/expert/strings';
import { uzShop } from '../features/shopping/strings';

describe('translate', () => {
  it('returns the uz text and interpolates params', () => {
    expect(translate('uz', 'home.greeting', { name: 'Dilnoza' })).toBe('Assalomu alaykum, Dilnoza');
    expect(translate('uz', 'home.members', { count: 3 })).toBe('3 aʼzo');
  });

  it('falls back to uz for locales without that key', () => {
    expect(translate('ru', 'login.title')).toBe(uz['login.title']);
    expect(translate('uz-Cyrl', 'settings.title')).toBe(uz['settings.title']);
  });

  it('prefers the locale text when present', () => {
    const dicts: Record<'uz' | 'uz-Cyrl' | 'ru', Partial<Dictionary>> = { uz, 'uz-Cyrl': {}, ru: { 'settings.title': 'Настройки' } };
    expect(translate('ru', 'settings.title', undefined, dicts)).toBe('Настройки');
    expect(translate('ru', 'login.title', undefined, dicts)).toBe(uz['login.title']);
  });

  it('case slots: Uzbek endings in Uzbek-Latin templates, whatever the locale', () => {
    expect(translate('uz', 'internal.youOwe', { name: 'Bek', amount: '5 soʻm' })).toBe('Siz Bekka 5 soʻm qarzdorsiz');
    expect(translate('ru', 'internal.youOwe', { name: 'Bek', amount: '5 soʻm' })).toBe('Siz Bekka 5 soʻm qarzdorsiz');
    expect(translate('uz-Cyrl', 'debt.actionHint.borrowedMore', { name: 'Hamkorbank' })).toBe('Hamkorbankdan yana qarz oldingiz: qarz oshadi.');
  });

  it('a name the template language cannot inflect switches to the .plain sentence', () => {
    expect(translate('uz', 'internal.youOwe', { name: 'Дилноза', amount: '5 soʻm' })).toBe(uz['internal.youOwe.plain'].replace('{amount}', '5 soʻm').replace('{name}', 'Дилноза'));
    expect(translate('uz', 'debt.actionHint.lentMore', { name: 'Onam ❤️' })).toBe('Yana qarz berdingiz (qarzdor — Onam ❤️): qarz oshadi.');
  });

  it('a translated template is never given Uzbek endings', () => {
    const dicts: Record<'uz' | 'uz-Cyrl' | 'ru', Partial<Dictionary>> = {
      uz,
      'uz-Cyrl': {},
      ru: { 'internal.youOwe': 'Вы должны {name|dat} {amount}', 'internal.youOwe.plain': 'Вы должны {amount}. Кому: {name}' },
    };
    // No Russian inflector: the plain sentence of the same (Russian) dictionary.
    expect(translate('ru', 'internal.youOwe', { name: 'Dilnoza', amount: '5' }, dicts)).toBe('Вы должны 5. Кому: Dilnoza');
  });

  it('every key with a case slot has a .plain variant without one', () => {
    const keys = Object.keys(uz) as (keyof typeof uz)[];
    const slotted = keys.filter((k) => /\{\w+\|(dat|abl)\}/.test(uz[k]));
    expect(slotted.length).toBeGreaterThan(0);
    for (const key of slotted) {
      const plain = (uz as Record<string, string>)[`${key}.plain`];
      expect(plain, key).toBeDefined();
      expect(plain).not.toMatch(/\|(dat|abl)\}/);
    }
  });

  it('leaves unknown placeholders untouched', () => {
    expect(translate('uz', 'home.greeting', {})).toBe('Assalomu alaykum, {name}');
  });
});

describe('uz dictionary orthography (CLAUDE.md rule 8)', () => {
  // The utilities, planning, expert and shopping areas' lazy dictionaries follow the same rules.
  const entries = [...Object.entries(uz), ...Object.entries(uzUtil), ...Object.entries(uzPlan), ...Object.entries(uzExpert), ...Object.entries(uzShop)];

  it('the utilities dictionary does not redefine main keys', () => {
    expect(Object.keys(uzUtil).filter((k) => k in uz)).toEqual([]);
  });

  it('the planning dictionary redefines neither main nor utilities keys', () => {
    expect(Object.keys(uzPlan).filter((k) => k in uz || k in uzUtil)).toEqual([]);
  });

  it('the expert dictionary redefines no main key', () => {
    expect(Object.keys(uzExpert).filter((k) => k in uz)).toEqual([]);
  });

  it('the shopping dictionary redefines no main key', () => {
    expect(Object.keys(uzShop).filter((k) => k in uz)).toEqual([]);
  });

  it('has no ASCII apostrophes, backticks or typographic quotes standing in for ʻ / ʼ', () => {
    const bad = entries.filter(([, v]) => /['`‘’]/.test(v));
    expect(bad).toEqual([]);
  });

  it('writes oʻ / gʻ with U+02BB, not U+02BC', () => {
    const bad = entries.filter(([, v]) => /[oOgG]ʼ/.test(v));
    expect(bad).toEqual([]);
  });
});

describe('dictionary split (initial strings vs. lazily loaded ones)', () => {
  it('core, more and the phase 6 areas do not overlap, and together are the whole dictionary', async () => {
    const { uzCore } = await import('./uz.core');
    const { uzMore } = await import('./uz.more');
    const { uzKids } = await import('./uz.kids');
    const { uzSmart } = await import('./uz.smart');
    const { uzOffline } = await import('./uz.offline');
    const parts = [uzCore, uzMore, uzKids, uzSmart, uzOffline].map((p) => Object.keys(p));
    const all = parts.flat();
    expect(all.filter((k, i) => all.indexOf(k) !== i)).toEqual([]);
    expect([...all].sort()).toEqual(Object.keys(uz).sort());
  });
});
