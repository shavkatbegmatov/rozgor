/**
 * How «Izoh qoidalari» are named on screen: what a rule makes of a row, where it applies, and what a
 * refused write means. Shared by the «Yangi» list and the rules manager.
 */
import { ApiError } from '../../../../api/errors';
import type { StatementRule } from '../../../../api/types';
import { categoryLabel } from '../../model/arrange';
import { RULES_MAX, ruleTarget, type TextError } from './rules';
import type { Kind } from './suggest';
import type { Target } from './targets';
import type { StatementHost } from './view';

type Names = Pick<StatementHost, 't' | 'lookups' | 'accountName'>;

/** An account as the workbench names it. */
export const accountText = (host: Names, id: number) => host.accountName(id) || host.lookups.account(id)?.name || `#${id}`;

/** What a row becomes, worded as the picker words it («Oʻtkazma → Naqd», a category). */
export function targetText(host: Names, kind: Kind, target: Target | null): string {
  if (!target) return '';
  if (target.kind === 'transfer') return host.t(kind === 'expense' ? 'expert.stmt.fresh.transferOut' : 'expert.stmt.fresh.transferIn', { account: accountText(host, target.accountId) });
  return categoryLabel(target.id, host.lookups) || `#${target.id}`;
}

export const ruleTargetText = (host: Names, rule: StatementRule) => targetText(host, rule.kind, ruleTarget(rule));

/** Where a rule applies: one account's statement, or any. */
export const scopeText = (host: Names, accountId: number | null) => (accountId === null ? host.t('expert.rules.anyAccount') : accountText(host, accountId));

/** A refused write, as the user reads it. `exists`: the rule the server named (`409 rule_exists`). */
export interface RuleFailure {
  message: string;
  exists?: number;
  /** The text field's reason, when the server named it. */
  text?: TextError;
}

const TEXT_ERRORS = new Set<string>(['required', 'too_long', 'too_short', 'invalid']);

export function ruleFailure(t: StatementHost['t'], error: unknown): RuleFailure {
  const code = error instanceof ApiError ? error.code : null;
  const details = error instanceof ApiError ? error.details : undefined;
  if (code === 'limit_reached') {
    const max = typeof details?.max === 'number' ? details.max : RULES_MAX;
    return { message: t('expert.rules.err.limit', { max }) };
  }
  if (code === 'archived') return { message: t('expert.rules.err.archived') };
  if (code === 'currency_mismatch') return { message: t('expert.rules.err.currency') };
  if (code === 'rule_exists') return { message: t('expert.rules.err.exists'), exists: typeof details?.ruleId === 'number' ? details.ruleId : undefined };
  const fields = details?.fields as Record<string, unknown> | undefined;
  const text = typeof fields?.text === 'string' && TEXT_ERRORS.has(fields.text) ? (fields.text as TextError) : undefined;
  return { message: t('expert.rules.err.failed'), ...(text ? { text } : {}) };
}
