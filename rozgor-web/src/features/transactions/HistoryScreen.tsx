import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { Plus, Search, SlidersHorizontal, X } from 'lucide-react';
import { useTransactionPages } from '../../api/ledger';
import type { TransactionType } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { useT } from '../../i18n/context';
import type { MessageKey } from '../../i18n';
import { formatDay, formatDayHeading, formatMonth } from '../../lib/dateLabels';
import { dayKey, monthKey, monthOf, parseMonthKey, shiftMonth } from '../../lib/dates';
import { formatDirected } from '../../lib/money';
import { MASKED_AMOUNT, useAmountsHidden } from '../../lib/privacy';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { SelectField } from '../../ui/SelectField';
import { ErrorState } from '../../ui/ErrorState';
import { Sheet } from '../../ui/Sheet';
import { SkeletonRows } from '../../ui/Skeleton';
import { Spinner } from '../../ui/Spinner';
import { useCurrentHousehold } from '../households/current';
import { ExpertHistoryLink } from '../expert/entry';
import { groupByDay, type DayTotals } from './grouping';
import { hasFilters, historyFiltersToParams, parseHistoryFilters, toApiFilters, type HistoryFilters } from './historyFilters';
import { debtPartyName, useLookups } from './lookups';
import { TransactionRow } from './TransactionRow';
import type { Transaction } from '../../api/types';

/** A transfer's fee is its own expense linked by `relatedId`; shown with the transfer when both are loaded. */
function feesByTransfer(items: readonly Transaction[]): Map<number, Transaction> {
  const map = new Map<number, Transaction>();
  for (const tx of items) if (tx.relatedId !== null && tx.type === 'expense') map.set(tx.relatedId, tx);
  return map;
}

const TYPE_LABEL: Record<TransactionType, MessageKey> = {
  expense: 'tx.type.expense',
  income: 'tx.type.income',
  transfer: 'tx.type.transfer',
  opening: 'tx.type.opening',
  adjustment: 'tx.type.adjustment',
  debt_out: 'tx.type.debt_out',
  debt_in: 'tx.type.debt_in',
  debt_charge: 'tx.type.debt_charge',
  debt_opening: 'tx.type.debt_opening',
};

function totalsText(totals: DayTotals): string {
  const parts: string[] = [];
  for (const [currency, amount] of totals.expense) parts.push(formatDirected(amount, currency, 'out'));
  for (const [currency, amount] of totals.income) parts.push(formatDirected(amount, currency, 'in'));
  return parts.join(' · ');
}

function mergeDayTotals(groups: readonly { totals: DayTotals }[]): DayTotals {
  const expense = new Map<string, bigint>();
  const income = new Map<string, bigint>();
  for (const g of groups) {
    for (const [c, v] of g.totals.expense) expense.set(c, (expense.get(c) ?? 0n) + v);
    for (const [c, v] of g.totals.income) income.set(c, (income.get(c) ?? 0n) + v);
  }
  return { expense, income };
}

