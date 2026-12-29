import '../../i18n/more';
import '../../i18n/smart';
import { useCallback, useEffect, useRef, useState, type ChangeEvent, type FormEvent, type ReactNode } from 'react';
import { Link, useSearchParams } from 'react-router';
import {
  ArrowLeft,
  ArrowLeftRight,
  Check,
  CheckCheck,
  ChevronRight,
  ClipboardPaste,
  CreditCard,
  FileUp,
  Info,
  MessageSquareText,
  Plus,
  RefreshCw,
  Scale,
  ShieldCheck,
  Smartphone,
  Tag,
  TriangleAlert,
} from 'lucide-react';
import { useAdjustAccount, useCreateAccount } from '../../api/ledger';
import type { Transaction } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { showToast } from '../../lib/toast';
import { SHARED_FLAG, takeSharedText } from '../../offline/share';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { useCurrentHousehold } from '../households/current';
import { ChildEntryLoader } from '../kids/ChildEntry';
import { walletOf } from '../kids/model';
import { Notice } from '../transactions/formParts';
import { useLookups } from '../transactions/lookups';
import { TransactionForm } from '../transactions/TransactionFormScreen';
import { switchDraft } from '../transactions/smartMove';
import { defaultAccountId } from '../transactions/accountMemory';
import { useParsers, type BankBalanceSyncDraft, type BankDraft, type BankDraftBatch, type CardBalanceDraft } from './api';
import { NoAccountInCurrency } from './NoAccountInCurrency';
import {
  BANK_BALANCE_TEXT_MAX,
  BANK_BATCH_TEXT_MAX,
  BANK_TEXT_MAX,
  PDF_MAX_BYTES,
  accountsInCurrency,
  balanceHint,
  bankMove,
  bankToForm,
  batchPairs,
  detectBankPasteMode,
  fileToBase64,
  isUnrecognized,
  pdfErrorKind,
  rememberOffer,
  suggestCardAccountName,
} from './model';

type Phase =
  | { kind: 'input' }
  | { kind: 'parsing' }
  | { kind: 'draft'; draft: BankDraft }
  | { kind: 'batch'; batch: BankDraftBatch; saved: Record<string, number>; activeIndex: number | null }
  | { kind: 'balances'; sync: BankBalanceSyncDraft }
  | { kind: 'unrecognized'; fromPdf?: boolean }
  | { kind: 'error'; error?: unknown; messageKey?: 'smart.bank.pdfTooLarge' };

/**
 * "Bank xabaridan": the text of a bank SMS, HUMO bot notification(s), HUMO "Balans" summary, or PDF
 * receipt → a draft / batch queue / card balance sync → explicit user confirmation.
 * The text lives only in this screen's memory and the parse request. A shared message comes from
 * the service worker (offline/share.ts), never through a URL. A viewer's text is never sent.
 */
export function BankEntryScreen() {
  const current = useCurrentHousehold();
  if (!current.can('smart.entry')) return <NoAccess />;
  return <BankEntry />;
}

function NoAccess() {
  const { t } = useT();
  return (
    <>
      <ScreenHeader title={t('smart.bank.title')} back />
      <ErrorState messageKey="tx.noAccess" />
    </>
  );
}

