import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { testUser } from '../test/fixtures'
import type { PublicClientConfig, User } from '../types'
import { Dashboard } from './Dashboard'

const mocks = vi.hoisted(() => ({
  initializeFirebase: vi.fn(),
  signOutFirebase: vi.fn(),
}))

vi.mock('../auth/firebase', () => ({
  initializeFirebase: mocks.initializeFirebase,
  signOutFirebase: mocks.signOutFirebase,
}))

function makeConfig(testPhoneFallback = false): PublicClientConfig {
  return {
    locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
    default_locale: 'en',
    auth: {
      mode: 'firebase',
      available: true,
      methods: ['password', 'phone'],
      firebase: { project_id: 'demo', api_key: 'public-key', auth_domain: 'demo.test', app_id: 'app-id', emulator_host: null },
      ...(testPhoneFallback ? { test_phone_fallback: true } : {}),
    },
    legal: { ready: true, required: [] },
    analytics: { provider: 'off', measurement_id: '' },
  }
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

type Routes = Record<string, () => Response | Promise<Response>>

function renderDashboard(accountUser: User, routes: Routes, config = makeConfig()) {
  window.history.replaceState({}, '', '/app/')
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) return json(config)
    if (url.endsWith('/api/v1/auth/me')) return json({ user: accountUser })
    for (const [path, handler] of Object.entries(routes)) {
      if (url.includes(path)) return handler()
    }
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          <Dashboard />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
  return fetchMock
}

const emptyRoutes: Routes = {
  '/api/v1/credits/balance': () => json({ available: 0, reserved: 0, lots: [] }),
  '/api/v1/credits/purchases': () => json([]),
  '/api/v1/call-requests': () => json([]),
  '/api/v1/appointments': () => json([]),
  '/api/v1/notifications': () => json({ notifications: [] }),
}

const futureDate = new Date(Date.now() + 3 * 86_400_000).toISOString()
const laterDate = new Date(Date.now() + 30 * 86_400_000).toISOString()

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
})

