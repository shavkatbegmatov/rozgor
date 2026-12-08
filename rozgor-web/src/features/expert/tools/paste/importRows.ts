/**
 * "Excel'dan qoʻyish": a pasted block → rows for the draft, through a preview the user fixes.
 *
 *   columns   the first row is a header when its cells are column names (uz / ru / en synonyms, and
 *             the current locale's own column titles — the grid's Ctrl+C output reads back); without
 *             a header, columns are guessed from their content. The user can re-map any column.
 *   values    every row is checked as the server would: a plain expense, income or transfer (never a
 *             receipt, secret or debt), an active account, a category of the row's kind, a positive
 *             amount ≤ 10^13 minor units in the account's currency, a date at most 24 h ahead.
 *   type      from a type column; without one, from the amount's sign by the chosen convention
 *             (default: negative — xarajat, positive — daromad).
 *   fixes     a name that finds nothing (or more than one) is picked by the user — for every row
 *             with that same text, or for one row; a wrong date or amount is retyped for its row;
 *             defaults fill empty cells and absent columns (account, categories, member, day).
 *   limits    at most MAX_IMPORT rows per paste (one batch); the rest is shown as left out.
 *
 * Nothing here is stored: the dialog holds the parsed text in memory until it closes.
 */
import type { Account, Category, Member } from '../../../../api/types';
import { dayKey, occurredAtForDay, parseDayKey, zonedToUtc } from '../../../../lib/dates';
import { currencyInfo } from '../../../../lib/money';
import type { GridRow } from '../../model/draft';
import { MAX_AMOUNT, MAX_NOTE } from '../../model/rules';
import type { NewValues, RowKey } from '../../model/types';
import {
  normName,
  parseAmountText,
  parseCurrencyCell,
  parseDateCell,
  parseTimeCell,
  parseTypeCell,
  slashOrder,
  toMinor,
  type DayOrder,
  type PasteType,
} from './cells';
import { createNameIndex, type NameResult } from './names';

export const MAX_IMPORT = 500;
const FUTURE_SLACK_MS = 24 * 3600_000;

export type ImportField = 'date' | 'time' | 'type' | 'amount' | 'currency' | 'category' | 'account' | 'toAccount' | 'toAmount' | 'member' | 'note';
export const IMPORT_FIELDS: readonly ImportField[] = ['date', 'time', 'type', 'amount', 'currency', 'category', 'account', 'toAccount', 'toAmount', 'member', 'note'];
/** Fields whose cell is a name the user can pick instead. */
export type NameField = 'category' | 'account' | 'toAccount' | 'member';
export const NAME_FIELDS: readonly NameField[] = ['category', 'account', 'toAccount', 'member'];
/** Fields whose cell the user retypes. */
export type TextField = Exclude<ImportField, NameField>;

const SYNONYMS: Record<ImportField, readonly string[]> = {
  date: ['sana', 'kun', 'дата', 'день', 'date', 'day'],
  time: ['vaqt', 'soat', 'время', 'time'],
  type: ['tur', 'turi', 'amal turi', 'тип', 'вид', 'type'],
  amount: ['summa', 'сумма', 'amount', 'sum', 'total'],
  currency: ['valyuta', 'валюта', 'currency'],
  category: ['toifa', 'kategoriya', 'категория', 'category'],
  account: ['hisob', 'hamyon', 'счёт', 'счет', 'account', 'wallet'],
  toAccount: ['qayerga', 'qaysi hisobga', 'куда', 'на счёт', 'на счет', 'to account', 'to'],
  toAmount: ['tushgan summa', 'tushgan', 'поступило', 'зачислено', 'received', 'received amount'],
  member: ['kim', "a'zo", 'azo', 'кто', 'участник', 'member', 'who'],
  note: ['izoh', 'tavsif', 'комментарий', 'примечание', 'описание', 'note', 'comment', 'description', 'memo'],
};

/** The current locale's own words (column titles, type names), so a copy in any locale reads back. */
export interface LocaleWords {
  columns: Partial<Record<ImportField, readonly string[]>>;
  types: Partial<Record<PasteType, readonly string[]>>;
}

