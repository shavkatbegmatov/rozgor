import { beforeAll, describe, expect, it } from 'vitest';
import type { Locale } from '../../../api/types';
import { loadLocale } from '../../../i18n';
import { translateExpert, type ExpertKey } from '../i18n';
import type { Period } from './period';
import { presetDates, periodTitle } from './periodLabel';

/**
 * A period in words, in each language: the title names the unit and always has the year; the short
 * dates beside a preset leave the year out. Russian puts a month after a day in the genitive; Uzbek
 * puts the year first; Uzbek Cyrillic is generated from Uzbek.
 */
const tr = (locale: Locale) => (key: ExpertKey, params?: Record<string, string | number>) => translateExpert(locale, key, params);
const p = (from: string, to: string): Period => ({ from, to });

beforeAll(async () => {
  await Promise.all([loadLocale('ru'), loadLocale('uz-Cyrl')]);
});

const CASES: [string, Period, Record<Locale, [title: string, short: string]>][] = [
  [
    'a day, with its weekday',
    p('2026-12-08', '2026-12-08'),
    {
      uz: ['2026-yil 8-dekabr, seshanba', '8-dekabr, seshanba'],
      ru: ['8 декабря 2026 г., вторник', '8 декабря, вторник'],
      'uz-Cyrl': ['2026-йил 8-декабрь, сешанба', '8-декабрь, сешанба'],
    },
  ],
  [
    'a week inside a month',
    p('2026-12-07', '2026-12-13'),
    { uz: ['2026-yil 7–13-dekabr', '7–13-dekabr'], ru: ['7–13 декабря 2026 г.', '7–13 декабря'], 'uz-Cyrl': ['2026-йил 7–13-декабрь', '7–13-декабрь'] },
  ],
  [
    'a week across two months',
    p('2026-11-30', '2026-12-06'),
    {
      uz: ['2026-yil 30-noyabr – 6-dekabr', '30-noyabr – 6-dekabr'],
      ru: ['30 ноября – 6 декабря 2026 г.', '30 ноября – 6 декабря'],
      'uz-Cyrl': ['2026-йил 30-ноябрь – 6-декабрь', '30-ноябрь – 6-декабрь'],
    },
  ],
  [
    'a range across two years',
    p('2026-12-25', '2027-01-03'),
    {
      uz: ['2026-yil 25-dekabr – 2027-yil 3-yanvar', '25-dekabr – 3-yanvar'],
      ru: ['25 декабря 2026 г. – 3 января 2027 г.', '25 декабря – 3 января'],
      'uz-Cyrl': ['2026-йил 25-декабрь – 2027-йил 3-январь', '25-декабрь – 3-январь'],
    },
  ],
  [
    'May and March in the genitive',
    p('2026-05-01', '2026-05-07'),
    { uz: ['2026-yil 1–7-may', '1–7-may'], ru: ['1–7 мая 2026 г.', '1–7 мая'], 'uz-Cyrl': ['2026-йил 1–7-май', '1–7-май'] },
  ],
  [
    'a month',
    p('2026-12-01', '2026-12-31'),
    { uz: ['Dekabr 2026', 'Dekabr'], ru: ['Декабрь 2026', 'Декабрь'], 'uz-Cyrl': ['Декабрь 2026', 'Декабрь'] },
  ],
  [
    'whole months',
    p('2026-10-01', '2026-11-30'),
    { uz: ['Oktabr – noyabr 2026', 'Oktabr – noyabr'], ru: ['Октябрь – ноябрь 2026', 'Октябрь – ноябрь'], 'uz-Cyrl': ['Октябрь – ноябрь 2026', 'Октябрь – ноябрь'] },
  ],
  [
    'whole months across two years',
    p('2026-12-01', '2027-01-31'),
    {
      uz: ['Dekabr 2026 – yanvar 2027', 'Dekabr – yanvar'],
      ru: ['Декабрь 2026 – январь 2027', 'Декабрь – январь'],
      'uz-Cyrl': ['Декабрь 2026 – январь 2027', 'Декабрь – январь'],
    },
  ],
  [
    'a quarter: named in the title, its months beside a preset',
    p('2026-10-01', '2026-12-31'),
    { uz: ['4-chorak 2026', 'Oktabr – dekabr'], ru: ['4-й квартал 2026', 'Октябрь – декабрь'], 'uz-Cyrl': ['4-чорак 2026', 'Октябрь – декабрь'] },
  ],
  ['a year', p('2028-01-01', '2028-12-31'), { uz: ['2028-yil', '2028-yil'], ru: ['2028 год', '2028 год'], 'uz-Cyrl': ['2028-йил', '2028-йил'] }],
];

describe.each<Locale>(['uz', 'ru', 'uz-Cyrl'])('a period in words (%s)', (locale) => {
  it.each(CASES)('%s', (_, period, expected) => {
    expect([periodTitle(tr(locale), period), presetDates(tr(locale), period)]).toEqual(expected[locale]);
  });
});
