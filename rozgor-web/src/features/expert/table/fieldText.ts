/**
 * A field as editable text and back: "14.11.2026", "09:30", "150 000,50" — what the grid's editors
 * and the inspector's fields show and accept.
 */
import type { Transaction } from '../../../api/types';
import { minorToInput, parseAmount } from '../../../lib/amount';
import { dayKey } from '../../../lib/dates';
import { fieldValue } from '../model/rules';
import { formatDayInput, parseDateInput, parseTimeInput } from '../model/parse';
import type { EditField, FieldValue } from '../model/types';
import type { ExpertT } from '../i18n';

export const amountFields: readonly EditField[] = ['amount', 'toAmount', 'statedBalance'];

export function initialText(tx: Transaction, field: EditField, timezone: string): string {
  const value = fieldValue(tx, field, timezone);
  if (value === null) return '';
  switch (field) {
    case 'date':
      return formatDayInput(String(value));
    case 'amount':
    case 'statedBalance':
      return minorToInput(Number(value), tx.currency);
    case 'toAmount':
      return minorToInput(Number(value), tx.toCurrency ?? tx.currency);
    default:
      return String(value);
  }
}

/** Typed text → the field's value, or the reason it is not one. */
export function parseText(tx: Transaction, field: EditField, text: string, timezone: string, t: ExpertT): { ok: true; value: FieldValue } | { ok: false; error: string } {
  switch (field) {
    case 'date': {
      const day = parseDateInput(text, dayKey(tx.occurredAt, timezone));
      return day ? { ok: true, value: day } : { ok: false, error: t('expert.err.date') };
    }
    case 'time': {
      const time = parseTimeInput(text);
      return time ? { ok: true, value: time } : { ok: false, error: t('expert.err.time') };
    }
    case 'amount':
    case 'toAmount': {
      const currency = field === 'toAmount' ? (tx.toCurrency ?? tx.currency) : tx.currency;
      const signed = field === 'amount' && (tx.type === 'opening' || tx.type === 'adjustment');
      const parsed = parseAmount(text, currency, { allowNegative: signed });
      if (!parsed.ok) {
        if (parsed.error === 'too_large') return { ok: false, error: t('expert.err.too_large') };
        if (parsed.error === 'negative' || parsed.error === 'empty') return { ok: false, error: t('expert.err.amount_positive') };
        return { ok: false, error: t('expert.err.invalid') };
      }
      return { ok: true, value: Number(parsed.minor) };
    }
    case 'statedBalance': {
      if (text.trim() === '') return { ok: true, value: '' };
      const parsed = parseAmount(text, tx.currency, { allowNegative: true });
      if (!parsed.ok) {
        if (parsed.error === 'too_large') return { ok: false, error: t('expert.err.too_large') };
        return { ok: false, error: t('expert.err.invalid') };
      }
      return { ok: true, value: Number(parsed.minor) };
    }
    default:
      return { ok: true, value: text };
  }
}
