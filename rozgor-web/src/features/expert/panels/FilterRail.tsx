/**
 * The filter rail: what to show. Every value carries how many loaded rows have it; values inside one
 * filter combine with "or", filters with "and". Folded, it is a slim strip with the active count.
 */
import { useMemo, useState, type ReactNode } from 'react';
import { ChevronDown, ChevronRight, FilterX, ListFilter, PanelLeftClose } from 'lucide-react';
import type { Account, Category, Member, TransactionBalanceStatus, TransactionType } from '../../../api/types';
import { accountLabelIn } from '../model/arrange';
import { BALANCE_STATUSES } from '../model/balances';
import { categoryTree } from '../model/rules';
import { LINK_KINDS, SOURCES, TYPES, activeFilterCount, normalizeText, type Facets, type Filters, type LinkKind, type NoteFilter, type Source } from '../model/filter';
import { MARK_FACETS, type MarkFacet } from '../model/marks';
import type { ExpertT } from '../i18n';
import { Btn, Checkbox, Choice, IconButton, inputClass } from '../ui/primitives';
import { cx } from '../ui/cx';

const LONG_LIST = 8;

export function FilterRail({
  t,
  filters,
  onChange,
  facets,
  accounts,
  categories,
  members,
  onFold,
}: {
  t: ExpertT;
  filters: Filters;
  onChange: (f: Filters) => void;
  facets: Facets;
  accounts: readonly Account[];
  categories: readonly Category[];
  members: readonly Member[];
  onFold: () => void;
}) {
  const active = activeFilterCount(filters);
  const set = <K extends keyof Filters>(key: K, value: Filters[K]) => onChange({ ...filters, [key]: value });
  const toggle = <T,>(list: readonly T[], value: T): T[] => (list.includes(value) ? list.filter((v) => v !== value) : [...list, value]);

  // Only values the period has (and whatever is selected), so the lists stay short.
  const accountItems = accounts.filter((a) => facets.accounts.has(a.id) || filters.accounts.includes(a.id)).sort((a, b) => a.sortOrder - b.sortOrder || a.id - b.id);
  const categoryItems = useMemo(() => {
    const used = new Set<number>([...facets.categories.keys(), ...filters.categories]);
    for (const c of categories) if (used.has(c.id) && c.parentId !== null) used.add(c.parentId);
    return categoryTree(categories, (c) => used.has(c.id));
  }, [categories, facets.categories, filters.categories]);
  const memberItems = members.filter((m) => facets.members.has(m.id) || filters.members.includes(m.id));

  return (
    <aside aria-label={t('expert.filters')} className="flex h-full min-h-0 flex-col bg-surface">
      <div className="flex h-10 shrink-0 items-center gap-2 border-b border-line pr-1 pl-3">
        <ListFilter className="size-4 text-ink-muted" aria-hidden="true" />
        <h2 className="min-w-0 flex-1 truncate text-sm font-semibold">{t('expert.filters')}</h2>
        {active > 0 ? (
          <Btn variant="ghost" size="sm" onClick={() => onChange({ ...emptyKeepingSearch(filters) })} icon={<FilterX className="size-3.5" aria-hidden="true" />}>
            {t('expert.filters.clear')}
          </Btn>
        ) : null}
        <IconButton label={t('expert.filters.close')} onClick={onFold}>
          <PanelLeftClose className="size-4" aria-hidden="true" />
        </IconButton>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-3 py-2">
        <Group title={t('expert.filter.type')} count={filters.types.length}>
          <CheckList
            items={TYPES.filter((ty) => facets.types.has(ty) || filters.types.includes(ty)).map((ty) => ({ id: ty, label: t(`tx.type.${ty}`), count: facets.types.get(ty) ?? 0 }))}
            selected={filters.types}
            onToggle={(id: TransactionType) => set('types', toggle(filters.types, id))}
            t={t}
          />
        </Group>
        <Group title={t('expert.filter.accounts')} count={filters.accounts.length}>
          <CheckList
            items={accountItems.map((a) => ({ id: a.id, label: accountLabelIn(a, members), hint: a.archived ? t('expert.filter.archived') : a.currency, count: facets.accounts.get(a.id) ?? 0 }))}
            selected={filters.accounts}
            onToggle={(id: number) => set('accounts', toggle(filters.accounts, id))}
            t={t}
            searchable
          />
        </Group>
        <Group title={t('expert.filter.categories')} count={filters.categories.length}>
          <CheckList
            items={categoryItems.map((c) => ({ id: c.id, label: c.name, depth: c.parentId !== null ? 1 : 0, hint: c.archived ? t('expert.filter.archived') : undefined, count: facets.categories.get(c.id) ?? 0 }))}
            selected={filters.categories}
            onToggle={(id: number) => set('categories', toggle(filters.categories, id))}
            t={t}
            searchable
          />
        </Group>
        <Group title={t('expert.filter.members')} count={filters.members.length}>
          <CheckList
            items={memberItems.map((m) => ({ id: m.id, label: m.displayName, count: facets.members.get(m.id) ?? 0 }))}
            selected={filters.members}
            onToggle={(id: number) => set('members', toggle(filters.members, id))}
            t={t}
          />
        </Group>
        <Group title={t('expert.filter.amount')} count={filters.amountMin.trim() || filters.amountMax.trim() ? 1 : 0}>
          <div className="flex items-center gap-2">
            <input
              aria-label={`${t('expert.filter.amount')} ${t('expert.filter.amountMin')}`}
              placeholder={t('expert.filter.amountMin')}
              inputMode="decimal"
              value={filters.amountMin}
              onChange={(e) => set('amountMin', e.target.value)}
              className={cx(inputClass, 'text-right tabular')}
            />
            <span className="text-ink-muted">–</span>
            <input
              aria-label={`${t('expert.filter.amount')} ${t('expert.filter.amountMax')}`}
              placeholder={t('expert.filter.amountMax')}
              inputMode="decimal"
              value={filters.amountMax}
              onChange={(e) => set('amountMax', e.target.value)}
              className={cx(inputClass, 'text-right tabular')}
            />
          </div>
        </Group>
        <Group title={t('expert.filter.state')} count={(filters.changedOnly ? 1 : 0) + (filters.negativeOnly ? 1 : 0)}>
          <label className="flex cursor-pointer items-center gap-2.5 rounded-md px-1 py-1 text-sm hover:bg-hover">
            <Checkbox checked={filters.changedOnly} onChange={() => set('changedOnly', !filters.changedOnly)} />
            <span className="min-w-0 flex-1">{t('expert.filter.changedOnly')}</span>
            <span className="text-xs text-ink-muted tabular">{facets.touched}</span>
          </label>
          {facets.negativeBalance > 0 || filters.negativeOnly ? (
            <label className="flex cursor-pointer items-center gap-2.5 rounded-md px-1 py-1 text-sm hover:bg-hover">
              <Checkbox checked={filters.negativeOnly} onChange={() => set('negativeOnly', !filters.negativeOnly)} />
              <span className="min-w-0 flex-1">{t('expert.filter.negativeOnly')}</span>
              <span className="text-xs text-ink-muted tabular">{facets.negativeBalance}</span>
            </label>
          ) : null}
        </Group>
        <Group title={t('expert.filter.note')} count={filters.note !== 'any' ? 1 : 0}>
          <Choice<NoteFilter>
            label={t('expert.filter.note')}
            value={filters.note}
            onChange={(v) => set('note', v)}
            options={(['any', 'with', 'without'] as const).map((v) => ({ value: v, label: t(`expert.filter.note.${v}`) }))}
          />
        </Group>
        <Group title={t('expert.filter.links')} count={filters.links.length} defaultOpen={false}>
          <CheckList
            items={LINK_KINDS.filter((k) => facets.links.has(k) || filters.links.includes(k)).map((k) => ({ id: k, label: t(`expert.link.${k}`), count: facets.links.get(k) ?? 0 }))}
            selected={filters.links}
            onToggle={(id: LinkKind) => set('links', toggle(filters.links, id))}
            t={t}
          />
        </Group>
        {/* Only once something is reconciled: before that, every row would be "not reconciled". */}
        {facets.marks.has('reconciled') || facets.marks.has('changed') || filters.marks.length > 0 ? (
          <Group title={t('expert.filter.marks')} count={filters.marks.length} defaultOpen={false}>
            <CheckList
              items={MARK_FACETS.filter((m) => facets.marks.has(m) || filters.marks.includes(m)).map((m) => ({ id: m, label: t(`expert.filter.marks.${m}`), count: facets.marks.get(m) ?? 0 }))}
              selected={filters.marks}
              onToggle={(id: MarkFacet) => set('marks', toggle(filters.marks, id))}
              t={t}
            />
          </Group>
        ) : null}
        <Group title={t('expert.filter.balanceStatus')} count={filters.balanceStatuses.length} defaultOpen={false}>
          <CheckList
            items={BALANCE_STATUSES.filter((s) => facets.balanceStatuses.has(s) || filters.balanceStatuses.includes(s)).map((s) => ({ id: s, label: t(`expert.bal.${s}`), count: facets.balanceStatuses.get(s) ?? 0 }))}
            selected={filters.balanceStatuses}
            onToggle={(id: TransactionBalanceStatus) => set('balanceStatuses', toggle(filters.balanceStatuses, id))}
            t={t}
          />
        </Group>
        <Group title={t('expert.filter.source')} count={filters.sources.length} defaultOpen={false}>
          <CheckList
            items={SOURCES.filter((s) => facets.sources.has(s) || filters.sources.includes(s)).map((s) => ({ id: s, label: t(`expert.source.${s}`), count: facets.sources.get(s) ?? 0 }))}
            selected={filters.sources}
            onToggle={(id: Source) => set('sources', toggle(filters.sources, id))}
            t={t}
          />
        </Group>
      </div>
    </aside>
  );
}

