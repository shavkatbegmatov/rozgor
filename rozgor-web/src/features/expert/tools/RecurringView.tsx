/**
 * "Muntazam toʻlovlar": the monthly and weekly series found among the loaded rows (recurringFind.ts),
 * each a card that says what repeats, when, for how much and on what evidence. "Qatorlarni
 * koʻrsatish" narrows the grid to the series' rows; "Bu emas" hides it until the app is closed;
 * "Muntazam toʻlov qilish" opens a short form filled from the series and saves a recurring rule with
 * the app's own endpoint — a reminder: no money is written, and the draft is not touched.
 *
 * A lazy chunk of its own (with the model and the utilities' rule helpers it reuses): the workbench
 * carries only the tool's entry.
 */
import { useEffect, useId, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react';
import { Link } from 'react-router';
import { useRecurringRules } from '../../../api/utilities';
import type { Account, Category, Member, RecurringRule } from '../../../api/types';
import { formatDay } from '../../../lib/dateLabels';
import { currencyInfo, formatMoney } from '../../../lib/money';
import { utilErrorKey } from '../../utilities/errors';
import { useUt, type UT, type UtilKey } from '../../utilities/i18n';
import { useCreateRule } from '../../utilities/mutations';
import { buildRuleCreateBody, firstDueOn, TITLE_MAX, type RuleErrorCode, type RuleFormState } from '../../utilities/recurring';
import { describeSchedule, ISO_WEEKDAY_KEY } from '../../utilities/scheduleText';
import type { ExpertKey, ExpertT } from '../i18n';
import type { GridRow } from '../model/draft';
import { periodDays, type Period } from '../model/period';
import type { RowKey } from '../model/types';
import { TypeMark } from '../table/cells';
import { Btn, Choice, inputClass, labelClass } from '../ui/primitives';
import { Back } from './DuplicatesView';
import { findRecurring, isShortPeriod, mayAskAccount, ruleAccounts, ruleContextFor, ruleFormFor, type RecurCandidate, type RecurContext } from './recurringFind';

/** The series whose rows the grid shows (pinned), by id; the host keeps it. */
export interface RecurringShow {
  id: string;
  title: string;
  keys: readonly RowKey[];
}

export interface RecurringViewProps {
  t: ExpertT;
  hid: number;
  timezone: string;
  today: string;
  period: Period;
  myMemberId: number;
  baseCurrency: string;
  accounts: readonly Account[];
  categories: readonly Category[];
  members: readonly Member[];
  /** The grid's rows (the draft applied); while they load, nothing is looked for. */
  rows: readonly GridRow[];
  loading: boolean;
  /** May the user create rules (owner, adult). */
  canCreate: boolean;
  dismissed: ReadonlySet<string>;
  /** The id of the series whose rows the grid shows, if any. */
  shown: string | null;
  onShow: (series: RecurringShow | null) => void;
  onDismiss: (id: string) => void;
  /** "Oxirgi 12 oy": the period that can show a series. */
  onWiden: () => void;
  onBack: () => void;
}

const ERROR_KEY: Record<RuleErrorCode, UtilKey> = {
  required: 'util.err.required',
  too_long: 'util.err.tooLong',
  kind_mismatch: 'tx.err.kindMismatch',
  archived: 'tx.err.categoryArchived',
  positive: 'amount.err.positive',
  invalid: 'amount.err.invalid',
  too_precise: 'amount.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
};

/** ISO weekday → the dictionary's weekday name (0 = Sunday). */
const WEEKDAY: readonly ExpertKey[] = ['weekday.0', 'weekday.1', 'weekday.2', 'weekday.3', 'weekday.4', 'weekday.5', 'weekday.6'];
const NBSP = ' ';
const selectClass = 'h-8 w-full min-w-0 rounded-lg border border-line bg-surface px-2 text-sm text-ink outline-none focus:border-accent';

export default function RecurringView(props: RecurringViewProps) {
  const { t, hid, timezone, today, period, myMemberId, accounts, categories, members, rows, loading, dismissed, shown, onShow, onDismiss } = props;
  const { t: tu } = useUt();
  const rules = useRecurringRules(hid);
  const short = isShortPeriod(period);
  const ruleList = rules.data ?? null;
  const ctx = useMemo<RecurContext>(
    () => ({ timezone, today, periodTo: period.to, myMemberId, categories, accounts, members, rules: ruleList }),
    [timezone, today, period.to, myMemberId, categories, accounts, members, ruleList],
  );
  const candidates = useMemo(() => (short || loading ? [] : findRecurring(rows, ctx, dismissed)), [short, loading, rows, ctx, dismissed]);
  // Rules made here, by series: the card says so and links to it (the list refreshes behind it).
  const [created, setCreated] = useState<ReadonlyMap<string, RecurringRule>>(new Map());
  const [formFor, setFormFor] = useState<string | null>(null);
  // Where the focus goes after a card leaves the list ("Bu emas"): the next card, else the summary.
  // Read after the render that dropped the card (the host's dismissal re-renders this view).
  const focusNext = useRef<string | null>(null);
  const summaryRef = useRef<HTMLParagraphElement>(null);
  const headings = useRef(new Map<string, HTMLHeadingElement>());
  useEffect(() => {
    if (focusNext.current === null) return;
    (headings.current.get(focusNext.current) ?? summaryRef.current)?.focus();
    focusNext.current = null;
  });

  const dismiss = (c: RecurCandidate) => {
    const at = candidates.indexOf(c);
    const next = candidates[at + 1] ?? candidates[at - 1];
    if (formFor === c.id) setFormFor(null);
    focusNext.current = next?.id ?? '';
    onDismiss(c.id);
  };
  // Rules decide what is already covered: until they load nothing is created (it might be a second one).
  const rulesReady = !!rules.data;

  let body: ReactNode;
  if (short) {
    body = (
      <div className="p-4 text-sm">
        <p className="font-medium">{t('expert.recur.short')}</p>
        <p className="mt-1 text-[0.8125rem] text-ink-muted">{t('expert.recur.shortHint', { days: periodDays(period) })}</p>
        <Btn size="sm" className="mt-3" onClick={props.onWiden}>
          {t('expert.recur.widen')}
        </Btn>
      </div>
    );
  } else if (loading) {
    body = (
      <p className="p-4 text-[0.8125rem] text-ink-muted" role="status">
        {t('expert.recur.loading')}
      </p>
    );
  } else if (candidates.length === 0) {
    body = (
      <div className="p-4 text-sm">
        <p className="font-medium" ref={summaryRef} tabIndex={-1} role="status">
          {t('expert.recur.none')}
        </p>
        <p className="mt-1 text-[0.8125rem] text-ink-muted">{t('expert.recur.noneHint')}</p>
      </div>
    );
  } else {
    body = (
      <>
        <p ref={summaryRef} tabIndex={-1} className="px-4 pt-3 pb-1 text-[0.8125rem] text-ink-muted outline-none" role="status">
          {t('expert.recur.summary', { count: candidates.length, strong: candidates.filter((c) => c.strong).length })}
        </p>
        <ul className="space-y-2 p-3">
          {candidates.map((c) => (
            <li key={c.id}>
              <Card
                t={t}
                c={c}
                today={today}
                category={categories.find((x) => x.id === c.categoryId)}
                existing={created.get(c.id) ?? c.existing}
                created={created.get(c.id) ?? null}
                shown={shown === c.id}
                canCreate={props.canCreate && rulesReady}
                formOpen={formFor === c.id}
                headingRef={(el) => {
                  if (el) headings.current.set(c.id, el);
                  else headings.current.delete(c.id);
                }}
                onToggleShow={() => onShow(shown === c.id ? null : { id: c.id, title: c.title, keys: c.keys })}
                onOpenForm={() => setFormFor(c.id)}
                onDismiss={() => dismiss(c)}
                form={
                  formFor === c.id ? (
                    <CreateForm
                      t={t}
                      tu={tu}
                      c={c}
                      hid={hid}
                      today={today}
                      accounts={accounts}
                      categories={categories}
                      members={members}
                      baseCurrency={props.baseCurrency}
                      onCancel={() => setFormFor(null)}
                      onCreated={(rule) => {
                        setCreated((m) => new Map([...m, [c.id, rule]]));
                        setFormFor(null);
                      }}
                    />
                  ) : null
                }
              />
            </li>
          ))}
        </ul>
      </>
    );
  }

  return (
    <div className="flex min-h-full flex-col">
      <Back
        t={t}
        title={t('expert.tools.recur.title')}
        onBack={() => {
          if (shown !== null) onShow(null);
          props.onBack();
        }}
      />
      {!short && !loading && rules.isPending ? (
        <p className="border-b border-line px-4 py-2 text-xs text-ink-muted" role="status">
          {t('expert.recur.rulesLoading')}
        </p>
      ) : null}
      {!short && !loading && rules.isError && !rules.data ? (
        <div className="space-y-2 border-b border-line bg-warning-soft px-4 py-2.5" role="alert">
          <p className="text-xs text-warning">{t('expert.recur.rulesFailed')}</p>
          <Btn size="sm" onClick={() => void rules.refetch()} disabled={rules.isFetching}>
            {t('common.retry')}
          </Btn>
        </div>
      ) : null}
      {body}
    </div>
  );
}

function scheduleLabel(t: ExpertT, c: RecurCandidate): string {
  if (c.frequency === 'weekly') return t('expert.recur.weekly', { day: t(WEEKDAY[(c.weekday ?? 1) % 7]!) });
  const day = c.anchorDay ?? c.dayOfMonth ?? 1;
  return day > (c.dayOfMonth ?? day) ? t('expert.recur.monthlyClamped', { day, remind: c.dayOfMonth ?? day }) : t('expert.recur.monthly', { day });
}

function amountLabel(t: ExpertT, c: RecurCandidate): string {
  const { fixed, min, max, last } = c.amount;
  if (fixed !== null) return formatMoney(fixed, c.currency);
  if (min === max) return formatMoney(last, c.currency);
  const tail = `${NBSP}${currencyInfo(c.currency).symbol}`;
  const low = formatMoney(min, c.currency);
  return t('expert.recur.range', { min: low.endsWith(tail) ? low.slice(0, -tail.length) : low, max: formatMoney(max, c.currency) });
}

function Card({
  t,
  c,
  today,
  category,
  existing,
  created,
  shown,
  canCreate,
  formOpen,
  headingRef,
  onToggleShow,
  onOpenForm,
  onDismiss,
  form,
}: {
  t: ExpertT;
  c: RecurCandidate;
  today: string;
  category: Category | undefined;
  existing: RecurringRule | null;
  created: RecurringRule | null;
  shown: boolean;
  canCreate: boolean;
  formOpen: boolean;
  headingRef: (el: HTMLHeadingElement | null) => void;
  onToggleShow: () => void;
  onOpenForm: () => void;
  onDismiss: () => void;
  form: ReactNode;
}) {
  const titleId = useId();
  const createRef = useRef<HTMLButtonElement>(null);
  const noticeRef = useRef<HTMLParagraphElement>(null);
  // The form closed without a rule: the focus goes back to the button that opened it.
  const wasOpen = useRef(formOpen);
  useEffect(() => {
    if (wasOpen.current && !formOpen) (created ? noticeRef.current : createRef.current)?.focus();
    wasOpen.current = formOpen;
  }, [formOpen, created]);
  const evidence = [
    t(c.frequency === 'weekly' ? 'expert.recur.evidence.weekly' : 'expert.recur.evidence.monthly', { hits: c.hits, span: c.span }),
    t(c.basis === 'note' ? 'expert.recur.basis.note' : 'expert.recur.basis.amount'),
    t('expert.recur.last', { date: formatDay(t, c.lastDay, today) }),
  ].join(' · ');
  return (
    <article aria-labelledby={titleId} className="rounded-xl border border-line bg-surface p-2.5">
      <div className="flex flex-wrap items-center gap-1.5">
        <TypeMark type={c.kind} label={t(`expert.typeShort.${c.kind}`)} full={t(`tx.type.${c.kind}`)} />
        {c.strong ? (
          <span className="rounded-md bg-accent-soft px-1.5 text-[0.6875rem] leading-5 font-semibold text-accent" title={t('expert.recur.strongHint')}>
            {t('expert.recur.strong')}
          </span>
        ) : null}
      </div>
      <h4 id={titleId} ref={headingRef} tabIndex={-1} className="mt-1.5 text-sm font-semibold break-words outline-none">
        {c.title}
      </h4>
      {category && category.name !== c.title ? <p className="text-xs text-ink-muted">{category.name}</p> : null}
      <p className="mt-1.5 text-[0.8125rem]">{scheduleLabel(t, c)}</p>
      <p className="text-[0.8125rem] font-semibold tabular">{amountLabel(t, c)}</p>
      <p className="mt-0.5 text-xs text-ink-muted">{evidence}</p>

      {created ? (
        <p ref={noticeRef} tabIndex={-1} role="status" className="mt-2 rounded-lg bg-kind-income-soft px-2.5 py-1.5 text-xs text-positive outline-none">
          {t('expert.recur.created', { title: created.title, date: formatDay(t, created.nextDueOn, today) })}{' '}
          <Link to={`/recurring/${created.id}`} className="font-medium text-link hover:underline">
            {t('expert.recur.openRule')}
          </Link>
        </p>
      ) : null}
      {existing ? (
        <p className="mt-1.5 text-xs">
          <span className="text-ink-muted">{t('expert.recur.exists')}</span>{' '}
          <Link to={`/recurring/${existing.id}`} className="font-medium text-link hover:underline">
            {`«${existing.title}»`}
          </Link>
        </p>
      ) : null}

      <div className="mt-2 flex flex-wrap gap-2">
        <Btn size="sm" aria-pressed={shown} aria-describedby={titleId} onClick={onToggleShow}>
          {t('expert.recur.show')}
        </Btn>
        {canCreate && !created && !formOpen ? (
          <Btn ref={createRef} size="sm" variant={existing ? 'secondary' : 'primary'} aria-describedby={titleId} onClick={onOpenForm}>
            {t('expert.recur.create')}
          </Btn>
        ) : null}
        <Btn size="sm" variant="ghost" aria-describedby={titleId} onClick={onDismiss}>
          {t('expert.recur.dismiss')}
        </Btn>
      </div>
      {form}
    </article>
  );
}

function CreateForm({
  t,
  tu,
  c,
  hid,
  today,
  accounts,
  categories,
  members,
  baseCurrency,
  onCancel,
  onCreated,
}: {
  t: ExpertT;
  tu: UT;
  c: RecurCandidate;
  hid: number;
  today: string;
  accounts: readonly Account[];
  categories: readonly Category[];
  members: readonly Member[];
  baseCurrency: string;
  onCancel: () => void;
  onCreated: (rule: RecurringRule) => void;
}) {
  const id = useId();
  const create = useCreateRule(hid);
  const choices = ruleAccounts(c, accounts);
  const ask = mayAskAccount(c, baseCurrency);
  // A series in another currency names an account: the first one in its currency when none was used.
  const [state, setState] = useState<RuleFormState>(() => {
    const initial = ruleFormFor(c);
    return !ask && initial.accountId === null && choices[0] ? { ...initial, accountId: choices[0].id } : initial;
  });
  const [submitted, setSubmitted] = useState(false);
  const set = (patch: Partial<RuleFormState>) => setState((s) => ({ ...s, ...patch }));
  const titleRef = useRef<HTMLInputElement>(null);
  useEffect(() => titleRef.current?.focus(), []);

  const ctx = ruleContextFor(c, { accounts, categories, baseCurrency });
  const { errors, body } = buildRuleCreateBody(state, ctx);
  const shown = submitted ? errors : {};
  const err = (field: keyof typeof errors) => (shown[field] ? tu(ERROR_KEY[shown[field]]) : null);
  const noAccount = !ask && choices.length === 0;
  const pending = create.isPending;
  const first = firstDueOn(state.schedule, c.startOn);
  const category = categories.find((x) => x.id === c.categoryId);
  const payers = members.filter((m) => m.role !== 'child' || m.id === state.memberId);
  const symbol = currencyInfo(c.currency).symbol;

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (pending) return;
    setSubmitted(true);
    if (!body || noAccount) {
      if (errors.title) titleRef.current?.focus();
      return;
    }
    create.mutate(body, { onSuccess: onCreated });
  };

  const titleErr = err('title');
  const amountErr = err('amount');
  const categoryErr = err('category');
  const dayErr = err('day');
  return (
    <form onSubmit={submit} noValidate aria-label={`${tu('rec.new')}: ${c.title}`} className="mt-2.5 border-t border-line pt-2.5">
      <fieldset disabled={pending} className="min-w-0 space-y-2.5">
        <div>
          <label htmlFor={`${id}-title`} className={labelClass}>
            {tu('rec.titleLabel')}
          </label>
          <input
            ref={titleRef}
            id={`${id}-title`}
            className={inputClass}
            value={state.title}
            maxLength={TITLE_MAX}
            autoComplete="off"
            onChange={(e) => set({ title: e.target.value })}
            aria-invalid={titleErr ? true : undefined}
            aria-describedby={titleErr ? `${id}-title-err` : undefined}
          />
          <FieldError id={`${id}-title-err`} text={titleErr} />
        </div>

        <div>
          <span className={labelClass}>{tu('rec.fact.category')}</span>
          <p className="text-sm">{category?.name ?? '—'}</p>
          <FieldError id={`${id}-cat-err`} text={categoryErr} />
        </div>

        <div className="space-y-1.5">
          <Choice
            label={tu('rec.amountMode')}
            value={state.fixed ? 'fixed' : 'variable'}
            options={[
              { value: 'fixed', label: tu('rec.amountMode.fixed') },
              { value: 'variable', label: tu('rec.amountMode.variable') },
            ]}
            onChange={(mode) => set({ fixed: mode === 'fixed' })}
            disabled={pending}
          />
          {state.fixed ? (
            <div>
              {/* The choice above is titled "Summa": the field is named with its currency. */}
              <div className="flex items-center gap-1.5">
                <input
                  id={`${id}-amount`}
                  aria-label={`${tu('tx.amount')} (${symbol})`}
                  className={`${inputClass} tabular`}
                  inputMode="decimal"
                  autoComplete="off"
                  value={state.amount}
                  onChange={(e) => set({ amount: e.target.value })}
                  aria-invalid={amountErr ? true : undefined}
                  aria-describedby={amountErr ? `${id}-amount-err` : undefined}
                />
                <span className="shrink-0 text-[0.8125rem] text-ink-muted">{symbol}</span>
              </div>
              <FieldError id={`${id}-amount-err`} text={amountErr} />
            </div>
          ) : (
            <p className="text-xs text-ink-muted">{tu('rec.variableHint')}</p>
          )}
        </div>

        {c.frequency === 'weekly' ? (
          <div>
            <label htmlFor={`${id}-day`} className={labelClass}>
              {tu('rec.weekday')}
            </label>
            <select id={`${id}-day`} className={selectClass} value={state.schedule.weekday} onChange={(e) => set({ schedule: { ...state.schedule, weekday: Number(e.target.value) } })}>
              {[1, 2, 3, 4, 5, 6, 7].map((d) => (
                <option key={d} value={d}>
                  {tu(ISO_WEEKDAY_KEY[d]!)}
                </option>
              ))}
            </select>
          </div>
        ) : (
          <div>
            <label htmlFor={`${id}-day`} className={labelClass}>
              {tu('rec.dayOfMonth')}
            </label>
            <select
              id={`${id}-day`}
              className={selectClass}
              value={state.schedule.dayOfMonth}
              onChange={(e) => set({ schedule: { ...state.schedule, dayOfMonth: Number(e.target.value) } })}
              aria-describedby={`${id}-day-hint`}
            >
              {Array.from({ length: 28 }, (_, i) => i + 1).map((d) => (
                <option key={d} value={d}>
                  {d}
                </option>
              ))}
            </select>
            <p id={`${id}-day-hint`} className="mt-1 text-xs text-ink-muted">
              {tu('rec.dayHint')}
            </p>
            <FieldError id={`${id}-day-err`} text={dayErr} />
          </div>
        )}
        <p className="text-xs font-medium" aria-live="polite">
          {`${describeSchedule(tu, state.schedule)} · ${tu('rec.firstOn', { date: formatDay(tu, first, today) })}`}
        </p>

        <div>
          <label htmlFor={`${id}-account`} className={labelClass}>
            {tu('rec.account')}
          </label>
          {noAccount ? (
            <p className="text-xs text-warning" role="alert">
              {t('expert.recur.noAccount', { currency: c.currency })}
            </p>
          ) : (
            <select
              id={`${id}-account`}
              className={selectClass}
              value={state.accountId ?? ''}
              onChange={(e) => set({ accountId: e.target.value ? Number(e.target.value) : null })}
            >
              {ask ? <option value="">{tu('rec.accountAsk')}</option> : null}
              {choices.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.name}
                </option>
              ))}
            </select>
          )}
        </div>

        <div>
          <label htmlFor={`${id}-member`} className={labelClass}>
            {tu('rec.member')}
          </label>
          <select id={`${id}-member`} className={selectClass} value={state.memberId ?? ''} onChange={(e) => set({ memberId: Number(e.target.value) })}>
            {payers.map((m) => (
              <option key={m.id} value={m.id}>
                {m.isMe ? tu('tx.memberMe', { name: m.displayName }) : m.displayName}
              </option>
            ))}
          </select>
        </div>

        <div>
          <label htmlFor={`${id}-remind`} className={labelClass}>
            {tu('rec.remind')}
          </label>
          <select id={`${id}-remind`} className={selectClass} value={state.remindDaysBefore} onChange={(e) => set({ remindDaysBefore: Number(e.target.value) })}>
            {Array.from({ length: 8 }, (_, d) => (
              <option key={d} value={d}>
                {d === 0 ? tu('rec.remind.0') : tu('rec.remind.n', { days: d })}
              </option>
            ))}
          </select>
        </div>

        <p className="text-xs text-ink-muted">{t('expert.recur.noMoney')}</p>

        {create.error ? (
          <p role="alert" className="text-xs text-danger">
            {tu(utilErrorKey(create.error, 'rule'))}
          </p>
        ) : null}

        <div className="flex flex-wrap gap-2">
          <Btn type="submit" size="sm" variant="primary" disabled={pending || noAccount}>
            {tu('common.save')}
          </Btn>
          <Btn size="sm" onClick={onCancel} disabled={pending}>
            {tu('common.cancel')}
          </Btn>
        </div>
      </fieldset>
    </form>
  );
}

function FieldError({ id, text }: { id: string; text: string | null }) {
  if (!text) return null;
  return (
    <p id={id} className="mt-1 text-xs text-danger">
      {text}
    </p>
  );
}
