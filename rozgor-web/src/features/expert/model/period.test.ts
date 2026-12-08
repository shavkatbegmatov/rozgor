import { describe, expect, it } from 'vitest';
import { shiftDay } from '../../../lib/dates';
import {
  DEFAULT_PRESET,
  GRAINS,
  MAX_DAYS,
  PRESETS,
  PRESET_GROUPS,
  canStepForward,
  checkPeriod,
  grainOf,
  homePeriod,
  matchPreset,
  openingPeriod,
  periodBounds,
  periodDays,
  periodFromParams,
  presetPeriod,
  stepPeriod,
  todayIn,
  unitAt,
  weekStart,
  zoomPeriod,
  type Grain,
  type Period,
  type PresetId,
} from './period';

/** Every test passes `today` in: none depends on the real date. 2026-12-08 is a Tuesday. */
const TODAY = '2026-12-08';
const p = (from: string, to: string): Period => ({ from, to });

/** Each day from `from` to `to`, inclusive. */
function* days(from: string, to: string) {
  for (let d = from; d <= to; d = shiftDay(d, 1)) yield d;
}

describe('calendar units', () => {
  it.each<[Grain, string, Period]>([
    ['day', '2026-12-31', p('2026-12-31', '2026-12-31')],
    // Weeks run Monday to Sunday, across a month and a year end.
    ['week', '2026-12-08', p('2026-12-07', '2026-12-13')],
    ['week', '2026-11-30', p('2026-11-30', '2026-12-06')],
    ['week', '2026-12-06', p('2026-11-30', '2026-12-06')],
    ['week', '2026-12-31', p('2026-12-28', '2027-01-03')],
    ['week', '2027-01-03', p('2026-12-28', '2027-01-03')],
    ['week', '2027-01-04', p('2027-01-04', '2027-01-10')],
    ['month', '2028-02-10', p('2028-02-01', '2028-02-29')],
    ['month', '2027-02-28', p('2027-02-01', '2027-02-28')],
    ['quarter', '2026-03-31', p('2026-01-01', '2026-03-31')],
    ['quarter', '2026-04-01', p('2026-04-01', '2026-06-30')],
    ['quarter', '2026-12-31', p('2026-10-01', '2026-12-31')],
    ['year', '2028-07-15', p('2028-01-01', '2028-12-31')],
  ])('%s of %s', (grain, day, unit) => {
    expect(unitAt(grain, day)).toEqual(unit);
    expect(grainOf(unit)).toBe(grain);
  });

  it('weeks start on Monday', () => {
    expect(weekStart('2026-11-15')).toBe('2026-11-09'); // Sunday
    expect(weekStart('2026-11-16')).toBe('2026-11-16'); // Monday
  });

  it.each([
    ['a week from Tuesday', p('2026-12-08', '2026-12-14')],
    ['two months', p('2026-10-01', '2026-11-30')],
    ['February 2028 without its 29th', p('2028-02-01', '2028-02-28')],
    ['half a year', p('2026-01-01', '2026-06-30')],
  ])('%s is no unit', (_, period) => {
    expect(grainOf(period)).toBeNull();
  });

  it('a leap year has 366 days, its February 29', () => {
    expect(periodDays(unitAt('year', '2028-01-01'))).toBe(366);
    expect(periodDays(unitAt('year', '2027-01-01'))).toBe(365);
    expect(periodDays(unitAt('month', '2028-02-01'))).toBe(29);
  });
});