function BankEntry() {
  const { t } = useT();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const { parseBank, parseBankBatch, parseBankBalances, parseBankPdf } = useParsers(current.household.id);
  const [params, setParams] = useSearchParams();
  const [text, setText] = useState('');
  const [phase, setPhase] = useState<Phase>(() => (params.has(SHARED_FLAG) ? { kind: 'parsing' } : { kind: 'input' }));
  // The message or PDF base64, in memory only while this screen is open: a save that meets 409 asks again.
  const lastSource = useRef<{ kind: 'text'; value: string } | { kind: 'pdf'; value: string } | null>(null);
  const pdfInputRef = useRef<HTMLInputElement>(null);

  const parse = useCallback(
    (value: string) => {
      const trimmed = value.trim();
      if (!trimmed) return haptic('error');
      setPhase({ kind: 'parsing' });
      const mode = detectBankPasteMode(trimmed);

      const handleFail = (error: unknown) => {
        haptic('error');
        setPhase(isUnrecognized(error) ? { kind: 'unrecognized' } : { kind: 'error', error });
      };

      const runSingleOrFallback = (input: string) => {
        const capped = input.slice(0, BANK_TEXT_MAX);
        lastSource.current = { kind: 'text', value: capped };
        parseBank(capped).then(
          (draft) => {
            haptic('success');
            setText('');
            setPhase({ kind: 'draft', draft });
          },
          (error: unknown) => {
            if (isUnrecognized(error) && input.length <= BANK_BALANCE_TEXT_MAX) {
              parseBankBalances(input).then(
                (sync) => {
                  haptic('success');
                  setText('');
                  setPhase({ kind: 'balances', sync });
                },
                () => handleFail(error),
              );
              return;
            }
            handleFail(error);
          },
        );
      };

      if (mode === 'balances') {
        const sliced = trimmed.slice(0, BANK_BALANCE_TEXT_MAX);
        parseBankBalances(sliced).then(
          (sync) => {
            haptic('success');
            setText('');
            setPhase({ kind: 'balances', sync });
          },
          (error: unknown) => {
            if (isUnrecognized(error) && trimmed.length <= BANK_TEXT_MAX) {
              runSingleOrFallback(trimmed);
              return;
            }
            handleFail(error);
          },
        );
        return;
      }

      if (mode === 'batch') {
        const sliced = trimmed.slice(0, BANK_BATCH_TEXT_MAX);
        parseBankBatch(sliced).then(
          (batch) => {
            haptic('success');
            setText('');
            if (batch.items.length === 1 && batch.unrecognized === 0) {
              lastSource.current = { kind: 'text', value: sliced.slice(0, BANK_TEXT_MAX) };
              setPhase({ kind: 'draft', draft: batch.items[0]! });
              return;
            }
            setPhase({ kind: 'batch', batch, saved: {}, activeIndex: null });
          },
          handleFail,
        );
        return;
      }

      runSingleOrFallback(trimmed);
    },
    [haptic, parseBank, parseBankBalances, parseBankBatch],
  );

  const onPdfSelect = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    event.target.value = '';
    if (!file) return;
    if (file.size > PDF_MAX_BYTES) {
      haptic('error');
      setPhase({ kind: 'error', messageKey: 'smart.bank.pdfTooLarge' });
      return;
    }
    setPhase({ kind: 'parsing' });
    void fileToBase64(file)
      .then((b64) => {
        lastSource.current = { kind: 'pdf', value: b64 };
        return parseBankPdf(b64);
      })
      .then(
        (draft) => {
          haptic('success');
          setText('');
          setPhase({ kind: 'draft', draft });
        },
        (error: unknown) => {
          haptic('error');
          const kind = pdfErrorKind(error);
          if (kind === 'too_large') setPhase({ kind: 'error', messageKey: 'smart.bank.pdfTooLarge' });
          else if (kind === 'unrecognized') setPhase({ kind: 'unrecognized', fromPdf: true });
          else setPhase({ kind: 'error', error });
        },
      );
  };

  // Arrived from the share sheet: ask the service worker for the text, once.
  const shared = params.has(SHARED_FLAG);
  useEffect(() => {
    if (!shared) return;
    setParams(
      (p) => {
        p.delete(SHARED_FLAG);
        return p;
      },
      { replace: true },
    );
    let cancelled = false;
    void takeSharedText().then((value) => {
      if (cancelled) return;
      if (value) {
        setText(value);
        parse(value);
      } else setPhase({ kind: 'input' });
    });
    return () => {
      cancelled = true;
    };
  }, [shared, setParams, parse]);

  /** After a 409 on the message's key: the transaction this user already saved for it, if any. */
  const findRecorded = useCallback(async () => {
    const src = lastSource.current;
    if (!src) return null;
    try {
      const draft = src.kind === 'pdf' ? await parseBankPdf(src.value) : await parseBank(src.value);
      return draft.existingTransactionId;
    } catch {
      return null;
    }
  }, [parseBank, parseBankPdf]);

  if (phase.kind === 'balances') {
    return <BalanceSyncView sync={phase.sync} onAnother={() => setPhase({ kind: 'input' })} />;
  }

  if (phase.kind === 'batch') {
    if (phase.activeIndex !== null) {
      const draft = phase.batch.items[phase.activeIndex];
      if (draft) {
        const half = batchPairs(phase.batch.items, phase.saved).get(phase.activeIndex);
        const other = half === undefined ? undefined : phase.batch.items[half];
        return (
          <DraftForm
            key={draft.clientId}
            draft={draft}
            {...(other ? { other } : {})}
            findRecorded={() => Promise.resolve(null)}
            onBackToBatch={() => setPhase({ ...phase, activeIndex: null })}
            onSaved={(tx) =>
              setPhase({
                ...phase,
                // A transfer between the two accounts is both messages.
                saved: {
                  ...phase.saved,
                  [draft.clientId]: tx.id,
                  ...(other && tx.type === 'transfer' && (tx.accountId === other.accountId || tx.toAccountId === other.accountId) ? { [other.clientId]: tx.id } : {}),
                },
                activeIndex: null,
              })
            }
          />
        );
      }
    }
    return (
      <BatchReviewView
        batch={phase.batch}
        saved={phase.saved}
        onOpen={(index) => setPhase({ ...phase, activeIndex: index })}
        onAnother={() => setPhase({ kind: 'input' })}
      />
    );
  }

  if (phase.kind === 'draft') {
    return phase.draft.existingTransactionId !== null ? (
      <AlreadyRecorded id={phase.draft.existingTransactionId} onAnother={() => setPhase({ kind: 'input' })} />
    ) : (
      <DraftForm draft={phase.draft} findRecorded={findRecorded} />
    );
  }

  if (phase.kind === 'unrecognized') {
    return (
      <ManualForm
        notices={
          phase.fromPdf ? (
            <Notice icon={<Info size={18} aria-hidden="true" />}>{t('smart.bank.pdfUnrecognized')}</Notice>
          ) : (
            <>
              <Notice icon={<Info size={18} aria-hidden="true" />}>{t('smart.bank.unrecognized')}</Notice>
              <details className="rounded-xl bg-surface px-4 py-3 text-[14px]">
                <summary className="cursor-pointer text-link">{t('smart.bank.showText')}</summary>
                <p className="mt-2 break-words whitespace-pre-wrap text-ink-muted">{text}</p>
                <Button variant="secondary" className="mt-2" onClick={() => setPhase({ kind: 'input' })}>
                  {t('smart.bank.editText')}
                </Button>
              </details>
            </>
          )
        }
      />
    );
  }

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    parse(text);
  };
  const canPaste = typeof navigator !== 'undefined' && typeof navigator.clipboard?.readText === 'function';
  const canIngest =
    current.household.myRole === 'owner' || current.household.myRole === 'adult' || current.household.myRole === 'proxy';

  return (
    <>
      <ScreenHeader title={t('smart.bank.title')} back />
      <form onSubmit={onSubmit} noValidate aria-label={t('smart.bank.title')} className="flex flex-col gap-4">
        <div className="flex flex-col gap-1.5">
          <label htmlFor="bank-text" className="text-[14px] font-medium">
            {t('smart.bank.label')}
          </label>
          <textarea
            id="bank-text"
            value={text}
            onChange={(e) => setText(e.target.value)}
            maxLength={BANK_BATCH_TEXT_MAX}
            rows={6}
            autoComplete="off"
            spellCheck={false}
            placeholder={t('smart.bank.placeholder')}
            className="rounded-xl border border-line bg-surface px-3.5 py-3 text-[16px] outline-none focus:border-accent"
          />
          <p className="flex items-start gap-1.5 text-[13px] text-ink-muted">
            <ShieldCheck size={16} className="mt-0.5 shrink-0" aria-hidden="true" />
            {t('smart.bank.privacy')}
          </p>
        </div>
        {phase.kind === 'error' ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {phase.messageKey ? t(phase.messageKey) : t(errorKey(phase.error))}
          </p>
        ) : null}
        <div className="flex gap-2">
          {canPaste ? (
            <Button
              variant="secondary"
              icon={<ClipboardPaste size={18} aria-hidden="true" />}
              onClick={() =>
                void navigator.clipboard.readText().then(
                  (value) => setText(value.slice(0, BANK_BATCH_TEXT_MAX)),
                  () => undefined,
                )
              }
            >
              {t('smart.bank.paste')}
            </Button>
          ) : null}
          <Button type="submit" className="flex-1" loading={phase.kind === 'parsing'} icon={<MessageSquareText size={18} aria-hidden="true" />}>
            {t('smart.bank.parse')}
          </Button>
        </div>
        <div className="flex flex-col gap-1.5 border-t border-line pt-4">
          <input ref={pdfInputRef} type="file" accept=".pdf,application/pdf" className="hidden" onChange={onPdfSelect} />
          <Button
            variant="secondary"
            block
            disabled={phase.kind === 'parsing'}
            icon={<FileUp size={18} aria-hidden="true" />}
            onClick={() => pdfInputRef.current?.click()}
          >
            {t('smart.bank.uploadPdf')}
          </Button>
          <p className="text-[13px] text-ink-muted">{t('smart.bank.pdfPrivacy')}</p>
        </div>
      </form>

      {canIngest ? (
        <Link
          to="/settings/ingest"
          className="mt-6 flex items-center gap-3 rounded-2xl border border-line/70 bg-surface p-3.5 transition-colors hover:border-accent/40 hover:bg-surface-muted"
        >
          <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent">
            <Smartphone size={19} aria-hidden="true" />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block text-[14px] font-medium text-ink">{t('smart.bank.ingestLink')}</span>
            <span className="block text-[12px] text-ink-muted">{t('smart.bank.ingestHint')}</span>
          </span>
          <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
        </Link>
      ) : null}
    </>
  );
}

