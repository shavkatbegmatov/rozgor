/**
 * What a grid cell shows. Money in is green with "+", money out plain with "−" (the sign carries the
 * meaning without colour); empty cells stay empty; a sealed secret shows its lock. The type is a small
 * mark — a tint per kind (expense, income, transfer, debt, balance), an icon for the direction and a
 * short word — with the full name as its tooltip. A personal account names its owner, dimmed.
 */
import { memo } from 'react';
import {
  ArrowDownLeft,
  ArrowLeftRight,
  ArrowUpRight,
  CircleAlert,
  CircleCheck,
  CircleDashed,
  Clock,
  Contrast,
  Equal,
  EyeOff,
  FileText,
  Flag,
  HandCoins,
  Lock,
  Percent,
  Plus,
  Receipt,
  Repeat,
  Scale,
  Trash2,
  TriangleAlert,
  Zap,
  type LucideIcon,
} from 'lucide-react';
import type { AccountCheckpointStatus, TransactionBalanceStatus, TransactionType } from '../../../api/types';
import { formatMoney } from '../../../lib/money';
import { accountOwner, direction } from '../model/arrange';
import type { ProjectedBalance } from '../model/balances';
import type { ColumnId } from '../model/columns';
import type { GridRow } from '../model/draft';
import { linkKinds, type LinkKind } from '../model/filter';
import type { RowMarks } from '../model/marks';
import { isSealed } from '../model/rules';
import { onlyMoved } from './markText';
import type { RowStatus } from './status';
import { cx } from '../ui/cx';
import { cellText, type FormatContext } from './format';

const LINK_ICON: Record<LinkKind, LucideIcon> = {
  debt: HandCoins,
  utility: Zap,
  receipt: Receipt,
  recurring: Repeat,
  pending: Clock,
  secret: EyeOff,
  fee: Percent,
};

type Kind = 'expense' | 'income' | 'transfer' | 'debt' | 'balance';

const TYPE_MARK: Record<TransactionType, { kind: Kind; icon: LucideIcon }> = {
  expense: { kind: 'expense', icon: ArrowUpRight },
  income: { kind: 'income', icon: ArrowDownLeft },
  transfer: { kind: 'transfer', icon: ArrowLeftRight },
  opening: { kind: 'balance', icon: Flag },
  adjustment: { kind: 'balance', icon: Scale },
  debt_out: { kind: 'debt', icon: ArrowUpRight },
  debt_in: { kind: 'debt', icon: ArrowDownLeft },
  debt_charge: { kind: 'debt', icon: FileText },
  debt_opening: { kind: 'debt', icon: Flag },
};

const KIND_CLASS: Record<Kind, string> = {
  expense: 'bg-kind-expense-soft text-kind-expense',
  income: 'bg-kind-income-soft text-kind-income',
  transfer: 'bg-kind-transfer-soft text-kind-transfer',
  debt: 'bg-kind-debt-soft text-kind-debt',
  balance: 'bg-kind-balance-soft text-kind-balance',
};

export function TypeMark({ type, label, full }: { type: TransactionType; label: string; full: string }) {
  const { kind, icon: Icon } = TYPE_MARK[type];
  return (
    <span title={full} className={cx('inline-flex h-5 max-w-full items-center gap-1 rounded-md px-1.5 text-[0.75rem] leading-none font-medium whitespace-nowrap', KIND_CLASS[kind])}>
      <Icon className="size-3 shrink-0" aria-hidden="true" />
      <span aria-hidden="true">{label}</span>
      <span className="sr-only">{full}</span>
    </span>
  );
}

export function StatusIcon({ status, label }: { status: RowStatus; label: string }) {
  if (!status) return null;
  const common = 'size-3.5 shrink-0';
  const icon =
    status === 'error' ? (
      <CircleAlert className={cx(common, 'text-danger')} aria-hidden="true" />
    ) : status === 'conflict' ? (
      <TriangleAlert className={cx(common, 'text-warning')} aria-hidden="true" />
    ) : status === 'deleted' || status === 'cascade' ? (
      <Trash2 className={cx(common, 'text-danger')} aria-hidden="true" />
    ) : status === 'new' ? (
      <Plus className={cx(common, 'text-accent')} aria-hidden="true" />
    ) : status === 'changed' ? (
      <span className="size-2 rounded-full bg-changed" aria-hidden="true" />
    ) : (
      <Lock className={cx(common, 'text-ink-muted')} aria-hidden="true" />
    );
  return (
    <span title={label} className="inline-flex items-center">
      {icon}
      <span className="sr-only">{label}</span>
    </span>
  );
}

