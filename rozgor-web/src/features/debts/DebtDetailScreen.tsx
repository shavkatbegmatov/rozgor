import { useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Link, useParams } from 'react-router';
import { ChevronRight, Lock, LockOpen, Pencil } from 'lucide-react';
import { useDebt, useUpdateDebt } from '../../api/debts';
import { ApiError } from '../../api/errors';
import { useCreateTransaction, useTransactionPages } from '../../api/ledger';
import type { Debt, DebtUpdate } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { minorToInput, minorToNumber, parseAmount } from '../../lib/amount';
import { archivedKey, errorKey, hasFieldReason, isOutOfRange } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { uuid } from '../../lib/uuid';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { AmountInput, ChipGroup } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { Row, Section } from '../../ui/Section';
import { Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { defaultAccountId } from '../transactions/accountMemory';
import { debtPartyName, useLookups, type Lookups } from '../transactions/lookups';
import { CategoryPicker, CheckRow, DayPicker, FieldError } from '../transactions/TransactionFormScreen';
import { TransactionRow } from '../transactions/TransactionRow';
import { PlanFields } from './DebtFormScreen';
import {
  COUNTERPARTY_KIND_KEY,
  actionCategoryKind,
  actionHintKey,
  actionLabelKey,
  actionsFor,
  buildMovementBody,
  defaultMovementCategory,
  internalWording,
  movementType,
  planText,
  reducesBalance,
  repayAccounts,
  repayLink,
  type MovementAction,
  type MovementErrorCode,
  type MovementField,
  type MovementForm,
} from './model';
import { DebtIcon, DueBadge } from './parts';

export function DebtDetailScreen() {
  const { t } = useT();
  const params = useParams();
  const id = Number(params.debtId);
  const current = useCurrentHousehold();
  const query = useDebt(current.household.id, id);
  const lookups = useLookups();

  if (!Number.isSafeInteger(id) || id <= 0 || query.isError) {
    return (
      <>
        <ScreenHeader title={t('debt.detail.title')} back />
        <ErrorState error={query.error} messageKey={query.isError ? undefined : 'error.not_found'} />
      </>
    );
  }
  if (query.isPending || lookups.isPending) return <LoadingState />;
  return query.data.kind === 'external' ? <ExternalDebt debt={query.data} lookups={lookups} /> : <InternalDebt debt={query.data} lookups={lookups} />;
}

function Movements({ debt, lookups }: { debt: Debt; lookups: Lookups }) {
  const { t } = useT();
  const { household, timezone } = useCurrentHousehold();
  const pages = useTransactionPages(household.id, { debtId: debt.id }, 50);
  const items = pages.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <Section title={t('debt.movements')}>
      {pages.isPending ? <LoadingState /> : null}
      {pages.isError ? <ErrorState error={pages.error} onRetry={() => void pages.refetch()} /> : null}
      {pages.isSuccess && items.length === 0 ? (
        <Row>
          <span className="text-ink-muted">{t('debt.noMovements')}</span>
        </Row>
      ) : null}
      {items.map((tx) => (
        <TransactionRow key={tx.id} tx={tx} lookups={lookups} timezone={timezone} />
      ))}
      {items.length > 0 ? (
        <Link to={`/history?debt=${debt.id}`} className="block hover:bg-surface-muted">
          <Row className="text-link">
            <span className="flex-1">{t('debt.viewHistory')}</span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
      ) : null}
    </Section>
  );
}

function InfoRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Row>
      <span className="flex-1 text-[14px] text-ink-muted">{label}</span>
      <span className="text-right font-medium">{children}</span>
    </Row>
  );
}

