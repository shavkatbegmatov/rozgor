/**
 * What a cell shows, as text: for the grid, for the "Avval: …" hint of a changed cell, and for Ctrl+C.
 * One place, so the three never disagree.
 */
import type { Transaction } from '../../../api/types';
import { dayKey, timeOfDay } from '../../../lib/dates';
import { formatDirected, formatMoney } from '../../../lib/money';
import { accountLabel, categoryLabel, direction, signedAmount } from '../model/arrange';
import type { ColumnId } from '../model/columns';
import { linkKinds, type QueryContext } from '../model/filter';
import { formatDayInput } from '../model/parse';
import { isCrossCurrency } from '../model/rules';
import { amount as tsvAmount, text as tsvText, type TsvCell } from '../model/tsv';
import type { ExpertT } from '../i18n';

export interface FormatContext extends QueryContext {
  t: ExpertT;
  timezone: string;
}

const stamp = (iso: string, tz: string) => `${formatDayInput(dayKey(iso, tz))} ${timeOfDay(iso, tz)}`;

/** The text of a cell ('' for an empty one). `isNew`: a row created in the draft (no stamps yet). */
export function cellText(col: ColumnId, tx: Transaction, ctx: FormatContext, isNew = false): string {
  switch (col) {
    case 'select':
    case 'status':
    case 'mark': // an icon (the marks are in the inspector)
      return '';
    case 'balance': {
      const b = tx.balances.find((x) => x.accountId === tx.accountId) ?? tx.balances[0];
      return b ? formatMoney(b.balanceAfterMinor, b.currency) : '';
    }
    case 'date':
      return formatDayInput(dayKey(tx.occurredAt, ctx.timezone));
    case 'time':
      return timeOfDay(tx.occurredAt, ctx.timezone);
    case 'type':
      return ctx.t(`tx.type.${tx.type}`);
    case 'category':
      return categoryLabel(tx.categoryId, ctx);
    case 'amount':
      return formatDirected(tx.amountMinor, tx.currency, direction(tx, ctx));
    case 'account':
      return accountLabel(tx.accountId, ctx);
    case 'toAccount':
      return accountLabel(tx.toAccountId, ctx);
    case 'toAmount':
      return isCrossCurrency(tx) && tx.toAmountMinor !== null && tx.toCurrency ? formatMoney(tx.toAmountMinor, tx.toCurrency) : '';
    case 'member':
      return ctx.member(tx.memberId)?.displayName ?? '';
    case 'note':
      return tx.note;
    case 'links':
      return linkKinds(tx)
        .map((k) => ctx.t(`expert.link.${k}`))
        .join(', ');
    case 'source':
      return ctx.t(`expert.source.${tx.source}`);
    case 'createdBy':
      return ctx.member(tx.createdBy)?.displayName ?? '';
    case 'createdAt':
      return isNew ? '' : stamp(tx.createdAt, ctx.timezone);
    case 'updatedAt':
      return isNew ? '' : stamp(tx.updatedAt, ctx.timezone);
  }
}

/** Primary account's stated balance formatted as text, or '' if unset. */
export function statedBalanceText(tx: Transaction): string {
  const b = tx.balances.find((x) => x.accountId === tx.accountId) ?? tx.balances[0];
  return b && b.statedBalanceMinor !== null ? formatMoney(b.statedBalanceMinor, b.currency) : '';
}

/** A cell for Ctrl+C: dates as YYYY-MM-DD, amounts as plain signed numbers, the rest as shown. */
export function cellTsv(col: ColumnId, tx: Transaction, ctx: FormatContext, isNew = false): TsvCell {
  switch (col) {
    case 'date':
      return tsvText(dayKey(tx.occurredAt, ctx.timezone));
    case 'amount':
      return tsvAmount(signedAmount(tx, ctx), tx.currency);
    case 'toAmount':
      return isCrossCurrency(tx) && tx.toAmountMinor !== null && tx.toCurrency ? tsvAmount(tx.toAmountMinor, tx.toCurrency) : tsvText('');
    case 'balance': {
      const b = tx.balances.find((x) => x.accountId === tx.accountId) ?? tx.balances[0];
      return b ? tsvAmount(b.balanceAfterMinor, b.currency) : tsvText('');
    }
    default:
      return tsvText(cellText(col, tx, ctx, isNew));
  }
}
