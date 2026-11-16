import { useState } from 'react';
import { Link, useParams } from 'react-router';
import { Archive, Camera, ChevronRight, Gauge, Pencil, Receipt } from 'lucide-react';
import { usePropertiesAndServices } from './hooks';
import { useTransactionPages } from '../../api/ledger';
import type { MeterReading, Transaction, UtilityService } from '../../api/types';
import { ScreenHeader, StickyActions } from '../../app/layout';
import { iconButton } from '../../app/navigation';
import { formatDay, monthName } from '../../lib/dateLabels';
import { dayKey, parseDayKey, parseMonthKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useShell } from '../../shell/ShellContext';
import { Button } from '../../ui/Button';
import { buttonClass } from '../../ui/buttonClass';
import { ErrorState, LoadingState } from '../../ui/ErrorState';
import { Row, Section } from '../../ui/Section';
import { useCurrentHousehold } from '../households/current';
import { useLookups } from '../transactions/lookups';
import { TransactionRow } from '../transactions/TransactionRow';
import { consumptionPeriods, type ConsumptionPeriod } from './chart';
import { utilErrorKey } from './errors';
import { useUt, type UT, type UtilKey } from './i18n';
import { useMeterReadings, useSendReadingPhoto } from './mutations';
import { attentionText, formatQty } from './format';
import { AttentionLine, KindBadge } from './parts';
import { ReadingSheet } from './ReadingSheet';
import { serviceState } from './status';
import { consumptionMilli, toMilli } from './tariff';
// Xonadonlararo kommunal: sharing the service with a circle (owner, adult); part of this lazy screen's chunk.
import { ServiceSharingSection } from '../sharedUtilities/ServiceSharingSection';

const MONTH_SHORT: UtilKey[] = ['util.month.1', 'util.month.2', 'util.month.3', 'util.month.4', 'util.month.5', 'util.month.6', 'util.month.7', 'util.month.8', 'util.month.9', 'util.month.10', 'util.month.11', 'util.month.12'];

/** One service: what it needs now, its numbers, readings with a chart, and its payments. */
export function ServiceScreen() {
  const { t } = useUt();
  const { serviceId } = useParams();
  const id = Number(serviceId);
  const current = useCurrentHousehold();
  const { household, timezone } = current;
  const { properties, services, error, isPending, refetch } = usePropertiesAndServices(household.id);
  const service = services.find((s) => s.id === id);

  if (error) {
    return (
      <>
        <ScreenHeader title={t('util.service.title')} back />
        <ErrorState error={error} onRetry={refetch} />
      </>
    );
  }
  if (isPending) return <LoadingState />;
  if (!service) {
    return (
      <>
        <ScreenHeader title={t('util.service.title')} back />
        <ErrorState messageKey="error.not_found" />
      </>
    );
  }
  const property = properties.find((p) => p.id === service.propertyId);
  return (
    <ServiceView key={service.id} service={service} propertyName={property?.name ?? '…'} propertyArchived={!!property?.archived} today={dayKey(new Date(), timezone)} />
  );
}

