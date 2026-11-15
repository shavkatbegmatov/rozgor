/**
 * The service form: defaults per kind, validation, request bodies (createUtilityService /
 * updateUtilityService). Pure, unit-tested.
 */
import type { Category, UtilityKind, UtilityService, UtilityServiceInput, UtilityServicePatch, UtilityUnit } from '../../api/types';
import { KINDS, defaultCategoryId } from './kinds';
import { MAX_TIERS, draftFromTiers, tiersFromDraft, type TierDraft, type TierErrors } from './tariff';

export interface ServiceFormState {
  propertyId: number | null;
  kind: UtilityKind;
  name: string;
  /** The name was typed by the user: changing the kind no longer replaces it. */
  nameEdited: boolean;
  provider: string;
  accountNumber: string;
  unit: UtilityUnit;
  prepaid: boolean;
  tiers: TierDraft[];
  categoryId: number | null;
  billingDay: number | null;
  readingDay: number | null;
}

export const NAME_MAX = 60;
export const PROVIDER_MAX = 80;
export const ACCOUNT_NUMBER_MAX = 40;

const emptyTiers = (count: number): TierDraft[] => Array.from({ length: Math.min(count, MAX_TIERS) }, () => ({ upTo: '', price: '' }));

/** A new service of `kind`: its default name (from the dictionary), unit, category and tariff rows. */
export function newServiceState(kind: UtilityKind, propertyId: number | null, categories: readonly Category[], defaultName: string): ServiceFormState {
  const d = KINDS[kind];
  return {
    propertyId,
    kind,
    name: defaultName,
    nameEdited: false,
    provider: '',
    accountNumber: '',
    unit: d.unit,
    prepaid: false,
    tiers: emptyTiers(d.unit === 'none' ? 0 : d.tiers),
    categoryId: defaultCategoryId(kind, categories),
    billingDay: null,
    readingDay: null,
  };
}

/** Picking another kind on a new service: its defaults, keeping what the user already typed. */
export function switchKind(state: ServiceFormState, kind: UtilityKind, categories: readonly Category[], defaultName: string): ServiceFormState {
  const d = KINDS[kind];
  const metered = d.unit !== 'none';
  const tiersTouched = state.tiers.some((t) => t.upTo.trim() || t.price.trim());
  return {
    ...state,
    kind,
    name: state.nameEdited ? state.name : defaultName,
    unit: d.unit,
    tiers: !metered ? [] : tiersTouched ? state.tiers : emptyTiers(d.tiers),
    categoryId: defaultCategoryId(kind, categories) ?? state.categoryId,
    readingDay: metered ? state.readingDay : null,
    prepaid: metered ? state.prepaid : false,
  };
}

export function serviceStateFrom(service: UtilityService): ServiceFormState {
  return {
    propertyId: service.propertyId,
    kind: service.kind,
    name: service.name,
    nameEdited: true,
    provider: service.provider,
    accountNumber: service.accountNumber,
    unit: service.unit,
    prepaid: service.prepaid,
    tiers: draftFromTiers(service.tariff, service.currency),
    categoryId: service.categoryId,
    billingDay: service.billingDay,
    readingDay: service.readingDay,
  };
}

export type ServiceField = 'property' | 'name' | 'provider' | 'accountNumber';
export type ServiceErrorCode = 'required' | 'too_long';
export interface ServiceErrors {
  fields: Partial<Record<ServiceField, ServiceErrorCode>>;
  tiers: TierErrors;
}

export const isMetered = (unit: UtilityUnit) => unit !== 'none';

export function validateServiceForm(state: ServiceFormState, currency: string): { errors: ServiceErrors; ok: boolean; tariff: UtilityServiceInput['tariff'] } {
  const fields: ServiceErrors['fields'] = {};
  if (state.propertyId === null) fields.property = 'required';
  const name = state.name.trim();
  if (!name) fields.name = 'required';
  else if (name.length > NAME_MAX) fields.name = 'too_long';
  if (state.provider.trim().length > PROVIDER_MAX) fields.provider = 'too_long';
  if (state.accountNumber.trim().length > ACCOUNT_NUMBER_MAX) fields.accountNumber = 'too_long';
  const metered = isMetered(state.unit);
  const { errors: tiers, tiers: tariff } = metered ? tiersFromDraft(state.tiers, currency) : { errors: [], tiers: [] };
  const ok = Object.keys(fields).length === 0 && tariff !== null;
  return { errors: { fields, tiers }, ok, tariff: tariff ?? [] };
}

export function buildServiceCreateBody(state: ServiceFormState, currency: string): { errors: ServiceErrors; body: UtilityServiceInput | null } {
  const { errors, ok, tariff } = validateServiceForm(state, currency);
  if (!ok || state.propertyId === null) return { errors, body: null };
  const metered = isMetered(state.unit);
  return {
    errors,
    body: {
      propertyId: state.propertyId,
      kind: state.kind,
      name: state.name.trim(),
      provider: state.provider.trim(),
      accountNumber: state.accountNumber.trim(),
      unit: state.unit,
      prepaid: metered && state.prepaid,
      tariff,
      categoryId: state.categoryId,
      billingDay: state.billingDay,
      readingDay: metered ? state.readingDay : null,
    },
  };
}

const sameTariff = (a: readonly { upTo: number | null; priceMinor: number }[], b: readonly { upTo: number | null; priceMinor: number }[]) =>
  a.length === b.length && a.every((t, i) => t.upTo === b[i]!.upTo && t.priceMinor === b[i]!.priceMinor);

/** Only the fields that changed. The kind stays as created; the unit is locked once readings exist. */
export function buildServicePatch(original: UtilityService, state: ServiceFormState): { errors: ServiceErrors; body: UtilityServicePatch | null } {
  const { errors, body: full } = buildServiceCreateBody(state, original.currency);
  if (!full) return { errors, body: null };
  const body: UtilityServicePatch = {};
  if (full.propertyId !== original.propertyId) body.propertyId = full.propertyId;
  if (full.name !== original.name) body.name = full.name;
  if (full.provider !== original.provider) body.provider = full.provider;
  if (full.accountNumber !== original.accountNumber) body.accountNumber = full.accountNumber;
  if (full.unit !== original.unit) body.unit = full.unit;
  if (full.prepaid !== original.prepaid) body.prepaid = full.prepaid;
  if (!sameTariff(full.tariff ?? [], original.tariff)) body.tariff = full.tariff;
  if (full.categoryId !== original.categoryId) body.categoryId = full.categoryId;
  if (full.billingDay !== original.billingDay) body.billingDay = full.billingDay;
  if (full.readingDay !== original.readingDay) body.readingDay = full.readingDay;
  return { errors, body };
}
