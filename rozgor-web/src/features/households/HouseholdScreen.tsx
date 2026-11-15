import { useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import { Copy, DoorOpen, Link2, Pencil, Send, UserMinus, UserPlus } from 'lucide-react';
import {
  useAddVirtualMember,
  useCreateInvite,
  useInvites,
  useRemoveMember,
  useRevokeInvite,
  useUpdateHousehold,
  useUpdateMember,
} from '../../api/ledger';
import { useHousehold, useMe } from '../../api/queries';
import type { HouseholdDetail, Invite, InviteCreated, Member, Role } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { useT } from '../../i18n/context';
import { formatDay } from '../../lib/dateLabels';
import { dayKey, safeTimezone, timeOfDay } from '../../lib/dates';
import { errorKey } from '../../lib/errorMessage';
import { useShell } from '../../shell/ShellContext';
import { Avatar } from '../../ui/Avatar';
import { Button, LinkButton } from '../../ui/Button';
import { ChipGroup, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog, Sheet } from '../../ui/Sheet';
import { INVITE_EXPIRY_HOURS, copyText, telegramShareUrl } from './invite';
import { INVITE_ROLES, assignableRoles, can } from './permissions';
import { ROLE_KEY } from './roles';
import { GroupSection } from '../planning/GroupSection';

const badge = 'rounded-md px-1.5 py-0.5 text-[12px] font-medium';
const COMMON_ZONES = ['Asia/Tashkent', 'Asia/Samarkand', 'Asia/Almaty', 'Asia/Bishkek', 'Asia/Dushanbe', 'Europe/Moscow'];

export function HouseholdScreen() {
  const { t } = useT();
  const params = useParams();
  const id = Number(params.householdId);
  const query = useHousehold(id);

  if (!Number.isSafeInteger(id) || id <= 0 || query.isError) {
    return (
      <>
        <ScreenHeader title={t('household.title')} back />
        <ErrorState error={query.error} messageKey={query.isError ? undefined : 'error.not_found'} onRetry={query.isError ? () => void query.refetch() : undefined} />
      </>
    );
  }
  if (query.isPending) {
    return (
      <>
        <ScreenHeader title={t('household.title')} back />
        <LoadingState />
      </>
    );
  }
  return <HouseholdManage household={query.data} />;
}

type MemberAction = { member: Member } | null;

function HouseholdManage({ household }: { household: HouseholdDetail }) {
  const { t } = useT();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const me = useMe();
  const isOwner = can(household.myRole, 'household.manage');
  const remove = useRemoveMember(household.id);
  const [editOpen, setEditOpen] = useState(false);
  const [addOpen, setAddOpen] = useState(false);
  const [inviteOpen, setInviteOpen] = useState(false);
  const [memberAction, setMemberAction] = useState<MemberAction>(null);
  const [confirmLeave, setConfirmLeave] = useState(false);
  const virtualMembers = household.members.filter((m) => m.isVirtual);

  const leave = () =>
    remove.mutate(household.myMemberId, {
      onSuccess: () => {
        haptic('success');
        setConfirmLeave(false);
        void me.refetch();
        void navigate('/', { replace: true });
      },
      onError: () => haptic('error'),
    });

  return (
    <>
      <ScreenHeader
        title={household.name}
        subtitle={t('home.yourRole', { role: t(ROLE_KEY[household.myRole]) })}
        back
        actions={
          isOwner ? (
            <button type="button" className={`-mr-2 ${iconButton}`} aria-label={t('household.edit')} onClick={() => setEditOpen(true)}>
              <Pencil size={20} aria-hidden="true" />
            </button>
          ) : null
        }
      />

      <Section title={t('household.members')}>
        {household.members.map((m) => {
          // The owner manages everyone except other owners (contract: 403); everyone manages themselves.
          const manageable = isOwner && (m.role !== 'owner' || m.isMe);
          const content = (
            <>
              <Avatar name={m.displayName} photoUrl={m.photoUrl} />
              <div className="min-w-0 flex-1 text-left">
                <p className="flex items-center gap-1.5">
                  <span className="truncate">{m.displayName}</span>
                  {m.isMe ? <span className={`${badge} bg-accent-soft text-accent`}>{t('household.me')}</span> : null}
                  {m.isVirtual ? <span className={`${badge} bg-surface-muted text-ink-muted`}>{t('household.virtual')}</span> : null}
                </p>
                <p className="text-[13px] text-ink-muted">
                  {t(ROLE_KEY[m.role])}
                  {m.username ? ` · @${m.username}` : ''}
                </p>
              </div>
            </>
          );
          return manageable ? (
            <button
              key={m.id}
              type="button"
              className="block w-full hover:bg-surface-muted"
              aria-label={t('member.manage', { name: m.displayName })}
              onClick={() => setMemberAction({ member: m })}
            >
              <Row>{content}</Row>
            </button>
          ) : (
            <Row key={m.id}>{content}</Row>
          );
        })}
        {isOwner ? (
          <button type="button" className="block w-full text-link hover:bg-surface-muted" onClick={() => setAddOpen(true)}>
            <Row>
              <UserPlus size={20} aria-hidden="true" />
              <span className="flex-1 text-left">{t('member.addVirtual')}</span>
            </Row>
          </button>
        ) : null}
      </Section>

      {isOwner ? <InvitesSection householdId={household.id} timezone={household.timezone} members={household.members} onCreate={() => setInviteOpen(true)} /> : null}

      {isOwner ? <GroupSection householdId={household.id} timezone={safeTimezone(household.timezone)} /> : null}

      <Section title={t('household.settings')}>
        <Row>
          <span className="flex-1 text-ink-muted">{t('household.currencyLabel')}</span>
          <span>{household.baseCurrency}</span>
        </Row>
        <Row>
          <span className="flex-1 text-ink-muted">{t('household.timezoneLabel')}</span>
          <span>{household.timezone.replace(/_/g, ' ')}</span>
        </Row>
      </Section>

      <Button variant="danger" block icon={<DoorOpen size={18} aria-hidden="true" />} onClick={() => setConfirmLeave(true)}>
        {t('household.leave')}
      </Button>

      <ConfirmDialog
        open={confirmLeave}
        title={t('household.leaveConfirmTitle', { name: household.name })}
        body={t('household.leaveConfirmBody')}
        confirmLabel={t('household.leave')}
        loading={remove.isPending}
        error={remove.isError ? t(errorKey(remove.error)) : null}
        onCancel={() => {
          remove.reset();
          setConfirmLeave(false);
        }}
        onConfirm={leave}
      />

      {editOpen ? <EditHouseholdSheet household={household} onClose={() => setEditOpen(false)} /> : null}
      {addOpen ? <AddMemberSheet householdId={household.id} onClose={() => setAddOpen(false)} /> : null}
      {inviteOpen ? <InviteSheet householdId={household.id} virtualMembers={virtualMembers} onClose={() => setInviteOpen(false)} /> : null}
      {memberAction ? (
        <MemberSheet
          household={household}
          member={memberAction.member}
          onClose={() => setMemberAction(null)}
          onLeft={() => {
            void me.refetch();
            void navigate('/', { replace: true });
          }}
        />
      ) : null}
    </>
  );
}

function EditHouseholdSheet({ household, onClose }: { household: HouseholdDetail; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const update = useUpdateHousehold(household.id);
  const [name, setName] = useState(household.name);
  const [timezone, setTimezone] = useState(household.timezone);
  const [submitted, setSubmitted] = useState(false);
  const trimmed = name.trim();
  const nameError = submitted && !trimmed ? t('household.form.nameRequired') : null;
  const zones = Array.from(new Set([household.timezone, ...COMMON_ZONES]));

  const save = () => {
    setSubmitted(true);
    if (!trimmed) return haptic('error');
    const body: { name?: string; timezone?: string } = {};
    if (trimmed !== household.name) body.name = trimmed;
    if (timezone !== household.timezone) body.timezone = timezone;
    if (Object.keys(body).length === 0) return onClose();
    update.mutate(body, {
      onSuccess: () => {
        haptic('success');
        onClose();
      },
      onError: () => haptic('error'),
    });
  };

  return (
    <Sheet
      open
      title={t('household.edit')}
      onClose={onClose}
      footer={
        <Button block loading={update.isPending} onClick={save}>
          {t('common.save')}
        </Button>
      }
    >
      <form noValidate className="flex flex-col gap-4" onSubmit={(e) => {
          e.preventDefault();
          save();
        }}>
        <Field label={t('household.form.name')} value={name} onChange={(e) => setName(e.target.value)} maxLength={80} error={nameError} data-autofocus />
        <SelectField label={t('household.timezoneLabel')} value={timezone} onChange={(e) => setTimezone(e.target.value)}>
          {zones.map((z) => (
            <option key={z} value={z}>
              {z.replace(/_/g, ' ')}
            </option>
          ))}
        </SelectField>
        {update.isError ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(errorKey(update.error))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}

function AddMemberSheet({ householdId, onClose }: { householdId: number; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const add = useAddVirtualMember(householdId);
  const [name, setName] = useState('');
  const [role, setRole] = useState<'adult' | 'child'>('adult');
  const [submitted, setSubmitted] = useState(false);
  const trimmed = name.trim();
  const save = () => {
    setSubmitted(true);
    if (!trimmed) return haptic('error');
    add.mutate({ displayName: trimmed, role }, {
      onSuccess: () => {
        haptic('success');
        onClose();
      },
      onError: () => haptic('error'),
    });
  };
  return (
    <Sheet
      open
      title={t('member.addVirtual')}
      onClose={onClose}
      footer={
        <Button block loading={add.isPending} onClick={save}>
          {t('member.add')}
        </Button>
      }
    >
      <form noValidate className="flex flex-col gap-4" onSubmit={(e) => {
          e.preventDefault();
          save();
        }}>
        <p className="text-[14px] text-ink-muted">{t('member.virtualHint')}</p>
        <Field
          label={t('member.name')}
          value={name}
          onChange={(e) => setName(e.target.value)}
          maxLength={60}
          autoComplete="off"
          error={submitted && !trimmed ? t('member.err.nameRequired') : null}
          data-autofocus
        />
        <ChipGroup
          label={t('member.role')}
          value={role}
          onChange={setRole}
          options={(['adult', 'child'] as const).map((r) => ({ value: r, label: t(ROLE_KEY[r]) }))}
        />
        {add.isError ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(errorKey(add.error))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}

function MemberSheet({
  household,
  member,
  onClose,
  onLeft,
}: {
  household: HouseholdDetail;
  member: Member;
  onClose: () => void;
  onLeft: () => void;
}) {
  const { t } = useT();
  const { haptic } = useShell();
  const update = useUpdateMember(household.id);
  const remove = useRemoveMember(household.id);
  const [name, setName] = useState(member.displayName);
  const [role, setRole] = useState<Role>(member.role);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const trimmed = name.trim();

  const save = () => {
    if (!trimmed) return haptic('error');
    const body: { displayName?: string; role?: Role } = {};
    if (trimmed !== member.displayName) body.displayName = trimmed;
    if (role !== member.role) body.role = role;
    if (Object.keys(body).length === 0) return onClose();
    update.mutate({ id: member.id, body }, {
      onSuccess: () => {
        haptic('success');
        onClose();
      },
      onError: () => haptic('error'),
    });
  };

  const doRemove = () =>
    remove.mutate(member.id, {
      onSuccess: () => {
        haptic('success');
        setConfirmRemove(false);
        if (member.isMe) onLeft();
        else onClose();
      },
      onError: () => haptic('error'),
    });

  if (confirmRemove) {
    return (
      <ConfirmDialog
        open
        title={member.isMe ? t('household.leaveConfirmTitle', { name: household.name }) : t('member.removeConfirmTitle', { name: member.displayName })}
        body={member.isMe ? t('household.leaveConfirmBody') : t('member.removeConfirmBody')}
        confirmLabel={member.isMe ? t('household.leave') : t('member.remove')}
        loading={remove.isPending}
        error={remove.isError ? t(errorKey(remove.error)) : null}
        onCancel={() => setConfirmRemove(false)}
        onConfirm={doRemove}
      />
    );
  }

  return (
    <Sheet
      open
      title={member.displayName}
      onClose={onClose}
      footer={
        <div className="flex flex-col gap-2">
          <Button block loading={update.isPending} onClick={save}>
            {t('common.save')}
          </Button>
          <Button variant="danger" block icon={<UserMinus size={18} aria-hidden="true" />} onClick={() => setConfirmRemove(true)}>
            {member.isMe ? t('household.leave') : t('member.remove')}
          </Button>
        </div>
      }
    >
      <form noValidate className="flex flex-col gap-4" onSubmit={(e) => {
          e.preventDefault();
          save();
        }}>
        <Field
          label={t('member.name')}
          value={name}
          onChange={(e) => setName(e.target.value)}
          maxLength={60}
          autoComplete="off"
          error={!trimmed ? t('member.err.nameRequired') : null}
        />
        <ChipGroup
          label={t('member.role')}
          value={role}
          onChange={setRole}
          options={assignableRoles(member.isVirtual).map((r) => ({ value: r, label: t(ROLE_KEY[r]) }))}
        />
        <p className="text-[13px] text-ink-muted">{t(ROLE_HINT[role])}</p>
        {update.isError ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(errorKey(update.error))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}

const ROLE_HINT = {
  owner: 'role.hint.owner',
  adult: 'role.hint.adult',
  proxy: 'role.hint.proxy',
  viewer: 'role.hint.viewer',
  child: 'role.hint.child',
} as const;

function InvitesSection({
  householdId,
  timezone,
  members,
  onCreate,
}: {
  householdId: number;
  timezone: string;
  members: readonly Member[];
  onCreate: () => void;
}) {
  const { t } = useT();
  const { haptic } = useShell();
  const invites = useInvites(householdId, true);
  const revoke = useRevokeInvite(householdId);
  const [confirm, setConfirm] = useState<Invite | null>(null);
  const tz = safeTimezone(timezone);
  const today = dayKey(new Date(), tz);

  return (
    <Section title={t('invite.title')} footer={t('invite.footer')}>
      {invites.isPending ? <LoadingState /> : null}
      {invites.isError ? <ErrorState error={invites.error} onRetry={() => void invites.refetch()} /> : null}
      {invites.data?.map((inv) => {
        const replaces = inv.memberId !== null ? members.find((m) => m.id === inv.memberId) : undefined;
        return (
          <Row key={inv.id}>
            <Link2 size={20} className="shrink-0 text-ink-muted" aria-hidden="true" />
            <div className="min-w-0 flex-1">
              <p className="truncate">
                {t(ROLE_KEY[inv.role])}
                {replaces ? ` · ${t('invite.replaces', { name: replaces.displayName })}` : ''}
              </p>
              <p className="text-[13px] text-ink-muted tabular">
                {t('invite.meta', {
                  date: `${formatDay(t, dayKey(inv.expiresAt, tz), today)} ${timeOfDay(inv.expiresAt, tz)}`,
                  used: inv.usedCount,
                  max: inv.maxUses,
                })}
              </p>
            </div>
            <Button variant="ghost" className="text-danger" onClick={() => setConfirm(inv)}>
              {t('invite.revoke')}
            </Button>
          </Row>
        );
      })}
      <button type="button" className="block w-full text-link hover:bg-surface-muted" onClick={onCreate}>
        <Row>
          <UserPlus size={20} aria-hidden="true" />
          <span className="flex-1 text-left">{t('invite.create')}</span>
        </Row>
      </button>
      <ConfirmDialog
        open={confirm !== null}
        title={t('invite.revokeConfirmTitle')}
        body={t('invite.revokeConfirmBody')}
        confirmLabel={t('invite.revoke')}
        loading={revoke.isPending}
        error={revoke.isError ? t(errorKey(revoke.error)) : null}
        onCancel={() => setConfirm(null)}
        onConfirm={() =>
          confirm &&
          revoke.mutate(confirm.id, {
            onSuccess: () => {
              haptic('success');
              setConfirm(null);
            },
          })
        }
      />
    </Section>
  );
}

function InviteSheet({ householdId, virtualMembers, onClose }: { householdId: number; virtualMembers: readonly Member[]; onClose: () => void }) {
  const { t } = useT();
  const { haptic } = useShell();
  const create = useCreateInvite(householdId);
  const [role, setRole] = useState<(typeof INVITE_ROLES)[number]>('adult');
  const [memberId, setMemberId] = useState<number | null>(null);
  const [hours, setHours] = useState<number>(72);
  const [maxUses, setMaxUses] = useState(1);
  const [created, setCreated] = useState<InviteCreated | null>(null);

  const submit = () =>
    create.mutate(
      { role, expiresInHours: hours, ...(memberId !== null ? { memberId } : { maxUses }) },
      {
        onSuccess: (invite) => {
          haptic('success');
          setCreated(invite);
        },
        onError: () => haptic('error'),
      },
    );

  if (created) return <InviteCreatedSheet invite={created} onClose={onClose} />;

  return (
    <Sheet
      open
      title={t('invite.create')}
      onClose={onClose}
      footer={
        <Button block loading={create.isPending} onClick={submit} icon={<Link2 size={18} aria-hidden="true" />}>
          {t('invite.createSubmit')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <ChipGroup
          label={t('member.role')}
          value={role}
          onChange={setRole}
          options={INVITE_ROLES.map((r) => ({ value: r, label: t(ROLE_KEY[r]) }))}
        />
        <p className="-mt-2 text-[13px] text-ink-muted">{t(ROLE_HINT[role])}</p>
        {virtualMembers.length > 0 ? (
          <SelectField
            label={t('invite.forMember')}
            value={memberId ?? ''}
            onChange={(e) => setMemberId(e.target.value ? Number(e.target.value) : null)}
          >
            <option value="">{t('invite.newMember')}</option>
            {virtualMembers.map((m) => (
              <option key={m.id} value={m.id}>
                {m.displayName}
              </option>
            ))}
          </SelectField>
        ) : null}
        <SelectField label={t('invite.expires')} value={hours} onChange={(e) => setHours(Number(e.target.value))}>
          {INVITE_EXPIRY_HOURS.map((h) => (
            <option key={h} value={h}>
              {t(h === 24 ? 'invite.expires24' : h === 72 ? 'invite.expires72' : 'invite.expires168')}
            </option>
          ))}
        </SelectField>
        {memberId === null ? (
          <SelectField label={t('invite.maxUses')} value={maxUses} onChange={(e) => setMaxUses(Number(e.target.value))}>
            {[1, 2, 3, 5, 10, 20].map((n) => (
              <option key={n} value={n}>
                {t('invite.uses', { count: n })}
              </option>
            ))}
          </SelectField>
        ) : null}
        {create.isError ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(errorKey(create.error))}
          </p>
        ) : null}
      </div>
    </Sheet>
  );
}

/** The link is shown exactly once (the server keeps only its hash): copy or share it now. */
function InviteCreatedSheet({ invite, onClose }: { invite: InviteCreated; onClose: () => void }) {
  const { t } = useT();
  const { webApp, haptic } = useShell();
  const [copied, setCopied] = useState<boolean | null>(null);
  const shareUrl = telegramShareUrl(invite.link, t('invite.shareText'));
  const canOpenInTelegram = !!webApp?.openTelegramLink;

  return (
    <Sheet
      open
      title={t('invite.readyTitle')}
      onClose={onClose}
      footer={
        <div className="flex flex-col gap-2">
          {canOpenInTelegram ? (
            <Button block icon={<Send size={18} aria-hidden="true" />} onClick={() => webApp?.openTelegramLink?.(shareUrl)}>
              {t('invite.share')}
            </Button>
          ) : (
            <LinkButton block href={shareUrl} target="_blank" rel="noopener noreferrer" icon={<Send size={18} aria-hidden="true" />}>
              {t('invite.share')}
            </LinkButton>
          )}
          <Button
            variant="secondary"
            block
            icon={<Copy size={18} aria-hidden="true" />}
            onClick={() =>
              void copyText(invite.link).then((ok) => {
                setCopied(ok);
                haptic(ok ? 'success' : 'error');
              })
            }
          >
            {t('invite.copy')}
          </Button>
        </div>
      }
    >
      <p className="mb-3 text-[14px] text-ink-muted">{t('invite.onceHint')}</p>
      <p className="rounded-xl border border-line bg-surface px-3 py-3 text-[15px] break-all select-all" data-testid="invite-link">
        {invite.link}
      </p>
      {copied !== null ? (
        <p role="status" className={`mt-2 text-[14px] ${copied ? 'text-accent' : 'text-danger'}`}>
          {copied ? t('invite.copied') : t('invite.copyFailed')}
        </p>
      ) : null}
    </Sheet>
  );
}
