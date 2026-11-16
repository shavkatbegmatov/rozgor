import { useRef, useState, type FormEvent } from 'react';
import { Navigate, useNavigate, useParams, useSearchParams } from 'react-router';
import { Minus, Plus } from 'lucide-react';
import type { Circle, PotCreate, PotDetail } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import { dayKey } from '../../lib/dates';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { CheckRow } from '../transactions/formParts';
import { useCurrentHousehold } from '../households/current';
import { useCircle, useCreatePot, usePot, useUpdatePot } from './api';
import { NoCircleAccess } from './CirclesScreen';
import { circleErrorKey } from './errors';
import { useCt, type CT } from './i18n';
import { NOTE_MAX, TITLE_MAX, WEIGHT_MAX, activeHouseholds, buildPotCreate, buildPotUpdate, canManagePot, canUseCircles, defaultActing, isId, myCircleHouseholds, potFormFrom, type PotErrors, type PotFormState } from './model';
import { NotFoundScreen } from './parts';

export function NewPotScreen() {
  const { t } = useCt();
  const { circleId } = useParams();
  const [query] = useSearchParams();
  const id = Number(circleId);
  const current = useCurrentHousehold();
  const allowed = canUseCircles(current.me.households);
  const circle = useCircle(allowed && isId(id) ? id : 0);
  if (!allowed) return <NoCircleAccess title={t('pot.newTitle')} />;
  if (!isId(id)) return <NotFoundScreen title={t('pot.newTitle')} />;
  if (circle.isPending) return <LoadingState />;
  if (circle.isError) return <ErrorState error={circle.error} />;
  if (circle.data.archived) return <ReadOnly title={t('pot.newTitle')} messageKey="circle.err.archived" />;
  const mine = myCircleHouseholds(circle.data);
  const acting = defaultActing(mine, current.household.id);
  if (acting === null) return <NoCircleAccess title={t('pot.newTitle')} />;
  const base = current.me.households.find((h) => h.id === acting)?.baseCurrency ?? current.household.baseCurrency;
  const members: Record<number, number> = {};
  for (const h of activeHouseholds(circle.data)) members[h.householdId] = 1;
  const initial: PotFormState = {
    kind: query.get('kind') === 'fund' ? 'fund' : 'event',
    title: '',
    householdId: acting,
    currency: base,
    startsOn: dayKey(new Date(), current.timezone),
    note: '',
    members,
    unequal: false,
    custodianId: null,
    monthly: '',
  };
  return <PotForm circle={circle.data} original={null} initial={initial} />;
}

export function EditPotScreen() {
  const { t } = useCt();
  const { circleId, potId } = useParams();
  const id = Number(circleId);
  const pid = Number(potId);
  const current = useCurrentHousehold();
  const allowed = canUseCircles(current.me.households);
  const valid = isId(id) && isId(pid);
  const circle = useCircle(allowed && valid ? id : 0);
  const pot = usePot(id, allowed && valid ? pid : 0);
  if (!allowed) return <NoCircleAccess title={t('pot.editTitle')} />;
  if (!valid) return <NotFoundScreen title={t('pot.editTitle')} />;
  if (circle.isPending || pot.isPending) return <LoadingState />;
  if (circle.isError || pot.isError) return <ErrorState error={circle.error ?? pot.error} />;
  if (pot.data.kind === 'gap') return <Navigate to={`/circles/${id}/gaps/${pid}`} replace />;
  // A stale or shared edit link: say why it cannot be edited.
  if (circle.data.archived) return <ReadOnly title={t('pot.editTitle')} messageKey="circle.err.archived" />;
  if (pot.data.closed) return <ReadOnly title={t('pot.editTitle')} messageKey="pot.err.closed" />;
  if (!canManagePot(circle.data, pot.data)) return <NoCircleAccess title={t('pot.editTitle')} />;
  return <PotForm key={pot.data.id} circle={circle.data} original={pot.data} initial={potFormFrom(pot.data)} />;
}

function ReadOnly({ title, messageKey }: { title: string; messageKey: 'circle.err.archived' | 'pot.err.closed' }) {
  const { t } = useCt();
  return (
    <>
      <ScreenHeader title={title} back />
      <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
        {t(messageKey)}
      </p>
    </>
  );
}

const ERROR_KEY = {
  title: 'pot.err.title',
  members: 'pot.err.members',
  weights: 'pot.err.weights',
  monthly: 'pot.err.monthly',
  custodian: 'pot.err.custodian',
} as const;

