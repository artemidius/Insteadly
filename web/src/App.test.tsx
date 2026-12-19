import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import App from './App'
import { AuthProvider } from './auth/AuthProvider'
import { testUser } from './test/fixtures'
import type { PublicClientConfig } from './types'

function config(mode: 'off' | 'cookie' | 'firebase', available = false): PublicClientConfig {
  return {
    locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
    default_locale: 'en',
    auth: {
      mode,
      available,
      methods: mode === 'off' ? [] : ['password'],
      firebase:
        mode === 'firebase' && available
          ? { project_id: 'demo', api_key: 'key', auth_domain: 'demo.test', app_id: 'app', emulator_host: null }
          : undefined,
    },
    legal: { ready: false, required: [] },
    analytics: { provider: 'off', measurement_id: '' },
  }
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function installFetch(route: { config: PublicClientConfig; me?: 'user' | 'none'; orders?: unknown[] }) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) return json(route.config)
    if (url.endsWith('/api/v1/auth/me')) {
      return route.me === 'user'
        ? json({ user: testUser })
        : json({ error: { code: 'unauthorized', message: 'a valid session is required' } }, 401)
    }
    if (url.endsWith('/api/v1/orders')) return json(route.orders ?? [])
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderAt(path: string) {
  window.history.replaceState({}, '', path)
  render(
    <AuthProvider>
      <App />
    </AuthProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState({}, '', '/')
  window.localStorage.clear()
})

describe('SPA routes and guards', () => {
  it('shows the fail-closed disabled state in off mode instead of a sign-in form', async () => {
    const fetchMock = installFetch({ config: config('off'), me: 'none' })
    renderAt('/app/sign-in')
    expect(await screen.findByRole('heading', { name: 'Sign-in is not available' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Email')).not.toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([input]) => String(input).endsWith('/api/v1/auth/me')),
    ).toBe(false)
  })

  it('never renders the legacy cookie login: it is an explicit fail-closed screen', async () => {
    installFetch({ config: config('cookie', true), me: 'user' })
    renderAt('/dashboard?order=abc')
    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
    expect(await screen.findByRole('heading', { name: 'Firebase sign-in is required' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Email')).not.toBeInTheDocument()
  })

  it.each(['/dashboard', '/dashboard/order/abc', '/orders', '/orders/abc'])('redirects legacy %s to /app/', async (legacy) => {
    installFetch({ config: config('off'), me: 'none' })
    renderAt(legacy)
    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
    expect(window.location.search).toBe('')
  })

  it('sends a signed-in user from sign-in to the allowlisted return path', async () => {
    installFetch({ config: config('cookie', true), me: 'user', orders: [] })
    renderAt('/app/sign-in?return=%2Fdashboard%3Forder%3Dabc')
    await waitFor(() => {
      expect(window.location.pathname).toBe('/dashboard')
      expect(window.location.search).toBe('?order=abc')
    })
  })

  it('ignores an external return path and sends the user to the app root', async () => {
    installFetch({ config: config('cookie', true), me: 'user', orders: [] })
    renderAt('/app/sign-in?return=https%3A%2F%2Fevil.example')
    await waitFor(() => expect(window.location.pathname).toBe('/app/'))
  })

  it('shows a slim not-found page for unknown /app paths', async () => {
    installFetch({ config: config('cookie', true), me: 'none' })
    renderAt('/app/does-not-exist')
    expect(await screen.findByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Back to Insteadly' })).toBeInTheDocument()
  })

  it('moves focus to the route heading after a route change', async () => {
    installFetch({ config: config('off'), me: 'none' })
    renderAt('/app/sign-in')
    const heading = await screen.findByRole('heading', { name: 'Sign-in is not available' })
    await waitFor(() => expect(document.activeElement).toBe(heading))
  })
})
