/**
 * Step 3, "Tekshiruv": the statement's own balance chain, the comparison with the workbench's rows of
 * the period (review.ts), and — in the column beside it — what to do with the result (ResultPanel).
 * Every list is a view of one pure computation; the buttons only record decisions in the doc.
 *
 * The household's saved note rules («Izoh qoidalari», rules.ts) take part in planning the new rows.
 * Until they are in, nothing is planned as if there were none (as while the period's rows load); if
 * they cannot be read, the rows are planned without them and the list says so. The rules manager
 * (RuleManager) takes the comparison's place while open; the comparison stays mounted under it.
 */
import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowRight, Check } from 'lucide-react';
import type { Account, StatementRule } from '../../../../api/types';
import { useStatementRuleActions, useStatementRules, type StatementRuleActions } from '../../data/useStatementRules';
import { parseDayKey } from '../../../../lib/dates';
import { categoryLabel } from '../../model/arrange';
import { MAX_DAYS, checkPeriod, unitAt } from '../../model/period';
import { monthLabel } from '../../model/periodLabel';
import type { RowKey } from '../../model/types';
import { TypeMark } from '../../table/cells';
import { Combobox } from '../../ui/Combobox';
import { cx } from '../../ui/cx';
import { Btn, Checkbox, Choice } from '../../ui/primitives';
import { draftDelta } from '../reconcile';
import { lineOf, toggled, type StatementDoc } from './doc';
import { rejectKey, WINDOWS, type Window } from './match';
import { ActionBar, Note, Section } from './parts';
import { notePickKey, planNewRow, type NewRowPlan } from './plan';
import { ResultPanel } from './ResultPanel';
import { review, type Review } from './review';
import { FocusOnMount, RuleManager } from './RuleManager';
import type { LiveRow, ParsedStatement } from './rows';
import { buildRuleIndex, noteGroups, picksAfterRule, ruleFromRow, ruleText, type RuleLookups } from './rules';
import { accountText, ruleFailure, targetText } from './ruleView';
import { buildCategoryIndex, noteKey, type Kind } from './suggest';
import { choiceOf, targetChoices, transferPartners, type Target } from './targets';
import { dayText, momentText, money, PAGE, signedMoney, type LogEntry, type StatementHost } from './view';

type View = 'matched' | 'fresh' | 'onlyApp' | 'differs';

const NO_RULES: readonly StatementRule[] = [];

/** Opens the rules manager, showing a rule first (null: none); `opener` takes the focus back. */
type OpenRules = (focus: number | null, opener: HTMLElement | null) => void;

