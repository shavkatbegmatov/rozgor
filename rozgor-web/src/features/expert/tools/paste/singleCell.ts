/**
 * Ctrl+V of one cell onto the grid: the text becomes the focused column's value (and every selected
 * row's, through the same checks as a bulk edit). Read like a typed value, and like an imported cell:
 * a date in any of the import's formats (slashed only when self-evident), "HH:MM", an amount in the
 * row's currency (its sign dropped: the grid copies expenses as negative), a name, or the note text.
 */
import type { Transaction } from '../../../../api/types';
import { currencyInfo } from '../../../../lib/money';
import { MAX_AMOUNT } from '../../model/rules';
import type { EditField, FieldValue } from '../../model/types';
import { parseAmountText, parseDateCell, parseTimeCell, toMinor } from './cells';
import type { NameIndex } from './names';

export type CellPasteError = 'invalid' | 'ambiguous' | 'unknown' | 'archived' | 'too_large';
export type CellPasteResult = { ok: true; value: FieldValue } | { ok: false; error: CellPasteError };

export function pastedValue(field: EditField, text: string, tx: Transaction, names: NameIndex, categoryKind: 'expense' | 'income' | null): CellPasteResult {
  const s = text.replace(/\r?\n$/, '');
  const fail = (error: CellPasteError): CellPasteResult => ({ ok: false, error });
  switch (field) {
    case 'date': {
      const d = parseDateCell(s, null);
      return d.ok ? { ok: true, value: d.day } : fail(d.error);
    }
    case 'time': {
      const t = parseTimeCell(s);
      return t ? { ok: true, value: t } : fail('invalid');
    }
    case 'amount':
    case 'toAmount': {
      const currency = field === 'amount' ? tx.currency : tx.toCurrency;
      const a = parseAmountText(s);
      if (!a.ok || !currency) return fail(a.ok ? 'invalid' : a.error);
      const m = toMinor(a, currencyInfo(currency).exponent);
      if (!m.ok) return fail(m.error === 'too_precise' ? 'invalid' : m.error);
      const abs = m.minor < 0n ? -m.minor : m.minor;
      // Signed types (opening, adjustment) keep the sign as written.
      const signed = field === 'amount' && (tx.type === 'opening' || tx.type === 'adjustment');
      const value = signed ? m.minor : abs;
      if (abs > BigInt(MAX_AMOUNT)) return fail('too_large');
      return { ok: true, value: Number(value) };
    }
    case 'category': {
      if (!categoryKind) return fail('invalid');
      const r = names.category(s, categoryKind);
      return r.ok ? { ok: true, value: r.id } : fail(r.error);
    }
    case 'account':
    case 'toAccount': {
      const r = names.account(s);
      return r.ok ? { ok: true, value: r.id } : fail(r.error);
    }
    case 'member': {
      const r = names.member(s);
      return r.ok ? { ok: true, value: r.id } : fail(r.error);
    }
    case 'note':
      return { ok: true, value: s };
    case 'statedBalance': {
      if (s.trim() === '') return { ok: true, value: '' };
      const a = parseAmountText(s);
      if (!a.ok) return fail(a.error);
      const m = toMinor(a, currencyInfo(tx.currency).exponent);
      if (!m.ok) return fail(m.error === 'too_precise' ? 'invalid' : m.error);
      const abs = m.minor < 0n ? -m.minor : m.minor;
      if (abs > BigInt(MAX_AMOUNT)) return fail('too_large');
      return { ok: true, value: Number(m.minor) };
    }
  }
}
