import { useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router';
import { Download, ExternalLink, FileJson, MessageCircle, MonitorSmartphone, Send, Share2 } from 'lucide-react';
import { useConfig } from '../../api/queries';
import { ScreenHeader } from '../../app/layout';
import { dayKey, parseDayKey } from '../../lib/dates';
import { openInBrowser, saveMethod, shareFile, startDownload } from '../../lib/download';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { ChipGroup } from '../../ui/controls';
import { Field } from '../../ui/Field';
import { Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useFetchHouseholdCopy, useFetchTransactions, useSendTransactions } from './api';
import { planErrorKey } from './errors';
import {
  copyFileName,
  EXPORT_FORMATS,
  EXPORT_TYPE,
  exportRange,
  parseExportFormat,
  presetDays,
  PRESETS,
  transactionsFileName,
  type ExportFormat,
  type Preset,
} from './exportModel';
import { usePt, type PT, type PlanKey } from './i18n';

/**
 * What happened to the last request. Only outcomes the app can actually know are stated: a started
 * download is "started", never "saved"; `ready` keeps a fetched file whose share sheet needs a tap.
 */
type Outcome =
  | { kind: 'started'; name: string }
  | { kind: 'shared' }
  | { kind: 'ready'; file: File; refused: boolean }
  | { kind: 'sent' }
  | { kind: 'unsupported' }
  | { kind: 'error'; key: PlanKey }
  | null;

type Target = 'csv' | 'copy';

const PRESET_KEY: Record<Preset, PlanKey> = {
  thisMonth: 'export.preset.thisMonth',
  lastMonth: 'export.preset.lastMonth',
  thisYear: 'export.preset.thisYear',
  last12: 'export.preset.last12',
};
const RANGE_KEY = { range: 'export.err.range', too_long: 'export.err.tooLong', future: 'export.err.future' } as const;
const FORMAT_KEY: Record<ExportFormat, PlanKey> = { xlsx: 'export.format.xlsx', csv: 'export.format.csv' };

/**
 * Exports. The transactions come as an Excel workbook (default) or CSV. In the browser the app
 * fetches the file itself (the session travels as on every request) and starts a download. Inside
 * Telegram the dependable way is the bot: "Botda olish" asks the server to send the same file to
 * the chat with the bot; the household copy has no such endpoint, so the owner is told to send
 * /nusxa to the bot. Saving on the device stays available as a second option where the webview can
 * do it (see lib/download.ts).
 * URL: ?from=YYYY-MM-DD&to=YYYY-MM-DD&format=xlsx|csv (so "open in the browser" lands on the same
 * period and file type).
 */
export function ExportScreen() {
  const { t } = usePt();
  const shell = useShell();
  const config = useConfig();
  const bot = config.data?.botUsername ?? null;
  const current = useCurrentHousehold();
  const { timezone } = current;
  const [params] = useSearchParams();
  const today = dayKey(new Date(), timezone);
  const initial = presetDays('thisMonth', today, timezone);
  const fromParam = params.get('from');
  const toParam = params.get('to');
  const [from, setFrom] = useState(fromParam && parseDayKey(fromParam) ? fromParam : initial.from);
  const [to, setTo] = useState(toParam && parseDayKey(toParam) ? toParam : initial.to);
  const [format, setFormat] = useState<ExportFormat>(() => parseExportFormat(params.get('format')));
  const fetchTransactions = useFetchTransactions(current.household.id);
  const sendTransactions = useSendTransactions(current.household.id);
  const fetchCopy = useFetchHouseholdCopy(current.household.id);
  const [busy, setBusy] = useState<'csv' | 'bot' | 'copy' | null>(null);
  const [outcome, setOutcome] = useState<Outcome>(null);
  const [copyOutcome, setCopyOutcome] = useState<Outcome>(null);
  const running = useRef(false);
  const range = exportRange(from, to, today, timezone);
  const preset = PRESETS.find((p) => {
    const d = presetDays(p, today, timezone);
    return d.from === from && d.to === to;
  });
  const inTelegram = shell.kind === 'telegram';
  // Whether this device can save a file at all (decided before fetching anything).
  const fileMethod = useMemo(() => saveMethod(shell, new File([], `x.${format}`, { type: EXPORT_TYPE[format] })), [shell, format]);
  const copyMethod = useMemo(() => saveMethod(shell, new File([], 'x.json', { type: 'application/json' })), [shell]);

  const begin = (kind: 'csv' | 'bot' | 'copy', report: (o: Outcome) => void) => {
    if (running.current) return false;
    running.current = true;
    setBusy(kind);
    report(null);
    return true;
  };
  const end = () => {
    running.current = false;
    setBusy(null);
  };

  /** Shares a fetched file; refused for lack of a tap → keep it and offer a button that shares at once. */
  const share = async (file: File, report: (o: Outcome) => void, retry: boolean) => {
    const result = await shareFile(file);
    if (result === 'shared') {
      shell.haptic('success');
      report({ kind: 'shared' });
    } else {
      report({ kind: 'ready', file, refused: retry && result === 'needsTap' });
    }
  };

  const save = async (kind: Target, name: string, type: string, load: () => Promise<Blob>, report: (o: Outcome) => void) => {
    if (!begin(kind, report)) return;
    try {
      const blob = await load();
      const file = new File([blob], name, { type });
      // The share sheet may still refuse this particular file (type, size): check again with it.
      const method = saveMethod(shell, file);
      if (method === 'none') return report({ kind: 'unsupported' });
      if (method === 'anchor') {
        startDownload(file);
        shell.haptic('success');
        return report({ kind: 'started', name });
      }
      await share(file, report, false);
    } catch (err) {
      shell.haptic('error');
      report({ kind: 'error', key: planErrorKey(err, 'export') });
    } finally {
      end();
    }
  };

  /** Called straight from the tap, so share() still has the user activation WebKit asks for. */
  const shareAgain = (file: File, report: (o: Outcome) => void) => {
    if (running.current) return;
    running.current = true;
    share(file, report, true)
      .catch((err: unknown) => {
        shell.haptic('error');
        report({ kind: 'error', key: planErrorKey(err, 'export') });
      })
      .finally(() => (running.current = false));
  };

  const saveTransactions = () => {
    if ('error' in range) return;
    void save('csv', transactionsFileName(from, to, format), EXPORT_TYPE[format], () => fetchTransactions(range.from, range.to, format), setOutcome);
  };
  const viaBot = async () => {
    if ('error' in range || !begin('bot', setOutcome)) return;
    try {
      await sendTransactions(range.from, range.to, format);
      shell.haptic('success');
      setOutcome({ kind: 'sent' });
    } catch (err) {
      shell.haptic('error');
      setOutcome({ kind: 'error', key: planErrorKey(err, 'exportBot') });
    } finally {
      end();
    }
  };
  const saveCopy = () => void save('copy', copyFileName(today), 'application/json', fetchCopy, setCopyOutcome);
  const csvBrowserUrl = `${window.location.origin}/export?from=${from}&to=${to}&format=${format}`;
  const copyBrowserUrl = `${window.location.origin}/export`;
  const openBot = bot && shell.webApp?.openTelegramLink ? () => shell.webApp?.openTelegramLink?.(`https://t.me/${bot}`) : null;
  const rangeBad = 'error' in range;

  return (
    <>
      <ScreenHeader title={t('export.title')} back />

      <Section title={t('export.csv')} footer={t('export.csvHint')}>
        <div className="flex flex-col gap-4 px-4 py-4">
          <ChipGroup
            label={t('export.preset')}
            value={preset ?? null}
            onChange={(p) => {
              const d = presetDays(p, today, timezone);
              setFrom(d.from);
              setTo(d.to);
              setOutcome(null);
            }}
            options={PRESETS.map((p) => ({ value: p, label: t(PRESET_KEY[p]) }))}
          />
          <div className="grid grid-cols-2 gap-3">
            <Field label={t('export.from')} type="date" value={from} max={today} onChange={(e) => setFrom(e.target.value)} />
            <Field label={t('export.to')} type="date" value={to} max={today} onChange={(e) => setTo(e.target.value)} />
          </div>
          {'error' in range ? (
            <p role="alert" className="text-[13px] text-danger">
              {t(RANGE_KEY[range.error])}
            </p>
          ) : null}
          <ChipGroup
            label={t('export.format')}
            value={format}
            onChange={(f) => {
              setFormat(f);
              setOutcome(null);
            }}
            options={EXPORT_FORMATS.map((f) => ({ value: f, label: t(FORMAT_KEY[f]) }))}
          />
          {inTelegram ? (
            <>
              <div className="flex flex-col gap-1.5">
                <Button block icon={<Send size={18} aria-hidden="true" />} loading={busy === 'bot'} disabled={rangeBad || busy !== null} onClick={() => void viaBot()}>
                  {t('export.viaBot')}
                </Button>
                <p className="px-1 text-[13px] text-ink-muted">{t('export.viaBotHint')}</p>
              </div>
              {fileMethod !== 'none' ? (
                <Button variant="secondary" block icon={<Download size={18} aria-hidden="true" />} loading={busy === 'csv'} disabled={rangeBad || busy !== null} onClick={saveTransactions}>
                  {t('export.saveHere')}
                </Button>
              ) : null}
              <Button variant="ghost" block icon={<ExternalLink size={18} aria-hidden="true" />} onClick={() => openInBrowser(shell, csvBrowserUrl)}>
                {t('export.openBrowser')}
              </Button>
            </>
          ) : (
            <Button block icon={<Download size={18} aria-hidden="true" />} loading={busy === 'csv'} disabled={rangeBad || busy !== null} onClick={saveTransactions}>
              {t('export.download')}
            </Button>
          )}
          <OutcomeNote
            t={t}
            target="csv"
            outcome={outcome}
            inTelegram={inTelegram}
            bot={bot}
            busy={busy !== null}
            onShare={(file) => shareAgain(file, setOutcome)}
            onViaBot={rangeBad ? null : () => void viaBot()}
            onOpenBot={openBot}
            onOpenBrowser={() => openInBrowser(shell, csvBrowserUrl)}
          />
        </div>
      </Section>

      {current.can('household.manage') ? (
        <Section title={t('export.household')} footer={t('export.householdHint')}>
          <div className="flex flex-col gap-3 px-4 py-4">
            {inTelegram ? (
              <>
                <p className="text-[14px]">{t('export.copyTelegram')}</p>
                {openBot ? (
                  <Button block icon={<MessageCircle size={18} aria-hidden="true" />} onClick={openBot}>
                    {t('export.openBot')}
                  </Button>
                ) : null}
                {copyMethod !== 'none' ? (
                  <Button variant="secondary" block icon={<FileJson size={18} aria-hidden="true" />} loading={busy === 'copy'} disabled={busy !== null} onClick={saveCopy}>
                    {t('export.saveHere')}
                  </Button>
                ) : null}
                <Button variant="ghost" block icon={<ExternalLink size={18} aria-hidden="true" />} onClick={() => openInBrowser(shell, copyBrowserUrl)}>
                  {t('export.openBrowser')}
                </Button>
              </>
            ) : (
              <Button variant="secondary" block icon={<FileJson size={18} aria-hidden="true" />} loading={busy === 'copy'} disabled={busy !== null} onClick={saveCopy}>
                {t('export.householdDownload')}
              </Button>
            )}
            <OutcomeNote
              t={t}
              target="copy"
              outcome={copyOutcome}
              inTelegram={inTelegram}
              bot={bot}
              busy={busy !== null}
              onShare={(file) => shareAgain(file, setCopyOutcome)}
              onViaBot={null}
              onOpenBot={openBot}
              onOpenBrowser={() => openInBrowser(shell, copyBrowserUrl)}
            />
          </div>
        </Section>
      ) : null}
    </>
  );
}

interface NoteProps {
  t: PT;
  target: Target;
  outcome: Outcome;
  inTelegram: boolean;
  bot: string | null;
  busy: boolean;
  onShare: (file: File) => void;
  onViaBot: (() => void) | null;
  onOpenBot: (() => void) | null;
  onOpenBrowser: () => void;
}

function OutcomeNote({ t, target, outcome, inTelegram, bot, busy, onShare, onViaBot, onOpenBot, onOpenBrowser }: NoteProps) {
  if (!outcome) return null;
  /** The other ways to get the file inside Telegram: the bot (CSV) or /nusxa (copy), and the browser. */
  const fallback = (
    <div className="flex flex-col gap-2">
      <p className="text-[14px] text-ink-muted">{t(target === 'csv' ? 'export.fallback.csv' : 'export.fallback.copy')}</p>
      {target === 'csv' && onViaBot ? (
        <Button variant="secondary" icon={<Send size={18} aria-hidden="true" />} disabled={busy} onClick={onViaBot}>
          {t('export.viaBot')}
        </Button>
      ) : null}
      {target === 'copy' && onOpenBot ? (
        <Button variant="secondary" icon={<MessageCircle size={18} aria-hidden="true" />} onClick={onOpenBot}>
          {t('export.openBot')}
        </Button>
      ) : null}
      <Button variant="secondary" icon={<ExternalLink size={18} aria-hidden="true" />} onClick={onOpenBrowser}>
        {t('export.openBrowser')}
      </Button>
    </div>
  );
  const box = 'flex flex-col gap-2 rounded-xl bg-surface-muted px-4 py-3';

  switch (outcome.kind) {
    case 'started':
      return (
        <div role="status" className={box}>
          <p className="text-[14px]">{t('export.started', { name: outcome.name })}</p>
          <p className="text-[14px] text-ink-muted">{t(inTelegram ? 'export.startedHintTelegram' : 'export.startedHint')}</p>
          {inTelegram ? fallback : null}
        </div>
      );
    case 'shared':
      return (
        <p role="status" className="text-[14px] text-ink-muted">
          {t('export.shared')}
        </p>
      );
    case 'ready':
      return (
        <div role="status" className={box}>
          <p className="text-[14px]">{t(outcome.refused ? 'export.shareRefused' : 'export.shareReady')}</p>
          <Button icon={<Share2 size={18} aria-hidden="true" />} disabled={busy} onClick={() => onShare(outcome.file)}>
            {t('export.shareNow')}
          </Button>
          {outcome.refused ? fallback : null}
        </div>
      );
    case 'sent':
      return (
        <div role="status" className={box}>
          <p className="text-[14px]">{bot ? t('export.bot.sent', { bot }) : t('export.bot.sentNoName')}</p>
          {onOpenBot ? (
            <Button variant="secondary" icon={<MessageCircle size={18} aria-hidden="true" />} onClick={onOpenBot}>
              {t('export.openBot')}
            </Button>
          ) : null}
        </div>
      );
    case 'error':
      return (
        <div role="alert" className="flex flex-col gap-2">
          <p className="text-[14px] text-danger">{t(outcome.key)}</p>
          {outcome.key === 'export.bot.unavailable' ? (
            <Button variant="secondary" icon={<ExternalLink size={18} aria-hidden="true" />} onClick={onOpenBrowser}>
              {t('export.openBrowser')}
            </Button>
          ) : null}
        </div>
      );
    case 'unsupported':
      return (
        <div role="alert" className={box}>
          <p className="flex items-center gap-2 font-medium">
            <MonitorSmartphone size={18} aria-hidden="true" />
            {t('export.unsupported.title')}
          </p>
          <p className="text-[14px] text-ink-muted">{t('export.unsupported.body')}</p>
          {fallback}
        </div>
      );
  }
}