export function ReviewStep({
  host,
  doc,
  parsed,
  log,
  onLog,
  onPatch,
  onTouch,
  onBack,
}: {
  host: StatementHost;
  doc: StatementDoc;
  parsed: ParsedStatement;
  log: readonly LogEntry[];
  onLog: (update: (log: readonly LogEntry[]) => LogEntry[]) => void;
  onPatch: (p: Partial<StatementDoc>) => void;
  onTouch: (p: Partial<StatementDoc>) => void;
  onBack: () => void;
}) {
  const { t, lookups, timezone } = host;
  const account = lookups.account(doc.accountId)!;
  const currency = account.currency;
  const rv = useMemo(
    () =>
      review({
        parsed,
        period: host.period,
        rows: host.rows,
        accountId: doc.accountId,
        window: doc.window,
        rejected: doc.rejected,
        decisions: doc.decisions,
        timezone,
        myMemberId: host.myMemberId,
      }),
    [parsed, host.period, host.rows, doc.accountId, doc.window, doc.rejected, doc.decisions, timezone, host.myMemberId],
  );
  const index = useMemo(() => buildCategoryIndex(host.rows.filter((r) => !r.deleted && !r.cascade).map((r) => r.tx), lookups.category), [host.rows, lookups.category]);
  const rulesQuery = useStatementRules(host.hid);
  const ruleActions = useStatementRuleActions(host.hid);
  const rules = rulesQuery.data ?? NO_RULES;
  const rulesPending = rulesQuery.isPending;
  const rulesFailed = rulesQuery.isError && rulesQuery.data === undefined;
  const ruleLookups = useMemo<RuleLookups>(() => ({ category: lookups.category, account: lookups.account }), [lookups]);
  const ruleIndex = useMemo(() => buildRuleIndex(rules, account, ruleLookups), [rules, account, ruleLookups]);
  const plans = useMemo(
    () =>
      rv.fresh.map((row) =>
        planNewRow(row, {
          account,
          myMemberId: host.myMemberId,
          isMember: (id) => lookups.member(id) !== undefined,
          index,
          category: lookups.category,
          accountOf: lookups.account,
          rowPicks: doc.rowPicks,
          notePicks: doc.notePicks,
          rules: ruleIndex,
          defaults: doc.defaults,
          outOfTime: rv.outOfTime,
        }),
      ),
    [rv.fresh, rv.outOfTime, account, host.myMemberId, lookups, index, doc.rowPicks, doc.notePicks, ruleIndex, doc.defaults],
  );
  // Rows are planned with the rules: until they are in, as while the period's rows load.
  const loading = host.loading || rulesPending;
  const resultHost = useMemo(() => (loading && !host.loading ? { ...host, loading: true } : host), [host, loading]);

  const [manager, setManager] = useState<{ focus: number | null } | null>(null);
  const opener = useRef<HTMLElement | null>(null);
  const returning = useRef(false);
  const openRules: OpenRules = (focus, from) => {
    opener.current = from;
    setManager({ focus });
  };
  const closeRules = () => {
    returning.current = true;
    setManager(null);
  };
  useEffect(() => {
    if (manager || !returning.current) return;
    returning.current = false;
    // Back where the manager was opened from; a «qoidadan» gone with its rule — to the list's button.
    const back = opener.current?.isConnected ? opener.current : document.querySelector<HTMLElement>('[data-rules-open]');
    back?.focus();
  }, [manager]);
  const groups = useMemo(() => (manager ? noteGroups(rv.fresh.map((r) => ({ kind: r.delta < 0n ? ('expense' as const) : ('income' as const), note: r.note }))) : []), [manager, rv.fresh]);

  const counts: Record<View, number> = { matched: rv.matches.length, fresh: rv.fresh.length, onlyApp: rv.onlyApp.length, differs: rv.differs.length };
  const [picked, setPicked] = useState<View | null>(null);
  const view: View = picked ?? (counts.fresh > 0 ? 'fresh' : counts.differs > 0 ? 'differs' : counts.onlyApp > 0 ? 'onlyApp' : 'matched');
  const allClear = rv.inPeriod.length > 0 && counts.fresh === 0 && counts.onlyApp === 0 && counts.differs === 0;

  return (
    <>
      <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_22rem]">
        <div className="min-w-0 space-y-4">
          {manager ? (
            <RuleManager host={host} statement={account} rules={rules} actions={ruleActions} groups={groups} focus={manager.focus} onClose={closeRules} />
          ) : null}
          <div hidden={manager !== null} className="space-y-4">
            <ChainSection host={host} doc={doc} rv={rv} currency={currency} onTouch={onTouch} />

            <Section
              title={t('expert.stmt.cmp.title')}
              aside={
                <div className="flex items-center gap-2 text-xs text-ink-muted">
                  <span>{t('expert.stmt.cmp.window')}</span>
                  <Choice
                    label={t('expert.stmt.cmp.window')}
                    value={String(doc.window)}
                    options={WINDOWS.map((w) => ({ value: String(w), label: w === 0 ? t('expert.stmt.cmp.sameDay') : t('expert.stmt.cmp.days', { count: w }) }))}
                    onChange={(v) => onPatch({ window: Number(v) as Window })}
                  />
                </div>
              }
            >
              <Note>{t('expert.stmt.cmp.period', { period: `${dayText(host.period.from)} — ${dayText(host.period.to)}` })}</Note>
              {rv.covered ? <Note>{t('expert.stmt.cmp.covered', { from: dayText(rv.covered.from), to: dayText(rv.covered.to) })}</Note> : null}
              <Outside host={host} rv={rv} />

              {rulesFailed ? (
                <div className="flex flex-wrap items-center gap-2">
                  <Note tone="warning">{t('expert.rules.loadFailed')}</Note>
                  <Btn size="sm" variant="ghost" onClick={() => void rulesQuery.refetch()}>
                    {t('common.retry')}
                  </Btn>
                </div>
              ) : null}
              {host.loading ? (
                // The rows shown may still be another period's: nothing is compared until they are in.
                <Note tone="warning">{t('expert.stmt.cmp.loading')}</Note>
              ) : rulesPending ? (
                <Note tone="warning">{t('expert.rules.loading')}</Note>
              ) : rv.inPeriod.length === 0 ? (
                <Note>{t('expert.stmt.empty.rows')}</Note>
              ) : (
                <>
                  {allClear ? <Note tone="positive">{t('expert.stmt.allClear', { count: rv.inPeriod.length })}</Note> : null}
                  <Choice
                    label={t('expert.stmt.cmp.categories')}
                    value={view}
                    options={(['fresh', 'matched', 'onlyApp', 'differs'] as const).map((v) => ({ value: v, label: t(`expert.stmt.cat.${v}`, { count: counts[v] }) }))}
                    onChange={setPicked}
                  />
                  {view === 'matched' ? <MatchedList host={host} doc={doc} rv={rv} currency={currency} onTouch={onTouch} /> : null}
                  {view === 'fresh' ? (
                    <FreshList
                      host={host}
                      doc={doc}
                      rows={rv.fresh}
                      plans={plans}
                      currency={currency}
                      statement={account}
                      rules={rules}
                      ruleActions={ruleActions}
                      onOpenRules={openRules}
                      onTouch={onTouch}
                    />
                  ) : null}
                  {view === 'onlyApp' ? <OnlyAppList host={host} doc={doc} rv={rv} currency={currency} /> : null}
                  {view === 'differs' ? <DiffersList host={host} doc={doc} rv={rv} currency={currency} onTouch={onTouch} /> : null}
                </>
              )}
            </Section>
          </div>
        </div>

        <div className="space-y-4 lg:sticky lg:top-0">
          <ResultPanel host={resultHost} doc={doc} parsed={parsed} rv={rv} plans={plans} log={log} onLog={onLog} onPatch={onPatch} />
        </div>
      </div>

      <ActionBar
        status={
          host.loading
            ? t('expert.stmt.cmp.loading')
            : rulesPending
              ? t('expert.rules.loading')
              : allClear
              ? t('expert.stmt.allClear', { count: rv.inPeriod.length })
              : (['matched', 'fresh', 'onlyApp', 'differs'] as const).map((v) => t(`expert.stmt.cat.${v}`, { count: counts[v] })).join(' · ')
        }
      >
        <Btn onClick={onBack}>{t('expert.stmt.toColumns')}</Btn>
        <Btn onClick={host.onClose}>{t('expert.dismiss')}</Btn>
      </ActionBar>
    </>
  );
}

