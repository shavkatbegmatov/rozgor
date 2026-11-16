import { describe, expect, it } from 'vitest';
import type { MeterReading, Property, RecurringRule, UtilityService, UtilityStatus } from '../../api/types';
import { ApiError } from '../../api/errors';
import { makeAccount, makeCategory } from '../../test/fixtures';
import { dayKey } from '../../lib/dates';
import { consumptionPeriods } from './chart';
import { daysBetween, ruleDue, servicePayState, sortRules, upcomingDue } from './due';
import { utilErrorKey } from './errors';
import { defaultCategoryId } from './kinds';
import { buildReadingBody, readingPreview, resetOffered, validateReading, type ReadingContext, type ReadingFormState } from './readingForm';
import { buildRuleCreateBody, buildRulePatch, buildRulePayBody, firstDueOn, nextDueAfter, payDraftFor, ruleStateFrom, type RuleContext } from './recurring';
import { buildServiceCreateBody, buildServicePatch, newServiceState, serviceStateFrom, switchKind } from './serviceForm';
import { serviceState } from './status';

const status = (s: Partial<UtilityStatus> = {}): UtilityStatus => ({
  lastReading: null,
  previousReading: null,
  consumption: null,
  days: null,
  dailyAverage: null,
  expectedCostMinor: null,
  paidThisMonthMinor: 0,
  sharedPaidThisMonthMinor: 0,
  lastPaidAt: null,
  prepaidBalanceMinor: null,
  prepaidDaysLeft: null,
  anomalyPercent: null,
  ...s,
});

let nextId = 500;
const reading = (readingOn: string, value: number, extra: Partial<MeterReading> = {}): MeterReading => ({
  id: nextId++,
  readingOn,
  value,
  reset: false,
  balanceMinor: null,
  hasPhoto: false,
  note: '',
  createdBy: 1,
  createdAt: `${readingOn}T07:00:00Z`,
  ...extra,
});

const service = (s: Partial<UtilityService> = {}): UtilityService => ({
  id: nextId++,
  propertyId: 1,
  kind: 'electricity',
  name: 'Elektr',
  provider: '',
  accountNumber: '',
  unit: 'kwh',
  hasMeter: true,
  prepaid: false,
  tariff: [
    { upTo: 200, priceMinor: 60_000 },
    { upTo: null, priceMinor: 100_000 },
  ],
  currency: 'UZS',
  categoryId: 5,
  billingDay: null,
  readingDay: null,
  archived: false,
  status: status(),
  ...s,
});

const rule = (r: Partial<RecurringRule> = {}): RecurringRule => ({
  id: nextId++,
  title: 'Bogʻcha',
  kind: 'expense',
  amountMinor: 80_000_000,
  currency: 'UZS',
  accountId: 1,
  categoryId: 5,
  memberId: 1,
  frequency: 'monthly',
  weekday: null,
  dayOfMonth: 17,
  month: null,
  nextDueOn: '2026-11-17',
  remindDaysBefore: 1,
  utilityServiceId: null,
  paused: false,
  archived: false,
  lastPaidAt: null,
  ...r,
});

const TODAY = '2026-11-15';

