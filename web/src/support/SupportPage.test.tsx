import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { SupportPage } from './SupportPage'

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const grant = {
  id: 'grant-1',
  subject_type: 'call_request',
  subject_id: 'request-1',
  scope: 'metadata',
  ticket_ref: 'ticket-1',
  reason: 'synthetic support reason',
  created_at: '2027-01-01T09:00:00Z',
  expires_at: '2027-01-01T10:00:00Z',
}

const transcriptGrant = { ...grant, id: 'grant-2', scope: 'transcript' }
const requestGrant = {
  ...grant,
  id: 'grant-3',
  subject_type: 'support_request',
  subject_id: 'request-2',
  scope: 'message',
}
const queueRequest = {
  id: 'request-2',
  receipt_reference: 'SR-synthetic-receipt',
  category: 'call',
  status: 'received',
  source: 'account',
  has_message: true,
  created_at: '2027-01-01T09:00:00Z',
  updated_at: '2027-01-01T09:00:00Z',
}
const queueRequestB = {
  ...queueRequest,
  id: 'request-3',
  receipt_reference: 'SR-synthetic-receipt-b',
}
const requestGrantB = { ...requestGrant, id: 'grant-4', subject_id: 'request-3' }

const view = {
  id: 'request-1',
  status: 'completed',
  outcome: 'booked',
  attempts: [],
  credits_reserved: 0,
  credits_consumed: 0,
  transcript_segments: 2,
}

function installFetch(options: { unavailable?: boolean } = {}) {
  return vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/support/me')) {
      if (options.unavailable) return json({ error: { code: 'not_found', message: 'not found' } }, 404)
      return json({ role: 'privacy_admin', grants: [grant, transcriptGrant, requestGrant] })
    }
    if (url.endsWith('/api/v1/support/call-requests/request-1')) return json(view)
    if (url.endsWith('/api/v1/support/call-requests/request-1/transcript')) {
      return json({ segments: [{ id: 'seg-1', request_id: 'request-1', call_id: 'call-1', seq: 1, speaker: 'assistant', original_text: 'Synthetic transcript line', original_language: 'de', translation_state: 'ready', occurred_at: '2027-01-01T09:00:00Z', created_at: '2027-01-01T09:00:00Z' }] })
    }
    if (url.endsWith('/api/v1/support/queue') || url.includes('/api/v1/support/queue?')) {
      return json({ requests: [queueRequest], next_cursor: '' })
    }
    if (url.endsWith('/api/v1/support/queue/request-2')) return json(queueRequest)
    if (url.endsWith('/api/v1/support/queue/request-2/message')) {
      return json({ id: 'request-2', message: 'Synthetic request message', has_message: true })
    }
    if (url.endsWith('/api/v1/support/queue/request-2/status')) {
      return json({ ...queueRequest, status: 'resolved', last_reason_code: 'handled' })
    }
    if (url.includes('/api/v1/support/audit')) {
      return json({ events: [{ id: 'audit-1', occurred_at: '2027-01-01T09:00:00Z', actor_kind: 'operator', actor_role: 'privacy_admin', action: 'support.grant.create', outcome: 'allowed', reason_code: 'grant_created' }] })
    }
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
}

function installTwoRequestFetch(options: { expiredGrantForB?: boolean } = {}) {
  return vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/support/me')) {
      const grantForB = options.expiredGrantForB
        ? { ...requestGrantB, expires_at: '2020-01-01T00:00:00Z' }
        : requestGrantB
      return json({ role: 'privacy_admin', grants: [requestGrant, grantForB] })
    }
    if (url.endsWith('/api/v1/support/queue') || url.includes('/api/v1/support/queue?')) {
      return json({ requests: [queueRequest, queueRequestB], next_cursor: '' })
    }
    if (url.endsWith('/api/v1/support/queue/request-2')) return json(queueRequest)
    if (url.endsWith('/api/v1/support/queue/request-2/message')) {
      return json({ id: 'request-2', message: 'Synthetic request message A', has_message: true })
    }
    if (url.endsWith('/api/v1/support/queue/request-3')) return json(queueRequestB)
    if (url.endsWith('/api/v1/support/queue/request-3/message')) {
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    }
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
}

