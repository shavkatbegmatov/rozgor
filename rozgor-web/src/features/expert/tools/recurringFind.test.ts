import { describe, expect, it } from 'vitest';
import type { Category, Member, RecurringRule, Transaction } from '../../../api/types';
import { makeCategory } from '../../../test/fixtures';
import { buildRuleCreateBody } from '../../utilities/recurring';
import type { GridRow } from '../model/draft';
import { presetPeriod } from '../model/period';
import { ME, TZ, accounts, gridRows, loaded, tx } from '../model/testkit';
import { MAX_CANDIDATES, findRecurring, isShortPeriod, mayAskAccount, ruleAccounts, ruleContextFor, ruleFormFor, type RecurCandidate, type RecurContext } from './recurringFind';

/** Made-up households: rent, bills, salaries. "Today" is Friday 20 November 2026 in Tashkent. */
const TODAY = '2026-11-20';

const categories: Category[] = [
  makeCategory({ id: 10, kind: 'expense', name: 'Oziq-ovqat' }),
  makeCategory({ id: 13, kind: 'expense', name: 'Eski toifa', archived: true }),
  makeCategory({ id: 20, kind: 'income', name: 'Maosh' }),
  makeCategory({ id: 30, kind: 'expense', name: 'Sirli xarajat', systemKey: 'secret', archived: true }),
  makeCategory({ id: 40, kind: 'expense', name: 'Uy-joy' }),
  makeCategory({ id: 41, kind: 'expense', name: 'Aloqa' }),
  makeCategory({ id: 42, kind: 'expense', name: 'Taʼlim' }),
  makeCategory({ id: 43, kind: 'expense', name: 'Kommunal' }),
];

const member = (id: number, role: Member['role']): Pick<Member, 'id' | 'role'> => ({ id, role });
const members = [member(ME, 'owner'), member(2, 'adult'), member(3, 'child')];

const ctx = (patch: Partial<RecurContext> = {}): RecurContext => ({
  timezone: TZ,
  today: TODAY,
  periodTo: '2026-11-30',
  myMemberId: ME,
  categories,
  accounts,
  members,
  rules: [],
  ...patch,
});

const at = (day: string, time = '10:00') => new Date(`${day}T${time}:00+05:00`).toISOString();
const pad = (n: number) => String(n).padStart(2, '0');
/** The same day of each of the months ('2026-06' …). */
const days = (months: readonly string[], day: number) => months.map((m) => `${m}-${pad(day)}`);
const MONTHS = ['2026-06', '2026-07', '2026-08', '2026-09', '2026-10', '2026-11'];

const expense = (day: string, partial: Partial<Transaction> = {}) =>
  tx({ type: 'expense', amountMinor: 300_000_000, accountId: 2, categoryId: 40, memberId: ME, note: 'Ijara', occurredAt: at(day), ...partial });
const income = (day: string, partial: Partial<Transaction> = {}) =>
  tx({ type: 'income', amountMinor: 950_000_000, accountId: 2, categoryId: 20, memberId: ME, note: 'oylik', occurredAt: at(day), ...partial });

const series = (list: readonly string[], make: (day: string, i: number) => Transaction) => list.map((d, i) => make(d, i));
const rowsOf = (...groups: readonly Transaction[][]) => gridRows(loaded(groups.flat()));
const keysOf = (list: readonly Transaction[]) => list.map((t) => `t${t.id}`);
const find = (rows: readonly GridRow[], patch: Partial<RecurContext> = {}, dismissed?: ReadonlySet<string>) => findRecurring(rows, ctx(patch), dismissed);
const only = (rows: readonly GridRow[], patch: Partial<RecurContext> = {}): RecurCandidate => {
  const found = find(rows, patch);
  expect(found).toHaveLength(1);
  return found[0]!;
};

