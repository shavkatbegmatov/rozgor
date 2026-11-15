import { useState, type FormEvent } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router';
import { ArrowDownLeft, ArrowUpRight } from 'lucide-react';
import { useProperties, useRecurringRules, useUtilityServices } from '../../api/utilities';
import type { RecurringFrequency, RecurringRule } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import { formatDay, monthName } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup, Segmented, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { useCurrentHousehold } from '../households/current';
import { CategoryPicker } from '../transactions/formParts';
import { useLookups, type Lookups } from '../transactions/lookups';
import { activeServices } from './due';
import { utilErrorKey } from './errors';
import { useUt, type UtilKey } from './i18n';
import { useCreateRule, useUpdateRule } from './mutations';
import { buildRuleCreateBody, buildRulePatch, firstDueOn, ruleCurrency, ruleStateFrom, TITLE_MAX, type RuleContext, type RuleErrorCode, type RuleFormState } from './recurring';
import { DayOfMonthSelect } from './parts';
import { describeSchedule, ISO_WEEKDAY_KEY } from './scheduleText';
import { NoAccess } from './ServiceFormScreen';

const ERROR_KEY: Record<RuleErrorCode, UtilKey> = {
  required: 'util.err.required',
  too_long: 'util.err.tooLong',
  kind_mismatch: 'tx.err.kindMismatch',
  archived: 'tx.err.categoryArchived',
  positive: 'amount.err.positive',
  invalid: 'amount.err.invalid',
  too_precise: 'amount.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
};

export function NewRuleScreen() {
  const { t } = useUt();
  const [params] = useSearchParams();
  const current = useCurrentHousehold();
  const lookups = useLookups();
  if (!current.can('utilities.manage')) return <NoAccess title={t('rec.new')} t={t} />;
  if (lookups.error) return <ErrorState error={lookups.error} />;
  if (lookups.isPending) return <LoadingState />;
  const kind = params.get('kind') === 'income' ? 'income' : 'expense';
  const serviceParam = Number(params.get('service'));
  const initial: RuleFormState = {
    title: '',
    kind,
    fixed: true,
    amount: '',
    accountId: null,
    categoryId: null,
    memberId: current.household.myMemberId,
    schedule: { frequency: 'monthly', weekday: 1, dayOfMonth: Math.min(Number(dayKey(new Date(), current.timezone).slice(8, 10)), 28), month: 1 },
    remindDaysBefore: 1,
    utilityServiceId: Number.isSafeInteger(serviceParam) && serviceParam > 0 ? serviceParam : null,
  };
  return <RuleForm original={null} initial={initial} lookups={lookups} />;
}

