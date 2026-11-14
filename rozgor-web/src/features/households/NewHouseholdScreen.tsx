import { useNavigate } from 'react-router';
import type { User } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { CreateHouseholdForm } from './CreateHouseholdForm';

export function NewHouseholdScreen({ user }: { user: User }) {
  const { t } = useT();
  const navigate = useNavigate();
  return (
    <>
      <ScreenHeader title={t('household.new.title')} back />
      <div className="rounded-2xl bg-surface p-4">
        <CreateHouseholdForm
          defaultDisplayName={user.firstName}
          onCreated={() => void navigate('/', { replace: true })}
        />
      </div>
    </>
  );
}