const rule = (partial: Partial<RecurringRule> = {}): RecurringRule => ({
  id: 900,
  title: 'Ijara',
  kind: 'expense',
  amountMinor: 300_000_000,
  currency: 'UZS',
  accountId: 2,
  categoryId: 40,
  memberId: ME,
  frequency: 'monthly',
  weekday: null,
  dayOfMonth: 5,
  month: null,
  nextDueOn: '2026-12-05',
  remindDaysBefore: 1,
  utilityServiceId: null,
  paused: false,
  archived: false,
  lastPaidAt: null,
  ...partial,
});

describe('monthly series', () => {
  it('a fixed amount on the same day: the series, its rule and its next due date', () => {
    const rent = series(days(MONTHS, 5), (d) => expense(d));
    const c = only(rowsOf(rent));
    expect(c).toMatchObject({
      kind: 'expense',
      currency: 'UZS',
      categoryId: 40,
      basis: 'note',
      frequency: 'monthly',
      anchorDay: 5,
      dayOfMonth: 5,
      weekday: null,
      keys: keysOf(rent),
      hits: 6,
      span: 6,
      strong: true,
      firstDay: '2026-06-05',
      lastDay: '2026-11-05',
      accountId: 2,
      memberId: ME,
      title: 'Ijara',
      // The last payment + 15 days is today: the first date of the schedule from it.
      startOn: TODAY,
      nextDueOn: '2026-12-05',
      existing: null,
    });
    expect(c.amount).toEqual({ min: 300_000_000n, max: 300_000_000n, last: 300_000_000n, typical: 300_000_000n, fixed: 300_000_000n });
  });

  it('by note the amount may vary: a bill is one series, "har safar har xil"', () => {
    const amounts = [9_000_000, 18_000_000, 12_000_000, 25_000_000, 14_000_000];
    const bill = series(days(MONTHS.slice(1), 10), (d, i) => expense(d, { categoryId: 43, note: 'Elektr  ', amountMinor: amounts[i]! }));
    const c = only(rowsOf(bill));
    expect(c.basis).toBe('note');
    expect(c.title).toBe('Elektr');
    expect(c.strong).toBe(false);
    expect(c.amount).toEqual({ min: 9_000_000n, max: 25_000_000n, last: 14_000_000n, typical: 14_000_000n, fixed: null });
  });

  it('a series around the month’s turn: months are counted around the anchor, not by the calendar', () => {
    // The 30th, the 1st, the 31st, the 30th and the 2nd: by calendar, July and October would be empty.
    const turn = series(['2026-06-30', '2026-08-01', '2026-08-31', '2026-09-30', '2026-11-02'], (d) => expense(d, { note: 'Internet', categoryId: 41, amountMinor: 15_000_000 }));
    const c = only(rowsOf(turn));
    expect(c).toMatchObject({ anchorDay: 1, dayOfMonth: 1, hits: 5, span: 5 });
  });

  it('payers of the 29th–31st anchor on the 30th; the rule reminds on the 28th', () => {
    const late = series(['2026-06-30', '2026-07-30', '2026-09-01', '2026-09-30', '2026-11-02'], (d) => expense(d));
    const c = only(rowsOf(late));
    expect(c).toMatchObject({ anchorDay: 30, dayOfMonth: 28, hits: 5, span: 5, nextDueOn: '2026-11-28' });
  });

  it('a correction or a double payment in one month is tolerated, a habit is not', () => {
    const rent = series(days(MONTHS, 5), (d) => expense(d));
    const correction = expense('2026-09-07', { amountMinor: 1_000_000 });
    expect(only(rowsOf(rent, [correction])).keys).toHaveLength(7);
    // Groceries three times a month: neither monthly nor weekly.
    const groceries = MONTHS.flatMap((m) => [3, 12, 25].map((d) => expense(`${m}-${pad(d)}`, { categoryId: 10, note: 'Korzinka', amountMinor: 45_000_000 })));
    expect(find(rowsOf(groceries))).toEqual([]);
  });

  it('a missed month is fine (at least 75 % of the months), a sparse series is not', () => {
    const missed = series(days(['2026-04', '2026-05', '2026-06', '2026-08', '2026-09', '2026-10', '2026-11'], 5), (d) => expense(d));
    expect(only(rowsOf(missed))).toMatchObject({ hits: 7, span: 8 });
    const sparse = series(days(['2026-06', '2026-08', '2026-10', '2026-11'], 5), (d) => expense(d));
    expect(find(rowsOf(sparse))).toEqual([]);
  });

  it('a payment far from the usual day breaks the series', () => {
    const rent = series(days(MONTHS, 5), (d) => expense(d === '2026-08-05' ? '2026-08-17' : d));
    expect(find(rowsOf(rent))).toEqual([]);
  });

  it('a stopped series is not proposed — unless the period itself ends back then', () => {
    const old = series(days(['2026-01', '2026-02', '2026-03', '2026-04', '2026-05', '2026-06'], 5), (d) => expense(d));
    expect(find(rowsOf(old))).toEqual([]);
    const c = only(rowsOf(old), { periodTo: '2026-06-30' });
    // Reminders still start from today.
    expect(c).toMatchObject({ startOn: TODAY, nextDueOn: '2026-12-05' });
  });

  it('the next due date skips a period already paid early', () => {
    const rent = series([...days(MONTHS, 5), '2026-11-28'], (d) => expense(d));
    // 28 November is December's payment, made early: the first reminder is January's.
    expect(only(rowsOf(rent), { today: '2026-11-30' })).toMatchObject({ hits: 7, span: 7, startOn: '2026-12-13', nextDueOn: '2027-01-05' });
    expect(only(rowsOf(rent.slice(0, -1)), { today: '2026-11-30' })).toMatchObject({ startOn: '2026-11-30', nextDueOn: '2026-12-05' });
  });
});

