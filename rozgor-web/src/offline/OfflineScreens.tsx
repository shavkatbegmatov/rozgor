import '../i18n/more';
import '../i18n/offline';
import { useEffect, useState, type FormEvent } from 'react';
import { Link, Route, Routes, useNavigate, useSearchParams } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { ArrowDownLeft, ArrowUpRight, CloudOff, Hourglass, RotateCw, Send, Trash, TriangleAlert } from 'lucide-react';
import { useApi } from '../api/ApiContext';
import { ApiError } from '../api/errors';
import { useLogout } from '../api/queries';
import type { Account, Category, Role } from '../api/types';
import { ScreenHeader, StickyActions } from '../app/layout';
import { useGoBack } from '../app/navigation';
import { useT } from '../i18n/context';
import { I18nProvider } from '../i18n/I18nProvider';
import type { MessageKey } from '../i18n';
import { minorToNumber, parseAmount } from '../lib/amount';
import { formatDay } from '../lib/dateLabels';
import { dayKey, safeTimezone, timeOfDay } from '../lib/dates';
import { archivedKey, errorKey } from '../lib/errorMessage';
import { formatDirected } from '../lib/money';
import { uuid } from '../lib/uuid';
import { useShell } from '../shell/ShellContext';
import { Button } from '../ui/Button';
import { buttonClass } from '../ui/buttonClass';
import { AmountInput, ChipGroup, Segmented } from '../ui/controls';
import { Field } from '../ui/Field';
import { Section } from '../ui/Section';
import { ConfirmDialog } from '../ui/Sheet';
import { defaultAccountId } from '../features/transactions/accountMemory';
import { CategoryPicker, FieldError } from '../features/transactions/formParts';
import { setOfflineEditing } from './editing';
import { OfflineBar } from './OfflineBar';
import { useConnection, useOnline } from './online';
import { removeItem, updateItem, useOutbox, wipeOutbox, type OutboxItem } from './outbox';
import { useQueueTransaction } from './queue';
import { checkServer } from './server';
import { readSnapshot, type OfflineSnapshot } from './snapshot';

/** Roles that record transactions (the contract's table): the others get no offline entry. */
const WRITERS: readonly Role[] = ['owner', 'adult', 'proxy', 'child'];

/**
 * The app started with no connection (no session could be checked): only what works without the
 * server — the entry form from this household's snapshot and the outbox. No balances, no history.
 */
export function OfflineApp({ snapshot, onRetry }: { snapshot: OfflineSnapshot; onRetry: () => void }) {
  return (
    <I18nProvider locale={snapshot.locale}>
      <div className="min-h-dvh pt-safe px-safe">
        <main className="mx-auto w-full max-w-lg pt-2 pb-safe">
          <OfflineBar canQueue={WRITERS.includes(snapshot.role)} userId={snapshot.userId} />
          <Routes>
            <Route path="tx/new" element={<OfflineEntryScreen householdId={snapshot.householdId} />} />
            <Route path="outbox" element={<OutboxScreen />} />
            <Route path="*" element={<OfflineHome householdId={snapshot.householdId} onRetry={onRetry} />} />
          </Routes>
        </main>
      </div>
    </I18nProvider>
  );
}

/**
 * In place of home, history and accounts while offline or with the server down: says which, and offers
 * what still works. "Qayta urinish" only where a tap can help — not for a device with no connection.
 */
