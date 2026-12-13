import { describe, expect, it } from 'vitest';
import { makeAccount, makeCategory } from '../../test/fixtures';
import type { ShoppingItem } from '../../api/types';
import { charCount, defaultNote, listOrder, normalizeTitle, recordDefaults, sections, splitTitles, suggestions, titleKey, titleProblem } from './shoppingModel';

const item = (id: number, over: Partial<ShoppingItem> = {}): ShoppingItem => ({
  id,
  title: `Narsa ${id}`,
  addedBy: 1,
  createdAt: '2026-11-15T07:00:00Z',
  boughtBy: null,
  boughtAt: null,
  ...over,
});

describe('titles', () => {
  it('trims and collapses whitespace as the server does (Go unicode.IsSpace)', () => {
    expect(normalizeTitle('  non \t\t va   sut\n')).toBe('non va sut');
    expect(normalizeTitle('a\u00a0\u00a0b\u2003c\u0085d\u3000')).toBe('a b c d');
    // U+FEFF is not whitespace for the server: it stays.
    expect(normalizeTitle('\ufeffnon')).toBe('\ufeffnon');
  });

  it('the key: lower case, one apostrophe for all its look-alikes', () => {
    const forms = ['Yogʻ', 'yogʼ', 'YOG‘', 'yog’', "yog'", 'yog`', '  Yogʻ  '];
    expect(new Set(forms.map(titleKey))).toEqual(new Set(["yog'"]));
    expect(titleKey('Non  va sut')).toBe(titleKey('non va SUT'));
    expect(titleKey('Non')).not.toBe(titleKey('Nonlar'));
  });

  it('problems: empty, longer than 80 characters (code points), control characters', () => {
    expect(titleProblem('')).toBe('required');
    expect(titleProblem('x'.repeat(80))).toBeNull();
    expect(titleProblem('x'.repeat(81))).toBe('too_long');
    // 80 emoji are 160 UTF-16 units but 80 characters.
    expect(charCount('🍎'.repeat(80))).toBe(80);
    expect(titleProblem('🍎'.repeat(80))).toBeNull();
    expect(titleProblem('non\u0000')).toBe('invalid');
    expect(titleProblem('non\u007f')).toBe('invalid');
  });
});

describe('splitting the field', () => {
  it('commas, semicolons and new lines separate things; empties are dropped', () => {
    expect(splitTitles('non, sut,tuxum ; choy\n\nkartoshka 3 kg,, ')).toEqual({ ok: true, titles: ['non', 'sut', 'tuxum', 'choy', 'kartoshka 3 kg'] });
    expect(splitTitles('olma\r\nnok')).toEqual({ ok: true, titles: ['olma', 'nok'] });
  });

  it('a comma between digits is a decimal comma', () => {
    expect(splitTitles('goʻsht 1,5 kg, sut 2,5%')).toEqual({ ok: true, titles: ['goʻsht 1,5 kg', 'sut 2,5%'] });
    expect(splitTitles('tuxum 10,sut')).toEqual({ ok: true, titles: ['tuxum 10', 'sut'] });
  });

  it('repeats (by key) are sent once', () => {
    expect(splitTitles("Non, non, NON , Yogʻ, yog'")).toEqual({ ok: true, titles: ['Non', 'Yogʻ'] });
  });

  it('nothing to add', () => {
    expect(splitTitles('   ')).toEqual({ ok: false, reason: 'empty' });
    expect(splitTitles(' , ;\n')).toEqual({ ok: false, reason: 'empty' });
  });

  it('at most 50 things per submit (after repeats are folded)', () => {
    const fifty = Array.from({ length: 50 }, (_, i) => `narsa ${i}`);
    expect(splitTitles(fifty.join(', '))).toEqual({ ok: true, titles: fifty });
    expect(splitTitles([...fifty, 'yana'].join(', '))).toEqual({ ok: false, reason: 'too_many', count: 51 });
    expect(splitTitles([...fifty, 'narsa 0'].join(', '))).toMatchObject({ ok: true });
  });

  it('a title over 80 characters or with a control character is named', () => {
    const long = 'x'.repeat(81);
    expect(splitTitles(`non, ${long}, sut`)).toEqual({ ok: false, reason: 'too_long', title: long });
    expect(splitTitles('non, s\u0007ut')).toEqual({ ok: false, reason: 'invalid', title: 's\u0007ut' });
  });
});

