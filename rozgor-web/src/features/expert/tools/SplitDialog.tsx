/**
 * "Boʻlish": one plain expense or income into parts — by amounts or by percent — each with its own
 * category, member and note. The remainder is live; "Teng boʻlish" fills equal parts (the last takes
 * what rounding leaves). The account and the moment stay those of the original, so the account's
 * balance does not change; the dialog says so.
 *
 * The amounts (minor units) are the only truth. The percent view shows each part's share of them and
 * lets one be typed: typing part i's percent sets part i's amount (and the last part takes the rest).
 * Switching between the views never changes an amount. Leaving an amount field writes it the way the
 * grid's amount editor does ("1 500", "12,50"): the same value, only tidied; text that is not an amount
 * stays as typed, so its error can be seen and fixed.
 */
import { useState } from 'react';
import { Plus, X } from 'lucide-react';
import { minorToInput, parseAmount } from '../../../lib/amount';
import { formatMoney } from '../../../lib/money';
import type { GridRow } from '../model/draft';
import type { RulesContext } from '../model/rules';
import type { ExpertT } from '../i18n';
import { Combobox, type ChoiceItem } from '../ui/Combobox';
import { Dialog } from '../ui/Dialog';
import { Btn, Choice, IconButton, inputClass } from '../ui/primitives';
import { cx } from '../ui/cx';
import { checkSplit, equalParts, parsePercent, shareOf, withShare, type SplitError, type SplitPart } from './splitMerge';

const MAX_PARTS = 20;

interface PartDraft {
  /** The amount as typed (or as a typed percent made it): the part's truth. */
  amount: string;
  /** A percent being typed into this part (null: the view shows the amount's share). */
  percent: string | null;
  categoryId: number | null;
  memberId: number;
  note: string;
}

/** Basis points as typed percent text ("33,33"). */
const percentText = (bp: bigint) => {
  const whole = bp / 100n;
  const frac = bp % 100n;
  return frac === 0n ? whole.toString() : `${whole},${frac.toString().padStart(2, '0').replace(/0$/, '')}`;
};

