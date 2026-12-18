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
