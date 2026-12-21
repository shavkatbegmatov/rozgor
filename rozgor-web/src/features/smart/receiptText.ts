/**
 * Client-side parser for text copied by the user from an opened Soliq OFD receipt page
 * (`https://ofd.soliq.uz/check?...`). Runs 100% in browser memory — never calls external APIs,
 * never stores or logs the raw copied text, and only produces a draft `ReceiptContent` for the
 * existing expense form to review and save.
 */
import type { ReceiptContent, ReceiptDraft, ReceiptItem } from './api';

export const RECEIPT_PAGE_TEXT_MAX = 65_536;
const MAX_AMOUNT_MINOR = 10_000_000_000_000;
const MAX_ITEMS = 500;

export type ReceiptPaymentHint = 'card' | 'cash' | null;

export type ReceiptTextParseResult =
  | { ok: true; content: ReceiptContent; paymentMethod: ReceiptPaymentHint }
  | { ok: false; reason: 'mismatch' | 'refund' | 'not_sale' | 'unrecognized' };

const REFUND_RE = /\b(qaytarish|қайтариш|возврат)\b/i;
const NOT_SALE_RE = /\b(avans|аванс|kredit cheki|кредит)\b/i;
const RECEIPT_TYPE_RE = /^(?:savdo cheki|савдо чеки|чек продажи|кассовый чек|sotuv|сотув|продажа)/i;
const TERMINAL_LINE_RE = /^[A-Z]{2}\d{6,20}$/;
const RECEIPT_NO_RE = /^(?:chek raqami|чек рақами|номер чека)\s*:?\s*(\d{1,20})?$/i;

