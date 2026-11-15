import { useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { ArrowDownLeft, ArrowLeftRight, ArrowUpRight, ChevronRight, Gift, Hourglass, Sparkles, Target } from 'lucide-react';
import { useConfirmTransaction } from '../../api/debts';
import { ApiError } from '../../api/errors';
import { useAccounts, useCategories, useTransactionPages } from '../../api/ledger';
import type { Account, Goal, Member, MeResponse, Transaction } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { errorKey } from '../../lib/errorMessage';
import { formatDirected, formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { CategoryIcon } from '../../ui/CategoryIcon';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold, useMembers } from '../households/current';
import { useGoals } from '../planning/api';
import { ProgressBar } from '../planning/parts';
import { awaitingMoney, goalLine, walletAmount, walletDirection, walletGoals, walletOf, walletTotals } from './model';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';
const NO_TX: Transaction[] = [];
const NO_ACCOUNTS: Account[] = [];

/** The child's home: their money first, then what waits for them, their goal and their latest entries. */
export function ChildHomeScreen({ me }: { me: MeResponse }) {
  const { t } = useT();
  const { household } = useCurrentHousehold();
  const hid = household.id;
  const accounts = useAccounts(hid);
  const goals = useGoals(hid);
  const recent = useTransactionPages(hid, {}, 8);
  const awaiting = useTransactionPages(hid, { awaitingMe: true }, 20);
  const wallet = walletOf(accounts.data ?? NO_ACCOUNTS, household.myMemberId);
  const totals = walletTotals(wallet);
  const own = new Set(wallet.map((a) => a.id));
  const items = recent.data?.pages[0]?.items ?? NO_TX;
  const myGoals = walletGoals(goals.data ?? [], wallet);

  return (
    <>
      <ScreenHeader title={t('kids.hello', { name: me.user.firstName })} subtitle={household.name} />

      <section aria-label={t('kids.wallet')} className="mb-4 rounded-2xl bg-surface px-5 py-5">
        <p className="text-[15px] text-ink-muted">{t('kids.wallet')}</p>
        {accounts.isPending ? <LoadingState /> : null}
        {accounts.isError ? <ErrorState error={accounts.error} onRetry={() => void accounts.refetch()} /> : null}
        {accounts.isSuccess && wallet.length === 0 ? <p className="mt-1 text-ink-muted">{t('kids.noWallet')}</p> : null}
        <ul className="mt-1 flex flex-col gap-0.5">
          {[...totals].map(([currency, amount]) => (
            <li key={currency} className="text-[36px] leading-tight font-semibold tracking-tight tabular">
              {formatMoney(amount, currency)}
            </li>
          ))}
        </ul>
        {wallet.length > 1 ? (
          <ul className="mt-3 flex flex-col gap-1 border-t border-line pt-3 text-[15px]">
            {wallet.map((a) => (
              <li key={a.id} className="flex justify-between gap-3">
                <span className="truncate text-ink-muted">{a.name}</span>
                <span className="font-medium tabular whitespace-nowrap">{formatMoney(a.balanceMinor, a.currency)}</span>
              </li>
            ))}
          </ul>
        ) : null}
      </section>

      {wallet.length > 0 ? (
        <div className="mb-6 flex flex-col gap-2">
          <div className="grid grid-cols-2 gap-2">
            <BigAction to="/tx/new?type=expense" icon={<ArrowUpRight size={26} aria-hidden="true" />} label={t('kids.spent')} />
            <BigAction to="/tx/new?type=income" icon={<ArrowDownLeft size={26} aria-hidden="true" />} label={t('kids.received')} />
          </div>
          {wallet.length > 1 ? (
            <Link to="/tx/new?type=transfer" className="flex min-h-12 items-center justify-center gap-2 rounded-2xl bg-surface text-[15px] font-medium text-link">
              <ArrowLeftRight size={18} aria-hidden="true" />
              {t('kids.moveOwn')}
            </Link>
          ) : null}
        </div>
      ) : null}

      <PocketMoney items={awaitingMoney(awaiting.data?.pages[0]?.items ?? NO_TX, household.myMemberId)} />

      <GoalsCard goals={myGoals} pending={goals.isPending} canAdd={wallet.length > 0} />

      <Section title={t('kids.latest')}>
        {recent.isPending ? <LoadingState /> : null}
        {recent.isError ? <ErrorState error={recent.error} onRetry={() => void recent.refetch()} /> : null}
        {recent.isSuccess && items.length === 0 ? (
          <Row>
            <span className="text-ink-muted">{t('kids.empty')}</span>
          </Row>
        ) : null}
        {items.map((tx) => (
          <ChildTxRow key={tx.id} tx={tx} own={own} />
        ))}
        {items.length > 0 ? (
          <Link to="/history" className={rowLink}>
            <Row className="text-link">
              <span className="flex-1">{t('home.allHistory')}</span>
              <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
            </Row>
          </Link>
        ) : null}
      </Section>
    </>
  );
}

function BigAction({ to, icon, label }: { to: string; icon: ReactNode; label: string }) {
  return (
    <Link to={to} className="flex min-h-20 flex-col items-center justify-center gap-1 rounded-2xl bg-accent text-[16px] font-semibold text-accent-ink active:brightness-95">
      {icon}
      {label}
    </Link>
  );
}

/** "Jasur sizga 20 000 soʻm choʻntak puli berdi" — Oldim / Olmadim. The source account is not the child's business. */
function PocketMoney({ items }: { items: readonly Transaction[] }) {
  const { t } = useT();
  const { members } = useMembers();
  if (items.length === 0) return null;
  return (
    <Section title={t('kids.waiting')} className="[&>div]:ring-2 [&>div]:ring-accent/40">
      {items.map((tx) => (
        <PocketMoneyItem key={tx.id} tx={tx} giver={members.find((m) => m.id === tx.createdBy)} />
      ))}
    </Section>
  );
}

export function PocketMoneyItem({ tx, giver }: { tx: Transaction; giver: Member | undefined }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const confirm = useConfirmTransaction(household.id);
  const [asking, setAsking] = useState(false);
  const name = giver?.displayName ?? t('kids.someone');
  const amount = formatMoney(tx.toAmountMinor ?? tx.amountMinor, tx.toCurrency ?? tx.currency);
  const decide = (accept: boolean) =>
    void confirm.mutateAsync({ id: tx.id, accept }).then(
      () => {
        haptic(accept ? 'success' : 'warning');
        setAsking(false);
      },
      () => haptic('error'),
    );
  const failure = confirm.error ? t(confirm.error instanceof ApiError && confirm.error.code === 'conflict' ? 'confirm.err.decided' : errorKey(confirm.error)) : null;
  return (
    <div className="flex flex-col gap-3 px-4 py-4 [&+&]:border-t [&+&]:border-line">
      <p className="flex items-start gap-3">
        <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
          <Gift size={20} aria-hidden="true" />
        </span>
        <span className="flex flex-col">
          <span className="text-[16px] font-medium">{t(tx.purpose === 'allowance' ? 'kids.gavePocket' : 'kids.gave', { name, amount })}</span>
          {tx.note ? <span className="text-[14px] text-ink-muted italic">{tx.note}</span> : null}
        </span>
      </p>
      <div className="flex gap-2">
        <Button className="min-h-12 flex-1 text-[16px]" loading={confirm.isPending && confirm.variables?.accept === true} disabled={confirm.isPending} onClick={() => decide(true)}>
          {t('kids.gotIt')}
        </Button>
        <Button variant="secondary" className="min-h-12 flex-1 text-[16px]" disabled={confirm.isPending} onClick={() => setAsking(true)}>
          {t('kids.notGot')}
        </Button>
      </div>
      {failure && !asking ? (
        <p role="alert" className="text-[14px] text-danger">
          {failure}
        </p>
      ) : null}
      <ConfirmDialog
        open={asking}
        title={t('kids.notGotTitle')}
        body={t('kids.notGotBody', { name })}
        confirmLabel={t('kids.notGot')}
        cancelLabel={t('common.back')}
        loading={confirm.isPending}
        error={asking ? failure : null}
        onCancel={() => setAsking(false)}
        onConfirm={() => decide(false)}
      />
    </div>
  );
}

/** The child's goal(s): progress and how much is left, or an invitation to set one. */
function GoalsCard({ goals, pending, canAdd }: { goals: readonly Goal[]; pending: boolean; canAdd: boolean }) {
  const { t } = useT();
  if (pending) return null;
  if (goals.length === 0) {
    return canAdd ? (
      <Link to="/goal/new" className="mb-6 flex min-h-16 items-center gap-3 rounded-2xl bg-surface px-4 py-3">
        <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-accent-soft text-accent">
          <Target size={20} aria-hidden="true" />
        </span>
        <span className="flex flex-1 flex-col">
          <span className="font-medium">{t('kids.goal.noneTitle')}</span>
          <span className="text-[14px] text-ink-muted">{t('kids.goal.noneBody')}</span>
        </span>
        <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
      </Link>
    ) : null;
  }
  return (
    <Section title={t('kids.nav.goal')}>
      {goals.map((g) => (
        <Link key={g.id} to="/goal" className={rowLink}>
          <GoalProgress goal={g} />
        </Link>
      ))}
    </Section>
  );
}

/** "Velosiped: 120 000 / 900 000 soʻm — yana 780 000 soʻm" with a bar. */
export function GoalProgress({ goal }: { goal: Goal }) {
  const { t } = useT();
  const line = goalLine(goal);
  return (
    <div className="flex flex-col gap-2 px-4 py-3.5">
      <p className="flex items-center gap-2">
        <CategoryIcon icon={goal.icon} size={20} className="shrink-0 text-accent" />
        <span className="min-w-0 flex-1 text-[15px] tabular">
          {line.achieved
            ? t('kids.goal.reached', { title: goal.title, target: line.target })
            : t('kids.goal.progress', { title: goal.title, saved: line.saved, target: line.target, left: line.left })}
        </span>
        {line.achieved ? <Sparkles size={18} className="shrink-0 text-accent" aria-hidden="true" /> : null}
      </p>
      <ProgressBar width={line.percent} tone="ok" thick />
    </div>
  );
}

/** One entry of the child's own wallet; entries made by someone else say who made them. */
export function ChildTxRow({ tx, own }: { tx: Transaction; own: ReadonlySet<number> }) {
  const { t } = useT();
  const { household, timezone } = useCurrentHousehold();
  const categories = useCategories(household.id);
  const { members } = useMembers();
  const direction = walletDirection(tx, own);
  const money = walletAmount(tx, own);
  const category = categories.data?.find((c) => c.id === tx.categoryId);
  const author = tx.createdBy !== household.myMemberId ? members.find((m) => m.id === tx.createdBy) : undefined;
  const title = category?.name ?? (tx.type === 'transfer' ? t(direction === 'none' ? 'kids.tx.between' : direction === 'in' ? 'kids.tx.moneyIn' : 'kids.tx.moneyOut') : t(`tx.type.${tx.type}`));
  const meta = [
    formatDay(t, dayKey(tx.occurredAt, timezone), dayKey(new Date(), timezone)),
    author ? t('kids.tx.by', { name: author.displayName }) : tx.createdBy !== household.myMemberId && members.length > 0 ? t('kids.tx.byOther') : null,
  ].filter(Boolean);
  return (
    <Link to={`/tx/${tx.id}`} className={rowLink}>
      <Row>
        <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
          {category ? <CategoryIcon icon={category.icon} size={20} /> : <ArrowLeftRight size={18} aria-hidden="true" />}
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate">{title}</span>
          <span className="truncate text-[13px] text-ink-muted">{meta.join(' · ')}</span>
          {tx.note ? <span className="truncate text-[13px] text-ink-muted italic">{tx.note}</span> : null}
        </span>
        <span className="flex shrink-0 flex-col items-end">
          <span className={`font-medium tabular whitespace-nowrap ${direction === 'in' ? 'text-accent' : ''}`}>{formatDirected(money.amountMinor, money.currency, direction)}</span>
          {tx.confirmStatus === 'pending' ? (
            <span className="flex items-center gap-1 text-[12px] text-ink-muted">
              <Hourglass size={12} aria-hidden="true" />
              {t('kids.tx.pending')}
            </span>
          ) : null}
        </span>
      </Row>
    </Link>
  );
}

/** Everything in the child's wallet, newest first. */
export function ChildHistoryScreen() {
  const { t } = useT();
  const { household } = useCurrentHousehold();
  const accounts = useAccounts(household.id);
  const pages = useTransactionPages(household.id, {});
  const own = new Set(walletOf(accounts.data ?? NO_ACCOUNTS, household.myMemberId).map((a) => a.id));
  const items = pages.data?.pages.flatMap((p) => p.items) ?? NO_TX;
  return (
    <>
      <ScreenHeader title={t('nav.history')} />
      {pages.isPending ? <LoadingState /> : null}
      {pages.isError ? <ErrorState error={pages.error} onRetry={() => void pages.refetch()} /> : null}
      {pages.isSuccess && items.length === 0 ? <p className="px-1 text-ink-muted">{t('kids.empty')}</p> : null}
      {items.length > 0 ? (
        <Section>
          {items.map((tx) => (
            <ChildTxRow key={tx.id} tx={tx} own={own} />
          ))}
        </Section>
      ) : null}
      {pages.hasNextPage ? (
        <Button variant="secondary" block loading={pages.isFetchingNextPage} onClick={() => void pages.fetchNextPage()}>
          {t('kids.more')}
        </Button>
      ) : null}
    </>
  );
}
