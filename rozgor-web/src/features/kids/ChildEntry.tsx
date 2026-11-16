import { useRef, useState, type FormEvent, type ReactNode } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router';
import { ArrowDownLeft, ArrowLeftRight, ArrowUpRight, Info, LayoutGrid, Trash } from 'lucide-react';
import { ApiError } from '../../api/errors';
import { useAccounts, useCategories, useCreateTransaction, useDeleteTransaction, useTransaction, useUpdateTransaction } from '../../api/ledger';
import type { Account, Category, CategoryKind, Transaction, TransactionCreate, TransactionUpdate } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton, useGoBack } from '../../app/navigation';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { minorToInput } from '../../lib/amount';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { errorKey } from '../../lib/errorMessage';
import { formatDirected } from '../../lib/money';
import { safeReceiptUrl } from '../../lib/receipt';
import { uuid } from '../../lib/uuid';
import { EntryOr } from '../../offline/OnlineOr';
import { isOnline } from '../../offline/online';
import { isNetworkError, offlineEligible, useQueueTransaction } from '../../offline/queue';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { CategoryIcon } from '../../ui/CategoryIcon';
import { ChipGroup, Segmented, AmountInput } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { ExternalLink } from '../../ui/ExternalLink';
import { Field } from '../../ui/Field';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold, useMembers } from '../households/current';
import { childCanEdit } from '../households/permissions';
import { CategoryPicker, FieldError, Notice } from '../transactions/formParts';
import { DuplicateReceiptLink, SmartEntryLinks } from '../smart/SmartLinks';
import { NoAccountInCurrency } from '../smart/NoAccountInCurrency';
import { PocketMoneyItem } from './ChildHome';
import { friendlyCategories, walletAmount, walletDirection, walletOf } from './model';
import { buildChildBody, validateChildForm, type ChildDraft, type ChildField, type ChildFormState, type ChildType } from './childForm';

const NOTE_MAX = 500;
const TYPE_ICON: Record<ChildType, ReactNode> = {
  expense: <ArrowUpRight size={16} aria-hidden="true" />,
  income: <ArrowDownLeft size={16} aria-hidden="true" />,
  transfer: <ArrowLeftRight size={16} aria-hidden="true" />,
};


// ── Screens ────────────────────────────────────────────────────────────────

export function ChildNewTxScreen() {
  return (
    <EntryOr>
      <ChildNewTx />
    </EntryOr>
  );
}

function ChildNewTx() {
  const [params] = useSearchParams();
  const raw = params.get('type');
  const type: ChildType = raw === 'income' || raw === 'transfer' ? raw : 'expense';
  return <ChildEntryLoader type={type} />;
}

/** Waits for the wallet and categories, then opens the form with sensible defaults. */
export function ChildEntryLoader({ type, initial, draft }: { type: ChildType; initial?: Partial<ChildFormState>; draft?: ChildDraft }) {
  const { t } = useT();
  const { household } = useCurrentHousehold();
  const accounts = useAccounts(household.id);
  const categories = useCategories(household.id);
  if (accounts.isError || categories.isError) return <ErrorState error={accounts.error ?? categories.error} />;
  if (accounts.isPending || categories.isPending) return <LoadingState />;
  const own = walletOf(accounts.data, household.myMemberId);
  // A draft in some currency goes only to an account in that currency.
  const wallet = draft?.currency ? own.filter((a) => a.currency === draft.currency) : own;
  if (draft?.currency && wallet.length === 0) return <NoAccountInCurrency title={t('kids.spent')} currency={draft.currency} />;
  const first = wallet[0]?.id ?? null;
  const state: ChildFormState = {
    type,
    amount: '',
    categoryId: null,
    accountId: first,
    toAccountId: type === 'transfer' ? (wallet.find((a) => a.id !== first)?.id ?? null) : null,
    note: '',
    ...initial,
  };
  if (state.accountId !== null && !wallet.some((a) => a.id === state.accountId)) state.accountId = first;
  return <ChildEntryForm original={null} initial={state} wallet={wallet} categories={categories.data} draft={draft} />;
}

