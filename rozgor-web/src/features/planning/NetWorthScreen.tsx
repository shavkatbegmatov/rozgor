import { useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { Link, useSearchParams } from 'react-router';
import { ArrowDownLeft, ArrowUpRight, Scale } from 'lucide-react';
import type { NetWorth, NetWorthMonth, NetWorthPosition } from '../../api/types';
import { ScreenHeader } from '../../app/layout';
import { APPROX_TARGET } from '../../lib/approx';
import { formatDay, monthName } from '../../lib/dateLabels';
import { currencyInfo, formatMoney } from '../../lib/money';
import { buttonClass } from '../../ui/buttonClass';
import { Segmented } from '../../ui/controls';
import { ErrorState } from '../../ui/ErrorState';
import { Section } from '../../ui/Section';
import { ACCOUNT_TYPE_LABEL } from '../accounts/grouping';
import { AccountIcon } from '../accounts/AccountIcon';
import { useCurrentHousehold } from '../households/current';
import { useNetWorth } from './api';
import { usePt, type PT } from './i18n';
import {
  approxOf,
  axisLabels,
  barsOf,
  breakdownOf,
  changesOf,
  compactAmount,
  currentPoint,
  fromTop,
  labelStep,
  monthOfPoint,
  NET_WORTH_WINDOWS,
  netOf,
  niceScale,
  parseWindowParam,
  pickCurrency,
  pickMonth,
  positionOf,
  type NetChange,
  type NetWorthBar,
} from './netWorthModel';

const shortMonth = (t: PT, month: number) => t(`plan.month.${month}` as 'plan.month.1');
const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
const yearOfDay = (day: string) => Number(day.slice(0, 4));

/** "Noyabr oxirida" (another year: "2025-yil noyabr oxirida"); today's point: "Bugun, 21-dekabr". */
function pointLabel(t: PT, point: NetWorthMonth, asOf: string): string {
  if (!point.complete) return t('nw.today', { date: formatDay(t, point.date, asOf) });
  const ym = monthOfPoint(point);
  const month = monthName(t, ym.month);
  return capitalize(ym.year === yearOfDay(asOf) ? t('nw.monthEnd', { month }) : t('nw.monthEndYear', { month, year: ym.year }));
}

/** "noyabr oxiridan beri" — the month-end a change is counted from. */
function sinceLabel(t: PT, point: NetWorthMonth, asOf: string): string {
  const ym = monthOfPoint(point);
  const month = monthName(t, ym.month);
  return ym.year === yearOfDay(asOf) ? t('nw.since', { month }) : t('nw.sinceYear', { month, year: ym.year });
}

/** An amount that is added or taken away, with its sign ("+1 500 000 soʻm", "−300 $"); zero carries none. */
function signed(value: bigint, currency: string): string {
  return value > 0n ? `+${formatMoney(value, currency)}` : formatMoney(value, currency);
}

/**
 * «Oila boyligi»: what the household owns at each month-end — its accounts plus what others owe it minus
 * what it owes — per currency (never added up; "≈ soʻm" is an approximate total at the Central Bank
 * rate). Today's figure with its change since last month and since the window's first month, a bar per
 * month, and what a chosen month is made of. Every figure is the server's (`getNetWorth`); the screen
 * arranges them (netWorthModel.ts). URL: ?months=6|12|24 (default 12) &month=YYYY-MM &currency=XXX.
 */
export function NetWorthScreen() {
  const { t } = usePt();
  const { household } = useCurrentHousehold();
  const [params, setParams] = useSearchParams();
  const months = parseWindowParam(params.get('months'));
  const query = useNetWorth(household.id, months);

  const update = (patch: Record<string, string | null>) => {
    const next = new URLSearchParams(params);
    for (const [k, v] of Object.entries(patch)) {
      if (v === null) next.delete(k);
      else next.set(k, v);
    }
    setParams(next, { replace: true });
  };

  const nw = query.data;
  // Another window on its way: the last one stays, dimmed, so the page neither collapses nor jumps.
  const stale = query.isPlaceholderData;

  return (
    <>
      <ScreenHeader title={t('nw.title')} back />
      {query.isError ? (
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      ) : !nw ? (
        <NetWorthSkeleton t={t} />
      ) : nw.currencies.length === 0 ? (
        <EmptyNetWorth t={t} />
      ) : (
        <div aria-busy={stale} className={`transition-opacity ${stale ? 'opacity-50' : ''}`}>
          <Today nw={nw} />
          <div className="mb-4">
            <Segmented
              label={t('an.range')}
              value={String(months)}
              onChange={(v) => update({ months: v })}
              options={NET_WORTH_WINDOWS.map((w) => ({ value: String(w), label: t(`an.range.${w}`) }))}
            />
          </div>
          <Months nw={nw} monthParam={params.get('month')} currencyParam={params.get('currency')} onChange={update} />
          <p className="mb-6 px-4 text-[13px] leading-relaxed text-ink-muted">{t('nw.note')}</p>
        </div>
      )}
    </>
  );
}

// ── Today ──────────────────────────────────────────────────────────────────

/** Today's figure per currency (soʻm first, larger), each with its two changes, and "≈ soʻm" under them. */
function Today({ nw }: { nw: NetWorth }) {
  const { t } = usePt();
  const now = currentPoint(nw)!;
  const approx = approxOf(now);
  const label = t('nw.today', { date: formatDay(t, nw.asOf, nw.asOf) });
  // A region named by its date, not a heading: the chosen month's heading below says "today" too.
  return (
    <section aria-label={label} className="mb-4 rounded-2xl bg-surface px-4 py-4">
      <p className="text-[13px] text-ink-muted">{label}</p>
      <ul className="mt-1 flex flex-col gap-4">
        {nw.currencies.map((currency, i) => {
          const net = netOf(now, currency);
          const { prev, first } = changesOf(nw, currency);
          return (
            <li key={currency} className="min-w-0">
              <p
                className={`${i === 0 ? 'text-[32px]' : 'text-[24px]'} leading-tight font-semibold tracking-tight [overflow-wrap:anywhere] tabular ${net < 0n ? 'text-danger' : ''}`}
              >
                {formatMoney(net, currency)}
              </p>
              {prev || first ? (
                <ul className="mt-2 flex flex-col gap-1.5">
                  {[prev, first].map((change) =>
                    change ? <ChangeLine key={change.since.month} change={change} currency={currency} asOf={nw.asOf} /> : null,
                  )}
                </ul>
              ) : null}
            </li>
          );
        })}
      </ul>
      {approx ? (
        <p className="mt-4 border-t border-line pt-3 text-[13px] text-ink-muted tabular">
          {t('approx.line', { amount: formatMoney(approx.amount, APPROX_TARGET), date: formatDay(t, approx.date, nw.asOf) })}
        </p>
      ) : null}
    </section>
  );
}

const CHIP_TONE = {
  up: 'bg-kind-income-soft text-positive',
  down: 'bg-danger-soft text-danger',
  same: 'bg-surface-muted text-ink-muted',
} as const;

/** "▲ 1 250 000 soʻm · 8%  noyabr oxiridan beri" — said in words for screen readers; colour is never the only cue. */
function ChangeLine({ change, currency, asOf }: { change: NetChange; currency: string; asOf: string }) {
  const { t } = usePt();
  const since = sinceLabel(t, change.since, asOf);
  let chip: string;
  let spoken: string;
  if (change.kind === 'same') {
    chip = t('nw.change.same');
    spoken = t('nw.change.sameLabel', { since });
  } else {
    const amount = formatMoney(change.amount, currency);
    const up = change.kind === 'up';
    chip = t(up ? 'nw.change.up' : 'nw.change.down', { amount });
    if (change.percent !== null) chip += ` · ${t('nw.change.percent', { percent: change.percent })}`;
    spoken =
      change.percent === null
        ? t(up ? 'nw.change.upLabel' : 'nw.change.downLabel', { since, amount })
        : t(up ? 'nw.change.upPercentLabel' : 'nw.change.downPercentLabel', { since, amount, percent: change.percent });
  }
  return (
    <li className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[13px]">
      <span className="sr-only">{spoken}</span>
      <span aria-hidden="true" className={`inline-flex items-center rounded-full px-2 py-0.5 text-[12px] font-medium whitespace-nowrap tabular ${CHIP_TONE[change.kind]}`}>
        {chip}
      </span>
      <span aria-hidden="true" className="text-ink-muted">
        {since}
      </span>
    </li>
  );
}

// ── Months: the chart and the chosen month ─────────────────────────────────

function Months({
  nw,
  monthParam,
  currencyParam,
  onChange,
}: {
  nw: NetWorth;
  monthParam: string | null;
  currencyParam: string | null;
  onChange: (patch: Record<string, string | null>) => void;
}) {
  const { t } = usePt();
  const currency = pickCurrency(nw, currencyParam)!;
  const point = pickMonth(nw, monthParam)!;
  const bars = useMemo(() => barsOf(nw, currency), [nw, currency]);
  const multi = nw.currencies.length > 1;
  const title = multi ? `${t('nw.chart')} · ${currency}` : t('nw.chart');
  const current = currentPoint(nw)!;
  const label = (bar: NetWorthBar) => {
    const amount = formatMoney(bar.value, currency);
    if (!bar.complete) return t('nw.barCurrent', { month: capitalize(monthName(t, bar.month.month)), amount });
    return t('nw.bar', { label: pointLabel(t, nw.months.find((m) => m.month === bar.key)!, nw.asOf), amount });
  };

  return (
    <>
      <Section title={title} footer={t('nw.chartHint')}>
        {multi ? (
          <div className="px-3 pt-3">
            <Segmented label={t('nw.currency')} value={currency} onChange={(c) => onChange({ currency: c })} options={nw.currencies.map((c) => ({ value: c, label: c }))} />
          </div>
        ) : null}
        <div className="px-4 pt-3" aria-live="polite">
          <p className="text-[13px] text-ink-muted">{pointLabel(t, point, nw.asOf)}</p>
          <p className={`text-[22px] leading-tight font-semibold tracking-tight [overflow-wrap:anywhere] tabular ${netOf(point, currency) < 0n ? 'text-danger' : ''}`}>
            {formatMoney(netOf(point, currency), currency)}
          </p>
        </div>
        <NetWorthChart bars={bars} currency={currency} selected={point.month} title={title} label={label} onSelect={(key) => onChange({ month: key })} />
        <p className="flex items-center gap-2 px-4 pb-3 text-[12px] text-ink-muted">
          <span
            aria-hidden="true"
            className="inline-block size-3 shrink-0 rounded-[3px] border border-accent"
            style={{ backgroundImage: 'repeating-linear-gradient(135deg, var(--accent) 0 1.5px, transparent 1.5px 4px)' }}
          />
          {t('nw.legendCurrent', { month: capitalize(monthName(t, monthOfPoint(current).month)) })}
        </p>
      </Section>

      <Composition nw={nw} point={point} />
    </>
  );
}

// ── The chart ──────────────────────────────────────────────────────────────

/** The element's width, followed as it changes (jsdom has no layout: `fallback`). */
function useWidth(fallback: number) {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(fallback);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => setWidth(el.clientWidth || fallback);
    measure();
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(measure) : null;
    observer?.observe(el);
    return () => observer?.disconnect();
  }, [fallback]);
  return [ref, width] as const;
}

