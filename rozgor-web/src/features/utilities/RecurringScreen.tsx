import { useRef, useState } from 'react';
import { Link } from 'react-router';
import { Archive, Check, ChevronRight, Gift, Info, Pause, Pencil, Play, Plus, Repeat, SkipForward } from 'lucide-react';
import { ApiError } from '../../api/errors';
import { useProperties, useRecurringRules, useUtilityServices } from '../../api/utilities';
import type { RecurringRule } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { uuid } from '../../lib/uuid';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { AmountInput, ChipGroup } from '../../ui/controls';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { ConfirmDialog, Sheet } from '../../ui/Sheet';
import { useCurrentHousehold } from '../households/current';
import { FieldError } from '../transactions/formParts';
import { useLookups } from '../transactions/lookups';
import { activeServices, ruleDue, sortRules, type RuleDueState } from './due';
import { utilErrorKey } from './errors';
import { useUt, type UtilKey } from './i18n';
import { usePayRule, useSkipRule, useUpdateRule } from './mutations';
import { buildRulePayBody, nextDueAfter, payAccounts, payDraftFor, type PayDraft, type RuleErrorCode } from './recurring';
import { ruleDueText, scheduleText } from './scheduleText';

const rowLink = 'block w-full text-left hover:bg-surface-muted active:bg-surface-muted';

const DUE_TONE: Record<RuleDueState, string> = {
  overdue: 'text-danger font-medium',
  today: 'text-link font-medium',
  soon: 'text-link',
  upcoming: 'text-ink-muted',
  paused: 'text-ink-muted',
};

/** What the last "Toʻladim" / "Oʻtkazib yuborish" did: paid, found paid already, skipped, or refused (409). */
type Done = { ruleId: number; kind: 'paid' | 'already' | 'skipped' | 'conflict'; next: string };

const DONE_TEXT: Record<Done['kind'], UtilKey> = {
  paid: 'rec.donePaid',
  already: 'rec.doneAlready',
  skipped: 'rec.doneSkipped',
  conflict: 'rec.payConflict',
};

