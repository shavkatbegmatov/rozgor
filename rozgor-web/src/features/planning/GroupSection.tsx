import { useState } from 'react';
import { RotateCw, Unlink, UserPlus, UsersRound } from 'lucide-react';
import { useConfig } from '../../api/queries';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog } from '../../ui/Sheet';
import { useHouseholdChat, useUnlinkHouseholdChat, useUpdateHouseholdChat } from './api';
import { planErrorKey } from './errors';
import { usePt } from './i18n';

/**
 * The household's Telegram group (owner only, contract: group settings). Linking happens in Telegram
 * itself — the bot is added to the group and the owner writes /ulash there — so this explains the
 * steps and, once linked, switches the weekly digest and the monthly report or unlinks the group.
 */
export function GroupSection({ householdId, timezone }: { householdId: number; timezone: string }) {
  const { t } = usePt();
  const shell = useShell();
  const config = useConfig();
  const chat = useHouseholdChat(householdId, true);
  const update = useUpdateHouseholdChat(householdId);
  const unlink = useUnlinkHouseholdChat(householdId);
  const [confirmUnlink, setConfirmUnlink] = useState(false);
  const bot = config.data?.botUsername ?? null;
  const today = dayKey(new Date(), timezone);

  if (chat.isPending) {
    return (
      <Section title={t('group.title')}>
        <LoadingState />
      </Section>
    );
  }
  if (chat.isError) {
    return (
      <Section title={t('group.title')}>
        <Row>
          <span className="flex-1 text-[14px] text-ink-muted">{t(planErrorKey(chat.error, 'group'))}</span>
          <Button variant="ghost" icon={<RotateCw size={16} aria-hidden="true" />} onClick={() => void chat.refetch()}>
            {t('common.retry')}
          </Button>
        </Row>
      </Section>
    );
  }

  const linked = chat.data;
  if (!linked) {
    const addUrl = bot ? `https://t.me/${bot}?startgroup=ulash` : null;
    return (
      <Section title={t('group.title')} footer={t('group.about')}>
        <Row>
          <UsersRound size={20} className="text-ink-muted" aria-hidden="true" />
          <span className="flex-1 font-medium">{t('group.notLinked')}</span>
        </Row>
        <ol className="flex list-decimal flex-col gap-1.5 border-t border-line py-3 pr-4 pl-9 text-[14px]">
          <li>{bot ? t('group.step1', { bot }) : t('group.step1NoBot')}</li>
          <li>{t('group.step2')}</li>
          <li>{t('group.step3')}</li>
        </ol>
        <div className="flex flex-col gap-2 border-t border-line px-4 py-3">
          {addUrl ? (
            <Button
              icon={<UserPlus size={18} aria-hidden="true" />}
              onClick={() => {
                if (shell.webApp?.openTelegramLink) shell.webApp.openTelegramLink(addUrl);
                else window.open(addUrl, '_blank', 'noopener');
              }}
            >
              {t('group.addBot')}
            </Button>
          ) : null}
          <Button variant="ghost" icon={<RotateCw size={18} aria-hidden="true" />} loading={chat.isFetching} onClick={() => void chat.refetch()}>
            {t('group.refresh')}
          </Button>
        </div>
      </Section>
    );
  }

  const toggle = (field: 'weeklyDigest' | 'monthlyReport', label: string, hint: string) => {
    const pendingHere = update.isPending && update.variables && field in update.variables;
    return (
      <label className="relative flex min-h-12 cursor-pointer items-center gap-3 px-4 py-2.5 [&+&]:border-t [&+&]:border-line">
        <span className="min-w-0 flex-1">
          <span className="block">{label}</span>
          <span className="block text-[13px] text-ink-muted">{hint}</span>
        </span>
        <input
          type="checkbox"
          role="switch"
          className="size-5 accent-[var(--accent)]"
          checked={linked[field]}
          disabled={update.isPending}
          aria-busy={pendingHere || undefined}
          onChange={(e) => {
            shell.haptic('selection');
            update.mutate({ [field]: e.target.checked });
          }}
        />
      </label>
    );
  };

  return (
    <Section title={t('group.title')} footer={t('group.alertsNote')}>
      <Row>
        <UsersRound size={20} className="text-accent" aria-hidden="true" />
        <span className="min-w-0 flex-1">
          <span className="block truncate font-medium">{t('group.linked', { title: linked.title })}</span>
          <span className="block text-[13px] text-ink-muted">{t('group.linkedSince', { date: formatDay(t, dayKey(linked.linkedAt, timezone), today) })}</span>
        </span>
      </Row>
      <div className="border-t border-line">
        {toggle('weeklyDigest', t('group.weekly'), t('group.weeklyHint'))}
        {toggle('monthlyReport', t('group.monthly'), t('group.monthlyHint'))}
      </div>
      {update.isError ? (
        <p role="alert" className="border-t border-line px-4 py-2 text-[14px] text-danger">
          {t(planErrorKey(update.error, 'group'))}
        </p>
      ) : null}
      <button type="button" className="block w-full border-t border-line text-danger hover:bg-surface-muted" onClick={() => setConfirmUnlink(true)}>
        <Row>
          <Unlink size={20} aria-hidden="true" />
          <span className="flex-1 text-left">{t('group.unlink')}</span>
        </Row>
      </button>
      <ConfirmDialog
        open={confirmUnlink}
        title={t('group.unlinkTitle')}
        body={t('group.unlinkBody')}
        confirmLabel={t('group.unlink')}
        loading={unlink.isPending}
        error={unlink.isError ? t(planErrorKey(unlink.error, 'group')) : null}
        onCancel={() => {
          unlink.reset();
          setConfirmUnlink(false);
        }}
        onConfirm={() =>
          unlink.mutate(undefined, {
            onSuccess: () => {
              shell.haptic('success');
              setConfirmUnlink(false);
            },
          })
        }
      />
    </Section>
  );
}