function ExternalDebt({ debt, lookups }: { debt: Debt; lookups: Lookups }) {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { timezone } = current;
  const canWrite = current.can('tx.write');
  const [action, setAction] = useState<MovementAction | null>(null);
  const [editing, setEditing] = useState(false);
  const counterparty = lookups.counterparty(debt.counterpartyId);
  const name = debtPartyName(debt, lookups);
  const direction = debt.direction ?? 'lent';
  const today = dayKey(new Date(), timezone);
  const settled = debt.balanceMinor === 0;
  const plan = planText(debt, t);

  return (
    <>
      <ScreenHeader
        title={name}
        subtitle={[t(direction === 'lent' ? 'debt.direction.lent' : 'debt.direction.borrowed'), counterparty ? t(COUNTERPARTY_KIND_KEY[counterparty.kind]) : null].filter(Boolean).join(' · ')}
        back
        actions={
          canWrite && !debt.closed ? (
            <button type="button" className={`-mr-2 ${iconButton}`} aria-label={t('debt.edit')} onClick={() => setEditing(true)}>
              <Pencil size={20} aria-hidden="true" />
            </button>
          ) : null
        }
      />

      <section aria-label={t(direction === 'lent' ? 'debt.left.lent' : 'debt.left.borrowed')} className="mb-4 flex items-center gap-3 rounded-2xl bg-surface px-4 py-4">
        <DebtIcon kind={counterparty?.kind ?? 'person'} />
        <div className="min-w-0 flex-1">
          <p className="text-[14px] text-ink-muted">{settled ? t('debt.left.settled') : t(direction === 'lent' ? 'debt.left.lent' : 'debt.left.borrowed')}</p>
          <p className="text-[28px] leading-tight font-semibold tracking-tight tabular">{formatMoney(debt.balanceMinor, debt.currency)}</p>
          <div className="mt-1 flex flex-wrap gap-1.5">
            <DueBadge debt={debt} today={today} />
            {debt.closed ? <span className="rounded-md bg-surface-muted px-1.5 py-0.5 text-[11px] font-medium text-ink-muted">{t('debts.closed')}</span> : null}
          </div>
        </div>
      </section>

      {canWrite && !debt.closed ? (
        <>
          <div className={`mb-3 grid gap-2 ${actionsFor(direction).length === 4 ? 'grid-cols-2' : 'grid-cols-3'}`}>
            {actionsFor(direction).map((a) => (
              <Button key={a} variant={a === 'repaid' ? 'primary' : 'secondary'} className="min-h-12" disabled={reducesBalance(a) && settled} onClick={() => setAction(a)}>
                {t(actionLabelKey(direction, a))}
              </Button>
            ))}
          </div>
          {/* A debt that existed before the app: its starting balance, with no money moving. */}
          <div className="mb-6 flex flex-col gap-1">
            <Button variant="ghost" block className="min-h-11" onClick={() => setAction('opening')}>
              {t('debt.opening.add')}
            </Button>
            <p className="px-1 text-center text-[13px] text-ink-muted">{t('debt.opening.addHint')}</p>
          </div>
        </>
      ) : null}
      {!canWrite ? <p className="mb-4 px-1 text-[14px] text-ink-muted">{t('debt.readOnly')}</p> : null}

      <Section>
        {debt.title ? <InfoRow label={t('debt.title')}>{debt.title}</InfoRow> : null}
        <InfoRow label={t('debt.info.due')}>{debt.dueOn ? formatDay(t, debt.dueOn, today) : t('debt.info.noDue')}</InfoRow>
        <InfoRow label={t('debt.info.plan')}>{plan ?? t('debt.planOff')}</InfoRow>
        <InfoRow label={t('debt.info.member')}>{lookups.member(debt.memberId)?.displayName ?? '…'}</InfoRow>
        <InfoRow label={t('debt.info.opened')}>{formatDay(t, debt.openedOn, today)}</InfoRow>
        {counterparty?.phone ? (
          <InfoRow label={t('debt.info.phone')}>
            <a href={`tel:${counterparty.phone}`} className="text-link tabular">
              {counterparty.phone}
            </a>
          </InfoRow>
        ) : null}
        {canWrite && counterparty ? (
          <Link to={`/debts/counterparties?edit=${counterparty.id}`} className="block hover:bg-surface-muted">
            <Row className="text-link">
              <span className="flex-1">{t('cp.editLink', { name })}</span>
              <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
            </Row>
          </Link>
        ) : null}
      </Section>

      {canWrite ? <CloseBlock debt={debt} /> : null}

      <Movements debt={debt} lookups={lookups} />

      {action ? <MovementSheet key={action} debt={debt} action={action} name={name} lookups={lookups} onClose={() => setAction(null)} /> : null}
      {editing ? <EditDebtSheet debt={debt} lookups={lookups} onClose={() => setEditing(false)} /> : null}
    </>
  );
}

