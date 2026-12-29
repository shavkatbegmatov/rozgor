import { lazy, Suspense, useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react';

import { useQueryClient } from '@tanstack/react-query';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { ArrowDownLeft, ArrowLeftRight, ArrowUpRight, ChevronRight, CircleAlert, CircleCheck, CircleX, Copy, Equal, Hourglass, Info, Lock, Plus, Trash, TriangleAlert } from 'lucide-react';
import { ApiError, isNetworkError } from '../../api/errors';
import { isOnline } from '../../offline/online';
import { offlineEligible, useQueueTransaction } from '../../offline/queue';
import { receiptLinesFit, safeReceiptUrl } from '../../lib/receipt';
import { ExternalLink } from '../../ui/ExternalLink';
import { DuplicateReceiptLink, SmartEntryLinks } from '../smart/SmartLinks';
import { isTransactionDeleted, useCreateTransaction, useDeleteTransaction, useRelatedTransactions, useSetTransactionBalance, useTransaction, useUpdateTransaction } from '../../api/ledger';
import { useProperties, useUtilityServices } from '../../api/utilities';
import type { InternalDebtMode, Member, Property, Transaction, TransactionAccountBalance, TransactionBalanceStatus, TransactionCreate, UtilityService } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton, useGoBack } from '../../app/navigation';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { formatDay, monthName } from '../../lib/dateLabels';
import { dayKey, monthKey, parseMonthKey, shiftDay, shiftMonth } from '../../lib/dates';
import { minorToInput, parseAmount } from '../../lib/amount';
import { resolveAmountExpression } from '../../lib/amountCalc';
import { errorKey, transactionErrorKey } from '../../lib/errorMessage';
import { clearFlash, peekFlash, setFlash } from '../../lib/flash';
import { formatMoney } from '../../lib/money';
import { showToast } from '../../lib/toast';
import { uuid } from '../../lib/uuid';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup, Segmented, SelectField } from '../../ui/controls';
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
  currentPeriod,
  effectivePeriod,
  effectiveServiceId,
  expenseLoanOffered,
  hasNoAccount,
  isBalanceEntry,
  isDebtMovement,
  isEntryType,
  isLoanChoice,
  isSecret,
  linkedLoan,
  loanOffered,
  loanOutcome,
  meaningChanges,
  mismatchedService,
  needsToAmount,
  purposeOffered,
  SECRET_MAX_DAYS,
  secretOffered,
  serviceOptions,
  stateFromTransactionWithMeaning,
  suggestCashbackAccount,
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
import { debtPartyName, sealedForMe, useLookups, type Lookups } from './lookups';
import { ConfirmActions } from './ConfirmActions';
import { CategoryPicker, CheckRow, DayPicker, FieldError, Notice } from './formParts';
import { useFrequentExpenses } from './api';
import { quickEntryItems, quickEntryOffered, type QuickItem } from './quickEntry';
import { QuickEntryStrip } from './QuickEntryStrip';
import { defaultAccountId, rememberAccount } from './accountMemory';
import { switchDraft, type SmartMove } from './smartMove';
import { internalWording } from '../debts/wording';
import { activeServices, servicePayState } from '../utilities/due';
import type { ReceiptItemInput } from '../smart/api';

/** The receipt's saved lines on a receipt transaction: its own chunk, loaded only for receipts. */
const ReceiptItemsPanel = lazy(() => import('../smart/ReceiptItemsPanel').then((m) => ({ default: m.ReceiptItemsPanel })));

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
  cashback: 'amount.err.invalid',
  cashbackAccount: 'tx.err.cashbackAccountRequired',
  secretUntil: 'tx.err.secretRequired',
  statedBalance: 'amount.err.invalid',
  toStatedBalance: 'amount.err.invalid',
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
  secret_range: 'tx.err.secretRange',
};

function txErrorKey(field: TxField, code: TxErrorCode): MessageKey {
  return code === 'required' ? REQUIRED[field] : BY_CODE[code];
}

/** Server errors on save (shared with expert mode). */
const saveErrorKey = transactionErrorKey;

// ── Screens ────────────────────────────────────────────────────────────────

