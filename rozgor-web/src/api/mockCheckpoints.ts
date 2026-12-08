/**
 * Account checkpoints for the mock server (contract: listAccountCheckpoints, createAccountCheckpoint,
 * getAccountCheckpoint, updateAccountCheckpoint, deleteAccountCheckpoint, reconcileAccountCheckpoint,
 * unreconcileAccountCheckpoint; `Transaction.reconciled`, `Account.reconciledUntil`).
 *
 * The numbers are derived on every read, as the server's single statement derives them: a time t
 * belongs to the interval of checkpoint (number of checkpoints at or before t) + 1 — its covering
 * checkpoint is the one with the smallest `at > t`; a transaction is placed by its current time, a
 * deleted one (or one that no longer touches the account) by its marked time. A mark whose transaction
 * is gone is the server's tombstone (`transaction_id` NULL).
 *
 * A mark is `ok` iff the transaction's effect on the account equals the marked one and its covering
 * checkpoint is the one that placed the mark; same effect under another checkpoint (or none) is
 * `moved` — also with no edit of the row, when a checkpoint is added inside a reconciled interval.
 */
import { can } from '../features/households/permissions';
import type { components } from './schema';

type S = components['schemas'];
type Body = Record<string, unknown>;

export interface CheckpointRow {
  id: number;
  accountId: number;
  at: string;
  balanceMinor: number;
  note: string;
  createdBy: number;
  createdAt: string;
  reconciledAt: string | null;
  reconciledBy: number | null;
}

/** A reconciliation mark: the account's effect of a transaction and its time, as confirmed. */
export interface MarkRow {
  checkpointId: number;
  accountId: number;
  transactionId: number;
  amountMinor: number;
  occurredAt: string;
}

export interface CheckpointStore {
  checkpoints: CheckpointRow[];
  marks: MarkRow[];
}

export interface CheckpointMockDeps {
  id: () => number;
  /** Most transactions a reconciliation marks (the contract's 20 000; a test may lower it). */
  reconcileLimit?: number;
  clock: () => Date;
  store: (hid: number) => CheckpointStore;
  txs: (hid: number) => S['Transaction'][];
  accounts: (hid: number) => S['Account'][];
  /** What a transaction does to account balances: [accountId, signed amount]. */
  effects: (tx: S['Transaction']) => [number, number][];
}

/** The contract's limits. */
const MAX_PER_ACCOUNT = 500;
const MAX_DETAILS = 200;
const MAX_NOTE = 200;
const MAX_BALANCE = 9_000_000_000_000_000;
const MAX_FUTURE_MS = 24 * 3600_000;
export const RECONCILE_LIMIT = 20_000;

function json(status: number, body: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
  });
}
function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}
const invalid = (field: string, reason = 'invalid') => error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields: { [field]: reason } });
const notFound = () => error(404, 'not_found', 'Topilmadi');
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');
const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);

const ms = (iso: string) => Date.parse(iso);
/** Checkpoints at or before t (the server's width_bucket over the sorted instants). */
const bucket = (ats: readonly number[], t: number) => ats.filter((a) => a <= t).length;
/** The checkpoint covering t: the first one after it (points sorted by time). */
const covering = (points: readonly CheckpointRow[], t: number) => points.find((c) => ms(c.at) > t) ?? null;

type MarkState = 'ok' | 'changed' | 'moved' | 'deleted' | 'unmarked';

interface Placed {
  /** The interval's checkpoint number, from 1 (past the last checkpoint: count + 1). */
  n: number;
  state: MarkState;
  leg: { id: number; at: string; amount: number } | null;
  mark: MarkRow | null;
  /** The mark's transaction exists (it may no longer touch the account). */
  current: S['Transaction'] | null;
}

