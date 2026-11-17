import { useState, type FormEvent } from 'react';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { Archive, ArchiveRestore, Pause, Play } from 'lucide-react';
import type { PocketFrequency, PocketMoneyRule } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { AmountInput, ChipGroup, Segmented } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { DayOfMonthSelect } from '../utilities/parts';
import { isoWeekday } from '../utilities/recurring';
import { describeSchedule, ISO_WEEKDAY_KEY } from '../utilities/scheduleText';
import { useCreatePocketRule, usePocketRules, useUpdatePocketRule } from './api';
import { pocketErrorKey } from './errors';
import { usePocketT, type PocketKey, type PocketT } from './i18n';
import {
  buildPocketCreate,
  buildPocketPatch,
  childWallets,
  formSchedule,
  NOTE_MAX,
  pocketFirstDue,
  pocketFormFrom,
  sourceAccounts,
  type PocketErrorCode,
  type PocketField,
  type PocketFormState,
} from './model';

const ERROR_KEY: Record<PocketField, Partial<Record<PocketErrorCode, PocketKey>>> = {
  wallet: { required: 'pocket.err.wallet' },
  source: { required: 'pocket.err.source' },
  amount: { required: 'tx.err.amountRequired', positive: 'amount.err.positive', invalid: 'amount.err.invalid', too_precise: 'amount.err.tooPrecise', too_large: 'amount.err.tooLarge' },
  day: { required: 'util.err.dayRequired' },
  startsOn: { invalid: 'pocket.err.date' },
  endsOn: { invalid: 'pocket.err.date', ends_before: 'pocket.err.endsBefore' },
  note: { too_long: 'util.err.noteLong' },
};

function NoAccess({ title, t }: { title: string; t: PocketT }) {
  return (
    <>
      <ScreenHeader title={title} back />
      <p role="alert" className="rounded-2xl bg-surface px-4 py-5 text-center text-ink-muted">
        {t('pocket.readOnly')}
      </p>
    </>
  );
}

/** A new rule; `?to=<accountId>` (from "Bolalar") picks the child's wallet. */
export function NewPocketScreen() {
  const { t } = usePocketT();
  const [params] = useSearchParams();
  const current = useCurrentHousehold();
  const lookups = useLookups();
  if (!current.can('utilities.manage')) return <NoAccess title={t('pocket.new')} t={t} />;
  if (lookups.error) return <ErrorState error={lookups.error} />;
  if (lookups.isPending) return <LoadingState />;
  const today = dayKey(new Date(), current.timezone);
  const wallets = childWallets(lookups.accounts, lookups.members);
  const to = Number(params.get('to'));
  const wallet = wallets.find((w) => w.account.id === to) ?? (wallets.length === 1 ? wallets[0] : undefined);
  const initial: PocketFormState = {
    toAccountId: wallet?.account.id ?? null,
    accountId: wallet ? defaultSource(lookups, current.household.myMemberId, wallet.account.currency) : null,
    amount: '',
    frequency: 'weekly',
    weekday: isoWeekday(today),
    dayOfMonth: Math.min(Number(today.slice(8, 10)), 28),
    startsOn: today,
    endsOn: '',
    note: '',
  };
  return <PocketForm original={null} initial={initial} lookups={lookups} />;
}

/** My own account in that currency, else the household's first one (null: the user picks). */
function defaultSource(lookups: Lookups, myMemberId: number, currency: string): number | null {
  const sources = sourceAccounts(lookups.accounts, lookups.members, currency);
  return (sources.find((a) => a.ownerMemberId === myMemberId) ?? sources.find((a) => a.ownerMemberId === null))?.id ?? null;
}

