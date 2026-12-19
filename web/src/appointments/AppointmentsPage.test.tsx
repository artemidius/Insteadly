import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { AppointmentsPage } from './AppointmentsPage'

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const appointment = {
  id: 'appt-1',
  request_id: 'request-1',
  practice_id: 'practice-1',
  practice_name: 'Synthetic Practice One',
  doctor_name: 'Synthetic Doctor One',
  starts_at: '2027-01-02T09:00:00Z',
  ends_at: '2027-01-02T09:30:00Z',
  timezone: 'Europe/Vienna',
  status: 'booked',
  created_at: '2027-01-01T10:00:00Z',
  updated_at: '2027-01-01T10:00:00Z',
}

function installFetch(options: { empty?: boolean; fail?: boolean } = {}) {
  return vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) {
      return json({
        locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
        default_locale: 'en',
        auth: { mode: 'firebase', available: true, methods: ['password'], firebase: { project_id: 'demo', api_key: 'key', auth_domain: 'demo.test', app_id: 'app', emulator_host: null } },
        legal: { ready: false, required: [] },
        analytics: { provider: 'off', measurement_id: '' },
      })
    }
    if (url.endsWith('/api/v1/auth/me')) {
      return json({ user: { id: 'user1', email: 'user@example.test', email_verified: true, phone_verified: true, created_at: '2026-12-18T09:00:00Z' } })
    }
    if (url.endsWith('/api/v1/appointments')) {
      if (options.fail) return json({ error: { code: 'unavailable', message: 'unavailable' } }, 503)
      return json(options.empty ? [] : [appointment])
    }
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
}

function renderPage() {
  window.history.replaceState({}, '', '/app/appointments')
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
          <AppointmentsPage />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('AppointmentsPage', () => {
  it('renders the empty appointment state', async () => {
    vi.stubGlobal('fetch', installFetch({ empty: true }))
    renderPage()
    await waitFor(() => expect(screen.getByText('No appointments yet.')).toBeInTheDocument())
  })

  it('renders the existing appointment fields', async () => {
    vi.stubGlobal('fetch', installFetch())
    renderPage()
    await waitFor(() => expect(screen.getByText('Synthetic Practice One')).toBeInTheDocument())
    expect(screen.getByText('Synthetic Doctor One')).toBeInTheDocument()
    expect(screen.getByText('Europe/Vienna')).toBeInTheDocument()
    expect(screen.getByText('booked')).toBeInTheDocument()
  })

  it('shows a safe load error', async () => {
    vi.stubGlobal('fetch', installFetch({ fail: true }))
    renderPage()
    await waitFor(() => expect(screen.getByRole('alert')).toBeInTheDocument())
  })
})
