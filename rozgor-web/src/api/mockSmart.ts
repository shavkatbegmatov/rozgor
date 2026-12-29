/**
 * Phase 6 part of the in-memory API fake (see mock.ts): drafts from bank notification texts and from
 * fiscal receipt QR links. Loaded only with mock.ts, so it never reaches a production bundle.
 *
 * Bank formats are not official (contract): the parser below knows a few made-up but realistic
 * shapes (Humo-style lines, Uzcard-style `;`-separated Russian transliteration) — enough to exercise
 * every branch of the UI: a matched account with a remembered merchant, an unmatched card, income,
 * a message already recorded, and an unrecognised text. `BANK_SAMPLES` / `receiptSample` give tests
 * and `npm run dev:mock` texts to paste.
 */
import { buildRuleIndex } from '../features/expert/tools/statement/rules';
import type { components } from './schema';
import type { Account, Category, StatementRule, Transaction } from './types';

const TASHKENT_OFFSET_MS = 5 * 3600_000;

export interface ParsedBank {
  type: 'expense' | 'income';
  amountMinor: number;
  currency: string;
  occurredAt: string | null;
  cardLast4: string | null;
  merchant: string | null;
  balanceAfterMinor: number | null;
  cashbackMinor?: number | null;
  feeMinor?: number | null;
  reference?: string | null;
  suggestedTransfer: boolean;
  directionAssumed: boolean;
}

export interface ParsedCardBalance {
  cardName: string | null;
  cardLast4: string;
  balanceMinor: number;
  currency: string;
}

export const BANK_SAMPLES = {
  /** Humo card 4417 (Dilnoza's "Humo karta"), a merchant the household has taught: Supermarket. */
  known: 'HUMO\nTolov: 125 000.00 UZS\nKORZINKA CHILONZOR\nKarta: *4417\n14.11.26 18:42\nBalans: 3 455 000.00 UZS',
  /** Humo card 4417, a merchant nobody has taught yet. */
  newMerchant: 'HUMO\nTolov: 38 500.00 UZS\nAPTEKA 999\nKarta: *4417\n15.11.26 09:05\nBalans: 3 416 500.00 UZS',
  /** A card that is no account of the household. */
  unmatched: 'UZCARD: Pokupka 45 000,00 UZS; YANDEX GO; karta ***5555; 15.11.2026 09:12; dostupno 2 300 000,00 UZS',
  /** Money in on card 4417. */
  income: 'HUMO\nPopolnenie: 500 000.00 UZS\nKarta: *4417\n13.11.26 10:05\nBalans: 3 580 000.00 UZS',
  /** Already recorded in the seed with this message's clientId. */
  recorded: 'HUMO\nTolov: 64 000.00 UZS\nEVOS MAGIC CITY\nKarta: *4417\n12.11.26 13:20\nBalans: 3 600 000.00 UZS',
  /** The bank does not say which way the money went (card 4417): read as income and marked. */
  changed: "ℹ️ Karta hisobi o'zgardi\n💸 300.000,00 UZS\n💳 HUMO-CARD *4417\n🕘 11:05 14.11.2026",
  unrecognized: 'Assalomu alaykum! Ertaga soat 10 da uchrashamiz.',
  /** No money moved: a declined payment, a one-time code, an advert — not drafts (contract). */
  declined: 'HUMO\nOtkaz: 125 000.00 UZS\nKORZINKA CHILONZOR\nKarta: *4417\nNedostatochno sredstv',
  otp: 'Kod podtverzhdeniya: 482913. Summa 50 000.00 UZS. Nikomu ne soobshchayte kod.',
  promo: 'AKSIYA! Humo kartangiz bilan 100 000 UZS dan ortiq xarid qiling va 5% keshbek oling!',
  /** Neither a time nor a balance: the server cannot tell two such purchases apart (random key). */
  bare: 'HUMO\nTolov: 12 000.00 UZS\nNON MARKET\nKarta: *4417',
  /** In euros: the household has no account in that currency to offer. */
  foreignCurrency: 'VISA\nPurchase: 19.99 EUR\nSTEAM GAMES\nCard: *9021\n14.11.26 21:10',
} as const;