export function SplitDialog({
  t,
  row,
  categories,
  members,
  ctx,
  onApply,
  onClose,
}: {
  t: ExpertT;
  row: GridRow;
  categories: readonly ChoiceItem[];
  members: readonly ChoiceItem[];
  ctx: Pick<RulesContext, 'category' | 'member'>;
  onApply: (parts: SplitPart[]) => void;
  onClose: () => void;
}) {
  const tx = row.tx;
  const total = tx.amountMinor;
  const kind = tx.type as 'expense' | 'income';
  const currency = tx.currency;
  const [mode, setMode] = useState<'amount' | 'percent'>('amount');
  const [parts, setParts] = useState<PartDraft[]>(() => {
    const amounts = equalParts(total, 2);
    return amounts.map((a) => ({ amount: minorToInput(a, currency), percent: null, categoryId: tx.categoryId, memberId: tx.memberId ?? 0, note: tx.note }));
  });

  const amounts: (number | null)[] = parts.map((p) => {
    const r = parseAmount(p.amount, currency);
    return r.ok ? Number(r.minor) : null;
  });
  const built: SplitPart[] = parts.map((p, i) => ({ amountMinor: amounts[i] ?? 0, categoryId: p.categoryId ?? 0, memberId: p.memberId, note: p.note }));
  const error: SplitError | null = checkSplit(total, kind, built, ctx);
  const sum = amounts.reduce<bigint>((s, a) => s + BigInt(a ?? 0), 0n);
  const left = BigInt(total) - sum;

  const patch = (i: number, p: Partial<PartDraft>) => setParts((list) => list.map((x, j) => (j === i ? { ...x, ...p } : x)));
  /** Part i's amount as the grid writes it; the value itself never changes. */
  const tidy = (i: number) =>
    setParts((list) =>
      list.map((x, j) => {
        if (j !== i) return x;
        const r = parseAmount(x.amount, currency);
        const text = r.ok ? minorToInput(r.minor, currency) : x.amount;
        return text === x.amount ? x : { ...x, amount: text };
      }),
    );
  // A view switch only changes what is shown: no amount moves.
  const switchMode = (next: 'amount' | 'percent') => {
    setParts((list) => list.map((x) => (x.percent === null ? x : { ...x, percent: null })));
    setMode(next);
  };
  /** Part i's percent typed: that part's amount follows it, the last part takes the rest. */
  const typePercent = (i: number, text: string) => {
    const bp = parsePercent(text);
    setParts((list) => {
      const typed = list.map((x, j) => (j === i ? { ...x, percent: text } : x));
      if (bp === null) return typed;
      const next = withShare(amounts, i, bp, total);
      return typed.map((x, j) => (next[j] !== amounts[j] && next[j] !== null ? { ...x, amount: minorToInput(next[j]!, currency) } : x));
    });
  };
  const equal = () => {
    const each = equalParts(total, parts.length);
    setParts((list) => list.map((x, i) => ({ ...x, amount: minorToInput(each[i]!, currency), percent: null })));
  };
  const add = () => {
    setParts((list) => {
      if (list.length >= MAX_PARTS) return list;
      const last = list[list.length - 1]!;
      // A new part takes what is left (by amount), or nothing.
      return [...list, { amount: left > 0n ? minorToInput(left, currency) : '', percent: null, categoryId: last.categoryId, memberId: last.memberId, note: '' }];
    });
  };

  const errorText = error
    ? error.part === null
      ? t(error.field === 'total' ? 'expert.split.err.total' : 'expert.split.err.count')
      : t(`expert.split.err.${error.field}`, { n: error.part + 1 })
    : null;

  return (
    <Dialog
      open
      size="lg"
      title={t('expert.split.title')}
      onClose={onClose}
      closeLabel={t('expert.dismiss')}
      initialFocus="[data-part-amount]"
      footer={
        <>
          <Btn onClick={onClose}>{t('common.cancel')}</Btn>
          <Btn variant="primary" disabled={error !== null} onClick={() => onApply(built)}>
            {t('expert.split.ok')}
          </Btn>
        </>
      }
    >
      <div className="space-y-3">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <p className="text-base font-semibold tabular">{t('expert.split.total', { amount: formatMoney(total, currency) })}</p>
          <Choice
            label={t('expert.split.mode')}
            value={mode}
            options={[
              { value: 'amount', label: t('expert.split.byAmount') },
              { value: 'percent', label: t('expert.split.byPercent') },
            ]}
            onChange={switchMode}
          />
          <Btn size="sm" onClick={equal}>
            {t('expert.split.equal')}
          </Btn>
        </div>
        <p className="rounded-lg bg-surface-muted px-3 py-2 text-[0.8125rem] text-ink-muted">{t('expert.split.balanceNote')}</p>

        <ol className="space-y-2">
          {parts.map((p, i) => {
            const invalid = (f: SplitError['field']) => error?.part === i && error.field === f;
            return (
              <li key={i} className="grid grid-cols-[4.5rem_9rem_1fr_1fr_auto] items-center gap-2">
                <span className="text-[0.8125rem] font-medium text-ink-muted">{t('expert.split.part', { n: i + 1 })}</span>
                {mode === 'amount' ? (
                  <input
                    data-part-amount={i === 0 ? '' : undefined}
                    aria-label={`${t('expert.split.part', { n: i + 1 })}: ${t('expert.col.amount')}`}
                    aria-invalid={invalid('amount') || undefined}
                    className={cx(inputClass, 'text-right tabular', invalid('amount') && 'border-danger')}
                    inputMode="decimal"
                    value={p.amount}
                    onChange={(e) => patch(i, { amount: e.target.value })}
                    onBlur={() => tidy(i)}
                  />
                ) : (
                  <span className="flex items-center gap-1.5">
                    <input
                      data-part-amount={i === 0 ? '' : undefined}
                      aria-label={`${t('expert.split.part', { n: i + 1 })}: ${t('expert.split.percent')}`}
                      aria-invalid={(p.percent !== null && parsePercent(p.percent) === null) || undefined}
                      className={cx(inputClass, 'w-16 text-right tabular', p.percent !== null && p.percent !== '' && parsePercent(p.percent) === null && 'border-danger')}
                      inputMode="decimal"
                      value={p.percent ?? (amounts[i] !== null ? percentText(shareOf(amounts[i]!, total)) : '')}
                      onChange={(e) => typePercent(i, e.target.value)}
                      // Leaving the field shows the share of the amount it made (rounded).
                      onBlur={() => patch(i, { percent: null })}
                    />
                    <span className="text-ink-muted" aria-hidden="true">
                      {'%'}
                    </span>
                    <span className="min-w-0 truncate text-xs text-ink-muted tabular">{amounts[i] !== null ? formatMoney(amounts[i]!, currency) : ''}</span>
                  </span>
                )}
                <Combobox
                  label={`${t('expert.split.part', { n: i + 1 })}: ${t('expert.col.category')}`}
                  items={categories}
                  value={p.categoryId}
                  onPick={(v) => patch(i, { categoryId: v })}
                  noMatches={t('expert.grid.noMatches')}
                  pickOne={t('expert.combo.pickOne')}
                  invalid={invalid('category')}
                />
                <Combobox
                  label={`${t('expert.split.part', { n: i + 1 })}: ${t('expert.col.member')}`}
                  items={members}
                  value={p.memberId}
                  onPick={(v) => patch(i, { memberId: v })}
                  noMatches={t('expert.grid.noMatches')}
                  pickOne={t('expert.combo.pickOne')}
                  invalid={invalid('member')}
                />
                <IconButton label={t('expert.split.removePart', { n: i + 1 })} disabled={parts.length <= 2} onClick={() => setParts((list) => list.filter((_, j) => j !== i))}>
                  <X className="size-4" aria-hidden="true" />
                </IconButton>
                <input
                  aria-label={`${t('expert.split.part', { n: i + 1 })}: ${t('expert.col.note')}`}
                  aria-invalid={invalid('note') || undefined}
                  className={cx(inputClass, 'col-span-3 col-start-2', invalid('note') && 'border-danger')}
                  placeholder={t('expert.col.note')}
                  value={p.note}
                  onChange={(e) => patch(i, { note: e.target.value })}
                />
              </li>
            );
          })}
        </ol>

        <div className="flex flex-wrap items-center gap-3">
          <Btn size="sm" icon={<Plus className="size-4" aria-hidden="true" />} onClick={add} disabled={parts.length >= MAX_PARTS}>
            {t('expert.split.addPart')}
          </Btn>
          <p className={cx('text-[0.8125rem] tabular', left === 0n ? 'text-positive' : 'text-danger')} role="status">
            {left === 0n
              ? t('expert.split.exact')
              : mode === 'percent' && left > 0n
                ? t('expert.split.percentSum', { value: percentText(shareOf(Number(sum), total)) })
                : left > 0n
                  ? t('expert.split.remainder', { amount: formatMoney(left, currency) })
                  : t('expert.split.over', { amount: formatMoney(-left, currency) })}
          </p>
        </div>
        {mode === 'percent' ? <p className="text-xs text-ink-muted">{t('expert.split.lastTakesRest')}</p> : null}
        {errorText && !(error?.part === null && error.field === 'total') ? (
          <p className="text-[0.8125rem] text-danger" role="alert">
            {errorText}
          </p>
        ) : null}
      </div>
    </Dialog>
  );
}