// ── The chain ───────────────────────────────────────────────────────────────

function ChainSection({ host, doc, rv, currency, onTouch }: { host: StatementHost; doc: StatementDoc; rv: Review; currency: string; onTouch: (p: Partial<StatementDoc>) => void }) {
  const { t, timezone } = host;
  const { chain } = rv;
  const [limit, setLimit] = useState(PAGE);
  const bySource = useMemo(() => new Map(rv.live.map((r) => [r.source, r] as const)), [rv.live]);
  const first = rv.live[0];
  const last = rv.live[rv.live.length - 1];
  return (
    <Section title={t('expert.stmt.chain.title')}>
      {!chain.present ? (
        <Note>{t('expert.stmt.chain.none')}</Note>
      ) : !chain.usable ? (
        <Note tone="danger">{t('expert.stmt.chain.broken', { count: chain.breaks.length })}</Note>
      ) : chain.breaks.length === 0 ? (
        <Note tone="positive">{t('expert.stmt.chain.ok', { count: chain.links })}</Note>
      ) : (
        <Note tone="warning">{t('expert.stmt.chain.breaks', { count: chain.breaks.length, held: chain.held })}</Note>
      )}
      {chain.present && first && last && chain.opening !== null && chain.closing !== null ? (
        <p className="flex flex-wrap gap-x-5 text-[0.8125rem] tabular">
          <span>{t('expert.stmt.chain.opening', { date: dayText(first.day), amount: money(chain.opening, currency) })}</span>
          <span>{t('expert.stmt.chain.closing', { date: dayText(last.day), amount: money(chain.closing, currency) })}</span>
        </p>
      ) : null}
      {chain.present && chain.usable && chain.breaks.length > 0 ? (
        <ul className="divide-y divide-line rounded-lg border border-line">
          {chain.breaks.slice(0, limit).map((b) => {
            const row = bySource.get(b.source);
            return (
              <li key={b.source} className="flex flex-wrap items-start gap-x-4 gap-y-1 px-3 py-2 text-[0.8125rem]">
                <div className="min-w-0 flex-1 space-y-0.5">
                  <p className="tabular">
                    <span className="text-ink-muted">{t('expert.stmt.rowNo', { n: lineOf(doc, b.source) })}</span>
                    {row ? ` · ${momentText(row.at, timezone, row.time !== null)} · ${signedMoney(row.delta, currency)}${row.note ? ` · ${row.note}` : ''}` : null}
                  </p>
                  <p className="text-xs text-ink-muted tabular">{t('expert.stmt.break.line', { stated: money(b.stated, currency), expected: money(b.expected, currency) })}</p>
                  <p className="text-xs">{b.kind === 'gap' ? t('expert.stmt.break.gap', { diff: money(b.diff < 0n ? -b.diff : b.diff, currency) }) : t(`expert.stmt.break.${b.kind}`)}</p>
                </div>
                {b.kind === 'no_effect' ? (
                  <Btn size="sm" onClick={() => onTouch({ excluded: toggled(doc.excluded, b.source, true) })}>
                    {t('expert.stmt.break.exclude')}
                  </Btn>
                ) : b.kind === 'reversed' ? (
                  <Btn size="sm" onClick={() => onTouch({ flipped: toggled(doc.flipped, b.source, !doc.flipped.has(b.source)) })}>
                    {t('expert.stmt.break.flip')}
                  </Btn>
                ) : null}
              </li>
            );
          })}
        </ul>
      ) : null}
      {chain.usable && chain.breaks.length > limit ? (
        <Btn size="sm" variant="ghost" onClick={() => setLimit((l) => l + PAGE)}>
          {t('expert.stmt.more', { count: Math.min(PAGE, chain.breaks.length - limit) })}
        </Btn>
      ) : null}
    </Section>
  );
}

