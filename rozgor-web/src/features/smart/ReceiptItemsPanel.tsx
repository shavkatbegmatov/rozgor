import { useReceiptItems } from './api';
import { ReceiptLines } from './ReceiptLines';

/**
 * The lines saved with a receipt transaction (contract: listReceiptItems). Loaded lazily by the
 * transaction screen, only for a transaction with a receipt; nothing is shown while loading, on an
 * error, or when the receipt has no lines (recorded with a typed amount).
 */
export function ReceiptItemsPanel({ hid, transactionId }: { hid: number; transactionId: number }) {
  const query = useReceiptItems(hid, transactionId);
  if (!query.data || query.data.items.length === 0) return null;
  return <ReceiptLines items={query.data.items} currency={query.data.currency} />;
}
