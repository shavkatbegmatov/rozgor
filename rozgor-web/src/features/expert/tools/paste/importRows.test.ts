import { describe, expect, it } from 'vitest';
import type { Member } from '../../../../api/types';
import { makeAccount, makeCategory } from '../../../../test/fixtures';
import { uzExpert } from '../../strings';
import { ruExpert } from '../../strings.ru';
import { gridRows, loaded, NOW, TZ, tx } from '../../model/testkit';
import { parseTsv } from './cells';
import { createNameIndex } from './names';
import { MAX_IMPORT, buildImport, detectHeader, guessMapping, initialSettings, pickKey, type ImportContext, type ImportDefaults, type ImportSettings } from './importRows';

const member = (id: number, displayName: string): Member => ({
  id,
  userId: id,
  displayName,
  role: 'adult',
  isVirtual: false,
  isMe: id === 1,
  username: null,
  photoUrl: null,
  joinedAt: '2026-01-01T00:00:00Z',
});
const members = [member(1, 'Dilnoza'), member(2, 'Jasur')];
const accounts = [
  makeAccount({ id: 1, name: 'Naqd pul', ownerMemberId: 1 }),
  makeAccount({ id: 2, name: 'Naqd pul', ownerMemberId: 2 }),
  makeAccount({ id: 3, name: 'Humo karta', type: 'card' }),
  makeAccount({ id: 4, name: 'Dollar', currency: 'USD' }),
  makeAccount({ id: 5, name: 'Eski', archived: true }),
];
const categories = [
  makeCategory({ id: 10, kind: 'expense', name: 'Oziq-ovqat' }),
  makeCategory({ id: 11, kind: 'expense', name: 'Non', parentId: 10 }),
  makeCategory({ id: 12, kind: 'expense', name: 'Transport' }),
  makeCategory({ id: 20, kind: 'income', name: 'Maosh' }),
  makeCategory({ id: 30, kind: 'expense', name: 'Sirli xarajat', systemKey: 'secret', archived: true }),
];
const ctx: ImportContext = { timezone: TZ, now: () => NOW, myMemberId: 1, accounts, categories, members };
const defaults: ImportDefaults = { accountId: null, expenseCategoryId: null, incomeCategoryId: null, memberId: null, day: null };

function preview(text: string, patch: Partial<ImportSettings> = {}, existing = gridRows(loaded([]))) {
  const { rows } = parseTsv(text);
  const settings = { ...initialSettings(rows, ctx, defaults), ...patch };
  return { settings, result: buildImport(rows, settings, existing, ctx) };
}

const at = (day: string, hh: number, mm: number) => new Date(`${day}T${String(hh - 5).padStart(2, '0')}:${String(mm).padStart(2, '0')}:00Z`).toISOString();

describe('columns', () => {
  it('maps a header in uz, ru and en, the grid’s own titles included', () => {
    const own = (dict: Record<string, string>) =>
      (['date', 'time', 'type', 'category', 'amount', 'currency', 'account', 'toAccount', 'toAmount', 'member', 'note'] as const).map((c) => dict[`expert.col.${c}`]!);
    const expected = ['date', 'time', 'type', 'category', 'amount', 'currency', 'account', 'toAccount', 'toAmount', 'member', 'note'];
    expect(detectHeader(own(uzExpert))).toEqual(expected);
    expect(detectHeader(own(ruExpert))).toEqual(expected);
    expect(detectHeader(['Date', 'Amount', 'Category', 'Note'])).toEqual(['date', 'amount', 'category', 'note']);
    expect(detectHeader(['Aʼzo', 'Summa:', 'Izoh'])).toEqual(['member', 'amount', 'note']);
    // Columns it does not import stay unmapped; a field mapped twice keeps its first column.
    expect(detectHeader(['Sana', 'Manba', 'Summa', 'Summa'])).toEqual(['date', null, 'amount', null]);
    // Data is not a header.
    expect(detectHeader(['12.11.2026', '150 000', 'Non'])).toBeNull();
  });

  it('guesses the columns of headerless data from what they hold', () => {
    const { rows } = parseTsv('12.11.2026\t-150 000\tNon\tNaqd pul · Jasur\tbozordan\n13.11.2026\t-20 000\tTransport\tHumo karta\ttaksi');
    expect(guessMapping(rows, ctx)).toEqual(['date', 'amount', 'category', 'account', 'note']);
  });
});

