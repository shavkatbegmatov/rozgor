import { useRef, useState, type FormEvent, type ReactNode } from 'react';

import { useQueryClient } from '@tanstack/react-query';
import { Link, useParams, useSearchParams } from 'react-router';
import { ArrowDownLeft, ArrowLeftRight, ArrowUpRight, CalendarDays, ChevronRight, CircleX, Hourglass, Info, Trash } from 'lucide-react';
import { useConfirmTransaction } from '../../api/debts';
import { ApiError } from '../../api/errors';
import { isTransactionDeleted, useCreateTransaction, useDeleteTransaction, useRelatedTransactions, useTransaction, useUpdateTransaction } from '../../api/ledger';
import type { Category, CategoryKind, InternalDebtMode, Member, Transaction } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton, useGoBack } from '../../app/navigation';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { formatDay } from '../../lib/dateLabels';
import { dayKey, shiftDay } from '../../lib/dates';
import { minorToInput } from '../../lib/amount';
import { archivedKey, errorKey, isFeeCurrency, isOutOfRange } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { uuid } from '../../lib/uuid';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { IconBadge } from '../../ui/CategoryIcon';
import { AmountInput, ChipGroup, Segmented } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { canEditTransaction } from '../households/permissions';
import {
  LOAN_CHOICES,
  NOTE_MAX,
  PURPOSE_CHOICES,
  accountById,
  amountCurrency,
  buildCreateBody,
  buildUpdateBody,
  categoryKindFor,
  currencyMoved,
  effectiveChoice,
  expenseLoanOffered,
  hasNoAccount,
  isBalanceEntry,
  isDebtMovement,
  isEntryType,
  isLoanChoice,
  linkedLoan,
  loanOffered,
  loanOutcome,
  meaningChanges,
  needsToAmount,
  purposeOffered,
  stateFromTransactionWithMeaning,
  toCurrencyMoved,
  validateTxForm,
  type EntryType,
  type PairBalance,
  type TxContext,
  type TxErrorCode,
  type TxField,
  type TransferChoice,
  type TxFormState,
} from './form';
import { debtPartyName, transactionTitle, useLookups, type Lookups } from './lookups';
import { defaultAccountId, rememberAccount } from './accountMemory';
import { internalWording } from '../debts/wording';

// ── Error texts ────────────────────────────────────────────────────────────

const REQUIRED: Record<TxField, MessageKey> = {
  amount: 'tx.err.amountRequired',
  toAmount: 'tx.err.toAmountRequired',
  category: 'tx.err.categoryRequired',
  account: 'tx.err.accountRequired',
  toAccount: 'tx.err.toAccountRequired',
  day: 'tx.err.dayRequired',
  note: 'tx.err.noteTooLong',
  fee: 'amount.err.invalid',
};

const BY_CODE: Record<Exclude<TxErrorCode, 'required'>, MessageKey> = {
  invalid: 'amount.err.invalid',
  too_precise: 'amount.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
  positive: 'amount.err.positive',
  nonzero: 'amount.err.nonzero',
  same_account: 'tx.err.sameAccount',
  kind_mismatch: 'tx.err.kindMismatch',
  archived: 'tx.err.archived',
  future: 'tx.err.future',
  too_long: 'tx.err.noteTooLong',
  currency: 'tx.err.currencyMismatch',
};

function txErrorKey(field: TxField, code: TxErrorCode): MessageKey {
  return code === 'required' ? REQUIRED[field] : BY_CODE[code];
}

/** Server errors on save, worded for this form; anything else falls back to the generic texts. */
function saveErrorKey(error: unknown, debtMovement = false, picked: Parameters<typeof archivedKey>[1] = {}): MessageKey {
  if (isFeeCurrency(error)) return 'tx.err.feeCurrency';
  if (error instanceof ApiError) {
    if (error.code === 'conflict') return 'tx.err.conflict';
    if (error.code === 'currency_mismatch') return 'tx.err.currencyMismatch';
    if (error.code === 'archived') return archivedKey(error, picked, debtMovement);
    if (debtMovement && isOutOfRange(error)) return 'debt.err.overpayServer';
  }
  return errorKey(error);
}

// ── Screens ────────────────────────────────────────────────────────────────

