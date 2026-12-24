/**
 * "Bank koʻchirmasi", money moved between the household's own cards, found in a bank bot's chat: the
 * chat holds every card's operations, a sheet per card, so both sides of such a move are in one file.
 * Pure. It only finds; a row becomes a transfer when the user says so (plan.ts: never by a guess).
 *
 *   why       the bank names a card move by the payment service, the same name as on ordinary spending
 *             through it, so neither history nor a note rule can tell the two apart. The other side can.
 *   pair      money out on one card and the same amount in on another within two minutes. Rows that
 *             could be each other's sides are taken together: they are pairs only when they are all of
 *             two cards, as many out as in. Anything else (one payment out, two cards that received as
 *             much) is left to the user — which of them is the other side, nothing says.
 *   account   a card is the active account in the statement's currency whose last four digits it has,
 *             when there is just one. Pairs with a card nobody claims are counted, card by card.
 *   written   the other side may be in the app already, as an operation of its own (that card's
 *             statement was entered first, or the bot wrote it). A transfer would count the money there
 *             twice, so such a row is not offered, only counted. "In the app" is what that card's own
 *             review would call matched. A move already written as a transfer never gets here: the
 *             row itself is matched then, not new.
 */
import type { Account } from '../../../../api/types';
import type { TableSheet } from '../files/readTable';
import { initialLayout } from './layout';
import type { NewRowPlan } from './plan';
import { review, type ReviewInput } from './review';
import { isLive, parseStatement, type LiveRow, type ParsedStatement } from './rows';
import { isTransferPartner, sameTarget, transferTarget, type Target } from './targets';

/** The two messages of one move come this close. */
export const MOVE_MS = 2 * 60_000;

type Side = Pick<LiveRow, 'source' | 'at' | 'delta'>;

export interface CardPair {
  /** This statement's row. */
  source: number;
  /** The other card, by its place in the list given, and its row. */
  card: number;
  other: number;
  /** When the other side happened. */
  at: number;
}

/** The pairs of `own` rows with the rows of the file's other cards. */
export function cardPairs(own: readonly Side[], others: readonly (readonly Side[])[]): CardPair[] {
  interface Node extends Side {
    card: number;
  }
  const byAmount = new Map<bigint, { out: Node[]; in: Node[] }>();
  [own, ...others].forEach((rows, i) => {
    for (const r of rows) {
      const amount = r.delta < 0n ? -r.delta : r.delta;
      let group = byAmount.get(amount);
      if (!group) byAmount.set(amount, (group = { out: [], in: [] }));
      group[r.delta < 0n ? 'out' : 'in'].push({ source: r.source, at: r.at, delta: r.delta, card: i - 1 });
    }
  });
  const byTime = (x: Node, y: Node) => x.at - y.at || x.card - y.card || x.source - y.source;
  const pairs: CardPair[] = [];
  for (const group of byAmount.values()) {
    if (group.out.length === 0 || group.in.length === 0) continue;
    // Who may be whose other side; the rows reached from one another are decided together.
    const near = new Map<Node, Node[]>();
    const link = (a: Node, b: Node) => {
      const list = near.get(a);
      if (list) list.push(b);
      else near.set(a, [b]);
    };
    group.out.sort(byTime);
    group.in.sort(byTime);
    let from = 0;
    for (const o of group.out) {
      while (from < group.in.length && group.in[from]!.at < o.at - MOVE_MS) from++;
      for (let i = from; i < group.in.length && group.in[i]!.at <= o.at + MOVE_MS; i++) {
        const n = group.in[i]!;
        if (n.card === o.card) continue;
        link(o, n);
        link(n, o);
      }
    }
    const seen = new Set<Node>();
    for (const start of near.keys()) {
      if (seen.has(start)) continue;
      const together: Node[] = [];
      const queue = [start];
      seen.add(start);
      for (let node = queue.pop(); node; node = queue.pop()) {
        together.push(node);
        for (const next of near.get(node)!) {
          if (seen.has(next)) continue;
          seen.add(next);
          queue.push(next);
        }
      }
      const out = together.filter((n) => n.delta < 0n).sort(byTime);
      const into = together.filter((n) => n.delta > 0n).sort(byTime);
      if (out.length !== into.length || new Set(together.map((n) => n.card)).size !== 2) continue;
      out.forEach((o, i) => {
        const n = into[i]!;
        const [mine, other] = o.card === -1 ? [o, n] : [n, o];
        if (mine.card === -1) pairs.push({ source: mine.source, card: other.card, other: other.source, at: other.at });
      });
    }
  }
  return pairs.sort((x, y) => x.source - y.source);
}

/** Another card of the chat, read as its own statement would open. */
export interface OtherCard {
  card: string | null;
  parsed: ParsedStatement;
}

export function otherCards(sheets: readonly TableSheet[], current: number, ctx: Parameters<typeof parseStatement>[2]): OtherCard[] {
  if (!sheets[current]?.chat) return [];
  return sheets.flatMap((sheet, i) => {
    if (i === current || !sheet.chat) return [];
    const settings = {
      ...initialLayout(sheet.rows),
      dayOrder: null,
      sign: 'negativeExpense' as const,
      edits: new Map(),
      excluded: new Set<number>(),
      flipped: new Set<number>(),
      typeWords: new Map(),
    };
    return [{ card: sheet.chat.card, parsed: parseStatement(sheet.rows, settings, ctx) }];
  });
}

