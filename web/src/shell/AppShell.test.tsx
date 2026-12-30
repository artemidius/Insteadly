import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { AuthProvider } from '../auth/AuthProvider'
import { I18nProvider } from '../i18n'
import { RouterProvider } from '../router'
import { testUser } from '../test/fixtures'
import type { PublicClientConfig, User } from '../types'
import { AppShell, PageHeader } from './AppShell'

const mocks = vi.hoisted(() => ({
  initializeFirebase: vi.fn(),
  signOutFirebase: vi.fn(),
}))

vi.mock('../auth/firebase', () => ({
  initializeFirebase: mocks.initializeFirebase,
  signOutFirebase: mocks.signOutFirebase,
}))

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
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function renderShell(
  path: string,
  accountUser: User = testUser,
  handler?: (url: string) => Response,
  clientConfig: PublicClientConfig = config,
) {
  window.history.replaceState({}, '', path)
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === 'string' ? input : input.toString()
    if (url.endsWith('/api/v1/public/client-config')) return json(clientConfig)
    if (url.endsWith('/api/v1/auth/me')) return json({ user: accountUser })
    if (handler) return handler(url)
    return json({ error: { code: 'not_found', message: 'missing' } }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <AuthProvider>
      <RouterProvider>
        <I18nProvider serverLocales={config.locales}>
          <AppShell>
            <PageHeader title="Overview" />
          </AppShell>
        </I18nProvider>
      </RouterProvider>
    </AuthProvider>,
  )
  return fetchMock
}

beforeEach(() => {
  mocks.signOutFirebase.mockResolvedValue(undefined)
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  window.history.replaceState({}, '', '/')
})

describe('AppShell', () => {
  it('renders every customer route, Help and no Support navigation item', async () => {
    renderShell('/app/search')
    const nav = await screen.findByRole('navigation', { name: 'Primary navigation' })
    const links = within(nav).getAllByRole('link')
    expect(links.map((link) => [link.textContent, link.getAttribute('href')])).toEqual([
      ['Overview', '/app/'],
      ['Find a practice', '/app/search'],
      ['Call cards', '/app/call-cards'],
      ['Requests', '/app/requests'],
      ['Call credits', '/app/credits'],
      ['Appointments', '/app/appointments'],
      ['Notifications', '/app/notifications'],
    ])
    expect(within(nav).getByRole('link', { name: 'Find a practice' })).toHaveAttribute('aria-current', 'page')
    expect(screen.queryByRole('link', { name: 'Support' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Help' })).toHaveAttribute('href', '/en/help')
    expect(screen.getByRole('main')).toHaveAttribute('id', 'main')
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)
    expect(screen.getByRole('link', { name: 'Skip to content' })).toHaveAttribute('href', '#main')
  })

  it('opens the account menu, closes on Escape with focus returned, and navigates to privacy', async () => {
    renderShell('/app/')
    const button = await screen.findByRole('button', { name: 'Account' })
    fireEvent.click(button)
    const menu = screen.getByRole('menu')
    expect(within(menu).getByText('user@example.test')).toBeInTheDocument()
    expect(within(menu).getByRole('menuitem', { name: 'Account' })).toHaveAttribute('href', '/app/account')
    expect(within(menu).getByRole('menuitem', { name: 'Privacy & data' })).toHaveAttribute(
      'href',
      '/app/privacy',
    )
    expect(within(menu).queryByRole('menuitem', { name: 'Admin' })).not.toBeInTheDocument()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(button).toHaveFocus()

    fireEvent.click(button)
    fireEvent.click(screen.getByRole('menuitem', { name: 'Privacy & data' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/privacy'))
  })

  it('signs out through the server, signs out Firebase and lands on sign-in', async () => {
    const fetchMock = renderShell('/app/', testUser, (url) => {
      if (url.endsWith('/api/v1/auth/logout')) return new Response(null, { status: 204 })
      return json({ error: { code: 'not_found', message: 'missing' } }, 404)
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Account' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Sign out' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/sign-in'))
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/api/v1/auth/logout'))).toBe(true)
    expect(mocks.signOutFirebase).toHaveBeenCalled()
  })

  it('toggles the mobile navigation with the keyboard and closes it on Escape', async () => {
    renderShell('/app/')
    const toggle = await screen.findByRole('button', { name: 'Menu' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('navigation', { name: 'Primary navigation' })).toHaveAttribute('data-open', 'true')
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle).toHaveFocus()
  })

  it('shows the persistent verify-email banner for an unverified account', async () => {
    renderShell('/app/', { ...testUser, email_verified: false })
    expect(await screen.findByText('Verify your email to keep notifications reliable.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Verify your email' })).toHaveAttribute('href', '/app/verify-email')
  })

  it('hides call and directory navigation when the server reports calls unavailable', async () => {
    renderShell('/app/', testUser, undefined, {
      ...config,
      operations: {
        account_export: false,
        account_deletion: true,
        support_intake: false,
        calls_available: false,
        temporary_checkout_only: true,
      },
    })
    await screen.findByRole('navigation', { name: 'Primary navigation' })
    expect(screen.queryByRole('link', { name: 'Find a practice' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Call cards' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Requests' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Appointments' })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Call credits' })).toBeInTheDocument()
  })

  it('shows the Admin menu item only for an admin account', async () => {
    renderShell('/app/', { ...testUser, role: 'admin' })
    fireEvent.click(await screen.findByRole('button', { name: 'Account' }))
    const menu = screen.getByRole('menu')
    expect(within(menu).getByRole('menuitem', { name: 'Admin' })).toHaveAttribute('href', '/app/admin')
    fireEvent.click(within(menu).getByRole('menuitem', { name: 'Admin' }))
    await waitFor(() => expect(window.location.pathname).toBe('/app/admin'))
  })
})
