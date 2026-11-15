import { Link, useSearchParams } from 'react-router';
import { ChevronRight, Plus, UsersRound } from 'lucide-react';
import { useDebts } from '../../api/debts';
import type { Debt, DebtListState } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { useT } from '../../i18n/context';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { buttonClass } from '../../ui/buttonClass';
import { Segmented } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { debtPartyName, useLookups, type Lookups } from '../transactions/lookups';
import { dueText, groupDebts, internalWording } from './model';
import { DebtIcon, DueBadge } from './parts';

const rowClass =
  'relative flex min-h-16 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted active:bg-surface-muted ' +
  "[&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']";

export function DebtsScreen() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const [params, setParams] = useSearchParams();
  const state: DebtListState = params.get('state') === 'closed' ? 'closed' : 'open';
  const debts = useDebts(household.id, state);
  const lookups = useLookups();
  const canWrite = current.can('tx.write');
  const today = dayKey(new Date(), timezone);

  const list = debts.data ?? [];
  const groups = groupDebts(list, today);
  const totalsText = (totals: Map<string, bigint>) =>
    totals.size > 0 ? t('summary.total', { amount: [...totals].map(([c, a]) => formatMoney(a, c)).join(' · ') }) : undefined;
  const empty = debts.isSuccess && list.length === 0;

  return (
    <>
      <ScreenHeader
        title={t('debts.title')}
        back
        actions={
          canWrite ? (
            <Link to="/debts/new" className={`-mr-2 ${iconButton}`} aria-label={t('debts.add')}>
              <Plus size={24} aria-hidden="true" />
            </Link>
          ) : null
        }
      />

      <div className="mb-4">
        <Segmented
          label={t('debts.state')}
          value={state}
          onChange={(next) => setParams(next === 'closed' ? { state: 'closed' } : {}, { replace: true })}
          options={[
            { value: 'open', label: t('debts.open') },
            { value: 'closed', label: t('debts.closed') },
          ]}
        />
      </div>

      {debts.isPending ? <LoadingState /> : null}
      {debts.isError ? <ErrorState error={debts.error} onRetry={() => void debts.refetch()} /> : null}
      {empty ? <p className="px-6 py-10 text-center text-ink-muted">{t(state === 'open' ? 'debts.empty' : 'debts.emptyClosed')}</p> : null}

      {state === 'open' ? (
        <>
          {groups.owedToUs.length > 0 ? (
            <Section title={t('debts.owedToUs')} footer={totalsText(groups.owedToUsTotals)}>
              {groups.owedToUs.map((d) => (
                <ExternalRow key={d.id} debt={d} lookups={lookups} today={today} />
              ))}
            </Section>
          ) : null}
          {groups.weOwe.length > 0 ? (
            <Section title={t('debts.weOwe')} footer={totalsText(groups.weOweTotals)}>
              {groups.weOwe.map((d) => (
                <ExternalRow key={d.id} debt={d} lookups={lookups} today={today} />
              ))}
            </Section>
          ) : null}
          {groups.internal.length > 0 ? (
            <Section title={t('debts.internal')} footer={t('debts.internalHint')}>
              {groups.internal.map((d) => (
                <InternalRow key={d.id} debt={d} lookups={lookups} />
              ))}
            </Section>
          ) : null}
        </>
      ) : list.length > 0 ? (
        <Section>
          {list.map((d) => (d.kind === 'external' ? <ExternalRow key={d.id} debt={d} lookups={lookups} today={today} /> : <InternalRow key={d.id} debt={d} lookups={lookups} />))}
        </Section>
      ) : null}

      <Section>
        <Link to="/debts/counterparties" className="block hover:bg-surface-muted active:bg-surface-muted">
          <Row className="text-link">
            <UsersRound size={20} aria-hidden="true" />
            <span className="flex-1">{t('cp.title')}</span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
      </Section>

      {canWrite ? (
        <StickyActions>
          <Link to="/debts/new" className={buttonClass('primary', true, 'min-h-12 text-[16px]')}>
            <Plus size={18} aria-hidden="true" />
            {t('debts.add')}
          </Link>
        </StickyActions>
      ) : null}
    </>
  );
}

function ExternalRow({ debt, lookups, today }: { debt: Debt; lookups: Lookups; today: string }) {
  const { t } = useT();
  const counterparty = lookups.counterparty(debt.counterpartyId);
  const meta = [debt.title, debt.closed ? null : dueText(t, debt.dueOn, today)].filter(Boolean).join(' · ');
  const lent = debt.direction === 'lent';
  return (
    <Link to={`/debts/${debt.id}`} className={rowClass}>
      <DebtIcon kind={counterparty?.kind ?? 'person'} />
      <span className="min-w-0 flex-1">
        <span className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
          <span className="min-w-0 truncate">{debtPartyName(debt, lookups)}</span>
          <DueBadge debt={debt} today={today} />
        </span>
        {meta ? <span className="block truncate text-[13px] text-ink-muted">{meta}</span> : null}
      </span>
      <span className="flex flex-col items-end">
        <span className={`font-medium tabular whitespace-nowrap ${lent && debt.balanceMinor > 0 ? 'text-accent' : ''}`}>
          {formatMoney(debt.balanceMinor, debt.currency)}
        </span>
        <span className="text-[12px] text-ink-muted">
          {debt.balanceMinor === 0 ? t('debts.settled') : t(lent ? 'debts.owedToUs' : 'debts.weOwe')}
        </span>
      </span>
    </Link>
  );
}

function InternalRow({ debt, lookups }: { debt: Debt; lookups: Lookups }) {
  const { t } = useT();
  const { household } = useCurrentHousehold();
  const nameOf = (id: number | null) => lookups.member(id)?.displayName ?? '…';
  return (
    <Link to={`/debts/${debt.id}`} className={rowClass}>
      <DebtIcon kind="internal" />
      <span className="min-w-0 flex-1">
        <span className="block">{internalWording(debt, household.myMemberId, nameOf, t)}</span>
        <span className="block truncate text-[13px] text-ink-muted">{debtPartyName(debt, lookups)}</span>
      </span>
    </Link>
  );
}
