import { useRef, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import { Archive, ArchiveRestore, CalendarHeart, ChevronRight, Copy, Link2, LogOut, Pencil, PiggyBank, Plus, Repeat, Send, Shield, UserMinus, UserPlus } from 'lucide-react';
import type { Circle, CircleHousehold, CircleInviteCreated, Gap, Pot } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { formatDay } from '../../lib/dateLabels';
import { dayKey, timeOfDay } from '../../lib/dates';
import { useShell } from '../../shell/ShellContext';
import { Button, LinkButton } from '../../ui/Button';
import { SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Field } from '../../ui/Field';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog, Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { INVITE_EXPIRY_HOURS, copyText, telegramShareUrl } from '../households/invite';
import { useCircle, useCircleInvites, useCreateCircleInvite, useGaps, useLeaveCircle, usePots, useRevokeCircleInvite, useUpdateCircle, useUpdateCircleHousehold } from './api';
import { NoCircleAccess } from './CirclesScreen';
import { circleErrorKey } from './errors';
import { useCt, type CT } from './i18n';
import { TITLE_MAX, activeHouseholds, canUseCircles, householdActions, isId, labelOf, potSummaryText } from './model';
import { ArchivedBanner, NotFoundScreen, PrivacyNote } from './parts';
// Xonadonlararo kommunal: part of this (lazy) screen's chunk, so the initial bundle does not grow.
import { SharedUtilitiesSection } from '../sharedUtilities/SharedUtilitiesSection';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';

export function CircleScreen() {
  const { t } = useCt();
  const { circleId } = useParams();
  const id = Number(circleId);
  const current = useCurrentHousehold();
  const allowed = canUseCircles(current.me.households);
  const circle = useCircle(allowed && isId(id) ? id : 0);
  if (!allowed) return <NoCircleAccess title={t('circle.title')} />;
  if (!isId(id)) return <NotFoundScreen title={t('circle.title')} />;
  if (circle.isPending) return <LoadingState />;
  if (circle.isError) {
    return (
      <>
        <ScreenHeader title={t('circle.title')} back />
        <ErrorState error={circle.error} onRetry={() => void circle.refetch()} />
      </>
    );
  }
  return <CircleView circle={circle.data} />;
}

function CircleView({ circle }: { circle: Circle }) {
  const { t } = useCt();
  const current = useCurrentHousehold();
  const open = usePots(circle.id, 'open');
  const [showClosed, setShowClosed] = useState(false);
  const closed = usePots(circle.id, 'closed', showClosed);
  const [renaming, setRenaming] = useState(false);
  const [inviting, setInviting] = useState(false);
  const [acting, setActing] = useState<CircleHousehold | null>(null);
  const [archiving, setArchiving] = useState(false);
  const members = activeHouseholds(circle);
  const mine = members.filter((h) => h.isMine);
  const canOpenPot = mine.length > 0 && !circle.archived;

  return (
    <>
      <ScreenHeader
        title={circle.name}
        subtitle={circle.iAmAdmin ? t('circle.youAdmin') : t('circle.householdsCount', { count: members.length })}
        back
        actions={
          circle.iAmAdmin ? (
            <button type="button" className={`-mr-2 ${iconButton}`} aria-label={t('circle.rename')} onClick={() => setRenaming(true)}>
              <Pencil size={20} aria-hidden="true" />
            </button>
          ) : null
        }
      />

      {circle.archived ? <ArchivedBanner t={t} /> : null}

      <Section title={t('pot.list')}>
        {open.isPending ? <LoadingState /> : null}
        {open.isError ? <ErrorState error={open.error} onRetry={() => void open.refetch()} /> : null}
        {open.isSuccess && open.data.length === 0 ? (
          <Row>
            <span className="text-[14px] text-ink-muted">{t('pot.empty')}</span>
          </Row>
        ) : null}
        <ul aria-label={t('pot.list')}>
          {(open.data ?? []).map((p) => (
            <PotRow key={p.id} t={t} circleId={circle.id} pot={p} />
          ))}
        </ul>
        {canOpenPot ? (
          <Link to={`/circles/${circle.id}/pots/new`} className={rowLink}>
            <Row className="text-link">
              <Plus size={20} aria-hidden="true" />
              <span className="flex-1">{t('pot.new')}</span>
            </Row>
          </Link>
        ) : null}
      </Section>

      <Button variant="ghost" block className="-mt-3 mb-4" onClick={() => setShowClosed((v) => !v)} aria-expanded={showClosed}>
        {showClosed ? t('pot.hideClosed') : t('pot.showClosed')}
      </Button>
      {showClosed ? (
        closed.isPending ? (
          <LoadingState />
        ) : (
          <Section title={t('pot.showClosed')}>
            {closed.data?.length === 0 ? <p className="px-4 py-3 text-ink-muted">{t('pot.closedEmpty')}</p> : null}
            <ul aria-label={t('pot.showClosed')}>
              {(closed.data ?? []).map((p) => (
                <PotRow key={p.id} t={t} circleId={circle.id} pot={p} />
              ))}
            </ul>
          </Section>
        )
      ) : null}

      <GapsSection circle={circle} canOpen={canOpenPot} />
      <SharedUtilitiesSection circle={circle} here={{ householdId: current.household.id, today: dayKey(new Date(), current.timezone) }} />

      <Section title={t('circle.households')} footer={t('circle.households.footer')}>
        <ul aria-label={t('circle.households')}>
          {members.map((h) => {
            const actions = householdActions(circle, h, current.me.households);
            const body = (
              <Row>
                <span className="min-w-0 flex-1">
                  <span className="block truncate font-medium">{h.label}</span>
                  <span className="flex flex-wrap gap-1.5 pt-0.5">
                    {h.isMine ? <Badge>{t('circle.badge.mine')}</Badge> : null}
                    {h.isAdmin ? <Badge>{t('circle.badge.admin')}</Badge> : null}
                  </span>
                </span>
                {actions.length > 0 ? <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" /> : null}
              </Row>
            );
            return (
              <li key={h.householdId}>
                {actions.length > 0 ? (
                  <button type="button" className={`w-full text-left ${rowLink}`} aria-label={t('circle.hh.actions', { label: h.label })} onClick={() => setActing(h)}>
                    {body}
                  </button>
                ) : (
                  body
                )}
              </li>
            );
          })}
        </ul>
      </Section>

      {circle.iAmAdmin && !circle.archived ? <InvitesSection circle={circle} onInvite={() => setInviting(true)} /> : null}

      {circle.iAmAdmin ? (
        <Button
          variant="secondary"
          block
          icon={circle.archived ? <ArchiveRestore size={18} aria-hidden="true" /> : <Archive size={18} aria-hidden="true" />}
          onClick={() => setArchiving(true)}
        >
          {circle.archived ? t('circle.unarchive') : t('circle.archive')}
        </Button>
      ) : null}
      {archiving ? <ArchiveDialog circle={circle} onClose={() => setArchiving(false)} /> : null}

      {renaming ? <RenameCircleSheet circle={circle} onClose={() => setRenaming(false)} /> : null}
      {inviting ? <InviteSheet circleId={circle.id} onClose={() => setInviting(false)} /> : null}
      {acting ? <HouseholdSheet circle={circle} household={acting} onClose={() => setActing(null)} /> : null}
    </>
  );
}

function Badge({ children }: { children: string }) {
  return <span className="rounded-full bg-surface-muted px-2 py-0.5 text-[12px] font-medium text-ink-muted">{children}</span>;
}

function PotRow({ t, circleId, pot }: { t: CT; circleId: number; pot: Pot }) {
  const Icon = pot.kind === 'fund' ? PiggyBank : CalendarHeart;
  return (
    <li>
      <Link to={`/circles/${circleId}/pots/${pot.id}`} className={rowLink}>
        <Row>
          <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
            <Icon size={20} aria-hidden="true" />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate font-medium">{pot.title}</span>
            <span className="block truncate text-[13px] text-ink-muted">{[t(pot.kind === 'fund' ? 'pot.kind.fund' : 'pot.kind.event'), pot.closed ? t('pot.closed') : null].filter(Boolean).join(' · ')}</span>
            <span className={`block text-[14px] tabular ${pot.myNetMinor !== null && pot.myNetMinor < 0 ? 'font-medium text-ink' : pot.myNetMinor !== null && pot.myNetMinor > 0 ? 'font-medium text-accent' : 'text-ink-muted'}`}>
              {potSummaryText(t, pot)}
            </span>
          </span>
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Row>
      </Link>
    </li>
  );
}

/** The circle's open gaps: the round being collected now, its recipient, due date and progress. */
function GapsSection({ circle, canOpen }: { circle: Circle; canOpen: boolean }) {
  const { t } = useCt();
  const { timezone } = useCurrentHousehold();
  const gaps = useGaps(circle.id, 'open');
  const today = dayKey(new Date(), timezone);
  return (
    <Section title={t('gap.list')}>
      {gaps.isPending ? <LoadingState /> : null}
      {gaps.isError ? <ErrorState error={gaps.error} onRetry={() => void gaps.refetch()} /> : null}
      {gaps.isSuccess && gaps.data.length === 0 ? (
        <Row>
          <span className="text-[14px] text-ink-muted">{t('gap.empty')}</span>
        </Row>
      ) : null}
      <ul aria-label={t('gap.list')}>
        {(gaps.data ?? []).map((g) => (
          <GapRow key={g.id} t={t} circle={circle} gap={g} today={today} />
        ))}
      </ul>
      {canOpen ? (
        <Link to={`/circles/${circle.id}/gaps/new`} className={rowLink}>
          <Row className="text-link">
            <Plus size={20} aria-hidden="true" />
            <span className="flex-1">{t('gap.new')}</span>
          </Row>
        </Link>
      ) : null}
    </Section>
  );
}

function GapRow({ t, circle, gap, today }: { t: CT; circle: Circle; gap: Gap; today: string }) {
  const c = gap.current;
  const line = c ? t('gap.listLine', { round: c.round, label: labelOf(circle, c.recipientHouseholdId, t), date: formatDay(t, c.dueOn, today) }) : t('gap.listOver');
  return (
    <li>
      <Link to={`/circles/${circle.id}/gaps/${gap.id}`} className={rowLink}>
        <Row>
          <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
            <Repeat size={20} aria-hidden="true" />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate font-medium">{gap.title}</span>
            <span className="block truncate text-[13px] text-ink-muted">{[line, gap.finished ? t('gap.finished') : null].filter(Boolean).join(' · ')}</span>
            {c ? <span className="block text-[14px] text-ink-muted tabular">{t('gap.progress', { confirmed: c.confirmedCount, payers: c.payers })}</span> : null}
          </span>
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Row>
      </Link>
    </li>
  );
}

function HouseholdSheet({ circle, household, onClose }: { circle: Circle; household: CircleHousehold; onClose: () => void }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const navigate = useNavigate();
  const current = useCurrentHousehold();
  const update = useUpdateCircleHousehold(circle.id);
  const leave = useLeaveCircle(circle.id);
  const [label, setLabel] = useState(household.label);
  const [confirming, setConfirming] = useState<'leave' | 'remove' | null>(null);
  const busy = useRef(false);
  const actions = householdActions(circle, household, current.me.households);
  const labelBad = !label.trim() || label.length > TITLE_MAX;

  const run = (request: Promise<unknown>, done: () => void) => {
    busy.current = true;
    void request.then(
      () => {
        haptic('success');
        done();
      },
      () => haptic('error'),
    ).finally(() => (busy.current = false));
  };
  const saveLabel = () => {
    if (busy.current || labelBad) return;
    if (label.trim() === household.label) return onClose();
    run(update.mutateAsync({ householdId: household.householdId, body: { label: label.trim() } }), onClose);
  };
  const setAdmin = (isAdmin: boolean) => {
    if (busy.current) return;
    run(update.mutateAsync({ householdId: household.householdId, body: { isAdmin } }), onClose);
  };
  const remove = () => {
    if (busy.current) return;
    // Leaving with my last household here: the circle disappears for me — back to the list.
    const gone = household.isMine && circle.households.filter((h) => h.isMine).length === 1;
    run(leave.mutateAsync({ householdId: household.householdId, self: gone }), () => {
      if (gone) void navigate('/circles', { replace: true });
      else onClose();
    });
  };

  const updateError = update.error ? t(circleErrorKey(update.error, 'label')) : null;
  const leaveError = leave.error ? t(circleErrorKey(leave.error, 'leave')) : null;

  return (
    <>
      <Sheet open={confirming === null} title={household.label} onClose={onClose}>
        <div className="flex flex-col gap-4">
          {actions.includes('rename') ? (
            <div className="flex flex-col gap-2">
              <Field
                label={t('circle.hh.label')}
                value={label}
                maxLength={TITLE_MAX}
                autoComplete="off"
                onChange={(e) => setLabel(e.target.value)}
                error={labelBad ? t('circle.err.label') : null}
              />
              <Button variant="secondary" loading={update.isPending && update.variables?.body.label !== undefined} onClick={saveLabel} icon={<Pencil size={18} aria-hidden="true" />}>
                {t('circle.hh.rename')}
              </Button>
            </div>
          ) : null}
          {actions.includes('makeAdmin') ? (
            <Button variant="secondary" onClick={() => setAdmin(true)} loading={update.isPending && update.variables?.body.isAdmin === true} icon={<Shield size={18} aria-hidden="true" />}>
              {t('circle.hh.makeAdmin')}
            </Button>
          ) : null}
          {actions.includes('removeAdmin') ? (
            <Button variant="secondary" onClick={() => setAdmin(false)} loading={update.isPending && update.variables?.body.isAdmin === false} icon={<Shield size={18} aria-hidden="true" />}>
              {t('circle.hh.removeAdmin')}
            </Button>
          ) : null}
          {updateError ? (
            <p role="alert" className="text-[14px] text-danger">
              {updateError}
            </p>
          ) : null}
          {actions.includes('leave') ? (
            <Button variant="danger" onClick={() => setConfirming('leave')} icon={<LogOut size={18} aria-hidden="true" />}>
              {t('circle.hh.leave')}
            </Button>
          ) : null}
          {actions.includes('remove') ? (
            <Button variant="danger" onClick={() => setConfirming('remove')} icon={<UserMinus size={18} aria-hidden="true" />}>
              {t('circle.hh.remove')}
            </Button>
          ) : null}
        </div>
      </Sheet>
      <ConfirmDialog
        open={confirming !== null}
        title={confirming === 'leave' ? t('circle.leave.title') : t('circle.remove.title')}
        body={t(confirming === 'leave' ? 'circle.leave.body' : 'circle.remove.body', { label: household.label })}
        confirmLabel={confirming === 'leave' ? t('circle.hh.leave') : t('circle.hh.remove')}
        loading={leave.isPending}
        error={leaveError}
        onCancel={() => {
          leave.reset();
          setConfirming(null);
        }}
        onConfirm={remove}
      />
    </>
  );
}

function RenameCircleSheet({ circle, onClose }: { circle: Circle; onClose: () => void }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const update = useUpdateCircle(circle.id);
  const [name, setName] = useState(circle.name);
  const busy = useRef(false);
  const bad = !name.trim() || name.length > TITLE_MAX;
  const save = () => {
    if (bad || busy.current) return;
    if (name.trim() === circle.name) return onClose();
    busy.current = true;
    void update
      .mutateAsync({ name: name.trim() })
      .then(
        () => {
          haptic('success');
          onClose();
        },
        () => haptic('error'),
      )
      .finally(() => (busy.current = false));
  };
  return (
    <Sheet
      open
      title={t('circle.rename')}
      onClose={onClose}
      footer={
        <Button block loading={update.isPending} onClick={save}>
          {t('common.save')}
        </Button>
      }
    >
      <Field label={t('circle.field.name')} value={name} maxLength={TITLE_MAX} autoComplete="off" onChange={(e) => setName(e.target.value)} error={bad ? t('circle.err.name') : null} />
      {update.error ? (
        <p role="alert" className="mt-3 text-[14px] text-danger">
          {t(circleErrorKey(update.error, 'circle'))}
        </p>
      ) : null}
    </Sheet>
  );
}

function InvitesSection({ circle, onInvite }: { circle: Circle; onInvite: () => void }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const { timezone } = useCurrentHousehold();
  const invites = useCircleInvites(circle.id, true);
  const revoke = useRevokeCircleInvite(circle.id);
  const [confirm, setConfirm] = useState<number | null>(null);
  const today = dayKey(new Date(), timezone);
  return (
    <Section title={t('circle.invites.active')} footer={t('circle.invite.botHint')}>
      <ul>
        {(invites.data ?? []).map((inv) => (
          <li key={inv.id}>
            <Row>
              <span className="min-w-0 flex-1 text-[14px] text-ink-muted tabular">
                {t('invite.meta', { date: `${formatDay(t, dayKey(inv.expiresAt, timezone), today)} ${timeOfDay(inv.expiresAt, timezone)}`, used: inv.usedCount, max: inv.maxUses })}
              </span>
              <Button variant="ghost" onClick={() => setConfirm(inv.id)}>
                {t('invite.revoke')}
              </Button>
            </Row>
          </li>
        ))}
      </ul>
      <button type="button" className="block w-full text-link hover:bg-surface-muted" onClick={onInvite}>
        <Row>
          <UserPlus size={20} aria-hidden="true" />
          <span className="flex-1 text-left">{t('circle.invite')}</span>
        </Row>
      </button>
      <ConfirmDialog
        open={confirm !== null}
        title={t('invite.revokeConfirmTitle')}
        body={t('invite.revokeConfirmBody')}
        confirmLabel={t('invite.revoke')}
        loading={revoke.isPending}
        error={revoke.error ? t(circleErrorKey(revoke.error, 'invite')) : null}
        onCancel={() => setConfirm(null)}
        onConfirm={() =>
          confirm !== null &&
          revoke.mutate(confirm, {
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

function InviteSheet({ circleId, onClose }: { circleId: number; onClose: () => void }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const create = useCreateCircleInvite(circleId);
  const [hours, setHours] = useState<number>(72);
  const [maxUses, setMaxUses] = useState(1);
  const [created, setCreated] = useState<CircleInviteCreated | null>(null);
  // One link per tap: a double tap must not create two live invites.
  const busy = useRef(false);
  const submit = () => {
    if (busy.current) return;
    busy.current = true;
    void create
      .mutateAsync({ expiresInHours: hours, maxUses })
      .then(
        (invite) => {
          haptic('success');
          setCreated(invite);
        },
        () => haptic('error'),
      )
      .finally(() => (busy.current = false));
  };
  if (created) return <InviteCreatedSheet link={created.link} onClose={onClose} />;
  return (
    <Sheet
      open
      title={t('circle.invite')}
      onClose={onClose}
      footer={
        <Button block loading={create.isPending} onClick={submit} icon={<Link2 size={18} aria-hidden="true" />}>
          {t('invite.createSubmit')}
        </Button>
      }
    >
      <div className="flex flex-col gap-4">
        <PrivacyNote t={t}>
          <p>{t('circle.invite.privacy')}</p>
        </PrivacyNote>
        <SelectField label={t('invite.expires')} value={hours} onChange={(e) => setHours(Number(e.target.value))}>
          {INVITE_EXPIRY_HOURS.map((h) => (
            <option key={h} value={h}>
              {t(h === 24 ? 'invite.expires24' : h === 72 ? 'invite.expires72' : 'invite.expires168')}
            </option>
          ))}
        </SelectField>
        <SelectField label={t('circle.invite.maxUses')} value={maxUses} onChange={(e) => setMaxUses(Number(e.target.value))}>
          {[1, 2, 3, 5, 10].map((n) => (
            <option key={n} value={n}>
              {t('circle.invite.uses', { count: n })}
            </option>
          ))}
        </SelectField>
        {create.error ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(circleErrorKey(create.error, 'invite'))}
          </p>
        ) : null}
      </div>
    </Sheet>
  );
}

/** Shown exactly once (the server keeps only a hash): copy it or share it to a Telegram chat now. */
function InviteCreatedSheet({ link, onClose }: { link: string; onClose: () => void }) {
  const { t } = useCt();
  const { webApp, haptic } = useShell();
  const [copied, setCopied] = useState<boolean | null>(null);
  const shareUrl = telegramShareUrl(link, t('circle.invite.shareText'));
  return (
    <Sheet
      open
      title={t('invite.readyTitle')}
      onClose={onClose}
      footer={
        <div className="flex flex-col gap-2">
          {webApp?.openTelegramLink ? (
            <Button block icon={<Send size={18} aria-hidden="true" />} onClick={() => webApp.openTelegramLink?.(shareUrl)}>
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
              void copyText(link).then((ok) => {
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
      <p className="rounded-xl border border-line bg-surface px-3 py-3 text-[15px] break-all select-all" data-testid="circle-invite-link">
        {link}
      </p>
      <p className="mt-3 text-[13px] text-ink-muted">{t('circle.invite.botHint')}</p>
      {copied !== null ? (
        <p role="status" className={`mt-2 text-[14px] ${copied ? 'text-accent' : 'text-danger'}`}>
          {copied ? t('invite.copied') : t('invite.copyFailed')}
        </p>
      ) : null}
    </Sheet>
  );
}

/** Archive / unarchive (circle admin): says what it does first. */
function ArchiveDialog({ circle, onClose }: { circle: Circle; onClose: () => void }) {
  const { t } = useCt();
  const { haptic } = useShell();
  const update = useUpdateCircle(circle.id);
  const busy = useRef(false);
  const archive = !circle.archived;
  const confirm = () => {
    if (busy.current) return;
    busy.current = true;
    void update
      .mutateAsync({ archived: archive })
      .then(
        () => {
          haptic('success');
          onClose();
        },
        () => haptic('error'),
      )
      .finally(() => (busy.current = false));
  };
  return (
    <ConfirmDialog
      open
      title={t(archive ? 'circle.archive.title' : 'circle.unarchive.title')}
      body={t(archive ? 'circle.archive.body' : 'circle.unarchive.body')}
      confirmLabel={t(archive ? 'circle.archive' : 'circle.unarchive')}
      loading={update.isPending}
      error={update.error ? t(circleErrorKey(update.error, 'circle')) : null}
      onCancel={onClose}
      onConfirm={confirm}
    />
  );
}
