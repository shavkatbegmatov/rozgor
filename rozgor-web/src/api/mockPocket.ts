/**
 * Pocket-money part of the in-memory API fake (see mock.ts): recurring pocket-money rules and their
 * one-tap transfers. Loaded only with mock.ts, so it never reaches a production bundle.
 *
 * Rules followed (contract: createPocketMoneyRule … skipPocketMoney): reading — anyone who reads the
 * ledger (a child never gets here: mock.ts answers it 403); writing, paying and skipping — owner and
 * adult (403 otherwise). The target must be an active child member's account (422 `toAccountId:
 * not_child`), the source must not be a child's (422 `accountId: invalid`), both in one currency
 * (422 currency_mismatch), at most 50 rules (409 limit_reached). Paying writes one transfer
 * (`purpose: allowance`, `confirmStatus: none`) per due date and moves the rule one period on; a
 * repeat for that date answers 200 with the same transfer; a date the rule is no longer on is
 * 409 `details.reason: moved` (also paused / archived / ended). Skipping moves only while the rule
 * is on `dueOn`. A rule left alone counts its due dates up to today (`dueCount`, `latestDueOn`);
 * paying with `skipEarlier` skips the ones before `dueOn` (not after today: 422 `dueOn:
 * out_of_range`; off the schedule: 409 moved; after the end: 409 ended) and pays `dueOn`.
 *
 * Seed (relative to today in the household zone): Dilnoza's Humo card → Sardor's "Choʻntak puli",
 * 50 000 soʻm every week on today's weekday, due today.
 */
import { can } from '../features/households/permissions';
import { dayInMonth } from '../features/utilities/due';
import { firstDueOn, isoWeekday, nextDueAfter } from '../features/utilities/recurring';
import { dayKey, shiftDay } from '../lib/dates';
import type { UpcomingPocket } from './mockUpcoming';
import type { components } from './schema';

type S = components['schemas'];
type Body = Record<string, unknown>;
type Rule = S['PocketMoneyRule'];
type Row = Omit<Rule, 'childMemberId' | 'ended' | 'lastPaidOn' | 'dueCount' | 'latestDueOn'>;

export interface PocketMockDeps {
  id: () => number;
  clock: () => Date;
  accounts: (hid: number) => S['Account'][];
  txs: (hid: number) => S['Transaction'][];
  /** Records the transfer of one due date (as the signed-in member). */
  transfer: (h: S['HouseholdDetail'], row: Row) => S['Transaction'];
}

interface PocketState {
  rules: Row[];
  /** ruleId → (due date → transaction id): one transfer per due date. */
  paid: Map<number, Map<string, number>>;
}

const LIMIT = 50;
const MAX_AMOUNT = 10_000_000_000_000;

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}
function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}
const invalid = (field: string, reason = 'invalid') => error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields: { [field]: reason } });
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');
const notFound = () => error(404, 'not_found', 'Topilmadi');
const conflict = (reason: string) => error(409, 'conflict', 'Muddat oʻzgargan', { reason });
const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);
const isStr = (v: unknown): v is string => typeof v === 'string';
const isDate = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(v));
const later = (a: string, b: string) => (a > b ? a : b);

