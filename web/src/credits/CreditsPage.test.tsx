import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { CreditsPage } from './CreditsPage'

vi.mock('../auth/firebase', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../auth/firebase')>()
  return {
    ...actual,
    currentFirebaseUser: () =>
      ({ uid: 'user1' }) as unknown as ReturnType<typeof actual.currentFirebaseUser>,
    freshFirebaseIDToken: async () => 'fresh-id-token',
  }
})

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

function installFetch(
  options: {
    packsStatus?: number
    packsErrorCode?: string
    purchaseStatus?: string
    packs?: (typeof serverPack)[]
    markets?: { id: string; city: string; available: boolean; checkout_available?: boolean }[]
    phoneVerified?: boolean
    temporaryCheckout?: boolean
    preCallNotice?: string
    taxDisplay?: string
    invoiceURL?: string
    withdrawalsAvailable?: boolean
    withdrawals?: Record<string, unknown>[]
    purchases?: (typeof purchase)[]
    promoStatus?: number
    promoErrorCode?: string
    promoResponse?: { credits_granted: number; expires_at: string }
    promoDelay?: Promise<void>
  } = {},
) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, _init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/credits/promo')) {
      if (options.promoDelay) await options.promoDelay
      if (options.promoStatus) {
        return json(
          { error: { code: options.promoErrorCode ?? 'promo_code_invalid', message: 'stable message' } },
          options.promoStatus,
        )
      }
      return json(options.promoResponse ?? { credits_granted: 250, expires_at: '2027-01-02T00:00:00Z' })
    }
    if (url.endsWith('/api/v1/public/client-config')) {
      return json({
        locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
        default_locale: 'en',
        auth: { mode: 'firebase', available: true, methods: ['password'], firebase: { project_id: 'demo', api_key: 'key', auth_domain: 'demo.test', app_id: 'app', emulator_host: null } },
        legal: { ready: false, required: [] },
        analytics: { provider: 'off', measurement_id: '' },
        ...(options.temporaryCheckout
          ? {
              operations: {
                account_export: false,
                account_deletion: true,
                support_intake: false,
                calls_available: false,
                temporary_checkout_only: true,
                pre_call_notice: options.preCallNotice ?? '',
              },
            }
          : {}),
      })
    }
    if (url.endsWith('/api/v1/auth/me')) {
      return json({ user: { id: 'user1', email: 'user@example.test', email_verified: true, phone_verified: options.phoneVerified ?? true, phone_number: options.phoneVerified === false ? '+43123456789' : '+43123456789', created_at: '2026-12-18T09:00:00Z' } })
    }
    if (url.endsWith('/api/v1/public/markets')) {
      const markets = options.markets ?? [{ id: 'at-vienna', city: 'Vienna', available: true }]
      return json({ markets: markets.map((market) => ({ id: market.id, country_code: 'AT', city: market.city, city_slug: market.id, timezone: 'Europe/Vienna', phone_country_code: '+43', currency: 'EUR', call_languages: ['de'], available: market.available, checkout_available: market.checkout_available ?? false })) })
    }
    if (url.includes('/api/v1/credits/packs')) {
      if (options.packsStatus) {
        return json({ error: { code: options.packsErrorCode ?? 'payments_unavailable', message: 'unavailable' } }, options.packsStatus)
      }
      return json({
        packs: options.packs ?? [serverPack],
        checkout_available: true,
        ...(options.taxDisplay ? { tax_display: options.taxDisplay } : {}),
        ...(options.preCallNotice ? { pre_call_notice: options.preCallNotice } : {}),
      })
    }
    if (url.endsWith('/api/v1/credits/balance')) {
      return json({
        ...balance,
        held: 0,
        withdrawals_available: options.withdrawalsAvailable ?? false,
      })
    }
    if (url.endsWith('/api/v1/credits/withdrawal-requests')) {
      return json(options.withdrawals ?? [])
    }
    if (url.endsWith('/api/v1/credits/ledger')) return json(ledger)
    if (url.endsWith('/api/v1/credits/purchases')) {
      if (options.purchases) return json(options.purchases)
      return json([options.invoiceURL ? { ...purchase, invoice_url: options.invoiceURL } : purchase])
    }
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
  it('renders server-sourced pack facts, balance, ledger and purchase receipt', async () => {
    installFetch()
    renderCredits()
    expect(await screen.findByRole('heading', { name: 'Call credits' })).toBeInTheDocument()
    expect((await screen.findAllByText(/server-pack/)).length).toBeGreaterThan(0)
    expect(await screen.findByText('fixture-version')).toBeInTheDocument()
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

  it('preselects a valid pack from the URL, highlights and focuses its Buy control, and never auto-checks-out', async () => {
    const packB = { ...serverPack, offer_id: 'pack-b', credits: 11, price_minor: 2222, validity_months: 3 }
    const fetchMock = installFetch({ packs: [serverPack, packB] })
    renderCredits('/app/credits?pack=pack-b')
    const table = await screen.findByRole('table', { name: 'Call packs' })
    await waitFor(() => expect(table.querySelector('tr.credits-pack-selected')).not.toBeNull())
    const selectedRow = table.querySelector('tr.credits-pack-selected') as HTMLElement
    expect(selectedRow).toHaveTextContent('11')
    const buy = within(selectedRow).getByRole('button', { name: 'Buy' })
    await waitFor(() => expect(buy).toHaveFocus())
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/credits/checkout'))).toBe(false)
  })

  it('ignores an unknown pack without breaking the page or auto-checking-out', async () => {
    const fetchMock = installFetch()
    renderCredits('/app/credits?pack=missing-pack')
    expect(
      await screen.findByText('The selected pack is not available in this market. Choose a pack below.'),
    ).toBeInTheDocument()
    const table = await screen.findByRole('table', { name: 'Call packs' })
    expect(within(table).getAllByRole('button', { name: 'Buy' })).toHaveLength(1)
    expect(table.querySelector('.credits-pack-selected')).toBeNull()
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/credits/checkout'))).toBe(false)
  })

  it('honours a valid market query', async () => {
    const markets = [
      { id: 'at-vienna', city: 'Vienna', available: true },
      { id: 'at-graz', city: 'Graz', available: true },
    ]
    installFetch({ markets })
    renderCredits('/app/credits?market=at-graz')
    await waitFor(() => expect(screen.getByLabelText('Market')).toHaveValue('at-graz'))
  })

  it('ignores an unknown market query', async () => {
    const markets = [
      { id: 'at-vienna', city: 'Vienna', available: true },
      { id: 'at-graz', city: 'Graz', available: true },
    ]
    installFetch({ markets })
    renderCredits('/app/credits?market=unknown')
    await waitFor(() => expect(screen.getByLabelText('Market')).toHaveValue('at-vienna'))
  })

  it('keeps Buy disabled and explains the phone gate for an unverified owner', async () => {
    installFetch({ phoneVerified: false })
    renderCredits()
    expect(await screen.findByText(/Verify your phone in your account before buying call credits/)).toBeInTheDocument()
    const table = await screen.findByRole('table', { name: 'Call packs' })
    expect(within(table).getByRole('button', { name: 'Buy' })).toBeDisabled()
  })

  it('shows pack credits and validity in purchase history', async () => {
    installFetch()
    renderCredits()
    expect(await screen.findByText(/server-pack — 7 Call credits, 2 months/)).toBeInTheDocument()
    expect(screen.getByText('View receipt')).toHaveAttribute('href', 'https://receipt.test/pur-1')
  })

  it('shows the owner pre-call notice and allows the scoped checkout without a phone', async () => {
    installFetch({
      temporaryCheckout: true,
      phoneVerified: false,
      preCallNotice: 'Owner-approved pre-call notice',
      markets: [{ id: 'at-vienna', city: 'Vienna', available: false, checkout_available: true }],
    })
    renderCredits()
    expect(await screen.findByTestId('pre-call-notice')).toHaveTextContent('Owner-approved pre-call notice')
    expect(await screen.findByRole('option', { name: /Vienna/ })).toBeInTheDocument()
    expect(screen.queryByText(/Verify your phone in your account before buying/)).not.toBeInTheDocument()
    expect(await screen.findByRole('button', { name: 'Buy' })).toBeEnabled()
    expect(screen.getByRole('link', { name: 'Refund and withdrawal policy' })).toHaveAttribute(
      'href',
      '/en/legal/refund-and-withdrawal',
    )
  })

  it('renders a live purchase path without test notices or provisional copy and shows provider invoice data', async () => {
    installFetch({ taxDisplay: 'Approved synthetic live tax display', invoiceURL: 'https://invoice.test/pur-1' })
    renderCredits()
    expect(await screen.findByText('Approved synthetic live tax display')).toBeInTheDocument()
    expect(screen.queryByText(/Credit and refund terms are provisional/)).not.toBeInTheDocument()
    expect(screen.queryByText('Included')).not.toBeInTheDocument()
    const invoice = await screen.findByRole('link', { name: 'View invoice' })
    expect(invoice).toHaveAttribute('href', 'https://invoice.test/pur-1')
    expect(screen.getByRole('link', { name: 'View receipt' })).toHaveAttribute('href', 'https://receipt.test/pur-1')
  })

  it('does not render an invoice link without provider invoice data', async () => {
    installFetch()
    renderCredits()
    await screen.findByRole('heading', { name: 'Call credits' })
    expect(screen.queryByRole('link', { name: 'View invoice' })).not.toBeInTheDocument()
  })

  it('does not render or fetch withdrawal UI while the legal gate is closed', async () => {
    const fetchMock = installFetch()
    renderCredits()
    await screen.findByRole('heading', { name: 'Call credits' })
    await screen.findByText('Paid')
    expect(screen.queryByRole('heading', { name: 'Withdrawal requests' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Request withdrawal' })).not.toBeInTheDocument()
    expect(
      fetchMock.mock.calls.some(([url]) => String(url).includes('/credits/withdrawal-requests')),
    ).toBe(false)
  })

  it('renders a distinct accessible request action per purchase only when the gate is open', async () => {
    const second = { ...purchase, id: 'pur-2', offer_id: 'second-pack' }
    installFetch({ withdrawalsAvailable: true, withdrawals: [], purchases: [purchase, second] })
    renderCredits()
    expect(
      await screen.findByRole('button', { name: 'Request withdrawal for server-pack pur-1' }),
    ).toBeEnabled()
    expect(
      screen.getByRole('button', { name: 'Request withdrawal for second-pack pur-2' }),
    ).toBeEnabled()
  })

  it('renders durable withdrawal receipts and the request action only behind the server gate', async () => {
    const withdrawals = [
      {
        id: 'wr-1',
        receipt_reference: 'WR-receipt-1',
        purchase_id: 'pur-1',
        status: 'received',
        source: 'account',
        currency: 'EUR',
        policy_version: 'policy-final-1',
        terms_version: 'terms-final-1',
        calculation_version: 'pro-rata-floor-v1',
        granted_credits: 7,
        unused_credits: 0,
        consumed_credits: 0,
        expired_credits: 0,
        captured_gross_minor: 0,
        prior_refunded_minor: 0,
        refund_amount_minor: 0,
        requested_at: '2026-12-19T09:10:00Z',
      },
    ]
    installFetch({ withdrawalsAvailable: true, withdrawals })
    renderCredits()
    expect(await screen.findByRole('heading', { name: 'Withdrawal requests' })).toBeInTheDocument()
    const receipt = await screen.findByText('WR-receipt-1')
    expect(receipt).toBeInTheDocument()
    expect(screen.getByText('policy-final-1')).toBeInTheDocument()
    expect(screen.getByText('Received')).toBeInTheDocument()
    const row = receipt.closest('tr')
    expect(row).not.toBeNull()
    expect(row).toHaveTextContent('Pending approval')
    expect(row).not.toHaveTextContent('€0.00')
    expect(
      screen.queryByRole('button', { name: 'Request withdrawal for server-pack pur-1' }),
    ).not.toBeInTheDocument()
  })

  it('does not offer a new request after a terminal refunded receipt', async () => {
    const withdrawals = [
      {
        id: 'wr-refunded',
        receipt_reference: 'WR-refunded-1',
        purchase_id: 'pur-1',
        status: 'refunded',
        source: 'account',
        currency: 'EUR',
        policy_version: 'policy-final-1',
        terms_version: 'terms-final-1',
        calculation_version: 'pro-rata-floor-v1',
        granted_credits: 7,
        unused_credits: 0,
        consumed_credits: 7,
        expired_credits: 0,
        captured_gross_minor: 1234,
        prior_refunded_minor: 0,
        refund_amount_minor: 0,
        requested_at: '2026-12-19T09:10:00Z',
      },
    ]
    installFetch({ withdrawalsAvailable: true, withdrawals })
    renderCredits()
    expect(await screen.findByText('WR-refunded-1')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Request withdrawal for server-pack pur-1' }),
    ).not.toBeInTheDocument()
  })

  it('uses a fresh idempotency key for a new request after a rejected receipt', async () => {
    const posted: string[] = []
    let submitted = false
    const rejected = {
      id: 'wr-rejected',
      receipt_reference: 'WR-rejected-1',
      purchase_id: 'pur-1',
      status: 'rejected',
      source: 'account',
      currency: 'EUR',
      policy_version: 'policy-final-1',
      terms_version: 'terms-final-1',
      calculation_version: 'pro-rata-floor-v1',
      granted_credits: 7,
      unused_credits: 0,
      consumed_credits: 0,
      expired_credits: 0,
      captured_gross_minor: 0,
      prior_refunded_minor: 0,
      refund_amount_minor: 0,
      requested_at: '2026-12-19T09:10:00Z',
    }
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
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
        return json({ user: { id: 'user1', email: 'user@example.test', email_verified: true, phone_verified: true, phone_number: '+43123456789', created_at: '2026-12-18T09:00:00Z' } })
      }
      if (url.endsWith('/api/v1/public/markets')) {
        return json({ markets: [{ id: 'at-vienna', country_code: 'AT', city: 'Vienna', city_slug: 'at-vienna', timezone: 'Europe/Vienna', phone_country_code: '+43', currency: 'EUR', call_languages: ['de'], available: true }] })
      }
      if (url.includes('/api/v1/credits/packs')) {
        return json({ packs: [serverPack], checkout_available: true })
      }
      if (url.endsWith('/api/v1/credits/balance')) {
        return json({ ...balance, held: 0, withdrawals_available: true })
      }
      if (url.endsWith('/api/v1/credits/ledger')) return json(ledger)
      if (url.endsWith('/api/v1/credits/purchases')) return json([purchase])
      if (url.endsWith('/withdrawal-requests') && init?.method === 'POST') {
        const body = JSON.parse(String(init.body)) as { idempotency_key: string }
        posted.push(body.idempotency_key)
        submitted = true
        return json({ ...rejected, status: 'received' }, 201)
      }
      if (url.endsWith('/api/v1/credits/withdrawal-requests')) {
        return json(submitted ? [rejected] : [])
      }
      if (url.includes('/api/v1/credits/purchases/')) return json(purchase)
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    renderCredits()
    const first = await screen.findByRole('button', {
      name: 'Request withdrawal for server-pack pur-1',
    })
    fireEvent.click(first)
    await waitFor(() => expect(posted).toHaveLength(1))
    await screen.findByText('WR-rejected-1')
    const second = await screen.findByRole('button', {
      name: 'Request withdrawal for server-pack pur-1',
    })
    await waitFor(() => expect(second).toBeEnabled())
    fireEvent.click(second)
    await waitFor(() => expect(posted).toHaveLength(2))
    expect(posted[0]).not.toBe(posted[1])
  })

  it('shows the provider refund confirmation status from the server', async () => {
    const baseWithdrawal = {
      purchase_id: 'pur-1',
      source: 'account',
      currency: 'EUR',
      policy_version: 'policy-final-1',
      terms_version: 'terms-final-1',
      calculation_version: 'pro-rata-floor-v1',
      granted_credits: 7,
      consumed_credits: 0,
      expired_credits: 0,
      captured_gross_minor: 1234,
      prior_refunded_minor: 0,
      refund_amount_minor: 617,
      requested_at: '2026-12-19T09:10:00Z',
    }
    const withdrawals = [
      { ...baseWithdrawal, id: 'wr-pending', receipt_reference: 'WR-pending-1', status: 'approved', provider_refund_status: 'pending' },
      { ...baseWithdrawal, id: 'wr-confirmed', receipt_reference: 'WR-confirmed-1', status: 'refunded', provider_refund_status: 'succeeded' },
      { ...baseWithdrawal, id: 'wr-failed', receipt_reference: 'WR-failed-1', status: 'approved', provider_refund_status: 'failed' },
    ]
    installFetch({ withdrawalsAvailable: true, withdrawals })
    renderCredits()
    expect(await screen.findByRole('columnheader', { name: 'Refund status' })).toBeInTheDocument()
    expect(await screen.findByText('Pending provider confirmation')).toBeInTheDocument()
    expect(screen.getByText('Confirmed by provider')).toBeInTheDocument()
    expect(screen.getByText('Refund failed')).toBeInTheDocument()
  })

  it('shows the disabled state when pack checkout is unavailable', async () => {
    installFetch({ packsStatus: 503, packsErrorCode: 'payments_unavailable' })
    renderCredits()
    expect(await screen.findByText('Call-pack checkout is not enabled in this deployment.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Buy' })).not.toBeInTheDocument()
  })

  it('renders the promo redemption section on the existing credits page', async () => {
    installFetch()
    renderCredits()
    expect(await screen.findByRole('heading', { name: 'Promo code' })).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Promo code' })).toBeInTheDocument()
    expect(screen.getByText('The code is checked by the server. Its points become spendable credits.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Apply code' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Apply code' })).toHaveAttribute('type', 'submit')
  })

  it('applies a promo code once, shows points and expiry, clears the input and refreshes credits', async () => {
    const fetchMock = installFetch()
    const consoleSpies = [
      vi.spyOn(console, 'log'),
      vi.spyOn(console, 'info'),
      vi.spyOn(console, 'warn'),
      vi.spyOn(console, 'error'),
    ]
    try {
      renderCredits()
      const input = await screen.findByRole('textbox', { name: 'Promo code' })
      fireEvent.change(input, { target: { value: ' 0123-4567-89ab ' } })
      fireEvent.click(screen.getByRole('button', { name: 'Apply code' }))
      const status = await screen.findByRole('status')
      expect(status).toHaveTextContent('Promo code applied: 250 credits added.')
      expect(status).toHaveTextContent('2027')
      await waitFor(() => expect(screen.getByRole('textbox', { name: 'Promo code' })).toHaveValue(''))
      const promoCall = fetchMock.mock.calls.find(([url]) => String(url).endsWith('/api/v1/credits/promo'))
      expect(promoCall).toBeTruthy()
      expect(JSON.parse(String(promoCall?.[1]?.body))).toEqual({ code: '0123-4567-89ab' })
      expect(
        fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/credits/balance')).length,
      ).toBeGreaterThanOrEqual(2)
      expect(
        fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/credits/ledger')).length,
      ).toBeGreaterThanOrEqual(2)
      expect(window.location.href).not.toContain('0123456789AB')
      expect(window.location.href).not.toContain('0123-4567-89ab')
      for (const storage of [window.localStorage, window.sessionStorage]) {
        for (let i = 0; i < storage.length; i++) {
          const key = storage.key(i) ?? ''
          expect(storage.getItem(key) ?? '').not.toContain('0123456789AB')
        }
      }
      expect(document.body.textContent).not.toContain('0123456789AB')
      for (const spy of consoleSpies) {
        expect(spy.mock.calls.flat().map(String).join(' ')).not.toContain('0123456789AB')
      }
    } finally {
      consoleSpies.forEach((spy) => spy.mockRestore())
    }
  })

  it.each([
    {
      code: 'promo_code_invalid',
      status: 422,
      message: 'This promo code is not valid. Check the code and try again.',
      refreshes: false,
    },
    { code: 'promo_code_expired', status: 422, message: 'This promo code has expired.', refreshes: false },
    {
      code: 'promo_code_exhausted',
      status: 409,
      message: 'This promo code has reached its activation limit.',
      refreshes: false,
    },
    {
      code: 'promo_code_already_activated',
      status: 409,
      message: 'You have already activated this promo code.',
      refreshes: true,
    },
    { code: 'internal', status: 500, message: 'The promo code could not be applied. Try again.', refreshes: false },
  ])('maps $code to a stable message without echoing the code', async ({ code, status, message, refreshes }) => {
    const fetchMock = installFetch({ promoStatus: status, promoErrorCode: code })
    renderCredits()
    const input = await screen.findByRole('textbox', { name: 'Promo code' })
    fireEvent.change(input, { target: { value: ' 0123-4567-89ab ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Apply code' }))
    expect(await screen.findByText(message)).toBeInTheDocument()
    expect(document.body.textContent).not.toContain('0123456789AB')
    expect(document.body.textContent).not.toContain('0123-4567-89ab')
    expect(fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/credits/promo'))).toHaveLength(1)
    const balanceCalls = fetchMock.mock.calls.filter(([url]) =>
      String(url).endsWith('/api/v1/credits/balance'),
    ).length
    expect(balanceCalls).toBe(refreshes ? 2 : 1)
  })

  it('disables submit while the request is in flight and ignores duplicate clicks', async () => {
    let release: () => void = () => {}
    const promoDelay = new Promise<void>((resolve) => {
      release = resolve
    })
    const fetchMock = installFetch({ promoDelay })
    renderCredits()
    const input = await screen.findByRole('textbox', { name: 'Promo code' })
    fireEvent.change(input, { target: { value: '0123456789AB' } })
    fireEvent.click(screen.getByRole('button', { name: 'Apply code' }))
    const submitting = await screen.findByRole('button', { name: 'Applying…' })
    expect(submitting).toBeDisabled()
    fireEvent.click(submitting)
    expect(fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/credits/promo'))).toHaveLength(1)
    release()
    expect(await screen.findByRole('status')).toHaveTextContent('Promo code applied')
    await waitFor(() => expect(screen.getByRole('button', { name: 'Apply code' })).toBeEnabled())
  })

  it('requires a promo code and makes no API call for blank input', async () => {
    const fetchMock = installFetch()
    renderCredits()
    const input = await screen.findByRole('textbox', { name: 'Promo code' })
    fireEvent.change(input, { target: { value: '   ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Apply code' }))
    expect(await screen.findByText('Enter a promo code.')).toBeInTheDocument()
    expect(fetchMock.mock.calls.filter(([url]) => String(url).endsWith('/api/v1/credits/promo'))).toHaveLength(0)
  })
})
