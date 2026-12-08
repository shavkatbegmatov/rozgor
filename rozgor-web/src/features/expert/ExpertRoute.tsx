/**
 * Root of the expert chunk (/expert). On a viewport narrower than the workbench needs it says so
 * instead of squeezing a spreadsheet into a phone; otherwise it opens the workbench. The role gate is
 * the router's: the route exists only for roles with the `expert` capability.
 */
import { Link } from 'react-router';
import { ArrowLeft, Monitor } from 'lucide-react';
import { ExpertScreen } from './ExpertScreen';
import { useExpertT } from './i18n';
import { MIN_VIEWPORT, useViewportWidth } from './viewport';

export function ExpertRoute() {
  const width = useViewportWidth();
  if (width < MIN_VIEWPORT) return <NarrowNotice />;
  return <ExpertScreen viewport={width} />;
}

function NarrowNotice() {
  const { t } = useExpertT();
  return (
    <main className="flex min-h-dvh flex-col items-center justify-center gap-4 bg-page px-6 text-center text-ink">
      <span className="inline-flex size-14 items-center justify-center rounded-2xl bg-accent-soft text-accent">
        <Monitor size={28} aria-hidden="true" />
      </span>
      <h1 className="text-lg font-semibold">{t('expert.narrow.title')}</h1>
      <p className="max-w-sm text-sm text-ink-muted">{t('expert.narrow.body', { width: MIN_VIEWPORT })}</p>
      <Link
        to="/history"
        className="mt-2 inline-flex min-h-11 items-center gap-2 rounded-xl border border-line px-4 font-medium text-ink hover:border-accent hover:text-accent"
      >
        <ArrowLeft size={18} aria-hidden="true" />
        {t('expert.back')}
      </Link>
    </main>
  );
}
