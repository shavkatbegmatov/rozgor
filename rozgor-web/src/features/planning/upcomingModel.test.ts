import { beforeAll, describe, expect, it } from 'vitest';
import type { UpcomingCurrency, UpcomingPayment } from '../../api/types';
import { loadLocale } from '../../i18n';
import { translatePlan, type PT } from './i18n';
import {
  DEFAULT_UPCOMING_WINDOW,
  kindLabel,
  overdueLine,
  parseDaysParam,
  rowDetail,
  rowEach,
  sectionsOf,
  sectionTitle,
  summaryAmount,
  summaryOf,
} from './upcomingModel';
import { rowAmount, rowTotalMinor, upcomingHref } from './upcomingRow';

const tUz: PT = (key, params) => translatePlan('uz', key, params);
// The Russian pack is a lazy chunk: loaded once, before the Russian cases.
beforeAll(() => loadLocale('ru'));
const tRu: PT = (key, params) => translatePlan('ru', key, params);
const NBSP = '\u00a0';
const TODAY = '2026-11-15';

const item = (over: Partial<UpcomingPayment> = {}): UpcomingPayment => ({
  kind: 'recurring',
  id: 1,
  circleId: null,
  round: null,
  title: 'Internet',
  detail: null,
  direction: 'out',
  currency: 'UZS',
  dueOn: TODAY,
  overdue: false,
  count: 1,
  amountMinor: 5_000_000,
  ...over,
});
const currency = (over: Partial<UpcomingCurrency> = {}): UpcomingCurrency => ({ currency: 'UZS', outMinor: 0, inMinor: 0, transferMinor: 0, unknownCount: 0, ...over });

describe('the window (URL)', () => {
  it('?days= is one of 7, 30, 60; anything else — 30', () => {
    expect(['7', '30', '60'].map(parseDaysParam)).toEqual([7, 30, 60]);
    for (const other of [null, '', '14', '62', 'abc', '07']) expect(parseDaysParam(other)).toBe(DEFAULT_UPCOMING_WINDOW);
    expect(DEFAULT_UPCOMING_WINDOW).toBe(30);
  });
});

describe('sections', () => {
  it('overdue first, then today, tomorrow and each later day; the server’s order within a section', () => {
    const rows = [
      item({ id: 1, dueOn: '2026-11-07', overdue: true }),
      item({ id: 2, dueOn: '2026-11-12', overdue: true }),
      item({ id: 3, dueOn: TODAY }),
      item({ id: 4, dueOn: TODAY, kind: 'debt' }),
      item({ id: 5, dueOn: '2026-11-16' }),
      item({ id: 6, dueOn: '2026-11-19' }),
      item({ id: 7, dueOn: '2026-11-19', kind: 'gap', round: 2 }),
    ];
    const sections = sectionsOf(rows, TODAY);
    expect(sections.map((s) => [s.key, s.kind, s.day, s.items.map((i) => i.id)])).toEqual([
      ['overdue', 'overdue', null, [1, 2]],
      [TODAY, 'today', TODAY, [3, 4]],
      ['2026-11-16', 'tomorrow', '2026-11-16', [5]],
      ['2026-11-19', 'day', '2026-11-19', [6, 7]],
    ]);
    expect(sections.map((s) => sectionTitle(tUz, s, TODAY))).toEqual(['Muddati oʻtgan', 'Bugun', 'Ertaga', '19-noyabr, payshanba']);
    expect(sectionTitle(tUz, { key: '2027-01-04', kind: 'day', day: '2027-01-04', items: [] }, TODAY)).toBe('2027-yil 4-yanvar, dushanba');
    // An overdue row listed after the others still heads the list; no row — no section.
    expect(sectionsOf([item({ id: 9 }), item({ id: 8, dueOn: '2026-11-01', overdue: true })], TODAY).map((s) => s.kind)).toEqual(['overdue', 'today']);
    expect(sectionsOf([], TODAY)).toEqual([]);
  });

  it('“today” is the server’s, not the device’s', () => {
    expect(sectionsOf([item({ dueOn: '2026-11-16' })], '2026-11-16')[0]!.kind).toBe('today');
  });

  it('Russian headings', () => {
    const [overdue, day] = sectionsOf([item({ dueOn: '2026-11-01', overdue: true }), item({ dueOn: '2026-11-19' })], TODAY);
    expect([sectionTitle(tRu, overdue!, TODAY), sectionTitle(tRu, day!, TODAY)]).toEqual(['Просрочено', '19 ноября, четверг']);
  });
});

