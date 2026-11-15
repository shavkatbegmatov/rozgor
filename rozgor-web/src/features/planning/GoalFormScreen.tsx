import { useRef, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router';
import type { Account, AccountType, Goal } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import { minorToInput } from '../../lib/amount';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { CategoryIcon } from '../../ui/CategoryIcon';
import { AmountInput, ChipGroup, Segmented, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { AccountIcon } from '../accounts/AccountIcon';
import { ACCOUNT_TYPES, ACCOUNT_TYPE_LABEL } from '../accounts/grouping';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { useCreateGoal, useGoals, useUpdateGoal } from './api';
import { planErrorKey } from './errors';
import {
  ACCOUNT_NAME_MAX,
  GOAL_ICONS,
  GOAL_TITLE_MAX,
  accountsWithGoal,
  buildGoalCreate,
  buildGoalPatch,
  goalCurrency,
  type GoalErrors,
  type GoalFormState,
} from './goalModel';
import { usePt, type PlanKey } from './i18n';

export function NewGoalScreen() {
  const { t } = usePt();
  const current = useCurrentHousehold();
  const lookups = useLookups();
  const goals = useGoals(current.household.id);
  if (!current.can('plan.manage')) return <NoPlanAccess title={t('goal.new')} />;
  if (lookups.error ?? goals.error) return <ErrorState error={lookups.error ?? goals.error} />;
  if (lookups.isPending || goals.isPending) return <LoadingState />;
  const initial: GoalFormState = {
    title: '',
    icon: 'coins',
    target: '',
    targetOn: '',
    memberId: null,
    accountMode: 'new',
    accountId: null,
    newName: '',
    newType: 'cash',
    newCurrency: current.household.baseCurrency,
  };
  return <GoalForm original={null} initial={initial} lookups={lookups} goals={goals.data} />;
}

export function EditGoalScreen() {
  const { t } = usePt();
  const { goalId } = useParams();
  const id = Number(goalId);
  const current = useCurrentHousehold();
  const lookups = useLookups();
  const goals = useGoals(current.household.id, true);
  if (!current.can('plan.manage')) return <NoPlanAccess title={t('goal.editTitle')} />;
  if (lookups.error ?? goals.error) return <ErrorState error={lookups.error ?? goals.error} />;
  if (lookups.isPending || goals.isPending) return <LoadingState />;
  const goal = goals.data.find((g) => g.id === id);
  if (!goal) {
    return (
      <>
        <ScreenHeader title={t('goal.editTitle')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }
  const initial: GoalFormState = {
    title: goal.title,
    icon: goal.icon,
    target: minorToInput(goal.targetMinor, goal.currency),
    targetOn: goal.targetOn ?? '',
    memberId: goal.memberId,
    accountMode: 'existing',
    accountId: goal.accountId,
    newName: '',
    newType: 'cash',
    newCurrency: goal.currency,
  };
  return <GoalForm key={goal.id} original={goal} initial={initial} lookups={lookups} goals={goals.data} />;
}

function NoPlanAccess({ title }: { title: string }) {
  return (
    <>
      <ScreenHeader title={title} back />
      <ErrorState messageKey="error.forbidden" />
    </>
  );
}

const ERROR_KEY: Record<string, PlanKey> = {
  required: 'goal.err.title',
  too_long: 'goal.err.titleLong',
};

function fieldError(t: (k: PlanKey) => string, field: keyof GoalErrors, errors: GoalErrors): string | null {
  const code = errors[field];
  if (!code) return null;
  if (field === 'title') return t(ERROR_KEY[code] ?? 'goal.err.title');
  if (field === 'target') return t('goal.err.target');
  if (field === 'targetOn') return t('goal.err.date');
  if (field === 'account') return t('goal.err.account');
  return t('goal.err.newName');
}

function GoalForm({ original, initial, lookups, goals }: { original: Goal | null; initial: GoalFormState; lookups: Lookups; goals: readonly Goal[] }) {
  const { t } = usePt();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const goBack = useGoBack('/goals');
  const create = useCreateGoal(household.id);
  const update = useUpdateGoal(household.id);
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  // One request per save: a double tap must not create two goals (or two savings accounts).
  const busy = useRef(false);
  const set = (patch: Partial<GoalFormState>) => setState((s) => ({ ...s, ...patch }));
  const today = dayKey(new Date(), timezone);
  const taken = accountsWithGoal(goals, original?.id);
  const active = lookups.accounts.filter((a) => !a.archived || a.id === original?.accountId);
  // Editing: only accounts in the goal's currency (contract: GoalUpdate.accountId).
  const pickable = original ? active.filter((a) => a.currency === original.currency) : active;
  const currencies = [...new Set([household.baseCurrency, ...active.map((a) => a.currency)])];
  const currency = original?.currency ?? goalCurrency(state, lookups.accounts, household.baseCurrency);
  const result = original ? buildGoalPatch(original, state, lookups.accounts) : buildGoalCreate(state, lookups.accounts, household.baseCurrency);
  const shown = submitted ? result.errors : {};
  const err = (field: keyof GoalErrors) => fieldError(t, field, shown);
  const pending = create.isPending || update.isPending;
  const mutationError = original ? update.error : create.error;
  const title = original ? t('goal.editTitle') : t('goal.new');

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busy.current) return;
    setSubmitted(true);
    if (!result.body) return haptic('error');
    if (original && Object.keys(result.body).length === 0) return goBack();
    busy.current = true;
    const request = original ? update.mutateAsync({ id: original.id, body: result.body }) : create.mutateAsync(buildGoalCreate(state, lookups.accounts, household.baseCurrency).body!);
    void request.then(
      () => {
        haptic('success');
        if (original) goBack();
        else void navigate('/goals', { replace: true });
      },
      () => {
        busy.current = false;
        haptic('error');
      },
    );
  };

  const accountLabel = (a: Account) => (taken.has(a.id) ? t('goal.field.accountTaken', { name: a.name }) : `${a.name} · ${formatMoney(a.balanceMinor, a.currency)}`);

  return (
    <>
      <ScreenHeader title={title} back />
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex min-w-0 flex-col gap-5">
        <Field
          label={t('goal.field.title')}
          placeholder={t('goal.field.titlePlaceholder')}
          value={state.title}
          onChange={(e) => set({ title: e.target.value })}
          maxLength={GOAL_TITLE_MAX}
          autoComplete="off"
          error={err('title')}
        />
        <ChipGroup
          label={t('goal.field.icon')}
          value={state.icon}
          onChange={(icon) => set({ icon })}
          options={GOAL_ICONS.map((icon) => ({ value: icon, label: <CategoryIcon icon={icon} size={20} />, ariaLabel: icon }))}
        />

        {!original ? (
          <fieldset className="flex min-w-0 flex-col gap-3">
            <legend className="mb-1.5 px-1 text-[14px] font-medium text-ink">{t('goal.field.account')}</legend>
            <Segmented
              label={t('goal.field.account')}
              value={state.accountMode}
              onChange={(accountMode) => set({ accountMode })}
              options={[
                { value: 'new', label: t('goal.field.accountNew') },
                { value: 'existing', label: t('goal.field.accountExisting') },
              ]}
            />
            {state.accountMode === 'existing' ? (
              <AccountSelect t={t} accounts={pickable} taken={taken} value={state.accountId} onChange={(accountId) => set({ accountId })} label={accountLabel} error={err('account')} />
            ) : (
              <>
                <Field
                  label={t('goal.field.newName')}
                  placeholder={state.title.trim() ? t('goal.field.newNameDefault', { title: state.title.trim() }) : undefined}
                  value={state.newName}
                  onChange={(e) => set({ newName: e.target.value })}
                  onFocus={() => {
                    if (!state.newName && state.title.trim()) set({ newName: t('goal.field.newNameDefault', { title: state.title.trim() }).slice(0, ACCOUNT_NAME_MAX) });
                  }}
                  maxLength={ACCOUNT_NAME_MAX}
                  autoComplete="off"
                  error={err('newName')}
                />
                <ChipGroup
                  label={t('goal.field.newType')}
                  value={state.newType}
                  onChange={(newType: AccountType) => set({ newType })}
                  options={ACCOUNT_TYPES.map((type) => ({ value: type, label: t(ACCOUNT_TYPE_LABEL[type]), icon: <AccountIcon type={type} size={28} /> }))}
                />
                {currencies.length > 1 ? (
                  <SelectField label={t('goal.field.newCurrency')} value={state.newCurrency} onChange={(e) => set({ newCurrency: e.target.value })}>
                    {currencies.map((c) => (
                      <option key={c} value={c}>
                        {c}
                      </option>
                    ))}
                  </SelectField>
                ) : null}
                <p className="px-1 text-[13px] text-ink-muted">{t('goal.field.newHint')}</p>
              </>
            )}
          </fieldset>
        ) : (
          <div className="flex flex-col gap-1.5">
            <AccountSelect t={t} accounts={pickable} taken={taken} value={state.accountId} onChange={(accountId) => set({ accountId })} label={accountLabel} error={err('account')} />
            <p className="px-1 text-[13px] text-ink-muted">{t('goal.field.accountOtherCurrency', { currency: original.currency })}</p>
          </div>
        )}

        <AmountInput label={t('goal.field.target')} value={state.target} onChange={(target) => set({ target })} currency={currency} size="normal" error={err('target')} />

        <Field
          label={t('goal.field.date')}
          hint={t('goal.field.dateHint')}
          type="date"
          min={original ? undefined : today}
          value={state.targetOn}
          onChange={(e) => set({ targetOn: e.target.value })}
          error={err('targetOn')}
        />

        <ChipGroup
          label={t('goal.field.whose')}
          value={state.memberId ?? 0}
          onChange={(id) => set({ memberId: id === 0 ? null : id })}
          options={[{ value: 0, label: t('goal.whose.shared') }, ...lookups.members.map((m) => ({ value: m.id, label: m.isMe ? t('tx.memberMe', { name: m.displayName }) : m.displayName }))]}
        />

        <p className="px-1 text-[13px] text-ink-muted">{t('goal.explain')}</p>

        {mutationError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(planErrorKey(mutationError, 'goal'))}
          </p>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={pending} className="min-h-12 text-[16px]">
            {original ? t('common.save') : t('goal.create')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}

function AccountSelect({
  t,
  accounts,
  taken,
  value,
  onChange,
  label,
  error,
}: {
  t: (k: PlanKey) => string;
  accounts: readonly Account[];
  taken: ReadonlySet<number>;
  value: number | null;
  onChange: (id: number | null) => void;
  label: (a: Account) => string;
  error: string | null;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <SelectField label={t('goal.field.accountExisting')} value={value ?? ''} onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)} aria-invalid={error ? true : undefined}>
        <option value="">{t('goal.field.accountPick')}</option>
        {accounts.map((a) => (
          <option key={a.id} value={a.id} disabled={taken.has(a.id)}>
            {label(a)}
          </option>
        ))}
      </SelectField>
      {error ? (
        <p role="alert" className="px-1 text-[13px] text-danger">
          {error}
        </p>
      ) : null}
    </div>
  );
}
