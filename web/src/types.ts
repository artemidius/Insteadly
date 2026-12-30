// Mirrors the Go domain JSON (snake_case, RFC 3339 timestamps). The SPA consumes the API
// verbatim; there is deliberately no second DTO layer.

export type OrderStatus =
  | 'created'
  | 'paid'
  | 'scheduled'
  | 'dialing'
  | 'ringing'
  | 'in_call'
  | 'finished'

export type OutcomeKind = 'booked' | 'callback_needed' | 'failed' | 'aborted'

export interface TimeRange {
  start: string
  end: string
}

export interface Clinic {
  name: string
  phone: string
}

export interface Patient {
  full_name: string
  phone: string
  birth_date?: string
  insurance_number?: string
  reason: string
  preferred_slots: TimeRange[]
}

export interface RecordingFlags {
  recording: boolean | null
  transcript: boolean | null
  audio: boolean | null
}

export interface BookedSlot {
  date_time: string
  doctor: string
  practice: string
}

export interface Outcome {
  kind: OutcomeKind
  detail: string
  booked_slot?: BookedSlot
  callback_at?: string
  fail_reason?: string
}

export interface AttemptRecord {
  number: number
  outcome: Outcome
  started_at: string
  ended_at: string
}

export interface Order {
  id: string
  status: OrderStatus
  clinic: Clinic
  patient: Patient
  outcome: Outcome | null
  recording: RecordingFlags | null
  created_at: string
  updated_at: string
  attempts: number
  next_attempt_at?: string
  attempt_history?: AttemptRecord[]
  user_id?: string
  paid_at?: string
  payment_reference?: string
}

export interface OrderCreateInput {
  clinic: Clinic
  patient: Patient
}

export type UserRole = 'user' | 'admin'

export interface User {
  id: string
  email: string
  email_verified: boolean
  phone_number?: string
  phone_verified: boolean
  role?: UserRole
  created_at: string
}

export interface MoneySpent {
  currency: string
  amount_minor: number
}

export interface AdminUserSummary {
  id: string
  email: string
  role: UserRole
  suspended: boolean
  created_at: string
  calls_made: number
  money_spent: MoneySpent[]
}

export interface AdminUsersResponse {
  users: AdminUserSummary[]
  next_cursor: string
}

export interface PromoCode {
  id: string
  code: string
  points: number
  activate_before: string
  activation_limit: number
  activations_used: number
  created_at: string
}

export interface PromoCodesResponse {
  promo_codes: PromoCode[]
  next_cursor: string
}

export interface PromoCodeCreateInput {
  points: number
  activate_before: string
  activation_limit?: number
}

export interface LegalDocumentVersion {
  document_id: string
  version: string
  effective_date: string
  title: string
  path: string
}

export interface LegalAcceptance {
  document_id: string
  version: string
  effective_date: string
  locale: string
  accepted_at: string
}

export interface ClientLocale {
  code: string
  dir: 'ltr' | 'rtl'
  reviewed: boolean
}

export interface FirebaseClientConfig {
  project_id: string
  api_key: string
  auth_domain: string
  app_id: string
  emulator_host: string | null
}

export interface PublicAuthConfig {
  mode: 'off' | 'cookie' | 'firebase'
  available: boolean
  methods: string[]
  firebase?: FirebaseClientConfig
}

export interface PublicClientConfig {
  locales: ClientLocale[]
  default_locale: string
  auth: PublicAuthConfig
  legal: {
    ready: boolean
    required: LegalDocumentVersion[]
  }
  analytics: {
    provider: 'off' | 'ga4'
    measurement_id: string
  }
  // Presence flags for wired account operations. Absence keeps the legacy development
  // behavior; the server always supplies them so production can render unavailable
  // states instead of dead controls. account_deletion is the Stage 2 provider-first
  // request (available with identity) while account_export is the gated privacy export.
  operations?: {
    account_export: boolean
    account_deletion: boolean
    support_intake: boolean
    calls_available?: boolean
    temporary_checkout_only?: boolean
    pre_call_notice?: string
  }
}

export interface ConsentsResponse {
  ready: boolean
  current: LegalDocumentVersion[]
  accepted: LegalAcceptance[]
  up_to_date: boolean
}

export interface CheckoutResponse {
  redirect_url: string
}

export interface ApiErrorBody {
  error: {
    code: string
    message: string
  }
}

// --- Stage 3A: directory, call cards and requests ---