describe('summary', () => {
  it('per currency, in the server’s order: the non-zero directions, and the unknown ones counted', () => {
    const summary = summaryOf([
      currency({ outMinor: 330_000_000, inMinor: 150_000_000, transferMinor: 5_000_000, unknownCount: 3 }),
      currency({ currency: 'USD', inMinor: 30_000 }),
      currency({ currency: 'EUR', unknownCount: 2 }),
    ]);
    expect(summary).toEqual([
      {
        currency: 'UZS',
        lines: [
          { flow: 'out', minor: 330_000_000n },
          { flow: 'in', minor: 150_000_000n },
          { flow: 'transfer', minor: 5_000_000n },
        ],
        unknownCount: 3,
      },
      { currency: 'USD', lines: [{ flow: 'in', minor: 30_000n }], unknownCount: 0 },
      { currency: 'EUR', lines: [], unknownCount: 2 },
    ]);
    const [uzs] = summary;
    expect(uzs!.lines.map((l) => summaryAmount(l, 'UZS'))).toEqual([`≈ 3${NBSP}300${NBSP}000${NBSP}soʻm`, `≈ +1${NBSP}500${NBSP}000${NBSP}soʻm`, `50${NBSP}000${NBSP}soʻm`]);
  });
});

describe('a row', () => {
  it('opens the screen where its kind is paid', () => {
    expect(
      [
        item(),
        item({ kind: 'utility', id: 20 }),
        item({ kind: 'debt', id: 30 }),
        item({ kind: 'pocket', id: 40 }),
        item({ kind: 'gap', id: 50, circleId: 5, round: 2 }),
      ].map(upcomingHref),
    ).toEqual(['/recurring', '/utilities/services/20', '/debts/30', '/pocket-money', '/circles/5/gaps/50']);
  });

  it('comes to one due × the dues it stands for; incoming with a plus, outgoing and pocket money plain; unknown — null', () => {
    expect(rowTotalMinor(item({ count: 3, amountMinor: 5_000_000 }))).toBe(15_000_000n);
    expect(rowTotalMinor(item({ amountMinor: null, count: 2 }))).toBeNull();
    expect(rowAmount(item({ count: 2 }))).toBe(`100${NBSP}000${NBSP}soʻm`);
    expect(rowAmount(item({ direction: 'in', currency: 'USD', amountMinor: 30_000 }))).toBe(`+300${NBSP}$`);
    expect(rowAmount(item({ direction: 'transfer' }))).toBe(`50${NBSP}000${NBSP}soʻm`);
    expect(rowAmount(item({ amountMinor: null }))).toBeNull();
    expect(rowEach(tUz, item({ count: 3 }))).toBe(`3 × 50${NBSP}000${NBSP}soʻm`);
    expect(rowEach(tUz, item())).toBeNull();
    expect(rowEach(tUz, item({ count: 3, amountMinor: null }))).toBeNull();
  });

  it('the kind from the side the money moves', () => {
    const labels = (
      [
        ['recurring', 'out'],
        ['recurring', 'in'],
        ['utility', 'out'],
        ['debt', 'out'],
        ['debt', 'in'],
        ['pocket', 'transfer'],
        ['gap', 'out'],
        ['gap', 'in'],
      ] as const
    ).map(([kind, direction]) => kindLabel(tUz, { kind, direction }));
    expect(labels).toEqual(['Muntazam toʻlov', 'Muntazam daromad', 'Kommunal toʻlov', 'Qarzni toʻlash', 'Qarz qaytishi', 'Choʻntak puli', 'Gap badali', 'Gap: bizning navbat']);
  });

  it('the line under the title: kind · detail · round · how many dues', () => {
    expect(rowDetail(tUz, item())).toBe('Muntazam toʻlov');
    expect(rowDetail(tUz, item({ kind: 'utility', detail: 'Uyimiz' }))).toBe('Kommunal toʻlov · Uyimiz');
    expect(rowDetail(tUz, item({ kind: 'gap', detail: 'Akamlar', round: 2 }))).toBe('Gap badali · Akamlar · 2-navbat');
    expect(rowDetail(tUz, item({ kind: 'gap', direction: 'in', round: 3, count: 1 }))).toBe('Gap: bizning navbat · 3-navbat');
    expect(rowDetail(tUz, item({ count: 2, overdue: true }))).toBe('Muntazam toʻlov · 2 ta muddat');
  });

  it('an overdue row: its oldest date and how long ago, against the server’s today', () => {
    expect(overdueLine(tUz, item({ dueOn: '2026-11-12' }), TODAY)).toBe('12-noyabr · 3 kun oʻtdi');
    expect(overdueLine(tUz, item({ dueOn: '2025-12-31' }), '2026-01-02')).toBe('2025-yil 31-dekabr · 2 kun oʻtdi');
  });

  it('Russian plurals', () => {
    expect(rowDetail(tRu, item({ count: 2 }))).toBe('Регулярный платёж · 2 срока');
    expect(rowDetail(tRu, item({ count: 5 }))).toBe('Регулярный платёж · 5 сроков');
    expect(overdueLine(tRu, item({ dueOn: '2026-11-14' }), TODAY)).toBe('14 ноября · 1 день назад');
  });
});
