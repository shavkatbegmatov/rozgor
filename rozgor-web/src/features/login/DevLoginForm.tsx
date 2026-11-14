import { useState, type FormEvent } from 'react';
import { Wrench } from 'lucide-react';
import { useDevLogin } from '../../api/queries';
import { useT } from '../../i18n/context';
import { errorKey } from '../../lib/errorMessage';
import { Button } from '../../ui/Button';
import { Field } from '../../ui/Field';

/** Only rendered when /api/v1/config says devLogin: true (never in production). */
export function DevLoginForm() {
  const { t } = useT();
  const login = useDevLogin();
  const [telegramId, setTelegramId] = useState('1001');
  const [firstName, setFirstName] = useState('Dev');

  const id = Number(telegramId);
  const valid = Number.isSafeInteger(id) && id >= 1 && firstName.trim().length > 0;

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (valid) login.mutate({ telegramId: id, firstName: firstName.trim() });
  };

  return (
    <form
      onSubmit={onSubmit}
      className="mt-6 rounded-2xl border-2 border-dashed border-line p-5"
      aria-label={t('dev.title')}
    >
      <div className="mb-4 flex items-center gap-2">
        <Wrench size={18} className="text-ink-muted" aria-hidden="true" />
        <h2 className="font-semibold">{t('dev.title')}</h2>
        <span className="ml-auto rounded-md bg-surface-muted px-2 py-0.5 text-[12px] font-medium text-ink-muted">
          {t('dev.badge')}
        </span>
      </div>
      <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-3">
        <Field
          label={t('dev.telegramId')}
          inputMode="numeric"
          value={telegramId}
          onChange={(e) => setTelegramId(e.target.value.replace(/\D/g, ''))}
        />
        <Field label={t('dev.firstName')} value={firstName} maxLength={64} onChange={(e) => setFirstName(e.target.value)} />
      </div>
      {login.isError ? (
        <p role="alert" className="mt-3 text-[14px] text-danger">
          {t(errorKey(login.error))}
        </p>
      ) : null}
      <Button type="submit" variant="secondary" block className="mt-4" disabled={!valid} loading={login.isPending}>
        {t('dev.submit')}
      </Button>
    </form>
  );
}
