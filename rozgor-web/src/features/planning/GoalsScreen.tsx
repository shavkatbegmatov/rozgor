import { useRef, useState } from 'react';
import { Link } from 'react-router';
import { ArrowLeftRight, CircleCheck, Pencil, Plus, Target, Undo2 } from 'lucide-react';
import type { Goal } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { CategoryIcon } from '../../ui/CategoryIcon';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Section } from '../../ui/Section';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { useGoals, useUpdateGoal } from './api';
import { planErrorKey } from './errors';
import { goalStatus, sortGoals } from './goalModel';
import { usePt } from './i18n';
import { ProgressBar } from './parts';

const NO_GOALS: Goal[] = [];

export function GoalsScreen() {
  const { t } = usePt();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const goals = useGoals(hid);
  const lookups = useLookups();
  const [showArchived, setShowArchived] = useState(false);
  const archived = useGoals(hid, true, showArchived);
  const update = useUpdateGoal(hid);
  const [finishing, setFinishing] = useState<Goal | null>(null);
  const busy = useRef(false);
  const canManage = current.can('plan.manage');
  const list = sortGoals((goals.data ?? NO_GOALS).filter((g) => !g.archived));
  const archivedList = (archived.data ?? NO_GOALS).filter((g) => g.archived);

  const setGoalArchived = (goal: Goal, value: boolean, done?: () => void) => {
    if (busy.current) return;
    busy.current = true;
    void update
      .mutateAsync({ id: goal.id, body: { archived: value } })
      .then(
        () => {
          haptic('success');
          done?.();
        },
        () => haptic('error'),
      )
      .finally(() => (busy.current = false));
  };

  return (
    <>
      <ScreenHeader
        title={t('goal.title')}
        back
        actions={
          canManage ? (
            <Link to="/goals/new" className={`-mr-2 ${iconButton}`} aria-label={t('goal.add')}>
              <Plus size={22} aria-hidden="true" />
            </Link>
          ) : null
        }
      />

      {goals.isPending || lookups.isPending ? <LoadingState /> : null}
      {goals.isError ? <ErrorState error={goals.error} onRetry={() => void goals.refetch()} /> : null}

      {goals.isSuccess && !lookups.isPending && list.length === 0 ? (
        <div className="flex flex-col items-center gap-3 px-6 py-10 text-center">
          <Target size={36} className="text-ink-muted" aria-hidden="true" />
          <h2 className="text-[18px] font-semibold">{t('goal.empty.title')}</h2>
          <p className="text-ink-muted">{t('goal.empty.body')}</p>
          {canManage ? (
            <Link to="/goals/new" className={buttonClass('primary')}>
              <Plus size={18} aria-hidden="true" />
              {t('goal.add')}
            </Link>
          ) : (
            <p className="text-[14px] text-ink-muted">{t('goal.empty.readOnly')}</p>
          )}
        </div>
      ) : null}

      {goals.isSuccess && !lookups.isPending && list.length > 0 ? (
        <ul className="mb-4 flex flex-col gap-3" aria-label={t('goal.title')}>
          {list.map((g) => (
            <GoalCard key={g.id} goal={g} lookups={lookups} onFinish={() => setFinishing(g)} />
          ))}
        </ul>
      ) : null}

      <p className="mb-6 px-4 text-[13px] text-ink-muted">{t('goal.explain')}</p>

      {update.error && !finishing ? (
        <p role="alert" className="mb-4 rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
          {t(planErrorKey(update.error, 'goal'))}
        </p>
      ) : null}

      <Button variant="ghost" block onClick={() => setShowArchived((v) => !v)} aria-expanded={showArchived}>
        {showArchived ? t('goal.hideArchived') : t('goal.showArchived')}
      </Button>
      {showArchived ? (
        archived.isPending ? (
          <LoadingState />
        ) : (
          <Section>
            {archivedList.length === 0 ? <p className="px-4 py-3 text-ink-muted">{t('goal.archivedEmpty')}</p> : null}
            <ul>
              {archivedList.map((g) => (
                <li key={g.id} className="flex min-h-12 items-center gap-3 border-line px-4 py-2 [&+&]:border-t">
                  <CategoryIcon icon={g.icon} size={18} className="text-ink-muted" />
                  <span className="min-w-0 flex-1 truncate text-ink-muted">
                    {g.title} · <span className="tabular">{formatMoney(g.targetMinor, g.currency)}</span>
                  </span>
                  {canManage ? (
                    <Button variant="ghost" icon={<Undo2 size={16} aria-hidden="true" />} onClick={() => setGoalArchived(g, false)}>
                      {t('goal.restore')}
                    </Button>
                  ) : null}
                </li>
              ))}
            </ul>
          </Section>
        )
      ) : null}

      <ConfirmDialog
        open={finishing !== null}
        title={t('goal.finishTitle')}
        body={t('goal.finishBody')}
        confirmLabel={t('goal.finish')}
        loading={update.isPending}
        error={finishing && update.error ? t(planErrorKey(update.error, 'goal')) : null}
        onCancel={() => {
          update.reset();
          setFinishing(null);
        }}
        onConfirm={() => finishing && setGoalArchived(finishing, true, () => setFinishing(null))}
      />
    </>
  );
}

