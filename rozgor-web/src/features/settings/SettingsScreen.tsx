import { Check, LogOut } from 'lucide-react';
import { useConfig, useLogout, useUpdateMe } from '../../api/queries';
import type { Locale, User } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { LOCALES, type MessageKey } from '../../i18n';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { useShell } from '../../shell/ShellContext';
import { Avatar } from '../../ui/Avatar';
import { Button } from '../../ui/Button';
import { Row, Section } from '../../ui/Section';
import { Spinner } from '../../ui/Spinner';

const LOCALE_KEY: Record<Locale, MessageKey> = { uz: 'locale.uz', 'uz-Cyrl': 'locale.uz-Cyrl', ru: 'locale.ru' };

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
  const device = deviceTimezone();
  const zones = Array.from(new Set([user.timezone, ...COMMON_ZONES, ...(device ? [device] : [])]));
  const pendingLocale = update.isPending ? update.variables?.locale : undefined;

  const onLogout = () => {
    logout.mutate(undefined, {
      onSuccess: () => {
        // Inside Telegram there is no login screen to return to: close the Mini App.
        if (shell.kind === 'telegram') shell.webApp?.close();
      },
    });
  };

  return (
    <>
      <ScreenHeader title={t('settings.title')} back />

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
                  update.mutate({ locale });
                }}
              >
                <Row>
                  <span className="flex-1">{t(LOCALE_KEY[locale])}</span>
                  {pendingLocale === locale ? <Spinner size={18} /> : null}
                  {checked ? <Check size={20} className="text-accent" aria-hidden="true" /> : null}
                </Row>
              </button>
            );
          })}
        </div>
      </Section>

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
                {zone.replace(/_/g, ' ')}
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

      <Button
        variant="danger"
        block
        loading={logout.isPending}
        icon={<LogOut size={18} aria-hidden="true" />}
        onClick={onLogout}
      >
        {t('settings.logout')}
      </Button>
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