describe('weekly series', () => {
  const saturdays = ['09-12', '09-19', '09-26', '10-03', '10-10', '10-17', '10-24', '10-31', '11-07', '11-14'].map((d) => `2026-${d}`);
  const lesson = (d: string) => expense(d, { categoryId: 42, note: 'Ingliz tili', amountMinor: 10_000_000 });

  it('every Saturday: the weekday, the weeks and the next Saturday', () => {
    const lessons = series(saturdays, lesson);
    expect(only(rowsOf(lessons))).toMatchObject({ frequency: 'weekly', weekday: 6, anchorDay: null, dayOfMonth: null, hits: 10, span: 10, strong: true, startOn: TODAY, nextDueOn: '2026-11-21' });
  });

  it('a skipped week and a day late are tolerated; too few or irregular payments are not', () => {
    const shaky = series(
      saturdays.filter((d) => d !== '2026-10-17').map((d) => (d === '2026-10-31' ? '2026-11-01' : d)),
      lesson,
    );
    expect(only(rowsOf(shaky))).toMatchObject({ weekday: 6, hits: 9, span: 10 });
    expect(find(rowsOf(series(saturdays.slice(-3), lesson)))).toEqual([]);
    expect(find(rowsOf(series(['2026-10-01', '2026-10-04', '2026-10-15', '2026-10-18', '2026-11-02', '2026-11-12'], lesson)))).toEqual([]);
  });

  it('a stopped weekly series is not proposed', () => {
    expect(find(rowsOf(series(saturdays.slice(0, 8), lesson)))).toEqual([]);
  });
});

