/**
 * Typed dates and times in a cell. Dates as people write them here — day first: "14.11.2026",
 * "14.11.26", "14/11", "14" (in the row's own month), or ISO "2026-11-14". Times: "9:30", "09.30",
 * "930", "9" (on the hour).
 */
import { parseDayKey } from '../../../lib/dates';

const pad = (n: number, width = 2) => String(n).padStart(width, '0');

/** A day key, or null when the text is not a real date. `reference` is the row's current day. */
export function parseDateInput(text: string, reference: string): string | null {
  const t = text.trim();
  const ref = parseDayKey(reference);
  let year: number | undefined;
  let month: number | undefined;
  let day: number | undefined;
  let m = /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(t);
  if (m) {
    year = Number(m[1]);
    month = Number(m[2]);
    day = Number(m[3]);
  } else if ((m = /^(\d{1,2})[./\-\s](\d{1,2})(?:[./\-\s](\d{2}|\d{4}))?$/.exec(t))) {
    day = Number(m[1]);
    month = Number(m[2]);
    year = m[3] === undefined ? ref?.year : m[3].length === 2 ? 2000 + Number(m[3]) : Number(m[3]);
  } else if ((m = /^(\d{1,2})$/.exec(t))) {
    day = Number(m[1]);
    month = ref?.month;
    year = ref?.year;
  }
  if (year === undefined || month === undefined || day === undefined) return null;
  const key = `${pad(year, 4)}-${pad(month)}-${pad(day)}`;
  return parseDayKey(key) ? key : null;
}

/** "HH:MM", or null. */
export function parseTimeInput(text: string): string | null {
  const t = text.trim();
  let hour: number;
  let minute: number;
  const sep = /^(\d{1,2})[:.\s](\d{2})$/.exec(t);
  if (sep) {
    hour = Number(sep[1]);
    minute = Number(sep[2]);
  } else if (/^\d{1,4}$/.test(t)) {
    if (t.length <= 2) {
      hour = Number(t);
      minute = 0;
    } else {
      hour = Number(t.slice(0, t.length - 2));
      minute = Number(t.slice(-2));
    }
  } else {
    return null;
  }
  if (hour > 23 || minute > 59) return null;
  return `${pad(hour)}:${pad(minute)}`;
}

/** "2026-11-14" → "14.11.2026" (how the grid shows and edits a date). */
export function formatDayInput(key: string): string {
  const p = parseDayKey(key);
  return p ? `${pad(p.day)}.${pad(p.month)}.${pad(p.year, 4)}` : key;
}
