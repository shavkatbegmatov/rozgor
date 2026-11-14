import { Link } from 'react-router';
import { ArrowLeftRight, Scale } from 'lucide-react';
import type { Transaction } from '../../api/types';
import { useT } from '../../i18n/context';
import { formatDirected } from '../../lib/money';
import { timeOfDay } from '../../lib/dates';
import { IconBadge } from '../../ui/CategoryIcon';
import { transactionTitle, type Lookups } from './lookups';

const rowLink =
  'relative flex min-h-16 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted active:bg-surface-muted ' +
  "[&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']";

/** Amount with an explicit sign: "−" spent, "+" received; transfers unsigned. Colour is secondary. */
export function TransactionAmount({ tx }: { tx: Transaction }) {
  const { t } = useT();
  if (tx.type === 'transfer') {
    return (
      <span className="flex flex-col items-end">
        <span className="font-medium tabular whitespace-nowrap">{formatDirected(tx.amountMinor, tx.currency, 'none')}</span>
        {tx.toCurrency && tx.toCurrency !== tx.currency && tx.toAmountMinor !== null ? (
          <span className="text-[13px] text-ink-muted tabular whitespace-nowrap">
            {t('tx.arrived', { amount: formatDirected(tx.toAmountMinor, tx.toCurrency, 'none') })}
          </span>
        ) : null}
      </span>
    );
  }
  const direction = tx.type === 'expense' ? 'out' : tx.type === 'income' ? 'in' : tx.amountMinor < 0 ? 'out' : 'in';
  return (
    <span className={`font-medium tabular whitespace-nowrap ${direction === 'in' ? 'text-accent' : 'text-ink'}`}>
      {formatDirected(tx.amountMinor, tx.currency, direction)}
    </span>
  );
}

/** One history line. Opening/adjustment rows are visibly different (scale icon, muted badge). */
export function TransactionRow({ tx, lookups, timezone }: { tx: Transaction; lookups: Lookups; timezone: string }) {
  const { t } = useT();
  const account = lookups.account(tx.accountId);
  const toAccount = lookups.account(tx.toAccountId);
  const member = lookups.member(tx.memberId);
  const balanceEntry = tx.type === 'opening' || tx.type === 'adjustment';
  const title = transactionTitle(tx, lookups, t);

  const where =
    tx.type === 'transfer'
      ? `${account?.name ?? '…'} → ${toAccount?.name ?? '…'}`
      : (account?.name ?? '');
  const meta = [where, lookups.members.length > 1 && member ? member.displayName : null, timeOfDay(tx.occurredAt, timezone)]
    .filter(Boolean)
    .join(' · ');

  return (
    <Link to={`/tx/${tx.id}`} className={rowLink}>
      {tx.type === 'transfer' ? (
        <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
          <ArrowLeftRight size={20} aria-hidden="true" />
        </span>
      ) : balanceEntry ? (
        <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full border border-dashed border-line text-ink-muted">
          <Scale size={20} aria-hidden="true" />
        </span>
      ) : (
        <IconBadge icon={lookups.category(tx.categoryId)?.icon} tone={tx.type === 'income' ? 'accent' : 'muted'} />
      )}
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5">
          <span className="truncate">{title}</span>
          {balanceEntry ? (
            <span className="shrink-0 rounded-md bg-surface-muted px-1.5 py-0.5 text-[11px] font-medium text-ink-muted">
              {t('tx.systemBadge')}
            </span>
          ) : null}
        </span>
        <span className="block truncate text-[13px] text-ink-muted">{meta}</span>
        {tx.note ? <span className="block truncate text-[13px] text-ink-muted italic">{tx.note}</span> : null}
      </span>
      <TransactionAmount tx={tx} />
    </Link>
  );
}
