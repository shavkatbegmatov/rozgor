import { useState } from 'react';
import { Link } from 'react-router';
import { Check, FastForward, Gift, Info, Plus, SkipForward } from 'lucide-react';
import { ApiError } from '../../api/errors';
import type { PocketMoneyRule } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { daysBetween } from '../utilities/due';
import { dueLabel } from '../utilities/dueLabel';
import { describeSchedule } from '../utilities/scheduleText';
import { usePayPocket, usePocketRules, useSkipPocket } from './api';
import { pocketErrorKey } from './errors';
import { usePocketT, type PocketKey, type PocketT } from './i18n';
import { pocketNextAfter, pocketSchedule, pocketState, sortPocketRules, type PocketState } from './model';

const rowLink = 'block w-full text-left hover:bg-surface-muted active:bg-surface-muted';

/**
 * What the last "Oʻtkazish" / "Faqat oxirgisini" / "Oʻtkazib yuborish" did: paid, paid the latest date
 * and skipped `count` earlier ones, found paid already, skipped, or refused (409).
 */
type Done = { name: string; kind: 'paid' | 'latest' | 'already' | 'skipped' | 'conflict'; amount: string; next: string; count?: number };

const DONE_TEXT: Record<Done['kind'], PocketKey> = {
  paid: 'pocket.donePaid',
  latest: 'pocket.doneLatest',
  already: 'pocket.doneAlready',
  skipped: 'pocket.doneSkipped',
  conflict: 'pocket.doneConflict',
};

/** A rule behind by several periods: the latest due date to pay, the earlier ones skipped with it. */
type Latest = { rule: PocketMoneyRule; dueOn: string; earlier: number };

const STATE_TONE: Record<PocketState, string> = {
  due: 'text-link font-medium',
  upcoming: 'text-ink-muted',
  no_child: 'text-danger',
  paused: 'text-ink-muted',
  ended: 'text-ink-muted',
  archived: 'text-ink-muted',
};

/** The child the rule pays (the wallet's owner), or a hint that the wallet is not a child's any more. */
function childName(t: PocketT, rule: PocketMoneyRule, lookups: Pick<Lookups, 'member'>): string {
  return rule.childMemberId === null ? t('pocket.noChild') : (lookups.member(rule.childMemberId)?.displayName ?? '…');
}

function stateText(t: PocketT, rule: PocketMoneyRule, state: PocketState, today: string): string {
  switch (state) {
    case 'paused':
      return t('pocket.paused');
    case 'ended':
      return t('pocket.ended');
    case 'archived':
      return t('pocket.archived');
    case 'no_child':
      return t('pocket.noChild');
    default:
      return dueLabel(t, daysBetween(today, rule.nextDueOn), rule.nextDueOn, today);
  }
}

/**
 * Pocket money: each rule (who, how much, from where, when), what is due now with one tap
 * "Oʻtkazish" or "Oʻtkazib yuborish" (always for the date on screen), and the way to set one up.
 * A rule left alone for several periods says how many are open and offers "Faqat oxirgisini": pay
 * the latest, skip the earlier ones (after a confirmation). Owner and adult manage; proxy and viewer
 * only read.
 */