function PotForm({ circle, original, initial }: { circle: Circle; original: PotDetail | null; initial: PotFormState }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const current = useCurrentHousehold();
  const goBack = useGoBack(original ? `/circles/${circle.id}/pots/${original.id}` : `/circles/${circle.id}`);
  const create = useCreatePot(circle.id);
  const update = useUpdatePot(circle.id, original?.id ?? 0);
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  // The currency follows the acting household until the user picks one.
  const [currencyTouched, setCurrencyTouched] = useState(false);
  // One request per tap: a double tap must not open two pots.
  const busy = useRef(false);
  const set = (patch: Partial<PotFormState>) => setState((s) => ({ ...s, ...patch }));
  const choosable = activeHouseholds(circle);
  const order = choosable.map((h) => h.householdId);
  const baseOf = (hid: number | null) => current.me.households.find((h) => h.id === hid)?.baseCurrency;
  const mine = myCircleHouseholds(circle);
  const result = original ? buildPotUpdate(original, state, order) : buildPotCreate(state, order);
  const shown: PotErrors = submitted ? result.errors : {};
  const firstError = (['members', 'weights'] as const).find((k) => shown[k]);
  const fund = state.kind === 'fund';
  const included = choosable.filter((h) => state.members[h.householdId] !== undefined);
  const currencies = [...new Set([state.currency, ...current.me.households.map((h) => h.baseCurrency), 'UZS', 'USD'])];
  const title = original ? t('pot.editTitle') : t('pot.newTitle');
  const mutationError = original ? update.error : create.error;

  const toggleMember = (hid: number, on: boolean) =>
    setState((s) => {
      const members = { ...s.members };
      if (on) members[hid] = 1;
      else delete members[hid];
      return { ...s, members, custodianId: !on && s.custodianId === hid ? null : s.custodianId };
    });
  const setWeight = (hid: number, weight: number) => setState((s) => ({ ...s, members: { ...s.members, [hid]: Math.max(0, Math.min(WEIGHT_MAX, weight)) } }));

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busy.current) return;
    setSubmitted(true);
    if (!result.body) return haptic('error');
    if (original && Object.keys(result.body).length === 0) return goBack();
    busy.current = true;
    const request = original ? update.mutateAsync(result.body) : create.mutateAsync(buildPotCreate(state, order).body!);
    void request.then(
      (pot) => {
        haptic('success');
        if (original) goBack();
        else void navigate(`/circles/${circle.id}/pots/${pot.id}`, { replace: true });
      },
      () => {
        busy.current = false;
        haptic('error');
      },
    );
  };

  return (
    <>
      <ScreenHeader title={title} subtitle={circle.name} back />
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex min-w-0 flex-col gap-5">
        {!original ? (
          <ChipGroup<PotCreate['kind']>
            label={t('pot.field.kind')}
            value={state.kind}
            onChange={(kind) => set({ kind })}
            options={[
              { value: 'event', label: t('pot.kind.event'), hint: t('pot.kind.eventHint') },
              { value: 'fund', label: t('pot.kind.fund'), hint: t('pot.kind.fundHint') },
            ]}
          />
        ) : null}
        <Field
          label={t('pot.field.title')}
          placeholder={t(fund ? 'pot.field.titleFund' : 'pot.field.titleEvent')}
          value={state.title}
          maxLength={TITLE_MAX}
          autoComplete="off"
          onChange={(e) => set({ title: e.target.value })}
          error={shown.title ? t(ERROR_KEY.title) : null}
        />
        {!original && mine.length > 1 ? (
          <ChipGroup
            label={t('pot.field.household')}
            value={state.householdId}
            onChange={(householdId) => set(currencyTouched ? { householdId } : { householdId, currency: baseOf(householdId) ?? state.currency, monthly: '' })}
            options={mine.map((h) => ({ value: h.householdId, label: h.label }))}
          />
        ) : null}

        <fieldset className="flex min-w-0 flex-col gap-2">
          <legend className="mb-1.5 px-1 text-[14px] font-medium text-ink">{t('pot.field.members')}</legend>
          <ul className="overflow-hidden rounded-2xl bg-surface" aria-label={t('pot.field.members')}>
            {choosable.map((h) => {
              const weight = state.members[h.householdId];
              const on = weight !== undefined;
              return (
                <li key={h.householdId} className="flex min-h-12 items-center gap-3 px-4 py-2 [&+&]:border-t [&+&]:border-line">
                  <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-3">
                    <input type="checkbox" checked={on} onChange={(e) => toggleMember(h.householdId, e.target.checked)} className="size-5 shrink-0 accent-[var(--accent)]" />
                    <span className="truncate">{h.label}</span>
                  </label>
                  {on && state.unequal ? <Stepper t={t} label={h.label} value={weight} onChange={(w) => setWeight(h.householdId, w)} /> : null}
                </li>
              );
            })}
          </ul>
          <CheckRow checked={state.unequal} onChange={(unequal) => set({ unequal })} label={t('pot.field.unequal')} hint={t(state.unequal ? 'pot.field.unequalHint' : 'pot.field.equalHint')} />
          {firstError ? (
            <p role="alert" className="px-1 text-[13px] text-danger">
              {t(ERROR_KEY[firstError])}
            </p>
          ) : null}
        </fieldset>

        {fund ? (
          <>
            <div className="flex flex-col gap-1.5">
              <SelectField label={t('pot.field.custodian')} value={state.custodianId ?? ''} onChange={(e) => set({ custodianId: e.target.value ? Number(e.target.value) : null })}>
                <option value="">{t('pot.field.custodianNone')}</option>
                {included.map((h) => (
                  <option key={h.householdId} value={h.householdId}>
                    {h.label}
                  </option>
                ))}
              </SelectField>
              <p className="px-1 text-[13px] text-ink-muted">{t('pot.field.custodianHint')}</p>
              {shown.custodian ? (
                <p role="alert" className="px-1 text-[13px] text-danger">
                  {t(ERROR_KEY.custodian)}
                </p>
              ) : null}
            </div>
            <AmountInput
              label={t('pot.field.monthly')}
              value={state.monthly}
              onChange={(monthly) => set({ monthly })}
              currency={state.currency}
              size="normal"
              hint={t('pot.field.monthlyHint')}
              error={shown.monthly ? t(ERROR_KEY.monthly) : null}
            />
          </>
        ) : null}

        {!original ? (
          <div className="grid grid-cols-2 gap-3">
            <SelectField label={t('pot.field.currency')} value={state.currency} onChange={(e) => {
                setCurrencyTouched(true);
                set({ currency: e.target.value, monthly: '' });
              }}>
              {currencies.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </SelectField>
            <Field label={t('pot.field.startsOn')} type="date" value={state.startsOn} onChange={(e) => set({ startsOn: e.target.value })} />
          </div>
        ) : null}

        <Field label={t('pot.field.note')} value={state.note} maxLength={NOTE_MAX} autoComplete="off" onChange={(e) => set({ note: e.target.value })} />
        <p className="px-1 text-[13px] text-ink-muted">{t('pot.privacyHint')}</p>

        {mutationError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(circleErrorKey(mutationError, 'pot'))}
          </p>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={create.isPending || update.isPending} className="min-h-12 text-[16px]">
            {original ? t('common.save') : t('pot.create')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}

/** − n + for a share (0…1000); 0 reads "Ulushsiz". Buttons are 44 px. */
function Stepper({ t, label, value, onChange }: { t: CT; label: string; value: number; onChange: (v: number) => void }) {
  const button = 'inline-flex size-11 items-center justify-center rounded-full border border-line text-ink disabled:opacity-40';
  return (
    <span className="flex shrink-0 items-center gap-1.5">
      <button type="button" className={button} onClick={() => onChange(value - 1)} disabled={value <= 0} aria-label={t('pot.share.less', { label })}>
        <Minus size={18} aria-hidden="true" />
      </button>
      <span className="flex flex-col items-center">
        {/* Typed directly too: steppers alone are slow for "5 ulush". */}
        <input
          type="text"
          inputMode="numeric"
          pattern="[0-9]*"
          aria-label={t('pot.share.input', { label })}
          className="h-11 w-14 rounded-xl border border-line bg-surface text-center text-[16px] font-medium tabular outline-none focus:border-accent"
          value={String(value)}
          onChange={(e) => {
            const digits = e.target.value.replace(/\D/g, '').slice(0, 4);
            onChange(digits === '' ? 0 : Number(digits));
          }}
        />
        {value === 0 ? <span className="text-[11px] text-ink-muted">{t('pot.share.zero')}</span> : null}
      </span>
      <button type="button" className={button} onClick={() => onChange(value + 1)} disabled={value >= WEIGHT_MAX} aria-label={t('pot.share.more', { label })}>
        <Plus size={18} aria-hidden="true" />
      </button>
    </span>
  );
}
