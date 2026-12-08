import { describe, expect, it } from 'vitest';
import { accounts, categories, members, tx } from '../../model/testkit';
import { createNameIndex } from './names';
import { pastedValue } from './singleCell';

const names = createNameIndex(accounts, categories, members);
const expense = tx({ type: 'expense', amountMinor: 1_000_000 });

describe('pastedValue', () => {
  it('reads a date in the import’s formats; a slashed one only when it can be read one way', () => {
    expect(pastedValue('date', '25.11.2026', expense, names, 'expense')).toEqual({ ok: true, value: '2026-11-25' });
    expect(pastedValue('date', '2026-11-25 14:30\r\n', expense, names, 'expense')).toEqual({ ok: true, value: '2026-11-25' });
    expect(pastedValue('date', '25/11/2026', expense, names, 'expense')).toEqual({ ok: true, value: '2026-11-25' });
    expect(pastedValue('date', '05/11/2026', expense, names, 'expense')).toEqual({ ok: false, error: 'ambiguous' });
    expect(pastedValue('date', '31.11.2026', expense, names, 'expense')).toEqual({ ok: false, error: 'invalid' });
  });

  it('reads a time as HH:MM', () => {
    expect(pastedValue('time', '9:05', expense, names, 'expense')).toEqual({ ok: true, value: '09:05' });
    expect(pastedValue('time', '25:00', expense, names, 'expense')).toEqual({ ok: false, error: 'invalid' });
  });

  it('an amount in the row’s currency, its sign dropped — except on a signed type', () => {
    expect(pastedValue('amount', '-61 500', expense, names, 'expense')).toEqual({ ok: true, value: 6_150_000 });
    expect(pastedValue('amount', '61 500,50 soʻm', expense, names, 'expense')).toEqual({ ok: true, value: 6_150_050 });
    expect(pastedValue('amount', '-15 000', tx({ type: 'adjustment' }), names, null)).toEqual({ ok: true, value: -1_500_000 });
    expect(pastedValue('amount', '1,5,5', expense, names, 'expense')).toMatchObject({ ok: false });
    expect(pastedValue('amount', '99 999 999 999 999', expense, names, 'expense')).toEqual({ ok: false, error: 'too_large' });
    // Only a transfer between currencies has a received amount.
    expect(pastedValue('toAmount', '100', expense, names, 'expense')).toEqual({ ok: false, error: 'invalid' });
  });

  it('a name: category of the row’s kind, account, member; never a guess between two', () => {
    expect(pastedValue('category', 'oziq-ovqat · non', expense, names, 'expense')).toEqual({ ok: true, value: 11 });
    expect(pastedValue('category', 'Maosh', expense, names, 'expense')).toEqual({ ok: false, error: 'unknown' });
    expect(pastedValue('category', 'Non', tx({ type: 'transfer' }), names, null)).toEqual({ ok: false, error: 'invalid' });
    expect(pastedValue('account', 'karta', expense, names, 'expense')).toEqual({ ok: true, value: 2 });
    expect(pastedValue('account', 'Eski karta', expense, names, 'expense')).toEqual({ ok: false, error: 'archived' });
    expect(pastedValue('member', 'JASUR', expense, names, 'expense')).toEqual({ ok: true, value: 2 });
  });

  it('a note as it is, without the line break a spreadsheet copy ends with', () => {
    expect(pastedValue('note', 'bozordan  non\n', expense, names, 'expense')).toEqual({ ok: true, value: 'bozordan  non' });
  });
});