describe('the two passes', () => {
  it('the same price for two services: the notes keep them apart', () => {
    const internet = series(days(MONTHS, 3), (d) => expense(d, { categoryId: 41, note: 'Internet', amountMinor: 15_000_000 }));
    const phone = series(days(MONTHS, 15), (d) => expense(d, { categoryId: 41, note: 'Telefon', amountMinor: 15_000_000 }));
    const found = find(rowsOf(internet, phone));
    expect(found.map((c) => [c.title, c.dayOfMonth, c.basis])).toEqual([
      ['Internet', 3, 'note'],
      ['Telefon', 15, 'note'],
    ]);
    // Without notes they are one group of two a month: no series at all.
    const bare = (list: Transaction[]) => list.map((t) => ({ ...t, note: '' }));
    expect(find(rowsOf(bare(internet), bare(phone)))).toEqual([]);
  });

  it('a note group that is no series leaves its rows to the amounts; a series’ rows are not used twice', () => {
    // Two salaries noted the same way: by note two a month (rejected); by amount two series.
    const jasur = series(days(MONTHS, 5), (d) => income(d, { memberId: 2 }));
    const mine = series(days(MONTHS.slice(0, 5), 20), (d) => income(d, { amountMinor: 620_000_000 }));
    const found = find(rowsOf(jasur, mine));
    expect(found.map((c) => [c.basis, c.dayOfMonth, c.keys])).toEqual([
      ['amount', 5, keysOf(jasur)],
      ['amount', 20, keysOf(mine)],
    ]);
    expect(found[0]!.memberId).toBe(2);
    // A note series is not found again by its amount.
    const rent = series(days(MONTHS, 5), (d) => expense(d));
    expect(find(rowsOf(rent)).map((c) => c.basis)).toEqual(['note']);
  });

  it('by amount: near amounts make one series, far ones do not', () => {
    const near = [15_000_000, 15_500_000, 16_000_000, 17_000_000, 17_500_000, 18_000_000];
    const gym = series(days(MONTHS, 8), (d, i) => expense(d, { categoryId: 42, note: '', amountMinor: near[i]! }));
    expect(only(rowsOf(gym))).toMatchObject({ basis: 'amount', title: 'Taʼlim', dayOfMonth: 8 });
    // 15 → 30: a step above 15 % splits them, and no part is a series.
    const far = [15_000_000, 30_000_000, 15_000_000, 30_000_000, 15_000_000, 30_000_000];
    expect(find(rowsOf(series(days(MONTHS, 8), (d, i) => expense(d, { categoryId: 42, note: '', amountMinor: far[i]! }))))).toEqual([]);
  });
});

describe('rows that never take part', () => {
  const perfect = (partial: Partial<Transaction>) => series(days(MONTHS, 5), (d) => expense(d, partial));
  it.each<[string, Partial<Transaction>]>([
    ['my own secret expense (a rule is seen by the whole household)', { secret: true, createdBy: ME, secretUntil: '2026-12-31' }],
    ['a secret expense sealed for me', { secret: true, createdBy: 2, categoryId: 30, note: '' }],
    ['a transfer’s fee', { relatedId: 77 }],
    ['a payment of a utility service', { utilityServiceId: 5, utilityPeriod: '2026-11' }],
    ['a payment of a rule', { recurringRuleId: 6 }],
    ['a row linked to a debt', { debtId: 8, debtDeltaMinor: 300_000_000 }],
    ['an archived category', { categoryId: 13 }],
    ['the "Sirli xarajat" category', { categoryId: 30 }],
    ['no category', { categoryId: null }],
  ])('%s', (_, partial) => {
    const rows = rowsOf(perfect(partial));
    expect(find(rows)).toEqual([]);
    // The control: the same series without it is found.
    expect(find(rowsOf(perfect({})))).toHaveLength(1);
  });

  it('transfers, debts and corrections are not payments', () => {
    const transfers = series(days(MONTHS, 5), (d) => tx({ type: 'transfer', amountMinor: 100_000_000, accountId: 1, toAccountId: 2, categoryId: null, note: 'Ijara', occurredAt: at(d) }));
    const adjustments = series(days(MONTHS, 5), (d) => tx({ type: 'adjustment', amountMinor: 100_000_000, accountId: 1, categoryId: null, note: 'Ijara', occurredAt: at(d) }));
    expect(find(rowsOf(transfers, adjustments))).toEqual([]);
  });

  it('a secret series leaves no trace: no title, no candidate', () => {
    const secret = series(days(MONTHS, 5), (d) => expense(d, { secret: true, createdBy: ME, note: 'Sovgʻa uchun yigʻaman' }));
    const found = find(rowsOf(secret, series(days(MONTHS, 9), (d) => expense(d, { note: 'Internet', categoryId: 41 }))));
    expect(found.map((c) => c.title)).toEqual(['Internet']);
    expect(found.flatMap((c) => c.keys).filter((k) => keysOf(secret).includes(k))).toEqual([]);
  });

  it('rows staged for deletion are left out', () => {
    const rows = rowsOf(series(days(MONTHS.slice(3), 5), (d) => expense(d)));
    expect(find(rows)).toHaveLength(1);
    expect(find(rows.map((r, i) => (i === 0 ? { ...r, deleted: true } : r)))).toEqual([]);
  });
});