export function ChildTxScreen() {
  const { t } = useT();
  const params = useParams();
  const id = Number(params.transactionId);
  const { household } = useCurrentHousehold();
  const query = useTransaction(household.id, id);
  const accounts = useAccounts(household.id);
  const categories = useCategories(household.id);
  if (!Number.isSafeInteger(id) || id <= 0 || query.isError) {
    return (
      <>
        <ScreenHeader title={t('kids.tx.title')} back />
        <ErrorState error={query.error} messageKey={query.isError ? undefined : 'error.not_found'} />
      </>
    );
  }
  if (query.isPending || accounts.isPending || categories.isPending) return <LoadingState />;
  const tx = query.data;
  const wallet = walletOf(accounts.data ?? [], household.myMemberId);
  if (childCanEdit(tx, household.myMemberId) && (tx.type === 'expense' || tx.type === 'income' || tx.type === 'transfer')) {
    const initial: ChildFormState = {
      type: tx.type,
      amount: minorToInput(tx.amountMinor, tx.currency),
      categoryId: tx.categoryId,
      accountId: tx.accountId,
      toAccountId: tx.toAccountId,
      note: tx.note,
    };
    return <ChildEntryForm key={tx.id} original={tx} initial={initial} wallet={wallet} categories={categories.data ?? []} />;
  }
  return <ChildTxView tx={tx} wallet={wallet} categories={categories.data ?? []} />;
}

/** Someone else's entry (a parent's, the opening balance): shown as it is, saying who made it. */
function ChildTxView({ tx, wallet, categories }: { tx: Transaction; wallet: readonly Account[]; categories: readonly Category[] }) {
  const { t } = useT();
  const { household, timezone } = useCurrentHousehold();
  const { members } = useMembers();
  const own = new Set(wallet.map((a) => a.id));
  const direction = walletDirection(tx, own);
  const money = walletAmount(tx, own);
  const category = categories.find((c) => c.id === tx.categoryId);
  const author = members.find((m) => m.id === tx.createdBy);
  const receipt = safeReceiptUrl(tx.receiptUrl);
  const awaitingMe = tx.confirmStatus === 'pending' && tx.confirmMemberId === household.myMemberId;
  return (
    <>
      <ScreenHeader title={category?.name ?? t(tx.type === 'transfer' ? (direction === 'in' ? 'kids.tx.moneyIn' : 'kids.tx.moneyOut') : `tx.type.${tx.type}`)} back />
      <div className="mb-4 rounded-2xl bg-surface px-5 py-5">
        <p className={`text-[32px] font-semibold tabular ${direction === 'in' ? 'text-accent' : ''}`}>{formatDirected(money.amountMinor, money.currency, direction)}</p>
        <p className="text-[15px] text-ink-muted">{formatDay(t, dayKey(tx.occurredAt, timezone), dayKey(new Date(), timezone))}</p>
        {tx.note ? <p className="mt-2 text-[15px] italic">{tx.note}</p> : null}
      </div>
      <div className="flex flex-col gap-2">
        {awaitingMe ? (
          <div className="overflow-hidden rounded-2xl bg-surface">
            <PocketMoneyItem tx={tx} giver={author} />
          </div>
        ) : null}
        <Notice icon={<Info size={18} aria-hidden="true" />}>{author && !author.isMe ? t('kids.tx.readOnly', { name: author.displayName }) : t('kids.tx.readOnlySystem')}</Notice>
        {receipt ? <ExternalLink href={receipt}>{t('tx.openReceipt')}</ExternalLink> : null}
      </div>
    </>
  );
}

// ── The form ───────────────────────────────────────────────────────────────

function saveErrorKey(error: unknown): MessageKey {
  if (error instanceof ApiError) {
    if (error.code === 'forbidden') return 'kids.err.forbidden';
    if (error.code === 'duplicate_receipt') return 'tx.err.duplicateReceipt';
    if (error.code === 'conflict') return 'tx.err.conflict';
  }
  return errorKey(error);
}

