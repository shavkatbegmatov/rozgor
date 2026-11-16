/**
 * Xonadonlararo kommunal part of the in-memory API fake (see mock.ts): a household shares one of its
 * utility services with a circle, another household of the circle pays a month of it, the service's
 * household confirms or rejects. Loaded only with mock.ts, so it never reaches a production bundle.
 *
 * Rules followed (contract "Xonadonlararo kommunal"): sharing settings — owner and adult of the
 * service's household (403 otherwise), the household must be in the circle (404), archived service
 * or circle → 422 archived; the circle's list shows only active shares of active households, with
 * the contract's fields (the last four characters of the account number, never readings); paying —
 * for a household one acts for (403), not the service's own (422 same_household), an account of
 * that household in the service's currency (404 / 422 currency_mismatch), the current or the
 * previous month (422 out_of_range), at most 5 pending per household and service (409
 * limit_reached), `clientId` repeats → 200; the payment is an expense in the payer's ledger
 * (category «Ota-onaga yordam», opened on the first payment) and nothing in the service's
 * household's; deciding — the service's household only (403), once (409), on the `updatedAt` shown
 * (409). A confirmed payment counts in the service's status (`sharedPaidThisMonthMinor`).
 *
 * Seed: the parents' household (foreign: a label and an id) shares «Gaz» (unpaid) and «Elektr»
 * (paid this month by «Akamlar», confirmed); our «Internet» is shared and «Akamlar» paid it — waiting
 * for our confirmation.
 */
import { can } from '../features/households/permissions';
import { dayKey } from '../lib/dates';
import type { components } from './schema';

type S = components['schemas'];
type Body = Record<string, unknown>;

/** What the circles mock tells about a circle the user sees (null otherwise). */
export interface CircleView {
  id: number;
  name: string;
  archived: boolean;
  households: { householdId: number; label: string; active: boolean }[];
}

export interface SharedUtilitiesMockDeps {
  id: () => number;
  clock: () => Date;
  households: () => S['HouseholdDetail'][];
  userName: () => string;
  circle: (id: number) => CircleView | null;
  /** The circles household `hid` is an active member of (whether or not the user sees them). */
  circlesOf: (hid: number) => CircleView[];
  /** Owner or adult of that household: acts for it in a circle. */
  canAct: (hid: number) => boolean;
  /** A service of one of the user's households, with its property's name and whether it counts as archived. */
  service: (hid: number, serviceId: number) => { service: S['UtilityService']; propertyName: string; archived: boolean } | null;
  accounts: (hid: number) => S['Account'][];
  categories: (hid: number) => S['Category'][];
  record: (hid: number, tx: { type: 'expense'; accountId: number; categoryId: number; amountMinor: number; currency: string; occurredOn: string; note: string }) => number;
}

/** A foreign household's service as the circle shows it (the mock has no ledger for it). */
type Snapshot = Pick<S['SharedUtility'], 'kind' | 'name' | 'propertyName' | 'accountLast4' | 'currency' | 'billingDay' | 'expectedCostMinor'> & { ownPaid: boolean };

interface ShareRow {
  id: number;
  circleId: number;
  householdId: number;
  serviceId: number;
  active: boolean;
  snapshot: Snapshot | null;
}
type PaymentRow = Omit<S['SharedUtilityPayment'], 'payerLabel' | 'canConfirm' | 'isMine' | 'transactionId'> & {
  serviceId: number;
  txId: number | null;
  clientId: string | null;
};

const MAX_PENDING = 5;
const MAX_AMOUNT = 10_000_000_000_000;

function json(status: number, body: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), { status, headers: body === undefined ? {} : { 'Content-Type': 'application/json' } });
}
function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}
const invalid = (field: string, reason = 'invalid') => error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields: { [field]: reason } });
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');
const notFound = () => error(404, 'not_found', 'Topilmadi');
const archived = (field: string) => error(422, 'archived', 'Arxivlangan', { fields: { [field]: 'archived' } });
const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);
const isStr = (v: unknown): v is string => typeof v === 'string';
const isDate = (v: unknown): v is string => isStr(v) && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(v));
const isPeriod = (v: unknown): v is string => isStr(v) && /^\d{4}-(0[1-9]|1[0-2])$/.test(v);

/** The month before a YYYY-MM period. */
export function previousPeriod(period: string): string {
  const y = Number(period.slice(0, 4));
  const m = Number(period.slice(5, 7));
  return m === 1 ? `${y - 1}-12` : `${y}-${String(m - 1).padStart(2, '0')}`;
}

/** The last four characters of an account number (spaces and dashes left out). */
export function last4(number: string): string | null {
  const n = number.replace(/[\s-]/g, '');
  return n ? n.slice(-4) : null;
}