// ── Outside the period ──────────────────────────────────────────────────────

function Outside({ host, rv }: { host: StatementHost; rv: Review }) {
  const { t } = host;
  if (rv.outside.length === 0 || !rv.span) return null;
  const total = rv.outside.reduce((s, m) => s + m.count, 0);
  const whole = checkPeriod(rv.span.from, rv.span.to);
  return (
    <div className="space-y-1.5 rounded-lg bg-surface-muted/60 p-2.5">
      <p className="text-[0.8125rem]">{t('expert.stmt.cmp.outside', { count: total })}</p>
      <div className="flex flex-wrap gap-1.5">
        {rv.outside.map(({ month, count }) => {
          const p = parseDayKey(`${month}-01`)!;
          return (
            <Btn key={month} size="sm" disabled={host.locked} onClick={() => host.onPeriod(unitAt('month', `${month}-01`))}>
              {t('expert.stmt.cmp.month', { month: `${monthLabel(t, p.month)} ${p.year}`, count })}
            </Btn>
          );
        })}
        {whole.ok ? (
          <Btn size="sm" variant="ghost" disabled={host.locked} onClick={() => host.onPeriod(whole.period)}>
            {t('expert.stmt.cmp.whole', { period: `${dayText(rv.span.from)} — ${dayText(rv.span.to)}` })}
          </Btn>
        ) : null}
      </div>
      {!whole.ok ? <Note>{t('expert.stmt.cmp.tooLong', { max: MAX_DAYS })}</Note> : null}
      {host.draftOps > 0 ? <Note>{t('expert.stmt.cmp.unsaved')}</Note> : null}
    </div>
  );
}

// ── The lists ───────────────────────────────────────────────────────────────

function useLimit() {
  const [limit, setLimit] = useState(PAGE);
  return { limit, more: () => setLimit((l) => l + PAGE) };
}

function More({ t, total, limit, onMore }: { t: StatementHost['t']; total: number; limit: number; onMore: () => void }) {
  if (total <= limit) return null;
  return (
    <Btn size="sm" variant="ghost" onClick={onMore}>
      {t('expert.stmt.more', { count: Math.min(PAGE, total - limit) })}
    </Btn>
  );
}

function ColumnHeads({ t, actions = true }: { t: StatementHost['t']; actions?: boolean }) {
  return (
    <li
      aria-hidden="true"
      className={cx(
        'grid gap-3 bg-surface-muted/60 px-3 py-1 text-xs font-medium text-ink-muted',
        actions ? 'grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto]' : 'grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]',
      )}
    >
      <span>{t('expert.stmt.col.statement')}</span>
      <span className="w-3.5" />
      <span>{t('expert.stmt.col.app')}</span>
      {actions ? <span /> : null}
    </li>
  );
}

/** A statement row as the lists show it, named by its own number in the file. */
function StmtCell({ host, doc, row, currency }: { host: StatementHost; doc: StatementDoc; row: LiveRow; currency: string }) {
  return (
    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
      <span className="text-xs text-ink-muted tabular">{host.t('expert.stmt.rowNo', { n: lineOf(doc, row.source) })}</span>
      <span className="text-ink-muted tabular">{momentText(row.at, host.timezone, row.time !== null)}</span>
      <span className={cx('font-medium tabular', row.delta < 0n ? 'text-ink' : 'text-positive')}>{signedMoney(row.delta, currency)}</span>
      {row.note ? <span className="min-w-0 truncate">{row.note}</span> : null}
    </span>
  );
}

function AppCell({ host, keyOf, currency, accountId }: { host: StatementHost; keyOf: RowKey; currency: string; accountId: number }) {
  const row = host.rows.find((r) => r.key === keyOf);
  if (!row) return null;
  const tx = row.tx;
  const delta = draftDelta(row, accountId);
  const label = tx.note || categoryLabel(tx.categoryId, host.lookups);
  return (
    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
      <span className="text-ink-muted tabular">{momentText(Date.parse(tx.occurredAt), host.timezone)}</span>
      <span className={cx('font-medium tabular', delta < 0n ? 'text-ink' : 'text-positive')}>{signedMoney(delta, currency)}</span>
      {label ? <span className="min-w-0 truncate text-ink-muted">{label}</span> : null}
    </span>
  );
}

