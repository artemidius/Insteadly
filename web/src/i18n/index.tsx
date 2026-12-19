import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'

import type { ClientLocale } from '../types'

export interface Catalog {
  dir: 'ltr' | 'rtl'
  messages: Record<string, string>
}

export const reviewedCatalogs: Record<string, Catalog> = {
  en: {
    dir: 'ltr',
    messages: {
      app_loading: 'Loading Insteadly…',
      disabled_title: 'Sign-in is not available',
      disabled_body: 'User accounts are not configured for this deployment.',
      not_found_title: 'Page not found',
      not_found_body: 'This app path does not exist.',
      not_found_link: 'Back to Insteadly',
      account_link: 'Account',
      sign_out: 'Sign out',
      sign_in_title: 'Sign in',
      sign_in_body: 'Sign in to place and track appointment orders.',
      sign_up_title: 'Create an account',
      sign_up_body: 'Use email and password, Google or Apple when configured.',
      email_label: 'Email',
      password_label: 'Password',
      sign_in_button: 'Sign in',
      sign_up_button: 'Create account',
      signing_in: 'Signing in…',
      creating_account: 'Creating account…',
      need_account: 'Need an account?',
      have_account: 'Already have an account?',
      create_one: 'Create one',
      sign_in_link: 'Sign in',
      or_continue: 'or continue with',
      continue_google: 'Continue with Google',
      continue_apple: 'Continue with Apple',
      legal_blocked_title: 'Sign-in is unavailable',
      legal_blocked_body: 'Reviewed legal terms are not available yet, so accounts cannot be created or used.',
      auth_unavailable_title: 'Sign-in is not available',
      auth_unavailable_body: 'Firebase authentication is not fully configured for this deployment.',
      auth_generic_error: 'Sign-in could not be completed. Try again.',
      auth_invalid_credentials: 'The email or password is not valid.',
      auth_email_in_use: 'An account with this email already exists.',
      auth_popup_closed: 'The sign-in popup was closed before it completed.',
      auth_operation_not_allowed: 'This sign-in method is not enabled.',
      auth_too_many_requests: 'Too many attempts. Try again later.',
      auth_quota: 'Phone verification is temporarily unavailable.',
      auth_invalid_phone: 'Use a phone number in international E.164 format, starting with +.',
      auth_captcha_failed: 'The verification check failed. Try again.',
      auth_reauth_required: 'Confirm your identity again to continue.',
      auth_identity_mismatch: 'That sign-in does not match the signed-in account.',
      auth_consent_required: 'Accept the current legal documents to continue.',
      auth_account_conflict: 'An account with this email already exists.',
      auth_token_reused: 'The sign-in could not be completed. Try again.',
      auth_network: 'The service could not be reached. Try again.',
      signup_legal_required: 'Required legal documents',
      signup_legal_item: 'I accept {title}, version {version}, effective {date}.',
      signup_legal_need_all: 'Accept every required document to continue.',
      signup_legal_link: 'Read {title}',
      consent_title: 'Accept the current legal documents',
      consent_body: 'The service requires the current versions before continuing.',
      consent_version: 'Version {version}',
      consent_effective: 'Effective {date}',
      consent_accept_all: 'Accept all required documents',
      consent_continue: 'Continue',
      consent_document: 'Required document',
      consent_unavailable: 'These legal documents are not available. Return to sign-in.',
      consent_no_pending: 'There is no pending sign-in. Return to sign-in to continue.',
      consent_retry: 'Try again',
      consent_return_sign_in: 'Return to sign-in',
      consent_need_all: 'Accept every required document to continue.',
      sign_up_success: 'Account ready.',
      account_title: 'Account',
      account_email: 'Email',
      account_email_verified: 'Verified',
      account_email_unverified: 'Not verified',
      account_phone: 'Phone',
      account_phone_verified: 'Verified',
      account_phone_unverified: 'Not verified',
      account_phone_none: 'No verified phone',
      account_legal_title: 'Legal acceptance',
      account_legal_current: 'Current required versions',
      account_legal_accepted: 'Accepted versions',
      account_legal_up_to_date: 'Current legal versions are accepted.',
      account_legal_stale: 'Current legal versions still need acceptance.',
      account_legal_accept: 'Accept current versions',
      account_legal_none: 'No legal acceptance record is loaded.',
      account_legal_unavailable: 'Current legal documents are not available right now.',
      account_locale: 'Language',
      account_logout: 'Sign out',
      account_delete_title: 'Delete account',
      account_delete_body: 'This removes sign-in immediately. Remaining data deletion follows the later retention process; orders, calls and transcripts are not erased by this action yet.',
      account_delete_confirm: 'I understand sign-in will be removed immediately.',
      account_delete_button: 'Delete my account',
      account_deleted_title: 'Sign-in has been removed',
      account_deleted_body: 'The account cannot sign in again. Remaining data deletion follows the later retention process.',
      account_reauth_title: 'Confirm your identity',
      account_reauth_body: 'Confirm this account before continuing.',
      account_reauth_email: 'Signed in as {email}',
      account_reauth_button: 'Confirm identity',
      account_phone_title: 'Phone verification',
      account_phone_body: 'Link a phone number to verify it. The number is verified by the identity provider and read by the server from the verified token.',
      account_phone_label: 'Phone number',
      account_phone_send: 'Send verification code',
      account_phone_code_label: 'Verification code',
      account_phone_verify: 'Verify phone',
      account_phone_success: 'Phone verified.',
      account_phone_not_confirmed: 'The phone number was not confirmed by the server. Try again.',
      account_phone_unavailable: 'Phone verification is not available.',
      account_phone_recaptcha: 'Verification check',
      account_phone_code_sent: 'A verification code was sent.',
      account_phone_need_reauth: 'Confirm this account before phone verification.',
      account_reauth_password: 'Confirm with email and password',
      account_reauth_provider: 'Confirm with Google',
      account_reauth_apple: 'Confirm with Apple',
      account_delete_reauth: 'Confirm your identity before deleting the account.',
      account_loading: 'Loading account…',
      account_not_firebase: 'The account area is only available for Firebase sessions.',
      locale_english: 'English',
      signed_out: 'You have been signed out.',
      nav_search: 'Search practices',
      nav_call_cards: 'Call cards',
      nav_requests: 'Requests',
      back_to_app: 'Back to Insteadly',
      loading: 'Loading…',
      try_again: 'Try again',
      phone_gate_title: 'Phone verification required',
      phone_gate_body: 'Verify your phone in your account before using call cards.',
      phone_gate_link: 'Go to account',
      firebase_required_title: 'Sign-in required',
      firebase_required_body: 'Call cards require a signed-in Firebase account.',
      not_for_emergencies: 'This service is not for emergencies. If you need urgent help, contact local emergency services.',
      legal_unavailable_title: 'Call consent is not available',
      legal_unavailable_body: 'Call consent documents are not available yet, so confirmation is disabled. The form remains available.',
      assistant_unavailable: 'The assistant is not available. You can continue with the form.',
      assistant_rate_limited: 'Too many assistant requests. Try again later.',
      assistant_invalid: 'The assistant response could not be used. The form is unchanged.',
      search_title: 'Find a practice',
      search_body: 'Search the reviewed directory. Availability is confirmed by calling the practice.',
      search_market: 'Market',
      search_market_unavailable: 'This market is not available for directory search.',
      search_query: 'Search by practice, doctor, city or specialty',
      search_specialty: 'Specialty',
      search_any_specialty: 'Any specialty',
      search_city: 'City',
      search_district: 'District',
      search_submit: 'Search',
      search_searching: 'Searching…',
      search_empty: 'No reviewed practices matched.',
      search_error: 'Search could not be completed.',
      search_synthetic_banner: 'Synthetic test data — not a real practice',
      search_availability: 'Availability is confirmed by calling; there is no real-time availability or booking guarantee.',
      search_use_practice: 'Use this practice',
      search_any: 'Any suitable practice',
      search_doctors: 'Doctors',
      search_specialties: 'Specialties',
      search_languages: 'Call languages',
      search_hours: 'Stated opening hours',
      search_source: 'Source',
      search_last_verified: 'Last verified',
      search_phone: 'Phone',
      search_address: 'Address',
      search_results: 'Results',
      search_market_required: 'Select a market to search.',
      search_practice_unavailable: 'That practice is not available.',
      search_load_more: 'Load more',
      card_new_title: 'New call card',
      card_edit_title: 'Edit call card',
      card_body: 'Tell us who the call is for and how to handle it. Nothing is submitted until you review and confirm.',
      card_market: 'Market',
      card_locale: 'UI language',
      card_target_mode: 'Call target',
      card_target_specific: 'A specific practice',
      card_target_any: 'Any suitable practice',
      card_practice: 'Selected practice',
      card_practice_none: 'No practice selected. Choose one from search.',
      card_specialty: 'Specialty',
      card_no_specialty: 'Any specialty',
      card_max_spend: 'Maximum call credits',
      card_requester_name: 'Requester full name',
      card_relationship: 'Relationship to patient',
      card_rel_self: 'Self',
      card_rel_parent_guardian: 'Parent or guardian',
      card_rel_caregiver: 'Caregiver',
      card_rel_other_authorized: 'Other authorized person',
      card_patient_name: 'Patient full name',
      card_patient_dob: 'Date of birth (optional)',
      card_reason: 'Reason for the call',
      card_call_language: 'Call language',
      card_preferred_time_windows: 'Preferred time windows',
      card_preferred_days: 'Preferred days',
      card_day_mon: 'Mon',
      card_day_tue: 'Tue',
      card_day_wed: 'Wed',
      card_day_thu: 'Thu',
      card_day_fri: 'Fri',
      card_day_sat: 'Sat',
      card_day_sun: 'Sun',
      card_time_window_start: 'Earliest time',
      card_time_window_end: 'Latest time',
      card_add_window: 'Add preferred time window',
      card_remove_window: 'Remove',
      card_excluded_ids: 'Excluded practice IDs (optional, comma separated)',
      card_exclusions: 'Additional exclusions',
      card_notes: 'Notes',
      card_save: 'Save draft',
      card_saving: 'Saving…',
      card_saved: 'Draft saved.',
      card_save_error: 'The draft could not be saved.',
      card_changed: 'This card changed. Reload the latest revision.',
      card_confirmed: 'This call card is confirmed and cannot be edited.',
      card_required: 'This field is required.',
      card_validation_error: 'Check the highlighted fields.',
      assistant_title: 'Assistant suggestions',
      assistant_body: 'The assistant only suggests form values. You choose what to apply and nothing is saved automatically.',
      assistant_message: 'Describe what you want in your own words',
      assistant_button: 'Get suggestions',
      assistant_loading: 'Thinking…',
      assistant_apply: 'Apply',
      assistant_followups: 'Follow-up questions',
      assistant_no_suggestions: 'No suggestions to apply.',
      assistant_blocked: 'The assistant blocked this request. It does not provide emergency or medical advice.',
      assistant_apply_reason: 'Reason',
      assistant_apply_call_language: 'Call language',
      assistant_apply_requester_name: 'Requester name',
      assistant_apply_patient_name: 'Patient name',
      assistant_apply_notes: 'Notes',
      assistant_apply_specialty: 'Specialty',
      assistant_apply_days: 'Preferred days',
      assistant_apply_windows: 'Preferred times',
      cards_title: 'Call cards',
      cards_body: 'Draft and confirmed call cards.',
      cards_new: 'New call card',
      cards_empty: 'No call cards yet.',
      cards_load_error: 'Call cards could not be loaded.',
      cards_status_draft: 'Draft',
      cards_status_confirmed: 'Confirmed',
      cards_revision: 'Revision {revision}',
      cards_target_specific: 'Specific practice',
      cards_target_any: 'Any suitable practice',
      cards_legal_unavailable: 'Call consent documents are not available yet, so confirmation is disabled.',
      cards_legal_ready: 'Call consent documents are ready to review.',
      card_review_title: 'Review and confirm',
      card_review_body: 'Confirming creates a request only. No call, credit, schedule or appointment is created.',
      card_review_checkbox: 'I reviewed this call card revision.',
      card_authorize_checkbox: 'I am authorized to request this call.',
      card_consent_checkbox: 'I accept {title}, version {version}.',
      card_consent_link: 'Read {title}',
      card_confirm_button: 'Review and confirm',
      card_confirming: 'Confirming…',
      card_confirm_error: 'The call card could not be confirmed.',
      card_consent_required: 'Review the card and accept every consent item.',
      card_back_to_list: 'Back to call cards',
      card_confirmed_title: 'Call card confirmed',
      card_confirmed_body: 'The card is immutable. Open the request to see the confirmed policy and any candidate snapshot.',
      card_edit_draft: 'Edit draft',
      card_request_link: 'View request',
      card_retry: 'Reload',
      requests_title: 'Call requests',
      requests_body: 'Track call requests and their safe status. Availability is confirmed by calling; no transcript is shown here.',
      requests_empty: 'No call requests yet.',
      requests_load_error: 'Call requests could not be loaded.',
      request_title: 'Call request',
      request_status: 'Status',
      request_confirmed_at: 'Confirmed',
      request_market: 'Market',
      request_target: 'Target',
      request_call_language: 'Call language',
      request_exclusions: 'Excluded practices',
      request_candidates: 'Practice snapshot',
      request_no_candidates: 'No concrete candidate is frozen in this stage; later stages resolve them.',
      request_policy: 'Stored policy',
      request_back: 'Back to requests',
      request_max_spend: 'Maximum call credits',
      request_status_confirmed: 'Confirmed',
      request_status_needs_credits: 'Needs credits',
      request_status_scheduled: 'Scheduled',
      request_status_calling: 'Calling',
      request_status_completed: 'Completed',
      request_status_cancelled: 'Cancelled',
      request_next_attempt: 'Next call time',
      request_attempt_count: 'Call attempts',
      request_blocked_reason: 'Scheduling note',
      request_credits_link: 'Buy call credits',
      request_credits_action: 'Open call credits',
      request_cancel_requested: 'Cancellation requested',
      request_cancelled_at: 'Cancelled',
      request_cancelled_by: 'Cancelled by',
      request_outcome_title: 'Outcome',
      outcome_booked: 'Appointment booked',
      outcome_callback_needed: 'Callback needed',
      outcome_failed: 'Call failed',
      outcome_aborted: 'Call aborted',
      request_fail_reason: 'Reason',
      request_callback_title: 'Callback requested',
      request_callback_body: 'The practice asked for a callback. No automatic callback is placed and no additional credit is reserved.',
      request_callback_at: 'Callback time',
      request_aborted_title: 'Call ended',
      request_abort_source: 'Ended by',
      abort_consumer: 'You',
      abort_practice: 'The practice',
      abort_agent: 'The assistant',
      abort_system: 'System',
      abort_operator: 'Operator',
      abort_runner_shutdown: 'Shutdown',
      abort_kill_switch: 'Kill switch',
      abort_unknown: 'Unknown',
      request_cancel_heading: 'Request cancellation',
      request_cancel_button: 'Cancel call request',
      request_cancel_title: 'Cancel this call request?',
      request_cancel_free: 'Before dialing: no call is made and no credit is used.',
      request_cancel_connected: 'If the call is already connected, cancelling consumes the call credit because it was a connected call.',
      request_cancel_completed: 'A completed request cannot be cancelled.',
      request_cancel_confirm: 'Yes, cancel request',
      request_cancel_keep: 'Keep request',
      request_cancelling: 'Cancelling…',
      request_cancel_requested_note: 'Cancellation requested. The call is ending and the final status will appear here.',
      request_cancel_error: 'The call request could not be cancelled.',
      request_cancel_completed_error: 'This request was already completed and cannot be cancelled.',
      request_calls_title: 'Call history',
      request_calls_empty: 'No call attempt yet.',
      request_attempt: 'Attempt',
      request_connected: 'Connected',
      request_not_connected: 'Not connected',
      request_attempt_status_preparing: 'Preparing',
      request_attempt_status_scheduled: 'Scheduled',
      request_attempt_status_dialing: 'Dialing',
      request_attempt_status_ringing: 'Ringing',
      request_attempt_status_in_call: 'In call',
      request_attempt_status_finished: 'Finished',
      request_attempt_status_cancelled: 'Cancelled',
      transcript_title: 'Live transcript',
      transcript_only_final:
        'Only final assistant utterances confirmed by playback and final practice speech recognition results appear here. No audio is recorded.',
      transcript_loading: 'Loading transcript…',
      transcript_empty: 'No transcript has been captured yet.',
      transcript_unavailable: 'The transcript is not available for this request.',
      transcript_not_consented:
        'Transcript access requires recorded call and transcript consent.',
      transcript_error: 'The transcript could not be loaded.',
      transcript_stream_live: 'Transcript live',
      transcript_stream_connecting: 'Connecting to the transcript stream…',
      transcript_stream_error: 'Transcript stream interrupted. Reconnecting…',
      transcript_stream_overrun:
        'Live updates were interrupted. Reconnecting to refresh the transcript…',
      transcript_stream_ended: 'Transcript stream ended.',
      transcript_incomplete:
        'The transcript may be incomplete because some utterances could not be captured.',
      transcript_original: 'Original',
      transcript_translation: 'Machine translation',
      transcript_speaker_assistant: 'Assistant',
      transcript_speaker_practice: 'Practice',
      transcript_state_not_needed: 'No translation needed (same language).',
      transcript_state_pending: 'Translation pending…',
      transcript_state_failed: 'Machine translation failed; the original is shown.',
      transcript_state_unavailable:
        'Machine translation is unavailable; the original is shown.',
      transcript_original_label: 'Original text',
      transcript_translation_label: 'Translated text',
      transcript_call_incomplete: 'Some utterances in this call were not captured.',
      transcript_open_live: 'Open transcript',
      request_appointment_title: 'Appointment',
      request_appointment_practice: 'Practice',
      request_appointment_doctor: 'Doctor',
      request_appointment_start: 'Start',
      request_appointment_end: 'End',
      request_appointment_timezone: 'Timezone',
      request_appointment_confirmation: 'Confirmation reference',
      request_appointment_no_reference: 'No reference supplied',
      request_appointment_source_call: 'Source call',
      request_appointment_source_request: 'Source request',
      request_appointment_status: 'Status',
      request_candidate_status: 'Candidate status',
      request_candidate_position: 'Order',
      request_stream_connecting: 'Connecting to status updates…',
      request_stream_live: 'Status updates connected',
      request_stream_error: 'Status updates disconnected; reconnecting…',
      request_candidates_availability: 'Availability is confirmed by calling. This list is not a real-time availability claim.',
      request_phone_gate_cancel: 'Verify your phone before cancelling a call request.',
      nav_credits: 'Call credits',
      credits_title: 'Call credits',
      credits_body: 'Buy a call pack, review your balance and see when credits expire.',
      credits_test_mode_banner: 'Test mode: payments use Stripe test mode. No real charges are made.',
      credits_market: 'Market',
      credits_market_none: 'No market is available for purchase yet.',
      credits_market_unavailable: 'Purchases are not available for this market.',
      credits_disabled: 'Call-pack checkout is not enabled in this deployment.',
      credits_load_error: 'Credits could not be loaded.',
      credits_packs_title: 'Call packs',
      credits_pack_credits: 'Call credits',
      credits_pack_price: 'Price',
      credits_pack_validity: 'Validity',
      credits_pack_tax: 'Tax',
      credits_pack_version: 'Version',
      credits_pack_buy: 'Buy',
      credits_buying: 'Starting checkout…',
      credits_checkout_error: 'Checkout could not be started.',
      credits_idempotency_error: 'This checkout attempt conflicts with an earlier one. Reload and try again.',
      credits_phone_required: 'Verify your phone in your account before buying call credits.',
      credits_processing_title: 'Payment processing',
      credits_processing_body: 'We are waiting for Stripe to confirm the payment. This page checks the purchase status.',
      credits_success_title: 'Purchase confirmed',
      credits_success_body: 'Your pack has been applied. The balance below is the source of truth.',
      credits_cancel_title: 'Checkout cancelled',
      credits_cancel_body: 'No payment was taken. You can start checkout again.',
      credits_loading: 'Loading credits…',
      credits_balance_title: 'Balance',
      credits_available: 'Available',
      credits_reserved: 'Reserved',
      credits_lots_title: 'Credit lots',
      credits_lots_empty: 'No credit lots yet.',
      credits_lot_expiry: 'Expires',
      credits_lot_granted: 'Granted',
      credits_lot_available: 'Available',
      credits_lot_reserved: 'Reserved',
      credits_lot_state: 'State',
      credits_lot_source: 'Source',
      credits_ledger_title: 'Credit ledger',
      credits_ledger_empty: 'No ledger entries yet.',
      credits_ledger_kind: 'Type',
      credits_ledger_credits: 'Credits',
      credits_ledger_lot: 'Lot',
      credits_ledger_reference: 'Reference',
      credits_ledger_time: 'Time',
      credits_ledger_load_more: 'Load more',
      credits_purchases_title: 'Purchases',
      credits_purchases_empty: 'No purchases yet.',
      credits_purchase_status: 'Status',
      credits_purchase_pack: 'Pack',
      credits_purchase_amount: 'Amount',
      credits_purchase_tax: 'Tax',
      credits_purchase_refunded: 'Refunded',
      credits_purchase_receipt: 'Receipt',
      credits_purchase_receipt_link: 'View receipt',
      credits_purchase_date: 'Created',
      credits_purchase_updated: 'Updated',
      credits_terms_note: 'Credit and refund terms are provisional. Final consumer and legal terms are still under review.',
      credits_pricing_link: 'Read the public pricing page',
      credits_refund_state_body: 'This purchase is in a refund or chargeback state. The balance and purchase history below show the recorded result.',
      credits_status_checkout_pending: 'Checkout pending',
      credits_status_paid: 'Paid',
      credits_status_payment_failed: 'Payment failed',
      credits_status_expired: 'Expired',
      credits_status_partially_refunded: 'Partially refunded',
      credits_status_refunded: 'Refunded',
      credits_status_chargeback_open: 'Chargeback open',
      credits_status_chargeback_won: 'Chargeback won',
      credits_status_chargeback_lost: 'Chargeback lost',
      credits_status_needs_review: 'Needs review',
      credits_lot_state_active: 'Active',
      credits_lot_state_expired: 'Expired',
      credits_lot_state_refunded: 'Refunded',
      credits_lot_state_voided: 'Voided',
      credits_source_purchase: 'Purchase',
      credits_source_admin_grant: 'Operator grant',
      credits_ledger_grant: 'Grant',
      credits_ledger_reserve: 'Reserve',
      credits_ledger_consume: 'Consume',
      credits_ledger_release: 'Release',
      credits_ledger_expire: 'Expire',
      credits_ledger_refund: 'Refund',
      credits_ledger_adjustment: 'Adjustment',
      credits_tax_inclusive: 'Included',
      credits_tax_exclusive: 'Added at checkout',
      credits_tax_pending: 'Pending review',
      credits_validity_month: '{months} month',
      credits_validity_months: '{months} months',
      credits_not_available: 'Not available',
      credits_buy_disabled: 'Checkout is not available for this pack.',
      credits_purchase_not_found: 'Purchase not found.',
      credits_retry: 'Retry',
      credits_cancel_reload: 'Return to credits',
      card_read_only: 'Read-only view',
    },
  },
}

