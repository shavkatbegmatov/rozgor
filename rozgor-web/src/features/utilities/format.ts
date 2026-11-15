/** Wording helpers of the utilities area (no components: kept apart for fast refresh). */
import type { PropertyKind, TariffTier, UtilityService, UtilityUnit } from '../../api/types';
import { formatDay } from '../../lib/dateLabels';
import { formatMoney } from '../../lib/money';
import type { UT, UtilKey } from './i18n';
import type { Attention, ServiceState } from './status';
import { formatQuantity, tariffExample } from './tariff';

export const UNIT_KEY: Record<UtilityUnit, UtilKey> = { kwh: 'util.unit.kwh', m3: 'util.unit.m3', gcal: 'util.unit.gcal', none: 'util.unit.none' };

/** "12 345,6 kVt·soat" */
export function formatQty(t: UT, milli: bigint, unit: UtilityUnit, maxFraction = 3): string {
  return t('util.qty', { value: formatQuantity(milli, { maxFraction }), unit: t(UNIT_KEY[unit]) });
}

/** One attention point in words (never colour alone). */
export function attentionText(t: UT, attention: Attention, service: UtilityService, state: ServiceState, today: string): string {
  switch (attention) {
    case 'pay_overdue':
      return t('util.att.payOverdue', { days: Math.abs(state.days ?? 0) });
    case 'pay_today':
      return t('util.att.payToday');
    case 'pay_soon':
      return t('util.att.paySoon', { date: state.dueOn ? formatDay(t, state.dueOn, today) : '' });
    case 'balance_low':
      return (service.status.prepaidDaysLeft ?? 0) <= 0 ? t('util.att.balanceEmpty') : t('util.att.balanceLow', { days: service.status.prepaidDaysLeft ?? 0 });
    case 'reading_due':
      return t('util.att.readingDue');
    case 'anomaly':
      return t('util.att.anomaly', { percent: service.status.anomalyPercent ?? 0 });
  }
}

/** "200 × 600 soʻm + 50 × 1 000 soʻm = 170 000 soʻm" for a worked example. */
export function tariffFormula(t: UT, tiers: readonly TariffTier[], unit: UtilityUnit, currency: string): string | null {
  const example = tariffExample(tiers);
  if (!example) return null;
  const parts = example.cost.lines.map((l) => t('util.tariff.term', { qty: formatQty(t, l.quantityMilli, unit, 3), price: formatMoney(l.priceMinor, currency) }));
  return t('util.tariff.example', {
    qty: formatQty(t, example.consumptionMilli, unit),
    formula: parts.join(' + '),
    total: formatMoney(example.cost.totalMinor, currency),
  });
}

export const PROPERTY_KIND_KEY: Record<PropertyKind, UtilKey> = {
  apartment: 'util.property.kind.apartment',
  house: 'util.property.kind.house',
  dacha: 'util.property.kind.dacha',
  other: 'util.property.kind.other',
};