const TOTAL_RE = /^(?:jami to['ʻʼ]?lov|жами тўлов|итого к оплате|всего к оплате|итого)\b/i;
const VAT_TOTAL_RE = /^(?:umumiy qqs qiymati|умумий ққс қиймати|общая сумма ндс|итого ндс)\b/i;
const CASH_RE = /^(?:naqd pul|нақд пул|наличные)\b/i;
const CARD_RE = /^(?:bank kartalari|банк карталари|банковские карты|безналичные)\b/i;

const SUMMARY_START_RE =
  /^(?:naqd pul|нақд пул|наличные|bank kartalari|банк карталари|банковские карты|bank kartasi turi|to['ʻʼ]?lov turi|rrn kodi|jami to['ʻʼ]?lov|жами тўлов|итого к оплате|всего к оплате|umumiy qqs qiymati|общая сумма ндс)\b/i;

const TABLE_HEADER_ONE_LINE_RE =
  /^(?:nomi|номи|наименование|товар)\s+(?:soni|сони|кол-во|количество)\s+(?:narxi|нархи|цена|сумма)/i;
const HEADER_COL1_RE = /^(?:nomi|номи|наименование|товар)$/i;
const HEADER_COL2_RE = /^(?:soni|сони|кол-во|количество)$/i;
const HEADER_COL3_RE = /^(?:narxi|нархи|цена|сумма)$/i;

const ITEM_VAT_RE = /^(?:qqs qiymati|ққс қиймати|сумма ндс)\b/i;
const ITEM_VAT_PCT_RE = /^(?:qqs foizi|ққс фоизи|ставка ндс|ндс\s*\(%\))\b/i;
const ITEM_DISCOUNT_RE = /^(?:chegirma\s*\/\s*boshqa|чегирма\s*\/\s*бошқа|скидка\s*\/\s*прочее|chegirma|скидка)\b/i;
const ITEM_BARCODE_RE = /^(?:shtrix kodi|штрих коди|штрих-?код)\b/i;
const ITEM_MXIK_RE = /^(?:mxik kodi|мхик коди|код икпу|икпу)\b/i;
const ITEM_UNIT_RE = /^(?:o['ʻʼ]?lchov birligi|ўлчов бирлиги|единица измерения)\b/i;
const ITEM_IGNORE_META_RE =
  /^(?:mxik nomi|мхик номи|наименование икпу|markirovka kodi|маркировка|komitent|комитент|imtiyoz|льгота|keshbek|кэшбэк|qadoq|упаковка)\b/i;

const PURE_QTY_RE = /^\d{1,10}(?:[.,]\d{1,3})?$/;
const ONE_LINE_ITEM_RE = /^(.+?)\s+(\d{1,10}(?:[.,]\d{1,3})?)\s+(\d[\d\s',.]*(?:[.,]\d{1,2})?)$/;

function isItemMetaLabel(line: string): boolean {
  return (
    ITEM_VAT_RE.test(line) ||
    ITEM_VAT_PCT_RE.test(line) ||
    ITEM_DISCOUNT_RE.test(line) ||
    ITEM_BARCODE_RE.test(line) ||
    ITEM_MXIK_RE.test(line) ||
    ITEM_UNIT_RE.test(line) ||
    ITEM_IGNORE_META_RE.test(line)
  );
}

/** Parses an amount such as `9,000.00`, `1 250 000,50`, `964.29`, or `0` into integer minor units (tiyin). */
export function parseReceiptMoney(raw: string): number | null {
  const s = raw.trim().replace(/[\u00a0\u202f]/g, ' ').replace(/\s*(?:uzs|so['ʻʼ]?m|sum|сўм|сум)\.?$/i, '').trim();
  if (!s || !/^\d[\d\s',.]*$/.test(s)) return null;
  const compact = s.replace(/[\s']/g, '');
  const lastDot = compact.lastIndexOf('.');
  const lastComma = compact.lastIndexOf(',');
  let whole = compact;
  let frac = '';

  if (lastDot >= 0 && lastComma >= 0) {
    const decPos = Math.max(lastDot, lastComma);
    const decSep = compact[decPos]!;
    const thouSep = decSep === '.' ? ',' : '.';
    const fracPart = compact.slice(decPos + 1);
    if (fracPart.length < 1 || fracPart.length > 2 || !/^\d+$/.test(fracPart)) return null;
    whole = compact.slice(0, decPos).split(thouSep).join('');
    frac = fracPart;
  } else if (lastDot >= 0 || lastComma >= 0) {
    const sep = lastDot >= 0 ? '.' : ',';
    const parts = compact.split(sep);
    if (parts.length === 2 && parts[1]!.length >= 1 && parts[1]!.length <= 2) {
      whole = parts[0]!;
      frac = parts[1]!;
    } else if (parts.slice(1).every((p) => p.length === 3)) {
      whole = parts.join('');
    } else {
      return null;
    }
  }

  if (!/^\d+$/.test(whole)) return null;
  const intVal = Number(whole);
  if (!Number.isSafeInteger(intVal)) return null;
  const fracVal = frac.length === 0 ? 0 : frac.length === 1 ? Number(frac) * 10 : Number(frac);
  const minor = intVal * 100 + fracVal;
  if (!Number.isSafeInteger(minor) || minor < 0 || minor > MAX_AMOUNT_MINOR) return null;
  return minor;
}

function parseQty(raw: string): number | null {
  const s = raw.trim().replace(',', '.');
  if (!/^\d{1,10}(?:\.\d{1,3})?$/.test(s)) return null;
  const q = Number(s);
  return Number.isFinite(q) && q > 0 ? Math.round(q * 1000) / 1000 : null;
}

function cleanMerchantName(raw: string): string | null {
  const cleaned = raw.replace(/\s+/g, ' ').trim();
  if (!cleaned || !/[A-Za-zА-Яа-яЁёЎўҚқҒғҲҳ]/.test(cleaned)) return null;
  return cleaned.slice(0, 80).trim();
}

function fieldValueAfter(lines: readonly string[], idx: number, labelRe: RegExp): { value: string; consumedNext: boolean } {
  const line = lines[idx]!;
  const rest = line.replace(labelRe, '').replace(/^[\s:–—-]+/, '').trim();
  if (rest) return { value: rest, consumedNext: false };
  const next = lines[idx + 1];
  if (next && !isItemMetaLabel(next) && !SUMMARY_START_RE.test(next) && !ONE_LINE_ITEM_RE.test(next)) {
    return { value: next, consumedNext: true };
  }
  return { value: '', consumedNext: false };
}

interface RawItem {
  name: string;
  quantity: number;
  rawPriceMinor: number;
  discountMinor: number;
  vatMinor: number | null;
  vatPercent: number | null;
  unit: string | null;
  productCode: string | null;
  barcode: string | null;
}

export function parseSoliqReceiptText(raw: string, draft: Pick<ReceiptDraft, 'receiptRef' | 'occurredAt'>): ReceiptTextParseResult {
  if (!raw || raw.length > RECEIPT_PAGE_TEXT_MAX) return { ok: false, reason: 'unrecognized' };
  const lines = raw
    .replace(/\r\n?/g, '\n')
    .replace(/[\u00a0\u202f]/g, ' ')
    .split('\n')
    .map((l) => l.replace(/\t+/g, '  ').trim())
    .filter(Boolean);
  if (lines.length === 0) return { ok: false, reason: 'unrecognized' };

  const [refTerminal, refNumber] = draft.receiptRef.split(':');

  // 1. Header scan: type, merchant, terminal, receipt number.
  let merchant: string | null = null;
  let foundTerminal: string | null = null;
  let foundNumber: string | null = null;

  for (let i = 0; i < Math.min(lines.length, 25); i++) {
    const line = lines[i]!;
    if (SUMMARY_START_RE.test(line) || TABLE_HEADER_ONE_LINE_RE.test(line) || HEADER_COL1_RE.test(line)) break;
    if (RECEIPT_TYPE_RE.test(line) || /cheki|чек/i.test(line)) {
      if (REFUND_RE.test(line)) return { ok: false, reason: 'refund' };
      if (NOT_SALE_RE.test(line)) return { ok: false, reason: 'not_sale' };
      if (!merchant && RECEIPT_TYPE_RE.test(line)) {
        const next = lines[i + 1];
        if (next && !TERMINAL_LINE_RE.test(next) && !RECEIPT_NO_RE.test(next) && !TABLE_HEADER_ONE_LINE_RE.test(next)) {
          merchant = cleanMerchantName(next);
        }
      }
    }
    if (!foundTerminal && TERMINAL_LINE_RE.test(line)) {
      foundTerminal = line;
    }
    const noMatch = RECEIPT_NO_RE.exec(line);
    if (!foundNumber && noMatch) {
      if (noMatch[1]) {
        foundNumber = noMatch[1];
      } else if (lines[i + 1] && /^\d{1,20}$/.test(lines[i + 1]!)) {
        foundNumber = lines[i + 1]!;
      }
    }
  }

  if ((foundTerminal && refTerminal && foundTerminal !== refTerminal) || (foundNumber && refNumber && foundNumber !== refNumber)) {
    return { ok: false, reason: 'mismatch' };
  }

  // 2. Locate table header & summary start.
  let itemsStart = -1;
  for (let i = 0; i < lines.length; i++) {
    if (TABLE_HEADER_ONE_LINE_RE.test(lines[i]!)) {
      itemsStart = i + 1;
      break;
    }
    if (
      HEADER_COL1_RE.test(lines[i]!) &&
      i + 2 < lines.length &&
      HEADER_COL2_RE.test(lines[i + 1]!) &&
      HEADER_COL3_RE.test(lines[i + 2]!)
    ) {
      itemsStart = i + 3;
      break;
    }
  }

  let summaryStart = lines.length;
  for (let i = Math.max(0, itemsStart); i < lines.length; i++) {
    if (SUMMARY_START_RE.test(lines[i]!)) {
      summaryStart = i;
      break;
    }
  }

  // 3. Parse bottom summary fields.
  let totalMinor: number | null = null;
  let vatMinor: number | null = null;
  let cashMinor: number | null = null;
  let cardMinor: number | null = null;

  for (let i = summaryStart; i < lines.length; i++) {
    const line = lines[i]!;
    if (TOTAL_RE.test(line)) {
      const { value, consumedNext } = fieldValueAfter(lines, i, TOTAL_RE);
      const m = parseReceiptMoney(value);
      if (m !== null) totalMinor = m;
      if (consumedNext) i++;
    } else if (VAT_TOTAL_RE.test(line)) {
      const { value, consumedNext } = fieldValueAfter(lines, i, VAT_TOTAL_RE);
      const m = parseReceiptMoney(value);
      if (m !== null) vatMinor = m;
      if (consumedNext) i++;
    } else if (CASH_RE.test(line)) {
      const { value, consumedNext } = fieldValueAfter(lines, i, CASH_RE);
      const m = parseReceiptMoney(value);
      if (m !== null) cashMinor = m;
      if (consumedNext) i++;
    } else if (CARD_RE.test(line)) {
      const { value, consumedNext } = fieldValueAfter(lines, i, CARD_RE);
      const m = parseReceiptMoney(value);
      if (m !== null) cardMinor = m;
      if (consumedNext) i++;
    }
  }

  // 4. Parse line items between table header and summary.
  const rawItems: RawItem[] = [];
  if (itemsStart >= 0 && itemsStart < summaryStart) {
    let cur: RawItem | null = null;
    for (let i = itemsStart; i < summaryStart && rawItems.length < MAX_ITEMS; i++) {
      const line = lines[i]!;

      if (cur && isItemMetaLabel(line)) {
        if (ITEM_VAT_RE.test(line)) {
          const { value, consumedNext } = fieldValueAfter(lines, i, ITEM_VAT_RE);
          const m = parseReceiptMoney(value);
          if (m !== null) cur.vatMinor = m;
          if (consumedNext) i++;
        } else if (ITEM_VAT_PCT_RE.test(line)) {
          const { value, consumedNext } = fieldValueAfter(lines, i, ITEM_VAT_PCT_RE);
          const pm = /^(\d{1,3})\s*%?$/.exec(value);
          if (pm) {
            const pct = Number(pm[1]);
            if (pct >= 0 && pct <= 100) cur.vatPercent = pct;
          }
          if (consumedNext) i++;
        } else if (ITEM_DISCOUNT_RE.test(line)) {
          const { value, consumedNext } = fieldValueAfter(lines, i, ITEM_DISCOUNT_RE);
          if (value) {
            const parts = value.split('/');
            let sum = 0;
            let ok = true;
            for (const p of parts) {
              const m = parseReceiptMoney(p);
              if (m === null) {
                ok = false;
                break;
              }
              sum += m;
            }
            if (ok && sum <= MAX_AMOUNT_MINOR) cur.discountMinor = sum;
          }
          if (consumedNext) i++;
        } else if (ITEM_BARCODE_RE.test(line)) {
          const { value, consumedNext } = fieldValueAfter(lines, i, ITEM_BARCODE_RE);
          if (value && value !== '0' && /^[0-9A-Za-z]{1,40}$/.test(value)) cur.barcode = value;
          if (consumedNext) i++;
        } else if (ITEM_MXIK_RE.test(line)) {
          const { value, consumedNext } = fieldValueAfter(lines, i, ITEM_MXIK_RE);
          if (value && value !== '0' && /^[0-9]{1,20}$/.test(value)) cur.productCode = value;
          if (consumedNext) i++;
        } else if (ITEM_UNIT_RE.test(line)) {
          const { value, consumedNext } = fieldValueAfter(lines, i, ITEM_UNIT_RE);
          if (value) cur.unit = value.slice(0, 80);
          if (consumedNext) i++;
        } else if (ITEM_IGNORE_META_RE.test(line)) {
          const { consumedNext } = fieldValueAfter(lines, i, ITEM_IGNORE_META_RE);
          if (consumedNext) i++;
        }
        continue;
      }

      // Single-line item: "Nomi  Soni  Narxi"
      const m = ONE_LINE_ITEM_RE.exec(line);
      if (m && !isItemMetaLabel(m[1]!)) {
        const qty = parseQty(m[2]!);
        const price = parseReceiptMoney(m[3]!);
        const name = m[1]!.trim().slice(0, 200);
        if (name && qty !== null && price !== null) {
          cur = {
            name,
            quantity: qty,
            rawPriceMinor: price,
            discountMinor: 0,
            vatMinor: null,
            vatPercent: null,
            unit: null,
            productCode: null,
            barcode: null,
          };
          rawItems.push(cur);
          continue;
        }
      }

      // 3-line stacked item (mobile/flex copy): line[i] = name, line[i+1] = qty, line[i+2] = price
      if (i + 2 < summaryStart && !isItemMetaLabel(line) && PURE_QTY_RE.test(lines[i + 1]!)) {
        const qty = parseQty(lines[i + 1]!);
        const price = parseReceiptMoney(lines[i + 2]!);
        const name = line.slice(0, 200);
        if (name && /[A-Za-zА-Яа-яЁёЎўҚқҒғҲҳ]/.test(name) && qty !== null && price !== null) {
          cur = {
            name,
            quantity: qty,
            rawPriceMinor: price,
            discountMinor: 0,
            vatMinor: null,
            vatPercent: null,
            unit: null,
            productCode: null,
            barcode: null,
          };
          rawItems.push(cur);
          i += 2;
          continue;
        }
      }
    }
  }

  // 5. Resolve final totals & items.
  const sumRaw = rawItems.reduce((s, it) => s + it.rawPriceMinor, 0);
  const sumNet = rawItems.reduce((s, it) => s + Math.max(0, it.rawPriceMinor - it.discountMinor), 0);
  const resolvedTotal =
    totalMinor !== null && totalMinor > 0
      ? totalMinor
      : (cashMinor ?? 0) + (cardMinor ?? 0) > 0
        ? (cashMinor ?? 0) + (cardMinor ?? 0)
        : sumNet > 0
          ? sumNet
          : sumRaw;

  if (resolvedTotal <= 0 || resolvedTotal > MAX_AMOUNT_MINOR) {
    return { ok: false, reason: 'unrecognized' };
  }

  const useNet = Math.abs(sumNet - resolvedTotal) < Math.abs(sumRaw - resolvedTotal);
  const items: ReceiptItem[] = rawItems.map((it, idx) => {
    const lineTotal = useNet ? Math.max(0, it.rawPriceMinor - it.discountMinor) : it.rawPriceMinor;
    return {
      position: idx + 1,
      name: it.name,
      quantity: it.quantity,
      unit: it.unit,
      unitPriceMinor: it.quantity > 0 ? Math.round(lineTotal / it.quantity) : 0,
      totalMinor: lineTotal,
      discountMinor: it.discountMinor,
      vatMinor: it.vatMinor,
      vatPercent: it.vatPercent,
      productCode: it.productCode,
      barcode: it.barcode,
    };
  });

  const itemsTotalMinor = items.reduce((s, it) => s + it.totalMinor, 0);
  const paymentMethod: ReceiptPaymentHint =
    cardMinor !== null && cardMinor > 0 && (cashMinor === null || cashMinor === 0)
      ? 'card'
      : cashMinor !== null && cashMinor > 0 && (cardMinor === null || cardMinor === 0)
        ? 'cash'
        : null;

  return {
    ok: true,
    paymentMethod,
    content: {
      receiptRef: draft.receiptRef,
      totalMinor: resolvedTotal,
      currency: 'UZS',
      occurredAt: draft.occurredAt,
      merchant,
      vatMinor,
      itemsTotalMinor,
      items,
    },
  };
}