export function createPocketMock(deps: PocketMockDeps) {
  const states = new Map<number, PocketState>();
  const stateOf = (hid: number): PocketState => {
    let s = states.get(hid);
    if (!s) states.set(hid, (s = { rules: [], paid: new Map() }));
    return s;
  };
  const todayOf = (h: S['HouseholdDetail']) => dayKey(deps.clock(), h.timezone);
  const childOf = (h: S['HouseholdDetail'], accountId: number) => {
    const owner = deps.accounts(h.id).find((a) => a.id === accountId)?.ownerMemberId ?? null;
    return h.members.find((m) => m.id === owner && m.role === 'child') ?? null;
  };
  const scheduleOf = (r: Pick<Row, 'frequency' | 'weekday' | 'dayOfMonth'>) => ({ frequency: r.frequency, weekday: r.weekday ?? 1, dayOfMonth: r.dayOfMonth ?? 1, month: 1 });

  /** The rule's due dates from nextDueOn through `last` (an active rule only, never after its end). */
  function dueDates(row: Row, last: string): string[] {
    const ended = row.endsOn !== null && row.nextDueOn > row.endsOn;
    if (row.paused || row.archived || ended) return [];
    const until = row.endsOn !== null && row.endsOn < last ? row.endsOn : last;
    const out: string[] = [];
    for (let d = row.nextDueOn; d <= until; d = nextDueAfter({ ...row, nextDueOn: d })) out.push(d);
    return out;
  }

  function out(h: S['HouseholdDetail'], row: Row): Rule {
    const dues = [...(stateOf(h.id).paid.get(row.id)?.keys() ?? [])].sort();
    const open = dueDates(row, todayOf(h));
    return {
      ...row,
      childMemberId: childOf(h, row.toAccountId)?.id ?? null,
      ended: row.endsOn !== null && row.nextDueOn > row.endsOn,
      lastPaidOn: dues.at(-1) ?? null,
      dueCount: open.length,
      latestDueOn: open.at(-1) ?? null,
    };
  }

  /** Validates the body over `original` (null: create). */
  function check(h: S['HouseholdDetail'], body: Body, original: Row | null): Response | Partial<Row> {
    const accounts = deps.accounts(h.id);
    const res: Partial<Row> = {};
    for (const [field, required] of [['toAccountId', true], ['accountId', true], ['amountMinor', true], ['frequency', true]] as const) {
      if (!original && required && body[field] === undefined) return invalid(field, 'required');
    }
    const toId = (body.toAccountId ?? original?.toAccountId) as unknown;
    const fromId = (body.accountId ?? original?.accountId) as unknown;
    const to = accounts.find((a) => a.id === toId);
    const from = accounts.find((a) => a.id === fromId);
    if (!isInt(toId) || !to || !isInt(fromId) || !from) return notFound();
    if (body.toAccountId !== undefined) {
      if (to.archived && to.id !== original?.toAccountId) return error(422, 'archived', 'Hisob arxivlangan', { fields: { toAccountId: 'archived' } });
      if (!childOf(h, to.id)) return invalid('toAccountId', 'not_child');
      res.toAccountId = to.id;
    }
    if (body.accountId !== undefined) {
      if (from.archived && from.id !== original?.accountId) return error(422, 'archived', 'Hisob arxivlangan', { fields: { accountId: 'archived' } });
      if (childOf(h, from.id)) return invalid('accountId', 'invalid');
      res.accountId = from.id;
    }
    if (from.id === to.id) return invalid('toAccountId', 'same_account');
    const currency = original?.currency ?? to.currency;
    if (from.currency !== to.currency || to.currency !== currency) return error(422, 'currency_mismatch', 'Valyuta mos emas');
    if (!original) res.currency = currency;
    if (body.amountMinor !== undefined) {
      if (!isInt(body.amountMinor) || body.amountMinor < 1) return invalid('amountMinor', 'invalid');
      if (body.amountMinor > MAX_AMOUNT) return invalid('amountMinor', 'out_of_range');
      res.amountMinor = body.amountMinor;
    }
    const frequency = (body.frequency ?? original?.frequency) as unknown;
    if (frequency !== 'weekly' && frequency !== 'monthly') return invalid('frequency');
    if (!original || body.frequency !== undefined || body.weekday !== undefined || body.dayOfMonth !== undefined) {
      const sameFrequency = original?.frequency === frequency;
      const weekday = body.weekday ?? (sameFrequency ? original?.weekday : null) ?? null;
      const dayOfMonth = body.dayOfMonth ?? (sameFrequency ? original?.dayOfMonth : null) ?? null;
      if (frequency === 'weekly') {
        if (weekday === null) return invalid('weekday', 'required');
        if (!isInt(weekday) || weekday < 1 || weekday > 7) return invalid('weekday', 'out_of_range');
      } else {
        if (dayOfMonth === null) return invalid('dayOfMonth', 'required');
        if (!isInt(dayOfMonth) || dayOfMonth < 1 || dayOfMonth > 28) return invalid('dayOfMonth', 'out_of_range');
      }
      Object.assign(res, { frequency, weekday: frequency === 'weekly' ? weekday : null, dayOfMonth: frequency === 'monthly' ? dayOfMonth : null });
    }
    const startsOn = (body.startsOn ?? original?.startsOn ?? todayOf(h)) as unknown;
    if (!isDate(startsOn)) return invalid('startsOn', 'out_of_range');
    if (body.startsOn !== undefined || !original) res.startsOn = startsOn;
    const endsOn = (body.endsOn !== undefined ? body.endsOn : (original?.endsOn ?? null)) as unknown;
    if (endsOn !== null && (!isDate(endsOn) || endsOn < startsOn)) return invalid('endsOn', 'out_of_range');
    if (body.endsOn !== undefined || !original) res.endsOn = endsOn;
    if (body.note !== undefined) {
      if (!isStr(body.note)) return invalid('note');
      if (body.note.trim().length > 300) return invalid('note', 'too_long');
      res.note = body.note.trim();
    } else if (!original) res.note = '';
    for (const flag of ['paused', 'archived'] as const) {
      if (body[flag] !== undefined) {
        if (!original || typeof body[flag] !== 'boolean') return invalid(flag);
        res[flag] = body[flag];
      }
    }
    return res;
  }

  /** The next due date after an edit, as the contract describes it. */
  function nextDue(h: S['HouseholdDetail'], original: Row | null, next: Row): string {
    const today = todayOf(h);
    const schedule = scheduleOf(next);
    let due: string;
    if (!original) due = firstDueOn(schedule, later(next.startsOn, today));
    else if (original.frequency === next.frequency && (original.weekday !== next.weekday || original.dayOfMonth !== next.dayOfMonth)) {
      // The same frequency: within the current period.
      due = next.frequency === 'weekly' ? shiftDay(original.nextDueOn, (next.weekday ?? 1) - isoWeekday(original.nextDueOn)) : dayInMonth(original.nextDueOn, next.dayOfMonth ?? 1);
    } else if (original.frequency !== next.frequency) due = firstDueOn(schedule, today);
    else due = original.nextDueOn;
    // Active again (resumed, restored, or an ended rule given a later end): stopped periods are not asked for.
    const stopped = (r: Row) => r.paused || r.archived || (r.endsOn !== null && r.nextDueOn > r.endsOn);
    if (original && stopped(original) && !next.paused && !next.archived && due < today) due = firstDueOn(schedule, today);
    if (due < next.startsOn) due = firstDueOn(schedule, next.startsOn);
    return due;
  }

  function routes(h: S['HouseholdDetail'], rest: string, method: string, body: Body, url: URL): Response | null {
    if (!/^\/pocket-money(\/|$)/.test(rest)) return null;
    const st = stateOf(h.id);
    const manage = can(h.myRole, 'utilities.manage');
    const includeArchived = url.searchParams.get('includeArchived') === 'true';
    const order = (a: Row, b: Row) => (a.nextDueOn < b.nextDueOn ? -1 : a.nextDueOn > b.nextDueOn ? 1 : a.id - b.id);

    if (rest === '/pocket-money' && method === 'GET') {
      return json(200, { items: st.rules.filter((r) => includeArchived || !r.archived).sort(order).map((r) => out(h, r)) });
    }
    if (rest === '/pocket-money' && method === 'POST') {
      if (!manage) return forbidden();
      if (st.rules.length >= LIMIT) return error(409, 'limit_reached', 'Chegara', { limit: 'pocket_money_rules', max: LIMIT });
      if (body.paused !== undefined || body.archived !== undefined) return error(400, 'bad_request', 'Notoʻgʻri soʻrov');
      const checked = check(h, body, null);
      if (checked instanceof Response) return checked;
      const row = { ...checked, id: deps.id(), paused: false, archived: false, createdBy: h.myMemberId } as Row;
      row.nextDueOn = nextDue(h, null, row);
      st.rules.push(row);
      return json(201, out(h, row));
    }
    const m = /^\/pocket-money\/(\d+)(\/pay|\/skip)?$/.exec(rest);
    if (!m) return null;
    const rule = st.rules.find((r) => r.id === Number(m[1]));
    if (!rule) return notFound();
    if (!manage) return forbidden();
    const action = m[2];

    if (!action && method === 'PATCH') {
      if (Object.keys(body).length === 0) return invalid('body', 'required');
      const checked = check(h, body, rule);
      if (checked instanceof Response) return checked;
      const next = { ...rule, ...checked };
      next.nextDueOn = nextDue(h, rule, next);
      Object.assign(rule, next);
      return json(200, out(h, rule));
    }
    if (action && method === 'POST') {
      if (!isDate(body.dueOn)) return invalid('dueOn', 'required');
      const dueOn = body.dueOn;
      const dues = st.paid.get(rule.id) ?? new Map<string, number>();
      st.paid.set(rule.id, dues);
      if (action === '/skip') {
        // Like paying: an archived, paused or ended rule is refused.
        if (rule.archived) return conflict('archived');
        if (rule.paused) return conflict('paused');
        if (dueOn === rule.nextDueOn) {
          if (rule.endsOn !== null && rule.nextDueOn > rule.endsOn) return conflict('ended');
          rule.nextDueOn = nextDueAfter(rule);
        }
        return json(200, out(h, rule));
      }
      if (body.skipEarlier !== undefined && typeof body.skipEarlier !== 'boolean') return error(400, 'bad_request', 'Notoʻgʻri soʻrov');
      const paidTx = dues.has(dueOn) ? deps.txs(h.id).find((tx) => tx.id === dues.get(dueOn)) : undefined;
      if (paidTx) return json(200, { rule: out(h, rule), transaction: paidTx, created: false, skipped: 0 });
      if (rule.archived) return conflict('archived');
      if (rule.paused) return conflict('paused');
      if (rule.endsOn !== null && rule.nextDueOn > rule.endsOn) return conflict('ended');
      // "Faqat oxirgisini": the dates before dueOn are skipped — only once the payment is sure to go through.
      let skipped = 0;
      if (body.skipEarlier === true && dueOn > rule.nextDueOn) {
        if (dueOn > todayOf(h)) return invalid('dueOn', 'out_of_range');
        if (rule.endsOn !== null && dueOn > rule.endsOn) return conflict('ended');
        const open = dueDates(rule, dueOn);
        if (open.at(-1) !== dueOn) return conflict('moved');
        skipped = open.length - 1;
      } else if (dueOn !== rule.nextDueOn) return conflict('moved');
      if (!childOf(h, rule.toAccountId)) return invalid('toAccountId', 'not_child');
      const accounts = deps.accounts(h.id);
      for (const field of ['accountId', 'toAccountId'] as const) {
        if (accounts.find((a) => a.id === rule[field])?.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { [field]: 'archived' } });
      }
      rule.nextDueOn = dueOn;
      const transaction = deps.transfer(h, rule);
      dues.set(dueOn, transaction.id);
      rule.nextDueOn = nextDueAfter(rule);
      return json(201, { rule: out(h, rule), transaction, created: true, skipped });
    }
    return null;
  }

  interface SeedContext {
    household: S['HouseholdDetail'];
    me: S['Member'];
    from: S['Account'];
    to: S['Account'];
  }

  function seed(ctx: SeedContext) {
    const today = todayOf(ctx.household);
    stateOf(ctx.household.id).rules.push({
      id: deps.id(),
      accountId: ctx.from.id,
      toAccountId: ctx.to.id,
      amountMinor: 5_000_000,
      currency: ctx.to.currency,
      frequency: 'weekly',
      weekday: isoWeekday(today),
      dayOfMonth: null,
      startsOn: shiftDay(today, -21),
      endsOn: null,
      nextDueOn: today,
      note: 'haftalik',
      paused: false,
      archived: false,
      createdBy: ctx.me.id,
    });
  }

  /**
   * For «Yaqin toʻlovlar» (mockUpcoming.ts): every rule, with the child's name and whether it can be
   * paid — the reminder's rule, as on "Oʻtkazish": the target is still an active child's account, the
   * source active and not a child's.
   */
  function upcomingRules(h: S['HouseholdDetail']): UpcomingPocket[] {
    const accounts = deps.accounts(h.id);
    const active = (id: number) => accounts.some((a) => a.id === id && !a.archived);
    return stateOf(h.id).rules.map((r) => {
      const child = childOf(h, r.toAccountId);
      return {
        id: r.id,
        currency: r.currency,
        amountMinor: r.amountMinor,
        frequency: r.frequency,
        dayOfMonth: r.dayOfMonth,
        nextDueOn: r.nextDueOn,
        endsOn: r.endsOn,
        paused: r.paused,
        archived: r.archived,
        childName: child?.displayName ?? '',
        payable: child !== null && active(r.toAccountId) && active(r.accountId) && !childOf(h, r.accountId),
      };
    });
  }

  return { routes, seed, upcomingRules };
}