/** A service under an archived property is archived too (as on the server): no attention, no writes. */
function ServiceView({ service: s, propertyName, propertyArchived, today }: { service: UtilityService; propertyName: string; propertyArchived: boolean; today: string }) {
  const { t } = useUt();
  const current = useCurrentHousehold();
  const hid = current.household.id;
  const canWrite = current.can('tx.write');
  const manage = current.can('utilities.manage');
  const metered = s.hasMeter;
  const readings = useMeterReadings(hid, s.id, metered);
  const [sheet, setSheet] = useState<MeterReading | 'new' | null>(null);
  const state = serviceState(s, today);
  const { status } = s;
  const subtitle = [propertyName, s.provider].filter(Boolean).join(' · ');
  const archived = s.archived || propertyArchived;

  return (
    <>
      <ScreenHeader
        title={s.name}
        subtitle={subtitle}
        back
        actions={
          manage ? (
            <Link to={`/utilities/services/${s.id}/edit`} className={`-mr-2 ${iconButton}`} aria-label={t('util.service.edit')}>
              <Pencil size={20} aria-hidden="true" />
            </Link>
          ) : null
        }
      />

      {archived ? (
        <p className="mb-4 flex gap-2 rounded-xl bg-surface px-4 py-3 text-[14px] text-ink-muted">
          <Archive size={18} className="mt-0.5 shrink-0" aria-hidden="true" />
          <span>{t(s.archived ? 'util.service.archivedInfo' : 'util.service.propertyArchivedInfo', { name: propertyName })}</span>
        </p>
      ) : null}

      {!archived && state.attention.length > 0 ? (
        <div className="mb-4 flex flex-col gap-1.5 rounded-2xl bg-surface px-4 py-3 ring-2 ring-accent/30">
          {state.attention.map((a) => (
            <AttentionLine key={a} attention={a}>
              {attentionText(t, a, s, state, today)}
            </AttentionLine>
          ))}
        </div>
      ) : null}

      <Section title={t('util.service.now')}>
        <Row>
          <KindBadge kind={s.kind} />
          <span className="flex min-w-0 flex-1 flex-col">
            <span className="text-[13px] text-ink-muted">{t('util.thisMonth')}</span>
            <span className="font-semibold tabular">
              {state.pay === 'paid'
                ? formatMoney(status.paidThisMonthMinor + status.sharedPaidThisMonthMinor, s.currency)
                : state.dueOn
                  ? t('util.unpaidDue', { date: formatDay(t, state.dueOn, today) })
                  : t('util.notPaidThisMonth')}
            </span>
            {status.sharedPaidThisMonthMinor > 0 ? (
              <span className="text-[13px] text-ink-muted">{t('util.paidByCircle', { amount: formatMoney(status.sharedPaidThisMonthMinor, s.currency) })}</span>
            ) : null}
            {status.lastPaidAt ? <span className="text-[13px] text-ink-muted">{t('util.lastPaid', { date: formatDay(t, dayKey(status.lastPaidAt, current.timezone), today) })}</span> : null}
          </span>
        </Row>
        {metered ? <ReadingFigures service={s} today={today} /> : null}
        {s.prepaid ? (
          <Row>
            <span className="flex-1 text-[14px] text-ink-muted">{t('util.prepaidBalance')}</span>
            <span className="flex flex-col items-end">
              <span className="font-semibold tabular">{status.prepaidBalanceMinor !== null ? `≈${formatMoney(status.prepaidBalanceMinor, s.currency)}` : '—'}</span>
              {status.prepaidDaysLeft !== null ? <span className="text-[13px] text-ink-muted">{t('util.prepaidDays', { days: status.prepaidDaysLeft })}</span> : null}
            </span>
          </Row>
        ) : null}
        {s.accountNumber ? (
          <Row>
            <span className="flex-1 text-[14px] text-ink-muted">{t('util.service.accountNumber')}</span>
            <span className="font-medium tabular select-all">{s.accountNumber}</span>
          </Row>
        ) : null}
      </Section>

      {metered ? (
        <ReadingsSection
          service={s}
          readings={readings.data ?? []}
          loading={readings.isPending}
          error={readings.error}
          onRetry={() => void readings.refetch()}
          today={today}
          onOpen={canWrite && !archived ? (r) => setSheet(r) : null}
        />
      ) : null}

      <PaymentsSection service={s} today={today} />

      {manage ? <ServiceSharingSection service={s} archived={archived} here={{ householdId: hid, today }} /> : null}

      {canWrite && !archived ? (
        <StickyActions>
          <div className="flex gap-2">
            {metered ? (
              <Button variant="secondary" className="min-h-12 flex-1" icon={<Gauge size={18} aria-hidden="true" />} disabled={!readings.data} onClick={() => setSheet('new')}>
                {t('util.reading.add')}
              </Button>
            ) : null}
            <Link to={`/tx/new?type=expense&service=${s.id}`} className={buttonClass('primary', false, 'min-h-12 flex-1')}>
              <Receipt size={18} aria-hidden="true" />
              {t('util.pay')}
            </Link>
          </div>
        </StickyActions>
      ) : null}

      {sheet !== null && readings.data && !archived ? (
        <ReadingSheet key={sheet === 'new' ? 'new' : sheet.id} service={s} readings={readings.data} editing={sheet === 'new' ? null : sheet} today={today} onClose={() => setSheet(null)} />
      ) : null}
    </>
  );
}