describe('what the rule would say', () => {
  it('the latest account if active, else the most used active one in the currency, else none', () => {
    const accountsOf = (ids: number[]) => series(days(MONTHS, 5), (d, i) => expense(d, { accountId: ids[i]! }));
    expect(only(rowsOf(accountsOf([2, 2, 2, 1, 1, 1]))).accountId).toBe(1);
    // The latest is archived: the most used active one.
    expect(only(rowsOf(accountsOf([2, 2, 2, 1, 1, 4]))).accountId).toBe(2);
    // In dollars: the dollar accounts only; none usable → asked at payment.
    const dollars = (ids: number[]) => series(days(MONTHS, 5), (d, i) => expense(d, { currency: 'USD', amountMinor: 50_000, accountId: ids[i]! }));
    expect(only(rowsOf(dollars([3, 3, 3, 3, 5, 5]))).accountId).toBe(5);
    expect(only(rowsOf(dollars([3, 3, 3, 3, 5, 5])), { accounts: accounts.map((a) => (a.currency === 'USD' ? { ...a, archived: true } : a)) }).accountId).toBeNull();
  });

  it('the most frequent payer, unless a child or gone: then me', () => {
    const payers = (ids: number[]) => series(days(MONTHS, 5), (d, i) => expense(d, { memberId: ids[i]! }));
    expect(only(rowsOf(payers([2, 2, 2, 2, 1, 1]))).memberId).toBe(2);
    expect(only(rowsOf(payers([3, 3, 3, 3, 1, 1]))).memberId).toBe(ME);
    expect(only(rowsOf(payers([7, 7, 7, 7, 2, 2]))).memberId).toBe(ME);
  });

  it('the title: the latest note, else the most common one, else the category; at most 80 characters', () => {
    const notes = (list: string[]) => series(days(MONTHS, 5), (d, i) => expense(d, { categoryId: 42, amountMinor: 20_000_000, note: list[i]! }));
    expect(only(rowsOf(notes(['Uy', 'Uy', 'kvartira', 'Uy', 'kvartira', '']))).title).toBe('Uy');
    expect(only(rowsOf(notes(['', '', '', '', '', '']))).title).toBe('Taʼlim');
    const long = `Repetitor ${'a'.repeat(100)}`;
    const title = only(rowsOf(notes(Array(6).fill(long) as string[]))).title;
    expect(title).toHaveLength(80);
    expect(long.startsWith(title)).toBe(true);
  });

  it('an existing rule covers the series only on its day: another service of the category at a near price does not', () => {
    // Rent on the 5th; the household already has a rule of the same category and price on the 15th.
    const rows = rowsOf(series(days(MONTHS, 5), (d) => expense(d)));
    const covered = (rules: RecurringRule[]) => only(rows, { rules }).existing?.id ?? null;
    expect(covered([rule({ dayOfMonth: 15, nextDueOn: '2026-12-15' })])).toBeNull();
    // Within the series' spread (7 days) it is the same payment, a day moved.
    expect(covered([rule({ dayOfMonth: 12, nextDueOn: '2026-12-12' })])).toBe(900);
    expect(covered([rule({ dayOfMonth: 13, nextDueOn: '2026-12-13' })])).toBeNull();
    // Around the month's turn: a rule on the 28th covers a series on the 2nd (4 days on the circle).
    const early = rowsOf(series(days(MONTHS, 2), (d) => expense(d)));
    expect(only(early, { rules: [rule({ dayOfMonth: 28, nextDueOn: '2026-11-28' })] }).existing?.id).toBe(900);
    // Weekly: only the same weekday.
    const MONDAYS = ['2026-10-05', '2026-10-12', '2026-10-19', '2026-10-26', '2026-11-02', '2026-11-09', '2026-11-16'];
    const gym = rowsOf(series(MONDAYS, (d) => expense(d, { note: 'Sport zal', amountMinor: 6_000_000, categoryId: 42 })));
    const weeklyRule = (weekday: number) => rule({ categoryId: 42, amountMinor: 6_000_000, frequency: 'weekly', weekday, dayOfMonth: null, nextDueOn: '2026-11-23' });
    expect(only(gym, { rules: [weeklyRule(1)] }).existing?.id).toBe(900);
    expect(only(gym, { rules: [weeklyRule(3)] }).existing).toBeNull();
  });

  it('an existing rule covers the series: same type, category, currency and frequency, an open or near amount', () => {
    const rows = rowsOf(series(days(MONTHS, 5), (d) => expense(d)));
    const covered = (rules: RecurringRule[] | null) => only(rows, { rules }).existing?.id ?? null;
    expect(covered([rule()])).toBe(900);
    expect(covered([rule({ amountMinor: null })])).toBe(900);
    expect(covered([rule({ amountMinor: 420_000_000 })])).toBe(900);
    expect(covered([rule({ amountMinor: 460_000_000 })])).toBeNull();
    expect(covered([rule({ archived: true })])).toBeNull();
    expect(covered([rule({ paused: true })])).toBe(900);
    expect(covered([rule({ frequency: 'weekly', weekday: 1, dayOfMonth: null })])).toBeNull();
    expect(covered([rule({ categoryId: 41 })])).toBeNull();
    expect(covered([rule({ kind: 'income', categoryId: 20 })])).toBeNull();
    expect(covered([rule({ currency: 'USD', accountId: 3 })])).toBeNull();
    // The nearest amount wins over an open one.
    expect(covered([rule({ id: 901, amountMinor: null }), rule({ id: 902, amountMinor: 290_000_000 })])).toBe(902);
    // While the rules load nothing is marked.
    expect(covered(null)).toBeNull();
  });
});

