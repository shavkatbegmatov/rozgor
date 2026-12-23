/**
 * Step 1, "Manba": the account the statement belongs to, and the statement itself — a file (picked
 * or dropped) or pasted text. Reading never throws: a failure is a code with a sentence. A begun
 * review is not replaced without asking.
 */
import { useRef, useState, type DragEvent } from 'react';
import { FileUp } from 'lucide-react';
import { Combobox } from '../../ui/Combobox';
import { cx } from '../../ui/cx';
import { Btn, inputClass, labelClass } from '../../ui/primitives';
import { MAX_CHAT_BYTES, MAX_FILE_BYTES, readTableFile, readTableText, type ReadTableError, type TableSheet } from '../files/readTable';
import type { StatementDoc } from './doc';
import { ActionBar } from './parts';
import type { StatementHost } from './view';

const FORMATS = 'CSV, TSV, TXT, XLSX';
const ACCEPT = '.csv,.tsv,.txt,.xlsx,.json';
/** Names the texts take as they are (never transliterated). */
const EXPORT = { app: 'Telegram Desktop', bot: 'HUMO Card', command: 'Export chat history', file: 'result.json' };
const mb = (bytes: number) => Math.round(bytes / 1024 / 1024);

type SourceError = ReadTableError | 'needAccount';

export function SourceStep({
  host,
  doc,
  accountUsable,
  onOpen,
  onReassign,
}: {
  host: StatementHost;
  doc: StatementDoc | null;
  accountUsable: boolean;
  onOpen: (name: string, sheets: TableSheet[], accountId: number) => void;
  onReassign: (accountId: number) => void;
}) {
  const { t } = host;
  const active = (id: number | null | undefined) => (id != null && host.accountItems.some((a) => a.value === id) ? id : null);
  const [accountId, setAccountId] = useState<number | null>(() => active(doc && accountUsable ? doc.accountId : host.initialAccount));
  const [text, setText] = useState('');
  const [error, setError] = useState<SourceError | null>(null);
  const [reading, setReading] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [pending, setPending] = useState<{ name: string; sheets: TableSheet[] } | null>(null);
  const input = useRef<HTMLInputElement>(null);

  const accept = (name: string, sheets: TableSheet[]) => {
    if (accountId === null) return setError('needAccount');
    if (doc?.touched) setPending({ name, sheets });
    else onOpen(name, sheets, accountId);
  };

  const readFile = async (file: File | undefined) => {
    if (!file) return;
    if (accountId === null) return setError('needAccount');
    setError(null);
    setReading(true);
    const result = await readTableFile(file);
    setReading(false);
    if (!result.ok) return setError(result.error);
    accept(file.name, result.sheets);
  };

  const readText = () => {
    if (accountId === null) return setError('needAccount');
    const sheet = readTableText(text);
    if (sheet.rows.length === 0) return setError('empty');
    setError(null);
    accept('', [sheet]);
  };

  const onDrop = (e: DragEvent) => {
    e.preventDefault();
    setDragging(false);
    void readFile(e.dataTransfer.files[0]);
  };

  const errorText = (e: SourceError) =>
    e === 'needAccount' ? t('expert.stmt.needAccount') : t(`expert.stmt.err.${e}`, { max: mb(e === 'chat_large' ? MAX_CHAT_BYTES : MAX_FILE_BYTES), old: '.xls', new: '.xlsx', ...EXPORT });

  return (
    <>
      <div className="grid gap-4 lg:grid-cols-[minmax(0,20rem)_minmax(0,1fr)]">
        <div>
          <span className={labelClass}>{t('expert.stmt.accountPick')}</span>
          <Combobox
            label={t('expert.stmt.account')}
            items={host.accountItems}
            value={accountId}
            onPick={(id) => {
              setAccountId(id);
              if (error === 'needAccount') setError(null);
            }}
            placeholder={t('expert.tools.rec.pick')}
            noMatches={t('expert.grid.noMatches')}
            pickOne={t('expert.combo.pickOne')}
            invalid={error === 'needAccount'}
            autoFocus={accountId === null}
          />
          {doc ? (
            <div className="mt-4 rounded-xl border border-line bg-surface-muted/50 p-3">
              <p className="truncate text-[0.8125rem] font-medium">{doc.name || t('expert.tools.stmt.pasted')}</p>
              <Btn size="sm" className="mt-2" disabled={accountId === null} onClick={() => accountId !== null && onReassign(accountId)}>
                {t('expert.tools.stmt.continue')}
              </Btn>
            </div>
          ) : null}
        </div>

        <div className="space-y-4">
          <div
            onDragOver={(e) => {
              e.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={onDrop}
            className={cx('flex flex-col items-center gap-2 rounded-xl border border-dashed px-4 py-6 text-center', dragging ? 'border-accent bg-accent-soft' : 'border-line')}
          >
            <FileUp className="size-6 text-ink-muted" aria-hidden="true" />
            <div className="flex flex-wrap items-center justify-center gap-2">
              <Btn variant="primary" data-autofocus={accountId !== null ? '' : undefined} disabled={reading} onClick={() => input.current?.click()}>
                {reading ? t('expert.stmt.reading') : t('expert.stmt.pick')}
              </Btn>
              <span className="text-[0.8125rem] text-ink-muted">{t('expert.stmt.drop')}</span>
            </div>
            <p className="text-xs text-ink-muted">{t('expert.stmt.fileHint', { formats: FORMATS })}</p>
            <p className="max-w-prose text-xs text-ink-muted">{t('expert.stmt.chatHint', EXPORT)}</p>
            <input
              ref={input}
              type="file"
              accept={ACCEPT}
              className="sr-only"
              tabIndex={-1}
              aria-label={t('expert.stmt.file')}
              onChange={(e) => {
                void readFile(e.target.files?.[0]);
                e.target.value = '';
              }}
            />
          </div>

          <div>
            <label htmlFor="stmt-text" className={labelClass}>
              {t('expert.stmt.text')}
            </label>
            <textarea
              id="stmt-text"
              rows={6}
              spellCheck={false}
              autoComplete="off"
              className={cx(inputClass, 'h-auto py-2 font-mono text-xs')}
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
            <div className="mt-1.5 flex flex-wrap items-start gap-3">
              <p className="min-w-0 flex-1 text-xs text-ink-muted">{t('expert.stmt.textHint')}</p>
              <Btn size="sm" disabled={!text.trim()} onClick={readText}>
                {t('expert.stmt.read')}
              </Btn>
            </div>
          </div>
        </div>
      </div>

      <ActionBar
        status={
          error ? (
            <span className="text-danger" role="alert">
              {errorText(error)}
            </span>
          ) : pending ? (
            <span className="font-medium text-ink">{t('expert.stmt.replaceAsk')}</span>
          ) : (
            t('expert.stmt.kept')
          )
        }
      >
        {pending ? (
          <>
            <Btn autoFocus onClick={() => setPending(null)}>
              {t('expert.stmt.no')}
            </Btn>
            <Btn
              variant="danger"
              onClick={() => {
                if (accountId !== null) onOpen(pending.name, pending.sheets, accountId);
                setPending(null);
              }}
            >
              {t('expert.stmt.replaceYes')}
            </Btn>
          </>
        ) : (
          <Btn onClick={host.onClose}>{t('expert.dismiss')}</Btn>
        )}
      </ActionBar>
    </>
  );
}