export function fieldOfHeader(text: string, words?: LocaleWords): ImportField | null {
  const s = normName(text);
  if (!s) return null;
  for (const field of IMPORT_FIELDS) {
    if (SYNONYMS[field].includes(s) || (words?.columns[field] ?? []).some((w) => normName(w) === s)) return field;
  }
  return null;
}

/** The header's mapping, or null when the first row is data. */
export function detectHeader(first: readonly string[], words?: LocaleWords): (ImportField | null)[] | null {
  const fields = first.map((cell) => fieldOfHeader(cell, words));
  const nonEmpty = first.filter((c) => c.trim() !== '').length;
  const matched = fields.filter((f) => f !== null).length;
  if (matched === 0 || matched * 2 < nonEmpty) return null;
  return dedupe(fields);
}

/** A field mapped twice keeps its first column. */
function dedupe(fields: (ImportField | null)[]): (ImportField | null)[] {
  const seen = new Set<ImportField>();
  return fields.map((f) => {
    if (f === null || seen.has(f)) return null;
    seen.add(f);
    return f;
  });
}

export interface ImportContext {
  timezone: string;
  now: () => Date;
  myMemberId: number;
  accounts: readonly Account[];
  categories: readonly Category[];
  members: readonly Member[];
  words?: LocaleWords;
}

/** Without a header: each column's most likely field, from what most of its cells look like. */
export function guessMapping(rows: readonly (readonly string[])[], ctx: ImportContext, names = createNameIndex(ctx.accounts, ctx.categories, ctx.members)): (ImportField | null)[] {
  const width = rows[0]?.length ?? 0;
  const share = (col: number, test: (v: string) => boolean) => {
    const values = rows.map((r) => r[col] ?? '').filter((v) => v.trim() !== '');
    return values.length === 0 ? 0 : values.filter(test).length / values.length;
  };
  const isDate = (v: string) => {
    const r = parseDateCell(v, 'dmy');
    return r.ok || r.error === 'ambiguous';
  };
  const isAmount = (v: string) => parseAmountText(v).ok;
  const isName = (v: string, find: (v: string) => NameResult) => {
    const r = find(v);
    return r.ok || r.error !== 'unknown';
  };
  const tests: [ImportField, (v: string) => boolean][] = [
    ['date', isDate],
    ['time', (v) => parseTimeCell(v) !== null],
    ['currency', (v) => parseCurrencyCell(v) !== null],
    ['type', (v) => parseTypeCell(v, ctx.words?.types) !== null],
    ['amount', isAmount],
    ['account', (v) => isName(v, names.account)],
    ['category', (v) => isName(v, (x) => (names.category(x, 'expense').ok ? names.category(x, 'expense') : names.category(x, 'income')))],
    ['member', (v) => isName(v, names.member)],
  ];
  const mapping: (ImportField | null)[] = Array.from({ length: width }, () => null);
  const taken = new Set<ImportField>();
  for (const [field, test] of tests) {
    for (let col = 0; col < width; col++) {
      if (mapping[col] !== null || taken.has(field)) continue;
      if (share(col, test) >= 0.6) {
        mapping[col] = field;
        taken.add(field);
      }
    }
  }
  // The first column still free that holds text is the note.
  for (let col = 0; col < width && !taken.has('note'); col++) {
    if (mapping[col] === null && share(col, (v) => /\p{L}/u.test(v)) >= 0.5) {
      mapping[col] = 'note';
      taken.add('note');
    }
  }
  return mapping;
}

export type SignMode = 'negativeExpense' | 'positiveExpense' | 'allExpense' | 'allIncome';
export const SIGN_MODES: readonly SignMode[] = ['negativeExpense', 'positiveExpense', 'allExpense', 'allIncome'];

export interface ImportDefaults {
  accountId: number | null;
  expenseCategoryId: number | null;
  incomeCategoryId: number | null;
  /** null: me. */
  memberId: number | null;
  /** A day (YYYY-MM-DD) for rows without a date; null: none (such rows wait for a fix). */
  day: string | null;
}

