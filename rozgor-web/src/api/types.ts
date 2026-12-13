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
export type TransactionBatch = Schemas['TransactionBatch'];
export type TransactionBatchOperation = Schemas['TransactionBatchOperation'];
export type TransactionBatchResult = Schemas['TransactionBatchResult'];
export type FrequentExpense = Schemas['FrequentExpense'];
export type AccountStatement = Schemas['AccountStatement'];
export type AccountCheckpoint = Schemas['AccountCheckpoint'];
export type AccountCheckpointDetail = Schemas['AccountCheckpointDetail'];
export type AccountCheckpointChange = Schemas['AccountCheckpointChange'];
export type AccountCheckpointCreate = Schemas['AccountCheckpointCreate'];
export type AccountCheckpointUpdate = Schemas['AccountCheckpointUpdate'];
export type AccountCheckpointStatus = Schemas['AccountCheckpointStatus'];
export type TransactionReconciledMark = Schemas['TransactionReconciledMark'];
export type TransactionBatchOpening = Schemas['TransactionBatchOpening'];
export type StatementRule = Schemas['StatementRule'];
export type StatementRuleInput = Schemas['StatementRuleInput'];
export type StatementRuleUpdate = Schemas['StatementRuleUpdate'];
export type StatementRuleKind = Schemas['StatementRuleKind'];
export type StatementRuleMatch = Schemas['StatementRuleMatch'];
export type Summary = Schemas['Summary'];
export type Counterparty = Schemas['Counterparty'];
export type CounterpartyInput = Schemas['CounterpartyInput'];
export type CounterpartyKind = Counterparty['kind'];
/**
 * updateCounterparty body. `kind` comes out required (CounterpartyInput gives it a default, meant
 * for creation), so edits always send the current kind — which also keeps a server that applies the
 * default from resetting it.
 */
export type CounterpartyPatch = NonNullable<operations['updateCounterparty']['requestBody']>['content']['application/json'];
export type Debt = Schemas['Debt'];
export type DebtCreate = Schemas['DebtCreate'];
export type DebtUpdate = Schemas['DebtUpdate'];
export type DebtDirection = DebtCreate['direction'];
export type ConfirmStatus = Transaction['confirmStatus'];
export type TransferPurpose = NonNullable<TransactionCreate['purpose']>;
export type InternalDebtMode = NonNullable<TransactionCreate['internalDebt']>;
export type DebtListState = NonNullable<NonNullable<operations['listDebts']['parameters']['query']>['state']>;

export type Property = Schemas['Property'];
export type PropertyInput = Schemas['PropertyInput'];
export type PropertyKind = Property['kind'];
export type PropertyPatch = NonNullable<operations['updateProperty']['requestBody']>['content']['application/json'];
export type UtilityKind = Schemas['UtilityKind'];
export type UtilityUnit = UtilityService['unit'];
export type TariffTier = Schemas['TariffTier'];
export type MeterReading = Schemas['MeterReading'];
export type MeterReadingInput = Schemas['MeterReadingInput'];
export type UtilityStatus = Schemas['UtilityStatus'];
export type UtilityService = Schemas['UtilityService'];
export type UtilityServiceInput = Schemas['UtilityServiceInput'];
export type UtilityServicePatch = NonNullable<operations['updateUtilityService']['requestBody']>['content']['application/json'];
export type RecurringRule = Schemas['RecurringRule'];
export type RecurringRuleInput = Schemas['RecurringRuleInput'];
export type RecurringRulePatch = NonNullable<operations['updateRecurringRule']['requestBody']>['content']['application/json'];
export type RecurringFrequency = RecurringRule['frequency'];
export type PocketMoneyRule = Schemas['PocketMoneyRule'];
export type PocketMoneyRuleInput = Schemas['PocketMoneyRuleInput'];
export type PocketMoneyRulePatch = NonNullable<operations['updatePocketMoneyRule']['requestBody']>['content']['application/json'];
export type PocketMoneyPayment = Schemas['PocketMoneyPayment'];
export type PocketFrequency = PocketMoneyRule['frequency'];

