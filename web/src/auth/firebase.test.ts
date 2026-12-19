import { describe, expect, it } from 'vitest'

import { firebaseErrorMessage, phoneSendFailure, phoneSendFailureMessage } from './firebase'

describe('firebaseErrorMessage', () => {
  it('maps phone quota and reCAPTCHA failures to reviewed safe messages', () => {
    expect(firebaseErrorMessage({ code: 'auth/quota-exceeded' })).toBe('Phone verification is temporarily unavailable.')
    expect(firebaseErrorMessage({ code: 'auth/captcha-check-failed' })).toBe('The verification check failed. Try again.')
  })

  it('does not expose raw error details or tokens', () => {
    expect(firebaseErrorMessage(new Error('raw token e2e.secret'))).toBe('Sign-in could not be completed. Try again.')
  })

  it('maps provider configuration, popup and domain errors to reviewed messages', () => {
    expect(firebaseErrorMessage({ code: 'auth/popup-blocked' })).toBe(
      'The sign-in popup was blocked. Allow popups for this site and try again.',
    )
    expect(firebaseErrorMessage({ code: 'auth/unauthorized-domain' })).toBe(
      'This site is not authorized for sign-in. Contact support.',
    )
    expect(firebaseErrorMessage({ code: 'auth/account-exists-with-different-credential' })).toBe(
      'An account with this email already exists using a different sign-in method.',
    )
  })

  it('surfaces Apple configuration failures as method-specific instead of network errors', () => {
    expect(firebaseErrorMessage({ code: 'auth/operation-not-allowed' }, 'apple')).toBe(
      'Apple sign-in is not configured for this deployment. Use email or Google instead.',
    )
    expect(firebaseErrorMessage({ code: 'auth/operation-not-allowed' }, 'google')).toBe(
      'This sign-in method is not enabled.',
    )
  })

  it('classifies phone billing and availability failures for the isolated test panel', () => {
    expect(phoneSendFailure({ code: 'auth/billing-not-enabled' })).toBe('billing')
    expect(phoneSendFailure({ code: 'auth/operation-not-allowed', message: 'BILLING_NOT_ENABLED' })).toBe('billing')
    expect(phoneSendFailure({ code: 'auth/quota-exceeded' })).toBe('unavailable')
    expect(phoneSendFailure({ code: 'auth/network-request-failed' })).toBeNull()
    expect(phoneSendFailureMessage({ code: 'auth/billing-not-enabled' })).toContain('BILLING_NOT_ENABLED')
  })
})
