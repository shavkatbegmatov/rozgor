/** The words for a row's reconciliation marks: the grid cell's tooltip and the inspector's lines. */
import { dayKey, shiftDay, timeOfDay } from '../../../lib/dates';
import { formatDay } from '../../../lib/dateLabels';
import { formatMoney } from '../../../lib/money';
import type { Loss, Mark, RowMarks } from '../model/marks';
import type { FormatContext } from './format';

/** A signed effect on an account: "+50 000 soʻm", "−25 000 soʻm". */
export function signedMoney(minor: number | bigint, currency: string): string {
  return `${BigInt(minor) > 0n ? '+' : ''}${formatMoney(minor, currency)}`;
}

/** "14-noyabr, 09:30" in the household's zone. */
export function whenText(at: string, fmt: FormatContext, today: string): string {
  return `${formatDay(fmt.t, dayKey(at, fmt.timezone), today)}, ${timeOfDay(at, fmt.timezone)}`;
}

/** A checkpoint's instant: "12-noyabr, kun oxiri" at midnight (the end of the previous day), else day and time. */
export function checkpointWhen(at: string, fmt: FormatContext, today: string): string {
  const time = timeOfDay(at, fmt.timezone);
  const day = dayKey(at, fmt.timezone);
  return time === '00:00' ? fmt.t('expert.cp.endOfDay', { date: formatDay(fmt.t, shiftDay(day, -1), today) }) : `${formatDay(fmt.t, day, today)}, ${time}`;
}

const accountName = (id: number, fmt: FormatContext) => fmt.account(id)?.name ?? '…';

/** What the checkpoint confirmed: "tekshirilganda: −25 000 soʻm, 12-fevral, 09:30". */
export function confirmedText(mark: Mark, fmt: FormatContext, today: string): string {
  const currency = fmt.account(mark.accountId)?.currency ?? '';
  return fmt.t('expert.mark.confirmed', { value: `${signedMoney(mark.amountMinor, currency)}, ${whenText(mark.occurredAt, fmt, today)}` });
}

/** One mark that does not hold (or will not): "Naqd: tekshiruvdan keyin oʻzgargan · tekshirilganda: …". */
export function lossText(mark: Mark, why: Loss, fmt: FormatContext, today: string): string {
  return `${fmt.t('expert.mark.item', { account: accountName(mark.accountId, fmt), state: fmt.t(`expert.mark.state.${why}`) })} · ${confirmedText(mark, fmt, today)}`;
}

export const onlyMoved = (marks: RowMarks) => marks.kind === 'broken' && marks.broken.every((b) => b.why === 'moved');

/** The cell's tooltip (empty: no marks). */
export function markTitle(marks: RowMarks, fmt: FormatContext, today: string): string {
  const t = fmt.t;
  switch (marks.kind) {
    case 'none':
      return '';
    case 'ok':
      return t('expert.mark.ok');
    case 'partial':
      return t('expert.mark.partial', { account: marks.missing.map((id) => accountName(id, fmt)).join(', ') });
    case 'broken':
      return [t(onlyMoved(marks) ? 'expert.mark.movedOnly' : 'expert.mark.broken'), ...marks.broken.map((b) => lossText(b.mark, b.why, fmt, today))].join('\n');
    case 'warn':
      return [
        ...(marks.losses.length > 0 ? [t('expert.mark.lose'), ...marks.losses.map((l) => lossText(l.mark, l.why, fmt, today))] : []),
        ...marks.enters.map((id) => t('expert.mark.enters', { account: accountName(id, fmt) })),
      ].join('\n');
  }
}