export function createCheckpointMock(deps: CheckpointMockDeps) {
  const nowIso = () => deps.clock().toISOString();

  /** The account's checkpoints in time order. */
  const pointsOf = (hid: number, accountId: number) =>
    deps
      .store(hid)
      .checkpoints.filter((c) => c.accountId === accountId)
      .sort((a, b) => ms(a.at) - ms(b.at));

  function legsOf(hid: number, accountId: number) {
    const legs = new Map<number, { id: number; at: string; amount: number }>();
    for (const tx of deps.txs(hid)) {
      const mine = deps.effects(tx).filter(([id]) => id === accountId);
      if (mine.length === 0) continue;
      legs.set(tx.id, { id: tx.id, at: tx.occurredAt, amount: mine.reduce((sum, [, amount]) => sum + amount, 0) });
    }
    return legs;
  }

  /** A mark's state, given the transaction's effect on the account now (null: it does not touch it). */
  function stateOf(points: readonly CheckpointRow[], mark: MarkRow, amount: number | null, at: string): MarkState {
    if (amount === null || amount !== mark.amountMinor) return 'changed';
    return covering(points, ms(at))?.id === mark.checkpointId ? 'ok' : 'moved';
  }

  function place(hid: number, accountId: number, points: readonly CheckpointRow[]): Placed[] {
    const ats = points.map((c) => ms(c.at));
    const legs = legsOf(hid, accountId);
    const txs = new Map(deps.txs(hid).map((tx) => [tx.id, tx] as const));
    const out: Placed[] = [];
    const marked = new Set<number>();
    for (const mark of deps.store(hid).marks.filter((m) => m.accountId === accountId)) {
      const current = txs.get(mark.transactionId) ?? null;
      const leg = current ? (legs.get(current.id) ?? null) : null;
      if (current) marked.add(current.id);
      const state: MarkState = current ? stateOf(points, mark, leg?.amount ?? null, current.occurredAt) : 'deleted';
      out.push({ n: bucket(ats, ms(leg?.at ?? mark.occurredAt)) + 1, state, leg, mark, current });
    }
    for (const leg of legs.values()) {
      if (!marked.has(leg.id)) out.push({ n: bucket(ats, ms(leg.at)) + 1, state: 'unmarked', leg, mark: null, current: txs.get(leg.id) ?? null });
    }
    return out;
  }

  function list(hid: number, accountId: number): S['AccountCheckpoint'][] {
    const points = pointsOf(hid, accountId);
    const placed = place(hid, accountId, points);
    let ledger = 0;
    return points.map((c, i) => {
      const mine = placed.filter((p) => p.n === i + 1);
      const amounts = mine.filter((p) => p.leg).map((p) => p.leg!.amount);
      const inMinor = amounts.filter((a) => a > 0).reduce((s, a) => s + a, 0);
      const outMinor = amounts.filter((a) => a < 0).reduce((s, a) => s + a, 0);
      const count = (state: MarkState) => mine.filter((p) => p.state === state).length;
      const marks = { ok: count('ok'), changed: count('changed'), moved: count('moved'), deleted: count('deleted'), unmarked: count('unmarked') };
      const prev = points[i - 1];
      const ledgerDelta = inMinor + outMinor;
      const statedDelta = c.balanceMinor - (prev?.balanceMinor ?? 0);
      const diff = ledgerDelta - statedDelta;
      ledger += ledgerDelta;
      const status: S['AccountCheckpointStatus'] =
        c.reconciledAt === null
          ? diff === 0
            ? 'balanced'
            : 'open'
          : diff === 0 && marks.changed + marks.moved + marks.deleted + marks.unmarked === 0
            ? 'reconciled'
            : 'broken';
      return {
        ...c,
        ledgerBalanceMinor: ledger,
        diffMinor: ledger - c.balanceMinor,
        status,
        interval: {
          from: prev?.at ?? null,
          count: amounts.length,
          inMinor,
          outMinor,
          ledgerDeltaMinor: ledgerDelta,
          statedDeltaMinor: statedDelta,
          diffMinor: diff,
          marks,
        },
      };
    });
  }

  function detail(hid: number, accountId: number, id: number): S['AccountCheckpointDetail'] | null {
    const all = list(hid, accountId);
    const index = all.findIndex((c) => c.id === id);
    const point = all[index];
    if (!point) return null;
    const mine = place(hid, accountId, pointsOf(hid, accountId)).filter((p) => p.n === index + 1 && p.state !== 'ok');
    const time = (p: Placed) => ms(p.leg?.at ?? p.mark!.occurredAt);
    mine.sort((a, b) => time(a) - time(b) || (a.leg?.id ?? Infinity) - (b.leg?.id ?? Infinity));
    const changes = mine.filter((p) => p.state !== 'unmarked');
    const unmarked = mine.filter((p) => p.state === 'unmarked');
    return {
      ...point,
      changes: changes.slice(0, MAX_DETAILS).map((p) => ({
        state: p.state as 'changed' | 'moved' | 'deleted',
        transactionId: p.current?.id ?? null,
        confirmedAmountMinor: p.mark!.amountMinor,
        confirmedOccurredAt: p.mark!.occurredAt,
        currentAmountMinor: p.state === 'deleted' ? null : (p.leg?.amount ?? 0),
        currentOccurredAt: p.state === 'deleted' ? null : (p.leg?.at ?? p.current?.occurredAt ?? null),
      })),
      changesTruncated: changes.length > MAX_DETAILS,
      unmarkedTransactionIds: unmarked.slice(0, MAX_DETAILS).map((p) => p.leg!.id),
      unmarkedTruncated: unmarked.length > MAX_DETAILS,
    };
  }

  /** `Transaction.reconciled`: the transaction's marks with their state now, by account. */
  function marksOf(hid: number, tx: S['Transaction']): S['TransactionReconciledMark'][] {
    const mine = deps.store(hid).marks.filter((m) => m.transactionId === tx.id);
    if (mine.length === 0) return [];
    const effects = deps.effects(tx);
    return mine
      .sort((a, b) => a.accountId - b.accountId)
      .map((m) => {
        const mine = effects.filter(([id]) => id === m.accountId);
        const amount = mine.length === 0 ? null : mine.reduce((s, [, a]) => s + a, 0);
        const state = stateOf(pointsOf(hid, m.accountId), m, amount, tx.occurredAt) as 'ok' | 'changed' | 'moved';
        return { accountId: m.accountId, checkpointId: m.checkpointId, state, amountMinor: m.amountMinor, occurredAt: m.occurredAt };
      });
  }

  /** `Account.reconciledUntil`: the latest reconciled checkpoint of the account. */
  function reconciledUntil(hid: number, accountId: number): string | null {
    const reconciled = pointsOf(hid, accountId).filter((c) => c.reconciledAt !== null);
    return reconciled[reconciled.length - 1]?.at ?? null;
  }

  /** An instant as the API returns it, or null when it is not one. */
  function instant(v: unknown): string | null {
    if (typeof v !== 'string' || !/^\d{4}-\d{2}-\d{2}T/.test(v) || Number.isNaN(Date.parse(v))) return null;
    return new Date(v).toISOString();
  }
  /** `at`: within the years a date may have, at most a day ahead. */
  const atInRange = (at: string) => {
    const year = new Date(at).getUTCFullYear();
    return year >= 1900 && year <= 2200 && ms(at) <= deps.clock().getTime() + MAX_FUTURE_MS;
  };
  const noteReason = (v: unknown) => (typeof v !== 'string' ? 'invalid' : v.trim().length > MAX_NOTE ? 'too_long' : null);

  function routes(h: S['HouseholdDetail'], rest: string, method: string, body: Body): Response | null {
    const m = /^\/accounts\/(\d+)\/checkpoints(?:\/(\d+)(\/reconcile)?)?$/.exec(rest);
    if (!m) return null;
    const hid = h.id;
    const accountId = Number(m[1]);
    const id = m[2] === undefined ? null : Number(m[2]);
    const reconcile = m[3] !== undefined;
    const store = deps.store(hid);
    const account = () => deps.accounts(hid).find((a) => a.id === accountId);
    const row = () => store.checkpoints.find((c) => c.id === id && c.accountId === accountId);
    const answer = (status: number, cid: number) => json(status, list(hid, accountId).find((c) => c.id === cid));

    // Reading: as the statement (owner, adult, proxy, viewer); an archived account too.
    if (method === 'GET') {
      if (reconcile) return null;
      if (!can(h.myRole, 'ledger.read')) return forbidden();
      if (!account()) return notFound();
      if (id === null) return json(200, { items: list(hid, accountId) });
      const found = detail(hid, accountId, id);
      return found ? json(200, found) : notFound();
    }

    if (id === null && method === 'POST') {
      // The handler's own checks come before the role.
      if (body.at === undefined || body.at === null) return invalid('at', 'required');
      if (body.balanceMinor === undefined || body.balanceMinor === null) return invalid('balanceMinor', 'required');
      if (!can(h.myRole, 'ledger.manage')) return forbidden();
      const at = instant(body.at);
      if (!at) return invalid('at');
      if (!atInRange(at)) return invalid('at', 'out_of_range');
      if (!isInt(body.balanceMinor)) return invalid('balanceMinor');
      if (Math.abs(body.balanceMinor) > MAX_BALANCE) return invalid('balanceMinor', 'out_of_range');
      const note = body.note === undefined ? '' : body.note;
      const reason = noteReason(note);
      if (reason) return invalid('note', reason);
      const acc = account();
      if (!acc) return notFound();
      if (acc.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { accountId: 'archived' } });
      if (pointsOf(hid, accountId).length >= MAX_PER_ACCOUNT) return error(409, 'limit_reached', 'Chegara', { limit: 'account_checkpoints', max: MAX_PER_ACCOUNT });
      if (pointsOf(hid, accountId).some((c) => ms(c.at) === ms(at))) return error(409, 'checkpoint_exists', 'Bu hisobda shu paytga nazorat nuqtasi allaqachon qoʻyilgan');
      const created: CheckpointRow = {
        id: deps.id(),
        accountId,
        at,
        balanceMinor: body.balanceMinor,
        note: (note as string).trim(),
        createdBy: h.myMemberId,
        createdAt: nowIso(),
        reconciledAt: null,
        reconciledBy: null,
      };
      store.checkpoints.push(created);
      return answer(201, created.id);
    }
    if (id === null) return null;

    if (!reconcile && method === 'PATCH') {
      if (body.at === undefined && body.balanceMinor === undefined && body.note === undefined) return invalid('body', 'required');
      if (!can(h.myRole, 'ledger.manage')) return forbidden();
      let at: string | null = null;
      if (body.at !== undefined) {
        at = instant(body.at);
        if (!at) return invalid('at');
        if (!atInRange(at)) return invalid('at', 'out_of_range');
      }
      if (body.balanceMinor !== undefined) {
        if (!isInt(body.balanceMinor)) return invalid('balanceMinor');
        if (Math.abs(body.balanceMinor) > MAX_BALANCE) return invalid('balanceMinor', 'out_of_range');
      }
      if (body.note !== undefined) {
        const reason = noteReason(body.note);
        if (reason) return invalid('note', reason);
      }
      if (!account()) return notFound();
      const old = row();
      if (!old) return notFound();
      const nextAt = at ?? old.at;
      const nextBalance = body.balanceMinor ?? old.balanceMinor;
      if (ms(nextAt) !== ms(old.at) && pointsOf(hid, accountId).some((c) => c.id !== old.id && ms(c.at) === ms(nextAt))) {
        return error(409, 'checkpoint_exists', 'Bu hisobda shu paytga nazorat nuqtasi allaqachon qoʻyilgan');
      }
      // What was reconciled no longer stands: the reconciliation and its marks go.
      if ((ms(nextAt) !== ms(old.at) || nextBalance !== old.balanceMinor) && old.reconciledAt !== null) {
        store.marks = store.marks.filter((mk) => mk.checkpointId !== old.id);
        old.reconciledAt = null;
        old.reconciledBy = null;
      }
      old.at = nextAt;
      old.balanceMinor = nextBalance;
      if (typeof body.note === 'string') old.note = body.note.trim();
      return answer(200, old.id);
    }

    if (!reconcile && method === 'DELETE') {
      if (!can(h.myRole, 'ledger.manage')) return forbidden();
      if (!account()) return notFound();
      const old = row();
      if (!old) return notFound();
      store.checkpoints = store.checkpoints.filter((c) => c.id !== old.id);
      store.marks = store.marks.filter((mk) => mk.checkpointId !== old.id);
      return json(204, undefined);
    }

    if (reconcile && method === 'DELETE') {
      if (!can(h.myRole, 'ledger.manage')) return forbidden();
      if (!account()) return notFound();
      const old = row();
      if (!old) return notFound();
      if (old.reconciledAt !== null) {
        store.marks = store.marks.filter((mk) => mk.checkpointId !== old.id);
        old.reconciledAt = null;
        old.reconciledBy = null;
      }
      return answer(200, old.id);
    }

    if (reconcile && method === 'POST') {
      if (!can(h.myRole, 'ledger.manage')) return forbidden();
      if (!account()) return notFound();
      const old = row();
      if (!old) return notFound();
      const points = pointsOf(hid, accountId);
      const index = points.findIndex((c) => c.id === old.id);
      const prev = points[index - 1];
      const from = prev ? ms(prev.at) : -Infinity;
      const to = ms(old.at);
      const inside = (at: string) => ms(at) >= from && ms(at) < to;
      const legs = [...legsOf(hid, accountId).values()].filter((leg) => inside(leg.at));
      const limit = deps.reconcileLimit ?? RECONCILE_LIMIT;
      if (legs.length > limit) return error(409, 'limit_reached', 'Chegara', { limit: 'reconcile_transactions', max: limit });
      const delta = legs.reduce((s, leg) => s + leg.amount, 0);
      const stated = old.balanceMinor - (prev?.balanceMinor ?? 0);
      if (delta !== stated) {
        return error(409, 'balance_mismatch', 'Oraliq hisob-kitobi mos kelmadi: amallar yigʻindisi aytilgan qoldiqqa teng emas — yetishmagan amallarni kiritib, qayta urinib koʻring', {
          ledgerDeltaMinor: delta,
          statedDeltaMinor: stated,
          diffMinor: delta - stated,
        });
      }
      // The interval is stated anew: marks of deleted transactions, and of ones that no longer touch
      // the account, go (placed by their marked time); every transaction of the interval is marked,
      // a mark another checkpoint placed moves to this one.
      const alive = new Set(deps.txs(hid).filter((tx) => deps.effects(tx).some(([a]) => a === accountId)).map((tx) => tx.id));
      store.marks = store.marks.filter((mk) => mk.accountId !== accountId || !inside(mk.occurredAt) || alive.has(mk.transactionId));
      const legIds = new Set(legs.map((leg) => leg.id));
      store.marks = store.marks.filter((mk) => mk.accountId !== accountId || !legIds.has(mk.transactionId));
      for (const leg of legs) store.marks.push({ checkpointId: old.id, accountId, transactionId: leg.id, amountMinor: leg.amount, occurredAt: leg.at });
      old.reconciledAt = nowIso();
      old.reconciledBy = h.myMemberId;
      return answer(200, old.id);
    }
    return null;
  }

  return { routes, list, detail, marksOf, reconciledUntil };
}