export function NewTransactionScreen() {
  const { t } = useT();
  const [params] = useSearchParams();
  const current = useCurrentHousehold();
  const lookups = useLookups();
  const rawType = params.get('type');
  const type: EntryType = isEntryType(rawType) ? rawType : 'expense';

  if (!current.can('tx.write')) {
    return (
      <>
        <ScreenHeader title={t('tx.new.title')} back />
        <ErrorState messageKey="tx.noAccess" />
      </>
    );
  }
  if (lookups.error) return <ErrorState error={lookups.error} />;
  if (lookups.isPending) return <LoadingState />;

  // The form reads `initial` only when it mounts, so a background refetch never resets what the user typed.
  const hid = current.household.id;
  const myMemberId = current.household.myMemberId;
  // `from` / `to`: prefilled by a link (e.g. "pay back a family debt"); only active accounts count.
  const linked = (name: string) => {
    const raw = params.get(name);
    const account = raw && /^\d+$/.test(raw) ? lookups.account(Number(raw)) : undefined;
    return account && !account.archived ? account.id : null;
  };
  const linkedFrom = type === 'transfer' ? linked('from') : null;
  const linkedTo = type === 'transfer' ? linked('to') : null;
  const accountId = linkedFrom ?? defaultAccountId(hid, type, lookups.accounts, myMemberId);
  const toAccountId = linkedTo !== null && linkedTo !== accountId ? linkedTo : type === 'transfer' ? defaultAccountId(hid, 'transferTo', lookups.accounts, myMemberId, accountId) : null;
  // A loan is preselected only between the two linked accounts, never between defaults that merely
  // filled a gap (they could be the viewer's own, i.e. a loan nobody meant).
  const rawLoan = params.get('loan');
  const loan: TransferChoice | null =
    linkedFrom !== null && linkedTo !== null && linkedTo !== linkedFrom && (rawLoan === 'lend' || rawLoan === 'repay') ? rawLoan : null;
  const initial: TxFormState = {
    type,
    amount: '',
    toAmount: '',
    categoryId: null,
    accountId,
    toAccountId,
    day: dayKey(new Date(), current.timezone),
    memberId: myMemberId,
    note: '',
    purpose: loan,
    fee: '',
    expenseLoan: false,
  };
  return <TransactionForm original={null} initial={initial} lookups={lookups} />;
}

export function EditTransactionScreen() {
  const { t } = useT();
  const params = useParams();
  const id = Number(params.transactionId);
  const current = useCurrentHousehold();
  const query = useTransaction(current.household.id, id);
  const lookups = useLookups();
  // Deleted here earlier (e.g. reached again with the browser's forward button): never refetched.
  const deleted = isTransactionDeleted(useQueryClient(), current.household.id, id);

  if (!Number.isSafeInteger(id) || id <= 0 || query.isError || deleted) {
    return (
      <>
        <ScreenHeader title={t('tx.edit.title')} back />
        <ErrorState error={query.error} messageKey={query.isError && !deleted ? undefined : 'error.not_found'} />
      </>
    );
  }
  if (lookups.error) return <ErrorState error={lookups.error} />;
  // A transaction linked to a debt starts from that debt (lend or repay), so it waits for the debts.
  if (query.isPending || lookups.isPending || (query.data.debtId !== null && lookups.debtsPending)) return <LoadingState />;
  const tx = query.data;
  const originalLoan = linkedLoan(tx, lookups.debt(tx.debtId));
  return (
    // Keyed by id only: a background refetch (new updatedAt) must not remount the form under the
    // user's fingers or in the middle of a save.
    <TransactionForm
      key={tx.id}
      original={tx}
      originalLoan={originalLoan}
      initial={stateFromTransactionWithMeaning(tx, current.timezone, originalLoan)}
      lookups={lookups}
    />
  );
}

// ── The form ───────────────────────────────────────────────────────────────

const TYPE_ICON = {
  expense: <ArrowUpRight size={16} aria-hidden="true" />,
  income: <ArrowDownLeft size={16} aria-hidden="true" />,
  transfer: <ArrowLeftRight size={16} aria-hidden="true" />,
};

const EDIT_TITLE: Record<Transaction['type'], MessageKey> = {
  expense: 'tx.edit.expense',
  income: 'tx.edit.income',
  transfer: 'tx.edit.transfer',
  opening: 'tx.type.opening',
  adjustment: 'tx.type.adjustment',
  debt_out: 'tx.edit.debt',
  debt_in: 'tx.edit.debt',
  debt_charge: 'tx.edit.debt',
  debt_opening: 'tx.edit.debt',
};