/** Recurring payments and income: what is due, "Toʻladim", "Oʻtkazib yuborish", pause, edit, archive. */
export function RecurringScreen() {
  const { t } = useUt();
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const rules = useRecurringRules(household.id);
  const lookups = useLookups();
  const manage = current.can('utilities.manage');
  const canWrite = current.can('tx.write');
  const [open, setOpen] = useState<number | null>(null);
  const [paying, setPaying] = useState<number | null>(null);
  const [done, setDone] = useState<Done | null>(null);
  const today = dayKey(new Date(), timezone);

  const header = (
    <ScreenHeader
      title={t('rec.title')}
      back
      actions={
        manage ? (
          <Link to="/recurring/new" className={buttonClass('ghost', false, '-mr-2 px-3')} aria-label={t('rec.add')}>
            <Plus size={20} aria-hidden="true" />
            <span>{t('rec.addShort')}</span>
          </Link>
        ) : null
      }
    />
  );
  if (rules.isError && !rules.data) {
    return (
      <>
        {header}
        <ErrorState error={rules.error} onRetry={() => void rules.refetch()} />
      </>
    );
  }
  if (rules.isPending || lookups.isPending) {
    return (
      <>
        {header}
        <LoadingState />
      </>
    );
  }
  const list = sortRules(rules.data);
  const byId = (id: number | null) => (id === null ? undefined : rules.data.find((r) => r.id === id));
  const openRule = byId(open);
  const payRule = byId(paying);
  const doneRule = done ? byId(done.ruleId) : undefined;

  return (
    <>
      {header}
      {done && doneRule ? (
        <p role="status" className="mb-4 flex gap-2 rounded-2xl bg-surface px-4 py-3 text-[14px] ring-2 ring-accent/30">
          {done.kind === 'conflict' ? (
            <Info size={18} className="mt-0.5 shrink-0 text-ink-muted" aria-hidden="true" />
          ) : (
            <Check size={18} className="mt-0.5 shrink-0 text-accent" aria-hidden="true" />
          )}
          <span>{t(DONE_TEXT[done.kind], { title: doneRule.title, date: done.next ? formatDay(t, done.next, today) : '' })}</span>
        </p>
      ) : null}

      {list.length === 0 ? (
        <div className="mb-6 flex flex-col gap-3 rounded-2xl bg-surface px-4 py-5">
          <p className="font-medium">{t('rec.empty.title')}</p>
          <p className="text-[14px] text-ink-muted">{t('rec.empty.body')}</p>
          {manage ? (
            <Link to="/recurring/new" className={buttonClass('primary')}>
              <Plus size={18} aria-hidden="true" />
              {t('rec.add')}
            </Link>
          ) : null}
        </div>
      ) : (
        <Section>
          {list.map((r) => {
            const due = ruleDue(r, today);
            const quick = canWrite && (due.state === 'overdue' || due.state === 'today' || due.state === 'soon');
            return (
              <div key={r.id} className="relative [&+&]:border-t [&+&]:border-line">
                <button type="button" className={rowLink} onClick={() => setOpen(r.id)} aria-label={t('rec.openLabel', { title: r.title })}>
                  <Row>
                    <span className={`inline-flex size-10 shrink-0 items-center justify-center rounded-full ${r.kind === 'income' ? 'bg-accent-soft text-accent' : 'bg-surface-muted text-ink-muted'}`}>
                      <Repeat size={18} aria-hidden="true" />
                    </span>
                    <span className="flex min-w-0 flex-1 flex-col">
                      <span className="truncate font-medium">{r.title}</span>
                      <span className="truncate text-[13px] text-ink-muted">{scheduleText(t, r)}</span>
                      <span className={`text-[13px] ${DUE_TONE[due.state]}`}>{ruleDueText(t, r, today)}</span>
                    </span>
                    <span className={`shrink-0 text-right font-medium tabular whitespace-nowrap ${r.kind === 'income' ? 'text-accent' : ''}`}>
                      {r.amountMinor !== null ? `${r.kind === 'income' ? '+' : '−'}${formatMoney(r.amountMinor, r.currency)}` : <span className="text-[13px] font-normal text-ink-muted">{t('rec.variable')}</span>}
                    </span>
                  </Row>
                </button>
                {quick ? (
                  <div className="flex px-4 pb-3 pl-[4.25rem]">
                    <Button className="min-h-10" icon={<Check size={18} aria-hidden="true" />} onClick={() => setPaying(r.id)} aria-label={t('rec.payLabel', { title: r.title })}>
                      {t(r.kind === 'income' ? 'rec.received' : 'rec.paid')}
                    </Button>
                  </div>
                ) : null}
              </div>
            );
          })}
        </Section>
      )}

      <Section>
        <Link to="/pocket-money" className={rowLink}>
          <Row>
            <span className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
              <Gift size={18} aria-hidden="true" />
            </span>
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="truncate font-medium">{t('rec.pocketLink')}</span>
              <span className="truncate text-[13px] text-ink-muted">{t('rec.pocketHint')}</span>
            </span>
            <ChevronRight size={18} className="shrink-0 text-ink-muted" aria-hidden="true" />
          </Row>
        </Link>
      </Section>

      {openRule ? (
        <RuleSheet
          key={openRule.id}
          rule={openRule}
          today={today}
          onClose={() => setOpen(null)}
          onPay={() => {
            setOpen(null);
            setPaying(openRule.id);
          }}
          onSkipped={(next) => {
            setOpen(null);
            setDone({ ruleId: openRule.id, kind: 'skipped', next });
          }}
        />
      ) : null}
      {payRule ? (
        <PaySheet
          key={payRule.id}
          rule={payRule}
          onClose={() => setPaying(null)}
          onDone={(kind, next) => {
            setPaying(null);
            setDone({ ruleId: payRule.id, kind, next });
          }}
        />
      ) : null}
    </>
  );
}

