import { useRef, useState } from 'react';
import { Link, useParams } from 'react-router';
import { ArrowDown, ArrowUp, ChevronDown, ChevronRight, CircleCheck, Clock, ListOrdered, Lock, LockOpen, PartyPopper, Wallet } from 'lucide-react';
import type { Circle, GapDetail, GapPayment, GapRound } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { useIdempotencyKey } from '../../lib/idempotency';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog, Sheet } from '../../ui/Sheet';
import { CheckRow } from '../transactions/formParts';
import { useCurrentHousehold } from '../households/current';
import { useCircle, useCreateGapPayment, useGap, useUpdateGap } from './api';
import { NoCircleAccess } from './CirclesScreen';
import { circleErrorKey } from './errors';
import { canClose, canManageGap, canMove, dayOf, focusRound, moveInQueue, movable, queueOf, queuePatch } from './gapModel';
import { useCt, type CT } from './i18n';
import { canUseCircles, isId, labelOf } from './model';
import { ArchivedBanner, EntryConfirm, GapAccountField, NotFoundScreen } from './parts';

/**
 * A gap (navbatli jamgʻarma): the round being collected now with who has paid, "Toʻladim" for my
 * households, confirm / reject for the payments to mine, the history of every round and, for the
 * household that opened it or the circle admin, the queue of the rounds still to come and closing.
 * Rounds, their states and every permission come from the server (contract: GapDetail).
 */
export function GapScreen() {
  const { t } = useCt();
  const { circleId, gapId } = useParams();
  const cid = Number(circleId);
  const gid = Number(gapId);
  const current = useCurrentHousehold();
  const allowed = canUseCircles(current.me.households);
  const valid = isId(cid) && isId(gid);
  const circle = useCircle(allowed && valid ? cid : 0);
  const gap = useGap(cid, allowed && valid ? gid : 0);
  if (!allowed) return <NoCircleAccess title={t('gap.title')} />;
  if (!valid) return <NotFoundScreen title={t('gap.title')} />;
  if (circle.isPending || gap.isPending) return <LoadingState />;
  if (circle.isError || gap.isError) {
    return (
      <>
        <ScreenHeader title={t('gap.title')} back />
        <ErrorState error={circle.error ?? gap.error} onRetry={() => void (circle.isError ? circle.refetch() : gap.refetch())} />
      </>
    );
  }
  return <GapView circle={circle.data} gap={gap.data} />;
}

const STATE_TONE: Record<GapRound['state'], string> = {
  paid: 'bg-accent-soft text-accent',
  current: 'bg-surface-muted text-ink',
  overdue: 'bg-danger/10 text-danger',
  upcoming: 'bg-surface-muted text-ink-muted',
};

function StateBadge({ t, state }: { t: CT; state: GapRound['state'] }) {
  return <span className={`inline-flex shrink-0 rounded-full px-2 py-0.5 text-[12px] font-medium ${STATE_TONE[state]}`}>{t(`gap.state.${state}`)}</span>;
}

function MineBadge({ children }: { children: string }) {
  return <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[12px] font-medium text-ink-muted">{children}</span>;
}

