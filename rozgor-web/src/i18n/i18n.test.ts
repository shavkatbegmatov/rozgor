import { describe, expect, it } from 'vitest';
import { translate, type Dictionary } from './index';
import { uz } from './uz';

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

  it('leaves unknown placeholders untouched', () => {
    expect(translate('uz', 'home.greeting', {})).toBe('Assalomu alaykum, {name}');
  });
});

describe('uz dictionary orthography (CLAUDE.md rule 8)', () => {
  const entries = Object.entries(uz);

  it('has no ASCII apostrophes, backticks or typographic quotes standing in for ʻ / ʼ', () => {
    const bad = entries.filter(([, v]) => /['`‘’]/.test(v));
    expect(bad).toEqual([]);
  });

  it('writes oʻ / gʻ with U+02BB, not U+02BC', () => {
    const bad = entries.filter(([, v]) => /[oOgG]ʼ/.test(v));
    expect(bad).toEqual([]);
  });
});