const LOCALE_KEY = 'insteadly.locale.v1'

function interpolate(message: string, params?: Record<string, string | number>): string {
  if (!params) return message
  return message.replace(/\{([a-z_]+)\}/g, (match, key: string) =>
    Object.prototype.hasOwnProperty.call(params, key) ? String(params[key]) : match,
  )
}

export function reviewedServerLocales(serverLocales: ClientLocale[], catalogs = reviewedCatalogs): ClientLocale[] {
  return serverLocales.filter((locale) => locale.reviewed && Object.prototype.hasOwnProperty.call(catalogs, locale.code))
}

export function preferredLocale(serverLocales: ClientLocale[], catalogs = reviewedCatalogs, stored?: string | null): string {
  const available = reviewedServerLocales(serverLocales, catalogs).map((locale) => locale.code)
  if (available.length === 0) return 'en'
  if (stored && available.includes(stored)) return stored
  try {
    const existing = window.localStorage.getItem(LOCALE_KEY)
    if (existing && available.includes(existing)) return existing
  } catch {
    // A blocked storage API degrades to the server default without inventing a locale.
  }
  return available[0]
}

interface I18nValue {
  locale: string
  dir: 'ltr' | 'rtl'
  locales: ClientLocale[]
  setLocale: (code: string) => void
  t: (key: string, params?: Record<string, string | number>) => string
  formatDate: (value: string) => string
  formatDateTime: (value: string) => string
}

