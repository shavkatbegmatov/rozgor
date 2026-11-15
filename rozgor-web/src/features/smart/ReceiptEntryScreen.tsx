import '../../i18n/more';
import '../../i18n/smart';
import { useState, type FormEvent } from 'react';
import { Link } from 'react-router';
import { Camera, CheckCheck, Info, Link2, ReceiptText, ScanLine } from 'lucide-react';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { formatDay } from '../../lib/dateLabels';
import { dayKey, timeOfDay } from '../../lib/dates';
import { errorKey } from '../../lib/errorMessage';
import { looksLikeReceiptLink, safeReceiptUrl } from '../../lib/receipt';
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
import { useParsers, type ReceiptDraft } from './api';
import { NoAccountInCurrency } from './NoAccountInCurrency';
import { RECEIPT_TEXT_MAX, accountsInCurrency, isUnrecognized, receiptToForm } from './model';
import { QrCamera } from './QrCamera';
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

function DraftForm({ draft }: { draft: ReceiptDraft }) {
  const { t } = useT();
  const { household, timezone } = useCurrentHousehold();
  const lookups = useLookups();
  if (lookups.error) return <ErrorState error={lookups.error} />;
  if (lookups.isPending) return <LoadingState />;
  const isChild = household.myRole === 'child';
  const candidates = accountsInCurrency(isChild ? walletOf(lookups.accounts, household.myMemberId) : lookups.accounts, draft.currency);
  if (candidates.length === 0) return <NoAccountInCurrency title={t('smart.receipt.title')} currency={draft.currency} />;
  const today = dayKey(new Date(), timezone);
  const url = safeReceiptUrl(draft.url);
  const notices = (
    <>
      <Notice key="receipt" icon={<ReceiptText size={18} aria-hidden="true" />}>
        {t('smart.receipt.found', { date: `${formatDay(t, dayKey(draft.occurredAt, timezone), today)} ${timeOfDay(draft.occurredAt, timezone)}` })}
      </Notice>
      {url ? <ExternalLink href={url}>{t('smart.receipt.open')}</ExternalLink> : null}
    </>
  );
  if (isChild) {
    return (
      <ChildEntryLoader
        type="expense"
        draft={{ receiptRef: draft.receiptRef, occurredAt: draft.occurredAt, lockType: true, notices, currency: draft.currency }}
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
      smart={{ receiptRef: draft.receiptRef, occurredAt: draft.occurredAt, currency: draft.currency, lockType: true, notices }}
    />
  );
}