export interface ImportSettings {
  hasHeader: boolean;
  mapping: readonly (ImportField | null)[];
  /** How to read slashed dates when the column itself does not tell. */
  dayOrder: DayOrder | null;
  sign: SignMode;
  defaults: ImportDefaults;
  /** A name picked for every cell with this text: key `field + '\u0001' + normName(text)`. */
  picks: ReadonlyMap<string, number>;
  /** A name picked for one row (by data row index). */
  rowPicks: ReadonlyMap<number, Partial<Record<NameField, number>>>;
  /** A cell retyped for one row. */
  edits: ReadonlyMap<number, Partial<Record<TextField, string>>>;
  /** Data rows the user left out. */
  excluded: ReadonlySet<number>;
}

export const pickKey = (field: NameField, text: string) => `${field}\u0001${normName(text)}`;

export type ImportError =
  | 'missing'
  | 'invalid'
  | 'ambiguous'
  | 'unknown'
  | 'archived'
  | 'kind'
  | 'type'
  | 'currency'
  | 'zero'
  | 'too_large'
  | 'too_precise'
  | 'future'
  | 'same_account'
  | 'too_long'
  | 'order';

export interface ImportRow {
  /** Data row index (header excluded). */
  index: number;
  /** The text of each mapped field as used (retyped text included). */
  text: Partial<Record<ImportField, string>>;
  type: PasteType | null;
  values: NewValues | null;
  errors: Partial<Record<ImportField, ImportError>>;
  /** A loaded row with the same day, amount and account. */
  duplicateOf: RowKey | null;
  excluded: boolean;
  /** Past MAX_IMPORT: not imported. */
  over: boolean;
}

export interface ImportPreview {
  rows: ImportRow[];
  /** Slashed dates that need the user's answer (dd/mm or mm/dd). */
  needsDayOrder: boolean;
  /** Slashed dates read both ways in one column. */
  dayOrderConflict: boolean;
  hasTypeColumn: boolean;
  /** Rows that will be imported. */
  ready: number;
  /** Included rows still with an error. */
  failing: number;
  duplicates: number;
  over: number;
}

interface Existing {
  key: RowKey;
  day: string;
  amountMinor: number;
  accountId: number | null;
}

