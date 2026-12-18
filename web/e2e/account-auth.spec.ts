import AxeBuilder from '@axe-core/playwright'
import type { Page, Route } from '@playwright/test'

import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`
const FIREBASE_PROJECT_ID = 'demo-insteadly'

test.use({ baseURL: ACCOUNT })

interface E2EClaims {
  uid: string
  email: string
  email_verified: boolean
  provider: string
  auth_time: number
  iat: number
  exp: number
  nonce: string
  phone?: string
}

function uidFor(email: string): string {
  return `e2e-uid-${Buffer.from(email).toString('hex')}`
}

function base64url(value: unknown): string {
  return Buffer.from(JSON.stringify(value)).toString('base64url')
}

function tokenFor(email: string, uid: string, phone?: string): string {
  const now = Math.floor(Date.now() / 1000)
  const claims: E2EClaims = {
    uid,
    email,
    email_verified: true,
    provider: 'password',
    auth_time: now,
    iat: now,
    exp: now + 3600,
    nonce: `${Date.now()}.${Math.random()}`,
    phone,
  }
  return `e2e.${base64url(claims)}`
}

function refreshTokenFor(email: string, uid: string): string {
  return `e2e-refresh.${base64url({ email, uid })}`
}

function parseClaims(token: string): E2EClaims | null {
  if (!token.startsWith('e2e.')) return null
  try {
    return JSON.parse(Buffer.from(token.slice(4), 'base64url').toString()) as E2EClaims
  } catch {
    return null
  }
}

function jsonHeaders(route: Route): Record<string, string> {
  const requested = route.request().headers()['access-control-request-headers']
  return {
    'content-type': 'application/json',
    'access-control-allow-origin': ACCOUNT,
    'access-control-allow-credentials': 'true',
    'access-control-allow-headers': requested || 'content-type',
    'access-control-allow-methods': 'POST, GET, OPTIONS',
  }
}

async function fulfillJSON(route: Route, body: unknown, status = 200) {
  await route.fulfill({
    status,
    headers: jsonHeaders(route),
    body: JSON.stringify(body),
  })
}

// This mock intercepts only Firebase Auth's network endpoints. It returns opaque
// e2e-prefixed claims tokens that the test-only Go fixture understands; no live
// Firebase/Google/Apple endpoint is contacted.
async function installFirebaseMock(page: Page) {
  await page.route('https://identitytoolkit.googleapis.com/**', async (route) => {
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers: jsonHeaders(route) })
      return
    }
    const url = new URL(route.request().url())
    let email = ''
    let uid = ''
    if (url.pathname.endsWith('/accounts:signInWithPassword') || url.pathname.endsWith('/accounts:signUp')) {
      const body = JSON.parse(route.request().postData() || '{}') as { email?: string }
      email = body.email || ''
      uid = uidFor(email)
      const response = {
        kind: url.pathname.endsWith('/accounts:signUp')
          ? 'identitytoolkit#SignupNewUserResponse'
          : 'identitytoolkit#VerifyPasswordResponse',
        localId: uid,
        email,
        displayName: '',
        idToken: tokenFor(email, uid),
        refreshToken: refreshTokenFor(email, uid),
        expiresIn: '3600',
        registered: !url.pathname.endsWith('/accounts:signUp'),
      }
      await fulfillJSON(route, response)
      return
    }
    if (url.pathname.endsWith('/accounts:lookup')) {
      const body = JSON.parse(route.request().postData() || '{}') as { idToken?: string }
      const claims = parseClaims(body.idToken || '')
      if (!claims) {
        await fulfillJSON(route, { error: { code: 400, message: 'INVALID_ID_TOKEN' } }, 400)
        return
      }
      await fulfillJSON(route, {
        users: [
          {
            localId: claims.uid,
            email: claims.email,
            emailVerified: true,
            providerUserInfo: [{ providerId: 'password', email: claims.email }],
          },
        ],
      })
      return
    }
    await fulfillJSON(route, { error: { code: 404, message: 'UNSUPPORTED_E2E_ENDPOINT' } }, 404)
  })

  await page.route('https://securetoken.googleapis.com/**', async (route) => {
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers: jsonHeaders(route) })
      return
    }
    const params = new URLSearchParams(route.request().postData() || '')
    const refresh = params.get('refresh_token') || ''
    let email = ''
    let uid = ''
    try {
      const parsed = JSON.parse(Buffer.from(refresh.split('.')[1] || '', 'base64url').toString()) as {
        email: string
        uid: string
      }
      email = parsed.email
      uid = parsed.uid
    } catch {
      // The test intentionally fails closed if Firebase changes its refresh shape.
    }
    if (!email || !uid) {
      await fulfillJSON(route, { error: { code: 400, message: 'INVALID_GRANT' } }, 400)
      return
    }
    const token = tokenFor(email, uid)
    await fulfillJSON(route, {
      access_token: token,
      expires_in: '3600',
      token_type: 'Bearer',
      refresh_token: refreshTokenFor(email, uid),
      id_token: token,
      user_id: uid,
      project_id: FIREBASE_PROJECT_ID,
    })
  })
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
  await expect(page.getByRole('heading', { name: 'Insteadly' })).toBeVisible()
  await expectNoTokenPersistence(page)
  await expectNoSeriousAxe(page)
})

test('sign-up checkboxes gate account creation and send only accepted legal versions', async ({ page }) => {
  await installFirebaseMock(page)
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

  await expect(page).toHaveURL(`${ACCOUNT}/app/`)
  await expect(page.getByRole('heading', { name: 'Insteadly' })).toBeVisible()
  await expectNoTokenPersistence(page)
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
  await expect(page.getByText('Current legal versions are accepted.')).toBeVisible()
  await expect(page.getByText('Fixture privacy notice')).toBeVisible()
  await expect(page.getByText('Fixture account terms')).toBeVisible()
  await expectNoSeriousAxe(page)

  await page.goto('/dashboard')
  await expect(page.getByRole('heading', { name: 'Insteadly' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Account' })).toBeVisible()
  await page.goto('/app/account')
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible()

  const response = await request.get('/app/sign-in')
  expect(response.headers()['x-robots-tag']).toBe('noindex, nofollow')

  await page.getByRole('button', { name: 'Sign out' }).click()
  await expect(page).toHaveURL(/\/app\/sign-in$/)
})

test('deletion requires confirmation and reauthentication, then removes sign-in', async ({ page }) => {
  await installFirebaseMock(page)
  const email = uniqueEmail('delete')
  await seedSession(page, email, { phone: true })
  await expect(page.getByRole('heading', { name: 'Account', exact: true })).toBeVisible()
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

test('account and sign-in layouts have no horizontal overflow in RTL and mobile', async ({ page }) => {
  await installFirebaseMock(page)
  await page.setViewportSize({ width: 390, height: 844 })
  const email = uniqueEmail('rtl')
  await seedSession(page, email, { phone: true })
  await page.evaluate(() => {
    document.documentElement.dir = 'rtl'
    document.documentElement.lang = 'ar'
  })
  const overflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(overflow.scrollWidth).toBeLessThanOrEqual(overflow.clientWidth)

  await page.goto('/app/sign-in')
  await page.evaluate(() => {
    document.documentElement.dir = 'rtl'
    document.documentElement.lang = 'ar'
  })
  const signInOverflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(signInOverflow.scrollWidth).toBeLessThanOrEqual(signInOverflow.clientWidth)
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
  await expect(page).toHaveURL(`${ACCOUNT}/app/`)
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