/**
 * The "Tekshirilgan" cell: a check when every account the row touches is reconciled and holds; half
 * a circle when only one side of a transfer is; a dashed circle when the row only left the interval
 * it was checked in (reconciling the checkpoint that covers it now mends it); a red warning when it
 * changed after the check; an amber one when the draft would cost a mark or land in a reconciled
 * period. The words are in the tooltip (and for screen readers).
 */
export function MarkCell({ marks, title }: { marks: RowMarks; title: string }) {
  if (marks.kind === 'none') return null;
  const common = 'size-3.5 shrink-0';
  const icon =
    marks.kind === 'ok' ? (
      <CircleCheck className={cx(common, 'text-positive')} aria-hidden="true" />
    ) : marks.kind === 'partial' ? (
      <Contrast className={cx(common, 'text-positive')} aria-hidden="true" />
    ) : marks.kind === 'broken' ? (
      onlyMoved(marks) ? (
        <CircleDashed className={cx(common, 'text-ink-muted')} aria-hidden="true" />
      ) : (
        <TriangleAlert className={cx(common, 'text-danger')} aria-hidden="true" />
      )
    ) : (
      <TriangleAlert className={cx(common, 'text-warning')} aria-hidden="true" />
    );
  return (
    <span title={title} className="inline-flex items-center">
      {icon}
      <span className="sr-only">{title}</span>
    </span>
  );
}

const CHECKPOINT_LOOK: Record<AccountCheckpointStatus, { icon: LucideIcon; tone: string }> = {
  open: { icon: CircleAlert, tone: 'bg-warning-soft text-warning' },
  balanced: { icon: Equal, tone: 'bg-surface-muted text-ink' },
  reconciled: { icon: CircleCheck, tone: 'bg-kind-income-soft text-positive' },
  broken: { icon: TriangleAlert, tone: 'bg-danger-soft text-danger' },
};

/** A durable checkpoint's status: "Farq bor", "Teng", "Tekshirilgan", "Buzilgan" — icon and word. */
export function CheckpointBadge({ status, label }: { status: AccountCheckpointStatus; label: string }) {
  const { icon: Icon, tone } = CHECKPOINT_LOOK[status];
  return (
    <span className={cx('inline-flex h-5 shrink-0 items-center gap-1 rounded-md px-1.5 text-xs font-medium whitespace-nowrap', tone)}>
      <Icon className="size-3.5 shrink-0" aria-hidden="true" />
      {label}
    </span>
  );
}

export const CellContent = memo(function CellContent({ col, row, fmt, myMemberId }: { col: ColumnId; row: GridRow; fmt: FormatContext; myMemberId: number }) {
  const tx = row.tx;
  switch (col) {
    case 'amount': {
      // A new row starts without an amount: an empty cell, not "0".
      if (row.isNew && tx.amountMinor === 0) return null;
      const d = direction(tx, fmt);
      return <span className={cx('block truncate text-right tabular', d === 'in' && 'text-positive')}>{cellText('amount', tx, fmt)}</span>;
    }
    case 'toAmount':
      return <span className="block truncate text-right tabular">{cellText('toAmount', tx, fmt)}</span>;
    case 'date':
    case 'time':
    case 'createdAt':
    case 'updatedAt':
      return <span className="block truncate tabular">{cellText(col, tx, fmt, row.isNew)}</span>;
    case 'note':
      if (isSealed(tx, myMemberId) && !tx.note) return <Lock className="size-3.5 text-ink-muted" aria-label={fmt.t('expert.inspect.sealed')} />;
      return <span className="block truncate">{tx.note}</span>;
    case 'type': {
      const full = cellText('type', tx, fmt);
      return <TypeMark type={tx.type} label={fmt.t(`expert.typeShort.${tx.type}`)} full={row.isNew ? `${full}. ${fmt.t('expert.newRow.typeHint', { key: 'Enter' })}` : full} />;
    }
    case 'account':
    case 'toAccount': {
      const id = col === 'account' ? tx.accountId : tx.toAccountId;
      const account = fmt.account(id);
      if (!account) return null;
      const owner = accountOwner(id, fmt);
      return (
        <span className="block truncate" title={owner ? `${account.name} · ${owner}` : undefined}>
          {account.name}
          {owner ? <span className="text-ink-muted"> · {owner}</span> : null}
        </span>
      );
    }
    case 'links': {
      const kinds = linkKinds(tx);
      if (kinds.length === 0) return null;
      const names = kinds.map((k) => fmt.t(`expert.link.${k}`)).join(', ');
      return (
        <span className="flex items-center gap-1.5 text-ink-muted" title={names}>
          {kinds.map((k) => {
            const Icon = LINK_ICON[k];
            return <Icon key={k} className={cx('size-3.5 shrink-0', k === 'pending' && 'text-warning')} aria-hidden="true" />;
          })}
          <span className="sr-only">{names}</span>
        </span>
      );
    }
    default:
      return <span className="block truncate">{cellText(col, tx, fmt, row.isNew)}</span>;
  }
});

