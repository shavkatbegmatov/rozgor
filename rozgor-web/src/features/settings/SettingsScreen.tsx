import { useState } from 'react';
import { Link } from 'react-router';
import { useQueryClient } from '@tanstack/react-query';
import { useApi } from '../../api/ApiContext';
import { isOnline } from '../../offline/online';
import { unsentCount } from '../../offline/wipe';
import { ConfirmDialog } from '../../ui/Sheet';
import { Baby, BookHeart, CalendarClock, CalendarDays, ChartColumn, Check, ChevronRight, Download, House, LogOut, PiggyBank, Plus, Repeat, Tags, Target, UsersRound } from 'lucide-react';
import { useConfig, useLogout, useUpdateMe } from '../../api/queries';
import type { Household, Locale, User } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { LOCALES, loadLocale } from '../../i18n';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { useShell } from '../../shell/ShellContext';
import { Avatar } from '../../ui/Avatar';
import { Button } from '../../ui/Button';
import { Row, Section } from '../../ui/Section';
import { Spinner } from '../../ui/Spinner';
import { useCurrentHousehold, useMembers } from '../households/current';
import { ExpertSettingsSection } from '../expert/entry';
import { ROLE_KEY } from '../households/roles';
import { setSelectedHouseholdId } from '../households/selection';
import { EveningReminderSection } from './EveningReminderSection';
import { ThemeSection } from './ThemeSection';

const rowLink = 'block hover:bg-surface-muted active:bg-surface-muted';

/** Each language by its own name, whatever the current one: whoever picked one they cannot read finds theirs. */
const LOCALE_NAME: Record<Locale, string> = { uz: 'Oʻzbekcha', 'uz-Cyrl': 'Ўзбекча', ru: 'Русский' };

/** A short list of zones relevant to the audience, plus the device zone and the current one. */
const COMMON_ZONES = ['Asia/Tashkent', 'Asia/Samarkand', 'Asia/Almaty', 'Asia/Bishkek', 'Asia/Dushanbe', 'Europe/Moscow'];

function deviceTimezone(): string | null {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || null;
  } catch {
    return null;
  }
}

