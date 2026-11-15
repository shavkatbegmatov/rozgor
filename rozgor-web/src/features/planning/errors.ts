import { ApiError } from '../../api/errors';
import { errorKey } from '../../lib/errorMessage';
import type { PlanKey } from './i18n';

export type PlanAction = 'budget' | 'goal' | 'group' | 'export' | 'exportBot';

function fieldEntries(error: ApiError): [string, string][] {
  const fields = error.details?.fields;
  if (!fields || typeof fields !== 'object') return [];
  return Object.entries(fields as Record<string, unknown>).map(([k, v]) => [k.split(/[.[]/)[0]!, String(v)]);
}

/**
 * A server error worded for what the user was doing (contract: 409 limit_reached / conflict, 422
 * archived / validation_failed); anything else falls back to the common texts.
 */
export function planErrorKey(error: unknown, action: PlanAction): PlanKey {
  if (error instanceof ApiError) {
    // "Botda olish" (contract: sendTransactionsCsv): the bot is not configured, or asked too often.
    if (action === 'exportBot' && error.status === 503) return 'export.bot.unavailable';
    if (action === 'exportBot' && error.status === 429) return 'export.bot.tooOften';
    if (error.code === 'limit_reached') {
      if (action === 'goal') return error.details?.limit === 'accounts' ? 'goal.err.limitAccounts' : 'goal.err.limit';
      if (action === 'budget') return 'budget.err.limit';
    }
    if (error.code === 'conflict') {
      if (action === 'budget') return 'budget.err.conflict';
      if (action === 'goal') return 'goal.err.conflict';
    }
    if (error.code === 'archived') {
      if (action === 'goal') return 'goal.err.accountArchived';
      if (action === 'budget') return 'tx.err.categoryArchived';
    }
    if (error.code === 'currency_mismatch' && action === 'goal') return 'goal.err.currency';
    if (error.code === 'validation_failed') {
      for (const [field, reason] of fieldEntries(error)) {
        if (field === 'categoryId' && reason === 'kind_mismatch') return 'budget.err.kind';
        if (field === 'accountId' && reason === 'currency_mismatch') return 'goal.err.currency';
        if (field === 'title') return reason === 'too_long' ? 'goal.err.titleLong' : 'goal.err.title';
        if (field === 'targetOn') return 'goal.err.date';
        if (field === 'from' || field === 'to') return 'export.err.tooLong';
      }
    }
    if (action === 'group' && error.code !== 'forbidden' && error.status !== 404) return 'group.err';
  }
  return errorKey(error);
}
