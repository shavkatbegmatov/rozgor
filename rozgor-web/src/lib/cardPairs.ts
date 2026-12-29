/**
 * Money moved between two cards, found by its two messages: the same amount out on one card and in on
 * another within two minutes. Rows that could be each other's sides are taken together: they are pairs
 * only when they are all of two cards, as many out as in. The bot has the same rule (pairHalves in
 * rozgor-api/internal/bot/bank_moves.go). Used by the statement tool (ownMoves.ts) and by a paste of
 * several bank messages (features/smart).
 */

/** The two messages of one move come this close. */
export const MOVE_MS = 2 * 60_000;

/** A card's operation: its place in the caller's list, its time, and the money in (+) or out (−). */
export interface Side {
  source: number;
  at: number;
  delta: bigint;
}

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
