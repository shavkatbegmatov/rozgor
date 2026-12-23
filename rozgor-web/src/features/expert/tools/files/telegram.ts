/**
 * A Telegram Desktop chat export (result.json, "Machine-readable JSON") of a bank's bot → tables of
 * card operations, one per card, in the canonical columns of "Bank koʻchirmasi". Pure.
 *
 *   shape     The HUMO Card bot's message, a marker before each field (real shape, 2026-12-06):
 *               💸 title / ➖ or ➕ amount and currency / 📍 merchant / 💳 card, its last four digits /
 *               🕓 time and date (any clock face) / 💰 balance after the operation.
 *             A field runs from its marker to the end of the line or the next marker, so the fields may
 *             share lines and come in any order. 💵 is read as the balance too, but only beside an
 *             amount: alone with a card it is the bot's balance list.
 *   operation a message with exactly one ➖ / ➕ amount. What cannot be read of it stays as written in
 *             its cell, so the table's own reader shows the row as an error — never a silent guess.
 *   unread    a message that names money and a card but not in this shape: kept in one line and shown,
 *             as rows may be missing because of it.
 *   other     everything else (menus, balance lists, codes, adverts, declined payments, the user's own
 *             commands): counted; its text is not kept.
 *   order     by the operation's own time, messages of one minute as they came. A row without a
 *             readable time stays where it came.
 *   cells     amounts as plain decimal strings ("-1426851.28"), dates "YYYY-MM-DD", times "HH:MM" or
 *             "HH:MM:SS", as the message states them: the bank writes local time.
 */
import type { Table } from './table';
import type { TableSheet } from './readTable';

/** The columns, named as in a hand-made CSV (layout.ts reads them by these words). */
export const CHAT_HEADER: readonly string[] = ['sana', 'vaqt', 'summa', 'valyuta', 'qoldiq', 'izoh'];

/** What the chat a sheet comes from held besides its rows. */
export interface ChatInfo {
  /** The sheet's card, last four digits (null: the messages name none). */
  card: string | null;
  /** Messages of the whole chat that name money and a card but could not be read: "date time · text". */
  unread: readonly string[];
  /** Messages of the whole chat that are no operations. */
  other: number;
}

export type ChatResult = { ok: true; sheets: TableSheet[] } | { ok: false; error: 'not_chat' | 'chat_empty' };

type Field = 'out' | 'in' | 'merchant' | 'card' | 'time' | 'balance' | 'cash';
const MARKERS = /➖|➕|📍|💳|💰|💵|[\u{1F550}-\u{1F567}]/gu;
const FIELD_OF: Record<string, Field> = { '➖': 'out', '➕': 'in', '📍': 'merchant', '💳': 'card', '💰': 'balance', '💵': 'cash' };

const NUMBER = String.raw`\d(?:[\d.,' ]*\d)?`;
const AMOUNT = new RegExp(String.raw`^([-−]?)\s*(${NUMBER})\s*(\p{L}{2,}|[$€₽])?`, 'u');
/** Money and a masked card anywhere: an operation in a shape not known here. */
const MONEY = new RegExp(String.raw`${NUMBER}\s*(?:uzs|usd|eur|rub|so'm|sum|сум|сўм)(?!\p{L})`, 'iu');
const MASKED_CARD = /[*•●]\s?\d{4}(?!\d)/u;
const DATE = /(?<!\d)(\d{1,2})[./-](\d{1,2})[./-](\d{4}|\d{2})(?!\d)/;
const TIME = /(?<!\d)(\d{1,2}):(\d{2})(?::(\d{2}))?(?!\d)/;
/** The message says no money moved. */
const DECLINED = /otklon|отклон|неуспеш|отказано|недостаточно|muvaffaqiyatsiz|rad etil|amalga oshmadi|yetarli emas|declined|rejected|failed|failure|insufficient|unsuccessful/iu;

interface Operation {
  card: string | null;
  cells: string[];
  /** Sorts as text ("" when the message states no readable time). */
  when: string;
}