function TransactionForm({
  original,
  originalLoan = null,
  initial,
  lookups,
}: {
  original: Transaction | null;
  originalLoan?: InternalDebtMode | null;
  initial: TxFormState;
  lookups: Lookups;
}) {
  const { t } = useT();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const hid = household.id;
  const goBack = useGoBack(original ? '/history' : '/');
  const [state, setState] = useState(initial);
  const [submitted, setSubmitted] = useState(false);
  // Idempotency keys per exact form content: an identical retry (the response was lost) reuses its
  // key, so the server returns the saved transaction instead of a duplicate; any change gets a new key.
  const clientIds = useRef(new Map<string, string>());
  const [confirmDelete, setConfirmDelete] = useState(false);
  const create = useCreateTransaction(hid);
  const update = useUpdateTransaction(hid, original?.id ?? 0);
  const remove = useDeleteTransaction(hid);
  // A transfer's fee is a separate expense linked by relatedId: loaded here so it shows with the
  // transfer even when it is nowhere in the loaded history.
  const related = useRelatedTransactions(hid, original?.id ?? 0, original?.type === 'transfer');
  const fee = related.data?.find((x) => x.type === 'expense' && x.relatedId === original?.id);
  // A proxy records transactions but does not edit or delete opening / adjustment rows.
  const readOnly = !canEditTransaction(household.myRole, original?.type ?? state.type);
  const balanceEntry = isBalanceEntry(state.type);
  const debtMovement = isDebtMovement(state.type);

  const ctx: TxContext = {
    accounts: lookups.accounts,
    categories: lookups.categories,
    // A debt_charge has no account: its amount is in the debt's (the transaction's) currency.
    fallbackCurrency: original?.currency ?? household.baseCurrency,
    timezone,
    now: new Date(),
  };
  const errors = submitted ? validateTxForm(state, ctx, original).errors : {};
  const err = (field: TxField) => {
    const code = errors[field];
    return code ? t(txErrorKey(field, code)) : null;
  };
  const set = (patch: Partial<TxFormState>) => setState((s) => ({ ...s, ...patch }));
  const pending = create.isPending || update.isPending;
  const mutationError = original ? update.error : create.error;

  const switchType = (type: EntryType) => {
    if (type === state.type) return;
    haptic('selection');
    const accountId = defaultAccountId(hid, type, lookups.accounts, household.myMemberId) ?? state.accountId;
    set({
      type,
      categoryId: null,
      accountId,
      toAccountId: type === 'transfer' ? defaultAccountId(hid, 'transferTo', lookups.accounts, household.myMemberId, accountId) : null,
      toAmount: '',
      purpose: null,
      fee: '',
      expenseLoan: false,
    });
  };

  const onSaved = () => {
    haptic('success');
    if (isEntryType(state.type) && state.accountId !== null) {
      rememberAccount(hid, state.type, state.accountId);
      if (state.type === 'transfer' && state.toAccountId !== null) rememberAccount(hid, 'transferTo', state.toAccountId);
    }
    goBack();
  };

  // mutateAsync, not mutate(…, { onSuccess }): its promise settles even if this component has been
  // remounted or replaced meanwhile, so "saved, go back" cannot be lost.
  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (readOnly || pending) return;
    setSubmitted(true);
    if (!original) {
      const signature = JSON.stringify(state);
      let clientId = clientIds.current.get(signature);
      if (!clientId) clientIds.current.set(signature, (clientId = uuid()));
      const { body } = buildCreateBody(state, ctx, clientId);
      if (!body) return haptic('error');
      void create.mutateAsync(body).then(onSaved, (error: unknown) => {
        // 409 conflict: this key already saved something different (an earlier attempt whose answer
        // was lost). Never treated as success; the user is told, and the next tap uses a fresh key.
        if (error instanceof ApiError && error.code === 'conflict') clientIds.current.delete(signature);
        haptic('error');
      });
      return;
    }
    const { body } = buildUpdateBody(original, state, ctx, originalLoan);
    if (!body) return haptic('error');
    if (Object.keys(body).length === 0) return goBack();
    void update.mutateAsync(body).then(onSaved, () => haptic('error'));
  };

  // Editing: in another currency the typed amount means different money, so it is cleared (or the
  // original restored when moving back) and must be re-entered in the new currency.
  const pickAccount = (accountId: number) => {
    const patch: Partial<TxFormState> = { accountId, ...(accountId === state.toAccountId ? { toAccountId: null } : {}) };
    const next = accountById(lookups.accounts, accountId);
    if (original && next && next.currency !== amountCurrency(state, ctx)) {
      patch.amount = next.currency === original.currency ? minorToInput(original.amountMinor, original.currency) : '';
    }
    set(patch);
  };
  const pickToAccount = (toAccountId: number) => {
    const patch: Partial<TxFormState> = { toAccountId };
    const before = accountById(lookups.accounts, state.toAccountId);
    const next = accountById(lookups.accounts, toAccountId);
    if (original && next && before && next.currency !== before.currency) {
      patch.toAmount =
        original.toCurrency === next.currency && original.toAmountMinor !== null ? minorToInput(original.toAmountMinor, next.currency) : '';
    }
    set(patch);
  };
  const moved = currencyMoved(original, state, ctx);
  const toMoved = toCurrencyMoved(original, state, ctx);

  const currency = amountCurrency(state, ctx);
  const activeAccounts = (keep: number | null) =>
    lookups.accounts.filter((a) => (!a.archived || a.id === keep) && (!debtMovement || a.currency === original?.currency));
  const accountOptions = (keep: number | null, exclude?: number | null) =>
    activeAccounts(keep)
      .filter((a) => a.id !== exclude)
      .map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }));
  const toAccount = accountById(lookups.accounts, state.toAccountId);
  const fromAccount = accountById(lookups.accounts, state.accountId);
  const categoryKind = categoryKindFor(state, ctx, original);
  const nameOf = (memberId: number | null | undefined) => lookups.member(memberId)?.displayName ?? '…';
  const title = !original ? t('tx.new.title') : readOnly ? t(`tx.type.${original.type}`) : t(EDIT_TITLE[original.type]);

  return (
    <>
      <ScreenHeader
        title={title}
        back
        actions={
          original && !readOnly ? (
            <button type="button" className={`-mr-2 ${iconButton} text-danger`} aria-label={t('tx.delete')} onClick={() => setConfirmDelete(true)}>
              <Trash size={20} aria-hidden="true" />
            </button>
          ) : null
        }
      />
      {original ? <TransactionContext tx={original} lookups={lookups} fee={fee} /> : null}
      <form onSubmit={onSubmit} noValidate aria-label={title}>
        <fieldset disabled={readOnly} className="flex min-w-0 flex-col gap-5">
          {!original ? (
            <Segmented
              label={t('tx.type.label')}
              value={state.type as EntryType}
              onChange={switchType}
              options={(['expense', 'income', 'transfer'] as const).map((value) => ({
                value,
                label: t(`tx.type.${value}`),
                icon: TYPE_ICON[value],
              }))}
            />
          ) : null}

          {balanceEntry ? (
            <p className="flex gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
              <Info size={18} className="mt-0.5 shrink-0" aria-hidden="true" />
              <span>
                {t('tx.balanceEntryHint')}
                {readOnly && current.can('tx.write') ? ` ${t('tx.balanceEntryManagersOnly')}` : null}
              </span>
            </p>
          ) : null}

          <AmountInput
            label={t('tx.amount')}
            value={state.amount}
            onChange={(amount) => set({ amount })}
            currency={currency}
            autoFocus={!original}
            allowNegative={balanceEntry}
            hint={moved ? t('tx.currencyMoved', { currency }) : undefined}
            error={err('amount')}
          />

          {categoryKind ? (
            <CategoryPicker
              kind={categoryKind}
              categories={lookups.categories}
              value={state.categoryId}
              onChange={(categoryId) => {
                haptic('selection');
                set({ categoryId });
              }}
              error={err('category')}
            />
          ) : null}

          {hasNoAccount(state.type) ? null : balanceEntry ? (
            <div className="rounded-xl bg-surface px-4 py-3">
              <p className="text-[13px] text-ink-muted">{t('tx.account')}</p>
              <p className="font-medium">{accountById(lookups.accounts, state.accountId)?.name ?? '…'}</p>
            </div>
          ) : (
            <div className="flex flex-col gap-1">
              <ChipGroup
                label={state.type === 'transfer' ? t('tx.fromAccount') : t('tx.account')}
                value={state.accountId}
                options={accountOptions(original?.accountId ?? null)}
                onChange={pickAccount}
              />
              <FieldError text={err('account')} />
            </div>
          )}

          {state.type === 'transfer' ? (
            <div className="flex flex-col gap-1">
              <ChipGroup
                label={t('tx.toAccount')}
                value={state.toAccountId}
                options={accountOptions(original?.toAccountId ?? null, state.accountId)}
                onChange={pickToAccount}
              />
              <FieldError text={err('toAccount')} />
            </div>
          ) : null}

          {needsToAmount(state, ctx) && toAccount ? (
            <AmountInput
              label={t('tx.toAmount')}
              hint={toMoved ? t('tx.currencyMoved', { currency: toAccount.currency }) : t('tx.toAmountHint', { currency: toAccount.currency })}
              value={state.toAmount}
              onChange={(toAmount) => set({ toAmount })}
              currency={toAccount.currency}
              size="normal"
              error={err('toAmount')}
            />
          ) : null}

          {purposeOffered(state, ctx) && fromAccount && toAccount ? (
            <PurposePicker
              value={effectiveChoice(state, ctx)}
              onChange={(purpose) => {
                haptic('selection');
                set({ purpose: purpose === state.purpose ? null : purpose });
              }}
              loans={loanOffered(state, ctx)}
              from={nameOf(fromAccount.ownerMemberId)}
              to={nameOf(toAccount.ownerMemberId)}
              editing={!!original}
              amount={formatMoney(validateTxForm(state, ctx, original).parsed?.amount ?? 0n, currency)}
              outcome={loanOutcome(state, ctx, lookups.debts, original, originalLoan)}
              nameOf={nameOf}
            />
          ) : null}

          {!original && state.type === 'transfer' ? (
            <AmountInput
              label={t('tx.fee')}
              hint={t('tx.feeHint')}
              value={state.fee ?? ''}
              onChange={(fee) => set({ fee })}
              currency={currency}
              size="normal"
              error={err('fee')}
            />
          ) : null}

          <DayPicker value={state.day} onChange={(day) => set({ day })} today={dayKey(ctx.now, timezone)} error={err('day')} />

          {!balanceEntry && lookups.members.length > 1 ? (
            <MemberPicker members={lookups.members} value={state.memberId} onChange={(memberId) => set({ memberId })} />
          ) : null}

          {expenseLoanOffered(state, ctx) && fromAccount ? (
            <CheckRow
              checked={!!state.expenseLoan}
              onChange={(expenseLoan) => set({ expenseLoan })}
              label={t('tx.expenseLoan', { member: nameOf(state.memberId), owner: nameOf(fromAccount.ownerMemberId) })}
              hint={t('tx.expenseLoanHint', { member: nameOf(state.memberId), owner: nameOf(fromAccount.ownerMemberId) })}
            />
          ) : null}

          {original ? <MeaningNotice original={original} originalLoan={originalLoan} state={state} ctx={ctx} lookups={lookups} /> : null}

          <Field
            label={t('tx.note')}
            placeholder={t('tx.notePlaceholder')}
            value={state.note}
            onChange={(e) => set({ note: e.target.value })}
            maxLength={NOTE_MAX}
            autoComplete="off"
            enterKeyHint="done"
            error={err('note')}
          />
        </fieldset>

        {mutationError ? (
          <p role="alert" className="mt-4 rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(
              saveErrorKey(mutationError, debtMovement, {
                debtClosed: !!lookups.debt(original?.debtId)?.closed,
                // Archived but already used by this transaction: allowed, so not the cause.
                accountArchived:
                  (!!lookups.account(state.accountId)?.archived && state.accountId !== original?.accountId) ||
                  (!!lookups.account(state.toAccountId)?.archived && state.toAccountId !== original?.toAccountId),
                categoryArchived: !!lookups.category(state.categoryId)?.archived && state.categoryId !== original?.categoryId,
              }),
            )}
          </p>
        ) : null}

        {!readOnly ? (
          <StickyActions>
            <Button type="submit" block loading={pending} className="min-h-12 text-[16px]">
              {t('common.save')}
            </Button>
          </StickyActions>
        ) : null}
      </form>

      {original ? (
        <ConfirmDialog
          open={confirmDelete}
          title={t('tx.deleteConfirmTitle')}
          body={fee ? `${t('tx.deleteConfirmBody')} ${t('tx.deleteWithFee', { amount: formatMoney(fee.amountMinor, fee.currency) })}` : t('tx.deleteConfirmBody')}
          confirmLabel={t('tx.delete')}
          loading={remove.isPending}
          error={remove.isError ? t(errorKey(remove.error)) : null}
          onCancel={() => setConfirmDelete(false)}
          onConfirm={() => {
            void remove.mutateAsync(original.id).then(
              () => {
                haptic('success');
                setConfirmDelete(false);
                goBack();
              },
              () => haptic('error'),
            );
          }}
        />
      ) : null}
    </>
  );
}

