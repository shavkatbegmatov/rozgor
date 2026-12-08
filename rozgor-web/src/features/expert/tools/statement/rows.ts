/**
 * "Bank koʻchirmasi", rows: the table's cells → statement rows of one account. Pure: the time zone
 * and "now" come in as parameters.
 *
 *   data       rows after the header. A row with neither a readable date nor a readable amount is not
 *              data (a title, a page footer, a wrapped description): it is skipped and counted. So is
 *              a row naming a total or an opening / closing balance ("Итого", "Jami", "Остаток на
 *              начало") that lacks a date or an amount.
 *   errors     a data row with a date but a bad amount (or the reverse), both out and in filled, a
 *              zero amount, a currency other than the account's, an unreadable balance, time or type
 *              is an error row: shown, fixable, and taking no part in anything until it is fixed.
 *   amounts    BigInt minor units in the account's currency, never a float. `delta` is the row's
 *              signed effect on the account (negative: money out). From out / in columns (a zero in
 *              one of them counts as empty); from a type column's direction word; else from the sign
 *              of the amount by the chosen convention (SignMode, as in "Jadvaldan joylash"). A row the
 *              user flipped ("Yoʻnalishni almashtirish") has the opposite effect.
 *   direction  a type column decides the direction of every row it is read for, its amount taken
 *              unsigned. The word: a direction the user chose for it (`typeWords`, by `typeKey`: one
 *              choice per word, not one retype per row) wins; else `directionOf` — single words
 *              ("Дебет", "kirim", "+"), type words, then operation phrases by stem, the first word
 *              that says a direction deciding ("Покупка/Платеж (P2P отправка)" → out, "Пополнение
 *              счета" → in); a reversal word first ("Возврат покупки", "Отмена пополнения") turns the
 *              next direction word round, and alone means money in. A phrase saying none ("Перевод")
 *              is a `type` error. An empty type cell is a word too (key ''): its chosen direction, else
 *              out when the amount is written negative, else a `missing` error — it never falls to the
 *              sign convention silently (the convention is not even shown with a type column).
 *   vocabulary the type column's words over the data rows not left out, with their counts, the
 *              direction in use and what the word itself says, most frequent first (ties: the file's
 *              order), at most TYPE_WORDS_MAX of them (`typeWordsMore`: the distinct values beyond).
 *   dates      the existing cell parsers; slashed dates ask once for their order; a date more than
 *              24 h ahead of now is an error. Times are in the household's zone. A date column whose
 *              times are all midnight has no times.
 *   order      bank order is ascending: a file is newest-first when its dates mostly step down (when
 *              the dates cannot tell, when the balance chain holds better read bottom-up); then it is
 *              read bottom-up. Each row keeps its source index for display.
 *   moments    deterministic, in bank order. With times: that time, and rows sharing one minute get
 *              :00, :01, :02 … seconds (seconds written in the file are kept as written). Without
 *              times: 12:00:00, 12:00:01 … on the row's day. Every dated row takes its second (an
 *              excluded or erroneous one too), so leaving a row out never moves the others.
 */
import { zonedToUtc, parseDayKey } from '../../../../lib/dates';
import { currencyInfo } from '../../../../lib/money';
import { MAX_AMOUNT, MAX_NOTE } from '../../model/rules';
import { normName, parseAmountText, parseCurrencyCell, parseDateCell, parseTimeCell, parseTypeCell, secondsOfCell, slashOrder, toMinor, type DayOrder } from '../paste/cells';
import type { SignMode } from '../paste/importRows';
import { heldLinks } from './chain';
import { stemMatches, type Mapping, type StatementField } from './layout';

export const FUTURE_SLACK_MS = 24 * 3600_000;

/** Type words listed for a choice at most; the rest are fixed row by row. */
export const TYPE_WORDS_MAX = 24;

export type RowError = 'missing' | 'invalid' | 'ambiguous' | 'order' | 'future' | 'zero' | 'both' | 'too_large' | 'too_precise' | 'currency' | 'type';

export type RowEdits = Partial<Record<StatementField, string>>;