export function HistoryScreen() {
  const { t } = useT();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const [params, setParams] = useSearchParams();
  const filters = useMemo(() => parseHistoryFilters(params), [params]);
  const apiFilters = useMemo(() => toApiFilters(filters, timezone), [filters, timezone]);
  const pages = useTransactionPages(household.id, apiFilters);
  const lookups = useLookups();
  const [filtersOpen, setFiltersOpen] = useState(false);
  const [hidden] = useAmountsHidden();

  const setFilters = (next: HistoryFilters) => setParams(historyFiltersToParams(next), { replace: true });
  const items = useMemo(() => pages.data?.pages.flatMap((p) => p.items) ?? [], [pages.data]);
  const groups = useMemo(() => groupByDay(items, timezone, (id) => lookups.category(id)?.kind), [items, timezone, lookups]);
  const fees = useMemo(() => feesByTransfer(items), [items]);
  const today = dayKey(new Date(), timezone);
  const filtered = hasFilters(filters);
  const filteredTotals = useMemo(() => (filtered ? totalsText(mergeDayTotals(groups)) : ''), [filtered, groups]);

  return (
    <>
      <ScreenHeader
        title={t('history.title')}
        actions={
          <>
            <ExpertHistoryLink />
            <button
              type="button"
              className={`-mr-2 ${iconButton} ${hasFilters({ ...filters, q: undefined }) ? 'text-accent' : ''}`}
              aria-label={t('history.filters')}
              onClick={() => setFiltersOpen(true)}
            >
              <SlidersHorizontal size={22} aria-hidden="true" />
            </button>
          </>
        }
      />

      <SearchBox value={filters.q ?? ''} onChange={(q) => setFilters({ ...filters, q: q || undefined })} />
      <QuickFilters filters={filters} onChange={setFilters} />
      <ActiveFilters filters={filters} onChange={setFilters} lookups={lookups} />

      {filtered && items.length > 0 ? (
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-2xl bg-surface px-4 py-2.5 text-[13px]">
          <span className="font-medium text-ink-muted tabular">
            {pages.hasNextPage ? t('history.summaryMore', { count: items.length }) : t('history.summaryCount', { count: items.length })}
          </span>
          {filteredTotals ? (
            <span className="font-semibold text-ink tabular">{hidden ? MASKED_AMOUNT : filteredTotals}</span>
          ) : null}
        </div>
      ) : null}

      {pages.isPending ? <SkeletonRows count={6} /> : null}
      {pages.isError ? <ErrorState error={pages.error} onRetry={() => void pages.refetch()} /> : null}

      {pages.isSuccess && items.length === 0 ? (
        <div className="flex flex-col items-center gap-4 px-6 py-12 text-center">
          <p className="text-ink-muted">{filtered ? t('history.emptyFiltered') : t('history.empty')}</p>
          {filtered ? (
            <Button variant="secondary" onClick={() => setFilters({})}>
              {t('history.clearFilters')}
            </Button>
          ) : current.can('tx.write') ? (
            <Link to="/tx/new" className={buttonClass('primary')}>
              <Plus size={18} aria-hidden="true" />
              {t('history.addFirst')}
            </Link>
          ) : null}
        </div>
      ) : null}

      {groups.map((group, index) => {
        // The last day may continue on the next page: its total would be incomplete, so wait for it.
        const complete = index < groups.length - 1 || !pages.hasNextPage;
        const totals = complete ? totalsText(group.totals) : '';
        return (
          <section key={group.day} className="mb-5" aria-label={formatDayHeading(t, group.day, today)}>
            <div className="flex items-baseline justify-between gap-3 px-4 pb-1.5">
              <h2 className="text-[13px] font-medium tracking-wide text-section-title uppercase">{formatDayHeading(t, group.day, today)}</h2>
              {totals ? <span className="text-right text-[13px] text-ink-muted tabular">{hidden ? MASKED_AMOUNT : totals}</span> : null}
            </div>
            <div className="overflow-hidden rounded-2xl bg-surface">
              {group.items.map((tx) => (
                <TransactionRow key={tx.id} tx={tx} lookups={lookups} timezone={timezone} fee={fees.get(tx.id)} accountId={filters.accountId} masked={hidden} />
              ))}
            </div>
          </section>
        );
      })}

      {pages.hasNextPage ? (
        <LoadMore loading={pages.isFetchingNextPage} onLoad={() => void pages.fetchNextPage()} />
      ) : null}

      <FilterSheet open={filtersOpen} onClose={() => setFiltersOpen(false)} filters={filters} onChange={setFilters} lookups={lookups} />
    </>
  );
}

/** One-tap toggle pills for the most frequent filters (this/last month, expense/income/transfer). */
function QuickFilters({ filters, onChange }: { filters: HistoryFilters; onChange: (f: HistoryFilters) => void }) {
  const { t } = useT();
  const { timezone } = useCurrentHousehold();
  const now = monthOf(new Date(), timezone);
  const prev = shiftMonth(now, -1);
  const currentKey = filters.month && !filters.day ? monthKey(filters.month) : null;

  const pill = (active: boolean) =>
    'inline-flex min-h-9 shrink-0 items-center rounded-full border px-3 text-[13px] font-medium transition-colors ' +
    (active ? 'border-accent bg-accent-soft text-accent' : 'border-line bg-surface text-ink-muted hover:border-accent/40 hover:text-ink');

  const toggleMonth = (m: typeof now) => {
    const k = monthKey(m);
    onChange({ ...filters, day: undefined, month: currentKey === k ? undefined : m });
  };
  const toggleType = (type: 'expense' | 'income' | 'transfer') => {
    onChange({ ...filters, type: filters.type === type ? undefined : type });
  };

  return (
    <div
      role="group"
      aria-label={t('history.quickFilters')}
      className="-mx-4 mb-3 flex gap-1.5 overflow-x-auto px-4 pb-0.5 [scrollbar-width:none] lg:mx-0 lg:px-0"
    >
      <button type="button" aria-pressed={currentKey === monthKey(now)} className={pill(currentKey === monthKey(now))} onClick={() => toggleMonth(now)}>
        {t('history.quick.thisMonth')}
      </button>
      <button type="button" aria-pressed={currentKey === monthKey(prev)} className={pill(currentKey === monthKey(prev))} onClick={() => toggleMonth(prev)}>
        {t('history.quick.prevMonth')}
      </button>
      <button type="button" aria-pressed={filters.type === 'expense'} className={pill(filters.type === 'expense')} onClick={() => toggleType('expense')}>
        {t('tx.type.expense')}
      </button>
      <button type="button" aria-pressed={filters.type === 'income'} className={pill(filters.type === 'income')} onClick={() => toggleType('income')}>
        {t('tx.type.income')}
      </button>
      <button type="button" aria-pressed={filters.type === 'transfer'} className={pill(filters.type === 'transfer')} onClick={() => toggleType('transfer')}>
        {t('tx.type.transfer')}
      </button>
    </div>
  );
}