const AMOUNT = /(\d{1,3}(?:[ '.]\d{3})+|\d+)(?:[.,](\d{1,2}))?\s*(UZS|USD|EUR|RUB|so['ʻ]?m|sum)\b/gi;
const INCOME = /(popolnenie|zachislenie|kirim|tushum|kelib tushdi|perevod na kartu|пополнение|зачисление|➕)/i;
const BALANCE = /(balans|dostupno|qoldiq|ostatok|остаток|баланс|доступно|💰)/i;
const CARD = /(?:karta|card|карта)[:\s]*\*{0,4}(\d{4})\b|\*{1,4}(\d{4})\b/i;
const DATE = /(\d{2})\.(\d{2})\.(\d{4}|\d{2})\s+(\d{2}):(\d{2})/;
const TIME_DATE = /(\d{2}):(\d{2})\s+(\d{2})\.(\d{2})\.(\d{4}|\d{2})/;
const P2P = /\b(p2p|c2c|humodan humo|humodan uzca|uzcarddan humo|uzcarddan uzca)\b/i;
/** "Karta hisobi oʻzgardi", the title above a 💸 line of the same alert. */
const CHANGED = /hisob\S*\s+o['ʻʼ’]zgar/i;
const NOT_MERCHANT = /^(humo|uzcard|visa|mastercard|karta|card|balans|dostupno|tolov|pokupka|popolnenie|oplata|amaliyot)\b/i;

function currencyOf(raw: string): string {
  const upper = raw.toUpperCase();
  return upper === 'USD' || upper === 'EUR' || upper === 'RUB' ? upper : 'UZS';
}

function minorOf(whole: string, fraction: string | undefined): number {
  return Number(whole.replace(/[ '.]/g, '')) * 100 + Number((fraction ?? '').padEnd(2, '0') || '0');
}

export function parseBankText(raw: string): ParsedBank | null {
  // Banks group digits with no-break spaces too.
  const text = raw.split(String.fromCharCode(0xa0)).join(' ');
  // No money moved (declined, a one-time code, an advert): not a draft (contract).
  if (/(otkaz|отказ|rad etildi|declined|nedostatochno|podtverzhdeniya|подтверждения|tasdiqlash kodi|aksiya|акция|keshbek|cashback|chegirma|bloklangan)/i.test(text)) return null;
  const amounts = [...text.matchAll(AMOUNT)];
  const first = amounts[0];
  if (!first) return null;
  const amountMinor = minorOf(first[1]!, first[2]);
  if (amountMinor < 1) return null;
  let balanceAfterMinor: number | null = null;
  const balanceAt = text.search(BALANCE);
  if (balanceAt >= 0) {
    const after = amounts.find((m) => (m.index ?? 0) > balanceAt);
    if (after) balanceAfterMinor = minorOf(after[1]!, after[2]);
  }
  const card = CARD.exec(text);
  const date = DATE.exec(text);
  const timeDate = TIME_DATE.exec(text);
  let occurredAt: string | null = null;
  if (date) {
    const year = date[3]!.length === 2 ? 2000 + Number(date[3]) : Number(date[3]);
    occurredAt = new Date(Date.UTC(year, Number(date[2]) - 1, Number(date[1]), Number(date[4]), Number(date[5])) - TASHKENT_OFFSET_MS).toISOString();
  } else if (timeDate) {
    const year = timeDate[5]!.length === 2 ? 2000 + Number(timeDate[5]) : Number(timeDate[5]);
    occurredAt = new Date(Date.UTC(year, Number(timeDate[4]) - 1, Number(timeDate[3]), Number(timeDate[1]), Number(timeDate[2])) - TASHKENT_OFFSET_MS).toISOString();
  }
  const pinLine = text.split('\n').find((s) => s.trim().startsWith('📍'));
  const merchant =
    (pinLine ? pinLine.replace(/^📍\s*/, '').trim() : null) ??
    text
      .split(/[\n;]/)
      .map((s) => s.trim())
      .find((s) => /^[A-Z][A-Z0-9 .&'-]{2,79}$/.test(s) && (s.match(/[A-Z]/g)?.length ?? 0) >= 3 && !NOT_MERCHANT.test(s)) ??
    null;
  const directionAssumed =
    CHANGED.test(text) && !/[➖➕]/u.test(text) && card !== null && occurredAt !== null && balanceAfterMinor === null;
  return {
    type: directionAssumed || INCOME.test(text) ? 'income' : 'expense',
    amountMinor,
    currency: currencyOf(first[3]!),
    occurredAt,
    cardLast4: card ? (card[1] ?? card[2] ?? null) : null,
    merchant,
    balanceAfterMinor,
    cashbackMinor: null,
    feeMinor: null,
    reference: null,
    suggestedTransfer: P2P.test(text),
    directionAssumed,
  };
}

/**
 * What a bank draft proposes for its merchant — the server's rule (internal/ledger/bankcategory.go):
 * the taught phrase, else the household's note rule (the statement tool's own matching), else the
 * category of most entries with this very note (≥ 2 in 180 days and more than half; never a catch-all
 * or the secret one). A transfer rule only names the account; history is not asked then.
 */
export function suggestBankCategory(q: {
  merchant: string | null;
  kind: 'expense' | 'income';
  account: Account | null;
  remembered: number | undefined;
  rules: readonly StatementRule[];
  categories: readonly Category[];
  accounts: readonly Account[];
  txs: readonly Transaction[];
  now: Date;
}): Pick<components['schemas']['BankDraft'], 'categoryId' | 'categorySource' | 'ruleTransferAccountId'> {
  const none = { categoryId: null, categorySource: null, ruleTransferAccountId: null };
  if (!q.merchant) return none;
  const category = (id: number | null | undefined) => q.categories.find((c) => c.id === id);
  const taught = category(q.remembered);
  const phrase = taught && taught.kind === q.kind && !taught.archived ? { ...none, categoryId: taught.id, categorySource: 'phrase' as const } : null;
  const index = buildRuleIndex(q.rules, q.account ?? { id: -1, currency: '' }, { category, account: (id) => q.accounts.find((a) => a.id === id) });
  const rule = index.resolve(q.kind, q.merchant);
  if (rule && rule.transferAccountId !== null) return { ...(phrase ?? none), ruleTransferAccountId: rule.transferAccountId };
  if (phrase) return phrase;
  if (rule) return { ...none, categoryId: rule.categoryId, categorySource: 'rule' };
  const since = q.now.getTime() - 180 * 86_400_000;
  const uses = q.txs.filter((x) => {
    const at = Date.parse(x.occurredAt);
    return x.type === q.kind && x.note === q.merchant && x.relatedId === null && !x.secret && at >= since && at <= q.now.getTime();
  });
  const counts = new Map<number, number>();
  for (const x of uses) if (x.categoryId !== null) counts.set(x.categoryId, (counts.get(x.categoryId) ?? 0) + 1);
  for (const [id, n] of counts) {
    const c = category(id);
    if (n >= 2 && 2 * n > uses.length && c && !c.archived && !['secret', 'other_expense', 'other_income'].includes(c.systemKey ?? '')) {
      return { ...none, categoryId: id, categorySource: 'history' };
    }
  }
  return none;
}

export function splitBankMessagesMock(raw: string): string[] {
  const norm = raw.replace(/\r\n?/g, '\n');
  const lines = norm.split('\n');
  const chunks: string[] = [];
  let cur: string[] = [];
  const flush = () => {
    const s = cur.join('\n').trim();
    if (s) chunks.push(s);
    cur = [];
  };
  for (const line of lines) {
    const t = line.trim();
    if (!t || /^.+?,\s*\[\d{1,2}[./-]\d{1,2}[./-]\d{2,4}\s+\d{1,2}:\d{2}/.test(t)) {
      flush();
    } else {
      const titled = cur.length === 1 && CHANGED.test(cur[0]!);
      if (cur.length > 0 && (CHANGED.test(t) || (/^[💸🎉🔴🟢📥📤]/u.test(t) && !titled))) flush();
      cur.push(line);
    }
  }
  flush();
  return chunks.slice(0, 25);
}

export function parseBankBalancesText(raw: string): ParsedCardBalance[] | null {
  if (/[➖➕🔻🔺]/u.test(raw)) return null;
  const lines = raw.replace(/\r\n?/g, '\n').split('\n').map((s) => s.trim()).filter(Boolean);
  const out: ParsedCardBalance[] = [];
  let pending: { cardName: string | null; cardLast4: string } | null = null;
  for (const line of lines) {
    const card = CARD.exec(line);
    const amts = [...line.matchAll(AMOUNT)];
    if (card && amts.length === 1) {
      const last4 = (card[1] ?? card[2])!;
      const m = amts[0]!;
      out.push({ cardName: line.replace(AMOUNT, '').replace(/[*•·●\d🔹🔸💳]+/gu, ' ').trim() || null, cardLast4: last4, balanceMinor: minorOf(m[1]!, m[2]), currency: currencyOf(m[3]!) });
      pending = null;
    } else if (card && amts.length === 0) {
      const last4 = (card[1] ?? card[2])!;
      const name = line.replace(/[🔹🔸💳]/gu, '').replace(/\*+\d{4}/, '').trim();
      pending = { cardName: name || null, cardLast4: last4 };
    } else if (!card && amts.length === 1 && pending) {
      const m = amts[0]!;
      out.push({ cardName: pending.cardName, cardLast4: pending.cardLast4, balanceMinor: minorOf(m[1]!, m[2]), currency: currencyOf(m[3]!) });
      pending = null;
    } else {
      pending = null;
    }
  }
  return out.length > 0 ? out : null;
}

/** Extracts text literals from a synthetic PDF binary and parses bank receipt fields. */
export function parseBankPdfBytes(raw: Uint8Array): ParsedBank | null {
  if (raw.length < 5) return null;
  const head = String.fromCharCode(raw[0]!, raw[1]!, raw[2]!, raw[3]!, raw[4]!);
  if (!head.startsWith('%PDF')) return null;
  const decoded = new TextDecoder('utf-8').decode(raw);
  if (decoded.includes('/Encrypt')) return null;
  const lines: string[] = [];
  for (const m of decoded.matchAll(/\(([^()]*)\)\s*T[jJ]/g)) {
    const line = m[1]!.replace(/\\([()\\])/g, '$1').trim();
    if (line) lines.push(line);
  }
  const text = (lines.length > 0 ? lines.join('\n') : decoded).split(String.fromCharCode(0xa0)).join(' ');
  const textLines = text.split(/\r?\n/).map((s) => s.trim()).filter(Boolean);
  let cashbackMinor: number | null = null;
  let feeMinor: number | null = null;
  let amountMinor: number | null = null;
  let currency = 'UZS';
  let merchant: string | null = null;
  let reference: string | null = null;
  let balanceAfterMinor: number | null = null;
  for (const line of textLines) {
    const low = line.toLowerCase();
    const am = [...line.matchAll(AMOUNT)];
    const refM = /^(?:tranzakts\w*|tranzaks\w*|chek\w*|rrn|№)[:\s#]+([A-Za-z0-9._-]{3,80})$/i.exec(line);
    if (refM) reference = refM[1]!;
    const mM = /^(?:sotuvchi|do['ʻ]?kon|nazvanie|получатель|merchant|название)[:\s]+(.{2,80})$/i.exec(line);
    if (mM && !merchant) merchant = mM[1]!.trim();
    if (/(keshbek|кешбэк|cashback)/i.test(low) && am.length > 0) {
      cashbackMinor = minorOf(am[0]![1]!, am[0]![2]);
      continue;
    }
    if (/(komissiya|комиссия|fee)/i.test(low) && am.length > 0) {
      feeMinor = minorOf(am[0]![1]!, am[0]![2]);
      continue;
    }
    if (BALANCE.test(low) && am.length > 0) {
      balanceAfterMinor = minorOf(am[0]![1]!, am[0]![2]);
      continue;
    }
    if (am.length > 0 && amountMinor === null) {
      amountMinor = minorOf(am[0]![1]!, am[0]![2]);
      currency = currencyOf(am[0]![3]!);
    }
  }
  if (amountMinor === null || amountMinor < 1) return null;
  if (!merchant) {
    merchant =
      textLines.find((s) => /^[A-Z][A-Z0-9 .&'-]{2,79}$/.test(s) && (s.match(/[A-Z]/g)?.length ?? 0) >= 3 && !NOT_MERCHANT.test(s)) ?? null;
  }
  const card = CARD.exec(text);
  const date = DATE.exec(text);
  let occurredAt: string | null = null;
  if (date) {
    const year = date[3]!.length === 2 ? 2000 + Number(date[3]) : Number(date[3]);
    occurredAt = new Date(Date.UTC(year, Number(date[2]) - 1, Number(date[1]), Number(date[4]), Number(date[5])) - TASHKENT_OFFSET_MS).toISOString();
  }
  return {
    type: INCOME.test(text) ? 'income' : 'expense',
    amountMinor,
    currency,
    occurredAt,
    cardLast4: card ? (card[1] ?? card[2] ?? null) : null,
    merchant,
    balanceAfterMinor,
    cashbackMinor,
    feeMinor,
    reference,
    suggestedTransfer: P2P.test(text),
    directionAssumed: false,
  };
}

/** Builds a minimal synthetic PDF binary for unit/integration tests and mock dev mode. */
export function buildSyntheticPdf(lines: string[]): Uint8Array {
  const esc = (s: string) => s.replace(/\\/g, '\\\\').replace(/\(/g, '\\(').replace(/\)/g, '\\)');
  const st = `BT\n/F1 12 Tf\n${lines.map((l, i) => `1 0 0 1 40 ${750 - i * 20} Tm (${esc(l)}) Tj`).join('\n')}\nET\n`;
  const pdf = `%PDF-1.4\n1 0 obj << /Length ${st.length} >>\nstream\n${st}endstream\nendobj\n%%EOF\n`;
  return new TextEncoder().encode(pdf);
}

/** A stable uuid from the message (whitespace-insensitive), like the server's content-derived key. */
export function bankClientId(text: string): string {
  const normalized = text.replace(/\s+/g, ' ').trim().toLowerCase();
  let h1 = 0x811c9dc5;
  let h2 = 0x01000193;
  for (let i = 0; i < normalized.length; i++) {
    const c = normalized.charCodeAt(i);
    h1 = Math.imul(h1 ^ c, 16777619) >>> 0;
    h2 = Math.imul(h2 ^ c, 2246822519) >>> 0;
  }
  const hex = [h1, h2, h1 ^ h2, Math.imul(h1, 31) ^ h2]
    .map((n) => (n >>> 0).toString(16).padStart(8, '0'))
    .join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-5${hex.slice(13, 16)}-a${hex.slice(17, 20)}-${hex.slice(20, 32)}`;
}

export interface ParsedReceipt {
  receiptRef: string;
  amountMinor: null;
  occurredAt: string;
  url: string;
}

/**
 * The QR link on a fiscal receipt: `https://ofd.soliq.uz/check?t=<terminal>&r=<no>&c=<YYYYMMDDHHMMSS>&s=<fiscal sign>`
 * or `/epi?…` — only that exact host. It carries no amount (contract: `amountMinor` is null).
 */
export function parseReceiptLink(text: string): ParsedReceipt | null {
  let url: URL;
  try {
    url = new URL(text.trim());
  } catch {
    return null;
  }
  if (url.protocol !== 'https:' || url.hostname !== 'ofd.soliq.uz') return null;
  if (url.pathname !== '/check' && url.pathname !== '/epi') return null;
  const t = url.searchParams.get('t') ?? '';
  const r = url.searchParams.get('r') ?? '';
  const c = url.searchParams.get('c') ?? '';
  const s = url.searchParams.get('s') ?? '';
  if (!/^[A-Za-z0-9]{1,40}$/.test(t) || !/^\d{1,20}$/.test(r) || !/^\d{14}$/.test(c) || !/^\d{1,20}$/.test(s)) return null;
  const at = Date.UTC(Number(c.slice(0, 4)), Number(c.slice(4, 6)) - 1, Number(c.slice(6, 8)), Number(c.slice(8, 10)), Number(c.slice(10, 12)), Number(c.slice(12, 14))) - TASHKENT_OFFSET_MS;
  if (Number.isNaN(at)) return null;
  const epi = url.pathname === '/epi';
  return { receiptRef: `${t}:${r}:${c}:${s}${epi ? ':epi' : ''}`, amountMinor: null, occurredAt: new Date(at).toISOString(), url: receiptUrlOf(`${t}:${r}:${c}:${s}${epi ? ':epi' : ''}`)! };
}

/** The server builds the link back from receiptRef (Transaction.receiptUrl). */
export function receiptUrlOf(ref: string | null): string | null {
  const m = ref ? /^([A-Za-z0-9]{1,40}):(\d{1,20}):(\d{14}):(\d{1,20})(:epi)?$/.exec(ref) : null;
  if (!m) return null;
  return `https://ofd.soliq.uz/${m[5] ? 'epi' : 'check'}?t=${m[1]}&r=${m[2]}&c=${m[3]}&s=${m[4]}`;
}

type ReceiptItem = components['schemas']['ReceiptItem'];
type ReceiptContent = components['schemas']['ReceiptContent'];

/** Unit price as the server computes it: total ÷ quantity, half up. */
const unitPrice = (totalMinor: number, quantity: number) => (quantity > 0 ? Math.round(totalMinor / quantity) : 0);

/**
 * fetchReceipt's answer for a reference: a SYNTHETIC three-line receipt (a piece, a weighed line, a
 * discounted line) dated by the QR code. The `/epi` sample (3) stands for a receipt the tax system
 * gives no usable answer for (null → `502 receipt_fetch_failed`).
 */
export function receiptContentOf(ref: string): ReceiptContent | null {
  const link = receiptUrlOf(ref);
  const parsed = link ? parseReceiptLink(link) : null;
  if (!parsed || ref.endsWith(':epi')) return null;
  const lines: Omit<ReceiptItem, 'position' | 'unitPriceMinor'>[] = [
    { name: 'Non (namuna)', quantity: 2, unit: 'dona', totalMinor: 800_000, discountMinor: 0, vatMinor: 85_714, vatPercent: 12, productCode: '01905001001000000', barcode: '4780000000001' },
    { name: 'Pishloq 45% (namuna)', quantity: 0.29, unit: 'kg', totalMinor: 2_348_709, discountMinor: 1, vatMinor: null, vatPercent: null, productCode: null, barcode: null },
    { name: 'Sut 1 l (namuna)', quantity: 1, unit: null, totalMinor: 1_150_000, discountMinor: 100_000, vatMinor: null, vatPercent: null, productCode: null, barcode: null },
  ];
  const items = lines.map((l, i) => ({ ...l, position: i + 1, unitPriceMinor: unitPrice(l.totalMinor, l.quantity) }));
  const total = items.reduce((s, i) => s + i.totalMinor, 0);
  return { receiptRef: ref, totalMinor: total, currency: 'UZS', occurredAt: parsed.occurredAt, merchant: 'Namuna doʻkoni', vatMinor: 85_714, itemsTotalMinor: total, items };
}

/** createTransaction's receiptItems checked like the server (shape only); null when invalid. */
export function receiptItemsOf(value: unknown): ReceiptItem[] | null {
  if (!Array.isArray(value) || value.length > 500) return null;
  const out: ReceiptItem[] = [];
  for (const raw of value as Record<string, unknown>[]) {
    const keys = ['name', 'quantity', 'unit', 'totalMinor', 'discountMinor', 'vatMinor', 'vatPercent', 'productCode', 'barcode'];
    if (!raw || typeof raw !== 'object' || Object.keys(raw).some((k) => !keys.includes(k))) return null;
    const { name, quantity, totalMinor } = raw;
    if (typeof name !== 'string' || !name.trim() || name.length > 200) return null;
    if (typeof quantity !== 'number' || !(quantity > 0)) return null;
    if (typeof totalMinor !== 'number' || !Number.isInteger(totalMinor) || totalMinor < 0) return null;
    const opt = <T,>(v: unknown): T | null => (v === undefined ? null : (v as T));
    out.push({
      position: out.length + 1,
      name: name.trim(),
      quantity,
      unit: opt<string>(raw.unit),
      unitPriceMinor: unitPrice(totalMinor, quantity),
      totalMinor,
      discountMinor: typeof raw.discountMinor === 'number' ? raw.discountMinor : 0,
      vatMinor: opt<number>(raw.vatMinor),
      vatPercent: opt<number>(raw.vatPercent),
      productCode: opt<string>(raw.productCode),
      barcode: opt<string>(raw.barcode),
    });
  }
  return out;
}

/**
 * Receipt links for tests and dev, real in shape: 1 — the one already recorded in the seed; 2 — a
 * new one; 3 — an `/epi` (electronic) receipt.
 */
export function receiptSample(n: 1 | 2 | 3 = 2): string {
  return {
    1: 'https://ofd.soliq.uz/check?t=UZ170703100597&r=2421&c=20230104121801&s=514343190161',
    2: 'https://ofd.soliq.uz/check?t=UZ191211501019&r=11864&c=20261114121540&s=309186447523',
    3: 'https://ofd.soliq.uz/epi?t=EP000000000123&r=17&c=20261113090211&s=871300224518',
  }[n];
}
