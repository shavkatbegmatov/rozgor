/**
 * Shared vocabulary of the expert workbench's pure modules (no React here).
 *
 * A grid row is identified by a RowKey that survives refetches, sorting and filtering:
 * `t<id>` for a saved transaction, `n<clientId>` for one created in the draft (phase 2 creates rows
 * locally; the model already carries them).
 */
import type { Transaction, TransactionCreate } from '../../../api/types';

export type RowKey = string;

export const serverKey = (id: number): RowKey => `t${id}`;
export const newKey = (clientId: string): RowKey => `n${clientId}`;

/** The saved transaction's id behind a key, or null for a row that exists only in the draft. */
export function idOfKey(key: RowKey): number | null {
  if (!key.startsWith('t')) return null;
  const id = Number(key.slice(1));
  return Number.isSafeInteger(id) ? id : null;
}

/** Transaction fields the workbench changes (the subset of `TransactionUpdate` it sends). */
export type PatchField =
  | 'occurredAt'
  | 'amountMinor'
  | 'toAmountMinor'
  | 'categoryId'
  | 'accountId'
  | 'toAccountId'
  | 'memberId'
  | 'note'
  | 'statedBalanceMinor';

export const PATCH_FIELDS: readonly PatchField[] = [
  'occurredAt',
  'amountMinor',
  'toAmountMinor',
  'categoryId',
  'accountId',
  'toAccountId',
  'memberId',
  'note',
  'statedBalanceMinor',
];

/** A row's changes over its saved version. Values are never null except clearing statedBalanceMinor. */
export interface Patch {
  occurredAt?: string;
  amountMinor?: number;
  toAmountMinor?: number;
  categoryId?: number;
  accountId?: number;
  toAccountId?: number;
  memberId?: number;
  note?: string;
  statedBalanceMinor?: number | null;
}

/**
 * What a cell edits. Date and time are two cells over one field (`occurredAt`), in the household's
 * time zone; the received amount of a cross-currency transfer is its own cell.
 */
export type EditField = 'date' | 'time' | 'amount' | 'toAmount' | 'category' | 'account' | 'toAccount' | 'member' | 'note' | 'statedBalance';

export const FIELD_PATCH: Record<EditField, PatchField> = {
  date: 'occurredAt',
  time: 'occurredAt',
  amount: 'amountMinor',
  toAmount: 'toAmountMinor',
  category: 'categoryId',
  account: 'accountId',
  toAccount: 'toAccountId',
  member: 'memberId',
  note: 'note',
  statedBalance: 'statedBalanceMinor',
};

/** A cell value as editors produce it: a day key, "HH:MM", minor units, an id or text. */
export type FieldValue = string | number;

/** Reads a PatchField's value from a Transaction (statedBalanceMinor lives in tx.balances). */
export function patchValue(tx: Transaction, field: PatchField): unknown {
  if (field === 'statedBalanceMinor') {
    return tx.balances.find((b) => b.accountId === tx.accountId)?.statedBalanceMinor ?? null;
  }
  return tx[field];
}

/** What a row created in the workbench can be: plain money movements only. */
export type NewType = 'expense' | 'income' | 'transfer';
export const NEW_TYPES: readonly NewType[] = ['expense', 'income', 'transfer'];

/**
 * A row created in the draft (new row, paste, split): the create body's plain fields — never a
 * receipt, a secret, a debt or a link (the batch refuses receipts; the rest belongs to the full form).
 * `amountMinor` 0 and a missing account or category mean "not filled in yet": such a row is not sent.
 */
export type NewValues = Pick<
  TransactionCreate,
  'amountMinor' | 'accountId' | 'toAccountId' | 'toAmountMinor' | 'categoryId' | 'occurredAt' | 'memberId' | 'note' | 'statedBalanceMinor' | 'toStatedBalanceMinor' | 'statedBalanceSource'
> & {
  type: NewType;
};

/** The fields a create operation carries, in a fixed order (a whitelist: nothing else is ever sent). */
export const NEW_FIELDS = [
  'type',
  'amountMinor',
  'accountId',
  'toAccountId',
  'toAmountMinor',
  'categoryId',
  'occurredAt',
  'memberId',
  'note',
  'statedBalanceMinor',
  'toStatedBalanceMinor',
  'statedBalanceSource',
] as const satisfies readonly (keyof NewValues)[];

/** The money fields move together: a change to one of them on either side is a conflict. */
export const MONEY_FIELDS: ReadonlySet<PatchField> = new Set(['amountMinor', 'toAmountMinor', 'accountId', 'toAccountId']);

export type { Transaction };