/** Close when settled; otherwise explain why not. Reopen a closed one. */
function CloseBlock({ debt }: { debt: Debt }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const update = useUpdateDebt(household.id, debt.id);
  const direction = debt.direction ?? 'lent';
  const settled = debt.balanceMinor === 0;
  const toggle = (closed: boolean) =>
    void update.mutateAsync({ closed }).then(
      () => haptic('success'),
      () => haptic('error'),
    );
  const failure = update.error
    ? t(hasFieldReason(update.error, 'not_settled') ? 'debt.err.notSettled' : errorKey(update.error))
    : null;
  const repaid = t(actionLabelKey(direction, 'repaid'));
  const writeOff = t(actionLabelKey(direction, direction === 'lent' ? 'writeOff' : 'forgiven'));
  return (
    <section className="mb-6 flex flex-col gap-2">
      {debt.closed ? (
        <>
          <p className="px-1 text-[14px] text-ink-muted">{t('debt.closedInfo')}</p>
          <Button variant="secondary" block loading={update.isPending} icon={<LockOpen size={18} aria-hidden="true" />} onClick={() => toggle(false)}>
            {t('debt.reopen')}
          </Button>
        </>
      ) : (
        <>
          <Button variant="secondary" block disabled={!settled} loading={update.isPending} icon={<Lock size={18} aria-hidden="true" />} onClick={() => toggle(true)}>
            {t('debt.close')}
          </Button>
          <p className="px-1 text-[13px] text-ink-muted">{settled ? t('debt.closeHint') : t('debt.closeUnavailable', { repaid, writeOff })}</p>
        </>
      )}
      {failure ? (
        <p role="alert" className="px-1 text-[13px] text-danger">
          {failure}
        </p>
      ) : null}
    </section>
  );
}

const MOVEMENT_ERROR: Record<MovementField, Partial<Record<MovementErrorCode, MessageKey>> & { required: MessageKey }> = {
  amount: {
    required: 'tx.err.amountRequired',
    invalid: 'amount.err.invalid',
    too_precise: 'amount.err.tooPrecise',
    too_large: 'amount.err.tooLarge',
    positive: 'amount.err.positive',
  },
  account: { required: 'tx.err.debtAccountRequired', currency: 'tx.err.currencyMismatch' },
  category: { required: 'tx.err.categoryRequired', kind_mismatch: 'tx.err.kindMismatch' },
  day: { required: 'tx.err.dayRequired', future: 'tx.err.future' },
  note: { required: 'tx.err.noteTooLong' },
};

function movementSaveError(error: unknown, picked: Parameters<typeof archivedKey>[1]): MessageKey {
  if (isOutOfRange(error)) return 'debt.err.overpayServer';
  if (error instanceof ApiError) {
    if (error.code === 'archived') return archivedKey(error, picked, true);
    if (error.code === 'conflict') return 'tx.err.conflict';
    if (error.code === 'currency_mismatch') return 'tx.err.currencyMismatch';
  }
  return errorKey(error);
}