export function NewTransactionScreen() {
  const { t } = useT();
  const [params] = useSearchParams();
  const current = useCurrentHousehold();
  const lookups = useLookups();
  const services = useUtilityServices(current.household.id, current.can('ledger.read'));
  const rawType = params.get('type');
  const type: EntryType = isEntryType(rawType) ? rawType : 'expense';
  // `service`: "Toʻlov yozish" on a utility service — an expense in its category, linked to it.
  const rawService = params.get('service');
  const serviceParam = type === 'expense' && rawService && /^\d+$/.test(rawService) ? Number(rawService) : null;
  const [duplicated] = useState(() => peekFlash<TxFormState>('tx.duplicate') ?? null);
  useEffect(() => {
    if (duplicated) clearFlash('tx.duplicate');
  }, [duplicated]);

  if (!current.can('tx.write')) {
    return (
      <>
        <ScreenHeader title={t('tx.new.title')} back />
        <ErrorState messageKey="tx.noAccess" />
      </>
    );
  }
  if (lookups.error) return <ErrorState error={lookups.error} />;
  if (lookups.isPending || (serviceParam !== null && services.isPending)) return <LoadingState />;
  const linkedService = serviceParam !== null ? services.data?.find((s) => s.id === serviceParam && !s.archived) : undefined;
  const serviceCategory = linkedService ? lookups.category(linkedService.categoryId) : undefined;
  // Opened from a service that is due: the bill is for the month of its billing date.
  const due = linkedService ? servicePayState(linkedService, dayKey(new Date(), current.timezone)) : null;
  const duePeriod = due && due.dueOn && (due.state === 'overdue' || due.state === 'today' || due.state === 'soon') ? due.dueOn.slice(0, 7) : null;

  // The form reads `initial` only when it mounts, so a background refetch never resets what the user typed.
  const hid = current.household.id;
  const myMemberId = current.household.myMemberId;
  // `from` / `to`: prefilled by a link (e.g. "pay back a family debt"); only active accounts count.
  const linked = (name: string) => {
    const raw = params.get(name);
    const account = raw && /^\d+$/.test(raw) ? lookups.account(Number(raw)) : undefined;
    return account && !account.archived ? account.id : null;
  };
  const linkedTo = type === 'transfer' ? linked('to') : null;
  // A named destination always wins ("Pul qoʻshish" on a goal must be a transfer *into* its account):
  // the source is the linked one when it differs, otherwise a default chosen among the other accounts.
  const rawFrom = type === 'transfer' ? linked('from') : null;
  const linkedFrom = rawFrom !== null && rawFrom !== linkedTo ? rawFrom : null;
  const accountId = linkedFrom ?? defaultAccountId(hid, type, lookups.accounts, myMemberId, linkedTo);
  const toAccountId = linkedTo ?? (type === 'transfer' ? defaultAccountId(hid, 'transferTo', lookups.accounts, myMemberId, accountId) : null);
  // A loan is preselected only between the two linked accounts, never between defaults that merely
  // filled a gap (they could be the viewer's own, i.e. a loan nobody meant).
  const rawLoan = params.get('loan');
  const loan: TransferChoice | null =
    linkedFrom !== null && linkedTo !== null && linkedTo !== linkedFrom && (rawLoan === 'lend' || rawLoan === 'repay') ? rawLoan : null;
  // `purpose`: e.g. "Choʻntak puli berish" from the children's screen — only towards a named account.
  const rawPurpose = params.get('purpose');
  const purpose = linkedTo !== null && (PURPOSE_CHOICES as readonly string[]).includes(rawPurpose ?? '') ? (rawPurpose as TransferChoice) : null;
  const initial: TxFormState = duplicated ?? {
    type,
    amount: '',
    toAmount: '',
    categoryId: serviceCategory && !serviceCategory.archived && serviceCategory.kind === 'expense' ? serviceCategory.id : null,
    accountId,
    toAccountId,
    day: dayKey(new Date(), current.timezone),
    memberId: myMemberId,
    note: '',
    purpose: loan ?? purpose,
    fee: '',
    cashback: '',
    cashbackAccountId: null,
    expenseLoan: false,
    utilityServiceId: linkedService?.id ?? null,
    utilityPeriod: duePeriod,
    secretUntil: null,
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

/** What a smart draft adds to the create body (see SmartDraft). */
function withSmart(body: TransactionCreate, state: TxFormState, smart: SmartDraft | undefined, remember: boolean, timezone: string): TransactionCreate {
  if (!smart) return body;
  const out: TransactionCreate = { ...body };
  if (smart.receiptRef && body.type === 'expense') {
    out.receiptRef = smart.receiptRef;
    // The lines go along only while they explain the amount (the user may have changed it).
    if (smart.receiptItems?.length && receiptLinesFit(body.amountMinor, smart.receiptItems)) out.receiptItems = smart.receiptItems;
  }
  if (smart.occurredAt && state.day === dayKey(smart.occurredAt, timezone)) out.occurredAt = smart.occurredAt;
  const phrase = smart.remember?.phrase.trim().slice(0, 60);
  // A secret expense teaches nothing (the server ignores it too).
  if (remember && phrase && (body.type === 'expense' || body.type === 'income') && body.categoryId !== undefined && body.secretUntil === undefined) out.rememberPhrase = phrase;
  return out;
}

/**
 * A new transaction prefilled from a bank message or a receipt (features/smart). The form stays the
 * same; these only add what the draft brings along.
 */
export interface SmartDraft {
  /** The bank message's stable key: the same message can never be recorded twice. */
  clientId?: string;
  /** Receipt identifier (expense only): one receipt, one transaction in the household. */
  receiptRef?: string;
  /** The receipt's lines fetched from the tax system (with receiptRef): saved with the expense. */
  receiptItems?: ReceiptItemInput[];
  /**
   * A receipt's content fetched or pasted after the form opened (a new object each time): its total
   * replaces the amount, its shop fills an empty note, and an optional payment-type account hint
   * selects the matching account; what the user already picked otherwise stays.
   */
  prefill?: { amount: string; note: string; accountId?: number | null };
  /** The exact time from the message or receipt, used while the day is left as it was. */
  occurredAt?: string | null;
  /** Only accounts in this currency are offered (when there is one). */
  currency?: string;
  /** A receipt is always an expense. */
  lockType?: boolean;
  /** "Bu doʻkonni eslab qol" for this merchant (→ rememberPhrase); `on` is the initial state. */
  remember?: { phrase: string; on: boolean } | null;
  /** Hints above the form (card digits, the balance difference). */
  notices?: ReactNode;
  /**
   * The bank message's key met `409 conflict`: this user saved the message before, differently.
   * Returns that transaction (asked again from the parse endpoint), or null if it cannot be found.
   */
  findRecorded?: () => Promise<number | null>;
  /** The message can be one side of a transfer: how the type switches both ways (smartMove.ts). */
  move?: SmartMove;
  /** Batch smart entry: override post-save navigation so the user returns to the batch list. */
  onSaved?: (saved: Transaction) => void;
}

export function TransactionForm({
  original,
  originalLoan = null,
  initial,
  lookups,
  smart,
}: {
  original: Transaction | null;
  originalLoan?: InternalDebtMode | null;
  initial: TxFormState;
  lookups: Lookups;
  smart?: SmartDraft;
}) {
  const { t } = useT();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const hid = household.id;
  const goBack = useGoBack(original ? '/history' : '/');
  const navigate = useNavigate();
  const queue = useQueueTransaction(current.me.user.id);
  const [state, setState] = useState(initial);
  // A prefill that arrived after the form opened merges into it (the form is not started again).
  const [prefillSeen, setPrefillSeen] = useState(smart?.prefill);
  if (smart?.prefill !== prefillSeen) {
    const p = smart?.prefill;
    setPrefillSeen(p);
    if (p) {
      setState((s) => ({
        ...s,
        amount: p.amount,
        note: s.note.trim() ? s.note : p.note,
        ...(p.accountId !== undefined && p.accountId !== null ? { accountId: p.accountId } : {}),
      }));
    }
  }
  const [submitted, setSubmitted] = useState(false);
  const [cashbackOpen, setCashbackOpen] = useState(() => !!initial.cashback?.trim());
  const [remember, setRemember] = useState(smart?.remember?.on ?? false);
  // No connection on save: a plain expense or income can wait in the outbox (offered after a failure).
  const [queueable, setQueueable] = useState<TransactionCreate | null>(null);
  // The bank message's key (smart.clientId): used until it cannot be — after a failed attempt the
  // user changed what was drafted (a new request), or a 409 said this message is saved differently.
  const [failedOnce, setFailedOnce] = useState(false);
  const [bankKeyDropped, setBankKeyDropped] = useState(false);
  const [recordedAs, setRecordedAs] = useState<number | null>(null);
  // A secret is part of the request too: turning it on (or changing its day) after a failed attempt
  // must not reuse the message key of a plain one (the server would answer 409, never "saved").
  const changedFromDraft =
    state.type !== initial.type ||
    state.amount !== initial.amount ||
    state.accountId !== initial.accountId ||
    state.categoryId !== initial.categoryId ||
    (state.cashback ?? '') !== (initial.cashback ?? '') ||
    (state.cashbackAccountId ?? null) !== (initial.cashbackAccountId ?? null) ||
    (state.secretUntil ?? null) !== (initial.secretUntil ?? null);
  const bankKey = smart?.clientId && !bankKeyDropped && !(failedOnce && changedFromDraft) ? smart.clientId : null;
  // Idempotency keys per exact form content: an identical retry (the response was lost) reuses its
  // key, so the server returns the saved transaction instead of a duplicate; any change gets a new key.
  const clientIds = useRef(new Map<string, string>());
  const [confirmDelete, setConfirmDelete] = useState(false);
  // A category change that no longer suits the linked service: drop the link? (kept unless confirmed)
  const [unlinkAsk, setUnlinkAsk] = useState<UtilityService | null>(null);
  const create = useCreateTransaction(hid);
  const update = useUpdateTransaction(hid, original?.id ?? 0);
  const remove = useDeleteTransaction(hid);
  // A transfer's fee or an expense's cashback is a separate transaction linked by relatedId:
  // loaded here so it shows with the parent even when it is nowhere in the loaded history.
  const related = useRelatedTransactions(hid, original?.id ?? 0, original?.type === 'transfer' || original?.type === 'expense');
  const fee = related.data?.find((x) => x.type === 'expense' && x.relatedId === original?.id);
  const cashbackTx = related.data?.find((x) => x.type === 'income' && x.relatedId === original?.id);
  // A proxy records transactions but does not edit or delete opening / adjustment rows; another
  // member's secret expense is changed only by its author until it opens.
  const readOnly = !canEditTransaction(household.myRole, original?.type ?? state.type) || (original !== null && sealedForMe(original));
  const secret = isSecret(state);
  const balanceEntry = isBalanceEntry(state.type);
  const debtMovement = isDebtMovement(state.type);
  const utilityServices = useUtilityServices(hid, current.can('ledger.read'));
  const properties = useProperties(hid, current.can('ledger.read'));
  const linkable = linkableServices(utilityServices.data, properties.data, original?.utilityServiceId ?? null);
  // «Tez yozish»: the member's frequent "category + account" pairs on a new, plain expense. Loaded
  // with the form (also while it shows income or a transfer, so switching to expense finds them);
  // still loading or failed — no strip: it only speeds things up, it never stands in the way.
  const amountInput = useRef<HTMLInputElement>(null);
  const quickOffered = quickEntryOffered({ editing: original !== null, prefilled: smart !== undefined, linkedServiceId: initial.utilityServiceId });
  const frequent = useFrequentExpenses(hid, quickOffered);
  const quickItems = quickOffered && state.type === 'expense' && frequent.data ? quickEntryItems(frequent.data, lookups) : [];

  const ctx: TxContext = {
    services: linkable,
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
  // A change after a failed save drops the offer to queue the body that failed (it is no longer
  // what the form says, e.g. "Sirli" was turned on since).
  const set = (patch: Partial<TxFormState>) => {
    setState((s) => ({ ...s, ...patch }));
    setQueueable(null);
  };
  const pending = create.isPending || update.isPending;
  const mutationError = original ? update.error : create.error;

  const switchType = (type: EntryType) => {
    if (type === state.type) return;
    haptic('selection');
    if (smart?.move) return set(switchDraft(state, type, smart.move));
    const accountId = defaultAccountId(hid, type, lookups.accounts, household.myMemberId) ?? state.accountId;
    set({
      type,
      categoryId: null,
      accountId,
      toAccountId: type === 'transfer' ? defaultAccountId(hid, 'transferTo', lookups.accounts, household.myMemberId, accountId) : null,
      toAmount: '',
      purpose: null,
      fee: '',
      cashback: '',
      cashbackAccountId: null,
      expenseLoan: false,
      utilityServiceId: null,
      utilityPeriod: null,
      secretUntil: null,
      statedBalance: '',
      toStatedBalance: '',
      statedBalanceSource: undefined,
      verifyBalance: false,
    });
  };

  const onSaved = (saved?: Transaction, keepOpen = false) => {
    haptic('success');
    if (isEntryType(state.type) && state.accountId !== null) {
      rememberAccount(hid, state.type, state.accountId);
      if (state.type === 'transfer' && state.toAccountId !== null) rememberAccount(hid, 'transferTo', state.toAccountId);
    }
    if (!original && saved) {
      showToast({
        text: t('toast.saved', { amount: formatMoney(saved.amountMinor, saved.currency) }),
        action: { label: t('toast.open'), to: `/tx/${saved.id}` },
      });
    } else if (original) {
      showToast({ text: t('toast.updated') });
    }
    if (keepOpen && !original) {
      clientIds.current.clear();
      setSubmitted(false);
      setQueueable(null);
      setFailedOnce(false);
      setState((s) => ({
        ...s,
        amount: '',
        toAmount: '',
        fee: '',
        cashback: '',
        statedBalance: '',
        toStatedBalance: '',
        verifyBalance: false,
        note: '',
        secretUntil: null,
      }));
      setTimeout(() => amountInput.current?.focus(), 0);
      return;
    }
    if (smart?.onSaved && saved) {
      smart.onSaved(saved);
      return;
    }
    goBack();
  };

  // Into the outbox with this very clientId: if an earlier attempt did reach the server, the replay
  // gets that transaction back instead of writing a second one.
  const toOutbox = (body: TransactionCreate) => {
    if (!body.clientId) return;
    haptic('success');
    queue(hid, { ...body, clientId: body.clientId }, {
      account: lookups.account(body.accountId)?.name ?? '…',
      category: lookups.category(body.categoryId)?.name ?? null,
      currency: lookups.account(body.accountId)?.currency ?? household.baseCurrency,
    });
    void navigate('/outbox', { replace: true });
  };

  // mutateAsync, not mutate(…, { onSuccess }): its promise settles even if this component has been
  // remounted or replaced meanwhile, so "saved, go back" cannot be lost.
  const submitForm = (keepOpen: boolean) => {
    if (readOnly || pending) return;
    setSubmitted(true);
    setQueueable(null);
    const activeCurrency = amountCurrency(state, ctx);
    const resolved = resolveAmountExpression(state.amount, activeCurrency, { allowNegative: balanceEntry });
    const effective = resolved !== null ? { ...state, amount: resolved } : state;
    if (resolved !== null) setState(effective);

    if (!original) {
      const signature = JSON.stringify(effective);
      let clientId = bankKey ?? clientIds.current.get(signature);
      if (!clientId) clientIds.current.set(signature, (clientId = uuid()));
      const { body: built } = buildCreateBody(effective, ctx, clientId);
      if (!built) return haptic('error');
      const body = withSmart(built, effective, smart, remember, timezone);
      if (!isOnline() && offlineEligible(body)) return toOutbox(body);
      void create.mutateAsync(body).then(
        (saved) => onSaved(saved, keepOpen),
        (error: unknown) => {
          // 409 conflict: this key already saved something different (an earlier attempt whose answer
          // was lost). Never treated as success; the user is told, and the next tap uses a fresh key.
          if (error instanceof ApiError && error.code === 'conflict') {
            clientIds.current.delete(signature);
            if (bankKey) {
              // Saved before with other values: show that transaction; if it cannot be found, the
              // message key is dropped and the next save is a new transaction under the form's key.
              setBankKeyDropped(true);
              void (smart?.findRecorded?.() ?? Promise.resolve(null)).then((id) => setRecordedAs(id));
            }
          }
          setFailedOnce(true);
          if (isNetworkError(error) && offlineEligible(body)) setQueueable(body);
          haptic('error');
        },
      );
      return;
    }
    const { body } = buildUpdateBody(original, effective, ctx, originalLoan);
    if (!body) return haptic('error');
    if (Object.keys(body).length === 0) return goBack();
    void update.mutateAsync(body).then((saved) => onSaved(saved, false), () => haptic('error'));
  };

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    submitForm(false);
  };

  const canDuplicate = !!original && isEntryType(original.type) && current.can('tx.write') && !sealedForMe(original);
  const onDuplicate = () => {
    if (!original || !canDuplicate) return;
    haptic('light');
    setFlash('tx.duplicate', {
      ...state,
      day: dayKey(new Date(), timezone),
      fee: '',
      cashback: '',
      cashbackAccountId: null,
      statedBalance: '',
      toStatedBalance: '',
      statedBalanceSource: undefined,
      verifyBalance: false,
      secretUntil: null,
      utilityServiceId: null,
      utilityPeriod: null,
    } satisfies TxFormState);
    void navigate('/tx/new');
  };

  // Editing: in another currency the typed amount means different money, so it is cleared (or the
  // original restored when moving back) and must be re-entered in the new currency.
  const pickAccount = (accountId: number) => {
    const patch: Partial<TxFormState> = { accountId, ...(accountId === state.toAccountId ? { toAccountId: null } : {}) };
    const next = accountById(lookups.accounts, accountId);
    if (next && next.currency !== amountCurrency(state, ctx)) {
      patch.statedBalance = '';
      if (state.cashbackAccountId != null) {
        const cbAcc = accountById(lookups.accounts, state.cashbackAccountId);
        if (cbAcc && cbAcc.currency !== next.currency) patch.cashbackAccountId = null;
      }
      if (original) patch.amount = next.currency === original.currency ? minorToInput(original.amountMinor, original.currency) : '';
    }
    set(patch);
  };
  const pickToAccount = (toAccountId: number) => {
    const patch: Partial<TxFormState> = { toAccountId };
    const before = accountById(lookups.accounts, state.toAccountId);
    const next = accountById(lookups.accounts, toAccountId);
    if (next && before && next.currency !== before.currency) {
      patch.toStatedBalance = '';
      if (original) {
        patch.toAmount =
          original.toCurrency === next.currency && original.toAmountMinor !== null ? minorToInput(original.toAmountMinor, next.currency) : '';
      }
    }
    set(patch);
  };
  const pickCategory = (categoryId: number) => {
    haptic('selection');
    set({ categoryId });
    setUnlinkAsk(mismatchedService({ ...state, categoryId }, ctx));
  };
  // A quick-entry tap goes through the same setters as picking by hand (the service-link question,
  // the account rules); then the amount, if still empty, takes the focus — on a phone the keyboard opens.
  const pickQuick = (item: QuickItem) => {
    pickCategory(item.categoryId);
    pickAccount(item.accountId);
    if (!state.amount.trim()) amountInput.current?.focus();
  };
  const moved = currencyMoved(original, state, ctx);
  const toMoved = toCurrencyMoved(original, state, ctx);

  const currency = amountCurrency(state, ctx);
  // A draft in USD is only offered the USD accounts (when there are any).
  // A draft in USD is offered only USD accounts (the draft screens check that there is one).
  const draftCurrency = smart?.currency ?? null;
  const activeAccounts = (keep: number | null) =>
    lookups.accounts.filter(
      (a) => (!a.archived || a.id === keep) && (!debtMovement || a.currency === original?.currency) && (!draftCurrency || a.currency === draftCurrency),
    );
  const accountOptions = (keep: number | null, exclude?: number | null) =>
    activeAccounts(keep)
      .filter((a) => a.id !== exclude)
      .map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }));
  const toAccount = accountById(lookups.accounts, state.toAccountId);
  const fromAccount = accountById(lookups.accounts, state.accountId);
  const projectedOverdraft = (() => {
    if (!fromAccount || fromAccount.allowNegative) return null;
    if (state.type !== 'expense' && state.type !== 'transfer' && state.type !== 'debt_out') return null;
    const parsedAmt = parseAmount(state.amount, currency);
    if (!parsedAmt.ok || parsedAmt.minor <= 0n) return null;
    let feeMinor = 0n;
    if (state.type === 'transfer' && !original && state.fee?.trim()) {
      const parsedFee = parseAmount(state.fee, currency);
      if (parsedFee.ok && parsedFee.minor > 0n) feeMinor = parsedFee.minor;
    }
    let balBefore = BigInt(fromAccount.balanceMinor);
    if (original) {
      if (original.accountId === fromAccount.id) {
        if (original.type === 'expense' || original.type === 'transfer' || original.type === 'debt_out') balBefore += BigInt(original.amountMinor);
        else if (original.type === 'income' || original.type === 'debt_in' || original.type === 'opening' || original.type === 'adjustment') balBefore -= BigInt(original.amountMinor);
      } else if (original.toAccountId === fromAccount.id && original.type === 'transfer') {
        balBefore -= BigInt(original.toAmountMinor ?? original.amountMinor);
      }
    }
    const next = balBefore - parsedAmt.minor - feeMinor;
    return next < 0n ? next : null;
  })();
  const categoryKind = categoryKindFor(state, ctx, original);
  const nameOf = (memberId: number | null | undefined) => lookups.member(memberId)?.displayName ?? '…';
  const title = !original ? t('tx.new.title') : readOnly ? t(`tx.type.${original.type}`) : t(EDIT_TITLE[original.type]);

  return (
    <>
      <ScreenHeader
        title={title}
        back
        actions={
          original ? (
            <div className="-mr-2 flex items-center gap-0.5">
              {canDuplicate ? (
                <button type="button" className={`${iconButton} text-ink-muted`} aria-label={t('tx.duplicate')} onClick={onDuplicate}>
                  <Copy size={20} aria-hidden="true" />
                </button>
              ) : null}
              {!readOnly ? (
                <button type="button" className={`${iconButton} text-danger`} aria-label={t('tx.delete')} onClick={() => setConfirmDelete(true)}>
                  <Trash size={20} aria-hidden="true" />
                </button>
              ) : null}
            </div>
          ) : null
        }
      />
      {original ? <TransactionContext tx={original} lookups={lookups} fee={fee} cashbackTx={cashbackTx} /> : null}
      {!original && !smart && current.can('smart.entry') ? <SmartEntryLinks /> : null}
      {smart?.notices ? <div className="mb-4 flex flex-col gap-2">{smart.notices}</div> : null}
      <form onSubmit={onSubmit} noValidate aria-label={title}>
        <fieldset disabled={readOnly} className="flex min-w-0 flex-col gap-5">
          {!original && !smart?.lockType ? (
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
            quickTools={!readOnly && !balanceEntry}
            thousandsLabel={t('tx.addThousands')}
            calcApplyLabel={t('tx.calcApply')}
            hint={moved ? t('tx.currencyMoved', { currency }) : undefined}
            error={err('amount')}
            inputRef={amountInput}
          />

          {quickItems.length > 0 ? (
            <QuickEntryStrip items={quickItems} categoryId={state.categoryId} accountId={state.accountId} onPick={pickQuick} />
          ) : null}

          {categoryKind ? (
            <CategoryPicker kind={categoryKind} categories={lookups.categories} value={state.categoryId} onChange={pickCategory} error={err('category')} />
          ) : null}

          {!secret && serviceOptions(state, ctx).length > 0 ? (
            <ServicePicker
              services={serviceOptions(state, ctx)}
              properties={properties.data ?? []}
              value={effectiveServiceId(state, ctx)}
              onChange={(utilityServiceId) => set({ utilityServiceId })}
            />
          ) : null}

          {!secret && effectiveServiceId(state, ctx) !== null ? (
            <PeriodPicker value={effectivePeriod(state, ctx)} current={currentPeriod(ctx)} onChange={(utilityPeriod) => set({ utilityPeriod })} />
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

          {projectedOverdraft !== null && fromAccount ? (
            <Notice icon={<TriangleAlert size={18} aria-hidden="true" />} tone="danger">
              {t('tx.bal.overdraftWarn', { amount: formatMoney(projectedOverdraft, fromAccount.currency) })}
            </Notice>
          ) : null}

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

          {!original && state.type === 'expense' && !secret && household.myRole !== 'child' ? (
            cashbackOpen || !!state.cashback?.trim() || !!errors.cashback || !!errors.cashbackAccount ? (
              <div className="flex flex-col gap-3 rounded-xl border border-line bg-surface/50 p-3.5">
                <AmountInput
                  label={t('tx.cashback')}
                  hint={t('tx.cashbackHint')}
                  value={state.cashback ?? ''}
                  onChange={(cashback) => set({ cashback })}
                  currency={currency}
                  size="normal"
                  error={err('cashback')}
                />
                <div className="flex flex-col gap-1">
                  <ChipGroup
                    label={t('tx.cashbackAccount')}
                    value={state.cashbackAccountId ?? null}
                    options={activeAccounts(null)
                      .filter((a) => a.currency === currency)
                      .map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }))}
                    onChange={(cashbackAccountId) => set({ cashbackAccountId })}
                  />
                  <FieldError text={err('cashbackAccount')} />
                </div>
              </div>
            ) : (
              <div>
                <Button
                  variant="secondary"
                  icon={<Plus size={18} aria-hidden="true" />}
                  onClick={() => {
                    setCashbackOpen(true);
                    if (state.cashbackAccountId == null) {
                      const suggested = suggestCashbackAccount(activeAccounts(null), currency);
                      if (suggested !== null) set({ cashbackAccountId: suggested });
                    }
                  }}
                >
                  {t('tx.cashbackAdd')}
                </Button>
              </div>
            )
          ) : null}

          <DayPicker value={state.day} onChange={(day) => set({ day })} today={dayKey(ctx.now, timezone)} error={err('day')} />

          {!balanceEntry && lookups.members.length > 1 ? (
            <MemberPicker members={lookups.members} value={state.memberId} onChange={(memberId) => set({ memberId })} />
          ) : null}

          {!secret && expenseLoanOffered(state, ctx) && fromAccount ? (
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

          {secretOffered(state, original, household.myMemberId) ? (
            <SecretPicker
              value={state.secretUntil ?? null}
              today={dayKey(ctx.now, timezone)}
              onChange={(secretUntil) => set({ secretUntil })}
              error={err('secretUntil')}
            />
          ) : null}

          {smart?.remember && !secret && (state.type === 'expense' || state.type === 'income') && state.categoryId !== null ? (
            <CheckRow
              checked={remember}
              onChange={setRemember}
              label={t('tx.remember')}
              hint={t('tx.rememberHint', { phrase: smart.remember.phrase, category: lookups.category(state.categoryId)?.name ?? '…' })}
            />
          ) : null}

          {household.myRole !== 'child' && !hasNoAccount(state.type) ? (
            <div className="flex flex-col gap-3">
              <AmountInput
                label={t('tx.bal.stated')}
                hint={t('tx.bal.statedHint')}
                value={state.statedBalance ?? ''}
                onChange={(statedBalance) => set({ statedBalance, statedBalanceSource: 'manual' })}
                currency={currency}
                size="normal"
                allowNegative
                error={err('statedBalance')}
              />
              {state.type === 'transfer' && toAccount ? (
                <AmountInput
                  label={t('tx.bal.toStated')}
                  value={state.toStatedBalance ?? ''}
                  onChange={(toStatedBalance) => set({ toStatedBalance, statedBalanceSource: 'manual' })}
                  currency={toAccount.currency}
                  size="normal"
                  allowNegative
                  error={err('toStatedBalance')}
                />
              ) : null}
              {!original && (household.myRole === 'owner' || household.myRole === 'adult') ? (
                <CheckRow
                  checked={!!state.verifyBalance}
                  onChange={(verifyBalance) => set({ verifyBalance })}
                  label={t('tx.bal.verifyOnSave')}
                  hint={t('tx.bal.verifyOnSaveHint')}
                />
              ) : null}
            </div>
          ) : null}
        </fieldset>

        {mutationError ? (
          <div role="alert" className="mt-4 flex flex-col gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            <p>
              {t(
                smart?.clientId && mutationError instanceof ApiError && mutationError.code === 'conflict'
                ? recordedAs !== null
                  ? 'smart.bank.conflictRecorded'
                  : 'smart.bank.conflictNew'
                : saveErrorKey(mutationError, debtMovement, {
                  debtClosed: !!lookups.debt(original?.debtId)?.closed,
                  // Archived but already used by this transaction: allowed, so not the cause.
                  accountArchived:
                    (!!lookups.account(state.accountId)?.archived && state.accountId !== original?.accountId) ||
                    (!!lookups.account(state.toAccountId)?.archived && state.toAccountId !== original?.toAccountId),
                  categoryArchived: !!lookups.category(state.categoryId)?.archived && state.categoryId !== original?.categoryId,
                }),
              )}
            </p>
            <DuplicateReceiptLink error={mutationError} />
            {recordedAs !== null ? (
              <Link to={`/tx/${recordedAs}`} replace className="font-medium text-link">
                {t('smart.openExisting')}
              </Link>
            ) : null}
            {queueable ? (
              <Button variant="secondary" onClick={() => toOutbox(queueable)}>
                {t('tx.toOutbox')}
              </Button>
            ) : null}
          </div>
        ) : null}

        {!readOnly && recordedAs === null ? (
          <StickyActions>
            {!original && !smart ? (
              <div className="flex gap-2">
                <Button type="submit" loading={pending} className="min-h-12 flex-1 text-[16px]">
                  {t('common.save')}
                </Button>
                <Button
                  type="button"
                  variant="secondary"
                  disabled={pending}
                  onClick={() => submitForm(true)}
                  className="min-h-12 shrink-0 px-3.5 text-[14px]"
                >
                  {t('tx.saveAndNew')}
                </Button>
              </div>
            ) : (
              <Button type="submit" block loading={pending} className="min-h-12 text-[16px]">
                {t('common.save')}
              </Button>
            )}
          </StickyActions>
        ) : null}
      </form>

      <ConfirmDialog
        open={unlinkAsk !== null}
        title={t('tx.serviceUnlinkTitle', { name: unlinkAsk?.name ?? '' })}
        body={t('tx.serviceUnlinkBody', { name: unlinkAsk?.name ?? '' })}
        confirmLabel={t('tx.serviceUnlink')}
        cancelLabel={t('tx.serviceKeep')}
        onCancel={() => setUnlinkAsk(null)}
        onConfirm={() => {
          set({ utilityServiceId: null, utilityPeriod: null });
          setUnlinkAsk(null);
        }}
      />

      {original ? (
        <ConfirmDialog
          open={confirmDelete}
          title={t('tx.deleteConfirmTitle')}
          body={
            fee
              ? `${t('tx.deleteConfirmBody')} ${t('tx.deleteWithFee', { amount: formatMoney(fee.amountMinor, fee.currency) })}`
              : cashbackTx
                ? `${t('tx.deleteConfirmBody')} ${t('tx.deleteWithCashback', { amount: formatMoney(cashbackTx.amountMinor, cashbackTx.currency) })}`
                : t('tx.deleteConfirmBody')
          }
          confirmLabel={t('tx.delete')}
          loading={remove.isPending}
          error={remove.isError ? t(errorKey(remove.error)) : null}
          onCancel={() => setConfirmDelete(false)}
          onConfirm={() => {
            void remove.mutateAsync(original.id).then(
              () => {
                haptic('success');
                showToast({ text: t('toast.deleted') });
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
function TransactionContext({ tx, lookups, fee, cashbackTx }: { tx: Transaction; lookups: Lookups; fee?: Transaction; cashbackTx?: Transaction }) {
  const { t } = useT();
  const { household, timezone } = useCurrentHousehold();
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
  if (tx.secret) {
    const text =
      tx.secretUntil !== null
        ? t('tx.secretInfoMine', { date: formatDay(t, tx.secretUntil, dayKey(new Date(), timezone)) })
        : t('tx.secretInfoOther', { name: nameOf(tx.createdBy) });
    lines.push({ key: 'secret', node: <Notice icon={<Lock size={18} aria-hidden="true" />}>{text}</Notice> });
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
  if (cashbackTx) {
    lines.push({
      key: 'expenseCashback',
      node: (
        <Link to={`/tx/${cashbackTx.id}`} className="flex min-h-12 items-center gap-2 rounded-xl bg-surface px-4 py-2.5">
          <span className="flex-1 text-[14px] text-ink-muted tabular">{t('tx.cashbackInfo', { amount: formatMoney(cashbackTx.amountMinor, cashbackTx.currency) })}</span>
          <span className="text-link">{t('tx.feeOpen')}</span>
        </Link>
      ),
    });
  }
  const receipt = safeReceiptUrl(tx.receiptUrl);
  if (receipt) lines.push({ key: 'receipt', node: <ExternalLink href={receipt}>{t('tx.openReceipt')}</ExternalLink> });
  if (tx.receiptRef && tx.hasReceiptItems) {
    // The receipt's saved lines: a small lazy chunk, asked for only when the server says there are some.
    lines.push({
      key: 'receiptItems',
      node: (
        <Suspense fallback={null}>
          <ReceiptItemsPanel hid={household.id} transactionId={tx.id} />
        </Suspense>
      ),
    });
  }
  if (tx.relatedId !== null) {
    const isCashback = tx.type === 'income';
    lines.push({
      key: isCashback ? 'cashback' : 'fee',
      node: (
        <Link to={`/tx/${tx.relatedId}`} className="flex min-h-12 items-center gap-2 rounded-xl bg-surface px-4 py-2.5">
          <span className="flex-1 text-[14px] text-ink-muted">{t(isCashback ? 'tx.cashbackIncomeInfo' : 'tx.feeExpenseInfo')}</span>
          <span className="text-link">{t(isCashback ? 'tx.openExpense' : 'tx.openTransfer')}</span>
        </Link>
      ),
    });
  }
  if (tx.balances.length > 0 && household.myRole !== 'child') {
    lines.push({ key: 'balances', node: <TxBalancesCard tx={tx} lookups={lookups} /> });
  }
  if (lines.length === 0) return null;
  return <div className="mb-4 flex flex-col gap-2">{lines.map((l) => <div key={l.key}>{l.node}</div>)}</div>;
}

const TX_BAL_BADGE: Record<TransactionBalanceStatus, { tone: string; icon: typeof CircleCheck | null }> = {
  auto: { tone: 'bg-surface-muted text-ink-muted', icon: null },
  matched: { tone: 'bg-accent-soft text-accent', icon: Equal },
  verified: { tone: 'bg-accent-soft text-accent', icon: CircleCheck },
  mismatch: { tone: 'bg-warning-soft text-warning', icon: CircleAlert },
  broken: { tone: 'bg-danger-soft text-danger', icon: TriangleAlert },
};

function TxBalancesCard({ tx, lookups }: { tx: Transaction; lookups: Lookups }) {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const setBalance = useSetTransactionBalance(household.id);
  const canVerify = household.myRole === 'owner' || household.myRole === 'adult';
  const canManage = current.can('ledger.manage');
  const today = dayKey(new Date(), timezone);
  const [errMsg, setErrMsg] = useState<string | null>(null);

  return (
    <div className="flex flex-col gap-2 rounded-2xl bg-surface px-4 py-3">
      <p className="text-[13px] font-medium text-ink-muted">{t('tx.bal.sectionTitle')}</p>
      {tx.balances.map((b: TransactionAccountBalance) => {
        const accountName = lookups.account(b.accountId)?.name ?? '…';
        const { tone, icon: Icon } = TX_BAL_BADGE[b.status];
        const signedDiff =
          b.diffMinor !== null && b.diffMinor !== 0
            ? `${b.diffMinor > 0 ? '+' : '−'}${formatMoney(Math.abs(b.diffMinor), b.currency)}`
            : null;
        return (
          <div key={b.accountId} className="flex flex-col gap-1.5 border-t border-line pt-2 first:border-t-0 first:pt-0">
            <div className="flex items-center justify-between gap-2">
              <span className="truncate font-medium text-ink">{accountName}</span>
              <span className={`inline-flex shrink-0 items-center gap-1 rounded-md px-2 py-0.5 text-[12px] font-medium ${tone}`}>
                {Icon ? <Icon size={13} aria-hidden="true" /> : null}
                {t(`tx.bal.${b.status}`)}
              </span>
            </div>
            <div className="flex items-baseline justify-between gap-2 text-[14px]">
              <span className="text-ink-muted">{t('tx.bal.ledger')}</span>
              <span className={`font-semibold tabular ${b.balanceAfterMinor < 0 && !lookups.account(b.accountId)?.allowNegative ? 'text-danger' : 'text-ink'}`}>
                {formatMoney(b.balanceAfterMinor, b.currency)}
              </span>
            </div>
            {b.balanceAfterMinor < 0 && !lookups.account(b.accountId)?.allowNegative ? (
              <div className="flex flex-col gap-1 rounded-lg bg-danger-soft px-2.5 py-1.5 text-[13px] text-danger">
                <span>{t('tx.bal.negativeWarn')}</span>
                {canManage ? (
                  <Link to={`/accounts/${b.accountId}`} className="self-start font-medium underline">
                    {t('tx.bal.openAccount')}
                  </Link>
                ) : null}
              </div>
            ) : null}
            {b.statedBalanceMinor !== null ? (
              <div className="flex items-baseline justify-between gap-2 text-[14px]">
                <span className="text-ink-muted">{t(`tx.bal.source.${b.statedSource ?? 'manual'}`)}</span>
                <span className="font-medium text-ink tabular">{formatMoney(b.statedBalanceMinor, b.currency)}</span>
              </div>
            ) : null}
            {signedDiff ? (
              <div className={`flex items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-[13px] ${b.status === 'broken' ? 'bg-danger-soft text-danger' : 'bg-warning-soft text-warning'}`}>
                <span className="font-medium tabular">{t('tx.bal.diff', { diff: signedDiff })}</span>
                {canManage ? (
                  <Link to={`/accounts/${b.accountId}`} className="font-medium underline">
                    {t('tx.bal.openAccount')}
                  </Link>
                ) : null}
              </div>
            ) : b.status === 'broken' ? (
              <p className="text-[13px] text-danger">{t('tx.bal.brokenHint')}</p>
            ) : null}
            {b.verifiedAt ? (
              <p className="text-[12px] text-ink-muted tabular">{t('tx.bal.verifiedAt', { date: formatDay(t, dayKey(b.verifiedAt, timezone), today) })}</p>
            ) : null}
            {canVerify && !(b.statedBalanceMinor !== null && b.statedBalanceMinor !== b.balanceAfterMinor) ? (
              <div className="pt-0.5">
                <Button
                  type="button"
                  variant="secondary"
                  loading={setBalance.isPending && setBalance.variables?.accountId === b.accountId}
                  onClick={() => {
                    setErrMsg(null);
                    void setBalance
                      .mutateAsync({ txId: tx.id, accountId: b.accountId, body: { verified: b.status !== 'verified' } })
                      .catch((e) => setErrMsg(t(errorKey(e))));
                  }}
                >
                  {b.status === 'verified' ? t('tx.bal.unverify') : b.status === 'broken' ? t('tx.bal.reverify') : t('tx.bal.verify')}
                </Button>
              </div>
            ) : null}
          </div>
        );
      })}
      {errMsg ? (
        <p role="alert" className="text-[13px] text-danger">
          {errMsg}
        </p>
      ) : null}
    </div>
  );
}

/**
 * "Sirli": the expense's category and note are hidden from the others until the chosen day (the
 * amount and the account stay visible). The day defaults to a week ahead.
 */
function SecretPicker({ value, today, onChange, error }: { value: string | null; today: string; onChange: (day: string | null) => void; error: string | null }) {
  const { t } = useT();
  return (
    <div className="flex flex-col gap-3">
      <CheckRow checked={value !== null} onChange={(on) => onChange(on ? shiftDay(today, 7) : null)} label={t('tx.secret')} hint={t('tx.secretHint')} />
      {value !== null ? (
        <Field
          label={t('tx.secretUntil')}
          type="date"
          min={shiftDay(today, 1)}
          max={shiftDay(today, SECRET_MAX_DAYS)}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          error={error}
        />
      ) : null}
    </div>
  );
}

/** Active services (their property active too), plus the one this expense is already linked to. */
function linkableServices(services: readonly UtilityService[] | undefined, properties: readonly Property[] | undefined, keep: number | null): UtilityService[] | undefined {
  if (!services || !properties) return undefined;
  const active = activeServices(services, properties);
  const kept = keep !== null && !active.some((s) => s.id === keep) ? services.filter((s) => s.id === keep) : [];
  return [...active, ...kept];
}

/** "Qaysi xizmat uchun?" for an expense whose category a utility service is paid from. */
function ServicePicker({
  services,
  properties,
  value,
  onChange,
}: {
  services: readonly UtilityService[];
  properties: readonly Property[];
  value: number | null;
  onChange: (id: number | null) => void;
}) {
  const { t } = useT();
  const propertyName = (id: number) => properties.find((p) => p.id === id)?.name;
  return (
    <ChipGroup
      label={t('tx.service')}
      value={value ?? 0}
      onChange={(id) => onChange(id === 0 ? null : id)}
      options={[{ value: 0, label: t('tx.serviceNone') }, ...services.map((s) => ({ value: s.id, label: s.name, hint: propertyName(s.propertyId) }))]}
    />
  );
}

/** "Qaysi oy uchun": the bill's month, from a year back to two months ahead (and the current value). */
function PeriodPicker({ value, current, onChange }: { value: string; current: string; onChange: (period: string) => void }) {
  const { t } = useT();
  const now = parseMonthKey(current)!;
  const months = Array.from({ length: 15 }, (_, i) => monthKey(shiftMonth(now, 2 - i)));
  if (!months.includes(value)) months.unshift(value);
  const label = (key: string) => {
    const ym = parseMonthKey(key);
    return ym ? t('date.monthYear', { month: capitalize(monthName(t, ym.month)), year: ym.year }) : key;
  };
  return (
    <SelectField label={t('tx.servicePeriod')} value={value} onChange={(e) => onChange(e.target.value)}>
      {months.map((m) => (
        <option key={m} value={m}>
          {label(m)}
        </option>
      ))}
    </SelectField>
  );
}

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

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