export function EditPocketScreen() {
  const { t } = usePocketT();
  const { ruleId } = useParams();
  const id = Number(ruleId);
  const current = useCurrentHousehold();
  const lookups = useLookups();
  const rules = usePocketRules(current.household.id);
  if (!current.can('utilities.manage')) return <NoAccess title={t('pocket.edit')} t={t} />;
  const error = lookups.error ?? rules.error;
  if (error) return <ErrorState error={error} />;
  if (lookups.isPending || !rules.data) return <LoadingState />;
  const rule = rules.data.find((r) => r.id === id);
  if (!rule) {
    return (
      <>
        <ScreenHeader title={t('pocket.edit')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }
  return <PocketForm key={rule.id} original={rule} initial={pocketFormFrom(rule)} lookups={lookups} />;
}

const FREQUENCIES: readonly PocketFrequency[] = ['weekly', 'monthly'];
const FREQUENCY_KEY: Record<PocketFrequency, PocketKey> = { weekly: 'rec.freq.weekly', monthly: 'rec.freq.monthly' };

function PocketForm({ original, initial, lookups }: { original: PocketMoneyRule | null; initial: PocketFormState; lookups: Lookups }) {
  const { t } = usePocketT();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const goBack = useGoBack('/pocket-money');
  const create = useCreatePocketRule(household.id);
  const update = useUpdatePocketRule(household.id);
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const set = (patch: Partial<PocketFormState>) => setState((s) => ({ ...s, ...patch }));
  const today = dayKey(new Date(), timezone);

  // A saved rule keeps its currency: only wallets and accounts in it are offered.
  const wallets = childWallets(lookups.accounts, lookups.members).filter((w) => !original || w.account.currency === original.currency);
  const wallet = lookups.account(state.toAccountId);
  const currency = original?.currency ?? wallet?.currency ?? household.baseCurrency;
  const sources = sourceAccounts(lookups.accounts, lookups.members, original || wallet ? currency : null);
  // What the saved rule points at stays visible even when it is archived or no longer a child's.
  const walletOptions = wallets.map((w) => ({ value: w.account.id, label: t('pocket.childOption', { name: w.child.displayName, account: w.account.name }) }));
  if (original && !walletOptions.some((o) => o.value === original.toAccountId)) {
    walletOptions.unshift({ value: original.toAccountId, label: lookups.account(original.toAccountId)?.name ?? '…' });
  }
  const sourceOptions = sources.map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }));
  if (original && !sourceOptions.some((o) => o.value === original.accountId)) {
    const a = lookups.account(original.accountId);
    sourceOptions.unshift({ value: original.accountId, label: a?.name ?? '…', hint: a ? formatMoney(a.balanceMinor, a.currency) : '' });
  }

  const { errors } = original ? buildPocketPatch(original, state) : buildPocketCreate(state, currency);
  const shown = submitted ? errors : {};
  const err = (field: PocketField) => {
    const code = shown[field];
    const key = code ? ERROR_KEY[field][code] : undefined;
    return key ? t(key) : null;
  };
  const pending = create.isPending || update.isPending;
  const mutationError = original ? update.error : create.error;
  const title = original ? t('pocket.edit') : t('pocket.new');
  const first = pocketFirstDue(state, today);
  const scheduleChanged = original !== null && (state.frequency !== initial.frequency || state.weekday !== initial.weekday || state.dayOfMonth !== initial.dayOfMonth);

  const pickWallet = (id: number) => {
    const next = lookups.account(id);
    const keep = next && lookups.account(state.accountId)?.currency === next.currency;
    set({ toAccountId: id, accountId: keep ? state.accountId : next ? defaultSourceFor(next.currency) : null });
  };
  const defaultSourceFor = (cur: string) => {
    const list = sourceAccounts(lookups.accounts, lookups.members, cur);
    return (list.find((a) => a.ownerMemberId === household.myMemberId) ?? list.find((a) => a.ownerMemberId === null))?.id ?? null;
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (pending) return;
    setSubmitted(true);
    if (!original) {
      const { body } = buildPocketCreate(state, currency);
      if (!body) return haptic('error');
      void create.mutateAsync(body).then(
        () => {
          haptic('success');
          void navigate('/pocket-money', { replace: true });
        },
        () => haptic('error'),
      );
      return;
    }
    const { body } = buildPocketPatch(original, state);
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

  const setFlag = (body: { paused: boolean } | { archived: boolean }, then?: () => void) => {
    if (!original || update.isPending) return;
    void update.mutateAsync({ id: original.id, body }).then(
      () => {
        haptic('success');
        then?.();
      },
      () => haptic('error'),
    );
  };

  if (confirmArchive && original) {
    return (
      <ConfirmDialog
        open
        title={t('pocket.archiveTitle')}
        body={t('pocket.archiveBody')}
        confirmLabel={t('pocket.archive')}
        loading={update.isPending}
        error={update.error ? t(pocketErrorKey(update.error)) : null}
        onCancel={() => setConfirmArchive(false)}
        onConfirm={() => setFlag({ archived: true }, () => void navigate('/pocket-money', { replace: true }))}
      />
    );
  }

  return (
    <>
      <ScreenHeader title={title} back />
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex min-w-0 flex-col gap-5">
        {!original ? <p className="px-1 text-[14px] text-ink-muted">{t('pocket.intro')}</p> : null}
        {original?.paused ? <p className="rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">{t('pocket.pausedHint')}</p> : null}
        {original?.ended && !original.paused ? <p className="rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">{t('pocket.endedHint')}</p> : null}
        {original && original.childMemberId === null ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t('pocket.noChildHint')}
          </p>
        ) : null}

        {walletOptions.length === 0 ? (
          <div className="flex flex-col gap-3 rounded-2xl bg-surface px-4 py-4">
            <p role="alert" className="text-[14px] text-danger">
              {t('pocket.noWallets')}
            </p>
            <Link to="/kids" className={buttonClass('secondary', true)}>
              {t('pocket.toKids')}
            </Link>
          </div>
        ) : (
          <div className="flex flex-col gap-1">
            <ChipGroup label={t('pocket.child')} value={state.toAccountId} onChange={pickWallet} options={walletOptions} />
            {err('wallet') ? (
              <p role="alert" className="px-1 text-[13px] text-danger">
                {err('wallet')}
              </p>
            ) : null}
          </div>
        )}

        <div className="flex flex-col gap-1">
          {sourceOptions.length === 0 ? (
            <p className="px-1 text-[14px] text-ink-muted">{t('pocket.noSources', { currency })}</p>
          ) : (
            <ChipGroup label={t('pocket.from')} value={state.accountId} onChange={(accountId) => set({ accountId })} options={sourceOptions} />
          )}
          {err('source') ? (
            <p role="alert" className="px-1 text-[13px] text-danger">
              {err('source')}
            </p>
          ) : null}
        </div>

        <AmountInput label={t('tx.amount')} value={state.amount} onChange={(amount) => set({ amount })} currency={currency} size="normal" error={err('amount')} />

        <fieldset className="flex min-w-0 flex-col gap-3">
          <legend className="mb-1.5 px-1 text-[14px] font-medium text-ink">{t('rec.schedule')}</legend>
          <Segmented label={t('rec.schedule')} value={state.frequency} onChange={(frequency) => set({ frequency })} options={FREQUENCIES.map((f) => ({ value: f, label: t(FREQUENCY_KEY[f]) }))} />
          {state.frequency === 'weekly' ? (
            <ChipGroup label={t('rec.weekday')} value={state.weekday} onChange={(weekday) => set({ weekday })} options={[1, 2, 3, 4, 5, 6, 7].map((d) => ({ value: d, label: t(ISO_WEEKDAY_KEY[d]!) }))} />
          ) : (
            <DayOfMonthSelect t={t} required label={t('rec.dayOfMonth')} hint={t('rec.dayHint')} value={state.dayOfMonth} onChange={(day) => day !== null && set({ dayOfMonth: day })} error={err('day')} />
          )}
          <p className="px-1 text-[13px] text-ink-muted">
            {describeSchedule(t, formSchedule(state))} ·{' '}
            {original && !scheduleChanged && state.startsOn === initial.startsOn
              ? t('pocket.nextOn', { date: formatDay(t, original.nextDueOn, today) })
              : first
                ? t('pocket.firstOn', { date: formatDay(t, first, today) })
                : t('pocket.noneInRange')}
          </p>
        </fieldset>

        <Field label={t('pocket.startsOn')} type="date" value={state.startsOn} onChange={(e) => set({ startsOn: e.target.value })} hint={t('pocket.startsHint')} error={err('startsOn')} />
        <Field label={t('pocket.endsOn')} type="date" value={state.endsOn} min={state.startsOn || undefined} onChange={(e) => set({ endsOn: e.target.value })} hint={t('pocket.endsHint')} error={err('endsOn')} />
        <Field label={t('pocket.note')} placeholder={t('pocket.notePlaceholder')} value={state.note} onChange={(e) => set({ note: e.target.value })} maxLength={NOTE_MAX} autoComplete="off" error={err('note')} />

        {mutationError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(pocketErrorKey(mutationError))}
          </p>
        ) : null}

        {original ? (
          <div className="flex flex-col gap-2">
            {!original.archived ? (
              <Button
                variant="secondary"
                block
                disabled={pending}
                icon={original.paused ? <Play size={18} aria-hidden="true" /> : <Pause size={18} aria-hidden="true" />}
                onClick={() => setFlag({ paused: !original.paused })}
              >
                {original.paused ? t('pocket.resume') : t('pocket.pause')}
              </Button>
            ) : null}
            {original.archived ? (
              <Button variant="secondary" block disabled={pending} icon={<ArchiveRestore size={18} aria-hidden="true" />} onClick={() => setFlag({ archived: false })}>
                {t('pocket.unarchive')}
              </Button>
            ) : (
              <Button variant="danger" block disabled={pending} icon={<Archive size={18} aria-hidden="true" />} onClick={() => setConfirmArchive(true)}>
                {t('pocket.archive')}
              </Button>
            )}
          </div>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={pending} disabled={walletOptions.length === 0} className="min-h-12 text-[16px]">
            {t('common.save')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}
