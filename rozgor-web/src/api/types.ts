import type { components, operations } from './schema';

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

export type Invite = Schemas['Invite'];
export type InviteCreated = Schemas['InviteCreated'];
export type Account = Schemas['Account'];
export type AccountType = Schemas['AccountType'];
export type AccountCreate = Schemas['AccountCreate'];
export type AccountUpdate = Schemas['AccountUpdate'];
export type Category = Schemas['Category'];
export type CategoryKind = Schemas['CategoryKind'];
export type CategoryCreate = Schemas['CategoryCreate'];
export type CategoryUpdate = Schemas['CategoryUpdate'];
export type IconKey = Schemas['IconKey'];
export type Transaction = Schemas['Transaction'];
export type TransactionType = Schemas['TransactionType'];
export type TransactionCreate = Schemas['TransactionCreate'];
export type TransactionUpdate = Schemas['TransactionUpdate'];
export type TransactionPage = Schemas['TransactionPage'];
export type Summary = Schemas['Summary'];

export type TransactionListQuery = NonNullable<operations['listTransactions']['parameters']['query']>;
export type CreateInviteBody = NonNullable<operations['createInvite']['requestBody']>['content']['application/json'];
export type AddMemberBody = NonNullable<operations['addVirtualMember']['requestBody']>['content']['application/json'];
export type UpdateMemberBody = NonNullable<operations['updateMember']['requestBody']>['content']['application/json'];
export type UpdateHouseholdBody = NonNullable<operations['updateHousehold']['requestBody']>['content']['application/json'];
