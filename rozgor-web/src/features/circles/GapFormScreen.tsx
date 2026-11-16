import { useRef, useState, type FormEvent } from 'react';
import { useNavigate, useParams } from 'react-router';
import { ArrowDown, ArrowUp } from 'lucide-react';
import type { Circle, GapPeriod } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { parseAmount } from '../../lib/amount';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { useCurrentHousehold } from '../households/current';
import { useCircle, useCreateGap } from './api';
import { NoCircleAccess } from './CirclesScreen';
import { circleErrorKey } from './errors';
import { QUEUE_MAX, buildGapCreate, remindOptions, defaultStart, type GapErrors, type GapFormState } from './gapModel';
import { useCt } from './i18n';
import { NOTE_MAX, TITLE_MAX, activeHouseholds, canUseCircles, defaultActing, isId, myCircleHouseholds } from './model';
import { NotFoundScreen, PrivacyNote } from './parts';

export function NewGapScreen() {
  const { t } = useCt();
  const { circleId } = useParams();
  const id = Number(circleId);
  const current = useCurrentHousehold();
  const allowed = canUseCircles(current.me.households);
  const circle = useCircle(allowed && isId(id) ? id : 0);
  if (!allowed) return <NoCircleAccess title={t('gap.newTitle')} />;
  if (!isId(id)) return <NotFoundScreen title={t('gap.newTitle')} />;
  if (circle.isPending) return <LoadingState />;
  if (circle.isError) return <ErrorState error={circle.error} />;
  if (circle.data.archived) {
    return (
      <>
        <ScreenHeader title={t('gap.newTitle')} back />
        <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
          {t('circle.err.archived')}
        </p>
      </>
    );
  }
  const mine = myCircleHouseholds(circle.data);
  const acting = defaultActing(mine, current.household.id);
  if (acting === null) return <NoCircleAccess title={t('gap.newTitle')} />;
  const initial: GapFormState = {
    title: '',
    householdId: acting,
    currency: current.me.households.find((h) => h.id === acting)?.baseCurrency ?? current.household.baseCurrency,
    contribution: '',
    period: 'monthly',
    startsOn: defaultStart(dayKey(new Date(), current.timezone)),
    remindDaysBefore: 3,
    note: '',
    queue: activeHouseholds(circle.data).map((h) => h.householdId).slice(0, QUEUE_MAX),
  };
  return <GapForm circle={circle.data} initial={initial} />;
}

const ERROR_KEY = {
  title: 'gap.err.title',
  contribution: 'gap.err.contribution',
  startsOn: 'gap.err.startsOn',
  day: 'gap.err.day',
  queue: 'gap.err.queue',
  note: 'gap.err.note',
  household: 'gap.err.queue',
} as const;

