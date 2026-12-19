import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { CallCardDetailPage } from './CallCardDetailPage'

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const card = {
  id: 'callcard00000000000000000000000001',
  market_id: 'at-vienna',
  locale: 'en',
  status: 'draft',
  revision: 2,
  target: { mode: 'any_suitable', practice_id: null, specialty_code: null, max_credit_spend: 1 },
  requester: { full_name: 'Synthetic Requester', relationship: 'self' },
  patient: { full_name: 'Synthetic Patient' },
  reason: 'Synthetic reason',
  preferences: { preferred_days: [], preferred_time_windows: [], call_language: 'en', excluded_practice_ids: [], exclusions: '', notes: '' },
  authorization_attested: false,
  created_at: '2026-12-19T09:00:00Z',
  updated_at: '2026-12-19T09:00:00Z',
}

const requirements = {
  legal: {
    ready: true,
    required: [
      { document_id: 'call-consent', version: 'fixture-call-consent-1', effective_date: '2026-12-18', title: 'Fixture call consent', path: '/en/legal/call-consent' },
      { document_id: 'health-data-consent', version: 'fixture-health-data-consent-1', effective_date: '2026-12-18', title: 'Fixture health data consent', path: '/en/legal/health-data-consent' },
      { document_id: 'call-transcript-consent', version: 'fixture-call-transcript-consent-1', effective_date: '2026-12-18', title: 'Fixture call and transcript consent', path: '/en/legal/call-transcript-consent' },
    ],
  },
  max_credit_spend_cap: 1,
  locales: ['en'],
}

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState({}, '', '/')
  window.localStorage.clear()
})

describe('CallCardDetailPage confirmation', () => {
  it('keeps consent unchecked and requires explicit review, authorization and every document', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/public/client-config')) {
        return json({
          locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
          default_locale: 'en',
          demo: { mode: 'mock' },
          auth: { mode: 'firebase', available: true, methods: ['password'], firebase: { project_id: 'demo', api_key: 'key', auth_domain: 'demo.test', app_id: 'app', emulator_host: null } },
          legal: { ready: false, required: [] },
          analytics: { provider: 'off', measurement_id: '' },
        })
      }
      if (url.endsWith('/api/v1/auth/me')) {
        return json({ user: { id: 'user1', email: 'user@example.test', email_verified: true, phone_verified: true, created_at: '2026-12-18T09:00:00Z' } })
      }
      if (url.endsWith('/api/v1/call-cards/requirements?locale=en')) return json(requirements)
      if (url.endsWith('/api/v1/call-cards/callcard00000000000000000000000001')) {
        if (init?.method === 'PUT') return json(card)
        return json(card)
      }
      if (url.endsWith('/api/v1/call-cards/callcard00000000000000000000000001/confirm')) {
        return json({ call_request: { ...card, id: 'request1', card_id: card.id, status: 'confirmed' }, call_card: { ...card, status: 'confirmed' } })
      }
      if (url.endsWith('/api/v1/public/markets')) {
        return json({ markets: [{ id: 'at-vienna', country_code: 'AT', city: 'Vienna', city_slug: 'vienna', timezone: 'Europe/Vienna', phone_country_code: '+43', currency: 'EUR', call_languages: ['de', 'en'], available: true }] })
      }
      if (url.endsWith('/api/v1/directory/search')) {
        return json({ market_id: 'at-vienna', practices: [{ id: 'synthetic-practice', synthetic: true }], specialties: [{ market_id: 'at-vienna', code: 'general_medicine', label: 'General medicine', version: '1', active: true }], next_cursor: '' })
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    window.history.replaceState({}, '', '/app/call-cards/callcard00000000000000000000000001')
    render(
      <AuthProvider>
        <RouterProvider>
          <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
            <CallCardDetailPage />
          </I18nProvider>
        </RouterProvider>
      </AuthProvider>,
    )
    expect(await screen.findByRole('heading', { name: 'Edit call card' })).toBeInTheDocument()
    expect(await screen.findByTestId('card-synthetic-banner')).toHaveTextContent('Demo data — not real practices')
    expect(await screen.findByTestId('assistant-demo-label')).toHaveTextContent('Demo assistant')
    expect(await screen.findByTestId('card-consent-demo-note')).toHaveTextContent('provisional placeholders')
    expect(screen.getAllByText(/Availability is confirmed by calling/).length).toBeGreaterThan(0)
    const confirmButton = await screen.findByRole('button', { name: 'Review and confirm' })
    const review = await screen.findByLabelText('I reviewed this call card revision.')
    const authorize = await screen.findByLabelText('I am authorized to request this call.')
    const consent = await screen.findByLabelText(/I accept Fixture call consent/)
    const health = await screen.findByLabelText(/I accept Fixture health data consent/)
    const transcript = await screen.findByLabelText(/I accept Fixture call and transcript consent/)
    expect(review).not.toBeChecked()
    expect(authorize).not.toBeChecked()
    expect(consent).not.toBeChecked()
    expect(health).not.toBeChecked()
    expect(transcript).not.toBeChecked()
    expect(confirmButton).toBeDisabled()
    fireEvent.click(review)
    fireEvent.click(authorize)
    fireEvent.click(consent)
    fireEvent.click(transcript)
    expect(confirmButton).toBeDisabled()
    fireEvent.click(health)
    await waitFor(() => expect(confirmButton).toBeEnabled())
    fireEvent.click(confirmButton)
    await waitFor(() => expect(window.location.pathname).toBe('/app/requests/request1'))
    const confirmCall = fetchMock.mock.calls.find(([input]) =>
      (typeof input === 'string' ? input : input.toString()).endsWith('/confirm'),
    )
    expect(confirmCall).toBeTruthy()
    const body = JSON.parse(String(confirmCall?.[1]?.body)) as { reviewed: boolean; authorized_to_book: boolean; expected_revision: number; accepted_consent: unknown[] }
    expect(body.reviewed).toBe(true)
    expect(body.authorized_to_book).toBe(true)
    expect(body.expected_revision).toBe(2)
    expect(body.accepted_consent).toHaveLength(3)
    expect(body.accepted_consent).toEqual(expect.arrayContaining([
      { document_id: 'call-consent', version: 'fixture-call-consent-1' },
      { document_id: 'health-data-consent', version: 'fixture-health-data-consent-1' },
      { document_id: 'call-transcript-consent', version: 'fixture-call-transcript-consent-1' },
    ]))
  })
})
