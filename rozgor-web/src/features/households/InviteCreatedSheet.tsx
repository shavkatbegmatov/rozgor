import { useState } from 'react';
import { Copy, Send } from 'lucide-react';
import type { InviteCreated } from '../../api/types';
import { useT } from '../../i18n/context';
import { useShell } from '../../shell/ShellContext';
import { Button, LinkButton } from '../../ui/Button';
import { Sheet } from '../../ui/Sheet';
import { copyText, telegramShareUrl } from './invite';

/** The link is shown exactly once (the server keeps only its hash): copy or share it now. */
export function InviteCreatedSheet({ invite, onClose }: { invite: InviteCreated; onClose: () => void }) {
  const { t } = useT();
  const { webApp, haptic } = useShell();
  const [copied, setCopied] = useState<boolean | null>(null);
  const shareUrl = telegramShareUrl(invite.link, t('invite.shareText'));
  const canOpenInTelegram = !!webApp?.openTelegramLink;

  return (
    <Sheet
      open
      title={t('invite.readyTitle')}
      onClose={onClose}
      footer={
        <div className="flex flex-col gap-2">
          {canOpenInTelegram ? (
            <Button block icon={<Send size={18} aria-hidden="true" />} onClick={() => webApp?.openTelegramLink?.(shareUrl)}>
              {t('invite.share')}
            </Button>
          ) : (
            <LinkButton block href={shareUrl} target="_blank" rel="noopener noreferrer" icon={<Send size={18} aria-hidden="true" />}>
              {t('invite.share')}
            </LinkButton>
          )}
          <Button
            variant="secondary"
            block
            icon={<Copy size={18} aria-hidden="true" />}
            onClick={() =>
              void copyText(invite.link).then((ok) => {
                setCopied(ok);
                haptic(ok ? 'success' : 'error');
              })
            }
          >
            {t('invite.copy')}
          </Button>
        </div>
      }
    >
      <p className="mb-3 text-[14px] text-ink-muted">{t('invite.onceHint')}</p>
      <p className="rounded-xl border border-line bg-surface px-3 py-3 text-[15px] break-all select-all" data-testid="invite-link">
        {invite.link}
      </p>
      {copied !== null ? (
        <p role="status" className={`mt-2 text-[14px] ${copied ? 'text-accent' : 'text-danger'}`}>
          {copied ? t('invite.copied') : t('invite.copyFailed')}
        </p>
      ) : null}
    </Sheet>
  );
}
