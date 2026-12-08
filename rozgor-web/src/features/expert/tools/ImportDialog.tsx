/**
 * The paste preview ("Jadvaldan joylash"): pasted rows checked as the server would check them, before
 * anything enters the draft. Columns are mapped from the header (or guessed) and can be re-mapped;
 * slashed dates ask once for their order; without a type column the amount's sign tells the type;
 * defaults fill empty cells and absent columns; a cell with an error is fixed in place — a name picked
 * for every row with the same text, or retyped. Rows with an error are never imported; at most
 * MAX_IMPORT rows go in at once, as one command. The text lives in this dialog's state only.
 */
import { useMemo, useState } from 'react';
import { CircleAlert, CircleCheck, CircleMinus, Copy as CopyIcon } from 'lucide-react';
import type { Account, Category, Member } from '../../../api/types';
import type { GridRow } from '../model/draft';
import type { NewValues } from '../model/types';
import { MAX_NOTE } from '../model/rules';
import type { ExpertT } from '../i18n';
import { TypeMark } from '../table/cells';
import { Combobox, type ChoiceItem } from '../ui/Combobox';
import { Dialog } from '../ui/Dialog';
import { Btn, Checkbox, Choice, inputClass, labelClass } from '../ui/primitives';
import { cx } from '../ui/cx';
import { MAX_PASTE_LINES, normName, parseTsv } from './paste/cells';
import {
  IMPORT_FIELDS,
  MAX_IMPORT,
  NAME_FIELDS,
  SIGN_MODES,
  buildImport,
  initialSettings,
  pickKey,
  type ImportContext,
  type ImportDefaults,
  type ImportError,
  type ImportField,
  type ImportRow,
  type ImportSettings,
  type LocaleWords,
  type NameField,
  type TextField,
} from './paste/importRows';

const PAGE = 200;

export interface ImportChoices {
  accounts: readonly ChoiceItem[];
  members: readonly ChoiceItem[];
  categories: (kind: 'expense' | 'income') => readonly ChoiceItem[];
}

interface Fix {
  index: number;
  field: ImportField;
}

const isName = (f: ImportField): f is NameField => (NAME_FIELDS as readonly string[]).includes(f);

function errorText(t: ExpertT, field: ImportField, error: ImportError): string {
  if (error === 'ambiguous' && field === 'amount') return t('expert.import.err.ambiguousAmount');
  if (error === 'ambiguous' && (field === 'date' || field === 'toAmount')) return t(field === 'date' ? 'expert.import.err.ambiguousDate' : 'expert.import.err.ambiguousAmount');
  return t(`expert.import.err.${error}`, { max: MAX_NOTE });
}