const PLOT_TOP = 14;
const PLOT_HEIGHT = 156;
const LABELS = 36;
const HEIGHT = PLOT_TOP + PLOT_HEIGHT + LABELS;
const RIGHT = 6;

/** A bar from the zero line to `valueY`, its far end rounded (the top of a positive bar, the bottom of a negative one). */
function barPath(x: number, width: number, valueY: number, zeroY: number, negative: boolean): string {
  let height = Math.abs(zeroY - valueY);
  if (height < 2) height = 2; // a non-zero amount is never invisible
  const far = negative ? zeroY + height : zeroY - height;
  const r = Math.min(4, width / 3, height);
  const [x1, x2] = [x, x + width];
  if (!negative) {
    return `M${x1},${zeroY} L${x1},${far + r} Q${x1},${far} ${x1 + r},${far} L${x2 - r},${far} Q${x2},${far} ${x2},${far + r} L${x2},${zeroY} Z`;
  }
  return `M${x1},${zeroY} L${x2},${zeroY} L${x2},${far - r} Q${x2},${far} ${x2 - r},${far} L${x1 + r},${far} Q${x1},${far} ${x1},${far - r} Z`;
}

/**
 * Net per month as SVG bars around a zero line (negative months below it), with rounded axis ticks. The
 * current month — not over yet — is hatched; the chosen month is highlighted. The bars are buttons laid
 * over the drawing: one tab stop, ← → Home End move between months.
 */
