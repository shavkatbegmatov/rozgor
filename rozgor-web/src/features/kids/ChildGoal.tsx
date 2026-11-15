import { useState, type FormEvent } from 'react';
import { Link, useParams } from 'react-router';
import { Pencil, Plus, Target } from 'lucide-react';
import { ApiError } from '../../api/errors';
import { useAccounts } from '../../api/ledger';
import type { Account, Goal, GoalCreate, GoalUpdate } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { minorToInput, minorToNumber, parseAmount } from '../../lib/amount';
import { errorKey } from '../../lib/errorMessage';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { CategoryIcon } from '../../ui/CategoryIcon';
import { AmountInput, ChipGroup } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { Section } from '../../ui/Section';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { useCreateGoal, useGoals, useUpdateGoal } from '../planning/api';
import { GOAL_TITLE_MAX } from '../planning/goalModel';
import { GoalProgress } from './ChildHome';
import { KID_GOAL_ICONS, walletGoals, walletOf } from './model';

/** The child's goals on their own accounts, and a way to add one where an account is still free. */
export function ChildGoalScreen() {
  const { t } = useT();
  const { household } = useCurrentHousehold();
  const accounts = useAccounts(household.id);
  const goals = useGoals(household.id);
  if (accounts.isError || goals.isError) return <ErrorState error={accounts.error ?? goals.error} />;
  if (accounts.isPending || goals.isPending) return <LoadingState />;
  const wallet = walletOf(accounts.data, household.myMemberId);
  const mine = walletGoals(goals.data, wallet);
  const free = freeAccounts(wallet, goals.data);
  if (wallet.length === 0) {
    return (
      <>
        <ScreenHeader title={t('kids.nav.goal')} />
        <div className="flex flex-col items-center gap-3 rounded-2xl bg-surface px-6 py-8 text-center">
          <Target size={36} className="text-ink-muted" aria-hidden="true" />
          <p className="text-ink-muted">{t('kids.goal.noWallet')}</p>
        </div>
      </>
    );
  }
  return (
    <>
      <ScreenHeader title={t('kids.nav.goal')} />
      {mine.length === 0 ? (
        <div className="mb-6 flex flex-col items-center gap-3 rounded-2xl bg-surface px-6 py-8 text-center">
          <Target size={36} className="text-accent" aria-hidden="true" />
          <p className="text-[17px] font-medium">{t('kids.goal.noneTitle')}</p>
          <p className="text-ink-muted">{t('kids.goal.noneBody')}</p>
        </div>
      ) : (
        <Section>
          {mine.map((g) => (
            <div key={g.id} className="flex items-center [&+&]:border-t [&+&]:border-line">
              <div className="min-w-0 flex-1">
                <GoalProgress goal={g} />
              </div>
              <Link to={`/goal/${g.id}/edit`} aria-label={t('kids.goal.editLabel', { title: g.title })} className="mr-2 inline-flex size-11 items-center justify-center rounded-full text-ink-muted hover:bg-surface-muted">
                <Pencil size={18} aria-hidden="true" />
              </Link>
            </div>
          ))}
        </Section>
      )}
      {free.length > 0 ? (
        <Link to="/goal/new" className={buttonClass(mine.length === 0 ? 'primary' : 'secondary', true, 'min-h-12')}>
          <Plus size={18} aria-hidden="true" />
          {t('kids.goal.add')}
        </Link>
      ) : null}
      <p className="mt-4 px-1 text-[14px] text-ink-muted">{t('kids.goal.hint')}</p>
    </>
  );
}

function freeAccounts(wallet: readonly Account[], goals: readonly Goal[], keep?: number): Account[] {
  const taken = new Set(goals.filter((g) => !g.archived && g.id !== keep).map((g) => g.accountId));
  return wallet.filter((a) => !taken.has(a.id));
}