/** A labelled checkbox row (≥ 44 px), used for "bu qarz". */
export function CheckRow({ checked, onChange, label, hint }: { checked: boolean; onChange: (checked: boolean) => void; label: string; hint?: string }) {
  return (
    <label className="flex min-h-12 cursor-pointer items-start gap-3 rounded-xl border border-line bg-surface px-4 py-3">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} className="mt-0.5 size-5 shrink-0 accent-[var(--accent)]" />
      <span className="flex flex-col gap-0.5">
        <span className="text-[15px] font-medium">{label}</span>
        {hint ? <span className="text-[13px] text-ink-muted">{hint}</span> : null}
      </span>
    </label>
  );
}

/**
 * Editing: what changing the loan link does — the pair's balance is recalculated, a link that is no
 * longer possible is removed, and the other member (if they use the app) is asked to confirm again.
 */
function MeaningNotice({
  original,
  originalLoan,
  state,
  ctx,
  lookups,
}: {
  original: Transaction;
  originalLoan: InternalDebtMode | null;
  state: TxFormState;
  ctx: TxContext;
  lookups: Lookups;
}) {
  const { t } = useT();
  const { household } = useCurrentHousehold();
  const changes = meaningChanges(original, state, ctx, originalLoan);
  if (!('internalDebt' in changes)) return null;
  const transfer = original.type === 'transfer';
  const from = accountById(lookups.accounts, state.accountId)?.ownerMemberId ?? null;
  const to = accountById(lookups.accounts, state.toAccountId)?.ownerMemberId ?? null;
  const dropped = originalLoan !== null && !(transfer ? loanOffered(state, ctx) : expenseLoanOffered(state, ctx));
  // A transfer's recipient confirms it anyway; an expense only while it is a loan.
  const asked = transfer || changes.internalDebt !== null;
  const other = (transfer ? [to, from] : [state.memberId, from])
    .map((id) => lookups.member(id))
    .find((m) => m && !m.isVirtual && m.id !== household.myMemberId);
  return (
    <Notice icon={<Info size={18} aria-hidden="true" />}>
      {[t(dropped ? 'tx.edit.loanDropped' : 'tx.edit.loanChanged'), asked && other ? t('tx.edit.reconfirm', { name: other.displayName }) : null]
        .filter(Boolean)
        .join(' ')}
    </Notice>
  );
}