export function SettingsScreen({ user }: { user: User }) {
  const { t } = useT();
  const shell = useShell();
  const config = useConfig();
  const update = useUpdateMe();
  const logout = useLogout();
  const { me } = useCurrentHousehold();
  const device = deviceTimezone();
  const zones = Array.from(new Set([user.timezone, ...COMMON_ZONES, ...(device ? [device] : [])]));
  const pendingLocale = update.isPending ? update.variables?.locale : undefined;
  const zoneLabel = (zone: string) => zone.replace(/_/g, ' ');

  const api = useApi();
  const queryClient = useQueryClient();
  const [sending, setSending] = useState(false);
  const [lose, setLose] = useState<number | null>(null);

  const doLogout = () => {
    setLose(null);
    logout.mutate(
      {},
      {
        onSuccess: () => {
          // Inside Telegram there is no login screen to return to: close the Mini App.
          if (shell.kind === 'telegram') shell.webApp?.close();
        },
      },
    );
  };

  // Unsent outbox items are never discarded silently: online, they are sent first; whatever is
  // left needs a confirmation naming the count (cancel is the default).
  const onLogout = async () => {
    let count = unsentCount(user.id);
    if (count > 0 && isOnline()) {
      setSending(true);
      try {
        const { replayOutbox } = await import('../../offline/replay');
        await replayOutbox(api, queryClient, user.id);
      } catch {
        // Could not send: the count below says what would be lost.
      }
      setSending(false);
      count = unsentCount(user.id);
    }
    if (count > 0) return setLose(count);
    doLogout();
  };

  return (
    <>
      <ScreenHeader title={t('settings.title')} />

      <HouseholdSection />

      <Section title={t('settings.profile')}>
        <Row>
          <Avatar name={user.firstName} photoUrl={user.photoUrl} size={44} />
          <div className="min-w-0">
            <p className="truncate font-medium">{[user.firstName, user.lastName].filter(Boolean).join(' ')}</p>
            {user.username ? <p className="truncate text-[14px] text-ink-muted">@{user.username}</p> : null}
          </div>
        </Row>
      </Section>

      <Section title={t('settings.language')} footer={t('settings.languageHint')}>
        <div role="radiogroup" aria-label={t('settings.language')}>
          {LOCALES.map((locale) => {
            const checked = user.locale === locale;
            return (
              <button
                key={locale}
                type="button"
                role="radio"
                aria-checked={checked}
                lang={locale}
                className="block w-full text-left hover:bg-surface-muted disabled:opacity-60"
                disabled={update.isPending}
                onClick={() => {
                  if (checked) return;
                  shell.haptic('selection');
                  // Fetch the language's pack first, so the switch shows no splash.
                  void loadLocale(locale).then(() => update.mutate({ locale }));
                }}
              >
                <Row>
                  <span className="flex-1">{LOCALE_NAME[locale]}</span>
                  {pendingLocale === locale ? <Spinner size={18} /> : null}
                  {checked ? <Check size={20} className="text-accent" aria-hidden="true" /> : null}
                </Row>
              </button>
            );
          })}
        </div>
      </Section>

      <ThemeSection />

      <Section
        title={t('settings.timezone')}
        footer={device ? t('settings.timezoneDevice', { tz: device }) : undefined}
      >
        <Row>
          <select
            aria-label={t('settings.timezone')}
            className="min-h-11 w-full appearance-none bg-transparent text-[16px] text-ink outline-none"
            value={user.timezone}
            disabled={update.isPending}
            onChange={(e) => update.mutate({ timezone: e.target.value })}
          >
            {zones.map((zone) => (
              <option key={zone} value={zone}>
                {zoneLabel(zone)}
              </option>
            ))}
          </select>
        </Row>
      </Section>

      {update.isError ? (
        <p role="alert" className="-mt-3 mb-6 px-4 text-[14px] text-danger">
          {t(errorKey(update.error))}
        </p>
      ) : null}

      <EveningReminderSection user={user} households={me.households} />

      <Button
        variant="danger"
        block
        loading={logout.isPending || sending}
        icon={<LogOut size={18} aria-hidden="true" />}
        onClick={() => void onLogout()}
      >
        {t('settings.logout')}
      </Button>
      {sending ? (
        <p role="status" className="mt-2 px-4 text-[14px] text-ink-muted">
          {t('offline.lose.sending')}
        </p>
      ) : null}
      <ConfirmDialog
        open={lose !== null}
        title={t('offline.lose.title')}
        body={t('offline.lose.body', { count: lose ?? 0 })}
        confirmLabel={t('offline.lose.confirm')}
        onCancel={() => setLose(null)}
        onConfirm={doLogout}
      />
      {logout.isError ? (
        <p role="alert" className="mt-2 px-4 text-[14px] text-danger">
          {t(errorKey(logout.error))}
        </p>
      ) : null}

      {config.data ? (
        <p className="mt-8 text-center text-[13px] text-ink-muted tabular">
          {t('settings.version', { version: config.data.version })}
        </p>
      ) : null}
    </>
  );
}

