import { monthOf, parseDayKey, shiftDay, shiftMonth, zonedToUtc, type YearMonth } from '../../lib/dates';

/** The contract's limit for `from` / `to` of the CSV export and the breakdowns. */
export const MAX_EXPORT_DAYS = 400;

export type ExportRangeError = 'range' | 'too_long' | 'future';

const dayNumber = (key: string) => {
  const p = parseDayKey(key)!;
  return Date.UTC(p.year, p.month - 1, p.day) / 864e5;
};

const firstOf = (ym: YearMonth) => `${ym.year}-${String(ym.month).padStart(2, '0')}-01`;
const lastOf = (ym: YearMonth) => shiftDay(firstOf(shiftMonth(ym, 1)), -1);

/** Inclusive day range → `[from, to)` instants in the household zone, or why it cannot be exported. */
export function exportRange(fromDay: string, toDay: string, today: string, timeZone: string): { from: string; to: string } | { error: ExportRangeError } {
  const a = parseDayKey(fromDay);
  const b = parseDayKey(toDay);
  if (!a || !b || fromDay > toDay) return { error: 'range' };
  if (toDay > today) return { error: 'future' };
  if (dayNumber(toDay) - dayNumber(fromDay) + 1 > MAX_EXPORT_DAYS) return { error: 'too_long' };
  const end = parseDayKey(shiftDay(toDay, 1))!;
  return {
    from: zonedToUtc(a.year, a.month, a.day, 0, 0, timeZone).toISOString(),
    to: zonedToUtc(end.year, end.month, end.day, 0, 0, timeZone).toISOString(),
  };
}

export type Preset = 'thisMonth' | 'lastMonth' | 'thisYear' | 'last12';
export const PRESETS: readonly Preset[] = ['thisMonth', 'lastMonth', 'thisYear', 'last12'];

/** Inclusive days of a preset; never past today. */
export function presetDays(preset: Preset, today: string, timeZone: string, now: Date = new Date()): { from: string; to: string } {
  const month = monthOf(now, timeZone);
  switch (preset) {
    case 'thisMonth':
      return { from: firstOf(month), to: today };
    case 'lastMonth': {
      const prev = shiftMonth(month, -1);
      return { from: firstOf(prev), to: lastOf(prev) };
    }
    case 'thisYear':
      return { from: `${month.year}-01-01`, to: today };
    case 'last12':
      return { from: firstOf(shiftMonth(month, -11)), to: today };
  }
}

/** The transactions file: an Excel workbook (the default: typed cells, opens right on a phone) or CSV. */
export type ExportFormat = 'xlsx' | 'csv';
export const EXPORT_FORMATS: readonly ExportFormat[] = ['xlsx', 'csv'];
export const EXPORT_TYPE: Record<ExportFormat, string> = {
  xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  csv: 'text/csv',
};
/** `?format=` of the export page; anything but `csv` is the default, Excel. */
export const parseExportFormat = (value: string | null): ExportFormat => (value === 'csv' ? 'csv' : 'xlsx');

export const transactionsFileName = (from: string, to: string, format: ExportFormat) => `rozgor-amallar-${from}_${to}.${format}`;
export const copyFileName = (today: string) => `rozgor-nusxa-${today}.json`;
