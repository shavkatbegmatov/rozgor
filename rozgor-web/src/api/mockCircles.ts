/**
 * Phase 5 part of the in-memory API fake (see mock.ts): family circles (households that share
 * events and funds), their invites, shared pots with entries, positions and suggested settlements,
 * and the household's gift ledger (toʻyona daftari). Loaded only with mock.ts, so it never reaches
 * a production bundle.
 *
 * Rules followed (contract "Oila doirasi"): only owners and adults of a member household see a
 * circle (anyone else gets 404) and act for that household only; the circle admin is the admin
 * household's owner; renaming a label — that household's owner or the admin; making admin and
 * removing another household — the admin; the last admin cannot step down or leave (409
 * last_owner); a household with a non-zero position in an open pot cannot leave (409 conflict);
 * 10 circles per household, 20 live invites, 100 open pots (409 limit_reached with the contract's
 * `details.limit` names); leaving is blocked with `details.reason` open_position / has_entries /
 * custodian / gap, or unconfirmed_transfers (a pending transfer to it in any pot); confirming checks the `updatedAt` the user saw (409) and refuses `record` with a
 * rejection (422); a pot whose household has left cannot be reopened (409). `GET /circles/overview`. Entries: written on
 * behalf of one's own household, both sides pot members, closed pot → 422 archived, `clientId`
 * repeats → 200 with the earlier entry, a transfer is `pending` until the receiving household
 * decides (409 once decided), a rejected transfer does not count, editing a transfer's amount or
 * receiver asks again, `record` also writes the amount into the acting household's ledger (expense;
 * on confirm — income). Positions: paid + sent − received − share, shares split by weight with the
 * leftover tiyins going to the bigger shares first (ties by household id), minimal settlements.
 *
 * Seed: a circle "Katta oila" of three households — ours (admin), "Akamlar" and "Ota-onam" (other
 * households: a label and an id, nothing else) — with an open wedding of unequal shares (a pending
 * transfer to us and a rejected one), a fund kept by "Akamlar" in which "Ota-onam" has share 0, and a
 * closed trip. `circle: 'two'` (or `?mock-circle=two`) makes "Ota-onam" a second household of the
 * signed-in user (role adult), so one person can act for two households in the same pot.
 * `circle: 'none'` seeds no circle. The gift ledger has gifts given and received with several
 * families in UZS and one in USD.
 *
 * Gaps (navbatli jamgʻarma, contract: listGaps … createGapPayment): a pot of kind `gap` with a
 * contribution, a period, a start date and a queue; round k goes to queue[k-1] and is due k−1
 * months (weeks) after startsOn; everyone but the recipient pays it. "Today" is Tashkent's date.
 * A round is `paid` when every payer's payment is confirmed, `current` is the nearest round due
 * today or later, `overdue` a past one not fully paid; `locked` — due today or earlier, or with a
 * payment. A household's payment of a round is its non-rejected one, else its latest rejected one;
 * paying again while one is there answers 200 with it. A payment names the recipient the payer
 * was shown (another one now: 409 `recipient_changed`). It is never an expense or an income: a
 * household may record it as a transfer between its own accounts — paying with `record`, from
 * the account picked to its gap account «Gap: <title>» (opened on first use, type `other`, shared),
 * confirming with `gapRecord`, the reverse; a gap account itself is refused (`gap_account`), an
 * archived gap account answers 422 `archived` on `record`/`gapRecord`. `ledgerAccounts` lists the
 * gap accounts of the households the user belongs to (the mock user is in all of them). A gap closes when finished or without payments (else 409
 * `unfinished`). Gaps are not in listPots and not in the
 * overview's positions (their transfers are a schedule, not a debt); a gap pot refuses the
 * generic entry and pot writes (409 `gap`); a household in an open gap's queue cannot leave
 * (409 `gap`, checked first). Seed: "Opa-singillar gapi", monthly
 * 1 000 000 soʻm, queue Ota-onam → Akamlar → us; round 1 (25 days ago) paid, round 2 (in a few
 * days, to Akamlar) with Ota-onam's payment pending and ours not yet made, round 3 ours to receive.
 */
import { can } from '../features/households/permissions';
import type { UpcomingGap } from './mockUpcoming';
import type { components } from './schema';

type S = components['schemas'];
type Body = Record<string, unknown>;

export interface CirclesMockDeps {
  id: () => number;
  clock: () => Date;
  households: () => S['HouseholdDetail'][];
  userName: () => string;
  accounts: (hid: number) => S['Account'][];
  categories: (hid: number) => S['Category'][];
  counterparties: (hid: number) => S['Counterparty'][];
  addCounterparty: (hid: number, c: Pick<S['Counterparty'], 'name' | 'kind' | 'phone'> & { note?: string }) => S['Counterparty'];
  /** Writes an expense or income into a household's ledger; returns the new transaction id. */
  record: (hid: number, tx: { type: 'expense' | 'income'; accountId: number; categoryId: number; amountMinor: number; currency: string; occurredOn: string; note: string }) => number;
  /** Opens a shared account of type `other` in a household (a gap account); returns its id. */
  openAccount: (hid: number, a: { name: string; currency: string }) => number;
  /** Writes a transfer between two accounts of a household; returns the new transaction id. */
  transfer: (hid: number, tx: { fromAccountId: number; toAccountId: number; amountMinor: number; currency: string; occurredOn: string; note: string }) => number;
  /** An account's balance from the household's ledger. */
  balance: (hid: number, accountId: number) => number;
}

interface CircleRow {
  id: number;
  name: string;
  archived: boolean;
  createdAt: string;
  /** `active: false` — left the circle, kept for the labels of the pots it took part in. */
  households: { householdId: number; label: string; isAdmin: boolean; active: boolean }[];
}
type PotRow = Omit<S['Pot'], 'totalExpenseMinor' | 'myNetMinor'> & { circleId: number; members: S['PotMember'][] };
type EntryRow = Omit<S['PotEntry'], 'canEdit' | 'canConfirm'> & { potId: number; clientId: string | null; gapRound?: number };
interface GapInfo {
  contributionMinor: number;
  period: S['Gap']['period'];
  remindDaysBefore: number;
  /** queue[k-1] receives round k. */
  queue: number[];
}
type InviteRow = S['CircleInvite'] & { circleId: number; revoked: boolean };
type GiftRow = S['Gift'] & { clientId?: string | null };

const LIMITS = { circles: 10, invites: 20, openPots: 100, gifts: 5000, amount: 10_000_000_000_000, potEntries: 2000, pendingTransfers: 20, potTotal: 90_000_000_000_000, giftAmount: 1_000_000_000_000 };

function json(status: number, body: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), { status, headers: body === undefined ? {} : { 'Content-Type': 'application/json' } });
}
function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}
const invalid = (field: string, reason = 'invalid') => error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields: { [field]: reason } });
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');
const notFound = () => error(404, 'not_found', 'Topilmadi');
const conflict = (message: string) => error(409, 'conflict', message);
const limitReached = (limit: string, max: number) => error(409, 'limit_reached', 'Chegara', { limit, max });
const isInt = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);
const isStr = (v: unknown): v is string => typeof v === 'string';
const isDate = (v: unknown): v is string => isStr(v) && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(v));
const isName = (v: unknown, max = 80): v is string => isStr(v) && v.trim().length > 0 && v.length <= max;
const isAmount = (v: unknown): v is number => isInt(v) && v >= 1 && v <= LIMITS.amount;
const outOfRange = (field: string) => invalid(field, 'out_of_range');
const archivedCircle = () => error(422, 'archived', 'Doira arxivlangan', { fields: { circleId: 'archived' } });
const closedPot = () => error(422, 'archived', 'Ish yopilgan', { fields: { potId: 'closed' } });

/** Shares of `total` by weight; leftover tiyins go one by one to bigger weights first (ties: smaller id). */
export function splitShares(total: bigint, members: readonly S['PotMember'][]): Map<number, bigint> {
  const sum = members.reduce((s, m) => s + BigInt(m.weight), 0n);
  const shares = new Map<number, bigint>();
  if (sum === 0n) {
    for (const m of members) shares.set(m.householdId, 0n);
    return shares;
  }
  let given = 0n;
  for (const m of members) {
    const share = (total * BigInt(m.weight)) / sum;
    shares.set(m.householdId, share);
    given += share;
  }
  const order = members.filter((m) => m.weight > 0).sort((a, b) => b.weight - a.weight || a.householdId - b.householdId);
  for (let i = 0; given < total; i = (i + 1) % order.length, given += 1n) {
    const m = order[i]!;
    shares.set(m.householdId, shares.get(m.householdId)! + 1n);
  }
  return shares;
}