export function OfflineHome({ householdId, onRetry }: { householdId?: number; onRetry?: () => void }) {
  const { t } = useT();
  const offline = useConnection() === 'offline';
  const retry = onRetry ?? (offline ? undefined : () => void checkServer());
  const outbox = useOutbox();
  const snapshot = readSnapshot(householdId);
  const writer = !!snapshot && WRITERS.includes(snapshot.role);
  const child = snapshot?.role === 'child';
  return (
    <>
      <ScreenHeader title={snapshot?.householdName ?? t(offline ? 'offline.startTitle' : 'offline.startTitleServer')} />
      <section className="mb-4 flex flex-col items-center gap-3 rounded-2xl bg-surface px-6 py-8 text-center">
        <CloudOff size={36} className="text-ink-muted" aria-hidden="true" />
        <h2 className="text-[18px] font-semibold">{t(offline ? 'offline.home.title' : 'offline.startTitleServer')}</h2>
        <p className="text-ink-muted">{t(offline ? 'offline.home.body' : 'offline.home.bodyServer')}</p>
        {writer ? <p className="text-ink-muted">{t(child ? 'offline.home.childCan' : 'offline.home.can')}</p> : null}
        {!snapshot ? <p className="text-ink-muted">{t('offline.home.noSnapshot')}</p> : null}
      </section>
      {writer ? (
        <div className="mb-6 grid grid-cols-2 gap-2">
          <Link to="/tx/new?type=expense" className={buttonClass('primary', true, 'min-h-14')}>
            <ArrowUpRight size={20} aria-hidden="true" />
            {t(child ? 'offline.entry.spent' : 'tx.type.expense')}
          </Link>
          <Link to="/tx/new?type=income" className={buttonClass('secondary', true, 'min-h-14')}>
            <ArrowDownLeft size={20} aria-hidden="true" />
            {t(child ? 'offline.entry.received' : 'tx.type.income')}
          </Link>
        </div>
      ) : null}
      {outbox.items.length > 0 ? (
        <Link to="/outbox" className={buttonClass('secondary', true)}>
          {t('offline.outbox.title')} ({outbox.items.length})
        </Link>
      ) : null}
      {retry ? (
        <Button variant="ghost" block className="mt-3" icon={<RotateCw size={18} aria-hidden="true" />} onClick={retry}>
          {t('common.retry')}
        </Button>
      ) : null}
    </>
  );
}

type FormField = 'amount' | 'category' | 'account';

/**
 * The short form that works with no connection: a plain expense or income, for the household it
 * names, from that household's snapshot (none — no entry, never into another household). Saved
 * into the outbox with its own clientId.
 */
export function OfflineEntryScreen({ householdId }: { householdId?: number }) {
  const { t } = useT();
  const [snapshot] = useState(() => readSnapshot(householdId));
  useEffect(() => {
    setOfflineEditing(true);
    return () => setOfflineEditing(false);
  }, []);
  if (!snapshot || !WRITERS.includes(snapshot.role)) {
    return (
      <>
        <ScreenHeader title={t('offline.entry.title')} back />
        <p className="px-1 text-ink-muted">{t(snapshot ? 'tx.noAccess' : 'offline.home.noSnapshot')}</p>
      </>
    );
  }
  return <OfflineEntryForm snapshot={snapshot} />;
}

