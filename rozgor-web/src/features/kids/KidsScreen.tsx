import '../../i18n/kids';
import { useState } from 'react';
import { Link } from 'react-router';
import { CalendarClock, ChevronRight, Gift, Link2, UserCog, UserPlus } from 'lucide-react';
import { useAccounts, useCreateInvite, useTransactionPages, useUpdateMember } from '../../api/ledger';
import type { Account, Goal, InviteCreated, Member, Role } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Avatar } from '../../ui/Avatar';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ChipGroup } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog, Sheet } from '../../ui/Sheet';
import { useCurrentHousehold, useMembers } from '../households/current';
import { InviteCreatedSheet } from '../households/InviteCreatedSheet';
import { ROLE_KEY } from '../households/roles';
import { useGoals } from '../planning/api';
import { TransactionRow } from '../transactions/TransactionRow';
import { useLookups } from '../transactions/lookups';
import { GoalProgress } from './ChildHome';
import { childMembers, mainWallet, walletGoals, walletOf } from './model';

const NO_ACCOUNTS: Account[] = [];
const NO_GOALS: Goal[] = [];

/**
 * "Bolalar" for parents (owner, adult): each child's wallet, goal and latest entries, pocket money in
 * one tap, and for the owner the invite and the role switch. Composed from the existing endpoints.
 */
export function KidsScreen() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household } = current;
  const { members, isPending } = useMembers();
  const accounts = useAccounts(household.id);
  const goals = useGoals(household.id, false, current.can('ledger.read'));
  const isOwner = current.can('household.manage');
  const [invite, setInvite] = useState<{ member: Member | null } | null>(null);
  const [roleOf, setRoleOf] = useState<Member | null>(null);

  if (household.myRole !== 'owner' && household.myRole !== 'adult') {
    return (
      <>
        <ScreenHeader title={t('kids.parents.title')} back />
        <ErrorState messageKey="error.forbidden" />
      </>
    );
  }
  if (isPending || accounts.isPending) {
    return (
      <>
        <ScreenHeader title={t('kids.parents.title')} back />
        <LoadingState />
      </>
    );
  }
  const children = childMembers(members);
  // Members an owner could switch to children's mode: anyone but owners and themselves.
  const others = members.filter((m) => m.role !== 'child' && m.role !== 'owner' && !m.isMe);

  return (
    <>
      <ScreenHeader title={t('kids.parents.title')} back />
      {accounts.isError ? <ErrorState error={accounts.error} onRetry={() => void accounts.refetch()} /> : null}
      {children.length === 0 ? <p className="mb-6 px-1 text-ink-muted">{t('kids.parents.none')}</p> : null}
      {children.map((child) => (
        <ChildCard
          key={child.id}
          child={child}
          accounts={accounts.data ?? NO_ACCOUNTS}
          goals={goals.data ?? NO_GOALS}
          canWrite={current.can('tx.write')}
          canSchedule={current.can('utilities.manage')}
          isOwner={isOwner}
          onInvite={() => setInvite({ member: child })}
          onRole={() => setRoleOf(child)}
        />
      ))}

      {children.length > 0 && current.can('ledger.read') ? (
        <Section footer={t('kids.parents.pocketHint')}>
          <Link to="/pocket-money" className="block w-full hover:bg-surface-muted">
            <Row>
              <CalendarClock size={20} className="text-ink-muted" aria-hidden="true" />
              <span className="flex-1 text-left">{t('kids.parents.pocketAll')}</span>
              <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
            </Row>
          </Link>
        </Section>
      ) : null}

      {isOwner ? (
        <Section title={t('kids.parents.addTitle')} footer={t('invite.childExplain')}>
          <button type="button" className="block w-full text-link hover:bg-surface-muted" onClick={() => setInvite({ member: null })}>
            <Row>
              <UserPlus size={20} aria-hidden="true" />
              <span className="flex-1 text-left">{t('kids.parents.invite')}</span>
            </Row>
          </button>
          {others.map((m) => (
            <button key={m.id} type="button" className="block w-full hover:bg-surface-muted" onClick={() => setRoleOf(m)} aria-label={t('kids.parents.makeChildLabel', { name: m.displayName })}>
              <Row>
                <Avatar name={m.displayName} photoUrl={m.photoUrl} size={32} />
                <span className="flex-1 truncate text-left">{m.displayName}</span>
                <span className="text-[14px] text-link">{t('kids.parents.makeChild')}</span>
              </Row>
            </button>
          ))}
        </Section>
      ) : null}

      {invite ? <ChildInviteSheet member={invite.member} onClose={() => setInvite(null)} /> : null}
      {roleOf ? <RoleSheet member={roleOf} onClose={() => setRoleOf(null)} /> : null}
    </>
  );
}

