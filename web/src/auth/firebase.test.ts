import { describe, expect, it } from 'vitest'

import { firebaseErrorMessage } from './firebase'

describe('firebaseErrorMessage', () => {
  it('maps phone quota and reCAPTCHA failures to reviewed safe messages', () => {
    expect(firebaseErrorMessage({ code: 'auth/quota-exceeded' })).toBe('Phone verification is temporarily unavailable.')
    expect(firebaseErrorMessage({ code: 'auth/captcha-check-failed' })).toBe('The verification check failed. Try again.')
  })

  it('does not expose raw error details or tokens', () => {
    expect(firebaseErrorMessage(new Error('raw token e2e.secret'))).toBe('Sign-in could not be completed. Try again.')
  })
})
