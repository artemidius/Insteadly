import { render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { CreditsPage } from './CreditsPage'

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

const serverPack = {
  offer_id: 'server-pack',
  credits: 7,
  price_minor: 1234,
  currency: 'EUR',
  validity_months: 2,
  tax_treatment: 'inclusive',
  version: 'fixture-version',
}

const balance = {
  available: 4,
  reserved: 1,
  lots: [
    {
      id: 'lot-1',
      purchase_id: 'pur-1',
      source: 'purchase',
      offer_id: 'server-pack',
      offer_version: 'fixture-version',
      market_id: 'at-vienna',
      market_timezone: 'Europe/Vienna',
      credits_granted: 7,
      available: 4,
      reserved: 1,
      expires_at: '2027-01-19T23:00:00Z',
      state: 'active',
      created_at: '2026-12-19T09:00:00Z',
    },
  ],
}

const ledger = {
  entries: [
    { id: 'ledger-1', lot_id: 'lot-1', purchase_id: 'pur-1', kind: 'grant', credits: 7, created_at: '2026-12-19T09:00:00Z' },
  ],
  next_cursor: '',
}

const purchase = {
  id: 'pur-1',
  status: 'paid',
  offer_id: 'server-pack',
  offer_version: 'fixture-version',
  market_id: 'at-vienna',
  market_timezone: 'Europe/Vienna',
  credits: 7,
  validity_months: 2,
  price_minor: 1234,
  currency: 'EUR',
  tax_treatment: 'inclusive',
  amount_subtotal_minor: 1234,
  amount_tax_minor: 0,
  amount_total_minor: 1234,
  refunded_amount_minor: 0,
  receipt_url: 'https://receipt.test/pur-1',
  created_at: '2026-12-19T09:00:00Z',
  updated_at: '2026-12-19T09:05:00Z',
}

function installFetch(options: { packsStatus?: number; packsErrorCode?: string; purchaseStatus?: string } = {}) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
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
    if (url.endsWith('/api/v1/public/markets')) {
      return json({ markets: [{ id: 'at-vienna', country_code: 'AT', city: 'Vienna', city_slug: 'vienna', timezone: 'Europe/Vienna', phone_country_code: '+43', currency: 'EUR', call_languages: ['de', 'en'], available: true }] })
    }
    if (url.includes('/api/v1/credits/packs')) {
      if (options.packsStatus) {
        return json({ error: { code: options.packsErrorCode ?? 'payments_unavailable', message: 'unavailable' } }, options.packsStatus)
      }
      return json({ packs: [serverPack], test_mode: true, checkout_available: true })
    }
    if (url.endsWith('/api/v1/credits/balance')) return json(balance)
    if (url.endsWith('/api/v1/credits/ledger')) return json(ledger)
    if (url.endsWith('/api/v1/credits/purchases')) return json([purchase])
    if (url.includes('/api/v1/credits/purchases/')) {
      return json({ ...purchase, status: options.purchaseStatus ?? purchase.status })
    }
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderCredits(path = '/app/credits') {
  window.history.replaceState({}, '', path)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
          <CreditsPage />
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  window.history.replaceState({}, '', '/')
  window.localStorage.clear()
})

describe('CreditsPage', () => {
  it('renders server-sourced pack facts, test-mode banner, balance, ledger and purchase receipt', async () => {
    installFetch()
    renderCredits()
    expect(await screen.findByRole('heading', { name: 'Call credits' })).toBeInTheDocument()
    expect(await screen.findByText(/Test mode: payments use Stripe test mode/)).toBeInTheDocument()
    expect((await screen.findAllByText(/server-pack/)).length).toBeGreaterThan(0)
    expect(screen.getByText('fixture-version')).toBeInTheDocument()
    expect(screen.getByText('Included')).toBeInTheDocument()
    expect(await screen.findByText('Active')).toBeInTheDocument()
    expect(screen.getByText('Grant')).toBeInTheDocument()
    expect(screen.getByText('Paid')).toBeInTheDocument()
    expect(screen.getByText('View receipt')).toHaveAttribute('href', 'https://receipt.test/pur-1')
    expect(document.body.textContent).not.toContain('stripe_')
  })

  it('shows success only after the owner purchase is paid, and cancellation from the display query', async () => {
    installFetch({ purchaseStatus: 'paid' })
    renderCredits('/app/credits?checkout=success&purchase=pur-1')
    expect(await screen.findByRole('heading', { name: 'Purchase confirmed' })).toBeInTheDocument()
  })

  it('shows processing while the purchase is pending and the cancel state', async () => {
    installFetch({ purchaseStatus: 'checkout_pending' })
    renderCredits('/app/credits?checkout=success&purchase=pur-1')
    expect(await screen.findByRole('heading', { name: 'Payment processing' })).toBeInTheDocument()
    window.history.replaceState({}, '', '/app/credits?checkout=cancelled')
    installFetch()
    renderCredits('/app/credits?checkout=cancelled')
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Checkout cancelled' })).toBeInTheDocument())
  })

  it.each([
    ['refunded', 'Refunded'],
    ['partially_refunded', 'Partially refunded'],
    ['chargeback_open', 'Chargeback open'],
    ['chargeback_won', 'Chargeback won'],
    ['chargeback_lost', 'Chargeback lost'],
  ])('shows terminal %s purchase state without payment processing', async (status, label) => {
    installFetch({ purchaseStatus: status })
    renderCredits('/app/credits?checkout=success&purchase=pur-1')
    expect(await screen.findByRole('heading', { name: label })).toBeInTheDocument()
    expect(screen.queryByText('Payment processing')).not.toBeInTheDocument()
  })

  it('shows the disabled state when pack checkout is unavailable', async () => {
    installFetch({ packsStatus: 503, packsErrorCode: 'payments_unavailable' })
    renderCredits()
    expect(await screen.findByText('Call-pack checkout is not enabled in this deployment.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Buy' })).not.toBeInTheDocument()
  })
})
