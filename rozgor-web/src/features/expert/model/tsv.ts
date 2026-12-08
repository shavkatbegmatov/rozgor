/**
 * Ctrl+C: the selected rows as tab-separated text for Excel or a table, with the same guard as the
 * server's CSV export (rozgor-api/internal/planning/export_csv.go): a text cell that starts with
 * `=`, `+`, `-`, `@`, a tab or a carriage return gets a leading `'`, so a spreadsheet never runs it
 * as a formula. Numbers are never guarded: amounts are written as plain numbers in major units with
 * a decimal comma ("150000,00", "-12,50"), dates as "YYYY-MM-DD", times as "HH:MM".
 * A cell with a tab, a line break or a quote is quoted, inner quotes doubled.
 */
import { currencyInfo } from '../../../lib/money';

export type TsvCell = { kind: 'text'; value: string } | { kind: 'number'; value: string };

const FORMULA_START = /^[=+\-@\t\r]/;

export const text = (value: string): TsvCell => ({ kind: 'text', value });

/** A signed amount in minor units as a plain number in major units ("-150000,00"). */
export function amount(minor: number, currency: string): TsvCell {
  const { exponent } = currencyInfo(currency);
  const negative = minor < 0;
  const abs = BigInt(Math.abs(minor));
  const scale = 10n ** BigInt(exponent);
  const major = (abs / scale).toString();
  const fraction = exponent > 0 ? ',' + (abs % scale).toString().padStart(exponent, '0') : '';
  return { kind: 'number', value: `${negative ? '-' : ''}${major}${fraction}` };
}

export function guardText(value: string): string {
  return FORMULA_START.test(value) ? `'${value}` : value;
}

function cellText(cell: TsvCell): string {
  const value = cell.kind === 'text' ? guardText(cell.value) : cell.value;
  return /[\t\n\r"]/.test(value) ? `"${value.replace(/"/g, '""')}"` : value;
}

/** Rows of cells → TSV with CRLF line ends (what Excel writes and reads). */
export function toTsv(rows: readonly (readonly TsvCell[])[]): string {
  return rows.map((row) => row.map(cellText).join('\t')).join('\r\n');
}
