import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import type { CallRequest } from '../types'
import { RequestDetailPage } from './RequestDetailPage'
import { RequestsPage } from './RequestsPage'

class FakeEventSource {
  static instances: FakeEventSource[] = []
  readonly url: string
  closed = false
  private listeners = new Map<string, ((event: Event) => void)[]>()

  constructor(url: string) {
    this.url = url
    FakeEventSource.instances.push(this)
  }

  addEventListener(type: string, listener: EventListenerOrEventListenerObject) {
    const callback =
      typeof listener === 'function' ? listener : (event: Event) => listener.handleEvent(event)
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), callback])
  }

  removeEventListener() {}

  close() {
    this.closed = true
  }

  emit(type: string, data?: unknown) {
    const event = { data: data === undefined ? undefined : JSON.stringify(data) } as MessageEvent
    for (const callback of this.listeners.get(type) ?? []) callback(event as unknown as Event)
  }
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function requestFixture(overrides: Partial<CallRequest> = {}): CallRequest {
  return {
    id: 'r1',
    card_id: 'card1',
    market_id: 'at-vienna',
    locale: 'en',
    target: { mode: 'specific_practice', practice_id: 'p1', max_credit_spend: 1 },
    call_language: 'de',
    status: 'completed',
    confirmed_at: '2026-12-19T09:00:00Z',
    created_at: '2026-12-19T09:00:00Z',
    updated_at: '2026-12-19T09:05:00Z',
    outcome: { kind: 'booked' },
    appointment: {
      id: 'a1',
      request_id: 'r1',
      candidate_id: 'c1',
      practice_id: 'p1',
      practice_name: 'Synthetic Practice One',
      doctor_name: 'Dr Synthetic',
      starts_at: '2026-12-21T09:30:00Z',
      ends_at: '2026-12-21T10:00:00Z',
      timezone: 'Europe/Vienna',
      confirmation_reference: 'CONF-1',
      source_call_id: 'call1',
      status: 'confirmed',
      created_at: '2026-12-19T09:05:00Z',
      updated_at: '2026-12-19T09:05:00Z',
    },
    candidates: [
      {
        id: 'c1',
        request_id: 'r1',
        practice_id: 'p1',
        status: 'booked',
        position: 1,
        created_at: '2026-12-19T09:00:00Z',
        practice_snapshot: {
          id: 'p1',
          market_id: 'at-vienna',
          name: 'Synthetic Practice One',
          phone_e164: '+99900000001',
          address: { line1: '1 Synthetic Street', postal_code: '1010', city: 'Test City', country_code: 'AT' },
          languages: ['de'],
          specialty_codes: ['general_medicine'],
          opening_hours: { timezone: 'Europe/Vienna', days: [] },
          provenance: {} as never,
          verification_status: 'synthetic_fixture',
          synthetic: true,
          version: 1,
          created_at: '2026-12-18T09:00:00Z',
          updated_at: '2026-12-18T09:00:00Z',
        },
      },
    ],
    calls: [
      {
        id: 'call1',
        candidate_id: 'c1',
        practice_id: 'p1',
        number: 1,
        status: 'finished',
        outcome: { kind: 'booked' },
        connected: true,
        started_at: '2026-12-19T09:02:00Z',
        finished_at: '2026-12-19T09:04:00Z',
        dial_practice: {
          id: 'p1',
          market_id: 'at-vienna',
          name: 'Synthetic Practice One',
          phone_e164: '+99900000001',
          address: { line1: '1 Synthetic Street', postal_code: '1010', city: 'Test City', country_code: 'AT' },
          languages: ['de'],
          specialty_codes: ['general_medicine'],
          opening_hours: { timezone: 'Europe/Vienna', days: [] },
          provenance: {} as never,
          verification_status: 'synthetic_fixture',
          synthetic: true,
          version: 1,
          created_at: '2026-12-18T09:00:00Z',
          updated_at: '2026-12-18T09:00:00Z',
        },
      },
    ],
    ...overrides,
  }
}

function installFetch(request: CallRequest | CallRequest[], onCancel: (body: string) => Response) {
  const requests = Array.isArray(request) ? request : [request]
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) {
      return json({
        locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
        default_locale: 'en',
        auth: {
          mode: 'firebase',
          available: true,
          methods: ['password'],
          firebase: { project_id: 'demo', api_key: 'key', auth_domain: 'demo.test', app_id: 'app', emulator_host: null },
        },
        legal: { ready: false, required: [] },
        analytics: { provider: 'off', measurement_id: '' },
      })
    }
    if (url.endsWith('/api/v1/auth/me')) {
      return json({
        user: { id: 'u1', email: 'u@example.test', email_verified: true, phone_verified: true, created_at: '2026-12-18T09:00:00Z' },
      })
    }
    if (url.endsWith('/api/v1/call-requests')) return json(requests)
    if (url.endsWith('/api/v1/call-requests/r1/cancel')) return onCancel(String(init?.body ?? ''))
    if (url.endsWith('/api/v1/call-requests/r1/transcript')) {
      return json({
        request_id: 'r1',
        call_language: 'de',
        locale: 'en',
        generated_at: '2026-12-19T09:04:00Z',
        calls: [],
        segments: [],
        next_seq: 0,
      })
    }
    if (url.endsWith('/api/v1/call-requests/r1')) return json(requests[0])
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderAt(path: string, component: ReactNode) {
  window.history.replaceState({}, '', path)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
          {component}
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
}

beforeEach(() => {
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState({}, '', '/')
})

