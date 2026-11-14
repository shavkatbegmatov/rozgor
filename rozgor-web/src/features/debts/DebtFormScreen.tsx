import { useRef, useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { useCounterparties, useCreateDebt } from '../../api/debts';
import { ApiError } from '../../api/errors';
import type { Counterparty, CounterpartyKind } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { dayKey } from '../../lib/dates';
import { errorKey } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { uuid } from '../../lib/uuid';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup, Segmented, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { CheckRow, DayPicker, FieldError } from '../transactions/TransactionFormScreen';
import {
  COUNTERPARTY_KIND_KEY,
  DEBT_VARIANTS,
  buildDebtCreateBody,
  debtFormCurrency,
  sortCounterparties,
  variantCounterpartyKind,
  variantDirection,
  type DebtFormErrorCode,
  type DebtFormField,
  type DebtFormState,
  type DebtStart,
  type DebtVariant,
} from './model';

const NEW = -1;
const KINDS: readonly CounterpartyKind[] = ['person', 'shop', 'bank', 'other'];
const PLAN_DAYS = Array.from({ length: 28 }, (_, i) => i + 1);

const VARIANT_LABEL: Record<DebtVariant, [MessageKey, MessageKey]> = {
  lent: ['debt.variant.lent', 'debt.variant.lentHint'],
  borrowed: ['debt.variant.borrowed', 'debt.variant.borrowedHint'],
  shop: ['debt.variant.shop', 'debt.variant.shopHint'],
  bank: ['debt.variant.bank', 'debt.variant.bankHint'],
};

const AMOUNT_CODE: Partial<Record<DebtFormErrorCode, MessageKey>> = {
  invalid: 'amount.err.invalid',
  too_precise: 'amount.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
  positive: 'amount.err.positive',
};

function fieldErrorKey(field: DebtFormField, code: DebtFormErrorCode): MessageKey {
  switch (field) {
    case 'counterparty':
      return 'debt.err.counterpartyRequired';
    case 'cpName':
      return code === 'too_long' ? 'debt.err.nameTooLong' : 'debt.err.nameRequired';
    case 'cpPhone':
      return 'debt.err.phone';
    case 'account':
      return 'debt.err.accountRequired';
    case 'title':
      return 'debt.err.titleTooLong';
    case 'day':
      return code === 'future' ? 'tx.err.future' : 'tx.err.dayRequired';
    case 'dueOn':
      return 'debt.err.dueBeforeOpened';
    case 'planDay':
      return 'debt.err.planDayRequired';
    case 'planAmount':
      return code === 'required' ? 'debt.err.planAmountRequired' : (AMOUNT_CODE[code] ?? 'amount.err.invalid');
    case 'amount':
      return AMOUNT_CODE[code] ?? 'amount.err.invalid';
  }
}

/** Server errors for this form; the rest fall back to the generic texts. */
function saveErrorKey(error: unknown): MessageKey {
  if (error instanceof ApiError && error.code === 'limit_reached') return 'debt.err.limit';
  return errorKey(error);
}

function isVariant(value: string | null): value is DebtVariant {
  return (DEBT_VARIANTS as readonly string[]).includes(value ?? '');
}

export function NewDebtScreen() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const [params] = useSearchParams();
  const lookups = useLookups();
  const counterparties = useCounterparties(current.household.id);

  if (!current.can('tx.write')) {
    return (
      <>
        <ScreenHeader title={t('debt.new.title')} back />
        <ErrorState messageKey="debt.readOnly" />
      </>
    );
  }
  if (lookups.error || counterparties.error) return <ErrorState error={lookups.error ?? counterparties.error} />;
  if (lookups.isPending || counterparties.isPending) return <LoadingState />;

  const raw = params.get('variant');
  const variant: DebtVariant = isVariant(raw) ? raw : 'lent';
  const active = (counterparties.data ?? []).filter((c) => !c.archived);
  // Read once on mount: a background refetch never resets what the user typed.
  const initial: DebtFormState = {
    variant,
    counterpartyId: null,
    newCounterparty: active.length === 0,
    cpName: '',
    cpKind: variantCounterpartyKind(variant),
    cpPhone: '',
    start: 'now',
    amount: '',
    accountId: null,
    currency: current.household.baseCurrency,
    title: '',
    memberId: current.household.myMemberId,
    day: dayKey(new Date(), current.timezone),
    dueOn: '',
    planOn: variant === 'bank',
    planAmount: '',
    planDay: null,
  };
  return <DebtForm initial={initial} lookups={lookups} counterparties={counterparties.data ?? []} />;
}