// ── HUMO / Bank Balance Sync ────────────────────────────────────────────────

function BalanceSyncView({ sync, onAnother }: { sync: BankBalanceSyncDraft; onAnother: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const canManage = current.can('ledger.manage');
  const adjust = useAdjustAccount(hid);
  const createAccount = useCreateAccount(hid);
  const [syncedKeys, setSyncedKeys] = useState<Record<string, 'adjusted' | 'created'>>({});
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [syncingAll, setSyncingAll] = useState(false);
  const [actionError, setActionError] = useState<unknown>(null);

  const cardKey = (c: CardBalanceDraft, i: number) => `${c.cardLast4}:${c.currency}:${i}`;

  const pendingDiffs = sync.cards
    .map((card, i) => ({ card, key: cardKey(card, i) }))
    .filter(({ card, key }) => card.accountId !== null && card.diffMinor !== null && card.diffMinor !== 0 && !syncedKeys[key]);

  const onAdjustOne = async (card: CardBalanceDraft, key: string) => {
    if (card.accountId === null) return;
    setActionError(null);
    setBusyKey(key);
    try {
      await adjust.mutateAsync({
        id: card.accountId,
        actualBalanceMinor: card.balanceMinor,
        note: t('smart.balance.adjustNote'),
      });
      haptic('success');
      setSyncedKeys((prev) => ({ ...prev, [key]: 'adjusted' }));
      showToast({ text: t('smart.balance.adjusted') });
    } catch (err) {
      haptic('error');
      setActionError(err);
    } finally {
      setBusyKey(null);
    }
  };

  const onAdjustAll = async () => {
    setActionError(null);
    setSyncingAll(true);
    try {
      for (const { card, key } of pendingDiffs) {
        if (card.accountId === null) continue;
        await adjust.mutateAsync({
          id: card.accountId,
          actualBalanceMinor: card.balanceMinor,
          note: t('smart.balance.adjustNote'),
        });
        setSyncedKeys((prev) => ({ ...prev, [key]: 'adjusted' }));
      }
      haptic('success');
      showToast({ text: t('smart.balance.adjusted') });
    } catch (err) {
      haptic('error');
      setActionError(err);
    } finally {
      setSyncingAll(false);
    }
  };

  const onCreateCard = async (card: CardBalanceDraft, key: string) => {
    setActionError(null);
    setBusyKey(key);
    try {
      await createAccount.mutateAsync({
        name: suggestCardAccountName(card.cardName, card.cardLast4),
        type: 'card',
        currency: card.currency,
        cardLast4: card.cardLast4,
        openingBalanceMinor: card.balanceMinor,
        allowNegative: false,
        ownerMemberId: current.household.myMemberId,
      });
      haptic('success');
      setSyncedKeys((prev) => ({ ...prev, [key]: 'created' }));
      showToast({ text: t('smart.balance.created') });
    } catch (err) {
      haptic('error');
      setActionError(err);
    } finally {
      setBusyKey(null);
    }
  };

  return (
    <>
      <ScreenHeader title={t('smart.balance.title', { count: sync.cards.length })} back />
      <div className="flex flex-col gap-3">
        <Notice icon={<CreditCard size={18} aria-hidden="true" />}>{t('smart.balance.hint')}</Notice>
        {!canManage ? <Notice icon={<Info size={18} aria-hidden="true" />}>{t('smart.balance.readOnly')}</Notice> : null}

        {actionError ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(errorKey(actionError))}
          </p>
        ) : null}

        {canManage && pendingDiffs.length > 1 ? (
          <Button
            block
            loading={syncingAll}
            icon={<RefreshCw size={17} aria-hidden="true" />}
            onClick={() => void onAdjustAll()}
          >
            {t('smart.balance.adjustAll', { count: pendingDiffs.length })}
          </Button>
        ) : null}

        <div className="flex flex-col gap-2.5">
          {sync.cards.map((card, i) => {
            const key = cardKey(card, i);
            const done = syncedKeys[key];
            const matched = card.accountId !== null && card.currentBalanceMinor !== null && card.diffMinor !== null;
            const equal = matched && card.diffMinor === 0;
            const diff = card.diffMinor ?? 0;

            return (
              <div key={key} className="rounded-2xl border border-line/70 bg-surface p-4">
                <div className="flex items-start justify-between gap-3">
                  <div className="min-w-0">
                    <p className="truncate font-medium text-ink">
                      {matched ? card.accountName : (card.cardName ?? `•••• ${card.cardLast4}`)}
                    </p>
                    <p className="text-[13px] text-ink-muted tabular">•••• {card.cardLast4}</p>
                  </div>
                  <div className="text-right tabular">
                    <p className="font-semibold text-ink">{formatMoney(card.balanceMinor, card.currency)}</p>
                    {equal || done === 'adjusted' ? (
                      <span className="mt-0.5 inline-flex items-center gap-1 rounded-full bg-accent-soft px-2 py-0.5 text-[11px] font-medium text-accent">
                        <Check size={12} aria-hidden="true" />
                        {done === 'adjusted' ? t('smart.balance.adjusted') : t('smart.balance.matched')}
                      </span>
                    ) : done === 'created' ? (
                      <span className="mt-0.5 inline-flex items-center gap-1 rounded-full bg-accent-soft px-2 py-0.5 text-[11px] font-medium text-accent">
                        <Check size={12} aria-hidden="true" />
                        {t('smart.balance.created')}
                      </span>
                    ) : matched ? (
                      <span
                        className={`mt-0.5 inline-block text-[12px] font-medium ${diff > 0 ? 'text-accent' : 'text-danger'}`}
                      >
                        {diff > 0 ? '+' : '−'}
                        {formatMoney(Math.abs(diff), card.currency)}
                      </span>
                    ) : null}
                  </div>
                </div>

                {matched && !equal && !done ? (
                  <div className="mt-3 flex items-center justify-between gap-2 border-t border-line/50 pt-2.5">
                    <span className="text-[12px] text-ink-muted tabular">
                      {t('smart.balance.current', { amount: formatMoney(card.currentBalanceMinor!, card.currency) })}
                    </span>
                    {canManage ? (
                      <Button
                        variant="secondary"
                        className="min-h-9 px-3 py-1.5 text-[13px]"
                        loading={busyKey === key}
                        disabled={syncingAll}
                        icon={<RefreshCw size={14} aria-hidden="true" />}
                        onClick={() => void onAdjustOne(card, key)}
                      >
                        {t('smart.balance.adjust')}
                      </Button>
                    ) : null}
                  </div>
                ) : null}

                {!matched && !done ? (
                  <div className="mt-3 flex items-center justify-between gap-2 border-t border-line/50 pt-2.5">
                    <span className="text-[12px] text-ink-muted">{t('smart.balance.unmatched')}</span>
                    {canManage ? (
                      <Button
                        variant="secondary"
                        className="min-h-9 px-3 py-1.5 text-[13px]"
                        loading={busyKey === key}
                        disabled={syncingAll}
                        icon={<Plus size={14} aria-hidden="true" />}
                        onClick={() => void onCreateCard(card, key)}
                      >
                        {t('smart.balance.createAccount')}
                      </Button>
                    ) : null}
                  </div>
                ) : null}
              </div>
            );
          })}
        </div>

        <Button variant="secondary" block onClick={onAnother}>
          {t('smart.bank.another')}
        </Button>
      </div>
    </>
  );
}