/** The import preview: every data row checked, with what would be created. */
export function buildImport(table: readonly (readonly string[])[], settings: ImportSettings, existing: readonly GridRow[], ctx: ImportContext): ImportPreview {
  const names = createNameIndex(ctx.accounts, ctx.categories, ctx.members);
  const data = settings.hasHeader ? table.slice(1) : table;
  const columnOf = new Map<ImportField, number>();
  settings.mapping.forEach((f, col) => {
    if (f !== null && !columnOf.has(f)) columnOf.set(f, col);
  });
  const dateCol = columnOf.get('date');
  const evidence = dateCol === undefined ? { order: null, ambiguous: false, conflict: false } : slashOrder(data.map((r) => r[dateCol] ?? ''));
  const order = evidence.order ?? settings.dayOrder;
  const hasTypeColumn = columnOf.has('type');
  const now = ctx.now();
  const accountById = new Map(ctx.accounts.map((a) => [a.id, a] as const));
  const categoryById = new Map(ctx.categories.map((c) => [c.id, c] as const));

  const dupIndex = new Map<string, RowKey>();
  for (const row of existing) {
    if (row.deleted || row.cascade) continue;
    const e: Existing = { key: row.key, day: dayKey(row.tx.occurredAt, ctx.timezone), amountMinor: row.tx.amountMinor, accountId: row.tx.accountId };
    const k = `${e.day}|${e.amountMinor}|${e.accountId}`;
    if (!dupIndex.has(k)) dupIndex.set(k, e.key);
  }

  let taken = 0;
  const rows = data.map((cells, index): ImportRow => {
    const edits = settings.edits.get(index) ?? {};
    const rowPicks = settings.rowPicks.get(index) ?? {};
    const text: Partial<Record<ImportField, string>> = {};
    for (const field of IMPORT_FIELDS) {
      const col = columnOf.get(field);
      const retyped = (edits as Partial<Record<ImportField, string>>)[field];
      const value = retyped ?? (col !== undefined ? (cells[col] ?? '') : undefined);
      if (value !== undefined) text[field] = value;
    }
    const errors: Partial<Record<ImportField, ImportError>> = {};
    const raw = (field: ImportField) => (text[field] ?? '').trim();

    const pickName = (field: NameField, kind?: 'expense' | 'income'): number | null => {
      const own = rowPicks[field];
      if (own !== undefined) return own;
      const value = raw(field);
      if (!value) return null;
      const picked = settings.picks.get(pickKey(field, value));
      if (picked !== undefined) return picked;
      let found: NameResult;
      if (field === 'category') {
        found = names.category(value, kind ?? 'expense');
        if (!found.ok && found.error === 'unknown' && names.category(value, kind === 'income' ? 'expense' : 'income').ok) {
          errors.category = 'kind';
          return null;
        }
      } else found = field === 'member' ? names.member(value) : names.account(value);
      if (found.ok) return found.id;
      errors[field] = found.error;
      return null;
    };

    // Account first: its currency reads the amounts.
    const accountId = pickName('account') ?? (raw('account') || rowPicks.account !== undefined ? null : settings.defaults.accountId);
    const account = accountId !== null ? accountById.get(accountId) : undefined;
    if (accountId === null && !errors.account) errors.account = 'missing';
    else if (account?.archived) errors.account = 'archived';
    const written = raw('currency') ? parseCurrencyCell(raw('currency')) : null;
    if (raw('currency') && !written) errors.currency = 'invalid';

    // Amount and its sign.
    const amountText = parseAmountText(raw('amount'));
    const currency = account?.currency ?? written ?? (amountText.ok ? amountText.currency : null) ?? 'UZS';
    if (written && account && written !== account.currency) errors.currency = 'currency';
    if (amountText.ok && amountText.currency && account && amountText.currency !== account.currency) errors.currency = 'currency';
    let amount: bigint | null = null;
    if (!raw('amount')) errors.amount = 'missing';
    else if (!amountText.ok) errors.amount = amountText.error;
    else {
      const minor = toMinor(amountText, currencyInfo(currency).exponent);
      if (!minor.ok) errors.amount = minor.error;
      else amount = minor.minor;
    }

    // Type.
    let type: PasteType | null = null;
    if (hasTypeColumn && raw('type')) {
      const parsed = parseTypeCell(raw('type'), ctx.words?.types);
      if (parsed === null || parsed === 'other') errors.type = 'type';
      else type = parsed;
    } else if (amount !== null && (amount !== 0n || settings.sign === 'allExpense' || settings.sign === 'allIncome')) {
      // Zero has no sign to tell the type by.
      const negative = amount < 0n;
      switch (settings.sign) {
        case 'negativeExpense':
          type = negative ? 'expense' : 'income';
          break;
        case 'positiveExpense':
          type = negative ? 'income' : 'expense';
          break;
        case 'allExpense':
          type = 'expense';
          break;
        case 'allIncome':
          type = 'income';
          break;
      }
    } else if (!hasTypeColumn || !raw('type')) type = settings.sign === 'allIncome' ? 'income' : settings.sign === 'allExpense' ? 'expense' : null;
    if (amount !== null) {
      const abs = amount < 0n ? -amount : amount;
      if (abs === 0n) errors.amount = 'zero';
      else if (abs > BigInt(MAX_AMOUNT)) errors.amount = 'too_large';
      amount = abs;
    }

    // When.
    let day: string | null = null;
    let time: string | null = null;
    if (raw('date')) {
      const parsed = parseDateCell(raw('date'), evidence.conflict ? null : order);
      if (parsed.ok) {
        day = parsed.day;
        time = parsed.time;
      } else errors.date = evidence.conflict ? 'order' : parsed.error;
    } else if (settings.defaults.day) day = settings.defaults.day;
    else errors.date = 'missing';
    if (raw('time')) {
      const t = parseTimeCell(raw('time'));
      if (t) time = t;
      else errors.time = 'invalid';
    }
    let occurredAt: string | null = null;
    if (day) {
      const d = parseDayKey(day)!;
      occurredAt = time
        ? zonedToUtc(d.year, d.month, d.day, Number(time.slice(0, 2)), Number(time.slice(3)), ctx.timezone).toISOString()
        : occurredAtForDay(day, ctx.timezone, now);
      if (Date.parse(occurredAt) > now.getTime() + FUTURE_SLACK_MS) errors[raw('date') ? 'date' : 'time'] = 'future';
    }

    // Kind-specific: category, or the other account of a transfer.
    let categoryId: number | null = null;
    let toAccountId: number | null = null;
    let toAmountMinor: number | null = null;
    if (type === 'expense' || type === 'income') {
      categoryId = pickName('category', type) ?? (raw('category') || rowPicks.category !== undefined || errors.category ? null : type === 'expense' ? settings.defaults.expenseCategoryId : settings.defaults.incomeCategoryId);
      const category = categoryId !== null ? categoryById.get(categoryId) : undefined;
      if (categoryId === null && !errors.category) errors.category = 'missing';
      else if (category && (category.archived || category.systemKey === 'secret')) errors.category = 'archived';
      else if (category && category.kind !== type) errors.category = 'kind';
    } else if (type === 'transfer') {
      toAccountId = pickName('toAccount');
      const to = toAccountId !== null ? accountById.get(toAccountId) : undefined;
      if (toAccountId === null && !errors.toAccount) errors.toAccount = 'missing';
      else if (to?.archived) errors.toAccount = 'archived';
      else if (toAccountId === accountId) errors.toAccount = 'same_account';
      if (to && account && to.currency !== account.currency) {
        const received = parseAmountText(raw('toAmount'));
        if (!raw('toAmount')) errors.toAmount = 'missing';
        else if (!received.ok) errors.toAmount = received.error;
        else {
          const minor = toMinor(received, currencyInfo(to.currency).exponent);
          if (!minor.ok) errors.toAmount = minor.error;
          else if (minor.minor <= 0n) errors.toAmount = 'zero';
          else if (minor.minor > BigInt(MAX_AMOUNT)) errors.toAmount = 'too_large';
          else toAmountMinor = Number(minor.minor);
        }
      }
    }

    const memberId = pickName('member') ?? (raw('member') || rowPicks.member !== undefined || errors.member ? null : (settings.defaults.memberId ?? ctx.myMemberId));
    if (memberId === null && !errors.member) errors.member = 'missing';
    const note = (text.note ?? '').trim();
    if (note.length > MAX_NOTE) errors.note = 'too_long';

    const excluded = settings.excluded.has(index);
    const ok = Object.keys(errors).length === 0 && type !== null && amount !== null && occurredAt !== null && accountId !== null && memberId !== null;
    const over = !excluded && ok && taken >= MAX_IMPORT;
    if (!excluded && ok && !over) taken++;
    const values: NewValues | null = ok
      ? {
          type: type!,
          amountMinor: Number(amount),
          accountId,
          occurredAt: occurredAt!,
          memberId,
          note,
          ...(type === 'transfer' ? { toAccountId: toAccountId!, ...(toAmountMinor !== null ? { toAmountMinor } : {}) } : { categoryId: categoryId! }),
        }
      : null;
    const duplicateOf = values && day ? (dupIndex.get(`${day}|${values.amountMinor}|${values.accountId}`) ?? null) : null;
    return { index, text, type, values, errors, duplicateOf, excluded, over };
  });

  const included = rows.filter((r) => !r.excluded);
  return {
    rows,
    needsDayOrder: evidence.ambiguous && !settings.dayOrder,
    dayOrderConflict: evidence.conflict,
    hasTypeColumn,
    ready: included.filter((r) => r.values && !r.over).length,
    failing: included.filter((r) => !r.values).length,
    duplicates: included.filter((r) => r.duplicateOf !== null).length,
    over: included.filter((r) => r.over).length,
  };
}

/** The mapping to start from: the header's, or the guess from the content. */
export function initialSettings(table: readonly (readonly string[])[], ctx: ImportContext, defaults: ImportDefaults): ImportSettings {
  const header = table.length > 0 ? detectHeader(table[0]!, ctx.words) : null;
  const mapping = header ?? guessMapping(table, ctx);
  return {
    hasHeader: header !== null,
    mapping,
    dayOrder: null,
    sign: 'negativeExpense',
    defaults,
    picks: new Map(),
    rowPicks: new Map(),
    edits: new Map(),
    excluded: new Set(),
  };
}

