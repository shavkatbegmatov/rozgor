/**
 * Expert mode's endpoints for the mock server (contract: applyTransactionBatch, getAccountStatement,
 * and the statement's note rules — listStatementRules, saveStatementRule, updateStatementRule,
 * deleteStatementRule).
 *
 * The batch runs its operations one by one through the mock's own create/update/delete routes, so
 * every rule of those routes applies, each against the state the previous operations left. It is
 * all or nothing: the household's state is copied first and put back when an operation fails; the
 * failing operation's error then carries `details.index` (and `transactionId` for update/delete).
 * A create of `type: opening` (an account's opening balance) goes to its own writer, as on the server;
 * results are presented as createTransaction presents them (secrets of the author, marks).
 */
import { can } from '../features/households/permissions';
import type { components } from './schema';

type S = components['schemas'];
type Body = Record<string, unknown>;

export interface ExpertMockDeps {
  txs: (hid: number) => S['Transaction'][];
  accounts: (hid: number) => S['Account'][];
  /** The mock's household router (create, update and delete run through it). */
  route: (h: S['HouseholdDetail'], rest: string, method: string, body: Body, url: URL) => Response;
  /** A create of `type: opening` (TransactionBatchOpening): only a batch writes one. */
  opening: (h: S['HouseholdDetail'], body: Body) => Response;
  /** A transaction as the API returns it to this member. */
  present: (h: S['HouseholdDetail'], tx: S['Transaction']) => S['Transaction'];
  /** Copies the household's state; the returned function restores it. */
  snapshot: (hid: number) => () => void;
  /** What a transaction does to account balances: [accountId, signed amount]. */
  effects: (tx: S['Transaction']) => [number, number][];
  categories: (hid: number) => S['Category'][];
  /** The household's note rules, as stored (kept in id order). */
  rules: (hid: number) => S['StatementRule'][];
  id: () => number;
  clock: () => Date;
}

/** The contract's limits. */
const MAX_OPERATIONS = 500;
const MAX_BODY_BYTES = 2 * 1024 * 1024;
const MAX_STATEMENT_DAYS = 400;
const MAX_STATEMENT_LINES = 10_000;
const MAX_RULES = 500;
const MAX_RULE_TEXT = 200;
const MIN_CONTAINS_TEXT = 3;

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}
function error(status: number, code: string, message: string, details?: Record<string, unknown>): Response {
  return json(status, { error: { code, message, ...(details ? { details } : {}) } });
}
const invalid = (field: string, reason = 'invalid', extra: Record<string, unknown> = {}) =>
  error(422, 'validation_failed', 'Maʼlumot notoʻgʻri', { fields: { [field]: reason }, ...extra });
const isObject = (v: unknown): v is Body => typeof v === 'object' && v !== null && !Array.isArray(v);
const isId = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v > 0;
const forbidden = () => error(403, 'forbidden', 'Ruxsat yoʻq');
const notFound = () => error(404, 'not_found', 'Topilmadi');

/** A note rule's text as stored: no spaces at the edges, one space inside. */
const storedText = (text: string) => text.trim().replace(/\s+/g, ' ');
/** The rule's identity: scope, direction, match and text (case and spaces aside). */
const sameIdentity = (a: Pick<S['StatementRule'], 'accountId' | 'kind' | 'match' | 'text'>, b: typeof a) =>
  a.accountId === b.accountId && a.kind === b.kind && a.match === b.match && a.text.toLowerCase() === b.text.toLowerCase();
// eslint-disable-next-line no-control-regex
const CONTROL = /[\u0000-\u001f\u007f-\u009f]/;

/** The rule a request would leave: the fields to check and store (ids may still be unchecked). */
interface RuleShape {
  kind: unknown;
  match: unknown;
  text: unknown;
  accountId: unknown;
  categoryId: unknown;
  transferAccountId: unknown;
}

/** An error answer of one operation, re-issued with its place in the batch. */
async function withIndex(res: Response, index: number, transactionId: number | null): Promise<Response> {
  const body = (await res.json().catch(() => null)) as { error?: { code?: string; message?: string; details?: Record<string, unknown> } } | null;
  const e = body?.error ?? {};
  return error(res.status, e.code ?? 'internal', e.message ?? '', { ...e.details, index, ...(transactionId !== null ? { transactionId } : {}) });
}