function MatchedList({ host, doc, rv, currency, onTouch }: { host: StatementHost; doc: StatementDoc; rv: Review; currency: string; onTouch: (p: Partial<StatementDoc>) => void }) {
  const { t } = host;
  const { limit, more } = useLimit();
  const bySource = useMemo(() => new Map(rv.inPeriod.map((r) => [r.source, r] as const)), [rv.inPeriod]);
  // A group undone is one decision however many ledger rows it held.
  const undone = new Set([...doc.rejected].map((k) => k.slice(0, k.indexOf('|')))).size;
  return (
    <div className="space-y-2">
      {undone > 0 ? (
        <p className="flex flex-wrap items-center gap-2 text-[0.8125rem] text-ink-muted">
          {t('expert.stmt.match.rejected', { count: undone })}
          <Btn size="sm" variant="ghost" onClick={() => onTouch({ rejected: new Set() })}>
            {t('expert.stmt.match.restore')}
          </Btn>
        </p>
      ) : null}
      {rv.matches.length === 0 ? (
        <Note>{t('expert.stmt.empty.matched')}</Note>
      ) : (
        <ul className="divide-y divide-line rounded-lg border border-line text-[0.8125rem]">
          <ColumnHeads t={t} />
          {rv.matches.slice(0, limit).map((m) => (
            <li key={m.source} className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto] items-center gap-3 px-3 py-1.5">
              <StmtCell host={host} doc={doc} row={bySource.get(m.source)!} currency={currency} />
              <ArrowRight className="size-3.5 text-ink-muted" aria-hidden="true" />
              <span className="min-w-0 space-y-0.5">
                {m.keys.length === 1 ? (
                  <AppCell host={host} keyOf={m.keys[0]!} currency={currency} accountId={doc.accountId} />
                ) : (
                  <span className="text-ink-muted">{t('expert.stmt.match.group', { count: m.keys.length })}</span>
                )}
                {m.days !== 0 ? <span className="block text-xs text-warning">{t('expert.stmt.match.days', { count: Math.abs(m.days) })}</span> : null}
              </span>
              {m.pass === 1 ? (
                <span />
              ) : (
                <Btn size="sm" variant="ghost" onClick={() => onTouch({ rejected: new Set([...doc.rejected, ...m.keys.map((k) => rejectKey(m.source, k))]) })}>
                  {t('expert.stmt.match.undo')}
                </Btn>
              )}
            </li>
          ))}
        </ul>
      )}
      <More t={t} total={rv.matches.length} limit={limit} onMore={more} />
    </div>
  );
}

