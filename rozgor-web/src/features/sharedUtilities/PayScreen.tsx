import { useRef, useState, type FormEvent } from 'react';
import { useParams } from 'react-router';
import { ShieldCheck } from 'lucide-react';
import { useAccounts, useCategories } from '../../api/ledger';
import type { Circle, SharedUtility } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import { minorToInput } from '../../lib/amount';
import { dayKey } from '../../lib/dates';
import { useIdempotencyKey } from '../../lib/idempotency';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup, Segmented, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { useCircle } from '../circles/api';
import { useCurrentHousehold } from '../households/current';
import { pickCategory } from '../transactions/recordDefaults';
import { usePaySharedUtility, useSharedUtilities } from './api';
import { useSt } from './i18n';
import { NOTE_MAX, buildPayBody, earliestPaidOn, periodLabel, previousPeriod, sharedErrorKey, type PayFormState } from './model';

const isId = (v: number) => Number.isSafeInteger(v) && v > 0;

type FormState = Omit<PayFormState, 'accountId' | 'categoryId'> & { accountId?: number | null; categoryId?: number | null };

/** Pay a month of a service another household shared with the circle (route …/shared-utilities/:shareId/pay). */
export function PayScreen() {
  const { t } = useSt();
  const { circleId, shareId } = useParams();
  const cid = Number(circleId);
  const sid = Number(shareId);
  const valid = isId(cid) && isId(sid);
  const circle = useCircle(valid ? cid : 0);
  const list = useSharedUtilities(cid, valid);
  if (!valid) return <Message text={t('su.pay.notFound')} />;
  if (circle.isPending || list.isPending) return <LoadingState />;
  if (circle.isError || list.isError) {
    return (
      <>
        <ScreenHeader title={t('su.pay.title')} back />
        <ErrorState error={circle.error ?? list.error} />
      </>
    );
  }
  const item = list.data.items.find((s) => s.id === sid);
  if (!item) return <Message text={t('su.pay.notFound')} />;
  const payers = circle.data.households.filter((h) => h.active && h.isMine && h.householdId !== item.householdId);
  if (payers.length === 0 || circle.data.archived) return <Message text={t(circle.data.archived ? 'su.err.archived' : 'su.pay.nobody')} />;
  return <PayForm key={item.id} circle={circle.data} item={item} payers={payers.map((h) => ({ id: h.householdId, label: h.label }))} />;
}

function Message({ text }: { text: string }) {
  const { t } = useSt();
  return (
    <>
      <ScreenHeader title={t('su.pay.title')} back />
      <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
        {text}
      </p>
    </>
  );
}

