import { useState } from 'react';
import { Link } from 'react-router';
import { ChevronDown, ChevronRight, Plus } from 'lucide-react';
import { useAccounts } from '../../api/ledger';
import type { Account } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { useT } from '../../i18n/context';
import { formatMoney, sumByCurrency } from '../../lib/money';
import { MASKED_AMOUNT, useAmountsHidden } from '../../lib/privacy';
import { ErrorState } from '../../ui/ErrorState';
import { Section } from '../../ui/Section';
import { SkeletonRows } from '../../ui/Skeleton';
import { useCurrentHousehold, useMembers } from '../households/current';
import { AccountIcon } from './AccountIcon';
import { ACCOUNT_TYPE_LABEL, groupAccounts, type AccountGroup } from './grouping';

const rowLink =
  'relative flex min-h-16 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted active:bg-surface-muted ' +
  "[&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']";

export function AccountsScreen() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household } = current;
  const accounts = useAccounts(household.id);
  const { members } = useMembers();
  const [showArchived, setShowArchived] = useState(false);
  const [hidden] = useAmountsHidden();
  const canManage = current.can('ledger.manage');

  const all = accounts.data ?? [];
  const active = all.filter((a) => !a.archived);
  const archived = all.filter((a) => a.archived);
  const groups = groupAccounts(active, household.myMemberId, members);

  const groupTitle = (g: AccountGroup) =>
    g.kind === 'mine'
      ? t('accounts.mine')
      : g.kind === 'shared'
        ? t('accounts.shared')
        : t('accounts.ofMember', { name: g.member?.displayName ?? '…' });

  return (
    <>
      <ScreenHeader
        title={t('accounts.title')}
        actions={
          canManage ? (
            <Link to="/accounts/new" className={`-mr-2 ${iconButton} text-accent`} aria-label={t('accounts.add')}>
              <Plus size={24} aria-hidden="true" />
            </Link>
          ) : null
        }
      />
      {accounts.isPending ? <SkeletonRows count={4} /> : null}
      {accounts.isError ? <ErrorState error={accounts.error} onRetry={() => void accounts.refetch()} /> : null}
      {accounts.isSuccess && active.length === 0 ? (
        <p className="px-4 py-8 text-center text-ink-muted">{t('accounts.empty')}</p>
      ) : null}

      {groups.map((g) => (
        <Section
          key={g.kind === 'member' ? `m${g.memberId}` : g.kind}
          title={groupTitle(g)}
          footer={<GroupTotal accounts={g.accounts} masked={hidden} />}
        >
          {g.accounts.map((a) => (
            <AccountRow key={a.id} account={a} canManage={canManage} masked={hidden} />
          ))}
        </Section>
      ))}

      {archived.length > 0 ? (
        <section className="mb-6">
          <button
            type="button"
            aria-expanded={showArchived}
            onClick={() => setShowArchived((v) => !v)}
            className="flex min-h-11 w-full items-center gap-1 px-4 text-[14px] text-ink-muted"
          >
            {showArchived ? <ChevronDown size={18} aria-hidden="true" /> : <ChevronRight size={18} aria-hidden="true" />}
            {t('accounts.archived', { count: archived.length })}
          </button>
          {showArchived ? (
            <div className="overflow-hidden rounded-2xl bg-surface opacity-80">
              {archived.map((a) => (
                <AccountRow key={a.id} account={a} canManage={canManage} masked={hidden} />
              ))}
            </div>
          ) : null}
        </section>
      ) : null}
    </>
  );
}

function GroupTotal({ accounts, masked }: { accounts: Account[]; masked: boolean }) {
  const totals = sumByCurrency(accounts, (a) => a.currency, (a) => a.balanceMinor);
  if (accounts.length < 2) return null;
  return <span className="tabular">{masked ? MASKED_AMOUNT : [...totals].map(([c, v]) => formatMoney(v, c)).join(' · ')}</span>;
}

function AccountRow({ account, canManage, masked }: { account: Account; canManage: boolean; masked: boolean }) {
  const { t } = useT();
  const meta = [t(ACCOUNT_TYPE_LABEL[account.type]), account.cardLast4 ? `•••• ${account.cardLast4}` : null, account.currency]
    .filter(Boolean)
    .join(' · ');
  return (
    <Link to={canManage ? `/accounts/${account.id}` : `/history?account=${account.id}`} className={rowLink}>
      <AccountIcon type={account.type} />
      <span className="min-w-0 flex-1">
        <span className="block truncate">{account.name}</span>
        <span className="block truncate text-[13px] text-ink-muted">{meta}</span>
      </span>
      <span className={`font-medium tabular whitespace-nowrap ${account.balanceMinor < 0 && !masked ? 'text-danger' : ''}`}>
        {masked ? MASKED_AMOUNT : formatMoney(account.balanceMinor, account.currency)}
      </span>
    </Link>
  );
}
