import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { ChevronRight, RotateCw } from 'lucide-react';
import { useSpendingForecast } from '../../api/planning';
import type { ForecastCurrency } from '../../api/types';
import { formatDay } from '../../lib/dateLabels';
import { formatMoney } from '../../lib/money';
import { Button } from '../../ui/Button';
import { Row, Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { basisNotes, forecastBar, paymentRows, type ForecastBar } from './forecastDetail';
import { approxMinor, forecastVerdict, type ForecastVerdict } from './forecastModel';
import { usePt, type PT } from './i18n';

/**
 * «Oy oxiri prognozi» on the Budgets screen (current month only): per currency, where the month is
 * heading and of what it is made — spent, the pace for the days left, the known payments still due —
 * against the general limit when there is one. Read-only: nothing here writes or blocks anything.
 * Nothing while it loads; a failure is one quiet line with a retry.
 */
export function ForecastSection() {
  const { t } = usePt();
  const { household } = useCurrentHousehold();
  const query = useSpendingForecast(household.id);
  if (query.isError) {
    return (
      <Section title={t('forecast.title')}>
        <Row>
          <span className="flex-1 text-[14px] text-ink-muted">{t('forecast.error')}</span>
          <Button variant="ghost" icon={<RotateCw size={16} aria-hidden="true" />} onClick={() => void query.refetch()}>
            {t('common.retry')}
          </Button>
        </Row>
      </Section>
    );
  }
  if (!query.data || query.data.currencies.length === 0) return null;
  const { currencies, today, daysLeft } = query.data;
  const footer = basisNotes(currencies)
    .map((n) => (n.currency === null ? basisText(t, n.basis) : t('forecast.basis.in', { currency: n.currency, text: basisText(t, n.basis) })))
    .join(' ');
  return currencies.map((c, i) => (
    <Section
      key={c.currency}
      title={currencies.length > 1 ? t('forecast.titleIn', { currency: c.currency }) : t('forecast.title')}
      footer={i === currencies.length - 1 ? footer : undefined}
    >
      <ForecastCard forecast={c} today={today} daysLeft={daysLeft} />
    </Section>
  ));
}

function basisText(t: PT, basis: ForecastCurrency['basis']): string {
  return basis === 'history' ? t('forecast.basis.history') : t('forecast.basis.month');
}

type Tone = { spent: string; pace: string; upcoming: string };

/**
 * The bar's three parts and their legend dots share these tones. What is spent turns red only once it is
 * past the limit itself (as on Home's bar); the projected parts turn red when the projection is.
 */
function toneOf(c: ForecastCurrency, verdict: ForecastVerdict | null): Tone {
  const spentOver = c.budgetMinor !== null && BigInt(c.spentMinor) > BigInt(c.budgetMinor);
  const over = verdict?.kind === 'over';
  return {
    spent: spentOver ? 'bg-danger' : 'bg-accent',
    pace: over ? 'bg-danger/50' : 'bg-accent/50',
    upcoming: over ? 'bg-danger/25' : 'bg-accent/25',
  };
}

function ForecastCard({ forecast: c, today, daysLeft }: { forecast: ForecastCurrency; today: string; daysLeft: number }) {
  const { t } = usePt();
  const money = (v: number | bigint) => formatMoney(v, c.currency);
  const approx = (v: number | bigint) => t('forecast.approx', { amount: money(approxMinor(v, c.currency)) });
  const verdict = c.budgetMinor === null ? null : forecastVerdict(c.projectedMinor, c.budgetMinor, c.currency);
  const tone = toneOf(c, verdict);
  const payments = paymentRows(c, today);
  const allUnknown = c.upcomingCount > 0 && c.unknownCount === c.upcomingCount;
  return (
    <div className="px-4 pt-4 pb-2" data-verdict={verdict?.kind ?? 'none'}>
      <div className="flex flex-wrap items-end justify-between gap-x-3 gap-y-2">
        <div className="min-w-0">
          <p className="text-[26px] leading-tight font-semibold tracking-tight tabular">{t('forecast.headline', { amount: money(approxMinor(c.projectedMinor, c.currency)) })}</p>
          <p className="text-[13px] text-ink-muted">{t('forecast.headlineSub')}</p>
        </div>
        {verdict ? <VerdictChip t={t} verdict={verdict} currency={c.currency} /> : null}
      </div>
      <Bar bar={forecastBar(c)} tone={tone} />
      <ul className="mt-3">
        <Part dot={tone.spent} label={t('forecast.spent')} value={money(c.spentMinor)}>
          {c.oneOffCount > 0 ? (
            <p className="mt-0.5 flex items-baseline gap-3 pl-5 text-[13px] text-ink-muted">
              <span className="min-w-0 flex-1">
                {t('forecast.oneOff', { count: c.oneOffCount })}
                <span aria-hidden="true"> · </span>
                {t('forecast.oneOffNote')}
              </span>
              <span className="shrink-0 tabular">{money(c.oneOffMinor)}</span>
            </p>
          ) : null}
        </Part>
        {daysLeft > 0 ? (
          <Part dot={tone.pace} label={t('forecast.pace', { days: daysLeft })} value={approx(c.paceMinor)}>
            <p className="mt-0.5 pl-5 text-[13px] text-ink-muted tabular">{t('forecast.daily', { amount: money(approxMinor(c.dailyPaceMinor, c.currency)) })}</p>
          </Part>
        ) : null}
        {c.upcomingCount > 0 ? (
          <Part dot={tone.upcoming} label={t('forecast.upcoming')} value={allUnknown ? t('forecast.unknownAmount') : approx(c.upcomingMinor)} muted={allUnknown}>
            <ul className="mt-1 -mr-2 pl-3">
              {payments.rows.map((p) => (
                <li key={p.key}>
                  <Link to={p.to} className="flex min-h-11 items-center gap-3 rounded-xl py-1.5 pr-2 pl-2 hover:bg-surface-muted">
                    <span className="flex min-w-0 flex-1 flex-col">
                      <span className="truncate text-[14px]">{p.title}</span>
                      <span className="text-[12px] text-ink-muted">
                        {p.isToday ? t('date.today') : formatDay(t, p.dueOn, today)}
                        {p.overdue ? (
                          <>
                            <span aria-hidden="true"> · </span>
                            <span className="font-medium text-danger">{t('forecast.overdue')}</span>
                          </>
                        ) : null}
                      </span>
                    </span>
                    {p.amountMinor === null ? (
                      <span className="shrink-0 text-[13px] text-ink-muted">{t('forecast.unknownAmount')}</span>
                    ) : (
                      <span className="shrink-0 text-[14px] tabular">{money(p.amountMinor)}</span>
                    )}
                    <ChevronRight size={16} className="shrink-0 text-ink-muted" aria-hidden="true" />
                  </Link>
                </li>
              ))}
            </ul>
            {payments.more > 0 ? <p className="mt-0.5 pl-5 text-[13px] text-ink-muted">{t('forecast.more', { count: payments.more })}</p> : null}
            {c.unknownCount > 0 ? <p className="mt-1 pl-5 text-[13px] text-ink-muted">{t('forecast.unknownNote', { count: c.unknownCount })}</p> : null}
          </Part>
        ) : null}
      </ul>
    </div>
  );
}

function VerdictChip({ t, verdict, currency }: { t: PT; verdict: ForecastVerdict; currency: string }) {
  const [text, look] =
    verdict.kind === 'over'
      ? [t('forecast.over', { amount: formatMoney(verdict.amountMinor, currency) }), 'bg-danger-soft text-danger']
      : verdict.kind === 'under'
        ? [t('forecast.under', { amount: formatMoney(verdict.amountMinor, currency) }), 'bg-accent-soft text-accent']
        : [t('forecast.even'), 'bg-surface-muted text-ink'];
  return <p className={`inline-flex rounded-full px-3 py-1 text-[13px] font-medium tabular ${look}`}>{text}</p>;
}

/** Spent, pace and payments end to end, with the limit's tick. Decorative: every figure is written below. */
function Bar({ bar, tone }: { bar: ForecastBar; tone: Tone }) {
  return (
    <div className="relative mt-4 h-2.5 w-full rounded-full bg-surface-muted" aria-hidden="true">
      <div className="flex h-full w-full overflow-hidden rounded-full">
        <div className={tone.spent} style={{ width: `${bar.spent}%` }} />
        <div className={tone.pace} style={{ width: `${bar.pace}%` }} />
        <div className={tone.upcoming} style={{ width: `${bar.upcoming}%` }} />
      </div>
      {bar.limit !== null ? <div className="absolute -top-1 -bottom-1 w-0.5 rounded bg-ink/60" style={{ left: `min(${bar.limit}%, calc(100% - 2px))` }} /> : null}
    </div>
  );
}

/** One part of the month: its legend dot, what it is and how much, and what explains it below. */
function Part({ dot, label, value, muted, children }: { dot: string; label: string; value: string; muted?: boolean; children?: ReactNode }) {
  return (
    <li className="border-line py-2 [&+&]:border-t">
      <div className="flex items-center gap-2.5">
        <span className={`size-2.5 shrink-0 rounded-full ${dot}`} aria-hidden="true" />
        <span className="min-w-0 flex-1 text-[15px]">{label}</span>
        <span className={`shrink-0 tabular ${muted ? 'text-[13px] text-ink-muted' : 'text-[15px] font-medium'}`}>{value}</span>
      </div>
      {children}
    </li>
  );
}