function OfflineEntryForm({ snapshot }: { snapshot: OfflineSnapshot }) {
  const { t } = useT();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const queue = useQueueTransaction(snapshot.userId);
  const child = snapshot.role === 'child';
  const [type, setType] = useState<'expense' | 'income'>(() => (params.get('type') === 'income' ? 'income' : 'expense'));
  const accounts: Account[] = snapshot.accounts
    .filter((a) => !a.archived && (!child || a.ownerMemberId === snapshot.memberId))
    .map((a) => ({ ...a, cardLast4: null, balanceMinor: 0, sortOrder: 0, allowNegative: false, createdAt: '', reconciledUntil: null }));
  const categories: Category[] = snapshot.categories.map((c) => ({ ...c, systemKey: null }));
  const [accountId, setAccountId] = useState<number | null>(() => defaultAccountId(snapshot.householdId, 'expense', accounts, snapshot.memberId));
  const [amount, setAmount] = useState('');
  const [categoryId, setCategoryId] = useState<number | null>(null);
  const [note, setNote] = useState('');
  const [submitted, setSubmitted] = useState(false);

  const account = accounts.find((a) => a.id === accountId);
  const currency = account?.currency ?? snapshot.baseCurrency;
  const parsed = parseAmount(amount, currency);
  const errors: Partial<Record<FormField, MessageKey>> = {};
  if (!parsed.ok) errors.amount = parsed.error === 'empty' ? 'tx.err.amountRequired' : 'amount.err.invalid';
  else if (parsed.minor <= 0n) errors.amount = 'amount.err.positive';
  if (categoryId === null) errors.category = 'tx.err.categoryRequired';
  if (!account) errors.account = 'tx.err.accountRequired';
  const err = (f: FormField) => (submitted && errors[f] ? t(errors[f]) : null);

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    setSubmitted(true);
    if (Object.keys(errors).length > 0 || !parsed.ok || !account || categoryId === null) return haptic('error');
    const clientId = uuid();
    const trimmed = note.trim();
    queue(
      snapshot.householdId,
      {
        type,
        amountMinor: minorToNumber(parsed.minor),
        accountId: account.id,
        categoryId,
        occurredAt: new Date().toISOString(),
        clientId,
        ...(trimmed ? { note: trimmed } : {}),
      },
      { account: account.name, category: categories.find((c) => c.id === categoryId)?.name ?? null, currency },
    );
    haptic('success');
    void navigate('/outbox', { replace: true });
  };

  const title = t(child ? (type === 'income' ? 'offline.entry.received' : 'offline.entry.spent') : 'offline.entry.title');
  return (
    <>
      <ScreenHeader title={title} subtitle={t('offline.entry.for', { name: snapshot.householdName })} back />
      <p className="mb-4 rounded-xl bg-surface-muted px-4 py-3 text-[14px] text-ink-muted">{t('offline.entry.hint')}</p>
      <form onSubmit={onSubmit} noValidate aria-label={title} className="flex flex-col gap-5">
        <Segmented
          label={t('tx.type.label')}
          value={type}
          onChange={(next) => {
            setType(next);
            setCategoryId(null);
          }}
          options={(['expense', 'income'] as const).map((value) => ({
            value,
            label: t(child ? (value === 'income' ? 'offline.entry.received' : 'offline.entry.spent') : `tx.type.${value}`),
          }))}
        />
        <AmountInput label={t('tx.amount')} value={amount} onChange={setAmount} currency={currency} autoFocus error={err('amount')} />
        <CategoryPicker kind={type} categories={categories} value={categoryId} onChange={setCategoryId} error={err('category')} />
        <div className="flex flex-col gap-1">
          <ChipGroup label={t(child ? 'offline.entry.wallet' : 'tx.account')} value={accountId} onChange={setAccountId} options={accounts.map((a) => ({ value: a.id, label: a.name }))} />
          <FieldError text={err('account')} />
        </div>
        <Field label={t('tx.note')} value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} autoComplete="off" />
        <StickyActions>
          <Button type="submit" block className="min-h-12 text-[16px]" icon={<Hourglass size={18} aria-hidden="true" />}>
            {t('offline.entry.save')}
          </Button>
        </StickyActions>
      </form>
    </>
  );
}

function reasonKey(error: NonNullable<OutboxItem['error']>): MessageKey {
  if (error.code === 'forbidden') return 'offline.outbox.forbidden';
  const apiError = new ApiError(error.status, error.code, '', error.details);
  return error.code === 'archived' ? archivedKey(apiError) : errorKey(apiError);
}

