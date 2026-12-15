/**
 * Pure per-row balance presentation and draft projection for Expert mode.
 *
 * Server rows carry exact post-transaction balances (`Transaction.balances`). In Reconcile mode the
 * authoritative statement projection (`Reconciliation`) supplies values for the reconciled account;
 * in regular grid mode we preserve server values for untouched accounts and project (`≈`) running
 * balances on any account whose draft alters money, account, or timestamp.
 */
import type { Account, Transaction, TransactionAccountBalance, TransactionBalanceSource, TransactionBalanceStatus, TransactionBalanceVerifiedVia } from '../../../api/types';
import type { Reconciliation } from '../tools/reconcile';
import type { GridRow } from './draft';
import { accountDelta } from './marks';
import type { PatchField, RowKey } from './types';

export const BALANCE_STATUSES: readonly TransactionBalanceStatus[] = ['broken', 'mismatch', 'verified', 'matched', 'auto'];

export interface ProjectedBalance {
  accountId: number;
  currency: string;
  value: bigint;
  projected: boolean;
  status: TransactionBalanceStatus;
  statedBalanceMinor: bigint | null;
  statedSource: TransactionBalanceSource | null;
  diffMinor: bigint | null;
  verifiedAt: string | null;
  verifiedBalanceMinor: bigint | null;
  verifiedVia: TransactionBalanceVerifiedVia | null;
  /** Number of additional touched accounts on the row (e.g. 1 for a transfer when both legs exist). */
  extraAccounts: number;
}

const PROJECTION_FIELDS: ReadonlySet<PatchField> = new Set(['amountMinor', 'toAmountMinor', 'accountId', 'toAccountId', 'occurredAt']);

function draftAffectsAccount(row: GridRow, accountId: number): boolean {
  if (row.isNew) return accountDelta(row.tx, accountId) !== 0n;
  if (row.deleted || row.cascade) return !!row.saved && accountDelta(row.saved, accountId) !== 0n;
  if (row.changed.size === 0) return false;
  for (const f of row.changed) {
    if (PROJECTION_FIELDS.has(f)) return true;
  }
  return false;
}

function rederiveStatus(
  ledgerBal: bigint,
  stated: bigint | null,
  verifiedAt: string | null,
  verifiedBal: bigint | null,
  cpState: string | null,
): { status: TransactionBalanceStatus; diffMinor: bigint | null } {
  const rowBroken = verifiedAt !== null && verifiedBal !== null && verifiedBal !== ledgerBal;
  const rowOK = verifiedAt !== null && verifiedBal !== null && verifiedBal === ledgerBal;
  const cpBroken = cpState !== null && cpState !== 'ok';
  const cpOK = cpState !== null && cpState === 'ok';
  const statedMismatch = stated !== null && stated !== ledgerBal;

  const status: TransactionBalanceStatus =
    rowBroken || cpBroken ? 'broken' : statedMismatch ? 'mismatch' : rowOK || cpOK ? 'verified' : stated !== null ? 'matched' : 'auto';
  const diffMinor = stated !== null ? stated - ledgerBal : rowBroken && verifiedBal !== null ? verifiedBal - ledgerBal : null;
  return { status, diffMinor };
}

function toProjected(b: TransactionAccountBalance, extraAccounts: number): ProjectedBalance {
  return {
    accountId: b.accountId,
    currency: b.currency,
    value: BigInt(b.balanceAfterMinor),
    projected: false,
    status: b.status,
    statedBalanceMinor: b.statedBalanceMinor !== null ? BigInt(b.statedBalanceMinor) : null,
    statedSource: b.statedSource,
    diffMinor: b.diffMinor !== null ? BigInt(b.diffMinor) : null,
    verifiedAt: b.verifiedAt,
    verifiedBalanceMinor: b.verifiedBalanceMinor !== null ? BigInt(b.verifiedBalanceMinor) : null,
    verifiedVia: b.verifiedVia,
    extraAccounts,
  };
}