/** Fewest transfers that bring every position to zero: biggest debtor pays biggest creditor. */
export function settle(balances: readonly Pick<S['PotBalance'], 'householdId' | 'netMinor'>[]): S['PotSettlement'][] {
  const debtors = balances.filter((b) => b.netMinor < 0).map((b) => ({ id: b.householdId, left: -b.netMinor })).sort((a, b) => b.left - a.left || a.id - b.id);
  const creditors = balances.filter((b) => b.netMinor > 0).map((b) => ({ id: b.householdId, left: b.netMinor })).sort((a, b) => b.left - a.left || a.id - b.id);
  const out: S['PotSettlement'][] = [];
  let i = 0;
  let j = 0;
  while (i < debtors.length && j < creditors.length) {
    const d = debtors[i]!;
    const c = creditors[j]!;
    const amount = Math.min(d.left, c.left);
    out.push({ fromHouseholdId: d.id, toHouseholdId: c.id, amountMinor: amount });
    d.left -= amount;
    c.left -= amount;
    if (d.left === 0) i++;
    if (c.left === 0) j++;
  }
  return out;
}

export function createCirclesMock(deps: CirclesMockDeps) {
  const circles: CircleRow[] = [];
  const pots: PotRow[] = [];
  const entries: EntryRow[] = [];
  const invites: InviteRow[] = [];
  const gifts = new Map<number, GiftRow[]>();
  const gapInfo = new Map<number, GapInfo>();
  /** A household's gap account: `${householdId}:${potId}` → account id (contract: GapRecord). */
  const gapAccounts = new Map<string, number>();
  const nowIso = () => deps.clock().toISOString();
  const today = () => new Date(deps.clock().getTime() + 5 * 3600_000).toISOString().slice(0, 10);

  // ── Who may act for which household ──────────────────────────────────────

  const myHousehold = (hid: number) => deps.households().find((h) => h.id === hid);
  /** Owner or adult of that household: may act for it in a circle. */
  const canAct = (hid: number | null) => {
    const h = hid === null ? undefined : myHousehold(hid);
    return !!h && (h.myRole === 'owner' || h.myRole === 'adult');
  };
  const isOwner = (hid: number) => myHousehold(hid)?.myRole === 'owner';
  const visible = (c: CircleRow) => c.households.some((h) => h.active && canAct(h.householdId));
  const inCircle = (c: CircleRow, hid: unknown) => c.households.some((h) => h.active && h.householdId === hid);
  const iAmAdmin = (c: CircleRow) => c.households.some((h) => h.isAdmin && isOwner(h.householdId));

  function toCircle(c: CircleRow): S['Circle'] {
    return {
      id: c.id,
      name: c.name,
      archived: c.archived,
      iAmAdmin: iAmAdmin(c),
      createdAt: c.createdAt,
      households: c.households.map((h) => ({ ...h, isMine: h.active && canAct(h.householdId) })),
    };
  }

  // ── Positions ────────────────────────────────────────────────────────────

  function balancesOf(pot: PotRow): S['PotBalance'][] {
    const counted = entries.filter((e) => e.potId === pot.id && e.confirmStatus !== 'rejected');
    const total = counted.filter((e) => e.kind === 'expense').reduce((s, e) => s + BigInt(e.amountMinor), 0n);
    const shares = splitShares(total, pot.members);
    return pot.members.map((m) => {
      const id = m.householdId;
      const sumOf = (pick: (e: EntryRow) => boolean) => counted.filter(pick).reduce((s, e) => s + e.amountMinor, 0);
      const paid = sumOf((e) => e.kind === 'expense' && e.fromHouseholdId === id);
      const sent = sumOf((e) => e.kind === 'transfer' && e.fromHouseholdId === id);
      const received = sumOf((e) => e.kind === 'transfer' && e.toHouseholdId === id);
      const share = Number(shares.get(id) ?? 0n);
      return { householdId: id, paidMinor: paid, shareMinor: share, sentMinor: sent, receivedMinor: received, netMinor: paid + sent - received - share };
    });
  }

  function toPot(pot: PotRow): S['Pot'] {
    const { circleId: _c, members, ...rest } = pot;
    const balances = balancesOf(pot);
    const mine = balances.filter((b) => canAct(b.householdId));
    const total = entries.filter((e) => e.potId === pot.id && e.kind === 'expense').reduce((s, e) => s + e.amountMinor, 0);
    void members;
    return { ...rest, totalExpenseMinor: total, myNetMinor: mine.length === 0 ? null : mine.reduce((s, b) => s + b.netMinor, 0) };
  }

  function toPotDetail(pot: PotRow): S['PotDetail'] {
    const balances = balancesOf(pot);
    return { ...toPot(pot), members: pot.members.map((m) => ({ ...m })), balances, settlements: settle(balances) };
  }

  function toEntry(e: EntryRow): S['PotEntry'] {
    const { potId: _p, clientId: _c, ...rest } = e;
    return { ...rest, canEdit: canAct(e.fromHouseholdId), canConfirm: e.confirmStatus === 'pending' && canAct(e.toHouseholdId) };
  }

  /** Why a household cannot leave yet (contract: leaveCircle's `details.reason`), or null. */
  function leaveBlocker(c: CircleRow, hid: number): 'open_position' | 'has_entries' | 'custodian' | 'gap' | 'unconfirmed_transfers' | null {
    const open = pots.filter((p) => p.circleId === c.id && !p.closed);
    // The gap first: "close the gap first" is what a gap participant must hear.
    if (open.some((p) => p.kind === 'gap' && gapInfo.get(p.id)?.queue.includes(hid))) return 'gap';
    if (open.some((p) => balancesOf(p).some((b) => b.householdId === hid && b.netMinor !== 0))) return 'open_position';
    if (open.some((p) => entries.some((e) => e.potId === p.id && (e.fromHouseholdId === hid || e.toHouseholdId === hid)))) return 'has_entries';
    if (open.some((p) => p.custodianHouseholdId === hid)) return 'custodian';
    // Last, over every pot (a closed one too): once gone, nobody could decide it.
    const inCircle = new Set(pots.filter((p) => p.circleId === c.id).map((p) => p.id));
    if (entries.some((e) => inCircle.has(e.potId) && e.toHouseholdId === hid && e.confirmStatus === 'pending')) return 'unconfirmed_transfers';
    return null;
  }

  // ── Gaps ─────────────────────────────────────────────────────────────────

  const shiftKey = (key: string, months: number, days: number) => {
    const [y, m, d] = key.split('-').map(Number) as [number, number, number];
    return new Date(Date.UTC(y, m - 1 + months, d + days)).toISOString().slice(0, 10);
  };
  const dueOf = (pot: PotRow, info: GapInfo, round: number) =>
    info.period === 'monthly' ? shiftKey(pot.startsOn, round - 1, 0) : shiftKey(pot.startsOn, 0, 7 * (round - 1));

  /** A household's payment of a round: its non-rejected one, else its latest rejected one. */
  function paymentOf(potId: number, round: number, hid: number): EntryRow | undefined {
    const theirs = entries.filter((e) => e.potId === potId && e.gapRound === round && e.fromHouseholdId === hid);
    return theirs.find((e) => e.confirmStatus !== 'rejected') ?? theirs.sort((a, b) => b.id - a.id)[0];
  }

  function toGapDetail(pot: PotRow): S['GapDetail'] {
    const info = gapInfo.get(pot.id)!;
    const circle = circles.find((c) => c.id === pot.circleId)!;
    const now = today();
    const n = info.queue.length;
    const writable = !pot.closed && !circle.archived;
    const dues = info.queue.map((_, i) => dueOf(pot, info, i + 1));
    const currentIndex = dues.findIndex((d) => d >= now);
    const currentRound = currentIndex < 0 ? null : currentIndex + 1;
    const rounds: S['GapRound'][] = info.queue.map((recipient, i) => {
      const round = i + 1;
      const payers = info.queue.filter((h) => h !== recipient);
      const payments: S['GapPayment'][] = payers.map((hid) => {
        const e = paymentOf(pot.id, round, hid);
        const status: S['GapPayment']['status'] = e ? e.confirmStatus : 'none';
        return {
          householdId: hid,
          status,
          entryId: e?.id ?? null,
          amountMinor: e?.amountMinor ?? null,
          occurredOn: e?.occurredOn ?? null,
          updatedAt: e?.updatedAt ?? null,
          canPay: writable && canAct(hid) && (status === 'none' || status === 'rejected'),
          canConfirm: status === 'pending' && !circle.archived && canAct(recipient),
        };
      });
      const confirmedCount = payments.filter((p) => p.status === 'confirmed').length;
      const pendingCount = payments.filter((p) => p.status === 'pending').length;
      const due = dues[i]!;
      const state: S['GapRound']['state'] = confirmedCount === payers.length ? 'paid' : round === currentRound ? 'current' : due < now ? 'overdue' : 'upcoming';
      return {
        round,
        recipientHouseholdId: recipient,
        dueOn: due,
        state,
        payers: payers.length,
        confirmedCount,
        pendingCount,
        expectedMinor: info.contributionMinor * payers.length,
        confirmedMinor: info.contributionMinor * confirmedCount,
        locked: due <= now || entries.some((e) => e.potId === pot.id && e.gapRound === round),
        payments,
      };
    });
    const paidRounds = rounds.filter((r) => r.state === 'paid').length;
    let current: S['GapRoundSummary'] | null = null;
    if (currentRound !== null) {
      const { locked: _l, payments: _p, ...summary } = rounds[currentRound - 1]!;
      current = summary;
    }
    return {
      id: pot.id,
      title: pot.title,
      currency: pot.currency,
      note: pot.note,
      contributionMinor: info.contributionMinor,
      period: info.period,
      startsOn: pot.startsOn,
      remindDaysBefore: info.remindDaysBefore,
      participants: n,
      potMinor: info.contributionMinor * (n - 1),
      currentRound,
      current,
      paidRounds,
      finished: paidRounds === n,
      closed: pot.closed,
      createdByHouseholdId: pot.createdByHouseholdId,
      createdAt: pot.createdAt,
      rounds,
      ledgerAccounts: ledgerAccountsOf(pot),
    };
  }

  function toGap(pot: PotRow): S['Gap'] {
    const { rounds: _r, ledgerAccounts: _l, ...gap } = toGapDetail(pot);
    return gap;
  }

  /** The gap accounts of the households whose ledger the user reads (a child reads none). */
  function ledgerAccountsOf(pot: PotRow): S['GapLedgerAccount'][] {
    return deps
      .households()
      .filter((h) => h.myRole !== 'child')
      .flatMap((h) => {
        const accountId = gapAccounts.get(`${h.id}:${pot.id}`);
        const account = accountId === undefined ? undefined : deps.accounts(h.id).find((a) => a.id === accountId);
        if (!account) return [];
        return [{ householdId: h.id, accountId: account.id, name: account.name, balanceMinor: deps.balance(h.id, account.id), archived: account.archived }];
      })
      .sort((a, b) => a.householdId - b.householdId);
  }

  /**
   * `record` (paying) or `gapRecord` (confirming) of a gap payment: an active account of the
   * household in the gap's currency, not a gap account; the household's gap account, once
   * opened, not archived. Returns the account picked, or null when nothing is to be recorded.
   */
  function checkGapRecord(pot: PotRow, hid: number, raw: unknown, field: 'record' | 'gapRecord'): number | Response | null {
    if (raw === undefined || raw === null) return null;
    if (typeof raw !== 'object' || Array.isArray(raw)) return error(400, 'bad_request', `Notoʻgʻri maydon: ${field}`);
    const r = raw as Body;
    if (Object.keys(r).some((k) => k !== 'accountId')) return error(400, 'bad_request', `Nomaʼlum maydon: ${field}`);
    if (!isInt(r.accountId)) return invalid(`${field}.accountId`, 'required');
    const account = deps.accounts(hid).find((a) => a.id === r.accountId);
    if (!account) return notFound();
    if ([...gapAccounts.values()].includes(account.id)) return invalid(`${field}.accountId`, 'gap_account');
    if (account.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { [`${field}.accountId`]: 'archived' } });
    if (account.currency !== pot.currency) return error(422, 'currency_mismatch', 'Valyuta boshqa');
    const gapAccount = gapAccounts.get(`${hid}:${pot.id}`);
    if (gapAccount !== undefined && deps.accounts(hid).find((a) => a.id === gapAccount)?.archived)
      return error(422, 'archived', 'Gap hisobi arxivlangan', { fields: { [field]: 'archived' } });
    return account.id;
  }

  /** Writes a gap payment into a household's ledger: paying (out) into its gap account, else out of it. */
  function recordGap(pot: PotRow, hid: number, accountId: number, out: boolean, e: Pick<EntryRow, 'amountMinor' | 'occurredOn' | 'note'>) {
    const key = `${hid}:${pot.id}`;
    let gapAccount = gapAccounts.get(key);
    if (gapAccount === undefined) {
      const room = 60 - 'Gap: '.length;
      const title = [...pot.title].length > room ? [...pot.title].slice(0, room).join('').trim() : pot.title;
      gapAccount = deps.openAccount(hid, { name: `Gap: ${title}`, currency: pot.currency });
      gapAccounts.set(key, gapAccount);
    }
    deps.transfer(hid, {
      fromAccountId: out ? accountId : gapAccount,
      toAccountId: out ? gapAccount : accountId,
      amountMinor: e.amountMinor,
      currency: pot.currency,
      occurredOn: e.occurredOn,
      note: e.note ? `${pot.title}: ${e.note}` : pot.title,
    });
  }

  const closedGap = () => error(422, 'archived', 'Gap yopilgan', { fields: { gapId: 'archived' } });
  /** remindDaysBefore: 0–14, a weekly gap 0–6 (contract: createGap). */
  const maxRemind = (period: S['Gap']['period']) => (period === 'weekly' ? 6 : 14);

  /** `queue`: 2–30 distinct households of the circle (404 for one outside it). */
  function checkQueue(c: CircleRow, raw: unknown): number[] | Response {
    if (!Array.isArray(raw) || raw.length < 2 || raw.length > 30) return outOfRange('queue');
    if (!raw.every(isInt)) return invalid('queue');
    if (new Set(raw).size !== raw.length) return invalid('queue', 'duplicate');
    if (!raw.every((h) => inCircle(c, h))) return notFound();
    return raw;
  }

  /** /circles/{id}/gaps…; null for any other path. */
  function gapRoutes(circle: CircleRow, sub: string, method: string, body: Body, url: URL): Response | null {
    if (sub === '/gaps' && method === 'GET') {
      const state = url.searchParams.get('state') ?? 'open';
      const list = pots.filter((p) => p.circleId === circle.id && p.kind === 'gap' && (state === 'all' || (state === 'closed') === p.closed));
      return json(200, { items: list.sort((a, b) => b.id - a.id).map(toGap) });
    }
    if (sub === '/gaps' && method === 'POST') {
      if (!isInt(body.householdId) || !inCircle(circle, body.householdId)) return notFound();
      if (!canAct(body.householdId)) return forbidden();
      if (circle.archived) return archivedCircle();
      if (!isName(body.title)) return invalid('title');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      if (body.currency !== undefined && (!isStr(body.currency) || !/^[A-Z]{3}$/.test(body.currency))) return invalid('currency');
      if (!isAmount(body.contributionMinor)) return invalid('contributionMinor');
      const period = body.period ?? 'monthly';
      if (period !== 'monthly' && period !== 'weekly') return invalid('period');
      if (!isDate(body.startsOn)) return invalid('startsOn', 'required');
      if (period === 'monthly' && Number(body.startsOn.slice(8)) > 28) return invalid('startsOn', 'day_after_28');
      const remind = body.remindDaysBefore ?? 3;
      if (!isInt(remind) || remind < 0 || remind > maxRemind(period)) return outOfRange('remindDaysBefore');
      const queue = checkQueue(circle, body.queue);
      if (queue instanceof Response) return queue;
      if (body.contributionMinor * queue.length * (queue.length - 1) > LIMITS.potTotal) return outOfRange('contributionMinor');
      if (pots.filter((p) => p.circleId === circle.id && !p.closed).length >= LIMITS.openPots) return limitReached('pots', LIMITS.openPots);
      const row: PotRow = {
        id: deps.id(),
        circleId: circle.id,
        kind: 'gap',
        title: body.title.trim(),
        currency: isStr(body.currency) ? body.currency : myHousehold(body.householdId)!.baseCurrency,
        note: isStr(body.note) ? body.note.trim() : '',
        custodianHouseholdId: null,
        monthlyMinor: null,
        startsOn: body.startsOn,
        closed: false,
        createdByHouseholdId: body.householdId,
        createdAt: nowIso(),
        members: queue.map((householdId) => ({ householdId, weight: 1 })),
      };
      pots.push(row);
      gapInfo.set(row.id, { contributionMinor: body.contributionMinor, period, remindDaysBefore: remind, queue });
      return json(201, toGapDetail(row));
    }
    const g = /^\/gaps\/(\d+)(\/payments)?$/.exec(sub);
    if (!g) return null;
    const pot = pots.find((x) => x.circleId === circle.id && x.id === Number(g[1]) && x.kind === 'gap');
    if (!pot) return notFound();
    const info = gapInfo.get(pot.id)!;
    if (!g[2] && method === 'GET') return json(200, toGapDetail(pot));
    if (!g[2] && method === 'PATCH') {
      if (!(iAmAdmin(circle) || canAct(pot.createdByHouseholdId))) return forbidden();
      if (Object.keys(body).length === 0) return invalid('body', 'empty');
      if (body.title !== undefined && !isName(body.title)) return invalid('title');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      if (body.closed !== undefined && typeof body.closed !== 'boolean') return invalid('closed');
      if (body.remindDaysBefore !== undefined && (!isInt(body.remindDaysBefore) || body.remindDaysBefore < 0 || body.remindDaysBefore > maxRemind(info.period)))
        return outOfRange('remindDaysBefore');
      if (pot.closed && (body.closed !== false || Object.keys(body).length > 1)) return closedGap();
      if (pot.closed && body.closed === false && info.queue.some((h) => !inCircle(circle, h))) return error(409, 'conflict', 'Ishtirokchi doiradan chiqqan', { reason: 'member_left' });
      // Closing: finished, or nothing (not rejected) paid yet — a cancellation.
      if (!pot.closed && body.closed === true) {
        const live = entries.some((e) => e.potId === pot.id && e.confirmStatus !== 'rejected');
        if (live && !toGapDetail(pot).finished) return error(409, 'conflict', 'Gap tugamagan', { reason: 'unfinished' });
      }
      let queue: number[] | null = null;
      if (body.queue !== undefined) {
        const checked = checkQueue(circle, body.queue);
        if (checked instanceof Response) return checked;
        if (checked.length !== info.queue.length || !checked.every((h) => info.queue.includes(h))) return invalid('queue', 'not_member');
        // Only the rounds still to come move: a locked round keeps its recipient.
        if (toGapDetail(pot).rounds.some((r, i) => r.locked && checked[i] !== r.recipientHouseholdId)) return invalid('queue', 'locked');
        queue = checked;
      }
      if (isStr(body.title)) pot.title = body.title.trim();
      if (isStr(body.note)) pot.note = body.note;
      if (isInt(body.remindDaysBefore)) info.remindDaysBefore = body.remindDaysBefore;
      if (queue) info.queue = queue;
      if (typeof body.closed === 'boolean') pot.closed = body.closed;
      return json(200, toGapDetail(pot));
    }
    if (g[2] && method === 'POST') {
      if (!isInt(body.round) || body.round < 1 || body.round > info.queue.length) return outOfRange('round');
      if (!isInt(body.fromHouseholdId)) return invalid('fromHouseholdId', 'required');
      if (!inCircle(circle, body.fromHouseholdId)) return notFound();
      if (!canAct(body.fromHouseholdId)) return forbidden();
      if (!info.queue.includes(body.fromHouseholdId)) return invalid('fromHouseholdId', 'not_member');
      const recipient = info.queue[body.round - 1]!;
      if (recipient === body.fromHouseholdId) return invalid('fromHouseholdId', 'recipient');
      if (!isInt(body.toHouseholdId)) return invalid('toHouseholdId', 'required');
      if (circle.archived) return archivedCircle();
      if (pot.closed) return closedGap();
      // The recipient the payer was shown: the queue may have moved since.
      if (body.toHouseholdId !== recipient) return error(409, 'conflict', 'Navbat oluvchisi oʻzgargan', { reason: 'recipient_changed' });
      // This household's payment of the round is already there: that one, whoever recorded it.
      const there = paymentOf(pot.id, body.round, body.fromHouseholdId);
      if (there && there.confirmStatus !== 'rejected') return json(200, toEntry(there));
      if (isStr(body.clientId)) {
        const earlier = entries.find((e) => e.clientId === body.clientId);
        if (earlier) return json(200, toEntry(earlier));
      }
      if (body.occurredOn !== undefined && !isDate(body.occurredOn)) return invalid('occurredOn');
      if (isStr(body.occurredOn) && body.occurredOn > today()) return invalid('occurredOn', 'in_future');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      if (entries.filter((x) => x.fromHouseholdId === body.fromHouseholdId && x.confirmStatus === 'pending').length >= LIMITS.pendingTransfers)
        return limitReached('pending_transfers', LIMITS.pendingTransfers);
      // Never an expense: with `record`, a transfer into the household's gap account.
      const record = checkGapRecord(pot, body.fromHouseholdId, body.record, 'record');
      if (record instanceof Response) return record;
      const occurredOn = isStr(body.occurredOn) ? body.occurredOn : today();
      const note = isStr(body.note) ? body.note : '';
      const row: EntryRow = {
        id: deps.id(),
        potId: pot.id,
        kind: 'transfer',
        fromHouseholdId: body.fromHouseholdId,
        toHouseholdId: recipient,
        amountMinor: info.contributionMinor,
        currency: pot.currency,
        occurredOn,
        note,
        confirmStatus: 'pending',
        createdByName: deps.userName(),
        createdAt: nowIso(),
        updatedAt: nowIso(),
        clientId: isStr(body.clientId) ? body.clientId : null,
        gapRound: body.round,
      };
      entries.push(row);
      if (record !== null) recordGap(pot, row.fromHouseholdId, record, true, row);
      return json(201, toEntry(row));
    }
    return null;
  }

  // ── Validation helpers ───────────────────────────────────────────────────

  function checkMembers(c: CircleRow, raw: unknown): S['PotMember'][] | Response {
    if (!Array.isArray(raw) || raw.length < 2 || raw.length > 30) return invalid('members', 'min_two');
    const seen = new Set<number>();
    const out: S['PotMember'][] = [];
    for (const item of raw as Body[]) {
      if (!isInt(item.householdId) || !inCircle(c, item.householdId)) return invalid('members', 'unknown_household');
      if (seen.has(item.householdId)) return invalid('members', 'duplicate');
      if (!isInt(item.weight) || item.weight < 0 || item.weight > 1000) return invalid('members', 'weight');
      seen.add(item.householdId);
      out.push({ householdId: item.householdId, weight: item.weight });
    }
    if (out.every((m) => m.weight === 0)) return invalid('members', 'zero_weights');
    return out;
  }

  /** `record` for the acting household's ledger: its account in the pot's currency and a category of that kind. */
  function checkRecord(hid: number, raw: unknown, kind: S['CategoryKind'], currency: string): S['PotRecord'] | Response | null {
    if (raw === undefined || raw === null) return null;
    const r = raw as Body;
    const account = deps.accounts(hid).find((a) => a.id === r.accountId);
    if (!account) return invalid('record.accountId', 'unknown');
    if (account.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { 'record.accountId': 'archived' } });
    if (account.currency !== currency) return error(422, 'currency_mismatch', 'Valyuta boshqa');
    const category = deps.categories(hid).find((x) => x.id === r.categoryId);
    if (!category || category.kind !== kind) return invalid('record.categoryId', 'kind_mismatch');
    if (category.archived) return error(422, 'archived', 'Toifa arxivlangan', { fields: { 'record.categoryId': 'archived' } });
    return { accountId: account.id, categoryId: category.id };
  }

  // ── Routes: /api/v1/circles… ─────────────────────────────────────────────

  function circleRoutes(path: string, method: string, body: Body, url: URL): Response | null {
    if (!path.startsWith('/api/v1/circles')) return null;
    const rest = path.slice('/api/v1/circles'.length);

    if (rest === '' && method === 'GET') return json(200, { items: circles.filter(visible).map(toCircle) });
    if (rest === '/overview' && method === 'GET') {
      const awaiting: S['CirclesOverview']['awaiting'] = [];
      const positions: S['CirclesOverview']['positions'] = [];
      for (const c of circles.filter(visible)) {
        const nets = new Map<string, number>();
        for (const p of pots.filter((x) => x.circleId === c.id && !x.closed)) {
          if (p.kind !== 'gap') for (const b of balancesOf(p)) if (canAct(b.householdId)) nets.set(p.currency, (nets.get(p.currency) ?? 0) + b.netMinor);
          for (const e of entries.filter((x) => x.potId === p.id && x.confirmStatus === 'pending' && canAct(x.toHouseholdId))) {
            awaiting.push({ circleId: c.id, circleName: c.name, potId: p.id, potTitle: p.title, potKind: p.kind, fromLabel: c.households.find((h) => h.householdId === e.fromHouseholdId)?.label ?? '', entry: toEntry(e) });
          }
        }
        for (const [currency, netMinor] of nets) if (netMinor !== 0) positions.push({ circleId: c.id, circleName: c.name, currency, netMinor });
      }
      awaiting.sort((a, b) => (a.entry.createdAt === b.entry.createdAt ? b.entry.id - a.entry.id : a.entry.createdAt < b.entry.createdAt ? 1 : -1));
      return json(200, { awaiting: awaiting.slice(0, 50), positions });
    }
    if (rest === '' && method === 'POST') {
      if (!isInt(body.householdId) || !myHousehold(body.householdId)) return notFound();
      if (!isOwner(body.householdId)) return forbidden();
      if (!isName(body.name)) return invalid('name');
      if (body.label !== undefined && !isName(body.label)) return invalid('label');
      const hid = body.householdId;
      if (circles.filter((c) => inCircle(c, hid)).length >= LIMITS.circles) return limitReached('circles', LIMITS.circles);
      const row: CircleRow = {
        id: deps.id(),
        name: body.name.trim(),
        archived: false,
        createdAt: nowIso(),
        households: [{ householdId: hid, label: isStr(body.label) ? body.label.trim() : myHousehold(hid)!.name, isAdmin: true, active: true }],
      };
      circles.push(row);
      return json(201, toCircle(row));
    }

    const m = /^\/(\d+)(\/.*)?$/.exec(rest);
    if (!m) return null;
    const circle = circles.find((c) => c.id === Number(m[1]));
    if (!circle || !visible(circle)) return notFound();
    const sub = m[2] ?? '';
    const admin = iAmAdmin(circle);
    let k: RegExpExecArray | null;

    if (sub === '' && method === 'GET') return json(200, toCircle(circle));
    if (sub === '' && method === 'PATCH') {
      if (!admin) return forbidden();
      if (Object.keys(body).length === 0) return invalid('body', 'empty');
      if (body.name !== undefined && !isName(body.name)) return invalid('name');
      if (body.archived !== undefined && typeof body.archived !== 'boolean') return invalid('archived');
      if (isStr(body.name)) circle.name = body.name.trim();
      if (typeof body.archived === 'boolean') circle.archived = body.archived;
      return json(200, toCircle(circle));
    }

    if ((k = /^\/households\/(\d+)$/.exec(sub))) {
      const target = circle.households.find((h) => h.active && h.householdId === Number(k![1]));
      if (!target) return notFound();
      const admins = circle.households.filter((h) => h.active && h.isAdmin).length;
      if (method === 'PATCH') {
        if (Object.keys(body).length === 0) return invalid('body', 'empty');
        if (body.label !== undefined) {
          if (!admin && !isOwner(target.householdId)) return forbidden();
          if (!isName(body.label)) return invalid('label');
        }
        if (body.isAdmin !== undefined) {
          if (!admin) return forbidden();
          if (typeof body.isAdmin !== 'boolean') return invalid('isAdmin');
          if (target.isAdmin && !body.isAdmin && admins <= 1) return error(409, 'last_owner', 'Oxirgi admin');
        }
        if (isStr(body.label)) target.label = body.label.trim();
        if (typeof body.isAdmin === 'boolean') target.isAdmin = body.isAdmin;
        return json(200, toCircle(circle));
      }
      if (method === 'DELETE') {
        if (!(isOwner(target.householdId) || admin)) return forbidden();
        if (target.isAdmin && admins <= 1) return error(409, 'last_owner', 'Oxirgi admin');
        const reason = leaveBlocker(circle, target.householdId);
        if (reason) return error(409, 'conflict', 'Chiqib boʻlmaydi', { reason });
        // Out of the open pots it has no entries in; kept (inactive) where a pot remembers it.
        for (const pot of pots.filter((x) => x.circleId === circle.id && !x.closed)) pot.members = pot.members.filter((m) => m.householdId !== target.householdId);
        if (pots.some((x) => x.circleId === circle.id && x.members.some((m) => m.householdId === target.householdId))) {
          target.active = false;
          target.isAdmin = false;
        } else circle.households = circle.households.filter((h) => h !== target);
        return json(204, undefined);
      }
    }

    if (sub === '/invites' || /^\/invites\/\d+$/.test(sub)) {
      if (!admin) return forbidden();
      const live = () => invites.filter((i) => i.circleId === circle.id && !i.revoked && Date.parse(i.expiresAt) > deps.clock().getTime() && i.usedCount < i.maxUses);
      if (sub === '/invites' && method === 'GET') return json(200, { items: live().map(({ circleId: _c, revoked: _r, ...i }) => i) });
      if (sub === '/invites' && method === 'POST') {
        if (circle.archived) return archivedCircle();
        if (live().length >= LIMITS.invites) return limitReached('circle_invites', LIMITS.invites);
        const hours = body.expiresInHours ?? 72;
        const maxUses = body.maxUses ?? 1;
        if (!isInt(hours) || hours < 1 || hours > 168) return invalid('expiresInHours');
        if (!isInt(maxUses) || maxUses < 1 || maxUses > 20) return invalid('maxUses');
        const row: InviteRow = { id: deps.id(), circleId: circle.id, expiresAt: new Date(deps.clock().getTime() + hours * 3600_000).toISOString(), maxUses, usedCount: 0, createdAt: nowIso(), revoked: false };
        invites.push(row);
        const { circleId: _c, revoked: _r, ...rest2 } = row;
        return json(201, { ...rest2, link: `https://t.me/rozgor_dev_bot?start=circle_${Math.random().toString(36).slice(2, 14)}` });
      }
      if ((k = /^\/invites\/(\d+)$/.exec(sub)) && method === 'DELETE') {
        const row = invites.find((i) => i.circleId === circle.id && i.id === Number(k![1]) && !i.revoked);
        if (!row) return notFound();
        row.revoked = true;
        return json(204, undefined);
      }
    }

    const gapRoute = gapRoutes(circle, sub, method, body, url);
    if (gapRoute) return gapRoute;

    if (sub === '/pots' && method === 'GET') {
      const state = url.searchParams.get('state') ?? 'open';
      const list = pots.filter((p) => p.circleId === circle.id && p.kind !== 'gap' && (state === 'all' || (state === 'closed') === p.closed));
      return json(200, { items: list.sort((a, b) => b.id - a.id).map(toPot) });
    }
    if (sub === '/pots' && method === 'POST') {
      if (!isInt(body.householdId) || !inCircle(circle, body.householdId)) return notFound();
      if (!canAct(body.householdId)) return forbidden();
      if (circle.archived) return archivedCircle();
      if (body.kind !== 'event' && body.kind !== 'fund') return invalid('kind');
      if (!isName(body.title)) return invalid('title');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      if (body.currency !== undefined && (!isStr(body.currency) || !/^[A-Z]{3}$/.test(body.currency))) return invalid('currency');
      if (body.startsOn !== undefined && !isDate(body.startsOn)) return invalid('startsOn');
      const members = checkMembers(circle, body.members);
      if (members instanceof Response) return members;
      const fund = body.kind === 'fund';
      if (!fund && (body.custodianHouseholdId !== undefined || body.monthlyMinor !== undefined)) return invalid(body.custodianHouseholdId !== undefined ? 'custodianHouseholdId' : 'monthlyMinor', 'fund_only');
      if (body.custodianHouseholdId !== undefined && (!isInt(body.custodianHouseholdId) || !members.some((x) => x.householdId === body.custodianHouseholdId))) return invalid('custodianHouseholdId');
      if (body.monthlyMinor !== undefined && !isAmount(body.monthlyMinor)) return invalid('monthlyMinor');
      if (pots.filter((p) => p.circleId === circle.id && !p.closed).length >= LIMITS.openPots) return limitReached('pots', LIMITS.openPots);
      const row: PotRow = {
        id: deps.id(),
        circleId: circle.id,
        kind: body.kind,
        title: body.title.trim(),
        currency: isStr(body.currency) ? body.currency : myHousehold(body.householdId)!.baseCurrency,
        note: isStr(body.note) ? body.note : '',
        custodianHouseholdId: isInt(body.custodianHouseholdId) ? body.custodianHouseholdId : null,
        monthlyMinor: isInt(body.monthlyMinor) ? body.monthlyMinor : null,
        startsOn: isStr(body.startsOn) ? body.startsOn : today(),
        closed: false,
        createdByHouseholdId: body.householdId,
        createdAt: nowIso(),
        members,
      };
      pots.push(row);
      return json(201, toPotDetail(row));
    }

    const p = /^\/pots\/(\d+)(\/.*)?$/.exec(sub);
    if (!p) return null;
    const pot = pots.find((x) => x.circleId === circle.id && x.id === Number(p[1]));
    if (!pot) return notFound();
    const potSub = p[2] ?? '';

    if (potSub === '' && method === 'GET') return json(200, toPotDetail(pot));
    // A gap is managed through /gaps; its payments through createGapPayment (contract: 409 `gap`).
    const gapPot = () => error(409, 'conflict', 'Bu gap', { reason: 'gap' });
    if (potSub === '' && method === 'PATCH') {
      if (!(admin || canAct(pot.createdByHouseholdId))) return forbidden();
      if (pot.kind === 'gap') return gapPot();
      if (Object.keys(body).length === 0) return invalid('body', 'empty');
      if (body.title !== undefined && !isName(body.title)) return invalid('title');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      if (body.closed !== undefined && typeof body.closed !== 'boolean') return invalid('closed');
      if (pot.closed && (body.closed !== false || Object.keys(body).length > 1)) return closedPot();
      // Reopening a pot one of whose households has left the circle.
      if (pot.closed && body.closed === false && pot.members.some((m) => !inCircle(circle, m.householdId))) return error(409, 'conflict', 'Ishtirokchi doiradan chiqqan', { reason: 'member_left' });
      let members: S['PotMember'][] | null = null;
      if (body.members !== undefined) {
        const checked = checkMembers(circle, body.members);
        if (checked instanceof Response) return checked;
        const withEntries = new Set(entries.filter((e) => e.potId === pot.id).flatMap((e) => [e.fromHouseholdId, e.toHouseholdId]));
        if ([...withEntries].some((hid) => hid !== null && !checked.some((x) => x.householdId === hid))) return invalid('members', 'has_entries');
        members = checked;
      }
      const memberList = members ?? pot.members;
      if (body.custodianHouseholdId !== undefined && body.custodianHouseholdId !== null) {
        if (pot.kind !== 'fund') return invalid('custodianHouseholdId', 'fund_only');
        if (!isInt(body.custodianHouseholdId) || !memberList.some((x) => x.householdId === body.custodianHouseholdId)) return invalid('custodianHouseholdId');
      }
      if (body.monthlyMinor !== undefined && body.monthlyMinor !== null) {
        if (pot.kind !== 'fund') return invalid('monthlyMinor', 'fund_only');
        if (!isAmount(body.monthlyMinor)) return invalid('monthlyMinor');
      }
      if (isStr(body.title)) pot.title = body.title.trim();
      if (isStr(body.note)) pot.note = body.note;
      if (members) pot.members = members;
      if (body.custodianHouseholdId !== undefined) pot.custodianHouseholdId = body.custodianHouseholdId;
      if (body.monthlyMinor !== undefined) pot.monthlyMinor = body.monthlyMinor;
      if (typeof body.closed === 'boolean') pot.closed = body.closed;
      return json(200, toPotDetail(pot));
    }

    if (potSub === '/entries' && method === 'GET') {
      const limit = Number(url.searchParams.get('limit') ?? 50);
      const cursor = Number(url.searchParams.get('cursor') ?? 0);
      const list = entries.filter((e) => e.potId === pot.id).sort((a, b) => (a.occurredOn === b.occurredOn ? b.id - a.id : a.occurredOn < b.occurredOn ? 1 : -1));
      const page = list.slice(cursor, cursor + limit);
      return json(200, { items: page.map(toEntry), nextCursor: cursor + limit < list.length ? String(cursor + limit) : null });
    }
    if (potSub === '/entries' && method === 'POST') {
      if (pot.kind === 'gap') return gapPot();
      if (isStr(body.clientId)) {
        const earlier = entries.find((e) => e.clientId === body.clientId);
        if (earlier) return json(200, toEntry(earlier));
      }
      if (body.kind !== 'expense' && body.kind !== 'transfer') return invalid('kind');
      if (!isInt(body.fromHouseholdId) || !pot.members.some((x) => x.householdId === body.fromHouseholdId)) return invalid('fromHouseholdId');
      if (!canAct(body.fromHouseholdId)) return forbidden();
      if (circle.archived) return archivedCircle();
      if (pot.closed) return closedPot();
      if (!isAmount(body.amountMinor)) return invalid('amountMinor');
      const potSum = entries.filter((x) => x.potId === pot.id).reduce((sum, x) => sum + x.amountMinor, 0);
      if (potSum + body.amountMinor > LIMITS.potTotal) return outOfRange('amountMinor');
      if (entries.filter((x) => x.potId === pot.id).length >= LIMITS.potEntries) return limitReached('pot_entries', LIMITS.potEntries);
      if (body.kind === 'transfer' && entries.filter((x) => x.fromHouseholdId === body.fromHouseholdId && x.confirmStatus === 'pending').length >= LIMITS.pendingTransfers)
        return limitReached('pending_transfers', LIMITS.pendingTransfers);
      let to: number | null = null;
      if (body.kind === 'transfer') {
        if (!isInt(body.toHouseholdId) || body.toHouseholdId === body.fromHouseholdId || !pot.members.some((x) => x.householdId === body.toHouseholdId)) return invalid('toHouseholdId');
        to = body.toHouseholdId;
      } else if (body.toHouseholdId !== undefined) return invalid('toHouseholdId', 'transfer_only');
      if (body.occurredOn !== undefined && !isDate(body.occurredOn)) return invalid('occurredOn');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      const record = checkRecord(body.fromHouseholdId, body.record, 'expense', pot.currency);
      if (record instanceof Response) return record;
      const occurredOn = isStr(body.occurredOn) ? body.occurredOn : today();
      const note = isStr(body.note) ? body.note : '';
      if (record) deps.record(body.fromHouseholdId, { type: 'expense', ...record, amountMinor: body.amountMinor, currency: pot.currency, occurredOn, note: note || pot.title });
      const row: EntryRow = {
        id: deps.id(),
        potId: pot.id,
        kind: body.kind,
        fromHouseholdId: body.fromHouseholdId,
        toHouseholdId: to,
        amountMinor: body.amountMinor,
        currency: pot.currency,
        occurredOn,
        note,
        confirmStatus: body.kind === 'transfer' ? 'pending' : 'none',
        createdByName: deps.userName(),
        createdAt: nowIso(),
        updatedAt: nowIso(),
        clientId: isStr(body.clientId) ? body.clientId : null,
      };
      entries.push(row);
      return json(201, toEntry(row));
    }

    const e = /^\/entries\/(\d+)(\/confirm)?$/.exec(potSub);
    if (!e) return null;
    const entry = entries.find((x) => x.potId === pot.id && x.id === Number(e[1]));
    if (!entry) return notFound();
    if (!e[2] && method === 'GET') return json(200, toEntry(entry));

    if (e[2] && method === 'POST') {
      if (entry.kind !== 'transfer' || !canAct(entry.toHouseholdId)) return forbidden();
      if (entry.confirmStatus !== 'pending') return conflict('Allaqachon hal qilingan');
      if (typeof body.accept !== 'boolean') return invalid('accept');
      // A gap's pot received is not an income: no `record`; `gapRecord` only accepting a gap
      // payment (contract: confirmPotEntry).
      if ((!body.accept || pot.kind === 'gap') && body.record !== undefined) return invalid('record', 'not_allowed');
      if (body.gapRecord !== undefined && body.gapRecord !== null && (!body.accept || pot.kind !== 'gap')) return invalid('gapRecord', 'not_allowed');
      // The entry as the user saw it: changed since → 409.
      if (body.updatedAt !== undefined && body.updatedAt !== entry.updatedAt) return conflict('Yozuv oʻzgargan');
      // A closed pot still lets the receiver decide a pending transfer (contract header).
      const record = body.accept ? checkRecord(entry.toHouseholdId!, body.record, 'income', pot.currency) : null;
      if (record instanceof Response) return record;
      const gapRecord = body.accept && pot.kind === 'gap' ? checkGapRecord(pot, entry.toHouseholdId!, body.gapRecord, 'gapRecord') : null;
      if (gapRecord instanceof Response) return gapRecord;
      if (record) deps.record(entry.toHouseholdId!, { type: 'income', ...record, amountMinor: entry.amountMinor, currency: entry.currency, occurredOn: entry.occurredOn, note: entry.note || pot.title });
      if (gapRecord !== null) recordGap(pot, entry.toHouseholdId!, gapRecord, false, entry);
      entry.confirmStatus = body.accept ? 'confirmed' : 'rejected';
      entry.updatedAt = nowIso();
      return json(200, toEntry(entry));
    }
    if (!e[2] && method === 'PATCH') {
      if (!canAct(entry.fromHouseholdId)) return forbidden();
      if (pot.closed) return closedPot();
      if (Object.keys(body).length === 0) return invalid('body', 'empty');
      // A gap payment: the queue fixes its amount and receiver; only the note and the date change.
      if (pot.kind === 'gap' && (body.amountMinor !== undefined || body.toHouseholdId !== undefined))
        return invalid(body.amountMinor !== undefined ? 'amountMinor' : 'toHouseholdId', 'not_allowed');
      if (body.amountMinor !== undefined && !isAmount(body.amountMinor)) return invalid('amountMinor');
      if (body.toHouseholdId !== undefined) {
        if (entry.kind !== 'transfer') return invalid('toHouseholdId', 'transfer_only');
        if (!isInt(body.toHouseholdId) || body.toHouseholdId === entry.fromHouseholdId || !pot.members.some((x) => x.householdId === body.toHouseholdId)) return invalid('toHouseholdId');
      }
      if (body.occurredOn !== undefined && !isDate(body.occurredOn)) return invalid('occurredOn');
      if (body.note !== undefined && (!isStr(body.note) || body.note.length > 300)) return invalid('note');
      const askAgain = entry.kind === 'transfer' && ((isInt(body.amountMinor) && body.amountMinor !== entry.amountMinor) || (isInt(body.toHouseholdId) && body.toHouseholdId !== entry.toHouseholdId));
      if (isInt(body.amountMinor)) entry.amountMinor = body.amountMinor;
      if (isInt(body.toHouseholdId)) entry.toHouseholdId = body.toHouseholdId;
      if (isStr(body.occurredOn)) entry.occurredOn = body.occurredOn;
      if (isStr(body.note)) entry.note = body.note;
      if (askAgain) entry.confirmStatus = 'pending';
      entry.updatedAt = nowIso();
      return json(200, toEntry(entry));
    }
    if (!e[2] && method === 'DELETE') {
      if (!canAct(entry.fromHouseholdId)) return forbidden();
      if (pot.closed) return closedPot();
      entries.splice(entries.indexOf(entry), 1);
      return json(204, undefined);
    }
    return null;
  }

  // ── Routes: /households/{id}/gifts… ──────────────────────────────────────

  const toGift = ({ clientId: _c, ...g }: GiftRow): S['Gift'] => g;
  const giftsOf = (hid: number) => {
    let list = gifts.get(hid);
    if (!list) gifts.set(hid, (list = []));
    return list;
  };

  function checkGift(h: S['HouseholdDetail'], body: Body, original: GiftRow | null): Response | Omit<GiftRow, 'id' | 'createdAt' | 'transactionId'> & { record: S['PotRecord'] | null } {
    const direction = body.direction ?? original?.direction;
    if (direction !== 'given' && direction !== 'received') return invalid('direction');
    let counterpartyId = original?.counterpartyId ?? null;
    if (body.counterpartyId !== undefined && body.counterparty !== undefined) return invalid('counterparty', 'exactly_one');
    if (body.counterpartyId !== undefined) {
      const c = deps.counterparties(h.id).find((x) => x.id === body.counterpartyId);
      if (!c) return invalid('counterpartyId', 'unknown');
      if (c.archived && c.id !== original?.counterpartyId) return error(422, 'archived', 'Kontragent arxivlangan', { fields: { counterpartyId: 'archived' } });
      counterpartyId = c.id;
    } else if (body.counterparty !== undefined) {
      const raw = body.counterparty as Body;
      if (!isName(raw.name)) return invalid('counterparty.name');
      if (raw.phone !== undefined && raw.phone !== null && (!isStr(raw.phone) || !/^\+?[0-9]{7,15}$/.test(raw.phone))) return invalid('counterparty.phone');
      counterpartyId = -1; // created below, once everything else is valid
    }
    if (counterpartyId === null) return invalid('counterpartyId', 'required');
    const amount = body.amountMinor ?? original?.amountMinor;
    if (isInt(amount) && amount > LIMITS.giftAmount) return outOfRange('amountMinor');
    if (!isAmount(amount)) return invalid('amountMinor');
    const currency = body.currency ?? original?.currency ?? h.baseCurrency;
    if (!isStr(currency) || !/^[A-Z]{3}$/.test(currency)) return invalid('currency');
    const occasion = body.occasion ?? original?.occasion ?? '';
    if (!isStr(occasion) || occasion.length > 120) return invalid('occasion');
    const occurredOn = body.occurredOn ?? original?.occurredOn ?? today();
    if (!isDate(occurredOn)) return invalid('occurredOn');
    const note = body.note ?? original?.note ?? '';
    if (!isStr(note) || note.length > 300) return invalid('note');
    let record: S['PotRecord'] | null = null;
    if (body.record !== undefined && !original) {
      const checked = checkRecord(h.id, body.record, direction === 'given' ? 'expense' : 'income', currency);
      if (checked instanceof Response) return checked;
      record = checked;
    }
    return { direction, counterpartyId, amountMinor: amount, currency, occasion, occurredOn, note, record };
  }

  function giftRoutes(h: S['HouseholdDetail'], rest: string, method: string, body: Body, url: URL): Response | null {
    if (rest !== '/gifts' && !/^\/gifts\/\d+$/.test(rest)) return null;
    if (method !== 'GET' && !can(h.myRole, 'tx.write')) return forbidden();
    const list = giftsOf(h.id);
    if (rest === '/gifts' && method === 'GET') {
      const cp = url.searchParams.get('counterpartyId');
      const direction = url.searchParams.get('direction');
      // `q`: the counterparty's name, the occasion or the note, case-insensitively.
      const q = (url.searchParams.get('q') ?? '').trim().toLocaleLowerCase();
      const nameOf = (id: number) => deps.counterparties(h.id).find((c) => c.id === id)?.name ?? '';
      const hit = (g: GiftRow) => !q || [nameOf(g.counterpartyId), g.occasion, g.note].some((x) => x.toLocaleLowerCase().includes(q));
      const filtered = list
        .filter((g) => (cp === null || g.counterpartyId === Number(cp)) && (direction === null || g.direction === direction) && hit(g))
        .sort((a, b) => (a.occurredOn === b.occurredOn ? b.id - a.id : a.occurredOn < b.occurredOn ? 1 : -1));
      const totals = new Map<string, { currency: string; givenMinor: number; receivedMinor: number }>();
      for (const g of filtered) {
        const row = totals.get(g.currency) ?? { currency: g.currency, givenMinor: 0, receivedMinor: 0 };
        if (g.direction === 'given') row.givenMinor += g.amountMinor;
        else row.receivedMinor += g.amountMinor;
        totals.set(g.currency, row);
      }
      const limit = Number(url.searchParams.get('limit') ?? 50);
      const cursor = Number(url.searchParams.get('cursor') ?? 0);
      const ordered = [...totals.values()].sort((a, b) => (a.currency < b.currency ? -1 : 1));
      return json(200, { items: filtered.slice(cursor, cursor + limit).map(toGift), nextCursor: cursor + limit < filtered.length ? String(cursor + limit) : null, totals: ordered });
    }
    if (rest === '/gifts' && method === 'POST') {
      const checked = checkGift(h, body, null);
      if (checked instanceof Response) return checked;
      // A repeated `clientId`: the gift saved then (200) — unless the request now says otherwise (409).
      const earlier = isStr(body.clientId) ? list.find((g) => g.clientId === body.clientId) : undefined;
      if (earlier) {
        const same =
          earlier.direction === checked.direction &&
          earlier.amountMinor === checked.amountMinor &&
          earlier.currency === checked.currency &&
          (checked.counterpartyId === -1 || earlier.counterpartyId === checked.counterpartyId);
        return same ? json(200, toGift(earlier)) : conflict('Shu kalit bilan boshqa yozuv saqlangan');
      }
      if (list.length >= LIMITS.gifts) return limitReached('gifts', LIMITS.gifts);
      let counterpartyId = checked.counterpartyId;
      if (counterpartyId === -1) {
        const raw = body.counterparty as Body;
        counterpartyId = deps.addCounterparty(h.id, { name: (raw.name as string).trim(), kind: (raw.kind as S['Counterparty']['kind']) ?? 'person', phone: (raw.phone as string | null) ?? null, note: isStr(raw.note) ? raw.note : '' }).id;
      }
      const transactionId = checked.record
        ? deps.record(h.id, { type: checked.direction === 'given' ? 'expense' : 'income', ...checked.record, amountMinor: checked.amountMinor, currency: checked.currency, occurredOn: checked.occurredOn, note: checked.occasion || checked.note })
        : null;
      const { record: _r, ...fields } = checked;
      const row: GiftRow = { ...fields, counterpartyId, id: deps.id(), transactionId, createdAt: nowIso(), clientId: isStr(body.clientId) ? body.clientId : null };
      list.push(row);
      return json(201, toGift(row));
    }
    const gift = list.find((g) => g.id === Number(rest.slice('/gifts/'.length)));
    if (!gift) return notFound();
    if (method === 'GET') return json(200, toGift(gift));
    if (method === 'PATCH') {
      const checked = checkGift(h, body, gift);
      if (checked instanceof Response) return checked;
      let counterpartyId = checked.counterpartyId;
      if (counterpartyId === -1) {
        const raw = body.counterparty as Body;
        counterpartyId = deps.addCounterparty(h.id, { name: (raw.name as string).trim(), kind: 'person', phone: null }).id;
      }
      const { record: _r, ...fields } = checked;
      Object.assign(gift, fields, { counterpartyId });
      return json(200, toGift(gift));
    }
    if (method === 'DELETE') {
      list.splice(list.indexOf(gift), 1);
      return json(204, undefined);
    }
    return null;
  }

  // ── Seed ─────────────────────────────────────────────────────────────────

  interface SeedContext {
    household: S['HouseholdDetail'];
    /** The parents' household id: a foreign one, or the user's second household (`circle: 'two'`). */
    parentsId: number;
    /** `circle: 'two'`: also a transfer awaiting the parents' household. */
    two: boolean;
    daysAgo: (n: number) => string;
  }

  function seed(ctx: SeedContext) {
    const ours = ctx.household.id;
    const brother = 9001;
    const parents = ctx.parentsId;
    const circle: CircleRow = {
      id: deps.id(),
      name: 'Katta oila',
      archived: false,
      createdAt: nowIso(),
      households: [
        { householdId: ours, label: 'Dilnoza va Jasur', isAdmin: true, active: true },
        { householdId: brother, label: 'Akamlar', isAdmin: false, active: true },
        { householdId: parents, label: 'Ota-onam', isAdmin: false, active: true },
        // Left the circle after the trip: only its label remains, for that closed pot.
        { householdId: 9003, label: 'Ammamlar', isAdmin: false, active: false },
      ],
    };
    circles.push(circle);
    const pot = (p: Omit<PotRow, 'id' | 'circleId' | 'createdAt' | 'note' | 'custodianHouseholdId' | 'monthlyMinor' | 'closed' | 'currency'> & Partial<PotRow>): PotRow => {
      const row: PotRow = { id: deps.id(), circleId: circle.id, currency: 'UZS', note: '', custodianHouseholdId: null, monthlyMinor: null, closed: false, createdAt: nowIso(), ...p };
      pots.push(row);
      return row;
    };
    const entry = (potRow: PotRow, e: Pick<EntryRow, 'kind' | 'fromHouseholdId' | 'amountMinor'> & Partial<EntryRow>) => {
      entries.push({ id: deps.id(), potId: potRow.id, toHouseholdId: null, currency: potRow.currency, occurredOn: ctx.daysAgo(10), note: '', confirmStatus: 'none', createdByName: 'Dilnoza', createdAt: nowIso(), updatedAt: nowIso(), clientId: null, ...e });
    };

    // The trip: settled and closed; Ammamlar took part and has since left the circle.
    const trip = pot({
      kind: 'event',
      title: 'Samarqandga safar',
      startsOn: ctx.daysAgo(60),
      createdByHouseholdId: brother,
      members: [{ householdId: ours, weight: 1 }, { householdId: brother, weight: 1 }, { householdId: 9003, weight: 1 }],
    });
    entry(trip, { kind: 'expense', fromHouseholdId: ours, amountMinor: 200_000_000, note: 'mehmonxona', occurredOn: ctx.daysAgo(58) });
    entry(trip, { kind: 'expense', fromHouseholdId: brother, amountMinor: 200_000_000, note: 'yoʻl xarajati', occurredOn: ctx.daysAgo(58), createdByName: 'Botir' });
    entry(trip, { kind: 'expense', fromHouseholdId: 9003, amountMinor: 200_000_000, note: 'ovqat', occurredOn: ctx.daysAgo(57), createdByName: 'Nilufar' });
    trip.closed = true;

    // The fund for the parents, kept by the brother's household; the parents have share 0.
    const fund = pot({
      kind: 'fund',
      title: 'Ota-onaga yordam',
      startsOn: ctx.daysAgo(40),
      createdByHouseholdId: ours,
      custodianHouseholdId: brother,
      monthlyMinor: 50_000_000,
      members: [{ householdId: ours, weight: 1 }, { householdId: brother, weight: 1 }, { householdId: parents, weight: 0 }],
    });
    entry(fund, { kind: 'transfer', fromHouseholdId: ours, toHouseholdId: brother, amountMinor: 50_000_000, confirmStatus: 'confirmed', note: 'noyabr badali', occurredOn: ctx.daysAgo(12) });
    entry(fund, { kind: 'expense', fromHouseholdId: brother, amountMinor: 30_000_000, note: 'dorilar', occurredOn: ctx.daysAgo(6), createdByName: 'Botir' });
    if (ctx.two) entry(fund, { kind: 'transfer', fromHouseholdId: brother, toHouseholdId: parents, amountMinor: 20_000_000, confirmStatus: 'pending', note: 'dori uchun', occurredOn: ctx.daysAgo(2), createdByName: 'Botir' });

    // The wedding: unequal shares (the parents carry two), a transfer awaiting us, one we rejected.
    const wedding = pot({
      kind: 'event',
      title: 'Ukamning toʻyi',
      note: 'toʻyxona, osh, sarpo',
      startsOn: ctx.daysAgo(20),
      createdByHouseholdId: ours,
      members: [{ householdId: ours, weight: 1 }, { householdId: brother, weight: 1 }, { householdId: parents, weight: 2 }],
    });
    entry(wedding, { kind: 'expense', fromHouseholdId: ours, amountMinor: 1_200_000_000, note: 'toʻyxona', occurredOn: ctx.daysAgo(18) });
    entry(wedding, { kind: 'expense', fromHouseholdId: brother, amountMinor: 300_000_000, note: 'sarpo', occurredOn: ctx.daysAgo(17), createdByName: 'Botir' });
    entry(wedding, { kind: 'expense', fromHouseholdId: parents, amountMinor: 900_000_000, note: 'osh', occurredOn: ctx.daysAgo(16), createdByName: 'Otabek' });
    entry(wedding, { kind: 'transfer', fromHouseholdId: parents, toHouseholdId: ours, amountMinor: 50_000_000, confirmStatus: 'rejected', note: 'naqd', occurredOn: ctx.daysAgo(5), createdByName: 'Otabek' });
    entry(wedding, { kind: 'transfer', fromHouseholdId: brother, toHouseholdId: ours, amountMinor: 150_000_000, confirmStatus: 'pending', note: 'kartaga', occurredOn: ctx.daysAgo(1), createdByName: 'Botir' });

    // The gap: monthly, Ota-onam → Akamlar → us. Round 1 (about 25 days ago, its day kept within
    // 1–28) is paid; round 2 is due in a few days, Ota-onam's payment awaits Akamlar, ours is not
    // made yet; round 3 is ours to receive. Nothing in it awaits a household of the user.
    const first = ctx.daysAgo(25);
    const startsOn = `${first.slice(0, 8)}${String(Math.min(28, Number(first.slice(8)))).padStart(2, '0')}`;
    const queue = [parents, brother, ours];
    const gap = pot({ kind: 'gap', title: 'Opa-singillar gapi', startsOn, createdByHouseholdId: ours, members: queue.map((householdId) => ({ householdId, weight: 1 })) });
    gapInfo.set(gap.id, { contributionMinor: 100_000_000, period: 'monthly', remindDaysBefore: 3, queue });
    entry(gap, { kind: 'transfer', fromHouseholdId: ours, toHouseholdId: parents, amountMinor: 100_000_000, confirmStatus: 'confirmed', occurredOn: ctx.daysAgo(26), gapRound: 1 });
    entry(gap, { kind: 'transfer', fromHouseholdId: brother, toHouseholdId: parents, amountMinor: 100_000_000, confirmStatus: 'confirmed', occurredOn: ctx.daysAgo(25), createdByName: 'Botir', gapRound: 1 });
    entry(gap, { kind: 'transfer', fromHouseholdId: parents, toHouseholdId: brother, amountMinor: 100_000_000, confirmStatus: 'pending', occurredOn: ctx.daysAgo(1), createdByName: 'Otabek', gapRound: 2 });
  }

  /** Gifts with families from the household's counterparties (created here when missing). */
  function seedGifts(h: S['HouseholdDetail'], daysAgo: (n: number) => string) {
    const person = (name: string) => deps.counterparties(h.id).find((c) => c.name === name) ?? deps.addCounterparty(h.id, { name, kind: 'person', phone: null });
    const aziz = person('Aziz aka');
    const toshmatov = person('Toshmatovlar');
    const rahimov = person('Rahimovlar oilasi');
    const malika = person('Malika opa');
    const list = giftsOf(h.id);
    const gift = (g: Omit<GiftRow, 'id' | 'createdAt' | 'transactionId' | 'note' | 'currency'> & Partial<GiftRow>) =>
      list.push({ id: deps.id(), createdAt: nowIso(), transactionId: null, note: '', currency: 'UZS', ...g });
    gift({ direction: 'received', counterpartyId: toshmatov.id, occasion: 'Bizning toʻyimiz', occurredOn: daysAgo(900), amountMinor: 100_000_000 });
    gift({ direction: 'given', counterpartyId: toshmatov.id, occasion: 'Oʻgʻlining sunnat toʻyi', occurredOn: daysAgo(300), amountMinor: 50_000_000 });
    gift({ direction: 'given', counterpartyId: toshmatov.id, occasion: 'Qizining toʻyi', occurredOn: daysAgo(30), amountMinor: 10_000, currency: 'USD', note: 'dollarda berdik' });
    gift({ direction: 'received', counterpartyId: rahimov.id, occasion: 'Sardorning sunnat toʻyi', occurredOn: daysAgo(400), amountMinor: 80_000_000 });
    gift({ direction: 'given', counterpartyId: aziz.id, occasion: 'Uy toʻyi', occurredOn: daysAgo(120), amountMinor: 30_000_000 });
    gift({ direction: 'received', counterpartyId: malika.id, occasion: 'Tugʻilgan kun', occurredOn: daysAgo(60), amountMinor: 20_000_000, note: 'Dilnozaga' });
  }

  /** For the shared utilities mock: a visible circle, the circles a household is in, who acts for whom. */
  /**
   * For «Yaqin toʻlovlar» (mockUpcoming.ts): the open gaps the household takes part in (in the queue,
   * active in a circle that is not archived), each round with its recipient, payers and payments.
   */
  function upcomingGaps(hid: number): UpcomingGap[] {
    const out: UpcomingGap[] = [];
    for (const pot of pots) {
      const circle = circles.find((c) => c.id === pot.circleId);
      const info = gapInfo.get(pot.id);
      if (pot.kind !== 'gap' || pot.closed || !circle || circle.archived || !info || !inCircle(circle, hid) || !info.queue.includes(hid)) continue;
      out.push({
        id: pot.id,
        circleId: circle.id,
        title: pot.title,
        currency: pot.currency,
        contributionMinor: info.contributionMinor,
        rounds: info.queue.map((recipient, i) => ({
          round: i + 1,
          dueOn: dueOf(pot, info, i + 1),
          recipientHouseholdId: recipient,
          recipientLabel: circle.households.find((x) => x.householdId === recipient)?.label ?? '',
          payers: info.queue.length - 1,
          payments: entries
            .filter((e) => e.potId === pot.id && e.gapRound === i + 1)
            .map((e) => ({ fromHouseholdId: e.fromHouseholdId, amountMinor: e.amountMinor, rejected: e.confirmStatus === 'rejected' })),
        })),
      });
    }
    return out;
  }

  const view = (c: CircleRow) => ({ id: c.id, name: c.name, archived: c.archived, households: c.households.map((h) => ({ ...h })) });
  const access = {
    circle: (id: number) => {
      const c = circles.find((x) => x.id === id);
      return c && visible(c) ? view(c) : null;
    },
    circlesOf: (hid: number) => circles.filter((c) => inCircle(c, hid)).map(view),
    canAct: (hid: number) => canAct(hid),
  };

  return { circleRoutes, giftRoutes, seed, seedGifts, access, upcomingGaps };
}
