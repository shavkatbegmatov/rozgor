import { useEffect } from 'react';
import { useAccounts, useCategories } from '../../api/ledger';
import type { Category, CategoryKind } from '../../api/types';
import { useT } from '../../i18n/context';
import { formatMoney } from '../../lib/money';
import { SelectField } from '../../ui/controls';
import { pickCategory } from './recordDefaults';

/**
 * Account and category of household `hid` for "also record it in my household" (contract:
 * PotRecord; gifts' `record`) — that household's own ledger, which need not be the household on
 * screen. Active accounts in `currency` only. Picks defaults once the lists arrive; the user's own
 * choices are kept after that.
 */
export function RecordFields({
  hid,
  currency,
  kind,
  value,
  onChange,
  error,
  preferred,
}: {
  hid: number;
  currency: string;
  kind: CategoryKind;
  value: { accountId: number | null; categoryId: number | null };
  onChange: (next: { accountId: number | null; categoryId: number | null }) => void;
  error?: string | null;
  /** Category system keys to prefer, in order. */
  preferred?: readonly string[];
}) {
  const { t } = useT();
  const accounts = useAccounts(hid);
  const categories = useCategories(hid);
  const pickable = (accounts.data ?? []).filter((a) => !a.archived && a.currency === currency);
  const kinds = (categories.data ?? []).filter((c) => c.kind === kind && !c.archived);
  const byId = new Map(kinds.map((c) => [c.id, c]));
  const name = (c: Category) => (c.parentId !== null && byId.has(c.parentId) ? `${byId.get(c.parentId)!.name} › ${c.name}` : c.name);
  const ready = accounts.isSuccess && categories.isSuccess;

  useEffect(() => {
    if (!ready) return;
    const accountId = value.accountId !== null && pickable.some((a) => a.id === value.accountId) ? value.accountId : (pickable[0]?.id ?? null);
    const categoryId = value.categoryId !== null && kinds.some((c) => c.id === value.categoryId) ? value.categoryId : pickCategory(categories.data, kind, preferred);
    if (accountId !== value.accountId || categoryId !== value.categoryId) onChange({ accountId, categoryId });
    // Only when the lists, the household, the currency or the kind change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready, hid, currency, kind]);

  if (!ready) return <p className="px-1 text-[13px] text-ink-muted">{t('common.loading')}</p>;
  if (pickable.length === 0) return <p className="px-1 text-[13px] text-danger">{t('record.noAccounts', { currency })}</p>;
  return (
    <div className="flex flex-col gap-3">
      <SelectField
        label={kind === 'income' ? t('record.accountIn') : t('record.account')}
        value={value.accountId ?? ''}
        onChange={(e) => onChange({ ...value, accountId: e.target.value ? Number(e.target.value) : null })}
      >
        <option value="">{t('record.pick')}</option>
        {pickable.map((a) => (
          <option key={a.id} value={a.id}>
            {`${a.name} · ${formatMoney(a.balanceMinor, a.currency)}`}
          </option>
        ))}
      </SelectField>
      <SelectField label={t('record.category')} value={value.categoryId ?? ''} onChange={(e) => onChange({ ...value, categoryId: e.target.value ? Number(e.target.value) : null })}>
        <option value="">{t('record.pick')}</option>
        {kinds.map((c) => (
          <option key={c.id} value={c.id}>
            {name(c)}
          </option>
        ))}
      </SelectField>
      {error ? (
        <p role="alert" className="px-1 text-[13px] text-danger">
          {error}
        </p>
      ) : null}
    </div>
  );
}