describe('the list', () => {
  it('sections in the server order: to buy by createdAt then id, bought by boughtAt then id', () => {
    const items = [
      item(5, { createdAt: '2026-11-15T09:00:00Z' }),
      item(3, { createdAt: '2026-11-15T08:00:00Z', boughtBy: 1, boughtAt: '2026-11-15T10:00:00Z' }),
      item(4, { createdAt: '2026-11-15T08:00:00Z' }),
      item(2, { createdAt: '2026-11-15T08:00:00Z' }),
      item(1, { boughtBy: 2, boughtAt: '2026-11-15T09:30:00Z' }),
      item(6, { boughtBy: 2, boughtAt: '2026-11-15T10:00:00Z' }),
    ];
    const { open, bought } = sections(items);
    expect(open.map((i) => i.id)).toEqual([2, 4, 5]);
    expect(bought.map((i) => i.id)).toEqual([1, 3, 6]);
    expect(listOrder(items).map((i) => i.id)).toEqual([2, 4, 5, 1, 3, 6]);
  });

  it('suggestions leave out what is on the list now', () => {
    expect(suggestions({ items: [item(1, { title: 'Yogʻ' })], frequent: ['Guruch', "yog'", 'Shakar'] })).toEqual(['Guruch', 'Shakar']);
  });
});

describe('default note', () => {
  it('the titles joined with ", "', () => {
    expect(defaultNote(['Non', 'Sut', 'Tuxum'])).toBe('Non, Sut, Tuxum');
    expect(defaultNote([])).toBe('');
  });

  it('over 500 characters: the first 499 and "…" (code points)', () => {
    const titles = Array.from({ length: 10 }, (_, i) => `${i}${'x'.repeat(59)}`); // 10 × 60 + 9 × 2 = 618
    const note = defaultNote(titles);
    expect(charCount(note)).toBe(500);
    expect(note.endsWith('…')).toBe(true);
    expect(note.slice(0, 499)).toBe(titles.join(', ').slice(0, 499));
    const exact = 'x'.repeat(500);
    expect(defaultNote([exact])).toBe(exact);
    const emoji = defaultNote(['🍎'.repeat(80), '🍐'.repeat(80), '🍇'.repeat(80), '🍊'.repeat(80), '🍋'.repeat(80), '🍌'.repeat(80), '🍉'.repeat(80)]);
    expect(charCount(emoji)).toBe(500);
    expect([...emoji].at(-2)).toBe('🍉');
  });
});

describe('record form defaults', () => {
  const accounts = [makeAccount({ id: 1, name: 'Naqd' }), makeAccount({ id: 2, name: 'Humo' }), makeAccount({ id: 3, archived: true })];
  const categories = [
    makeCategory({ id: 10, kind: 'expense', systemKey: 'food', name: 'Oziq-ovqat' }),
    makeCategory({ id: 11, kind: 'expense', parentId: 10, name: 'Bozor' }),
    makeCategory({ id: 12, kind: 'expense', archived: true }),
    makeCategory({ id: 13, kind: 'income' }),
  ];

  it('the last shopping expense: its account and category', () => {
    expect(recordDefaults({ accountId: 2, categoryId: 11 }, accounts, categories, 1)).toEqual({ accountId: 2, categoryId: 11 });
  });

  it('archived or gone: each falls back on its own (the expense form account, «Oziq-ovqat»)', () => {
    expect(recordDefaults({ accountId: 3, categoryId: 11 }, accounts, categories, 1)).toEqual({ accountId: 1, categoryId: 11 });
    expect(recordDefaults({ accountId: 2, categoryId: 12 }, accounts, categories, 1)).toEqual({ accountId: 2, categoryId: 10 });
    expect(recordDefaults({ accountId: 99, categoryId: 13 }, accounts, categories, 1)).toEqual({ accountId: 1, categoryId: 10 });
    expect(recordDefaults(null, accounts, categories, 2)).toEqual({ accountId: 2, categoryId: 10 });
  });

  it('nothing usable: nothing preselected', () => {
    const noFood = categories.map((c) => (c.id === 10 ? { ...c, archived: true } : c));
    expect(recordDefaults(null, accounts, noFood, 3)).toEqual({ accountId: null, categoryId: null });
    expect(recordDefaults(null, accounts, noFood, null)).toEqual({ accountId: null, categoryId: null });
  });
});
