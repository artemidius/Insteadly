import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { NotificationsPage } from './NotificationsPage'

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const prefs = {
  locale: 'en',
  call_outcomes_email: false,
  call_outcomes_in_app: true,
  credit_expiry_email: false,
  credit_expiry_in_app: true,
  email_available: false,
  reviewed_locales: ['en'],
}

const item = {
  id: 'notice-1',
  kind: 'call_outcome',
  outcome: 'booked',
  subject_type: 'call_request',
  subject_id: 'request-1',
  created_at: '2027-01-01T10:00:00Z',
}

function installFetch(options: { empty?: boolean; fail?: boolean } = {}) {
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.includes('/api/v1/notifications?')) {
      if (options.fail) return json({ error: { code: 'unavailable', message: 'unavailable' } }, 503)
      return json({ notifications: options.empty ? [] : [item] })
    }
    if (url.endsWith('/api/v1/notifications/notice-1/read') && init?.method === 'POST') {
      return new Response(null, { status: 204 })
    }
    if (url.endsWith('/api/v1/account/notification-preferences')) {
      if (init?.method === 'PUT') {
        return json({ ...prefs, ...JSON.parse(String(init.body)), call_outcomes_in_app: false })
      }
      return json(prefs)
    }
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
}

function renderPage() {
  window.history.replaceState({}, '', '/app/notifications')
  render(
    <RouterProvider>
      <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
        <NotificationsPage />
      </I18nProvider>
    </RouterProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('NotificationsPage', () => {
  it('shows the empty state and saves preferences', async () => {
    const fetchMock = installFetch({ empty: true })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()
    await waitFor(() => expect(screen.getByText('No notifications yet.')).toBeInTheDocument())
    expect(screen.getByText(/Email delivery is not enabled/)).toBeInTheDocument()
    fireEvent.click(screen.getAllByLabelText('In app')[0])
    fireEvent.click(screen.getByRole('button', { name: 'Save preferences' }))
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Preferences saved.'))
    const put = fetchMock.mock.calls.find(([, init]) => init?.method === 'PUT')
    expect(put).toBeTruthy()
    const body = JSON.parse(String(put?.[1]?.body))
    expect(body.call_outcomes_in_app).toBe(false)
    expect(body.locale).toBe('en')
  })

  it('marks a notification read and shows the safe outcome category', async () => {
    vi.stubGlobal('fetch', installFetch())
    renderPage()
    await waitFor(() => expect(screen.getByText('Call request update')).toBeInTheDocument())
    expect(screen.getByText('Booked')).toBeInTheDocument()
    expect(screen.getByText('Unread')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Mark as read' }))
    await waitFor(() => expect(screen.getByText('Read')).toBeInTheDocument())
  })

  it('shows a safe error state', async () => {
    vi.stubGlobal('fetch', installFetch({ fail: true }))
    renderPage()
    await waitFor(() => expect(screen.getByRole('alert')).toBeInTheDocument())
  })
})
