/**
 * «Oila boyligi» (`getNetWorth`) in the in-memory API fake: the contract's rule as a pure function over
 * plain rows, so the mock (mockPlanning.ts) and its tests share it. Loaded only with mock.ts, so it
 * never reaches a production bundle.
 *
 * The rule (docs/openapi.yaml, getNetWorth):
 * - one point per calendar month of the window (household zone), oldest first: a past month at the end
 *   of its last day, the current month at the end of today (`complete: false`); entries dated after
 *   today are in no point;
 * - per currency, never added across currencies: every account's entries (archived, children's
 *   wallets, gap and goal accounts included), split by the account's type; lent external debts
 *   (`receivableMinor`) and borrowed ones (`payableMinor`, positive while we owe); internal debts
 *   are not money of the household and are not counted;
 * - `currencies`: those with a non-zero component at some point of the window, UZS first, then A–Z;
 *   every point lists exactly these, in this order (zeros included);
 * - `rates`: the latest Central Bank day not after the point, for the currencies non-zero at that
 *   point other than UZS that have a rate; no rates at all → `ratesDate: null`, `rates: {}`.
 * Arithmetic is BigInt; the answer carries plain numbers, as JSON does.
 */
import { shiftDay, shiftMonth, type YearMonth } from '../lib/dates';
import type { components } from './schema';

type S = components['schemas'];

/** Contract (`months`): 1–24, 12 when not given. */
export const NET_WORTH_MONTHS = { min: 1, max: 24, fallback: 12 } as const;

/** Where an amount sits: an account of this type, or a lent / borrowed external debt. */
export type NetWorthPart = S['AccountType'] | 'receivable' | 'payable';

/**
 * One amount as getNetWorth reads it: the local day (household zone) of its transaction, the currency
 * and where it sits. For an account — the entry's effect on the balance; for a debt — its change of
 * what is owed (`debtDeltaMinor`: positive when more is owed, for a lent and a borrowed debt alike).
 */
export interface NetWorthRow {
  day: string;
  currency: string;
  part: NetWorthPart;
  amountMinor: number;
}

export interface NetWorthInput {
  rows: readonly NetWorthRow[];
  /** Today, local day key (YYYY-MM-DD, household zone). */
  today: string;
  months: number;
  /** The latest Central Bank rates published on or before `day` (soʻm per unit, decimal strings); null when there are none. */
  ratesOn: (day: string) => { date: string; rates: Readonly<Record<string, string>> } | null;
}

/** Go's int on the server: a number beyond it does not parse at all. */
const INT64_MAX = 2n ** 63n - 1n;

/**
 * `?months=` → the window, or the contract's reason for a 422 (`months: invalid | out_of_range`).
 * Absent — the default; given, it must be an integer (an empty one is not), as Go's Atoi reads it.
 */
export function parseNetWorthMonths(raw: string | null): number | 'invalid' | 'out_of_range' {
  if (raw === null) return NET_WORTH_MONTHS.fallback;
  if (!/^[+-]?\d+$/.test(raw)) return 'invalid';
  const n = BigInt(raw);
  if (n > INT64_MAX || n < -INT64_MAX - 1n) return 'invalid'; // Atoi: out of int's range
  return n >= BigInt(NET_WORTH_MONTHS.min) && n <= BigInt(NET_WORTH_MONTHS.max) ? Number(n) : 'out_of_range';
}


const TYPES = ['cash', 'card', 'deposit', 'ewallet', 'other'] as const satisfies readonly S['AccountType'][];
const PARTS: readonly NetWorthPart[] = [...TYPES, 'receivable', 'payable'];

type Totals = Record<NetWorthPart, bigint>;
const zero = (): Totals => ({ cash: 0n, card: 0n, deposit: 0n, ewallet: 0n, other: 0n, receivable: 0n, payable: 0n });
const nonZero = (t: Totals | undefined) => t !== undefined && PARTS.some((p) => t[p] !== 0n);

const pad2 = (n: number) => String(n).padStart(2, '0');
const monthKeyOf = (ym: YearMonth) => `${ym.year}-${pad2(ym.month)}`;
/** The last day of a calendar month. */
const lastDayOf = (ym: YearMonth) => shiftDay(`${monthKeyOf(shiftMonth(ym, 1))}-01`, -1);

/** UZS first, then alphabetically. */
export function orderNetWorthCurrencies(currencies: Iterable<string>): string[] {
  return [...new Set(currencies)].sort((a, b) => (a === 'UZS' ? -1 : b === 'UZS' ? 1 : a < b ? -1 : a > b ? 1 : 0));
}

export function netWorth({ rows, today, months, ratesOn }: NetWorthInput): S['NetWorth'] {
  const now: YearMonth = { year: Number(today.slice(0, 4)), month: Number(today.slice(5, 7)) };
  const points = Array.from({ length: months }, (_, i) => {
    const ym = shiftMonth(now, i - (months - 1));
    const complete = i < months - 1;
    return { month: monthKeyOf(ym), date: complete ? lastDayOf(ym) : today, complete };
  });

  // One sweep over the rows in day order: each point is the running total up to its day.
  const sorted = [...rows].sort((a, b) => (a.day < b.day ? -1 : a.day > b.day ? 1 : 0));
  const running = new Map<string, Totals>();
  let next = 0;
  const snapshots = points.map((point) => {
    for (; next < sorted.length && sorted[next]!.day <= point.date; next++) {
      const row = sorted[next]!;
      let totals = running.get(row.currency);
      if (!totals) running.set(row.currency, (totals = zero()));
      totals[row.part] += BigInt(row.amountMinor);
    }
    return new Map([...running].map(([currency, t]) => [currency, { ...t }]));
  });

  const currencies = orderNetWorthCurrencies(snapshots.flatMap((s) => [...s].filter(([, t]) => nonZero(t)).map(([c]) => c)));

  return {
    asOf: today,
    currencies,
    months: points.map((point, i): S['NetWorthMonth'] => {
      const snapshot = snapshots[i]!;
      const found = ratesOn(point.date);
      const rates: Record<string, string> = {};
      if (found) {
        for (const currency of currencies) {
          const rate = found.rates[currency];
          if (currency !== 'UZS' && rate !== undefined && nonZero(snapshot.get(currency))) rates[currency] = rate;
        }
      }
      return {
        month: point.month,
        date: point.date,
        complete: point.complete,
        ratesDate: found?.date ?? null,
        rates,
        positions: currencies.map((currency) => {
          const t = snapshot.get(currency) ?? zero();
          const accounts = TYPES.reduce((sum, type) => sum + t[type], 0n);
          return {
            currency,
            netMinor: Number(accounts + t.receivable - t.payable),
            accountsMinor: Number(accounts),
            receivableMinor: Number(t.receivable),
            payableMinor: Number(t.payable),
            byType: { cash: Number(t.cash), card: Number(t.card), deposit: Number(t.deposit), ewallet: Number(t.ewallet), other: Number(t.other) },
          };
        }),
      };
    }),
  };
}
