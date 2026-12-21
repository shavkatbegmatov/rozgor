import '../../i18n/more';
import '../../i18n/smart';
import { useState, type FormEvent } from 'react';
import { Link } from 'react-router';
import { Camera, CheckCheck, ClipboardPaste, Download, Info, Link2, ReceiptText, ScanLine } from 'lucide-react';
import { ScreenHeader } from '../../app/layout';
import type { MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { minorToInput } from '../../lib/amount';
import { formatDay } from '../../lib/dateLabels';
import { dayKey, timeOfDay } from '../../lib/dates';
import { errorKey } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { looksLikeReceiptLink, receiptLinesFit, safeReceiptUrl } from '../../lib/receipt';
import { showToast } from '../../lib/toast';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { ExternalLink } from '../../ui/ExternalLink';
import { Field } from '../../ui/Field';
import { useCurrentHousehold } from '../households/current';
import { ChildEntryLoader } from '../kids/ChildEntry';
import { walletOf } from '../kids/model';
import { defaultAccountId } from '../transactions/accountMemory';
import { Notice } from '../transactions/formParts';
import { useLookups } from '../transactions/lookups';
import { TransactionForm } from '../transactions/TransactionFormScreen';
import { useParsers, type ReceiptContent, type ReceiptDraft } from './api';
import { NoAccountInCurrency } from './NoAccountInCurrency';
import { RECEIPT_TEXT_MAX, accountsInCurrency, isUnrecognized, receiptFetchProblem, receiptItemInputs, receiptToForm } from './model';
import { RECEIPT_PAGE_TEXT_MAX, parseSoliqReceiptText, type ReceiptPaymentHint } from './receiptText';
import { QrCamera } from './QrCamera';
import { ReceiptLines } from './ReceiptLines';
import { scannerKind } from './scanner';

type Phase = { kind: 'choose' } | { kind: 'camera' } | { kind: 'parsing' } | { kind: 'draft'; draft: ReceiptDraft } | { kind: 'unrecognized' } | { kind: 'error'; error: unknown };

/**
 * "Chekni skanerlash": the QR code on a fiscal receipt → a draft → the expense form. Inside Telegram
 * the Mini App scanner, in a browser the camera with BarcodeDetector where it exists; pasting the
 * receipt link always works. The camera is asked for only after the user taps scan. Any scanner
 * keeps looking until it sees a receipt link; a pasted text that is not one is never sent.
 * The QR holds no amount: the user types it (the receipt can be opened on the tax site).
 */
export function ReceiptEntryScreen() {
  const { t } = useT();
  const { webApp, haptic } = useShell();
  const current = useCurrentHousehold();
  const { parseReceipt } = useParsers(current.household.id);
  const [link, setLink] = useState('');
  const [phase, setPhase] = useState<Phase>({ kind: 'choose' });
  const scanner = scannerKind(webApp);

  const parse = (value: string) => {
    const trimmed = value.trim();
    if (!trimmed) return haptic('error');
    // The same rule as the server's: anything else is not even sent.
    if (!looksLikeReceiptLink(trimmed)) {
      haptic('error');
      return setPhase({ kind: 'unrecognized' });
    }
    setPhase({ kind: 'parsing' });
    parseReceipt(trimmed.slice(0, RECEIPT_TEXT_MAX)).then(
      (draft) => {
        haptic(draft.duplicate ? 'warning' : 'success');
        setPhase({ kind: 'draft', draft });
      },
      (error: unknown) => {
        haptic('error');
        setPhase(isUnrecognized(error) ? { kind: 'unrecognized' } : { kind: 'error', error });
      },
    );
  };

  const scanInTelegram = () => {
    webApp?.showScanQrPopup?.({ text: t('smart.receipt.scanText') }, (text) => {
      // Not a receipt (a shop's own QR, a payment code): keep scanning.
      if (!looksLikeReceiptLink(text)) return false;
      parse(text);
      return true;
    });
  };

  if (!current.can('smart.entry')) {
    return (
      <>
        <ScreenHeader title={t('smart.receipt.title')} back />
        <ErrorState messageKey="tx.noAccess" />
      </>
    );
  }

  if (phase.kind === 'draft') {
    return phase.draft.duplicate ? <Duplicate draft={phase.draft} onAnother={() => setPhase({ kind: 'choose' })} /> : <DraftForm draft={phase.draft} />;
  }

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    parse(link);
  };

  return (
    <>
      <ScreenHeader title={t('smart.receipt.title')} back />
      <div className="flex flex-col gap-5">
        {phase.kind === 'camera' ? (
          <QrCamera accept={looksLikeReceiptLink} onResult={parse} onCancel={() => setPhase({ kind: 'choose' })} />
        ) : scanner !== 'none' ? (
          <Button
            block
            className="min-h-14 text-[16px]"
            loading={phase.kind === 'parsing'}
            icon={scanner === 'telegram' ? <ScanLine size={20} aria-hidden="true" /> : <Camera size={20} aria-hidden="true" />}
            onClick={() => (scanner === 'telegram' ? scanInTelegram() : setPhase({ kind: 'camera' }))}
          >
            {t(scanner === 'telegram' ? 'smart.receipt.scan' : 'smart.receipt.camera')}
          </Button>
        ) : (
          <Notice icon={<Info size={18} aria-hidden="true" />}>{t('smart.receipt.noScanner')}</Notice>
        )}

        {phase.kind === 'unrecognized' ? <Notice icon={<Info size={18} aria-hidden="true" />}>{t('smart.receipt.unrecognized')}</Notice> : null}
        {phase.kind === 'error' ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(errorKey(phase.error))}
          </p>
        ) : null}

        <form onSubmit={onSubmit} noValidate aria-label={t('smart.receipt.pasteTitle')} className="flex flex-col gap-3">
          <Field
            label={t('smart.receipt.link')}
            hint={t('smart.receipt.linkHint')}
            type="url"
            inputMode="url"
            autoComplete="off"
            spellCheck={false}
            value={link}
            maxLength={RECEIPT_TEXT_MAX}
            onChange={(e) => setLink(e.target.value)}
            placeholder="https://ofd.soliq.uz/check?…"
          />
          <Button type="submit" variant="secondary" loading={phase.kind === 'parsing'} icon={<Link2 size={18} aria-hidden="true" />}>
            {t('smart.receipt.check')}
          </Button>
        </form>
        {phase.kind === 'unrecognized' ? (
          <Link to="/tx/new?type=expense" replace className={buttonClass('ghost', true)}>
            {t('smart.receipt.manual')}
          </Link>
        ) : null}
      </div>
    </>
  );
}