/** Picks the primary balance entry to display for a row (prefers `preferredAccountId` if present). */
export function pickRowBalance(tx: Pick<Transaction, 'balances'>, preferredAccountId: number | null): TransactionAccountBalance | null {
  if (tx.balances.length === 0) return null;
  if (preferredAccountId !== null) {
    const match = tx.balances.find((b) => b.accountId === preferredAccountId);
    if (match) return match;
  }
  return tx.balances[0] ?? null;
}

/** True when the row leaves any non-overdraft (`!allowNegative`) account below zero. */
export function hasNegativeDebitBalance(row: GridRow, accountOf: (id: number) => Pick<Account, 'allowNegative'> | undefined): boolean {
  return row.tx.balances.some((b) => b.balanceAfterMinor < 0 && !accountOf(b.accountId)?.allowNegative);
}
/** Worst balance status across the row's accounts, for filtering and facets. */
export function balanceFacet(row: GridRow): TransactionBalanceStatus {
  const list = row.tx.balances;
  if (list.length === 0) return 'auto';
  for (const s of BALANCE_STATUSES) {
    if (list.some((b) => b.status === s)) return s;
  }
  return 'auto';
}

function touchesAccount(tx: Transaction | null, accountId: number): boolean {
  return !!tx && (tx.accountId === accountId || tx.toAccountId === accountId);
}

function sortRowsChrono(rows: readonly GridRow[]): GridRow[] {
  return [...rows].sort((a, b) => {
    const ta = Date.parse(a.tx.occurredAt);
    const tb = Date.parse(b.tx.occurredAt);
    if (ta !== tb) return ta - tb;
    const ia = a.id ?? Number.MAX_SAFE_INTEGER;
    const ib = b.id ?? Number.MAX_SAFE_INTEGER;
    if (ia !== ib) return ia - ib;
    return a.key < b.key ? -1 : a.key > b.key ? 1 : 0;
  });
}

/**
 * Computes the `Qoldiq` cell data for every row in the grid, unifying regular mode and Reconcile
 * mode.
 */
