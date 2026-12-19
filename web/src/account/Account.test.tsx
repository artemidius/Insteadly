import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { testUser } from '../test/fixtures'
import type { PublicClientConfig, User } from '../types'
import { Account } from './Account'

const mocks = vi.hoisted(() => ({
  initializeFirebase: vi.fn(),
  signOutFirebase: vi.fn(),
  signInEmailPassword: vi.fn(),
  signInProvider: vi.fn(),
  createEmailPassword: vi.fn(),
  deleteCurrentFirebaseUser: vi.fn(),
  freshFirebaseIDToken: vi.fn(),
  currentFirebaseUser: vi.fn(),
  createRecaptchaVerifier: vi.fn(),
  sendPhoneLinkCode: vi.fn(),
  confirmPhoneLinkCode: vi.fn(),
  firebaseErrorMessage: vi.fn((_error?: unknown) => 'Safe auth error'),
  phoneSendFailure: vi.fn(),
  phoneSendFailureMessage: vi.fn(),
  trackConsentEvent: vi.fn(),
}))

vi.mock('../auth/firebase', () => ({
  initializeFirebase: mocks.initializeFirebase,
  signOutFirebase: mocks.signOutFirebase,
  signInEmailPassword: mocks.signInEmailPassword,
  signInProvider: mocks.signInProvider,
  createEmailPassword: mocks.createEmailPassword,
  deleteCurrentFirebaseUser: mocks.deleteCurrentFirebaseUser,
  freshFirebaseIDToken: mocks.freshFirebaseIDToken,
  currentFirebaseUser: mocks.currentFirebaseUser,
  createRecaptchaVerifier: mocks.createRecaptchaVerifier,
  sendPhoneLinkCode: mocks.sendPhoneLinkCode,
  confirmPhoneLinkCode: mocks.confirmPhoneLinkCode,
  firebaseErrorMessage: mocks.firebaseErrorMessage,
  phoneSendFailure: mocks.phoneSendFailure,
  phoneSendFailureMessage: mocks.phoneSendFailureMessage,
}))
vi.mock('../analytics', () => ({
  trackConsentEvent: mocks.trackConsentEvent,
  initializeConsentAnalytics: vi.fn(),
}))

const baseConfig: PublicClientConfig = {
  locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
  default_locale: 'en',
  auth: {
    mode: 'firebase',
    available: true,
    methods: ['password', 'phone'],
    firebase: { project_id: 'demo', api_key: 'public-key', auth_domain: 'demo.test', app_id: 'app-id', emulator_host: null },
  },
  legal: {
    ready: true,
    required: [
      { document_id: 'privacy', version: 'v2', effective_date: '2026-12-18', title: 'Privacy', path: '/en/legal/privacy' },
      { document_id: 'terms', version: 'v1', effective_date: '2026-12-18', title: 'Terms', path: '/en/legal/terms' },
    ],
  },
  analytics: { provider: 'off', measurement_id: '' },
}

function user(overrides: Partial<User> = {}): User {
  return { ...testUser, phone_verified: false, ...overrides }
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function renderAccount(
  accountUser: User,
  handler: (url: string, init?: RequestInit) => Response,
  config: PublicClientConfig = baseConfig,
) {
  window.history.replaceState({}, '', '/app/account')
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) return json(config)
    if (url.endsWith('/api/v1/auth/me')) return json({ user: accountUser })
    return handler(url, init)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          <Account />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
  return fetchMock
}

const firebaseUser = { uid: 'firebase-uid' }

function errorCode(error: unknown): string {
  return typeof error === 'object' && error !== null && 'code' in error
    ? String((error as { code?: unknown }).code ?? '')
    : ''
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : ''
}