/** A direction the user chose for a type word. */
export type WordDirection = 'out' | 'in';

export interface ParseSettings {
  headerRow: number | null;
  mapping: Mapping;
  /** How to read slashed dates when the column itself does not tell. */
  dayOrder: DayOrder | null;
  sign: SignMode;
  /** Cells retyped by the user, by source row. */
  edits: ReadonlyMap<number, RowEdits>;
  excluded: ReadonlySet<number>;
  flipped: ReadonlySet<number>;
  /** Directions chosen for the type column's words, by `typeKey` ('' for an empty cell). */
  typeWords: ReadonlyMap<string, WordDirection>;
}

export interface ParseContext {
  currency: string;
  timezone: string;
  now: Date;
}

export interface StatementRow {
  /** Index of the row in the sheet (0-based; shown as +1). */
  source: number;
  /** The text of each mapped field as used (retyped text included; notes joined). */
  text: RowEdits;
  day: string | null;
  /** "HH:MM" as written (null: none). */
  time: string | null;
  /** The row's moment (ms), synthetic seconds included. */
  at: number | null;
  delta: bigint | null;
  balance: bigint | null;
  note: string;
  errors: Partial<Record<StatementField, RowError>>;
  excluded: boolean;
  flipped: boolean;
}

/** A row that takes part: no error, not left out. */
export type LiveRow = StatementRow & { day: string; at: number; delta: bigint };

export function isLive(row: StatementRow): row is LiveRow {
  return !row.excluded && row.day !== null && row.at !== null && row.delta !== null && Object.keys(row.errors).length === 0;
}

/** One value of the type column, as the vocabulary lists it. */
export interface TypeWord {
  /** `typeKey` of the cell ('' for an empty one). */
  key: string;
  /** The cell as first written (trimmed). */
  text: string;
  /** Data rows, not left out, that carry it. */
  count: number;
  /** The direction its rows take (null: they wait for a choice). */
  direction: -1 | 1 | null;
  /** What the word itself says (`directionOf`; null for an empty cell). */
  guess: -1 | 1 | null;
}

export interface ParsedStatement {
  /** Data rows (good and erroneous), in bank order. */
  rows: StatementRow[];
  /** Source indices of the rows that are not data. */
  notData: number[];
  order: 'asc' | 'desc';
  /** What told the order (none: nothing did; the file's own order is taken). */
  orderBy: 'dates' | 'chain' | 'none';
  /** Moments come from written times. */
  timed: boolean;
  needsDayOrder: boolean;
  dayOrderConflict: boolean;
  /** A single amount column without a type column: the sign convention matters. */
  signMatters: boolean;
  /** The type column's words, when it decides directions (empty otherwise); at most TYPE_WORDS_MAX. */
  typeWords: TypeWord[];
  /** Distinct type column values beyond the listed ones. */
  typeWordsMore: number;
  live: number;
  failing: number;
  excluded: number;
}