function GoalCard({ goal, lookups, onFinish }: { goal: Goal; lookups: Lookups; onFinish: () => void }) {
  const { t } = usePt();
  const current = useCurrentHousehold();
  const today = dayKey(new Date(), current.timezone);
  const status = goalStatus(goal, today);
  const account = lookups.account(goal.accountId);
  const whose = goal.memberId === null ? t('goal.whose.shared') : (lookups.member(goal.memberId)?.displayName ?? '…');
  const money = (v: number | bigint) => formatMoney(v, goal.currency);
  const canWrite = current.can('tx.write') && account && !account.archived;
  const canManage = current.can('plan.manage');
  const achieved = status.kind === 'achieved';
  return (
    <li className="rounded-2xl bg-surface px-4 py-4" aria-label={goal.title} data-achieved={achieved || undefined}>
      <div className="flex items-start gap-3">
        <span className={`inline-flex size-10 shrink-0 items-center justify-center rounded-full ${achieved ? 'bg-accent-soft text-accent' : 'bg-surface-muted text-ink-muted'}`}>
          <CategoryIcon icon={goal.icon} size={20} />
        </span>
        <div className="min-w-0 flex-1">
          <p className="truncate text-[17px] font-semibold">{goal.title}</p>
          <p className="truncate text-[13px] text-ink-muted">
            {whose} · {t('goal.account', { name: account?.name ?? '…' })}
          </p>
        </div>
        {canManage ? (
          <Link to={`/goals/${goal.id}/edit`} className={`-mr-2 -mt-1 ${iconButton}`} aria-label={t('plan.editLabel', { name: goal.title })}>
            <Pencil size={18} aria-hidden="true" />
          </Link>
        ) : null}
      </div>
      <div className="mt-3 flex items-baseline justify-between gap-3">
        <span className="font-semibold tabular">{t('goal.saved', { saved: money(goal.savedMinor), target: money(goal.targetMinor) })}</span>
        <span className="text-[14px] font-medium tabular">{t('goal.percent', { percent: goal.percent })}</span>
      </div>
      <div className="mt-2">
        <ProgressBar width={goal.percent} tone={achieved ? 'ok' : status.kind === 'overdue' ? 'over' : 'warn'} thick />
      </div>
      <div className="mt-2 flex flex-col gap-0.5 text-[13px]">
        {status.kind === 'achieved' ? (
          <>
            <span className="inline-flex items-center gap-1.5 font-medium text-accent">
              <CircleCheck size={16} aria-hidden="true" />
              {t('goal.achieved')}
            </span>
            <span className="text-ink-muted">{t('goal.achievedHint')}</span>
          </>
        ) : status.kind === 'onTrack' ? (
          <>
            <span className="font-medium text-ink tabular">{t('goal.monthly', { amount: money(status.monthly) })}</span>
            <span className="text-ink-muted">
              {t('goal.dueOn', { date: formatDay(t, status.dueOn, today) })} · <span className="tabular">{t('goal.left', { amount: money(status.missing) })}</span>
            </span>
          </>
        ) : status.kind === 'overdue' ? (
          <span className="font-medium text-danger tabular">{t('goal.overdue', { date: formatDay(t, status.dueOn, today), amount: money(status.missing) })}</span>
        ) : (
          <span className="text-ink-muted tabular">
            {t('goal.noDate')} · {t('goal.left', { amount: money(status.missing) })}
          </span>
        )}
      </div>
      {canWrite || (achieved && canManage) ? (
        <div className="mt-3 flex gap-2">
          {canWrite ? (
            <Link to={`/tx/new?type=transfer&to=${goal.accountId}`} className={buttonClass('secondary', false, 'flex-1')} aria-label={t('goal.addMoneyLabel', { name: goal.title })}>
              <ArrowLeftRight size={18} aria-hidden="true" />
              {t('goal.addMoney')}
            </Link>
          ) : null}
          {achieved && canManage ? (
            <Button className="flex-1" icon={<CircleCheck size={18} aria-hidden="true" />} onClick={onFinish}>
              {t('goal.finish')}
            </Button>
          ) : null}
        </div>
      ) : null}
    </li>
  );
}