const I18nContext = createContext<I18nValue | null>(null)

export function I18nProvider({
  serverLocales,
  children,
  catalogs = reviewedCatalogs,
}: {
  serverLocales: ClientLocale[]
  children: ReactNode
  catalogs?: Record<string, Catalog>
}) {
  const locales = useMemo(() => reviewedServerLocales(serverLocales, catalogs), [serverLocales, catalogs])
  const [locale, setLocaleState] = useState(() => preferredLocale(serverLocales, catalogs))

  useEffect(() => {
    if (!locales.some((item) => item.code === locale)) {
      setLocaleState(preferredLocale(serverLocales, catalogs))
    }
  }, [locale, locales, serverLocales, catalogs])

  const dir = catalogs[locale]?.dir ?? 'ltr'
  useEffect(() => {
    document.documentElement.lang = locale
    document.documentElement.dir = dir
  }, [locale, dir])

  const setLocale = useCallback(
    (code: string) => {
      if (!locales.some((item) => item.code === code)) return
      setLocaleState(code)
      try {
        window.localStorage.setItem(LOCALE_KEY, code)
      } catch {
        // The preference is optional; document direction still follows the in-memory choice.
      }
    },
    [locales],
  )

  const t = useCallback(
    (key: string, params?: Record<string, string | number>) => {
      const messages = catalogs[locale]?.messages ?? catalogs.en?.messages ?? {}
      return interpolate(messages[key] ?? catalogs.en?.messages[key] ?? key, params)
    },
    [catalogs, locale],
  )

  const formatDate = useCallback(
    (value: string) => {
      const date = new Date(`${value}T00:00:00Z`)
      if (Number.isNaN(date.getTime())) return value
      try {
        return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeZone: 'UTC' }).format(date)
      } catch {
        return value
      }
    },
    [locale],
  )

  const formatDateTime = useCallback(
    (value: string) => {
      const date = new Date(value)
      if (Number.isNaN(date.getTime())) return value
      try {
        return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(date)
      } catch {
        return value
      }
    },
    [locale],
  )

  const value = useMemo(
    () => ({ locale, dir, locales, setLocale, t, formatDate, formatDateTime }),
    [locale, dir, locales, setLocale, t, formatDate, formatDateTime],
  )
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18nValue {
  const context = useContext(I18nContext)
  if (context === null) {
    throw new Error('useI18n must be used inside <I18nProvider>')
  }
  return context
}