function NetWorthChart({
  bars,
  currency,
  selected,
  title,
  label,
  onSelect,
}: {
  bars: NetWorthBar[];
  currency: string;
  selected: string;
  title: string;
  label: (bar: NetWorthBar) => string;
  onSelect: (key: string) => void;
}) {
  const { t } = usePt();
  const [ref, width] = useWidth(320);
  const buttons = useRef<(HTMLButtonElement | null)[]>([]);
  const patternId = `nw-hatch-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;

  const scale = useMemo(() => niceScale(bars.map((b) => b.value), 10n ** BigInt(currencyInfo(currency).exponent)), [bars, currency]);
  const ticks = scale.ticks.map((v) => ({ value: v, text: compactAmount(t, v, currency) }));
  const gutter = Math.min(76, Math.max(30, Math.max(...ticks.map((x) => x.text.length)) * 6.2 + 10));
  const x0 = gutter;
  const plotWidth = Math.max(1, width - RIGHT - x0);
  const column = plotWidth / Math.max(1, bars.length);
  const barWidth = Math.min(28, Math.max(3, column * 0.6));
  const y = (v: bigint) => PLOT_TOP + PLOT_HEIGHT * fromTop(v, scale);
  const lineY = (v: bigint) => Math.round(y(v)) + 0.5; // a 1 px line on the pixel grid
  const zeroY = y(0n);
  const labels = axisLabels(bars, labelStep(bars.length, plotWidth));
  const index = Math.max(0, bars.findIndex((b) => b.key === selected));

  const move = (event: KeyboardEvent<HTMLButtonElement>, i: number) => {
    const to = { ArrowLeft: i - 1, ArrowRight: i + 1, Home: 0, End: bars.length - 1 }[event.key];
    if (to === undefined) return;
    event.preventDefault();
    const target = Math.max(0, Math.min(bars.length - 1, to));
    onSelect(bars[target]!.key);
    buttons.current[target]?.focus();
  };

  return (
    <div ref={ref} className="relative mx-2 mt-2 mb-1" style={{ height: HEIGHT }}>
      <svg width={width} height={HEIGHT} viewBox={`0 0 ${width} ${HEIGHT}`} className="block" aria-hidden="true" focusable="false">
        <defs>
          <pattern id={`${patternId}-up`} width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <rect width="1.6" height="5" className="fill-accent" />
          </pattern>
          <pattern id={`${patternId}-down`} width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <rect width="1.6" height="5" className="fill-danger" />
          </pattern>
        </defs>

        {/* The chosen month */}
        <rect x={x0 + index * column + 1} y={PLOT_TOP - 8} width={Math.max(0, column - 2)} height={PLOT_HEIGHT + LABELS + 4} rx={8} className="fill-selected" />

        {/* Ticks */}
        {ticks.map((tick) => (
          <g key={String(tick.value)}>
            <line
              x1={x0}
              x2={width - RIGHT}
              y1={lineY(tick.value)}
              y2={lineY(tick.value)}
              className={tick.value === 0n ? 'stroke-ink-muted' : 'stroke-line'}
              strokeOpacity={tick.value === 0n ? 0.55 : 1}
              strokeWidth={1}
            />
            <text x={x0 - 8} y={y(tick.value)} dy="0.32em" textAnchor="end" fontSize={11} className="fill-ink-muted tabular">
              {tick.text}
            </text>
          </g>
        ))}

        {/* Bars */}
        {bars.map((bar, i) => {
          if (bar.value === 0n) return null;
          const negative = bar.value < 0n;
          const x = x0 + i * column + (column - barWidth) / 2;
          const d = barPath(x, barWidth, y(bar.value), zeroY, negative);
          const active = i === index;
          if (!bar.complete) {
            return (
              <path
                key={bar.key}
                d={d}
                fill={`url(#${patternId}-${negative ? 'down' : 'up'})`}
                className={negative ? 'stroke-danger' : 'stroke-accent'}
                strokeWidth={1.25}
                strokeOpacity={active ? 1 : 0.6}
              />
            );
          }
          return <path key={bar.key} d={d} className={negative ? 'fill-danger' : 'fill-accent'} fillOpacity={active ? 1 : 0.42} />;
        })}

        {/* Months */}
        {bars.map((bar, i) => {
          if (!labels[i]!.name) return null;
          const cx = x0 + i * column + column / 2;
          const active = i === index;
          return (
            <g key={bar.key}>
              <text x={cx} y={PLOT_TOP + PLOT_HEIGHT + 16} textAnchor="middle" fontSize={11} className={active ? 'fill-ink font-semibold' : 'fill-ink-muted'}>
                {shortMonth(t, bar.month.month)}
              </text>
              {labels[i]!.year ? (
                <text x={cx} y={PLOT_TOP + PLOT_HEIGHT + 29} textAnchor="middle" fontSize={10} className="fill-ink-muted tabular">
                  {bar.month.year}
                </text>
              ) : null}
            </g>
          );
        })}
      </svg>

      <div role="group" aria-label={title} className="absolute inset-0">
        {bars.map((bar, i) => {
          const active = i === index;
          return (
            <button
              key={bar.key}
              ref={(el) => {
                buttons.current[i] = el;
              }}
              type="button"
              aria-pressed={active}
              aria-label={label(bar)}
              tabIndex={active ? 0 : -1}
              onClick={() => onSelect(bar.key)}
              onKeyDown={(e) => move(e, i)}
              className="absolute top-0 bottom-0 rounded-lg hover:bg-ink/5 focus-visible:outline-offset-[-2px]"
              style={{ left: x0 + i * column, width: column }}
            />
          );
        })}
      </div>
    </div>
  );
}

