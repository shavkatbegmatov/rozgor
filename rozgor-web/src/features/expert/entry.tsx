/**
 * The ways into expert mode: a link in the History header and a row in Settings. Both appear only for
 * roles with the `expert` capability (owner, adult) and only on a screen wide enough for the
 * workbench — on a phone there is nothing to open. This file ships in the initial bundle: keep it
 * small and free of the workbench's own modules.
 */
import { Link } from 'react-router';
import { ChevronRight, Table2 } from 'lucide-react';
import { useT } from '../../i18n/context';
import { Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useWideEnough } from './viewport';

export const EXPERT_PATH = '/expert';

function useExpertAvailable(): boolean {
  const current = useCurrentHousehold();
  const wide = useWideEnough();
  return wide && current.can('expert');
}

/** History header: a quiet text link next to the filter button. */
export function ExpertHistoryLink() {
  const { t } = useT();
  if (!useExpertAvailable()) return null;
  return (
    <Link
      to={EXPERT_PATH}
      title={t('history.expertHint')}
      className="mr-1 inline-flex min-h-9 items-center gap-1.5 rounded-full border border-line px-3 text-[14px] font-medium text-ink-muted transition-colors hover:border-accent hover:text-accent"
    >
      <Table2 size={16} aria-hidden="true" />
      {t('history.expert')}
    </Link>
  );
}

/** Settings: a row of its own with a one-line explanation. */
export function ExpertSettingsSection() {
  const { t } = useT();
  if (!useExpertAvailable()) return null;
  return (
    <Section>
      <Link to={EXPERT_PATH} className="block hover:bg-surface-muted active:bg-surface-muted">
        <div className="flex min-h-14 items-center gap-3 px-4 py-3">
          <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent">
            <Table2 size={20} aria-hidden="true" />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block font-medium">{t('settings.expert')}</span>
            <span className="block text-[13px] leading-snug text-ink-muted">{t('settings.expertHint')}</span>
          </span>
          <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
        </div>
      </Link>
    </Section>
  );
}