export type Rates = Schemas['Rates'];
export type Budget = Schemas['Budget'];
export type BudgetInput = Schemas['BudgetInput'];
export type BudgetPatch = NonNullable<operations['updateBudget']['requestBody']>['content']['application/json'];
export type Goal = Schemas['Goal'];
export type GoalCreate = Schemas['GoalCreate'];
export type GoalUpdate = Schemas['GoalUpdate'];
export type HouseholdChat = Schemas['HouseholdChat'];
export type HouseholdChatPatch = NonNullable<operations['updateHouseholdChat']['requestBody']>['content']['application/json'];
export type MonthlyAnalyticsRow = operations['getMonthlyAnalytics']['responses'][200]['content']['application/json']['items'][number];
export type BreakdownRow = operations['getBreakdown']['responses'][200]['content']['application/json']['items'][number];
export type BreakdownBy = operations['getBreakdown']['parameters']['query']['by'];
export type UnusualSpending = Schemas['UnusualSpending'];
export type UnusualCategory = Schemas['UnusualCategory'];

export type TransactionListQuery = NonNullable<operations['listTransactions']['parameters']['query']>;
export type CreateInviteBody = NonNullable<operations['createInvite']['requestBody']>['content']['application/json'];
export type AddMemberBody = NonNullable<operations['addVirtualMember']['requestBody']>['content']['application/json'];
export type UpdateMemberBody = NonNullable<operations['updateMember']['requestBody']>['content']['application/json'];
export type UpdateHouseholdBody = NonNullable<operations['updateHousehold']['requestBody']>['content']['application/json'];

// Phase 5: family circles, shared pots, the gift ledger.
export type Circle = Schemas['Circle'];
export type CircleHousehold = Schemas['CircleHousehold'];
export type CircleInvite = Schemas['CircleInvite'];
export type CircleInviteCreated = operations['createCircleInvite']['responses'][201]['content']['application/json'];
export type CircleCreate = NonNullable<operations['createCircle']['requestBody']>['content']['application/json'];
export type CirclePatch = NonNullable<operations['updateCircle']['requestBody']>['content']['application/json'];
export type CircleHouseholdPatch = NonNullable<operations['updateCircleHousehold']['requestBody']>['content']['application/json'];
export type CirclesOverview = Schemas['CirclesOverview'];
export type Pot = Schemas['Pot'];
export type PotKind = Pot['kind'];
export type PotDetail = Schemas['PotDetail'];
export type PotMember = Schemas['PotMember'];
export type PotBalance = Schemas['PotBalance'];
export type PotSettlement = Schemas['PotSettlement'];
export type PotCreate = Schemas['PotCreate'];
export type PotUpdate = Schemas['PotUpdate'];
export type PotRecord = Schemas['PotRecord'];
export type PotEntry = Schemas['PotEntry'];
export type PotEntryCreate = Schemas['PotEntryCreate'];
export type PotEntryPatch = NonNullable<operations['updatePotEntry']['requestBody']>['content']['application/json'];
export type PotListState = NonNullable<NonNullable<operations['listPots']['parameters']['query']>['state']>;
// Gap (navbatli jamgʻarma): a pot of kind `gap`; payments are its transfers.
export type Gap = Schemas['Gap'];
export type GapDetail = Schemas['GapDetail'];
export type GapRound = Schemas['GapRound'];
export type GapRoundSummary = Schemas['GapRoundSummary'];
export type GapPayment = Schemas['GapPayment'];
export type GapCreate = Schemas['GapCreate'];
export type GapUpdate = Schemas['GapUpdate'];
export type GapPaymentCreate = Schemas['GapPaymentCreate'];
export type GapRecord = Schemas['GapRecord'];
export type GapLedgerAccount = Schemas['GapLedgerAccount'];
export type GapPeriod = Gap['period'];
// Xonadonlararo kommunal: a household's utility service shared with a circle, paid by another.
export type SharedUtility = Schemas['SharedUtility'];
export type SharedUtilityPayment = Schemas['SharedUtilityPayment'];
export type SharedUtilityPaymentCreate = Schemas['SharedUtilityPaymentCreate'];
export type ServiceCircleShare = Schemas['ServiceCircleShare'];
export type SharedUtilitiesList = operations['listSharedUtilities']['responses'][200]['content']['application/json'];
export type Gift = Schemas['Gift'];
export type GiftInput = Schemas['GiftInput'];
export type GiftDirection = Gift['direction'];
export type GiftPage = operations['listGifts']['responses'][200]['content']['application/json'];
export type GiftTotal = GiftPage['totals'][number];