export interface OpeningRange {
  open: string
  close: string
}

export interface OpeningDay {
  day: number
  ranges: OpeningRange[]
}

export interface OpeningHours {
  timezone: string
  days: OpeningDay[]
}

export interface DirectoryAddress {
  line1: string
  line2?: string
  postal_code: string
  city: string
  district?: string
  country_code: string
}

export interface Provenance {
  source_name: string
  source_url: string
  source_license: string
  source_record_id?: string
  last_verified_at: string
}

export interface Doctor {
  id: string
  practice_id: string
  display_name: string
  specialty_codes: string[]
  languages: string[]
  provenance: Provenance
  verification_status: string
  synthetic: boolean
}

export interface Practice {
  id: string
  market_id: string
  name: string
  phone_e164: string
  address: DirectoryAddress
  languages: string[]
  specialty_codes: string[]
  opening_hours: OpeningHours
  provenance: Provenance
  verification_status: string
  synthetic: boolean
  version: number
  created_at: string
  updated_at: string
  doctors?: Doctor[]
  specialty_labels?: string[]
  supported_call_languages?: string[]
}

export interface DirectorySpecialty {
  market_id: string
  code: string
  label: string
  version: string
  active: boolean
}

export interface DirectorySearchInput {
  market_id: string
  query?: string
  specialty_code?: string
  city?: string
  district?: string
  limit?: number
  cursor?: string
}

export interface DirectorySearchResponse {
  market_id: string
  practices: Practice[]
  specialties: DirectorySpecialty[]
  next_cursor: string
}

export interface PublicMarket {
  id: string
  country_code: string
  city: string
  city_slug: string
  timezone: string
  phone_country_code: string
  currency: string
  call_languages: string[]
  available: boolean
  checkout_available?: boolean
}

export interface CallCardTarget {
  mode: 'specific_practice' | 'any_suitable' | ''
  practice_id?: string | null
  specialty_code?: string | null
  max_credit_spend: number
}

export interface CallCardRequester {
  full_name: string
  relationship: string
}

export interface CallCardPatient {
  full_name: string
  date_of_birth?: string | null
}

export interface CallCardTimeWindow {
  start: string
  end: string
}

export interface CallCardPreferences {
  preferred_days?: string[]
  preferred_time_windows?: CallCardTimeWindow[]
  call_language: string
  excluded_practice_ids?: string[]
  exclusions?: string
  notes?: string
}

/** Client-editable fields only; server-owned fields are never sent. */
export interface CallCardFields {
  market_id: string
  locale: string
  target: CallCardTarget
  requester: CallCardRequester
  patient: CallCardPatient
  reason: string
  preferences: CallCardPreferences
}

export interface CallCard extends CallCardFields {
  id: string
  status: 'draft' | 'confirmed'
  revision: number
  authorization_attested: boolean
  consent_snapshot?: LegalAcceptance[]
  confirmed_at?: string | null
  created_at: string
  updated_at: string
}

export interface CallCardRequirements {
  legal: {
    ready: boolean
    required: LegalDocumentVersion[]
  }
  max_credit_spend_cap: number
  locales: string[]
}

export interface CallRequestCandidate {
  id: string
  request_id: string
  practice_id: string
  practice_snapshot: Practice
  status: string
  position?: number
  attempt_count?: number
  created_at: string
}

export interface CallRequestOutcome {
  kind: 'booked' | 'callback_needed' | 'failed' | 'aborted' | string
  fail_reason?: string
  callback_at?: string | null
  abort_source?: string
}

export interface CallAttemptSummary {
  id: string
  candidate_id: string
  practice_id: string
  number: number
  status: string
  outcome?: CallRequestOutcome | null
  connected: boolean
  started_at?: string | null
  finished_at?: string | null
  dial_practice: Practice
}

export interface Appointment {
  id: string
  request_id: string
  candidate_id?: string | null
  practice_id: string
  practice_name?: string
  doctor_name?: string
  starts_at: string
  ends_at: string
  timezone: string
  confirmation_reference?: string
  source_call_id?: string | null
  status: string
  created_at: string
  updated_at: string
}