// ── Batch Review Queue ──────────────────────────────────────────────────────

function BatchReviewView({
  batch,
  saved,
  onOpen,
  onAnother,
}: {
  batch: BankDraftBatch;
  saved: Record<string, number>;
  onOpen: (index: number) => void;
  onAnother: () => void;
}) {
  const { t } = useT();
  const remaining = batch.items.filter((d) => d.existingTransactionId === null && !saved[d.clientId]).length;
  const pairs = batchPairs(batch.items, saved);
  // One entry for two messages: a transfer saved as both of them.
  const both = (id: number | undefined) => id !== undefined && Object.values(saved).filter((x) => x === id).length > 1;

  return (
    <>
      <ScreenHeader title={t('smart.batch.title', { count: batch.items.length })} back />
      <div className="flex flex-col gap-3">
        {batch.unrecognized > 0 ? (
          <Notice icon={<Info size={18} aria-hidden="true" />}>{t('smart.batch.unrecognized', { count: batch.unrecognized })}</Notice>
        ) : null}
        {remaining === 0 ? (
          <Notice icon={<CheckCheck size={18} aria-hidden="true" />}>{t('smart.batch.done')}</Notice>
        ) : null}

        <div className="flex flex-col gap-2">
          {batch.items.map((draft, i) => {
            const isSaved = saved[draft.clientId] !== undefined;
            const isRecorded = draft.existingTransactionId !== null;
            const done = isSaved || isRecorded;
            const sign = draft.type === 'income' ? '+' : '−';
            const transfer = draft.ruleTransferAccountId !== null || pairs.has(i) || both(saved[draft.clientId]);

            return (
              <button
                key={`${draft.clientId}:${i}`}
                type="button"
                disabled={done}
                onClick={() => onOpen(i)}
                className="flex w-full items-center gap-3 rounded-2xl border border-line/70 bg-surface p-3.5 text-left transition-colors enabled:hover:border-accent/40 enabled:hover:bg-surface-muted disabled:opacity-65"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className={`font-semibold tabular ${draft.type === 'income' ? 'text-accent' : 'text-ink'}`}>
                      {sign}
                      {formatMoney(draft.amountMinor, draft.currency)}
                    </span>
                    {draft.suggestedTransfer || transfer ? (
                      <span className="rounded-md bg-accent-soft px-1.5 py-0.5 text-[11px] font-medium text-accent">
                        {t(transfer ? 'smart.batch.transferBadge' : 'smart.batch.p2pBadge')}
                      </span>
                    ) : null}
                    {!done && draft.possibleDuplicateId !== null ? (
                      <span className="inline-flex items-center gap-1 text-[12px] font-medium text-danger">
                        <TriangleAlert size={13} aria-hidden="true" />
                        {t('smart.batch.similar')}
                      </span>
                    ) : null}
                  </div>
                  <p className="mt-0.5 truncate text-[13px] text-ink-muted">
                    {[draft.merchant, draft.cardLast4 ? `•••• ${draft.cardLast4}` : null].filter(Boolean).join(' · ') || '—'}
                  </p>
                </div>

                {done ? (
                  <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-accent-soft px-2.5 py-1 text-[12px] font-medium text-accent">
                    <Check size={13} aria-hidden="true" />
                    {isSaved ? t('smart.batch.saved') : t('smart.batch.recorded')}
                  </span>
                ) : (
                  <span className="inline-flex shrink-0 items-center gap-1 text-[13px] font-medium text-accent">
                    {t('smart.batch.review')}
                    <ChevronRight size={16} aria-hidden="true" />
                  </span>
                )}
              </button>
            );
          })}
        </div>

        <Button variant="secondary" block onClick={onAnother}>
          {t('smart.bank.another')}
        </Button>
      </div>
    </>
  );
}