export function EditRuleScreen() {
  const { t } = useUt();
  const { ruleId } = useParams();
  const id = Number(ruleId);
  const current = useCurrentHousehold();
  const lookups = useLookups();
  const rules = useRecurringRules(current.household.id);
  if (!current.can('utilities.manage')) return <NoAccess title={t('rec.edit')} t={t} />;
  const error = lookups.error ?? rules.error;
  if (error) return <ErrorState error={error} />;
  if (lookups.isPending || !rules.data) return <LoadingState />;
  const rule = rules.data.find((r) => r.id === id);
  if (!rule) {
    return (
      <>
        <ScreenHeader title={t('rec.edit')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }
  return <RuleForm key={rule.id} original={rule} initial={ruleStateFrom(rule)} lookups={lookups} />;
}

const FREQUENCIES: readonly RecurringFrequency[] = ['weekly', 'monthly', 'yearly'];
const FREQUENCY_KEY: Record<RecurringFrequency, UtilKey> = { weekly: 'rec.freq.weekly', monthly: 'rec.freq.monthly', yearly: 'rec.freq.yearly' };

function RuleForm({ original, initial, lookups }: { original: RecurringRule | null; initial: RuleFormState; lookups: Lookups }) {
  const { t } = useUt();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const hid = household.id;
  const goBack = useGoBack('/recurring');
  const services = useUtilityServices(hid);
  const properties = useProperties(hid);
  const create = useCreateRule(hid);
  const update = useUpdateRule(hid);
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  const set = (patch: Partial<RuleFormState>) => setState((s) => ({ ...s, ...patch }));
  const setSchedule = (patch: Partial<RuleFormState['schedule']>) => setState((s) => ({ ...s, schedule: { ...s.schedule, ...patch } }));
  const today = dayKey(new Date(), timezone);
  const ctx: RuleContext = { accounts: lookups.accounts, categories: lookups.categories, baseCurrency: household.baseCurrency, today };
  const currency = ruleCurrency(state, ctx, original);
  const { errors } = original ? buildRulePatch(original, state, ctx) : buildRuleCreateBody(state, ctx);
  const shown = submitted ? errors : {};
  const err = (field: keyof typeof errors) => (shown[field] ? t(ERROR_KEY[shown[field]]) : null);
  const pending = create.isPending || update.isPending;
  const mutationError = original ? update.error : create.error;
  const title = original ? t('rec.edit') : t('rec.new');
  const live = activeServices(services.data ?? [], properties.data ?? []);
  // A rule still linked to a service that was archived (or whose property was): shown as it is.
  const linkedArchived = state.utilityServiceId !== null && !live.some((s) => s.id === state.utilityServiceId) ? services.data?.find((s) => s.id === state.utilityServiceId) : undefined;
  const propertyName = (id: number) => properties.data?.find((p) => p.id === id)?.name ?? '';
  const first = firstDueOn(state.schedule, today);
  const accounts = lookups.accounts.filter((a) => !a.archived || a.id === state.accountId);

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (pending) return;
    setSubmitted(true);
    if (!original) {
      const { body } = buildRuleCreateBody(state, ctx);
      if (!body) return haptic('error');
      void create.mutateAsync(body).then(
        () => {
          haptic('success');
          void navigate('/recurring', { replace: true });
        },
        () => haptic('error'),
      );
      return;
    }
    const { body } = buildRulePatch(original, state, ctx);
    if (!body) return haptic('error');
    if (Object.keys(body).length === 0) return goBack();
    void update.mutateAsync({ id: original.id, body }).then(
      () => {
        haptic('success');
        goBack();
      },
      () => haptic('error'),
    );
  };

  return (
    <>
      <ScreenHeader title={title} back />
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex min-w-0 flex-col gap-5">
        <Segmented
          label={t('rec.kind')}
          value={state.kind}
          onChange={(kind) => set({ kind, categoryId: null, utilityServiceId: kind === 'income' ? null : state.utilityServiceId })}
          options={[
            { value: 'expense', label: t('rec.kind.expense'), icon: <ArrowUpRight size={16} aria-hidden="true" /> },
            { value: 'income', label: t('rec.kind.income'), icon: <ArrowDownLeft size={16} aria-hidden="true" /> },
          ]}
        />
        <Field label={t('rec.titleLabel')} placeholder={t(state.kind === 'income' ? 'rec.titlePlaceholderIncome' : 'rec.titlePlaceholder')} value={state.title} onChange={(e) => set({ title: e.target.value })} maxLength={TITLE_MAX} autoComplete="off" error={err('title')} />

        <div className="flex flex-col gap-3">
          <Segmented
            label={t('rec.amountMode')}
            value={state.fixed ? 'fixed' : 'variable'}
            onChange={(mode) => set({ fixed: mode === 'fixed' })}
            options={[
              { value: 'fixed', label: t('rec.amountMode.fixed') },
              { value: 'variable', label: t('rec.amountMode.variable') },
            ]}
          />
          {state.fixed ? (
            <AmountInput label={t('tx.amount')} value={state.amount} onChange={(amount) => set({ amount })} currency={currency} size="normal" error={err('amount')} />
          ) : (
            <p className="px-1 text-[13px] text-ink-muted">{t('rec.variableHint')}</p>
          )}
        </div>

        <CategoryPicker kind={state.kind} categories={lookups.categories} value={state.categoryId} onChange={(categoryId) => set({ categoryId })} error={err('category')} />

        <ChipGroup
          label={t('rec.account')}
          value={state.accountId ?? 0}
          onChange={(id) => set({ accountId: id === 0 ? null : id })}
          options={[{ value: 0, label: t('rec.accountAsk') }, ...accounts.map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }))]}
        />

        {lookups.members.length > 1 ? (
          <ChipGroup
            label={t('rec.member')}
            value={state.memberId}
            onChange={(memberId) => set({ memberId })}
            options={lookups.members.filter((m) => m.role !== 'child').map((m) => ({ value: m.id, label: m.isMe ? t('tx.memberMe', { name: m.displayName }) : m.displayName }))}
          />
        ) : null}

        <fieldset className="flex min-w-0 flex-col gap-3">
          <legend className="mb-1.5 px-1 text-[14px] font-medium text-ink">{t('rec.schedule')}</legend>
          <Segmented label={t('rec.schedule')} value={state.schedule.frequency} onChange={(frequency) => setSchedule({ frequency })} options={FREQUENCIES.map((f) => ({ value: f, label: t(FREQUENCY_KEY[f]) }))} />
          {state.schedule.frequency === 'weekly' ? (
            <ChipGroup
              label={t('rec.weekday')}
              value={state.schedule.weekday}
              onChange={(weekday) => setSchedule({ weekday })}
              options={[1, 2, 3, 4, 5, 6, 7].map((d) => ({ value: d, label: t(ISO_WEEKDAY_KEY[d]!) }))}
            />
          ) : null}
          {state.schedule.frequency === 'yearly' ? (
            <SelectField label={t('rec.month')} value={state.schedule.month} onChange={(e) => setSchedule({ month: Number(e.target.value) })}>
              {Array.from({ length: 12 }, (_, i) => i + 1).map((m) => (
                <option key={m} value={m}>
                  {monthName(t, m)}
                </option>
              ))}
            </SelectField>
          ) : null}
          {state.schedule.frequency !== 'weekly' ? (
            <DayOfMonthSelect
              t={t}
              required
              label={t('rec.dayOfMonth')}
              hint={t('rec.dayHint')}
              value={Number.isInteger(state.schedule.dayOfMonth) && state.schedule.dayOfMonth >= 1 ? state.schedule.dayOfMonth : null}
              onChange={(day) => day !== null && setSchedule({ dayOfMonth: day })}
              error={shown.day ? t('util.err.dayRequired') : null}
            />
          ) : null}
          <p className="px-1 text-[13px] text-ink-muted">
            {describeSchedule(t, state.schedule)} · {original && state.schedule === initial.schedule ? t('rec.nextOn', { date: formatDay(t, original.nextDueOn, today) }) : t('rec.firstOn', { date: formatDay(t, first, today) })}
          </p>
        </fieldset>

        <SelectField label={t('rec.remind')} value={state.remindDaysBefore} onChange={(e) => set({ remindDaysBefore: Number(e.target.value) })}>
          {Array.from({ length: 8 }, (_, d) => (
            <option key={d} value={d}>
              {d === 0 ? t('rec.remind.0') : t('rec.remind.n', { days: d })}
            </option>
          ))}
        </SelectField>

        {state.kind === 'expense' && (live.length > 0 || linkedArchived) ? (
          <SelectField label={t('rec.service')} value={state.utilityServiceId ?? ''} onChange={(e) => set({ utilityServiceId: e.target.value ? Number(e.target.value) : null })}>
            <option value="">{t('rec.serviceNone')}</option>
            {linkedArchived ? <option value={linkedArchived.id}>{t('rec.serviceArchived', { name: linkedArchived.name, property: propertyName(linkedArchived.propertyId) })}</option> : null}
            {live.map((s) => (
              <option key={s.id} value={s.id}>
                {`${s.name} · ${propertyName(s.propertyId)}`}
              </option>
            ))}
          </SelectField>
        ) : null}

        {mutationError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(utilErrorKey(mutationError, 'rule'))}
          </p>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={pending} className="min-h-12 text-[16px]">
            {t('common.save')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}
