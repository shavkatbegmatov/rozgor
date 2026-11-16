import { useEffect, useRef, useState } from 'react';
import { Link, Navigate, useParams } from 'react-router';
import { ArrowLeftRight, ArrowRight, Lock, LockOpen, Pencil, Receipt } from 'lucide-react';
import type { Circle, PotDetail } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { clearFlash, peekFlash } from '../../lib/flash';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { useCircle, usePot, usePotEntries, useUpdatePot } from './api';
import { NoCircleAccess } from './CirclesScreen';
import { circleErrorKey } from './errors';
import { useCt } from './i18n';
import { ENTRY_REPLAYED, canManagePot, canUseCircles, isId, labelOf, monthlyByMember, myPotHouseholds, orderedBalances, positionSign, positionText, settlementQuery } from './model';
import { ArchivedBanner, EntryItem, NotFoundScreen } from './parts';

export function PotScreen() {
  const { t } = useCt();
  const { circleId, potId } = useParams();
  const cid = Number(circleId);
  const pid = Number(potId);
  const current = useCurrentHousehold();
  // Whichever household is selected: circles are the user's (a bot link lands here directly).
  const allowed = canUseCircles(current.me.households);
  const valid = isId(cid) && isId(pid);
  const circle = useCircle(allowed && valid ? cid : 0);
  const pot = usePot(cid, allowed && valid ? pid : 0);
  if (!allowed) return <NoCircleAccess title={t('pot.list')} />;
  if (!valid) return <NotFoundScreen title={t('pot.list')} />;
  if (circle.isPending || pot.isPending) return <LoadingState />;
  if (circle.isError || pot.isError) {
    return (
      <>
        <ScreenHeader title={t('pot.list')} back />
        <ErrorState error={circle.error ?? pot.error} onRetry={() => void (circle.isError ? circle.refetch() : pot.refetch())} />
      </>
    );
  }
  // A gap is a pot too (home's "awaiting" items and bot buttons link its payments by potId): it has its own screen.
  if (pot.data.kind === 'gap') return <Navigate to={`/circles/${cid}/gaps/${pid}`} replace />;
  return <PotView circle={circle.data} pot={pot.data} />;
}

const tone = (net: number) => (net > 0 ? 'text-accent' : net < 0 ? 'text-ink' : 'text-ink-muted');

