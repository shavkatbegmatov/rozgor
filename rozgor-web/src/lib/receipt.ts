/**
 * Fiscal receipts (phase 6). The QR code on a receipt is a link to the tax site:
 * `https://ofd.soliq.uz/check?t=<terminal>&r=<no>&c=<YYYYMMDDHHMMSS>&s=<fiscal sign>` (or `/epi?…`).
 * It carries no amount. The server parses it (parseReceipt) and builds the link to open it
 * (`ReceiptDraft.url`, `Transaction.receiptUrl`); the client never builds that link itself.
 *
 * This only guides the UI before asking the server — the same rule as the server's: https, the
 * exact host `ofd.soliq.uz` (no subdomains), the path `/check` or `/epi`, and the four parameters.
 */
export const RECEIPT_HOST = 'ofd.soliq.uz';

export function looksLikeReceiptLink(text: string): boolean {
  let url: URL;
  try {
    url = new URL(text.trim());
  } catch {
    return false;
  }
  if (url.protocol !== 'https:' || url.hostname !== RECEIPT_HOST || url.port !== '') return false;
  if (url.pathname !== '/check' && url.pathname !== '/epi') return false;
  const p = url.searchParams;
  return /^[A-Za-z0-9]{1,40}$/.test(p.get('t') ?? '') && /^\d{1,20}$/.test(p.get('r') ?? '') && /^\d{14}$/.test(p.get('c') ?? '') && /^\d{1,20}$/.test(p.get('s') ?? '');
}

/**
 * Receipt lines are saved only when they explain the amount: their totals add up to it within 1%
 * (at least one soʻm, 100 minor units) — the server's rule (createTransaction: `lines_total`).
 */
export function receiptLinesFit(amountMinor: number, lines: readonly { totalMinor: number }[]): boolean {
  const total = lines.reduce((s, l) => s + l.totalMinor, 0);
  return Math.abs(amountMinor - total) <= Math.max(Math.trunc(amountMinor / 100), 100);
}

/** A link the server gave us, opened only if it is on the tax site. */
export function safeReceiptUrl(url: string | null | undefined): string | null {
  if (!url) return null;
  try {
    const parsed = new URL(url);
    return parsed.protocol === 'https:' && parsed.hostname === RECEIPT_HOST ? parsed.toString() : null;
  } catch {
    return null;
  }
}
