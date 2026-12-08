/**
 * The bank statement being worked on, kept while the app is open — per user and household, one at a
 * time — so closing the dialog (or leaving the workbench) loses nothing. Memory only, like the draft:
 * a statement is financial data, so it never reaches storage, a URL or a log, and a reload, a new tab
 * or logout forgets it. The statement module itself stays in its lazy chunk: only its type is named.
 */
import type { StatementDoc } from '../tools/statement/doc';
import { forgetOnLogout } from './logout';

export interface KeptStatement {
  doc: StatementDoc;
  /** Data rows read (for the tools list, which does not load the statement model). */
  rows: number;
}

const kept = new Map<string, KeptStatement>();
const keyOf = (userId: number, hid: number) => `${userId}:${hid}`;

export function readStatement(userId: number, hid: number): KeptStatement | null {
  return kept.get(keyOf(userId, hid)) ?? null;
}

export function writeStatement(userId: number, hid: number, statement: KeptStatement | null): void {
  if (statement) kept.set(keyOf(userId, hid), statement);
  else kept.delete(keyOf(userId, hid));
}

forgetOnLogout(() => kept.clear());
