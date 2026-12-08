/**
 * Step 2, "Ustunlar": the sheet, the header row and what each column means (found or guessed by
 * layout.ts, changed here), how to read signs and slashed dates, and the rows that are not data or
 * not readable — shown, fixable by retyping, or left out. Moving on needs a date and an amount column
 * and no row left with an error.
 */
import { useState } from 'react';
import { MAX_NOTE } from '../../model/rules';
import { cx } from '../../ui/cx';
import { Btn, Checkbox, Choice, inputClass, labelClass } from '../../ui/primitives';
import { SIGN_MODES, type SignMode } from '../paste/importRows';
import { lineOf, toggled, withSheet, type StatementDoc } from './doc';
import { dedupeMapping, fieldOfHeader, guessMapping, HEADER_SCAN, mappingGaps, setColumn, STATEMENT_FIELDS, type StatementField } from './layout';
import { ActionBar, Note, Section } from './parts';
import type { ParsedStatement, RowError, StatementRow } from './rows';
import { PAGE, type StatementHost } from './view';
import type { ExpertT } from '../../i18n';

const PREVIEW_ROWS = 8;

function rowErrorText(t: ExpertT, field: StatementField, error: RowError): string {
  switch (error) {
    case 'both':
      return t('expert.stmt.err.both');
    case 'ambiguous':
      return field === 'date' ? t('expert.import.err.ambiguousDate') : t('expert.import.err.ambiguousAmount');
    case 'type':
      return t('expert.import.err.invalid');
    default:
      return t(`expert.import.err.${error}`, { max: MAX_NOTE });
  }
}