function ChildCard({
  child,
  accounts,
  goals,
  canWrite,
  canSchedule,
  isOwner,
  onInvite,
  onRole,
}: {
  child: Member;
  accounts: readonly Account[];
  goals: readonly Goal[];
  canWrite: boolean;
  /** May create pocket-money rules (owner, adult): only then the link to the new-rule screen. */
  canSchedule: boolean;
  isOwner: boolean;
  onInvite: () => void;
  onRole: () => void;
}) {
  const { t } = useT();
  const wallet = walletOf(accounts, child.id);
  const main = mainWallet(accounts, child.id);
  const childGoals = walletGoals(goals, wallet);
  return (
    <Section title={child.displayName}>
      <Row>
        <Avatar name={child.displayName} photoUrl={child.photoUrl} />
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="truncate font-medium">{child.displayName}</span>
          <span className="text-[13px] text-ink-muted">{t(child.isVirtual ? 'kids.parents.virtual' : 'kids.parents.real')}</span>
        </span>
      </Row>
      {wallet.length === 0 ? (
        <Row>
          <span className="text-[14px] text-ink-muted">{t('kids.parents.noWallet')}</span>
        </Row>
      ) : null}
      {wallet.map((a) => (
        <Row key={a.id}>
          <span className="min-w-0 flex-1 truncate">{a.name}</span>
          <span className="font-semibold tabular whitespace-nowrap">{formatMoney(a.balanceMinor, a.currency)}</span>
        </Row>
      ))}
      {childGoals.map((g) => (
        <GoalProgress key={g.id} goal={g} />
      ))}
      {main ? <ChildRecent accountId={main.id} /> : null}
      <div className="flex flex-col gap-2 px-4 py-3">
        {canWrite && main ? (
          <Link to={`/tx/new?type=transfer&to=${main.id}&purpose=allowance`} className={buttonClass('primary', true)}>
            <Gift size={18} aria-hidden="true" />
            {t('kids.parents.allowance')}
          </Link>
        ) : null}
        {canSchedule && main ? (
          <Link to={`/pocket-money/new?to=${main.id}`} className={buttonClass('secondary', true)}>
            <CalendarClock size={18} aria-hidden="true" />
            {t('kids.parents.pocketSchedule')}
          </Link>
        ) : null}
        {isOwner && child.isVirtual ? (
          <Button variant="secondary" block icon={<Link2 size={18} aria-hidden="true" />} onClick={onInvite}>
            {t('kids.parents.connect')}
          </Button>
        ) : null}
        {isOwner ? (
          <Button variant="ghost" block icon={<UserCog size={18} aria-hidden="true" />} onClick={onRole}>
            {t('kids.parents.changeRole')}
          </Button>
        ) : null}
      </div>
    </Section>
  );
}

/** The child's last three entries (on their main wallet). */
function ChildRecent({ accountId }: { accountId: number }) {
  const { t } = useT();
  const { household, timezone } = useCurrentHousehold();
  const lookups = useLookups();
  const pages = useTransactionPages(household.id, { accountId }, 3);
  const items = pages.data?.pages[0]?.items ?? [];
  if (pages.isPending) return null;
  if (items.length === 0) {
    return (
      <Row>
        <span className="text-[14px] text-ink-muted">{t('kids.parents.noEntries')}</span>
      </Row>
    );
  }
  return (
    <>
      {items.map((tx) => (
        <TransactionRow key={tx.id} tx={tx} lookups={lookups} timezone={timezone} />
      ))}
    </>
  );
}

/** An invite with the role `child` — for a new member, or to take over a virtual child member. */
function ChildInviteSheet({ member, onClose }: { member: Member | null; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const create = useCreateInvite(household.id);
  const [created, setCreated] = useState<InviteCreated | null>(null);
  if (created) return <InviteCreatedSheet invite={created} onClose={onClose} />;
  const submit = () =>
    create.mutate(
      { role: 'child', expiresInHours: 72, ...(member ? { memberId: member.id } : { maxUses: 1 }) },
      {
        onSuccess: (invite) => {
          haptic('success');
          setCreated(invite);
        },
        onError: () => haptic('error'),
      },
    );
  return (
    <Sheet
      open
      title={member ? t('kids.parents.connectTitle', { name: member.displayName }) : t('kids.parents.invite')}
      onClose={onClose}
      footer={
        <Button block loading={create.isPending} onClick={submit} icon={<Link2 size={18} aria-hidden="true" />}>
          {t('invite.createSubmit')}
        </Button>
      }
    >
      <div className="flex flex-col gap-3 text-[15px]">
        <p>{t('invite.childExplain')}</p>
        <p className="text-ink-muted">{t(member ? 'kids.parents.connectHint' : 'kids.parents.inviteHint')}</p>
        {create.isError ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(errorKey(create.error))}
          </p>
        ) : null}
      </div>
    </Sheet>
  );
}

/** Into or out of children's mode (owner only; contract: updateMember). */
function RoleSheet({ member, onClose }: { member: Member; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const update = useUpdateMember(household.id);
  const leaving = member.role === 'child';
  const choices: Role[] = leaving ? (member.isVirtual ? ['adult'] : ['adult', 'proxy', 'viewer']) : ['child'];
  const [role, setRole] = useState<Role>(choices[0]!);
  const save = () =>
    update.mutate(
      { id: member.id, body: { role } },
      {
        onSuccess: () => {
          haptic('success');
          onClose();
        },
        onError: () => haptic('error'),
      },
    );
  if (!leaving) {
    return (
      <ConfirmDialog
        open
        title={t('kids.parents.makeChildTitle', { name: member.displayName })}
        body={t('invite.childExplain')}
        confirmLabel={t('kids.parents.makeChild')}
        loading={update.isPending}
        error={update.isError ? t(errorKey(update.error)) : null}
        onCancel={onClose}
        onConfirm={save}
      />
    );
  }
  return (
    <Sheet
      open
      title={t('kids.parents.changeRoleTitle', { name: member.displayName })}
      onClose={onClose}
      footer={
        <Button block loading={update.isPending} onClick={save}>
          {t('common.save')}
        </Button>
      }
    >
      <div className="flex flex-col gap-3">
        <ChipGroup label={t('member.role')} value={role} onChange={setRole} options={choices.map((r) => ({ value: r, label: t(ROLE_KEY[r]) }))} />
        <p className="text-[14px] text-ink-muted">{t('kids.parents.leaveHint')}</p>
        {update.isError ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(errorKey(update.error))}
          </p>
        ) : null}
      </div>
    </Sheet>
  );
}