// ── What the chosen month is made of ───────────────────────────────────────

const someValue = (p: NetWorthPosition) =>
  p.accountsMinor !== 0 || p.receivableMinor !== 0 || p.payableMinor !== 0 || Object.values(p.byType).some((v) => v !== 0);

/** Per currency: the accounts by type, what is owed to us and by us, and the total; "≈ soʻm" for the month after them. */
function Composition({ nw, point }: { nw: NetWorth; point: NetWorthMonth }) {
  const { t } = usePt();
  const multi = nw.currencies.length > 1;
  const positions = nw.currencies.map((c) => positionOf(point, c)).filter((p): p is NetWorthPosition => p !== undefined && someValue(p));
  const approx = approxOf(point);
  return (
    <>
      <div className="mt-2 mb-3 px-1">
        <h2 className="text-[18px] font-semibold">{pointLabel(t, point, nw.asOf)}</h2>
        {point.complete ? <p className="text-[13px] text-ink-muted">{formatDay(t, point.date, nw.asOf)}</p> : null}
      </div>
      {positions.length === 0 ? (
        <Section>
          <p className="px-4 py-4 text-ink-muted">{t('nw.empty')}</p>
        </Section>
      ) : (
        positions.map((p) => <Parts key={p.currency} position={p} title={multi ? `${t('nw.breakdown')} · ${p.currency}` : t('nw.breakdown')} />)
      )}
      {approx ? (
        <p className="-mt-4 mb-6 px-4 text-[13px] text-ink-muted tabular">
          {t('approx.line', { amount: formatMoney(approx.amount, APPROX_TARGET), date: formatDay(t, approx.date, nw.asOf) })}
        </p>
      ) : null}
    </>
  );
}