export function projectGridBalances(
  rows: readonly GridRow[],
  rec: Reconciliation | null,
  preferredAccountId: number | null,
  currencyOf: (accountId: number) => string,
): Map<RowKey, ProjectedBalance> {
  const out = new Map<RowKey, ProjectedBalance>();
  if (rec !== null) {
    const cur = currencyOf(rec.accountId);
    for (const row of rows) {
      const cell = rec.balances.get(row.key);
      if (!cell) continue;
      const b = row.tx.balances.find((x) => x.accountId === rec.accountId) ?? null;
      const cpMark = row.saved?.reconciled.find((m) => m.accountId === rec.accountId) ?? null;
      const stated = b?.statedBalanceMinor !== null && b?.statedBalanceMinor !== undefined ? BigInt(b.statedBalanceMinor) : null;
      const verBal = b?.verifiedBalanceMinor !== null && b?.verifiedBalanceMinor !== undefined ? BigInt(b.verifiedBalanceMinor) : null;
      const derived = cell.projected || !b ? rederiveStatus(cell.value, stated, b?.verifiedAt ?? null, verBal, cpMark?.state ?? null) : { status: b.status, diffMinor: b.diffMinor !== null ? BigInt(b.diffMinor) : null };
      out.set(row.key, {
        accountId: rec.accountId,
        currency: b?.currency ?? cur,
        value: cell.value,
        projected: cell.projected,
        status: derived.status,
        statedBalanceMinor: stated,
        statedSource: b?.statedSource ?? null,
        diffMinor: derived.diffMinor,
        verifiedAt: b?.verifiedAt ?? null,
        verifiedBalanceMinor: verBal,
        verifiedVia: b?.verifiedVia ?? null,
        extraAccounts: 0,
      });
    }
    return out;
  }

  // Detect accounts touched by draft edits that shift running balances.
  const dirtyAccounts = new Set<number>();
  for (const row of rows) {
    if (row.tx.accountId !== null && draftAffectsAccount(row, row.tx.accountId)) dirtyAccounts.add(row.tx.accountId);
    if (row.tx.toAccountId !== null && draftAffectsAccount(row, row.tx.toAccountId)) dirtyAccounts.add(row.tx.toAccountId);
    if (row.saved?.accountId !== null && row.saved?.accountId !== undefined && draftAffectsAccount(row, row.saved.accountId)) dirtyAccounts.add(row.saved.accountId);
    if (row.saved?.toAccountId !== null && row.saved?.toAccountId !== undefined && draftAffectsAccount(row, row.saved.toAccountId)) dirtyAccounts.add(row.saved.toAccountId);
  }

  const projectedByAcc = new Map<number, Map<RowKey, bigint>>();
  for (const accId of dirtyAccounts) {
    const ordered = sortRowsChrono(rows.filter((r) => touchesAccount(r.tx, accId) || touchesAccount(r.saved, accId)));
    // Find the first saved row on accId to anchor opening running balance before these loaded rows.
    const anchor = ordered.find((r) => r.saved !== null && r.saved.balances.some((b) => b.accountId === accId));
    let running = 0n;
    if (anchor?.saved) {
      const sb = anchor.saved.balances.find((b) => b.accountId === accId)!;
      running = BigInt(sb.balanceAfterMinor) - accountDelta(anchor.saved, accId);
    }
    const perRow = new Map<RowKey, bigint>();
    for (const r of ordered) {
      const delta = r.deleted || r.cascade ? 0n : accountDelta(r.tx, accId);
      running += delta;
      perRow.set(r.key, running);
    }
    projectedByAcc.set(accId, perRow);
  }

  for (const row of rows) {
    if (row.deleted || row.cascade) continue;
    const picked = pickRowBalance(row.tx, preferredAccountId);
    const accId = picked?.accountId ?? row.tx.accountId;
    if (accId === null || (row.tx.type !== 'expense' && row.tx.type !== 'income' && row.tx.type !== 'transfer' && row.tx.type !== 'opening' && row.tx.type !== 'adjustment' && row.tx.type !== 'debt_out' && row.tx.type !== 'debt_in')) {
      continue;
    }
    const extraAccounts = Math.max(0, row.tx.balances.length - 1);
    const projVal = projectedByAcc.get(accId)?.get(row.key);
    if (projVal !== undefined) {
      const serverVal = picked ? BigInt(picked.balanceAfterMinor) : null;
      const isProjected = serverVal === null || serverVal !== projVal || row.isNew;
      const stated = picked?.statedBalanceMinor !== null && picked?.statedBalanceMinor !== undefined ? BigInt(picked.statedBalanceMinor) : null;
      const verBal = picked?.verifiedBalanceMinor !== null && picked?.verifiedBalanceMinor !== undefined ? BigInt(picked.verifiedBalanceMinor) : null;
      const cpMark = row.saved?.reconciled.find((m) => m.accountId === accId) ?? null;
      const derived = isProjected || !picked
        ? rederiveStatus(projVal, stated, picked?.verifiedAt ?? null, verBal, cpMark?.state ?? null)
        : { status: picked.status, diffMinor: picked.diffMinor !== null ? BigInt(picked.diffMinor) : null };
      out.set(row.key, {
        accountId: accId,
        currency: picked?.currency ?? currencyOf(accId),
        value: projVal,
        projected: isProjected,
        status: derived.status,
        statedBalanceMinor: stated,
        statedSource: picked?.statedSource ?? null,
        diffMinor: derived.diffMinor,
        verifiedAt: picked?.verifiedAt ?? null,
        verifiedBalanceMinor: verBal,
        verifiedVia: picked?.verifiedVia ?? null,
        extraAccounts,
      });
    } else if (picked) {
      out.set(row.key, toProjected(picked, extraAccounts));
    }
  }
  return out;
}
