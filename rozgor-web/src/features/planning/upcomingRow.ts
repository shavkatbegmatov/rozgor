/**
 * What Home's «Yaqin toʻlovlar» card and the screen (UpcomingScreen.tsx) say alike about one row: where it
 * is paid, its icon and what it comes to. Kept tiny — the card ships in the initial bundle; the
 * screen's own model (upcomingModel.ts) stays in its lazy chunk.
 */
import { Gift, HandCoins, Receipt, Repeat, UsersRound, type LucideIcon } from 'lucide-react';
import type { UpcomingPayment } from '../../api/types';
import { formatDirected, formatMoney, toMinor } from '../../lib/money';

/** Nothing is paid from this list: each row opens the screen where its kind is paid. */
export function upcomingHref(item: Pick<UpcomingPayment, 'kind' | 'id' | 'circleId'>): string {
  switch (item.kind) {
    case 'recurring':
      return '/recurring';
    case 'utility':
      return `/utilities/services/${item.id}`;
    case 'debt':
      return `/debts/${item.id}`;
    case 'pocket':
      return '/pocket-money';
    case 'gap':
      return `/circles/${item.circleId}/gaps/${item.id}`;
  }
}

/** The icons of the kinds, as their own screens show them (a gap — the family circle's people). */
export const UPCOMING_ICON: Record<UpcomingPayment['kind'], LucideIcon> = {
  recurring: Repeat,
  utility: Receipt,
  debt: HandCoins,
  pocket: Gift,
  gap: UsersRound,
};

/**
 * What the row comes to: one due's amount × the dues it stands for (an overdue row may stand for
 * several) — the figure the per-currency totals add up. Null: the amount is not known.
 */
export function rowTotalMinor(item: Pick<UpcomingPayment, 'amountMinor' | 'count'>): bigint | null {
  const each = item.amountMinor === null ? null : toMinor(item.amountMinor);
  return each === null ? null : each * BigInt(item.count);
}

/**
 * The row's amount as shown: what it comes to, incoming money with a plus, outgoing and pocket money
 * plain (this is a list of what to pay). Null: unknown — the caller says so in words.
 */
export function rowAmount(item: Pick<UpcomingPayment, 'amountMinor' | 'count' | 'direction' | 'currency'>): string | null {
  const total = rowTotalMinor(item);
  if (total === null) return null;
  return item.direction === 'in' ? formatDirected(total, item.currency, 'in') : formatMoney(total, item.currency);
}