function ReadingFigures({ service: s, today }: { service: UtilityService; today: string }) {
  const { t } = useUt();
  const { status } = s;
  const last = status.lastReading;
  if (!last) {
    return (
      <Row>
        <span className="text-[14px] text-ink-muted">{t('util.reading.none')}</span>
      </Row>
    );
  }
  const value = toMilli(last.value);
  const consumption = toMilli(status.consumption);
  const daily = toMilli(status.dailyAverage);
  return (
    <>
      <Row>
        <span className="flex-1 text-[14px] text-ink-muted">{t('util.reading.last')}</span>
        <span className="flex flex-col items-end">
          <span className="font-semibold tabular">{value !== null ? formatQty(t, value, s.unit) : '—'}</span>
          <span className="text-[13px] text-ink-muted">{formatDay(t, last.readingOn, today)}</span>
        </span>
      </Row>
      {consumption !== null ? (
        <Row>
          <span className="flex-1 text-[14px] text-ink-muted">{t('util.reading.period', { days: status.days ?? 0 })}</span>
          <span className="flex flex-col items-end">
            <span className="font-semibold tabular">{formatQty(t, consumption, s.unit)}</span>
            {daily !== null ? <span className="text-[13px] text-ink-muted tabular">{t('util.reading.perDay', { value: formatQty(t, daily, s.unit, 2) })}</span> : null}
          </span>
        </Row>
      ) : null}
      {status.expectedCostMinor !== null ? (
        <Row>
          <span className="flex-1 text-[14px] text-ink-muted">{t('util.expectedCost')}</span>
          <span className="font-semibold tabular">≈{formatMoney(status.expectedCostMinor, s.currency)}</span>
        </Row>
      ) : null}
    </>
  );
}

/** "noy" under each bar; the year only when it changes. */
function periodLabel(t: UT, period: ConsumptionPeriod): string {
  const p = parseDayKey(period.to);
  return p ? t(MONTH_SHORT[p.month - 1]!) : period.to;
}

/** Consumption per period as CSS bars (no chart library); a jump is marked in words too. */
export function ConsumptionChart({ periods, unit, t }: { periods: ConsumptionPeriod[]; unit: UtilityService['unit']; t: UT }) {
  if (periods.length === 0) return null;
  return (
    <figure className="px-4 pt-3 pb-2">
      <figcaption className="mb-2 text-[13px] text-ink-muted">{t('util.chart.caption')}</figcaption>
      <ol className="flex h-36 items-end gap-1" aria-label={t('util.chart.caption')}>
        {periods.map((p) => (
          <li key={p.readingId} className="flex h-full min-w-0 flex-1 flex-col items-center justify-end gap-1">
            <span
              className={`w-full max-w-8 rounded-t-md ${p.jump ? 'bg-danger/70' : 'bg-accent/70'}`}
              style={{ height: `${Math.max(p.percent, 2)}%` }}
              title={formatQty(t, p.consumptionMilli, unit)}
            />
            <span className="text-[10px] text-ink-muted">{periodLabel(t, p)}</span>
            <span className="sr-only">
              {t('util.chart.bar', { from: p.from, to: p.to, value: formatQty(t, p.consumptionMilli, unit) })}
              {p.jump ? ` ${t('util.chart.jump')}` : ''}
            </span>
          </li>
        ))}
      </ol>
    </figure>
  );
}

