import { useId } from 'react';
import { useUpdateMe } from '../../api/queries';
import type { Household, User } from '../../api/types';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { useShell } from '../../shell/ShellContext';
import { Row, Section } from '../../ui/Section';
import { recordsTransactions } from '../households/permissions';

/** The hours offered (the bot's /eslatma offers the same). */
const EVENING_HOURS = [18, 19, 20, 21, 22, 23] as const;
/** Turning the reminder on picks this hour. */
const DEFAULT_EVENING_HOUR = 21;

const hourLabel = (hour: number) => `${String(hour).padStart(2, '0')}:00`;

/**
 * The evening reminder (`User.eveningReminderHour`, in the user's time zone): the bot writes once in
 * the evening when nothing was recorded that day. Shown only to someone who records transactions in
 * one of their households — nobody else would ever get it.
 */
export function EveningReminderSection({ user, households }: { user: User; households: readonly Household[] }) {
  const { t } = useT();
  const shell = useShell();
  const update = useUpdateMe();
  const ids = useId();
  if (!households.some((h) => recordsTransactions(h.myRole))) return null;

  const hour = user.eveningReminderHour;
  // An hour chosen elsewhere (any 0–23 is valid) stays selectable, in order.
  const hours: number[] = hour === null || (EVENING_HOURS as readonly number[]).includes(hour)
    ? [...EVENING_HOURS]
    : [...EVENING_HOURS, hour].sort((a, b) => a - b);
  const save = (eveningReminderHour: number | null) => {
    shell.haptic('selection');
    update.mutate({ eveningReminderHour });
  };

  return (
    <>
      <Section title={t('settings.evening')} footer={t('settings.eveningHint')}>
        <Row>
          <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-3">
            <span className="min-w-0 flex-1">
              <span id={`${ids}-label`} className="block">
                {t('settings.eveningSwitch')}
              </span>
              <span id={`${ids}-about`} className="block text-[13px] text-ink-muted">
                {t('settings.eveningAbout')}
              </span>
            </span>
            <input
              type="checkbox"
              role="switch"
              className="size-5 shrink-0 accent-[var(--accent)]"
              checked={hour !== null}
              aria-labelledby={`${ids}-label`}
              aria-describedby={`${ids}-about`}
              disabled={update.isPending}
              onChange={(e) => save(e.target.checked ? DEFAULT_EVENING_HOUR : null)}
            />
          </label>
        </Row>
        {hour !== null ? (
          <Row>
            <label htmlFor={`${ids}-hour`} className="flex-1">
              {t('settings.eveningHour')}
            </label>
            <select
              id={`${ids}-hour`}
              className="min-h-11 rounded-lg bg-transparent px-2 text-[16px] text-ink tabular"
              value={hour}
              disabled={update.isPending}
              onChange={(e) => save(Number(e.target.value))}
            >
              {hours.map((h) => (
                <option key={h} value={h}>
                  {hourLabel(h)}
                </option>
              ))}
            </select>
          </Row>
        ) : null}
      </Section>
      {update.isError ? (
        <p role="alert" className="-mt-3 mb-6 px-4 text-[14px] text-danger">
          {t(errorKey(update.error))}
        </p>
      ) : null}
    </>
  );
}