describe('presets', () => {
  const at = (today: string) => Object.fromEntries(PRESETS.map((id) => [id, presetPeriod(id, today)])) as Record<PresetId, Period>;

  it('today: the whole current unit, the previous one, and recent days and months', () => {
    expect(at(TODAY)).toEqual({
      today: p('2026-12-08', '2026-12-08'),
      thisWeek: p('2026-12-07', '2026-12-13'),
      thisMonth: p('2026-12-01', '2026-12-31'),
      quarter: p('2026-10-01', '2026-12-31'),
      thisYear: p('2026-01-01', '2026-12-31'),
      yesterday: p('2026-12-07', '2026-12-07'),
      lastWeek: p('2026-11-30', '2026-12-06'),
      lastMonth: p('2026-11-01', '2026-11-30'),
      lastQuarter: p('2026-07-01', '2026-09-30'),
      lastYear: p('2025-01-01', '2025-12-31'),
      days7: p('2026-12-02', '2026-12-08'),
      days30: p('2026-11-09', '2026-12-08'),
      days90: p('2026-09-10', '2026-12-08'),
      last2: p('2026-11-01', '2026-12-31'),
      last3: p('2026-10-01', '2026-12-31'),
      last12: p('2026-01-01', '2026-12-31'),
    });
  });

  it('across the year boundary (New Year’s Day, a Friday)', () => {
    expect(at('2027-01-01')).toMatchObject({
      thisWeek: p('2026-12-28', '2027-01-03'),
      yesterday: p('2026-12-31', '2026-12-31'),
      lastWeek: p('2026-12-21', '2026-12-27'),
      lastMonth: p('2026-12-01', '2026-12-31'),
      quarter: p('2027-01-01', '2027-03-31'),
      lastQuarter: p('2026-10-01', '2026-12-31'),
      lastYear: p('2026-01-01', '2026-12-31'),
      days7: p('2026-12-26', '2027-01-01'),
      last2: p('2026-12-01', '2027-01-31'),
      last12: p('2026-02-01', '2027-01-31'),
    });
  });

  it('know February and leap years', () => {
    expect(at('2028-02-29')).toMatchObject({ thisMonth: p('2028-02-01', '2028-02-29'), thisYear: p('2028-01-01', '2028-12-31') });
    expect(at('2028-03-01')).toMatchObject({ yesterday: p('2028-02-29', '2028-02-29'), lastMonth: p('2028-02-01', '2028-02-29') });
    expect(at('2027-03-31')).toMatchObject({ lastMonth: p('2027-02-01', '2027-02-28') });
  });

  it('every preset on every day of seven years: valid, within 400 days, holding or ending at today', () => {
    for (const today of days('2024-01-01', '2030-12-31')) {
      for (const id of PRESETS) {
        const period = presetPeriod(id, today);
        expect(checkPeriod(period.from, period.to).ok, `${id} on ${today}`).toBe(true);
        expect(periodDays(period)).toBeLessThanOrEqual(MAX_DAYS);
      }
      for (const id of PRESET_GROUPS[0]!.presets) expect(presetPeriod(id, today).from <= today && today <= presetPeriod(id, today).to).toBe(true);
      for (const id of PRESET_GROUPS[1]!.presets) expect(presetPeriod(id, today).to < today).toBe(true);
      for (const id of ['days7', 'days30', 'days90'] as const) expect(presetPeriod(id, today).to).toBe(today);
    }
  });

  it('a period is recognised as the preset it is today, the first of two that coincide', () => {
    // A Wednesday in November: no two presets coincide.
    for (const id of PRESETS) expect(matchPreset(presetPeriod(id, '2026-11-18'), '2026-11-18')).toBe(id);
    // In December the last 12 months are this year.
    expect(matchPreset(p('2026-01-01', '2026-12-31'), TODAY)).toBe('thisYear');
    expect(matchPreset(p('2026-12-01', '2026-12-31'), '2027-01-02')).toBe('lastMonth');
    expect(matchPreset(p('2026-10-02', '2026-11-30'), TODAY)).toBeNull();
  });
});

describe('stepping', () => {
  it.each<[string, Period, Period, Period]>([
    ['a day, over New Year', p('2027-01-01', '2027-01-01'), p('2026-12-31', '2026-12-31'), p('2027-01-02', '2027-01-02')],
    ['a day, over February 29', p('2028-02-29', '2028-02-29'), p('2028-02-28', '2028-02-28'), p('2028-03-01', '2028-03-01')],
    ['a week across the year end', p('2026-12-28', '2027-01-03'), p('2026-12-21', '2026-12-27'), p('2027-01-04', '2027-01-10')],
    ['a month: February of a leap year', p('2028-02-01', '2028-02-29'), p('2028-01-01', '2028-01-31'), p('2028-03-01', '2028-03-31')],
    ['a month into a short February', p('2027-03-01', '2027-03-31'), p('2027-02-01', '2027-02-28'), p('2027-04-01', '2027-04-30')],
    ['a quarter', p('2027-01-01', '2027-03-31'), p('2026-10-01', '2026-12-31'), p('2027-04-01', '2027-06-30')],
    ['a year', p('2028-01-01', '2028-12-31'), p('2027-01-01', '2027-12-31'), p('2029-01-01', '2029-12-31')],
    ['two whole months', p('2026-10-01', '2026-11-30'), p('2026-08-01', '2026-09-30'), p('2026-12-01', '2027-01-31')],
    ['three months off the quarters', p('2026-09-01', '2026-11-30'), p('2026-06-01', '2026-08-31'), p('2026-12-01', '2027-02-28')],
    ['a week from Tuesday, by its days', p('2026-11-10', '2026-11-16'), p('2026-11-03', '2026-11-09'), p('2026-11-17', '2026-11-23')],
    ['any range, by its days', p('2026-12-30', '2027-01-02'), p('2026-12-26', '2026-12-29'), p('2027-01-03', '2027-01-06')],
  ])('%s', (_, period, prev, next) => {
    expect(stepPeriod(period, -1)).toEqual(prev);
    expect(stepPeriod(period, 1)).toEqual(next);
  });

  it('a unit steps to the unit before and after it, every unit of seven years', () => {
    for (const day of days('2024-01-01', '2030-12-31')) {
      for (const grain of GRAINS) {
        const unit = unitAt(grain, day);
        expect(stepPeriod(unit, -1)).toEqual(unitAt(grain, shiftDay(unit.from, -1)));
        expect(stepPeriod(unit, 1)).toEqual(unitAt(grain, shiftDay(unit.to, 1)));
      }
    }
  });

  it('forward stops at the unit that holds today', () => {
    expect(canStepForward(presetPeriod('thisMonth', TODAY), TODAY)).toBe(false);
    expect(canStepForward(presetPeriod('days7', TODAY), TODAY)).toBe(false);
    expect(canStepForward(presetPeriod('lastWeek', TODAY), TODAY)).toBe(true);
    expect(canStepForward(presetPeriod('yesterday', TODAY), TODAY)).toBe(true);
    expect(canStepForward(p('2026-12-09', '2026-12-20'), TODAY)).toBe(false);
  });
});

