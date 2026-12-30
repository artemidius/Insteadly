import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { api } from '../api'
import { testUser } from '../test/fixtures'
import { AuthProvider, useAuth } from './AuthProvider'

vi.mock('./firebase', () => ({
  initializeFirebase: vi.fn(),
  signOutFirebase: vi.fn(),
}))

const config = {
  locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
  default_locale: 'en',
  auth: {
    mode: 'firebase',
    available: true,
    methods: ['password'],
    firebase: { project_id: 'demo', api_key: 'key', auth_domain: 'demo.test', app_id: 'app', emulator_host: null },
  },
  legal: { ready: true, required: [] },
  analytics: { provider: 'off', measurement_id: '' },
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function Probe() {
  const { user, loading, suspended } = useAuth()
  return (
    <div>
      <span data-testid="user">{loading ? 'loading' : user ? user.email : 'signed-out'}</span>
      <span data-testid="suspended">{suspended ? 'suspended' : 'active'}</span>
      <button type="button" onClick={() => void api.creditBalance().catch(() => undefined)}>
        call api
      </button>
    </div>
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState({}, '', '/')
})

describe('AuthProvider session handling', () => {
  it('clears the stale user when an authenticated API returns 401 unauthorized', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString()
        if (url.endsWith('/api/v1/public/client-config')) return json(config)
        if (url.endsWith('/api/v1/auth/me')) return json({ user: testUser })
        if (url.endsWith('/api/v1/credits/balance')) {
          return json({ error: { code: 'unauthorized', message: 'a valid session is required' } }, 401)
        }
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      }),
    )
    render(
      <AuthProvider>
        <Probe />
      </AuthProvider>,
    )
    await waitFor(() => expect(screen.getByTestId('user')).toHaveTextContent('user@example.test'))
    fireEvent.click(screen.getByRole('button', { name: 'call api' }))
    await waitFor(() => expect(screen.getByTestId('user')).toHaveTextContent('signed-out'))
    expect(screen.getByTestId('suspended')).toHaveTextContent('active')
    expect(window.location.pathname).toBe('/')
  })

  it('clears the user and records the dedicated suspended state from /me', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === 'string' ? input : input.toString()
        if (url.endsWith('/api/v1/public/client-config')) return json(config)
        if (url.endsWith('/api/v1/auth/me')) {
          return json({ error: { code: 'account_suspended', message: 'account access is suspended' } }, 403)
        }
        return json({ error: { code: 'not_found', message: 'missing' } }, 404)
      }),
    )
    render(
      <AuthProvider>
        <Probe />
      </AuthProvider>,
    )
    await waitFor(() => expect(screen.getByTestId('user')).toHaveTextContent('signed-out'))
    expect(screen.getByTestId('suspended')).toHaveTextContent('suspended')
  })
})
