import { useState, type FormEvent } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import { Archive, ClockArrowDown, Scale, Undo2 } from 'lucide-react';
import { useAccounts, useAdjustAccount, useCreateAccount, useUpdateAccount } from '../../api/ledger';
import type { Account, Member, Transaction } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { useGoBack } from '../../app/navigation';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { minorToInput } from '../../lib/amount';
import { errorKey } from '../../lib/errorMessage';
import { formatDirected, formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { AmountInput, ChipGroup, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { ConfirmDialog, Sheet } from '../../ui/Sheet';
import { useCurrentHousehold, useMembers } from '../households/current';
import { CheckRow } from '../transactions/formParts';
import { AccountIcon } from './AccountIcon';
import {
  ACCOUNT_NAME_MAX,
  CURRENCIES,
  buildAccountCreate,
  buildAccountUpdate,
  parseActualBalance,
  type AccountFormErrors,
  type AccountFormState,
} from './accountForm';
import { ACCOUNT_TYPES, ACCOUNT_TYPE_LABEL } from './grouping';

const AMOUNT_ERROR: Record<string, MessageKey> = {
  empty: 'tx.err.amountRequired',
  invalid: 'amount.err.invalid',
  negative: 'amount.err.invalid',
  too_precise: 'amount.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
};

function formErrorText(t: (k: MessageKey) => string, errors: AccountFormErrors) {
  return {
    name: errors.name === 'required' ? t('account.err.nameRequired') : errors.name === 'too_long' ? t('account.err.nameTooLong') : null,
    cardLast4: errors.cardLast4 ? t('account.err.last4') : null,
    openingBalance: errors.openingBalance ? t(AMOUNT_ERROR[errors.openingBalance] ?? 'amount.err.invalid') : null,
  };
}

function OwnerPicker({ members, value, onChange }: { members: readonly Member[]; value: number | null; onChange: (v: number | null) => void }) {
  const { t } = useT();
  const SHARED = 0; // chip value for "shared"; real member ids are positive
  return (
    <ChipGroup
      label={t('account.owner')}
      value={value ?? SHARED}
      onChange={(v) => onChange(v === SHARED ? null : v)}
      options={[
        { value: SHARED, label: t('account.ownerShared') },
        ...members.map((m) => ({ value: m.id, label: m.isMe ? t('tx.memberMe', { name: m.displayName }) : m.displayName })),
      ]}
    />
  );
}

function NoManage({ title }: { title: string }) {
  return (
    <>
      <ScreenHeader title={title} back />
      <ErrorState messageKey="error.forbidden" />
    </>
  );
}

// ── Create ─────────────────────────────────────────────────────────────────

export function AccountNewScreen() {
  const { t } = useT();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const { household } = current;
  const { members } = useMembers();
  const create = useCreateAccount(household.id);
  const goBack = useGoBack('/accounts');
  const [submitted, setSubmitted] = useState(false);
  const [state, setState] = useState<AccountFormState>({
    name: '',
    type: 'cash',
    currency: household.baseCurrency,
    ownerMemberId: household.myMemberId,
    cardLast4: '',
    openingBalance: '',
    allowNegative: false,
  });
  if (!current.can('ledger.manage')) return <NoManage title={t('account.new.title')} />;

  const set = (patch: Partial<AccountFormState>) => setState((s) => ({ ...s, ...patch }));
  const { errors } = submitted ? buildAccountCreate(state) : { errors: {} };
  const text = formErrorText(t, errors);
  const currencies = Array.from(new Set([household.baseCurrency, ...CURRENCIES]));

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    setSubmitted(true);
    const { body } = buildAccountCreate(state);
    if (!body) return haptic('error');
    void create.mutateAsync(body).then(
      () => {
        haptic('success');
        goBack();
      },
      () => haptic('error'),
    );
  };

  return (
    <>
      <ScreenHeader title={t('account.new.title')} back />
      <form onSubmit={onSubmit} noValidate aria-label={t('account.new.title')} className="flex flex-col gap-5">
        <Field
          label={t('account.name')}
          placeholder={t('account.namePlaceholder')}
          value={state.name}
          onChange={(e) => set({ name: e.target.value })}
          maxLength={ACCOUNT_NAME_MAX}
          autoComplete="off"
          error={text.name}
        />
        <ChipGroup
          label={t('account.type')}
          value={state.type}
          onChange={(type) => set({ type })}
          options={ACCOUNT_TYPES.map((type) => ({ value: type, label: t(ACCOUNT_TYPE_LABEL[type]), icon: <AccountIcon type={type} size={28} /> }))}
        />
        {state.type === 'card' ? (
          <Field
            label={t('account.last4')}
            hint={t('account.last4Hint')}
            value={state.cardLast4}
            onChange={(e) => set({ cardLast4: e.target.value.replace(/\D/g, '').slice(0, 4) })}
            inputMode="numeric"
            autoComplete="off"
            maxLength={4}
            error={text.cardLast4}
          />
        ) : null}
        <SelectField label={t('account.currency')} value={state.currency} onChange={(e) => set({ currency: e.target.value })}>
          {currencies.map((c) => (
            <option key={c} value={c}>
              {c}
            </option>
          ))}
        </SelectField>
        <OwnerPicker members={members} value={state.ownerMemberId} onChange={(ownerMemberId) => set({ ownerMemberId })} />
        <AmountInput
          label={t('account.opening')}
          hint={t('account.openingHint')}
          value={state.openingBalance}
          onChange={(openingBalance) => set({ openingBalance })}
          currency={state.currency}
          size="normal"
          allowNegative
          error={text.openingBalance}
        />
        <CheckRow
          checked={!!state.allowNegative}
          onChange={(allowNegative) => set({ allowNegative })}
          label={t('account.allowNegative')}
          hint={t('account.allowNegativeHint')}
        />
        {create.isError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(errorKey(create.error))}
          </p>
        ) : null}
        <StickyActions>
          <Button type="submit" block loading={create.isPending} className="min-h-12 text-[16px]">
            {t('account.create')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}

// ── Detail: edit, adjust, archive ──────────────────────────────────────────

export function AccountDetailScreen() {
  const { t } = useT();
  const params = useParams();
  const id = Number(params.accountId);
  const current = useCurrentHousehold();
  const accounts = useAccounts(current.household.id);
  const account = accounts.data?.find((a) => a.id === id);

  if (accounts.isPending) return <LoadingState />;
  if (accounts.isError) return <ErrorState error={accounts.error} onRetry={() => void accounts.refetch()} />;
  if (!account) {
    return (
      <>
        <ScreenHeader title={t('accounts.title')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }
  // Keyed by id only: archiving refetches the list, and a remount there would drop the navigation.
  return <AccountDetail key={account.id} account={account} />;
}

function AccountDetail({ account }: { account: Account }) {
  const { t } = useT();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const current = useCurrentHousehold();
  const { household } = current;
  const { members } = useMembers();
  const update = useUpdateAccount(household.id);
  const canManage = current.can('ledger.manage');
  const [adjustOpen, setAdjustOpen] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const [adjustResult, setAdjustResult] = useState<Transaction | null | undefined>(undefined);
  const [saved, setSaved] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const [state, setState] = useState<AccountFormState>({
    name: account.name,
    type: account.type,
    currency: account.currency,
    ownerMemberId: account.ownerMemberId,
    cardLast4: account.cardLast4 ?? '',
    openingBalance: '',
    allowNegative: account.allowNegative,
  });
  const set = (patch: Partial<AccountFormState>) => {
    setSaved(false);
    setState((s) => ({ ...s, ...patch }));
  };
  const { errors } = submitted ? buildAccountUpdate(account, state) : { errors: {} };
  const text = formErrorText(t, errors);

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    setSubmitted(true);
    const { body } = buildAccountUpdate(account, state);
    if (!body) return haptic('error');
    if (Object.keys(body).length === 0) return setSaved(true);
    update.mutate({ id: account.id, body }, {
      onSuccess: () => {
        haptic('success');
        setSaved(true);
      },
      onError: () => haptic('error'),
    });
  };

  // mutateAsync: the navigation must happen even if a refetch re-rendered this screen first.
  const setArchived = (archived: boolean) => {
    void update.mutateAsync({ id: account.id, body: { archived } }).then(
      () => {
        haptic('success');
        setConfirmArchive(false);
        if (archived) void navigate('/accounts', { replace: true });
      },
      () => haptic('error'),
    );
  };

  return (
    <>
      <ScreenHeader title={account.name} subtitle={account.archived ? t('accounts.archivedBadge') : undefined} back />

      <section className="mb-4 flex items-center gap-3 rounded-2xl bg-surface px-4 py-4">
        <AccountIcon type={account.type} size={44} />
        <div className="min-w-0 flex-1">
          <p className="text-[14px] text-ink-muted">{t('account.balance')}</p>
          <p className={`text-[26px] leading-tight font-semibold tabular ${account.balanceMinor < 0 ? 'text-danger' : ''}`}>
            {formatMoney(account.balanceMinor, account.currency)}
          </p>
        </div>
      </section>

      {adjustResult !== undefined ? (
        <p role="status" className="mb-4 rounded-xl bg-accent-soft px-4 py-3 text-[14px]">
          {adjustResult
            ? t('account.adjusted', { amount: formatDirected(adjustResult.amountMinor, adjustResult.currency, adjustResult.amountMinor < 0 ? 'out' : 'in') })
            : t('account.adjustNoChange')}
        </p>
      ) : null}

      <div className="mb-6 grid grid-cols-2 gap-2">
        <Link to={`/history?account=${account.id}`} className={buttonClass('secondary', true)}>
          <ClockArrowDown size={18} aria-hidden="true" />
          {t('account.history')}
        </Link>
        {canManage && !account.archived ? (
          <Button variant="secondary" block icon={<Scale size={18} aria-hidden="true" />} onClick={() => setAdjustOpen(true)}>
            {t('account.adjust')}
          </Button>
        ) : null}
      </div>

      {canManage ? (
        <form onSubmit={onSubmit} noValidate aria-label={t('account.edit')} className="flex flex-col gap-5 rounded-2xl bg-surface p-4">
          <Field
            label={t('account.name')}
            value={state.name}
            onChange={(e) => set({ name: e.target.value })}
            maxLength={ACCOUNT_NAME_MAX}
            autoComplete="off"
            error={text.name}
          />
          <p className="text-[14px] text-ink-muted">
            {t('account.fixedFields', { type: t(ACCOUNT_TYPE_LABEL[account.type]), currency: account.currency })}
          </p>
          {account.type === 'card' ? (
            <Field
              label={t('account.last4')}
              hint={t('account.last4Hint')}
              value={state.cardLast4}
              onChange={(e) => set({ cardLast4: e.target.value.replace(/\D/g, '').slice(0, 4) })}
              inputMode="numeric"
              autoComplete="off"
              maxLength={4}
              error={text.cardLast4}
            />
          ) : null}
          <OwnerPicker members={members} value={state.ownerMemberId} onChange={(ownerMemberId) => set({ ownerMemberId })} />
          <CheckRow
            checked={!!state.allowNegative}
            onChange={(allowNegative) => set({ allowNegative })}
            label={t('account.allowNegative')}
            hint={t('account.allowNegativeHint')}
          />
          {update.isError ? (
            <p role="alert" className="text-[14px] text-danger">
              {t(errorKey(update.error))}
            </p>
          ) : null}
          {saved ? (
            <p role="status" className="text-[14px] text-accent">
              {t('common.saved')}
            </p>
          ) : null}
          <Button type="submit" block loading={update.isPending && !confirmArchive}>
            {t('common.save')}
          </Button>
        </form>
      ) : null}

      {canManage ? (
        <div className="mt-6">
          {account.archived ? (
            <Button variant="secondary" block icon={<Undo2 size={18} aria-hidden="true" />} loading={update.isPending} onClick={() => setArchived(false)}>
              {t('account.unarchive')}
            </Button>
          ) : (
            <Button variant="danger" block icon={<Archive size={18} aria-hidden="true" />} onClick={() => setConfirmArchive(true)}>
              {t('account.archive')}
            </Button>
          )}
        </div>
      ) : null}

      <ConfirmDialog
        open={confirmArchive}
        title={t('account.archiveConfirmTitle', { name: account.name })}
        body={t('account.archiveConfirmBody')}
        confirmLabel={t('account.archive')}
        loading={update.isPending}
        error={update.isError ? t(errorKey(update.error)) : null}
        onCancel={() => setConfirmArchive(false)}
        onConfirm={() => setArchived(true)}
      />

      {adjustOpen ? (
        <AdjustSheet
          open
          account={account}
          onClose={() => setAdjustOpen(false)}
          onDone={(tx) => {
            setAdjustOpen(false);
            setAdjustResult(tx);
          }}
        />
      ) : null}
    </>
  );
}

/** "Balansni toʻgʻrilash": enter the real amount; the server records the difference. */
function AdjustSheet({
  open,
  account,
  onClose,
  onDone,
}: {
  open: boolean;
  account: Account;
  onClose: () => void;
  onDone: (tx: Transaction | null) => void;
}) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const adjust = useAdjustAccount(household.id);
  const [amount, setAmount] = useState(() => minorToInput(account.balanceMinor, account.currency));
  const [note, setNote] = useState('');
  const [submitted, setSubmitted] = useState(false);
  const parsed = parseActualBalance(amount, account.currency);
  const error = submitted && parsed.error ? t(AMOUNT_ERROR[parsed.error] ?? 'amount.err.invalid') : null;

  const submit = () => {
    setSubmitted(true);
    if (parsed.minor === null) return haptic('error');
    adjust.mutate(
      { id: account.id, actualBalanceMinor: parsed.minor, note: note.trim() || undefined },
      {
        onSuccess: (result) => {
          haptic('success');
          onDone(result.transaction);
        },
        onError: () => haptic('error'),
      },
    );
  };

  return (
    <Sheet
      open={open}
      title={t('account.adjust')}
      onClose={onClose}
      footer={
        <Button block loading={adjust.isPending} onClick={submit}>
          {t('account.adjustSubmit')}
        </Button>
      }
    >
      <form
        className="flex flex-col gap-4"
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <p className="text-[14px] text-ink-muted">
          {t('account.adjustHint', { amount: formatMoney(account.balanceMinor, account.currency) })}
        </p>
        <AmountInput
          label={t('account.actualBalance')}
          value={amount}
          onChange={setAmount}
          currency={account.currency}
          allowNegative
          size="normal"
          error={error}
        />
        <Field label={t('tx.note')} value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} autoComplete="off" />
        {adjust.isError ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(errorKey(adjust.error))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}
