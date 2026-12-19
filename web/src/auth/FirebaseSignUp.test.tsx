import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider, useAuth } from './AuthProvider'
import { FirebaseSignUp } from './FirebaseSignUp'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { testUser } from '../test/fixtures'
import type { PublicClientConfig } from '../types'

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
  sendEmailVerificationFor: vi.fn(),
  trackConsentEvent: vi.fn(),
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
  sendEmailVerificationFor: mocks.sendEmailVerificationFor,
}))
vi.mock('../analytics', () => ({
  trackConsentEvent: mocks.trackConsentEvent,
  initializeConsentAnalytics: vi.fn(),
}))

const firebaseConfig: PublicClientConfig = {
  locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
  default_locale: 'en',
  auth: {
    mode: 'firebase',
    available: true,
    methods: ['password', 'google', 'apple'],
    firebase: { project_id: 'demo', api_key: 'public-key', auth_domain: 'demo.test', app_id: 'app-id', emulator_host: null },
  },
  legal: {
    ready: true,
    required: [
      { document_id: 'privacy', version: 'fixture-privacy-1', effective_date: '2026-12-18', title: 'Privacy', path: '/en/legal/privacy' },
      { document_id: 'terms', version: 'fixture-terms-1', effective_date: '2026-12-18', title: 'Terms', path: '/en/legal/terms' },
    ],
  },
  analytics: { provider: 'off', measurement_id: '' },
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function ConfigProbe() {
  const { config } = useAuth()
  const privacy = config?.legal.required.find((document) => document.document_id === 'privacy')
  return <span data-testid="config-privacy-version">{privacy?.version ?? ''}</span>
}

function renderSignUp(config: PublicClientConfig, exchange: () => Response, nextConfig?: PublicClientConfig) {
  window.history.replaceState({}, '', '/app/sign-up')
  let configCalls = 0
  const fetchMock = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) {
      configCalls += 1
      return json(configCalls === 1 || !nextConfig ? config : nextConfig)
    }
    if (url.endsWith('/api/v1/auth/me')) {
      return json({ error: { code: 'unauthorized', message: 'session required' } }, 401)
    }
    if (url.endsWith('/api/v1/auth/firebase/exchange')) return exchange()
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          <FirebaseSignUp />
          <ConfigProbe />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
  return fetchMock
}

function checkRequired() {
  for (const checkbox of screen.getAllByRole('checkbox')) fireEvent.click(checkbox)
}

beforeEach(() => {
  mocks.createEmailPassword.mockResolvedValue({ uid: 'new-firebase-uid' })
  mocks.signInProvider.mockResolvedValue({ uid: 'new-firebase-uid' })
  mocks.freshFirebaseIDToken.mockResolvedValue('signup-id-token')
  mocks.signOutFirebase.mockResolvedValue(undefined)
  mocks.deleteCurrentFirebaseUser.mockResolvedValue(undefined)
  mocks.sendEmailVerificationFor.mockResolvedValue(undefined)
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
  window.localStorage.clear()
  window.sessionStorage.clear()
})