export function ChildEntryForm({
  original,
  initial,
  wallet,
  categories,
  draft,
}: {
  original: Transaction | null;
  initial: ChildFormState;
  wallet: readonly Account[];
  categories: readonly Category[];
  draft?: ChildDraft;
}) {
  const { t } = useT();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const { household } = current;
  const hid = household.id;
  const goBack = useGoBack('/');
  const navigate = useNavigate();
  const queue = useQueueTransaction(current.me.user.id);
  const [state, setState] = useState(initial);
  // A receipt fetched after the form opened merges in; the picked category and account stay.
  const [prefillSeen, setPrefillSeen] = useState(draft?.prefill);
  if (draft?.prefill !== prefillSeen) {
    const p = draft?.prefill;
    setPrefillSeen(p);
    if (p) setState((s) => ({ ...s, amount: p.amount, note: s.note.trim() ? s.note : p.note }));
  }
  const [submitted, setSubmitted] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [queueable, setQueueable] = useState<TransactionCreate | null>(null);
  // The draft's key until it cannot be used: a 409, or a change to what was drafted after a failure.
  const [failedOnce, setFailedOnce] = useState(false);
  const [draftKeyDropped, setDraftKeyDropped] = useState(false);
  const changedFromDraft = state.type !== initial.type || state.amount !== initial.amount || state.accountId !== initial.accountId || state.categoryId !== initial.categoryId;
  const draftKey = draft?.clientId && !draftKeyDropped && !(failedOnce && changedFromDraft) ? draft.clientId : null;
  const clientIds = useRef(new Map<string, string>());
  const create = useCreateTransaction(hid);
  const update = useUpdateTransaction(hid, original?.id ?? 0);
  const remove = useDeleteTransaction(hid);
  const set = (patch: Partial<ChildFormState>) => setState((s) => ({ ...s, ...patch }));
  const { errors, amountMinor } = validateChildForm(state, wallet);
  const err = (field: ChildField) => (submitted && errors[field] ? t(errors[field]) : null);
  const account = wallet.find((a) => a.id === state.accountId);
  const currency = account?.currency ?? household.baseCurrency;
  const pending = create.isPending || update.isPending;
  const mutationError = original ? update.error : create.error;
  const kind: CategoryKind | null = state.type === 'transfer' ? null : state.type;
  const types: ChildType[] = wallet.length > 1 ? ['expense', 'income', 'transfer'] : ['expense', 'income'];
  const title = original ? t('kids.tx.edit') : t(state.type === 'expense' ? 'kids.spent' : state.type === 'income' ? 'kids.received' : 'kids.moveOwn');

  const switchType = (type: ChildType) => {
    if (type === state.type) return;
    haptic('selection');
    set({ type, categoryId: null, toAccountId: type === 'transfer' ? (wallet.find((a) => a.id !== state.accountId)?.id ?? null) : null });
  };

  const toOutbox = (body: TransactionCreate) => {
    if (!body.clientId) return;
    haptic('success');
    queue(hid, { ...body, clientId: body.clientId }, {
      account: account?.name ?? '…',
      category: categories.find((c) => c.id === body.categoryId)?.name ?? null,
      currency,
    });
    void navigate('/outbox', { replace: true });
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (pending) return;
    setSubmitted(true);
    setQueueable(null);
    if (amountMinor === null) return haptic('error');
    if (!original) {
      const signature = JSON.stringify(state);
      let clientId = draftKey ?? clientIds.current.get(signature);
      if (!clientId) clientIds.current.set(signature, (clientId = uuid()));
      const body = buildChildBody(state, amountMinor, clientId, draft);
      if (!isOnline() && offlineEligible(body)) return toOutbox(body);
      void create.mutateAsync(body).then(
        () => {
          haptic('success');
          goBack();
        },
        (error: unknown) => {
          if (error instanceof ApiError && error.code === 'conflict') {
            clientIds.current.delete(signature);
            if (draftKey) setDraftKeyDropped(true);
          }
          setFailedOnce(true);
          if (isNetworkError(error) && offlineEligible(body)) setQueueable(body);
          haptic('error');
        },
      );
      return;
    }
    const patch: TransactionUpdate = {};
    if (amountMinor !== original.amountMinor) patch.amountMinor = amountMinor;
    if (state.accountId !== original.accountId && state.accountId !== null) patch.accountId = state.accountId;
    if (state.type === 'transfer' && state.toAccountId !== original.toAccountId && state.toAccountId !== null) patch.toAccountId = state.toAccountId;
    if (state.type !== 'transfer' && state.categoryId !== original.categoryId && state.categoryId !== null) patch.categoryId = state.categoryId;
    if (state.note.trim() !== original.note) patch.note = state.note.trim();
    if (Object.keys(patch).length === 0) return goBack();
    void update.mutateAsync(patch).then(
      () => {
        haptic('success');
        goBack();
      },
      () => haptic('error'),
    );
  };

  const accountChips = (exclude?: number | null) =>
    wallet.filter((a) => a.id !== exclude).map((a) => ({ value: a.id, label: a.name }));

  return (
    <>
      <ScreenHeader
        title={title}
        back
        actions={
          original ? (
            <button type="button" className={`-mr-2 ${iconButton} text-danger`} aria-label={t('tx.delete')} onClick={() => setConfirmDelete(true)}>
              <Trash size={20} aria-hidden="true" />
            </button>
          ) : null
        }
      />
      {!original && !draft ? <SmartEntryLinks /> : null}
      {draft?.notices ? <div className="mb-4 flex flex-col gap-2">{draft.notices}</div> : null}
      <form onSubmit={onSubmit} noValidate aria-label={title}>
        <div className="flex min-w-0 flex-col gap-5">
          {!original && !draft?.lockType ? (
            <Segmented
              label={t('tx.type.label')}
              value={state.type}
              onChange={switchType}
              options={types.map((value) => ({ value, label: t(value === 'expense' ? 'kids.type.expense' : value === 'income' ? 'kids.type.income' : 'kids.type.transfer'), icon: TYPE_ICON[value] }))}
            />
          ) : null}

          <AmountInput label={t('kids.amount')} value={state.amount} onChange={(amount) => set({ amount })} currency={currency} autoFocus={!original && !state.amount} error={err('amount')} />

          {kind ? (
            <FriendlyCategoryPicker
              kind={kind}
              categories={categories}
              value={state.categoryId}
              onChange={(categoryId) => {
                haptic('selection');
                set({ categoryId });
              }}
              error={err('category')}
            />
          ) : null}

          {wallet.length > 1 || state.type === 'transfer' ? (
            <div className="flex flex-col gap-1">
              <ChipGroup
                label={state.type === 'transfer' ? t('tx.fromAccount') : t('kids.whichWallet')}
                value={state.accountId}
                options={accountChips()}
                onChange={(accountId) => set({ accountId, ...(accountId === state.toAccountId ? { toAccountId: null } : {}) })}
              />
              <FieldError text={err('account')} />
            </div>
          ) : (
            <FieldError text={err('account')} />
          )}

          {state.type === 'transfer' ? (
            <div className="flex flex-col gap-1">
              <ChipGroup label={t('tx.toAccount')} value={state.toAccountId} options={accountChips(state.accountId)} onChange={(toAccountId) => set({ toAccountId })} />
              <FieldError text={err('toAccount')} />
            </div>
          ) : null}

          <Field
            label={t('kids.note')}
            placeholder={t('kids.notePlaceholder')}
            value={state.note}
            onChange={(e) => set({ note: e.target.value })}
            maxLength={NOTE_MAX}
            autoComplete="off"
            enterKeyHint="done"
          />
        </div>

        {mutationError ? (
          <div role="alert" className="mt-4 flex flex-col gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            <p>{t(draft?.clientId && mutationError instanceof ApiError && mutationError.code === 'conflict' ? 'smart.bank.conflictNew' : saveErrorKey(mutationError))}</p>
            <DuplicateReceiptLink error={mutationError} />
            {queueable ? (
              <Button variant="secondary" onClick={() => toOutbox(queueable)}>
                {t('tx.toOutbox')}
              </Button>
            ) : null}
          </div>
        ) : null}

        <StickyActions>
          <Button type="submit" block loading={pending} className="min-h-14 text-[17px]">
            {t('common.save')}
          </Button>
        </StickyActions>
      </form>

      {original ? (
        <ConfirmDialog
          open={confirmDelete}
          title={t('tx.deleteConfirmTitle')}
          body={t('kids.deleteBody')}
          confirmLabel={t('tx.delete')}
          loading={remove.isPending}
          error={remove.isError ? t(saveErrorKey(remove.error)) : null}
          onCancel={() => setConfirmDelete(false)}
          onConfirm={() =>
            void remove.mutateAsync(original.id).then(
              () => {
                haptic('success');
                setConfirmDelete(false);
                goBack();
              },
              () => haptic('error'),
            )
          }
        />
      ) : null}
    </>
  );
}