export interface CallRequest {
  id: string
  card_id: string
  market_id: string
  locale?: string
  target: CallCardTarget
  call_language: string
  excluded_practice_ids?: string[]
  status: string
  outcome?: CallRequestOutcome | null
  next_attempt_at?: string | null
  attempt_count?: number
  blocked_reason?: string
  confirmed_at: string
  completed_at?: string | null
  cancel_requested_at?: string | null
  cancelled_at?: string | null
  cancelled_by?: string
  created_at: string
  updated_at: string
  candidates?: CallRequestCandidate[]
  consents?: LegalAcceptance[]
  calls?: CallAttemptSummary[]
  appointment?: Appointment | null
}

export interface CallTranscriptSegment {
  id: string
  call_id: string
  seq: number
  speaker: 'assistant' | 'practice' | string
  original_text: string
  original_language: string
  translated_text?: string | null
  translated_language?: string | null
  translation_state: 'not_needed' | 'pending' | 'ready' | 'failed' | 'unavailable' | string
  occurred_at: string
}

export interface CallTranscriptCall {
  call_id: string
  candidate_id: string
  status: string
  started_at?: string | null
  finished_at?: string | null
  transcript_incomplete: boolean
}

export interface CallRequestTranscript {
  request_id: string
  call_language: string
  locale: string
  generated_at: string
  calls: CallTranscriptCall[]
  segments: CallTranscriptSegment[]
  next_seq: number
}

export interface CallCardConfirmInput {
  expected_revision: number
  reviewed: boolean
  authorized_to_book: boolean
  accepted_consent: Array<Pick<LegalDocumentVersion, 'document_id' | 'version'>>
}

export interface AssistantSafety {
  emergency: boolean
  medical_advice_requested: boolean
  blocked: boolean
  reason_code?: string
}

export interface AssistantDraftResponse {
  draft: CallCardFields
  follow_up_questions: string[]
  safety: AssistantSafety
}

// --- Stage 3B: call-pack purchases and expiring credits ---

export interface CreditPack {
  offer_id: string
  credits: number
  price_minor: number
  currency: string
  validity_months: number
  tax_treatment: string
  version: string
}

export interface CreditsPacksResponse {
  packs: CreditPack[]
  checkout_available: boolean
  tax_display?: string
  pre_call_notice?: string
}

export interface CreditsCheckoutInput {
  offer_id: string
  market_id: string
  idempotency_key: string
}

export interface CreditsCheckoutResponse {
  redirect_url: string
  purchase_id: string
}

export interface CreditsPromoRedeemInput {
  code: string
}

export interface CreditsPromoRedeemResponse {
  credits_granted: number
  expires_at: string
}

export interface CreditLot {
  id: string
  purchase_id?: string
  source: string
  offer_id?: string
  offer_version?: string
  market_id: string
  market_timezone: string
  credits_granted: number
  available: number
  reserved: number
  held: number
  expires_at: string
  state: string
  created_at: string
}

export interface CreditBalance {
  available: number
  reserved: number
  held: number
  withdrawals_available?: boolean
  lots: CreditLot[]
}

export interface CreditWithdrawalRequest {
  id: string
  receipt_reference: string
  purchase_id: string
  status: string
  provider_refund_status?: string
  source: string
  currency: string
  policy_version: string
  terms_version: string
  calculation_version: string
  granted_credits: number
  unused_credits: number
  consumed_credits: number
  expired_credits: number
  captured_gross_minor: number
  prior_refunded_minor: number
  refund_amount_minor: number
  requested_at: string
  approved_at?: string
  closed_at?: string
}

export interface CreditLedgerEntry {
  id: string
  lot_id: string
  purchase_id?: string
  reservation_id?: string
  request_id?: string
  call_id?: string
  kind: string
  credits: number
  created_at: string
}

export interface CreditLedgerResponse {
  entries: CreditLedgerEntry[]
  next_cursor: string
}

export interface CreditPurchase {
  id: string
  status: string
  offer_id: string
  offer_version: string
  market_id: string
  market_timezone: string
  credits: number
  validity_months: number
  price_minor: number
  currency: string
  tax_treatment: string
  amount_subtotal_minor?: number
  amount_tax_minor?: number
  amount_total_minor?: number
  refunded_amount_minor: number
  receipt_url?: string
  invoice_url?: string
  dispute_status?: string
  paid_at?: string
  created_at: string
  updated_at: string
}

export type NotificationKind =
  | 'call_outcome'
  | 'credit_expiring'
  | 'credit_expired'
  | 'withdrawal_received'
  | 'withdrawal_status'
  | 'withdrawal_refunded'
  | 'withdrawal_rejected'
  | 'withdrawal_closed_no_refund'