function renderPage() {
  window.history.replaceState({}, '', '/app/support')
  render(
    <RouterProvider>
      <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
        <SupportPage />
      </I18nProvider>
    </RouterProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('SupportPage', () => {
  it('shows a safe unavailable view for non-staff accounts', async () => {
    vi.stubGlobal('fetch', installFetch({ unavailable: true }))
    renderPage()
    await waitFor(() => expect(screen.getByText('Support is not available for this account.')).toBeInTheDocument())
  })

  it('opens a granted subject explicitly and fetches transcript only on request', async () => {
    const fetchMock = installFetch()
    vi.stubGlobal('fetch', fetchMock)
    renderPage()
    await waitFor(() => expect(screen.getByText('Your active grants')).toBeInTheDocument())
    const openButtons = screen.getAllByRole('button', { name: 'Open' })
    fireEvent.click(openButtons[1])
    await waitFor(() => expect(screen.getByText('request-1')).toBeInTheDocument())
    const transcriptCallsBefore = fetchMock.mock.calls.filter(([url]) => String(url).includes('/transcript')).length
    expect(transcriptCallsBefore).toBe(0)
    const transcriptButtons = screen.getAllByRole('button', { name: 'View transcript' })
    fireEvent.click(transcriptButtons[0])
    await waitFor(() => expect(screen.getByText('Synthetic transcript line')).toBeInTheDocument())
  })

  it('loads queue metadata and reads request content only through a scoped grant', async () => {
    vi.stubGlobal('fetch', installFetch())
    renderPage()
    await waitFor(() => expect(screen.getByText('Your active grants')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Load queue' }))
    await waitFor(() => expect(screen.getByText('SR-synthetic-receipt')).toBeInTheDocument())
    expect(screen.queryByText('Synthetic request message')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Open request' }))
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Request details' })).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'View message' }))
    await waitFor(() => expect(screen.getByText('Synthetic request message')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Mark resolved' }))
    await waitFor(() => expect(screen.getAllByText('resolved').length).toBeGreaterThan(0))
    expect(JSON.stringify({ ...localStorage })).not.toContain('Synthetic request message')
    expect(JSON.stringify({ ...sessionStorage })).not.toContain('Synthetic request message')
  })

  it('clears a previous request message when switching to another grant subject', async () => {
    vi.stubGlobal('fetch', installFetch())
    renderPage()
    await waitFor(() => expect(screen.getByText('Your active grants')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Load queue' }))
    await waitFor(() => expect(screen.getByText('SR-synthetic-receipt')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Open request' }))
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Request details' })).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'View message' }))
    await waitFor(() => expect(screen.getByText('Synthetic request message')).toBeInTheDocument())
    fireEvent.click(screen.getAllByRole('button', { name: 'Open' })[0])
    await waitFor(() => expect(screen.getByText('request-1')).toBeInTheDocument())
    expect(screen.queryByText('Synthetic request message')).not.toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Request details' })).not.toBeInTheDocument()
  })

  it('does not show A message under B when B message fetch fails', async () => {
    vi.stubGlobal('fetch', installTwoRequestFetch())
    renderPage()
    await waitFor(() => expect(screen.getByText('Your active grants')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Load queue' }))
    await waitFor(() => expect(screen.getByText('SR-synthetic-receipt')).toBeInTheDocument())
    const openRequestButtons = () => screen.getAllByRole('button', { name: 'Open request' })
    fireEvent.click(openRequestButtons()[0])
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Request details' })).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'View message' }))
    await waitFor(() => expect(screen.getByText('Synthetic request message A')).toBeInTheDocument())
    fireEvent.click(openRequestButtons()[1])
    await waitFor(() => expect(screen.getAllByText('SR-synthetic-receipt-b').length).toBeGreaterThan(0))
    expect(screen.queryByText('Synthetic request message A')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'View message' }))
    await waitFor(() => expect(screen.getByRole('alert')).toBeInTheDocument())
    expect(screen.queryByText('Synthetic request message A')).not.toBeInTheDocument()
  })

  it('does not render message controls or content for an expired message grant', async () => {
    vi.stubGlobal('fetch', installTwoRequestFetch({ expiredGrantForB: true }))
    renderPage()
    await waitFor(() => expect(screen.getByText('Your active grants')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Load queue' }))
    await waitFor(() => expect(screen.getByText('SR-synthetic-receipt')).toBeInTheDocument())
    fireEvent.click(screen.getAllByRole('button', { name: 'Open request' })[1])
    await waitFor(() => expect(screen.getAllByText('SR-synthetic-receipt-b').length).toBeGreaterThan(0))
    expect(screen.queryByRole('button', { name: 'View message' })).not.toBeInTheDocument()
  })

  it('loads the audit only when a privacy admin asks and never stores content locally', async () => {
    vi.stubGlobal('fetch', installFetch())
    renderPage()
    await waitFor(() => expect(screen.getByText('Operator audit')).toBeInTheDocument())
    fireEvent.click(screen.getByRole('button', { name: 'Load audit' }))
    await waitFor(() => expect(screen.getByText('support.grant.create')).toBeInTheDocument())
    expect(JSON.stringify({ ...localStorage })).not.toContain('Synthetic transcript line')
    expect(JSON.stringify({ ...sessionStorage })).not.toContain('Synthetic transcript line')
  })
})
