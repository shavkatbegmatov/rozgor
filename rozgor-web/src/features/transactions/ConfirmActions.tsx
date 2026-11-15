import { useState } from 'react';
import { useConfirmTransaction } from '../../api/debts';
import { ApiError } from '../../api/errors';
import type { Transaction } from '../../api/types';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { ConfirmDialog } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { transactionTitle, useLookups, type Lookups } from './lookups';

/** Tasdiqlash / Rad etish for a transaction that waits for me. Rejecting asks first. */
export function ConfirmActions({ tx, compact, onDecidedElsewhere }: { tx: Transaction; compact?: boolean; onDecidedElsewhere?: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const lookups = useLookups();
  const confirm = useConfirmTransaction(household.id);
  const [asking, setAsking] = useState(false);
  const title = transactionLabel(tx, lookups, t);
  const decide = (accept: boolean) =>
    void confirm.mutateAsync({ id: tx.id, accept }).then(
      () => {
        haptic(accept ? 'success' : 'warning');
        setAsking(false);
      },
      (error: unknown) => {
        haptic('error');
        // Already decided (409): the hook refetches, so these buttons go away with the stale state;
        // the parent keeps saying why.
        if (error instanceof ApiError && error.code === 'conflict') {
          setAsking(false);
          onDecidedElsewhere?.();
        }
      },
    );
  const conflict = confirm.error instanceof ApiError && confirm.error.code === 'conflict';
  // A parent that explains a 409 itself (it outlives these buttons) gets no second copy here.
  const failure = !confirm.error || (conflict && onDecidedElsewhere) ? null : t(conflict ? 'confirm.err.decided' : errorKey(confirm.error));
  return (
    <div className={compact ? 'flex flex-col gap-2' : 'flex flex-col gap-2 rounded-xl bg-surface px-4 py-3'}>
      {!compact ? <p className="text-[14px] text-ink-muted">{t('confirm.awaitingYou')}</p> : null}
      <div className="flex gap-2">
        <Button className="flex-1" loading={confirm.isPending && confirm.variables?.accept === true} disabled={confirm.isPending} onClick={() => decide(true)} aria-label={t('confirm.acceptLabel', { title })}>
          {t('confirm.accept')}
        </Button>
        <Button variant="danger" className="flex-1" disabled={confirm.isPending} onClick={() => setAsking(true)} aria-label={t('confirm.rejectLabel', { title })}>
          {t('confirm.reject')}
        </Button>
      </div>
      {failure && !asking ? (
        <p role="alert" className="text-[13px] text-danger">
          {failure}
        </p>
      ) : null}
      <ConfirmDialog
        open={asking}
        title={t('confirm.rejectTitle')}
        body={t('confirm.rejectBody', { name: lookups.member(tx.createdBy)?.displayName ?? '…' })}
        confirmLabel={t('confirm.reject')}
        loading={confirm.isPending}
        error={asking ? failure : null}
        onCancel={() => setAsking(false)}
        onConfirm={() => decide(false)}
      />
    </div>
  );
}

/** Short label of a transaction for button names: its title and amount. */
function transactionLabel(tx: Transaction, lookups: Lookups, t: ReturnType<typeof useT>['t']): string {
  return `${transactionTitle(tx, lookups, t)}, ${formatMoney(tx.amountMinor, tx.currency)}`;
}