describe('zoom', () => {
  it('with today in the period: the unit that holds today', () => {
    const month = presetPeriod('thisMonth', TODAY);
    expect(GRAINS.map((g) => zoomPeriod(month, g, TODAY))).toEqual([
      p('2026-12-08', '2026-12-08'),
      p('2026-12-07', '2026-12-13'),
      p('2026-12-01', '2026-12-31'),
      p('2026-10-01', '2026-12-31'),
      p('2026-01-01', '2026-12-31'),
    ]);
    expect(zoomPeriod(presetPeriod('last2', TODAY), 'month', TODAY)).toEqual(p('2026-12-01', '2026-12-31'));
  });

  it('in from a past period: the unit of its first day', () => {
    const march = p('2025-03-01', '2025-03-31');
    expect(zoomPeriod(march, 'day', TODAY)).toEqual(p('2025-03-01', '2025-03-01'));
    // 1 March 2025 is a Saturday.
    expect(zoomPeriod(march, 'week', TODAY)).toEqual(p('2025-02-24', '2025-03-02'));
    expect(zoomPeriod(p('2025-04-01', '2025-06-30'), 'month', TODAY)).toEqual(p('2025-04-01', '2025-04-30'));
    expect(zoomPeriod(p('2025-01-01', '2025-12-31'), 'quarter', TODAY)).toEqual(p('2025-01-01', '2025-03-31'));
  });

  it('out from a past period: the unit that holds it, or most of it', () => {
    expect(zoomPeriod(p('2025-03-01', '2025-03-31'), 'quarter', TODAY)).toEqual(p('2025-01-01', '2025-03-31'));
    expect(zoomPeriod(p('2025-03-01', '2025-03-31'), 'year', TODAY)).toEqual(p('2025-01-01', '2025-12-31'));
    // A week that straddles two months or two years goes with its Thursday.
    expect(zoomPeriod(p('2025-03-31', '2025-04-06'), 'month', TODAY)).toEqual(p('2025-04-01', '2025-04-30'));
    expect(zoomPeriod(p('2025-03-31', '2025-04-06'), 'quarter', TODAY)).toEqual(p('2025-04-01', '2025-06-30'));
    expect(zoomPeriod(p('2025-12-29', '2026-01-04'), 'year', TODAY)).toEqual(p('2026-01-01', '2026-12-31'));
    expect(zoomPeriod(p('2025-12-29', '2026-01-04'), 'day', TODAY)).toEqual(p('2025-12-29', '2025-12-29'));
    // Ten days, seven of them in May.
    expect(zoomPeriod(p('2025-05-25', '2025-06-03'), 'month', TODAY)).toEqual(p('2025-05-01', '2025-05-31'));
  });

  it('to its own grain: the same period', () => {
    for (const grain of GRAINS) {
      const unit = unitAt(grain, '2025-08-14');
      expect(zoomPeriod(unit, grain, TODAY)).toEqual(unit);
    }
  });
});