function Duplicate({ draft, onAnother }: { draft: ReceiptDraft; onAnother: () => void }) {
  const { t } = useT();
  return (
    <>
      <ScreenHeader title={t('smart.receipt.title')} back />
      <div className="flex flex-col gap-3">
        <Notice icon={<CheckCheck size={18} aria-hidden="true" />}>
          {t(draft.existingTransactionId !== null ? 'smart.receipt.duplicate' : 'smart.receipt.duplicateHidden')}
        </Notice>
        {draft.existingTransactionId !== null ? (
          <Link to={`/tx/${draft.existingTransactionId}`} replace className={buttonClass('primary', true)}>
            {t('smart.openExisting')}
          </Link>
        ) : null}
        <Button variant="secondary" block onClick={onAnother}>
          {t('smart.receipt.another')}
        </Button>
      </div>
    </>
  );
}

type FetchState =
  | { kind: 'idle' }
  | { kind: 'loading' }
  | { kind: 'done'; content: ReceiptContent; prefill: { amount: string; note: string; accountId?: number | null } }
  | { kind: 'problem'; key: MessageKey };

function pickAccountByPayment(candidates: readonly { id: number; type: string }[], hint: ReceiptPaymentHint): number | null {
  if (!hint) return null;
  const matching = candidates.filter((a) => a.type === hint);
  return matching.length > 0 ? matching[0]!.id : null;
}

