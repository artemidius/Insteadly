import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from './AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { testUser } from '../test/fixtures'
import type { PublicClientConfig, User } from '../types'
import { VerifyEmail } from './VerifyEmail'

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
  firebaseErrorMessage: vi.fn(() => 'Safe auth error'),
  reloadFirebaseUser: vi.fn(),
  sendEmailVerificationFor: vi.fn(),
}))

vi.mock('./firebase', () => ({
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
  reloadFirebaseUser: mocks.reloadFirebaseUser,
  sendEmailVerificationFor: mocks.sendEmailVerificationFor,
  phoneSendFailure: vi.fn(() => null),
  phoneSendFailureMessage: vi.fn(() => 'Safe auth error'),
}))

const config: PublicClientConfig = {
  locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
  default_locale: 'en',
  auth: {
    mode: 'firebase',
    available: true,
    methods: ['password', 'phone', 'google'],
    firebase: { project_id: 'demo', api_key: 'public-key', auth_domain: 'demo.test', app_id: 'app-id', emulator_host: null },
  },
  legal: { ready: true, required: [] },
  analytics: { provider: 'off', measurement_id: '' },
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function renderVerifyEmail(accountUser: User, handler?: (url: string, init?: RequestInit) => Response) {
  window.history.replaceState({}, '', '/app/verify-email')
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) return json(config)
    if (url.endsWith('/api/v1/auth/me')) return json({ user: accountUser })
    if (handler) return handler(url, init)
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          <VerifyEmail />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
  return fetchMock
}

const firebaseUser = { uid: 'firebase-uid', emailVerified: false } as {
  uid: string
  emailVerified: boolean
}

beforeEach(() => {
  firebaseUser.emailVerified = false
  mocks.signOutFirebase.mockResolvedValue(undefined)
  mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
  mocks.reloadFirebaseUser.mockResolvedValue(undefined)
  mocks.freshFirebaseIDToken.mockResolvedValue('fresh-id-token')
  mocks.sendEmailVerificationFor.mockResolvedValue(undefined)
  mocks.signInEmailPassword.mockResolvedValue(firebaseUser)
  mocks.signInProvider.mockResolvedValue(firebaseUser)
  mocks.firebaseErrorMessage.mockReturnValue('Safe auth error')
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
})

describe('VerifyEmail', () => {
  it('resends the verification email with the same-origin continue URL', async () => {
    renderVerifyEmail({ ...testUser, email_verified: false })
    await screen.findByRole('heading', { name: 'Verify your email' })
    fireEvent.click(screen.getByRole('button', { name: 'Resend verification email' }))
    await waitFor(() => expect(mocks.sendEmailVerificationFor).toHaveBeenCalled())
    expect(mocks.sendEmailVerificationFor).toHaveBeenCalledWith(
      firebaseUser,
      `${window.location.origin}/app/verify-email`,
    )
    expect(await screen.findByText('Verification email sent.')).toBeInTheDocument()
  })

  it('re-reads the Firebase user, syncs a fresh token and continues after verification', async () => {
    firebaseUser.emailVerified = true
    const updated = { ...testUser, email_verified: true }
    const fetchMock = renderVerifyEmail({ ...testUser, email_verified: false }, (url, init) => {
      if (url.endsWith('/api/v1/account/identity-sync') && init?.method === 'POST') return json({ user: updated })
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    await screen.findByRole('heading', { name: 'Verify your email' })
    fireEvent.click(screen.getByRole('button', { name: "I've verified — refresh" }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
    expect(mocks.reloadFirebaseUser).toHaveBeenCalledWith(firebaseUser)
    const syncCall = fetchMock.mock.calls.find(([url]) =>
      String(url).endsWith('/api/v1/account/identity-sync'),
    )
    expect(JSON.parse(String((syncCall?.[1] as RequestInit).body))).toEqual({ id_token: 'fresh-id-token' })
  })

  it('reports that the address is still unverified before syncing', async () => {
    const fetchMock = renderVerifyEmail({ ...testUser, email_verified: false })
    await screen.findByRole('heading', { name: 'Verify your email' })
    fireEvent.click(screen.getByRole('button', { name: "I've verified — refresh" }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Your email is not verified yet. Open the link in the email and try again.',
    )
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/api/v1/account/identity-sync'))).toBe(false)
  })

  it('reauthenticates with ReauthPanel after a reload dropped the in-memory Firebase user', async () => {
    mocks.currentFirebaseUser.mockReturnValue(null)
    renderVerifyEmail({ ...testUser, email_verified: false })
    expect(await screen.findByRole('heading', { name: 'Confirm your identity' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Confirm identity' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Your email is not verified yet. Open the link in the email and try again.',
    )
    expect(await screen.findByRole('button', { name: 'Resend verification email' })).toBeInTheDocument()
    expect(mocks.signInEmailPassword).toHaveBeenCalledWith('user@example.test', 'password123')
  })
})
