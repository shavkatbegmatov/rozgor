/**
 * "Bank koʻchirmasi", columns: which row is the header and what each column means. Pure.
 *
 *   fields    date, time, amount (signed), out (money leaving), in (money arriving), balance (after
 *             the row), note (several columns may be notes; they are joined), currency, type (a word
 *             telling the direction). A column means one field or nothing.
 *   header    bank exports start with title lines, so the header is looked for in the first
 *             HEADER_SCAN rows: the row whose cells name the most distinct fields (at least two, one
 *             of them a date or an amount), cells that read as dates or amounts counting against it.
 *             Ties go to the earlier row. No such row: the table has no header.
 *   words     a header cell is cut into words (lower case, one apostrophe, brackets dropped) and
 *             read by its first word that names a field, uz (Latin and Cyrillic), ru and en, by stem
 *             ("Сумма операции (UZS)" → amount, "Дата и время операции" → date, "Остаток после
 *             операции" → balance). Two refinements: an amount word followed by a direction or balance
 *             word is that ("Сумма списания" → out), and a date beside a time is the date. A first
 *             word naming a code, a status, a number or a card ("Код операции", "Номер карты") makes
 *             the column nothing (`skip`: left out on purpose, unlike a header naming nothing).
 *   weak      words naming an operation as such ("Операция", "Operatsiya", "Transaction") name the
 *             note only when no other word of the cell names a field: Uzbek puts the head word last
 *             ("Operatsiya sanasi" → date, "Operatsiya turi" → type), Russian and English first
 *             ("Дата операции", "Transaction date" → date), so the field word decides wherever it is.
 *   content   below a chosen header row the cells refine what the header said (a sample of the first
 *             CONTENT_SAMPLE non-empty cells of a column): with no date column named, a column named
 *             a time whose cells mostly read as dates ("01.11.2026 01:14:34") is the date — rows.ts
 *             takes its times from it, seconds included; with no note column named, the first column
 *             whose header is written but names nothing (not one left out by its header) and whose
 *             cells mostly hold letters is the note.
 *   guess     without a header, columns are guessed from their cells: a date column, a time column, a
 *             currency column, a type column; among the numeric ones two that are rarely both filled
 *             are out and in, and a column that forms a running chain with the amounts is the balance
 *             (which assignment of out and in makes the chain hold decides between them; else the
 *             left one is out). The first text column is the note.
 * The user can change the header row and every column afterwards; a header row chosen by hand is read
 * the same way (`mappingFor`).
 */
import { normName, parseAmountText, parseCurrencyCell, parseDateCell, parseTimeCell, parseTypeCell } from '../paste/cells';

export type StatementField = 'date' | 'time' | 'amount' | 'out' | 'in' | 'balance' | 'note' | 'currency' | 'type';
export const STATEMENT_FIELDS: readonly StatementField[] = ['date', 'time', 'amount', 'out', 'in', 'balance', 'note', 'currency', 'type'];
/** Fields more than one column may take. */
export const MULTI_FIELDS: ReadonlySet<StatementField> = new Set(['note']);

export type Mapping = readonly (StatementField | null)[];

/** How many rows from the top are looked at for the header. */
export const HEADER_SCAN = 40;

/** Cells looked at per column when the content refines a header's mapping. */
export const CONTENT_SAMPLE = 200;
/** Share of a named time column's cells that must read as dates for it to be the date. */
const DATE_SHARE = 0.6;
/** Share of a column's cells that must hold letters for it to be the note. */
const NOTE_SHARE = 0.5;

/** What a header cell names: a field, a column left out on purpose (`skip`), or nothing (null). */
export type HeaderClass = StatementField | 'skip' | null;
type WordClass = StatementField | 'skip';

