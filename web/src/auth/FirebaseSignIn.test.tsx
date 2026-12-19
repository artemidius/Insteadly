import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider, useAuth } from './AuthProvider'
import { FirebaseSignIn } from './FirebaseSignIn'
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
    methods: ['password', 'google'],
    firebase: {
      project_id: 'demo',
      api_key: 'public-key',
      auth_domain: 'demo.test',
      app_id: 'app-id',
      emulator_host: null,
    },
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

function renderSignIn(
  config: PublicClientConfig,
  handler: (url: string, init?: RequestInit) => Response,
  nextConfig?: PublicClientConfig,
) {
  window.history.replaceState({}, '', '/app/sign-in')
  let configCalls = 0
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) {
      configCalls += 1
      return json(configCalls === 1 || !nextConfig ? config : nextConfig)
    }
    return handler(url, init)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          <FirebaseSignIn />
          <ConfigProbe />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
  return fetchMock
}

function defaultHandler(url: string): Response {
  if (url.endsWith('/api/v1/auth/me')) {
    return json({ error: { code: 'unauthorized', message: 'session required' } }, 401)
  }
  if (url.endsWith('/api/v1/auth/firebase/exchange')) return json({ user: testUser, created: false })
  return json({ error: { code: 'not_found', message: 'missing' } }, 404)
}

beforeEach(() => {
  mocks.signOutFirebase.mockResolvedValue(undefined)
  mocks.currentFirebaseUser.mockReturnValue(null)
  mocks.signInEmailPassword.mockResolvedValue({ uid: 'firebase-uid' })
  mocks.signInProvider.mockResolvedValue({ uid: 'firebase-uid' })
  mocks.freshFirebaseIDToken.mockResolvedValue('fake-id-token')
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
  window.localStorage.clear()
  window.sessionStorage.clear()
})

describe('FirebaseSignIn', () => {
  it('signs in with email/password and sends only the ID token to the exchange', async () => {
    const fetchMock = renderSignIn(firebaseConfig, defaultHandler)
    await screen.findByRole('heading', { name: 'Sign in' })
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'user@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))

    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
    const exchangeCall = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/api/v1/auth/firebase/exchange'))
    expect(exchangeCall).toBeDefined()
    const init = exchangeCall?.[1] as RequestInit
    expect(init.credentials).toBe('include')
    expect(JSON.parse(String(init.body))).toEqual({ id_token: 'fake-id-token', accepted_legal: [] })
    expect(mocks.signInEmailPassword).toHaveBeenCalledWith('user@example.test', 'password123')
    expect(mocks.signOutFirebase).not.toHaveBeenCalled()
    expect(mocks.trackConsentEvent).not.toHaveBeenCalled()
    expect(JSON.stringify({ ...window.localStorage })).not.toContain('fake-id-token')
    expect(window.sessionStorage.length).toBe(0)
    expect(window.location.href).not.toContain('fake-id-token')
  })

  it('refreshes client-config and moves to in-memory consent when the server requires current legal versions', async () => {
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
    const fetchMock = renderSignIn(
      firebaseConfig,
      (url) => {
        if (url.endsWith('/api/v1/auth/firebase/exchange')) {
          return json({ error: { code: 'consent_required', message: 'current legal terms must be accepted' } }, 409)
        }
        return defaultHandler(url)
      },
      changedConfig,
    )
    await screen.findByRole('heading', { name: 'Sign in' })
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'user@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))

    await waitFor(() => expect(window.location.pathname).toBe('/app/consent'))
    await waitFor(() => expect(screen.getByTestId('config-privacy-version')).toHaveTextContent('fixture-privacy-2'))
    expect(fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/public/client-config'))).toHaveLength(2)
    expect(window.location.href).not.toContain('pending-token')
    expect(window.location.href).not.toContain('consent-token')
    expect(window.localStorage.length).toBe(0)
    expect(window.sessionStorage.length).toBe(0)
    expect(mocks.signOutFirebase).not.toHaveBeenCalled()
    expect(mocks.trackConsentEvent).not.toHaveBeenCalled()
  })

  it('recovers a lost exchange response through /auth/me after identity_token_reused', async () => {
    let meCalls = 0
    const fetchMock = renderSignIn(firebaseConfig, (url) => {
      if (url.endsWith('/api/v1/auth/me')) {
        meCalls += 1
        return meCalls === 1 ? json({ error: { code: 'unauthorized', message: 'session required' } }, 401) : json({ user: testUser })
      }
      if (url.endsWith('/api/v1/auth/firebase/exchange')) {
        return json({ error: { code: 'identity_token_reused', message: 'identity token was already used' } }, 409)
      }
      return defaultHandler(url)
    })
    await screen.findByRole('heading', { name: 'Sign in' })
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'user@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))

    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
    expect(meCalls).toBe(2)
    expect(mocks.freshFirebaseIDToken).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/auth/firebase/exchange'))).toHaveLength(1)
    expect(mocks.trackConsentEvent).not.toHaveBeenCalled()
  })

  it('routes an unverified password account to the verify-email page', async () => {
    const unverified = { ...testUser, email_verified: false }
    renderSignIn(firebaseConfig, (url) => {
      if (url.endsWith('/api/v1/auth/firebase/exchange')) return json({ user: unverified, created: false })
      return defaultHandler(url)
    })
    await screen.findByRole('heading', { name: 'Sign in' })
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'user@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/verify-email'))
  })

  it('shows only configured methods and supports Google popup sign-in', async () => {
    renderSignIn(firebaseConfig, defaultHandler)
    await screen.findByRole('heading', { name: 'Sign in' })
    expect(screen.getAllByRole('button', { name: 'Continue with Google' }).length).toBeGreaterThan(0)
    expect(screen.queryByRole('button', { name: 'Continue with Apple' })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Continue with Google' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
    expect(mocks.signInProvider).toHaveBeenCalledWith('google')
  })

  it('blocks sign-in when legal documents are unavailable', async () => {
    const blocked = { ...firebaseConfig, legal: { ready: false, required: [] }, auth: { ...firebaseConfig.auth, available: false } }
    renderSignIn(blocked, defaultHandler)
    expect(await screen.findByText('Reviewed legal terms are not available yet, so accounts cannot be created or used.')).toBeInTheDocument()
    expect(screen.queryByLabelText('Email')).not.toBeInTheDocument()
    expect(mocks.initializeFirebase).not.toHaveBeenCalled()
  })

  it('maps provider errors to a safe message and clears the Firebase user', async () => {
    mocks.signInEmailPassword.mockRejectedValue({ code: 'auth/invalid-credential' })
    renderSignIn(firebaseConfig, defaultHandler)
    await screen.findByRole('heading', { name: 'Sign in' })
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'user@example.test' } })
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'wrong' } })
    fireEvent.click(screen.getByRole('button', { name: 'Sign in' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Safe auth error')
    expect(mocks.signOutFirebase).toHaveBeenCalled()
    expect(mocks.firebaseErrorMessage).toHaveBeenCalled()
  })
})