function FreshList({
  host,
  doc,
  rows,
  plans,
  currency,
  statement,
  rules,
  ruleActions,
  onOpenRules,
  onTouch,
}: {
  host: StatementHost;
  doc: StatementDoc;
  rows: readonly LiveRow[];
  plans: readonly NewRowPlan[];
  currency: string;
  /** The statement's account. */
  statement: Account;
  rules: readonly StatementRule[];
  ruleActions: StatementRuleActions;
  onOpenRules: OpenRules;
  onTouch: (p: Partial<StatementDoc>) => void;
}) {
  const { t, lookups, accountItems, categoryItems } = host;
  const { limit, more } = useLimit();
  const kinds = new Set(plans.map((p) => p.kind));
  // Rows sharing a direction and a note: a target picked for one may go to all of them.
  const groups = useMemo(() => {
    const map = new Map<string, number[]>();
    for (const p of plans) {
      if (!p.values.note) continue;
      const k = notePickKey(p.kind, p.values.note ?? '');
      map.set(k, [...(map.get(k) ?? []), p.source]);
    }
    return map;
  }, [plans]);
  const partners = useMemo(() => transferPartners(lookups.accounts, statement), [lookups.accounts, statement]);
  // One list per direction, shared by all its rows: transfers (named as the workbench names accounts)
  // and the direction's categories.
  const choices = useMemo(() => {
    const names = new Map(accountItems.map((i) => [i.value, i.label] as const));
    const build = (kind: Kind) =>
      targetChoices(
        partners.map((a) => ({ accountId: a.id, label: t(kind === 'expense' ? 'expert.stmt.fresh.transferOut' : 'expert.stmt.fresh.transferIn', { account: names.get(a.id) ?? a.name }) })),
        categoryItems(kind),
        { transfer: t('expert.stmt.fresh.groupTransfer'), category: t(kind === 'expense' ? 'expert.import.def.expenseCategory' : 'expert.import.def.incomeCategory') },
      );
    return { expense: build('expense'), income: build('income') };
  }, [partners, accountItems, categoryItems, t]);

  // «Qoida qilib saqlash»: one write at a time per note; a transfer asks first (`asking`: its row).
  const [saving, setSaving] = useState<ReadonlySet<string>>(new Set());
  const [asking, setAsking] = useState<number | null>(null);
  const [failed, setFailed] = useState<ReadonlyMap<number, string>>(new Map());
  const list = useRef<HTMLUListElement>(null);
  // The picks as they are when the write comes back (others may have been made meanwhile).
  const latest = useRef({ doc, groups });
  useEffect(() => {
    latest.current = { doc, groups };
  });
  // After a save from the confirmation (its buttons are gone): focus stays on the row.
  const [refocus, setRefocus] = useState<number | null>(null);
  useEffect(() => {
    if (refocus === null) return;
    setRefocus(null);
    const row = list.current?.querySelector(`[data-row-source="${refocus}"]`);
    row?.querySelector<HTMLElement>('[data-rule-from], [data-rule-save], input')?.focus();
  }, [refocus]);

  if (rows.length === 0) return <Note>{t('expert.stmt.empty.fresh')}</Note>;
  const included = plans.filter((p) => !doc.skipped.has(p.source)).length;
  const setDefault = (kind: Kind, id: number) => onTouch({ defaults: { ...doc.defaults, [kind]: id } });
  const pickRow = (source: number, target: Target) => onTouch({ rowPicks: new Map(doc.rowPicks).set(source, target) });
  const pickNote = (plan: NewRowPlan, target: Target) => {
    const key = notePickKey(plan.kind, plan.values.note ?? '');
    const rowPicks = new Map(doc.rowPicks);
    for (const source of groups.get(key) ?? []) rowPicks.delete(source);
    onTouch({ notePicks: new Map(doc.notePicks).set(key, target), rowPicks });
  };
  const saveRule = async (plan: NewRowPlan, target: Target) => {
    const note = plan.values.note ?? '';
    const key = notePickKey(plan.kind, note);
    setAsking(null);
    setSaving((s) => new Set(s).add(key));
    setFailed((f) => {
      const next = new Map(f);
      next.delete(plan.source);
      return next;
    });
    const write = ruleFromRow(rules, { kind: plan.kind, note, target, statementId: statement.id });
    try {
      if (write.op === 'create') await ruleActions.save(write.body);
      else await ruleActions.update(write.id, write.body);
      // The rule now gives these rows their target: the picks that only repeat it go, so they read «qoidadan».
      const { doc: now, groups: byNote } = latest.current;
      const after = picksAfterRule({ rowPicks: now.rowPicks, notePicks: now.notePicks }, { pickKey: key, sources: byNote.get(key) ?? [] }, target);
      if (after.rowPicks.size !== now.rowPicks.size || after.notePicks.size !== now.notePicks.size) onTouch(after);
      if (target.kind === 'transfer') setRefocus(plan.source);
    } catch (error) {
      setFailed((f) => new Map(f).set(plan.source, ruleFailure(t, error).message));
    } finally {
      setSaving((s) => {
        const next = new Set(s);
        next.delete(key);
        return next;
      });
    }
  };
  const backToLink = (source: number) => list.current?.querySelector<HTMLElement>(`[data-rule-save="${source}"]`)?.focus();
  const ruleTransfers = plans.filter((p) => p.from === 'rule' && p.target?.kind === 'transfer' && !doc.skipped.has(p.source)).length;

  return (
    <div className="space-y-3">
      <fieldset className="rounded-lg border border-line p-2.5">
        <legend className="px-1 text-xs font-medium text-ink-muted">{t('expert.stmt.fresh.defaults')}</legend>
        <div className="grid gap-3 sm:grid-cols-2">
          {(['expense', 'income'] as const)
            .filter((k) => kinds.has(k))
            .map((kind) => (
              <Combobox
                key={kind}
                label={t(kind === 'expense' ? 'expert.import.def.expenseCategory' : 'expert.import.def.incomeCategory')}
                placeholder={t(kind === 'expense' ? 'expert.import.def.expenseCategory' : 'expert.import.def.incomeCategory')}
                items={categoryItems(kind)}
                value={doc.defaults[kind]}
                onPick={(id) => setDefault(kind, id)}
                noMatches={t('expert.grid.noMatches')}
                pickOne={t('expert.combo.pickOne')}
                invalid={doc.defaults[kind] === null && plans.some((p) => p.kind === kind && p.from === null && !doc.skipped.has(p.source))}
              />
            ))}
        </div>
      </fieldset>
      {partners.length > 0 ? <Note>{t('expert.stmt.fresh.transferHint')}</Note> : null}

      <div className="flex flex-wrap items-center gap-2">
        <Btn size="sm" variant="ghost" disabled={included === plans.length} onClick={() => onTouch({ skipped: new Set() })}>
          {t('expert.stmt.fresh.all')}
        </Btn>
        <Btn size="sm" variant="ghost" disabled={included === 0} onClick={() => onTouch({ skipped: new Set(plans.map((p) => p.source)) })}>
          {t('expert.stmt.fresh.none')}
        </Btn>
        <span className="flex-1" />
        <Btn size="sm" variant="ghost" data-rules-open="" onClick={(e) => onOpenRules(null, e.currentTarget)}>
          {t('expert.rules.open', { count: rules.length })}
        </Btn>
      </div>
      {ruleTransfers > 0 ? <Note tone="warning">{t('expert.rules.transfers', { count: ruleTransfers })}</Note> : null}

      <ul ref={list} className="divide-y divide-line rounded-lg border border-line text-[0.8125rem]">
        {plans.slice(0, limit).map((plan, i) => {
          const row = rows[i]!;
          const on = !doc.skipped.has(plan.source);
          const group = plan.values.note ? (groups.get(notePickKey(plan.kind, plan.values.note)) ?? []) : [];
          const label = `${t('expert.stmt.rowNo', { n: lineOf(doc, row.source) })}, ${momentText(row.at, host.timezone, row.time !== null)} ${signedMoney(row.delta, currency)}`;
          const options = choices[plan.kind];
          const { target } = plan;
          const type = plan.values.type;
          const note = plan.values.note ?? '';
          const pickKey = notePickKey(plan.kind, note);
          // A choice the user made for the row or its note may become a rule (a note with nothing to match by may not).
          const savable = on && target !== null && (plan.from === 'row' || plan.from === 'note') && noteKey(note) !== '';
          const busy = saving.has(pickKey);
          const ruleTransfer = plan.from === 'rule' && target?.kind === 'transfer';
          return (
            <li
              key={plan.source}
              data-row-source={plan.source}
              className={cx('grid grid-cols-[auto_minmax(0,1fr)_16rem] items-center gap-3 px-3 py-1.5', !on && 'opacity-60', ruleTransfer && on && 'border-l-2 border-l-warning')}
            >
              <Checkbox checked={on} aria-label={`${t('expert.stmt.fresh.include')}: ${label}`} onChange={(e) => onTouch({ skipped: toggled(doc.skipped, plan.source, !e.target.checked) })} />
              <span className="flex min-w-0 items-center gap-2">
                <TypeMark type={type} label={t(`expert.typeShort.${type}`)} full={t(`tx.type.${type}`)} />
                <StmtCell host={host} doc={doc} row={row} currency={currency} />
              </span>
              <span className="min-w-0 space-y-0.5">
                <Combobox
                  label={`${t('expert.stmt.fresh.target')}: ${label}`}
                  items={options.items}
                  value={choiceOf(options, target)}
                  onPick={(at) => pickRow(plan.source, options.targets[at]!)}
                  placeholder={t('expert.stmt.fresh.target')}
                  noMatches={t('expert.grid.noMatches')}
                  pickOne={t('expert.combo.pickOne')}
                  disabled={!on}
                  invalid={on && plan.from === null}
                />
                <span className="flex flex-wrap items-center gap-x-2 text-xs text-ink-muted">
                  {plan.from === 'rule' ? (
                    <button type="button" data-rule-from="" className="font-medium text-link hover:underline" onClick={(e) => onOpenRules(plan.ruleId ?? null, e.currentTarget)}>
                      {t('expert.stmt.from.rule')}
                    </button>
                  ) : plan.from ? (
                    <span>{t(`expert.stmt.from.${plan.from}`)}</span>
                  ) : null}
                  {plan.from === 'row' && target && group.length > 1 ? (
                    <button type="button" className="font-medium text-link hover:underline" onClick={() => pickNote(plan, target)}>
                      {t('expert.stmt.fresh.sameNote', { count: group.length })}
                    </button>
                  ) : null}
                  {savable ? (
                    <button
                      type="button"
                      data-rule-save={plan.source}
                      className="font-medium text-link hover:underline disabled:text-ink-muted disabled:no-underline"
                      disabled={busy}
                      aria-expanded={target.kind === 'transfer' ? asking === plan.source : undefined}
                      onClick={() => (target.kind === 'transfer' ? setAsking(asking === plan.source ? null : plan.source) : void saveRule(plan, target))}
                    >
                      {busy ? t('expert.rules.fromRowBusy') : t('expert.rules.fromRow')}
                    </button>
                  ) : null}
                  {failed.has(plan.source) ? (
                    <span role="alert" className="w-full text-danger">
                      {failed.get(plan.source)}
                    </span>
                  ) : null}
                </span>
              </span>
              {savable && target.kind === 'transfer' && asking === plan.source ? (
                <div className="col-span-full space-y-2 rounded-lg border border-line p-2.5">
                  <p>
                    {t(plan.kind === 'expense' ? 'expert.rules.askOut' : 'expert.rules.askIn', {
                      statement: accountText(host, statement.id),
                      note: ruleText(note),
                      target: targetText(host, plan.kind, target),
                    })}
                  </p>
                  <p className="text-xs text-ink-muted">{t('expert.rules.askWhy')}</p>
                  <div className="flex flex-wrap gap-2">
                    <FocusOnMount>
                      {(ref) => (
                        <Btn ref={ref} variant="primary" size="sm" disabled={busy} onClick={() => void saveRule(plan, target)}>
                          {t('expert.rules.askYes')}
                        </Btn>
                      )}
                    </FocusOnMount>
                    <Btn
                      size="sm"
                      onClick={() => {
                        setAsking(null);
                        backToLink(plan.source);
                      }}
                    >
                      {t('common.cancel')}
                    </Btn>
                  </div>
                </div>
              ) : null}
            </li>
          );
        })}
      </ul>
      <More t={t} total={plans.length} limit={limit} onMore={more} />
    </div>
  );
}

