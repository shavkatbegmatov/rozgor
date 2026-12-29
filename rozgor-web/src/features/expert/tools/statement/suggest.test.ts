/// <reference types="node" />
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { categories, tx } from '../../model/testkit';
import { buildCategoryIndex, noteKey, suggestCategory, wordsKey } from './suggest';

const category = (id: number) => categories.find((c) => c.id === id);

// The server matches a bank message's merchant with the same rules (rozgor-api/internal/ledger/bankcategory.go):
// both sides are tested with one file. Tests run from rozgor-web (npm test).
const shared = JSON.parse(readFileSync(join(process.cwd(), '..', 'rozgor-api', 'internal', 'ledger', 'testdata', 'notekeys.json'), 'utf8')) as { keys: [string, string][] };

describe('note keys', () => {
  it.each(shared.keys)('%j (shared with the server)', (note, key) => {
    expect(noteKey(note)).toBe(key);
  });

  it('drops digits, case and spacing', () => {
    expect(noteKey('PAYME  *Korzinka 12345')).toBe('payme korzinka');
    expect(wordsKey('Payme: Korzinka №17 Chilonzor')).toBe('payme korzinka');
    expect(wordsKey('12345')).toBeNull();
  });
});

describe('suggestCategory', () => {
  const rows = [
    tx({ type: 'expense', note: 'Korzinka 17', categoryId: 10, occurredAt: '2026-11-01T10:00:00Z' }),
    tx({ type: 'expense', note: 'korzinka 18', categoryId: 10, occurredAt: '2026-11-02T10:00:00Z' }),
    tx({ type: 'expense', note: 'Korzinka', categoryId: 12, occurredAt: '2026-11-03T10:00:00Z' }),
    tx({ type: 'expense', note: 'Taksi Yandex', categoryId: 12, occurredAt: '2026-11-03T10:00:00Z' }),
    tx({ type: 'expense', note: 'Taksi Yandex', categoryId: 11, occurredAt: '2026-11-04T10:00:00Z' }),
    tx({ type: 'expense', note: 'Eski', categoryId: 13 }), // archived
    tx({ type: 'expense', note: 'Sir', categoryId: 30 }), // the secret system category
    tx({ type: 'expense', note: 'Yashirin', categoryId: 12, secret: true }),
    tx({ type: 'income', note: 'Maosh noyabr', categoryId: 20 }),
  ];
  const index = buildCategoryIndex(rows, category);

  it('takes the most frequent category of the same note', () => {
    expect(suggestCategory(index, 'expense', 'KORZINKA 99')).toBe(10);
  });

  it('breaks a tie by the most recent use', () => {
    expect(suggestCategory(index, 'expense', 'Taksi Yandex')).toBe(11);
  });

  it('falls back to the first two words', () => {
    expect(suggestCategory(index, 'expense', 'Taksi Yandex Go 5')).toBe(11);
    expect(suggestCategory(index, 'income', 'Maosh noyabr 2026 avans')).toBe(20);
  });

  it('never suggests an archived, secret or other-kind category', () => {
    expect(suggestCategory(index, 'expense', 'Eski')).toBeNull();
    expect(suggestCategory(index, 'expense', 'Sir')).toBeNull();
    expect(suggestCategory(index, 'expense', 'Yashirin')).toBeNull();
    expect(suggestCategory(index, 'expense', 'Maosh noyabr')).toBeNull();
    expect(suggestCategory(index, 'expense', '')).toBeNull();
  });
});
