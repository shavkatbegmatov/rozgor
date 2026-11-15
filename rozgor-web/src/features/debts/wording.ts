/**
 * Internal debts: who owes whom, from the viewer's side. Separate from model.ts so the transaction
 * form (in the initial bundle) can describe a loan's outcome without pulling in the debt screens' code.
 * Sign (contract, Debt.balanceMinor): > 0 means member B owes member A, < 0 means A owes B.
 */
import type { Debt } from '../../api/types';
import type { MessageKey, Params } from '../../i18n';
import { formatMoney, toMinor } from '../../lib/money';

type T = (key: MessageKey, params?: Params) => string;

export interface InternalPosition {
  debtorId: number;
  creditorId: number;
  /** Always ≥ 0. */
  amount: bigint;
}

/** null for a settled pair (balance 0) or a malformed row. */
export function internalPosition(debt: Pick<Debt, 'memberAId' | 'memberBId' | 'balanceMinor'>): InternalPosition | null {
  const balance = toMinor(debt.balanceMinor) ?? 0n;
  if (debt.memberAId === null || debt.memberBId === null || balance === 0n) return null;
  return balance > 0n
    ? { debtorId: debt.memberBId, creditorId: debt.memberAId, amount: balance }
    : { debtorId: debt.memberAId, creditorId: debt.memberBId, amount: -balance };
}

/**
 * "Dilnoza sizga 300 000 soʻm qarzdor" / "Siz Dilnozaga 300 000 soʻm qarzdorsiz" /
 * "Jasur Onamga … qarzdor" (viewer not in the pair) / "Jasur bilan hisob-kitob teng".
 * A creditor's name that cannot take an ending ("Дилноза", "Onam ❤️") gets the `.plain` sentence
 * ("Siz qarzdorsiz: 300 000 soʻm. Qarz egasi — Дилноза"); see translate.
 */
export function internalWording(
  debt: Pick<Debt, 'memberAId' | 'memberBId' | 'balanceMinor' | 'currency'>,
  viewerId: number,
  nameOf: (memberId: number | null) => string,
  t: T,
): string {
  const position = internalPosition(debt);
  if (!position) {
    const other = debt.memberAId === viewerId ? debt.memberBId : debt.memberBId === viewerId ? debt.memberAId : null;
    if (other !== null) return t('internal.settledWith', { name: nameOf(other) });
    return t('internal.settled', { a: nameOf(debt.memberAId), b: nameOf(debt.memberBId) });
  }
  const amount = formatMoney(position.amount, debt.currency);
  if (position.creditorId === viewerId) return t('internal.owesYou', { name: nameOf(position.debtorId), amount });
  if (position.debtorId === viewerId) return t('internal.youOwe', { name: nameOf(position.creditorId), amount });
  return t('internal.owes', { debtor: nameOf(position.debtorId), creditor: nameOf(position.creditorId), amount });
}