/** Stems: a trailing `*` matches any ending, otherwise the word must be exactly this. */
const STEMS: readonly (readonly [WordClass, readonly string[]])[] = [
  ['skip', ['код', 'code', 'статус*', 'status*', 'номер*', 'number', '№', 'no', 'id', 'mcc', 'rrn', 'авториз*', 'auth*', 'карт*', 'card*', 'karta*']],
  ['balance', ['qoldiq*', 'қолдиқ*', 'остат*', 'баланс*', 'balance*', 'saldo*', 'сальдо*']],
  ['out', ['chiqim*', 'чиқим*', 'расход*', 'дебет*', 'debet*', 'списан*', 'debit*', 'withdraw*', 'outflow*', 'outgoing', 'xarajat*', 'харажат*']],
  ['in', ['kirim*', 'кирим*', 'приход*', 'кредит*', 'kredit*', 'зачислен*', 'поступлен*', 'пополнен*', 'credit*', 'deposit*', 'inflow*', 'incoming', 'income', 'daromad*', 'даромад*']],
  ['currency', ['valyuta*', 'валют*', 'currency*', 'ccy']],
  ['type', ['tur', 'turi', 'тур', 'тури', 'тип', 'вид', 'type', 'kind', 'направлен*', "yo'nalish*", 'йўналиш*']],
  ['date', ['sana*', 'сана*', 'дат*', 'date*', 'день', 'дня', 'day', 'kun', 'кун']],
  ['time', ['vaqt*', 'вақт*', 'soat', 'соат', 'врем*', 'time*']],
  ['amount', ['summa*', 'сумм*', 'amount*', 'sum', 'miqdor*', 'миқдор*']],
  [
    'note',
    [
      'izoh*', 'изоҳ*', 'tavsif*', 'тавсиф*', 'maqsad*', 'мақсад*', 'mazmun*', 'мазмун*', 'назначен*', 'описан*', 'детал*', 'торгов*', 'комментар*',
      'примечан*', 'контрагент*', 'получател*', 'отправител*', 'наименован*', 'мерчант*', 'merchant*', 'descr*', 'detail*', 'note*', 'memo*',
      'comment*', 'narrat*', 'payee*', 'particular*', 'xizmat*', 'хизмат*', 'услуг*', 'service*', 'поставщик*', 'provayder*', 'provider*', 'savdo*',
      'савдо*',
    ],
  ],
];

/** Words naming an operation as such: the note, but only when nothing else in the cell names a field. */
const WEAK_NOTE: readonly string[] = ['операц*', 'operatsiya*', 'operation*', 'amaliyot*', 'амалиёт*', 'транзакц*', 'tranzaksiya*', 'transaction*'];

/** A stem (a trailing `*` matches any ending) matches a word. */
export const stemMatches = (word: string, stem: string) => (stem.endsWith('*') ? word.startsWith(stem.slice(0, -1)) : word === stem);

function classOf(word: string): WordClass | null {
  for (const [cls, stems] of STEMS) if (stems.some((s) => stemMatches(word, s))) return cls;
  return null;
}