/** A handful of friendly tiles first; "Hammasi" opens the full grid (with subcategories). */
function FriendlyCategoryPicker({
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
  const friendly = friendlyCategories(categories, kind);
  const outside = value !== null && !friendly.some((c) => c.id === value);
  const [all, setAll] = useState(outside);
  if (all || outside) {
    return (
      <div className="flex flex-col gap-1">
        <span className="px-1 text-[14px] font-medium text-ink-muted">{t('tx.category')}</span>
        <CategoryPicker kind={kind} categories={categories} value={value} onChange={onChange} error={error} />
      </div>
    );
  }
  return (
    <div className="flex flex-col gap-1.5">
      <span className="px-1 text-[14px] font-medium text-ink-muted">{t('kids.whatFor')}</span>
      <div role="radiogroup" aria-label={t('tx.category')} className="grid grid-cols-3 gap-2">
        {friendly.map((c) => {
          const checked = c.id === value;
          return (
            <button
              key={c.id}
              type="button"
              role="radio"
              aria-checked={checked}
              onClick={() => onChange(c.id)}
              className={
                'flex min-h-[84px] flex-col items-center justify-center gap-1.5 rounded-2xl border px-1 text-center text-[14px] ' +
                (checked ? 'border-accent bg-accent-soft' : 'border-transparent bg-surface')
              }
            >
              <CategoryIcon icon={c.icon} size={26} className={checked ? 'text-accent' : 'text-ink-muted'} />
              <span className="line-clamp-2 leading-tight">{c.name}</span>
            </button>
          );
        })}
        <button type="button" onClick={() => setAll(true)} className="flex min-h-[84px] flex-col items-center justify-center gap-1.5 rounded-2xl border border-dashed border-line px-1 text-[14px] text-link">
          <LayoutGrid size={26} aria-hidden="true" />
          {t('kids.allCategories')}
        </button>
      </div>
      <FieldError text={error} />
    </div>
  );
}