/** One movement in plain words ("Qaytardi", "Nasiyaga xarid", …): the right type and fields. */
function MovementSheet({ debt, action, name, lookups, onClose }: { debt: Debt; action: MovementAction; name: string; lookups: Lookups; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household, timezone } = useCurrentHousehold();
  const create = useCreateTransaction(household.id);
  const direction = debt.direction ?? 'lent';
  const type = movementType(direction, action);
  const kind = actionCategoryKind(action);
  const accounts = lookups.accounts.filter((a) => !a.archived && a.currency === debt.currency);
  const slot = type === 'debt_in' ? 'income' : 'expense';
  const [form, setForm] = useState<MovementForm>(() => ({
    amount: '',
    accountId: type === 'debt_charge' || type === 'debt_opening' ? null : (defaultAccountId(household.id, slot, accounts, household.myMemberId) ?? null),
    categoryId: defaultMovementCategory(action, lookups.categories),
    day: dayKey(new Date(), timezone),
    note: '',
  }));
  const [submitted, setSubmitted] = useState(false);
  const clientIds = useRef(new Map<string, string>());
  const set = (patch: Partial<MovementForm>) => setForm((f) => ({ ...f, ...patch }));
  const ctx = { accounts: lookups.accounts, categories: lookups.categories, timezone, now: new Date() };
  const errors = submitted ? buildMovementBody(debt, action, form, ctx, '').errors : {};
  const err = (field: MovementField) => {
    const code = errors[field];
    if (!code) return null;
    if (code === 'overpay') return t('debt.err.overpay', { amount: formatMoney(debt.balanceMinor, debt.currency) });
    return t(MOVEMENT_ERROR[field][code] ?? MOVEMENT_ERROR[field].required);
  };
  const label = t(actionLabelKey(direction, action));

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (create.isPending) return;
    setSubmitted(true);
    const signature = JSON.stringify(form);
    let clientId = clientIds.current.get(signature);
    if (!clientId) clientIds.current.set(signature, (clientId = uuid()));
    const { body } = buildMovementBody(debt, action, form, ctx, clientId);
    if (!body) return haptic('error');
    void create.mutateAsync(body).then(
      () => {
        haptic('success');
        onClose();
      },
      (error: unknown) => {
        if (error instanceof ApiError && error.code === 'conflict') clientIds.current.delete(signature);
        haptic('error');
      },
    );
  };

  return (
    <Sheet
      open
      title={label}
      onClose={onClose}
      footer={
        <Button type="submit" form="movement-form" block loading={create.isPending} className="min-h-12 text-[16px]">
          {label}
        </Button>
      }
    >
      <form id="movement-form" onSubmit={onSubmit} noValidate aria-label={label} className="flex min-w-0 flex-col gap-4">
        <p className="text-[14px] text-ink-muted">
          {t(actionHintKey(direction, action), { name })}
        </p>
        <div className="flex flex-col gap-1.5">
          <AmountInput label={t(action === 'opening' ? 'debt.amountExisting' : 'tx.amount')} value={form.amount} onChange={(amount) => set({ amount })} currency={debt.currency} error={err('amount')} />
          {reducesBalance(action) && debt.balanceMinor > 0 ? (
            <div className="flex items-center justify-between gap-2 px-1 text-[13px] text-ink-muted">
              <span className="tabular">{t('debt.action.left', { amount: formatMoney(debt.balanceMinor, debt.currency) })}</span>
              <Button variant="ghost" className="min-h-9 px-2" onClick={() => set({ amount: minorToInput(debt.balanceMinor, debt.currency) })}>
                {t('debt.action.all')}
              </Button>
            </div>
          ) : null}
        </div>

        {type === 'debt_opening' ? null : kind ? (
          <CategoryPicker kind={kind} categories={lookups.categories} value={form.categoryId} onChange={(categoryId) => set({ categoryId })} error={err('category')} />
        ) : accounts.length === 0 ? (
          <p role="alert" className="text-[14px] text-danger">
            {t('debt.err.noAccounts', { currency: debt.currency })}
          </p>
        ) : (
          <div className="flex flex-col gap-1">
            <ChipGroup
              label={t(type === 'debt_out' ? 'tx.fromAccount' : 'tx.toAccount')}
              value={form.accountId}
              onChange={(accountId) => set({ accountId })}
              options={accounts.map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }))}
            />
            <FieldError text={err('account')} />
          </div>
        )}

        <DayPicker value={form.day} onChange={(day) => set({ day })} today={dayKey(new Date(), timezone)} error={err('day')} />
        <Field label={t('tx.note')} value={form.note} maxLength={500} autoComplete="off" onChange={(e) => set({ note: e.target.value })} error={err('note')} />

        {create.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(
              movementSaveError(create.error, {
                debtClosed: lookups.debt(debt.id)?.closed ?? debt.closed,
                accountArchived: !!lookups.account(form.accountId)?.archived,
                categoryArchived: !!lookups.category(form.categoryId)?.archived,
              }),
            )}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}

interface EditState {
  title: string;
  memberId: number | null;
  dueOn: string;
  planOn: boolean;
  planAmount: string;
  planDay: number | null;
}