/** A rule's details and actions. */
function RuleSheet({ rule, today, onClose, onPay, onSkipped }: { rule: RecurringRule; today: string; onClose: () => void; onPay: () => void; onSkipped: (next: string) => void }) {
  const { t } = useUt();
  const { haptic } = useShell();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const lookups = useLookups();
  const services = useUtilityServices(hid);
  const skip = useSkipRule(hid);
  const update = useUpdateRule(hid);
  // The due date shown when "Oʻtkazib yuborish" was tapped: the one that is skipped, and no other.
  const [confirmSkip, setConfirmSkip] = useState<string | null>(null);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const canWrite = current.can('tx.write');
  const manage = current.can('utilities.manage');
  const service = services.data?.find((s) => s.id === rule.utilityServiceId);
  const facts: [UtilKey, string][] = [
    ['rec.fact.schedule', scheduleText(t, rule)],
    ['rec.fact.next', rule.paused ? t('rec.paused') : `${formatDay(t, rule.nextDueOn, today)} · ${ruleDueText(t, rule, today)}`],
    ['rec.fact.amount', rule.amountMinor !== null ? formatMoney(rule.amountMinor, rule.currency) : t('rec.variable')],
    ['rec.fact.category', lookups.category(rule.categoryId)?.name ?? '…'],
    ['rec.fact.account', lookups.account(rule.accountId)?.name ?? t('rec.noAccount')],
    ['rec.fact.member', lookups.member(rule.memberId)?.displayName ?? '…'],
    ['rec.fact.remind', rule.remindDaysBefore === 0 ? t('rec.remind.0') : t('rec.remind.n', { days: rule.remindDaysBefore })],
  ];
  if (service) facts.push(['rec.fact.service', service.name]);
  const busy = skip.isPending || update.isPending;
  const error = skip.error ?? update.error;

  const setPaused = (paused: boolean) =>
    void update.mutateAsync({ id: rule.id, body: { paused } }).then(
      () => haptic('success'),
      () => haptic('error'),
    );

  if (confirmSkip !== null) {
    const skipDue = confirmSkip;
    return (
      <ConfirmDialog
        open
        title={t('rec.skipTitle', { date: formatDay(t, skipDue, today) })}
        body={t('rec.skipBody', { date: formatDay(t, nextDueAfter({ ...rule, nextDueOn: skipDue }), today) })}
        confirmLabel={t('rec.skip')}
        loading={skip.isPending}
        error={skip.error ? t(utilErrorKey(skip.error, 'skip')) : null}
        onCancel={() => setConfirmSkip(null)}
        onConfirm={() =>
          void skip.mutateAsync({ id: rule.id, dueOn: skipDue }).then(
            (saved) => {
              haptic('success');
              onSkipped(saved.nextDueOn);
            },
            () => haptic('error'),
          )
        }
      />
    );
  }
  if (confirmArchive) {
    return (
      <ConfirmDialog
        open
        title={t('rec.archiveTitle', { title: rule.title })}
        body={t('rec.archiveBody')}
        confirmLabel={t('util.archive')}
        loading={update.isPending}
        error={update.error ? t(utilErrorKey(update.error, 'rule')) : null}
        onCancel={() => setConfirmArchive(false)}
        onConfirm={() =>
          void update.mutateAsync({ id: rule.id, body: { archived: true } }).then(
            () => {
              haptic('success');
              onClose();
            },
            () => haptic('error'),
          )
        }
      />
    );
  }

  return (
    <Sheet
      open
      title={rule.title}
      onClose={onClose}
      footer={
        canWrite && !rule.paused ? (
          <div className="flex gap-2">
            <Button variant="secondary" className="min-h-12 flex-1" icon={<SkipForward size={18} aria-hidden="true" />} disabled={busy} onClick={() => setConfirmSkip(rule.nextDueOn)}>
              {t('rec.skip')}
            </Button>
            <Button className="min-h-12 flex-1" icon={<Check size={18} aria-hidden="true" />} disabled={busy} onClick={onPay}>
              {t(rule.kind === 'income' ? 'rec.received' : 'rec.paid')}
            </Button>
          </div>
        ) : undefined
      }
    >
      <dl className="flex flex-col overflow-hidden rounded-2xl bg-surface">
        {facts.map(([key, value]) => (
          <div key={key} className="flex min-h-11 items-center gap-3 px-4 py-2 [&+&]:border-t [&+&]:border-line">
            <dt className="flex-1 text-[14px] text-ink-muted">{t(key)}</dt>
            <dd className="text-right font-medium tabular">{value}</dd>
          </div>
        ))}
      </dl>
      {rule.lastPaidAt ? <p className="mt-2 px-1 text-[13px] text-ink-muted">{t('rec.lastPaid', { date: formatDay(t, dayKey(rule.lastPaidAt, current.timezone), today) })}</p> : null}
      {manage ? (
        <div className="mt-4 flex flex-col gap-2">
          <Link to={`/recurring/${rule.id}`} className={buttonClass('secondary', true)}>
            <Pencil size={18} aria-hidden="true" />
            {t('rec.edit')}
          </Link>
          <Button variant="secondary" block disabled={busy} loading={update.isPending && update.variables?.body.paused !== undefined} icon={rule.paused ? <Play size={18} aria-hidden="true" /> : <Pause size={18} aria-hidden="true" />} onClick={() => setPaused(!rule.paused)}>
            {rule.paused ? t('rec.resume') : t('rec.pause')}
          </Button>
          <Button variant="danger" block disabled={busy} icon={<Archive size={18} aria-hidden="true" />} onClick={() => setConfirmArchive(true)}>
            {t('util.archive')}
          </Button>
        </div>
      ) : null}
      {rule.paused ? <p className="mt-3 px-1 text-[13px] text-ink-muted">{t('rec.pausedHint')}</p> : null}
      {error ? (
        <p role="alert" className="mt-3 text-[14px] text-danger">
          {t(utilErrorKey(error, 'rule'))}
        </p>
      ) : null}
      {service ? (
        <Link to={`/utilities/services/${service.id}`} className="mt-3 flex min-h-11 items-center gap-2 rounded-xl px-1 text-link">
          <span className="flex-1">{t('rec.openService', { name: service.name })}</span>
          <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" />
        </Link>
      ) : null}
    </Sheet>
  );
}