/**
 * "Bu pul nima?" for a transfer between two members: a purpose, or an internal loan. New: lend or repay,
 * as the user means it. Editing: one "Oila ichidagi qarz" choice (linked or not), described by what it
 * does to the pair's balance — which of lend / repay an old transfer was cannot be known (see linkedLoan).
 * Either way the hint ends with the pair's position after saving.
 */
function PurposePicker({
  value,
  onChange,
  loans,
  from,
  to,
  editing = false,
  amount,
  outcome,
  nameOf,
}: {
  value: TransferChoice | null;
  onChange: (choice: TransferChoice) => void;
  loans: boolean;
  from: string;
  to: string;
  editing?: boolean;
  /** The typed amount, formatted (for the edit hint). */
  amount: string;
  outcome: PairBalance | null;
  nameOf: (memberId: number | null | undefined) => string;
}) {
  const { t } = useT();
  const { household } = useCurrentHousehold();
  const loanChoices: TransferChoice[] = editing ? ['lend'] : [...LOAN_CHOICES];
  const choices: TransferChoice[] = [...PURPOSE_CHOICES, ...(loans ? loanChoices : [])];
  const label = (c: TransferChoice) => t(editing && isLoanChoice(c) ? 'purpose.loan' : `purpose.${c}`);
  const hint = isLoanChoice(value)
    ? editing
      ? outcome
        ? t('tx.loan.linkedHint', { from, to, amount })
        : null
      : t(value === 'lend' ? 'tx.loan.lendHint' : 'tx.loan.repayHint', { from, to })
    : value
      ? t(`tx.purpose.hint.${value}`)
      : null;
  const after = isLoanChoice(value) && outcome ? t('tx.loan.after', { position: internalWording(outcome, household.myMemberId, nameOf, t) }) : null;
  return (
    <div className="flex flex-col gap-1">
      <ChipGroup label={t('tx.purpose.label')} value={value} onChange={onChange} options={choices.map((c) => ({ value: c, label: label(c) }))} />
      {hint ? <p className="px-1 text-[13px] text-ink-muted">{hint}</p> : null}
      {after ? <p className="px-1 text-[13px] text-ink-muted">{after}</p> : null}
      {!loans ? <p className="px-1 text-[13px] text-ink-muted">{t('tx.loan.currencyHint')}</p> : null}
      {editing && !isLoanChoice(value) ? <p className="px-1 text-[13px] text-ink-muted">{t('tx.edit.purposeHint')}</p> : null}
    </div>
  );
}