function DraftForm({ draft }: { draft: ReceiptDraft }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household, timezone } = useCurrentHousehold();
  const { fetchReceipt } = useParsers(household.id);
  const lookups = useLookups();
  const [fetched, setFetched] = useState<FetchState>({ kind: 'idle' });
  const [pasteText, setPasteText] = useState('');
  const [pasteError, setPasteError] = useState<MessageKey | null>(null);
  if (lookups.error) return <ErrorState error={lookups.error} />;
  if (lookups.isPending) return <LoadingState />;
  const isChild = household.myRole === 'child';
  const candidates = accountsInCurrency(isChild ? walletOf(lookups.accounts, household.myMemberId) : lookups.accounts, draft.currency);
  if (candidates.length === 0) return <NoAccountInCurrency title={t('smart.receipt.title')} currency={draft.currency} />;
  const today = dayKey(new Date(), timezone);
  const url = safeReceiptUrl(draft.url);
  const content = fetched.kind === 'done' ? fetched.content : null;
  const when = (at: string) => `${formatDay(t, dayKey(at, timezone), today)} ${timeOfDay(at, timezone)}`;
  const canClipboard = typeof navigator !== 'undefined' && typeof navigator.clipboard?.readText === 'function';

  // Only on the user's press: the server asks the tax system for this receipt (contract: fetchReceipt).
  const fetchNow = () => {
    setPasteError(null);
    setFetched({ kind: 'loading' });
    fetchReceipt(draft.receiptRef).then(
      (c) => {
        haptic('success');
        // One prefill object per fetch: the open form merges it in (its total, the shop as an empty note).
        setFetched({ kind: 'done', content: c, prefill: { amount: minorToInput(c.totalMinor, c.currency), note: c.merchant ?? '' } });
      },
      (error: unknown) => {
        haptic('error');
        const problem = receiptFetchProblem(error);
        setFetched({ kind: 'problem', key: problem === 'busy' ? 'smart.receipt.fetchBusy' : problem === 'failed' ? 'smart.receipt.fetchFailed' : errorKey(error) });
      },
    );
  };

  // Client-side prefill from text the user copied off the opened Soliq receipt page (no external call).
  const applyPastedReceipt = (raw: string) => {
    const res = parseSoliqReceiptText(raw, draft);
    if (!res.ok) {
      haptic('error');
      const key: MessageKey =
        res.reason === 'mismatch'
          ? 'smart.receipt.pasteMismatch'
          : res.reason === 'refund'
            ? 'smart.receipt.pasteRefund'
            : res.reason === 'not_sale'
              ? 'smart.receipt.pasteNotSale'
              : 'smart.receipt.pasteUnrecognized';
      setPasteError(key);
      return;
    }
    haptic('success');
    setPasteError(null);
    setPasteText('');
    const suggestedAcc = pickAccountByPayment(candidates, res.paymentMethod);
    setFetched({
      kind: 'done',
      content: res.content,
      prefill: {
        amount: minorToInput(res.content.totalMinor, res.content.currency),
        note: res.content.merchant ?? '',
        ...(suggestedAcc !== null ? { accountId: suggestedAcc } : {}),
      },
    });
    showToast({ text: t('smart.receipt.pasteFilledToast') });
  };

  const pasteFromClipboard = () => {
    void navigator.clipboard.readText().then(
      (value) => {
        if (!value.trim()) {
          haptic('error');
          setPasteError('smart.receipt.pasteUnrecognized');
          return;
        }
        applyPastedReceipt(value.slice(0, RECEIPT_PAGE_TEXT_MAX));
      },
      () => {
        haptic('error');
        setPasteError('smart.receipt.pasteUnrecognized');
      },
    );
  };

  const notices = (
    <>
      <Notice key="receipt" icon={<ReceiptText size={18} aria-hidden="true" />}>
        {content
          ? content.merchant
            ? t('smart.receipt.fetched', { date: when(content.occurredAt), shop: content.merchant })
            : t('smart.receipt.fetchedNoShop', { date: when(content.occurredAt) })
          : t('smart.receipt.found', { date: when(draft.occurredAt) })}
      </Notice>
      {content ? (
        <>
          <ReceiptLines items={content.items} currency={content.currency} open />
          {content.items.length > 0 ? (
            <p className="px-1 text-[13px] text-ink-muted">
              {!receiptLinesFit(content.totalMinor, content.items)
                ? t('smart.receipt.itemsMismatch', { items: formatMoney(content.itemsTotalMinor, content.currency), total: formatMoney(content.totalMinor, content.currency) })
                : t('smart.receipt.itemsSaved')}
            </p>
          ) : null}
        </>
      ) : (
        <>
          {draft.fetchAvailable ? (
            <>
              <Button variant="secondary" block loading={fetched.kind === 'loading'} icon={<Download size={18} aria-hidden="true" />} onClick={fetchNow}>
                {t('smart.receipt.fetch')}
              </Button>
              {fetched.kind === 'problem' ? (
                <Notice icon={<Info size={18} aria-hidden="true" />} tone="danger">
                  {t(fetched.key)}
                </Notice>
              ) : (
                <p className="px-1 text-[13px] text-ink-muted">{t('smart.receipt.fetchHint')}</p>
              )}
            </>
          ) : null}

          {url ? <ExternalLink href={url}>{t('smart.receipt.open')}</ExternalLink> : null}

          <div className="flex flex-col gap-2.5 rounded-2xl border border-line/70 bg-surface p-3.5">
            <p className="text-[13px] text-ink-muted">{t('smart.receipt.pasteHint')}</p>
            {canClipboard ? (
              <Button variant="secondary" block icon={<ClipboardPaste size={17} aria-hidden="true" />} onClick={pasteFromClipboard}>
                {t('smart.receipt.pasteClipboard')}
              </Button>
            ) : null}
            <details className="text-[14px]" open={!canClipboard || pasteError !== null}>
              <summary className="cursor-pointer py-1 text-[13px] font-medium text-accent">{t('smart.receipt.pasteManual')}</summary>
              <div className="mt-2 flex flex-col gap-2">
                <textarea
                  aria-label={t('smart.receipt.pasteFromPage')}
                  value={pasteText}
                  onChange={(e) => setPasteText(e.target.value)}
                  onPaste={(e) => {
                    const pasted = e.clipboardData.getData('text');
                    if (pasted.trim()) {
                      e.preventDefault();
                      applyPastedReceipt(pasted.slice(0, RECEIPT_PAGE_TEXT_MAX));
                    }
                  }}
                  maxLength={RECEIPT_PAGE_TEXT_MAX}
                  rows={4}
                  spellCheck={false}
                  placeholder={t('smart.receipt.pastePlaceholder')}
                  className="rounded-xl border border-line bg-page px-3 py-2 text-[14px] outline-none focus:border-accent"
                />
                <Button
                  variant="secondary"
                  block
                  disabled={!pasteText.trim()}
                  onClick={() => applyPastedReceipt(pasteText)}
                >
                  {t('smart.receipt.pasteApply')}
                </Button>
              </div>
            </details>
            {pasteError ? (
              <Notice icon={<Info size={18} aria-hidden="true" />} tone="danger">
                {t(pasteError)}
              </Notice>
            ) : null}
          </div>
        </>
      )}
      {content && url ? <ExternalLink href={url}>{t('smart.receipt.open')}</ExternalLink> : null}
    </>
  );
  // Sent with the expense only while they explain its amount (checked again when saving).
  const receiptItems = content && content.items.length > 0 ? receiptItemInputs(content) : undefined;
  const prefill = fetched.kind === 'done' ? fetched.prefill : undefined;
  if (isChild) {
    return (
      <ChildEntryLoader
        type="expense"
        draft={{ receiptRef: draft.receiptRef, receiptItems, prefill, occurredAt: draft.occurredAt, lockType: true, notices, currency: draft.currency }}
      />
    );
  }
  const initial = receiptToForm(draft, {
    timezone,
    myMemberId: household.myMemberId,
    accountId: defaultAccountId(household.id, 'expense', candidates, household.myMemberId),
  });
  return (
    <TransactionForm
      original={null}
      initial={initial}
      lookups={lookups}
      smart={{ receiptRef: draft.receiptRef, receiptItems, prefill, occurredAt: draft.occurredAt, currency: draft.currency, lockType: true, notices }}
    />
  );
}