beforeEach(() => {
  mocks.firebaseErrorMessage.mockImplementation((error: unknown) => {
    const code = errorCode(error)
    if (code === 'auth/quota-exceeded') return 'Phone verification is temporarily unavailable.'
    if (code === 'auth/captcha-check-failed') return 'The verification check failed. Try again.'
    return 'Safe auth error'
  })
  mocks.phoneSendFailure.mockImplementation((error: unknown) => {
    const code = errorCode(error)
    if (code === 'auth/billing-not-enabled' || errorMessage(error).includes('BILLING_NOT_ENABLED')) return 'billing'
    if (code === 'auth/operation-not-allowed' || code === 'auth/quota-exceeded' || code === 'auth/too-many-requests') {
      return 'unavailable'
    }
    return null
  })
  mocks.phoneSendFailureMessage.mockImplementation((error: unknown) => {
    const code = errorCode(error)
    if (code === 'auth/quota-exceeded') return 'Phone verification is temporarily unavailable.'
    if (code === 'auth/billing-not-enabled' || errorMessage(error).includes('BILLING_NOT_ENABLED')) {
      return 'Phone verification is unavailable: the SMS provider reports BILLING_NOT_ENABLED (SMS billing is not enabled for this deployment).'
    }
    return 'Safe auth error'
  })
  mocks.signOutFirebase.mockResolvedValue(undefined)
  mocks.currentFirebaseUser.mockReturnValue(null)
  mocks.signInEmailPassword.mockResolvedValue(firebaseUser)
  mocks.freshFirebaseIDToken.mockResolvedValue('fresh-id-token')
  mocks.createRecaptchaVerifier.mockReturnValue({ clear: vi.fn() })
  mocks.sendPhoneLinkCode.mockResolvedValue({ confirm: vi.fn() })
  mocks.confirmPhoneLinkCode.mockResolvedValue(undefined)
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
  window.localStorage.clear()
  window.sessionStorage.clear()
})

