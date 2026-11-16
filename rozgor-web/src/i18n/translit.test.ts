/// <reference types="node" />
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { EXCEPTIONS, translit } from './translit';
import { inflectRu, inflectUzCyrl, pluralRu } from './grammar';

interface Vectors {
  exceptions: Record<string, string>;
  vectors: [string, string][];
  pluralRu: [number, number][];
  genitiveRu: [string, string][];
}

// The file the Go implementation embeds (rozgor-api/internal/i18n): the same vectors for both.
// Tests run from rozgor-web (npm test).
const v = JSON.parse(readFileSync(join(process.cwd(), '..', 'rozgor-api', 'internal', 'i18n', 'translit.json'), 'utf8')) as Vectors;

describe('Uzbek Latin → Cyrillic (shared with the Go implementation)', () => {
  it('reads the shared file', () => {
    expect(v.vectors.length).toBeGreaterThan(20);
    expect(v.genitiveRu).toHaveLength(12);
  });

  it.each(v.vectors)('%j', (input, want) => {
    expect(translit(input)).toBe(want);
  });

  it('has exactly the exception map of translit.json', () => {
    expect(EXCEPTIONS).toEqual(v.exceptions);
  });
});

describe('Russian grammar (shared vectors)', () => {
  it.each(v.pluralRu)('plural form of %i is %i', (n, form) => {
    expect(pluralRu(n)).toBe(form);
  });

  it('a fraction takes the "few" form', () => {
    expect(pluralRu(1.5)).toBe(1);
  });

  it.each(v.genitiveRu)('%s → %s', (month, gen) => {
    expect(inflectRu(month, 'gen')).toBe(gen);
  });

  it('never inflects names of people', () => {
    expect(inflectRu('Дилноза', 'dat')).toBeNull();
    expect(inflectRu('Dilnoza', 'gen')).toBeNull();
  });
});

describe('Uzbek Cyrillic case endings', () => {
  it('inflects Cyrillic names, refuses Latin ones', () => {
    expect(inflectUzCyrl('Дилноза', 'dat')).toBe('Дилнозага');
    expect(inflectUzCyrl('Бек', 'dat')).toBe('Бекка');
    expect(inflectUzCyrl('Ўктам', 'abl')).toBe('Ўктамдан');
    expect(inflectUzCyrl('Иброҳимбек Қ', 'dat')).toBe('Иброҳимбек Ққа');
    expect(inflectUzCyrl('ЖАСУР', 'dat')).toBe('ЖАСУРГА');
    expect(inflectUzCyrl('Dilnoza', 'dat')).toBeNull();
    expect(inflectUzCyrl('Онам ❤️', 'dat')).toBeNull();
  });
});
