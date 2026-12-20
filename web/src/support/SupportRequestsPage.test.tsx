import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { SupportRequestsPage } from './SupportRequestsPage'

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const request = {
  id: 'request-1',
  receipt_reference: 'SR-synthetic-1',
  category: 'call',
  status: 'received',
  source: 'account',
  message: 'Synthetic support message',
  has_message: true,
  created_at: '2027-01-01T09:00:00Z',
  updated_at: '2027-01-01T09:00:00Z',
}

const notice = {
  version: 'synthetic-provisional-not-production',
  status: 'provisional',
  text: 'Synthetic non-production support notice.',
}

function installFetch(options: { unavailable?: boolean; withNotice?: boolean } = {}) {
  const calls: Array<{ url: string; init?: RequestInit }> = []
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    calls.push({ url, init })
    if (url.endsWith('/api/v1/support/requests')) {
      if (options.unavailable) return json({ error: { code: 'not_found', message: 'not found' } }, 404)
      if (init?.method === 'POST') return json(request, 201)
      if (options.withNotice === false) return json({ requests: [request] })
      return json({ requests: [request], notice })
    }
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
  return { fetchMock, calls }
}

function renderPage() {
  window.history.replaceState({}, '', '/app/support-requests')
  render(
    <RouterProvider>
      <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
        <SupportRequestsPage />
      </I18nProvider>
    </RouterProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('SupportRequestsPage', () => {
  it('submits a bounded optional message and shows the durable receipt', async () => {
    const { fetchMock, calls } = installFetch()
    vi.stubGlobal('fetch', fetchMock)
    renderPage()
    await waitFor(() => expect(screen.getByText('SR-synthetic-1')).toBeInTheDocument())
    expect(screen.getByText('Synthetic support message')).toBeInTheDocument()
    expect(screen.getByRole('note')).toHaveTextContent('Synthetic non-production support notice.')
    expect(screen.getByRole('note')).toHaveAttribute('data-notice-status', 'provisional')
    fireEvent.change(screen.getByLabelText('Category'), { target: { value: 'privacy' } })
    fireEvent.change(screen.getByLabelText('Message (optional)'), { target: { value: 'Synthetic support message' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send request' }))
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('SR-synthetic-1'))
    const post = calls.find((call) => call.init?.method === 'POST')
    expect(post).toBeTruthy()
    const body = JSON.parse(String(post?.init?.body)) as {
      category: string
      message: string
      idempotency_key: string
    }
    expect(body.category).toBe('privacy')
    expect(body.message).toBe('Synthetic support message')
    expect(body.idempotency_key).toBeTruthy()
    expect(JSON.stringify({ ...localStorage })).not.toContain('Synthetic support message')
    expect(JSON.stringify({ ...sessionStorage })).not.toContain('Synthetic support message')
  })

  it('shows no built-in customer notice when the server has no versioned artifact', async () => {
    const { fetchMock } = installFetch({ withNotice: false })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()
    await waitFor(() => expect(screen.getByText('SR-synthetic-1')).toBeInTheDocument())
    expect(screen.queryByRole('note')).not.toBeInTheDocument()
  })

  it('shows a safe unavailable state when support is disabled', async () => {
    const { fetchMock } = installFetch({ unavailable: true })
    vi.stubGlobal('fetch', fetchMock)
    renderPage()
    await waitFor(() => expect(screen.getByText('Support is not available for this account.')).toBeInTheDocument())
    expect(screen.queryByRole('button', { name: 'Send request' })).not.toBeInTheDocument()
  })
})
