import type { CallCard, CallCardFields, Practice } from '../types'

export const RELATIONSHIPS = ['self', 'parent_guardian', 'caregiver', 'other_authorized'] as const

export const PREFERRED_DAYS = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'] as const

export const RELATIONSHIP_KEYS: Record<string, string> = {
  self: 'card_rel_self',
  parent_guardian: 'card_rel_parent_guardian',
  caregiver: 'card_rel_caregiver',
  other_authorized: 'card_rel_other_authorized',
}

export const DAY_KEYS: Record<string, string> = {
  mon: 'card_day_mon',
  tue: 'card_day_tue',
  wed: 'card_day_wed',
  thu: 'card_day_thu',
  fri: 'card_day_fri',
  sat: 'card_day_sat',
  sun: 'card_day_sun',
}

export function emptyFields(marketID: string, locale: string, mode: 'specific_practice' | 'any_suitable', practice: Practice | null): CallCardFields {
  return {
    market_id: marketID,
    locale,
    target: {
      mode,
      practice_id: practice?.id ?? null,
      specialty_code: null,
      max_credit_spend: 1,
    },
    requester: { full_name: '', relationship: 'self' },
    patient: { full_name: '', date_of_birth: '' },
    reason: '',
    preferences: {
      preferred_days: [],
      preferred_time_windows: [],
      call_language: practice?.supported_call_languages?.[0] ?? '',
      excluded_practice_ids: [],
      exclusions: '',
      notes: '',
    },
  }
}

export function fieldsFromCard(card: CallCard): CallCardFields {
  return {
    market_id: card.market_id,
    locale: card.locale,
    target: {
      mode: card.target.mode,
      practice_id: card.target.practice_id ?? null,
      specialty_code: card.target.specialty_code ?? null,
      max_credit_spend: card.target.max_credit_spend,
    },
    requester: { ...card.requester },
    patient: { ...card.patient },
    reason: card.reason,
    preferences: {
      preferred_days: [...(card.preferences.preferred_days ?? [])],
      preferred_time_windows: (card.preferences.preferred_time_windows ?? []).map((window) => ({ ...window })),
      call_language: card.preferences.call_language,
      excluded_practice_ids: [...(card.preferences.excluded_practice_ids ?? [])],
      exclusions: card.preferences.exclusions ?? '',
      notes: card.preferences.notes ?? '',
    },
  }
}

/** The transport shape never contains server fields (id/status/revision/consent). */
export function toPayload(fields: CallCardFields): CallCardFields {
  return {
    market_id: fields.market_id,
    locale: fields.locale,
    target: {
      mode: fields.target.mode,
      practice_id: fields.target.practice_id ?? null,
      specialty_code: fields.target.specialty_code ?? null,
      max_credit_spend: fields.target.max_credit_spend,
    },
    requester: {
      full_name: fields.requester.full_name,
      relationship: fields.requester.relationship,
    },
    patient: {
      full_name: fields.patient.full_name,
      date_of_birth: fields.patient.date_of_birth || null,
    },
    reason: fields.reason,
    preferences: {
      preferred_days: fields.preferences.preferred_days ?? [],
      preferred_time_windows: fields.preferences.preferred_time_windows ?? [],
      call_language: fields.preferences.call_language,
      excluded_practice_ids: fields.preferences.excluded_practice_ids ?? [],
      exclusions: fields.preferences.exclusions ?? '',
      notes: fields.preferences.notes ?? '',
    },
  }
}