describe('validation, the URL and the first period', () => {
  it('counts days inclusively and caps the length', () => {
    expect(periodDays(p('2026-11-01', '2026-11-01'))).toBe(1);
    expect(periodDays(p('2026-01-01', '2026-12-31'))).toBe(365);
    expect(checkPeriod('2026-01-01', '2027-02-04')).toEqual({ ok: true, period: p('2026-01-01', '2027-02-04') });
    expect(periodDays(p('2026-01-01', '2027-02-04'))).toBe(MAX_DAYS);
    expect(checkPeriod('2026-01-01', '2027-02-05')).toEqual({ ok: false, error: 'too_long' });
    expect(checkPeriod('2026-11-02', '2026-11-01')).toEqual({ ok: false, error: 'order' });
    expect(checkPeriod('2026-02-30', '2026-03-01')).toEqual({ ok: false, error: 'invalid' });
  });

  it('reads the period from the URL', () => {
    expect(periodFromParams(new URLSearchParams('from=2026-05-01&to=2026-05-31'))).toEqual(p('2026-05-01', '2026-05-31'));
    expect(periodFromParams(new URLSearchParams('from=2026-05-01'))).toBeNull();
    expect(periodFromParams(new URLSearchParams('from=x&to=y'))).toBeNull();
  });

  describe('opens on the URL’s period, then the kept draft’s, then the remembered preset, then the default', () => {
    const url = new URLSearchParams('from=2026-05-01&to=2026-05-31');
    const kept = p('2026-03-01', '2026-03-31');

    it.each<[string, URLSearchParams, Period | null, PresetId | null, Period]>([
      ['the URL beats everything', url, kept, 'thisWeek', p('2026-05-01', '2026-05-31')],
      ['no URL: the kept draft', new URLSearchParams(), kept, 'thisWeek', kept],
      ['a broken URL: the kept draft', new URLSearchParams('from=2026-05-01&to=nope'), kept, 'thisWeek', kept],
      ['nothing kept: the remembered preset', new URLSearchParams(), null, 'thisWeek', p('2026-12-07', '2026-12-13')],
      ['nothing remembered: the default', new URLSearchParams(), null, null, presetPeriod(DEFAULT_PRESET, TODAY)],
    ])('%s', (_, params, keptPeriod, remembered, expected) => {
      expect(openingPeriod(params, keptPeriod, remembered, TODAY)).toEqual(expected);
    });

    it('the remembered preset is relative: it resolves against the day the workbench opens', () => {
      expect(homePeriod('thisMonth', '2026-11-30')).toEqual(p('2026-11-01', '2026-11-30'));
      expect(homePeriod('thisMonth', '2026-12-01')).toEqual(p('2026-12-01', '2026-12-31'));
      expect(homePeriod(null, TODAY)).toEqual(p('2026-11-01', '2026-12-31'));
    });
  });

  it('gives the API half-open bounds in the household zone', () => {
    expect(periodBounds(p('2026-11-01', '2026-11-30'), 'Asia/Tashkent')).toEqual({
      from: '2026-10-31T19:00:00.000Z',
      to: '2026-11-30T19:00:00.000Z',
    });
    expect(periodBounds(p('2026-11-01', '2026-11-30'), 'UTC')).toEqual({
      from: '2026-11-01T00:00:00.000Z',
      to: '2026-12-01T00:00:00.000Z',
    });
  });

  it('takes today in the household zone, and every unit from that day', () => {
    // 20:30 UTC on 31 Dec is already 1 Jan in Tashkent: this year is 2027 there, still 2026 in UTC.
    const instant = new Date('2026-12-31T20:30:00Z');
    expect(todayIn(instant, 'Asia/Tashkent')).toBe('2027-01-01');
    expect(todayIn(instant, 'UTC')).toBe('2026-12-31');
    expect(presetPeriod('thisYear', todayIn(instant, 'Asia/Tashkent'))).toEqual(p('2027-01-01', '2027-12-31'));
    expect(presetPeriod('thisYear', todayIn(instant, 'UTC'))).toEqual(p('2026-01-01', '2026-12-31'));
    // West of UTC the day is still the old one: 05:00 UTC on 1 Jan is 31 Dec in Los Angeles.
    const morning = new Date('2027-01-01T05:00:00Z');
    expect(todayIn(morning, 'America/Los_Angeles')).toBe('2026-12-31');
    expect(presetPeriod('thisWeek', todayIn(morning, 'America/Los_Angeles'))).toEqual(p('2026-12-28', '2027-01-03'));
    expect(presetPeriod('yesterday', todayIn(morning, 'America/Los_Angeles'))).toEqual(p('2026-12-30', '2026-12-30'));
  });
});
