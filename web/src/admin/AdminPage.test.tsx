import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { testUser } from '../test/fixtures'
import type { AdminUsersResponse, PublicClientConfig, User } from '../types'
import { AdminPage } from './AdminPage'

const config: PublicClientConfig = {
  locales: [{ code: 'en', dir: 'ltr', reviewed: true }],
  default_locale: 'en',
  auth: {
    mode: 'firebase',
    available: true,
    methods: ['password'],
    firebase: { project_id: 'demo', api_key: 'public-key', auth_domain: 'demo.test', app_id: 'app-id', emulator_host: null },
  },
  legal: { ready: true, required: [] },
  analytics: { provider: 'off', measurement_id: '' },
  operations: {
    account_export: false,
    account_deletion: false,
    support_intake: false,
    calls_available: true,
    temporary_checkout_only: false,
  },
}

const adminUser: User = { ...testUser, email: 'admin@example.test', role: 'admin' }

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function page(overrides: Partial<AdminUsersResponse> = {}): AdminUsersResponse {
  return {
    users: [
      {
        id: testUser.id,
        email: adminUser.email ?? 'admin@example.test',
        role: 'admin',
        suspended: false,
        created_at: '2026-12-20T09:00:00Z',
        calls_made: 2,
        money_spent: [{ currency: 'EUR', amount_minor: 399 }],
      },
      {
        id: 'target-id',
        email: 'target@example.test',
        role: 'user',
        suspended: false,
        created_at: '2026-12-19T09:00:00Z',
        calls_made: 1,
        money_spent: [],
      },
    ],
    next_cursor: '',
    ...overrides,
  }
}

function renderAdmin(user: User, handler: (url: string, init?: RequestInit) => Response) {
  window.history.replaceState({}, '', '/app/admin')
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) return json(config)
    if (url.endsWith('/api/v1/auth/me')) return json({ user })
    return handler(url, init)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <I18nProvider serverLocales={config.locales}>
        <AdminPage />
      </I18nProvider>
    </AuthProvider>,
  )
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
})

describe('AdminPage', () => {
  it('renders the Users tab with server columns, self-disabled controls and pagination', async () => {
    const calls: string[] = []
    const fetchMock = renderAdmin(adminUser, (url) => {
      calls.push(url)
      if (url.includes('/api/v1/admin/users') && url.includes('cursor=')) {
        return json(page({
          users: [
            {
              id: 'page-two',
              email: 'second@example.test',
              role: 'user',
              suspended: true,
              created_at: '2026-12-18T09:00:00Z',
              calls_made: 0,
              money_spent: [],
            },
          ],
        }))
      }
      if (url.includes('/api/v1/admin/users')) return json(page({ next_cursor: 'cursor-1' }))
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    expect(await screen.findByRole('tab', { name: 'Users' })).toHaveAttribute('aria-selected', 'true')
    expect(await screen.findByText('admin@example.test')).toBeInTheDocument()
    expect(screen.getByText('target@example.test')).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Calls made' })).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Money spent' })).toBeInTheDocument()
    expect(screen.getByText(/€3\.99/)).toBeInTheDocument()
    const selfRow = screen.getByText('admin@example.test').closest('tr')
    expect(selfRow).not.toBeNull()
    const self = within(selfRow as HTMLElement)
    expect(self.getByRole('button', { name: 'Demote' })).toBeDisabled()
    expect(self.getByRole('button', { name: 'Suspend' })).toBeDisabled()
    const targetRow = screen.getByText('target@example.test').closest('tr') as HTMLElement
    expect(within(targetRow).getByRole('button', { name: 'Promote' })).toBeEnabled()
    await waitFor(() => expect(calls.some((url) => url.includes('cursor=cursor-1'))).toBe(false))
    fireEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(await screen.findByText('second@example.test')).toBeInTheDocument()
    expect(calls.some((url) => url.includes('cursor=cursor-1'))).toBe(true)
    expect(screen.getByText('Suspended')).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalled()
  })

  it('does not call the admin API for a non-admin and renders the forbidden state', async () => {
    const fetchMock = renderAdmin({ ...testUser, role: 'user' }, () =>
      json({ users: [] }),
    )
    expect(await screen.findByText('Admin access required')).toBeInTheDocument()
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes('/api/v1/admin'))).toBe(false)
  })

  it('switches from Users to Promotions and loads promo codes only then', async () => {
    const adminCalls: string[] = []
    renderAdmin(adminUser, (url) => {
      adminCalls.push(url)
      if (url.includes('/api/v1/admin/users')) return json(page())
      if (url.includes('/api/v1/admin/promotions')) {
        return json({
          promo_codes: [
            {
              id: 'promo-1',
              code: '0123456789AB',
              points: 250,
              activate_before: '2027-01-02',
              activation_limit: 1,
              activations_used: 0,
              created_at: '2026-12-30T12:00:00Z',
            },
          ],
          next_cursor: '',
        })
      }
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    expect(await screen.findByRole('tab', { name: 'Users' })).toHaveAttribute('aria-selected', 'true')
    expect(await screen.findByText('admin@example.test')).toBeInTheDocument()
    expect(adminCalls.some((url) => url.includes('/api/v1/admin/promotions'))).toBe(false)
    fireEvent.click(screen.getByRole('tab', { name: 'Promotions' }))
    expect(await screen.findByRole('heading', { name: 'Create a promo code' })).toBeInTheDocument()
    expect(await screen.findByText('0123456789AB')).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Promotions' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tab', { name: 'Users' })).toHaveAttribute('aria-selected', 'false')
    expect(adminCalls.some((url) => url.includes('/api/v1/admin/promotions'))).toBe(true)
    fireEvent.click(screen.getByRole('tab', { name: 'Users' }))
    expect(await screen.findByText('admin@example.test')).toBeInTheDocument()
  })

  it('confirms an action, refetches and closes the confirmation', async () => {
    let mutations = 0
    const fetchMock = renderAdmin(adminUser, (url, init) => {
      if (url.endsWith('/api/v1/admin/users/target-id/suspend') && init?.method === 'POST') {
        mutations += 1
        return json({ status: 'ok' })
      }
      if (url.includes('/api/v1/admin/users')) return json(page())
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    const row = (await screen.findByText('target@example.test')).closest('tr') as HTMLElement
    fireEvent.click(within(row).getByRole('button', { name: 'Suspend' }))
    const dialog = screen.getByRole('dialog', { name: 'Suspend this user?' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Suspend' }))
    await waitFor(() => expect(mutations).toBe(1))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    await waitFor(() => {
      const userCalls = fetchMock.mock.calls.filter(([input]) => String(input).includes('/api/v1/admin/users?'))
      expect(userCalls.length).toBeGreaterThanOrEqual(2)
    })
  })

  it('shows the authoritative server message when a mutation conflicts', async () => {
    renderAdmin(adminUser, (url, init) => {
      if (url.endsWith('/api/v1/admin/users/target-id/promote') && init?.method === 'POST') {
        return json(
          { error: { code: 'last_admin', message: 'the last eligible admin cannot be removed or suspended' } },
          409,
        )
      }
      if (url.includes('/api/v1/admin/users')) return json(page())
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    const row = (await screen.findByText('target@example.test')).closest('tr') as HTMLElement
    fireEvent.click(within(row).getByRole('button', { name: 'Promote' }))
    const dialog = screen.getByRole('dialog', { name: 'Promote to admin?' })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Promote' }))
    expect(await screen.findByText('the last eligible admin cannot be removed or suspended')).toBeInTheDocument()
  })
})