describe('Account', () => {
  it('shows the email verification state with a verify link and links to privacy', async () => {
    renderAccount(user({ email_verified: false, phone_verified: true, phone_number: '+99900000000' }), () => json({}))
    expect(await screen.findByRole('heading', { name: 'Account' })).toBeInTheDocument()
    expect(screen.getByText('user@example.test')).toBeInTheDocument()
    expect(screen.getByText('Your email is not verified yet.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Verify email' })).toHaveAttribute('href', '/app/verify-email')
    expect(screen.getByRole('link', { name: 'Privacy & data' })).toHaveAttribute('href', '/app/privacy')
    expect(screen.queryByRole('button', { name: 'Delete my account' })).not.toBeInTheDocument()
    expect(screen.queryByText('Current legal versions are accepted.')).not.toBeInTheDocument()
  })

  it('does not treat a test marker as verified when the fallback flag is off', async () => {
    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    renderAccount(
      user({ phone_verified: false, phone_number: '+99900000000', phone_test_verified: true }),
      (url, init) => {
        if (url.endsWith('/api/v1/account/identity-sync') && init?.method === 'POST') {
          return json({ user: user({ phone_verified: false }) })
        }
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      },
    )
    await screen.findByRole('heading', { name: 'Account' })
    expect(screen.getByLabelText('Phone number')).toBeInTheDocument()
    expect(screen.queryByText('+99900000000 · Test mode — no SMS was sent')).not.toBeInTheDocument()
  })

  it('records a test phone without setting real verification only when the fallback is enabled', async () => {
    const configWithFallback = { ...baseConfig, auth: { ...baseConfig.auth, test_phone_fallback: true } }
    const unverified = user({ phone_verified: false })
    const testVerified = user({
      phone_number: '+99900000000',
      phone_verified: false,
      phone_test_verified: true,
    })
    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    mocks.sendPhoneLinkCode.mockRejectedValueOnce({ code: 'auth/billing-not-enabled' })
    const fetchMock = renderAccount(
      unverified,
      (url, init) => {
        if (url.endsWith('/api/v1/account/identity-sync') && init?.method === 'POST') return json({ user: unverified })
        if (url.endsWith('/api/v1/account/test-phone-verification') && init?.method === 'POST') {
          return json({ user: testVerified })
        }
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      },
      configWithFallback,
    )
    const phone = await screen.findByLabelText('Phone number')
    fireEvent.change(phone, { target: { value: '+99900000000' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send verification code' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Phone verification is unavailable: the SMS provider reports BILLING_NOT_ENABLED',
    )
    expect(mocks.sendPhoneLinkCode).toHaveBeenCalled()
    expect(screen.getByText('Test mode — no SMS is sent')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send verification code' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Verify test phone without SMS' }))
    await waitFor(() =>
      expect(screen.getAllByText('+99900000000 · Test mode — no SMS was sent').length).toBeGreaterThan(0),
    )
    const testCall = fetchMock.mock.calls.find(([url]) =>
      String(url).endsWith('/api/v1/account/test-phone-verification'),
    )
    expect(JSON.parse(String((testCall?.[1] as RequestInit).body))).toEqual({ phone: '+99900000000' })
    expect(mocks.trackConsentEvent).not.toHaveBeenCalled()
  })

  it('shows the phone quota failure and no test panel when the fallback is off', async () => {
    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    mocks.sendPhoneLinkCode.mockRejectedValueOnce({ code: 'auth/quota-exceeded' })
    const unverified = user({ phone_verified: false })
    renderAccount(unverified, (url, init) => {
      if (url.endsWith('/api/v1/account/identity-sync') && init?.method === 'POST') return json({ user: unverified })
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    const phone = await screen.findByLabelText('Phone number')
    fireEvent.change(phone, { target: { value: '+99900000000' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send verification code' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Phone verification is temporarily unavailable.')
    expect(screen.queryByText('Phone verified.')).not.toBeInTheDocument()
    expect(screen.queryByText('Test mode — no SMS is sent')).not.toBeInTheDocument()
  })

  it('verifies a real provider phone and emits phone_verified only for the real path', async () => {
    let syncCalls = 0
    const unverified = user({ phone_verified: false })
    const verified = user({ phone_number: '+99900000000', phone_verified: true })
    renderAccount(unverified, (url, init) => {
      if (url.endsWith('/api/v1/account/identity-sync') && init?.method === 'POST') {
        syncCalls += 1
        return json({ user: syncCalls === 3 ? verified : unverified })
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    await screen.findByRole('heading', { name: 'Confirm your identity' })
    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Confirm identity' }))

    const phone = await screen.findByLabelText('Phone number')
    fireEvent.change(phone, { target: { value: '+99900000000' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send verification code' }))
    const code = await screen.findByLabelText('Verification code')
    fireEvent.change(code, { target: { value: '123456' } })
    fireEvent.click(screen.getByRole('button', { name: 'Verify phone' }))

    await waitFor(() => expect(screen.getAllByText('+99900000000 · Verified').length).toBeGreaterThan(0))
    expect(mocks.sendPhoneLinkCode).toHaveBeenCalledWith(firebaseUser, '+99900000000', expect.anything())
    expect(mocks.confirmPhoneLinkCode).toHaveBeenCalled()
    expect(syncCalls).toBe(3)
    expect(mocks.trackConsentEvent).toHaveBeenCalledTimes(1)
    expect(mocks.trackConsentEvent).toHaveBeenCalledWith('phone_verified', { locale: 'en' })
  })

  it('signs out the Firebase user and does not verify phone on an identity mismatch', async () => {
    const unverified = user({ phone_verified: false })
    renderAccount(unverified, (url, init) => {
      if (url.endsWith('/api/v1/account/identity-sync') && init?.method === 'POST') {
        return json({ error: { code: 'identity_mismatch', message: 'identity does not match' } }, 409)
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    await screen.findByRole('heading', { name: 'Confirm your identity' })
    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Confirm identity' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('That sign-in does not match the signed-in account.')
    expect(mocks.signOutFirebase).toHaveBeenCalled()
    expect(screen.queryByText('+99900000000 · Verified')).not.toBeInTheDocument()
    expect(mocks.trackConsentEvent).not.toHaveBeenCalled()
  })

  it('shows a reCAPTCHA failure during phone verification', async () => {
    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    mocks.createRecaptchaVerifier.mockImplementationOnce(() => {
      throw { code: 'auth/captcha-check-failed' }
    })
    const unverified = user({ phone_verified: false })
    renderAccount(unverified, (url, init) => {
      if (url.endsWith('/api/v1/account/identity-sync') && init?.method === 'POST') return json({ user: unverified })
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    const phone = await screen.findByLabelText('Phone number')
    fireEvent.change(phone, { target: { value: '+99900000000' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send verification code' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('The verification check failed. Try again.')
    expect(mocks.sendPhoneLinkCode).not.toHaveBeenCalled()
  })

  it('logs out through the app endpoint, clears Firebase, and returns to sign-in', async () => {
    const fetchMock = renderAccount(user({ phone_verified: true, phone_number: '+99900000000' }), (url, init) => {
      if (url.endsWith('/api/v1/auth/logout') && init?.method === 'POST') return new Response(null, { status: 204 })
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    await screen.findByRole('heading', { name: 'Account' })
    fireEvent.click(screen.getByRole('button', { name: 'Sign out' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/sign-in'))
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/api/v1/auth/logout'))).toBe(true)
    expect(mocks.signOutFirebase).toHaveBeenCalled()
  })
})
