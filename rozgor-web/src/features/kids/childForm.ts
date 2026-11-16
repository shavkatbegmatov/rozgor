/**
 * The child's entry form — rules and request bodies as pure functions (contract: "Bolaning yozish
 * qoidalari"): expense, income, or a transfer between their own accounts; never a member, debt, fee
 * or utility link.
 */
import type { ReactNode } from 'react';
import type { Account, TransactionCreate } from '../../api/types';
import type { MessageKey } from '../../i18n';
import { minorToNumber, parseAmount } from '../../lib/amount';
import { receiptLinesFit } from '../../lib/receipt';

export type ChildType = 'expense' | 'income' | 'transfer';

export interface ChildFormState {
  type: ChildType;
  amount: string;
  categoryId: number | null;
  accountId: number | null;
  toAccountId: number | null;
  note: string;
}

/** What a bank message or a receipt brings to the child's form (see transactions/SmartDraft). */
export interface ChildDraft {
  clientId?: string;
  receiptRef?: string;
  /** The receipt's lines fetched from the tax system (with receiptRef). */
  receiptItems?: TransactionCreate['receiptItems'];
  /** A receipt's content fetched after the form opened: merged in (see transactions/SmartDraft). */
  prefill?: { amount: string; note: string };
  occurredAt?: string | null;
  lockType?: boolean;
  notices?: ReactNode;
  /** The draft's currency: only accounts in it are offered (never the same digits in another). */
  currency?: string;
}

export type ChildField = 'amount' | 'category' | 'account' | 'toAccount';
type ChildErrors = Partial<Record<ChildField, MessageKey>>;

/** The form's rules (contract: a child records expense, income, or a transfer between their own accounts). */
export function validateChildForm(state: ChildFormState, wallet: readonly Account[]): { errors: ChildErrors; amountMinor: number | null } {
  const errors: ChildErrors = {};
  const account = wallet.find((a) => a.id === state.accountId);
  const parsed = parseAmount(state.amount, account?.currency ?? 'UZS');
  let amountMinor: number | null = null;
  if (!parsed.ok) errors.amount = parsed.error === 'empty' ? 'tx.err.amountRequired' : parsed.error === 'too_precise' ? 'amount.err.tooPrecise' : parsed.error === 'too_large' ? 'amount.err.tooLarge' : 'amount.err.invalid';
  else if (parsed.minor <= 0n) errors.amount = 'amount.err.positive';
  else amountMinor = minorToNumber(parsed.minor);
  if (!account) errors.account = 'tx.err.accountRequired';
  if (state.type !== 'transfer' && state.categoryId === null) errors.category = 'tx.err.categoryRequired';
  if (state.type === 'transfer') {
    const to = wallet.find((a) => a.id === state.toAccountId);
    if (!to) errors.toAccount = 'tx.err.toAccountRequired';
    else if (to.id === state.accountId) errors.toAccount = 'tx.err.sameAccount';
    else if (account && to.currency !== account.currency) errors.toAccount = 'kids.err.currency';
  }
  return { errors, amountMinor: Object.keys(errors).length === 0 ? amountMinor : null };
}

/** A new body: only the child's own accounts, no member, debt, fee or utility link (the contract's 403s). */
export function buildChildBody(state: ChildFormState, amountMinor: number, clientId: string, draft?: ChildDraft, now = new Date()): TransactionCreate {
  const body: TransactionCreate = {
    type: state.type,
    amountMinor,
    accountId: state.accountId!,
    occurredAt: draft?.occurredAt ?? now.toISOString(),
    clientId,
  };
  if (state.type === 'transfer') body.toAccountId = state.toAccountId!;
  else body.categoryId = state.categoryId!;
  const note = state.note.trim();
  if (note) body.note = note;
  if (draft?.receiptRef && state.type === 'expense') {
    body.receiptRef = draft.receiptRef;
    if (draft.receiptItems?.length && receiptLinesFit(amountMinor, draft.receiptItems)) body.receiptItems = draft.receiptItems;
  }
  return body;
}
