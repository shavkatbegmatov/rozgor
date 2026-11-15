import type { TransactionFilters } from '../../api/ledger';
import type { TransactionType } from '../../api/types';
import { monthBounds, monthKey, parseDayKey, parseMonthKey, shiftDay, zonedToUtc, type YearMonth } from '../../lib/dates';

/** History filters as they live in the URL (?type=&account=&category=&member=&debt=&month=&day=&q=). */
export interface HistoryFilters {
  type?: TransactionType;
  accountId?: number;
  categoryId?: number;
  memberId?: number;
  /** One debt's movements (Debts screen → "Tarixda koʻrish"). */
  debtId?: number;
  month?: YearMonth;
  /** One local day (YYYY-MM-DD; Analytics → a day of the calendar). Takes precedence over month. */
  day?: string;
  q?: string;
}

export const TYPES: readonly TransactionType[] = ['expense', 'income', 'transfer', 'opening', 'adjustment', 'debt_out', 'debt_in', 'debt_charge', 'debt_opening'];

function positiveInt(value: string | null): number | undefined {
  if (!value || !/^\d{1,15}$/.test(value)) return undefined;
  const n = Number(value);
  return n > 0 ? n : undefined;
}

export function parseHistoryFilters(params: URLSearchParams): HistoryFilters {
  const filters: HistoryFilters = {};
  const type = params.get('type');
  if (type && (TYPES as readonly string[]).includes(type)) filters.type = type as TransactionType;
  const accountId = positiveInt(params.get('account'));
  if (accountId) filters.accountId = accountId;
  const categoryId = positiveInt(params.get('category'));
  if (categoryId) filters.categoryId = categoryId;
  const memberId = positiveInt(params.get('member'));
  if (memberId) filters.memberId = memberId;
  const debtId = positiveInt(params.get('debt'));
  if (debtId) filters.debtId = debtId;
  const month = parseMonthKey(params.get('month'));
  if (month) filters.month = month;
  const day = params.get('day');
  if (day && parseDayKey(day)) filters.day = day;
  const q = params.get('q')?.trim().slice(0, 100);
  if (q) filters.q = q;
  return filters;
}

export function historyFiltersToParams(filters: HistoryFilters): URLSearchParams {
  const params = new URLSearchParams();
  if (filters.type) params.set('type', filters.type);
  if (filters.accountId) params.set('account', String(filters.accountId));
  if (filters.categoryId) params.set('category', String(filters.categoryId));
  if (filters.memberId) params.set('member', String(filters.memberId));
  if (filters.debtId) params.set('debt', String(filters.debtId));
  if (filters.month) params.set('month', monthKey(filters.month));
  if (filters.day) params.set('day', filters.day);
  if (filters.q) params.set('q', filters.q);
  return params;
}

/** URL filters → listTransactions query; the month becomes `[from, to)` in the household zone. */
export function toApiFilters(filters: HistoryFilters, timezone: string): TransactionFilters {
  const query: TransactionFilters = {};
  if (filters.type) query.type = filters.type;
  if (filters.accountId) query.accountId = filters.accountId;
  if (filters.categoryId) query.categoryId = filters.categoryId;
  if (filters.memberId) query.memberId = filters.memberId;
  if (filters.debtId) query.debtId = filters.debtId;
  if (filters.month) Object.assign(query, monthBounds(filters.month, timezone));
  if (filters.day) Object.assign(query, dayBounds(filters.day, timezone));
  if (filters.q) query.q = filters.q;
  return query;
}

export function hasFilters(filters: HistoryFilters): boolean {
  return Object.keys(filters).length > 0;
}

/** `[from, to)` of one local day in the zone, as RFC 3339 UTC strings. */
export function dayBounds(day: string, timeZone: string): { from: string; to: string } {
  const at = (key: string) => {
    const p = parseDayKey(key)!;
    return zonedToUtc(p.year, p.month, p.day, 0, 0, timeZone).toISOString();
  };
  return { from: at(day), to: at(shiftDay(day, 1)) };
}