/** Words of a row that totals or states a balance rather than being an operation. */
const TOTAL_WORDS = /(^|[\s·:])(итого|всего|jami|total|totals|оборот\p{L}*|сальдо|остаток на|входящ\p{L}*|исходящ\p{L}*|opening balance|closing balance|boshlang'ich qoldiq|yakuniy qoldiq|davr boshi|davr oxiri)(?=$|[\s·:])/u;

/** ISO 4217 numeric codes banks write in a currency column. */
const NUMERIC_CURRENCY: Record<string, string> = { '860': 'UZS', '840': 'USD', '978': 'EUR', '643': 'RUB', '398': 'KZT' };

export function readCurrency(text: string): string | null {
  return parseCurrencyCell(text) ?? NUMERIC_CURRENCY[text.trim()] ?? null;
}

const OUT_WORDS = ['дебет', 'debet', 'chiqim', 'chiqish', 'out', '-', '−'];
const IN_WORDS = ['кредит', 'kredit', 'kirim', 'in', '+'];

type Way = 'out' | 'in' | 'reversal';

/**
 * Words of an operation phrase that say its direction, by stem (`*`: any ending): uz (Latin and
 * Cyrillic), ru, en. A reversal word says "the opposite of what follows".
 */
const PHRASE_STEMS: readonly (readonly [Way, readonly string[]])[] = [
  [
    'out',
    [
      'покупк*', 'оплат*', 'платеж*', 'списан*', 'снят*', 'расход*', 'отправ*', 'выдач*', 'комисс*', 'дебет*', 'погашен*', 'xarid*', "to'lov*", 'chiqim*',
      'yechi*', 'xarajat*', 'харид*', 'тўлов*', 'чиқим*', 'ечи*', 'харажат*', 'purchase*', 'payment*', 'withdraw*', 'debit*', 'fee', 'fees',
    ],
  ],
  [
    'in',
    [
      'пополнен*', 'зачислен*', 'поступлен*', 'приход*', 'кредит*', 'доход*', 'кэшбэк*', 'кешбэк*', 'kirim*', "to'ldir*", 'tushum*', 'daromad*', 'keshbek*',
      'кирим*', 'тўлдир*', 'тушум*', 'даромад*', 'кешбек*', 'cashback*', 'deposit*', 'credit*', 'income*',
    ],
  ],
  ['reversal', ['возврат*', 'отмен*', 'реверс*', 'сторн*', 'qaytar*', 'bekor', 'қайтар*', 'бекор', 'refund*', 'reversal*', 'reverse*', 'cancel*']],
];

function wayOf(word: string): Way | null {
  for (const [way, stems] of PHRASE_STEMS) if (stems.some((s) => stemMatches(word, s))) return way;
  return null;
}

/**
 * An operation phrase's direction (`normName`d): its words in order, brackets read as plain words;
 * the first that says a direction decides. A reversal first takes the opposite of the next direction
 * word ("возврат покупки" → in) and alone means money in. Null: no word says one ("перевод").
 */
function phraseDirection(s: string): -1 | 1 | null {
  let reversed = false;
  for (const word of s.replace(/ё/g, 'е').match(/[\p{L}\p{N}']+/gu) ?? []) {
    const way = wayOf(word);
    if (way === 'reversal') reversed = true;
    // Money out: an out word as it stands, or an in word turned round by a reversal.
    else if (way !== null) return (way === 'out') !== reversed ? -1 : 1;
  }
  return reversed ? 1 : null;
}

/** A type cell's direction: −1 money out, +1 money in, null unreadable (a transfer says neither). */
export function directionOf(text: string): -1 | 1 | null {
  const s = normName(text);
  if (OUT_WORDS.includes(s)) return -1;
  if (IN_WORDS.includes(s)) return 1;
  const type = parseTypeCell(text);
  if (type === 'expense') return -1;
  if (type === 'income') return 1;
  return phraseDirection(s);
}

/** The key a type cell's direction is chosen by: the cell as used, compared as names ('' when empty). */
export const typeKey = (text: string): string => normName(text);

/**
 * A row whose one problem is its type word's direction, the word listed in the vocabulary (`listed`:
 * the listed keys): a single choice there fixes it, so it is not one of the rows fixed one by one.
 */
export function waitsForWord(row: StatementRow, listed: ReadonlySet<string>): boolean {
  if (row.excluded || row.errors.type === undefined || Object.keys(row.errors).length !== 1) return false;
  return listed.has(typeKey(row.text.type ?? ''));
}

type Read = { ok: true; minor: bigint } | { ok: false; error: RowError };

function readMoney(text: string, currency: string): Read {
  const a = parseAmountText(text);
  if (!a.ok) return { ok: false, error: a.error };
  if (a.currency && a.currency !== currency) return { ok: false, error: 'currency' };
  const m = toMinor(a, currencyInfo(currency).exponent);
  return m.ok ? { ok: true, minor: m.minor } : { ok: false, error: m.error };
}

const abs = (n: bigint) => (n < 0n ? -n : n);

/** Notes are joined and kept within what a transaction takes. */
function clipNote(note: string): string {
  return note.length > MAX_NOTE ? `${note.slice(0, MAX_NOTE - 1)}…` : note;
}

/** A row's type word as read: its key, the cell, and the direction the row takes from it. */
interface RowWord {
  key: string;
  text: string;
  direction: -1 | 1 | null;
}

interface Draft extends StatementRow {
  seconds: number | null;
  /** Null: the type column does not decide this row's direction. */
  word: RowWord | null;
}

/**
 * The direction a type cell gives a row: the user's choice for its word, else what the word says; an
 * empty cell (no choice) only by an amount written negative (`negative`: null when unreadable).
 */
function wordOf(typeText: string, negative: boolean | null, chosen: ReadonlyMap<string, WordDirection>): RowWord {
  const key = typeKey(typeText);
  const choice = chosen.get(key);
  const direction = choice !== undefined ? (choice === 'out' ? -1 : 1) : key !== '' ? directionOf(typeText) : negative ? -1 : null;
  return { key, text: typeText, direction };
}

/** The type column's words over the rows not left out (source order), most frequent first. */
function vocabulary(drafts: readonly Draft[]): { words: TypeWord[]; more: number } {
  const byKey = new Map<string, { word: TypeWord; directions: Set<-1 | 1 | null> }>();
  for (const r of drafts) {
    if (r.excluded || r.word === null) continue;
    const seen = byKey.get(r.word.key);
    if (seen) {
      seen.word.count++;
      seen.directions.add(r.word.direction);
    } else {
      const guess = r.word.key === '' ? null : directionOf(r.word.text);
      byKey.set(r.word.key, { word: { key: r.word.key, text: r.word.text, count: 1, direction: null, guess }, directions: new Set([r.word.direction]) });
    }
  }
  // A word's rows all take one direction, or (an empty cell read by some amounts' minus) they wait.
  const all = [...byKey.values()].map(({ word, directions }) => ({ ...word, direction: directions.size === 1 ? ([...directions][0] ?? null) : null }));
  // Array.prototype.sort is stable: equal counts keep the file's order.
  all.sort((a, b) => b.count - a.count);
  return { words: all.slice(0, TYPE_WORDS_MAX), more: Math.max(0, all.length - TYPE_WORDS_MAX) };
}

export function parseStatement(table: readonly (readonly string[])[], settings: ParseSettings, ctx: ParseContext): ParsedStatement {
  const start = settings.headerRow === null ? 0 : settings.headerRow + 1;
  const columnOf = new Map<StatementField, number>();
  const noteCols: number[] = [];
  settings.mapping.forEach((f, col) => {
    if (f === 'note') noteCols.push(col);
    else if (f !== null && !columnOf.has(f)) columnOf.set(f, col);
  });
  const has = (f: StatementField) => columnOf.has(f);
  const cell = (source: number, field: Exclude<StatementField, 'note'>): string => {
    const edit = settings.edits.get(source)?.[field];
    if (edit !== undefined) return edit;
    const col = columnOf.get(field);
    return col === undefined ? '' : (table[source]?.[col] ?? '');
  };
  const noteOf = (source: number): string => {
    const edit = settings.edits.get(source)?.note;
    if (edit !== undefined) return edit.trim();
    return noteCols
      .map((c) => (table[source]?.[c] ?? '').trim())
      .filter(Boolean)
      .join(' · ');
  };

  const sources: number[] = [];
  for (let i = start; i < table.length; i++) sources.push(i);
  const evidence = has('date') ? slashOrder(sources.map((s) => cell(s, 'date'))) : { order: null, ambiguous: false, conflict: false };
  const order: DayOrder | null = evidence.order ?? settings.dayOrder;
  // Times from a date column count only when some of them are not midnight.
  const dateTimes =
    !has('time') &&
    sources.some((s) => {
      const d = parseDateCell(cell(s, 'date'), order);
      return d.ok && d.time !== null && (d.time !== '00:00' || (secondsOfCell(cell(s, 'date')) ?? 0) !== 0);
    });
  const timed = has('time') || dateTimes;
  const useOutIn = has('out') || has('in');
  const signMatters = !useOutIn && has('amount') && !has('type');

  const drafts: Draft[] = [];
  const notData: number[] = [];
  for (const source of sources) {
    const errors: Partial<Record<StatementField, RowError>> = {};
    const text: RowEdits = {};
    for (const f of ['date', 'time', 'amount', 'out', 'in', 'balance', 'currency', 'type'] as const) if (has(f) || settings.edits.get(source)?.[f] !== undefined) text[f] = cell(source, f);
    const note = noteOf(source);
    if (noteCols.length > 0 || settings.edits.get(source)?.note !== undefined) text.note = note;

    // When.
    const dateText = cell(source, 'date').trim();
    let day: string | null = null;
    let time: string | null = null;
    let seconds: number | null = null;
    let dateReadable = false;
    if (!dateText) errors.date = 'missing';
    else {
      const d = parseDateCell(dateText, evidence.conflict ? null : order);
      if (d.ok) {
        dateReadable = true;
        day = d.day;
        if (dateTimes) {
          time = d.time;
          const s = secondsOfCell(dateText);
          seconds = s === null || Number.isNaN(s) ? null : s;
        }
      } else {
        dateReadable = d.error === 'ambiguous';
        errors.date = evidence.conflict ? 'order' : d.error;
      }
    }
    if (has('time')) {
      const tText = cell(source, 'time').trim();
      const tm = tText ? parseTimeCell(tText) : null;
      const s = tText ? secondsOfCell(tText) : null;
      if (!tText) errors.time = 'missing';
      else if (!tm || Number.isNaN(s)) errors.time = 'invalid';
      else {
        time = tm;
        seconds = s;
      }
    }

    // How much, and which way.
    let delta: bigint | null = null;
    let amountReadable = false;
    let word: RowWord | null = null;
    const outText = cell(source, 'out').trim();
    const inText = cell(source, 'in').trim();
    if (useOutIn && (outText || inText || !has('amount'))) {
      const o = outText ? readMoney(outText, ctx.currency) : null;
      const i = inText ? readMoney(inText, ctx.currency) : null;
      amountReadable = !!(o?.ok || i?.ok);
      if (o && !o.ok) errors.out = o.error;
      if (i && !i.ok) errors.in = i.error;
      if (!o && !i) errors.amount = 'missing';
      else if (!errors.out && !errors.in) {
        const ov = o?.ok ? o.minor : 0n;
        const iv = i?.ok ? i.minor : 0n;
        if (ov !== 0n && iv !== 0n) errors.out = 'both';
        else if (ov !== 0n) delta = -abs(ov);
        else if (iv !== 0n) delta = abs(iv);
        else errors.amount = 'zero';
      }
    } else {
      const aText = cell(source, 'amount').trim();
      const a = aText ? readMoney(aText, ctx.currency) : null;
      // The type column decides the direction (its word is counted even when the amount is wrong).
      if (has('type')) word = wordOf(cell(source, 'type').trim(), a?.ok ? a.minor < 0n : null, settings.typeWords);
      if (!a) errors.amount = 'missing';
      else {
        amountReadable = a.ok || a.error === 'ambiguous' || a.error === 'too_precise';
        if (!a.ok) errors.amount = a.error;
        else if (a.minor === 0n) errors.amount = 'zero';
        else if (word) {
          if (word.direction === null) errors.type = word.key === '' ? 'missing' : 'type';
          else delta = word.direction < 0 ? -abs(a.minor) : abs(a.minor);
        } else {
          switch (settings.sign) {
            case 'negativeExpense':
              delta = a.minor;
              break;
            case 'positiveExpense':
              delta = -a.minor;
              break;
            case 'allExpense':
              delta = -abs(a.minor);
              break;
            case 'allIncome':
              delta = abs(a.minor);
              break;
          }
        }
      }
    }
    if (delta !== null && abs(delta) > BigInt(MAX_AMOUNT)) {
      errors.amount = 'too_large';
      delta = null;
    }
    const flipped = settings.flipped.has(source);
    if (delta !== null && flipped) delta = -delta;

    // Not data: neither a date nor an amount; or a total without one of them.
    const rowText = (table[source] ?? []).map((c) => normName(c)).join(' · ');
    if ((!dateReadable && !amountReadable) || (TOTAL_WORDS.test(rowText) && (!dateReadable || !amountReadable))) {
      notData.push(source);
      continue;
    }

    // The rest of the cells.
    let balance: bigint | null = null;
    const bText = cell(source, 'balance').trim();
    if (bText) {
      const b = readMoney(bText, ctx.currency);
      if (b.ok) balance = b.minor;
      else errors.balance = b.error;
    }
    const cText = cell(source, 'currency').trim();
    if (cText) {
      const code = readCurrency(cText);
      if (code === null) errors.currency = 'invalid';
      else if (code !== ctx.currency) errors.currency = 'currency';
    }
    if (delta === null && !errors.amount && !errors.out && !errors.in && !errors.type) errors.amount = 'invalid';

    drafts.push({
      source,
      text,
      day,
      time,
      seconds,
      at: null,
      delta,
      balance,
      note: clipNote(note),
      errors,
      excluded: settings.excluded.has(source),
      flipped,
      word,
    });
  }
  const vocab = vocabulary(drafts);

  // Which way the file runs.
  const keyOf = (r: Draft) => (r.day === null ? null : `${r.day} ${r.time ?? ''} ${String(r.seconds ?? '').padStart(2, '0')}`);
  let up = 0;
  let down = 0;
  let prev: string | null = null;
  for (const r of drafts) {
    const k = keyOf(r);
    if (k === null) continue;
    if (prev !== null && k > prev) up++;
    else if (prev !== null && k < prev) down++;
    prev = k;
  }
  let fileOrder: 'asc' | 'desc' = 'asc';
  let orderBy: ParsedStatement['orderBy'] = 'none';
  if (up !== down) {
    fileOrder = up > down ? 'asc' : 'desc';
    orderBy = 'dates';
  } else {
    const chainRows = drafts.filter((r) => !r.excluded && r.delta !== null && Object.keys(r.errors).length === 0).map((r) => ({ delta: r.delta!, balance: r.balance }));
    const asc = heldLinks(chainRows);
    const desc = heldLinks([...chainRows].reverse());
    if (asc !== desc) {
      fileOrder = desc > asc ? 'desc' : 'asc';
      orderBy = 'chain';
    }
  }
  const bank = fileOrder === 'asc' ? drafts : [...drafts].reverse();

  // Moments, in bank order.
  const nextSecond = new Map<string, number>();
  const limit = ctx.now.getTime() + FUTURE_SLACK_MS;
  for (const r of bank) {
    if (r.day === null || r.errors.date === 'ambiguous' || r.errors.date === 'order') continue;
    const hm = timed && r.time ? r.time : '12:00';
    const key = `${r.day} ${hm}`;
    let s: number;
    if (r.seconds !== null && timed) {
      s = r.seconds;
      nextSecond.set(key, Math.max(nextSecond.get(key) ?? 0, s + 1));
    } else {
      s = nextSecond.get(key) ?? 0;
      nextSecond.set(key, s + 1);
    }
    const p = parseDayKey(r.day)!;
    r.at = zonedToUtc(p.year, p.month, p.day, Number(hm.slice(0, 2)), Number(hm.slice(3, 5)), ctx.timezone).getTime() + s * 1000;
    if (r.at > limit) r.errors.date = 'future';
  }

  const rows: StatementRow[] = bank.map(({ seconds: _seconds, word: _word, ...row }) => row);
  const live = rows.filter(isLive).length;
  const excluded = rows.filter((r) => r.excluded).length;
  const failing = rows.filter((r) => !r.excluded && !isLive(r)).length;
  return {
    rows,
    notData,
    order: fileOrder,
    orderBy,
    timed,
    needsDayOrder: evidence.ambiguous && !settings.dayOrder && !evidence.order,
    dayOrderConflict: evidence.conflict,
    signMatters,
    typeWords: vocab.words,
    typeWordsMore: vocab.more,
    live,
    failing,
    excluded,
  };
}