export function createExpertMock(deps: ExpertMockDeps) {
  async function batch(h: S['HouseholdDetail'], body: Body, url: URL): Promise<Response> {
    if (!can(h.myRole, 'expert')) return error(403, 'forbidden', 'Ruxsat yoʻq');
    if (new TextEncoder().encode(JSON.stringify(body)).length > MAX_BODY_BYTES) return error(400, 'bad_request', 'Soʻrov juda katta');
    const ops = body.operations;
    if (ops === undefined) return invalid('operations', 'required');
    if (!Array.isArray(ops)) return invalid('operations');
    if (ops.length < 1 || ops.length > MAX_OPERATIONS) return invalid('operations', 'out_of_range');
    const seen = new Set<number>();
    for (const [i, op] of ops.entries()) {
      const field = (name: string, reason?: string) => invalid(`operations.${i}.${name}`, reason);
      if (!isObject(op) || op.op === undefined) return field('op', 'required');
      if (op.op !== 'create' && op.op !== 'update' && op.op !== 'delete') return field('op');
      const create = op.op === 'create';
      if (create && op.id !== undefined) return field('id', 'not_allowed');
      if (!create && op.id === undefined) return field('id', 'required');
      if (!create && !isId(op.id)) return field('id');
      if (create ? op.transaction === undefined : op.transaction !== undefined) return field('transaction', create ? 'required' : 'not_allowed');
      if (create && !isObject(op.transaction)) return field('transaction');
      // A receipt is written through createTransaction only.
      if (create && (op.transaction as Body).receiptRef !== undefined) return field('transaction.receiptRef', 'not_allowed');
      if (create && (op.transaction as Body).receiptItems !== undefined) return field('transaction.receiptItems', 'not_allowed');
      if (op.op === 'update' ? op.patch === undefined : op.patch !== undefined) return field('patch', op.op === 'update' ? 'required' : 'not_allowed');
      if (op.op === 'update' && !isObject(op.patch)) return field('patch');
      if (create && op.expectedUpdatedAt !== undefined) return field('expectedUpdatedAt', 'not_allowed');
      if (op.expectedUpdatedAt !== undefined && (typeof op.expectedUpdatedAt !== 'string' || Number.isNaN(Date.parse(op.expectedUpdatedAt)))) {
        return field('expectedUpdatedAt');
      }
      if (create) continue;
      if (seen.has(op.id as number)) return field('id', 'duplicate');
      seen.add(op.id as number);
    }

    const restore = deps.snapshot(h.id);
    // `expectedUpdatedAt` is compared with the state at the start of the batch (an earlier operation
    // may bump a row it names, e.g. a transfer's fee).
    const versions = new Map(deps.txs(h.id).map((tx) => [tx.id, tx.updatedAt] as const));
    const answers: Response[] = [];
    for (const [i, raw] of ops.entries()) {
      const op = raw as Body;
      let res: Response;
      if (op.op === 'create') {
        const create = op.transaction as Body;
        res = create.type === 'opening' ? deps.opening(h, create) : deps.route(h, '/transactions', 'POST', create, url);
      } else {
        const id = op.id as number;
        const tx = deps.txs(h.id).find((x) => x.id === id);
        if (!tx) {
          restore();
          return error(404, 'not_found', 'Topilmadi', { index: i, transactionId: id });
        }
        // The exact string, as the server compares it (microseconds): a value rebuilt through a
        // JavaScript Date does not match.
        if (typeof op.expectedUpdatedAt === 'string' && op.expectedUpdatedAt !== versions.get(id)) {
          restore();
          return error(409, 'transaction_changed', 'Amal boshqa joyda oʻzgargan', { index: i, transactionId: id });
        }
        res = deps.route(h, `/transactions/${id}`, op.op === 'update' ? 'PATCH' : 'DELETE', op.op === 'update' ? (op.patch as Body) : {}, url);
      }
      if (!res.ok) {
        restore();
        return withIndex(res, i, op.op === 'create' ? null : (op.id as number));
      }
      answers.push(res);
    }

    // Each result is the row as the whole batch left it: null when deleted or gone with its transfer.
    const end = new Map(deps.txs(h.id).map((tx) => [tx.id, tx] as const));
    const results = [];
    for (const [i, res] of answers.entries()) {
      const op = ops[i] as Body;
      const id = res.status === 204 ? (op.id as number) : ((await res.json()) as S['Transaction']).id;
      const tx = end.get(id);
      results.push({ id, transaction: tx ? deps.present(h, tx) : null });
    }
    return json(200, { results });
  }

  /** GET /accounts/{id}/statement — read like any ledger list (the caller has checked the role). */
  function statement(h: S['HouseholdDetail'], rest: string, method: string, url: URL): Response | null {
    const m = /^\/accounts\/(\d+)\/statement$/.exec(rest);
    if (!m || method !== 'GET') return null;
    // The contract's order: the parameters' shape (422), then the account (404), then the range.
    const accountId = Number(m[1]);
    const from = url.searchParams.get('from');
    const to = url.searchParams.get('to');
    if (!from) return invalid('from', 'required');
    if (Number.isNaN(Date.parse(from))) return invalid('from');
    if (!to) return invalid('to', 'required');
    if (Number.isNaN(Date.parse(to))) return invalid('to');
    const account = deps.accounts(h.id).find((a) => a.id === accountId);
    if (!account) return error(404, 'not_found', 'Topilmadi');
    if (Date.parse(to) <= Date.parse(from)) return invalid('to');
    if (Date.parse(to) - Date.parse(from) > MAX_STATEMENT_DAYS * 86_400_000) return invalid('to', 'out_of_range');
    const start = Date.parse(from);
    const end = Date.parse(to);
    let opening = 0;
    const moves: { tx: S['Transaction']; amount: number }[] = [];
    for (const tx of deps.txs(h.id)) {
      const amount = deps.effects(tx).reduce((sum, [id, delta]) => (id === accountId ? sum + delta : sum), 0);
      if (amount === 0 && !deps.effects(tx).some(([id]) => id === accountId)) continue;
      const at = Date.parse(tx.occurredAt);
      if (at < start) opening += amount;
      else if (at < end) moves.push({ tx, amount });
    }
    if (moves.length > MAX_STATEMENT_LINES) return invalid('to', 'out_of_range');
    moves.sort((a, b) => Date.parse(a.tx.occurredAt) - Date.parse(b.tx.occurredAt) || a.tx.id - b.tx.id);
    let balance = opening;
    const lines = moves.map(({ tx, amount }) => {
      balance += amount;
      return { transactionId: tx.id, occurredAt: tx.occurredAt, amountMinor: amount, balanceMinor: balance };
    });
    return json(200, {
      accountId,
      currency: account.currency,
      from: new Date(start).toISOString(),
      to: new Date(end).toISOString(),
      openingBalanceMinor: opening,
      closingBalanceMinor: balance,
      lines,
    });
  }

  /** The fields of a rule as the contract checks them (saveStatementRule; an update checks the rule it would leave). */
  function checkRule(hid: number, r: RuleShape): Response | Omit<S['StatementRule'], 'id' | 'createdAt' | 'updatedAt'> {
    if (r.kind === undefined || r.kind === null) return invalid('kind', 'required');
    if (r.kind !== 'expense' && r.kind !== 'income') return invalid('kind');
    if (r.match === undefined || r.match === null) return invalid('match', 'required');
    if (r.match !== 'exact' && r.match !== 'contains') return invalid('match');
    if (r.text !== undefined && r.text !== null && typeof r.text !== 'string') return invalid('text');
    const text = typeof r.text === 'string' ? storedText(r.text) : '';
    if (!text) return invalid('text', 'required');
    if ([...text].length > MAX_RULE_TEXT) return invalid('text', 'too_long');
    if (CONTROL.test(text)) return invalid('text');
    if (r.match === 'contains' && [...text].length < MIN_CONTAINS_TEXT) return invalid('text', 'too_short');
    for (const field of ['accountId', 'categoryId', 'transferAccountId'] as const) {
      const v = r[field];
      if (v !== undefined && v !== null && !isId(v)) return invalid(field);
    }
    const accountId = (r.accountId as number | null | undefined) ?? null;
    const categoryId = (r.categoryId as number | null | undefined) ?? null;
    const transferAccountId = (r.transferAccountId as number | null | undefined) ?? null;
    // The target: exactly one of the two.
    if (categoryId === null && transferAccountId === null) return invalid('categoryId', 'required');
    if (categoryId !== null && transferAccountId !== null) return invalid('transferAccountId', 'not_allowed');
    const category = categoryId === null ? undefined : deps.categories(hid).find((c) => c.id === categoryId);
    if (categoryId !== null) {
      if (!category) return invalid('categoryId', 'not_found');
      if (category.kind !== r.kind || category.systemKey === 'secret') return invalid('categoryId');
    }
    const accounts = deps.accounts(hid);
    const account = accountId === null ? undefined : accounts.find((a) => a.id === accountId);
    if (accountId !== null && !account) return invalid('accountId', 'not_found');
    // The other side of a transfer depends on whose statement it is.
    if (transferAccountId !== null && accountId === null) return invalid('accountId', 'required');
    const partner = transferAccountId === null ? undefined : accounts.find((a) => a.id === transferAccountId);
    if (transferAccountId !== null) {
      if (!partner) return invalid('transferAccountId', 'not_found');
      if (transferAccountId === accountId) return invalid('transferAccountId');
    }
    if (category?.archived) return error(422, 'archived', 'Toifa arxivlangan', { fields: { categoryId: 'archived' } });
    if (account?.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { accountId: 'archived' } });
    if (partner?.archived) return error(422, 'archived', 'Hisob arxivlangan', { fields: { transferAccountId: 'archived' } });
    if (partner && account && partner.currency !== account.currency) return error(422, 'currency_mismatch', 'Hisoblar valyutasi har xil');
    return { kind: r.kind, match: r.match, text, accountId, categoryId, transferAccountId };
  }

  /** `…/statement-rules` (owner, adult; the caller has turned a child and a foreign household away). */
  function rules(h: S['HouseholdDetail'], rest: string, method: string, body: Body): Response | null {
    const m = /^\/statement-rules(?:\/(\d+))?$/.exec(rest);
    if (!m) return null;
    if (!can(h.myRole, 'expert')) return forbidden();
    const list = deps.rules(h.id);
    const now = deps.clock().toISOString();
    if (m[1] === undefined) {
      if (method === 'GET') return json(200, { items: [...list].sort((a, b) => a.id - b.id) });
      if (method !== 'POST') return null;
      const checked = checkRule(h.id, { kind: body.kind, match: body.match, text: body.text, accountId: body.accountId, categoryId: body.categoryId, transferAccountId: body.transferAccountId });
      if (checked instanceof Response) return checked;
      // The same rule (case and spaces aside): its target is replaced, no second one is made.
      const existing = list.find((r) => sameIdentity(r, checked));
      if (existing) {
        Object.assign(existing, { categoryId: checked.categoryId, transferAccountId: checked.transferAccountId, updatedAt: now });
        return json(200, existing);
      }
      if (list.length >= MAX_RULES) return error(409, 'limit_reached', 'Chegara', { limit: 'statement_rules', max: MAX_RULES });
      const created: S['StatementRule'] = { id: deps.id(), ...checked, createdAt: now, updatedAt: now };
      list.push(created);
      return json(201, created);
    }

    const rule = list.find((r) => r.id === Number(m[1]));
    if (method === 'DELETE') {
      if (!rule) return notFound();
      list.splice(list.indexOf(rule), 1);
      return new Response(null, { status: 204 });
    }
    if (method !== 'PATCH') return null;
    if (!rule) return notFound();
    if (!(['match', 'text', 'accountId', 'categoryId', 'transferAccountId'] as const).some((f) => body[f] !== undefined)) return invalid('body', 'required');
    // A number for one side of the target clears the other; numbers for both are refused by the check.
    const toCategory = typeof body.categoryId === 'number';
    const toTransfer = typeof body.transferAccountId === 'number';
    const given = (field: keyof RuleShape, stored: unknown) => (body[field] !== undefined ? body[field] : stored);
    const checked = checkRule(h.id, {
      kind: rule.kind,
      match: given('match', rule.match),
      text: given('text', rule.text),
      accountId: given('accountId', rule.accountId),
      categoryId: toTransfer && !toCategory ? null : given('categoryId', rule.categoryId),
      transferAccountId: toCategory && !toTransfer ? null : given('transferAccountId', rule.transferAccountId),
    });
    if (checked instanceof Response) return checked;
    const clash = list.find((r) => r.id !== rule.id && sameIdentity(r, checked));
    if (clash) return error(409, 'rule_exists', 'Bunday qoida bor', { ruleId: clash.id });
    Object.assign(rule, checked, { updatedAt: now });
    return json(200, rule);
  }

  return { batch, statement, rules };
}
