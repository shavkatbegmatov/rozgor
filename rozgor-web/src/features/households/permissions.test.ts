import { describe, expect, it } from 'vitest';
import type { Role } from '../../api/types';
import { assignableRoles, can, canEditTransaction, childCanEdit, INVITE_ROLES, recordsTransactions, type Capability } from './permissions';

// The contract's role table, row by row (docs/openapi.yaml header).
const TABLE: Record<Capability, Role[]> = {
  'ledger.read': ['owner', 'adult', 'proxy', 'viewer'],
  'tx.write': ['owner', 'adult', 'proxy'],
  'ledger.manage': ['owner', 'adult'],
  'household.manage': ['owner'],
  'utilities.manage': ['owner', 'adult'],
  'plan.manage': ['owner', 'adult'],
  // Phase 6: a child sees only their own wallet; smart and offline entry for whoever records.
  'wallet.own': ['child'],
  'smart.entry': ['owner', 'adult', 'proxy', 'child'],
  // Expert mode: the workbench and its batch save.
  expert: ['owner', 'adult'],
};
const ROLES: Role[] = ['owner', 'adult', 'proxy', 'viewer', 'child'];

describe('role table', () => {
  for (const [capability, allowed] of Object.entries(TABLE) as [Capability, Role[]][]) {
    it(`${capability}: ${allowed.join(', ')}`, () => {
      for (const role of ROLES) expect(can(role, capability), role).toBe(allowed.includes(role));
    });
  }

  it('opening / adjustment rows: owner and adult only; other rows: whoever may write', () => {
    for (const role of ROLES) {
      for (const type of ['opening', 'adjustment'] as const) {
        expect(canEditTransaction(role, type), `${role} ${type}`).toBe(role === 'owner' || role === 'adult');
      }
      for (const type of ['expense', 'income', 'transfer'] as const) {
        expect(canEditTransaction(role, type), `${role} ${type}`).toBe(['owner', 'adult', 'proxy'].includes(role));
      }
    }
  });

  it('assignable roles: virtual members are adult or child; real members any role, child included (phase 6)', () => {
    expect(assignableRoles(true)).toEqual(['adult', 'child']);
    expect(assignableRoles(false)).toEqual(['owner', 'adult', 'proxy', 'viewer', 'child']);
    expect(INVITE_ROLES).toContain('child');
  });

  it('a child edits only plain movements they entered themselves', () => {
    expect(childCanEdit({ createdBy: 7, type: 'expense' }, 7)).toBe(true);
    expect(childCanEdit({ createdBy: 7, type: 'transfer' }, 7)).toBe(true);
    expect(childCanEdit({ createdBy: 3, type: 'expense' }, 7)).toBe(false);
    expect(childCanEdit({ createdBy: 7, type: 'opening' }, 7)).toBe(false);
  });

  it('who records transactions (the evening reminder; the server\'s WriteWallet): everyone but a viewer', () => {
    const roles: Role[] = ['owner', 'adult', 'proxy', 'viewer', 'child'];
    expect(roles.filter(recordsTransactions)).toEqual(['owner', 'adult', 'proxy', 'child']);
  });
});