describe('service attention states (from its status)', () => {
  it('paid this month: nothing to pay, next due next month', () => {
    const s = service({ billingDay: 10, status: status({ paidThisMonthMinor: 17_200_000 }) });
    expect(serviceState(s, TODAY)).toMatchObject({ pay: 'paid', dueOn: '2026-12-10', attention: [] });
  });

  it('unpaid: overdue after the billing day, today, soon within 3 days, upcoming further', () => {
    expect(serviceState(service({ billingDay: 12 }), TODAY)).toMatchObject({ pay: 'overdue', days: -3, attention: ['pay_overdue'] });
    expect(serviceState(service({ billingDay: 15 }), TODAY).attention).toEqual(['pay_today']);
    expect(serviceState(service({ billingDay: 18 }), TODAY).attention).toEqual(['pay_soon']);
    expect(serviceState(service({ billingDay: 25 }), TODAY)).toMatchObject({ pay: 'upcoming', attention: [] });
    expect(serviceState(service({ billingDay: null }), TODAY)).toMatchObject({ pay: 'none', attention: [] });
  });

  it('reading due: none since the latest reading day (5 days of slack before it), or never read', () => {
    const last = (on: string) => status({ lastReading: reading(on, 100) });
    expect(serviceState(service({ readingDay: 10, status: last('2026-11-06') }), TODAY).readingDue).toBe(false); // within the window
    expect(serviceState(service({ readingDay: 10, status: last('2026-11-04') }), TODAY).readingDue).toBe(true);
    // The 25th has not come yet this month: last month's 25th counts.
    expect(serviceState(service({ readingDay: 25, status: last('2026-10-24') }), TODAY).readingDue).toBe(false);
    expect(serviceState(service({ readingDay: 25, status: last('2026-10-10') }), TODAY)).toMatchObject({ readingDue: true, readingFor: '2026-10-25' });
    expect(serviceState(service({ readingDay: 25 }), TODAY).readingDue).toBe(true);
    expect(serviceState(service({ readingDay: null }), TODAY).readingDue).toBe(false);
    expect(serviceState(service({ unit: 'none', hasMeter: false, readingDay: 25 }), TODAY).readingDue).toBe(false);
  });

  it('prepaid running low and a consumption jump; most urgent first', () => {
    const s = service({ prepaid: true, billingDay: 12, readingDay: 1, status: status({ prepaidDaysLeft: 2, anomalyPercent: 65 }) });
    expect(serviceState(s, TODAY).attention).toEqual(['pay_overdue', 'balance_low', 'reading_due', 'anomaly']);
    expect(serviceState(service({ prepaid: true, status: status({ prepaidDaysLeft: 8 }) }), TODAY).lowBalance).toBe(false);
    expect(serviceState(service({ prepaid: false, status: status({ prepaidDaysLeft: 1 }) }), TODAY).lowBalance).toBe(false);
  });
});

describe('service form', () => {
  const categories = [makeCategory({ id: 5, kind: 'expense', systemKey: 'utilities' }), makeCategory({ id: 6, kind: 'expense', systemKey: 'telecom' })];

  it('defaults per kind: unit, name, category, tariff rows', () => {
    expect(newServiceState('electricity', 1, categories, 'Elektr')).toMatchObject({ unit: 'kwh', name: 'Elektr', categoryId: 5, tiers: [{}, {}] });
    expect(newServiceState('cold_water', 1, categories, 'Sovuq suv')).toMatchObject({ unit: 'm3', tiers: [{ upTo: '', price: '' }] });
    expect(newServiceState('heating', 1, categories, 'Isitish').unit).toBe('gcal');
    expect(newServiceState('internet', 1, categories, 'Internet')).toMatchObject({ unit: 'none', categoryId: 6, tiers: [] });
    expect(defaultCategoryId('tv', [makeCategory({ id: 9, kind: 'expense', systemKey: 'internet' })])).toBe(9);
    expect(defaultCategoryId('gas', [])).toBeNull();
  });

  it('switching the kind keeps a typed name and typed prices; a non-metered kind drops the meter fields', () => {
    let state = newServiceState('electricity', 1, categories, 'Elektr');
    state = switchKind(state, 'gas', categories, 'Gaz');
    expect(state).toMatchObject({ name: 'Gaz', unit: 'm3' });
    state = { ...state, name: 'Dachadagi gaz', nameEdited: true, tiers: [{ upTo: '', price: '1 500' }], readingDay: 20, prepaid: true };
    state = switchKind(state, 'hot_water', categories, 'Issiq suv');
    expect(state).toMatchObject({ name: 'Dachadagi gaz', tiers: [{ upTo: '', price: '1 500' }], readingDay: 20 });
    state = switchKind(state, 'internet', categories, 'Internet');
    expect(state).toMatchObject({ unit: 'none', tiers: [], readingDay: null, prepaid: false, categoryId: 6 });
  });

  it('create body with tiers; patch only what changed', () => {
    const state = { ...newServiceState('electricity', 1, categories, 'Elektr'), tiers: [{ upTo: '200', price: '600' }, { upTo: '', price: '1 000' }], billingDay: 10, readingDay: 25 };
    const { body } = buildServiceCreateBody(state, 'UZS');
    expect(body).toEqual({
      propertyId: 1,
      kind: 'electricity',
      name: 'Elektr',
      provider: '',
      accountNumber: '',
      unit: 'kwh',
      prepaid: false,
      tariff: [
        { upTo: 200, priceMinor: 60_000 },
        { upTo: null, priceMinor: 100_000 },
      ],
      categoryId: 5,
      billingDay: 10,
      readingDay: 25,
    });
    expect(buildServiceCreateBody({ ...state, tiers: [{ upTo: '', price: '' }] }, 'UZS').body).toBeNull();
    expect(buildServiceCreateBody({ ...state, propertyId: null }, 'UZS').errors.fields).toEqual({ property: 'required' });

    const saved = service({ billingDay: 10, readingDay: 25 });
    const edit = serviceStateFrom(saved);
    expect(buildServicePatch(saved, edit).body).toEqual({});
    expect(buildServicePatch(saved, { ...edit, provider: ' Toshkent ', tiers: [{ upTo: '', price: '650' }] }).body).toEqual({
      provider: 'Toshkent',
      tariff: [{ upTo: null, priceMinor: 65_000 }],
    });
  });
});

