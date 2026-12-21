/**
 * Phase 3 part of the in-memory API fake (see mock.ts): properties, utility services with their
 * computed status, meter readings, recurring rules, and the transaction links (`utilityServiceId`,
 * `recurringRuleId`). Loaded only with mock.ts, so it never reaches a production bundle.
 *
 * Rules followed: role table (setup by owner / adult; readings, payments and skipping by anyone who
 * may write), limits (20 properties, 100 services, 100 rules → 409 limit_reached), one reading per
 * day (409 conflict), readings between their neighbours unless `reset` (422 out_of_range), no future
 * readings, a service's unit is locked once it has readings, tariff tiers ascending with only the
 * last open, a payment per rule due date (a repeat returns the same transaction with 200), skip.
 * The status (consumption, expected cost, paid this month, prepaid balance and days, anomaly ≥ 40%)
 * is recomputed on every read.
 *
 * Seed (relative to today in the household zone): "Uyimiz" — electricity with a year of readings and
 * paid this month, prepaid gas running low, cold water with a consumption jump, internet unpaid past
 * its billing day, the building fee due soon; "Ota-onamning uyi" — prepaid electricity whose reading
 * is due, waste paid. Rules: kindergarten due soon, mobile overdue, salary (amount varies), tuition
 * yearly, a paused gym; with `upcoming` (dev only, tests opt in) a weekly helper two dates behind, so
 * «Yaqin toʻlovlar» shows an overdue row standing for several dues.
 */
import { can } from '../features/households/permissions';
import { daysBetween, dayInMonth } from '../features/utilities/due';
import { firstDueOn, isoWeekday, nextDueAfter } from '../features/utilities/recurring';
import { divRoundHalfUp, milliToNumber, tariffCost, toMilli } from '../features/utilities/tariff';
import { dayKey, shiftDay } from '../lib/dates';
import type { ForecastRule, ForecastService } from './mockPlanning';
import type { UpcomingService } from './mockUpcoming';
import type { components } from './schema';

type S = components['schemas'];
type Body = Record<string, unknown>;
type ServiceRow = Omit<S['UtilityService'], 'status'>;
type ReadingRow = S['MeterReading'];

export interface UtilityMockDeps {
  id: () => number;
  clock: () => Date;
  txs: (hid: number) => S['Transaction'][];
  categories: (hid: number) => S['Category'][];
  accounts: (hid: number) => S['Account'][];
  /** Confirmed payments of the service's bill for `period` by other households of a circle. */
  sharedPaid?: (hid: number, serviceId: number, period: string) => number;
}

interface UtilState {
  properties: S['Property'][];
  services: ServiceRow[];
  readings: Map<number, ReadingRow[]>;
  rules: S['RecurringRule'][];
  /** ruleId → (due date → transaction id): one payment per due date. */
  paidDues: Map<number, Map<string, number>>;
}

const LIMITS = { properties: 20, services: 100, rules: 100 };
const KINDS = ['electricity', 'gas', 'cold_water', 'hot_water', 'heating', 'waste', 'internet', 'phone', 'tv', 'maintenance', 'tax', 'other'] as const;
const UNIT_OF: Record<(typeof KINDS)[number], S['UtilityService']['unit']> = {
  electricity: 'kwh', gas: 'm3', cold_water: 'm3', hot_water: 'm3', heating: 'gcal', waste: 'none', internet: 'none', phone: 'none', tv: 'none', maintenance: 'none', tax: 'none', other: 'none',
};
const NAME_OF: Record<(typeof KINDS)[number], string> = {
  electricity: 'Elektr', gas: 'Gaz', cold_water: 'Sovuq suv', hot_water: 'Issiq suv', heating: 'Isitish', waste: 'Chiqindi', internet: 'Internet', phone: 'Telefon', tv: 'Televideniye', maintenance: 'Uy-joy xizmati', tax: 'Mulk soligʻi', other: 'Boshqa',
};
const TELECOM = new Set(['internet', 'phone', 'tv']);
const UNITS = ['kwh', 'm3', 'gcal', 'none'];
const PROPERTY_KINDS = ['house', 'apartment', 'dacha', 'other'];
const isPeriod = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-(0[1-9]|1[0-2])$/.test(v);
/** YYYY-MM of an instant in the household zone (the default `utilityPeriod`). */
export const periodOf = (instant: Date | string, timeZone: string) => dayKey(instant, timeZone).slice(0, 7);
/** A service counts as archived when it or its property is (as on the server). */
const serviceArchived = (st: UtilState, service: ServiceRow) => service.archived || !!st.properties.find((p) => p.id === service.propertyId)?.archived;

function json(status: number, body: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), { status, headers: body === undefined ? {} : { 'Content-Type': 'application/json' } });
}
function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}
const invalid = (field: string, reason = 'invalid') => error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields: { [field]: reason } });
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');
const notFound = () => error(404, 'not_found', 'Topilmadi');
/** `details.limit` names the limit and `details.max` says its value. */
const limitReached = (what: keyof typeof LIMITS) => error(409, 'limit_reached', 'Chegara', { limit: what, max: LIMITS[what] });
const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);
const isStr = (v: unknown): v is string => typeof v === 'string';
const isDate = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(v));
const isDay = (v: unknown) => v === null || (isInt(v) && v >= 1 && v <= 28);

