import { useRef, useState, type FormEvent } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useParams, useSearchParams } from 'react-router';
import { ArrowDownLeft, ArrowLeftRight, ArrowUpRight, CalendarDays, Info, Trash } from 'lucide-react';
import { ApiError } from '../../api/errors';
import { isTransactionDeleted, useCreateTransaction, useDeleteTransaction, useTransaction, useUpdateTransaction } from '../../api/ledger';
import type { Category, CategoryKind, Member, Transaction } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton, useGoBack } from '../../app/navigation';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { formatDay } from '../../lib/dateLabels';
import { dayKey, shiftDay } from '../../lib/dates';
import { minorToInput } from '../../lib/amount';
import { errorKey } from '../../lib/errorMessage';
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
  NOTE_MAX,
  accountById,
  amountCurrency,
  buildCreateBody,
  buildUpdateBody,
  currencyMoved,
  isBalanceEntry,
  isEntryType,
  needsToAmount,
  stateFromTransaction,
  toCurrencyMoved,
  validateTxForm,
  type EntryType,
  type TxContext,
  type TxErrorCode,
  type TxField,
  type TxFormState,
} from './form';
import { useLookups, type Lookups } from './lookups';
import { defaultAccountId, rememberAccount } from './accountMemory';

// ── Error texts ────────────────────────────────────────────────────────────

const REQUIRED: Record<TxField, MessageKey> = {
  amount: 'tx.err.amountRequired',
  toAmount: 'tx.err.toAmountRequired',
  category: 'tx.err.categoryRequired',
  account: 'tx.err.accountRequired',
  toAccount: 'tx.err.toAccountRequired',
  day: 'tx.err.dayRequired',
  note: 'tx.err.noteTooLong',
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
};

function txErrorKey(field: TxField, code: TxErrorCode): MessageKey {
  return code === 'required' ? REQUIRED[field] : BY_CODE[code];
}

/** Server errors on save, worded for this form; anything else falls back to the generic texts. */
function saveErrorKey(error: unknown): MessageKey {
  if (error instanceof ApiError) {
    if (error.code === 'conflict') return 'tx.err.conflict';
    if (error.code === 'currency_mismatch') return 'tx.err.currencyMismatch';
    if (error.code === 'archived') return 'tx.err.archived';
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
  const accountId = defaultAccountId(hid, type, lookups.accounts, myMemberId);
  const initial: TxFormState = {
    type,
    amount: '',
    toAmount: '',
    categoryId: null,
    accountId,
    toAccountId: type === 'transfer' ? defaultAccountId(hid, 'transferTo', lookups.accounts, myMemberId, accountId) : null,
    day: dayKey(new Date(), current.timezone),
    memberId: myMemberId,
    note: '',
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
  if (query.isPending || lookups.isPending) return <LoadingState />;
  const tx = query.data;
  return (
    // Keyed by id only: a background refetch (new updatedAt) must not remount the form under the
    // user's fingers or in the middle of a save.
    <TransactionForm
      key={tx.id}
      original={tx}
      initial={stateFromTransaction(tx, current.timezone)}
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
};

function TransactionForm({ original, initial, lookups }: { original: Transaction | null; initial: TxFormState; lookups: Lookups }) {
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
  // A proxy records transactions but does not edit or delete opening / adjustment rows.
  const readOnly = !canEditTransaction(household.myRole, original?.type ?? state.type);
  const balanceEntry = isBalanceEntry(state.type);

  const ctx: TxContext = {
    accounts: lookups.accounts,
    categories: lookups.categories,
    fallbackCurrency: household.baseCurrency,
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
    const { body } = buildUpdateBody(original, state, ctx);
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
  const activeAccounts = (keep: number | null) => lookups.accounts.filter((a) => !a.archived || a.id === keep);
  const accountOptions = (keep: number | null, exclude?: number | null) =>
    activeAccounts(keep)
      .filter((a) => a.id !== exclude)
      .map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }));
  const toAccount = accountById(lookups.accounts, state.toAccountId);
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

          {state.type === 'expense' || state.type === 'income' ? (
            <CategoryPicker
              kind={state.type}
              categories={lookups.categories}
              value={state.categoryId}
              onChange={(categoryId) => {
                haptic('selection');
                set({ categoryId });
              }}
              error={err('category')}
            />
          ) : null}

          {balanceEntry ? (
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

          <DayPicker value={state.day} onChange={(day) => set({ day })} today={dayKey(ctx.now, timezone)} error={err('day')} />

          {!balanceEntry && lookups.members.length > 1 ? (
            <MemberPicker members={lookups.members} value={state.memberId} onChange={(memberId) => set({ memberId })} />
          ) : null}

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
            {t(saveErrorKey(mutationError))}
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
          body={t('tx.deleteConfirmBody')}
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

function FieldError({ text }: { text: string | null }) {
  return text ? (
    <p role="alert" className="px-1 text-[13px] text-danger">
      {text}
    </p>
  ) : null;
}

/** Icon grid of top-level categories; a chip row for subcategories of the chosen one. */
function CategoryPicker({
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
function DayPicker({ value, onChange, today, error }: { value: string; onChange: (day: string) => void; today: string; error: string | null }) {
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