describe('the list', () => {
  it('strong first, then the longer, then the larger; the same whatever the rows’ order', () => {
    const rent = series(days(MONTHS, 5), (d) => expense(d));
    const internet = series(days(MONTHS.slice(2), 3), (d) => expense(d, { categoryId: 41, note: 'Internet', amountMinor: 15_000_000 }));
    const phone = series(days(MONTHS.slice(2), 15), (d) => expense(d, { categoryId: 41, note: 'Telefon', amountMinor: 5_000_000 }));
    const salary = series(days(MONTHS.slice(1), 10), (d) => income(d));
    const all = [...rent, ...internet, ...phone, ...salary];
    const titles = (rows: readonly GridRow[]) => find(rows).map((c) => c.title);
    expect(titles(rowsOf(all))).toEqual(['Ijara', 'oylik', 'Internet', 'Telefon']);
    expect(titles(rowsOf([...all].reverse()))).toEqual(['Ijara', 'oylik', 'Internet', 'Telefon']);
  });

  it('a dismissed series stays away while it is the same; at most 50 are listed', () => {
    const rows = rowsOf(series(days(MONTHS, 5), (d) => expense(d)));
    const [c] = find(rows);
    expect(find(rows, {}, new Set([c!.id]))).toEqual([]);
    // One more payment makes it another series: shown again.
    expect(find(rowsOf(series([...days(MONTHS, 5), '2026-05-05'], (d) => expense(d))), {}, new Set([c!.id]))).toHaveLength(1);

    const many: Category[] = Array.from({ length: MAX_CANDIDATES + 5 }, (_, i) => makeCategory({ id: 100 + i, kind: 'expense', name: `Toifa ${i}` }));
    const lots = many.flatMap((cat) => series(days(MONTHS.slice(2), 5), (d) => expense(d, { categoryId: cat.id, note: '' })));
    expect(find(rowsOf(lots), { categories: [...categories, ...many] })).toHaveLength(MAX_CANDIDATES);
  });

  it('20 000 rows: runs through and still finds the series among them', () => {
    let seed = 7;
    const rnd = () => ((seed = (seed * 1_103_515_245 + 12_345) % 2_147_483_648) / 2_147_483_648);
    const noise: Transaction[] = [];
    for (let i = 0; i < 20_000; i++) {
      const day = new Date(Date.UTC(2025, 11, 1) + Math.floor(rnd() * 355) * 86_400_000).toISOString().slice(0, 10);
      noise.push(expense(day, { categoryId: 10, note: rnd() < 0.5 ? 'Bozor' : '', amountMinor: 1_000_000 + Math.floor(rnd() * 50_000_000) }));
    }
    const rent = series(days(MONTHS, 5), (d) => expense(d));
    const found = find(rowsOf(noise, rent));
    expect(found.length).toBeLessThanOrEqual(MAX_CANDIDATES);
    expect(found.some((c) => c.title === 'Ijara' && c.keys.length === 6)).toBe(true);
  });
});

