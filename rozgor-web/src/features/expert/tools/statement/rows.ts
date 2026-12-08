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
import type { Mapping, StatementField } from './layout';

export const FUTURE_SLACK_MS = 24 * 3600_000;

export type RowError = 'missing' | 'invalid' | 'ambiguous' | 'order' | 'future' | 'zero' | 'both' | 'too_large' | 'too_precise' | 'currency' | 'type';

export type RowEdits = Partial<Record<StatementField, string>>;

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

/** A type cell's direction: −1 money out, +1 money in, null unreadable (a transfer says neither). */
export function directionOf(text: string): -1 | 1 | null {
  const s = normName(text);
  if (OUT_WORDS.includes(s)) return -1;
  if (IN_WORDS.includes(s)) return 1;
  const type = parseTypeCell(text);
  return type === 'expense' ? -1 : type === 'income' ? 1 : null;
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

interface Draft extends StatementRow {
  seconds: number | null;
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
      if (!aText) errors.amount = 'missing';
      else {
        const a = readMoney(aText, ctx.currency);
        amountReadable = a.ok || a.error === 'ambiguous' || a.error === 'too_precise';
        if (!a.ok) errors.amount = a.error;
        else if (a.minor === 0n) errors.amount = 'zero';
        else {
          const typeText = cell(source, 'type').trim();
          if (has('type') && typeText) {
            const dir = directionOf(typeText);
            if (dir === null) errors.type = 'type';
            else delta = dir < 0 ? -abs(a.minor) : abs(a.minor);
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
    });
  }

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

  const rows: StatementRow[] = bank.map(({ seconds: _seconds, ...row }) => row);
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
    live,
    failing,
    excluded,
  };
}