export interface NotificationItem {
  id: string
  kind: NotificationKind
  outcome?: 'booked' | 'callback_needed' | 'failed' | 'aborted'
  subject_type: 'call_request' | 'credit_lot' | 'withdrawal_request'
  subject_id: string
  credit_expires_at?: string
  created_at: string
  read_at?: string
}

export interface NotificationPage {
  notifications: NotificationItem[]
  next_cursor?: string
}

export interface NotificationPreferences {
  locale: string
  call_outcomes_email: boolean
  call_outcomes_in_app: boolean
  credit_expiry_email: boolean
  credit_expiry_in_app: boolean
  email_available: boolean
  reviewed_locales?: string[]
  categories?: NotificationCategoryPreference[]
  updated_at?: string
}

export interface NotificationCategoryPreference {
  kind: NotificationKind
  classification: 'optional_service' | 'required_confirmation'
  email: boolean
  in_app: boolean
}

export interface NotificationPreferenceUpdate {
  locale: string
  call_outcomes_email: boolean
  call_outcomes_in_app: boolean
  credit_expiry_email: boolean
  credit_expiry_in_app: boolean
  categories?: NotificationCategoryPreference[]
}

export interface SupportGrant {
  id: string
  subject_type: 'call_request' | 'purchase' | 'credit_lot' | 'support_request'
  subject_id: string
  scope: 'metadata' | 'transcript' | 'credits' | 'message'
  ticket_ref: string
  reason: string
  created_at: string
  expires_at: string
  revoked_at?: string
  revoked_by?: string
}

export interface SupportMe {
  role: 'support_agent' | 'privacy_admin'
  grants: SupportGrant[]
}

export interface SupportAttempt {
  id: string
  status: string
  outcome?: string
  abort_source?: string
  started_at?: string
  finished_at?: string
}

export interface SupportCallRequest {
  id: string
  status: string
  outcome?: string
  abort_source?: string
  confirmed_at?: string
  completed_at?: string
  cancel_requested_at?: string
  cancelled_at?: string
  attempts: SupportAttempt[]
  credits_reserved: number
  credits_consumed: number
  transcript_segments: number
  transcript_translation_states?: Record<string, number>
}

export interface SupportLot {
  id: string
  source: string
  offer_id: string
  market_id: string
  credits_granted: number
  available: number
  reserved: number
  state: string
  expires_at: string
  created_at: string
}

export interface SupportPurchase {
  id: string
  status: string
  offer_id: string
  offer_version: string
  market_id: string
  credits: number
  validity_months: number
  price_minor: number
  currency: string
  tax_treatment: string
  refunded_amount_minor: number
  receipt_reference?: string
  dispute_status?: string
  paid_at?: string
  created_at: string
  updated_at: string
  lots: SupportLot[]
  reservation_count: number
  ledger: {
    count: number
    granted: number
    reserved: number
    consumed: number
    released: number
    expired: number
    refunded: number
    adjusted: number
  }
}

export interface SupportSegment {
  id: string
  request_id: string
  call_id: string
  seq: number
  speaker: string
  original_text: string
  original_language: string
  translated_text?: string
  translated_language?: string
  translation_state: string
  occurred_at: string
  created_at: string
}

export type SupportRequestCategory = 'account' | 'call' | 'credits' | 'technical' | 'privacy' | 'other'
export type SupportRequestStatus = 'received' | 'under_review' | 'resolved' | 'closed'

export interface SupportRequestRecord {
  id: string
  receipt_reference: string
  category: SupportRequestCategory
  status: SupportRequestStatus
  source: string
  message?: string
  has_message: boolean
  created_at: string
  updated_at: string
  closed_at?: string
  last_reason_code?: string
}

export interface SupportRequestMetadata {
  id: string
  receipt_reference: string
  category: SupportRequestCategory
  status: SupportRequestStatus
  source: string
  has_message: boolean
  created_at: string
  updated_at: string
  closed_at?: string
  last_reason_code?: string
}

export interface SupportNotice {
  version: string
  status: 'provisional' | 'approved'
  text: string
}

export interface SupportRequestMessage {
  id: string
  message: string
  has_message: boolean
}

export interface SupportAuditEvent {
  id: string
  occurred_at: string
  actor_kind: string
  actor_role: string
  action: string
  subject_type?: string
  subject_id?: string
  grant_id?: string
  request_id?: string
  outcome: string
  reason_code: string
}