function OnlyAppList({ host, doc, rv, currency }: { host: StatementHost; doc: StatementDoc; rv: Review; currency: string }) {
  const { t } = host;
  const { limit, more } = useLimit();
  return (
    <div className="space-y-2">
      {rv.adjustments.length > 0 ? (
        <p className="flex flex-wrap items-center gap-2 text-[0.8125rem] text-ink-muted">
          {t('expert.stmt.only.adjust', { count: rv.adjustments.length })}
          <Btn size="sm" variant="ghost" onClick={() => host.onPin(t('expert.stmt.only.adjustPinned'), rv.adjustments)}>
            {t('expert.stmt.only.pin')}
          </Btn>
        </p>
      ) : null}
      {rv.onlyApp.length === 0 ? (
        <Note>{t('expert.stmt.empty.onlyApp')}</Note>
      ) : (
        <>
          <ul className="divide-y divide-line rounded-lg border border-line text-[0.8125rem]">
            {rv.onlyApp.slice(0, limit).map((key) => (
              <li key={key} className="px-3 py-1.5">
                <AppCell host={host} keyOf={key} currency={currency} accountId={doc.accountId} />
              </li>
            ))}
          </ul>
          <More t={t} total={rv.onlyApp.length} limit={limit} onMore={more} />
          <Btn size="sm" onClick={() => host.onPin(t('expert.stmt.only.pinned'), rv.onlyApp)}>
            {t('expert.stmt.only.pin')}
          </Btn>
        </>
      )}
    </div>
  );
}

