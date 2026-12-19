import AxeBuilder from '@axe-core/playwright'
import type { Page } from '@playwright/test'
import { installFirebaseMock as installFirebaseNetwork, uidFor, type FirebaseMock } from './firebase-mock'

import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`
test.use({ baseURL: ACCOUNT })

function installFirebaseMock(page: Page): Promise<FirebaseMock> {
  return installFirebaseNetwork(page, ACCOUNT)
}

function uniqueEmail(prefix: string): string {
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}@example.test`
}

async function seedSession(page: Page, email: string, options: { phone?: boolean } = {}) {
  const uid = uidFor(email)
  const query = new URLSearchParams({ uid, email })
  if (options.phone) query.set('phone', 'verified')
  await page.goto(`${ACCOUNT}/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account$/)
}

async function expectNoSeriousAxe(page: Page) {
  const results = await new AxeBuilder({ page }).analyze()
  const serious = results.violations.filter(
    (violation) => violation.impact === 'serious' || violation.impact === 'critical',
  )
  expect(serious, JSON.stringify(serious, null, 2)).toEqual([])
}

async function expectNoOverflow(page: Page) {
  const overflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(overflow.scrollWidth, JSON.stringify(overflow)).toBeLessThanOrEqual(overflow.clientWidth)
}

async function expectNoTokenPersistence(page: Page) {
  const state = await page.evaluate(() => ({
    href: window.location.href,
    local: JSON.stringify({ ...window.localStorage }),
    session: JSON.stringify({ ...window.sessionStorage }),
  }))
  expect(JSON.stringify(state)).not.toContain('e2e.')
  expect(state.local).not.toContain('e2e.')
  expect(state.session).not.toContain('e2e.')
}

test('sign-in requires current legal acceptance in memory and then reaches the app', async ({ page }) => {
  await installFirebaseMock(page)
  const email = uniqueEmail('signin')
  await page.goto('/app/sign-in')
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
  await expectNoSeriousAxe(page)
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('button', { name: 'Sign in' }).click()

  await expect(page).toHaveURL(/\/app\/consent$/)
  const consentHeading = page.getByRole('heading', { name: 'Accept the current legal documents' })
  await expect(consentHeading).toBeVisible()
  await expect(consentHeading).toBeFocused()
  await expectNoSeriousAxe(page)
  expect(await page.getByRole('checkbox').first().isChecked()).toBe(false)
  await page.getByRole('checkbox').nth(0).check()
  await expect(page.getByRole('button', { name: 'Continue' })).toBeDisabled()
  await page.getByRole('checkbox').nth(1).check()
  await page.getByRole('button', { name: 'Continue' }).click()

  await expect(page).toHaveURL(`${ACCOUNT}/app/`)
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toBeVisible()
  await expectNoTokenPersistence(page)
  await expectNoSeriousAxe(page)
})

test('sign-up checkboxes gate account creation and send only accepted legal versions', async ({ page }) => {
  const firebaseMock = await installFirebaseMock(page)
  const email = uniqueEmail('signup')
  await page.goto('/app/sign-up')
  await expect(page.getByRole('heading', { name: 'Create an account' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Create account' })).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Continue with Google' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Continue with Apple' })).toHaveCount(0)
  await expectNoSeriousAxe(page)

  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('checkbox').nth(0).check()
  await expect(page.getByRole('button', { name: 'Create account' })).toBeDisabled()
  await page.getByRole('checkbox').nth(1).check()
  await page.getByRole('button', { name: 'Create account' }).click()

  await expect(page).toHaveURL(`${ACCOUNT}/app/verify-email`)
  await expect(page.getByRole('heading', { name: 'Verify your email' })).toBeVisible()
  const verification = firebaseMock.oobRequests.find((request) => request.requestType === 'VERIFY_EMAIL')
  expect(verification?.email).toBe(email)
  expect(verification?.continueUrl.startsWith(`${ACCOUNT}/app/verify-email`)).toBeTruthy()
  await expectNoTokenPersistence(page)
  await expectNoSeriousAxe(page)
})

test('legal-unavailable config blocks sign-in without initializing a form', async ({ page }) => {
  await page.route('**/api/v1/public/client-config', async (route) => {
    const response = await route.fetch()
    const body = (await response.json()) as {
      auth: { available: boolean }
      legal: { ready: boolean; required: unknown[] }
    }
    body.auth.available = false
    body.legal = { ready: false, required: [] }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
  })
  await page.goto('/app/sign-in')
  await expect(page.getByRole('heading', { name: 'Sign-in is unavailable' })).toBeVisible()
  await expect(
    page.getByText('Reviewed legal terms are not available yet, so accounts cannot be created or used.'),
  ).toBeVisible()
  await expect(page.getByLabel('Email')).toHaveCount(0)
  await expectNoSeriousAxe(page)
})

test('seeded account shows server identity, fixture legal records, logout, and noindex headers', async ({ page, request }) => {
  await installFirebaseMock(page)
  const email = uniqueEmail('account')
  await seedSession(page, email, { phone: true })
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible()
  await expect(page.getByText(email).first()).toBeVisible()
  await expect(page.getByText('+99900000000 · Verified').first()).toBeVisible()
  await expectNoSeriousAxe(page)

  await page.goto('/app/privacy')
  await expect(page.getByRole('heading', { name: 'Privacy & data' })).toBeVisible()
  await expect(page.getByText('Current legal versions are accepted.')).toBeVisible()
  await expect(page.getByText('Fixture privacy notice')).toBeVisible()
  await expect(page.getByText('Fixture account terms')).toBeVisible()
  await expect(
    page.getByRole('link', { name: 'Privacy notice' }),
  ).toHaveAttribute('href', /\/en\/legal\/privacy$/)
  await expectNoSeriousAxe(page)

  await page.goto('/dashboard')
  await expect(page).toHaveURL(`${ACCOUNT}/app/`)
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Account' })).toBeVisible()
  await page.goto('/app/account')
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible()

  const response = await request.get('/app/sign-in')
  expect(response.headers()['x-robots-tag']).toBe('noindex, nofollow')

  await page.getByRole('button', { name: 'Sign out' }).click()
  await expect(page).toHaveURL(/\/app\/sign-in$/)
})

test('links a provider-verified phone through the real Firebase phone flow', async ({ page }) => {
  await page.addInitScript(() => {
    const callbacks = new Map<number, (token: string) => void>()
    ;(window as unknown as { grecaptcha: unknown }).grecaptcha = {
      render: (_container: unknown, params: { callback?: (token: string) => void }) => {
        if (params.callback) callbacks.set(1, params.callback)
        return 1
      },
      getResponse: () => '',
      execute: (id: number) => {
        const callback = callbacks.get(id)
        if (callback) window.setTimeout(() => callback('e2e-recaptcha-token'), 0)
      },
      reset: () => undefined,
    }
  })
  await installFirebaseMock(page)
  const email = uniqueEmail('phone')
  const query = new URLSearchParams({ email, uid: uidFor(email) })
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account$/)
  await expect(page.getByRole('heading', { name: 'Confirm your identity' })).toBeVisible()
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('button', { name: 'Confirm identity' }).click()

  const phone = page.getByLabel('Phone number')
  await expect(phone).toBeVisible()
  await phone.fill('+99900000000')
  await page.getByRole('button', { name: 'Send verification code' }).click()
  const code = page.getByLabel('Verification code', { exact: true })
  await expect(code).toBeVisible()
  await code.fill('123456')
  await page.getByRole('button', { name: 'Verify phone' }).click()

  await expect(page.getByText('+99900000000 · Verified').first()).toBeVisible()
  await expect(page.getByText(/Test mode — no SMS/)).toHaveCount(0)
  const me = await page.request.get(`${ACCOUNT}/api/v1/auth/me`)
  const body = (await me.json()) as { user: { phone_number?: string; phone_verified: boolean } }
  expect(body.user.phone_number).toBe('+99900000000')
  expect(body.user.phone_verified).toBe(true)
})

test('deletion requires confirmation and reauthentication, then removes sign-in', async ({ page }) => {
  await installFirebaseMock(page)
  const email = uniqueEmail('delete')
  await seedSession(page, email, { phone: true })
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible()
  await page.goto('/app/privacy')
  await expect(page.getByRole('heading', { name: 'Privacy & data' })).toBeVisible()
  await page.getByRole('checkbox', { name: /I understand sign-in will be removed immediately/ }).check()
  await page.getByRole('button', { name: 'Delete my account' }).click()
  await expect(page.getByRole('heading', { name: 'Confirm your identity' })).toBeVisible()
  await expectNoSeriousAxe(page)

  await page.getByLabel('Password').fill('password123')
  await page.getByRole('button', { name: 'Confirm identity' }).click()
  await expect(page).toHaveURL(/\/app\/sign-in\?deleted=1$/)
  await expect(page.getByText('Sign-in has been removed')).toBeVisible()
  await expect(
    page.getByText('The account cannot sign in again. Remaining data deletion follows the later retention process.'),
  ).toBeVisible()
  await expectNoTokenPersistence(page)
})

test('account, dashboard and sign-in layouts have no horizontal overflow in RTL and mobile', async ({ page }) => {
  await installFirebaseMock(page)
  await page.setViewportSize({ width: 390, height: 844 })
  const email = uniqueEmail('rtl')
  await seedSession(page, email, { phone: true })
  await page.evaluate(() => {
    document.documentElement.dir = 'rtl'
    document.documentElement.lang = 'ar'
  })
  await expectNoOverflow(page)

  await page.goto('/app/')
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
  await page.evaluate(() => {
    document.documentElement.dir = 'rtl'
    document.documentElement.lang = 'ar'
  })
  await expectNoOverflow(page)

  await page.setViewportSize({ width: 320, height: 720 })
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
  await expectNoOverflow(page)
  await page.goto('/app/account')
  await page.evaluate(() => {
    document.documentElement.dir = 'rtl'
    document.documentElement.lang = 'ar'
  })
  await expectNoOverflow(page)

  await page.goto('/app/sign-in')
  await page.evaluate(() => {
    document.documentElement.dir = 'rtl'
    document.documentElement.lang = 'ar'
  })
  await expectNoOverflow(page)
})

async function enableGA4ConfigOverride(page: Page) {
  await page.route('**/api/v1/public/client-config', async (route) => {
    const response = await route.fetch()
    const body = (await response.json()) as { analytics: { provider: string; measurement_id: string } }
    body.analytics = { provider: 'ga4', measurement_id: 'G-E2ETEST' }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) })
  })
}

async function signUpWithCheckedLegal(page: Page, email: string) {
  await page.goto('/app/sign-up')
  await expect(page.getByRole('heading', { name: 'Create an account' })).toBeVisible()
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('checkbox').nth(0).check()
  await page.getByRole('checkbox').nth(1).check()
  await page.getByRole('button', { name: 'Create account' }).click()
  await expect(page).toHaveURL(`${ACCOUNT}/app/verify-email`)
}

test('signup analytics emits nothing without consent and no GA request is made', async ({ page }) => {
  const gaRequests: string[] = []
  page.on('request', (request) => {
    if (request.url().includes('googletagmanager.com')) gaRequests.push(request.url())
  })
  await enableGA4ConfigOverride(page)
  await page.route('https://www.googletagmanager.com/**', async (route) => {
    await route.fulfill({ status: 200, contentType: 'application/javascript', body: '' })
  })
  await installFirebaseMock(page)
  await signUpWithCheckedLegal(page, uniqueEmail('noconsent'))
  expect(gaRequests).toEqual([])
  expect(await page.evaluate(() => 'dataLayer' in window)).toBe(false)
})

test('accepted consent emits only allowlisted signup analytics without PII', async ({ page }) => {
  await page.addInitScript(() => {
    try {
      window.localStorage.setItem('insteadly.consent.v1', JSON.stringify({ version: 1, analytics: 'accepted' }))
    } catch {
      // This init script runs before the document origin exists on some navigations.
    }
  })
  await enableGA4ConfigOverride(page)
  await page.route('https://www.googletagmanager.com/**', async (route) => {
    await route.fulfill({ status: 200, contentType: 'application/javascript', body: '' })
  })
  await installFirebaseMock(page)
  await signUpWithCheckedLegal(page, uniqueEmail('analytics'))

  await expect
    .poll(async () =>
      page.evaluate(() => {
        const layer = (window as unknown as { dataLayer?: unknown[] }).dataLayer || []
        return Array.from(layer)
          .map((entry) => Array.from(entry as ArrayLike<unknown>))
          .filter((entry) => entry[0] === 'event')
          .map((entry) => ({ name: entry[1], params: entry[2] }))
      }),
    )
    .toEqual([{ name: 'signup_completed', params: { locale: 'en', method: 'password' } }])

  const state = await page.evaluate(() => ({
    event: JSON.stringify((window as unknown as { dataLayer?: unknown[] }).dataLayer || []),
    allowed: (window as unknown as { InsteadlyAnalytics: { allowedEvents: string[] } }).InsteadlyAnalytics
      .allowedEvents,
  }))
  expect(state.allowed.sort()).toContain('signup_completed')
  expect(state.allowed.sort()).toContain('phone_verified')
  expect(state.event).not.toContain('@example.test')
  expect(state.event).not.toContain('e2e.')
  await expectNoTokenPersistence(page)
})

test('unverified sign-up resends the verification email and refreshes into the app after verification', async ({ page }) => {
  const firebaseMock = await installFirebaseMock(page)
  const email = uniqueEmail('verify')
  await page.goto('/app/sign-up')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('checkbox').nth(0).check()
  await page.getByRole('checkbox').nth(1).check()
  await page.getByRole('button', { name: 'Create account' }).click()
  await expect(page).toHaveURL(`${ACCOUNT}/app/verify-email`)
  await expect(page.getByRole('heading', { name: 'Verify your email' })).toBeVisible()
  const firstCount = firebaseMock.oobRequests.filter((request) => request.requestType === 'VERIFY_EMAIL').length
  expect(firstCount).toBe(1)

  await page.getByRole('button', { name: 'Resend verification email' }).click()
  await expect(page.getByText('Verification email sent.')).toBeVisible()
  await expect
    .poll(() => firebaseMock.oobRequests.filter((request) => request.requestType === 'VERIFY_EMAIL').length)
    .toBe(2)

  firebaseMock.verifyEmail(email)
  await page.getByRole('button', { name: "I've verified — refresh" }).click()
  await expect(page).toHaveURL(`${ACCOUNT}/app/`)
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
})

test('forgot password sends a same-origin reset email and shows a generic success', async ({ page }) => {
  const firebaseMock = await installFirebaseMock(page)
  const email = uniqueEmail('reset')
  await page.goto('/app/forgot-password')
  await expect(page.getByRole('heading', { name: 'Forgot password?' })).toBeVisible()
  await page.getByLabel('Email').fill(email)
  await page.getByRole('button', { name: 'Send reset email' }).click()
  await expect(
    page.getByText('If an account exists for that email address, a password reset email is on its way. Check your inbox.'),
  ).toBeVisible()
  const reset = firebaseMock.oobRequests.find((request) => request.requestType === 'PASSWORD_RESET')
  expect(reset?.email).toBe(email)
  expect(reset?.continueUrl.startsWith(`${ACCOUNT}/app/sign-in`)).toBeTruthy()
  await expectNoTokenPersistence(page)
})

test('shell reaches every customer route, Help and account/privacy, and never exposes Support', async ({ page }) => {
  await installFirebaseMock(page)
  const email = uniqueEmail('shell')
  await seedSession(page, email, { phone: true })
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible()
  const nav = page.getByRole('navigation', { name: 'Primary navigation' })
  await nav.getByRole('link', { name: 'Overview' }).click()
  await expect(page).toHaveURL(`${ACCOUNT}/app/`)

  for (const [link, path, heading] of [
    ['Find a practice', '/app/search', 'Find a practice'],
    ['Call cards', '/app/call-cards', 'Call cards'],
    ['Requests', '/app/requests', 'Call requests'],
    ['Call credits', '/app/credits', 'Call credits'],
    ['Appointments', '/app/appointments', 'Appointments'],
    ['Notifications', '/app/notifications', 'Notifications'],
    ['Overview', '/app/', 'Overview'],
  ] as const) {
    await nav.getByRole('link', { name: link }).click()
    await expect(page).toHaveURL(`${ACCOUNT}${path}`)
    await expect(page.getByRole('heading', { name: heading, level: 1 })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Support' })).toHaveCount(0)
  }
  await expectNoSeriousAxe(page)

  await page.getByRole('button', { name: 'Account' }).click()
  await page.getByRole('menuitem', { name: 'Account' }).click()
  await expect(page).toHaveURL(`${ACCOUNT}/app/account`)
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible()

  await page.getByRole('button', { name: 'Account' }).click()
  await page.getByRole('menuitem', { name: 'Privacy & data' }).click()
  await expect(page).toHaveURL(`${ACCOUNT}/app/privacy`)
  await expect(page.getByRole('heading', { name: 'Privacy & data' })).toBeVisible()

  const help = page.getByRole('link', { name: 'Help' })
  await help.hover()
  await expect(help).toHaveAttribute('href', '/en/help')
  await help.click()
  await expect(page).toHaveURL(`${ACCOUNT}/en/help`)
  await expect(page.getByRole('heading', { name: 'Help and support' })).toBeVisible()
})

test('account menu sign-out revokes the server session and lands on sign-in', async ({ page }) => {
  await installFirebaseMock(page)
  await seedSession(page, uniqueEmail('menu-signout'), { phone: true })
  await page.getByRole('button', { name: 'Account' }).click()
  await expect(page.getByRole('menu')).toBeVisible()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
  await expect(page).toHaveURL(`${ACCOUNT}/app/sign-in`)
  const response = await page.request.get(`${ACCOUNT}/api/v1/auth/me`)
  expect(response.status()).toBe(401)
})

test('mobile navigation and account menu are keyboard operable with no serious axe violations', async ({ page }) => {
  await installFirebaseMock(page)
  await page.setViewportSize({ width: 390, height: 844 })
  await seedSession(page, uniqueEmail('mobile-nav'), { phone: true })
  const toggle = page.getByRole('button', { name: 'Menu' })
  await expect(toggle).toBeVisible()
  await toggle.click()
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(toggle).toHaveAttribute('aria-expanded', 'false')
  await expect(toggle).toBeFocused()

  const accountButton = page.getByRole('button', { name: 'Account' })
  await accountButton.click()
  await expect(page.getByRole('menu')).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(accountButton).toBeFocused()
  await expectNoOverflow(page)
  await page.mouse.move(0, 0)
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur())
  await expectNoSeriousAxe(page)
})