describe('reading form', () => {
  const readings = [reading('2026-10-25', 14_000), reading('2026-09-25', 13_760), reading('2026-11-10', 14_150)];
  const ctx: ReadingContext = { readings, editing: null, tariff: service().tariff, currency: 'UZS', prepaid: false, today: TODAY };
  const state = (s: Partial<ReadingFormState>): ReadingFormState => ({ day: TODAY, value: '', reset: false, balance: '', note: '', ...s });

  it('a value below the previous reading needs "the meter was replaced"', () => {
    expect(validateReading(state({ value: '120' }), ctx).errors).toEqual({ value: 'lower' });
    expect(resetOffered(state({ value: '120' }), ctx)).toBe(true);
    expect(resetOffered(state({ value: '14 300' }), ctx)).toBe(false);
    expect(validateReading(state({ value: '120', reset: true }), ctx).errors).toEqual({});
  });

  it('between two readings it may not exceed the next one; one reading per day; no future', () => {
    expect(validateReading(state({ day: '2026-11-01', value: '14 200' }), ctx).errors).toEqual({ value: 'above_next' });
    expect(validateReading(state({ day: '2026-11-01', value: '14 100' }), ctx).errors).toEqual({});
    expect(validateReading(state({ day: '2026-11-10', value: '14 200' }), ctx).errors).toEqual({ day: 'duplicate' });
    expect(validateReading(state({ day: '2026-11-10', value: '14 200' }), { ...ctx, editing: readings[2]! }).errors).toEqual({});
    expect(validateReading(state({ day: '2026-11-16', value: '14 200' }), ctx).errors).toEqual({ day: 'future' });
    expect(validateReading(state({ value: '' }), ctx).errors).toEqual({ value: 'required' });
  });

  it('preview: consumption since the previous reading, per day, cost with tiers', () => {
    const preview = readingPreview(state({ value: '14 400,5' }), ctx);
    expect(preview.previous?.readingOn).toBe('2026-11-10');
    expect(preview.consumptionMilli).toBe(250_500n);
    expect(preview.days).toBe(5);
    expect(preview.dailyMilli).toBe(50_100n);
    expect(preview.cost?.totalMinor).toBe(12_000_000n + 5_050_000n); // 200 × 600 + 50.5 × 1 000 soʻm
    expect(preview.cost?.lines.map((l) => l.quantityMilli)).toEqual([200_000n, 50_500n]);
    // A new meter counts from zero.
    expect(readingPreview(state({ value: '12', reset: true }), ctx).consumptionMilli).toBe(12_000n);
    // Lower without the option: no preview (it is an error).
    expect(readingPreview(state({ value: '12' }), ctx).consumptionMilli).toBeNull();
    // First reading ever: nothing to compare with.
    expect(readingPreview(state({ value: '12' }), { ...ctx, readings: [] }).consumptionMilli).toBeNull();
  });

  it('body: value as a number, optional balance (prepaid, may be negative)', () => {
    expect(buildReadingBody(state({ value: '14 400,5', note: ' tekshirildi ' }), ctx).body).toEqual({ readingOn: TODAY, value: 14400.5, reset: false, note: 'tekshirildi' });
    const prepaid = { ...ctx, prepaid: true };
    expect(buildReadingBody(state({ value: '14 400', balance: '-12 000' }), prepaid).body).toMatchObject({ balanceMinor: -1_200_000 });
    expect(validateReading(state({ value: '14 400', balance: '12,345' }), prepaid).errors).toEqual({ balance: 'too_precise' });
  });
});

