import { Check, MonitorSmartphone, Moon, Sun, type LucideIcon } from 'lucide-react';
import { useT } from '../../i18n/context';
import { useShell } from '../../shell/ShellContext';
import { THEME_PREFS, setThemePref, useThemePref, type ThemePref } from '../../theme/theme';
import { Row, Section } from '../../ui/Section';

const ICON: Record<ThemePref, LucideIcon> = { system: MonitorSmartphone, light: Sun, dark: Moon };

/**
 * The colour theme on this device (src/theme): a radio group like the language's. Not in the
 * Telegram Mini App, which always follows Telegram's theme.
 */
export function ThemeSection() {
  const { t } = useT();
  const { kind } = useShell();
  const theme = useThemePref();
  if (kind === 'telegram') return null;
  return (
    <Section title={t('settings.theme')} footer={t('settings.themeHint')}>
      <div role="radiogroup" aria-label={t('settings.theme')}>
        {THEME_PREFS.map((pref) => {
          const checked = theme === pref;
          const Icon = ICON[pref];
          return (
            <button
              key={pref}
              type="button"
              role="radio"
              aria-checked={checked}
              className="block w-full text-left hover:bg-surface-muted"
              onClick={() => {
                if (!checked) setThemePref(pref);
              }}
            >
              <Row>
                <Icon size={20} className="text-ink-muted" aria-hidden="true" />
                <span className="flex-1">{t(`settings.theme.${pref}`)}</span>
                {checked ? <Check size={20} className="text-accent" aria-hidden="true" /> : null}
              </Row>
            </button>
          );
        })}
      </div>
    </Section>
  );
}
