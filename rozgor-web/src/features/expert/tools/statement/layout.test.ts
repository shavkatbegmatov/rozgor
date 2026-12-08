import { describe, expect, it } from 'vitest';
import { detectHeader, fieldOfHeader, guessMapping, initialLayout, mappingGaps, setColumn } from './layout';

// Synthetic statements only: no real bank, no real account.

describe('fieldOfHeader', () => {
  it.each([
    ['Sana', 'date'],
    ['Дата операции', 'date'],
    ['Дата и время', 'date'],
    ['Vaqt', 'time'],
    ['Время', 'time'],
    ['Summa', 'amount'],
    ['Сумма операции (UZS)', 'amount'],
    ['Сумма списания', 'out'],
    ['Сумма зачисления', 'in'],
    ['Chiqim', 'out'],
    ['Kirim', 'in'],
    ['Debit', 'out'],
    ['Credit', 'in'],
    ['Дебет', 'out'],
    ['Кредит', 'in'],
    ['Qoldiq', 'balance'],
    ['Остаток после операции', 'balance'],
    ['Balance', 'balance'],
    ['Izoh', 'note'],
    ['Назначение платежа', 'note'],
    ['Описание', 'note'],
    ['Merchant', 'note'],
    ['Valyuta', 'currency'],
    ['Тип операции', 'type'],
    ['Код операции', null],
    ['Номер карты', null],
    ['№', null],
    ['', null],
  ])('%s → %s', (text, field) => {
    expect(fieldOfHeader(text)).toBe(field);
  });

  it('reads Cyrillic Uzbek and apostrophe spellings', () => {
    expect(fieldOfHeader('Сана')).toBe('date');
    expect(fieldOfHeader('Қолдиқ')).toBe('balance');
    expect(fieldOfHeader('Yoʻnalish')).toBe('type');
  });
});

describe('detectHeader', () => {
  it('finds the header below title lines', () => {
    const table = [
      ['Hisob koʻchirmasi', '', '', '', ''],
      ['Davr: 01.11.2026 — 30.11.2026', '', '', '', ''],
      ['Sana', 'Vaqt', 'Summa', 'Qoldiq', 'Izoh'],
      ['01.11.2026', '10:15', '-45000', '955000', 'Non'],
    ];
    expect(detectHeader(table)).toEqual({ row: 2, mapping: ['date', 'time', 'amount', 'balance', 'note'] });
  });

  it('keeps one column per field, notes may repeat', () => {
    const table = [['Дата', 'Дата валютирования', 'Сумма', 'Описание', 'Контрагент']];
    expect(detectHeader(table)!.mapping).toEqual(['date', null, 'amount', 'note', 'note']);
  });

  it('does not take a data row for a header', () => {
    expect(detectHeader([['01.11.2026', '45000', 'Non']])).toBeNull();
  });

  it('needs a date or an amount among at least two fields', () => {
    expect(detectHeader([['Izoh', 'Valyuta']])).toBeNull();
  });
});

describe('initialLayout', () => {
  it('reads the canonical layouts', () => {
    expect(initialLayout([['sana', 'vaqt', 'summa', 'qoldiq', 'izoh']])).toEqual({ headerRow: 0, mapping: ['date', 'time', 'amount', 'balance', 'note'] });
    expect(initialLayout([['sana', 'vaqt', 'kirim', 'chiqim', 'qoldiq', 'izoh']])).toEqual({ headerRow: 0, mapping: ['date', 'time', 'in', 'out', 'balance', 'note'] });
  });

  it('guesses from content when there is no header', () => {
    const table = [
      ['01.11.2026', '45000', '', '955000', 'Non'],
      ['02.11.2026', '', '200000', '1155000', 'Maosh'],
      ['03.11.2026', '15000', '', '1140000', 'Taksi'],
      ['04.11.2026', '5000', '', '1135000', 'Suv'],
    ];
    expect(initialLayout(table)).toEqual({ headerRow: null, mapping: ['date', 'out', 'in', 'balance', 'note'] });
  });
});

describe('guessMapping', () => {
  it('tells out from in by the balance chain', () => {
    // The left column is money in here: only that reading makes the balance run.
    const rows = [
      ['01.11.2026', '200000', '', '1200000'],
      ['02.11.2026', '', '50000', '1150000'],
      ['03.11.2026', '', '25000', '1125000'],
      ['04.11.2026', '10000', '', '1135000'],
    ];
    expect(guessMapping(rows)).toEqual(['date', 'in', 'out', 'balance']);
  });

  it('finds a signed amount and its balance, skips a running number', () => {
    const rows = [
      ['1', '01.11.2026', '10:00', '-45000', '955000', 'Non'],
      ['2', '01.11.2026', '12:30', '-5000', '950000', 'Suv'],
      ['3', '02.11.2026', '09:00', '100000', '1050000', 'Qaytim'],
    ];
    expect(guessMapping(rows)).toEqual([null, 'date', 'time', 'amount', 'balance', 'note']);
  });

  it('takes a currency and a type column', () => {
    const rows = [
      ['01.11.2026', 'UZS', 'xarajat', '45000'],
      ['02.11.2026', 'UZS', 'daromad', '100000'],
    ];
    expect(guessMapping(rows)).toEqual(['date', 'currency', 'type', 'amount']);
  });
});

describe('setColumn and mappingGaps', () => {
  it('moves a single field, keeps notes', () => {
    expect(setColumn(['date', 'amount', null], 2, 'amount')).toEqual(['date', null, 'amount']);
    expect(setColumn(['note', null], 1, 'note')).toEqual(['note', 'note']);
    expect(setColumn(['date', 'amount'], 0, null)).toEqual([null, 'amount']);
  });

  it('says what is missing', () => {
    expect(mappingGaps(['date', 'amount'])).toEqual({ date: false, amount: false });
    expect(mappingGaps(['date', 'out'])).toEqual({ date: false, amount: false });
    expect(mappingGaps(['note'])).toEqual({ date: true, amount: true });
  });
});