describe('consumption chart', () => {
  it('periods oldest first, reset from zero, a jump of ≥ 40 % per day, bar heights', () => {
    const periods = consumptionPeriods([
      reading('2026-08-25', 1000),
      reading('2026-09-25', 1100), // 100 in 31 days
      reading('2026-10-25', 1300), // 200 in 30 days: jump
      reading('2026-11-10', 50, { reset: true }), // new meter: 50 in 16 days
    ]);
    expect(periods.map((p) => [p.to, p.consumptionMilli, p.days])).toEqual([
      ['2026-09-25', 100_000n, 31],
      ['2026-10-25', 200_000n, 30],
      ['2026-11-10', 50_000n, 16],
    ]);
    expect(periods.map((p) => p.jump)).toEqual([false, true, false]);
    expect(periods.map((p) => p.percent)).toEqual([50, 100, 25]);
    expect(consumptionPeriods([reading('2026-10-25', 1)])).toEqual([]);
    expect(consumptionPeriods(Array.from({ length: 20 }, (_, i) => reading(`2025-${String((i % 12) + 1).padStart(2, '0')}-0${(i % 9) + 1}`, i)), 12).length).toBeLessThanOrEqual(12);
  });
});

describe('recurring rules', () => {
  it('due states, ordering and the reminder window', () => {
    expect(ruleDue(rule({ nextDueOn: '2026-11-12' }), TODAY)).toEqual({ state: 'overdue', days: -3 });
    expect(ruleDue(rule({ nextDueOn: TODAY }), TODAY).state).toBe('today');
    expect(ruleDue(rule({ nextDueOn: '2026-11-18' }), TODAY).state).toBe('soon');
    expect(ruleDue(rule({ nextDueOn: '2026-11-20', remindDaysBefore: 5 }), TODAY).state).toBe('soon');
    expect(ruleDue(rule({ nextDueOn: '2026-11-20', remindDaysBefore: 1 }), TODAY).state).toBe('upcoming');
    expect(ruleDue(rule({ nextDueOn: '2026-11-12', paused: true }), TODAY).state).toBe('paused');

    const sorted = sortRules([
      rule({ id: 1, title: 'B', nextDueOn: '2026-12-01' }),
      rule({ id: 2, title: 'Paused', nextDueOn: '2026-11-01', paused: true }),
      rule({ id: 3, title: 'A', nextDueOn: '2026-11-12' }),
      rule({ id: 4, title: 'Old', nextDueOn: '2026-11-01', archived: true }),
      rule({ id: 5, title: 'A2', nextDueOn: '2026-12-01' }),
    ]);
    expect(sorted.map((r) => r.id)).toEqual([3, 5, 1, 2]);
  });

  it('across time zones: "today" is the household zone day', () => {
    const instant = new Date('2026-11-15T20:30:00Z'); // 01:30 on the 16th in Tashkent, 15:30 on the 15th in New York
    const r = rule({ nextDueOn: '2026-11-16' });
    expect(ruleDue(r, dayKey(instant, 'Asia/Tashkent')).state).toBe('today');
    expect(ruleDue(r, dayKey(instant, 'America/New_York'))).toEqual({ state: 'soon', days: 1 });
    expect(ruleDue(rule({ nextDueOn: '2026-11-15' }), dayKey(instant, 'Asia/Tashkent')).state).toBe('overdue');
    expect(daysBetween('2026-03-28', '2026-03-30')).toBe(2); // DST-free day arithmetic
  });

  it('schedules: first due date on or after today, and the one after it', () => {
    expect(firstDueOn({ frequency: 'monthly', weekday: 1, dayOfMonth: 20, month: 1 }, TODAY)).toBe('2026-11-20');
    expect(firstDueOn({ frequency: 'monthly', weekday: 1, dayOfMonth: 10, month: 1 }, TODAY)).toBe('2026-12-10');
    expect(firstDueOn({ frequency: 'monthly', weekday: 1, dayOfMonth: 15, month: 1 }, TODAY)).toBe(TODAY);
    expect(firstDueOn({ frequency: 'weekly', weekday: 1, dayOfMonth: 1, month: 1 }, TODAY)).toBe('2026-11-16'); // 15 Nov 2026 is a Sunday
    expect(firstDueOn({ frequency: 'weekly', weekday: 7, dayOfMonth: 1, month: 1 }, TODAY)).toBe(TODAY);
    expect(firstDueOn({ frequency: 'yearly', weekday: 1, dayOfMonth: 1, month: 9, }, TODAY)).toBe('2027-09-01');
    expect(firstDueOn({ frequency: 'yearly', weekday: 1, dayOfMonth: 20, month: 11 }, TODAY)).toBe('2026-11-20');
    expect(nextDueAfter(rule({ frequency: 'monthly', dayOfMonth: 28, nextDueOn: '2026-12-28' }))).toBe('2027-01-28');
    expect(nextDueAfter(rule({ frequency: 'weekly', nextDueOn: '2026-12-28' }))).toBe('2027-01-04');
    expect(nextDueAfter(rule({ frequency: 'yearly', dayOfMonth: 1, month: 9, nextDueOn: '2026-09-01' }))).toBe('2027-09-01');
  });

  it('"Toʻladim": a fixed amount prefilled, a varying one asked; tied service linked', () => {
    const accounts = [makeAccount({ id: 1 }), makeAccount({ id: 2, archived: true })];
    const fixed = rule({ utilityServiceId: 40 });
    expect(payDraftFor(fixed, accounts)).toEqual({ amount: '800 000', accountId: 1 });
    expect(buildRulePayBody(fixed, payDraftFor(fixed, accounts), 'key').body).toEqual({
      type: 'expense',
      amountMinor: 80_000_000,
      accountId: 1,
      categoryId: 5,
      memberId: 1,
      recurringRuleId: fixed.id,
      // The due date on screen goes with the payment: the server never pays the next one instead.
      recurringDueOn: fixed.nextDueOn,
      utilityServiceId: 40,
      utilityPeriod: fixed.nextDueOn.slice(0, 7),
      clientId: 'key',
    });
    // A date frozen when the sheet opened; an archived service is not named (the server would refuse).
    expect(buildRulePayBody(fixed, payDraftFor(fixed, accounts), 'key', '2026-10-20', false).body).toMatchObject({ recurringDueOn: '2026-10-20' });
    expect(buildRulePayBody(fixed, payDraftFor(fixed, accounts), 'key', '2026-10-20', false).body).not.toHaveProperty('utilityServiceId');
    expect(buildRulePayBody(fixed, payDraftFor(fixed, accounts), 'key', '2026-10-20', false).body).not.toHaveProperty('utilityPeriod');
    const salary = rule({ kind: 'income', amountMinor: null, accountId: 2, title: 'Maosh' });
    const draft = payDraftFor(salary, accounts);
    expect(draft).toEqual({ amount: '', accountId: null }); // archived account not prefilled
    expect(buildRulePayBody(salary, draft, 'k').errors).toEqual({ amount: 'required', account: 'required' });
    expect(buildRulePayBody(salary, { amount: '9 500 000', accountId: 1 }, 'k').body).toMatchObject({ type: 'income', amountMinor: 950_000_000, recurringRuleId: salary.id });
    expect(buildRulePayBody(salary, { amount: '9 500 000', accountId: 1 }, 'k').body).not.toHaveProperty('utilityServiceId');
  });

  it('rule form: create with the first due date; patch only changes, schedule moves the date', () => {
    const ctx: RuleContext = { accounts: [], categories: [makeCategory({ id: 5, kind: 'expense' }), makeCategory({ id: 7, kind: 'income' })], baseCurrency: 'UZS', today: TODAY };
    const state = { ...ruleStateFrom(rule()), title: ' Ijara ', amount: '3 000 000', accountId: null, utilityServiceId: 3 };
    expect(buildRuleCreateBody(state, ctx).body).toEqual({
      title: 'Ijara',
      kind: 'expense',
      amountMinor: 300_000_000,
      accountId: null,
      categoryId: 5,
      memberId: 1,
      frequency: 'monthly',
      weekday: null,
      dayOfMonth: 17,
      month: null,
      nextDueOn: '2026-11-17',
      remindDaysBefore: 1,
      utilityServiceId: 3,
    });
    expect(buildRuleCreateBody({ ...state, fixed: false, amount: '' }, ctx).body?.amountMinor).toBeNull();
    expect(buildRuleCreateBody({ ...state, kind: 'income' }, ctx).errors).toEqual({ category: 'kind_mismatch' });
    expect(buildRuleCreateBody({ ...state, title: '' }, ctx).errors).toEqual({ title: 'required' });

    const saved = rule();
    expect(buildRulePatch(saved, ruleStateFrom(saved), ctx).body).toEqual({});
    expect(buildRulePatch(saved, { ...ruleStateFrom(saved), schedule: { ...ruleStateFrom(saved).schedule, dayOfMonth: 5 } }, ctx).body).toEqual({
      frequency: 'monthly',
      weekday: null,
      dayOfMonth: 5,
      month: null,
      nextDueOn: '2026-12-05',
    });
    expect(buildRulePatch(saved, { ...ruleStateFrom(saved), fixed: false }, ctx).body).toEqual({ amountMinor: null });
  });
});