/**
 * Above the edit form: the confirmation state in words (and the buttons when it waits for me), the
 * debt a movement belongs to, the transfer a fee belongs to, a transfer's purpose.
 */
function TransactionContext({ tx, lookups, fee }: { tx: Transaction; lookups: Lookups; fee?: Transaction }) {
  const { t } = useT();
  const { household } = useCurrentHousehold();
  const nameOf = (memberId: number | null | undefined) => lookups.member(memberId)?.displayName ?? '…';
  const debt = lookups.debt(tx.debtId);
  // A 409 on confirm / reject: decided elsewhere meanwhile. The refetched state replaces the buttons;
  // this says why they went away.
  const [decidedElsewhere, setDecidedElsewhere] = useState(false);
  const lines: { key: string; node: ReactNode }[] = [];
  if (decidedElsewhere) lines.push({ key: 'decided', node: <Notice icon={<Info size={18} aria-hidden="true" />}>{t('confirm.err.decided')}</Notice> });
  if (tx.confirmStatus === 'pending' && tx.confirmMemberId === household.myMemberId) {
    lines.push({ key: 'confirm', node: <ConfirmActions tx={tx} onDecidedElsewhere={() => setDecidedElsewhere(true)} /> });
  } else if (tx.confirmStatus === 'pending') {
    lines.push({ key: 'confirm', node: <Notice icon={<Hourglass size={18} aria-hidden="true" />}>{t('confirm.pendingInfo', { name: nameOf(tx.confirmMemberId) })}</Notice> });
  } else if (tx.confirmStatus === 'rejected') {
    const mine = tx.createdBy === household.myMemberId;
    const byMe = tx.confirmMemberId === household.myMemberId;
    lines.push({
      key: 'confirm',
      node: (
        <Notice icon={<CircleX size={18} aria-hidden="true" />} tone="danger">
          {byMe
            ? t('confirm.rejectedByYou', { name: nameOf(tx.createdBy) })
            : t(mine ? 'confirm.rejectedInfo' : 'confirm.rejectedOther', { name: nameOf(tx.confirmMemberId) })}
        </Notice>
      ),
    });
  } else if (tx.confirmStatus === 'confirmed') {
    const text = tx.confirmMemberId === household.myMemberId ? t('confirm.confirmedByYou') : t('confirm.confirmedInfo', { name: nameOf(tx.confirmMemberId) });
    lines.push({ key: 'confirm', node: <Notice icon={<Info size={18} aria-hidden="true" />}>{text}</Notice> });
  }
  if (tx.debtId !== null && (debt?.kind === 'external' || isDebtMovement(tx.type))) {
    lines.push({
      key: 'debt',
      node: (
        <Link to={`/debts/${tx.debtId}`} className="flex min-h-12 items-center gap-2 rounded-xl bg-surface px-4 py-2.5 text-link">
          <span className="flex-1">{t('tx.debtLink', { name: debtPartyName(debt, lookups) })}</span>
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Link>
      ),
    });
  } else if (tx.debtId !== null) {
    lines.push({
      key: 'debt',
      node: (
        <Link to={`/debts/${tx.debtId}`} className="flex min-h-12 items-center gap-2 rounded-xl bg-surface px-4 py-2.5 text-link">
          <span className="flex-1">{t('tx.internalLoanInfo')}</span>
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Link>
      ),
    });
  }
  if (tx.type === 'debt_opening') lines.push({ key: 'opening', node: <Notice icon={<Info size={18} aria-hidden="true" />}>{t('tx.openingDebtInfo')}</Notice> });
  if (tx.purpose) lines.push({ key: 'purpose', node: <Notice icon={<Info size={18} aria-hidden="true" />}>{t('tx.purposeInfo', { purpose: t(`purpose.${tx.purpose}`) })}</Notice> });
  if (fee) {
    lines.push({
      key: 'transferFee',
      node: (
        <Link to={`/tx/${fee.id}`} className="flex min-h-12 items-center gap-2 rounded-xl bg-surface px-4 py-2.5">
          <span className="flex-1 text-[14px] text-ink-muted tabular">{t('tx.feeInfo', { amount: formatMoney(fee.amountMinor, fee.currency) })}</span>
          <span className="text-link">{t('tx.feeOpen')}</span>
        </Link>
      ),
    });
  }
  if (tx.relatedId !== null) {
    lines.push({
      key: 'fee',
      node: (
        <Link to={`/tx/${tx.relatedId}`} className="flex min-h-12 items-center gap-2 rounded-xl bg-surface px-4 py-2.5">
          <span className="flex-1 text-[14px] text-ink-muted">{t('tx.feeExpenseInfo')}</span>
          <span className="text-link">{t('tx.openTransfer')}</span>
        </Link>
      ),
    });
  }
  if (lines.length === 0) return null;
  return <div className="mb-4 flex flex-col gap-2">{lines.map((l) => <div key={l.key}>{l.node}</div>)}</div>;
}