export function createUtilitiesMock(deps: UtilityMockDeps) {
  const states = new Map<number, UtilState>();
  const stateOf = (hid: number): UtilState => {
    let s = states.get(hid);
    if (!s) states.set(hid, (s = { properties: [], services: [], readings: new Map(), rules: [], paidDues: new Map() }));
    return s;
  };
  const todayOf = (h: S['HouseholdDetail']) => dayKey(deps.clock(), h.timezone);

  // ── Status ───────────────────────────────────────────────────────────────

  const sortedReadings = (st: UtilState, serviceId: number) => [...(st.readings.get(serviceId) ?? [])].sort((a, b) => (a.readingOn < b.readingOn ? 1 : -1));

  function period(newer: ReadingRow, older: ReadingRow | undefined) {
    if (!older) return null;
    const value = toMilli(newer.value)!;
    const consumption = newer.reset ? value : value - toMilli(older.value)!;
    const days = daysBetween(older.readingOn, newer.readingOn);
    return consumption >= 0n && days > 0 ? { consumption, days } : null;
  }

  function statusOf(h: S['HouseholdDetail'], row: ServiceRow): S['UtilityStatus'] {
    const st = stateOf(h.id);
    const readings = sortedReadings(st, row.id);
    const [last, previous, third] = readings;
    const p1 = last ? period(last, previous) : null;
    const p0 = previous ? period(previous, third) : null;
    const cost = p1 && row.tariff.length > 0 ? tariffCost(row.tariff, p1.consumption) : null;
    // "Paid this month" goes by the month a payment is for (utilityPeriod), not the day it was made.
    const thisMonth = periodOf(deps.clock(), h.timezone);
    const payments = deps.txs(h.id).filter((tx) => tx.type === 'expense' && tx.utilityServiceId === row.id);
    const paidThisMonth = payments.filter((tx) => (tx.utilityPeriod ?? periodOf(tx.occurredAt, h.timezone)) === thisMonth).reduce((sum, tx) => sum + tx.amountMinor, 0);
    const lastPaidAt = payments.reduce<string | null>((latest, tx) => (latest === null || tx.occurredAt > latest ? tx.occurredAt : latest), null);

    let prepaidBalanceMinor: number | null = null;
    let prepaidDaysLeft: number | null = null;
    if (row.prepaid) {
      const base = readings.find((r) => r.balanceMinor !== null);
      if (base) {
        const since = payments.filter((tx) => dayKey(tx.occurredAt, h.timezone) > base.readingOn).reduce((sum, tx) => sum + tx.amountMinor, 0);
        const dailyCost = cost && p1 ? divRoundHalfUp(cost.totalMinor, BigInt(p1.days)) : null;
        const elapsed = Math.max(0, daysBetween(base.readingOn, todayOf(h)));
        const balance = BigInt(base.balanceMinor! + since) - (dailyCost ?? 0n) * BigInt(elapsed);
        prepaidBalanceMinor = Number(balance);
        prepaidDaysLeft = dailyCost && dailyCost > 0n ? Number(balance > 0n ? balance / dailyCost : 0n) : null;
      }
    }
    let anomalyPercent: number | null = null;
    if (p1 && p0 && p0.consumption > 0n) {
      // Per-day use, compared exactly: (c1 / d1) / (c0 / d0) − 1.
      const ratio = (p1.consumption * BigInt(p0.days) * 100n) / (p0.consumption * BigInt(p1.days));
      if (ratio >= 140n) anomalyPercent = Number(ratio - 100n);
    }
    return {
      lastReading: last ?? null,
      previousReading: previous ?? null,
      consumption: p1 ? milliToNumber(p1.consumption) : null,
      days: p1 ? p1.days : null,
      dailyAverage: p1 ? milliToNumber(divRoundHalfUp(p1.consumption, BigInt(p1.days))) : null,
      expectedCostMinor: cost ? Number(cost.totalMinor) : null,
      paidThisMonthMinor: paidThisMonth,
      sharedPaidThisMonthMinor: deps.sharedPaid?.(h.id, row.id, thisMonth) ?? 0,
      lastPaidAt,
      prepaidBalanceMinor,
      prepaidDaysLeft,
      anomalyPercent,
    };
  }

  const withStatus = (h: S['HouseholdDetail'], row: ServiceRow): S['UtilityService'] => ({ ...row, status: statusOf(h, row) });

  // ── Validation ───────────────────────────────────────────────────────────

  // Reasons as in rozgor-api/internal/meter/tariff.go: field "tariff", too_many / out_of_range /
  // open_end (only the last tier, and it must, is open) / not_ascending.
  function checkTariff(value: unknown): Response | S['TariffTier'][] {
    if (!Array.isArray(value)) return invalid('tariff');
    if (value.length > 6) return invalid('tariff', 'too_many');
    const tiers: S['TariffTier'][] = [];
    let previous = 0;
    for (let i = 0; i < value.length; i++) {
      const tier = value[i] as Body;
      const last = i === value.length - 1;
      if (!isInt(tier.priceMinor) || tier.priceMinor < 0) return invalid('tariff', 'out_of_range');
      if (last ? tier.upTo !== null : tier.upTo === null || tier.upTo === undefined) return invalid('tariff', 'open_end');
      if (!last && (typeof tier.upTo !== 'number' || tier.upTo <= 0)) return invalid('tariff', 'out_of_range');
      if (!last && (tier.upTo as number) <= previous) return invalid('tariff', 'not_ascending');
      if (!last) previous = tier.upTo as number;
      tiers.push({ upTo: last ? null : (tier.upTo as number), priceMinor: tier.priceMinor });
    }
    return tiers;
  }

  function defaultCategory(hid: number, kind: string): number | null {
    const keys = TELECOM.has(kind) ? ['telecom', 'internet'] : ['utilities'];
    for (const key of keys) {
      const c = deps.categories(hid).find((x) => x.systemKey === key && x.kind === 'expense');
      if (c) return c.id;
    }
    return null;
  }

  function checkService(h: S['HouseholdDetail'], body: Body, original: ServiceRow | null): Response | Partial<ServiceRow> {
    const st = stateOf(h.id);
    const out: Partial<ServiceRow> = {};
    if (body.propertyId !== undefined || !original) {
      const property = st.properties.find((p) => p.id === body.propertyId);
      if (!property) return notFound();
      if (property.archived && property.id !== original?.propertyId) return error(422, 'archived', 'Obyekt arxivlangan', { fields: { propertyId: 'archived' } });
      out.propertyId = property.id;
    }
    if (!original) {
      if (!isStr(body.kind) || !(KINDS as readonly string[]).includes(body.kind)) return invalid('kind');
      out.kind = body.kind as ServiceRow['kind'];
    } else if (body.kind !== undefined && body.kind !== original.kind) {
      if (!isStr(body.kind) || !(KINDS as readonly string[]).includes(body.kind)) return invalid('kind');
      out.kind = body.kind as ServiceRow['kind'];
    }
    const kind = (out.kind ?? original?.kind)!;
    if (body.name !== undefined || !original) {
      const name = body.name === undefined ? NAME_OF[kind] : isStr(body.name) ? body.name.trim() : '';
      if (!name) return invalid('name', 'required');
      if (name.length > 60) return invalid('name', 'too_long');
      out.name = name;
    }
    for (const [field, max] of [['provider', 80], ['accountNumber', 40]] as const) {
      if (body[field] !== undefined) {
        if (!isStr(body[field])) return invalid(field);
        if (body[field].length > max) return invalid(field, 'too_long');
        out[field] = body[field].trim();
      } else if (!original) out[field] = '';
    }
    if (body.unit !== undefined || !original) {
      const unit = body.unit === undefined ? UNIT_OF[kind] : body.unit;
      if (!isStr(unit) || !UNITS.includes(unit)) return invalid('unit');
      if (original && unit !== original.unit && (st.readings.get(original.id)?.length ?? 0) > 0) return invalid('unit', 'has_readings');
      out.unit = unit as ServiceRow['unit'];
      out.hasMeter = unit !== 'none';
    }
    const metered = (out.unit ?? original?.unit) !== 'none';
    if (body.prepaid !== undefined) {
      if (typeof body.prepaid !== 'boolean') return invalid('prepaid');
      out.prepaid = body.prepaid && metered;
    } else if (!original) out.prepaid = false;
    if (body.tariff !== undefined) {
      const tiers = checkTariff(body.tariff);
      if (tiers instanceof Response) return tiers;
      out.tariff = tiers;
    } else if (!original) out.tariff = [];
    if (body.categoryId !== undefined && body.categoryId !== null) {
      const c = deps.categories(h.id).find((x) => x.id === body.categoryId);
      if (!c) return notFound();
      if (c.kind !== 'expense') return invalid('categoryId', 'kind_mismatch');
      if (c.archived && c.id !== original?.categoryId) return error(422, 'archived', 'Toifa arxivlangan', { fields: { categoryId: 'archived' } });
      out.categoryId = c.id;
    } else if (body.categoryId === null || !original) out.categoryId = defaultCategory(h.id, kind);
    if (body.billingDay !== undefined) {
      if (!isDay(body.billingDay)) return invalid('billingDay', 'out_of_range');
      out.billingDay = body.billingDay as number | null;
    } else if (!original) out.billingDay = null;
    if (body.readingDay !== undefined) {
      if (!isDay(body.readingDay)) return invalid('readingDay', 'out_of_range');
      if (!metered && body.readingDay !== null) return invalid('readingDay', 'not_allowed');
      out.readingDay = metered ? (body.readingDay as number | null) : null;
    } else if (!original) out.readingDay = null;
    if (!metered) out.readingDay = null;
    return out;
  }

  function checkReading(h: S['HouseholdDetail'], service: ServiceRow, body: Body, original: ReadingRow | null): Response | Omit<ReadingRow, 'id' | 'hasPhoto' | 'createdBy' | 'createdAt'> {
    const st = stateOf(h.id);
    const today = todayOf(h);
    const readingOn = body.readingOn === undefined ? (original?.readingOn ?? today) : body.readingOn;
    if (!isDate(readingOn)) return invalid('readingOn');
    if (readingOn > today) return invalid('readingOn', 'in_future');
    const value = body.value === undefined ? original?.value : body.value;
    if (typeof value !== 'number' || !Number.isFinite(value) || value < 0) return invalid('value');
    const reset = body.reset === undefined ? (original?.reset ?? false) : body.reset;
    if (typeof reset !== 'boolean') return invalid('reset');
    const balanceMinor = body.balanceMinor === undefined ? (original?.balanceMinor ?? null) : body.balanceMinor;
    if (balanceMinor !== null && !isInt(balanceMinor)) return invalid('balanceMinor');
    const note = body.note === undefined ? (original?.note ?? '') : body.note;
    if (!isStr(note) || note.length > 300) return invalid('note');
    const others = (st.readings.get(service.id) ?? []).filter((r) => r.id !== original?.id);
    if (others.some((r) => r.readingOn === readingOn)) return error(409, 'conflict', 'Bu kunga koʻrsatkich bor');
    const before = others.filter((r) => r.readingOn < readingOn).sort((a, b) => (a.readingOn < b.readingOn ? 1 : -1))[0];
    const after = others.filter((r) => r.readingOn > readingOn).sort((a, b) => (a.readingOn < b.readingOn ? -1 : 1))[0];
    const milli = toMilli(value)!;
    if (!reset && before && milli < toMilli(before.value)!) return invalid('value', 'out_of_range');
    if (after && !after.reset && milli > toMilli(after.value)!) return invalid('value', 'out_of_range');
    return { readingOn, value: milliToNumber(milli), reset, balanceMinor, note: note.trim() };
  }

  function checkRule(h: S['HouseholdDetail'], body: Body, original: S['RecurringRule'] | null): Response | Partial<S['RecurringRule']> {
    const st = stateOf(h.id);
    const out: Partial<S['RecurringRule']> = {};
    if (body.title !== undefined || !original) {
      const title = isStr(body.title) ? body.title.trim() : '';
      if (!title) return invalid('title', 'required');
      if (title.length > 80) return invalid('title', 'too_long');
      out.title = title;
    }
    if (original && body.kind !== undefined && body.kind !== original.kind) return invalid('kind', 'not_allowed');
    if (body.kind !== undefined || !original) {
      if (body.kind !== 'expense' && body.kind !== 'income') return invalid('kind');
      out.kind = body.kind;
    }
    const kind = (out.kind ?? original?.kind)!;
    if (body.amountMinor !== undefined) {
      if (body.amountMinor !== null && (!isInt(body.amountMinor) || body.amountMinor < 1)) return invalid('amountMinor');
      if (body.amountMinor !== null && body.amountMinor > 9e15) return invalid('amountMinor', 'out_of_range');
      out.amountMinor = body.amountMinor;
    } else if (!original) out.amountMinor = null;
    if (body.accountId !== undefined || !original) {
      const accountId = body.accountId ?? null;
      if (accountId !== null) {
        const a = deps.accounts(h.id).find((x) => x.id === accountId);
        if (!a) return notFound();
        if (a.archived && a.id !== original?.accountId) return error(422, 'archived', 'Hisob arxivlangan', { fields: { accountId: 'archived' } });
        out.currency = a.currency;
      } else out.currency = original?.currency ?? h.baseCurrency;
      out.accountId = accountId as number | null;
    }
    if (body.categoryId !== undefined || !original || out.kind !== undefined) {
      const c = deps.categories(h.id).find((x) => x.id === (body.categoryId ?? original?.categoryId));
      if (!c) return notFound();
      if (c.kind !== kind) return invalid('categoryId', 'kind_mismatch');
      out.categoryId = c.id;
    }
    if (body.memberId !== undefined || !original) {
      const memberId = body.memberId ?? h.myMemberId;
      if (!h.members.some((m) => m.id === memberId)) return invalid('memberId');
      out.memberId = memberId as number;
    }
    const frequency = (body.frequency ?? original?.frequency) as S['RecurringRule']['frequency'];
    if (frequency !== 'weekly' && frequency !== 'monthly' && frequency !== 'yearly') return invalid('frequency');
    const scheduleTouched = !original || ['frequency', 'weekday', 'dayOfMonth', 'month'].some((k) => body[k] !== undefined);
    if (scheduleTouched) {
      const weekday = body.weekday ?? original?.weekday ?? null;
      const dayOfMonth = body.dayOfMonth ?? original?.dayOfMonth ?? null;
      const month = body.month ?? original?.month ?? null;
      const range = (field: string, v: unknown, hi: number) => (v === null ? invalid(field, 'required') : !isInt(v) || v < 1 || v > hi ? invalid(field, 'out_of_range') : null);
      const bad = (frequency === 'weekly' && range('weekday', weekday, 7)) || (frequency !== 'weekly' && range('dayOfMonth', dayOfMonth, 28)) || (frequency === 'yearly' && range('month', month, 12));
      if (bad) return bad;
      Object.assign(out, {
        frequency,
        weekday: frequency === 'weekly' ? weekday : null,
        dayOfMonth: frequency === 'weekly' ? null : dayOfMonth,
        month: frequency === 'yearly' ? month : null,
      });
    }
    if (body.nextDueOn !== undefined) {
      if (!isDate(body.nextDueOn)) return invalid('nextDueOn', 'out_of_range');
      const r = { ...original, ...out } as S['RecurringRule'];
      const fits = firstDueOn({ frequency, weekday: r.weekday ?? 1, dayOfMonth: r.dayOfMonth ?? 1, month: r.month ?? 1 }, body.nextDueOn) === body.nextDueOn;
      if (!fits) return invalid('nextDueOn', 'not_on_schedule');
      out.nextDueOn = body.nextDueOn;
    } else if (!original) {
      const s = out as S['RecurringRule'];
      out.nextDueOn = firstDueOn({ frequency, weekday: s.weekday ?? 1, dayOfMonth: s.dayOfMonth ?? 1, month: s.month ?? 1 }, shiftDay(todayOf(h), 1));
    }
    if (body.remindDaysBefore !== undefined) {
      if (!isInt(body.remindDaysBefore) || body.remindDaysBefore < 0 || body.remindDaysBefore > 7) return invalid('remindDaysBefore', 'out_of_range');
      out.remindDaysBefore = body.remindDaysBefore;
    } else if (!original) out.remindDaysBefore = 1;
    if (body.utilityServiceId !== undefined) {
      const service = body.utilityServiceId === null ? undefined : st.services.find((s) => s.id === body.utilityServiceId);
      if (body.utilityServiceId !== null && !service) return notFound();
      if (service && service.id !== original?.utilityServiceId && serviceArchived(st, service)) return error(422, 'archived', 'Xizmat arxivlangan', { fields: { utilityServiceId: 'archived' } });
      if (body.utilityServiceId !== null && kind !== 'expense') return invalid('utilityServiceId', 'not_allowed');
      out.utilityServiceId = body.utilityServiceId as number | null;
    } else if (!original) out.utilityServiceId = null;
    for (const flag of ['paused', 'archived'] as const) {
      if (body[flag] !== undefined) {
        if (typeof body[flag] !== 'boolean') return invalid(flag);
        out[flag] = body[flag];
      }
    }
    return out;
  }

  // ── Routes ───────────────────────────────────────────────────────────────

  function routes(h: S['HouseholdDetail'], rest: string, method: string, body: Body, url: URL): Response | null {
    const st = stateOf(h.id);
    const manage = can(h.myRole, 'utilities.manage');
    const write = can(h.myRole, 'tx.write');
    const includeArchived = url.searchParams.get('includeArchived') === 'true';
    let m: RegExpExecArray | null;

    if (rest === '/properties' && method === 'GET') return json(200, { items: st.properties.filter((p) => includeArchived || !p.archived) });
    if (rest === '/properties' && method === 'POST') {
      if (!manage) return forbidden();
      if (st.properties.length >= LIMITS.properties) return limitReached('properties');
      const name = isStr(body.name) ? body.name.trim() : '';
      if (!name || name.length > 60) return invalid('name');
      const kind = body.kind ?? 'house';
      if (!isStr(kind) || !PROPERTY_KINDS.includes(kind)) return invalid('kind');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      const property: S['Property'] = { id: deps.id(), name, kind: kind as S['Property']['kind'], note: isStr(body.note) ? body.note : '', archived: false };
      st.properties.push(property);
      return json(201, property);
    }
    if ((m = /^\/properties\/(\d+)$/.exec(rest)) && method === 'PATCH') {
      const property = st.properties.find((p) => p.id === Number(m![1]));
      if (!property) return notFound();
      if (!manage) return forbidden();
      if (body.name !== undefined && (!isStr(body.name) || !body.name.trim() || body.name.length > 60)) return invalid('name');
      if (body.kind !== undefined && (!isStr(body.kind) || !PROPERTY_KINDS.includes(body.kind))) return invalid('kind');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      if (body.archived !== undefined && typeof body.archived !== 'boolean') return invalid('archived');
      if (isStr(body.name)) property.name = body.name.trim();
      if (isStr(body.kind)) property.kind = body.kind as S['Property']['kind'];
      if (isStr(body.note)) property.note = body.note;
      if (typeof body.archived === 'boolean') property.archived = body.archived;
      return json(200, property);
    }

    const visible = (s: ServiceRow) => includeArchived || (!s.archived && !st.properties.find((p) => p.id === s.propertyId)?.archived);
    if (rest === '/utility-services' && method === 'GET') return json(200, { items: st.services.filter(visible).map((s) => withStatus(h, s)) });
    if (rest === '/utility-services' && method === 'POST') {
      if (!manage) return forbidden();
      if (st.services.length >= LIMITS.services) return limitReached('services');
      const checked = checkService(h, body, null);
      if (checked instanceof Response) return checked;
      const row = { ...checked, id: deps.id(), currency: h.baseCurrency, archived: false } as ServiceRow;
      st.services.push(row);
      return json(201, withStatus(h, row));
    }
    if ((m = /^\/utility-services\/(\d+)(\/.*)?$/.exec(rest))) {
      const service = st.services.find((s) => s.id === Number(m![1]));
      if (!service) return notFound();
      const sub = m[2] ?? '';
      if (sub === '' && method === 'GET') return json(200, withStatus(h, service));
      if (sub === '' && method === 'PATCH') {
        if (!manage) return forbidden();
        const checked = checkService(h, body, service);
        if (checked instanceof Response) return checked;
        if (body.archived !== undefined && typeof body.archived !== 'boolean') return invalid('archived');
        Object.assign(service, checked);
        if (typeof body.archived === 'boolean') service.archived = body.archived;
        return json(200, withStatus(h, service));
      }
      if (sub === '/readings' && method === 'GET') {
        const limit = url.searchParams.has('limit') ? Number(url.searchParams.get('limit')) : 24;
        if (!Number.isInteger(limit) || limit < 1 || limit > 120) return invalid('limit');
        return json(200, { items: sortedReadings(st, service.id).slice(0, limit) });
      }
      if (sub === '/readings' && method === 'POST') {
        if (!write) return forbidden();
        if (!service.hasMeter) return invalid('value', 'no_meter');
        const checked = checkReading(h, service, body, null);
        if (checked instanceof Response) return checked;
        if (serviceArchived(st, service)) return error(422, 'archived', 'Xizmat arxivlangan', { fields: { serviceId: 'archived' } });
        const reading: ReadingRow = { ...checked, id: deps.id(), hasPhoto: false, createdBy: h.myMemberId, createdAt: deps.clock().toISOString() };
        st.readings.set(service.id, [...(st.readings.get(service.id) ?? []), reading]);
        return json(201, reading);
      }
      if ((m = /^\/readings\/(\d+)(\/send-photo)?$/.exec(sub))) {
        const list = st.readings.get(service.id) ?? [];
        const reading = list.find((r) => r.id === Number(m![1]));
        if (!reading) return notFound();
        if (m[2] && method === 'POST') return reading.hasPhoto ? json(202, undefined) : notFound();
        if (!write) return forbidden();
        if (method === 'DELETE') {
          st.readings.set(service.id, list.filter((r) => r.id !== reading.id));
          return json(204, undefined);
        }
        if (method === 'PATCH') {
          const checked = checkReading(h, service, body, reading);
          if (checked instanceof Response) return checked;
          Object.assign(reading, checked);
          return json(200, reading);
        }
      }
    }

    const ruleOrder = (a: S['RecurringRule'], b: S['RecurringRule']) => (a.nextDueOn < b.nextDueOn ? -1 : a.nextDueOn > b.nextDueOn ? 1 : a.id - b.id);
    if (rest === '/recurring' && method === 'GET') return json(200, { items: st.rules.filter((r) => includeArchived || !r.archived).sort(ruleOrder) });
    if (rest === '/recurring' && method === 'POST') {
      if (!manage) return forbidden();
      if (st.rules.length >= LIMITS.rules) return limitReached('rules');
      const checked = checkRule(h, body, null);
      if (checked instanceof Response) return checked;
      const rule = { ...checked, id: deps.id(), paused: false, archived: false, lastPaidAt: null } as S['RecurringRule'];
      st.rules.push(rule);
      return json(201, rule);
    }
    if ((m = /^\/recurring\/(\d+)(\/skip)?$/.exec(rest))) {
      const rule = st.rules.find((r) => r.id === Number(m![1]));
      if (!rule) return notFound();
      if (m[2] && method === 'POST') {
        if (!write) return forbidden();
        // dueOn: the date the client was looking at; a rule already moved past it stays as it is.
        if (body.dueOn !== undefined && !isDate(body.dueOn)) return invalid('dueOn');
        if (body.dueOn === undefined || body.dueOn === rule.nextDueOn) rule.nextDueOn = nextDueAfter(rule);
        return json(200, rule);
      }
      if (!m[2] && method === 'PATCH') {
        if (!manage) return forbidden();
        const checked = checkRule(h, body, rule);
        if (checked instanceof Response) return checked;
        Object.assign(rule, checked);
        return json(200, rule);
      }
    }
    return null;
  }

  // ── Transaction links ────────────────────────────────────────────────────

  /**
   * createTransaction: validates `utilityServiceId` / `recurringRuleId`. Returns an error, an already
   * recorded transaction for this rule's due date (answered with 200), or what to apply after insert.
   */
  function beforeCreate(h: S['HouseholdDetail'], body: Body): Response | { existing: S['Transaction'] } | { link: Pick<S['Transaction'], 'utilityServiceId' | 'utilityPeriod' | 'recurringRuleId'>; rule: S['RecurringRule'] | null; due: string | null } {
    const st = stateOf(h.id);
    let utilityServiceId: number | null = null;
    let rule: S['RecurringRule'] | null = null;
    let due: string | null = null;
    if (body.recurringRuleId !== undefined) {
      rule = st.rules.find((r) => r.id === body.recurringRuleId) ?? null;
      if (!rule) return notFound();
      if (body.type !== rule.kind) return invalid('recurringRuleId', 'kind_mismatch');
      if (rule.archived) return error(422, 'archived', 'Qoida arxivlangan', { fields: { recurringRuleId: 'archived' } });
      if (body.recurringDueOn !== undefined && !isDate(body.recurringDueOn)) return invalid('recurringDueOn');
      // The due date the client named (else the current one): paid already, that payment (200);
      // moved on without a payment (skipped, edited), 409.
      due = isStr(body.recurringDueOn) ? body.recurringDueOn : rule.nextDueOn;
      const paid = st.paidDues.get(rule.id)?.get(due);
      const existing = paid !== undefined ? deps.txs(h.id).find((tx) => tx.id === paid) : undefined;
      if (existing) return { existing };
      if (due !== rule.nextDueOn) return error(409, 'conflict', 'Muddat oʻzgargan');
      const ruleServiceId = rule.utilityServiceId;
      const ruleService = ruleServiceId !== null ? st.services.find((s) => s.id === ruleServiceId) : undefined;
      if (ruleService && body.type === 'expense' && !serviceArchived(st, ruleService)) utilityServiceId = ruleService.id;
    }
    if (body.utilityServiceId !== undefined) {
      if (body.type !== 'expense') return invalid('utilityServiceId', 'not_allowed');
      const service = st.services.find((s) => s.id === body.utilityServiceId);
      if (!service) return notFound();
      if (serviceArchived(st, service)) return error(422, 'archived', 'Xizmat arxivlangan', { fields: { utilityServiceId: 'archived' } });
      utilityServiceId = service.id;
    }
    let utilityPeriod: string | null = null;
    if (body.utilityPeriod !== undefined) {
      if (!isPeriod(body.utilityPeriod)) return invalid('utilityPeriod');
      if (utilityServiceId === null) return invalid('utilityPeriod', 'not_allowed');
      utilityPeriod = body.utilityPeriod;
    } else if (utilityServiceId !== null) {
      utilityPeriod = periodOf(isStr(body.occurredAt) ? body.occurredAt : deps.clock(), h.timezone);
    }
    return { link: { utilityServiceId, utilityPeriod, recurringRuleId: rule?.id ?? null }, rule, due };
  }

  /** After the insert: the rule's due date is paid and moves on. */
  function afterCreate(h: S['HouseholdDetail'], rule: S['RecurringRule'] | null, tx: S['Transaction'], due: string | null = null) {
    if (!rule) return;
    const st = stateOf(h.id);
    let dues = st.paidDues.get(rule.id);
    if (!dues) st.paidDues.set(rule.id, (dues = new Map<string, number>()));
    dues.set(due ?? rule.nextDueOn, tx.id);
    rule.nextDueOn = nextDueAfter(rule);
    rule.lastPaidAt = tx.createdAt;
  }

  /** updateTransaction's `utilityServiceId` (null unlinks). */
  function patchLink(h: S['HouseholdDetail'], tx: S['Transaction'], body: Body): Response | null {
    if (body.utilityServiceId === undefined && body.utilityPeriod === undefined) return null;
    let serviceId = tx.utilityServiceId;
    if (body.utilityServiceId !== undefined) {
      if (tx.type !== 'expense') return invalid('utilityServiceId', 'not_allowed');
      if (body.utilityServiceId !== null) {
        const st = stateOf(h.id);
        const service = st.services.find((s) => s.id === body.utilityServiceId);
        if (!service) return notFound();
        if (serviceArchived(st, service) && service.id !== tx.utilityServiceId) return error(422, 'archived', 'Xizmat arxivlangan', { fields: { utilityServiceId: 'archived' } });
      }
      serviceId = body.utilityServiceId as number | null;
    }
    let period = serviceId === null ? null : (tx.utilityPeriod ?? periodOf(tx.occurredAt, h.timezone));
    if (body.utilityPeriod !== undefined) {
      if (!isPeriod(body.utilityPeriod)) return invalid('utilityPeriod');
      if (serviceId === null) return invalid('utilityPeriod', 'not_allowed');
      period = body.utilityPeriod;
    }
    tx.utilityServiceId = serviceId;
    tx.utilityPeriod = period;
    return null;
  }

  function matchesFilters(tx: S['Transaction'], q: URLSearchParams): boolean {
    if (q.has('utilityServiceId') && tx.utilityServiceId !== Number(q.get('utilityServiceId'))) return false;
    if (q.has('recurringRuleId') && tx.recurringRuleId !== Number(q.get('recurringRuleId'))) return false;
    return true;
  }

  // ── Seed ─────────────────────────────────────────────────────────────────

  interface SeedContext {
    household: S['HouseholdDetail'];
    me: S['Member'];
    jasur: S['Member'];
    humo: S['Account'];
    uzcard: S['Account'];
    cash: S['Account'];
    category: (systemKey: string) => number;
    /** An expense linked to a service, `daysAgo` local days ago at 10:00. */
    pay: (serviceId: number, daysAgo: number, soum: number, account: S['Account'], member: S['Member'], note?: string) => void;
    /** «Yaqin toʻlovlar» (dev mock): one more rule, a weekly one two due dates behind. */
    upcoming?: boolean;
  }

  function seed(ctx: SeedContext) {
    const h = ctx.household;
    const st = stateOf(h.id);
    const today = todayOf(h);
    const dom = Number(today.slice(8, 10));
    const day = (delta: number) => shiftDay(today, delta);
    const property = (name: string, kind: S['Property']['kind'], note = '') => {
      const p: S['Property'] = { id: deps.id(), name, kind, note, archived: false };
      st.properties.push(p);
      return p;
    };
    const service = (p: S['Property'], row: Partial<ServiceRow> & Pick<ServiceRow, 'kind'>) => {
      const s: ServiceRow = {
        id: deps.id(),
        propertyId: p.id,
        name: NAME_OF[row.kind],
        provider: '',
        accountNumber: '',
        unit: UNIT_OF[row.kind],
        hasMeter: UNIT_OF[row.kind] !== 'none',
        prepaid: false,
        tariff: [],
        currency: h.baseCurrency,
        categoryId: ctx.category(TELECOM.has(row.kind) ? 'internet' : 'utilities'),
        billingDay: null,
        readingDay: null,
        archived: false,
        ...row,
      };
      st.services.push(s);
      return s;
    };
    const reading = (s: ServiceRow, readingOn: string, value: number, extra: Partial<ReadingRow> = {}) => {
      const r: ReadingRow = { id: deps.id(), readingOn, value, reset: false, balanceMinor: null, hasPhoto: false, note: '', createdBy: ctx.me.id, createdAt: `${readingOn}T07:00:00Z`, ...extra };
      st.readings.set(s.id, [...(st.readings.get(s.id) ?? []), r]);
      return r;
    };
    const clampDay = (d: number) => Math.min(28, Math.max(1, d));

    const home = property('Uyimiz', 'apartment', 'Chilonzor, 9-kvartal');
    const parents = property('Ota-onamning uyi', 'house', 'Yangiyoʻl');

    // Electricity: a year of monthly readings on the 25th, tiered, paid this month.
    const power = service(home, {
      kind: 'electricity',
      provider: 'Hududiy elektr tarmoqlari',
      accountNumber: '01-234-5678',
      tariff: [
        { upTo: 200, priceMinor: 60_000 },
        { upTo: null, priceMinor: 100_000 },
      ],
      billingDay: 10,
      readingDay: 25,
    });
    const monthly = [180, 205, 230, 260, 240, 190, 170, 160, 175, 210, 255, 236.5, 280];
    let value = 14_520.25;
    for (let k = 12, i = 0; k >= 0; k--, i++) {
      const on = dayInMonth(today, 25, -k);
      if (on > today) continue;
      value = Math.round((value + monthly[i]!) * 1000) / 1000;
      reading(power, on, value, k === 1 ? { hasPhoto: true, note: 'rasm botdan' } : {});
    }
    ctx.pay(power.id, Math.min(dom - 1, 3), 172_000, ctx.uzcard, ctx.jasur, 'elektr energiya');
    for (let k = 1; k <= 5; k++) ctx.pay(power.id, daysBetween(dayInMonth(today, 10, -k), today), 150_000 + k * 9_000, ctx.uzcard, ctx.jasur, 'elektr energiya');

    // Gas: prepaid smart meter, about two days of balance left.
    const gas = service(home, {
      kind: 'gas',
      provider: 'Hududgaztaʼminot',
      accountNumber: '7700123',
      prepaid: true,
      tariff: [
        { upTo: 300, priceMinor: 150_000 },
        { upTo: null, priceMinor: 300_000 },
      ],
    });
    reading(gas, day(-40), 5_000);
    reading(gas, day(-20), 5_040);
    reading(gas, day(-6), 5_068, { balanceMinor: 2_400_000 });

    // Cold water: per-day use doubled in the last period.
    const water = service(home, { kind: 'cold_water', provider: 'Suvsoz', accountNumber: 'SV-55120', tariff: [{ upTo: null, priceMinor: 250_000 }], billingDay: 15, readingDay: 20 });
    reading(water, day(-65), 100);
    reading(water, day(-35), 106);
    reading(water, day(-5), 118.4);

    // Internet: unpaid past its billing day.
    service(home, { kind: 'internet', name: 'Internet', provider: 'Uzonline', accountNumber: 'UZ-889012', billingDay: clampDay(dom - 3) });
    // Building fee: due in a couple of days.
    service(home, { kind: 'maintenance', name: 'Shirkat toʻlovi', provider: '«Chilonzor-9» XUJMSH', billingDay: clampDay(dom + 2) });

    // Parents' electricity: prepaid, plenty of balance, but this month's reading is missing.
    const parentsPower = service(parents, { kind: 'electricity', provider: 'Hududiy elektr tarmoqlari', accountNumber: '01-998-1122', prepaid: true, tariff: [{ upTo: 200, priceMinor: 60_000 }, { upTo: null, priceMinor: 100_000 }], readingDay: 1 });
    reading(parentsPower, day(-70), 3_200);
    reading(parentsPower, day(-40), 3_380, { balanceMinor: 30_000_000 });
    // Waste collection: paid this month.
    const waste = service(parents, { kind: 'waste', provider: 'Toza hudud', billingDay: 5 });
    ctx.pay(waste.id, Math.min(dom - 1, 1), 12_500, ctx.humo, ctx.me, 'chiqindi');

    // Recurring rules.
    const rule = (r: Partial<S['RecurringRule']> & Pick<S['RecurringRule'], 'title' | 'kind' | 'categoryId' | 'frequency' | 'nextDueOn'>) => {
      const row: S['RecurringRule'] = {
        id: deps.id(),
        amountMinor: null,
        currency: h.baseCurrency,
        accountId: null,
        memberId: ctx.me.id,
        weekday: null,
        dayOfMonth: null,
        month: null,
        remindDaysBefore: 1,
        utilityServiceId: null,
        paused: false,
        archived: false,
        lastPaidAt: null,
        ...r,
      };
      st.rules.push(row);
      return row;
    };
    const soonDay = clampDay(dom + 2);
    rule({ title: 'Bogʻcha', kind: 'expense', amountMinor: 80_000_000, accountId: ctx.humo.id, categoryId: ctx.category('kids'), frequency: 'monthly', dayOfMonth: soonDay, nextDueOn: firstDueOn({ frequency: 'monthly', weekday: 1, dayOfMonth: soonDay, month: 1 }, today), remindDaysBefore: 2 });
    const overdueOn = day(-3);
    rule({ title: 'Mobil aloqa', kind: 'expense', amountMinor: 5_000_000, accountId: ctx.humo.id, categoryId: ctx.category('internet'), frequency: 'monthly', dayOfMonth: clampDay(Number(overdueOn.slice(8, 10))), nextDueOn: overdueOn });
    rule({ title: 'Maosh', kind: 'income', accountId: ctx.uzcard.id, categoryId: ctx.category('salary'), memberId: ctx.jasur.id, frequency: 'monthly', dayOfMonth: 5, nextDueOn: firstDueOn({ frequency: 'monthly', weekday: 1, dayOfMonth: 5, month: 1 }, today), remindDaysBefore: 0 });
    rule({ title: 'Kontrakt (universitet)', kind: 'expense', amountMinor: 1_200_000_000, accountId: ctx.uzcard.id, categoryId: ctx.category('education'), memberId: ctx.jasur.id, frequency: 'yearly', dayOfMonth: 1, month: 9, nextDueOn: firstDueOn({ frequency: 'yearly', weekday: 1, dayOfMonth: 1, month: 9 }, today), remindDaysBefore: 7 });
    rule({ title: 'Sport zal', kind: 'expense', amountMinor: 30_000_000, accountId: ctx.cash.id, categoryId: ctx.category('fun'), frequency: 'weekly', weekday: 6, nextDueOn: day(4), paused: true });
    if (ctx.upcoming) {
      // Nine days behind: two weekly due dates have passed unpaid (one overdue row, `count: 2`).
      const behind = day(-9);
      rule({ title: 'Uy yordamchisi', kind: 'expense', amountMinor: 40_000_000, accountId: ctx.cash.id, categoryId: ctx.category('home'), frequency: 'weekly', weekday: isoWeekday(behind), nextDueOn: behind });
    }
  }

  /** For the shared utilities mock: one service with its status, its property's name, whether it counts as archived. */
  function serviceInfo(h: S['HouseholdDetail'], serviceId: number) {
    const st = stateOf(h.id);
    const row = st.services.find((s) => s.id === serviceId);
    if (!row) return null;
    return { service: withStatus(h, row), propertyName: st.properties.find((p) => p.id === row.propertyId)?.name ?? '', archived: serviceArchived(st, row) };
  }
  /** The household's active services with a billing day (the seed shares one). */
  const billedServices = (hid: number) => stateOf(hid).services.filter((s) => !serviceArchived(stateOf(hid), s) && s.billingDay !== null).map((s) => ({ id: s.id, kind: s.kind }));

  /**
   * For the month-end forecast (mockPlanning): every rule with its latest linked payment in its
   * currency (by the due date it paid; a positive amount, else none), and every service as the
   * forecast reads it for `period`.
   */
  function forecastSources(h: S['HouseholdDetail'], period: string): { rules: ForecastRule[]; services: ForecastService[] } {
    const st = stateOf(h.id);
    const txs = deps.txs(h.id);
    const lastPayment = (rule: S['RecurringRule']) => {
      const dues = [...(st.paidDues.get(rule.id) ?? new Map<string, number>())].sort(([a], [b]) => (a < b ? 1 : a > b ? -1 : 0));
      for (const [, txId] of dues) {
        const tx = txs.find((t) => t.id === txId && t.recurringRuleId === rule.id && t.currency === rule.currency);
        if (tx) return tx.amountMinor > 0 ? tx.amountMinor : null;
      }
      return null;
    };
    return {
      rules: st.rules.map((r) => ({ ...r, lastPaymentMinor: lastPayment(r) })),
      services: st.services.map((s) => ({
        id: s.id,
        name: s.name,
        currency: s.currency,
        billingDay: s.billingDay,
        active: !serviceArchived(st, s),
        sharedPaid: (deps.sharedPaid?.(h.id, s.id, period) ?? 0) > 0,
      })),
    };
  }

  /**
   * For «Yaqin toʻlovlar» (mockUpcoming.ts): every service with its property, which of the bill months
   * `months` (YYYY-MM) are still open — the billing reminder's rule, as in the forecast: nothing linked
   * for that bill month, no confirmed payment by another household of a circle — and what its latest
   * bill month cost (the linked expenses in its currency; null: none).
   */
  function upcomingServices(h: S['HouseholdDetail'], months: readonly string[]): UpcomingService[] {
    const st = stateOf(h.id);
    const txs = deps.txs(h.id);
    return st.services.map((s) => {
      const linked = txs.filter((tx) => tx.utilityServiceId === s.id && tx.utilityPeriod !== null);
      const own = linked.filter((tx) => tx.type === 'expense' && tx.currency === s.currency);
      const lastBill = own.reduce<string | null>((max, tx) => (max === null || tx.utilityPeriod! > max ? tx.utilityPeriod : max), null);
      return {
        id: s.id,
        name: s.name,
        propertyName: st.properties.find((p) => p.id === s.propertyId)?.name ?? '',
        currency: s.currency,
        billingDay: s.billingDay,
        active: !serviceArchived(st, s),
        openMonths: new Set(months.filter((m) => !linked.some((tx) => tx.utilityPeriod === m) && (deps.sharedPaid?.(h.id, s.id, m) ?? 0) === 0)),
        lastBillMinor: lastBill === null ? null : Number(own.filter((tx) => tx.utilityPeriod === lastBill).reduce((sum, tx) => sum + BigInt(tx.amountMinor), 0n)),
      };
    });
  }

  /** A copy of the household's state and a function that puts it back (an all-or-nothing batch). */
  function snapshot(hid: number): () => void {
    const saved = structuredClone(stateOf(hid));
    return () => void states.set(hid, saved);
  }

  return { routes, beforeCreate, afterCreate, patchLink, matchesFilters, seed, serviceInfo, billedServices, forecastSources, upcomingServices, snapshot };
}