/** Variation selectors dropped, every space a plain one, every apostrophe one. */
function clean(text: string): string {
  return text
    .replace(/[\u{FE00}-\u{FE0F}\u{200B}-\u{200D}\u{2060}]/gu, '')
    .replace(/\r\n?/g, '\n')
    .replace(/[^\S\n]+/g, ' ')
    .replace(/[ʻʼ‘’`´]/g, "'");
}

/** "1.426.851,28", "1 426 851.28", "301'150.01", "500" → "1426851.28", "1426851.28", "301150.01", "500". */
export function plainNumber(text: string): string {
  const s = text.replace(/[' ]/g, '');
  // One or two digits after the last separator are the fraction; every other separator groups.
  const m = /^(.*?)(?:[.,](\d{1,2}))?$/.exec(s)!;
  const int = m[1]!.replace(/[.,]/g, '');
  return m[2] === undefined ? int : `${int}.${m[2]}`;
}

function readAmount(text: string): { negative: boolean; value: string; currency: string } | null {
  const m = AMOUNT.exec(text);
  return m ? { negative: m[1] !== '', value: plainNumber(m[2]!), currency: (m[3] ?? '').toUpperCase() } : null;
}

const pad = (s: string) => s.padStart(2, '0');

function readWhen(text: string): { day: string; time: string } {
  const d = DATE.exec(text);
  const t = TIME.exec(text);
  return {
    day: d ? `${d[3]!.length === 2 ? `20${d[3]}` : d[3]}-${pad(d[2]!)}-${pad(d[1]!)}` : '',
    time: t ? `${pad(t[1]!)}:${t[2]}${t[3] ? `:${t[3]}` : ''}` : '',
  };
}

/** The operation a message tells of; 'unread' or 'other' when it tells of none that can be read. */
export function readChatMessage(raw: string): Operation | 'unread' | 'other' {
  const text = clean(raw);
  const fields: Partial<Record<Field, string>> = {};
  let amounts = 0;
  const marks = [...text.matchAll(MARKERS)];
  marks.forEach((m, i) => {
    const start = m.index + m[0].length;
    const line = text.indexOf('\n', start);
    const end = Math.min(marks[i + 1]?.index ?? text.length, line < 0 ? text.length : line);
    const field = FIELD_OF[m[0]] ?? 'time';
    const value = text.slice(start, end).trim();
    if (field === 'out' || field === 'in') {
      if (!/^\d/.test(value)) return; // a sign used as a bullet
      amounts++;
    }
    fields[field] ??= value;
  });
  if (DECLINED.test(text)) return 'other';
  if (amounts !== 1) {
    const list = amounts === 0 && (fields.cash !== undefined || fields.balance !== undefined);
    return !list && MONEY.test(text) && MASKED_CARD.test(text) ? 'unread' : 'other';
  }

  const out = fields.out !== undefined && /^\d/.test(fields.out);
  const amount = readAmount(out ? fields.out! : fields.in!)!;
  const balanceText = fields.balance ?? fields.cash ?? '';
  const balance = readAmount(balanceText);
  const { day, time } = readWhen(fields.time ?? text);
  const title = (text.split('\n').find((l) => /\p{L}/u.test(l)) ?? '').replace(MARKERS, '\n').split('\n')[0]!;
  const note = fields.merchant || title.replace(/^[^\p{L}\p{N}]+/u, '').trim();
  // A balance in another currency than the operation's says nothing about this row's arithmetic.
  const otherCurrency = balance !== null && balance.currency !== '' && amount.currency !== '' && balance.currency !== amount.currency;
  return {
    card: /(\d{4})\D*$/.exec(fields.card ?? '')?.[1] ?? null,
    cells: [
      day,
      time,
      `${out ? '-' : ''}${amount.value}`,
      amount.currency,
      otherCurrency ? '' : balance ? `${balance.negative ? '-' : ''}${balance.value}` : balanceText,
      note,
    ],
    when: day && `${day} ${time}`,
  };
}

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v);

/** A message's text: a string, or pieces of it — strings and { type, text } objects (links, emoji …). */
function textOf(value: unknown): string {
  if (typeof value === 'string') return value;
  if (!Array.isArray(value)) return '';
  return value.map((p: unknown) => (typeof p === 'string' ? p : isObject(p) && typeof p.text === 'string' ? p.text : '')).join('');
}

/** An unread message for the eye: when it came (as the export says) and its text in one line. */
function oneLine(date: unknown, text: string): string {
  const when = typeof date === 'string' ? date.slice(0, 16).replace('T', ' ') : '';
  return [when, clean(text).replace(/\s+/g, ' ').trim().slice(0, 300)].filter(Boolean).join(' · ');
}

/** The parsed JSON of an export → one sheet per card, the card with the most operations first. */
export function readChatExport(json: unknown, table: (rows: readonly (readonly string[])[]) => Table): ChatResult {
  if (!isObject(json) || !Array.isArray(json.messages)) return { ok: false, error: 'not_chat' };
  const byCard = new Map<string | null, { op: Operation; key: string }[]>();
  const unread: string[] = [];
  let other = 0;
  for (const message of json.messages as unknown[]) {
    if (!isObject(message) || (message.type !== undefined && message.type !== 'message')) continue; // a service line
    const text = textOf(message.text);
    const op = readChatMessage(text);
    if (op === 'unread') unread.push(oneLine(message.date, text));
    else if (op === 'other') other++;
    else {
      const rows = byCard.get(op.card) ?? [];
      rows.push({ op, key: op.when || (rows.at(-1)?.key ?? '') });
      byCard.set(op.card, rows);
    }
  }
  if (byCard.size === 0) return { ok: false, error: 'chat_empty' };
  // Sorting is stable: equal keys keep the chat's order.
  const compare = (a: string, b: string) => (a < b ? -1 : a > b ? 1 : 0);
  const sheets = [...byCard]
    .sort(([, a], [, b]) => b.length - a.length)
    .map(([card, rows]) => ({
      name: card === null ? '' : `*${card}`,
      ...table([CHAT_HEADER, ...rows.sort((a, b) => compare(a.key, b.key)).map((r) => r.op.cells)]),
      chat: { card, unread, other },
    }));
  return { ok: true, sheets };
}
