/**
 * The meter reading form: validation against the neighbouring readings (contract: createMeterReading
 * — one per day, not below the previous one unless the meter was replaced, not above the next one)
 * and the live preview of what the reading means: consumption since the previous reading, the
 * per-day average and the expected cost by tariff, with the tier breakdown.
 */
import type { MeterReading, MeterReadingInput, TariffTier } from '../../api/types';
import { minorToInput, minorToNumber, parseAmount } from '../../lib/amount';
import { daysBetween } from './due';
import { consumptionMilli, dailyAverageMilli, milliToNumber, parseQuantity, quantityToInput, tariffCost, toMilli, type TariffCost } from './tariff';

export interface ReadingFormState {
  day: string;
  value: string;
  reset: boolean;
  /** Provider balance (prepaid services), optional; may be negative (owed to the provider). */
  balance: string;
  note: string;
}

export type ReadingField = 'day' | 'value' | 'balance' | 'note';
export type ReadingErrorCode = 'required' | 'future' | 'duplicate' | 'invalid' | 'too_precise' | 'too_large' | 'lower' | 'above_next' | 'too_long';
export type ReadingErrors = Partial<Record<ReadingField, ReadingErrorCode>>;

export interface ReadingContext {
  /** The service's readings (any order). */
  readings: readonly MeterReading[];
  /** The reading being edited (excluded from the neighbours), or null. */
  editing: MeterReading | null;
  tariff: readonly TariffTier[];
  currency: string;
  prepaid: boolean;
  today: string;
}

export const READING_NOTE_MAX = 300;

/** The readings just before and just after `day` (the edited one left out). */
export function neighbours(readings: readonly MeterReading[], day: string, excludeId: number | null) {
  let previous: MeterReading | null = null;
  let next: MeterReading | null = null;
  for (const r of readings) {
    if (r.id === excludeId) continue;
    if (r.readingOn < day && (!previous || r.readingOn > previous.readingOn)) previous = r;
    if (r.readingOn > day && (!next || r.readingOn < next.readingOn)) next = r;
  }
  return { previous, next };
}

export interface ReadingPreview {
  previous: MeterReading | null;
  consumptionMilli: bigint | null;
  days: number | null;
  dailyMilli: bigint | null;
  cost: TariffCost | null;
}

export function validateReading(state: ReadingFormState, ctx: ReadingContext): { errors: ReadingErrors; valueMilli: bigint | null; balanceMinor: bigint | null } {
  const errors: ReadingErrors = {};
  if (!/^\d{4}-\d{2}-\d{2}$/.test(state.day)) errors.day = 'required';
  else if (state.day > ctx.today) errors.day = 'future';
  else if (ctx.readings.some((r) => r.readingOn === state.day && r.id !== ctx.editing?.id)) errors.day = 'duplicate';

  let valueMilli: bigint | null = null;
  const parsed = parseQuantity(state.value);
  if (!parsed.ok) errors.value = parsed.error === 'empty' ? 'required' : parsed.error;
  else {
    valueMilli = parsed.milli;
    const { previous, next } = neighbours(ctx.readings, state.day, ctx.editing?.id ?? null);
    const prev = toMilli(previous?.value);
    const after = toMilli(next?.value);
    if (prev !== null && valueMilli < prev && !state.reset) errors.value = 'lower';
    // The next reading must not end up below this one, unless it starts a new meter itself.
    else if (after !== null && next && !next.reset && valueMilli > after) errors.value = 'above_next';
  }

  let balanceMinor: bigint | null = null;
  if (ctx.prepaid && state.balance.trim()) {
    const b = parseAmount(state.balance, ctx.currency, { allowNegative: true });
    if (!b.ok) errors.balance = b.error === 'too_precise' || b.error === 'too_large' ? b.error : 'invalid';
    else balanceMinor = b.minor;
  }
  if (state.note.trim().length > READING_NOTE_MAX) errors.note = 'too_long';
  return { errors, valueMilli, balanceMinor };
}

/** What the typed value means (or nulls where it cannot be told yet). */
export function readingPreview(state: ReadingFormState, ctx: ReadingContext): ReadingPreview {
  const { previous } = neighbours(ctx.readings, state.day, ctx.editing?.id ?? null);
  const parsed = parseQuantity(state.value);
  const empty: ReadingPreview = { previous, consumptionMilli: null, days: null, dailyMilli: null, cost: null };
  if (!parsed.ok) return empty;
  const consumption = consumptionMilli(toMilli(previous?.value), parsed.milli, state.reset);
  if (consumption === null || consumption < 0n) return empty;
  const days = previous ? daysBetween(previous.readingOn, state.day) : null;
  return {
    previous,
    consumptionMilli: consumption,
    days,
    dailyMilli: days !== null ? dailyAverageMilli(consumption, days) : null,
    cost: tariffCost(ctx.tariff, consumption),
  };
}

/** The value is below the previous reading: the form offers "the meter was replaced". */
export function resetOffered(state: ReadingFormState, ctx: ReadingContext): boolean {
  if (state.reset) return true;
  const parsed = parseQuantity(state.value);
  const prev = toMilli(neighbours(ctx.readings, state.day, ctx.editing?.id ?? null).previous?.value);
  return parsed.ok && prev !== null && parsed.milli < prev;
}

export function buildReadingBody(state: ReadingFormState, ctx: ReadingContext): { errors: ReadingErrors; body: MeterReadingInput | null } {
  const { errors, valueMilli, balanceMinor } = validateReading(state, ctx);
  if (Object.keys(errors).length > 0 || valueMilli === null) return { errors, body: null };
  const body: MeterReadingInput = { readingOn: state.day, value: milliToNumber(valueMilli), reset: state.reset, note: state.note.trim() };
  if (ctx.prepaid) {
    if (balanceMinor !== null) body.balanceMinor = minorToNumber(balanceMinor);
    else if (ctx.editing && ctx.editing.balanceMinor !== null) body.balanceMinor = null;
  }
  return { errors, body };
}

export function readingStateFrom(reading: MeterReading, currency: string): ReadingFormState {
  return {
    day: reading.readingOn,
    value: quantityToInput(toMilli(reading.value) ?? 0n),
    reset: reading.reset,
    balance: reading.balanceMinor !== null ? minorToInput(reading.balanceMinor, currency) : '',
    note: reading.note,
  };
}