/** Infinite scroll: loads when the sentinel comes into view; the button is the fallback. */
function LoadMore({ loading, onLoad }: { loading: boolean; onLoad: () => void }) {
  const { t } = useT();
  const sentinel = useRef<HTMLDivElement>(null);
  const onLoadRef = useRef(onLoad);
  useEffect(() => {
    onLoadRef.current = onLoad;
  }, [onLoad]);
  useEffect(() => {
    const node = sentinel.current;
    if (!node || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((e) => e.isIntersecting)) onLoadRef.current();
    }, { rootMargin: '400px 0px' });
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  return (
    <div ref={sentinel} className="flex justify-center py-4">
      {loading ? (
        <Spinner size={22} label={t('common.loading')} />
      ) : (
        <Button variant="ghost" onClick={onLoad}>
          {t('history.loadMore')}
        </Button>
      )}
    </div>
  );
}

/** Note search, debounced so typing does not fire a request per keystroke. */
function SearchBox({ value, onChange }: { value: string; onChange: (q: string) => void }) {
  const { t } = useT();
  const [text, setText] = useState(value);
  // The URL changed from outside (e.g. "Filtrlarni tozalash"): show that, or the debounce below
  // would re-apply the old text. Our own debounced update arrives here too and matches `text`.
  const [seen, setSeen] = useState(value);
  if (value !== seen) {
    setSeen(value);
    if (value !== text.trim()) setText(value);
  }
  const onChangeRef = useRef(onChange);
  useEffect(() => {
    onChangeRef.current = onChange;
  }, [onChange]);
  useEffect(() => {
    const trimmed = text.trim();
    if (trimmed === value) return;
    const timer = setTimeout(() => onChangeRef.current(trimmed), 350);
    return () => clearTimeout(timer);
  }, [text, value]);

  return (
    <div className="mb-2.5 flex min-h-12 items-center gap-2 rounded-xl border border-line bg-surface px-3 focus-within:border-accent">
      <Search size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
      <input
        type="search"
        aria-label={t('history.search')}
        placeholder={t('history.search')}
        value={text}
        maxLength={100}
        onChange={(e) => setText(e.target.value)}
        className="min-h-11 w-full min-w-0 bg-transparent text-[16px] outline-none placeholder:text-ink-muted/70"
      />
      {text ? (
        <button
          type="button"
          aria-label={t('history.clearSearch')}
          onClick={() => {
            setText('');
            onChange('');
          }}
          className="-mr-1 inline-flex size-8 shrink-0 items-center justify-center rounded-full text-ink-muted hover:bg-surface-muted hover:text-ink"
        >
          <X size={16} aria-hidden="true" />
        </button>
      ) : null}
    </div>
  );
}

type Lookups = ReturnType<typeof useLookups>;

function ActiveFilters({ filters, onChange, lookups }: { filters: HistoryFilters; onChange: (f: HistoryFilters) => void; lookups: Lookups }) {
  const { t } = useT();
  const { timezone } = useCurrentHousehold();
  const now = monthOf(new Date(), timezone);
  const chips: { key: keyof HistoryFilters; label: string }[] = [];
  if (filters.type) chips.push({ key: 'type', label: t(TYPE_LABEL[filters.type]) });
  if (filters.month && !filters.day) chips.push({ key: 'month', label: formatMonth(t, filters.month, now) });
  if (filters.day) chips.push({ key: 'day', label: t('history.filter.day', { date: formatDay(t, filters.day, dayKey(new Date(), timezone)) }) });
  if (filters.accountId) chips.push({ key: 'accountId', label: lookups.account(filters.accountId)?.name ?? '…' });
  if (filters.categoryId) chips.push({ key: 'categoryId', label: lookups.category(filters.categoryId)?.name ?? '…' });
  if (filters.memberId) chips.push({ key: 'memberId', label: lookups.member(filters.memberId)?.displayName ?? '…' });
  if (filters.debtId) chips.push({ key: 'debtId', label: t('history.filter.debt', { name: debtPartyName(lookups.debt(filters.debtId), lookups) }) });
  if (chips.length === 0) return null;
  return (
    <div className="mb-3 flex flex-wrap gap-2">
      {chips.map((chip) => (
        <button
          key={chip.key}
          type="button"
          className="inline-flex min-h-9 items-center gap-1 rounded-full bg-accent-soft py-1 pr-2 pl-3 text-[14px] text-ink"
          aria-label={t('history.removeFilter', { name: chip.label })}
          onClick={() => onChange({ ...filters, [chip.key]: undefined })}
        >
          {chip.label}
          <X size={16} aria-hidden="true" />
        </button>
      ))}
    </div>
  );
}