function PotView({ circle, pot }: { circle: Circle; pot: PotDetail }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const { timezone } = useCurrentHousehold();
  const entries = usePotEntries(circle.id, pot.id);
  const update = useUpdatePot(circle.id, pot.id);
  const [closing, setClosing] = useState(false);
  // "Already saved" from the entry form (a replayed clientId): what was actually saved.
  const [replayed] = useState(() => peekFlash<{ potId: number; title: string; amount: string }>(ENTRY_REPLAYED));
  useEffect(() => clearFlash(ENTRY_REPLAYED), []);
  const busy = useRef(false);
  const mine = myPotHouseholds(circle, pot.members);
  const mineIds = new Set(mine.map((h) => h.householdId));
  // An archived circle is read-only: no pot management, no new entries.
  const manage = canManagePot(circle, pot) && !circle.archived;
  const writable = !pot.closed && !circle.archived && mine.length > 0;
  const money = (v: number | bigint) => formatMoney(v, pot.currency);
  const items = entries.data?.pages.flatMap((p) => p.items) ?? [];
  const unsettled = pot.balances.some((b) => b.netMinor !== 0);
  const base = `/circles/${circle.id}/pots/${pot.id}`;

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

  return (
    <>
      <ScreenHeader
        title={pot.title}
        subtitle={`${t(pot.kind === 'fund' ? 'pot.kind.fund' : 'pot.kind.event')} · ${circle.name}`}
        back
        actions={
          manage && !pot.closed ? (
            <Link to={`${base}/edit`} className={`-mr-2 ${iconButton}`} aria-label={t('pot.edit')}>
              <Pencil size={20} aria-hidden="true" />
            </Link>
          ) : null
        }
      />

      {circle.archived ? <ArchivedBanner t={t} /> : null}
      {replayed && replayed.potId === pot.id ? (
        <p role="status" className="mb-4 rounded-xl bg-accent-soft px-4 py-3 text-[14px] text-ink tabular">
          {t('entry.replayed', { title: replayed.title, amount: replayed.amount })}
        </p>
      ) : null}
      {pot.closed ? (
        <p role="status" className="mb-4 flex items-start gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
          <Lock size={18} className="mt-0.5 shrink-0" aria-hidden="true" />
          {t('pot.closedBanner')}
        </p>
      ) : null}

      <section aria-label={t('pot.summary')} className="mb-4 rounded-2xl bg-surface px-4 py-4">
        <p className="text-[14px] text-ink-muted tabular">{t('pot.total', { amount: money(pot.totalExpenseMinor) })}</p>
        {mine.length === 0 ? <p className="mt-1 text-ink-muted">{t('pos.notMember')}</p> : null}
        <ul className="mt-1 flex flex-col gap-0.5">
          {pot.balances
            .filter((b) => mineIds.has(b.householdId))
            .map((b) => (
              <li key={b.householdId} className={`text-[20px] leading-snug font-semibold tabular ${tone(b.netMinor)}`}>
                {positionText(t, { netMinor: b.netMinor, currency: pot.currency, mine: true, label: labelOf(circle, b.householdId, t), mineCount: mine.length })}
              </li>
            ))}
        </ul>
        {pot.note ? <p className="mt-2 text-[14px] text-ink-muted">{pot.note}</p> : null}
        {pot.kind === 'fund' && pot.custodianHouseholdId !== null ? <p className="mt-2 text-[14px]">{t('pot.custodian', { label: labelOf(circle, pot.custodianHouseholdId, t) })}</p> : null}
        {pot.kind === 'fund' && pot.monthlyMinor !== null ? (
          <div className="mt-2">
            <p className="text-[13px] text-ink-muted">{t('pot.monthly')}</p>
            <ul className="text-[14px] tabular">
              {monthlyByMember(pot).map((m) => (
                <li key={m.householdId}>{t('pot.monthlyFor', { label: labelOf(circle, m.householdId, t), amount: money(m.amount) })}</li>
              ))}
            </ul>
          </div>
        ) : null}
      </section>

      <Section title={t('pot.positions')}>
        <ul aria-label={t('pot.positions')}>
          {orderedBalances(circle, pot).map((b) => {
            const own = mineIds.has(b.householdId);
            const label = labelOf(circle, b.householdId, t);
            return (
              <li key={b.householdId}>
                <Row>
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center gap-1.5">
                      <span className="truncate font-medium">{label}</span>
                      {own ? <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[12px] font-medium text-ink-muted">{t('circle.badge.mine')}</span> : null}
                    </span>
                    <span className={`block text-[14px] tabular ${tone(b.netMinor)}`} data-sign={positionSign(b.netMinor)}>
                      {positionText(t, { netMinor: b.netMinor, currency: pot.currency, mine: own, label, mineCount: mine.length })}
                    </span>
                    <span className="block text-[12px] text-ink-muted tabular">{t('pot.balanceDetail', { paid: money(b.paidMinor), share: money(b.shareMinor) })}</span>
                  </span>
                </Row>
              </li>
            );
          })}
        </ul>
      </Section>

      <Section title={t('pot.settlements')} footer={pot.settlements.length > 0 ? t('pot.settlements.hint') : undefined}>
        {pot.settlements.length === 0 ? (
          <Row>
            <span className="text-[14px] text-ink-muted">{t('pot.settlements.none')}</span>
          </Row>
        ) : null}
        <ul aria-label={t('pot.settlements')}>
          {pot.settlements.map((s) => {
            const from = labelOf(circle, s.fromHouseholdId, t);
            const to = labelOf(circle, s.toHouseholdId, t);
            return (
              <li key={`${s.fromHouseholdId}-${s.toHouseholdId}`} className="flex flex-col gap-2 px-4 py-3 [&+&]:border-t [&+&]:border-line">
                {/* Labels wrap rather than truncate: on a narrow phone the button goes below them. */}
                <span className="flex flex-wrap items-center gap-x-1.5 break-words">
                  {from}
                  <ArrowRight size={14} className="shrink-0 text-ink-muted" aria-hidden="true" />
                  {to}
                </span>
                <span className="flex flex-wrap items-center justify-between gap-2">
                  <span className="font-semibold tabular">{money(s.amountMinor)}</span>
                  {writable && mineIds.has(s.fromHouseholdId) ? (
                    <Link to={`${base}/entries/new?${settlementQuery(s)}`} className={buttonClass('secondary')} aria-label={t('pot.settle.recordLabel', { from, to, amount: money(s.amountMinor) })}>
                      {t('pot.settle.record')}
                    </Link>
                  ) : null}
                </span>
              </li>
            );
          })}
        </ul>
      </Section>

      <Section title={t('pot.entries')}>
        {entries.isPending ? <LoadingState /> : null}
        {entries.isError ? <ErrorState error={entries.error} onRetry={() => void entries.refetch()} /> : null}
        {entries.isSuccess && items.length === 0 ? (
          <Row>
            <span className="text-[14px] text-ink-muted">{t('pot.entries.empty')}</span>
          </Row>
        ) : null}
        <ul aria-label={t('pot.entries')}>
          {items.map((e) => (
            <EntryItem key={e.id} circle={circle} circleId={circle.id} potId={pot.id} entry={e} readOnly={pot.closed || circle.archived} timezone={timezone} />
          ))}
        </ul>
        {entries.hasNextPage ? (
          <Button variant="ghost" block loading={entries.isFetchingNextPage} onClick={() => void entries.fetchNextPage()}>
            {t('pot.entries.more')}
          </Button>
        ) : null}
      </Section>

      {manage ? (
        pot.closed ? (
          <Button variant="secondary" block loading={update.isPending} icon={<LockOpen size={18} aria-hidden="true" />} onClick={() => setClosed(false)}>
            {t('pot.reopen')}
          </Button>
        ) : (
          <Button variant="secondary" block icon={<Lock size={18} aria-hidden="true" />} onClick={() => setClosing(true)}>
            {t('pot.close')}
          </Button>
        )
      ) : null}
      {update.error && !closing ? (
        <p role="alert" className="mt-2 px-4 text-[14px] text-danger">
          {t(circleErrorKey(update.error, 'pot'))}
        </p>
      ) : null}

      {writable ? (
        <StickyActions>
          <div className="flex gap-2">
            <Link to={`${base}/entries/new?kind=expense`} className={buttonClass('primary', false, 'min-h-12 flex-1')}>
              <Receipt size={18} aria-hidden="true" />
              {t('entry.addExpense')}
            </Link>
            <Link to={`${base}/entries/new?kind=transfer`} className={buttonClass('secondary', false, 'min-h-12 flex-1')}>
              <ArrowLeftRight size={18} aria-hidden="true" />
              {t('entry.addTransfer')}
            </Link>
          </div>
        </StickyActions>
      ) : null}

      <ConfirmDialog
        open={closing}
        title={t('pot.close.title')}
        body={unsettled ? `${t('pot.close.unsettled')} ${t('pot.close.body')}` : t('pot.close.body')}
        confirmLabel={t('pot.close')}
        loading={update.isPending}
        error={closing && update.error ? t(circleErrorKey(update.error, 'pot')) : null}
        onCancel={() => {
          update.reset();
          setClosing(false);
        }}
        onConfirm={() => setClosed(true)}
      />
    </>
  );
}
