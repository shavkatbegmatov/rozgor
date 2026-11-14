import type { components } from './schema';

// Convenience aliases over the generated contract types. Never hand-write API shapes.
type Schemas = components['schemas'];
export type User = Schemas['User'];
export type Household = Schemas['Household'];
export type HouseholdDetail = Schemas['HouseholdDetail'];
export type Member = Schemas['Member'];
export type MeResponse = Schemas['MeResponse'];
export type PublicConfig = Schemas['PublicConfig'];
export type LoginLink = Schemas['LoginLink'];
export type LoginPollResult = Schemas['LoginPollResult'];
export type AuthSession = Schemas['AuthSession'];
export type Locale = Schemas['Locale'];
export type Role = Schemas['Role'];
export type ApiErrorBody = Schemas['Error'];