describe('FirebaseSignUp', () => {
  it('shows server legal documents and requires every checked box before continuing', async () => {
    const fetchMock = renderSignUp(firebaseConfig, () => json({ user: testUser, created: true }))
    await screen.findByRole('heading', { name: 'Create an account' })
    expect(screen.getByRole('link', { name: 'Read Privacy' })).toBeInTheDocument()
    expect(screen.getAllByRole('checkbox')).toHaveLength(2)
    expect(screen.getByRole('checkbox', { name: /Privacy, version fixture-privacy-1/ })).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: /Terms, version fixture-terms-1/ })).not.toBeChecked()
    expect(screen.getByRole('button', { name: 'Create account' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Continue with Google' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Continue with Apple' })).toBeDisabled()

    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'new@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getAllByRole('checkbox')[0])
    expect(screen.getByRole('button', { name: 'Create account' })).toBeDisabled()
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/api/v1/auth/firebase/exchange'))).toBe(false)

    fireEvent.click(screen.getAllByRole('checkbox')[1])
    expect(screen.getByRole('button', { name: 'Create account' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Continue with Google' })).toBeEnabled()
  })

  it('creates the account, sends accepted legal IDs, and fires signup_completed only for created:true', async () => {
    const fetchMock = renderSignUp(firebaseConfig, () => json({ user: testUser, created: true }))
    await screen.findByRole('heading', { name: 'Create an account' })
    checkRequired()
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'new@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }))

    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
    expect(mocks.createEmailPassword).toHaveBeenCalledWith('new@example.test', 'password123')
    const exchangeCall = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/api/v1/auth/firebase/exchange'))
    expect(JSON.parse(String((exchangeCall?.[1] as RequestInit).body))).toEqual({
      id_token: 'signup-id-token',
      accepted_legal: [
        { document_id: 'privacy', version: 'fixture-privacy-1' },
        { document_id: 'terms', version: 'fixture-terms-1' },
      ],
    })
    expect(mocks.trackConsentEvent).toHaveBeenCalledWith('signup_completed', { locale: 'en', method: 'password' })
    expect(JSON.stringify({ ...window.localStorage })).not.toContain('signup-id-token')
    expect(window.sessionStorage.length).toBe(0)
    expect(window.location.href).not.toContain('signup-id-token')
  })

  it('sends the Firebase verification email and routes an unverified password account to /app/verify-email', async () => {
    const unverified = { ...testUser, email_verified: false }
    renderSignUp(firebaseConfig, () => json({ user: unverified, created: true }))
    await screen.findByRole('heading', { name: 'Create an account' })
    checkRequired()
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'new@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/verify-email'))
    expect(mocks.sendEmailVerificationFor).toHaveBeenCalledWith(
      { uid: 'new-firebase-uid' },
      `${window.location.origin}/app/verify-email`,
    )
  })

  it('keeps the created account when the verification email cannot be sent', async () => {
    mocks.sendEmailVerificationFor.mockRejectedValueOnce({ code: 'auth/too-many-requests' })
    const unverified = { ...testUser, email_verified: false }
    renderSignUp(firebaseConfig, () => json({ user: unverified, created: true }))
    await screen.findByRole('heading', { name: 'Create an account' })
    checkRequired()
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'new@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/verify-email'))
    expect(mocks.deleteCurrentFirebaseUser).not.toHaveBeenCalled()
  })

  it('does not fire signup_completed when the exchange reports an existing account', async () => {
    renderSignUp(firebaseConfig, () => json({ user: testUser, created: false }))
    await screen.findByRole('heading', { name: 'Create an account' })
    checkRequired()
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'existing@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
    expect(mocks.trackConsentEvent).not.toHaveBeenCalled()
  })

  it('deletes a just-created email/password Firebase user on terminal exchange failure', async () => {
    renderSignUp(firebaseConfig, () => {
      return json({ error: { code: 'account_conflict', message: 'an account with this email already exists' } }, 409)
    })
    await screen.findByRole('heading', { name: 'Create an account' })
    checkRequired()
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'conflict@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('An account with this email already exists.')
    expect(mocks.deleteCurrentFirebaseUser).toHaveBeenCalledTimes(1)
    expect(mocks.signOutFirebase).toHaveBeenCalled()
    expect(window.location.pathname).toBe('/app/sign-up')
  })

  it('keeps the just-created identity and refreshes config for the consent step', async () => {
    mocks.freshFirebaseIDToken.mockResolvedValueOnce('consent-token').mockResolvedValueOnce('pending-token')
    const changedConfig = {
      ...firebaseConfig,
      legal: {
        ready: true,
        required: firebaseConfig.legal.required.map((document) =>
          document.document_id === 'privacy' ? { ...document, version: 'fixture-privacy-2' } : document,
        ),
      },
    }
    const fetchMock = renderSignUp(
      firebaseConfig,
      () => json({ error: { code: 'consent_required', message: 'current legal terms must be accepted' } }, 409),
      changedConfig,
    )
    await screen.findByRole('heading', { name: 'Create an account' })
    checkRequired()
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'consent@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/consent'))
    await waitFor(() => expect(screen.getByTestId('config-privacy-version')).toHaveTextContent('fixture-privacy-2'))
    expect(fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/public/client-config'))).toHaveLength(2)
    expect(mocks.deleteCurrentFirebaseUser).not.toHaveBeenCalled()
    expect(mocks.signOutFirebase).not.toHaveBeenCalled()
    expect(window.location.href).not.toContain('pending-token')
  })

  it('blocks sign-up without reviewed legal versions', async () => {
    const blocked = { ...firebaseConfig, legal: { ready: false, required: [] }, auth: { ...firebaseConfig.auth, available: false } }
    renderSignUp(blocked, () => json({}))
    expect(await screen.findByText('Reviewed legal terms are not available yet, so accounts cannot be created or used.')).toBeInTheDocument()
    expect(screen.queryByLabelText('Email')).not.toBeInTheDocument()
  })
})
