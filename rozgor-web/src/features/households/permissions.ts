import type { Role, TransactionType } from '../../api/types';

/**
 * The contract's role table (docs/openapi.yaml header). The server enforces it; the UI uses the
 * same table so it never offers an action that would come back 403.
 *
 *   ledger.read      — accounts, categories, transactions, summary
 *   tx.write         — create, edit, delete transactions
 *   ledger.manage    — accounts and categories
 *   household.manage — members, invites, household settings
 *   utilities.manage — properties, utility services and recurring rules (phase 3: owner, adult).
 *                      Reading them is ledger.read; readings, payments and skipping are tx.write.
 *                      Pocket-money rules: the same owner/adult set manages them *and* pays and
 *                      skips their due dates; reading them is ledger.read.
 *   plan.manage      — budgets and savings goals (phase 4: owner, adult). Reading them, analytics and
 *                      the CSV export are ledger.read; the full household copy and the Telegram group
 *                      settings are household.manage (owner only).
 *   wallet.own       — phase 6, children's mode: only the child's own wallet (their accounts, the
 *                      transactions touching them, the goals on them). A child has none of the above:
 *                      the child app (features/kids) is a separate shell built on this one capability.
 *   smart.entry      — phase 6: drafts from a bank message or a receipt QR (parseBankMessage,
 *                      parseReceipt) and offline entry — whoever records transactions, and a child
 *                      for their own wallet.
 *   expert           — expert mode: the desktop workbench over many transactions, its batch save
 *                      and the bank statement's note rules (applyTransactionBatch, …/statement-rules:
 *                      owner, adult). The account statement it also reads is ledger.read.
 */
export type Capability =
  | 'ledger.read'
  | 'tx.write'
  | 'ledger.manage'
  | 'household.manage'
  | 'utilities.manage'
  | 'plan.manage'
  | 'wallet.own'
  | 'smart.entry'
  | 'expert';

const TABLE: Record<Role, readonly Capability[]> = {
  owner: ['ledger.read', 'tx.write', 'ledger.manage', 'household.manage', 'utilities.manage', 'plan.manage', 'smart.entry', 'expert'],
  adult: ['ledger.read', 'tx.write', 'ledger.manage', 'utilities.manage', 'plan.manage', 'smart.entry', 'expert'],
  proxy: ['ledger.read', 'tx.write', 'smart.entry'],
  viewer: ['ledger.read'],
  child: ['wallet.own', 'smart.entry'],
};

export function can(role: Role, capability: Capability): boolean {
  return TABLE[role].includes(capability);
}

/**
 * Records transactions in the household: `tx.write`, or a child into their own wallet (the server's
 * access.WriteWallet). The evening reminder goes only to someone who records somewhere.
 */
export function recordsTransactions(role: Role): boolean {
  return can(role, 'tx.write') || can(role, 'wallet.own');
}

/**
 * Editing or deleting one transaction: `tx.write`, and for the system rows `opening` / `adjustment`
 * also `ledger.manage` (contract: a proxy records transactions but does not touch balance entries).
 */
export function canEditTransaction(role: Role, type: TransactionType): boolean {
  if (!can(role, 'tx.write')) return false;
  return type === 'opening' || type === 'adjustment' ? can(role, 'ledger.manage') : true;
}

/**
 * A child edits and deletes only what they entered themselves, and only plain movements of their
 * own wallet (contract: "Bolaning yozish qoidalari").
 */
export function childCanEdit(tx: { createdBy: number; type: TransactionType }, myMemberId: number): boolean {
  return tx.createdBy === myMemberId && (tx.type === 'expense' || tx.type === 'income' || tx.type === 'transfer');
}

/**
 * Roles a member can be given (contract: updateMember). Virtual members are adult or child only;
 * real members any role (child since phase 6).
 */
export function assignableRoles(isVirtual: boolean): Role[] {
  return isVirtual ? ['adult', 'child'] : ['owner', 'adult', 'proxy', 'viewer', 'child'];
}

/** Invite roles (contract: createInvite). */
export const INVITE_ROLES = ['adult', 'proxy', 'viewer', 'child'] as const;