describe('upcoming payments (Home)', () => {
  const properties: Property[] = [
    { id: 1, name: 'Uyimiz', kind: 'apartment', note: '', archived: false },
    { id: 2, name: 'Eski', kind: 'house', note: '', archived: true },
  ];
  it('overdue first, then due soon; paid, far, paused and archived left out; a tied rule once', () => {
    const items = upcomingDue(
      [
        service({ id: 10, name: 'Internet', billingDay: 12 }),
        service({ id: 11, name: 'Elektr', billingDay: 10, status: status({ paidThisMonthMinor: 1, expectedCostMinor: 100 }) }),
        service({ id: 12, name: 'Shirkat', billingDay: 17, status: status({ expectedCostMinor: 5_000_000 }) }),
        service({ id: 13, name: 'Eski suv', propertyId: 2, billingDay: 12 }),
        service({ id: 14, name: 'Gaz', billingDay: 16 }),
      ],
      properties,
      [
        rule({ id: 20, title: 'Mobil', nextDueOn: '2026-11-12', amountMinor: 5_000_000 }),
        rule({ id: 21, title: 'Sport', nextDueOn: '2026-11-16', paused: true }),
        rule({ id: 22, title: 'Kontrakt', nextDueOn: '2027-09-01' }),
        rule({ id: 23, title: 'Gaz toʻlovi', nextDueOn: '2026-11-16', utilityServiceId: 14 }),
      ],
      TODAY,
    );
    // Same day: by title.
    expect(items.map((i) => i.key)).toEqual(['s10', 'r20', 'r23', 's12']);
    expect(items[1]).toMatchObject({ days: -3, amountMinor: 5_000_000, estimate: false });
    expect(items[3]).toMatchObject({ subtitle: 'Uyimiz', amountMinor: 5_000_000, estimate: true });
  });

  it('service pay state without a billing day', () => {
    expect(servicePayState(service(), TODAY).state).toBe('none');
  });
});

