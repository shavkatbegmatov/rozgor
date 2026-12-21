import { Link, useSearchParams } from 'react-router';
import { CalendarCheck } from 'lucide-react';
import type { UpcomingPayment, UpcomingPayments } from '../../api/types';
import { useUpcomingPayments } from '../../api/planning';
import { ScreenHeader } from '../../app/layout';
import { formatDay } from '../../lib/dateLabels';
import { buttonClass } from '../../ui/buttonClass';
import { Segmented } from '../../ui/controls';
import { ErrorState } from '../../ui/ErrorState';
import { Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { usePt, type PT } from './i18n';
import {
  overdueLine,
  parseDaysParam,
  rowDetail,
  rowEach,
  sectionsOf,
  sectionTitle,
  summaryAmount,
  summaryOf,
  UPCOMING_WINDOWS,
  type UpcomingSection,
} from './upcomingModel';
import { rowAmount, UPCOMING_ICON, upcomingHref } from './upcomingRow';

/**
 * «Yaqin toʻlovlar»: what falls due in the chosen window and what is overdue — recurring rules, utility
 * bills, debts, pocket money and gap rounds — by day, with what goes out and comes in per currency.
 * Nothing is paid here: a row opens the screen where its kind is paid. Every row and total is the
 * server's (`listUpcomingPayments`); the screen arranges them (upcomingModel.ts). URL: ?days=7|30|60
 * (default 30).
 */
export function UpcomingScreen() {
  const { t } = usePt();
  const { household } = useCurrentHousehold();
  const [params, setParams] = useSearchParams();
  const days = parseDaysParam(params.get('days'));
  const query = useUpcomingPayments(household.id, days);
  const data = query.data;
  // Another window on its way: the last one stays, dimmed, so the page neither collapses nor jumps.
  const stale = query.isPlaceholderData;

  const pickDays = (value: string) => {
    const next = new URLSearchParams(params);
    next.set('days', value);
    setParams(next, { replace: true });
  };

  return (
    <>
      <ScreenHeader title={t('up.title')} back />
      <div className="mb-4">
        <Segmented
          label={t('up.range')}
          value={String(days)}
          onChange={pickDays}
          options={UPCOMING_WINDOWS.map((w) => ({ value: String(w), label: t(`up.range.${w}`) }))}
        />
      </div>
      {query.isError ? (
        <ErrorState error={query.error} onRetry={() => void query.refetch()} />
      ) : !data ? (
        <UpcomingSkeleton t={t} />
      ) : data.items.length === 0 ? (
        <EmptyUpcoming t={t} days={data.days} />
      ) : (
        <div aria-busy={stale} className={`transition-opacity ${stale ? 'opacity-50' : ''}`}>
          <Summary t={t} data={data} />
          {sectionsOf(data.items, data.today).map((section) => (
            <DaySection key={section.key} t={t} section={section} today={data.today} />
          ))}
          {data.more > 0 ? <p className="mb-4 px-4 text-[14px] text-ink-muted">{t('up.more', { count: data.more })}</p> : null}
          <p className="mb-6 px-4 text-[13px] leading-relaxed text-ink-muted">{t('up.note')}</p>
        </div>
      )}
    </>
  );
}

// ── Summary ────────────────────────────────────────────────────────────────

/** Per currency (soʻm first): what goes out, what comes in, the pocket money, and how many amounts are unknown. */
function Summary({ t, data }: { t: PT; data: UpcomingPayments }) {
  const label = t('up.window', { date: formatDay(t, data.through, data.today) });
  const flowLabel = { out: t('up.out'), in: t('up.in'), transfer: t('up.transfer') } as const;
  return (
    <section aria-label={label} className="mb-6 rounded-2xl bg-surface px-4 py-3">
      <p className="text-[13px] text-ink-muted">{label}</p>
      <ul>
        {summaryOf(data.currencies).map((c) => (
          <li key={c.currency} className="border-line py-2 [&+&]:border-t">
            {c.lines.length > 0 ? (
              <dl className="grid grid-cols-[auto_1fr] items-baseline gap-x-4 gap-y-1">
                {c.lines.map((line) => (
                  <div key={line.flow} className="contents">
                    <dt className="text-[15px] text-ink-muted">{flowLabel[line.flow]}</dt>
                    <dd
                      className={`text-right font-semibold [overflow-wrap:anywhere] tabular ${line.flow === 'out' ? 'text-[20px]' : 'text-[17px]'} ${line.flow === 'in' ? 'text-positive' : line.flow === 'transfer' ? 'text-ink-muted' : ''}`}
                    >
                      {summaryAmount(line, c.currency)}
                    </dd>
                  </div>
                ))}
              </dl>
            ) : null}
            {c.unknownCount > 0 ? <p className="mt-1 text-[13px] text-ink-muted">{t('up.unknown', { count: c.unknownCount })}</p> : null}
          </li>
        ))}
      </ul>
    </section>
  );
}

// ── Sections and rows ──────────────────────────────────────────────────────

function DaySection({ t, section, today }: { t: PT; section: UpcomingSection; today: string }) {
  const overdue = section.kind === 'overdue';
  const title = sectionTitle(t, section, today);
  return (
    <Section title={overdue ? <span className="text-danger">{title}</span> : title}>
      <ul>
        {section.items.map((item) => (
          <UpcomingRow key={`${item.kind}:${item.id}:${item.round ?? 0}:${item.dueOn}`} t={t} item={item} today={today} />
        ))}
      </ul>
    </Section>
  );
}

const ICON_TONE: Record<UpcomingPayment['direction'], string> = {
  out: 'bg-surface-muted text-ink-muted',
  in: 'bg-kind-income-soft text-positive',
  transfer: 'bg-kind-transfer-soft text-kind-transfer',
};
const AMOUNT_TONE: Record<UpcomingPayment['direction'], string> = {
  out: '',
  in: 'text-positive',
  transfer: 'text-ink-muted',
};

// Hairlines between rows start after the icon, as in the other lists.
const rowClass =
  "relative [&+&]:before:absolute [&+&]:before:top-0 [&+&]:before:right-0 [&+&]:before:left-16 [&+&]:before:h-px [&+&]:before:bg-line [&+&]:before:content-['']";

function UpcomingRow({ t, item, today }: { t: PT; item: UpcomingPayment; today: string }) {
  const Icon = UPCOMING_ICON[item.kind];
  const amount = rowAmount(item);
  const each = rowEach(t, item);
  return (
    <li className={rowClass}>
      <Link to={upcomingHref(item)} className="flex min-h-14 items-center gap-3 px-4 py-2.5 hover:bg-surface-muted active:bg-surface-muted">
        <span className={`inline-flex size-9 shrink-0 items-center justify-center rounded-full ${ICON_TONE[item.direction]}`}>
          <Icon size={18} aria-hidden="true" />
        </span>
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="leading-snug font-medium [overflow-wrap:anywhere]">{item.title}</span>
          <span className="text-[13px] leading-snug text-ink-muted [overflow-wrap:anywhere]">{rowDetail(t, item)}</span>
          {item.overdue ? <span className="text-[13px] leading-snug font-medium text-danger">{overdueLine(t, item, today)}</span> : null}
        </span>
        <span className="flex max-w-[45%] shrink-0 flex-col items-end text-right">
          {amount === null ? (
            <span className="text-[14px] text-ink-muted">{t('home.upcoming.unknown')}</span>
          ) : (
            <span className={`font-medium [overflow-wrap:anywhere] tabular ${AMOUNT_TONE[item.direction]}`}>{amount}</span>
          )}
          {each ? <span className="text-[12px] text-ink-muted tabular">{each}</span> : null}
          {item.direction === 'transfer' ? <span className="text-[12px] text-ink-muted">{t('up.internal')}</span> : null}
        </span>
      </Link>
    </li>
  );
}

// ── Empty and loading ──────────────────────────────────────────────────────

function EmptyUpcoming({ t, days }: { t: PT; days: number }) {
  return (
    <Section>
      <div className="flex flex-col items-center gap-2 px-6 py-10 text-center">
        <span className="mb-1 inline-flex size-12 items-center justify-center rounded-full bg-surface-muted text-ink-muted">
          <CalendarCheck size={24} aria-hidden="true" />
        </span>
        <p className="font-medium">{t('up.empty', { days })}</p>
        <p className="max-w-xs text-[14px] text-ink-muted">{t('up.emptyHint')}</p>
        <Link to="/recurring" className={buttonClass('secondary', false, 'mt-3')}>
          {t('up.emptyAction')}
        </Link>
      </div>
    </Section>
  );
}

function UpcomingSkeleton({ t }: { t: PT }) {
  const block = 'rounded-lg bg-surface-muted';
  return (
    <div role="status" aria-label={t('common.loading')} className="motion-safe:animate-pulse">
      <div className="mb-6 rounded-2xl bg-surface px-4 py-4" aria-hidden="true">
        <div className={`h-3.5 w-40 ${block}`} />
        <div className={`mt-3 h-6 w-56 max-w-full ${block}`} />
        <div className={`mt-2 h-5 w-44 max-w-full ${block}`} />
      </div>
      {[3, 2].map((rows, s) => (
        <div key={s} className="mb-6" aria-hidden="true">
          <div className={`mb-2 ml-4 h-3 w-24 ${block}`} />
          <div className="rounded-2xl bg-surface">
            {Array.from({ length: rows }, (_, i) => (
              <div key={i} className="flex min-h-14 items-center gap-3 px-4 py-2.5">
                <div className="size-9 shrink-0 rounded-full bg-surface-muted" />
                <div className="flex-1">
                  <div className={`h-4 w-36 ${block}`} />
                  <div className={`mt-1.5 h-3 w-48 max-w-full ${block}`} />
                </div>
                <div className={`h-4 w-20 ${block}`} />
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}
