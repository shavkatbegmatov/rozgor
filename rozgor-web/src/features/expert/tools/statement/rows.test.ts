import { describe, expect, it } from 'vitest';
import type { Mapping } from './layout';
import { directionOf, isLive, parseStatement, readCurrency, type ParseSettings } from './rows';

// Synthetic statements only. Tashkent is UTC+5 all year.
const NOW = new Date('2026-11-20T09:00:00Z');
const ctx = { currency: 'UZS', timezone: 'Asia/Tashkent', now: NOW };

function settings(mapping: Mapping, patch: Partial<ParseSettings> = {}): ParseSettings {
  return { headerRow: 0, mapping, dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), ...patch };
}

const iso = (ms: number | null) => (ms === null ? null : new Date(ms).toISOString());

describe('parseStatement: rows', () => {
  const table = [
    ['Sana', 'Vaqt', 'Summa', 'Qoldiq', 'Izoh'],
    ['01.11.2026', '10:15', '-45 000,00', '955 000,00', 'Non'],
    ['', '', '', '', '(davomi) doʻkon'],
    ['01.11.2026', '12:00', '200000', '1155000', 'Maosh'],
    ['Jami', '', '155000', '', ''],
    ['Итого оборот', '', '', '', ''],
  ];
  const mapping: Mapping = ['date', 'time', 'amount', 'balance', 'note'];

  it('reads data rows, skips what is not data', () => {
    const p = parseStatement(table, settings(mapping), ctx);
    expect(p.rows.map((r) => r.source)).toEqual([1, 3]);
    expect(p.notData).toEqual([2, 4, 5]);
    expect(p.rows[0]).toMatchObject({ day: '2026-11-01', time: '10:15', delta: -4_500_000n, balance: 95_500_000n, note: 'Non', errors: {} });
    expect(iso(p.rows[0]!.at)).toBe('2026-11-01T05:15:00.000Z');
    expect(p.rows[1]!.delta).toBe(20_000_000n);
    expect(p).toMatchObject({ timed: true, live: 2, failing: 0, signMatters: true, order: 'asc' });
  });

  it('applies the sign convention', () => {
    expect(parseStatement(table, settings(mapping, { sign: 'positiveExpense' }), ctx).rows.map((r) => r.delta)).toEqual([4_500_000n, -20_000_000n]);
    expect(parseStatement(table, settings(mapping, { sign: 'allExpense' }), ctx).rows.map((r) => r.delta)).toEqual([-4_500_000n, -20_000_000n]);
    expect(parseStatement(table, settings(mapping, { sign: 'allIncome' }), ctx).rows.map((r) => r.delta)).toEqual([4_500_000n, 20_000_000n]);
  });

  it('takes retyped cells, flips and exclusions', () => {
    const p = parseStatement(table, settings(mapping, { edits: new Map([[1, { amount: '-46000' }]]), flipped: new Set([3]), excluded: new Set([1]) }), ctx);
    expect(p.rows[0]).toMatchObject({ delta: -4_600_000n, excluded: true });
    expect(p.rows[1]).toMatchObject({ delta: -20_000_000n, flipped: true });
    expect(p.rows.filter(isLive).map((r) => r.source)).toEqual([3]);
    expect(p).toMatchObject({ live: 1, excluded: 1, failing: 0 });
  });

  it('joins several note columns', () => {
    const p = parseStatement(
      [
        ['Sana', 'Summa', 'Tavsif', 'Kontragent'],
        ['01.11.2026', '-5000', 'Toʻlov', 'Doʻkon'],
      ],
      settings(['date', 'amount', 'note', 'note']),
      ctx,
    );
    expect(p.rows[0]!.note).toBe('Toʻlov · Doʻkon');
  });
});

describe('parseStatement: out and in', () => {
  const mapping: Mapping = ['date', 'out', 'in', 'balance'];

  it('reads the direction from the column; a zero counts as empty', () => {
    const p = parseStatement(
      [
        ['Sana', 'Chiqim', 'Kirim', 'Qoldiq'],
        ['01.11.2026', '45000', '0', '955000'],
        ['02.11.2026', '0,00', '200000', '1155000'],
      ],
      settings(mapping),
      ctx,
    );
    expect(p.rows.map((r) => r.delta)).toEqual([-4_500_000n, 20_000_000n]);
    expect(p.signMatters).toBe(false);
  });

  it('refuses a row with both filled, or with neither', () => {
    const p = parseStatement(
      [
        ['Sana', 'Chiqim', 'Kirim', 'Qoldiq'],
        ['01.11.2026', '45000', '1000', ''],
        ['02.11.2026', '0', '0', '100'],
      ],
      settings(mapping),
      ctx,
    );
    expect(p.rows[0]!.errors).toEqual({ out: 'both' });
    expect(p.rows[1]!.errors).toEqual({ amount: 'zero' });
    expect(p.failing).toBe(2);
  });
});