describe('the period and the form', () => {
  it('fewer than three whole months is too short to tell', () => {
    expect(isShortPeriod(presetPeriod('last2', TODAY))).toBe(true);
    expect(isShortPeriod(presetPeriod('days30', TODAY))).toBe(true);
    expect(isShortPeriod(presetPeriod('last3', TODAY))).toBe(false);
    expect(isShortPeriod(presetPeriod('days90', TODAY))).toBe(false);
    expect(isShortPeriod({ from: '2027-02-01', to: '2027-04-30' })).toBe(false);
  });

  it('the form starts from the candidate and the body asks for its first due date', () => {
    const late = only(rowsOf(series(['2026-06-30', '2026-07-30', '2026-09-01', '2026-09-30', '2026-11-02'], (d) => expense(d))));
    const form = ruleFormFor(late);
    expect(form).toEqual({
      title: 'Ijara',
      kind: 'expense',
      fixed: true,
      amount: '3 000 000',
      accountId: 2,
      categoryId: 40,
      memberId: ME,
      schedule: { frequency: 'monthly', weekday: 1, dayOfMonth: 28, month: 1 },
      remindDaysBefore: 1,
      utilityServiceId: null,
    });
    const { body, errors } = buildRuleCreateBody(form, ruleContextFor(late, { accounts, categories, baseCurrency: 'UZS' }));
    expect(errors).toEqual({});
    expect(body).toEqual({
      title: 'Ijara',
      kind: 'expense',
      amountMinor: 300_000_000,
      accountId: 2,
      categoryId: 40,
      memberId: ME,
      frequency: 'monthly',
      weekday: null,
      dayOfMonth: 28,
      month: null,
      nextDueOn: late.nextDueOn,
      remindDaysBefore: 1,
      utilityServiceId: null,
    });

    // A varying series opens as "har safar har xil", the last amount ready if switched.
    const amounts = [9_000_000, 18_000_000, 12_000_000, 25_000_000, 14_000_000];
    const bill = only(rowsOf(series(days(MONTHS.slice(1), 10), (d, i) => expense(d, { categoryId: 43, note: 'Elektr', amountMinor: amounts[i]! }))));
    expect(ruleFormFor(bill)).toMatchObject({ fixed: false, amount: '140 000' });
  });

  it('accounts a rule may name, and when it may leave the account to each payment', () => {
    expect(ruleAccounts({ currency: 'USD' }, accounts).map((a) => a.id)).toEqual([3, 5]);
    expect(ruleAccounts({ currency: 'UZS' }, accounts).map((a) => a.id)).toEqual([1, 2]);
    expect(mayAskAccount({ currency: 'UZS' }, 'UZS')).toBe(true);
    expect(mayAskAccount({ currency: 'USD' }, 'UZS')).toBe(false);
  });
});