export function ColumnsStep({
  host,
  doc,
  parsed,
  onPatch,
  onNext,
  onBack,
}: {
  host: StatementHost;
  doc: StatementDoc;
  parsed: ParsedStatement;
  onPatch: (p: Partial<StatementDoc>) => void;
  onNext: () => void;
  onBack: () => void;
}) {
  const { t } = host;
  const [showNotData, setShowNotData] = useState(false);
  const [limit, setLimit] = useState(PAGE);
  const sheet = doc.sheets[doc.sheet]!;
  const table = sheet.rows;
  const width = table.reduce((w, r) => Math.max(w, r.length), 0);
  const start = doc.headerRow === null ? 0 : doc.headerRow + 1;
  const preview = table.slice(start, start + PREVIEW_ROWS);
  const gaps = mappingGaps(doc.mapping);
  const outIn = doc.mapping.includes('out') || doc.mapping.includes('in');
  const problems = parsed.rows.filter((r) => r.excluded || Object.keys(r.errors).length > 0);
  const failing = parsed.rows.filter((r) => !r.excluded && Object.keys(r.errors).length > 0);
  const blocker = gaps.date
    ? t('expert.stmt.needDate')
    : gaps.amount
      ? t('expert.stmt.needAmount')
      : parsed.needsDayOrder
        ? t('expert.import.needOrder')
        : failing.length > 0
          ? t('expert.import.fixFirst')
          : null;

  const setHeader = (value: string) => {
    if (value === '') return onPatch({ headerRow: null, mapping: pad(guessMapping(table)) });
    const row = Number(value);
    onPatch({ headerRow: row, mapping: pad(dedupeMapping((table[row] ?? []).map((c) => (c.trim() ? fieldOfHeader(c) : null)))) });
  };
  const pad = (m: readonly (StatementField | null)[]) => Array.from({ length: width }, (_, i) => m[i] ?? null);
  const headerOf = (col: number) => (doc.headerRow === null ? '' : clip((table[doc.headerRow]?.[col] ?? '').trim(), 40));
  const retype = (source: number, field: StatementField, value: string) => {
    const edits = new Map(doc.edits);
    edits.set(source, { ...edits.get(source), [field]: value });
    onPatch({ edits });
  };
  const exampleDate = (() => {
    const col = doc.mapping.indexOf('date');
    return col < 0 ? undefined : table.slice(start).map((r) => r[col] ?? '').find((v) => /^\s*\d{1,2}\/\d{1,2}\//.test(v));
  })();
  const orderText = parsed.order === 'asc' ? t('expert.stmt.order.asc') : parsed.orderBy === 'chain' ? t('expert.stmt.order.descChain') : t('expert.stmt.order.desc');

  return (
    <>
      <div className="flex flex-wrap items-end gap-x-5 gap-y-3">
        {doc.sheets.length > 1 ? (
          <label className="text-[0.8125rem]">
            <span className={labelClass}>{t('expert.stmt.sheet')}</span>
            <select className={cx(inputClass, 'w-auto')} value={doc.sheet} onChange={(e) => onPatch(withSheet(doc, Number(e.target.value)))}>
              {doc.sheets.map((s, i) => (
                <option key={i} value={i}>
                  {t('expert.stmt.sheetOption', { name: s.name || String(i + 1), count: s.rows.length })}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        <label className="text-[0.8125rem]">
          <span className={labelClass}>{t('expert.stmt.header')}</span>
          <select className={cx(inputClass, 'w-auto max-w-80')} value={doc.headerRow ?? ''} onChange={(e) => setHeader(e.target.value)}>
            <option value="">{t('expert.stmt.noHeader')}</option>
            {table.slice(0, HEADER_SCAN).map((r, i) => (
              <option key={i} value={i}>
                {t('expert.stmt.headerRow', { n: lineOf(doc, i), text: clip(r.filter((c) => c.trim()).join(' · '), 60) })}
              </option>
            ))}
          </select>
        </label>
        {parsed.signMatters ? (
          <label className="text-[0.8125rem]">
            <span className={labelClass}>{t('expert.import.sign')}</span>
            <select className={cx(inputClass, 'w-auto')} value={doc.sign} onChange={(e) => onPatch({ sign: e.target.value as SignMode })}>
              {SIGN_MODES.map((m) => (
                <option key={m} value={m}>
                  {t(`expert.import.sign.${m}`)}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        {parsed.needsDayOrder || doc.dayOrder ? (
          <div className="text-[0.8125rem]">
            <span className={labelClass}>{exampleDate ? t('expert.import.dayOrderAsk', { example: exampleDate.trim() }) : t('expert.import.dayOrder')}</span>
            <Choice
              label={t('expert.import.dayOrder')}
              value={doc.dayOrder ?? ('' as 'dmy')}
              options={[
                { value: 'dmy', label: t('expert.import.dmy') },
                { value: 'mdy', label: t('expert.import.mdy') },
              ]}
              onChange={(dayOrder) => onPatch({ dayOrder })}
            />
          </div>
        ) : null}
      </div>

      <div className="space-y-1">
        {sheet.truncated ? <Note tone="warning">{t('expert.stmt.truncated', { max: table.length })}</Note> : null}
        {parsed.dayOrderConflict ? <Note tone="danger">{t('expert.import.dayOrderConflict')}</Note> : null}
        {parsed.rows.length > 1 ? <Note>{orderText}</Note> : null}
        <Note>{parsed.timed ? t('expert.stmt.seconds.timed') : t('expert.stmt.seconds.untimed')}</Note>
      </div>

      <div className="overflow-x-auto rounded-xl border border-line">
        <table className="w-full border-collapse text-[0.8125rem]">
          <caption className="sr-only">{t('expert.stmt.preview')}</caption>
          <thead className="bg-surface-muted text-left text-xs">
            <tr>
              <th scope="col" className="w-0 px-2 py-1.5 align-bottom font-normal whitespace-nowrap text-ink-muted">
                {t('expert.import.row')}
              </th>
              {Array.from({ length: width }, (_, c) => (
                <th key={c} scope="col" className="min-w-32 px-2 py-1.5 align-bottom font-normal">
                  <select
                    // The column it maps, by its header when there is one; the chosen meaning is the value read out.
                    aria-label={headerOf(c) ? t('expert.stmt.columnNamed', { n: c + 1, name: headerOf(c) }) : t('expert.import.column', { n: c + 1 })}
                    className={cx(inputClass, 'h-7 text-xs', doc.mapping[c] ? 'font-medium' : 'text-ink-muted')}
                    value={doc.mapping[c] ?? ''}
                    onChange={(e) => onPatch({ mapping: setColumn(doc.mapping, c, (e.target.value || null) as StatementField | null) })}
                  >
                    <option value="">{t('expert.stmt.field.none')}</option>
                    {STATEMENT_FIELDS.map((f) => (
                      <option key={f} value={f}>
                        {t(`expert.stmt.field.${f}`)}
                      </option>
                    ))}
                  </select>
                  {doc.headerRow !== null ? (
                    <span className="mt-0.5 block truncate text-ink-muted" aria-hidden="true">
                      {table[doc.headerRow]?.[c] ?? ''}
                    </span>
                  ) : null}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {preview.map((r, i) => (
              <tr key={i} className="border-t border-line">
                <th scope="row" className="px-2 py-1 text-right font-normal text-ink-muted tabular">
                  {lineOf(doc, start + i)}
                </th>
                {Array.from({ length: width }, (_, c) => (
                  <td key={c} className={cx('max-w-60 truncate px-2 py-1', doc.mapping[c] ? '' : 'text-ink-muted')}>
                    {r[c] ?? ''}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {problems.length > 0 ? (
        <Section title={t('expert.stmt.problems')}>
          <ul className="divide-y divide-line">
            {problems.slice(0, limit).map((row) => (
              <ProblemRow
                key={row.source}
                t={t}
                row={row}
                line={lineOf(doc, row.source)}
                outIn={outIn}
                onRetype={retype}
                onUse={(use) => onPatch({ excluded: toggled(doc.excluded, row.source, !use) })}
              />
            ))}
          </ul>
          {problems.length > limit ? (
            <Btn size="sm" variant="ghost" onClick={() => setLimit((l) => l + PAGE)}>
              {t('expert.stmt.more', { count: Math.min(PAGE, problems.length - limit) })}
            </Btn>
          ) : null}
        </Section>
      ) : null}

      {parsed.notData.length > 0 ? (
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[0.8125rem] font-medium">{`${t('expert.stmt.notData')}: ${parsed.notData.length}`}</span>
            <Btn size="sm" variant="ghost" aria-expanded={showNotData} onClick={() => setShowNotData((v) => !v)}>
              {showNotData ? t('expert.stmt.hide') : t('expert.stmt.show')}
            </Btn>
          </div>
          {showNotData ? (
            <div className="mt-1 space-y-1">
              <Note>{t('expert.stmt.notDataHint')}</Note>
              <ul className="max-h-48 overflow-auto rounded-lg border border-line text-xs">
                {parsed.notData.slice(0, PAGE).map((source) => (
                  <li key={source} className="flex gap-2 border-b border-line px-2 py-1 last:border-b-0">
                    <span className="w-16 shrink-0 text-ink-muted tabular">{t('expert.stmt.rowNo', { n: lineOf(doc, source) })}</span>
                    <span className="min-w-0 truncate">{(table[source] ?? []).filter((c) => c.trim()).join(' · ')}</span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
      ) : null}

      <ActionBar
        status={
          <>
            {t('expert.stmt.counts', { live: parsed.live, failing: parsed.failing, excluded: parsed.excluded, notData: parsed.notData.length })}
            {blocker ? <span className="ml-2 text-danger">{blocker}</span> : null}
          </>
        }
      >
        <Btn onClick={onBack}>{t('expert.stmt.back')}</Btn>
        {failing.length > 0 ? (
          <Btn onClick={() => onPatch({ excluded: new Set([...doc.excluded, ...failing.map((r) => r.source)]) })}>{t('expert.import.excludeFailing')}</Btn>
        ) : null}
        <Btn variant="primary" data-autofocus="" disabled={blocker !== null || parsed.live === 0} onClick={onNext}>
          {t('expert.stmt.toReview')}
        </Btn>
      </ActionBar>
    </>
  );
}

function clip(text: string, max: number): string {
  return text.length > max ? `${text.slice(0, max - 1)}…` : text;
}

function ProblemRow({
  t,
  row,
  line,
  outIn,
  onRetype,
  onUse,
}: {
  t: ExpertT;
  row: StatementRow;
  /** The row's own number in the file. */
  line: number;
  outIn: boolean;
  onRetype: (source: number, field: StatementField, value: string) => void;
  onUse: (use: boolean) => void;
}) {
  const errors = Object.entries(row.errors) as [StatementField, RowError][];
  // What to retype for each error: an out / in problem is fixed in either column.
  const fields = new Set<StatementField>();
  for (const [field] of errors) {
    if ((field === 'amount' && outIn) || field === 'out' || field === 'in') {
      fields.add('out');
      fields.add('in');
    } else fields.add(field);
  }
  const label = t('expert.stmt.rowNo', { n: line });
  return (
    <li className="flex flex-wrap items-start gap-x-4 gap-y-2 py-2">
      <label className="flex w-40 shrink-0 items-center gap-2 text-[0.8125rem]">
        <Checkbox checked={!row.excluded} onChange={(e) => onUse(e.target.checked)} aria-label={`${label}: ${t('expert.stmt.use')}`} />
        <span className="tabular">{label}</span>
      </label>
      <div className="min-w-0 flex-1 space-y-1.5">
        <p className="truncate text-xs text-ink-muted">{Object.values(row.text).filter(Boolean).join(' · ')}</p>
        {errors.map(([field, error]) => (
          <p key={field} className="text-xs text-danger">{`${t(`expert.stmt.field.${field === 'amount' && outIn ? 'out' : field}`)}: ${rowErrorText(t, field, error)}`}</p>
        ))}
        {!row.excluded && fields.size > 0 ? (
          <div className="flex flex-wrap gap-2">
            {[...fields].map((field) => (
              <label key={field} className="text-xs">
                <span className="mb-0.5 block text-ink-muted">{t(`expert.stmt.field.${field}`)}</span>
                <input
                  className={cx(inputClass, 'h-7 w-40 text-xs')}
                  aria-label={`${label} · ${t(`expert.stmt.field.${field}`)}`}
                  defaultValue={row.text[field] ?? ''}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') onRetype(row.source, field, e.currentTarget.value);
                  }}
                  onBlur={(e) => {
                    if (e.currentTarget.value !== (row.text[field] ?? '')) onRetype(row.source, field, e.currentTarget.value);
                  }}
                />
              </label>
            ))}
          </div>
        ) : null}
      </div>
    </li>
  );
}
