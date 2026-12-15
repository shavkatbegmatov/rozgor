import '../../i18n/more';
import '../../i18n/smart';
import { useCallback, useEffect, useRef, useState, type ChangeEvent, type FormEvent, type ReactNode } from 'react';
import { Link, useSearchParams } from 'react-router';
import { CheckCheck, ClipboardPaste, CreditCard, FileUp, Info, MessageSquareText, Scale, ShieldCheck, TriangleAlert } from 'lucide-react';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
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
import { defaultAccountId } from '../transactions/accountMemory';
import { useParsers, type BankDraft } from './api';
import { NoAccountInCurrency } from './NoAccountInCurrency';
import { BANK_TEXT_MAX, PDF_MAX_BYTES, accountsInCurrency, balanceHint, bankToForm, fileToBase64, isUnrecognized, pdfErrorKind, rememberOffer } from './model';

type Phase =
  | { kind: 'input' }
  | { kind: 'parsing' }
  | { kind: 'draft'; draft: BankDraft }
  | { kind: 'unrecognized'; fromPdf?: boolean }
  | { kind: 'error'; error?: unknown; messageKey?: 'smart.bank.pdfTooLarge' };

/**
 * "Bank xabaridan": the text of a bank SMS or notification → a draft → the normal form, prefilled.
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
  const { parseBank, parseBankPdf } = useParsers(current.household.id);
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
      const capped = trimmed.slice(0, BANK_TEXT_MAX);
      lastSource.current = { kind: 'text', value: capped };
      parseBank(capped).then(
        (draft) => {
          haptic('success');
          setText('');
          setPhase({ kind: 'draft', draft });
        },
        (error: unknown) => {
          haptic('error');
          setPhase(isUnrecognized(error) ? { kind: 'unrecognized' } : { kind: 'error', error });
        },
      );
    },
    [haptic, parseBank],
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
            maxLength={BANK_TEXT_MAX}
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
                  (value) => setText(value.slice(0, BANK_TEXT_MAX)),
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

/** The normal form with the draft in it (the child's short form for a child). */
function DraftForm({ draft, findRecorded }: { draft: BankDraft; findRecorded: () => Promise<number | null> }) {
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
  const initial = bankToForm(draft, { accounts: candidates, categories: lookups.categories, timezone, myMemberId: household.myMemberId });
  const hint = balanceHint(draft);
  const notices: ReactNode[] = [];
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
        cashbackMinor: null,
        feeMinor: null,
        balanceAfterMinor: null,
        balanceDiffMinor: null,
        clientId: '',
        existingTransactionId: null,
        possibleDuplicateId: null,
      },
      { accounts: lookups.accounts, categories: lookups.categories, timezone, myMemberId: household.myMemberId },
    ),
    amount: '',
    accountId: defaultAccountId(household.id, 'expense', lookups.accounts, household.myMemberId),
  };
  return <TransactionForm original={null} initial={initial} lookups={lookups} smart={{ notices }} />;
}