export function createSharedUtilitiesMock(deps: SharedUtilitiesMockDeps) {
  const shares: ShareRow[] = [];
  const payments: PaymentRow[] = [];
  const nowIso = () => deps.clock().toISOString();
  const myHousehold = (hid: number) => deps.households().find((h) => h.id === hid);
  const zoneOf = (hid: number) => myHousehold(hid)?.timezone ?? 'Asia/Tashkent';
  const periodNow = (hid: number) => dayKey(deps.clock(), zoneOf(hid)).slice(0, 7);
  const labelOf = (c: CircleView, hid: number) => c.households.find((h) => h.householdId === hid)?.label ?? '';
  const activeIn = (c: CircleView, hid: number) => c.households.some((h) => h.active && h.householdId === hid);

  function toPayment(p: PaymentRow, c: CircleView): S['SharedUtilityPayment'] {
    const { serviceId: _s, txId, clientId: _c, ...rest } = p;
    const mine = deps.canAct(p.payerHouseholdId);
    return {
      ...rest,
      payerLabel: labelOf(c, p.payerHouseholdId),
      isMine: mine,
      transactionId: mine ? txId : null,
      canConfirm: p.confirmStatus === 'pending' && deps.canAct(p.serviceHouseholdId) && !c.archived && activeIn(c, p.serviceHouseholdId),
    };
  }

  /** The shown fields of a share, or null when it is hidden (archived service). */
  function detailsOf(s: ShareRow): Omit<S['SharedUtility'], 'id' | 'householdId' | 'householdLabel' | 'isMine' | 'payments'> | null {
    const period = periodNow(s.householdId);
    const confirmed = payments.some((p) => p.serviceId === s.serviceId && p.serviceHouseholdId === s.householdId && p.period === period && p.confirmStatus === 'confirmed');
    if (s.snapshot) {
      const { ownPaid, ...rest } = s.snapshot;
      return { ...rest, period, periodPaid: ownPaid || confirmed };
    }
    const info = deps.service(s.householdId, s.serviceId);
    if (!info || info.archived) return null;
    const svc = info.service;
    return {
      kind: svc.kind,
      name: svc.name,
      propertyName: info.propertyName,
      accountLast4: last4(svc.accountNumber),
      currency: svc.currency,
      billingDay: svc.billingDay,
      period,
      expectedCostMinor: svc.status.expectedCostMinor,
      periodPaid: svc.status.paidThisMonthMinor > 0 || confirmed,
    };
  }

  /** Confirmed circle payments of a service's bill for `period` (the service's status). */
  function sharedPaid(hid: number, serviceId: number, period: string): number {
    return payments
      .filter((p) => p.serviceHouseholdId === hid && p.serviceId === serviceId && p.period === period && p.confirmStatus === 'confirmed')
      .reduce((sum, p) => sum + p.amountMinor, 0);
  }

  // ── /households/{hid}/utility-services/{id}/circle-shares… ───────────────

  function serviceShare(c: CircleView, hid: number, serviceId: number): S['ServiceCircleShare'] {
    const s = shares.find((x) => x.circleId === c.id && x.serviceId === serviceId && x.householdId === hid);
    const since = previousPeriod(previousPeriod(periodNow(hid)));
    const list = payments
      .filter((p) => p.circleId === c.id && p.serviceId === serviceId && p.serviceHouseholdId === hid && (p.confirmStatus === 'pending' || p.period >= since))
      .sort((a, b) => (a.period === b.period ? b.id - a.id : a.period < b.period ? 1 : -1))
      .slice(0, 20);
    return {
      circleId: c.id,
      circleName: c.name,
      circleArchived: c.archived,
      label: labelOf(c, hid),
      shared: !!s?.active,
      shareId: s?.id ?? null,
      payments: list.map((p) => toPayment(p, c)),
    };
  }

  function householdRoutes(h: S['HouseholdDetail'], rest: string, method: string): Response | null {
    const m = /^\/utility-services\/(\d+)\/circle-shares(?:\/(\d+))?$/.exec(rest);
    if (!m) return null;
    if (!can(h.myRole, 'utilities.manage')) return forbidden();
    const serviceId = Number(m[1]);
    const info = deps.service(h.id, serviceId);
    if (!info) return notFound();
    if (!m[2]) {
      if (method !== 'GET') return null;
      return json(200, { items: deps.circlesOf(h.id).map((c) => serviceShare(c, h.id, serviceId)) });
    }
    const c = deps.circle(Number(m[2]));
    if (!c || !activeIn(c, h.id)) return notFound();
    if (method === 'PUT') {
      if (info.archived) return archived('serviceId');
      if (c.archived) return archived('circleId');
      const s = shares.find((x) => x.circleId === c.id && x.serviceId === serviceId && x.householdId === h.id);
      if (s) s.active = true;
      else shares.push({ id: deps.id(), circleId: c.id, householdId: h.id, serviceId, active: true, snapshot: null });
      return json(200, serviceShare(c, h.id, serviceId));
    }
    if (method === 'DELETE') {
      const s = shares.find((x) => x.circleId === c.id && x.serviceId === serviceId && x.householdId === h.id);
      if (s) s.active = false;
      return json(204, undefined);
    }
    return null;
  }

  // ── /circles/{id}/shared-utilities…, /circles/{id}/utility-payments/{id}/confirm ──

  function parentsHelp(hid: number): number | null {
    const cats = deps.categories(hid);
    const found = cats.find((c) => c.systemKey === 'parents_help');
    if (found) return found.archived ? (cats.find((c) => c.systemKey === 'utilities' && !c.archived)?.id ?? null) : found.id;
    const created: S['Category'] = { id: deps.id(), kind: 'expense', parentId: null, name: 'Ota-onaga yordam', icon: 'charity', systemKey: 'parents_help', sortOrder: 135, archived: false };
    cats.push(created);
    return created.id;
  }

  function circleRoutes(path: string, method: string, body: Body): Response | null {
    const m = /^\/api\/v1\/circles\/(\d+)\/(shared-utilities(?:\/(\d+)\/payments)?|utility-payments\/(\d+)\/confirm)$/.exec(path);
    if (!m) return null;
    const c = deps.circle(Number(m[1]));
    if (!c) return notFound();
    const visibleShares = () => shares.filter((s) => s.circleId === c.id && s.active && activeIn(c, s.householdId));

    if (m[2] === 'shared-utilities' && method === 'GET') {
      const items: S['SharedUtility'][] = [];
      for (const s of visibleShares()) {
        const d = detailsOf(s);
        if (!d) continue;
        const shown = payments
          .filter((p) => p.circleId === c.id && p.serviceId === s.serviceId && p.serviceHouseholdId === s.householdId && (p.period === d.period || p.period === previousPeriod(d.period)))
          .sort((a, b) => (a.period === b.period ? b.id - a.id : a.period < b.period ? 1 : -1))
          .slice(0, 20);
        items.push({ id: s.id, householdId: s.householdId, householdLabel: labelOf(c, s.householdId), isMine: deps.canAct(s.householdId), ...d, payments: shown.map((p) => toPayment(p, c)) });
      }
      return json(200, { items });
    }

    if (m[3] && method === 'POST') {
      const share = visibleShares().find((s) => s.id === Number(m[3]));
      const d = share ? detailsOf(share) : null;
      if (!share || !d) return notFound();
      const from = body.fromHouseholdId;
      if (!isInt(from)) return invalid('fromHouseholdId', 'required');
      if (!activeIn(c, from)) return notFound();
      if (!deps.canAct(from)) return forbidden();
      if (from === share.householdId) return invalid('fromHouseholdId', 'same_household');
      if (isStr(body.clientId)) {
        const earlier = payments.find((p) => p.clientId === body.clientId && p.payerHouseholdId === from);
        if (earlier) return earlier.amountMinor === body.amountMinor ? json(200, toPayment(earlier, c)) : error(409, 'conflict', 'Shu kalit bilan boshqa toʻlov');
      }
      if (c.archived) return archived('circleId');
      if (!isInt(body.amountMinor) || body.amountMinor < 1 || body.amountMinor > MAX_AMOUNT) return invalid('amountMinor', 'out_of_range');
      if (!isInt(body.accountId)) return invalid('accountId', 'required');
      let period = d.period;
      if (body.period !== undefined) {
        if (!isPeriod(body.period)) return invalid('period');
        if (body.period !== d.period && body.period !== previousPeriod(d.period)) return invalid('period', 'out_of_range');
        period = body.period;
      }
      const today = dayKey(deps.clock(), zoneOf(from));
      if (body.paidOn !== undefined && (!isDate(body.paidOn) || body.paidOn > today)) return invalid('paidOn', body.paidOn !== undefined && isDate(body.paidOn) ? 'in_future' : 'invalid');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note', 'too_long');
      const pending = payments.filter((p) => p.payerHouseholdId === from && p.serviceId === share.serviceId && p.confirmStatus === 'pending').length;
      if (pending >= MAX_PENDING) return error(409, 'limit_reached', 'Chegara', { limit: 'utility_payments_pending', max: MAX_PENDING });
      const account = deps.accounts(from).find((a) => a.id === body.accountId);
      if (!account) return notFound();
      if (account.archived) return archived('accountId');
      if (account.currency !== d.currency) return error(422, 'currency_mismatch', 'Valyuta boshqa');
      let categoryId: number | null;
      if (body.categoryId !== undefined) {
        const cat = deps.categories(from).find((x) => x.id === body.categoryId);
        if (!cat) return notFound();
        if (cat.kind !== 'expense') return invalid('categoryId', 'kind_mismatch');
        if (cat.archived) return archived('categoryId');
        categoryId = cat.id;
      } else categoryId = parentsHelp(from);
      if (categoryId === null) return invalid('categoryId', 'required');
      const note = isStr(body.note) ? body.note.trim() : '';
      const paidOn = isStr(body.paidOn) ? body.paidOn : today;
      const txId = deps.record(from, {
        type: 'expense',
        accountId: account.id,
        categoryId,
        amountMinor: body.amountMinor,
        currency: d.currency,
        occurredOn: paidOn,
        note: `${d.name} · ${labelOf(c, share.householdId)}${note ? `: ${note}` : ''}`,
      });
      const row: PaymentRow = {
        id: deps.id(),
        shareId: share.id,
        circleId: c.id,
        serviceHouseholdId: share.householdId,
        serviceId: share.serviceId,
        payerHouseholdId: from,
        period,
        paidOn,
        amountMinor: body.amountMinor,
        currency: d.currency,
        note,
        confirmStatus: 'pending',
        createdByName: deps.userName(),
        createdAt: nowIso(),
        updatedAt: nowIso(),
        txId,
        clientId: isStr(body.clientId) ? body.clientId : null,
      };
      payments.push(row);
      return json(201, toPayment(row, c));
    }

    if (m[4] && method === 'POST') {
      const p = payments.find((x) => x.circleId === c.id && x.id === Number(m[4]));
      if (!p) return notFound();
      if (!activeIn(c, p.serviceHouseholdId)) return notFound();
      if (!deps.canAct(p.serviceHouseholdId)) return forbidden();
      if (c.archived) return archived('circleId');
      if (typeof body.accept !== 'boolean') return invalid('accept', 'required');
      if (p.confirmStatus !== 'pending') return error(409, 'conflict', 'Allaqachon hal qilingan');
      if (body.updatedAt !== undefined && body.updatedAt !== p.updatedAt) return error(409, 'conflict', 'Toʻlov oʻzgargan');
      p.confirmStatus = body.accept ? 'confirmed' : 'rejected';
      p.updatedAt = nowIso();
      return json(200, toPayment(p, c));
    }
    return null;
  }

  // ── Seed ─────────────────────────────────────────────────────────────────

  function seed(ctx: { circleId: number; ours: number; parentsId: number; brother: number; ourService: number | null; daysAgo: (n: number) => string }) {
    const period = periodNow(ctx.ours);
    const payment = (p: Pick<PaymentRow, 'shareId' | 'serviceHouseholdId' | 'serviceId' | 'payerHouseholdId' | 'amountMinor' | 'confirmStatus' | 'createdByName' | 'note'>) =>
      payments.push({ id: deps.id(), circleId: ctx.circleId, period, paidOn: ctx.daysAgo(1), currency: 'UZS', createdAt: nowIso(), updatedAt: nowIso(), txId: null, clientId: null, ...p });
    if (!myHousehold(ctx.parentsId)) {
      const share = (snapshot: Snapshot) => {
        const row: ShareRow = { id: deps.id(), circleId: ctx.circleId, householdId: ctx.parentsId, serviceId: deps.id(), active: true, snapshot };
        shares.push(row);
        return row;
      };
      share({ kind: 'gas', name: 'Gaz', propertyName: 'Ota-onamning hovlisi', accountLast4: '4521', currency: 'UZS', billingDay: 10, expectedCostMinor: 18_500_000, ownPaid: false });
      const power = share({ kind: 'electricity', name: 'Elektr', propertyName: 'Ota-onamning hovlisi', accountLast4: '0087', currency: 'UZS', billingDay: 5, expectedCostMinor: null, ownPaid: false });
      payment({ shareId: power.id, serviceHouseholdId: ctx.parentsId, serviceId: power.serviceId, payerHouseholdId: ctx.brother, amountMinor: 9_000_000, confirmStatus: 'confirmed', createdByName: 'Botir', note: '' });
    }
    if (ctx.ourService !== null) {
      const row: ShareRow = { id: deps.id(), circleId: ctx.circleId, householdId: ctx.ours, serviceId: ctx.ourService, active: true, snapshot: null };
      shares.push(row);
      payment({ shareId: row.id, serviceHouseholdId: ctx.ours, serviceId: ctx.ourService, payerHouseholdId: ctx.brother, amountMinor: 12_000_000, confirmStatus: 'pending', createdByName: 'Botir', note: 'kartadan' });
    }
  }

  return { householdRoutes, circleRoutes, sharedPaid, seed };
}