function DiffersList({ host, doc, rv, currency, onTouch }: { host: StatementHost; doc: StatementDoc; rv: Review; currency: string; onTouch: (p: Partial<StatementDoc>) => void }) {
  const { t } = host;
  const { limit, more } = useLimit();
  const bySource = useMemo(() => new Map(rv.inPeriod.map((r) => [r.source, r] as const)), [rv.inPeriod]);
  if (rv.differs.length === 0) return <Note>{t('expert.stmt.empty.differs')}</Note>;
  const decide = (source: number, key: RowKey, decision: 'accept' | 'reject' | null) => {
    const decisions = new Map(doc.decisions);
    if (decision) decisions.set(rejectKey(source, key), decision);
    else decisions.delete(rejectKey(source, key));
    onTouch({ decisions });
  };
  return (
    <div className="space-y-2">
      <Note>{t('expert.stmt.diff.undecided')}</Note>
      <ul className="divide-y divide-line rounded-lg border border-line text-[0.8125rem]">
        <ColumnHeads t={t} actions={false} />
        {rv.differs.slice(0, limit).map((d) => (
          <li key={d.source} className={cx('space-y-1.5 px-3 py-2', d.decision && 'border-l-2 border-l-accent bg-accent-soft/40')}>
            <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-3">
              <StmtCell host={host} doc={doc} row={bySource.get(d.source)!} currency={currency} />
              <ArrowRight className="size-3.5 text-ink-muted" aria-hidden="true" />
              <AppCell host={host} keyOf={d.key} currency={currency} accountId={doc.accountId} />
            </div>
            <div className="flex flex-wrap items-center gap-2">
              {/* Undecided: both choices. Decided: the one taken (pressed), what it means, and the way back. */}
              {(['accept', 'reject'] as const)
                .filter((choice) => d.decision === null || d.decision === choice)
                .map((choice) => (
                  <Btn
                    key={choice}
                    size="sm"
                    variant={d.decision === choice ? 'primary' : 'secondary'}
                    icon={d.decision === choice ? <Check className="size-3.5" aria-hidden="true" /> : undefined}
                    aria-pressed={d.decision === choice}
                    onClick={() => decide(d.source, d.key, d.decision === choice ? null : choice)}
                  >
                    {t(choice === 'accept' ? 'expert.stmt.diff.accept' : 'expert.stmt.diff.reject')}
                  </Btn>
                ))}
              {d.decision ? (
                <>
                  <Btn size="sm" variant="ghost" onClick={() => decide(d.source, d.key, null)}>
                    {t('expert.stmt.diff.undo')}
                  </Btn>
                  <span className="w-full text-xs text-ink-muted">{t(d.decision === 'accept' ? 'expert.stmt.diff.accepted' : 'expert.stmt.diff.rejected')}</span>
                </>
              ) : null}
            </div>
          </li>
        ))}
      </ul>
      <More t={t} total={rv.differs.length} limit={limit} onMore={more} />
    </div>
  );
}