function Parts({ position, title }: { position: NetWorthPosition; title: string }) {
  const { t } = usePt();
  const { currency } = position;
  const parts = breakdownOf(position);
  // Hairlines between rows start after the icon, as in the accounts list.
  const row =
    "relative flex min-h-14 items-center gap-3 px-4 py-2.5 [&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']";
  return (
    <Section title={title}>
      <ul>
        {parts.types.map(({ type, amount }) => (
          <li key={type} className={row}>
            <AccountIcon type={type} size={36} />
            <span className="min-w-0 flex-1 truncate">{t(ACCOUNT_TYPE_LABEL[type])}</span>
            <span className={`shrink-0 font-medium tabular whitespace-nowrap ${amount < 0n ? 'text-danger' : ''}`}>{formatMoney(amount, currency)}</span>
          </li>
        ))}
        {parts.types.length === 0 ? (
          <li className={row}>
            <AccountIcon type="other" size={36} />
            <span className="min-w-0 flex-1 truncate">{t('nw.accounts')}</span>
            <span className="shrink-0 font-medium tabular whitespace-nowrap">{formatMoney(0, currency)}</span>
          </li>
        ) : null}
        {parts.receivable !== 0n ? (
          <li className={row}>
            <DebtIcon kind="in" />
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="leading-snug">{t('nw.receivable')}</span>
              <span className="text-[13px] leading-snug text-ink-muted">{t('nw.receivableHint')}</span>
            </span>
            <span className="shrink-0 font-medium text-positive tabular whitespace-nowrap">{signed(parts.receivable, currency)}</span>
          </li>
        ) : null}
        {parts.payable !== 0n ? (
          <li className={row}>
            <DebtIcon kind="out" />
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="leading-snug">{t('nw.payable')}</span>
              <span className="text-[13px] leading-snug text-ink-muted">{t('nw.payableHint')}</span>
            </span>
            <span className="shrink-0 font-medium text-danger tabular whitespace-nowrap">{signed(-parts.payable, currency)}</span>
          </li>
        ) : null}
        <li className="flex min-h-14 items-center gap-3 border-t border-line bg-surface-muted/50 px-4 py-3">
          <span className="min-w-0 flex-1 truncate font-semibold">{t('nw.net')}</span>
          <span className={`shrink-0 text-[17px] font-semibold tabular whitespace-nowrap ${parts.net < 0n ? 'text-danger' : ''}`}>{formatMoney(parts.net, currency)}</span>
        </li>
      </ul>
    </Section>
  );
}

