import { describe, expect, it } from 'vitest';
import { appendThousands, evalAmountExpression, isCalcExpression, resolveAmountExpression } from './amountCalc';

describe('amountCalc (exact BigInt expressions)', () => {
  it('detects arithmetic expressions without flagging plain negative numbers', () => {
    expect(isCalcExpression('45 000 + 12 000')).toBe(true);
    expect(isCalcExpression('15000*3')).toBe(true);
    expect(isCalcExpression('-3 000')).toBe(false);
    expect(isCalcExpression('150 000')).toBe(false);
  });

  it('evaluates +, -, *, / with standard precedence in minor units', () => {
    expect(evalAmountExpression('45 000 + 12 000', 'UZS')).toBe(5_700_000n);
    expect(evalAmountExpression('10 000 + 15 000 × 3', 'UZS')).toBe(5_500_000n);
    expect(evalAmountExpression('100 000 − 25 000', 'UZS')).toBe(7_500_000n);
    expect(evalAmountExpression('10 / 3', 'USD')).toBe(333n);
    expect(resolveAmountExpression('45 000 + 12 000', 'UZS')).toBe('57 000');
  });

  it('rejects negative results unless allowNegative, division by zero and incomplete expressions', () => {
    expect(evalAmountExpression('10 - 25', 'UZS')).toBeNull();
    expect(evalAmountExpression('10 - 25', 'UZS', { allowNegative: true })).toBe(-1_500n);
    expect(evalAmountExpression('100 / 0', 'UZS')).toBeNull();
    expect(evalAmountExpression('45 000 +', 'UZS')).toBeNull();
  });

  it('appends thousands cleanly for UZS entry', () => {
    expect(appendThousands('', 'UZS')).toBe('1 000');
    expect(appendThousands('45', 'UZS')).toBe('45 000');
    expect(appendThousands('12,5', 'UZS')).toBeNull();
  });
});