/** What waits on this device: queued ("navbatda"), or refused with the reason — retry or delete. */
export function OutboxScreen() {
  const { t } = useT();
  const api = useApi();
  const queryClient = useQueryClient();
  const goBack = useGoBack('/');
  const online = useOnline();
  const outbox = useOutbox();
  const [deleting, setDeleting] = useState<OutboxItem | null>(null);
  const tz = safeTimezone(readSnapshot()?.timezone);
  const today = dayKey(new Date(), tz);
  const queued = outbox.items.some((i) => i.status === 'queued');
  const send = () => void import('./replay').then((m) => m.replayOutbox(api, queryClient, outbox.userId)).catch(() => undefined);

  return (
    <>
      <ScreenHeader title={t('offline.outbox.title')} back />
      {outbox.paused ? (
        <p role="alert" className="mb-4 rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
          {t('offline.outbox.paused')}
        </p>
      ) : null}
      {outbox.items.length === 0 ? (
        <div className="flex flex-col gap-3">
          <p className="px-1 text-ink-muted">{t('offline.outbox.empty')}</p>
          <Button variant="secondary" onClick={goBack}>
            {t('common.back')}
          </Button>
        </div>
      ) : (
        <Section footer={online ? t('offline.outbox.footerOnline') : t('offline.outbox.footerOffline')}>
          {outbox.items.map((item) => {
            const conflict = item.status === 'failed' && item.error?.code === 'conflict';
            return (
              <div key={item.clientId} className="flex flex-col gap-2 px-4 py-3 [&+&]:border-t [&+&]:border-line">
                <div className="flex items-start gap-3">
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate font-medium">{item.label.category ?? t(`tx.type.${item.body.type}`)}</span>
                    <span className="truncate text-[13px] text-ink-muted">
                      {[item.label.account, `${formatDay(t, dayKey(item.queuedAt, tz), today)} ${timeOfDay(item.queuedAt, tz)}`].join(' · ')}
                    </span>
                    {item.body.note ? <span className="truncate text-[13px] text-ink-muted italic">{item.body.note}</span> : null}
                  </span>
                  <span className="shrink-0 font-medium tabular whitespace-nowrap">{formatDirected(item.body.amountMinor, item.label.currency, item.body.type === 'income' ? 'in' : 'out')}</span>
                </div>
                {item.status === 'queued' ? (
                  <p className="flex items-center gap-1.5 text-[13px] text-ink-muted">
                    <Hourglass size={14} aria-hidden="true" />
                    {t('offline.outbox.queued')}
                  </p>
                ) : conflict ? (
                  <p role="status" className="flex flex-col gap-1 text-[13px] text-ink-muted">
                    <span>{t('offline.outbox.conflict')}</span>
                    <Link to="/history" className="font-medium text-link">
                      {t('offline.outbox.toHistory')}
                    </Link>
                  </p>
                ) : (
                  <p role="alert" className="flex items-start gap-1.5 text-[13px] text-danger">
                    <TriangleAlert size={14} className="mt-0.5 shrink-0" aria-hidden="true" />
                    {t('offline.outbox.failed', { reason: item.error ? t(reasonKey(item.error)) : t('error.generic') })}
                  </p>
                )}
                <div className="flex gap-2">
                  {item.status === 'failed' && !conflict ? (
                    <Button
                      variant="secondary"
                      className="flex-1"
                      icon={<RotateCw size={16} aria-hidden="true" />}
                      onClick={() => {
                        updateItem(item.clientId, { status: 'queued' });
                        if (online) send();
                      }}
                    >
                      {t('offline.outbox.retry')}
                    </Button>
                  ) : null}
                  <Button variant="danger" className="flex-1" icon={<Trash size={16} aria-hidden="true" />} onClick={() => setDeleting(item)}>
                    {t(conflict ? 'offline.outbox.dismiss' : 'offline.outbox.delete')}
                  </Button>
                </div>
              </div>
            );
          })}
        </Section>
      )}
      {online && queued && !outbox.paused ? (
        <Button block icon={<Send size={18} aria-hidden="true" />} onClick={send}>
          {t('offline.outbox.sendNow')}
        </Button>
      ) : null}
      {outbox.items.length > 0 ? <p className="mt-3 px-1 text-[13px] text-ink-muted">{t('offline.outbox.privacy')}</p> : null}
      <ConfirmDialog
        open={deleting !== null}
        title={t('offline.outbox.deleteTitle')}
        body={t('offline.outbox.deleteBody')}
        confirmLabel={t('offline.outbox.delete')}
        onCancel={() => setDeleting(null)}
        onConfirm={() => {
          if (deleting) removeItem(deleting.clientId);
          setDeleting(null);
        }}
      />
    </>
  );
}

/**
 * Signed in, and this device holds another user's unsent entries (their session expired, then
 * someone else signed in). They are never sent as this user and never wiped silently: wiping needs
 * a confirmation naming the count; the default keeps them and signs this user out again.
 */
export function ForeignOutboxGate({ count }: { count: number }) {
  const { t } = useT();
  const logout = useLogout();
  const [confirming, setConfirming] = useState(false);
  return (
    <div className="flex min-h-dvh items-center justify-center pt-safe pb-safe px-safe">
      <div className="flex max-w-sm flex-col gap-4" role="alert">
        <h1 className="text-[20px] font-semibold">{t('offline.foreign.title')}</h1>
        <p className="text-ink-muted">{t('offline.foreign.body', { count })}</p>
        <Button block autoFocus loading={logout.isPending} onClick={() => logout.mutate({ keepOutbox: true })}>
          {t('offline.foreign.keep')}
        </Button>
        <Button variant="danger" block onClick={() => setConfirming(true)}>
          {t('offline.foreign.wipe')}
        </Button>
      </div>
      <ConfirmDialog
        open={confirming}
        title={t('offline.lose.title')}
        body={t('offline.lose.body', { count })}
        confirmLabel={t('offline.lose.confirm')}
        cancelLabel={t('common.cancel')}
        onCancel={() => setConfirming(false)}
        onConfirm={() => {
          wipeOutbox();
          setConfirming(false);
        }}
      />
    </div>
  );
}
