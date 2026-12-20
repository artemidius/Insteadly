import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { testUser } from '../test/fixtures'
import type { ConsentsResponse, PublicClientConfig, User } from '../types'
import { PrivacyPage } from './PrivacyPage'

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
}))
vi.mock('../analytics', () => ({
  trackConsentEvent: mocks.trackConsentEvent,
  initializeConsentAnalytics: vi.fn(),
}))

const config: PublicClientConfig = {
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

const consents: ConsentsResponse = {
  ready: true,
  current: config.legal.required,
  accepted: [
    { document_id: 'privacy', version: 'v2', effective_date: '2026-12-18', locale: 'en', accepted_at: '2026-12-18T10:00:00Z' },
    { document_id: 'terms', version: 'v1', effective_date: '2026-12-18', locale: 'en', accepted_at: '2026-12-18T10:00:00Z' },
  ],
  up_to_date: true,
}

function user(overrides: Partial<User> = {}): User {
  return { ...testUser, phone_verified: false, ...overrides }
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function renderPrivacy(
  accountUser: User,
  handler: (url: string, init?: RequestInit) => Response,
  clientConfig: PublicClientConfig = config,
) {
  window.history.replaceState({}, '', '/app/privacy')
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) return json(clientConfig)
    if (url.endsWith('/api/v1/auth/me')) return json({ user: accountUser })
    if (url.endsWith('/api/v1/account/consents') && (init?.method ?? 'GET') === 'GET') return json(consents)
    return handler(url, init)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          <PrivacyPage />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
  return fetchMock
}

const firebaseUser = { uid: 'firebase-uid' }

beforeEach(() => {
  mocks.firebaseErrorMessage.mockImplementation((error: unknown) => {
    const code = typeof error === 'object' && error !== null && 'code' in error
      ? String((error as { code?: unknown }).code ?? '')
      : ''
    if (code === 'auth/quota-exceeded') return 'Phone verification is temporarily unavailable.'
    if (code === 'auth/captcha-check-failed') return 'The verification check failed. Try again.'
    return 'Safe auth error'
  })
  mocks.signOutFirebase.mockResolvedValue(undefined)
  mocks.currentFirebaseUser.mockReturnValue(null)
  mocks.signInEmailPassword.mockResolvedValue(firebaseUser)
  mocks.freshFirebaseIDToken.mockResolvedValue('fresh-id-token')
  mocks.createRecaptchaVerifier.mockReturnValue({ clear: vi.fn() })
  mocks.sendPhoneLinkCode.mockResolvedValue({ confirm: vi.fn() })
  mocks.confirmPhoneLinkCode.mockResolvedValue(undefined)
  mocks.deleteCurrentFirebaseUser.mockResolvedValue(undefined)
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
  window.localStorage.clear()
  window.sessionStorage.clear()
})

describe('PrivacyPage', () => {

  it('shows current and accepted legal versions', async () => {
    renderPrivacy(user({ phone_number: '+99900000000', phone_verified: true }), () => json({}))
    expect(await screen.findByRole('heading', { name: 'Privacy & data' })).toBeInTheDocument()
    expect(await screen.findByText('Current legal versions are accepted.')).toBeInTheDocument()
    expect(screen.getByText(/Privacy · Version v2/)).toBeInTheDocument()
    expect(screen.getByText(/Terms · Version v1/)).toBeInTheDocument()
  })

  it('accepts current server versions when the record is stale', async () => {
    const stale = { ...consents, up_to_date: false }
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/public/client-config')) return json(config)
      if (url.endsWith('/api/v1/auth/me')) return json({ user: user({ phone_verified: true, phone_number: '+99900000000' }) })
      if (url.endsWith('/api/v1/account/consents') && (init?.method ?? 'GET') === 'GET') return json(stale)
      if (url.endsWith('/api/v1/account/legal-acceptances')) return json(consents)
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    window.history.replaceState({}, '', '/app/privacy')
    render(
      <AuthProvider>
        <RouterProvider>
          <I18nProvider serverLocales={config.locales}>
            <PrivacyPage />
          </I18nProvider>
        </RouterProvider>
      </AuthProvider>,
    )
    await screen.findByText('Current legal versions still need acceptance.')
    fireEvent.click(screen.getByRole('button', { name: 'Accept current versions' }))
    await screen.findByText('Current legal versions are accepted.')
    const acceptCall = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/api/v1/account/legal-acceptances'))
    expect(JSON.parse(String((acceptCall?.[1] as RequestInit).body))).toEqual({
      accepted_legal: [
        { document_id: 'privacy', version: 'v2' },
        { document_id: 'terms', version: 'v1' },
      ],
    })
  })

  it('requires confirmation and reauthentication before deleting, then clears local state', async () => {
    const fetchMock = renderPrivacy(user({ phone_verified: true, phone_number: '+99900000000' }), (url, init) => {
      if (url.endsWith('/api/v1/account/deletion-requests')) {
        if (init?.method === 'POST') return new Response(null, { status: 202 })
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    await screen.findByRole('heading', { name: 'Privacy & data' })
    const deleteButton = screen.getByRole('button', { name: 'Delete my account' })
    expect(deleteButton).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /I understand sign-in will be removed immediately/ }))
    expect(deleteButton).toBeEnabled()
    fireEvent.click(deleteButton)
    expect(await screen.findByRole('heading', { name: 'Confirm your identity' })).toBeInTheDocument()
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/api/v1/account/deletion-requests'))).toBe(false)

    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Confirm identity' }))

    await waitFor(() => expect(window.location.pathname).toBe('/app/sign-in'))
    expect(window.location.search).toBe('?deleted=1')
    const deletionCall = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/api/v1/account/deletion-requests'))
    expect(JSON.parse(String((deletionCall?.[1] as RequestInit).body))).toEqual({
      confirm: true,
      id_token: 'fresh-id-token',
    })
    expect(mocks.signOutFirebase).toHaveBeenCalled()
    expect(window.location.href).not.toContain('fresh-id-token')
    expect(window.sessionStorage.length).toBe(0)
  })

  it('asks for reauthentication after a 401 reauth_required and retries deletion', async () => {
    let deletionAttempts = 0
    renderPrivacy(user({ phone_verified: true, phone_number: '+99900000000' }), (url, init) => {
      if (url.endsWith('/api/v1/account/deletion-requests') && init?.method === 'POST') {
        deletionAttempts += 1
        if (deletionAttempts === 1) {
          return json({ error: { code: 'reauth_required', message: 'recent authentication is required' } }, 401)
        }
        return new Response(null, { status: 202 })
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    await screen.findByRole('heading', { name: 'Privacy & data' })
    fireEvent.click(screen.getByRole('checkbox', { name: /I understand sign-in will be removed immediately/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Delete my account' }))
    expect(await screen.findByRole('heading', { name: 'Confirm your identity' })).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Confirm identity' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/sign-in'))
    expect(deletionAttempts).toBe(2)
  })

  it('downloads a confirmed reauthenticated export without storing it', async () => {
    const createObjectURL = vi.fn(() => 'blob:export')
    const revokeObjectURL = vi.fn()
    Object.defineProperty(URL, 'createObjectURL', { value: createObjectURL, configurable: true })
    Object.defineProperty(URL, 'revokeObjectURL', { value: revokeObjectURL, configurable: true })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined)
    const fetchMock = renderPrivacy(user({ phone_verified: true, phone_number: '+99900000000' }), (url, init) => {
      if (url.endsWith('/api/v1/account/exports') && init?.method === 'POST') {
        return new Response('{"format_version":"1"}', { status: 200, headers: { 'Content-Type': 'application/json' } })
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    await screen.findByRole('heading', { name: 'Download my data' })
    const exportButton = screen.getByRole('button', { name: 'Download my data' })
    expect(exportButton).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: /I understand the download contains my personal data/ }))
    expect(exportButton).toBeEnabled()
    fireEvent.click(exportButton)
    expect(await screen.findByRole('heading', { name: 'Confirm your identity' })).toBeInTheDocument()
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/api/v1/account/exports'))).toBe(false)

    mocks.currentFirebaseUser.mockReturnValue(firebaseUser)
    fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'password123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Confirm identity' }))

    await waitFor(() => expect(createObjectURL).toHaveBeenCalled())
    const exportCall = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/api/v1/account/exports'))
    expect(JSON.parse(String((exportCall?.[1] as RequestInit).body))).toEqual({
      confirm: true,
      id_token: 'fresh-id-token',
    })
    expect(click).toHaveBeenCalled()
    expect(revokeObjectURL).toHaveBeenCalled()
    expect(window.localStorage.length).toBe(0)
    expect(window.sessionStorage.length).toBe(0)
    expect(window.location.href).not.toContain('fresh-id-token')
    expect(mocks.trackConsentEvent).not.toHaveBeenCalled()
    click.mockRestore()
  })

  it('refreshes config and consents after a legal acceptance conflict, then accepts again only on a new click', async () => {
    const initial = { ...consents, up_to_date: false }
    const updated: ConsentsResponse = {
      ...consents,
      current: [
        { ...config.legal.required[0], version: 'v3' },
        config.legal.required[1],
      ],
      up_to_date: false,
    }
    const accepted: ConsentsResponse = {
      ...updated,
      accepted: [
        { document_id: 'privacy', version: 'v3', effective_date: '2026-12-18', locale: 'en', accepted_at: '2026-12-18T11:00:00Z' },
        consents.accepted[1],
      ],
      up_to_date: true,
    }
    let configCalls = 0
    let consentsCalls = 0
    let acceptCalls = 0
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/public/client-config')) {
        configCalls += 1
        return json(config)
      }
      if (url.endsWith('/api/v1/auth/me')) {
        return json({ user: user({ phone_verified: true, phone_number: '+99900000000' }) })
      }
      if (url.endsWith('/api/v1/account/consents') && (init?.method ?? 'GET') === 'GET') {
        consentsCalls += 1
        return json(consentsCalls === 1 ? initial : updated)
      }
      if (url.endsWith('/api/v1/account/legal-acceptances')) {
        acceptCalls += 1
        return acceptCalls === 1
          ? json({ error: { code: 'consent_required', message: 'current legal terms must be accepted' } }, 409)
          : json(accepted)
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    window.history.replaceState({}, '', '/app/privacy')
    render(
      <AuthProvider>
        <RouterProvider>
          <I18nProvider serverLocales={config.locales}>
            <PrivacyPage />
          </I18nProvider>
        </RouterProvider>
      </AuthProvider>,
    )
    await screen.findByText('Current legal versions still need acceptance.')
    fireEvent.click(screen.getByRole('button', { name: 'Accept current versions' }))

    await waitFor(() => expect(screen.getByText(/Privacy · Version v3/)).toBeInTheDocument())
    expect(configCalls).toBe(2)
    expect(consentsCalls).toBe(2)
    expect(acceptCalls).toBe(1)
    expect(screen.getByRole('button', { name: 'Accept current versions' })).toBeEnabled()
    expect(screen.queryByText('Current legal versions are accepted.')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Accept current versions' }))
    await screen.findByText('Current legal versions are accepted.')
    expect(acceptCalls).toBe(2)
    const acceptanceCalls = fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/account/legal-acceptances'))
    expect(JSON.parse(String((acceptanceCalls[1]?.[1] as RequestInit).body))).toEqual({
      accepted_legal: [
        { document_id: 'privacy', version: 'v3' },
        { document_id: 'terms', version: 'v1' },
      ],
    })
  })
  it('links every public legal document for the current locale', async () => {
    renderPrivacy(user({ phone_verified: true, phone_number: '+99900000000' }), () => json({}))
    await screen.findByRole('heading', { name: 'Privacy & data' })
    for (const [label, path] of [
      ['Privacy notice', '/en/legal/privacy'],
      ['Terms of service', '/en/legal/terms'],
      ['Cookie policy', '/en/legal/cookies'],
      ['Imprint', '/en/legal/imprint'],
      ['Subprocessors', '/en/legal/subprocessors'],
    ]) {
      expect(screen.getByRole('link', { name: label })).toHaveAttribute('href', path)
    }
  })
  it('keeps the provider-first deletion request available when only the export is gated', async () => {
    renderPrivacy(
      user({ phone_verified: true, phone_number: '+99900000000' }),
      () => json({}),
      { ...config, operations: { account_export: false, account_deletion: true, support_intake: false } },
    )
    await screen.findByRole('heading', { name: 'Privacy & data' })
    expect(screen.getByText('Data export is not available in this deployment.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete my account' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Download my data' })).not.toBeInTheDocument()
  })
  it('renders approved unavailable states instead of dead export or deletion controls', async () => {
    renderPrivacy(
      user({ phone_verified: true, phone_number: '+99900000000' }),
      () => json({}),
      { ...config, operations: { account_export: false, account_deletion: false, support_intake: false } },
    )
    await screen.findByRole('heading', { name: 'Privacy & data' })
    expect(screen.getByText('Data export is not available in this deployment.')).toBeInTheDocument()
    expect(screen.getByText('Account deletion is not available in this deployment.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Download my data' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Delete my account' })).not.toBeInTheDocument()
  })
})