export function PocketScreen() {
  const { t } = usePocketT();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const rules = usePocketRules(household.id);
  const lookups = useLookups();
  const manage = current.can('utilities.manage');
  const pay = usePayPocket(household.id);
  const skip = useSkipPocket(household.id);
  const [done, setDone] = useState<Done | null>(null);
  // The rule and due date shown when "Oʻtkazib yuborish" was tapped: the one that is skipped.
  const [skipping, setSkipping] = useState<{ rule: PocketMoneyRule; dueOn: string } | null>(null);
  const [latest, setLatest] = useState<Latest | null>(null);
  const today = dayKey(new Date(), timezone);

  const header = (
    <ScreenHeader
      title={t('pocket.title')}
      back
      actions={
        manage ? (
          <Link to="/pocket-money/new" className={buttonClass('ghost', false, '-mr-2 px-3')} aria-label={t('pocket.addLabel')}>
            <Plus size={20} aria-hidden="true" />
            <span>{t('pocket.add')}</span>
          </Link>
        ) : null
      }
    />
  );
  if (rules.isError && !rules.data) {
    return (
      <>
        {header}
        <ErrorState error={rules.error} onRetry={() => void rules.refetch()} />
      </>
    );
  }
  if (rules.isPending || lookups.isPending) {
    return (
      <>
        {header}
        <LoadingState />
      </>
    );
  }
  const sorted = sortPocketRules(rules.data, today);
  const active = sorted.filter((r) => !r.archived);
  const archived = sorted.filter((r) => r.archived);
  const busy = pay.isPending || skip.isPending;
  // The skip and "Faqat oxirgisini" dialogs show their own error while they are open.
  const actionError = (latest ? null : pay.error) ?? (skipping ? null : skip.error);
  const amountOf = (r: PocketMoneyRule) => formatMoney(r.amountMinor, r.currency);

  const onPay = (rule: PocketMoneyRule) => {
    if (busy) return;
    const dueOn = rule.nextDueOn;
    const name = childName(t, rule, lookups);
    setDone(null);
    void pay.mutateAsync({ id: rule.id, dueOn }).then(
      ({ payment, alreadyPaid }) => {
        haptic(alreadyPaid ? 'warning' : 'success');
        setDone({ name, kind: alreadyPaid ? 'already' : 'paid', amount: formatMoney(payment.transaction.amountMinor, payment.transaction.currency), next: payment.rule.nextDueOn });
      },
      (error: unknown) => {
        haptic('error');
        // 409: this date was skipped or the rule changed meanwhile; nothing was written.
        if (error instanceof ApiError && error.code === 'conflict' && error.details?.reason === 'moved') setDone({ name, kind: 'conflict', amount: '', next: '' });
      },
    );
  };

  const row = (r: PocketMoneyRule) => {
    const state = pocketState(r, today);
    const name = childName(t, r, lookups);
    const route = t('pocket.route', { from: lookups.account(r.accountId)?.name ?? '…', to: lookups.account(r.toAccountId)?.name ?? '…' });
    // Behind by several periods: the latest due date up to today ("Faqat oxirgisini").
    const latestDue = state === 'due' && r.dueCount > 1 ? r.latestDueOn : null;
    const body = (
      <Row>
        <span className={`inline-flex size-10 shrink-0 items-center justify-center rounded-full ${state === 'due' ? 'bg-accent-soft text-accent' : 'bg-surface-muted text-ink-muted'}`}>
          <Gift size={18} aria-hidden="true" />
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className={`truncate font-medium ${r.childMemberId === null ? 'text-danger' : ''}`}>{name}</span>
          <span className="truncate text-[13px] text-ink-muted">
            {describeSchedule(t, pocketSchedule(r))}
            {r.endsOn ? ` · ${t('pocket.until', { date: formatDay(t, r.endsOn, today) })}` : ''}
          </span>
          <span className="truncate text-[13px] text-ink-muted">{route}</span>
          <span className={`text-[13px] ${STATE_TONE[state]}`}>{stateText(t, r, state, today)}</span>
          {latestDue ? <span className="text-[13px] text-ink-muted">{t('pocket.behind', { count: r.dueCount, date: formatDay(t, latestDue, today) })}</span> : null}
        </span>
        <span className="shrink-0 text-right font-medium tabular whitespace-nowrap">{amountOf(r)}</span>
      </Row>
    );
    return (
      <div key={r.id} className="relative [&+&]:border-t [&+&]:border-line">
        {manage ? (
          <Link to={`/pocket-money/${r.id}`} className={rowLink} aria-label={t('pocket.openLabel', { name })}>
            {body}
          </Link>
        ) : (
          body
        )}
        {manage && state === 'due' ? (
          <div className="flex flex-wrap gap-2 px-4 pb-3 pl-[4.25rem]">
            <Button className="min-h-10" icon={<Check size={18} aria-hidden="true" />} disabled={busy} loading={pay.isPending && pay.variables?.id === r.id} onClick={() => onPay(r)} aria-label={t('pocket.payLabel', { name })}>
              {t('pocket.pay')}
            </Button>
            <Button variant="secondary" className="min-h-10" icon={<SkipForward size={18} aria-hidden="true" />} disabled={busy} onClick={() => setSkipping({ rule: r, dueOn: r.nextDueOn })} aria-label={t('pocket.skipLabel', { name })}>
              {t('pocket.skip')}
            </Button>
            {latestDue ? (
              <Button
                variant="secondary"
                className="min-h-10"
                icon={<FastForward size={18} aria-hidden="true" />}
                disabled={busy}
                onClick={() => {
                  pay.reset();
                  setLatest({ rule: r, dueOn: latestDue, earlier: r.dueCount - 1 });
                }}
                aria-label={t('pocket.payLatestLabel', { name })}
              >
                {t('pocket.payLatest')}
              </Button>
            ) : null}
          </div>
        ) : null}
      </div>
    );
  };

  return (
    <>
      {header}
      {done ? (
        <p role="status" className="mb-4 flex gap-2 rounded-2xl bg-surface px-4 py-3 text-[14px] ring-2 ring-accent/30">
          {done.kind === 'conflict' ? (
            <Info size={18} className="mt-0.5 shrink-0 text-ink-muted" aria-hidden="true" />
          ) : (
            <Check size={18} className="mt-0.5 shrink-0 text-accent" aria-hidden="true" />
          )}
          <span>{t(DONE_TEXT[done.kind], { name: done.name, amount: done.amount, count: done.count ?? 0, date: done.next ? formatDay(t, done.next, today) : '' })}</span>
        </p>
      ) : null}
      {actionError && !(actionError instanceof ApiError && actionError.code === 'conflict' && actionError.details?.reason === 'moved') ? (
        <p role="alert" className="mb-4 rounded-2xl bg-surface px-4 py-3 text-[14px] text-danger">
          {t(pocketErrorKey(actionError))}
        </p>
      ) : null}

      {active.length === 0 ? (
        <div className="mb-6 flex flex-col gap-3 rounded-2xl bg-surface px-4 py-5">
          <p className="font-medium">{t('pocket.empty.title')}</p>
          <p className="text-[14px] text-ink-muted">{t(manage ? 'pocket.empty.body' : 'pocket.empty.readOnly')}</p>
          {manage ? (
            <Link to="/pocket-money/new" className={buttonClass('primary')}>
              <Plus size={18} aria-hidden="true" />
              {t('pocket.addLabel')}
            </Link>
          ) : null}
        </div>
      ) : (
        <Section footer={manage ? t('pocket.intro') : t('pocket.readOnly')}>{active.map(row)}</Section>
      )}

      {archived.length > 0 ? <Section title={t('pocket.archived')}>{archived.map(row)}</Section> : null}

      {skipping ? (
        <ConfirmDialog
          open
          title={t('pocket.skipTitle', { date: formatDay(t, skipping.dueOn, today) })}
          body={t('pocket.skipBody', { date: formatDay(t, pocketNextAfter({ ...skipping.rule, nextDueOn: skipping.dueOn }), today) })}
          confirmLabel={t('pocket.skip')}
          loading={skip.isPending}
          error={skip.error ? t(pocketErrorKey(skip.error)) : null}
          onCancel={() => setSkipping(null)}
          onConfirm={() => {
            const { rule, dueOn } = skipping;
            void skip.mutateAsync({ id: rule.id, dueOn }).then(
              (saved) => {
                haptic('success');
                setSkipping(null);
                setDone({ name: childName(t, rule, lookups), kind: 'skipped', amount: '', next: saved.nextDueOn });
              },
              () => haptic('error'),
            );
          }}
        />
      ) : null}

      {latest ? (
        <ConfirmDialog
          open
          title={t('pocket.latestTitle', { date: formatDay(t, latest.dueOn, today) })}
          body={t('pocket.latestBody', { count: latest.earlier, from: formatDay(t, latest.rule.nextDueOn, today), amount: amountOf(latest.rule), date: formatDay(t, latest.dueOn, today) })}
          confirmLabel={t('pocket.pay')}
          loading={pay.isPending}
          error={pay.error ? t(pocketErrorKey(pay.error)) : null}
          onCancel={() => {
            setLatest(null);
            pay.reset();
          }}
          onConfirm={() => {
            const { rule, dueOn } = latest;
            const name = childName(t, rule, lookups);
            setDone(null);
            void pay.mutateAsync({ id: rule.id, dueOn, skipEarlier: true }).then(
              ({ payment, alreadyPaid }) => {
                haptic(alreadyPaid ? 'warning' : 'success');
                setLatest(null);
                const amount = formatMoney(payment.transaction.amountMinor, payment.transaction.currency);
                setDone({ name, kind: alreadyPaid ? 'already' : 'latest', amount, next: payment.rule.nextDueOn, count: payment.skipped });
              },
              () => haptic('error'),
            );
          }}
        />
      ) : null}
    </>
  );
}