const emptyKeepingSearch = (f: Filters): Filters => ({
  types: [],
  accounts: [],
  categories: [],
  members: [],
  amountMin: '',
  amountMax: '',
  sources: [],
  changedOnly: false,
  negativeOnly: false,
  note: 'any',
  links: [],
  marks: [],
  balanceStatuses: [],
  search: f.search,
  pinned: null,
});

/** The folded rail: a strip with the filter button and the active count. */
export function FoldedRail({ t, active, onOpen }: { t: ExpertT; active: number; onOpen: () => void }) {
  return (
    <div className="flex h-full flex-col items-center gap-2 bg-surface py-2">
      <IconButton label={t('expert.filters.open')} onClick={onOpen} className="relative">
        <ListFilter className="size-4" aria-hidden="true" />
        {active > 0 ? (
          <span className="absolute -top-1 -right-1 inline-flex min-w-4 items-center justify-center rounded-full bg-accent px-1 text-[0.625rem] leading-4 font-semibold text-accent-ink tabular">
            {active}
          </span>
        ) : null}
      </IconButton>
      {active > 0 ? <span className="sr-only">{t('expert.filters.active', { count: active })}</span> : null}
    </div>
  );
}

function Group({ title, count, children, defaultOpen = true }: { title: string; count: number; children: ReactNode; defaultOpen?: boolean }) {
  const [open, setOpen] = useState(defaultOpen || count > 0);
  return (
    <section className="border-b border-line/70 py-2 last:border-b-0">
      <button type="button" aria-expanded={open} onClick={() => setOpen((o) => !o)} className="flex w-full items-center gap-1.5 py-1 text-left text-xs font-semibold text-ink-muted hover:text-ink">
        {open ? <ChevronDown className="size-3.5" aria-hidden="true" /> : <ChevronRight className="size-3.5" aria-hidden="true" />}
        <span className="min-w-0 flex-1">{title}</span>
        {count > 0 ? <span className="rounded-full bg-accent-soft px-1.5 text-[0.625rem] leading-4 text-accent tabular">{count}</span> : null}
      </button>
      {open ? <div className="pt-1">{children}</div> : null}
    </section>
  );
}