describe('parseStatement: type column, currency', () => {
  it('reads the direction from a type word', () => {
    const p = parseStatement(
      [
        ['Дата', 'Тип', 'Сумма', 'Валюта'],
        ['01.11.2026', 'Дебет', '45000', 'UZS'],
        ['02.11.2026', 'Кредит', '-200000', '860'],
        ['03.11.2026', 'Перевод', '1000', 'UZS'],
        ['04.11.2026', 'Дебет', '1000', 'USD'],
      ],
      settings(['date', 'type', 'amount', 'currency']),
      ctx,
    );
    expect(p.rows.map((r) => r.delta)).toEqual([-4_500_000n, 20_000_000n, null, -100_000n]);
    expect(p.rows[2]!.errors).toEqual({ type: 'type' });
    expect(p.rows[3]!.errors).toEqual({ currency: 'currency' });
    expect(p.signMatters).toBe(false);
  });

  it('knows direction words and numeric currency codes', () => {
    expect(directionOf('Chiqim')).toBe(-1);
    expect(directionOf('kirim')).toBe(1);
    expect(directionOf('+')).toBe(1);
    expect(readCurrency('840')).toBe('USD');
    expect(readCurrency('soʻm')).toBe('UZS');
  });
});

describe('parseStatement: dates', () => {
  it('asks the day order once, then reads it', () => {
    const table = [
      ['Date', 'Amount'],
      ['03/11/2026', '-1000'],
      ['04/11/2026', '-2000'],
    ];
    const asked = parseStatement(table, settings(['date', 'amount']), ctx);
    expect(asked.needsDayOrder).toBe(true);
    expect(asked.rows[0]!.errors.date).toBe('ambiguous');
    const answered = parseStatement(table, settings(['date', 'amount'], { dayOrder: 'dmy' }), ctx);
    expect(answered.rows.map((r) => r.day)).toEqual(['2026-11-03', '2026-11-04']);
    expect(answered.needsDayOrder).toBe(false);
  });

  it('refuses a moment more than a day ahead', () => {
    const p = parseStatement(
      [
        ['Sana', 'Summa'],
        ['21.11.2026', '-1000'],
        ['23.11.2026', '-1000'],
      ],
      settings(['date', 'amount']),
      ctx,
    );
    expect(p.rows.map((r) => r.errors.date ?? null)).toEqual([null, 'future']);
  });

  it('flags a missing time when there is a time column', () => {
    const p = parseStatement(
      [
        ['Sana', 'Vaqt', 'Summa'],
        ['01.11.2026', '', '-1000'],
      ],
      settings(['date', 'time', 'amount']),
      ctx,
    );
    expect(p.rows[0]!.errors).toEqual({ time: 'missing' });
  });
});

describe('parseStatement: order and moments', () => {
  it('reads a newest-first file bottom-up', () => {
    const p = parseStatement(
      [
        ['Sana', 'Summa'],
        ['03.11.2026', '-3000'],
        ['02.11.2026', '-2000'],
        ['01.11.2026', '-1000'],
      ],
      settings(['date', 'amount']),
      ctx,
    );
    expect(p.order).toBe('desc');
    expect(p.orderBy).toBe('dates');
    expect(p.rows.map((r) => r.source)).toEqual([3, 2, 1]);
  });

  it('lets the balance chain tell the order when the dates cannot', () => {
    // One day; read top-down the balances do not run, bottom-up they do.
    const p = parseStatement(
      [
        ['Sana', 'Summa', 'Qoldiq'],
        ['01.11.2026', '-3000', '94000'],
        ['01.11.2026', '-2000', '97000'],
        ['01.11.2026', '-1000', '99000'],
      ],
      settings(['date', 'amount', 'balance']),
      ctx,
    );
    expect(p.order).toBe('desc');
    expect(p.orderBy).toBe('chain');
    expect(p.rows.map((r) => r.source)).toEqual([3, 2, 1]);
  });

  it('gives rows of one minute consecutive seconds, keeps written seconds', () => {
    const p = parseStatement(
      [
        ['Sana', 'Vaqt', 'Summa'],
        ['01.11.2026', '10:15', '-1000'],
        ['01.11.2026', '10:15', '-2000'],
        ['01.11.2026', '10:16:30', '-3000'],
        ['01.11.2026', '10:16', '-4000'],
      ],
      settings(['date', 'time', 'amount']),
      ctx,
    );
    expect(p.rows.map((r) => iso(r.at))).toEqual(['2026-11-01T05:15:00.000Z', '2026-11-01T05:15:01.000Z', '2026-11-01T05:16:30.000Z', '2026-11-01T05:16:31.000Z']);
  });

  it('without times: noon and one second per row of the day, errors and exclusions included', () => {
    const p = parseStatement(
      [
        ['Sana', 'Summa'],
        ['01.11.2026', '-1000'],
        ['01.11.2026', 'xato'],
        ['01.11.2026', '-3000'],
        ['02.11.2026', '-4000'],
      ],
      settings(['date', 'amount'], { excluded: new Set([1]) }),
      ctx,
    );
    expect(p.timed).toBe(false);
    expect(p.rows.map((r) => iso(r.at))).toEqual(['2026-11-01T07:00:00.000Z', '2026-11-01T07:00:01.000Z', '2026-11-01T07:00:02.000Z', '2026-11-02T07:00:00.000Z']);
  });

  it('takes times from a date column only when some are not midnight', () => {
    const midnight = parseStatement(
      [
        ['Sana', 'Summa'],
        ['2026-11-01 00:00:00', '-1000'],
      ],
      settings(['date', 'amount']),
      ctx,
    );
    expect(midnight.timed).toBe(false);
    const timed = parseStatement(
      [
        ['Sana', 'Summa'],
        ['2026-11-01 09:30:15', '-1000'],
      ],
      settings(['date', 'amount']),
      ctx,
    );
    expect(timed.timed).toBe(true);
    expect(iso(timed.rows[0]!.at)).toBe('2026-11-01T04:30:15.000Z');
  });
});
