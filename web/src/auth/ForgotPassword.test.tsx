import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from './AuthProvider'
import { ForgotPassword } from './ForgotPassword'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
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
  firebaseErrorCode: vi.fn(() => ''),
  sendPasswordResetFor: vi.fn(),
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
  firebaseErrorCode: mocks.firebaseErrorCode,
  sendPasswordResetFor: mocks.sendPasswordResetFor,
  phoneSendFailure: vi.fn(() => null),
  phoneSendFailureMessage: vi.fn(() => 'Safe auth error'),
}))

const config: PublicClientConfig = {
  locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
  default_locale: 'en',
  auth: {
    mode: 'firebase',
    available: true,
    methods: ['password'],
    firebase: { project_id: 'demo', api_key: 'public-key', auth_domain: 'demo.test', app_id: 'app-id', emulator_host: null },
  },
  legal: { ready: true, required: [] },
  analytics: { provider: 'off', measurement_id: '' },
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function renderForgotPassword() {
  window.history.replaceState({}, '', '/app/forgot-password')
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/public/client-config')) return json(config)
      if (url.endsWith('/api/v1/auth/me')) {
        return json({ error: { code: 'unauthorized', message: 'session required' } }, 401)
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    }),
  )
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          <ForgotPassword />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
}

beforeEach(() => {
  mocks.firebaseErrorCode.mockReturnValue('')
  mocks.firebaseErrorMessage.mockReturnValue('Safe auth error')
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
})

describe('ForgotPassword', () => {
  it('sends a reset email with a same-origin sign-in continue URL and a generic success message', async () => {
    renderForgotPassword()
    await screen.findByRole('heading', { name: 'Forgot password?' })
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'user@example.test' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send reset email' }))
    await waitFor(() => expect(mocks.sendPasswordResetFor).toHaveBeenCalled())
    expect(mocks.sendPasswordResetFor).toHaveBeenCalledWith(
      'user@example.test',
      `${window.location.origin}/app/sign-in`,
    )
    expect(
      await screen.findByText(
        'If an account exists for that email address, a password reset email is on its way. Check your inbox.',
      ),
    ).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('shows the same success message for an unknown account', async () => {
    mocks.sendPasswordResetFor.mockRejectedValueOnce({ code: 'auth/user-not-found' })
    mocks.firebaseErrorCode.mockReturnValue('auth/user-not-found')
    renderForgotPassword()
    await screen.findByRole('heading', { name: 'Forgot password?' })
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'missing@example.test' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send reset email' }))
    expect(
      await screen.findByText(
        'If an account exists for that email address, a password reset email is on its way. Check your inbox.',
      ),
    ).toBeInTheDocument()
  })

  it('maps a rate-limit failure without revealing account existence', async () => {
    mocks.sendPasswordResetFor.mockRejectedValueOnce({ code: 'auth/too-many-requests' })
    mocks.firebaseErrorCode.mockReturnValue('auth/too-many-requests')
    mocks.firebaseErrorMessage.mockReturnValue('Too many attempts. Try again later.')
    renderForgotPassword()
    await screen.findByRole('heading', { name: 'Forgot password?' })
    fireEvent.change(screen.getByLabelText('Email'), { target: { value: 'user@example.test' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send reset email' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Too many attempts. Try again later.')
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })
})
