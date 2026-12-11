/**
 * «Izoh qoidalari»: the household's saved note rules — a list and an editor, shown inside the
 * statement dialog in place of the comparison (a dialog over a dialog would fight it for Escape).
 * The panel is a layer (`data-layer`): the dialog leaves Escape to it, and Escape closes the editor,
 * then the panel. Everything shown is computed by rules.ts; writes go through the server at once —
 * a rule is not part of the draft.
 */
import { useEffect, useId, useMemo, useRef, useState, type FormEvent, type ReactNode, type RefObject } from 'react';
import { PencilLine, Plus, Trash2 } from 'lucide-react';
import type { Account, StatementRule } from '../../../../api/types';
import type { StatementRuleActions } from '../../data/useStatementRules';
import { Combobox } from '../../ui/Combobox';
import { cx } from '../../ui/cx';
import { Btn, Choice, IconButton, inputClass, labelClass } from '../../ui/primitives';
import { Note } from './parts';
import {
  buildRuleIndex,
  CONTAINS_MIN,
  isValid,
  previewRule,
  RULE_TEXT_MAX,
  ruleInput,
  ruleProblem,
  ruleTarget,
  ruleUpdate,
  sameRule,
  validateRule,
  type NoteGroup,
  type RuleDraft,
  type RuleErrors,
  type RuleLookups,
} from './rules';
import { accountText, ruleFailure, ruleTargetText, scopeText, type RuleFailure } from './ruleView';
import { suggestable, type Kind } from './suggest';
import { choiceOf, targetChoices, transferPartners } from './targets';
import type { StatementHost } from './view';

/** More rules than this and the list gets a search field. */
const SEARCH_FROM = 6;

type Mode = { kind: 'list' } | { kind: 'edit'; rule: StatementRule | null };

export function RuleManager({
  host,
  statement,
  rules,
  actions,
  groups,
  focus,
  onClose,
}: {
  host: StatementHost;
  /** The statement's account. */
  statement: Account;
  rules: readonly StatementRule[];
  actions: StatementRuleActions;
  /** The statement's new rows by direction and note key (the counts and the preview). */
  groups: readonly NoteGroup[];
  /** The rule to show first (opened from a row's «qoidadan»). */
  focus: number | null;
  onClose: () => void;
}) {
  const { t } = host;
  const root = useRef<HTMLElement>(null);
  const [mode, setMode] = useState<Mode>({ kind: 'list' });
  const [highlight, setHighlight] = useState<number | null>(focus);
  const [status, setStatus] = useState('');
  // Where focus goes once the list is back on screen (a rule, or the panel's heading).
  const [focusTo, setFocusTo] = useState<{ rule: number | null }>({ rule: focus });

  const close = useRef({ mode, onClose });
  useEffect(() => {
    close.current = { mode, onClose };
  });
  useEffect(() => {
    // After the statement dialog's own listener (registered when it opened): it leaves Escape to a layer.
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      // A list open inside the panel closes first.
      if ([...document.querySelectorAll('[data-layer]')].some((el) => el !== root.current)) return;
      e.preventDefault();
      e.stopPropagation();
      if (close.current.mode.kind === 'edit') {
        const rule = close.current.mode.rule;
        setMode({ kind: 'list' });
        setFocusTo({ rule: rule?.id ?? null });
      } else close.current.onClose();
    };
    document.addEventListener('keydown', onKey, true);
    return () => document.removeEventListener('keydown', onKey, true);
  }, []);

  useEffect(() => {
    if (mode.kind !== 'list') return;
    const el = root.current;
    const target = focusTo.rule !== null ? el?.querySelector<HTMLElement>(`[data-rule-id="${focusTo.rule}"]`) : null;
    const to = target ?? el?.querySelector<HTMLElement>('[data-panel-title]');
    to?.focus();
    to?.scrollIntoView?.({ block: 'nearest' });
  }, [mode, focusTo]);

  const lookups = useMemo<RuleLookups>(() => ({ category: host.lookups.category, account: host.lookups.account }), [host.lookups]);

  const done = (saved: StatementRule | null, message: string) => {
    setMode({ kind: 'list' });
    if (saved) setHighlight(saved.id);
    setFocusTo({ rule: saved?.id ?? null });
    setStatus(message);
  };

  return (
    <section ref={root} data-layer="" aria-label={t('expert.rules.title')} className="space-y-3 rounded-xl border border-line bg-surface p-4">
      <header className="flex flex-wrap items-center gap-2">
        <h3 data-panel-title tabIndex={-1} className="min-w-0 flex-1 text-sm font-semibold outline-none">
          {mode.kind === 'list' ? t('expert.rules.title') : mode.rule ? t('expert.rules.editTitle') : t('expert.rules.newTitle')}
        </h3>
        {mode.kind === 'list' ? (
          <Btn size="sm" icon={<Plus className="size-3.5" aria-hidden="true" />} onClick={() => setMode({ kind: 'edit', rule: null })}>
            {t('expert.rules.new')}
          </Btn>
        ) : null}
        <Btn size="sm" variant="ghost" onClick={onClose}>
          {t('expert.rules.back')}
        </Btn>
      </header>
      <p role="status" className="sr-only">
        {status}
      </p>

      {mode.kind === 'list' ? (
        <RuleList
          host={host}
          statement={statement}
          rules={rules}
          actions={actions}
          groups={groups}
          lookups={lookups}
          highlight={highlight}
          onEdit={(rule) => {
            setStatus('');
            setMode({ kind: 'edit', rule });
          }}
          onDeleted={() => {
            setFocusTo({ rule: null });
            setStatus(t('expert.rules.deleted'));
          }}
        />
      ) : (
        <RuleEditor
          key={mode.rule?.id ?? 'new'}
          host={host}
          statement={statement}
          rules={rules}
          actions={actions}
          groups={groups}
          lookups={lookups}
          rule={mode.rule}
          onDone={(saved) => done(saved, t('expert.rules.saved'))}
          onCancel={() => {
            setMode({ kind: 'list' });
            setFocusTo({ rule: mode.rule?.id ?? null });
          }}
          onShow={(id) => {
            setMode({ kind: 'list' });
            setHighlight(id);
            setFocusTo({ rule: id });
          }}
        />
      )}
    </section>
  );
}

