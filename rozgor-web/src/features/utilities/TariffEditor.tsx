import { Info, Plus, X } from 'lucide-react';
import type { TariffTier, UtilityUnit } from '../../api/types';
import { AmountInput } from '../../ui/controls';
import { iconButton } from '../../app/navigation';
import { tariffFormula, UNIT_KEY } from './format';
import { useUt, type UtilKey } from './i18n';
import { InfoBox, QuantityInput } from './parts';
import { MAX_TIERS, type TierDraft, type TierErrorCode, type TierErrors } from './tariff';

const TIER_ERROR: Record<TierErrorCode, UtilKey> = {
  required: 'util.tariff.err.required',
  invalid: 'amount.err.invalid',
  too_precise: 'util.tariff.err.tooPrecise',
  too_large: 'amount.err.tooLarge',
  not_ascending: 'util.tariff.err.ascending',
  zero: 'util.tariff.err.zero',
};

/**
 * Tiered prices: each row is a price per unit "up to" an amount per period; the last row has no
 * limit (everything above). Explained in plain words with a worked example from the user's own rows.
 */
export function TariffEditor({
  tiers,
  onChange,
  unit,
  currency,
  errors,
  valid,
}: {
  tiers: TierDraft[];
  onChange: (tiers: TierDraft[]) => void;
  unit: UtilityUnit;
  currency: string;
  errors: TierErrors;
  /** The rows as contract tiers when they are valid (for the worked example). */
  valid: TariffTier[] | null;
}) {
  const { t } = useUt();
  const unitLabel = t(UNIT_KEY[unit]);
  const set = (i: number, patch: Partial<TierDraft>) => onChange(tiers.map((row, j) => (j === i ? { ...row, ...patch } : row)));
  const remove = (i: number) => onChange(tiers.filter((_, j) => j !== i));
  const add = () => onChange([...tiers, { upTo: '', price: '' }]);
  const err = (code: TierErrorCode | undefined) => (code ? t(TIER_ERROR[code]) : null);
  const formula = valid && valid.length > 0 ? tariffFormula(t, valid, unit, currency) : null;

  return (
    <fieldset className="flex min-w-0 flex-col gap-3">
      <legend className="mb-1.5 px-1 text-[14px] font-medium text-ink">{t('util.tariff.title')}</legend>
      <InfoBox icon={<Info size={18} aria-hidden="true" />}>
        <p>{t('util.tariff.explain', { unit: unitLabel })}</p>
        {formula ? <p className="mt-1 font-medium text-ink tabular">{formula}</p> : null}
      </InfoBox>
      {tiers.length === 0 ? <p className="px-1 text-[14px] text-ink-muted">{t('util.tariff.none')}</p> : null}
      {tiers.map((row, i) => {
        const last = i === tiers.length - 1;
        const single = tiers.length === 1;
        return (
          <div key={i} className="flex flex-col gap-2 rounded-xl border border-line bg-surface px-3 pt-2 pb-3">
            <div className="flex min-h-11 items-center gap-2">
              <span className="flex-1 text-[14px] font-medium">
                {single ? t('util.tariff.single') : last ? t('util.tariff.rest', { n: i + 1 }) : t('util.tariff.tier', { n: i + 1 })}
              </span>
              <button type="button" className={`-mr-2 ${iconButton} text-ink-muted`} onClick={() => remove(i)} aria-label={t('util.tariff.remove', { n: i + 1 })}>
                <X size={18} aria-hidden="true" />
              </button>
            </div>
            <AmountInput
              label={t('util.tariff.price', { unit: unitLabel })}
              value={row.price}
              onChange={(price) => set(i, { price })}
              currency={currency}
              size="normal"
              error={err(errors[i]?.price)}
            />
            {!last ? (
              <QuantityInput
                label={t('util.tariff.upTo')}
                value={row.upTo}
                onChange={(upTo) => set(i, { upTo })}
                unit={unitLabel}
                error={err(errors[i]?.upTo)}
                hint={t('util.tariff.upToHint', { unit: unitLabel })}
              />
            ) : !single ? (
              <p className="px-1 text-[13px] text-ink-muted">{t('util.tariff.restHint')}</p>
            ) : null}
          </div>
        );
      })}
      {tiers.length < MAX_TIERS ? (
        <button type="button" onClick={add} className="inline-flex min-h-11 items-center gap-2 self-start rounded-xl px-2 text-link hover:bg-accent-soft">
          <Plus size={18} aria-hidden="true" />
          {tiers.length === 0 ? t('util.tariff.addFirst') : t('util.tariff.add')}
        </button>
      ) : null}
    </fieldset>
  );
}