/** Due date, monthly plan, title and responsible member. Only changed fields are sent. */
function EditDebtSheet({ debt, lookups, onClose }: { debt: Debt; lookups: Lookups; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const update = useUpdateDebt(household.id, debt.id);
  const [state, setState] = useState<EditState>(() => ({
    title: debt.title,
    memberId: debt.memberId,
    dueOn: debt.dueOn ?? '',
    planOn: debt.planAmountMinor !== null,
    planAmount: debt.planAmountMinor !== null ? minorToInput(debt.planAmountMinor, debt.currency) : '',
    planDay: debt.planDay,
  }));
  const [submitted, setSubmitted] = useState(false);
  const set = (patch: Partial<EditState>) => setState((s) => ({ ...s, ...patch }));

  const validate = () => {
    const errors: Partial<Record<'planAmount' | 'planDay' | 'title' | 'dueOn', MessageKey>> = {};
    let planAmount: number | null = null;
    if (state.planOn) {
      const parsed = parseAmount(state.planAmount, debt.currency);
      if (!parsed.ok) errors.planAmount = parsed.error === 'empty' ? 'debt.err.planAmountRequired' : 'amount.err.invalid';
      else if (parsed.minor <= 0n) errors.planAmount = 'amount.err.positive';
      else planAmount = minorToNumber(parsed.minor);
      if (state.planDay === null) errors.planDay = 'debt.err.planDayRequired';
    }
    if (state.title.trim().length > 120) errors.title = 'debt.err.titleTooLong';
    if (state.dueOn && state.dueOn < debt.openedOn) errors.dueOn = 'debt.err.dueBeforeOpened';
    const body: DebtUpdate = {};
    const title = state.title.trim();
    if (title !== debt.title) body.title = title;
    if (state.memberId !== null && state.memberId !== debt.memberId) body.memberId = state.memberId;
    const dueOn = state.dueOn || null;
    if (dueOn !== debt.dueOn) body.dueOn = dueOn;
    const planDay = state.planOn ? state.planDay : null;
    if (planAmount !== debt.planAmountMinor || planDay !== debt.planDay) {
      body.planAmountMinor = planAmount;
      body.planDay = planDay;
    }
    return { errors, body: Object.keys(errors).length > 0 ? null : body };
  };
  const errors = submitted ? validate().errors : {};
  const err = (field: keyof typeof errors) => (errors[field] ? t(errors[field]) : null);

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (update.isPending) return;
    setSubmitted(true);
    const { body } = validate();
    if (!body) return haptic('error');
    if (Object.keys(body).length === 0) return onClose();
    void update.mutateAsync(body).then(
      () => {
        haptic('success');
        onClose();
      },
      () => haptic('error'),
    );
  };

  return (
    <Sheet
      open
      title={t('debt.edit')}
      onClose={onClose}
      footer={
        <Button type="submit" form="debt-edit-form" block loading={update.isPending} className="min-h-12 text-[16px]">
          {t('common.save')}
        </Button>
      }
    >
      <form id="debt-edit-form" onSubmit={onSubmit} noValidate aria-label={t('debt.edit')} className="flex min-w-0 flex-col gap-4">
        <Field label={t('debt.dueOn')} hint={t('debt.dueOnHint')} type="date" min={debt.openedOn} value={state.dueOn} onChange={(e) => set({ dueOn: e.target.value })} error={err('dueOn')} />
        <CheckRow checked={state.planOn} onChange={(planOn) => set({ planOn })} label={t('debt.plan')} hint={t('debt.planHint')} />
        {state.planOn ? <PlanFields state={state} set={set} currency={debt.currency} err={(f) => err(f)} /> : null}
        <Field label={t('debt.title')} value={state.title} maxLength={120} autoComplete="off" onChange={(e) => set({ title: e.target.value })} error={err('title')} />
        {lookups.members.length > 1 ? (
          <ChipGroup
            label={t('debt.member')}
            value={state.memberId}
            onChange={(memberId) => set({ memberId })}
            options={lookups.members.map((m) => ({ value: m.id, label: m.displayName }))}
          />
        ) : null}
        {update.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(errorKey(update.error))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}

/** A pair of members: who owes whom from my side, the movements, and how to pay it back. */
function InternalDebt({ debt, lookups }: { debt: Debt; lookups: Lookups }) {
  const { t } = useT();
  const current = useCurrentHousehold();
  const nameOf = (id: number | null) => lookups.member(id)?.displayName ?? '…';
  const wording = internalWording(debt, current.household.myMemberId, nameOf, t);
  // "Pay it back": from the debtor's account to the creditor's, in the debt's currency, when they exist.
  const repay = repayAccounts(debt, lookups.accounts);
  const accountName = (id: number | null) => lookups.account(id)?.name ?? '…';
  const repayNotes = repay
    ? repay.fromId !== null && repay.toId !== null
      ? [t('debt.internal.repayAccounts', { fromOwner: nameOf(repay.debtorId), from: accountName(repay.fromId), toOwner: nameOf(repay.creditorId), to: accountName(repay.toId) })]
      : [
          repay.fromId === null && repay.toId === null
            ? t('debt.internal.noAccounts', { a: nameOf(repay.debtorId), b: nameOf(repay.creditorId), currency: debt.currency })
            : t('debt.internal.noAccount', { name: nameOf(repay.fromId === null ? repay.debtorId : repay.creditorId), currency: debt.currency }),
        ]
    : [];
  return (
    <>
      <ScreenHeader title={t('debt.internal.title')} subtitle={debtPartyName(debt, lookups)} back />
      <section aria-label={t('debt.internal.title')} className="mb-4 flex items-center gap-3 rounded-2xl bg-surface px-4 py-4">
        <DebtIcon kind="internal" />
        <p className="min-w-0 flex-1 text-[20px] leading-snug font-semibold tabular">{wording}</p>
      </section>
      <p className="mb-4 px-1 text-[14px] text-ink-muted">{t('debt.internal.hint')}</p>
      {current.can('tx.write') && repay ? (
        <div className="mb-6 flex flex-col gap-1.5">
          <Link to={repayLink(repay)} className={buttonClass('secondary', true)}>
            {t('debt.internal.repay')}
          </Link>
          {repayNotes.map((note) => (
            <p key={note} className="px-1 text-[13px] text-ink-muted">
              {note}
            </p>
          ))}
        </div>
      ) : null}
      <Movements debt={debt} lookups={lookups} />
    </>
  );
}