const PAY_ERROR: Record<RuleErrorCode, UtilKey> = {
  required: 'tx.err.amountRequired',
  too_long: 'util.err.tooLong',
  kind_mismatch: 'tx.err.kindMismatch',
  archived: 'tx.err.archived',
  positive: 'amount.err.positive',
  invalid: 'amount.err.invalid',
  too_precise: 'amount.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
};

/**
 * "Toʻladim": the transaction for the rule's current due date. The amount is asked when the rule has
 * none (and stays editable when it has one); the account is the rule's, or picked here.
 */
function PaySheet({ rule, onClose, onDone }: { rule: RecurringRule; onClose: () => void; onDone: (kind: 'paid' | 'already' | 'conflict', next: string) => void }) {
  const { t } = useUt();
  const { haptic } = useShell();
  const { household, timezone } = useCurrentHousehold();
  const lookups = useLookups();
  const create = usePayRule(household.id);
  // The due date on screen when the sheet opened: what this payment is for, whatever the cache does.
  const [dueOn] = useState(rule.nextDueOn);
  const next = nextDueAfter({ ...rule, nextDueOn: dueOn });
  const services = useUtilityServices(household.id, rule.utilityServiceId !== null);
  const properties = useProperties(household.id, rule.utilityServiceId !== null);
  // Linked only to a service known to be active (an archived one would be refused; the server then
  // leaves the payment unlinked by itself).
  const linkService = rule.utilityServiceId !== null && activeServices(services.data ?? [], properties.data ?? []).some((s) => s.id === rule.utilityServiceId);
  const [draft, setDraft] = useState<PayDraft>(() => payDraftFor(rule, lookups.accounts));
  const [submitted, setSubmitted] = useState(false);
  // One key per exact request: an identical retry is answered with the saved transaction.
  const clientIds = useRef(new Map<string, string>());
  const accounts = payAccounts(rule, lookups.accounts);
  const { errors } = buildRulePayBody(rule, draft, '', dueOn);
  const shown = submitted ? errors : {};
  const today = dayKey(new Date(), timezone);

  const submit = () => {
    if (create.isPending) return;
    setSubmitted(true);
    const signature = JSON.stringify(draft);
    let clientId = clientIds.current.get(signature);
    if (!clientId) clientIds.current.set(signature, (clientId = uuid()));
    const { body } = buildRulePayBody(rule, draft, clientId, dueOn, linkService);
    if (!body) return haptic('error');
    // Act on the server's answer at once; the rule is moved on in the cache, the rest refreshes.
    void create.mutateAsync(body).then(
      ({ alreadyPaid }) => {
        haptic(alreadyPaid ? 'warning' : 'success');
        onDone(alreadyPaid ? 'already' : 'paid', next);
      },
      (error: unknown) => {
        haptic('error');
        // 409: this date was skipped or the rule changed meanwhile (or this key saved something
        // else). Nothing was written; the rules are refetched and the list says so.
        if (error instanceof ApiError && error.code === 'conflict') onDone('conflict', '');
      },
    );
  };

  return (
    <Sheet
      open
      title={t(rule.kind === 'income' ? 'rec.receiveTitle' : 'rec.payTitle', { title: rule.title })}
      onClose={onClose}
      footer={
        <Button block loading={create.isPending} onClick={submit} className="min-h-12 text-[16px]">
          {t('rec.paySubmit')}
        </Button>
      }
    >
      <form
        className="flex flex-col gap-4"
        aria-label={t(rule.kind === 'income' ? 'rec.receiveTitle' : 'rec.payTitle', { title: rule.title })}
        noValidate
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <p className="text-[14px] text-ink-muted">{t('rec.payFor', { date: formatDay(t, dueOn, today) })}</p>
        <AmountInput
          label={t('tx.amount')}
          value={draft.amount}
          onChange={(amount) => setDraft((d) => ({ ...d, amount }))}
          currency={rule.currency}
          autoFocus={rule.amountMinor === null}
          hint={rule.amountMinor === null ? t('rec.amountAsk') : t('rec.amountFixed')}
          error={shown.amount ? t(PAY_ERROR[shown.amount]) : null}
        />
        {accounts.length === 0 ? (
          <p role="alert" className="text-[14px] text-danger">
            {t('rec.noAccounts', { currency: rule.currency })}
          </p>
        ) : (
          <div className="flex flex-col gap-1">
            <ChipGroup
              label={t(rule.kind === 'income' ? 'rec.toAccount' : 'rec.fromAccount')}
              value={draft.accountId}
              onChange={(accountId) => setDraft((d) => ({ ...d, accountId }))}
              options={accounts.map((a) => ({ value: a.id, label: a.name, hint: formatMoney(a.balanceMinor, a.currency) }))}
            />
            <FieldError text={shown.account ? t('tx.err.accountRequired') : null} />
          </div>
        )}
        <p className="text-[13px] text-ink-muted">{t('rec.payNext', { date: formatDay(t, next, today) })}</p>
        {create.error ? (
          <p role="alert" className="text-[14px] text-danger">
            {t(utilErrorKey(create.error, 'pay'))}
          </p>
        ) : null}
      </form>
    </Sheet>
  );
}