describe('request pages', () => {
  it('shows safe request statuses, next call time and the credits action', async () => {
    const request = requestFixture({
      status: 'needs_credits',
      outcome: null,
      appointment: null,
      blocked_reason: 'insufficient_credits',
      next_attempt_at: '2026-12-19T10:00:00Z',
    })
    installFetch(request, () => json(request))
    renderAt('/app/requests', <RequestsPage />)
    expect(await screen.findByText('Needs credits')).toBeInTheDocument()
    expect(screen.getByText('Next call time')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Buy call credits' })).toBeInTheDocument()
    expect(screen.getAllByText(/Availability is confirmed by calling/).length).toBeGreaterThan(0)
  })

  it('shows the booked appointment, confirms cancellation with the credit warning and applies SSE updates', async () => {
    const initial = requestFixture({
      status: 'scheduled',
      outcome: null,
      appointment: null,
      calls: [],
    })
    const cancelled = requestFixture({
      status: 'cancelled',
      outcome: null,
      appointment: null,
      calls: [],
      cancelled_at: '2026-12-19T09:10:00Z',
      cancelled_by: 'owner',
    })
    const fetchMock = installFetch(initial, (body) => {
      expect(body).toBe('{}')
      return json(cancelled)
    })
    renderAt('/app/requests/r1', <RequestDetailPage />)
    expect(await screen.findByText('Scheduled')).toBeInTheDocument()
    expect(screen.getByText(/final transcript appears below when captured/)).toBeInTheDocument()
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(2))
    fireEvent.click(screen.getByRole('button', { name: 'Cancel call request' }))
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    expect(screen.getByText(/Before dialing: no call is made/)).toBeInTheDocument()
    expect(screen.getByText(/cancelling consumes the call credit/)).toBeInTheDocument()
    expect(screen.getByText(/A completed request cannot be cancelled/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Yes, cancel request' }))
    await waitFor(() => expect(screen.getAllByText('Cancelled').length).toBeGreaterThan(0))
    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/call-requests/r1/cancel',
        expect.objectContaining({ method: 'POST' }),
      ),
    )
    // The stream applies a later server projection (e.g. asynchronous in-flight cancel).
    act(() => {
      for (const source of FakeEventSource.instances) {
        source.emit('open')
        source.emit('request', requestFixture())
      }
    })
    expect((await screen.findAllByText('Appointment booked')).length).toBeGreaterThan(0)
    expect(screen.getAllByText('Synthetic Practice One').length).toBeGreaterThan(0)
    expect(screen.getByText('Dr Synthetic')).toBeInTheDocument()
    expect(screen.getByText('CONF-1')).toBeInTheDocument()
    expect(screen.getByText('Call history')).toBeInTheDocument()
  })

  it('shows only the active request tab and switches to each group', async () => {
    const upcoming = requestFixture({ id: 'r-upcoming', status: 'confirmed', outcome: null, appointment: null, calls: [], market_id: 'm-upcoming' })
    const done = requestFixture({ id: 'r-done', status: 'completed', outcome: { kind: 'booked' }, market_id: 'm-done' })
    const failed = requestFixture({
      id: 'r-failed',
      status: 'completed',
      outcome: { kind: 'callback_needed' },
      appointment: null,
      calls: [],
      market_id: 'm-failed',
    })
    const canceled = requestFixture({
      id: 'r-canceled',
      status: 'cancelled',
      outcome: null,
      appointment: null,
      calls: [],
      market_id: 'm-canceled',
    })
    installFetch([upcoming, done, failed, canceled], () => json(upcoming))
    renderAt('/app/requests', <RequestsPage />)

    expect(await screen.findByText('m-upcoming')).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Upcoming' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.queryByText('m-done')).not.toBeInTheDocument()
    expect(screen.queryByText('m-failed')).not.toBeInTheDocument()
    expect(screen.queryByText('m-canceled')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('tab', { name: 'Done' }))
    expect(screen.getByText('m-done')).toBeInTheDocument()
    expect(screen.queryByText('m-upcoming')).not.toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Done' })).toHaveAttribute('aria-selected', 'true')

    fireEvent.click(screen.getByRole('tab', { name: 'Failed' }))
    expect(screen.getByText('m-failed')).toBeInTheDocument()
    expect(screen.queryByText('m-done')).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('tab', { name: 'Canceled' }))
    expect(screen.getByText('m-canceled')).toBeInTheDocument()
    expect(screen.queryByText('m-failed')).not.toBeInTheDocument()
  })

  it('shows an empty-group message when the active tab has no requests', async () => {
    const upcoming = requestFixture({ id: 'r1', status: 'confirmed', outcome: null, appointment: null, calls: [] })
    installFetch([upcoming], () => json(upcoming))
    renderAt('/app/requests', <RequestsPage />)
    await screen.findByText('Upcoming')
    fireEvent.click(screen.getByRole('tab', { name: 'Done' }))
    expect(await screen.findByText('No call requests in this group.')).toBeInTheDocument()
  })

  it('shows a completed 409 as a refresh, not a fake cancellation', async () => {
    const initial = requestFixture({ status: 'calling', outcome: null, appointment: null, calls: [] })
    const completed = requestFixture({ status: 'completed', outcome: { kind: 'booked' } })
    installFetch(initial, () =>
      json({ error: { code: 'already_completed', message: 'completed' } }, 409),
    )
    renderAt('/app/requests/r1', <RequestDetailPage />)
    expect(await screen.findByText('Calling')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancel call request' }))
    fireEvent.click(screen.getByRole('button', { name: 'Yes, cancel request' }))
    expect(await screen.findByText(/already completed and cannot be cancelled/)).toBeInTheDocument()
    expect(screen.queryByText('Cancelled')).not.toBeInTheDocument()
    expect(completed.status).toBe('completed')
  })
})