describe('rows', () => {
  it('reads the grid’s own copy back into the same rows', () => {
    const text = [
      'Sana\tVaqt\tTuri\tToifa\tSumma\tValyuta\tHisob\tQayerga\tKim\tIzoh\tBogʻlanish',
      '2026-11-12\t09:30\tXarajat\tOziq-ovqat · Non\t-15000,00\tUZS\tNaqd pul · Jasur\t\tJasur\tnon\t',
      '2026-11-13\t18:00\tDaromad\tMaosh\t5000000,00\tUZS\tHumo karta\t\tDilnoza\t\t',
      '2026-11-14\t10:00\tOʻtkazma\t\t200000,00\tUZS\tHumo karta\tNaqd pul · Dilnoza\tDilnoza\tnaqdga\t',
    ].join('\r\n');
    const { result } = preview(text);
    expect(result.failing).toBe(0);
    expect(result.rows.map((r) => r.values)).toEqual([
      { type: 'expense', amountMinor: 1_500_000, accountId: 2, categoryId: 11, occurredAt: at('2026-11-12', 9, 30), memberId: 2, note: 'non' },
      { type: 'income', amountMinor: 500_000_000, accountId: 3, categoryId: 20, occurredAt: at('2026-11-13', 18, 0), memberId: 1, note: '' },
      { type: 'transfer', amountMinor: 20_000_000, accountId: 3, toAccountId: 1, occurredAt: at('2026-11-14', 10, 0), memberId: 1, note: 'naqdga' },
    ]);
  });

  it('takes the type from the sign by the chosen convention when there is no type column', () => {
    const text = 'Sana\tSumma\tHisob\n12.11.2026\t-10 000\tHumo karta\n12.11.2026\t25 000\tHumo karta';
    const fill = { defaults: { ...defaults, expenseCategoryId: 12, incomeCategoryId: 20 } };
    expect(preview(text, fill).result.rows.map((r) => r.type)).toEqual(['expense', 'income']);
    expect(preview(text, { ...fill, sign: 'positiveExpense' }).result.rows.map((r) => r.type)).toEqual(['income', 'expense']);
    expect(preview(text, { ...fill, sign: 'allExpense' }).result.rows.map((r) => [r.type, r.values?.amountMinor])).toEqual([
      ['expense', 1_000_000],
      ['expense', 2_500_000],
    ]);
  });

  it('a date without a time follows the main form: today → now, another day → 12:00', () => {
    const { result } = preview('Sana\tSumma\tHisob\tToifa\n20.11.2026\t-1000\tHumo karta\tTransport\n19.11.2026\t-1000\tHumo karta\tTransport');
    expect(result.rows.map((r) => r.values?.occurredAt)).toEqual([NOW.toISOString(), at('2026-11-19', 12, 0)]);
  });

  it('flags what cannot be imported, and says why', () => {
    const text = [
      'Sana\tSumma\tValyuta\tHisob\tToifa\tKim\tTuri',
      '25.11.2026\t-1000\tUZS\tHumo karta\tTransport\t\t', // more than 24 h ahead
      '12.11.2026\t-1000\tUSD\tHumo karta\tTransport\t\t', // currency of another account
      '12.11.2026\t0\tUZS\tHumo karta\tTransport\t\t',
      '12.11.2026\t-1000\tUZS\tNaqd pul\tTransport\t\t', // two wallets of that name
      '12.11.2026\t-1000\tUZS\tEski\tTransport\t\t',
      '12.11.2026\t-1000\tUZS\tHumo karta\tMaosh\t\t', // an income category on an expense
      '12.11.2026\t-1000\tUZS\tHumo karta\tSirli xarajat\t\t',
      '12.11.2026\t-1000\tUZS\tHumo karta\tTransport\tBobur\t',
      '12.11.2026\t1000\tUZS\tHumo karta\t\t\tQarz berish',
      '12.11.2026\t1000\tUZS\tHumo karta\t\t\tOʻtkazma', // a transfer needs where to
    ].join('\n');
    const { result } = preview(text);
    expect(result.rows.map((r) => r.errors)).toEqual([
      { date: 'future' },
      { currency: 'currency' },
      { amount: 'zero' },
      { account: 'ambiguous' },
      { account: 'archived' },
      { category: 'kind' },
      { category: 'unknown' },
      { member: 'unknown' },
      { type: 'type' },
      { toAccount: 'missing' },
    ]);
    expect(result.ready).toBe(0);
    expect(result.failing).toBe(10);
  });

  it('finds an account and a category written with any separator, or none', () => {
    const index = createNameIndex(accounts, categories, members);
    for (const text of ['Naqd pul · Jasur', 'naqd pul - jasur', 'Naqd pul (Jasur)', 'Naqd pul Jasur', 'NAQD  PUL   JASUR']) {
      expect(index.account(text)).toEqual({ ok: true, id: 2 });
    }
    for (const text of ['Oziq-ovqat · Non', 'oziq-ovqat / non', 'Oziq-ovqat Non', 'Non']) {
      expect(index.category(text, 'expense')).toEqual({ ok: true, id: 11 });
    }
    expect(index.account('Naqd pul')).toEqual({ ok: false, error: 'ambiguous' });
    expect(index.account('Naqd pul Bobur')).toEqual({ ok: false, error: 'unknown' });
    expect(index.category('Non', 'income')).toEqual({ ok: false, error: 'unknown' });
  });

  it('a pick fixes every row with the same text, or one row; a retyped cell fixes its row', () => {
    const text = 'Sana\tSumma\tHisob\tToifa\n12.11.2026\t-1000\tNaqd pul\tTransport\n13.11.2026\t-2000\tnaqd PUL\tTransport\n14.11.2026\t-3x\tNaqd pul\tTransport';
    const base = preview(text).result;
    expect(base.rows.map((r) => r.errors.account)).toEqual(['ambiguous', 'ambiguous', 'ambiguous']);
    const all = preview(text, { picks: new Map([[pickKey('account', 'Naqd pul'), 2]]) }).result;
    expect(all.rows.map((r) => r.values?.accountId ?? r.errors)).toEqual([2, 2, { amount: 'invalid' }]);
    const one = preview(text, { rowPicks: new Map([[1, { account: 1 }]]), edits: new Map([[2, { amount: '-3 000' }]]) }).result;
    expect(one.rows.map((r) => r.values?.accountId ?? r.errors.account)).toEqual(['ambiguous', 1, 'ambiguous']);
    expect(one.rows[2]!.errors.amount).toBeUndefined();
  });

  it('defaults fill empty cells and absent columns', () => {
    const { result } = preview('Summa\tIzoh\n-1000\tbozor\n2000\toylik', {
      defaults: { accountId: 3, expenseCategoryId: 10, incomeCategoryId: 20, memberId: 2, day: '2026-11-18' },
    });
    expect(result.rows.map((r) => r.values)).toEqual([
      { type: 'expense', amountMinor: 100_000, accountId: 3, categoryId: 10, occurredAt: at('2026-11-18', 12, 0), memberId: 2, note: 'bozor' },
      { type: 'income', amountMinor: 200_000, accountId: 3, categoryId: 20, occurredAt: at('2026-11-18', 12, 0), memberId: 2, note: 'oylik' },
    ]);
  });

  it('asks once how to read slashed dates the column does not settle', () => {
    const text = 'Sana\tSumma\tHisob\tToifa\n03/04/2026\t-1000\tHumo karta\tTransport\n05/06/2026\t-1000\tHumo karta\tTransport';
    const asked = preview(text).result;
    expect(asked.needsDayOrder).toBe(true);
    expect(asked.rows.map((r) => r.errors.date)).toEqual(['ambiguous', 'ambiguous']);
    const answered = preview(text, { dayOrder: 'mdy' }).result;
    expect(answered.needsDayOrder).toBe(false);
    expect(answered.rows.map((r) => r.values?.occurredAt)).toEqual([at('2026-03-04', 12, 0), at('2026-05-06', 12, 0)]);
  });

  it('reads the received amount of a transfer between currencies', () => {
    const { result } = preview('Turi\tSana\tSumma\tHisob\tQayerga\tTushgan summa\nOʻtkazma\t12.11.2026\t1 270 000\tHumo karta\tDollar\t100,00');
    expect(result.rows[0]!.values).toMatchObject({ type: 'transfer', amountMinor: 127_000_000, toAccountId: 4, toAmountMinor: 10_000 });
    expect(preview('Turi\tSana\tSumma\tHisob\tQayerga\nOʻtkazma\t12.11.2026\t1 270 000\tHumo karta\tDollar').result.rows[0]!.errors).toEqual({ toAmount: 'missing' });
  });

  it('marks possible duplicates of loaded rows, and leaves out what is excluded or over the limit', () => {
    const existing = gridRows(loaded([tx({ type: 'expense', accountId: 3, amountMinor: 100_000, occurredAt: '2026-11-12T03:00:00Z' })]));
    const lines = Array.from({ length: MAX_IMPORT + 3 }, (_, i) => `12.11.2026\t-${1000 + i}\tHumo karta\tTransport`);
    const { result } = preview(['Sana\tSumma\tHisob\tToifa', ...lines].join('\n'), { excluded: new Set([1]) }, existing);
    expect(result.rows[0]!.duplicateOf).toBe(existing[0]!.key);
    expect(result.duplicates).toBe(1);
    expect(result.rows[1]!.excluded).toBe(true);
    expect(result.ready).toBe(MAX_IMPORT);
    expect(result.over).toBe(2);
  });
});
