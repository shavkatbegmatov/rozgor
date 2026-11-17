import { useCallback } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useApi } from '../api/ApiContext';
import type { TransactionCreate } from '../api/types';
import { isOnline } from './online';
import { enqueue, type OutboxItem } from './outbox';

/**
 * What may wait in the outbox: a plain expense or income (with a receipt or a remembered phrase at
 * most). Anything that touches debts, utilities, rules or fees, and a secret expense, needs the
 * server's answer at once.
 */
export function offlineEligible(body: TransactionCreate): boolean {
  return (
    (body.type === 'expense' || body.type === 'income') &&
    body.internalDebt === undefined &&
    body.debtId === undefined &&
    body.feeMinor === undefined &&
    body.utilityServiceId === undefined &&
    body.recurringRuleId === undefined &&
    // A secret expense needs the connection: a replay after its day would fail and stay stuck.
    body.secretUntil === undefined &&
    !!body.clientId
  );
}

/** fetch() itself failed: no connection (or none that reaches the server). */
export function isNetworkError(error: unknown): boolean {
  return error instanceof TypeError;
}

/** Puts a create body into the outbox (its clientId is the outbox key) and sends it at once if it can. */
export function useQueueTransaction(userId: number) {
  const api = useApi();
  const queryClient = useQueryClient();
  return useCallback(
    (householdId: number, body: TransactionCreate & { clientId: string }, label: OutboxItem['label']) => {
      enqueue(userId, { clientId: body.clientId, householdId, body, label });
      if (isOnline()) void import('./replay').then((m) => m.replayOutbox(api, queryClient, userId)).catch(() => undefined);
    },
    [api, queryClient, userId],
  );
}