function GapView({ circle, gap }: { circle: Circle; gap: GapDetail }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const { timezone, household } = useCurrentHousehold();
  const update = useUpdateGap(circle.id, gap.id);
  const today = dayKey(new Date(), timezone);
  const money = (v: number | bigint) => formatMoney(v, gap.currency);
  const manage = canManageGap(circle, gap) && !circle.archived;
  const writable = !gap.closed && !circle.archived;
  const focus = focusRound(gap);
  const [paying, setPaying] = useState<{ round: GapRound; payment: GapPayment } | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [queueing, setQueueing] = useState(false);
  const [closing, setClosing] = useState(false);
  const [expanded, setExpanded] = useState<number | null>(null);
  const busy = useRef(false);
  const label = (id: number) => labelOf(circle, id, t);
  const isMine = (id: number) => circle.households.some((h) => h.householdId === id && h.isMine);
  const schedule = gap.period === 'monthly' ? t('gap.schedule.monthly', { day: dayOf(gap.startsOn) }) : t('gap.schedule.weekly');
  const anyMovable = movable(gap).filter(Boolean).length >= 2;

  const setClosed = (closed: boolean) => {
    if (busy.current) return;
    busy.current = true;
    void update
      .mutateAsync({ closed })
      .then(
        () => {
          haptic('success');
          setClosing(false);
        },
        () => haptic('error'),
      )
      .finally(() => (busy.current = false));
  };

  const payments = (round: GapRound) => (
    <ul aria-label={t('gap.payments')} className="border-t border-line">
      {round.payments.map((p) => (
        <PaymentItem
          key={p.householdId}
          t={t}
          circle={circle}
          gap={gap}
          round={round}
          payment={p}
          today={today}
          writable={writable}
          onPay={() => {
            setNotice(null);
            setPaying({ round, payment: p });
          }}
        />
      ))}
    </ul>
  );

  return (
    <>
      <ScreenHeader title={gap.title} subtitle={`${t('gap.title')} · ${circle.name}`} back />

      {circle.archived ? <ArchivedBanner t={t} /> : null}
      {gap.closed ? (
        <p role="status" className="mb-4 flex items-start gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
          <Lock size={18} className="mt-0.5 shrink-0" aria-hidden="true" />
          {t('gap.closedBanner')}
        </p>
      ) : gap.finished ? (
        <p role="status" className="mb-4 flex items-start gap-2 rounded-xl bg-accent-soft px-4 py-3 text-[14px] text-ink">
          <PartyPopper size={18} className="mt-0.5 shrink-0 text-accent" aria-hidden="true" />
          {t('gap.finishedBanner')}
        </p>
      ) : null}
      {notice ? (
        <p role="status" className="mb-4 rounded-xl bg-accent-soft px-4 py-3 text-[14px] text-ink">
          {notice}
        </p>
      ) : null}

      <section aria-label={t('gap.summary')} className="mb-4 rounded-2xl bg-surface px-4 py-4">
        <p className="text-[20px] leading-snug font-semibold tabular">{t('gap.potPerRound', { amount: money(gap.potMinor) })}</p>
        <p className="mt-1 text-[14px] text-ink-muted tabular">{[t('gap.contribution', { amount: money(gap.contributionMinor) }), schedule].join(' · ')}</p>
        <p className="text-[14px] text-ink-muted">{t('gap.participants', { count: gap.participants })}</p>
        {gap.note ? <p className="mt-2 text-[14px] text-ink-muted">{gap.note}</p> : null}
      </section>

      {focus ? (
        <Section title={focus.round === gap.currentRound ? t('gap.current') : t('gap.roundTitle', { round: focus.round })}>
          <div className="px-4 py-3" data-testid="gap-focus">
            <p className="flex flex-wrap items-center gap-2">
              <span className="text-[17px] font-semibold">{t('gap.roundTitle', { round: focus.round })}</span>
              <StateBadge t={t} state={focus.state} />
            </p>
            <p className="mt-1 flex flex-wrap items-center gap-1.5">
              <span>{t('gap.recipient', { label: label(focus.recipientHouseholdId) })}</span>
              {isMine(focus.recipientHouseholdId) ? <MineBadge>{t('gap.youReceive')}</MineBadge> : null}
            </p>
            <p className="text-[14px] text-ink-muted">{t('gap.due', { date: formatDay(t, focus.dueOn, today) })}</p>
            <p className="mt-1 text-[14px] tabular">
              {t('gap.confirmedOf', { confirmed: focus.confirmedCount, payers: focus.payers, amount: money(focus.confirmedMinor), expected: money(focus.expectedMinor) })}
            </p>
            {focus.pendingCount > 0 ? <p className="text-[14px] text-ink-muted">{t('gap.pendingCount', { count: focus.pendingCount })}</p> : null}
          </div>
          {payments(focus)}
        </Section>
      ) : null}

      <Section title={t('gap.rounds')}>
        <ul aria-label={t('gap.rounds')}>
          {gap.rounds.map((r) => {
            const open = expanded === r.round;
            return (
              <li key={r.round} className="[&+&]:border-t [&+&]:border-line" data-state={r.state}>
                <button
                  type="button"
                  className="block w-full text-left hover:bg-surface-muted"
                  aria-expanded={open}
                  aria-label={t('gap.roundToggle', { round: r.round })}
                  onClick={() => setExpanded(open ? null : r.round)}
                >
                  <Row>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-1.5">
                        <span className="truncate font-medium">{t('gap.roundRow', { round: r.round, label: label(r.recipientHouseholdId) })}</span>
                        {isMine(r.recipientHouseholdId) ? <MineBadge>{t('circle.badge.mine')}</MineBadge> : null}
                      </span>
                      <span className="block text-[13px] text-ink-muted tabular">
                        {[formatDay(t, r.dueOn, today), t('gap.progress', { confirmed: r.confirmedCount, payers: r.payers })].join(' · ')}
                      </span>
                    </span>
                    <StateBadge t={t} state={r.state} />
                    {open ? <ChevronDown size={18} className="text-ink-muted" aria-hidden="true" /> : <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />}
                  </Row>
                </button>
                {open ? payments(r) : null}
              </li>
            );
          })}
        </ul>
      </Section>

      {gap.ledgerAccounts.length > 0 ? (
        <Section title={t('gap.ledger.title')}>
          <ul aria-label={t('gap.ledger.title')}>
            {gap.ledgerAccounts.map((a) => {
              const amount = money(a.balanceMinor);
              const text =
                gap.ledgerAccounts.length > 1
                  ? t('gap.ledger.lineOf', { label: label(a.householdId), name: a.name, amount })
                  : t('gap.ledger.line', { name: a.name, amount });
              const line = (
                <Row>
                  <Wallet size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
                  <span className="min-w-0 flex-1 tabular">
                    {text}
                    {a.archived ? <span className="text-ink-muted">{` · ${t('gap.ledger.archived')}`}</span> : null}
                  </span>
                  {a.householdId === household.id ? <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" /> : null}
                </Row>
              );
              // An account of the household on screen opens; another household's stays a line.
              return (
                <li key={a.accountId} className="[&+&]:border-t [&+&]:border-line" data-account={a.accountId}>
                  {a.householdId === household.id ? (
                    <Link to={`/accounts/${a.accountId}`} className="block hover:bg-surface-muted">
                      {line}
                    </Link>
                  ) : (
                    line
                  )}
                </li>
              );
            })}
          </ul>
          <p className="border-t border-line px-4 py-3 text-[13px] text-ink-muted">{t('gap.ledger.hint')}</p>
        </Section>
      ) : null}

      {manage && !gap.closed && anyMovable ? (
        <Button variant="secondary" block className="mb-3" icon={<ListOrdered size={18} aria-hidden="true" />} onClick={() => setQueueing(true)}>
          {t('gap.queue.edit')}
        </Button>
      ) : null}
      {manage ? (
        gap.closed ? (
          <Button variant="secondary" block loading={update.isPending} icon={<LockOpen size={18} aria-hidden="true" />} onClick={() => setClosed(false)}>
            {t('gap.reopen')}
          </Button>
        ) : canClose(gap) ? (
          <Button variant="secondary" block icon={<Lock size={18} aria-hidden="true" />} onClick={() => setClosing(true)}>
            {gap.finished ? t('gap.close') : t('gap.cancel')}
          </Button>
        ) : (
          <p className="px-4 text-[13px] text-ink-muted">{t('gap.closeLater')}</p>
        )
      ) : null}
      {update.error && !closing && !queueing ? (
        <p role="alert" className="mt-2 px-4 text-[14px] text-danger">
          {t(circleErrorKey(update.error, 'gap'))}
        </p>
      ) : null}

      {paying ? (
        <PaySheet
          circle={circle}
          gap={gap}
          round={paying.round}
          payment={paying.payment}
          onClose={() => setPaying(null)}
          onDone={(replayed) => {
            const payer = label(paying.payment.householdId);
            setNotice(replayed ? t('gap.payReplayed', { label: payer }) : t('gap.payDone', { label: payer, to: label(paying.round.recipientHouseholdId) }));
            setPaying(null);
          }}
        />
      ) : null}
      {queueing ? <QueueSheet circle={circle} gap={gap} onClose={() => setQueueing(false)} /> : null}
      <ConfirmDialog
        open={closing}
        title={t('gap.close.title')}
        body={gap.finished ? t('gap.close.body') : `${t('gap.close.unfinished')} ${t('gap.close.body')}`}
        confirmLabel={gap.finished ? t('gap.close') : t('gap.cancel')}
        loading={update.isPending}
        error={closing && update.error ? t(circleErrorKey(update.error, 'gap')) : null}
        onCancel={() => {
          update.reset();
          setClosing(false);
        }}
        onConfirm={() => setClosed(true)}
      />
    </>
  );
}

const STATUS_ICON = { none: null, pending: Clock, confirmed: CircleCheck, rejected: null } as const;

/** One payer of a round: who, their status; "Toʻladim" for my household, a decision for my recipient. */
function PaymentItem({
  t,
  circle,
  gap,
  round,
  payment,
  today,
  writable,
  onPay,
}: {
  t: CT;
  circle: Circle;
  gap: GapDetail;
  round: GapRound;
  payment: GapPayment;
  today: string;
  writable: boolean;
  onPay: () => void;
}) {
  const from = labelOf(circle, payment.householdId, t);
  const to = labelOf(circle, round.recipientHouseholdId, t);
  const mine = circle.households.some((h) => h.householdId === payment.householdId && h.isMine);
  const Icon = STATUS_ICON[payment.status];
  const tone = payment.status === 'confirmed' ? 'text-accent' : payment.status === 'rejected' ? 'text-danger' : 'text-ink-muted';
  return (
    <li className="flex flex-col gap-2 px-4 py-3 [&+&]:border-t [&+&]:border-line" data-status={payment.status} data-household={payment.householdId}>
      <div className="flex items-center gap-3">
        <div className="min-w-0 flex-1">
          <p className="flex items-center gap-1.5">
            <span className="truncate font-medium">{from}</span>
            {mine ? <MineBadge>{t('circle.badge.mine')}</MineBadge> : null}
          </p>
          <p className={`flex items-center gap-1 text-[13px] ${tone}`}>
            {Icon ? <Icon size={12} aria-hidden="true" /> : null}
            {[t(`gap.status.${payment.status}`), payment.occurredOn ? formatDay(t, payment.occurredOn, today) : null].filter(Boolean).join(' · ')}
          </p>
        </div>
        {payment.canPay && writable ? (
          <Button variant={payment.status === 'rejected' ? 'secondary' : 'primary'} onClick={onPay} aria-label={t('gap.payLabel', { label: from, round: round.round })}>
            {t('gap.pay')}
          </Button>
        ) : null}
      </div>
      {payment.canConfirm && payment.entryId !== null && payment.updatedAt !== null ? (
        <EntryConfirm
          circleId={circle.id}
          potId={gap.id}
          entry={{ id: payment.entryId, updatedAt: payment.updatedAt, amountMinor: payment.amountMinor ?? gap.contributionMinor, currency: gap.currency, toHouseholdId: round.recipientHouseholdId }}
          title={`${from} → ${to}`}
          fromLabel={from}
          toLabel={to}
          gap
        />
      ) : null}
    </li>
  );
}

/**
 * "Toʻladim": the payment of one round on behalf of one of my households, to the recipient shown
 * (the server refuses it if the queue moved meanwhile). Never an expense in the household ledger
 * (a contribution is not one); optionally recorded there as a transfer from an account it picks to
 * the household's gap account (contract: createGapPayment, GapRecord).
 */
function PaySheet({
  circle,
  gap,
  round,
  payment,
  onClose,
  onDone,
}: {
  circle: Circle;
  gap: GapDetail;
  round: GapRound;
  payment: GapPayment;
  onClose: () => void;
  onDone: (replayed: boolean) => void;
}) {
  const { t } = useCt();
  const { haptic } = useShell();
  const pay = useCreateGapPayment(circle.id, gap.id);
  const idem = useIdempotencyKey();
  // One request per tap: `isPending` only updates after a render.
  const busy = useRef(false);
  const from = labelOf(circle, payment.householdId, t);
  const to = labelOf(circle, round.recipientHouseholdId, t);
  const [record, setRecord] = useState(false);
  const [accountId, setAccountId] = useState<number | null>(null);
  const [missing, setMissing] = useState(false);

  const submit = () => {
    if (busy.current) return;
    if (record && accountId === null) {
      setMissing(true);
      haptic('error');
      return;
    }
    const request = {
      round: round.round,
      fromHouseholdId: payment.householdId,
      toHouseholdId: round.recipientHouseholdId,
      ...(record && accountId !== null ? { record: { accountId } } : {}),
    };
    busy.current = true;
    void pay.mutateAsync({ ...request, clientId: idem.keyFor(request) }).then(
      ({ replayed }) => {
        haptic('success');
        idem.reset();
        onDone(replayed);
      },
      () => {
        busy.current = false;
        haptic('error');
      },
    );
  };

  return (
    <Sheet
      open
      title={t('gap.payTitle', { round: round.round, from, to })}
      onClose={onClose}
      footer={
        <Button block loading={pay.isPending} onClick={submit}>
          {t('gap.paySubmit')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <p className="text-[20px] font-semibold tabular">{formatMoney(gap.contributionMinor, gap.currency)}</p>
        <p className="text-[14px] text-ink-muted">{t('gap.payHint', { to })}</p>
        <p className="text-[13px] text-ink-muted">{t('gap.payNoLedger')}</p>
        <CheckRow checked={record} onChange={setRecord} label={t('gap.record.pay')} hint={t('gap.record.payHint')} />
        {record ? (
          <GapAccountField
            circleId={circle.id}
            gapId={gap.id}
            hid={payment.householdId}
            currency={gap.currency}
            incoming={false}
            value={accountId}
            onChange={(next) => {
              setAccountId(next);
              setMissing(false);
            }}
            error={missing ? t('gap.err.recordAccount') : null}
          />
        ) : null}
        {pay.error ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(circleErrorKey(pay.error, 'gapPay'))}
          </p>
        ) : null}
      </div>
    </Sheet>
  );
}

/** Reorders the rounds still to come; a locked round keeps its recipient (contract: updateGap). */
function QueueSheet({ circle, gap, onClose }: { circle: Circle; gap: GapDetail; onClose: () => void }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const { timezone } = useCurrentHousehold();
  const today = dayKey(new Date(), timezone);
  const update = useUpdateGap(circle.id, gap.id);
  const [queue, setQueue] = useState(() => queueOf(gap));
  // The gap as the server has it now (refetched after a refusal: a round may have locked
  // meanwhile): the order starts again from it. Query data keeps its identity while unchanged.
  const [shown, setShown] = useState(gap);
  if (shown !== gap) {
    setShown(gap);
    setQueue(queueOf(gap));
  }
  const free = movable(gap);
  const busy = useRef(false);
  const button = 'inline-flex size-11 items-center justify-center rounded-full border border-line text-ink disabled:opacity-30';

  const save = () => {
    if (busy.current) return;
    const body = queuePatch(gap, queue);
    if (!body) return onClose();
    busy.current = true;
    void update
      .mutateAsync(body)
      .then(
        () => {
          haptic('success');
          onClose();
        },
        () => haptic('error'),
      )
      .finally(() => (busy.current = false));
  };

  return (
    <Sheet
      open
      title={t('gap.queue.edit')}
      onClose={onClose}
      footer={
        <Button block loading={update.isPending} onClick={save}>
          {t('common.save')}
        </Button>
      }
    >
      <p className="mb-3 text-[14px] text-ink-muted">{t('gap.queue.hint')}</p>
      <ol aria-label={t('gap.field.queue')} className="overflow-hidden rounded-2xl bg-surface">
        {queue.map((hid, i) => {
          const name = labelOf(circle, hid, t);
          const round = gap.rounds[i]!;
          return (
            <li key={hid} className="flex min-h-12 items-center gap-3 px-4 py-2 [&+&]:border-t [&+&]:border-line" data-locked={!free[i]}>
              <span className="w-7 shrink-0 text-right text-ink-muted tabular">{i + 1}.</span>
              <span className="min-w-0 flex-1">
                <span className="block truncate">{name}</span>
                <span className="block text-[12px] text-ink-muted tabular">{formatDay(t, round.dueOn, today)}</span>
              </span>
              {free[i] ? (
                <span className="flex shrink-0 gap-1.5">
                  <button type="button" className={button} disabled={!canMove(free, i, -1)} onClick={() => setQueue((q) => moveInQueue(q, free, i, -1))} aria-label={t('gap.queue.up', { label: name })}>
                    <ArrowUp size={18} aria-hidden="true" />
                  </button>
                  <button type="button" className={button} disabled={!canMove(free, i, 1)} onClick={() => setQueue((q) => moveInQueue(q, free, i, 1))} aria-label={t('gap.queue.down', { label: name })}>
                    <ArrowDown size={18} aria-hidden="true" />
                  </button>
                </span>
              ) : (
                <span className="flex shrink-0 items-center gap-1 text-[12px] text-ink-muted">
                  <Lock size={14} aria-hidden="true" />
                  {t('gap.queue.locked')}
                </span>
              )}
            </li>
          );
        })}
      </ol>
      {update.error ? (
        <p role="alert" className="mt-3 text-[14px] text-danger">
          {t(circleErrorKey(update.error, 'gap'))}
        </p>
      ) : null}
    </Sheet>
  );
}
