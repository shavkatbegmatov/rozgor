/**
 * Step 2, "Ustunlar": the sheet, the header row and what each column means (found or guessed by
 * layout.ts, changed here), how to read signs and slashed dates, the direction of each word of a type
 * column («Yoʻnalish soʻzlari»: one choice per word, the guesses shown), and the rows that are not
 * data or not readable — shown, fixable by retyping, or left out. A row that only waits for its word's
 * direction is not listed one by one: the choice above fixes all of them. Moving on needs a date and
 * an amount column and no row left with an error.
 */
import { useState } from 'react';
import { MAX_NOTE } from '../../model/rules';
import { cx } from '../../ui/cx';
import { Btn, Checkbox, Choice, inputClass, labelClass } from '../../ui/primitives';
import { SIGN_MODES, type SignMode } from '../paste/importRows';
import { lineOf, toggled, withSheet, type StatementDoc } from './doc';
import { HEADER_SCAN, mappingFor, mappingGaps, setColumn, STATEMENT_FIELDS, type StatementField } from './layout';
import { ActionBar, Note, Section } from './parts';
import { waitsForWord, type ParsedStatement, type RowError, type StatementRow, type TypeWord, type WordDirection } from './rows';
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
  const [showUnread, setShowUnread] = useState(false);
  const [limit, setLimit] = useState(PAGE);
  const sheet = doc.sheets[doc.sheet]!;
  const chat = sheet.chat;
  const accountCard = host.lookups.account(doc.accountId)?.cardLast4;
  const table = sheet.rows;
  const width = table.reduce((w, r) => Math.max(w, r.length), 0);
  const start = doc.headerRow === null ? 0 : doc.headerRow + 1;
  const preview = table.slice(start, start + PREVIEW_ROWS);
  const gaps = mappingGaps(doc.mapping);
  const outIn = doc.mapping.includes('out') || doc.mapping.includes('in');
  const listed = new Set(parsed.typeWords.map((w) => w.key));
  // Rows one word choice fixes are counted, not listed; every other row with an error or left out is.
  const waiting = parsed.rows.filter((r) => waitsForWord(r, listed));
  const problems = parsed.rows.filter((r) => (r.excluded || Object.keys(r.errors).length > 0) && !waitsForWord(r, listed));
  const failing = parsed.rows.filter((r) => !r.excluded && Object.keys(r.errors).length > 0);
  const blocker = gaps.date
    ? t('expert.stmt.needDate')
    : gaps.amount
      ? t('expert.stmt.needAmount')
      : parsed.needsDayOrder
        ? t('expert.import.needOrder')
        : failing.length > 0
          ? failing.length === waiting.length
            ? t('expert.stmt.needWords')
            : t('expert.import.fixFirst')
          : null;

  const setHeader = (value: string) => {
    const headerRow = value === '' ? null : Number(value);
    onPatch({ headerRow, mapping: mappingFor(table, headerRow) });
  };
  const chooseWord = (key: string, direction: WordDirection) => onPatch({ typeWords: new Map(doc.typeWords).set(key, direction) });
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
  // The order is told only when something told it; nothing is said of it when no row has a day.
  const orderText =
    parsed.orderBy !== 'none'
      ? parsed.order === 'asc'
        ? t('expert.stmt.order.asc')
        : parsed.orderBy === 'chain'
          ? t('expert.stmt.order.descChain')
          : t('expert.stmt.order.desc')
      : parsed.rows.filter((r) => r.day !== null).length > 1
        ? t('expert.stmt.order.none')
        : null;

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
        {chat?.card && accountCard && chat.card !== accountCard ? (
          <Note tone="danger">{t('expert.stmt.chat.otherCard', { card: chat.card, account: host.accountName(doc.accountId), accountCard })}</Note>
        ) : chat?.card && !accountCard ? (
          <Note tone="warning">{t('expert.stmt.chat.card', { card: chat.card, account: host.accountName(doc.accountId) })}</Note>
        ) : null}
        {chat && chat.unread.length > 0 ? (
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <Note tone="warning">{t('expert.stmt.chat.unread', { count: chat.unread.length })}</Note>
              <Btn size="sm" variant="ghost" aria-expanded={showUnread} onClick={() => setShowUnread((v) => !v)}>
                {showUnread ? t('expert.stmt.hide') : t('expert.stmt.show')}
              </Btn>
            </div>
            {showUnread ? (
              <ul aria-label={t('expert.stmt.chat.unread', { count: chat.unread.length })} className="my-1 max-h-48 overflow-auto rounded-lg border border-line text-xs">
                {chat.unread.slice(0, PAGE).map((line, i) => (
                  <li key={i} className="border-b border-line px-2 py-1 break-words last:border-b-0">
                    {line}
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        ) : null}
        {chat && chat.signless > 0 ? <Note>{t('expert.stmt.chat.signless', { count: chat.signless })}</Note> : null}
        {chat && chat.repeated > 0 ? <Note>{t('expert.stmt.chat.repeated', { count: chat.repeated })}</Note> : null}
        {chat && chat.other > 0 ? <Note>{t('expert.stmt.chat.other', { count: chat.other })}</Note> : null}
        {sheet.truncated ? <Note tone="warning">{t('expert.stmt.truncated', { max: table.length })}</Note> : null}
        {parsed.dayOrderConflict ? <Note tone="danger">{t('expert.import.dayOrderConflict')}</Note> : null}
        {orderText ? <Note>{orderText}</Note> : null}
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

      {parsed.typeWords.length > 0 ? <TypeWords t={t} words={parsed.typeWords} more={parsed.typeWordsMore} chosen={doc.typeWords} onChoose={chooseWord} /> : null}

      {problems.length > 0 || waiting.length > 0 ? (
        <Section title={t('expert.stmt.problems')}>
          {waiting.length > 0 ? <Note tone="danger">{t('expert.stmt.words.rowsWaiting', { count: waiting.length })}</Note> : null}
          {problems.length > 0 ? (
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
          ) : null}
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

/**
 * «Yoʻnalish soʻzlari»: each word of the type column, how many rows carry it and the direction they
 * take — a choice per word (one Tab stop each). A guess is marked as one; a word with no direction
 * shows no choice and says it waits for one. Words, counts and choices line up as table columns; a
 * long word is cut, its full text in the tooltip.
 */
function TypeWords({
  t,
  words,
  more,
  chosen,
  onChoose,
}: {
  t: ExpertT;
  words: readonly TypeWord[];
  more: number;
  chosen: ReadonlyMap<string, WordDirection>;
  onChoose: (key: string, direction: WordDirection) => void;
}) {
  const options = [
    { value: 'out' as const, label: t('expert.stmt.field.out') },
    { value: 'in' as const, label: t('expert.stmt.field.in') },
  ];
  return (
    <Section title={t('expert.stmt.words.title')}>
      <Note>{t('expert.stmt.words.hint')}</Note>
      <table className="w-full border-collapse text-[0.8125rem]">
        <caption className="sr-only">{t('expert.stmt.words.title')}</caption>
        <tbody>
          {words.map((w) => {
            const name = w.key === '' ? t('expert.stmt.words.empty') : w.text;
            const value: WordDirection | '' = w.direction === null ? '' : w.direction < 0 ? 'out' : 'in';
            return (
              <tr key={w.key} className="border-t border-line first:border-t-0">
                <th scope="row" title={name} className={cx('w-full max-w-0 truncate py-1 pr-4 text-left font-normal', w.key === '' && 'text-ink-muted italic')}>
                  {name}
                </th>
                <td className="py-1 pr-4 text-right whitespace-nowrap text-ink-muted tabular">{t('expert.stmt.words.rows', { count: w.count })}</td>
                <td className="py-1 pr-3">
                  {/* At its own width: the word column takes the rest, and the options never wrap. */}
                  <div className="w-max">
                    <Choice label={t('expert.stmt.words.choice', { word: name })} value={value as WordDirection} options={options} onChange={(d) => onChoose(w.key, d)} />
                  </div>
                </td>
                <td className="min-w-20 py-1 text-xs whitespace-nowrap">
                  {w.direction === null ? (
                    <span className="font-medium text-danger">{t('expert.stmt.words.waiting')}</span>
                  ) : chosen.has(w.key) ? null : (
                    <span className="text-ink-muted">{t('expert.stmt.words.guess')}</span>
                  )}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {more > 0 ? <Note>{t('expert.stmt.words.more', { count: more })}</Note> : null}
    </Section>
  );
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
