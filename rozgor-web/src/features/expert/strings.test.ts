import { describe, expect, it } from 'vitest';
import { EXCEPTIONS, translit } from '../../i18n/translit';
import { uzExpert } from './strings';

/**
 * The Cyrillic texts are made from these by the transliterator, which leaves alone what looks like a
 * domain, a file name or code (a dot or underscore inside a word, c without h, w). A text that only
 * happens to look like that ("kun.oy.yil") would stay half Latin; a key name ("Enter") would turn into
 * a word that names no key. Names that must stay as they are go in placeholders.
 */
describe('expert strings in Uzbek Cyrillic', () => {
  /** Latin words a Cyrillic text may keep: product names, and what the exceptions keep (MB, CSV…). */
  const KEPT = new Set(['Excel', ...Object.entries(EXCEPTIONS).filter(([k, v]) => k === v).map(([k]) => k)]);

  it('no Latin word is left behind, except the names that must stay', () => {
    const left: string[] = [];
    for (const [key, text] of Object.entries(uzExpert)) {
      const cyrl = translit(text).replace(/\{[^}]*\}/g, ' ');
      for (const word of cyrl.match(/[A-Za-z][A-Za-z0-9._]*/g) ?? []) if (!KEPT.has(word)) left.push(`${key}: ${word}`);
    }
    expect(left).toEqual([]);
  });

  it('no key name is written into a text (it would be transliterated): keys come as placeholders', () => {
    const keys = /\b(Enter|Ctrl|Esc|Escape|Tab|Shift|Delete|Insert|Space|Alt|Backspace|Home|End|PageUp|PageDown)\b/;
    expect(Object.entries(uzExpert).filter(([, text]) => keys.test(text.replace(/\{[^}]*\}/g, ' '))).map(([key]) => key)).toEqual([]);
  });

  it('the date hint reads as Cyrillic', () => {
    expect(translit(uzExpert['expert.err.date'])).toBe('Санани кун, ой ва йил тартибида рақамлар билан ёзинг, масалан 05.11.2026.');
  });
});
