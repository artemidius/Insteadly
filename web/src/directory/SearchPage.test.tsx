import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { SearchPage } from './SearchPage'

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const practice = {
  id: '11111111111111111111111111111111',
  market_id: 'at-vienna',
  name: 'Synthetic Practice One',
  phone_e164: '+99900000001',
  address: { line1: '1 Synthetic Street', postal_code: '1010', city: 'Test City', district: 'Test District', country_code: 'AT' },
  languages: ['de', 'en'],
  specialty_codes: ['general_medicine'],
  opening_hours: { timezone: 'Europe/Vienna', days: [{ day: 1, ranges: [{ open: '09:00', close: '12:00' }] }] },
  provenance: {
    source_name: 'Synthetic test directory fixture',
    source_url: 'https://example.invalid/synthetic-directory',
    source_license: 'test fixture only',
    last_verified_at: '2026-12-18T09:00:00Z',
  },
  verification_status: 'synthetic_fixture',
  synthetic: true,
  version: 1,
  created_at: '2026-12-18T09:00:00Z',
  updated_at: '2026-12-18T09:00:00Z',
  doctors: [{ id: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa', practice_id: '11111111111111111111111111111111', display_name: 'Synthetic Doctor One', specialty_codes: ['general_medicine'], languages: ['en'], provenance: { source_name: 'fixture', source_url: 'https://example.invalid', source_license: 'fixture', last_verified_at: '2026-12-18T09:00:00Z' }, verification_status: 'synthetic_fixture', synthetic: true }],
  specialty_labels: ['General medicine'],
  supported_call_languages: ['de', 'en'],
}

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState({}, '', '/')
})

describe('SearchPage', () => {
  it('shows the synthetic banner, availability statement and navigates to the card form', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input.toString()
      if (url.endsWith('/api/v1/public/markets')) {
        return json({ markets: [{ id: 'at-vienna', country_code: 'AT', city: 'Vienna', city_slug: 'vienna', timezone: 'Europe/Vienna', phone_country_code: '+43', currency: 'EUR', call_languages: ['de', 'en'], available: true }] })
      }
      if (url.endsWith('/api/v1/directory/search')) {
        return json({ market_id: 'at-vienna', practices: [practice], specialties: [{ market_id: 'at-vienna', code: 'general_medicine', label: 'General medicine', version: '1', active: true }], next_cursor: '' })
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    window.history.replaceState({}, '', '/app/search')
    render(
      <RouterProvider>
        <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
          <SearchPage />
        </I18nProvider>
      </RouterProvider>,
    )
    expect(await screen.findByRole('heading', { name: 'Find a practice' })).toBeInTheDocument()
    expect(await screen.findByText('Synthetic Practice One')).toBeInTheDocument()
    expect(screen.getByTestId('synthetic-banner')).toHaveTextContent('Demo data — not real practices')
    expect(screen.getByTestId('synthetic-display-only')).toHaveTextContent('display-only sample data')
    expect(screen.getAllByText(/Availability is confirmed by calling/).length).toBeGreaterThan(0)
    fireEvent.click(screen.getByRole('button', { name: 'Use this practice' }))
    expect(window.location.pathname).toBe('/app/call-cards/new')
    expect(window.location.search).toContain('practice=11111111111111111111111111111111')
    expect(window.location.search).not.toContain('reason')
  })
})