describe('error messages', () => {
  const api = (status: number, code: string, details?: Record<string, unknown>) => new ApiError(status, code, 'x', details);
  it('limits, reading conflicts, photo, unit lock', () => {
    expect(utilErrorKey(api(409, 'limit_reached'), 'property')).toBe('util.err.limitProperties');
    expect(utilErrorKey(api(409, 'limit_reached'), 'service')).toBe('util.err.limitServices');
    expect(utilErrorKey(api(409, 'limit_reached'), 'rule')).toBe('util.err.limitRules');
    expect(utilErrorKey(api(409, 'conflict'), 'reading')).toBe('util.err.readingDuplicate');
    expect(utilErrorKey(api(422, 'validation_failed', { fields: { value: 'out_of_range' } }), 'reading')).toBe('util.err.readingOutOfRange');
    expect(utilErrorKey(api(404, 'not_found'), 'photo')).toBe('util.err.noPhoto');
    expect(utilErrorKey(api(503, 'telegram_not_configured'), 'photo')).toBe('util.err.botOff');
    expect(utilErrorKey(api(422, 'validation_failed', { fields: { unit: 'has_readings' } }), 'service')).toBe('util.err.unitLocked');
    expect(utilErrorKey(api(403, 'forbidden'), 'rule')).toBe('util.err.forbidden');
    expect(utilErrorKey(api(409, 'conflict'), 'pay')).toBe('util.err.payConflict');
    expect(utilErrorKey(new TypeError('fetch'), 'pay')).toBe('error.network');
  });

  // The reasons the Go server returns (internal/utility, internal/meter/tariff.go, internal/ledger),
  // each with its own text — none falls back to the generic "validation failed".
  it.each([
    ['reading', { readingOn: 'in_future' }, 'util.err.readingFuture'],
    ['reading', { readingOn: 'out_of_range' }, 'util.err.readingDateOrder'],
    ['reading', { value: 'out_of_range' }, 'util.err.readingOutOfRange'],
    ['reading', { value: 'no_meter' }, 'util.err.noMeter'],
    ['reading', { balanceMinor: 'out_of_range' }, 'util.err.balanceRange'],
    ['reading', { note: 'too_long' }, 'util.err.noteLong'],
    ['service', { tariff: 'open_end' }, 'util.err.tariffOpenEnd'],
    ['service', { tariff: 'not_ascending' }, 'util.err.tariffOrder'],
    ['service', { tariff: 'too_many' }, 'util.err.tariffTooMany'],
    ['service', { tariff: 'out_of_range' }, 'util.err.tariffRange'],
    ['service', { unit: 'has_readings' }, 'util.err.unitLocked'],
    ['service', { categoryId: 'kind_mismatch' }, 'util.err.categoryKind'],
    ['service', { readingDay: 'not_allowed' }, 'util.err.readingDayNoMeter'],
    ['service', { billingDay: 'out_of_range' }, 'util.err.dayRange'],
    ['service', { name: 'too_long' }, 'util.err.tooLong'],
    ['rule', { nextDueOn: 'not_on_schedule' }, 'util.err.notOnSchedule'],
    ['rule', { dayOfMonth: 'required' }, 'util.err.dayRequired'],
    ['rule', { remindDaysBefore: 'out_of_range' }, 'util.err.remindRange'],
    ['rule', { kind: 'not_allowed' }, 'util.err.kindLocked'],
    ['rule', { utilityServiceId: 'not_allowed' }, 'util.err.serviceExpenseOnly'],
    ['rule', { amountMinor: 'out_of_range' }, 'amount.err.tooLarge'],
    ['pay', { recurringRuleId: 'kind_mismatch' }, 'tx.err.kindMismatch'],
    ['pay', { utilityPeriod: 'not_allowed' }, 'util.err.periodNoService'],
  ] as const)('%s: %j → %s', (action, fields, key) => {
    expect(utilErrorKey(api(422, 'validation_failed', { fields }), action)).toBe(key);
  });

  it.each([
    ['reading', 'serviceId', 'util.err.serviceArchived'],
    ['pay', 'utilityServiceId', 'util.err.serviceArchived'],
    ['service', 'propertyId', 'util.err.propertyArchived'],
    ['service', 'categoryId', 'tx.err.categoryArchived'],
    ['rule', 'accountId', 'tx.err.accountArchived'],
    ['pay', 'recurringRuleId', 'util.err.ruleArchived'],
  ] as const)('%s: 422 archived %s → %s', (action, field, key) => {
    expect(utilErrorKey(api(422, 'archived', { fields: { [field]: 'archived' } }), action)).toBe(key);
  });
});