function AlreadyRecorded({ id, onAnother }: { id: number; onAnother: () => void }) {
  const { t } = useT();
  return (
    <>
      <ScreenHeader title={t('smart.bank.title')} back />
      <div className="flex flex-col gap-3">
        <Notice icon={<CheckCheck size={18} aria-hidden="true" />}>{t('smart.bank.already')}</Notice>
        <Link to={`/tx/${id}`} replace className={buttonClass('primary', true)}>
          {t('smart.openExisting')}
        </Link>
        <Button variant="secondary" block onClick={onAnother}>
          {t('smart.bank.another')}
        </Button>
      </div>
    </>
  );
}

/**
 * The normal form with the draft in it (the child's short form for a child). It opens as a transfer when
 * a note rule names the other account or the other card's message came in the same paste (`other`).
 */
function DraftForm({
  draft,
  other,
  findRecorded,
  onBackToBatch,
  onSaved,
}: {
  draft: BankDraft;
  other?: BankDraft;
  findRecorded: () => Promise<number | null>;
  onBackToBatch?: () => void;
  onSaved?: (tx: Transaction) => void;
}) {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const lookups = useLookups();
  const isChild = household.myRole === 'child';
  if (lookups.error) return <ErrorState error={lookups.error} />;
  if (lookups.isPending) return <LoadingState />;
  // Never the same digits in another currency: only accounts in the message's currency.
  const candidates = accountsInCurrency(isChild ? walletOf(lookups.accounts, household.myMemberId) : lookups.accounts, draft.currency);
  if (candidates.length === 0) return <NoAccountInCurrency title={t('smart.bank.title')} currency={draft.currency} />;
  const read = bankToForm(draft, { accounts: candidates, categories: lookups.categories, timezone, myMemberId: household.myMemberId });
  const partnerId = isChild || read.accountId === null ? null : (other?.accountId ?? draft.ruleTransferAccountId);
  const partner = partnerId === null ? undefined : candidates.find((a) => a.id === partnerId && a.id !== read.accountId && !a.archived);
  const move = bankMove(draft, read, partner?.id ?? null, other);
  const initial = partner ? { ...read, ...switchDraft(read, 'transfer', move) } : read;
  const hint = balanceHint(draft);
  const notices: ReactNode[] = [];
  if (onBackToBatch) {
    notices.push(
      <button
        key="back-batch"
        type="button"
        onClick={onBackToBatch}
        className="inline-flex items-center gap-1.5 text-[13px] font-medium text-accent hover:underline"
      >
        <ArrowLeft size={15} aria-hidden="true" />
        {t('smart.batch.backToList')}
      </button>,
    );
  }
  if (draft.directionAssumed) {
    notices.push(
      <Notice key="assumed" icon={<Info size={18} aria-hidden="true" />}>
        {t('smart.bank.assumedHint')}
      </Notice>,
    );
  }
  if (partner) {
    notices.push(
      <Notice key="ruleTransfer" icon={<ArrowLeftRight size={18} aria-hidden="true" />}>
        {t(other ? 'smart.bank.pairTransfer' : draft.type === 'income' ? 'smart.bank.ruleTransferIn' : 'smart.bank.ruleTransferOut', { account: partner.name })}
      </Notice>,
    );
  } else if (draft.suggestedTransfer && !isChild) {
    notices.push(
      <Notice key="p2p" icon={<ArrowLeftRight size={18} aria-hidden="true" />}>
        {t('smart.bank.p2pHint')}
      </Notice>,
    );
  }
  if (initial.categoryId !== null && (draft.categorySource === 'rule' || draft.categorySource === 'history')) {
    notices.push(
      <p key="category" className="flex items-start gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
        <Tag size={18} className="mt-0.5 shrink-0" aria-hidden="true" />
        <span>{t(draft.categorySource === 'rule' ? 'smart.bank.categoryRule' : 'smart.bank.categoryHistory')}</span>
      </p>,
    );
  }
  if (draft.possibleDuplicateId !== null) {
    notices.push(
      <Notice key="possibleDup" icon={<TriangleAlert size={18} aria-hidden="true" />} tone="danger">
        {t('smart.bank.possibleDuplicate')}{' '}
        <Link to={`/tx/${draft.possibleDuplicateId}`} className="font-medium text-link">
          {t('smart.openExisting')}
        </Link>
      </Notice>,
    );
  }
  if (initial.accountId === null && draft.cardLast4) {
    notices.push(
      <Notice key="card" icon={<CreditCard size={18} aria-hidden="true" />}>
        {t('smart.bank.cardHint', { last4: draft.cardLast4 })}
      </Notice>,
    );
  }
  if (hint) {
    const target = current.can('ledger.manage') ? `/accounts/${draft.accountId}` : `/history?account=${draft.accountId}`;
    notices.push(
      <p key="balance" className="flex items-start gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
        <Scale size={18} className="mt-0.5 shrink-0" aria-hidden="true" />
        <span>
          {t(hint.more ? 'smart.bank.balanceMore' : 'smart.bank.balanceLess', { amount: hint.amount })}
          {!isChild ? (
            <>
              {' '}
              <Link to={target} className="text-link">
                {t('smart.bank.openAccount')}
              </Link>
            </>
          ) : null}
        </span>
      </p>,
    );
  }
  if (isChild) {
    return (
      <ChildEntryLoader
        type={draft.type}
        initial={{ amount: initial.amount, categoryId: initial.categoryId, accountId: initial.accountId, note: initial.note }}
        draft={{ clientId: draft.clientId, occurredAt: draft.occurredAt, notices: notices.length > 0 ? notices : null, currency: draft.currency }}
      />
    );
  }
  return (
    <TransactionForm
      original={null}
      initial={initial}
      lookups={lookups}
      smart={{
        clientId: draft.clientId,
        occurredAt: draft.occurredAt,
        currency: draft.currency,
        remember: rememberOffer(draft, false),
        notices: notices.length > 0 ? notices : null,
        findRecorded,
        move,
        ...(onSaved ? { onSaved } : {}),
      }}
    />
  );
}

