/**
 * Exact BigInt calculator for inline amount expressions ("45 000 + 12 000", "15 000 * 3").
 * No floats ever touch money: every operand is parsed in minor units (scale = 10^exponent),
 * multiplication/division scale back with half-up rounding, and results outside MAX_MINOR fail.
 */
import { MAX_MINOR, minorToInput, parseAmount, type AmountOptions } from './amount';
import { currencyInfo } from './money';

const OP_RE = /[+\-−*×/÷]/;

export function isCalcExpression(text: string): boolean {
  const trimmed = text.trim();
  // Leading minus alone is a negative number, not an expression.
  const body = trimmed.startsWith('-') || trimmed.startsWith('−') ? trimmed.slice(1) : trimmed;
  return OP_RE.test(body);
}

/** Keeps characters legal in an inline amount expression; returns null on invalid keystrokes. */
export function sanitizeCalcInput(raw: string): string | null {
  if (!/^[\d\s.,+\-−*×/÷]*$/.test(raw)) return null;
  // Never allow two operators back-to-back.
  if (/[+\-−*×/÷]\s*[+*×/÷]/.test(raw)) return null;
  return raw;
}

/**
 * Evaluates a left-to-right arithmetic expression with standard precedence (*, / before +, -).
 * Returns minor units as BigInt, or null if incomplete / invalid / out of range.
 */
export function evalAmountExpression(text: string, currency: string, options: AmountOptions = {}): bigint | null {
  const trimmed = text.trim();
  if (!trimmed || !isCalcExpression(trimmed)) return null;

  const { exponent } = currencyInfo(currency);
  const scale = 10n ** BigInt(exponent);

  // Tokenize into numbers and operators (+, -, *, /).
  const tokens: ({ kind: 'num'; minor: bigint } | { kind: 'op'; op: '+' | '-' | '*' | '/' })[] = [];
  let i = 0;
  const s = trimmed.replace(/×/g, '*').replace(/÷/g, '/').replace(/−/g, '-');

  while (i < s.length) {
    while (i < s.length && /\s/.test(s[i]!)) i++;
    if (i >= s.length) break;

    const expectNum = tokens.length === 0 || tokens[tokens.length - 1]!.kind === 'op';
    if (expectNum) {
      const start = i;
      if (s[i] === '-') i++;
      while (i < s.length && /[\d.,\s\u00a0\u2009\u202f]/.test(s[i]!)) i++;
      const chunk = s.slice(start, i).trim();
      if (!chunk || chunk === '-') return null;
      const parsed = parseAmount(chunk, currency, { allowNegative: true });
      if (!parsed.ok) return null;
      tokens.push({ kind: 'num', minor: parsed.minor });
    } else {
      const ch = s[i]!;
      if (ch !== '+' && ch !== '-' && ch !== '*' && ch !== '/') return null;
      tokens.push({ kind: 'op', op: ch });
      i++;
    }
  }

  if (tokens.length < 3 || tokens[tokens.length - 1]!.kind !== 'num') return null;

  // Pass 1: * and /
  const reduced: ({ kind: 'num'; minor: bigint } | { kind: 'op'; op: '+' | '-' })[] = [tokens[0]! as { kind: 'num'; minor: bigint }];
  for (let idx = 1; idx < tokens.length; idx += 2) {
    const opTok = tokens[idx]!;
    const rhsTok = tokens[idx + 1]!;
    if (opTok.kind !== 'op' || rhsTok.kind !== 'num') return null;
    if (opTok.op === '*' || opTok.op === '/') {
      const lhs = reduced.pop()!;
      if (lhs.kind !== 'num') return null;
      let val: bigint;
      if (opTok.op === '*') {
        // Both sides are scaled by `scale`; divide by `scale` with half-up rounding.
        const prod = lhs.minor * rhsTok.minor;
        const sign = prod < 0n ? -1n : 1n;
        const abs = prod < 0n ? -prod : prod;
        val = sign * ((abs + scale / 2n) / scale);
      } else {
        if (rhsTok.minor === 0n) return null;
        const num = lhs.minor * scale;
        const sign = (num < 0n) !== (rhsTok.minor < 0n) ? -1n : 1n;
        const a = num < 0n ? -num : num;
        const b = rhsTok.minor < 0n ? -rhsTok.minor : rhsTok.minor;
        val = sign * ((a + b / 2n) / b);
      }
      if (val > MAX_MINOR || val < -MAX_MINOR) return null;
      reduced.push({ kind: 'num', minor: val });
    } else {
      reduced.push({ kind: 'op', op: opTok.op }, rhsTok);
    }
  }

  // Pass 2: + and -
  let acc = (reduced[0] as { kind: 'num'; minor: bigint }).minor;
  for (let idx = 1; idx < reduced.length; idx += 2) {
    const opTok = reduced[idx]!;
    const rhsTok = reduced[idx + 1]!;
    if (opTok.kind !== 'op' || rhsTok.kind !== 'num') return null;
    acc = opTok.op === '+' ? acc + rhsTok.minor : acc - rhsTok.minor;
    if (acc > MAX_MINOR || acc < -MAX_MINOR) return null;
  }

  if (acc < 0n && !options.allowNegative) return null;
  return acc;
}

/** Evaluates an expression into editable amount text, or returns null. */
export function resolveAmountExpression(text: string, currency: string, options: AmountOptions = {}): string | null {
  const minor = evalAmountExpression(text, currency, options);
  return minor === null ? null : minorToInput(minor, currency);
}

/** Appends "000" to a UZS-style whole amount (or starts with "1 000" when empty). */
export function appendThousands(text: string, currency: string, options: AmountOptions = {}): string | null {
  const trimmed = text.trim();
  if (!trimmed) return '1 000';
  if (isCalcExpression(trimmed)) {
    const resolved = resolveAmountExpression(trimmed, currency, options);
    if (!resolved) return null;
    return appendThousands(resolved, currency, options);
  }
  const compact = trimmed.replace(/\s+/g, '');
  if (/[.,]/.test(compact)) return null;
  const candidate = `${compact}000`;
  const parsed = parseAmount(candidate, currency, options);
  if (!parsed.ok) return null;
  return minorToInput(parsed.minor, currency);
}