export function ChildGoalFormScreen() {
  const { t } = useT();
  const params = useParams();
  const { household } = useCurrentHousehold();
  const accounts = useAccounts(household.id);
  const goals = useGoals(household.id);
  const editingId = params.goalId ? Number(params.goalId) : null;
  if (accounts.isError || goals.isError) return <ErrorState error={accounts.error ?? goals.error} />;
  if (accounts.isPending || goals.isPending) return <LoadingState />;
  const wallet = walletOf(accounts.data, household.myMemberId);
  const original = editingId !== null ? walletGoals(goals.data, wallet).find((g) => g.id === editingId) : undefined;
  if (editingId !== null && !original) {
    return (
      <>
        <ScreenHeader title={t('kids.goal.edit')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }
  return <ChildGoalForm key={original?.id ?? 'new'} original={original ?? null} accounts={freeAccounts(wallet, goals.data, original?.id)} />;
}

interface GoalState {
  title: string;
  target: string;
  icon: string;
  accountId: number | null;
  targetOn: string;
}

function ChildGoalForm({ original, accounts }: { original: Goal | null; accounts: readonly Account[] }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const goBack = useGoBack('/goal');
  const create = useCreateGoal(household.id);
  const update = useUpdateGoal(household.id);
  const [confirmClose, setConfirmClose] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [state, setState] = useState<GoalState>(() => ({
    title: original?.title ?? '',
    target: original ? minorToInput(original.targetMinor, original.currency) : '',
    icon: original?.icon ?? 'gift',
    accountId: original?.accountId ?? accounts[accounts.length - 1]?.id ?? null,
    targetOn: original?.targetOn ?? '',
  }));
  const set = (patch: Partial<GoalState>) => setState((s) => ({ ...s, ...patch }));
  const account = accounts.find((a) => a.id === state.accountId);
  const currency = original?.currency ?? account?.currency ?? household.baseCurrency;
  const parsed = parseAmount(state.target, currency);
  const errors: Partial<Record<'title' | 'target' | 'account', MessageKey>> = {};
  if (!state.title.trim()) errors.title = 'kids.goal.err.title';
  if (!parsed.ok || parsed.minor <= 0n) errors.target = 'kids.goal.err.target';
  if (!account) errors.account = 'tx.err.accountRequired';
  const err = (field: keyof typeof errors) => (submitted && errors[field] ? t(errors[field]) : null);
  const mutation = original ? update : create;

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    setSubmitted(true);
    if (Object.keys(errors).length > 0 || !parsed.ok || !account) return haptic('error');
    const targetMinor = minorToNumber(parsed.minor);
    const done = () => {
      haptic('success');
      goBack();
    };
    if (!original) {
      const body: GoalCreate = { title: state.title.trim(), icon: state.icon, targetMinor, accountId: account.id, memberId: household.myMemberId };
      if (state.targetOn) body.targetOn = state.targetOn;
      void create.mutateAsync(body).then(done, () => haptic('error'));
      return;
    }
    const patch: GoalUpdate = {};
    if (state.title.trim() !== original.title) patch.title = state.title.trim();
    if (state.icon !== original.icon) patch.icon = state.icon;
    if (targetMinor !== original.targetMinor) patch.targetMinor = targetMinor;
    if (account.id !== original.accountId) patch.accountId = account.id;
    if ((state.targetOn || null) !== original.targetOn) patch.targetOn = state.targetOn || null;
    if (Object.keys(patch).length === 0) return goBack();
    void update.mutateAsync({ id: original.id, body: patch }).then(done, () => haptic('error'));
  };

  const title = original ? t('kids.goal.edit') : t('kids.goal.add');
  return (
    <>
      <ScreenHeader title={title} back />
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex flex-col gap-5">
        <Field label={t('kids.goal.title')} placeholder={t('kids.goal.titlePlaceholder')} value={state.title} onChange={(e) => set({ title: e.target.value })} maxLength={GOAL_TITLE_MAX} autoComplete="off" error={err('title')} />
        <ChipGroup
          label={t('kids.goal.icon')}
          value={state.icon}
          onChange={(icon) => set({ icon })}
          options={KID_GOAL_ICONS.map((icon) => ({ value: icon, label: <CategoryIcon icon={icon} size={22} />, ariaLabel: t(`kids.icon.${icon}`) }))}
        />
        <AmountInput label={t('kids.goal.target')} value={state.target} onChange={(target) => set({ target })} currency={currency} error={err('target')} />
        {accounts.length > 1 || !original ? (
          <ChipGroup
            label={t('kids.goal.account')}
            value={state.accountId}
            onChange={(accountId) => set({ accountId })}
            options={accounts.filter((a) => !original || a.currency === original.currency).map((a) => ({ value: a.id, label: a.name }))}
          />
        ) : null}
        {err('account') ? (
          <p role="alert" className="-mt-3 px-1 text-[13px] text-danger">
            {err('account')}
          </p>
        ) : null}
        <Field label={t('kids.goal.until')} hint={t('kids.goal.untilHint')} type="date" value={state.targetOn} onChange={(e) => set({ targetOn: e.target.value })} />
        {mutation.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(mutation.error instanceof ApiError && mutation.error.code === 'conflict' ? 'kids.goal.err.taken' : errorKey(mutation.error))}
          </p>
        ) : null}
        {original ? (
          <Button variant="danger" onClick={() => setConfirmClose(true)}>
            {t('kids.goal.close')}
          </Button>
        ) : null}
        <StickyActions>
          <Button type="submit" block loading={mutation.isPending} className="min-h-14 text-[17px]">
            {t('common.save')}
          </Button>
        </StickyActions>
      </form>
      {original ? (
        <ConfirmDialog
          open={confirmClose}
          title={t('kids.goal.closeTitle', { title: original.title })}
          body={t('kids.goal.closeBody')}
          confirmLabel={t('kids.goal.close')}
          loading={update.isPending}
          error={update.isError ? t(errorKey(update.error)) : null}
          onCancel={() => setConfirmClose(false)}
          onConfirm={() =>
            void update.mutateAsync({ id: original.id, body: { archived: true } }).then(
              () => {
                haptic('success');
                setConfirmClose(false);
                goBack();
              },
              () => haptic('error'),
            )
          }
        />
      ) : null}
    </>
  );
}
