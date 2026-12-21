import { Link } from 'react-router';
import { ArrowLeftRight, CircleAlert, CircleCheck, CircleX, Equal, HandCoins, Hourglass, Lock, Scale, TriangleAlert } from 'lucide-react';
import type { Transaction, TransactionAccountBalance, TransactionBalanceStatus } from '../../api/types';
import { useT } from '../../i18n/context';
import { formatDirected, formatMoney } from '../../lib/money';
import { MASKED_AMOUNT } from '../../lib/privacy';
import { dayKey, timeOfDay } from '../../lib/dates';
import { formatDay } from '../../lib/dateLabels';
import { IconBadge } from '../../ui/CategoryIcon';
import { debtPartyName, sealedForMe, transactionTitle, txDirection, type Lookups } from './lookups';

const rowLink =
  'relative flex min-h-16 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted active:bg-surface-muted ' +
  "[&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']";

const badge = 'inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium';

/**
 * Amount with an explicit sign: "−" spent or paid out, "+" received; transfers unsigned. Colour is
 * secondary. A transfer's linked fee is shown under it.
 */
export function TransactionAmount({
  tx,
  lookups,
  fee,
  masked = false,
}: {
  tx: Transaction;
  lookups: Pick<Lookups, 'category'>;
  fee?: Transaction;
  masked?: boolean;
}) {
  const { t } = useT();
  if (masked) {
    return <span className="font-medium text-ink-muted tabular whitespace-nowrap">{MASKED_AMOUNT}</span>;
  }
  if (tx.type === 'transfer') {
    return (
      <span className="flex flex-col items-end">
        <span className="font-medium tabular whitespace-nowrap">{formatDirected(tx.amountMinor, tx.currency, 'none')}</span>
        {tx.toCurrency && tx.toCurrency !== tx.currency && tx.toAmountMinor !== null ? (
          <span className="text-[13px] text-ink-muted tabular whitespace-nowrap">
            {t('tx.arrived', { amount: formatDirected(tx.toAmountMinor, tx.toCurrency, 'none') })}
          </span>
        ) : null}
        {fee ? (
          <span className="text-[13px] text-ink-muted tabular whitespace-nowrap">
            {t('tx.feeOf', { amount: formatDirected(fee.amountMinor, fee.currency, 'out') })}
          </span>
        ) : null}
      </span>
    );
  }
  const direction = txDirection(tx, lookups);
  return (
    <span className={`font-medium tabular whitespace-nowrap ${direction === 'in' ? 'text-accent' : 'text-ink'}`}>
      {formatDirected(tx.amountMinor, tx.currency, direction)}
    </span>
  );
}

/**
 * A secret expense: the author sees "sirli · 25-dekabrgacha" next to the real category; everyone
 * else sees "Sirli xarajat" as the title (no badge needed).
 */
export function SecretBadge({ tx, timezone }: { tx: Transaction; timezone: string }) {
  const { t } = useT();
  if (!tx.secret || tx.secretUntil === null) return null;
  return (
    <span className={`${badge} bg-surface-muted text-ink-muted`}>
      <Lock size={12} aria-hidden="true" />
      {t('secret.badgeUntil', { date: formatDay(t, tx.secretUntil, dayKey(new Date(), timezone)) })}
    </span>
  );
}

/** "Tasdiq kutilmoqda" / "Rad etildi": text, not colour alone. */
export function ConfirmBadge({ status }: { status: Transaction['confirmStatus'] }) {
  const { t } = useT();
  if (status === 'pending') {
    return (
      <span className={`${badge} bg-surface-muted text-ink-muted`}>
        <Hourglass size={12} aria-hidden="true" />
        {t('tx.badge.pending')}
      </span>
    );
  }
  if (status === 'rejected') {
    return (
      <span className={`${badge} border border-danger/40 text-danger`}>
        <CircleX size={12} aria-hidden="true" />
        {t('tx.badge.rejected')}
      </span>
    );
  }
  return null;
}

function TxIcon({ tx, lookups }: { tx: Transaction; lookups: Lookups }) {
  const round = 'inline-flex size-10 shrink-0 items-center justify-center rounded-full';
  if (tx.type === 'transfer') {
    return (
      <span className={`${round} bg-surface-muted text-ink-muted`}>
        <ArrowLeftRight size={20} aria-hidden="true" />
      </span>
    );
  }
  if (tx.type === 'debt_opening') {
    return (
      <span className={`${round} border border-dashed border-line text-ink-muted`}>
        <HandCoins size={20} aria-hidden="true" />
      </span>
    );
  }
  if (tx.type === 'opening' || tx.type === 'adjustment') {
    return (
      <span className={`${round} border border-dashed border-line text-ink-muted`}>
        <Scale size={20} aria-hidden="true" />
      </span>
    );
  }
  if (tx.type === 'debt_out' || tx.type === 'debt_in') {
    return (
      <span className={`${round} ${tx.type === 'debt_in' ? 'bg-accent-soft text-accent' : 'bg-surface-muted text-ink-muted'}`}>
        <HandCoins size={20} aria-hidden="true" />
      </span>
    );
  }
  if (sealedForMe(tx)) return <IconBadge icon="lock" tone="muted" />;
  return <IconBadge icon={lookups.category(tx.categoryId)?.icon} tone={txDirection(tx, lookups) === 'in' ? 'accent' : 'auto'} />;
}