function DebtForm({ initial, lookups, counterparties }: { initial: DebtFormState; lookups: Lookups; counterparties: Counterparty[] }) {
  const { t } = useT();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const { household, timezone } = useCurrentHousehold();
  const create = useCreateDebt(household.id);
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  // Idempotency keys per exact request (as in the transaction form): an identical retry after a lost
  // answer reuses its key and gets the debt already opened (200), any change gets a new key.
  const clientIds = useRef(new Map<string, string>());
  const set = (patch: Partial<DebtFormState>) => setState((s) => ({ ...s, ...patch }));

  const now = new Date();
  const ctx = { accounts: lookups.accounts, counterparties, timezone, now };
  const errors = submitted ? buildDebtCreateBody(state, ctx).errors : {};
  const err = (field: DebtFormField) => {
    const code = errors[field];
    return code ? t(fieldErrorKey(field, code)) : null;
  };
  const currency = debtFormCurrency(state, lookups.accounts);
  const direction = variantDirection(state.variant);
  const activeAccounts = lookups.accounts.filter((a) => !a.archived);
  const currencies = [...new Set([household.baseCurrency, ...activeAccounts.map((a) => a.currency)])];
  const sorted = sortCounterparties(counterparties, variantCounterpartyKind(state.variant));

  const start: DebtStart = state.start ?? 'now';
  const existing = start === 'existing';
  const pickStart = (next: DebtStart) => {
    haptic('selection');
    // Keep the currency the user was looking at: the picked account's, if any.
    set({ start: next, currency: currency });
  };

  const pickVariant = (variant: DebtVariant) => {
    haptic('selection');
    set({ variant, cpKind: variantCounterpartyKind(variant), planOn: state.planOn || variant === 'bank' });
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (create.isPending) return;
    setSubmitted(true);
    const { body } = buildDebtCreateBody(state, ctx);
    if (!body) return haptic('error');
    const signature = JSON.stringify(state);
    let clientId = clientIds.current.get(signature);
    if (!clientId) clientIds.current.set(signature, (clientId = uuid()));
    // mutateAsync: "saved, open it" must not depend on this component surviving the refresh.
    // 201 (opened) and 200 (this key had already opened it) are both success.
    void create.mutateAsync({ ...body, clientId }).then(
      (debt) => {
        haptic('success');
        void navigate(`/debts/${debt.id}`, { replace: true });
      },
      (error: unknown) => {
        if (error instanceof ApiError && error.code === 'conflict') clientIds.current.delete(signature);
        haptic('error');
      },
    );
  };

  return (
    <>
      <ScreenHeader title={t('debt.new.title')} back />
      <form onSubmit={onSubmit} noValidate aria-label={t('debt.new.title')} className="flex min-w-0 flex-col gap-5">
        <div role="radiogroup" aria-label={t('debt.variant.label')} className="grid grid-cols-2 gap-2">
          {DEBT_VARIANTS.map((v) => {
            const checked = v === state.variant;
            const [label, hint] = VARIANT_LABEL[v];
            return (
              <button
                key={v}
                type="button"
                role="radio"
                aria-checked={checked}
                onClick={() => pickVariant(v)}
                className={
                  'flex min-h-16 flex-col items-start justify-center rounded-xl border px-3 py-2 text-left transition-colors ' +
                  (checked ? 'border-accent bg-accent-soft' : 'border-line bg-surface')
                }
              >
                <span className="text-[15px] font-medium">{t(label)}</span>
                <span className="text-[12px] text-ink-muted">{t(hint)}</span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-col gap-1">
          <ChipGroup
            label={t('debt.counterparty')}
            value={state.newCounterparty ? NEW : state.counterpartyId}
            onChange={(id) => set(id === NEW ? { newCounterparty: true } : { newCounterparty: false, counterpartyId: id })}
            options={[
              ...sorted.map((c) => ({ value: c.id, label: c.name, hint: t(COUNTERPARTY_KIND_KEY[c.kind]) })),
              { value: NEW, label: `+ ${t('debt.counterpartyNew')}` },
            ]}
          />
          <FieldError text={err('counterparty')} />
        </div>

        {state.newCounterparty ? (
          <div className="flex flex-col gap-4 rounded-2xl border border-line p-3">
            <Field
              label={t('debt.cpName')}
              placeholder={t('debt.cpNamePlaceholder')}
              value={state.cpName}
              maxLength={80}
              autoComplete="off"
              onChange={(e) => set({ cpName: e.target.value })}
              error={err('cpName')}
            />
            <Segmented
              label={t('debt.cpKind')}
              value={state.cpKind}
              onChange={(cpKind) => set({ cpKind })}
              options={KINDS.map((k) => ({ value: k, label: t(COUNTERPARTY_KIND_KEY[k]) }))}
            />
            <Field
              label={t('debt.cpPhone')}
              hint={t('debt.cpPhoneHint')}
              type="tel"
              inputMode="tel"
              autoComplete="off"
              maxLength={20}
              value={state.cpPhone}
              onChange={(e) => set({ cpPhone: e.target.value })}
              error={err('cpPhone')}
            />
          </div>
        ) : null}

        <div className="flex flex-col gap-1.5">
          <Segmented
            label={t('debt.start.label')}
            value={start}
            onChange={pickStart}
            options={[
              { value: 'now', label: t('debt.start.now') },
              { value: 'existing', label: t('debt.start.existing') },
            ]}
          />
          <p className="px-1 text-[13px] text-ink-muted">
            {t(existing ? 'debt.start.existingHint' : direction === 'lent' ? 'debt.start.nowHintLent' : 'debt.start.nowHintBorrowed')}
          </p>
        </div>

        <AmountInput
          label={t(existing ? 'debt.amountExisting' : 'debt.amount')}
          value={state.amount}
          onChange={(amount) => set({ amount })}
          currency={currency}
          size="normal"
          hint={t(existing ? 'debt.amountExistingHint' : 'debt.amountHint')}
          error={existing && errors.amount === 'required' ? t('debt.err.existingAmountRequired') : err('amount')}
        />

        {!existing ? (
          <div className="flex flex-col gap-1">
            <ChipGroup
              label={t(direction === 'lent' ? 'debt.accountLent' : 'debt.accountBorrowed')}
              value={state.accountId}
              onChange={(accountId) => set({ accountId: accountId === state.accountId ? null : accountId })}
              options={activeAccounts.map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }))}
            />
            <FieldError text={err('account')} />
          </div>
        ) : null}

        {(existing || state.accountId === null) && currencies.length > 1 ? (
          <ChipGroup
            label={t('debt.currency')}
            value={state.currency}
            onChange={(c) => set({ currency: c })}
            options={currencies.map((c) => ({ value: c, label: c }))}
          />
        ) : null}

        <DayPicker value={state.day} onChange={(day) => set({ day })} today={dayKey(now, timezone)} error={err('day')} />

        <Field
          label={t('debt.title')}
          placeholder={t('debt.titlePlaceholder')}
          value={state.title}
          maxLength={120}
          autoComplete="off"
          onChange={(e) => set({ title: e.target.value })}
          error={err('title')}
        />

        {lookups.members.length > 1 ? (
          <ChipGroup
            label={t('debt.member')}
            value={state.memberId}
            onChange={(memberId) => set({ memberId })}
            options={lookups.members.map((m) => ({ value: m.id, label: m.isMe ? t('tx.memberMe', { name: m.displayName }) : m.displayName }))}
          />
        ) : null}

        <Field
          label={t('debt.dueOn')}
          hint={t('debt.dueOnHint')}
          type="date"
          min={state.day}
          value={state.dueOn}
          onChange={(e) => set({ dueOn: e.target.value })}
          error={err('dueOn')}
        />

        <CheckRow checked={state.planOn} onChange={(planOn) => set({ planOn })} label={t('debt.plan')} hint={t('debt.planHint')} />
        {state.planOn ? <PlanFields state={state} set={set} currency={currency} err={err} /> : null}

        {create.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(saveErrorKey(create.error))}
          </p>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={create.isPending} className="min-h-12 text-[16px]">
            {t('debt.create')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}

/** Monthly plan: amount and day of month, always together (contract). */
export function PlanFields({
  state,
  set,
  currency,
  err,
}: {
  state: Pick<DebtFormState, 'planAmount' | 'planDay'>;
  set: (patch: Partial<Pick<DebtFormState, 'planAmount' | 'planDay'>>) => void;
  currency: string;
  err: (field: 'planAmount' | 'planDay') => string | null;
}) {
  const { t } = useT();
  return (
    <div className="flex flex-col gap-4 rounded-2xl border border-line p-3">
      <AmountInput
        label={t('debt.planAmount')}
        value={state.planAmount}
        onChange={(planAmount) => set({ planAmount })}
        currency={currency}
        size="normal"
        error={err('planAmount')}
      />
      <div className="flex flex-col gap-1">
        <SelectField
          label={t('debt.planDay')}
          value={state.planDay ?? ''}
          onChange={(e) => set({ planDay: e.target.value ? Number(e.target.value) : null })}
        >
          <option value="">—</option>
          {PLAN_DAYS.map((d) => (
            <option key={d} value={d}>
              {t('debt.planDayOption', { day: d })}
            </option>
          ))}
        </SelectField>
        <FieldError text={err('planDay')} />
      </div>
    </div>
  );
}