function DebtIcon({ kind }: { kind: 'in' | 'out' }) {
  const Icon = kind === 'in' ? ArrowDownLeft : ArrowUpRight;
  return (
    <span
      className={`inline-flex size-9 shrink-0 items-center justify-center rounded-full ${kind === 'in' ? 'bg-kind-income-soft text-positive' : 'bg-danger-soft text-danger'}`}
    >
      <Icon size={18} aria-hidden="true" />
    </span>
  );
}

// ── Empty and loading ──────────────────────────────────────────────────────

function EmptyNetWorth({ t }: { t: PT }) {
  return (
    <Section>
      <div className="flex flex-col items-center gap-2 px-6 py-10 text-center">
        <span className="mb-1 inline-flex size-12 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
          <Scale size={24} aria-hidden="true" />
        </span>
        <p className="font-medium">{t('nw.empty')}</p>
        <p className="max-w-xs text-[14px] text-ink-muted">{t('nw.emptyHint')}</p>
        <Link to="/accounts" className={buttonClass('secondary', false, 'mt-3')}>
          {t('nw.emptyAction')}
        </Link>
      </div>
    </Section>
  );
}

/** The page's shape while the first answer is on its way: today's card, the window switch, the chart. */
function NetWorthSkeleton({ t }: { t: PT }) {
  const block = 'rounded-lg bg-surface-muted';
  return (
    <div role="status" aria-label={t('common.loading')} className="motion-safe:animate-pulse">
      <div className="mb-4 rounded-2xl bg-surface px-4 py-4" aria-hidden="true">
        <div className={`h-3.5 w-32 ${block}`} />
        <div className={`mt-3 h-8 w-56 ${block}`} />
        <div className={`mt-3 h-5 w-64 max-w-full ${block}`} />
        <div className={`mt-2 h-5 w-52 max-w-full ${block}`} />
      </div>
      <div className={`mb-4 h-12 rounded-xl ${block}`} aria-hidden="true" />
      <div className="mb-6 rounded-2xl bg-surface px-4 pt-4 pb-3" aria-hidden="true">
        <div className={`h-3.5 w-28 ${block}`} />
        <div className={`mt-2 h-6 w-44 ${block}`} />
        <div className="mt-4 flex h-40 items-end gap-1.5 pl-10">
          {[46, 52, 50, 58, 55, 63, 60, 68, 66, 72, 70, 78].map((h, i) => (
            <div key={i} className={`flex-1 rounded-t-md bg-surface-muted`} style={{ height: `${h}%` }} />
          ))}
        </div>
      </div>
    </div>
  );
}
