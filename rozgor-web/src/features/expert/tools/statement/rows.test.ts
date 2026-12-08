import { describe, expect, it } from 'vitest';
import type { Mapping } from './layout';
import { directionOf, isLive, parseStatement, readCurrency, TYPE_WORDS_MAX, typeKey, waitsForWord, type ParseSettings } from './rows';

// Synthetic statements only. Tashkent is UTC+5 all year.
const NOW = new Date('2026-11-20T09:00:00Z');
const ctx = { currency: 'UZS', timezone: 'Asia/Tashkent', now: NOW };

function settings(mapping: Mapping, patch: Partial<ParseSettings> = {}): ParseSettings {
  return { headerRow: 0, mapping, dayOrder: null, sign: 'negativeExpense', edits: new Map(), excluded: new Set(), flipped: new Set(), typeWords: new Map(), ...patch };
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

describe('directionOf: operation phrases', () => {
  it.each([
    // The vocabulary of a card history export.
    ['Покупка/Платеж (P2P отправка)', -1],
    ['Снятие наличных', -1],
    ['Пополнение счета', 1],
    ['Пополнение счета через cash in банкомат', 1],
    ['Зачисление перевода (P2P зачисление)', 1],
    ['Возврат (реверсал) покупки (205)', 1],
    // Other wordings, other languages, other cases.
    ['ПОКУПКА', -1],
    ['Оплата услуг', -1],
    ['Комиссия за перевод', -1],
    ['Погашение кредита', -1],
    ['Naqd pul yechish', -1],
    ['Hisobni toʻldirish', 1],
    ['Card purchase', -1],
    ['Cashback', 1],
  ] as const)('%s → %s', (text, direction) => {
    expect(directionOf(text)).toBe(direction);
  });

  it('a reversal first turns the next direction word round; alone it is money in', () => {
    expect(directionOf('Возврат покупки')).toBe(1);
    expect(directionOf('Отмена пополнения')).toBe(-1);
    expect(directionOf('Отменённый платёж')).toBe(1);
    expect(directionOf('Сторнирование списания')).toBe(1);
    expect(directionOf('Refund of purchase')).toBe(1);
    expect(directionOf('Возврат')).toBe(1);
    expect(directionOf('Qaytarish')).toBe(1);
  });

  it('a phrase that says no direction is unreadable', () => {
    expect(directionOf('Перевод')).toBeNull();
    expect(directionOf('P2P')).toBeNull();
    expect(directionOf('Перевод с карты на карту')).toBeNull();
    expect(directionOf('')).toBeNull();
  });
});

describe('parseStatement: a card history (operation phrases, date and time in one cell)', () => {
  // Newest first; unsigned amounts in soʻm; no balance, no currency; an empty service cell.
  const table = [
    ['Operatsiya turi', 'Summa', 'Xizmat', 'Vaqt'],
    ['Покупка/Платеж (P2P отправка)', '45000', 'Sintetik Market', '03.11.2026 18:42:07'],
    ['Зачисление перевода (P2P зачисление)', '250000', '', '03.11.2026 09:05:51'],
    ['Возврат (реверсал) покупки (205)', '12500.5', 'Namuna Kafe', '02.11.2026 21:10:00'],
    ['Снятие наличных', '300000', 'Bankomat 0001', '02.11.2026 13:00:12'],
    ['Пополнение счета через cash in банкомат', '1000000', 'Bankomat 0001', '01.11.2026 10:30:45'],
    ['Пополнение счета', '75000.25', '', '01.11.2026 08:00:09'],
    ['Покупка/Платеж (P2P отправка)', '18000', 'Sinov Taksi', '01.11.2026 01:14:34'],
  ];
  const mapping: Mapping = ['type', 'amount', 'note', 'date'];

  it('reads every row: bank order, the seconds as written, signed minor units', () => {
    const p = parseStatement(table, settings(mapping), ctx);
    expect(p).toMatchObject({ order: 'desc', orderBy: 'dates', timed: true, live: 7, failing: 0, signMatters: false, notData: [] });
    expect(p.rows.map((r) => r.source)).toEqual([7, 6, 5, 4, 3, 2, 1]);
    expect(p.rows.map((r) => r.delta)).toEqual([-1_800_000n, 7_500_025n, 100_000_000n, -30_000_000n, 1_250_050n, 25_000_000n, -4_500_000n]);
    expect(iso(p.rows[0]!.at)).toBe('2026-10-31T20:14:34.000Z');
    expect(iso(p.rows[6]!.at)).toBe('2026-11-03T13:42:07.000Z');
    expect(p.rows.find((r) => r.source === 2)).toMatchObject({ day: '2026-11-03', time: '09:05', note: '', errors: {} });
  });

  it('lists the words of the type column, most frequent first, with what each says', () => {
    const p = parseStatement(table, settings(mapping), ctx);
    expect(p.typeWords.map((w) => [w.text, w.count, w.direction, w.guess])).toEqual([
      ['Покупка/Платеж (P2P отправка)', 2, -1, -1],
      ['Зачисление перевода (P2P зачисление)', 1, 1, 1],
      ['Возврат (реверсал) покупки (205)', 1, 1, 1],
      ['Снятие наличных', 1, -1, -1],
      ['Пополнение счета через cash in банкомат', 1, 1, 1],
      ['Пополнение счета', 1, 1, 1],
    ]);
    expect(p.typeWordsMore).toBe(0);
  });

  it('a chosen direction wins over the guess, for every row of the word', () => {
    const p = parseStatement(table, settings(mapping, { typeWords: new Map([[typeKey('Покупка/Платеж (P2P отправка)'), 'in']]) }), ctx);
    expect(p.rows.filter((r) => r.source === 1 || r.source === 7).map((r) => r.delta)).toEqual([1_800_000n, 4_500_000n]);
    expect(p.typeWords[0]).toMatchObject({ count: 2, direction: 1, guess: -1 });
  });

  it('a word it cannot read is a type error on each of its rows until its direction is chosen', () => {
    const more = [...table, ['Перевод', '5000', 'Sinov', '31.10.2026 12:00:00'], ['перевод ', '7000', '', '31.10.2026 11:00:00']];
    const p = parseStatement(more, settings(mapping), ctx);
    expect(p.rows.filter((r) => r.errors.type === 'type').map((r) => r.source)).toEqual([9, 8]);
    expect(p).toMatchObject({ live: 7, failing: 2 });
    // One word, written two ways: its first spelling is shown.
    expect(p.typeWords.find((w) => w.key === typeKey('Перевод'))).toMatchObject({ text: 'Перевод', count: 2, direction: null, guess: null });
    const listed = new Set(p.typeWords.map((w) => w.key));
    expect(p.rows.filter((r) => waitsForWord(r, listed)).map((r) => r.source)).toEqual([9, 8]);

    const chosen = parseStatement(more, settings(mapping, { typeWords: new Map([[typeKey('Перевод'), 'out']]) }), ctx);
    expect(chosen).toMatchObject({ live: 9, failing: 0 });
    expect(chosen.rows.slice(0, 2).map((r) => r.delta)).toEqual([-700_000n, -500_000n]);
  });

  it('a row with another problem too is not one a word choice fixes', () => {
    const more = [...table, ['Перевод', 'xato', '', '31.10.2026 12:00:00'], ['Перевод', '5000', '', '31.10.2026 11:00:00']];
    const p = parseStatement(more, settings(mapping, { excluded: new Set([9]) }), ctx);
    const listed = new Set(p.typeWords.map((w) => w.key));
    // Row 8: the amount is unreadable (its word is still counted); row 9 is left out.
    expect(p.rows.find((r) => r.source === 8)!.errors).toEqual({ amount: 'invalid' });
    expect(p.rows.filter((r) => waitsForWord(r, listed))).toEqual([]);
    expect(p.typeWords.find((w) => w.text === 'Перевод')).toMatchObject({ count: 1 });
  });
});

describe('parseStatement: an empty type cell', () => {
  const table = [
    ['Sana', 'Turi', 'Summa'],
    ['01.11.2026', 'Kirim', '5000'],
    ['02.11.2026', '', '-3000'],
    ['03.11.2026', '', '4000'],
  ];
  const mapping: Mapping = ['date', 'type', 'amount'];

  it('is money out only when the amount is written negative; otherwise the row waits for a choice', () => {
    const p = parseStatement(table, settings(mapping), ctx);
    expect(p.rows.map((r) => r.delta)).toEqual([500_000n, -300_000n, null]);
    expect(p.rows[2]!.errors).toEqual({ type: 'missing' });
    expect(p.signMatters).toBe(false);
    expect(p.typeWords.find((w) => w.key === '')).toEqual({ key: '', text: '', count: 2, direction: null, guess: null });
    expect(waitsForWord(p.rows[2]!, new Set(p.typeWords.map((w) => w.key)))).toBe(true);
  });

  it('takes the direction chosen for it, over a minus too', () => {
    const p = parseStatement(table, settings(mapping, { typeWords: new Map([['', 'in']]) }), ctx);
    expect(p.rows.map((r) => r.delta)).toEqual([500_000n, 300_000n, 400_000n]);
    expect(p.failing).toBe(0);
    expect(p.typeWords.find((w) => w.key === '')).toMatchObject({ count: 2, direction: 1 });
  });

  it('is shown as out when every one of its rows is written negative', () => {
    const p = parseStatement(table, settings(mapping, { excluded: new Set([3]) }), ctx);
    expect(p.typeWords.find((w) => w.key === '')).toMatchObject({ count: 1, direction: -1 });
    expect(p.failing).toBe(0);
  });
});

describe('parseStatement: the vocabulary', () => {
  it('lists at most TYPE_WORDS_MAX words, most frequent first, ties in the order of the file', () => {
    const words = Array.from({ length: TYPE_WORDS_MAX + 6 }, (_, i) => `Amal ${i + 1}`);
    const rows = words.map((w, i) => ['01.11.2026', w, String(1000 + i)]);
    rows.push(['01.11.2026', words.at(-1)!, '1'], ['01.11.2026', words.at(-1)!, '2'], ['01.11.2026', words[9]!, '3']);
    const p = parseStatement([['Sana', 'Turi', 'Summa'], ...rows], settings(['date', 'type', 'amount']), ctx);
    expect(p.typeWords).toHaveLength(TYPE_WORDS_MAX);
    expect(p.typeWordsMore).toBe(6);
    expect(p.typeWords.slice(0, 4).map((w) => [w.text, w.count])).toEqual([
      [words.at(-1), 3],
      [words[9], 2],
      [words[0], 1],
      [words[1], 1],
    ]);
  });

  it('is empty when no type column decides the direction', () => {
    const table = [
      ['Sana', 'Turi', 'Summa'],
      ['01.11.2026', 'Kirim', '5000'],
    ];
    expect(parseStatement(table, settings(['date', null, 'amount']), ctx)).toMatchObject({ typeWords: [], typeWordsMore: 0 });
    const outIn = parseStatement([['Sana', 'Turi', 'Chiqim', 'Kirim'], ['01.11.2026', 'Kirim', '', '5000']], settings(['date', 'type', 'out', 'in']), ctx);
    expect(outIn).toMatchObject({ typeWords: [], typeWordsMore: 0, live: 1 });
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