/** A header cell's words: lower case, one apostrophe, ё as е, bracketed parts left out. */
export function headerWords(text: string): string[] {
  const s = normName(text.replace(/\([^)]*\)|\[[^\]]*\]/g, ' ')).replace(/ё/g, 'е');
  return s.match(/[\p{L}\p{N}'№]+/gu) ?? [];
}

/** What a header cell names: a field, `skip` (a code, a status, a number, a card), or nothing. */
export function headerClass(text: string): HeaderClass {
  const words = headerWords(text);
  const found = words.map(classOf).filter((c): c is WordClass => c !== null);
  const first = found[0];
  if (first === undefined) return words.some((w) => WEAK_NOTE.some((s) => stemMatches(w, s))) ? 'note' : null;
  if (first === 'skip') return 'skip';
  if (first === 'amount') {
    const strong = found.find((c): c is 'out' | 'in' | 'balance' => c === 'out' || c === 'in' || c === 'balance');
    if (strong) return strong;
  }
  if (first === 'time' && found.includes('date')) return 'date';
  return first;
}

/** The field a header cell names (null: none, or a column to leave out). */
export function fieldOfHeader(text: string): StatementField | null {
  const c = headerClass(text);
  return c === 'skip' ? null : c;
}

/** One column per field (the first), except the fields that may repeat. */
export function dedupeMapping(fields: readonly (StatementField | null)[]): (StatementField | null)[] {
  const seen = new Set<StatementField>();
  return fields.map((f) => {
    if (f === null) return null;
    if (MULTI_FIELDS.has(f)) return f;
    if (seen.has(f)) return null;
    seen.add(f);
    return f;
  });
}

const isDateText = (v: string) => {
  const r = parseDateCell(v, 'dmy');
  return r.ok || r.error === 'ambiguous';
};
const isAmountText = (v: string) => parseAmountText(v).ok;

/** The row that is the header (null: none), and its mapping. */
export function detectHeader(table: readonly (readonly string[])[]): { row: number; mapping: (StatementField | null)[] } | null {
  let best: { row: number; score: number; mapping: (StatementField | null)[] } | null = null;
  const scan = Math.min(table.length, HEADER_SCAN);
  for (let i = 0; i < scan; i++) {
    const cells = table[i]!;
    const fields = cells.map((c) => (c.trim() ? fieldOfHeader(c) : null));
    const distinct = new Set(fields.filter((f): f is StatementField => f !== null));
    if (distinct.size < 2) continue;
    if (!distinct.has('date') && !distinct.has('amount') && !distinct.has('out') && !distinct.has('in')) continue;
    const dataLike = cells.filter((c) => c.trim() && (isDateText(c) || isAmountText(c))).length;
    const score = distinct.size - dataLike;
    if (score >= 2 && (!best || score > best.score)) best = { row: i, score, mapping: dedupeMapping(fields) };
  }
  return best ? { row: best.row, mapping: best.mapping } : null;
}

// ── Guessing from content ───────────────────────────────────────────────────

/** Share of a column's non-empty cells (the first `max` of them) that pass a test (0 for an empty column). */
function share(rows: readonly (readonly string[])[], col: number, test: (v: string) => boolean, max = Infinity): number {
  let n = 0;
  let yes = 0;
  for (const r of rows) {
    if (n >= max) break;
    const v = (r[col] ?? '').trim();
    if (!v) continue;
    n++;
    if (test(v)) yes++;
  }
  return n === 0 ? 0 : yes / n;
}

const hasLetter = (v: string) => /\p{L}/u.test(v);

/** A number cell as a signed BigInt of its written digits (scale-free: for comparing columns only). */
function rawNumber(v: string, scale: number): bigint | null {
  const a = parseAmountText(v);
  if (!a.ok || a.frac.length > scale) return null;
  const digits = BigInt((a.int || '0') + a.frac.padEnd(scale, '0'));
  return a.negative ? -digits : digits;
}

/** A column of numbers (null where a cell is empty or not a number), at a common scale. */
function numbers(rows: readonly (readonly string[])[], col: number, scale: number): (bigint | null)[] {
  return rows.map((r) => {
    const v = (r[col] ?? '').trim();
    return v ? rawNumber(v, scale) : null;
  });
}

const abs = (n: bigint) => (n < 0n ? -n : n);

/**
 * How well `balance` runs with `deltas` (each row's signed effect, null when unknown): the share of
 * consecutive known balances whose step equals the row's effect, read top-down or bottom-up (the
 * better). `unsigned`: compare sizes only (the sign convention is not known yet).
 */
export function chainShare(deltas: readonly (bigint | null)[], balance: readonly (bigint | null)[], unsigned = false): number {
  let links = 0;
  let down = 0;
  let up = 0;
  let prev = -1;
  for (let i = 0; i < balance.length; i++) {
    if (balance[i] === null) continue;
    if (prev >= 0 && i === prev + 1) {
      links++;
      const step = balance[i]! - balance[prev]!;
      const dDown = deltas[i];
      const dUp = deltas[prev];
      if (dDown != null && (unsigned ? abs(step) === abs(dDown) : step === dDown)) down++;
      if (dUp != null && (unsigned ? abs(step) === abs(dUp) : -step === dUp)) up++;
    }
    prev = i;
  }
  return links === 0 ? 0 : Math.max(down, up) / links;
}

const CHAIN_MIN = 0.6;

const KNOWN_CURRENCIES: ReadonlySet<string> = new Set(['UZS', 'USD', 'EUR', 'RUB', 'KZT', 'GBP', 'CNY', 'TRY', 'KRW', 'JPY', 'CHF', 'AED']);

/** Without a header: each column's likely field from its cells. */
export function guessMapping(rows: readonly (readonly string[])[]): (StatementField | null)[] {
  const width = rows.reduce((w, r) => Math.max(w, r.length), 0);
  const mapping: (StatementField | null)[] = Array.from({ length: width }, () => null);
  const free = (col: number) => mapping[col] === null;
  const take = (field: StatementField, test: (v: string) => boolean) => {
    for (let col = 0; col < width; col++) {
      if (free(col) && share(rows, col, test) >= 0.6) {
        mapping[col] = field;
        return;
      }
    }
  };
  take('date', isDateText);
  take('time', (v) => parseTimeCell(v) !== null);
  // Any three letters read as a code in a column said to be the currency; guessing needs a known one.
  take('currency', (v) => KNOWN_CURRENCIES.has(parseCurrencyCell(v) ?? '') || /^(860|840|978|643|398)$/.test(v));
  take('type', (v) => {
    const r = parseTypeCell(v);
    return r === 'expense' || r === 'income';
  });

  // Numeric columns (a running row number 1, 2, 3 … is not one).
  const filled = (col: number) => rows.filter((r) => (r[col] ?? '').trim() !== '').length;
  const numeric: number[] = [];
  for (let col = 0; col < width; col++) {
    if (!free(col) || share(rows, col, isAmountText) < 0.6 || filled(col) === 0) continue;
    const values = rows.map((r) => (r[col] ?? '').trim()).filter(Boolean);
    if (values.every((v, i) => v === String(i + 1))) continue;
    numeric.push(col);
  }
  const scale = 4;
  const cols = new Map(numeric.map((c) => [c, numbers(rows, c, scale)] as const));
  const n = rows.length;

  // Out and in: two columns rarely both filled that together cover the rows.
  let pair: [number, number] | null = null;
  for (let i = 0; i < numeric.length && !pair; i++) {
    for (let j = i + 1; j < numeric.length && !pair; j++) {
      const a = cols.get(numeric[i]!)!;
      const b = cols.get(numeric[j]!)!;
      let both = 0;
      let either = 0;
      for (let k = 0; k < n; k++) {
        const x = a[k] != null && a[k] !== 0n;
        const y = b[k] != null && b[k] !== 0n;
        if (x && y) both++;
        if (x || y) either++;
      }
      if (either > 0 && both <= either * 0.1 && either >= n * 0.8 && a.some((v) => v != null && v !== 0n) && b.some((v) => v != null && v !== 0n)) pair = [numeric[i]!, numeric[j]!];
    }
  }
  if (pair) {
    const [left, right] = pair;
    const deltasAs = (outCol: number, inCol: number) =>
      rows.map((_, k) => {
        const o = cols.get(outCol)![k];
        const i = cols.get(inCol)![k];
        if (o != null && o !== 0n) return -abs(o);
        if (i != null && i !== 0n) return abs(i);
        return null;
      });
    const rest = numeric.filter((c) => c !== left && c !== right);
    let best: { out: number; inn: number; balance: number | null; score: number } = { out: left, inn: right, balance: null, score: 0 };
    for (const [o, i] of [
      [left, right],
      [right, left],
    ] as const) {
      const deltas = deltasAs(o, i);
      for (const b of rest) {
        const score = chainShare(deltas, cols.get(b)!);
        if (score >= CHAIN_MIN && score > best.score) best = { out: o, inn: i, balance: b, score };
      }
    }
    mapping[best.out] = 'out';
    mapping[best.inn] = 'in';
    if (best.balance !== null) mapping[best.balance] = 'balance';
  } else if (numeric.length > 0) {
    // One amount column; a balance is the column that runs with it.
    let best: { amount: number; balance: number; score: number } | null = null;
    for (const a of numeric) {
      for (const b of numeric) {
        if (a === b) continue;
        const score = chainShare(cols.get(a)!, cols.get(b)!, true);
        if (score >= CHAIN_MIN && (!best || score > best.score)) best = { amount: a, balance: b, score };
      }
    }
    if (best) {
      mapping[best.amount] = 'amount';
      mapping[best.balance] = 'balance';
    } else {
      const amount = [...numeric].sort((a, b) => filled(b) - filled(a) || a - b)[0]!;
      mapping[amount] = 'amount';
    }
  }

  // The first column still free that holds text is the note.
  for (let col = 0; col < width; col++) {
    if (free(col) && share(rows, col, hasLetter) >= NOTE_SHARE) {
      mapping[col] = 'note';
      break;
    }
  }
  return mapping;
}

// ── A chosen header row ─────────────────────────────────────────────────────

/**
 * What the cells below a header refine in its mapping: a named time column that holds dates is the
 * date, and without a named note the first text column whose header names nothing is the note.
 */
function refineByContent(header: readonly string[], rows: readonly (readonly string[])[], mapping: readonly (StatementField | null)[]): (StatementField | null)[] {
  const next = [...mapping];
  if (!next.includes('date')) {
    const col = next.indexOf('time');
    if (col >= 0 && share(rows, col, isDateText, CONTENT_SAMPLE) >= DATE_SHARE) next[col] = 'date';
  }
  if (!next.includes('note')) {
    const namesNothing = (col: number) => {
      const text = (header[col] ?? '').trim();
      return text !== '' && headerClass(text) === null;
    };
    const col = next.findIndex((f, c) => f === null && namesNothing(c) && share(rows, c, hasLetter, CONTENT_SAMPLE) >= NOTE_SHARE);
    if (col >= 0) next[col] = 'note';
  }
  return next;
}

/**
 * The columns for a header row (null: no header — a guess from the content): what the header's cells
 * name, one column per field, refined by the cells below. As wide as the widest row.
 */
export function mappingFor(table: readonly (readonly string[])[], headerRow: number | null): (StatementField | null)[] {
  const width = table.reduce((w, r) => Math.max(w, r.length), 0);
  if (headerRow === null) {
    const guessed = guessMapping(table);
    return Array.from({ length: width }, (_, c) => guessed[c] ?? null);
  }
  const header = Array.from({ length: width }, (_, c) => table[headerRow]?.[c] ?? '');
  const named = dedupeMapping(header.map((c) => (c.trim() ? fieldOfHeader(c) : null)));
  return refineByContent(header, table.slice(headerRow + 1), named);
}

/** The layout to start from: the header found, or no header and a guess from the content. */
export function initialLayout(table: readonly (readonly string[])[]): { headerRow: number | null; mapping: (StatementField | null)[] } {
  const headerRow = detectHeader(table)?.row ?? null;
  return { headerRow, mapping: mappingFor(table, headerRow) };
}

/** The mapping after the user sets column `col` to `field` (a single field leaves its old column). */
export function setColumn(mapping: Mapping, col: number, field: StatementField | null): (StatementField | null)[] {
  return mapping.map((f, c) => {
    if (c === col) return field;
    if (field !== null && f === field && !MULTI_FIELDS.has(field)) return null;
    return f;
  });
}

/** What the mapping still lacks: a date, and an amount or out / in. */
export function mappingGaps(mapping: Mapping): { date: boolean; amount: boolean } {
  return { date: !mapping.includes('date'), amount: !mapping.includes('amount') && !mapping.includes('out') && !mapping.includes('in') };
}