/** Current household (manage, categories), switching to another one, and creating a new one. */
function HouseholdSection() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, me } = current;
  const { members } = useMembers();
  // Circles: owner or adult in any of my households (they are the user's, not the selected
  // household's); the gift ledger: whoever reads this household's ledger.
  // Phase 6: parents reach "Bolalar" when there are children (the owner also to invite the first one).
  const kids = household.myRole === 'owner' || (household.myRole === 'adult' && members.some((m) => m.role === 'child'));
  const family = [
    ...(kids ? [['/kids', Baby, 'settings.kids'] as const] : []),
    ...(me.households.some((h) => h.myRole === 'owner' || h.myRole === 'adult') ? [['/circles', UsersRound, 'settings.circles'] as const] : []),
    ...(current.can('ledger.read') ? [['/gifts', BookHeart, 'settings.gifts'] as const] : []),
  ];
  const others = me.households.filter((h) => h.id !== household.id);
  // A child's settings: their household by name, switching to another one, and nothing to manage.
  if (household.myRole === 'child') {
    return (
      <>
        <Section title={t('settings.household')}>
          <Row>
            <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent">
              <House size={20} aria-hidden="true" />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium">{household.name}</span>
              <span className="block text-[13px] text-ink-muted">{t(ROLE_KEY[household.myRole])}</span>
            </span>
          </Row>
        </Section>
        {others.length > 0 ? <SwitchSection others={others} create={false} /> : null}
      </>
    );
  }
  return (
    <>
      <Section title={t('settings.household')}>
        <Link to={`/households/${household.id}`} className={rowLink}>
          <Row>
            <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent">
              <House size={20} aria-hidden="true" />
            </span>
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium">{household.name}</span>
              <span className="block text-[13px] text-ink-muted">
                {t(ROLE_KEY[household.myRole])} · <span className="tabular">{t('home.members', { count: household.memberCount })}</span>
              </span>
            </span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
        <Link to="/settings/categories" className={rowLink}>
          <Row>
            <Tags size={20} className="text-ink-muted" aria-hidden="true" />
            <span className="flex-1">{t('categories.title')}</span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
        <Link to="/utilities" className={rowLink}>
          <Row>
            <CalendarClock size={20} className="text-ink-muted" aria-hidden="true" />
            <span className="flex-1">{t('settings.utilities')}</span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
        <Link to="/recurring" className={rowLink}>
          <Row>
            <Repeat size={20} className="text-ink-muted" aria-hidden="true" />
            <span className="flex-1">{t('settings.recurring')}</span>
            <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
      </Section>

      <Section title={t('settings.planning')}>
        {(
          [
            ['/upcoming', CalendarDays, 'settings.upcoming'],
            ['/budgets', PiggyBank, 'settings.budgets'],
            ['/goals', Target, 'settings.goals'],
            ['/analytics', ChartColumn, 'settings.analytics'],
            ['/export', Download, 'settings.export'],
          ] as const
        ).map(([to, Icon, key]) => (
          <Link key={to} to={to} className={rowLink}>
            <Row>
              <Icon size={20} className="text-ink-muted" aria-hidden="true" />
              <span className="flex-1">{t(key)}</span>
              <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
            </Row>
          </Link>
        ))}
      </Section>

      <ExpertSettingsSection />

      {family.length > 0 ? (
        <Section title={t('settings.family')}>
          {family.map(([to, Icon, key]) => (
            <Link key={to} to={to} className={rowLink}>
              <Row>
                <Icon size={20} className="text-ink-muted" aria-hidden="true" />
                <span className="flex-1">{t(key)}</span>
                <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
              </Row>
            </Link>
          ))}
        </Section>
      ) : null}

      <SwitchSection others={others} create />
    </>
  );
}

/** Switching to another household (a child does not create one from here: that is a parent's step). */
function SwitchSection({ others, create }: { others: readonly Household[]; create: boolean }) {
  const { t } = useT();
  const { haptic } = useShell();
  return (
    <Section title={others.length > 0 ? t('home.switch') : undefined}>
      {others.map((h) => (
        <button
          key={h.id}
          type="button"
          className={`w-full text-left ${rowLink}`}
          aria-label={t('home.select', { name: h.name })}
          onClick={() => {
            haptic('selection');
            setSelectedHouseholdId(h.id);
          }}
        >
          <Row>
            <span className="min-w-0 flex-1">
              <span className="block truncate">{h.name}</span>
              <span className="block text-[13px] text-ink-muted">
                {t(ROLE_KEY[h.myRole])} · <span className="tabular">{t('home.members', { count: h.memberCount })}</span>
              </span>
            </span>
          </Row>
        </button>
      ))}
      {create ? (
        <Link to="/households/new" className={rowLink}>
          <Row className="text-link">
            <Plus size={20} aria-hidden="true" />
            <span className="flex-1">{t('home.create')}</span>
          </Row>
        </Link>
      ) : null}
    </Section>
  );
}