function ReadingsSection({
  service: s,
  readings,
  loading,
  error,
  onRetry,
  today,
  onOpen,
}: {
  service: UtilityService;
  readings: MeterReading[];
  loading: boolean;
  error: unknown;
  onRetry: () => void;
  today: string;
  onOpen: ((reading: MeterReading) => void) | null;
}) {
  const { t } = useUt();
  const { haptic } = useShell();
  const { household } = useCurrentHousehold();
  const photo = useSendReadingPhoto(household.id, s.id);
  const [photoSent, setPhotoSent] = useState<number | null>(null);
  const periods = consumptionPeriods(readings);
  const sorted = [...readings].sort((a, b) => (a.readingOn < b.readingOn ? 1 : -1));
  const askPhoto = (r: MeterReading) =>
    void photo.mutateAsync(r.id).then(
      () => {
        haptic('success');
        setPhotoSent(r.id);
      },
      () => haptic('error'),
    );
  return (
    <Section title={t('util.reading.title')}>
      {loading ? <LoadingState /> : null}
      {error ? <ErrorState error={error} onRetry={onRetry} /> : null}
      <ConsumptionChart periods={periods} unit={s.unit} t={t} />
      {!loading && !error && sorted.length === 0 ? (
        <Row>
          <span className="text-[14px] text-ink-muted">{t('util.reading.empty')}</span>
        </Row>
      ) : null}
      {sorted.slice(0, 24).map((r, i) => {
        const value = toMilli(r.value);
        const prev = sorted[i + 1];
        const used = value !== null && prev ? consumptionMilli(toMilli(prev.value), value, r.reset) : r.reset && value !== null ? value : null;
        const body = (
          <Row>
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="font-medium tabular">{value !== null ? formatQty(t, value, s.unit) : '—'}</span>
              <span className="text-[13px] text-ink-muted">
                {[formatDay(t, r.readingOn, today), used !== null && used >= 0n ? t('util.reading.used', { value: formatQty(t, used, s.unit) }) : null, r.reset ? t('util.reading.resetBadge') : null]
                  .filter(Boolean)
                  .join(' · ')}
              </span>
              {r.balanceMinor !== null ? <span className="text-[13px] text-ink-muted tabular">{t('util.reading.balanceWas', { amount: formatMoney(r.balanceMinor, s.currency) })}</span> : null}
              {r.note ? <span className="truncate text-[13px] text-ink-muted italic">{r.note}</span> : null}
            </span>
            {onOpen ? <ChevronRight size={18} className="text-ink-muted" aria-hidden="true" /> : null}
          </Row>
        );
        return (
          <div key={r.id} className="relative [&+&]:border-t [&+&]:border-line">
            {onOpen ? (
              <button type="button" className="block w-full text-left hover:bg-surface-muted" onClick={() => onOpen(r)} aria-label={t('util.reading.open', { date: formatDay(t, r.readingOn, today) })}>
                {body}
              </button>
            ) : (
              body
            )}
            {r.hasPhoto ? (
              <div className="flex flex-col gap-1 px-4 pb-3">
                <Button variant="ghost" className="self-start px-2" icon={<Camera size={18} aria-hidden="true" />} loading={photo.isPending && photo.variables === r.id} onClick={() => askPhoto(r)}>
                  {t('util.reading.photo')}
                </Button>
                {photoSent === r.id ? (
                  <p role="status" className="text-[13px] text-ink-muted">
                    {t('util.reading.photoSent')}
                  </p>
                ) : null}
                {photo.isError && photo.variables === r.id ? (
                  <p role="alert" className="text-[13px] text-danger">
                    {t(utilErrorKey(photo.error, 'photo'))}
                  </p>
                ) : null}
              </div>
            ) : null}
          </div>
        );
      })}
    </Section>
  );
}

/** The service's payment history: the transaction list filtered by it. */
function PaymentsSection({ service, today }: { service: UtilityService; today: string }) {
  const { t } = useUt();
  const { household, timezone } = useCurrentHousehold();
  const lookups = useLookups();
  const pages = useTransactionPages(household.id, { utilityServiceId: service.id }, 10);
  const items = pages.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <Section title={t('util.payments.title')}>
      {pages.isPending ? <LoadingState /> : null}
      {pages.isError ? <ErrorState error={pages.error} onRetry={() => void pages.refetch()} /> : null}
      {pages.isSuccess && items.length === 0 ? (
        <Row>
          <span className="text-[14px] text-ink-muted">{t('util.payments.empty')}</span>
        </Row>
      ) : null}
      {items.map((tx) => (
        <TransactionRow key={tx.id} tx={tx} lookups={lookups} timezone={timezone} detail={paymentDetail(t, tx, timezone, today)} />
      ))}
      {pages.hasNextPage ? (
        <button type="button" className="block w-full text-left hover:bg-surface-muted" onClick={() => void pages.fetchNextPage()} disabled={pages.isFetchingNextPage}>
          <Row className="text-link">
            <span className="flex-1">{t('history.loadMore')}</span>
          </Row>
        </button>
      ) : null}
    </Section>
  );
}

/** "Dekabr 2026 uchun · 30-noyabr": the month a payment is for, and the day it was paid. */
function paymentDetail(t: UT, tx: Transaction, timezone: string, today: string): string {
  const paidOn = dayKey(tx.occurredAt, timezone);
  const ym = parseMonthKey(tx.utilityPeriod ?? paidOn.slice(0, 7));
  const month = ym ? t('date.monthYear', { month: capitalize(monthName(t, ym.month)), year: ym.year }) : '';
  return t('util.payments.period', { month, date: formatDay(t, paidOn, today) });
}

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);
