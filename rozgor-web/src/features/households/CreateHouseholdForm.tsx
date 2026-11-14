import { useState, type FormEvent } from 'react';
import { useCreateHousehold } from '../../api/queries';
import type { HouseholdDetail } from '../../api/types';
import { useT } from '../../i18n/context';
import type { MessageKey } from '../../i18n';
import { errorKey } from '../../lib/errorMessage';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { Field } from '../../ui/Field';
import { setSelectedHouseholdId } from './selection';

interface Errors {
  name?: MessageKey;
  displayName?: MessageKey;
}

function validate(name: string, displayName: string): Errors {
  const errors: Errors = {};
  if (!name) errors.name = 'household.form.nameRequired';
  else if (name.length > 80) errors.name = 'household.form.nameTooLong';
  if (displayName.length > 60) errors.displayName = 'household.form.displayNameTooLong';
  return errors;
}

/** Used by onboarding (first household) and by "Yangi xonadon" (another one). */
export function CreateHouseholdForm({
  defaultDisplayName,
  onCreated,
}: {
  defaultDisplayName: string;
  onCreated: (household: HouseholdDetail) => void;
}) {
  const { t } = useT();
  const { haptic } = useShell();
  const create = useCreateHousehold();
  const [name, setName] = useState('');
  const [displayName, setDisplayName] = useState(defaultDisplayName);
  const [errors, setErrors] = useState<Errors>({});

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    const trimmedName = name.trim();
    const trimmedDisplay = displayName.trim();
    const found = validate(trimmedName, trimmedDisplay);
    setErrors(found);
    if (found.name || found.displayName) {
      haptic('error');
      return;
    }
    create.mutate(
      { name: trimmedName, ...(trimmedDisplay ? { displayName: trimmedDisplay } : {}) },
      {
        onSuccess: (household) => {
          haptic('success');
          setSelectedHouseholdId(household.id);
          onCreated(household);
        },
        onError: () => haptic('error'),
      },
    );
  };

  return (
    <form onSubmit={onSubmit} noValidate className="flex flex-col gap-5">
      <Field
        label={t('household.form.name')}
        placeholder={t('household.form.namePlaceholder')}
        value={name}
        onChange={(e) => setName(e.target.value)}
        maxLength={80}
        autoComplete="off"
        enterKeyHint="next"
        error={errors.name ? t(errors.name) : null}
      />
      <Field
        label={t('household.form.displayName')}
        hint={t('household.form.displayNameHint')}
        value={displayName}
        onChange={(e) => setDisplayName(e.target.value)}
        maxLength={60}
        autoComplete="given-name"
        enterKeyHint="done"
        error={errors.displayName ? t(errors.displayName) : null}
      />
      {create.isError ? (
        <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
          {t(errorKey(create.error))}
        </p>
      ) : null}
      <Button type="submit" block loading={create.isPending}>
        {create.isPending ? t('household.form.submitting') : t('household.form.submit')}
      </Button>
    </form>
  );
}