export function ImportDialog({
  t,
  initial,
  existing,
  draftOps,
  maxOps,
  timezone,
  myMemberId,
  accounts,
  categories,
  members,
  words,
  choices,
  defaultAccountId,
  onImport,
  onClose,
}: {
  t: ExpertT;
  /** Text pasted onto the grid (straight to the preview); null: start with the text box. */
  initial: string | null;
  existing: readonly GridRow[];
  draftOps: number;
  maxOps: number;
  timezone: string;
  myMemberId: number;
  accounts: readonly Account[];
  categories: readonly Category[];
  members: readonly Member[];
  words: LocaleWords;
  choices: ImportChoices;
  defaultAccountId: number | null;
  onImport: (rows: NewValues[]) => void;
  onClose: () => void;
}) {
  const ctx = useMemo<ImportContext>(() => ({ timezone, now: () => new Date(), myMemberId, accounts, categories, members, words }), [timezone, myMemberId, accounts, categories, members, words]);
  const defaults: ImportDefaults = { accountId: defaultAccountId, expenseCategoryId: null, incomeCategoryId: null, memberId: null, day: null };
  const start = (text: string) => {
    const parsed = parseTsv(text);
    return { table: parsed.rows, truncated: parsed.truncated, settings: initialSettings(parsed.rows, ctx, defaults) };
  };
  const [text, setText] = useState('');
  const [textError, setTextError] = useState(false);
  const [doc, setDoc] = useState<{ table: string[][]; truncated: boolean; settings: ImportSettings } | null>(() => (initial ? start(initial) : null));
  const [fix, setFix] = useState<Fix | null>(null);
  const [shown, setShown] = useState(PAGE);
  const [onlyFailing, setOnlyFailing] = useState(false);
  // Work done on the preview (a column mapped, a cell fixed, a row left out, a default picked) is not
  // thrown away by a stray Escape: closing then asks first, and the backdrop never closes this dialog.
  const [touched, setTouched] = useState(false);
  const [leaving, setLeaving] = useState(false);

  const preview = useMemo(() => (doc ? buildImport(doc.table, doc.settings, existing, ctx) : null), [doc, existing, ctx]);
  const setSettings = (patch: Partial<ImportSettings>) => {
    setTouched(true);
    setDoc((d) => (d ? { ...d, settings: { ...d.settings, ...patch } } : d));
  };
  const requestClose = () => {
    if (doc && touched) setLeaving(true);
    else onClose();
  };

  // ── Stage 1: the text box ─────────────────────────────────────────────────
  if (!doc || !preview) {
    const read = () => {
      const next = start(text);
      if (next.table.length === 0) return setTextError(true);
      setDoc(next);
      setText('');
    };
    return (
      <Dialog
        open
        size="lg"
        title={t('expert.tools.paste.title')}
        onClose={requestClose}
        closeLabel={t('expert.dismiss')}
        backdropCloses={false}
        initialFocus="textarea"
        footer={
          <>
            <Btn onClick={onClose}>{t('common.cancel')}</Btn>
            <Btn variant="primary" onClick={read} disabled={!text.trim()}>
              {t('expert.import.read')}
            </Btn>
          </>
        }
      >
        <label className={labelClass} htmlFor="import-text">
          {t('expert.import.textLabel')}
        </label>
        <textarea
          id="import-text"
          rows={12}
          spellCheck={false}
          autoComplete="off"
          className={cx(inputClass, 'h-auto py-2 font-mono text-xs', textError && 'border-danger')}
          value={text}
          onChange={(e) => {
            setText(e.target.value);
            setTextError(false);
          }}
        />
        <p className={cx('mt-1.5 text-xs', textError ? 'text-danger' : 'text-ink-muted')}>{textError ? t('expert.import.empty') : t('expert.import.textHint')}</p>
      </Dialog>
    );
  }

  // ── Stage 2: the preview ──────────────────────────────────────────────────
  const { table, settings } = doc;
  const data = settings.hasHeader ? table.slice(1) : table;
  const width = table.reduce((w, r) => Math.max(w, r.length), 0);
  const mapped = new Set(settings.mapping.filter((f): f is ImportField => f !== null));
  const dateCol = settings.mapping.indexOf('date');
  const example = dateCol >= 0 ? data.map((r) => r[dateCol] ?? '').find((v) => /^\s*\d{1,2}\/\d{1,2}\//.test(v)) : undefined;
  const visibleRows = onlyFailing ? preview.rows.filter((r) => !r.excluded && !r.values) : preview.rows;
  const toAdd = preview.rows.filter((r) => r.values && !r.excluded && !r.over).map((r) => r.values!);
  const blocker = !mapped.has('amount')
    ? t('expert.import.needAmount')
    : preview.needsDayOrder
      ? t('expert.import.needOrder')
      : preview.failing > 0
        ? t('expert.import.fixFirst')
        : null;

  const setMapping = (col: number, field: ImportField | null) =>
    setSettings({ mapping: Array.from({ length: width }, (_, c) => (c === col ? field : settings.mapping[c] === field && field !== null ? null : (settings.mapping[c] ?? null))) });
  const setDefaults = (patch: Partial<ImportDefaults>) => setSettings({ defaults: { ...settings.defaults, ...patch } });
  const toggleRow = (index: number, include: boolean) => {
    const excluded = new Set(settings.excluded);
    if (include) excluded.delete(index);
    else excluded.add(index);
    setSettings({ excluded });
  };

  const fixRow = fix ? preview.rows[fix.index] : undefined;

  return (
    <Dialog
      open
      size="xl"
      title={t('expert.tools.paste.title')}
      onClose={requestClose}
      closeLabel={t('expert.dismiss')}
      backdropCloses={false}
      footer={
        leaving ? (
          <div className="flex w-full flex-wrap items-center gap-3">
            <p className="flex-1 text-[0.8125rem] font-medium" role="alert">
              {t('expert.import.leave.text')}
            </p>
            <Btn autoFocus onClick={() => setLeaving(false)}>
              {t('expert.import.leave.stay')}
            </Btn>
            <Btn variant="danger" onClick={onClose}>
              {t('expert.import.leave.close')}
            </Btn>
          </div>
        ) : (
          <div className="flex w-full flex-wrap items-center gap-3">
            <p className="flex-1 text-[0.8125rem] text-ink-muted tabular" role="status">
              {t('expert.import.summary', { ready: preview.ready, failing: preview.failing, dups: preview.duplicates })}
              {blocker ? <span className="ml-2 text-danger">{blocker}</span> : null}
            </p>
            <Btn
              onClick={() => {
                setDoc(null);
                setFix(null);
                setTouched(false);
              }}
            >
              {t('expert.import.back')}
            </Btn>
            {preview.failing > 0 ? (
              <Btn onClick={() => setSettings({ excluded: new Set([...settings.excluded, ...preview.rows.filter((r) => !r.values).map((r) => r.index)]) })}>
                {t('expert.import.excludeFailing')}
              </Btn>
            ) : null}
            <Btn variant="primary" disabled={blocker !== null || toAdd.length === 0} onClick={() => onImport(toAdd)}>
              {t('expert.import.add', { count: toAdd.length })}
            </Btn>
          </div>
        )
      }
    >
      <div className="space-y-3">
        <div className="flex flex-wrap items-end gap-x-5 gap-y-3">
          <label className="flex items-center gap-2 text-[0.8125rem]">
            <Checkbox checked={settings.hasHeader} onChange={(e) => setSettings({ hasHeader: e.target.checked })} />
            {t('expert.import.hasHeader')}
          </label>
          {!preview.hasTypeColumn ? (
            <label className="text-[0.8125rem]">
              <span className={labelClass}>{t('expert.import.sign')}</span>
              <select className={cx(inputClass, 'w-auto')} value={settings.sign} onChange={(e) => setSettings({ sign: e.target.value as ImportSettings['sign'] })}>
                {SIGN_MODES.map((m) => (
                  <option key={m} value={m}>
                    {t(`expert.import.sign.${m}`)}
                  </option>
                ))}
              </select>
            </label>
          ) : null}
          {preview.needsDayOrder || settings.dayOrder ? (
            <div className="text-[0.8125rem]">
              <span className={labelClass}>{example ? t('expert.import.dayOrderAsk', { example: example.trim() }) : t('expert.import.dayOrder')}</span>
              <Choice
                label={t('expert.import.dayOrder')}
                value={settings.dayOrder ?? ('' as 'dmy')}
                options={[
                  { value: 'dmy', label: t('expert.import.dmy') },
                  { value: 'mdy', label: t('expert.import.mdy') },
                ]}
                onChange={(dayOrder) => setSettings({ dayOrder })}
              />
            </div>
          ) : null}
        </div>

        <fieldset className="rounded-xl border border-line p-3">
          <legend className="px-1 text-xs font-medium text-ink-muted">{t('expert.import.defaults')}</legend>
          <div className="grid grid-cols-5 gap-3">
            <DefaultPick t={t} label={t('expert.col.account')} items={choices.accounts} value={settings.defaults.accountId} onPick={(accountId) => setDefaults({ accountId })} />
            <DefaultPick t={t} label={t('expert.import.def.expenseCategory')} items={choices.categories('expense')} value={settings.defaults.expenseCategoryId} onPick={(expenseCategoryId) => setDefaults({ expenseCategoryId })} />
            <DefaultPick t={t} label={t('expert.import.def.incomeCategory')} items={choices.categories('income')} value={settings.defaults.incomeCategoryId} onPick={(incomeCategoryId) => setDefaults({ incomeCategoryId })} />
            <DefaultPick t={t} label={t('expert.col.member')} items={choices.members} value={settings.defaults.memberId ?? myMemberId} onPick={(memberId) => setDefaults({ memberId })} />
            <label>
              <span className={labelClass}>{t('expert.col.date')}</span>
              <input type="date" className={inputClass} value={settings.defaults.day ?? ''} onChange={(e) => setDefaults({ day: e.target.value || null })} />
            </label>
          </div>
        </fieldset>

        {doc.truncated ? <Note>{t('expert.import.truncated', { max: MAX_PASTE_LINES })}</Note> : null}
        {preview.dayOrderConflict ? <Note tone="danger">{t('expert.import.dayOrderConflict')}</Note> : null}
        {preview.over > 0 ? <Note tone="warning">{t('expert.import.overWarn', { max: MAX_IMPORT, count: preview.over })}</Note> : null}
        {draftOps + toAdd.length > maxOps ? <Note tone="warning">{t('expert.import.draftWarn', { draft: draftOps, total: draftOps + toAdd.length, max: maxOps })}</Note> : null}

        {fix && fixRow ? (
          <FixBar
            key={`${fix.index}-${fix.field}`}
            t={t}
            fix={fix}
            row={fixRow}
            rows={preview.rows}
            settings={settings}
            choices={choices}
            onSettings={setSettings}
            onClose={() => setFix(null)}
          />
        ) : null}

        <div className="flex items-center justify-between">
          <label className="flex items-center gap-2 text-[0.8125rem]">
            <Checkbox checked={onlyFailing} onChange={(e) => setOnlyFailing(e.target.checked)} />
            {t('expert.import.onlyFailing')}
          </label>
        </div>

        <div className="overflow-x-auto rounded-xl border border-line">
          <table className="w-full border-collapse text-[0.8125rem]">
            <thead className="bg-surface-muted text-left text-xs">
              <tr>
                <th scope="col" className="w-0 px-2 py-1.5">
                  <span className="sr-only">{t('expert.import.include')}</span>
                </th>
                <th scope="col" className="w-0 px-2 py-1.5 font-medium text-ink-muted">
                  {t('expert.import.row')}
                </th>
                <th scope="col" className="w-0 px-2 py-1.5 font-medium text-ink-muted">
                  {t('expert.col.type')}
                </th>
                {Array.from({ length: width }, (_, c) => (
                  <th key={c} scope="col" className="min-w-32 px-2 py-1.5 align-bottom font-normal">
                    <select
                      aria-label={t('expert.import.column', { n: c + 1 })}
                      className={cx(inputClass, 'h-7 text-xs', settings.mapping[c] ? 'font-medium' : 'text-ink-muted')}
                      value={settings.mapping[c] ?? ''}
                      onChange={(e) => setMapping(c, (e.target.value || null) as ImportField | null)}
                    >
                      <option value="">{t('expert.import.skipColumn')}</option>
                      {IMPORT_FIELDS.map((f) => (
                        <option key={f} value={f}>
                          {t(`expert.col.${f}`)}
                        </option>
                      ))}
                    </select>
                    {settings.hasHeader ? <span className="mt-0.5 block truncate text-ink-muted">{table[0]?.[c] ?? ''}</span> : null}
                  </th>
                ))}
                <th scope="col" className="min-w-48 px-2 py-1.5 font-medium text-ink-muted">
                  {t('expert.import.result')}
                </th>
              </tr>
            </thead>
            <tbody>
              {visibleRows.slice(0, shown).map((row) => (
                <PreviewRow
                  key={row.index}
                  t={t}
                  row={row}
                  cells={data[row.index] ?? []}
                  width={width}
                  mapping={settings.mapping}
                  active={fix?.index === row.index ? fix.field : null}
                  onInclude={(include) => toggleRow(row.index, include)}
                  onFix={(field) => setFix({ index: row.index, field })}
                />
              ))}
            </tbody>
          </table>
        </div>
        {visibleRows.length > shown ? (
          <Btn size="sm" onClick={() => setShown((n) => n + PAGE)}>
            {t('expert.filter.more', { count: visibleRows.length - shown })}
          </Btn>
        ) : null}
      </div>
    </Dialog>
  );
}

function Note({ children, tone = 'info' }: { children: string; tone?: 'info' | 'warning' | 'danger' }) {
  return (
    <p className={cx('rounded-lg px-3 py-2 text-[0.8125rem]', tone === 'danger' ? 'bg-danger-soft text-danger' : tone === 'warning' ? 'bg-warning-soft' : 'bg-surface-muted text-ink-muted')} role={tone === 'info' ? undefined : 'alert'}>
      {children}
    </p>
  );
}

function DefaultPick({ t, label, items, value, onPick }: { t: ExpertT; label: string; items: readonly ChoiceItem[]; value: number | null; onPick: (v: number) => void }) {
  return (
    <div className="min-w-0">
      <span className={labelClass}>{label}</span>
      <Combobox label={label} items={items} value={value} onPick={onPick} placeholder={t('expert.import.def.none')} noMatches={t('expert.grid.noMatches')} pickOne={t('expert.combo.pickOne')} />
    </div>
  );
}

function PreviewRow({
  t,
  row,
  cells,
  width,
  mapping,
  active,
  onInclude,
  onFix,
}: {
  t: ExpertT;
  row: ImportRow;
  cells: readonly string[];
  width: number;
  mapping: readonly (ImportField | null)[];
  active: ImportField | null;
  onInclude: (include: boolean) => void;
  onFix: (field: ImportField) => void;
}) {
  const errors = Object.entries(row.errors) as [ImportField, ImportError][];
  const failing = !row.excluded && !row.values;
  const status = row.excluded ? 'skipped' : row.over ? 'over' : failing ? 'failing' : 'ready';
  return (
    <tr className={cx('border-t border-line/70 align-top', row.excluded && 'text-ink-muted', failing && 'bg-danger-soft/40')}>
      <td className="px-2 py-1">
        <Checkbox aria-label={`${t('expert.import.include')}: ${row.index + 1}`} checked={!row.excluded} onChange={(e) => onInclude(e.target.checked)} />
      </td>
      <td className="px-2 py-1 text-ink-muted tabular">{row.index + 1}</td>
      <td className="px-2 py-1">{row.type ? <TypeMark type={row.type} label={t(`expert.typeShort.${row.type}`)} full={t(`tx.type.${row.type}`)} /> : null}</td>
      {Array.from({ length: width }, (_, c) => {
        const field = mapping[c] ?? null;
        const value = field ? (row.text[field] ?? '') : (cells[c] ?? '');
        const error = field ? row.errors[field] : undefined;
        if (!field) {
          return (
            <td key={c} className="max-w-60 truncate px-2 py-1 text-ink-muted">
              {value}
            </td>
          );
        }
        return (
          <td key={c} className="max-w-60 px-1 py-0.5">
            <button
              type="button"
              onClick={() => onFix(field)}
              title={error ? errorText(t, field, error) : t('expert.import.fix')}
              aria-label={`${t(`expert.col.${field}`)}: ${value || t('expert.empty')}${error ? ` — ${errorText(t, field, error)}` : ''}`}
              className={cx(
                'block w-full truncate rounded px-1 py-0.5 text-left hover:bg-hover',
                error && !row.excluded && 'text-danger shadow-[inset_0_0_0_1.5px_var(--danger)]',
                active === field && 'outline-2 outline-accent',
              )}
            >
              {value || ' '}
            </button>
          </td>
        );
      })}
      <td className="px-2 py-1">
        <span className="flex items-start gap-1.5">
          {status === 'ready' ? (
            <CircleCheck className="mt-0.5 size-3.5 shrink-0 text-positive" aria-hidden="true" />
          ) : status === 'failing' ? (
            <CircleAlert className="mt-0.5 size-3.5 shrink-0 text-danger" aria-hidden="true" />
          ) : (
            <CircleMinus className="mt-0.5 size-3.5 shrink-0 text-ink-muted" aria-hidden="true" />
          )}
          <span className="min-w-0">
            {status === 'ready' ? t('expert.import.ready') : status === 'skipped' ? t('expert.import.skipped') : status === 'over' ? t('expert.import.overRow', { max: MAX_IMPORT }) : null}
            {status === 'failing'
              ? errors.map(([field, error]) => (
                  <button key={field} type="button" className="block text-left text-danger hover:underline" onClick={() => onFix(field)}>
                    {`${t(`expert.col.${field}`)}: ${errorText(t, field, error)}`}
                  </button>
                ))
              : null}
            {row.duplicateOf && !row.excluded ? (
              <span className="mt-0.5 flex items-center gap-1 text-xs text-warning" title={t('expert.import.duplicateHint')}>
                <CopyIcon className="size-3" aria-hidden="true" />
                {t('expert.import.duplicate')}
              </span>
            ) : null}
          </span>
        </span>
      </td>
    </tr>
  );
}

/** Fixing one cell: a name picked (for every row with this text, or this row), or a value retyped. */
function FixBar({
  t,
  fix,
  row,
  rows,
  settings,
  choices,
  onSettings,
  onClose,
}: {
  t: ExpertT;
  fix: Fix;
  row: ImportRow;
  rows: readonly ImportRow[];
  settings: ImportSettings;
  choices: ImportChoices;
  onSettings: (patch: Partial<ImportSettings>) => void;
  onClose: () => void;
}) {
  const { field } = fix;
  const current = row.text[field] ?? '';
  const same = current.trim() ? rows.filter((r) => normName(r.text[field] ?? '') === normName(current)) : [row];
  const [applyAll, setApplyAll] = useState(same.length > 1);
  const [value, setValue] = useState(current);
  const error = row.errors[field];

  const pick = (id: number) => {
    const nameField = field as NameField;
    if (applyAll && current.trim()) {
      const picks = new Map(settings.picks);
      picks.set(pickKey(nameField, current), id);
      // A row-level pick for these rows would hide the shared one.
      const rowPicks = new Map(settings.rowPicks);
      for (const r of same) {
        const own = rowPicks.get(r.index);
        if (own && own[nameField] !== undefined) {
          const rest = { ...own };
          delete rest[nameField];
          rowPicks.set(r.index, rest);
        }
      }
      onSettings({ picks, rowPicks });
    } else {
      const rowPicks = new Map(settings.rowPicks);
      rowPicks.set(row.index, { ...rowPicks.get(row.index), [nameField]: id });
      onSettings({ rowPicks });
    }
    onClose();
  };

  const retype = (text: string) => {
    const textField = field as TextField;
    const edits = new Map(settings.edits);
    for (const r of applyAll ? same : [row]) edits.set(r.index, { ...edits.get(r.index), [textField]: text });
    onSettings({ edits });
    onClose();
  };

  const kind: 'expense' | 'income' = row.type === 'income' ? 'income' : 'expense';
  const items = field === 'category' ? choices.categories(kind) : field === 'member' ? choices.members : choices.accounts;
  return (
    <div className="space-y-2 rounded-xl border border-accent/40 bg-accent-soft/40 p-3" role="group" aria-label={t('expert.import.fix')}>
      <p className="text-[0.8125rem]">
        <span className="font-semibold">{`${t('expert.import.row')} ${row.index + 1} · ${t(`expert.col.${field}`)}`}</span>
        {current ? <span className="text-ink-muted">{` · «${current}»`}</span> : null}
        {error ? <span className="ml-2 text-danger">{errorText(t, field, error)}</span> : null}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        {isName(field) ? (
          <Combobox label={t(`expert.col.${field}`)} items={items} value={null} onPick={pick} autoFocus noMatches={t('expert.grid.noMatches')} pickOne={t('expert.combo.pickOne')} className="w-72" />
        ) : field === 'type' ? (
          <Choice
            label={t('expert.col.type')}
            value={(row.type ?? '') as 'expense'}
            options={(['expense', 'income', 'transfer'] as const).map((v) => ({ value: v, label: t(`tx.type.${v}`) }))}
            onChange={(v) => retype(v)}
          />
        ) : (
          <form
            className="flex gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              retype(value);
            }}
          >
            <input aria-label={t('expert.import.newValue')} className={cx(inputClass, 'w-64')} value={value} autoFocus onChange={(e) => setValue(e.target.value)} />
            <Btn type="submit" size="md">
              {t('expert.bulk.apply')}
            </Btn>
          </form>
        )}
        {same.length > 1 ? (
          <label className="flex items-center gap-2 text-[0.8125rem]">
            <Checkbox checked={applyAll} onChange={(e) => setApplyAll(e.target.checked)} />
            {t('expert.import.applyAll', { text: current, count: same.length })}
          </label>
        ) : null}
        <Btn size="sm" variant="ghost" onClick={onClose}>
          {t('common.cancel')}
        </Btn>
      </div>
    </div>
  );
}