/** Rows a pair can be made of: none without times (the time column was unset), as there is no "within two minutes". */
export const timedRows = (parsed: ParsedStatement): LiveRow[] => (parsed.timed ? parsed.rows.filter(isLive) : []);

export interface OwnMove {
  /** The account of the other side, and when it happened there. */
  accountId: number;
  at: number;
}

export interface OwnMoves {
  /** By this statement's row. */
  moves: ReadonlyMap<number, OwnMove>;
  /** Rows whose other side is in the app as an operation of its own. */
  written: ReadonlyMap<number, OwnMove>;
  /** Rows whose other side is on a card no account claims. */
  unclaimed: readonly { card: string; count: number }[];
}

export const NO_MOVES: OwnMoves = { moves: new Map(), written: new Map(), unclaimed: [] };

/** The account a card of the chat is (undefined: none, or more than one). */
export function accountOfCard(card: string | null, accounts: readonly Account[], statement: Pick<Account, 'id' | 'currency'>): Account | undefined {
  if (card === null) return undefined;
  const found = accounts.filter((a) => a.cardLast4 === card && !a.archived && a.currency === statement.currency);
  return found.length === 1 && isTransferPartner(found[0], statement) ? found[0] : undefined;
}

/** What the pairs mean for the statement's new rows. */
export function ownMoves(
  pairs: readonly CardPair[],
  cards: readonly OtherCard[],
  fresh: readonly { source: number }[],
  accounts: readonly Account[],
  statement: Pick<Account, 'id' | 'currency' | 'cardLast4'>,
  base: Pick<ReviewInput, 'period' | 'rows' | 'window' | 'timezone' | 'myMemberId'>,
): OwnMoves {
  if (pairs.length === 0) return NO_MOVES;
  const isFresh = new Set(fresh.map((r) => r.source));
  const wanted = pairs.filter((p) => isFresh.has(p.source));
  const moves = new Map<number, OwnMove>();
  const written = new Map<number, OwnMove>();
  const unclaimed: { card: string; count: number }[] = [];
  cards.forEach(({ card, parsed }, i) => {
    const mine = wanted.filter((p) => p.card === i);
    if (mine.length === 0) return;
    const account = accountOfCard(card, accounts, statement);
    if (!account) {
      if (card !== null && card !== statement.cardLast4) unclaimed.push({ card, count: mine.length });
      return;
    }
    const there = review({ ...base, parsed, accountId: account.id, rejected: new Set(), decisions: new Map(), filled: new Set(), fillNote: '' });
    const loaded = new Set(there.inPeriod.map((r) => r.source));
    const matched = new Set(there.matches.map((m) => m.source));
    for (const p of mine) {
      // Past the edge of the period: whether the app has it cannot be told.
      if (!loaded.has(p.other)) continue;
      (matched.has(p.other) ? written : moves).set(p.source, { accountId: account.id, at: p.at });
    }
  });
  return { moves, written, unclaimed };
}

export interface MoveOffer {
  /** Rows to be marked: checked, not picked by hand, and not that transfer already. */
  pending: number[];
  /** Rows marked (by the offer or by hand). */
  marked: number[];
  /** Both together, account by account, the most rows first; what went there and what came from there. */
  accounts: { accountId: number; count: number; out: bigint; in: bigint }[];
}

/** Where the offer stands: what is still to be marked, and what is. */
export function moveOffer(moves: OwnMoves['moves'], rows: readonly LiveRow[], plans: readonly NewRowPlan[], picks: ReadonlyMap<number, Target>, skipped: ReadonlySet<number>): MoveOffer {
  const offer: MoveOffer = { pending: [], marked: [], accounts: [] };
  const sums = new Map<number, MoveOffer['accounts'][number]>();
  plans.forEach((plan, i) => {
    const move = moves.get(plan.source);
    if (!move || skipped.has(plan.source)) return;
    if (sameTarget(plan.target, transferTarget(move.accountId))) offer.marked.push(plan.source);
    else if (!picks.has(plan.source)) offer.pending.push(plan.source);
    else return; // The user named something else for this very row.
    let sum = sums.get(move.accountId);
    if (!sum) sums.set(move.accountId, (sum = { accountId: move.accountId, count: 0, out: 0n, in: 0n }));
    sum.count++;
    sum[plan.kind === 'expense' ? 'out' : 'in'] += rows[i]!.delta;
  });
  offer.accounts = [...sums.values()].sort((a, b) => b.count - a.count || a.accountId - b.accountId);
  return offer;
}

/** The row picks with the pending rows marked. */
export function markMoves(picks: ReadonlyMap<number, Target>, moves: OwnMoves['moves'], sources: readonly number[]): Map<number, Target> {
  const next = new Map(picks);
  for (const source of sources) next.set(source, transferTarget(moves.get(source)!.accountId));
  return next;
}
