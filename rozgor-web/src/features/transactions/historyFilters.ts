import type { TransactionFilters } from '../../api/ledger';
import type { TransactionType } from '../../api/types';
import { monthBounds, monthKey, parseMonthKey, type YearMonth } from '../../lib/dates';

/** History filters as they live in the URL (?type=&account=&category=&member=&month=&q=). */
export interface HistoryFilters {
  type?: TransactionType;
  accountId?: number;
  categoryId?: number;
  memberId?: number;
  month?: YearMonth;
  q?: string;
}

const TYPES: readonly TransactionType[] = ['expense', 'income', 'transfer', 'opening', 'adjustment'];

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
  const month = parseMonthKey(params.get('month'));
  if (month) filters.month = month;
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
  if (filters.month) params.set('month', monthKey(filters.month));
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
  if (filters.month) Object.assign(query, monthBounds(filters.month, timezone));
  if (filters.q) query.q = filters.q;
  return query;
}

export function hasFilters(filters: HistoryFilters): boolean {
  return Object.keys(filters).length > 0;
}
