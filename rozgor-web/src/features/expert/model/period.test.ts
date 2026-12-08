import { describe, expect, it } from 'vitest';
import { MAX_DAYS, checkPeriod, matchPreset, periodBounds, periodDays, periodFromParams, presetPeriod, stepPeriod, todayIn } from './period';

describe('presets', () => {
  it('cover the month, the last one, two, three and the quarter', () => {
    const today = '2026-11-20';
    expect(presetPeriod('thisMonth', today)).toEqual({ from: '2026-11-01', to: '2026-11-30' });
    expect(presetPeriod('lastMonth', today)).toEqual({ from: '2026-10-01', to: '2026-10-31' });
    expect(presetPeriod('last2', today)).toEqual({ from: '2026-10-01', to: '2026-11-30' });
    expect(presetPeriod('last3', today)).toEqual({ from: '2026-09-01', to: '2026-11-30' });
    expect(presetPeriod('quarter', today)).toEqual({ from: '2026-10-01', to: '2026-12-31' });
  });

  it('cross the year boundary', () => {
    const today = '2027-01-05';
    expect(presetPeriod('lastMonth', today)).toEqual({ from: '2026-12-01', to: '2026-12-31' });
    expect(presetPeriod('last2', today)).toEqual({ from: '2026-12-01', to: '2027-01-31' });
    expect(presetPeriod('last3', today)).toEqual({ from: '2026-11-01', to: '2027-01-31' });
    expect(presetPeriod('quarter', today)).toEqual({ from: '2027-01-01', to: '2027-03-31' });
  });

  it('know February and leap years', () => {
    expect(presetPeriod('thisMonth', '2028-02-10')).toEqual({ from: '2028-02-01', to: '2028-02-29' });
    expect(presetPeriod('lastMonth', '2027-03-31')).toEqual({ from: '2027-02-01', to: '2027-02-28' });
  });

  it('recognise a period as a preset', () => {
    expect(matchPreset({ from: '2026-10-01', to: '2026-11-30' }, '2026-11-20')).toBe('last2');
    expect(matchPreset({ from: '2026-10-02', to: '2026-11-30' }, '2026-11-20')).toBeNull();
  });
});

describe('stepping', () => {
  it('moves whole months by months', () => {
    expect(stepPeriod({ from: '2026-10-01', to: '2026-11-30' }, -1)).toEqual({ from: '2026-08-01', to: '2026-09-30' });
    expect(stepPeriod({ from: '2026-12-01', to: '2026-12-31' }, 1)).toEqual({ from: '2027-01-01', to: '2027-01-31' });
    expect(stepPeriod({ from: '2027-01-01', to: '2027-02-28' }, -1)).toEqual({ from: '2026-11-01', to: '2026-12-31' });
  });

  it('moves any other range by its length', () => {
    expect(stepPeriod({ from: '2026-11-10', to: '2026-11-16' }, 1)).toEqual({ from: '2026-11-17', to: '2026-11-23' });
    expect(stepPeriod({ from: '2026-12-30', to: '2027-01-02' }, -1)).toEqual({ from: '2026-12-26', to: '2026-12-29' });
  });
});

describe('validation and the URL', () => {
  it('counts days inclusively and caps the length', () => {
    expect(periodDays({ from: '2026-11-01', to: '2026-11-01' })).toBe(1);
    expect(periodDays({ from: '2026-01-01', to: '2026-12-31' })).toBe(365);
    expect(checkPeriod('2026-01-01', '2027-02-04')).toEqual({ ok: true, period: { from: '2026-01-01', to: '2027-02-04' } });
    expect(periodDays({ from: '2026-01-01', to: '2027-02-04' })).toBe(MAX_DAYS);
    expect(checkPeriod('2026-01-01', '2027-02-05')).toEqual({ ok: false, error: 'too_long' });
    expect(checkPeriod('2026-11-02', '2026-11-01')).toEqual({ ok: false, error: 'order' });
    expect(checkPeriod('2026-02-30', '2026-03-01')).toEqual({ ok: false, error: 'invalid' });
  });

  it('reads the period from the URL, falling back to the default', () => {
    expect(periodFromParams(new URLSearchParams('from=2026-05-01&to=2026-05-31'), '2026-11-20')).toEqual({ from: '2026-05-01', to: '2026-05-31' });
    expect(periodFromParams(new URLSearchParams('from=2026-05-01'), '2026-11-20')).toEqual({ from: '2026-10-01', to: '2026-11-30' });
    expect(periodFromParams(new URLSearchParams('from=x&to=y'), '2026-11-20')).toEqual({ from: '2026-10-01', to: '2026-11-30' });
  });

  it('gives the API half-open bounds in the household zone', () => {
    expect(periodBounds({ from: '2026-11-01', to: '2026-11-30' }, 'Asia/Tashkent')).toEqual({
      from: '2026-10-31T19:00:00.000Z',
      to: '2026-11-30T19:00:00.000Z',
    });
    expect(periodBounds({ from: '2026-11-01', to: '2026-11-30' }, 'UTC')).toEqual({
      from: '2026-11-01T00:00:00.000Z',
      to: '2026-12-01T00:00:00.000Z',
    });
  });

  it('takes today in the household zone', () => {
    // 20:30 UTC on 31 Dec is already 1 Jan in Tashkent.
    expect(todayIn(new Date('2026-12-31T20:30:00Z'), 'Asia/Tashkent')).toBe('2027-01-01');
    expect(todayIn(new Date('2026-12-31T20:30:00Z'), 'UTC')).toBe('2026-12-31');
  });
});