/** An unrecognised message: the empty form, with the text kept above it (nothing is lost). */
function ManualForm({ notices }: { notices: ReactNode }) {
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const lookups = useLookups();
  if (household.myRole === 'child') return <ChildEntryLoader type="expense" draft={{ notices }} />;
  if (lookups.error) return <ErrorState error={lookups.error} />;
  if (lookups.isPending) return <LoadingState />;
  const initial = {
    ...bankToForm(
      {
        type: 'expense',
        amountMinor: 1,
        currency: household.baseCurrency,
        occurredAt: null,
        cardLast4: null,
        accountId: null,
        merchant: null,
        categoryId: null,
        categorySource: null,
        ruleTransferAccountId: null,
        cashbackMinor: null,
        feeMinor: null,
        balanceAfterMinor: null,
        balanceDiffMinor: null,
        clientId: '',
        existingTransactionId: null,
        possibleDuplicateId: null,
        suggestedTransfer: false,
        directionAssumed: false,
      },
      { accounts: lookups.accounts, categories: lookups.categories, timezone, myMemberId: household.myMemberId },
    ),
    amount: '',
    accountId: defaultAccountId(household.id, 'expense', lookups.accounts, household.myMemberId),
  };
  return <TransactionForm original={null} initial={initial} lookups={lookups} smart={{ notices }} />;
}
