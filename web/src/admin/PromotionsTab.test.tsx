import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { I18nProvider } from '../i18n'
import type { PromoCode, PromoCodesResponse } from '../types'
import { PromotionsTab } from './PromotionsTab'

const locales = [{ code: 'en', dir: 'ltr' as const, reviewed: true }]

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function promo(overrides: Partial<PromoCode> = {}): PromoCode {
  return {
    id: 'promo-1',
    code: '0123456789AB',
    points: 250,
    activate_before: '2027-01-02',
    activation_limit: 1,
    activations_used: 0,
    created_at: '2026-12-30T12:00:00Z',
    ...overrides,
  }
}

function promoPage(overrides: Partial<PromoCodesResponse> = {}): PromoCodesResponse {
  return { promo_codes: [], next_cursor: '', ...overrides }
}

function renderPromotions(handler: (url: string, init?: RequestInit) => Response | Promise<Response>) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    return handler(url, init)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <I18nProvider serverLocales={locales}>
      <PromotionsTab />
    </I18nProvider>,
  )
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe('PromotionsTab', () => {
  it('defaults the limit to 1, validates input, sends the date unchanged, shows the code and refreshes', async () => {
    let created = false
    const posts: unknown[] = []
    let listCalls = 0
    const createdPromo = promo({ id: 'created-promo', code: 'ABCDEFGHJKM1' })
    const fetchMock = renderPromotions((url, init) => {
      if (url.endsWith('/api/v1/admin/promotions') && init?.method === 'POST') {
        posts.push(JSON.parse(String(init.body)))
        created = true
        return json(createdPromo, 201)
      }
      if (url.includes('/api/v1/admin/promotions')) {
        listCalls += 1
        return json(promoPage({ promo_codes: created ? [createdPromo] : [] }))
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    expect(await screen.findByText('No promo codes yet.')).toBeInTheDocument()
    const points = screen.getByLabelText('Points')
    const activateBefore = screen.getByLabelText('Activate before (UTC)')
    const limit = screen.getByLabelText('Activation limit')
    expect(limit).toHaveValue(1)
    expect(activateBefore).toHaveValue('')

    fireEvent.click(screen.getByRole('button', { name: 'Create promo code' }))
    expect(await screen.findByText('Points must be a positive whole number.')).toBeInTheDocument()
    expect(screen.getByText('Choose an activation date.')).toBeInTheDocument()
    expect(posts).toHaveLength(0)

    fireEvent.change(points, { target: { value: '1.5' } })
    fireEvent.change(activateBefore, { target: { value: '2027-01-02' } })
    fireEvent.change(limit, { target: { value: '2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create promo code' }))
    expect(screen.getByText('Points must be a positive whole number.')).toBeInTheDocument()
    expect(posts).toHaveLength(0)

    fireEvent.change(points, { target: { value: '250' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create promo code' }))
    await waitFor(() => expect(posts).toHaveLength(1))
    expect(posts[0]).toEqual({ points: 250, activate_before: '2027-01-02', activation_limit: 2 })
    const successTitle = await screen.findByText('Promo code created')
    const success = successTitle.closest('[role="status"]') as HTMLElement
    expect(within(success).getByText('ABCDEFGHJKM1')).toBeInTheDocument()
    expect(points).toHaveValue(null)
    expect(activateBefore).toHaveValue('')
    expect(limit).toHaveValue(1)
    await waitFor(() => expect(listCalls).toBeGreaterThanOrEqual(2))
    expect(fetchMock).toHaveBeenCalled()
  })

  it('renders the date-only value, used/limit and stable paging', async () => {
    const first = promo({ id: 'promo-1', code: '0123456789AB', activate_before: '2027-01-02', activation_limit: 3 })
    const second = promo({
      id: 'promo-2',
      code: '0123456789AC',
      activate_before: '2028-02-03',
      activation_limit: 5,
      activations_used: 0,
    })
    const third = promo({ id: 'promo-3', code: '0123456789AD', activate_before: '2029-03-04' })
    const calls: string[] = []
    renderPromotions((url) => {
      calls.push(url)
      if (url.includes('cursor=cursor-1')) {
        return json(promoPage({ promo_codes: [third] }))
      }
      return json(promoPage({ promo_codes: [first, second], next_cursor: 'cursor-1' }))
    })
    expect(await screen.findByText('0123456789AB')).toBeInTheDocument()
    for (const column of ['Code', 'Points', 'Activate before (UTC)', 'Activation limit', 'Activations used', 'Created']) {
      expect(screen.getByRole('columnheader', { name: column })).toBeInTheDocument()
    }
    expect(screen.getByText('2027-01-02')).toBeInTheDocument()
    expect(screen.getByText('2028-02-03')).toBeInTheDocument()
    expect(screen.getByText('0 / 3')).toBeInTheDocument()
    expect(screen.getByText('0 / 5')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByText('0123456789AD')).toBeInTheDocument()
    expect(calls.some((url) => url.includes('cursor=cursor-1'))).toBe(true)
  })

  it('shows loading and empty states', async () => {
    let resolveFirst: (response: Response) => void = () => undefined
    const fetchMock = renderPromotions(() => new Promise<Response>((resolve) => {
      resolveFirst = resolve
    }))
    expect(screen.getByText('Loading promo codes…')).toBeInTheDocument()
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    resolveFirst(json(promoPage()))
    expect(await screen.findByText('No promo codes yet.')).toBeInTheDocument()
  })

  it('shows a list error with a retry that reloads', async () => {
    let calls = 0
    renderPromotions(() => {
      calls += 1
      if (calls === 1) {
        return json({ error: { code: 'internal', message: 'server exploded' } }, 500)
      }
      return json(promoPage({ promo_codes: [promo()] }))
    })
    expect(await screen.findByText('Promo codes could not be loaded.')).toBeInTheDocument()
    expect(screen.getByText('server exploded')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('0123456789AB')).toBeInTheDocument()
  })

  it('shows a create error without a success state', async () => {
    renderPromotions((url, init) => {
      if (url.endsWith('/api/v1/admin/promotions') && init?.method === 'POST') {
        return json({ error: { code: 'internal', message: 'save failed' } }, 500)
      }
      return json(promoPage())
    })
    await screen.findByText('No promo codes yet.')
    fireEvent.change(screen.getByLabelText('Points'), { target: { value: '250' } })
    fireEvent.change(screen.getByLabelText('Activate before (UTC)'), { target: { value: '2027-01-02' } })
    fireEvent.click(screen.getByRole('button', { name: 'Create promo code' }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('The promo code could not be created.')
    expect(alert).toHaveTextContent('save failed')
    expect(screen.queryByText('Promo code created')).not.toBeInTheDocument()
    expect(screen.queryByText('Generated code')).not.toBeInTheDocument()
  })
})