// ── The list ────────────────────────────────────────────────────────────────

function RuleList({
  host,
  statement,
  rules,
  actions,
  groups,
  lookups,
  highlight,
  onEdit,
  onDeleted,
}: {
  host: StatementHost;
  statement: Account;
  rules: readonly StatementRule[];
  actions: StatementRuleActions;
  groups: readonly NoteGroup[];
  lookups: RuleLookups;
  highlight: number | null;
  onEdit: (rule: StatementRule) => void;
  onDeleted: () => void;
}) {
  const { t } = host;
  const [query, setQuery] = useState('');
  const [asking, setAsking] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState<number | null>(null);
  // How many of this statement's new rows each rule wins (among rules; a row's own pick aside).
  const wins = useMemo(() => {
    const index = buildRuleIndex(rules, statement, lookups);
    const counts = new Map<number, number>();
    for (const g of groups) {
      const rule = index.resolveKey(g.kind, g.key);
      if (rule) counts.set(rule.id, (counts.get(rule.id) ?? 0) + g.count);
    }
    return counts;
  }, [rules, statement, lookups, groups]);

  if (rules.length === 0) {
    return (
      <div className="space-y-1.5 rounded-lg bg-surface-muted/60 p-3">
        <p className="text-[0.8125rem] font-medium">{t('expert.rules.empty')}</p>
        <Note>{t('expert.rules.emptyBody')}</Note>
      </div>
    );
  }

  const needle = query.trim().toLowerCase();
  const shown = needle
    ? rules.filter((r) => [r.text, ruleTargetText(host, r), scopeText(host, r.accountId)].some((s) => s.toLowerCase().includes(needle)))
    : rules;
  const remove = async (rule: StatementRule) => {
    setBusy(true);
    setFailed(null);
    try {
      await actions.remove(rule.id);
      setAsking(null);
      onDeleted();
    } catch {
      setFailed(rule.id);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-3">
      <Note>{t('expert.rules.intro')}</Note>
      <Note>{t('expert.rules.order')}</Note>
      {rules.length > SEARCH_FROM ? (
        <input type="search" className={inputClass} aria-label={t('expert.rules.search')} placeholder={t('expert.rules.search')} value={query} onChange={(e) => setQuery(e.target.value)} />
      ) : null}
      {shown.length === 0 ? (
        <Note>{t('expert.rules.noMatches')}</Note>
      ) : (
        <ul className="divide-y divide-line rounded-lg border border-line text-[0.8125rem]">
          {shown.map((rule) => {
            const problem = ruleProblem(rule, lookups);
            return (
              <li
                key={rule.id}
                data-rule-id={rule.id}
                tabIndex={-1}
                className={cx('space-y-2 px-3 py-2 outline-none focus-visible:bg-hover', rule.id === highlight && 'border-l-2 border-l-accent bg-accent-soft/40')}
              >
                <div className="flex items-start gap-2">
                  <div className="min-w-0 flex-1 space-y-0.5">
                    <p className="flex flex-wrap items-baseline gap-x-2">
                      <span className="text-xs font-medium text-ink-muted">{t(rule.kind === 'expense' ? 'expert.stmt.field.out' : 'expert.stmt.field.in')}</span>
                      <span className="min-w-0 font-medium break-words">«{rule.text}»</span>
                      <span className="text-xs text-ink-muted">{t(`expert.rules.match.${rule.match}`)}</span>
                    </p>
                    <p className="flex flex-wrap gap-x-3 text-xs text-ink-muted">
                      <span className="text-ink">{ruleTargetText(host, rule)}</span>
                      <span>{scopeText(host, rule.accountId)}</span>
                      <span className="tabular">{t('expert.rules.wins', { count: wins.get(rule.id) ?? 0 })}</span>
                    </p>
                    {problem ? (
                      <p className="text-xs text-danger">{t('expert.rules.problem', { why: t(`expert.rules.problem.${problem}`) })}</p>
                    ) : null}
                  </div>
                  <IconButton label={`${t('expert.rules.edit')}: ${rule.text}`} onClick={() => onEdit(rule)}>
                    <PencilLine className="size-4" aria-hidden="true" />
                  </IconButton>
                  <IconButton
                    label={`${t('expert.rules.delete')}: ${rule.text}`}
                    tone="danger"
                    onClick={() => {
                      setFailed(null);
                      setAsking(rule.id);
                    }}
                  >
                    <Trash2 className="size-4" aria-hidden="true" />
                  </IconButton>
                </div>
                {asking === rule.id ? (
                  <div className="space-y-2 rounded-lg border border-line p-2.5">
                    <p>{t('expert.rules.deleteAsk')}</p>
                    {failed === rule.id ? <Note tone="danger">{t('expert.rules.err.deleteFailed')}</Note> : null}
                    <div className="flex flex-wrap gap-2">
                      <FocusOnMount>
                        {(ref) => (
                          <Btn ref={ref} variant="danger" size="sm" disabled={busy} onClick={() => void remove(rule)}>
                            {t('expert.rules.deleteYes')}
                          </Btn>
                        )}
                      </FocusOnMount>
                      <Btn size="sm" disabled={busy} onClick={() => setAsking(null)}>
                        {t('common.cancel')}
                      </Btn>
                    </div>
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

/** Gives a ref to a child that takes the focus once it is on screen (an inline question's answer). */
export function FocusOnMount({ children }: { children: (ref: RefObject<HTMLButtonElement | null>) => ReactNode }) {
  const ref = useRef<HTMLButtonElement>(null);
  useEffect(() => ref.current?.focus(), []);
  return <>{children(ref)}</>;
}

// ── The editor ──────────────────────────────────────────────────────────────

const ANY = 0;

function RuleEditor({
  host,
  statement,
  rules,
  actions,
  groups,
  lookups,
  rule,
  onDone,
  onCancel,
  onShow,
}: {
  host: StatementHost;
  statement: Account;
  rules: readonly StatementRule[];
  actions: StatementRuleActions;
  groups: readonly NoteGroup[];
  lookups: RuleLookups;
  /** The rule edited (null: a new one). */
  rule: StatementRule | null;
  onDone: (saved: StatementRule) => void;
  onCancel: () => void;
  onShow: (id: number) => void;
}) {
  const { t, accountItems, categoryItems } = host;
  const textId = useId();
  const textRef = useRef<HTMLInputElement>(null);
  useEffect(() => textRef.current?.focus(), []);
  const [draft, setDraft] = useState<RuleDraft>(() =>
    rule
      ? { kind: rule.kind, match: rule.match, text: rule.text, accountId: rule.accountId, target: ruleTarget(rule) }
      : { kind: 'expense', match: 'exact', text: '', accountId: null, target: null },
  );
  const [tried, setTried] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState<RuleFailure | null>(null);
  const set = (patch: Partial<RuleDraft>) => {
    setFailure(null);
    setDraft((d) => ({ ...d, ...patch }));
  };

  const errors: RuleErrors = validateRule(draft, lookups);
  const shownErrors: RuleErrors = tried ? errors : {};
  const others = useMemo(() => buildRuleIndex(rule ? rules.filter((r) => r.id !== rule.id) : rules, statement, lookups), [rules, rule, statement, lookups]);
  const preview = previewRule({ id: rule?.id ?? null, kind: draft.kind, match: draft.match, text: draft.text, accountId: draft.accountId }, groups, statement.id, others);

  // The account whose statement the rule is for decides the transfers it may name; with any account,
  // a transfer makes the rule this statement's (the other side depends on whose statement it is).
  const scope = draft.accountId === null ? statement : lookups.account(draft.accountId);
  const choices = useMemo(() => {
    const partners = scope ? transferPartners(host.lookups.accounts, scope) : [];
    return targetChoices(
      partners.map((a) => ({ accountId: a.id, label: t(draft.kind === 'expense' ? 'expert.stmt.fresh.transferOut' : 'expert.stmt.fresh.transferIn', { account: accountText(host, a.id) }) })),
      categoryItems(draft.kind),
      { transfer: t('expert.stmt.fresh.groupTransfer'), category: t(draft.kind === 'expense' ? 'expert.import.def.expenseCategory' : 'expert.import.def.incomeCategory') },
    );
  }, [scope, host, draft.kind, categoryItems, t]);
  const scopeItems = useMemo(() => {
    const items = [{ value: ANY, label: t('expert.rules.anyAccountOption') }, ...accountItems];
    // A rule kept for an account no longer listed (archived) still shows it.
    if (draft.accountId !== null && !accountItems.some((i) => i.value === draft.accountId)) items.push({ value: draft.accountId, label: accountText(host, draft.accountId) });
    return items;
  }, [accountItems, draft.accountId, host, t]);

  const textError = failure?.text ?? shownErrors.text;
  const textMessage = textError
    ? t(`expert.rules.v.${textError}`, textError === 'too_short' ? { min: CONTAINS_MIN } : textError === 'too_long' ? { max: RULE_TEXT_MAX } : {})
    : null;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setTried(true);
    setFailure(null);
    const target = draft.target;
    if (!isValid(errors) || !target) return;
    // The same rule by the client's key (case, digits and signs aside): never a near-copy of it.
    const twin = sameRule(rules, { accountId: draft.accountId, kind: draft.kind, match: draft.match, text: draft.text }, rule?.id ?? null);
    if (rule && twin) {
      setFailure({ message: t('expert.rules.err.exists'), exists: twin.id });
      return;
    }
    setBusy(true);
    try {
      let saved: StatementRule;
      if (rule) {
        const body = ruleUpdate(rule, { ...draft, target });
        saved = body ? await actions.update(rule.id, body) : rule;
      } else if (twin) {
        // As the server's own upsert: the same rule gets the new target.
        const body = ruleUpdate(twin, { ...draft, text: twin.text, target });
        saved = body ? await actions.update(twin.id, body) : twin;
      } else saved = await actions.save(ruleInput({ ...draft, target }));
      onDone(saved);
    } catch (error) {
      setFailure(ruleFailure(t, error));
    } finally {
      setBusy(false);
    }
  };

  const scopeMessage = shownErrors.accountId === 'required' ? t('expert.rules.v.scopeRequired') : shownErrors.accountId === 'unusable' ? t('expert.rules.v.scope') : null;
  const targetMessage = shownErrors.target ? t(`expert.rules.v.${shownErrors.target === 'required' ? 'target' : shownErrors.target}`) : null;
  const elsewhere = draft.accountId !== null && draft.accountId !== statement.id;

  return (
    <form className="space-y-3" onSubmit={(e) => void submit(e)} noValidate>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="space-y-1">
          <span className={labelClass}>{t('expert.stmt.field.type')}</span>
          <Choice<Kind>
            label={t('expert.stmt.field.type')}
            value={draft.kind}
            disabled={rule !== null}
            options={[
              { value: 'expense', label: t('expert.stmt.field.out') },
              { value: 'income', label: t('expert.stmt.field.in') },
            ]}
            onChange={(kind) => set({ kind, target: draft.target?.kind === 'category' && !suggestable(lookups.category(draft.target.id), kind) ? null : draft.target })}
          />
        </div>
        <div className="space-y-1">
          <span className={labelClass}>{t('expert.rules.match')}</span>
          <Choice
            label={t('expert.rules.match')}
            value={draft.match}
            options={[
              { value: 'exact', label: t('expert.rules.matchOption.exact') },
              { value: 'contains', label: t('expert.rules.matchOption.contains') },
            ]}
            onChange={(match) => set({ match })}
          />
        </div>
      </div>
      {rule ? <Note>{t('expert.rules.kindFixed')}</Note> : null}

      <div>
        <label htmlFor={textId} className={labelClass}>
          {t('expert.rules.text')}
        </label>
        <input
          id={textId}
          className={cx(inputClass, textMessage && 'border-danger')}
          value={draft.text}
          maxLength={RULE_TEXT_MAX * 2}
          aria-invalid={textMessage ? true : undefined}
          aria-describedby={textMessage ? `${textId}-error` : undefined}
          onChange={(e) => set({ text: e.target.value })}
          ref={textRef}
        />
        {textMessage ? (
          <p id={`${textId}-error`} className="mt-1 text-xs text-danger">
            {textMessage}
          </p>
        ) : null}
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <div>
          <span className={labelClass} aria-hidden="true">
            {t('expert.rules.scope')}
          </span>
          <Combobox
            label={t('expert.rules.scope')}
            placeholder={t('expert.rules.scope')}
            items={scopeItems}
            value={draft.accountId ?? ANY}
            onPick={(id) => set({ accountId: id === ANY ? null : id })}
            noMatches={t('expert.grid.noMatches')}
            pickOne={t('expert.combo.pickOne')}
            invalid={scopeMessage !== null}
          />
          {scopeMessage ? <p className="mt-1 text-xs text-danger">{scopeMessage}</p> : null}
        </div>
        <div>
          <span className={labelClass} aria-hidden="true">
            {t('expert.stmt.fresh.target')}
          </span>
          <Combobox
            label={t('expert.stmt.fresh.target')}
            placeholder={t('expert.stmt.fresh.target')}
            items={choices.items}
            value={choiceOf(choices, draft.target)}
            onPick={(at) => {
              const target = choices.targets[at]!;
              set(target.kind === 'transfer' && draft.accountId === null ? { target, accountId: statement.id } : { target });
            }}
            noMatches={t('expert.grid.noMatches')}
            pickOne={t('expert.combo.pickOne')}
            invalid={targetMessage !== null}
          />
          {targetMessage ? <p className="mt-1 text-xs text-danger">{targetMessage}</p> : null}
        </div>
      </div>

      <div className="space-y-1 rounded-lg bg-surface-muted/60 p-2.5" aria-live="polite">
        {elsewhere ? (
          <Note>{t('expert.rules.previewOther')}</Note>
        ) : preview.matched === 0 ? (
          <Note>{t('expert.rules.previewNone')}</Note>
        ) : (
          <>
            <p className="text-[0.8125rem]">
              {t('expert.rules.preview', { count: preview.matched })}
              {preview.taken > 0 ? ` ${t('expert.rules.previewTaken', { count: preview.taken })}` : null}
            </p>
            <ul className="space-y-0.5 text-xs text-ink-muted">
              {preview.samples.map((note) => (
                <li key={note} className="truncate">
                  «{note}»
                </li>
              ))}
            </ul>
          </>
        )}
        <Note>{t('expert.rules.order')}</Note>
      </div>

      {failure ? (
        <div className="flex flex-wrap items-center gap-2">
          <Note tone="danger">{failure.message}</Note>
          {failure.exists !== undefined && rules.some((r) => r.id === failure.exists) ? (
            <Btn size="sm" variant="ghost" onClick={() => onShow(failure.exists!)}>
              {t('expert.rules.show')}
            </Btn>
          ) : null}
        </div>
      ) : null}

      <div className="flex flex-wrap gap-2">
        <Btn type="submit" variant="primary" size="sm" disabled={busy}>
          {busy ? t('expert.rules.fromRowBusy') : t('expert.rules.save')}
        </Btn>
        <Btn size="sm" disabled={busy} onClick={onCancel}>
          {t('common.cancel')}
        </Btn>
      </div>
    </form>
  );
}
