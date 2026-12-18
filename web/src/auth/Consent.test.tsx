import { useEffect } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider, useAuth } from './AuthProvider'
import { Consent } from './Consent'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { testUser } from '../test/fixtures'
import type { PublicClientConfig } from '../types'

const mocks = vi.hoisted(() => ({
  initializeFirebase: vi.fn(),
  signOutFirebase: vi.fn(),
  freshFirebaseIDToken: vi.fn(),
  currentFirebaseUser: vi.fn(),
  signInEmailPassword: vi.fn(),
  signInProvider: vi.fn(),
  createEmailPassword: vi.fn(),
  deleteCurrentFirebaseUser: vi.fn(),
  createRecaptchaVerifier: vi.fn(),
  sendPhoneLinkCode: vi.fn(),
  confirmPhoneLinkCode: vi.fn(),
  firebaseErrorMessage: vi.fn(() => 'Safe auth error'),
  trackConsentEvent: vi.fn(),
}))

vi.mock('./firebase', () => ({
  initializeFirebase: mocks.initializeFirebase,
  signOutFirebase: mocks.signOutFirebase,
  freshFirebaseIDToken: mocks.freshFirebaseIDToken,
  currentFirebaseUser: mocks.currentFirebaseUser,
  signInEmailPassword: mocks.signInEmailPassword,
  signInProvider: mocks.signInProvider,
  createEmailPassword: mocks.createEmailPassword,
  deleteCurrentFirebaseUser: mocks.deleteCurrentFirebaseUser,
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

function Pending({
  token,
  signupIntent,
  method,
}: {
  token: string
  signupIntent: boolean
  method: 'password' | 'google' | 'apple'
}) {
  const { setPendingIdentity } = useAuth()
  useEffect(() => {
    setPendingIdentity({ idToken: token, method, signupIntent, returnTo: '/dashboard?order=abc' })
  }, [setPendingIdentity, token, method, signupIntent])
  return <Consent />
}

function renderConsent(
  config: PublicClientConfig,
  handler: (url: string, init?: RequestInit) => Response,
  options: {
    pending?: string
    signupIntent?: boolean
    method?: 'password' | 'google' | 'apple'
    afterConfig?: PublicClientConfig
  } = {},
) {
  window.history.replaceState({}, '', '/app/consent')
  let configCalls = 0
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) {
      configCalls += 1
      return json(configCalls === 1 || !options.afterConfig ? config : options.afterConfig)
    }
    if (url.endsWith('/api/v1/auth/me')) {
      return json({ error: { code: 'unauthorized', message: 'session required' } }, 401)
    }
    return handler(url, init)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          {options.pending === undefined ? (
            <Consent />
          ) : (
            <Pending
              token={options.pending}
              signupIntent={options.signupIntent ?? true}
              method={options.method ?? 'password'}
            />
          )}
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
  return fetchMock
}

beforeEach(() => {
  mocks.signOutFirebase.mockResolvedValue(undefined)
  mocks.deleteCurrentFirebaseUser.mockResolvedValue(undefined)
  mocks.currentFirebaseUser.mockReturnValue(null)
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
  window.localStorage.clear()
  window.sessionStorage.clear()
})

describe('Consent', () => {
  it('requires all current documents and retries with the pending token without persisting it', async () => {
    const fetchMock = renderConsent(
      firebaseConfig,
      (url) => {
        if (url.endsWith('/api/v1/auth/firebase/exchange')) return json({ user: testUser, created: true })
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      },
      { pending: 'pending-consent-token' },
    )
    await screen.findByRole('heading', { name: 'Accept the current legal documents' })
    expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /Privacy, version fixture-privacy-1/ }))
    expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /Terms, version fixture-terms-1/ }))
    expect(screen.getByRole('button', { name: 'Continue' })).toBeEnabled()
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    await waitFor(() => expect(window.location.pathname).toBe('/dashboard'))
    const exchangeCall = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/api/v1/auth/firebase/exchange'))
    expect(JSON.parse(String((exchangeCall?.[1] as RequestInit).body))).toEqual({
      id_token: 'pending-consent-token',
      accepted_legal: [
        { document_id: 'privacy', version: 'fixture-privacy-1' },
        { document_id: 'terms', version: 'fixture-terms-1' },
      ],
    })
    expect(mocks.trackConsentEvent).toHaveBeenCalledWith('signup_completed', { locale: 'en', method: 'password' })
    expect(window.location.href).not.toContain('pending-consent-token')
    expect(JSON.stringify({ ...window.localStorage })).not.toContain('pending-consent-token')
    expect(window.sessionStorage.length).toBe(0)
  })

  it('shows no-pending state without inventing a sign-in', async () => {
    renderConsent(firebaseConfig, () => json({}), {})
    expect(await screen.findByText('There is no pending sign-in. Return to sign-in to continue.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Return to sign-in' })).toBeInTheDocument()
  })

  it('blocks consent when legal versions are unavailable', async () => {
    const blocked = { ...firebaseConfig, legal: { ready: false, required: [] }, auth: { ...firebaseConfig.auth, available: false } }
    renderConsent(blocked, () => json({}), { pending: 'pending-token' })
    expect(await screen.findByText('These legal documents are not available. Return to sign-in.')).toBeInTheDocument()
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
  })

  it('refreshes required versions and leaves a changed version unchecked until explicitly accepted', async () => {
    const changedConfig = {
      ...firebaseConfig,
      legal: {
        ready: true,
        required: firebaseConfig.legal.required.map((document) =>
          document.document_id === 'privacy' ? { ...document, version: 'fixture-privacy-2' } : document,
        ),
      },
    }
    let exchangeCalls = 0
    const fetchMock = renderConsent(
      firebaseConfig,
      (url) => {
        if (url.endsWith('/api/v1/auth/firebase/exchange')) {
          exchangeCalls += 1
          return exchangeCalls === 1
            ? json({ error: { code: 'consent_required', message: 'current legal terms must be accepted' } }, 409)
            : json({ user: testUser, created: true })
        }
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      },
      { pending: 'pending-token', afterConfig: changedConfig },
    )
    await screen.findByRole('heading', { name: 'Accept the current legal documents' })
    for (const checkbox of screen.getAllByRole('checkbox')) fireEvent.click(checkbox)
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    const newPrivacy = await screen.findByRole('checkbox', { name: /Privacy, version fixture-privacy-2/ })
    expect(newPrivacy).not.toBeChecked()
    expect(screen.getByRole('checkbox', { name: /Terms, version fixture-terms-1/ })).toBeChecked()
    expect(screen.getByRole('button', { name: 'Continue' })).toBeDisabled()
    expect(fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/public/client-config'))).toHaveLength(2)

    fireEvent.click(newPrivacy)
    expect(screen.getByRole('button', { name: 'Continue' })).toBeEnabled()
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    await waitFor(() => expect(window.location.pathname).toBe('/dashboard'))
    const exchanges = fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/auth/firebase/exchange'))
    expect(JSON.parse(String((exchanges[1]?.[1] as RequestInit).body))).toEqual({
      id_token: 'pending-token',
      accepted_legal: [
        { document_id: 'privacy', version: 'fixture-privacy-2' },
        { document_id: 'terms', version: 'fixture-terms-1' },
      ],
    })
  })

  it('deletes the just-created email/password Firebase user on a terminal consent retry failure', async () => {
    renderConsent(
      firebaseConfig,
      (url) => {
        if (url.endsWith('/api/v1/auth/firebase/exchange')) {
          return json({ error: { code: 'account_conflict', message: 'an account with this email already exists' } }, 409)
        }
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      },
      { pending: 'pending-token', signupIntent: true, method: 'password' },
    )
    await screen.findByRole('heading', { name: 'Accept the current legal documents' })
    for (const checkbox of screen.getAllByRole('checkbox')) fireEvent.click(checkbox)
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('An account with this email already exists.')
    expect(mocks.deleteCurrentFirebaseUser).toHaveBeenCalledTimes(1)
    expect(mocks.signOutFirebase).toHaveBeenCalled()
    expect(window.location.pathname).toBe('/app/consent')
    expect(window.location.href).not.toContain('pending-token')
    expect(window.localStorage.length).toBe(0)
    expect(window.sessionStorage.length).toBe(0)
  })

  it('does not delete Google/Apple identities on a terminal consent retry failure', async () => {
    renderConsent(
      firebaseConfig,
      (url) => {
        if (url.endsWith('/api/v1/auth/firebase/exchange')) {
          return json({ error: { code: 'account_conflict', message: 'an account with this email already exists' } }, 409)
        }
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      },
      { pending: 'pending-token', signupIntent: true, method: 'google' },
    )
    await screen.findByRole('heading', { name: 'Accept the current legal documents' })
    for (const checkbox of screen.getAllByRole('checkbox')) fireEvent.click(checkbox)
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(mocks.deleteCurrentFirebaseUser).not.toHaveBeenCalled()
    expect(mocks.signOutFirebase).toHaveBeenCalled()
  })

  it('refreshes config and stays on the consent step when versions changed again', async () => {
    const fetchMock = renderConsent(
      firebaseConfig,
      (url) => {
        if (url.endsWith('/api/v1/auth/firebase/exchange')) {
          return json({ error: { code: 'consent_required', message: 'current legal terms must be accepted' } }, 409)
        }
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      },
      { pending: 'pending-token' },
    )
    await screen.findByRole('heading', { name: 'Accept the current legal documents' })
    for (const checkbox of screen.getAllByRole('checkbox')) fireEvent.click(checkbox)
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Accept every required document to continue.')
    expect(window.location.pathname).toBe('/app/consent')
    await waitFor(() => {
      expect(fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/public/client-config')).length).toBe(2)
    })
  })
})
