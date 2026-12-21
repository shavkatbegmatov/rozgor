import '../../i18n/more';
import '../../i18n/smart';
import { useState, type FormEvent } from 'react';
import { Check, Copy, KeyRound, Plus, ShieldCheck, Smartphone, Trash2 } from 'lucide-react';
import { ScreenHeader } from '../../app/layout';
import { useT } from '../../i18n/context';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { errorKey } from '../../lib/errorMessage';
import { showToast } from '../../lib/toast';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog, Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { useCreateIngestToken, useIngestTokens, useRevokeIngestToken, type IngestToken, type IngestTokenCreated } from './api';

export function IngestTokensScreen() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const canManage = current.household.myRole === 'owner' || current.household.myRole === 'adult' || current.household.myRole === 'proxy';
  if (!canManage) {
    return (
      <>
        <ScreenHeader title={t('smart.ingest.title')} back />
        <ErrorState messageKey="tx.noAccess" />
      </>
    );
  }
  return <IngestTokensBody />;
}

function IngestTokensBody() {
  const { t } = useT();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const today = dayKey(new Date(), current.timezone);
  const tokens = useIngestTokens(hid);
  const create = useCreateIngestToken(hid);
  const revoke = useRevokeIngestToken(hid);
  const [label, setLabel] = useState('');
  const [created, setCreated] = useState<IngestTokenCreated | null>(null);
  const [toRevoke, setToRevoke] = useState<IngestToken | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const origin = typeof window !== 'undefined' ? window.location.origin : '';
  const endpointUrl = `${origin}/api/v1/ingest/bank`;

  const copyText = (key: string, value: string) => {
    void navigator.clipboard?.writeText(value).then(
      () => {
        haptic('light');
        setCopiedKey(key);
        showToast({ text: t('smart.ingest.copied') });
        setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1800);
      },
      () => undefined,
    );
  };

  const onCreate = (e: FormEvent) => {
    e.preventDefault();
    const clean = label.trim();
    if (!clean) return haptic('error');
    create.mutate(clean, {
      onSuccess: (tok) => {
        haptic('success');
        setLabel('');
        setCreated(tok);
      },
      onError: () => haptic('error'),
    });
  };

  const onConfirmRevoke = () => {
    if (!toRevoke) return;
    const target = toRevoke;
    setToRevoke(null);
    revoke.mutate(target.id, {
      onSuccess: () => {
        haptic('success');
        showToast({ text: t('smart.ingest.revoked') });
      },
      onError: () => haptic('error'),
    });
  };

  return (
    <>
      <ScreenHeader title={t('smart.ingest.title')} back />

      <div className="mb-5 flex items-start gap-2.5 rounded-2xl border border-line/70 bg-surface p-4 text-[14px] text-ink-muted">
        <ShieldCheck size={20} className="mt-0.5 shrink-0 text-accent" aria-hidden="true" />
        <p>{t('smart.ingest.intro')}</p>
      </div>

      <Section title={t('smart.ingest.createTitle')}>
        <form onSubmit={onCreate} className="flex flex-col gap-3 p-4">
          <input
            type="text"
            aria-label={t('smart.ingest.label')}
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            maxLength={60}
            placeholder={t('smart.ingest.labelPlaceholder')}
            className="min-h-11 w-full rounded-xl border border-line bg-page px-3.5 text-[16px] text-ink outline-none focus:border-accent"
          />
          {create.isError ? (
            <p role="alert" className="text-[13px] text-danger">
              {t(errorKey(create.error))}
            </p>
          ) : null}
          <Button type="submit" block loading={create.isPending} icon={<Plus size={18} aria-hidden="true" />}>
            {t('smart.ingest.create')}
          </Button>
        </form>
      </Section>

      <Section title={t('smart.ingest.tokens')}>
        {tokens.isPending ? (
          <div className="p-4">
            <LoadingState />
          </div>
        ) : tokens.isError ? (
          <div className="p-4">
            <ErrorState error={tokens.error} onRetry={() => void tokens.refetch()} />
          </div>
        ) : tokens.data.length === 0 ? (
          <Row>
            <span className="text-[14px] text-ink-muted">{t('smart.ingest.empty')}</span>
          </Row>
        ) : (
          tokens.data.map((tok) => (
            <Row key={tok.id}>
              <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-xl bg-accent-soft text-accent">
                <KeyRound size={18} aria-hidden="true" />
              </span>
              <span className="min-w-0 flex-1">
                <span className="block truncate font-medium">{tok.label}</span>
                <span className="block truncate text-[12px] text-ink-muted tabular">
                  {tok.tokenPrefix}… ·{' '}
                  {tok.lastUsedAt
                    ? t('smart.ingest.lastUsed', { date: formatDay(t, dayKey(tok.lastUsedAt, current.timezone), today) })
                    : t('smart.ingest.neverUsed')}
                </span>
              </span>
              <Button
                variant="ghost"
                className="min-h-9 px-2.5 text-danger"
                aria-label={t('smart.ingest.revoke')}
                onClick={() => setToRevoke(tok)}
              >
                <Trash2 size={17} aria-hidden="true" />
              </Button>
            </Row>
          ))
        )}
      </Section>

      <Section title={t('smart.ingest.guideTitle')}>
        <div className="flex flex-col gap-3 p-4 text-[13px] text-ink-muted">
          <div className="flex items-start gap-2.5">
            <Smartphone size={17} className="mt-0.5 shrink-0 text-accent" aria-hidden="true" />
            <p>{t('smart.ingest.guideAndroid')}</p>
          </div>
          <div className="flex items-start gap-2.5">
            <Smartphone size={17} className="mt-0.5 shrink-0 text-accent" aria-hidden="true" />
            <p>{t('smart.ingest.guideIos')}</p>
          </div>
        </div>
      </Section>

      <Sheet open={created !== null} onClose={() => setCreated(null)} title={t('smart.ingest.createdTitle')}>
        {created ? (
          <div className="flex flex-col gap-3">
            <p className="text-[14px] text-ink-muted">{t('smart.ingest.createdOnce')}</p>
            <CopyBlock
              label={t('smart.ingest.url')}
              value={endpointUrl}
              copied={copiedKey === 'url'}
              onCopy={() => copyText('url', endpointUrl)}
            />
            <CopyBlock
              label={t('smart.ingest.header')}
              value={`Authorization: Bearer ${created.secret}`}
              copied={copiedKey === 'header'}
              onCopy={() => copyText('header', `Authorization: Bearer ${created.secret}`)}
            />
            <CopyBlock
              label={t('smart.ingest.body')}
              value='{"text": "[not_text]"}'
              copied={copiedKey === 'body'}
              onCopy={() => copyText('body', '{"text": "[not_text]"}')}
            />
            <Button block className="mt-1" onClick={() => setCreated(null)}>
              {t('common.close')}
            </Button>
          </div>
        ) : null}
      </Sheet>

      <ConfirmDialog
        open={toRevoke !== null}
        title={t('smart.ingest.revokeTitle')}
        body={t('smart.ingest.revokeBody', { label: toRevoke?.label ?? '' })}
        confirmLabel={t('smart.ingest.revoke')}
        onCancel={() => setToRevoke(null)}
        onConfirm={onConfirmRevoke}
      />
    </>
  );
}

function CopyBlock({ label, value, copied, onCopy }: { label: string; value: string; copied: boolean; onCopy: () => void }) {
  const { t } = useT();
  return (
    <div className="rounded-xl border border-line bg-surface-muted p-3">
      <div className="mb-1 flex items-center justify-between gap-2">
        <span className="text-[12px] font-medium text-ink-muted">{label}</span>
        <button
          type="button"
          onClick={onCopy}
          className="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-[12px] font-medium text-accent hover:bg-accent-soft"
        >
          {copied ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
          {copied ? t('smart.ingest.copied') : t('smart.ingest.copy')}
        </button>
      </div>
      <code className="block break-all text-[12px] text-ink select-all">{value}</code>
    </div>
  );
}