const BAL_STATUS_ICON: Record<TransactionBalanceStatus, { icon: LucideIcon; tone: string } | null> = {
  auto: null,
  matched: { icon: Equal, tone: 'text-positive' },
  verified: { icon: CircleCheck, tone: 'text-positive' },
  mismatch: { icon: CircleAlert, tone: 'text-warning' },
  broken: { icon: TriangleAlert, tone: 'text-danger' },
};

/**
 * The "Qoldiq" cell: post-transaction balance (from server or draft projection "≈"), status icon,
 * mismatch or Reconcile checkpoint delta badge, and full tooltip/sr-only explanation.
 */
export function BalanceCellView({
  balance,
  currency,
  checkpoint,
  fmt,
}: {
  balance: ProjectedBalance | null;
  currency: string;
  checkpoint: { bank: bigint; diff: bigint | null } | null;
  fmt: FormatContext;
}) {
  if (!balance) return null;
  const cur = balance.currency || currency;
  const text = formatMoney(balance.value, cur);
  const cpDiff = checkpoint?.diff ?? null;
  const statusLabel = fmt.t(`expert.bal.${balance.status}`);
  const isNegDebit = balance.value < 0n && !fmt.account(balance.accountId)?.allowNegative;
  const statusMark = BAL_STATUS_ICON[balance.status];
  const StatusBadgeIcon = isNegDebit ? TriangleAlert : (statusMark?.icon ?? null);
  const badgeTone = isNegDebit ? 'text-danger' : statusMark?.tone;
  const signedShort = (n: bigint) => `${n > 0n ? '+' : ''}${formatMoney(n, cur).replace(/\u00a0[^\u00a0]+$/, '')}`;
  const signedFull = (n: bigint) => (n > 0n ? `+${formatMoney(n, cur)}` : `−${formatMoney(-n, cur)}`);

  const title = [
    isNegDebit ? fmt.t('expert.bal.negativeTip') : null,
    fmt.t('expert.bal.tipStatus', { status: statusLabel }),
    balance.projected ? fmt.t('expert.rec.cellProjected') : null,
    balance.statedBalanceMinor !== null
      ? fmt.t('expert.bal.tipStated', { source: fmt.t(`expert.bal.source.${balance.statedSource ?? 'manual'}`), value: formatMoney(balance.statedBalanceMinor, cur) })
      : null,
    balance.diffMinor !== null && balance.diffMinor !== 0n ? fmt.t('expert.bal.tipDiff', { diff: signedFull(balance.diffMinor) }) : null,
    checkpoint ? fmt.t('expert.rec.cellCheckpoint', { bank: formatMoney(checkpoint.bank, cur), diff: cpDiff === null ? '—' : formatMoney(cpDiff, cur) }) : null,
  ]
    .filter(Boolean)
    .join(' · ');

  return (
    <span className="flex min-w-0 flex-1 items-center justify-end gap-1" title={title || undefined}>
      {checkpoint ? (
        // The badge gives way before the balance does: the full difference is in the tooltip and the panel.
        <span
          className={cx(
            'h-4 min-w-0 truncate rounded px-1 text-[0.6875rem] leading-4 font-semibold tabular',
            cpDiff === 0n ? 'bg-kind-income-soft text-positive' : 'bg-danger-soft text-danger',
          )}
        >
          {cpDiff === 0n ? '=' : cpDiff === null ? '?' : signedShort(cpDiff)}
        </span>
      ) : null}
      {StatusBadgeIcon ? <StatusBadgeIcon className={cx('size-3.5 shrink-0', badgeTone)} aria-hidden="true" /> : null}
      <span className={cx('text-right tabular', checkpoint ? 'shrink-0' : 'truncate', isNegDebit && 'font-medium text-danger', balance.projected && !isNegDebit && 'text-ink-muted italic')}>{balance.projected ? `≈ ${text}` : text}</span>
      {balance.extraAccounts > 0 ? <span className="shrink-0 text-[0.6875rem] text-ink-muted tabular">{fmt.t('expert.bal.extraAccounts', { count: balance.extraAccounts })}</span> : null}
      {title ? <span className="sr-only">{title}</span> : null}
    </span>
  );
}