interface ListItem<T> {
  id: T;
  label: string;
  hint?: string;
  depth?: number;
  count: number;
}

function CheckList<T extends string | number>({
  items,
  selected,
  onToggle,
  t,
  searchable,
}: {
  items: ListItem<T>[];
  selected: readonly T[];
  onToggle: (id: T) => void;
  t: ExpertT;
  searchable?: boolean;
}) {
  const [query, setQuery] = useState('');
  const [more, setMore] = useState(false);
  const q = normalizeText(query.trim());
  const found = q ? items.filter((i) => normalizeText(i.label).includes(q)) : items;
  const long = !q && found.length > LONG_LIST + 2;
  const shown = long && !more ? found.filter((i, n) => n < LONG_LIST || selected.includes(i.id)) : found;
  return (
    <div>
      {searchable && items.length > LONG_LIST ? (
        <input aria-label={t('expert.filter.find')} placeholder={t('expert.filter.find')} value={query} onChange={(e) => setQuery(e.target.value)} className={cx(inputClass, 'mb-1 h-7 text-[0.8125rem]')} />
      ) : null}
      <ul>
        {shown.map((item) => (
          <li key={item.id}>
            <label className={cx('flex cursor-pointer items-center gap-2.5 rounded-md py-1 pr-1 text-sm hover:bg-hover', item.depth ? 'pl-6' : 'pl-1')}>
              <Checkbox checked={selected.includes(item.id)} onChange={() => onToggle(item.id)} />
              <span className="min-w-0 flex-1 truncate">
                {item.label}
                {item.hint ? <span className="ml-1.5 text-xs text-ink-muted">{item.hint}</span> : null}
              </span>
              <span className="text-xs text-ink-muted tabular">{item.count}</span>
            </label>
          </li>
        ))}
      </ul>
      {long ? (
        <button type="button" onClick={() => setMore((m) => !m)} className="mt-0.5 px-1 text-xs font-medium text-link hover:underline">
          {more ? t('expert.filter.less') : t('expert.filter.more', { count: found.length - LONG_LIST })}
        </button>
      ) : null}
    </div>
  );
}
