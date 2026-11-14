import { createContext, useContext } from 'react';
import { useHousehold } from '../../api/queries';
import type { Household, Member, MeResponse } from '../../api/types';
import { safeTimezone } from '../../lib/dates';
import { can, type Capability } from './permissions';

export interface CurrentHousehold {
  household: Household;
  me: MeResponse;
  /** Validated IANA zone of the household (falls back to Asia/Tashkent). */
  timezone: string;
  can: (capability: Capability) => boolean;
}

export const CurrentHouseholdContext = createContext<CurrentHousehold | null>(null);

export function makeCurrentHousehold(household: Household, me: MeResponse): CurrentHousehold {
  return {
    household,
    me,
    timezone: safeTimezone(household.timezone),
    can: (capability) => can(household.myRole, capability),
  };
}

/** The household the signed-in screens work on. Only valid under <SignedIn>. */
export function useCurrentHousehold(): CurrentHousehold {
  const value = useContext(CurrentHouseholdContext);
  if (!value) throw new Error('useCurrentHousehold outside of a selected household');
  return value;
}

/** Members of the current household (from the detail endpoint; empty while loading). */
export function useMembers(): { members: Member[]; isPending: boolean } {
  const { household } = useCurrentHousehold();
  const query = useHousehold(household.id);
  return { members: query.data?.members ?? [], isPending: query.isPending };
}
