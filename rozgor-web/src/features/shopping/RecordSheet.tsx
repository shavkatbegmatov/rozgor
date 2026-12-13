import { useId, useLayoutEffect, useRef, useState, type FormEvent } from 'react';
import { Check } from 'lucide-react';
import { ApiError } from '../../api/errors';
import { useAccounts, useCategories } from '../../api/ledger';
import type { ShoppingItem, ShoppingList, ShoppingRecordInput, Transaction } from '../../api/types';
import type { MessageKey } from '../../i18n';
import { minorToNumber } from '../../lib/amount';
import { dayKey, occurredAtForDay } from '../../lib/dates';
import { transactionErrorKey } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { uuid } from '../../lib/uuid';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { AmountInput, ChipGroup } from '../../ui/controls';
import { Field } from '../../ui/Field';
import { Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { defaultAccountId } from '../transactions/accountMemory';
import { validateTxForm, type TxErrorCode, type TxField, type TxFormState } from '../transactions/form';
import { CategoryPicker, DayPicker, FieldError } from '../transactions/formParts';
import { changedItemIds, useRecordShopping } from './api';
import { useShopT } from './i18n';
import { NOTE_MAX, defaultNote, listOrder, recordDefaults, usableAccount, usableCategory } from './shoppingModel';

type FormField = Extract<TxField, 'amount' | 'account' | 'category' | 'day' | 'note'>;

// The expense form's wording (transactions/TransactionFormScreen.tsx), for the fields this form has.
const REQUIRED: Record<FormField, MessageKey> = {
  amount: 'tx.err.amountRequired',
  account: 'tx.err.accountRequired',
  category: 'tx.err.categoryRequired',
  day: 'tx.err.dayRequired',
  note: 'tx.err.noteTooLong',
};
const BY_CODE: Partial<Record<TxErrorCode, MessageKey>> = {
  invalid: 'amount.err.invalid',
  too_precise: 'amount.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
  positive: 'amount.err.positive',
  kind_mismatch: 'tx.err.kindMismatch',
  archived: 'tx.err.archived',
  future: 'tx.err.future',
  too_long: 'tx.err.noteTooLong',
};

const isKeyConflict = (error: unknown) => error instanceof ApiError && error.status === 409 && error.code === 'conflict' && error.details?.reason !== 'retry';

/**
 * «Xarajat qilib yozish»: the bought things as one expense (recordShopping). The things are the ones
 * bought when the sheet opened, still on the list; a tap leaves one out. Amount, account, category
 * and day as in the expense form (its checks and wording); the note starts as the server's default
 * (the titles) and, left as it is, is not sent — the server writes that same default. One `clientId`
 * per opened sheet: a lost answer retried never writes twice (once the server says the key belongs to
 * different data, the next press is a new request — its things are gone by then if the first one
 * was written, so it cannot write twice either).
 */
export function RecordSheet({
  hid,
  snapshot,
  list,
  onClose,
  onRecorded,
}: {
  hid: number;
  /** The bought things when the sheet opened (list order, at most 100). */
  snapshot: readonly ShoppingItem[];
  /** The list as it is now. */
  list: ShoppingList;
  onClose: () => void;
  onRecorded: (tx: Transaction) => void;
}) {
  const { t } = useShopT();
  const { haptic } = useShell();
  const { household, timezone } = useCurrentHousehold();
  const formId = useId();
  const itemsLabel = useId();
  const accounts = useAccounts(hid);
  const categories = useCategories(hid);
  const record = useRecordShopping(hid);
  const amountInput = useRef<HTMLInputElement>(null);
  const clientId = useRef(uuid());
  const busy = useRef(false);

  const [excluded, setExcluded] = useState<ReadonlySet<number>>(() => new Set());
  const [gone, setGone] = useState<ReadonlySet<number>>(() => new Set());
  const [picked, setPicked] = useState<{ accountId?: number; categoryId?: number }>({});
  const [amount, setAmount] = useState('');
  const [day, setDay] = useState(() => dayKey(new Date(), timezone));
  // null: untouched — the server's default note (the titles), shown and not sent.
  const [note, setNote] = useState<string | null>(null);
  const [submitted, setSubmitted] = useState(false);
  const [goneCount, setGoneCount] = useState(0);

  // The Sheet moves the focus to [data-autofocus] after its children mount: the amount comes first.
  useLayoutEffect(() => {
    amountInput.current?.setAttribute('data-autofocus', '');
  }, []);

  const accountList = accounts.data ?? [];
  const categoryList = categories.data ?? [];
  const ready = accounts.isSuccess && categories.isSuccess;
  const defaults = recordDefaults(list.lastRecord, accountList, categoryList, defaultAccountId(hid, 'expense', accountList, household.myMemberId));
  const accountId = usableAccount(accountList, picked.accountId)?.id ?? defaults.accountId;
  const categoryId = usableCategory(categoryList, picked.categoryId)?.id ?? defaults.categoryId;
  const account = usableAccount(accountList, accountId);
  const currency = account?.currency ?? household.baseCurrency;
  const activeAccounts = accountList.filter((a) => !a.archived);

  const onList = new Set(list.items.map((i) => i.id));
  const things = snapshot.filter((i) => onList.has(i.id) && !gone.has(i.id));
  const selected = listOrder(things.filter((i) => !excluded.has(i.id)));
  const shownNote = note ?? defaultNote(selected.map((i) => i.title));

  const now = new Date();
  const today = dayKey(now, timezone);
  const state: TxFormState = { type: 'expense', amount, toAmount: '', categoryId, accountId, toAccountId: null, day, memberId: null, note: note ?? '' };
  const { errors, parsed } = validateTxForm(state, { accounts: accountList, categories: categoryList, fallbackCurrency: household.baseCurrency, timezone, now });
  const err = (field: FormField) => {
    const code = submitted ? errors[field] : undefined;
    if (!code) return null;
    return t(code === 'required' ? REQUIRED[field] : (BY_CODE[code] ?? 'error.validation_failed'));
  };

  const toggle = (id: number) =>
    setExcluded((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busy.current) return;
    setSubmitted(true);
    if (!parsed || accountId === null || categoryId === null || selected.length === 0) return haptic('error');
    const body: ShoppingRecordInput = {
      itemIds: selected.map((i) => i.id),
      amountMinor: minorToNumber(parsed.amount),
      accountId,
      categoryId,
      clientId: clientId.current,
    };
    if (day !== today) body.occurredAt = occurredAtForDay(day, timezone, now);
    if (note !== null) body.note = note.trim();
    busy.current = true;
    void record.mutateAsync(body).then(
      (tx) => {
        haptic('success');
        onRecorded(tx);
      },
      (error: unknown) => {
        busy.current = false;
        haptic('error');
        const changed = changedItemIds(error);
        if (changed) {
          setGone((prev) => new Set([...prev, ...changed]));
          setGoneCount(changed.length);
        } else if (isKeyConflict(error)) clientId.current = uuid();
      },
    );
  };

  const serverError = record.error
    ? changedItemIds(record.error)
      ? things.length === 0
        ? t('shop.record.allGone')
        : t('shop.record.changed', { count: goneCount })
      : t(transactionErrorKey(record.error))
    : null;

  return (
    <Sheet
      open
      title={t('shop.record.title')}
      onClose={onClose}
      footer={
        <Button type="submit" form={formId} block loading={record.isPending} disabled={!ready || things.length === 0 || activeAccounts.length === 0} className="min-h-12 text-[16px]">
          {t('shop.record.submit')}
        </Button>
      }
    >
      <form id={formId} onSubmit={onSubmit} noValidate aria-label={t('shop.record.title')} className="flex min-w-0 flex-col gap-5 pt-1">
        <div className="flex flex-col gap-1.5">
          <span id={itemsLabel} className="px-1 text-[14px] font-medium text-ink-muted">
            {t('shop.record.items')}
          </span>
          <div role="group" aria-labelledby={itemsLabel} className="flex flex-wrap gap-2">
            {things.map((item) => {
              const on = !excluded.has(item.id);
              return (
                <button
                  key={item.id}
                  type="button"
                  aria-pressed={on}
                  onClick={() => toggle(item.id)}
                  className={
                    'inline-flex min-h-11 max-w-full items-center gap-1.5 rounded-xl border px-3 text-[15px] ' +
                    (on ? 'border-accent bg-accent-soft font-medium' : 'border-line bg-surface text-ink-muted line-through')
                  }
                >
                  {on ? <Check size={16} className="shrink-0 text-accent" aria-hidden="true" /> : null}
                  <span className="truncate">{item.title}</span>
                </button>
              );
            })}
          </div>
          {things.length > 1 ? <p className="px-1 text-[13px] text-ink-muted">{t('shop.record.itemsHint')}</p> : null}
          {submitted && things.length > 0 && selected.length === 0 ? <FieldError text={t('shop.record.itemsRequired')} /> : null}
        </div>

        <AmountInput label={t('shop.record.amount')} value={amount} onChange={setAmount} currency={currency} error={err('amount')} inputRef={amountInput} />

        {!ready ? <p className="px-1 text-[13px] text-ink-muted">{t('common.loading')}</p> : null}
        {accounts.isError || categories.isError ? <FieldError text={t(transactionErrorKey(accounts.error ?? categories.error))} /> : null}
        {ready && activeAccounts.length === 0 ? <FieldError text={t('shop.record.noAccounts')} /> : null}
        {ready && activeAccounts.length > 0 ? (
          <>
            <div className="flex flex-col gap-1">
              <ChipGroup
                label={t('tx.account')}
                value={accountId}
                options={activeAccounts.map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }))}
                onChange={(id) => setPicked((p) => ({ ...p, accountId: id }))}
              />
              <FieldError text={err('account')} />
            </div>
            <CategoryPicker kind="expense" categories={categoryList} value={categoryId} onChange={(id) => setPicked((p) => ({ ...p, categoryId: id }))} error={err('category')} />
          </>
        ) : null}

        <DayPicker value={day} onChange={setDay} today={today} error={err('day')} />

        <Field
          label={t('tx.note')}
          value={shownNote}
          onChange={(e) => setNote(e.target.value)}
          maxLength={NOTE_MAX}
          autoComplete="off"
          enterKeyHint="done"
          error={err('note')}
        />

        {serverError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {serverError}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}