function PayForm({ circle, item, payers }: { circle: Circle; item: SharedUtility; payers: { id: number; label: string }[] }) {
  const { t } = useSt();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const goBack = useGoBack(`/circles/${circle.id}`);
  const pay = usePaySharedUtility(circle.id, item.id);
  const idem = useIdempotencyKey();
  const busy = useRef(false);
  const today = dayKey(new Date(), current.timezone);
  // accountId / categoryId: undefined until the user picks one — the defaults follow the lists then.
  const [form, setForm] = useState<FormState>(() => ({
    fromId: payers.find((p) => p.id === current.household.id)?.id ?? payers[0]!.id,
    amount: item.expectedCostMinor !== null ? minorToInput(item.expectedCostMinor, item.currency) : '',
    period: item.period,
    paidOn: today,
    note: '',
  }));
  const [submitted, setSubmitted] = useState(false);
  const set = (patch: Partial<FormState>) => setForm((s) => ({ ...s, ...patch }));
  const hid = form.fromId ?? payers[0]!.id;
  const accounts = useAccounts(hid);
  const categories = useCategories(hid);
  const pickable = (accounts.data ?? []).filter((a) => !a.archived && a.currency === item.currency);
  const expense = (categories.data ?? []).filter((c) => c.kind === 'expense' && !c.archived);
  // «Ota-onaga yordam» is opened by the server on the first payment; until then «(yangi toifa)» = no categoryId.
  const hasParentsHelp = (categories.data ?? []).some((c) => c.systemKey === 'parents_help');
  const ready = accounts.isSuccess && categories.isSuccess;
  const state: PayFormState = {
    ...form,
    accountId: form.accountId !== undefined && pickable.some((a) => a.id === form.accountId) ? form.accountId : (pickable[0]?.id ?? null),
    categoryId:
      form.categoryId === null || (form.categoryId !== undefined && expense.some((c) => c.id === form.categoryId))
        ? (form.categoryId ?? null)
        : hasParentsHelp
          ? pickCategory(categories.data ?? [], 'expense', ['parents_help', 'utilities'])
          : null,
  };

  const result = buildPayBody(state, item.currency, today);
  const shown = submitted ? result.errors : {};
  const owner = item.householdLabel;
  const month = (period: string) => periodLabel(t, period, today);

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busy.current) return;
    setSubmitted(true);
    if (!result.body) return haptic('error');
    busy.current = true;
    void pay.mutateAsync({ ...result.body, clientId: idem.keyFor(result.body) }).then(
      () => {
        idem.reset();
        haptic('success');
        goBack();
      },
      () => {
        busy.current = false;
        haptic('error');
      },
    );
  };

  return (
    <>
      <ScreenHeader title={t('su.pay.title')} subtitle={`${owner} · ${item.name}`} back />
      <form onSubmit={onSubmit} noValidate aria-label={t('su.pay.title')} className="flex min-w-0 flex-col gap-5">
        <p className="flex gap-2 rounded-xl bg-surface px-4 py-3 text-[13px] text-ink-muted">
          <ShieldCheck size={18} className="mt-0.5 shrink-0" aria-hidden="true" />
          <span>{t('su.pay.privacy', { label: owner })}</span>
        </p>

        {payers.length > 1 ? (
          <ChipGroup label={t('su.pay.from')} value={state.fromId} onChange={(fromId) => set({ fromId, accountId: undefined, categoryId: undefined })} options={payers.map((p) => ({ value: p.id, label: p.label }))} />
        ) : null}

        <AmountInput
          label={t('su.pay.amount')}
          value={state.amount}
          onChange={(amount) => set({ amount })}
          currency={item.currency}
          autoFocus={!state.amount}
          error={shown.amount ? t('su.err.amount') : null}
          hint={item.expectedCostMinor !== null ? t('su.pay.expectedHint', { amount: formatMoney(item.expectedCostMinor, item.currency) }) : undefined}
        />

        <Segmented
          label={t('su.pay.period')}
          value={state.period}
          onChange={(period) => set({ period })}
          options={[
            { value: item.period, label: month(item.period) },
            { value: previousPeriod(item.period), label: month(previousPeriod(item.period)) },
          ]}
        />

        {!ready ? <p className="px-1 text-[13px] text-ink-muted">{t('common.loading')}</p> : null}
        {ready && pickable.length === 0 ? (
          <p role="alert" className="px-1 text-[13px] text-danger">
            {t('su.pay.noAccounts', { currency: item.currency })}
          </p>
        ) : null}
        {ready && pickable.length > 0 ? (
          <>
            <SelectField label={t('su.pay.account')} value={state.accountId ?? ''} onChange={(e) => set({ accountId: e.target.value ? Number(e.target.value) : null })}>
              {pickable.map((a) => (
                <option key={a.id} value={a.id}>
                  {`${a.name} · ${formatMoney(a.balanceMinor, a.currency)}`}
                </option>
              ))}
            </SelectField>
            {shown.account ? (
              <p role="alert" className="-mt-3 px-1 text-[13px] text-danger">
                {t('su.err.account')}
              </p>
            ) : null}
            <SelectField label={t('su.pay.category')} value={state.categoryId ?? ''} onChange={(e) => set({ categoryId: e.target.value ? Number(e.target.value) : null })}>
              {!hasParentsHelp ? <option value="">{t('su.pay.categoryNew')}</option> : null}
              {expense.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </SelectField>
          </>
        ) : null}

        <Field
          label={t('su.pay.paidOn')}
          type="date"
          value={state.paidOn}
          min={earliestPaidOn(state.period)}
          max={today}
          onChange={(e) => set({ paidOn: e.target.value })}
          error={shown.paidOn ? t('su.err.paidOn') : null}
        />
        <Field
          label={t('su.pay.note')}
          placeholder={t('su.pay.notePlaceholder')}
          value={state.note}
          maxLength={NOTE_MAX}
          autoComplete="off"
          onChange={(e) => set({ note: e.target.value })}
        />

        {pay.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(sharedErrorKey(pay.error))}
          </p>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={pay.isPending} disabled={!ready || pickable.length === 0} className="min-h-12 text-[16px]">
            {t('su.pay.submit')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}
