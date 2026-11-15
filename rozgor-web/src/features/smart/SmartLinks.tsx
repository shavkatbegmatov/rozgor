import { Link } from 'react-router';
import { MessageSquareText, ScanLine } from 'lucide-react';
import { ApiError } from '../../api/errors';
import { useT } from '../../i18n/context';

/**
 * "Bank xabaridan" / "Chekni skanerlash" above a new transaction: the same form, prefilled. They
 * replace the current screen, so going back after saving leads where the user came from.
 */
export function SmartEntryLinks() {
  const { t } = useT();
  const linkClass = 'flex min-h-11 flex-1 items-center justify-center gap-2 rounded-xl bg-surface px-3 text-[14px] font-medium text-link';
  return (
    <div className="mb-4 flex gap-2">
      <Link to="/tx/bank" replace className={linkClass}>
        <MessageSquareText size={18} aria-hidden="true" />
        {t('smart.fromBank')}
      </Link>
      <Link to="/tx/receipt" replace className={linkClass}>
        <ScanLine size={18} aria-hidden="true" />
        {t('smart.scanReceipt')}
      </Link>
    </div>
  );
}

/** `409 duplicate_receipt`: the transaction that already has this receipt, when the user may see it. */
export function DuplicateReceiptLink({ error }: { error: unknown }) {
  const { t } = useT();
  if (!(error instanceof ApiError) || error.code !== 'duplicate_receipt') return null;
  const id = error.details?.transactionId;
  if (typeof id !== 'number') return null;
  return (
    <Link to={`/tx/${id}`} className="font-medium text-link">
      {t('smart.openExisting')}
    </Link>
  );
}