function RowBalance({ bal, negative, masked = false }: { bal: TransactionAccountBalance; negative: boolean; masked?: boolean }) {
  const { t } = useT();
  if (masked) {
    return <span className="text-[12px] text-ink-muted tabular whitespace-nowrap">{MASKED_AMOUNT}</span>;
  }
  const amount = formatMoney(bal.balanceAfterMinor, bal.currency);
  const status: TransactionBalanceStatus = bal.status;
  const tone = negative
    ? 'font-medium text-danger'
    : status === 'verified' || status === 'matched'
      ? 'text-accent'
      : status === 'mismatch'
        ? 'text-warning'
        : status === 'broken'
          ? 'text-danger'
          : 'text-ink-muted';
  const Icon = negative
    ? TriangleAlert
    : status === 'verified'
      ? CircleCheck
      : status === 'matched'
        ? Equal
        : status === 'mismatch'
          ? CircleAlert
          : status === 'broken'
            ? TriangleAlert
            : null;
  return (
    <span className={`inline-flex items-center gap-1 text-[12px] whitespace-nowrap tabular ${tone}`}>
      {Icon ? <Icon size={12} aria-hidden="true" /> : null}
      <span aria-hidden="true">{amount}</span>
      <span className="sr-only">
        {negative ? `${t('tx.bal.negative')} · ` : ''}
        {t('tx.bal.after', { amount })} · {t(`tx.bal.${status}`)}
      </span>
    </span>
  );
}

/**
 * One history line. Balance entries, debt movements and unconfirmed transactions are marked in words.
 * `detail`: an extra line from the caller (e.g. the month a utility payment is for).
 */
export function TransactionRow({
  tx,
  lookups,
  timezone,
  fee,
  detail,
  accountId,
  masked = false,
}: {
  tx: Transaction;
  lookups: Lookups;
  timezone: string;
  fee?: Transaction;
  detail?: string;
  accountId?: number;
  masked?: boolean;
}) {
  const { t } = useT();
  const account = lookups.account(tx.accountId);
  const toAccount = lookups.account(tx.toAccountId);
  const member = lookups.member(tx.memberId);
  const debt = lookups.debt(tx.debtId);
  const balanceEntry = tx.type === 'opening' || tx.type === 'adjustment';
  const debtMovement = tx.type === 'debt_out' || tx.type === 'debt_in' || tx.type === 'debt_charge' || tx.type === 'debt_opening';
  const internalLoan = !debtMovement && tx.debtId !== null;
  const title = transactionTitle(tx, lookups, t);
  const bal = (accountId !== undefined ? tx.balances.find((b) => b.accountId === accountId) : undefined) ?? tx.balances[0];

  const where =
    tx.type === 'transfer'
      ? `${account?.name ?? '…'} → ${toAccount?.name ?? '…'}`
      : debtMovement
        ? [debtPartyName(debt, lookups), account?.name].filter(Boolean).join(' · ')
        : (account?.name ?? '');
  const purpose = tx.purpose ? t(`purpose.${tx.purpose}`) : null;
  const meta = [where, purpose, lookups.members.length > 1 && member ? member.displayName : null, timeOfDay(tx.occurredAt, timezone)]
    .filter(Boolean)
    .join(' · ');

  return (
    <Link to={`/tx/${tx.id}`} className={rowLink}>
      <TxIcon tx={tx} lookups={lookups} />
      <span className="min-w-0 flex-1">
        <span className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
          <span className="min-w-0 truncate">{title}</span>
          {balanceEntry ? <span className={`${badge} bg-surface-muted text-ink-muted`}>{t('tx.systemBadge')}</span> : null}
          {tx.type === 'debt_opening' ? <span className={`${badge} bg-surface-muted text-ink-muted`}>{t('tx.badge.noAccount')}</span> : null}
          {internalLoan ? <span className={`${badge} bg-surface-muted text-ink-muted`}>{t('tx.badge.loan')}</span> : null}
          {tx.relatedId !== null ? <span className={`${badge} bg-surface-muted text-ink-muted`}>{t(tx.type === 'income' ? 'tx.badge.cashback' : 'tx.badge.fee')}</span> : null}
          <SecretBadge tx={tx} timezone={timezone} />
          <ConfirmBadge status={tx.confirmStatus} />
        </span>
        {detail ? <span className="block truncate text-[13px] text-ink">{detail}</span> : null}
        <span className="block truncate text-[13px] text-ink-muted">{meta}</span>
        {tx.note ? <span className="block truncate text-[13px] text-ink-muted italic">{tx.note}</span> : null}
      </span>
      <span className="flex shrink-0 flex-col items-end">
        <TransactionAmount tx={tx} lookups={lookups} fee={fee} masked={masked} />
        {bal ? <RowBalance bal={bal} negative={bal.balanceAfterMinor < 0 && !lookups.account(bal.accountId)?.allowNegative} masked={masked} /> : null}
      </span>
    </Link>
  );
}
