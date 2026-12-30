import { ApiError, api } from '../api'
import { trackConsentEvent } from '../analytics'
import type { LegalDocumentVersion, User } from '../types'
import { firebaseErrorMessage } from './firebase'
import type { AuthMethod } from './AuthProvider'

interface ExchangeOptions {
  getToken: () => Promise<string>
  acceptedLegal: Array<Pick<LegalDocumentVersion, 'document_id' | 'version'>>
  method: AuthMethod
  locale: string
  setUser: (user: User | null) => void
}

export interface ExchangeOutcome {
  user: User
  created: boolean
  recovered: boolean
}

// exchangeWithRecovery treats every ID token as single-use. A replay response is first
// reconciled through /auth/me (the cookie may already be set); otherwise it fetches a
// fresh token and retries exactly once. signup_completed fires only for created:true.
export async function exchangeWithRecovery({
  getToken,
  acceptedLegal,
  method,
  locale,
  setUser,
}: ExchangeOptions): Promise<ExchangeOutcome> {
  let result
  try {
    result = await api.firebaseExchange(await getToken(), acceptedLegal)
  } catch (error) {
    if (!(error instanceof ApiError) || error.code !== 'identity_token_reused') {
      throw error
    }
    try {
      const user = await api.me()
      setUser(user)
      return { user, created: false, recovered: true }
    } catch {
      result = await api.firebaseExchange(await getToken(), acceptedLegal)
    }
  }
  setUser(result.user)
  if (result.created) {
    trackConsentEvent('signup_completed', { locale, method })
  }
  return { user: result.user, created: result.created, recovered: false }
}

type Translate = (key: string) => string

export function flowErrorMessage(
  error: unknown,
  t: Translate,
  method?: 'password' | 'google' | 'apple' | 'phone',
): string {
  if (error instanceof ApiError) {
    switch (error.code) {
      case 'consent_required':
        return t('auth_consent_required')
      case 'account_conflict':
        return t('auth_account_conflict')
      case 'identity_mismatch':
        return t('auth_identity_mismatch')
      case 'reauth_required':
        return t('auth_reauth_required')
      case 'account_suspended':
        return t('auth_account_suspended')
      case 'identity_token_reused':
        return t('auth_token_reused')
      case 'legal_unavailable':
        return t('legal_blocked_body')
      case 'identity_provider_unavailable':
      case 'identity_token_invalid':
      case 'identity_incomplete':
      case 'unauthorized':
        return t('auth_generic_error')
      default:
        return t('auth_generic_error')
    }
  }
  return firebaseErrorMessage(error, method)
}

export function isConsentRequired(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'consent_required'
}
