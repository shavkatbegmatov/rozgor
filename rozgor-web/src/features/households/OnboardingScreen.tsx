import { House } from 'lucide-react';
import type { User } from '../../api/types';
import { useT } from '../../i18n/context';
import { CreateHouseholdForm } from './CreateHouseholdForm';

/** Shown when the signed-in user has no households yet. `/me` is refetched after creation. */
export function OnboardingScreen({ user }: { user: User }) {
  const { t } = useT();
  return (
    <div className="min-h-dvh pt-safe pb-safe px-safe">
      <main className="mx-auto flex w-full max-w-md flex-col pt-10 pb-10">
        <span className="mb-5 inline-flex size-14 items-center justify-center rounded-2xl bg-accent-soft text-accent">
          <House size={28} aria-hidden="true" />
        </span>
        <h1 className="text-[26px] font-semibold tracking-tight">{t('onboarding.title')}</h1>
        <p className="mt-2 mb-8 text-ink-muted">{t('onboarding.body')}</p>
        <CreateHouseholdForm defaultDisplayName={user.firstName} onCreated={() => {}} />
      </main>
    </div>
  );
}