function FilterSheet({
  open,
  onClose,
  filters,
  onChange,
  lookups,
}: {
  open: boolean;
  onClose: () => void;
  filters: HistoryFilters;
  onChange: (f: HistoryFilters) => void;
  lookups: Lookups;
}) {
  const { t } = useT();
  const { timezone } = useCurrentHousehold();
  const now = monthOf(new Date(), timezone);
  const months = Array.from({ length: 24 }, (_, i) => shiftMonth(now, -i));
  const num = (v: string) => (v ? Number(v) : undefined);
  const categoriesOf = (kind: 'expense' | 'income') => {
    const list = lookups.categories.filter((c) => c.kind === kind && !c.archived);
    return list
      .filter((c) => c.parentId === null)
      .flatMap((parent) => [parent, ...list.filter((c) => c.parentId === parent.id)]);
  };

  return (
    <Sheet
      open={open}
      onClose={onClose}
      title={t('history.filters')}
      footer={
        <div className="flex gap-2">
          <Button variant="secondary" className="flex-1" onClick={() => onChange({ q: filters.q })}>
            {t('history.clearFilters')}
          </Button>
          <Button className="flex-1" onClick={onClose} data-autofocus>
            {t('history.showResults')}
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        <SelectField
          label={t('history.filter.type')}
          value={filters.type ?? ''}
          onChange={(e) => onChange({ ...filters, type: (e.target.value || undefined) as TransactionType | undefined })}
        >
          <option value="">{t('history.filter.any')}</option>
          {(Object.keys(TYPE_LABEL) as TransactionType[]).map((type) => (
            <option key={type} value={type}>
              {t(TYPE_LABEL[type])}
            </option>
          ))}
        </SelectField>
        <SelectField
          label={t('history.filter.month')}
          value={filters.month ? monthKey(filters.month) : ''}
          onChange={(e) => onChange({ ...filters, day: undefined, month: parseMonthKey(e.target.value) ?? undefined })}
        >
          <option value="">{t('history.filter.anyMonth')}</option>
          {months.map((m) => (
            <option key={monthKey(m)} value={monthKey(m)}>
              {formatMonth(t, m, now)}
            </option>
          ))}
        </SelectField>
        <SelectField
          label={t('history.filter.account')}
          value={filters.accountId ?? ''}
          onChange={(e) => onChange({ ...filters, accountId: num(e.target.value) })}
        >
          <option value="">{t('history.filter.any')}</option>
          {lookups.accounts.map((a) => (
            <option key={a.id} value={a.id}>
              {a.archived ? t('accounts.archivedName', { name: a.name }) : a.name}
            </option>
          ))}
        </SelectField>
        <SelectField
          label={t('history.filter.category')}
          value={filters.categoryId ?? ''}
          onChange={(e) => onChange({ ...filters, categoryId: num(e.target.value) })}
        >
          <option value="">{t('history.filter.any')}</option>
          {(['expense', 'income'] as const).map((kind) => (
            <optgroup key={kind} label={t(TYPE_LABEL[kind])}>
              {categoriesOf(kind).map((c) => (
                <option key={c.id} value={c.id}>
                  {c.parentId === null ? c.name : `\u2003${c.name}`}
                </option>
              ))}
            </optgroup>
          ))}
        </SelectField>
        {lookups.members.length > 1 ? (
          <SelectField
            label={t('history.filter.member')}
            value={filters.memberId ?? ''}
            onChange={(e) => onChange({ ...filters, memberId: num(e.target.value) })}
          >
            <option value="">{t('history.filter.any')}</option>
            {lookups.members.map((m) => (
              <option key={m.id} value={m.id}>
                {m.displayName}
              </option>
            ))}
          </SelectField>
        ) : null}
      </div>
    </Sheet>
  );
}
