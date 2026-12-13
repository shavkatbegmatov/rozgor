import { useMemo, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { Archive, ChevronRight, Pencil, PiggyBank, Plus, Undo2 } from 'lucide-react';
import { useBudgets } from '../../api/planning';
import type { Budget, BudgetSuggestion } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { minorToInput, parseAmount, minorToNumber } from '../../lib/amount';
import { monthKey, monthOf, parseMonthKey, shiftMonth } from '../../lib/dates';
import { formatMoney, roundToWhole, toMinor } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { CategoryIcon } from '../../ui/CategoryIcon';
import { AmountInput, Segmented, SelectField } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Section } from '../../ui/Section';
import { Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { useLookups, type Lookups } from '../transactions/lookups';
import { useBudgetSuggestions, useCreateBudget, useUpdateBudget } from './api';
import { BudgetSuggestions } from './BudgetSuggestions';
import { ForecastSection } from './ForecastSection';
import { BUDGET_MONTHS_BACK, barWidth, budgetState, clampBudgetMonth, type BudgetState } from './budgetModel';
import { DEFAULT_ALERT_PERCENT, basisMonths, budgetCurrencies, offeredSuggestions, suggestionFor, type SuggestionRow } from './budgetSuggest';
import { planErrorKey } from './errors';
import { usePt, type PT } from './i18n';
import { MonthSwitcher, ProgressBar, type Tone } from './parts';

const TONE: Record<BudgetState, Tone> = { ok: 'ok', alert: 'warn', full: 'warn', over: 'over' };
const NO_BUDGETS: Budget[] = [];
const NO_ROWS: SuggestionRow[] = [];

/** What a new budget starts with when it comes from a suggestion («summani oʻzgartirib qoʻyish»). */
type Prefill = Pick<SuggestionRow, 'key' | 'categoryId' | 'currency' | 'suggestedMinor'>;
type SheetState = { mode: 'new'; kind: 'overall' | 'category'; prefill?: Prefill } | { mode: 'edit'; budget: Budget } | null;

export function BudgetsScreen() {
  const { t } = usePt();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const [params, setParams] = useSearchParams();
  const now = monthOf(new Date(), timezone);
  const month = clampBudgetMonth(parseMonthKey(params.get('month')), now);
  const key = monthKey(month);
  const canManage = current.can('plan.manage');
  // Managers also get the archived budgets (asked for explicitly), to restore them.
  const budgets = useBudgets(household.id, key, true, canManage);
  const lookups = useLookups();
  const [sheet, setSheet] = useState<SheetState>(() => (canManage && params.get('new') === 'overall' ? { mode: 'new', kind: 'overall' } : null));
  const isCurrent = key === monthKey(now);
  // Suggestions are about the month ahead: the current month only, for those who may set budgets.
  const suggesting = canManage && isCurrent;
  const suggestions = useBudgetSuggestions(household.id, monthKey(now), suggesting);

  const go = (delta: number) => setParams({ month: monthKey(shiftMonth(month, delta)) }, { replace: true });
  const list = budgets.data ?? NO_BUDGETS;
  const active = list.filter((b) => !b.archived);
  const archived = list.filter((b) => b.archived);
  const overall = active.filter((b) => b.categoryId === null);
  const byCategory = active
    .filter((b) => b.categoryId !== null)
    .sort((a, b) => b.percent - a.percent || (lookups.category(a.categoryId)?.name ?? '').localeCompare(lookups.category(b.categoryId)?.name ?? ''));
  const ready = budgets.isSuccess && !lookups.isPending;
  const offered = useMemo(
    () =>
      suggesting && ready && suggestions.data
        ? offeredSuggestions(suggestions.data.items, { budgets: list, lookups, currencies: budgetCurrencies(household.baseCurrency, lookups.accounts) })
        : NO_ROWS,
    [suggesting, ready, suggestions.data, list, lookups, household.baseCurrency],
  );
  const basis = suggestions.data ? basisMonths(suggestions.data.baselineMonths) : null;
  const suggested = offered.length > 0;
  // The server answered, but three whole months of expense are not there yet.
  const noHistory = suggesting && suggestions.isSuccess && suggestions.data.items.length === 0;
  const add = () => setSheet({ mode: 'new', kind: overall.length === 0 ? 'overall' : 'category' });

  return (
    <>
      <ScreenHeader
        title={t('budget.title')}
        back
        actions={
          canManage ? (
            <button type="button" className={`-mr-2 ${iconButton}`} aria-label={t('budget.add')} onClick={add}>
              <Plus size={22} aria-hidden="true" />
            </button>
          ) : null
        }
      />
      <MonthSwitcher t={t} month={month} now={now} oldest={shiftMonth(now, -BUDGET_MONTHS_BACK)} onChange={go} />

      {budgets.isPending || lookups.isPending ? <LoadingState /> : null}
      {budgets.isError ? <ErrorState error={budgets.error} onRetry={() => void budgets.refetch()} /> : null}
      {/* Where this month is heading: about the month still running, so never for a past one. */}
      {isCurrent ? <ForecastSection /> : null}

      {/*
        Three places, each always the same kind of element: the suggestions in the middle keep their
        state (a run, its outcome) when the first budgets turn the empty state into the lists.
      */}
      {ready ? (
        active.length === 0 ? (
          <div className={`flex flex-col items-center gap-3 px-6 pt-10 text-center ${suggested ? 'pb-6' : 'pb-10'}`}>
            <PiggyBank size={36} className="text-ink-muted" aria-hidden="true" />
            <h2 className="text-[18px] font-semibold">{t('budget.empty.title')}</h2>
            <p className="text-ink-muted">{t('budget.empty.body')}</p>
            {suggested ? null : (
              <>
                <p className="text-[14px] text-ink-muted">{t('budget.intro')}</p>
                {noHistory ? <p className="text-[14px] text-ink-muted">{t('budget.suggest.notYet')}</p> : null}
                {canManage ? (
                  <Button icon={<Plus size={18} aria-hidden="true" />} onClick={() => setSheet({ mode: 'new', kind: 'overall' })}>
                    {t('budget.add')}
                  </Button>
                ) : (
                  <p className="text-[14px] text-ink-muted">{t('budget.empty.readOnly')}</p>
                )}
              </>
            )}
          </div>
        ) : (
          <>
            {overall.length > 0 ? (
              <Section title={t('budget.overall')} footer={t('budget.overallHint')}>
                <ul>
                  {overall.map((b) => (
                    <BudgetRow key={b.id} budget={b} month={key} lookups={lookups} canManage={canManage} onEdit={() => setSheet({ mode: 'edit', budget: b })} />
                  ))}
                </ul>
              </Section>
            ) : null}
            {byCategory.length > 0 ? (
              <Section title={t('budget.byCategory')}>
                <ul>
                  {byCategory.map((b) => (
                    <BudgetRow key={b.id} budget={b} month={key} lookups={lookups} canManage={canManage} onEdit={() => setSheet({ mode: 'edit', budget: b })} />
                  ))}
                </ul>
              </Section>
            ) : null}
          </>
        )
      ) : null}
      {ready && suggesting ? (
        <BudgetSuggestions
          offered={offered}
          basis={basis}
          now={now}
          onAdjust={(row) => setSheet({ mode: 'new', kind: row.categoryId === null ? 'overall' : 'category', prefill: row })}
        />
      ) : null}
      {ready && (active.length > 0 || suggested) ? (
        <>
          {/* The suggestions already say that a limit blocks nothing. */}
          {active.length > 0 && !suggested ? <p className="mb-6 px-4 text-[13px] text-ink-muted">{isCurrent ? t('budget.intro') : t('budget.pastMonth')}</p> : null}
          {canManage ? (
            <Button variant="secondary" block icon={<Plus size={18} aria-hidden="true" />} onClick={add}>
              {t('budget.add')}
            </Button>
          ) : null}
        </>
      ) : null}

      {archived.length > 0 && canManage ? (
        <details className="mt-6">
          <summary className="min-h-11 cursor-pointer px-4 py-2 text-[14px] text-ink-muted">{t('plan.archivedCount', { count: archived.length })}</summary>
          <Section>
            <ul>
              {archived.map((b) => (
                <li key={b.id} className="flex min-h-12 items-center gap-3 border-line px-4 py-2 [&+&]:border-t">
                  <span className="min-w-0 flex-1 truncate text-ink-muted">
                    {b.categoryId === null ? t('budget.overall') : (lookups.category(b.categoryId)?.name ?? '…')} · {formatMoney(b.amountMinor, b.currency)}
                  </span>
                  <button type="button" className={iconButton} aria-label={t('plan.editLabel', { name: b.categoryId === null ? t('budget.overall') : (lookups.category(b.categoryId)?.name ?? '') })} onClick={() => setSheet({ mode: 'edit', budget: b })}>
                    <Pencil size={18} aria-hidden="true" />
                  </button>
                </li>
              ))}
            </ul>
          </Section>
        </details>
      ) : null}

      <BudgetSheet
        key={sheet ? (sheet.mode === 'edit' ? `e${sheet.budget.id}` : `n${sheet.kind}${sheet.prefill ? `:${sheet.prefill.key}` : ''}`) : 'closed'}
        state={sheet}
        budgets={active}
        lookups={lookups}
        suggestions={suggesting ? suggestions.data?.items : undefined}
        onClose={() => setSheet(null)}
      />
    </>
  );
}

function budgetName(t: PT, budget: Pick<Budget, 'categoryId' | 'currency'>, lookups: Pick<Lookups, 'category'>): string {
  return budget.categoryId === null ? t('budget.overall') : (lookups.category(budget.categoryId)?.name ?? '…');
}

function budgetStateText(t: PT, budget: Budget): string {
  const state = budgetState(budget);
  const remaining = toMinor(budget.remainingMinor) ?? 0n;
  if (state === 'over') return t('budget.state.over', { amount: formatMoney(-remaining, budget.currency) });
  if (state === 'full') return t('budget.state.full');
  if (state === 'alert') return t('budget.state.alert', { percent: budget.percent, alert: budget.alertPercent });
  return t('budget.state.ok', { amount: formatMoney(remaining, budget.currency) });
}

/** One budget: name, spent / limit, a bar with the alert tick, the state in words; tap → history. */
function BudgetRow({ budget, month, lookups, canManage, onEdit }: { budget: Budget; month: string; lookups: Lookups; canManage: boolean; onEdit: () => void }) {
  const { t } = usePt();
  const state = budgetState(budget);
  const name = budgetName(t, budget, lookups);
  const category = lookups.category(budget.categoryId);
  const to = budget.categoryId === null ? `/summary?month=${month}` : `/history?category=${budget.categoryId}&month=${month}`;
  return (
    <li className="flex items-stretch border-line [&+&]:border-t" data-state={state}>
      <Link to={to} className="flex min-w-0 flex-1 items-start gap-3 py-3 pr-2 pl-4 hover:bg-surface-muted" aria-label={`${name}: ${budgetStateText(t, budget)}`}>
        <span className="mt-0.5 inline-flex size-9 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
          {budget.categoryId === null ? <PiggyBank size={18} aria-hidden="true" /> : <CategoryIcon icon={category?.icon} size={18} />}
        </span>
        <span className="flex min-w-0 flex-1 flex-col gap-1.5">
          <span className="flex items-baseline gap-2">
            <span className="min-w-0 flex-1 truncate font-medium">{name}</span>
            <span className={`shrink-0 text-[14px] font-medium tabular ${state === 'over' ? 'text-danger' : ''}`}>{t('budget.percent', { percent: budget.percent })}</span>
          </span>
          <ProgressBar width={barWidth(budget.percent)} tone={TONE[state]} marker={budget.alertPercent} />
          <span className="flex flex-wrap items-baseline justify-between gap-x-3 text-[13px]">
            <span className="text-ink-muted tabular">{t('budget.spentOf', { spent: formatMoney(budget.spentMinor, budget.currency), limit: formatMoney(budget.amountMinor, budget.currency) })}</span>
            <span className={`tabular ${state === 'over' ? 'font-medium text-danger' : state === 'ok' ? 'text-ink-muted' : 'font-medium text-ink'}`}>{budgetStateText(t, budget)}</span>
          </span>
          {budget.safeToSpendTodayMinor !== null && state !== 'over' && state !== 'full' ? (
            <span className="text-[13px] text-ink tabular">{t('budget.safeToday', { amount: formatMoney(budget.safeToSpendTodayMinor, budget.currency) })}</span>
          ) : null}
        </span>
        <ChevronRight size={18} className="mt-2.5 shrink-0 text-ink-muted" aria-hidden="true" />
      </Link>
      {canManage ? (
        <button type="button" className={`${iconButton} my-auto mr-1 shrink-0`} aria-label={t('plan.editLabel', { name })} onClick={onEdit}>
          <Pencil size={18} aria-hidden="true" />
        </button>
      ) : null}
    </li>
  );
}

const ALERT_OPTIONS = [50, 60, 70, 75, 80, 85, 90, 95];

function BudgetSheet({
  state,
  budgets,
  lookups,
  suggestions,
  onClose,
}: {
  state: SheetState;
  budgets: readonly Budget[];
  lookups: Lookups;
  /** The server's suggestions (current month): a hint under the amount for the budget being set. */
  suggestions: readonly BudgetSuggestion[] | undefined;
  onClose: () => void;
}) {
  const { t } = usePt();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const create = useCreateBudget(household.id);
  const update = useUpdateBudget(household.id);
  const editing = state?.mode === 'edit' ? state.budget : null;
  const prefill = state?.mode === 'new' ? state.prefill : undefined;
  const currencies = budgetCurrencies(household.baseCurrency, lookups.accounts);
  const [kind, setKind] = useState<'overall' | 'category'>(editing ? (editing.categoryId === null ? 'overall' : 'category') : state?.mode === 'new' ? state.kind : 'overall');
  const [categoryId, setCategoryId] = useState<number | null>(editing?.categoryId ?? prefill?.categoryId ?? null);
  const [currency, setCurrency] = useState(editing?.currency ?? prefill?.currency ?? household.baseCurrency);
  const [amount, setAmount] = useState(editing ? minorToInput(editing.amountMinor, editing.currency) : prefill ? minorToInput(prefill.suggestedMinor, prefill.currency) : '');
  const [alert, setAlert] = useState(editing?.alertPercent ?? DEFAULT_ALERT_PERCENT);
  const [submitted, setSubmitted] = useState(false);
  const amountInput = useRef<HTMLInputElement>(null);
  // A second tap while the first request is on its way must not create a second budget.
  const busy = useRef(false);

  if (!state) return null;
  const taken = new Set(budgets.filter((b) => b.currency === currency && b.id !== editing?.id).map((b) => b.categoryId ?? 0));
  const expense = lookups.categories.filter((c) => c.kind === 'expense' && !c.archived);
  const ordered = expense.filter((c) => c.parentId === null).flatMap((p) => [p, ...expense.filter((c) => c.parentId === p.id)]);
  const parsed = parseAmount(amount, currency);
  // A category budget without its category yet has nothing to compare with.
  const suggestion = kind === 'category' && categoryId === null ? undefined : suggestionFor(suggestions, { categoryId: kind === 'overall' ? null : categoryId, currency });
  const atSuggestion = !!suggestion && parsed.ok && parsed.minor === BigInt(suggestion.suggestedMinor);
  const amountError = submitted && (!parsed.ok || parsed.minor <= 0n) ? t('budget.err.amount') : null;
  const categoryError = submitted && kind === 'category' && categoryId === null ? t('budget.err.category') : null;
  const mutation = editing ? update : create;
  const pending = create.isPending || update.isPending;

  const finish = () => {
    haptic('success');
    onClose();
  };
  const run = (p: Promise<unknown>) => {
    busy.current = true;
    void p.then(finish, () => haptic('error')).finally(() => (busy.current = false));
  };

  const save = () => {
    if (busy.current) return;
    setSubmitted(true);
    if (!parsed.ok || parsed.minor <= 0n || (kind === 'category' && categoryId === null)) return haptic('error');
    const amountMinor = minorToNumber(parsed.minor);
    if (editing) {
      const body = { ...(amountMinor !== editing.amountMinor ? { amountMinor } : {}), ...(alert !== editing.alertPercent ? { alertPercent: alert } : {}) };
      if (Object.keys(body).length === 0) return onClose();
      run(update.mutateAsync({ id: editing.id, body }));
      return;
    }
    run(create.mutateAsync({ categoryId: kind === 'overall' ? null : categoryId, currency, amountMinor, alertPercent: alert }));
  };
  const setArchived = (archived: boolean) => {
    if (busy.current || !editing) return;
    run(update.mutateAsync({ id: editing.id, body: { archived } }));
  };

  return (
    <Sheet
      open
      onClose={onClose}
      title={editing ? t('budget.editTitle') : t('budget.new')}
      footer={
        <div className="flex flex-col gap-2">
          <Button block loading={pending && update.variables?.body.archived === undefined} onClick={save} data-autofocus>
            {t('common.save')}
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-4">
        {editing ? (
          <p className="font-medium">
            {budgetName(t, editing, lookups)} · {editing.currency}
          </p>
        ) : (
          <>
            <Segmented
              label={t('budget.kind')}
              value={kind}
              onChange={setKind}
              options={[
                { value: 'overall', label: t('budget.kind.overall') },
                { value: 'category', label: t('budget.kind.category') },
              ]}
            />
            {kind === 'category' ? (
              <div className="flex flex-col gap-1.5">
                <SelectField label={t('budget.category')} value={categoryId ?? ''} onChange={(e) => setCategoryId(e.target.value ? Number(e.target.value) : null)} aria-invalid={categoryError ? true : undefined}>
                  <option value="">{t('budget.categoryPick')}</option>
                  {ordered.map((c) => (
                    <option key={c.id} value={c.id} disabled={taken.has(c.id)}>
                      {`${c.parentId === null ? '' : ' '}${taken.has(c.id) ? t('budget.categoryTaken', { name: c.name }) : c.name}`}
                    </option>
                  ))}
                </SelectField>
                {categoryError ? (
                  <p role="alert" className="px-1 text-[13px] text-danger">
                    {categoryError}
                  </p>
                ) : null}
              </div>
            ) : null}
            {currencies.length > 1 ? (
              <SelectField label={t('budget.currency')} value={currency} onChange={(e) => setCurrency(e.target.value)}>
                {currencies.map((c) => (
                  <option key={c} value={c}>
                    {c}
                  </option>
                ))}
              </SelectField>
            ) : null}
          </>
        )}
        <AmountInput label={t('budget.amount')} value={amount} onChange={setAmount} currency={currency} size="normal" error={amountError} inputRef={amountInput} />
        {suggestion ? (
          <div className="-mt-2 flex flex-wrap items-center justify-between gap-x-3 px-1">
            <span className="py-2 text-[13px] text-ink-muted tabular">
              {t('budget.suggest.usualHint', { amount: formatMoney(roundToWhole(BigInt(suggestion.usualMinor), currency), currency) })}
            </span>
            {atSuggestion ? null : (
              <button
                type="button"
                className="group -mr-1 inline-flex min-h-11 items-center"
                onClick={(e) => {
                  setAmount(minorToInput(suggestion.suggestedMinor, currency));
                  // The button goes away once the amount matches: a keyboard user lands on the amount.
                  if (e.detail === 0) amountInput.current?.focus();
                }}
              >
                <span className="rounded-full border border-line px-3 py-1 text-[13px] font-medium text-link tabular group-hover:bg-accent-soft">
                  {t('budget.suggest.use', { amount: formatMoney(suggestion.suggestedMinor, currency) })}
                </span>
              </button>
            )}
          </div>
        ) : null}
        <SelectField label={t('budget.alert')} value={alert} onChange={(e) => setAlert(Number(e.target.value))}>
          {ALERT_OPTIONS.map((p) => (
            <option key={p} value={p}>
              {t('budget.alertOption', { percent: p })}
            </option>
          ))}
        </SelectField>
        <p className="px-1 text-[13px] text-ink-muted">{t('budget.alertHint')}</p>
        {mutation.error ? (
          <p role="alert" className="rounded-xl bg-surface px-4 py-3 text-[14px] text-danger">
            {t(planErrorKey(mutation.error, 'budget'))}
          </p>
        ) : null}
        {editing ? (
          editing.archived ? (
            <Button variant="secondary" block icon={<Undo2 size={18} aria-hidden="true" />} loading={pending && update.variables?.body.archived === false} onClick={() => setArchived(false)}>
              {t('plan.unarchive')}
            </Button>
          ) : (
            <div className="flex flex-col gap-1.5">
              <Button variant="danger" block icon={<Archive size={18} aria-hidden="true" />} loading={pending && update.variables?.body.archived === true} onClick={() => setArchived(true)}>
                {t('plan.archive')}
              </Button>
              <p className="px-1 text-[13px] text-ink-muted">{t('budget.archiveHint')}</p>
            </div>
          )
        ) : null}
      </div>
    </Sheet>
  );
}


