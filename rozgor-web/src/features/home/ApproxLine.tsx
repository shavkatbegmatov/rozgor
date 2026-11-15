import { useRates } from '../../api/planning';
import { useT } from '../../i18n/context';
import { approxInSoum, APPROX_TARGET, needsApprox } from '../../lib/approx';
import { formatDay } from '../../lib/dateLabels';
import { dayKey } from '../../lib/dates';
import { formatMoney } from '../../lib/money';
import { useCurrentHousehold } from '../households/current';

/**
 * "≈ 46 250 000 soʻm — taxminan, Markaziy bank kursi boʻyicha (14-noyabr)" under amounts held in
 * several currencies. Display only: the figure is never stored or sent anywhere. Rendered only when
 * there is a rate for every currency involved; otherwise nothing.
 */
export function ApproxLine({ amounts, className = '', prefix }: { amounts: ReadonlyMap<string, number | bigint>; className?: string; prefix?: string }) {
  const { t } = useT();
  const { timezone } = useCurrentHousehold();
  const show = needsApprox(amounts.keys());
  const rates = useRates(show);
  if (!show || !rates.data?.date) return null;
  const total = approxInSoum(amounts, rates.data.rates);
  if (total === null) return null;
  return (
    <p className={`text-[13px] text-ink-muted tabular ${className}`}>
      {prefix ? `${prefix}: ` : ''}
      {t('approx.line', { amount: formatMoney(total, APPROX_TARGET), date: formatDay(t, rates.data.date, dayKey(new Date(), timezone)) })}
    </p>
  );
}
