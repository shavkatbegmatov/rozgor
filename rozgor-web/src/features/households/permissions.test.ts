import { describe, expect, it } from 'vitest';
import type { Role } from '../../api/types';
import { assignableRoles, can, canEditTransaction, type Capability } from './permissions';

// The contract's role table, row by row (docs/openapi.yaml header).
const TABLE: Record<Capability, Role[]> = {
  'ledger.read': ['owner', 'adult', 'proxy', 'viewer'],
  'tx.write': ['owner', 'adult', 'proxy'],
  'ledger.manage': ['owner', 'adult'],
  'household.manage': ['owner'],
  'utilities.manage': ['owner', 'adult'],
  'plan.manage': ['owner', 'adult'],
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

  it('assignable roles: virtual members are adult or child; real members never child', () => {
    expect(assignableRoles(true)).toEqual(['adult', 'child']);
    expect(assignableRoles(false)).not.toContain('child');
  });
});