describe('Dashboard', () => {
  it('loads sections independently and gates phone-protected APIs behind Account', async () => {
    const fetchMock = renderDashboard(
      { ...testUser, phone_verified: false },
      {
        ...emptyRoutes,
        '/api/v1/credits/balance': () =>
          json({ available: 5, reserved: 1, lots: [{ id: 'lot-1', available: 5, expires_at: futureDate }] }),
      },
    )
    expect(await screen.findByRole('heading', { name: 'Overview' })).toBeInTheDocument()
    expect(screen.getByText('Signed in as user@example.test')).toBeInTheDocument()
    expect(await screen.findByText('5')).toBeInTheDocument()
    expect(screen.getAllByText('Verify your phone to see call requests, appointments and call cards.').length).toBe(2)
    expect(screen.getAllByRole('link', { name: 'Verify your phone' }).length).toBeGreaterThanOrEqual(2)
    expect(screen.getByRole('link', { name: 'Find a practice' })).toHaveAttribute('href', '/app/search')
    expect(screen.getByRole('link', { name: 'New call card' })).toHaveAttribute('href', '/app/call-cards/new')
    expect(screen.getByRole('link', { name: 'Buy credits' })).toHaveAttribute('href', '/app/credits')
    await waitFor(() =>
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/api/v1/credits/purchases'))).toBe(true),
    )
    const urls = fetchMock.mock.calls.map(([url]) => String(url))
    expect(urls.some((url) => url.includes('/api/v1/call-requests'))).toBe(false)
    expect(urls.some((url) => url.includes('/api/v1/appointments'))).toBe(false)
  })

  it('renders populated credits, purchases, requests, appointments and unread notifications', async () => {
    const requestID = 'a'.repeat(32)
    renderDashboard(
      { ...testUser, phone_verified: true, phone_number: '+99900000000' },
      {
        '/api/v1/credits/balance': () =>
          json({
            available: 7,
            reserved: 1,
            lots: [
              { id: 'lot-late', available: 2, expires_at: laterDate },
              { id: 'lot-soon', available: 5, expires_at: futureDate },
            ],
          }),
        '/api/v1/credits/purchases': () =>
          json([
            {
              id: 'purchase-1',
              status: 'paid',
              offer_id: 'pack-1',
              offer_version: '1',
              market_id: 'at-vienna',
              market_timezone: 'Europe/Vienna',
              credits: 5,
              validity_months: 6,
              price_minor: 1000,
              currency: 'EUR',
              tax_treatment: 'inclusive',
              refunded_amount_minor: 0,
              created_at: futureDate,
              updated_at: futureDate,
            },
          ]),
        '/api/v1/call-requests': () =>
          json([
            {
              id: requestID,
              card_id: 'b'.repeat(32),
              market_id: 'at-vienna',
              target: { mode: 'any_suitable', max_credit_spend: 1 },
              call_language: 'en',
              status: 'scheduled',
              confirmed_at: futureDate,
              created_at: futureDate,
              updated_at: futureDate,
            },
          ]),
        '/api/v1/appointments': () =>
          json([
            {
              id: 'appointment-1',
              request_id: requestID,
              practice_id: 'practice-1',
              practice_name: 'Praxis Test',
              doctor_name: 'Dr Test',
              starts_at: futureDate,
              ends_at: laterDate,
              timezone: 'Europe/Vienna',
              status: 'booked',
              created_at: futureDate,
              updated_at: futureDate,
            },
          ]),
        '/api/v1/notifications': () =>
          json({
            notifications: [
              {
                id: 'notification-1',
                kind: 'call_outcome',
                outcome: 'booked',
                subject_type: 'call_request',
                subject_id: requestID,
                created_at: futureDate,
              },
            ],
          }),
      },
    )
    expect(await screen.findByText('7')).toBeInTheDocument()
    expect(screen.getByText(/Paid/)).toBeInTheDocument()
    expect(screen.getByText('Scheduled')).toBeInTheDocument()
    expect(screen.getByText('Praxis Test')).toBeInTheDocument()
    expect(screen.getByText(/Call request update/)).toBeInTheDocument()
    expect(screen.getAllByRole('link', { name: 'Open request' })[0]).toHaveAttribute(
      'href',
      `/app/requests/${requestID}`,
    )
  })

  it('shows honest empty states', async () => {
    renderDashboard({ ...testUser, phone_verified: true, phone_number: '+99900000000' }, emptyRoutes)
    expect(await screen.findByText('No purchases yet.')).toBeInTheDocument()
    expect(await screen.findByText('No call requests yet.')).toBeInTheDocument()
    expect(await screen.findByText('No upcoming appointments.')).toBeInTheDocument()
    expect(await screen.findByText('No unread notifications.')).toBeInTheDocument()
    expect(await screen.findByText('No expiring credits')).toBeInTheDocument()
  })

  it('seeds demo data once per demo user and refreshes the dashboard afterwards', async () => {
    window.sessionStorage.clear()
    let seedCalls = 0
    let requestsAfterSeed = 0
    const config = { ...makeConfig(), demo: { mode: 'mock' as const } }
    const fetchMock = renderDashboard(
      { ...testUser, phone_verified: true, phone_number: '+99900000000' },
      {
        ...emptyRoutes,
        '/api/v1/demo/seed': () => {
          seedCalls += 1
          if (seedCalls > 1) requestsAfterSeed += 1
          return json({ request_id: 'r'.repeat(32), already_seeded: false })
        },
      },
      config,
    )
    expect(await screen.findByRole('heading', { name: 'Overview' })).toBeInTheDocument()
    await waitFor(() => expect(seedCalls).toBe(1))
    await waitFor(() =>
      expect(fetchMock.mock.calls.filter(([url]) => String(url).includes('/api/v1/call-requests')).length).toBeGreaterThanOrEqual(2),
    )
    expect(requestsAfterSeed).toBe(0)
    // A remount in the same browser session does not seed again.
    document.body.innerHTML = ''
    render(
      <AuthProvider>
        <RouterProvider>
          <I18nProvider serverLocales={config.locales}>
            <Dashboard />
          </I18nProvider>
        </RouterProvider>
      </AuthProvider>,
    )
    await waitFor(() => expect(seedCalls).toBe(1))
  })

  it('shows a retryable non-blocking notice when the demo seed fails', async () => {
    window.sessionStorage.clear()
    let seedCalls = 0
    const config = { ...makeConfig(), demo: { mode: 'mock' as const } }
    renderDashboard(
      { ...testUser, phone_verified: true, phone_number: '+99900000000' },
      {
        ...emptyRoutes,
        '/api/v1/demo/seed': () => {
          seedCalls += 1
          return seedCalls === 1
            ? json({ error: { code: 'demo_seed_failed', message: 'try again' } }, 503)
            : json({ request_id: 'r'.repeat(32), already_seeded: true })
        },
        '/api/v1/credits/balance': () => json({ available: 5, reserved: 0, lots: [] }),
      },
      config,
    )
    expect(await screen.findByTestId('demo-seed-error')).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Overview' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(seedCalls).toBe(2))
    await waitFor(() => expect(screen.queryByTestId('demo-seed-error')).not.toBeInTheDocument())
  })

  it('does not call the demo seed without the shared phone gate', async () => {
    window.sessionStorage.clear()
    const config = { ...makeConfig(), demo: { mode: 'mock' as const } }
    const fetchMock = renderDashboard(
      { ...testUser, phone_verified: false, phone_number: '+99900000000' },
      emptyRoutes,
      config,
    )
    expect(await screen.findByTestId('demo-seed-phone')).toBeInTheDocument()
    await waitFor(() =>
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/api/v1/call-requests'))).toBe(false),
    )
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/api/v1/demo/seed'))).toBe(false)
  })

  it('keeps other sections when one API fails and retries only that section', async () => {
    let balanceCalls = 0
    renderDashboard(
      { ...testUser, phone_verified: true, phone_number: '+99900000000' },
      {
        ...emptyRoutes,
        '/api/v1/credits/balance': () => {
          balanceCalls += 1
          return balanceCalls === 1
            ? json({ error: { code: 'internal', message: 'boom' } }, 500)
            : json({ available: 4, reserved: 0, lots: [] })
        },
        '/api/v1/credits/purchases': () =>
          json([
            {
              id: 'purchase-2',
              status: 'paid',
              offer_id: 'pack-1',
              offer_version: '1',
              market_id: 'at-vienna',
              market_timezone: 'Europe/Vienna',
              credits: 4,
              validity_months: 6,
              price_minor: 800,
              currency: 'EUR',
              tax_treatment: 'inclusive',
              refunded_amount_minor: 0,
              created_at: futureDate,
              updated_at: futureDate,
            },
          ]),
      },
    )
    expect(await screen.findByText('Credits could not be loaded.')).toBeInTheDocument()
    expect(screen.getByText(/Paid/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('4')).toBeInTheDocument()
    expect(balanceCalls).toBe(2)
  })

  it('shows loading states while an API is pending', async () => {
    let resolveBalance: (response: Response) => void = () => undefined
    const pendingBalance = new Promise<Response>((resolve) => {
      resolveBalance = resolve
    })
    renderDashboard(
      { ...testUser, phone_verified: true, phone_number: '+99900000000' },
      {
        ...emptyRoutes,
        '/api/v1/credits/balance': () => pendingBalance,
      },
    )
    await screen.findByRole('heading', { name: 'Overview' })
    expect((await screen.findAllByText('Loading…')).length).toBeGreaterThan(0)
    resolveBalance(json({ available: 2, reserved: 0, lots: [] }))
    expect(await screen.findByText('2')).toBeInTheDocument()
  })

  it('accepts a test-verified phone only while the fallback flag is exposed', async () => {
    const fallbackUser = {
      ...testUser,
      phone_verified: false,
      phone_number: '+99900000000',
      phone_test_verified: true,
    }
    const fetchMock = renderDashboard(fallbackUser, emptyRoutes, makeConfig(true))
    expect(await screen.findByText('No call requests yet.')).toBeInTheDocument()
    expect(await screen.findByText('No upcoming appointments.')).toBeInTheDocument()
    expect(screen.getAllByText(/Test mode — no SMS was sent/).length).toBeGreaterThan(0)
    await waitFor(() =>
      expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/api/v1/call-requests'))).toBe(true),
    )
  })

  it('shows the verify-email prompt for an unverified address', async () => {
    renderDashboard({ ...testUser, email_verified: false, phone_verified: true }, emptyRoutes)
    expect(await screen.findByText('Verify your email to keep notifications reliable.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Verify your email' })).toHaveAttribute('href', '/app/verify-email')
  })
})