export function Notice({ icon, tone = 'muted', children }: { icon: ReactNode; tone?: 'muted' | 'danger'; children: ReactNode }) {
  return (
    <p className={`flex gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] ${tone === 'danger' ? 'text-danger' : 'text-ink-muted'}`}>
      <span className="mt-0.5 shrink-0">{icon}</span>
      <span>{children}</span>
    </p>
  );
}

/** Tasdiqlash / Rad etish for a transaction that waits for me. Rejecting asks first. */
export function ConfirmActions({ tx, compact, onDecidedElsewhere }: { tx: Transaction; compact?: boolean; onDecidedElsewhere?: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const lookups = useLookups();
  const confirm = useConfirmTransaction(household.id);
  const [asking, setAsking] = useState(false);
  const title = transactionLabel(tx, lookups, t);
  const decide = (accept: boolean) =>
    void confirm.mutateAsync({ id: tx.id, accept }).then(
      () => {
        haptic(accept ? 'success' : 'warning');
        setAsking(false);
      },
      (error: unknown) => {
        haptic('error');
        // Already decided (409): the hook refetches, so these buttons go away with the stale state;
        // the parent keeps saying why.
        if (error instanceof ApiError && error.code === 'conflict') {
          setAsking(false);
          onDecidedElsewhere?.();
        }
      },
    );
  const conflict = confirm.error instanceof ApiError && confirm.error.code === 'conflict';
  // A parent that explains a 409 itself (it outlives these buttons) gets no second copy here.
  const failure = !confirm.error || (conflict && onDecidedElsewhere) ? null : t(conflict ? 'confirm.err.decided' : errorKey(confirm.error));
  return (
    <div className={compact ? 'flex flex-col gap-2' : 'flex flex-col gap-2 rounded-xl bg-surface px-4 py-3'}>
      {!compact ? <p className="text-[14px] text-ink-muted">{t('confirm.awaitingYou')}</p> : null}
      <div className="flex gap-2">
        <Button className="flex-1" loading={confirm.isPending && confirm.variables?.accept === true} disabled={confirm.isPending} onClick={() => decide(true)} aria-label={t('confirm.acceptLabel', { title })}>
          {t('confirm.accept')}
        </Button>
        <Button variant="danger" className="flex-1" disabled={confirm.isPending} onClick={() => setAsking(true)} aria-label={t('confirm.rejectLabel', { title })}>
          {t('confirm.reject')}
        </Button>
      </div>
      {failure && !asking ? (
        <p role="alert" className="text-[13px] text-danger">
          {failure}
        </p>
      ) : null}
      <ConfirmDialog
        open={asking}
        title={t('confirm.rejectTitle')}
        body={t('confirm.rejectBody', { name: lookups.member(tx.createdBy)?.displayName ?? '…' })}
        confirmLabel={t('confirm.reject')}
        loading={confirm.isPending}
        error={asking ? failure : null}
        onCancel={() => setAsking(false)}
        onConfirm={() => decide(false)}
      />
    </div>
  );
}

/** Short label of a transaction for button names: its title and amount. */
function transactionLabel(tx: Transaction, lookups: Lookups, t: ReturnType<typeof useT>['t']): string {
  return `${transactionTitle(tx, lookups, t)}, ${formatMoney(tx.amountMinor, tx.currency)}`;
}

export function FieldError({ text }: { text: string | null }) {
  return text ? (
    <p role="alert" className="px-1 text-[13px] text-danger">
      {text}
    </p>
  ) : null;
}

/** Icon grid of top-level categories; a chip row for subcategories of the chosen one. */
export function CategoryPicker({
  kind,
  categories,
  value,
  onChange,
  error,
}: {
  kind: CategoryKind;
  categories: readonly Category[];
  value: number | null;
  onChange: (id: number) => void;
  error: string | null;
}) {
  const { t } = useT();
  const active = categories.filter((c) => c.kind === kind && (!c.archived || c.id === value));
  const top = active.filter((c) => c.parentId === null);
  const selected = active.find((c) => c.id === value);
  const selectedTop = selected ? (selected.parentId === null ? selected : active.find((c) => c.id === selected.parentId)) : undefined;
  const children = selectedTop ? active.filter((c) => c.parentId === selectedTop.id) : [];

  return (
    <div className="flex flex-col gap-2">
      <div role="radiogroup" aria-label={t('tx.category')} className="grid grid-cols-4 gap-1.5">
        {top.map((c) => {
          const checked = selectedTop?.id === c.id;
          return (
            <button
              key={c.id}
              type="button"
              role="radio"
              aria-checked={checked}
              onClick={() => onChange(c.id)}
              className={
                'flex min-h-[76px] flex-col items-center justify-start gap-1 rounded-xl border px-1 pt-2 pb-1.5 text-center transition-colors ' +
                (checked ? 'border-accent bg-accent-soft' : 'border-transparent bg-surface')
              }
            >
              <IconBadge icon={c.icon} size={36} tone={checked ? 'accent' : 'muted'} />
              <span className="line-clamp-2 text-[12px] leading-tight">{c.name}</span>
            </button>
          );
        })}
      </div>
      {top.length === 0 ? <p className="px-1 text-[14px] text-ink-muted">{t('tx.noCategories')}</p> : null}
      {selectedTop && children.length > 0 ? (
        <ChipGroup
          label={t('tx.subcategory')}
          value={value}
          onChange={onChange}
          options={[
            { value: selectedTop.id, label: t('tx.subcategoryAll') },
            ...children.map((c) => ({ value: c.id, label: c.name })),
          ]}
        />
      ) : null}
      <FieldError text={error} />
    </div>
  );
}

/** Bugun / Kecha / any earlier day (native date picker; the future is not allowed). */
export function DayPicker({ value, onChange, today, error }: { value: string; onChange: (day: string) => void; today: string; error: string | null }) {
  const { t } = useT();
  const yesterday = shiftDay(today, -1);
  const other = value !== today && value !== yesterday;
  const chip = (checked: boolean) =>
    'relative inline-flex min-h-11 shrink-0 items-center gap-2 rounded-xl border px-3 text-[15px] ' +
    (checked ? 'border-accent bg-accent-soft font-medium' : 'border-line bg-surface');
  return (
    <div className="flex flex-col gap-1.5">
      <span className="px-1 text-[14px] font-medium text-ink-muted">{t('tx.date')}</span>
      <div className="flex flex-wrap gap-2" role="group" aria-label={t('tx.date')}>
        <button type="button" aria-pressed={value === today} className={chip(value === today)} onClick={() => onChange(today)}>
          {t('date.today')}
        </button>
        <button type="button" aria-pressed={value === yesterday} className={chip(value === yesterday)} onClick={() => onChange(yesterday)}>
          {t('date.yesterday')}
        </button>
        <label className={chip(other)}>
          <CalendarDays size={18} aria-hidden="true" />
          <span>{other ? formatDay(t, value, today) : t('tx.pickDate')}</span>
          <input
            type="date"
            aria-label={t('tx.pickDate')}
            max={today}
            value={value}
            onChange={(e) => e.target.value && onChange(e.target.value)}
            className="absolute inset-0 cursor-pointer opacity-0"
          />
        </label>
      </div>
      <FieldError text={error} />
    </div>
  );
}

function MemberPicker({ members, value, onChange }: { members: readonly Member[]; value: number | null; onChange: (id: number) => void }) {
  const { t } = useT();
  return (
    <ChipGroup
      label={t('tx.member')}
      value={value}
      onChange={onChange}
      options={members.map((m) => ({ value: m.id, label: m.isMe ? t('tx.memberMe', { name: m.displayName }) : m.displayName }))}
    />
  );
}