function GapForm({ circle, initial }: { circle: Circle; initial: GapFormState }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const current = useCurrentHousehold();
  const create = useCreateGap(circle.id);
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  // The currency follows the acting household until the user picks one.
  const [currencyTouched, setCurrencyTouched] = useState(false);
  // One request per tap: a double tap must not open two gaps.
  const busy = useRef(false);
  const set = (patch: Partial<GapFormState>) => setState((s) => ({ ...s, ...patch }));
  const choosable = activeHouseholds(circle);
  const mine = myCircleHouseholds(circle);
  const baseOf = (hid: number | null) => current.me.households.find((h) => h.id === hid)?.baseCurrency;
  const result = buildGapCreate(state);
  const shown: GapErrors = submitted ? result.errors : {};
  const currencies = [...new Set([state.currency, ...current.me.households.map((h) => h.baseCurrency), 'UZS', 'USD'])];
  const labelOf = (hid: number) => choosable.find((h) => h.householdId === hid)?.label ?? '…';
  const outside = choosable.filter((h) => !state.queue.includes(h.householdId));
  const parsed = parseAmount(state.contribution, state.currency);
  const perRound = parsed.ok && parsed.minor >= 1n && state.queue.length >= 2 ? parsed.minor * BigInt(state.queue.length - 1) : null;
  const button = 'inline-flex size-11 items-center justify-center rounded-full border border-line text-ink disabled:opacity-30';

  const toggle = (hid: number, on: boolean) =>
    setState((s) => ({ ...s, queue: on ? (s.queue.includes(hid) || s.queue.length >= QUEUE_MAX ? s.queue : [...s.queue, hid]) : s.queue.filter((x) => x !== hid) }));
  const move = (index: number, dir: -1 | 1) =>
    setState((s) => {
      const j = index + dir;
      if (j < 0 || j >= s.queue.length) return s;
      const queue = [...s.queue];
      [queue[index], queue[j]] = [queue[j]!, queue[index]!];
      return { ...s, queue };
    });

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busy.current) return;
    setSubmitted(true);
    if (!result.body) return haptic('error');
    busy.current = true;
    void create.mutateAsync(result.body).then(
      (gap) => {
        haptic('success');
        void navigate(`/circles/${circle.id}/gaps/${gap.id}`, { replace: true });
      },
      () => {
        busy.current = false;
        haptic('error');
      },
    );
  };

  return (
    <>
      <ScreenHeader title={t('gap.newTitle')} subtitle={circle.name} back />
      <form onSubmit={onSubmit} noValidate aria-label={t('gap.newTitle')} className="flex min-w-0 flex-col gap-5">
        <p className="px-1 text-[14px] text-ink-muted">{t('gap.intro')}</p>
        <Field
          label={t('gap.field.title')}
          placeholder={t('gap.field.titlePlaceholder')}
          value={state.title}
          maxLength={TITLE_MAX}
          autoComplete="off"
          onChange={(e) => set({ title: e.target.value })}
          error={shown.title ? t(ERROR_KEY.title) : null}
        />
        {mine.length > 1 ? (
          <ChipGroup
            label={t('gap.field.household')}
            value={state.householdId}
            onChange={(householdId) => set(currencyTouched ? { householdId } : { householdId, currency: baseOf(householdId) ?? state.currency, contribution: '' })}
            options={mine.map((h) => ({ value: h.householdId, label: h.label }))}
          />
        ) : null}

        <AmountInput
          label={t('gap.field.contribution')}
          value={state.contribution}
          onChange={(contribution) => set({ contribution })}
          currency={state.currency}
          size="normal"
          hint={perRound !== null ? `${t('gap.field.contributionHint')} ${t('gap.potPerRound', { amount: formatMoney(perRound, state.currency) })}` : t('gap.field.contributionHint')}
          error={shown.contribution ? t(ERROR_KEY.contribution) : null}
        />

        <ChipGroup<GapPeriod>
          label={t('gap.field.period')}
          value={state.period}
          onChange={(period) => set({ period, remindDaysBefore: Math.min(state.remindDaysBefore, Math.max(...remindOptions(period))) })}
          options={[
            { value: 'monthly', label: t('gap.period.monthly') },
            { value: 'weekly', label: t('gap.period.weekly') },
          ]}
        />

        <div className="grid grid-cols-2 gap-3">
          <Field
            label={t('gap.field.startsOn')}
            type="date"
            value={state.startsOn}
            onChange={(e) => set({ startsOn: e.target.value })}
            hint={t(state.period === 'monthly' ? 'gap.field.startsOnMonthly' : 'gap.field.startsOnWeekly')}
            error={shown.startsOn ? t(ERROR_KEY.startsOn) : shown.day ? t(ERROR_KEY.day) : null}
          />
          <SelectField
            label={t('gap.field.currency')}
            value={state.currency}
            onChange={(e) => {
              setCurrencyTouched(true);
              set({ currency: e.target.value, contribution: '' });
            }}
          >
            {currencies.map((c) => (
              <option key={c} value={c}>
                {c}
              </option>
            ))}
          </SelectField>
        </div>

        <SelectField label={t('gap.field.remind')} value={state.remindDaysBefore} onChange={(e) => set({ remindDaysBefore: Number(e.target.value) })}>
          {remindOptions(state.period).map((n) => (
            <option key={n} value={n}>
              {n === 0 ? t('gap.remind.zero') : t('gap.remind.option', { count: n })}
            </option>
          ))}
        </SelectField>

        <fieldset className="flex min-w-0 flex-col gap-2">
          <legend className="mb-1.5 px-1 text-[14px] font-medium text-ink">{t('gap.field.queue')}</legend>
          <p className="px-1 text-[13px] text-ink-muted">{t('gap.field.queueHint')}</p>
          <ol className="overflow-hidden rounded-2xl bg-surface" aria-label={t('gap.field.queue')}>
            {state.queue.map((hid, i) => {
              const name = labelOf(hid);
              return (
                <li key={hid} className="flex min-h-12 items-center gap-3 px-4 py-2 [&+&]:border-t [&+&]:border-line">
                  <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-3">
                    <input type="checkbox" checked onChange={(e) => toggle(hid, e.target.checked)} className="size-5 shrink-0 accent-[var(--accent)]" aria-label={name} />
                    <span className="w-6 shrink-0 text-right text-ink-muted tabular" aria-hidden="true">
                      {i + 1}.
                    </span>
                    <span className="truncate">{name}</span>
                  </label>
                  <span className="flex shrink-0 gap-1.5">
                    <button type="button" className={button} disabled={i === 0} onClick={() => move(i, -1)} aria-label={t('gap.queue.up', { label: name })}>
                      <ArrowUp size={18} aria-hidden="true" />
                    </button>
                    <button type="button" className={button} disabled={i === state.queue.length - 1} onClick={() => move(i, 1)} aria-label={t('gap.queue.down', { label: name })}>
                      <ArrowDown size={18} aria-hidden="true" />
                    </button>
                  </span>
                </li>
              );
            })}
          </ol>
          {outside.length > 0 ? (
            <ul className="overflow-hidden rounded-2xl bg-surface">
              {outside.map((h) => (
                <li key={h.householdId} className="flex min-h-12 items-center gap-3 px-4 py-2 [&+&]:border-t [&+&]:border-line">
                  <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-3">
                    <input type="checkbox" checked={false} onChange={(e) => toggle(h.householdId, e.target.checked)} className="size-5 shrink-0 accent-[var(--accent)]" aria-label={h.label} />
                    <span className="truncate text-ink-muted">{h.label}</span>
                  </label>
                </li>
              ))}
            </ul>
          ) : null}
          {shown.queue ? (
            <p role="alert" className="px-1 text-[13px] text-danger">
              {t(ERROR_KEY.queue)}
            </p>
          ) : null}
        </fieldset>

        <Field
          label={t('gap.field.note')}
          value={state.note}
          maxLength={NOTE_MAX}
          autoComplete="off"
          onChange={(e) => set({ note: e.target.value })}
          error={shown.note ? t(ERROR_KEY.note) : null}
        />
        <PrivacyNote t={t}>
          <p>{t('pot.privacyHint')}</p>
        </PrivacyNote>

        {create.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(circleErrorKey(create.error, 'gap'))}
          </p>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={create.isPending} className="min-h-12 text-[16px]">
            {t('gap.create')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}
