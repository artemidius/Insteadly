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
      return json({ role: 'privacy_admin', grants: [grant, transcriptGrant] })
    }
    if (url.endsWith('/api/v1/support/call-requests/request-1')) return json(view)
    if (url.endsWith('/api/v1/support/call-requests/request-1/transcript')) {
      return json({ segments: [{ id: 'seg-1', request_id: 'request-1', call_id: 'call-1', seq: 1, speaker: 'assistant', original_text: 'Synthetic transcript line', original_language: 'de', translation_state: 'ready', occurred_at: '2027-01-01T09:00:00Z', created_at: '2027-01-01T09:00:00Z' }] })
    }
    if (url.includes('/api/v1/support/audit')) {
      return json({ events: [{ id: 'audit-1', occurred_at: '2027-01-01T09:00:00Z', actor_kind: 'operator', actor_role: 'privacy_admin', action: 'support.grant.create', outcome: 'allowed', reason_code: 'grant_created' }] })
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
