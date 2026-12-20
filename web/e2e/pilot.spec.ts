import { readFileSync } from 'node:fs'

import AxeBuilder from '@axe-core/playwright'

import type { Browser, BrowserContext, Page, Route } from '@playwright/test'

import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_PILOT_PORT || '18083'}`
const FIREBASE_PROJECT_ID = 'demo-insteadly'
const PILOT_ADMIN = { email: 'pilot-privacy-admin@example.test', uid: 'pilot-privacy-admin-uid' }
const PILOT_AGENT = { email: 'pilot-support-agent@example.test', uid: 'pilot-support-agent-uid' }
const SENSITIVE_PATIENT = 'PilotSecretPatient'
const SENSITIVE_REASON = 'PilotSecretReason'
const SENSITIVE_TRANSCRIPT = 'Guten Tag, ich bin der KI-Assistent.'

test.use({ baseURL: ACCOUNT })
test.describe.configure({ mode: 'serial' })

let ownerEmail = ''
let ownerUid = ''
let ownerUserId = ''
let firstRequestId = ''
let secondRequestId = ''

function unique(prefix: string): string {
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`
}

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

function tokenFor(email: string, uid: string, phone?: string): string {
  const now = Math.floor(Date.now() / 1000)
  const claims: E2EClaims = {
    uid, email, email_verified: true, provider: 'password', auth_time: now, iat: now,
    exp: now + 3600, nonce: `${Date.now()}.${Math.random()}`, phone,
  }
  return `e2e.${Buffer.from(JSON.stringify(claims)).toString('base64url')}`
}

function refreshTokenFor(email: string, uid: string): string {
  return `e2e-refresh.${Buffer.from(JSON.stringify({ email, uid })).toString('base64url')}`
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
  await route.fulfill({ status, headers: jsonHeaders(route), body: JSON.stringify(body) })
}

// Intercepts only Firebase Auth's network endpoints. It issues opaque e2e-prefixed
// tokens understood by the test-only Go fixture; no live Firebase/Google endpoint is
// contacted.
async function installFirebaseMock(page: Page) {
  await page.route('https://identitytoolkit.googleapis.com/**', async (route) => {
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers: jsonHeaders(route) })
      return
    }
    const url = new URL(route.request().url())
    const body = JSON.parse(route.request().postData() || '{}') as { email?: string; idToken?: string }
    if (url.pathname.endsWith('/accounts:signInWithPassword') || url.pathname.endsWith('/accounts:signUp')) {
      const email = body.email || ''
      const uid = `e2e-uid-${Buffer.from(email).toString('hex')}`
      await fulfillJSON(route, {
        kind: url.pathname.endsWith('/accounts:signUp')
          ? 'identitytoolkit#SignupNewUserResponse'
          : 'identitytoolkit#VerifyPasswordResponse',
        localId: uid, email, displayName: '', idToken: tokenFor(email, uid),
        refreshToken: refreshTokenFor(email, uid), expiresIn: '3600',
        registered: !url.pathname.endsWith('/accounts:signUp'),
      })
      return
    }
    if (url.pathname.endsWith('/accounts:lookup')) {
      const claims = parseClaims(body.idToken || '')
      if (!claims) {
        await fulfillJSON(route, { error: { code: 400, message: 'INVALID_ID_TOKEN' } }, 400)
        return
      }
      await fulfillJSON(route, {
        users: [{
          localId: claims.uid, email: claims.email, emailVerified: true,
          providerUserInfo: [{ providerId: 'password', email: claims.email }],
        }],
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
      const parsed = JSON.parse(Buffer.from(refresh.split('.')[1] || '', 'base64url').toString()) as { email: string; uid: string }
      email = parsed.email
      uid = parsed.uid
    } catch {
      // Fail closed below when the refresh token shape is unexpected.
    }
    if (!email || !uid) {
      await fulfillJSON(route, { error: { code: 400, message: 'INVALID_GRANT' } }, 400)
      return
    }
    const token = tokenFor(email, uid)
    await fulfillJSON(route, {
      access_token: token, expires_in: '3600', token_type: 'Bearer',
      refresh_token: refreshTokenFor(email, uid), id_token: token, user_id: uid, project_id: FIREBASE_PROJECT_ID,
    })
  })
}

async function seedSession(page: Page, email: string, uid: string, options: { phone?: boolean } = {}) {
  const query = new URLSearchParams({ email, uid })
  if (options.phone) query.set('phone', 'verified')
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account$/)
}

async function userId(page: Page): Promise<string> {
  const response = await page.request.get(`${ACCOUNT}/api/v1/auth/me`)
  expect(response.ok()).toBeTruthy()
  const body = (await response.json()) as { user: { id: string } }
  return body.user.id
}

async function loopbackContext(browser: Browser): Promise<BrowserContext> {
  const context = await browser.newContext({ baseURL: ACCOUNT })
  await context.route('**/*', (route) => {
    const url = new URL(route.request().url())
    if (url.hostname === '127.0.0.1' || url.hostname === 'localhost') return route.continue()
    return route.abort()
  })
  return context
}

async function createRequestViaUI(page: Page, patient: string, reason: string): Promise<string> {
  await page.goto('/app/search')
  await expect(page.getByText('Synthetic Practice One')).toBeVisible()
  await page.getByRole('button', { name: 'Use this practice' }).first().click()
  await expect(page.getByRole('heading', { name: 'New call card' })).toBeVisible()
  await page.getByLabel('Requester full name').fill('Synthetic Requester')
  await page.getByLabel('Patient full name').fill(patient)
  await page.getByLabel('Reason for the call').fill(reason)
  await page.getByLabel('Call language').selectOption('de')
  await page.getByRole('button', { name: 'Save draft' }).click()
  await expect(page).toHaveURL(/\/app\/call-cards\/[a-f0-9]{32}$/)
  await page.getByLabel('I reviewed this call card revision.').check()
  await page.getByLabel('I am authorized to request this call.').check()
  await page.getByLabel(/I accept Fixture call consent/).check()
  await page.getByLabel(/I accept Fixture health data consent/).check()
  await page.getByLabel(/I accept Fixture call and transcript consent/).check()
  await page.getByRole('button', { name: 'Review and confirm' }).click()
  await expect(page).toHaveURL(/\/app\/requests\/[a-f0-9]{32}$/)
  return new URL(page.url()).pathname.split('/').pop() || ''
}

async function createRequestViaAPI(page: Page, label: string): Promise<string> {
  const requirements = await page.request.get(`${ACCOUNT}/api/v1/call-cards/requirements?locale=en`)
  expect(requirements.ok()).toBeTruthy()
  const required = (await requirements.json()) as {
    legal: { ready: boolean; required: Array<{ document_id: string; version: string }> }
  }
  expect(required.legal.ready).toBeTruthy()
  const created = await page.request.post(`${ACCOUNT}/api/v1/call-cards`, {
    data: {
      market_id: 'at-vienna', locale: 'en',
      target: {
        mode: 'specific_practice', practice_id: '11111111111111111111111111111111', max_credit_spend: 1,
      },
      requester: { full_name: 'Synthetic Requester', relationship: 'self' },
      patient: { full_name: `Synthetic Pilot Patient ${label}` },
      reason: `Synthetic pilot reason ${label}`,
      preferences: { call_language: 'de' },
    },
  })
  expect(created.status()).toBe(201)
  const card = (await created.json()) as { id: string; revision: number }
  const confirmed = await page.request.post(`${ACCOUNT}/api/v1/call-cards/${card.id}/confirm`, {
    data: {
      expected_revision: card.revision, reviewed: true, authorized_to_book: true,
      accepted_consent: required.legal.required.map((doc) => ({ document_id: doc.document_id, version: doc.version })),
    },
  })
  expect(confirmed.status()).toBe(200)
  const body = (await confirmed.json()) as { call_request: { id: string } }
  return body.call_request.id
}

async function driveCall(page: Page, email: string) {
  const response = await page.request.get(`${ACCOUNT}/__e2e/calls/drive?email=${encodeURIComponent(email)}`)
  expect(response.status()).toBe(204)
}

async function runNotifications(page: Page) {
  expect((await page.request.get(`${ACCOUNT}/__e2e/notifications/run`)).status()).toBe(204)
}


async function savePreferences(page: Page) {
  const responsePromise = page.waitForResponse(
    (response) =>
      response.url().endsWith('/api/v1/account/notification-preferences') &&
      response.request().method() === 'PUT' &&
      response.ok(),
  )
  await page.getByRole('button', { name: 'Save preferences' }).click()
  await responsePromise
  await expect(page.getByText('Preferences saved.')).toBeVisible()
}

async function emailCapture(page: Page): Promise<Array<{ provider_message_id: string; recipient: string; subject: string; text: string; html: string }>> {
  const response = await page.request.get(`${ACCOUNT}/__e2e/notifications/email`)
  expect(response.ok()).toBeTruthy()
  return (await response.json()) as Array<{ provider_message_id: string; recipient: string; subject: string; text: string; html: string }>
}


test('pilot public boundary stays reviewed-only and private routes stay noindex', async ({ request }) => {
  const home = await request.get(`${ACCOUNT}/en/`)
  expect(home.ok()).toBeTruthy()
  const homeBody = await home.text()
  expect(homeBody).toContain('content="index,follow"')
  expect(homeBody).not.toContain('href="/app/notifications')
  expect(homeBody).not.toContain('href="/app/appointments')
  expect(homeBody).not.toContain('href="/app/support')

  const sitemap = await request.get(`${ACCOUNT}/sitemaps/en.xml`)
  expect(sitemap.ok()).toBeTruthy()
  const sitemapBody = await sitemap.text()
  for (const path of ['/app/', '/api/', '/webhooks/', '/healthz', '/dashboard', '/orders', 'notifications', 'appointments', '/support']) {
    expect(sitemapBody).not.toContain(path)
  }
  expect(sitemapBody).toContain(`${ACCOUNT}/en/pricing`)

  const robots = await request.get(`${ACCOUNT}/robots.txt`)
  const robotsBody = await robots.text()
  expect(robotsBody).toContain('Disallow: /api/')
  expect(robotsBody).toContain(`Sitemap: ${ACCOUNT}/sitemap.xml`)
  expect(robotsBody).not.toContain('/app/notifications')

  const privatePage = await request.get(`${ACCOUNT}/app/notifications`)
  expect(privatePage.ok()).toBeTruthy()
  expect(privatePage.headers()['x-robots-tag']).toBe('noindex, nofollow')

  const privateApi = await request.get(`${ACCOUNT}/api/v1/notifications`)
  expect(privateApi.headers()['cache-control']).toBe('no-store')
})

test('pilot owner journey: purchase, booked call, appointment and exact notifications', async ({ page, request }) => {
  test.setTimeout(120_000)
  await request.get(`${ACCOUNT}/__e2e/clock?reset=1`)
  const suffix = unique('owner')
  ownerEmail = `pilot-owner-${suffix}@example.test`
  ownerUid = `e2e-uid-${Buffer.from(ownerEmail).toString('hex')}`
  await seedSession(page, ownerEmail, ownerUid, { phone: true })
  ownerUserId = await userId(page)

  await page.goto('/app/credits')
  await expect(page.getByRole('heading', { name: 'Call credits' })).toBeVisible()
  await page.getByRole('button', { name: 'Buy' }).first().click()
  await expect(page).toHaveURL(/\/__e2e\/fake-stripe\/checkout/)
  await page.getByRole('link', { name: 'Pay (test)' }).click()
  await expect(page).toHaveURL(/\/app\/credits\?checkout=success&purchase=/)
  await expect(page.getByRole('heading', { name: 'Purchase confirmed' })).toBeVisible()
  await expect(page.getByText('Active').first()).toBeVisible()
  await expect(page.getByRole('columnheader', { name: 'Expires' })).toBeVisible()

  firstRequestId = await createRequestViaUI(page, SENSITIVE_PATIENT, SENSITIVE_REASON)
  await expect(page.getByText('Confirmed').first()).toBeVisible()
  await driveCall(page, ownerEmail)
  await expect(page.getByText('Completed')).toBeVisible()

  await page.goto('/app/appointments')
  await expect(page.getByRole('heading', { name: 'Appointments' })).toBeVisible()
  await expect(page.getByText('Synthetic Doctor One')).toBeVisible()

  await runNotifications(page)
  await runNotifications(page)
  await page.goto('/app/notifications')
  await expect(page.getByText('Call request update')).toHaveCount(1)
  await expect(page.getByText('Booked')).toBeVisible()
  await page.getByRole('button', { name: 'Mark as read' }).click()
  await expect(page.getByText('Read', { exact: true })).toBeVisible()

  let emails = await emailCapture(page)
  expect(emails).toHaveLength(1)
  const emailDump = JSON.stringify(emails)
  expect(emailDump).not.toContain(SENSITIVE_PATIENT)
  expect(emailDump).not.toContain(SENSITIVE_REASON)
  expect(emailDump).not.toContain('Synthetic Doctor One')
  expect(emailDump).not.toContain('Synthetic Practice One')
  expect(emailDump).not.toContain(firstRequestId)
  expect(emailDump).not.toContain(SENSITIVE_TRANSCRIPT)

  const callOutcomes = page.locator('fieldset').filter({ hasText: 'Call outcomes' })
  await callOutcomes.getByLabel('Email').uncheck()
  await savePreferences(page)
  secondRequestId = await createRequestViaAPI(page, 'pref-email-off')
  expect((await page.request.get(`${ACCOUNT}/__e2e/clock?advance_seconds=1`)).status()).toBe(204)
  await driveCall(page, ownerEmail)
  await runNotifications(page)
  await page.reload()
  await expect(page.getByText('Call request update')).toHaveCount(2)
  emails = await emailCapture(page)
  expect(emails).toHaveLength(1)

  await callOutcomes.getByLabel('In app').uncheck()
  await savePreferences(page)
  await createRequestViaAPI(page, 'pref-inapp-off')
  expect((await page.request.get(`${ACCOUNT}/__e2e/clock?advance_seconds=1`)).status()).toBe(204)
  await driveCall(page, ownerEmail)
  await runNotifications(page)
  await page.reload()
  await expect(page.getByText('Call request update')).toHaveCount(2)
  emails = await emailCapture(page)
  expect(emails).toHaveLength(1)

  await callOutcomes.getByLabel('Email').check()
  await callOutcomes.getByLabel('In app').check()
  await savePreferences(page)
  await page.reload()
  await expect(callOutcomes.getByLabel('Email')).toBeChecked()
  await expect(callOutcomes.getByLabel('In app')).toBeChecked()
  const bounce = await page.request.get(
    `${ACCOUNT}/__e2e/notifications/bounce?provider_message_id=${encodeURIComponent(emails[0].provider_message_id)}`,
  )
  expect(bounce.status()).toBe(204)
  // Use a credit-expiry notice (not a fourth call, which would hit the per-practice
  // 24h contact limit) to show the suppressed email path while in-app still records.
  expect((await page.request.get(
    `${ACCOUNT}/__e2e/credits/grant?email=${encodeURIComponent(ownerEmail)}&credits=1&expires_in_seconds=60`,
  )).status()).toBe(204)
  expect((await page.request.get(`${ACCOUNT}/__e2e/clock?advance_seconds=120`)).status()).toBe(204)
  await runNotifications(page)
  await page.reload()
  await expect(page.getByText('Call request update')).toHaveCount(2)
  await expect(page.getByText('Credits expired')).toHaveCount(1)
  expect(await emailCapture(page)).toHaveLength(1)

  const logs = await (await page.request.get(`${ACCOUNT}/__e2e/logs`)).text()
  expect(logs).not.toContain(SENSITIVE_PATIENT)
  expect(logs).not.toContain(SENSITIVE_REASON)
  expect(logs).not.toContain(SENSITIVE_TRANSCRIPT)
  const stored = await page.evaluate(
    () => `${JSON.stringify({ ...localStorage })}${JSON.stringify({ ...sessionStorage })}`,
  )
  expect(stored).not.toContain(SENSITIVE_PATIENT)
  expect(stored).not.toContain(SENSITIVE_REASON)
})

test('pilot support access is granted, explicit, audited and denied otherwise', async ({ browser, request }) => {
  test.setTimeout(120_000)
  await request.get(`${ACCOUNT}/__e2e/clock?offset_seconds=0`)
  const agentContext = await loopbackContext(browser)
  const ownerContext = await loopbackContext(browser)
  const adminContext = await loopbackContext(browser)
  try {
    const agentPage = await agentContext.newPage()
    const ownerPage = await ownerContext.newPage()
    const adminPage = await adminContext.newPage()
    await seedSession(agentPage, PILOT_AGENT.email, PILOT_AGENT.uid)
    await seedSession(ownerPage, ownerEmail, ownerUid, { phone: true })
    await seedSession(adminPage, PILOT_ADMIN.email, PILOT_ADMIN.uid)

    const noGrantMe = await agentContext.request.get(`${ACCOUNT}/api/v1/support/me`)
    expect(noGrantMe.ok()).toBeTruthy()
    const meBody = (await noGrantMe.json()) as { role: string; grants: unknown[] }
    expect(meBody.role).toBe('support_agent')
    expect(meBody.grants).toHaveLength(0)
    expect((await agentContext.request.get(`${ACCOUNT}/api/v1/support/call-requests/${firstRequestId}`)).status()).toBe(404)

    // A normal owner account is not staff and cannot see the support surface.
    expect((await ownerContext.request.get(`${ACCOUNT}/api/v1/support/me`)).status()).toBe(404)

    const grantResponse = await request.get(
      `${ACCOUNT}/__e2e/support/grant?operator=${encodeURIComponent(PILOT_AGENT.email)}&subject=${encodeURIComponent(firstRequestId)}&scope=transcript`,
    )
    expect(grantResponse.status()).toBe(200)
    const grant = (await grantResponse.json()) as { id: string }

    const metadataResponse = await agentContext.request.get(`${ACCOUNT}/api/v1/support/call-requests/${firstRequestId}`)
    expect(metadataResponse.ok()).toBeTruthy()
    const metadataText = await metadataResponse.text()
    expect(metadataText).not.toContain(SENSITIVE_PATIENT)
    expect(metadataText).not.toContain(SENSITIVE_REASON)
    expect(metadataText).not.toContain('Synthetic Practice One')
    expect(metadataText).not.toContain('Synthetic Doctor One')
    expect(metadataText).not.toContain(SENSITIVE_TRANSCRIPT)
    const metadata = JSON.parse(metadataText) as { transcript_segments: number; status: string; outcome: string }
    expect(metadata.transcript_segments).toBeGreaterThan(0)
    expect(metadata.status).toBe('completed')
    expect(metadata.outcome).toBe('booked')

    await agentPage.goto('/app/support')
    await expect(agentPage.getByRole('heading', { name: 'Support' })).toBeVisible()
    await expect(agentPage.getByText(firstRequestId)).toBeVisible()
    await agentPage.getByRole('button', { name: 'Open' }).first().click()
    await expect(agentPage.getByRole('button', { name: 'View transcript' })).toBeVisible()
    const beforeTranscript = await agentPage.locator('body').innerText()
    expect(beforeTranscript).not.toContain(SENSITIVE_PATIENT)
    expect(beforeTranscript).not.toContain(SENSITIVE_TRANSCRIPT)
    await agentPage.getByRole('button', { name: 'View transcript' }).click()
    await expect(agentPage.getByText(SENSITIVE_TRANSCRIPT, { exact: true }).first()).toBeVisible()

    const adminAuditResponse = await adminContext.request.get(`${ACCOUNT}/api/v1/support/audit?limit=100`)
    expect(adminAuditResponse.ok()).toBeTruthy()
    const auditText = await adminAuditResponse.text()
    for (const action of ['support.grant.create', 'support.call_request.read', 'support.transcript.read']) {
      expect(auditText).toContain(action)
    }
    expect(auditText).not.toContain(SENSITIVE_PATIENT)
    expect(auditText).not.toContain(SENSITIVE_REASON)
    expect(auditText).not.toContain(SENSITIVE_TRANSCRIPT)
    expect(auditText).not.toContain('Synthetic Practice One')
    await adminPage.goto('/app/support')
    await expect(adminPage.getByRole('heading', { name: 'Operator audit' })).toBeVisible()
    await adminPage.getByRole('button', { name: 'Load audit' }).click()
    await expect(adminPage.getByText('support.transcript.read').first()).toBeVisible()

    // A grant that expires is no longer usable.
    const expiring = await request.get(
      `${ACCOUNT}/__e2e/support/grant?operator=${encodeURIComponent(PILOT_AGENT.email)}&subject=${encodeURIComponent(secondRequestId)}&scope=metadata&ttl_seconds=2`,
    )
    expect(expiring.status()).toBe(200)
    const expiringGrant = (await expiring.json()) as { id: string }
    expect((await request.get(`${ACCOUNT}/__e2e/clock?advance_seconds=5`)).status()).toBe(204)
    expect((await agentContext.request.get(`${ACCOUNT}/api/v1/support/call-requests/${secondRequestId}`)).status()).toBe(404)
    const grantsAfterExpiry = (await (await agentContext.request.get(`${ACCOUNT}/api/v1/support/me`)).json()) as { grants: Array<{ id: string }> }
    expect(grantsAfterExpiry.grants.some((entry) => entry.id === grant.id)).toBe(true)
    expect(grantsAfterExpiry.grants.some((entry) => entry.id === expiringGrant.id)).toBe(false)
  } finally {
    await agentContext.close()
    await ownerContext.close()
    await adminContext.close()
  }
})

test('pilot support intake has a receipt and staff message access needs a scoped grant', async ({ browser, request }) => {
  test.setTimeout(120_000)
  await request.get(`${ACCOUNT}/__e2e/clock?offset_seconds=0`)
  const ownerContext = await loopbackContext(browser)
  const agentContext = await loopbackContext(browser)
  const adminContext = await loopbackContext(browser)
  const sentinel = `PilotSupportMessageSentinel${Date.now()}`
  try {
    const ownerPage = await ownerContext.newPage()
    const agentPage = await agentContext.newPage()
    const adminPage = await adminContext.newPage()
    await seedSession(ownerPage, ownerEmail, ownerUid, { phone: true })
    await seedSession(agentPage, PILOT_AGENT.email, PILOT_AGENT.uid)
    await seedSession(adminPage, PILOT_ADMIN.email, PILOT_ADMIN.uid)

    await ownerPage.goto('/app/support-requests')
    await expect(ownerPage.getByRole('heading', { name: 'Support requests' })).toBeVisible()
    const noticeResponse = await ownerContext.request.get(`${ACCOUNT}/api/v1/support/requests`)
    const noticeBody = (await noticeResponse.json()) as {
      notice?: { version: string; status: string; text: string }
    }
    expect(noticeBody.notice?.status).toBe('provisional')
    expect(noticeBody.notice?.version).toContain('provisional')
    await expect(ownerPage.getByRole('note')).toHaveText(noticeBody.notice?.text || '')
    await ownerPage.getByLabel('Category').selectOption('privacy')
    await ownerPage.getByLabel('Message (optional)').fill(sentinel)
    await ownerPage.getByRole('button', { name: 'Send request' }).click()
    await expect(ownerPage.getByRole('status')).toContainText('Request received.')
    await expect(ownerPage.getByText(sentinel)).toBeVisible()
    const ownerAxe = await new AxeBuilder({ page: ownerPage }).analyze()
    expect(
      ownerAxe.violations.filter((violation) => violation.impact === 'serious' || violation.impact === 'critical'),
      JSON.stringify(ownerAxe.violations, null, 2),
    ).toEqual([])

    const ownerListResponse = await ownerContext.request.get(`${ACCOUNT}/api/v1/support/requests`)
    expect(ownerListResponse.ok()).toBeTruthy()
    const ownerList = (await ownerListResponse.json()) as {
      requests: Array<{ id: string; receipt_reference: string; status: string; message?: string }>
    }
    const created = ownerList.requests.find((entry) => entry.message === sentinel)
    expect(created).toBeTruthy()
    const requestID = created?.id || ''
    expect(requestID).toBeTruthy()
    expect(created?.receipt_reference).toMatch(/^SR-/)

    // A normal owner is not staff and cannot use the queue or message routes.
    expect((await ownerContext.request.get(`${ACCOUNT}/api/v1/support/queue`)).status()).toBe(404)
    expect((await ownerContext.request.get(
      `${ACCOUNT}/api/v1/support/queue/${encodeURIComponent(requestID)}/message`,
    )).status()).toBe(404)

    // Staff see metadata without the message until a scoped grant exists.
    await agentPage.goto('/app/support')
    await expect(agentPage.getByRole('heading', { name: 'Support' })).toBeVisible()
    await agentPage.getByRole('button', { name: 'Load queue' }).click()
    await expect(agentPage.getByText(created?.receipt_reference || '').first()).toBeVisible()
    expect(await agentPage.locator('body').innerText()).not.toContain(sentinel)
    const queueResponse = await agentContext.request.get(`${ACCOUNT}/api/v1/support/queue`)
    const queueText = await queueResponse.text()
    expect(queueText).toContain(requestID)
    expect(queueText).not.toContain(sentinel)
    expect((await agentContext.request.get(
      `${ACCOUNT}/api/v1/support/queue/${encodeURIComponent(requestID)}/message`,
    )).status()).toBe(404)

    const grantResponse = await request.get(
      `${ACCOUNT}/__e2e/support/grant?operator=${encodeURIComponent(PILOT_AGENT.email)}&subject=${encodeURIComponent(requestID)}&subject_type=support_request&scope=message`,
    )
    expect(grantResponse.status()).toBe(200)
    await agentPage.reload()
    await expect(agentPage.getByRole('heading', { name: 'Support' })).toBeVisible()
    await agentPage.getByRole('button', { name: 'Load queue' }).click()
    await agentPage.getByRole('button', { name: 'Open request' }).click()
    await expect(agentPage.getByRole('heading', { name: 'Request details' })).toBeVisible()
    await agentPage.getByRole('button', { name: 'View message' }).click()
    await expect(agentPage.getByText(sentinel, { exact: true })).toBeVisible()
    const staffAxe = await new AxeBuilder({ page: agentPage }).analyze()
    expect(
      staffAxe.violations.filter((violation) => violation.impact === 'serious' || violation.impact === 'critical'),
      JSON.stringify(staffAxe.violations, null, 2),
    ).toEqual([])
    await agentPage.getByRole('button', { name: 'Mark resolved' }).click()
    await expect(agentPage.getByText('resolved').first()).toBeVisible()

    const auditResponse = await adminContext.request.get(`${ACCOUNT}/api/v1/support/audit?limit=100`)
    expect(auditResponse.ok()).toBeTruthy()
    const auditText = await auditResponse.text()
    for (const action of ['support.request.queue.read', 'support.request.message.read', 'support.request.status']) {
      expect(auditText).toContain(action)
    }
    expect(auditText).not.toContain(sentinel)

    const resolvedList = (await (await ownerContext.request.get(`${ACCOUNT}/api/v1/support/requests`)).json()) as {
      requests: Array<{ id: string; status: string }>
    }
    expect(resolvedList.requests.find((entry) => entry.id === requestID)?.status).toBe('resolved')
    const logs = await (await request.get(`${ACCOUNT}/__e2e/logs`)).text()
    expect(logs).not.toContain(sentinel)
  } finally {
    await ownerContext.close()
    await agentContext.close()
    await adminContext.close()
  }
})

test('pilot export downloads reviewed classes, applies exclusions and denies IDOR', async ({ browser, page, request }) => {
  test.setTimeout(120_000)
  await installFirebaseMock(page)
  await seedSession(page, ownerEmail, ownerUid, { phone: true })
  const before = await (async () => {
    const response = await request.get(`${ACCOUNT}/__e2e/privacy/counts?user=${encodeURIComponent(ownerUserId)}`)
    expect(response.ok()).toBeTruthy()
    return (await response.json()) as Record<string, number>
  })()

  await page.goto('/app/privacy')
  await expect(page.getByRole('heading', { name: 'Privacy & data' })).toBeVisible()
  await page.getByRole('checkbox', { name: 'I understand the download contains my personal data.' }).check()
  const downloadPromise = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Download my data' }).click()
  await expect(page.getByRole('heading', { name: 'Confirm your identity' })).toBeVisible()
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('button', { name: 'Confirm identity' }).click()
  const download = await downloadPromise
  const downloadPath = await download.path()
  expect(downloadPath).toBeTruthy()
  const document = JSON.parse(readFileSync(downloadPath || '', 'utf8')) as {
    format_version: string
    policy_version: string
    account: { email: string }
    legal_acceptances: unknown[]
    notifications: { events: unknown[]; in_app: unknown[] }
    call_cards: unknown[]
    call_requests: Array<{ request: { id: string } }>
    transcripts: Array<{ speaker: string }>
    purchases: unknown[]
    credits: unknown
    support_audit: unknown[]
  }
  expect(document.format_version).toBeTruthy()
  expect(document.policy_version).toBe('synthetic-e2e-pilot-policy')
  expect(document.account.email).toBe(ownerEmail)
  expect(document.legal_acceptances.length).toBeGreaterThan(0)
  expect(document.notifications.events.length).toBeGreaterThan(0)
  expect(document.notifications.in_app.length).toBeGreaterThan(0)
  expect(document.call_cards.length).toBeGreaterThan(0)
  expect(document.call_requests.some((entry) => entry.request.id === firstRequestId)).toBeTruthy()
  expect(document.transcripts.length).toBeGreaterThan(0)
  expect(document.transcripts.every((segment) => segment.speaker !== 'practice')).toBeTruthy()
  expect(document.purchases.length).toBeGreaterThan(0)
  expect(document.credits).toBeTruthy()
  // The synthetic policy excludes support-audit summaries and third-party speech.
  expect(document.support_audit).toHaveLength(0)
  const dump = JSON.stringify(document)
  expect(dump).not.toContain(PILOT_AGENT.email)
  expect(dump).not.toContain('sk_test')
  expect(dump).not.toContain('whsec_')
  expect(dump).not.toContain('"speaker":"practice"')

  const after = await (async () => {
    const response = await request.get(`${ACCOUNT}/__e2e/privacy/counts?user=${encodeURIComponent(ownerUserId)}`)
    return (await response.json()) as Record<string, number>
  })()
  expect(after.data_rights_records).toBeGreaterThan(before.data_rights_records)

  const logs = await (await request.get(`${ACCOUNT}/__e2e/logs`)).text()
  expect(logs).not.toContain(SENSITIVE_PATIENT)
  expect(logs).not.toContain(SENSITIVE_REASON)
  expect(logs).not.toContain(SENSITIVE_TRANSCRIPT)

  // A different account cannot read the owner's call request (IDOR 404).
  const otherContext = await loopbackContext(browser)
  try {
    const otherPage = await otherContext.newPage()
    const suffix = unique('other')
    await seedSession(otherPage, `pilot-other-${suffix}@example.test`, `pilot-other-uid-${suffix}`, { phone: true })
    expect((await otherContext.request.get(`${ACCOUNT}/api/v1/call-requests/${firstRequestId}`)).status()).toBe(404)
    expect((await otherContext.request.get(`${ACCOUNT}/api/v1/notifications`)).ok()).toBeTruthy()
  } finally {
    await otherContext.close()
  }
})

test('pilot credit expiry and retention honor the reviewed test policy and holds', async ({ page, request }) => {
  test.setTimeout(120_000)
  // Move forward past the call/credit-notification watermarks established by earlier
  // tests; rewinding the fixture clock would make new source facts look historical.
  await request.get(`${ACCOUNT}/__e2e/clock?offset_seconds=2000`)
  const suffix = unique('retention')
  const email = `pilot-retention-${suffix}@example.test`
  const uid = `pilot-retention-uid-${suffix}`
  await seedSession(page, email, uid, { phone: true })
  const retentionUserId = await userId(page)
  const requestId = await createRequestViaAPI(page, 'retention')
  await driveCall(page, email)
  const driven = (await (await page.request.get(`${ACCOUNT}/api/v1/call-requests/${requestId}`)).json()) as { status: string; attempts: Array<unknown> }
  expect(driven.status).toBe('completed')
  await runNotifications(page)

  const counts = async () => {
    const response = await page.request.get(`${ACCOUNT}/__e2e/privacy/counts?user=${encodeURIComponent(retentionUserId)}`)
    expect(response.ok()).toBeTruthy()
    return (await response.json()) as Record<string, number>
  }
  const before = await counts()
  expect(before.transcript).toBeGreaterThan(0)
  expect(before.call_health).toBeGreaterThan(0)
  expect(before.notifications).toBeGreaterThan(0)
  expect(before.financial_records).toBeGreaterThan(0)

  const emailsBeforeExpiry = (await emailCapture(page)).length
  const grant = await page.request.get(
    `${ACCOUNT}/__e2e/credits/grant?email=${encodeURIComponent(email)}&credits=1&expires_in_seconds=60`,
  )
  expect(grant.status()).toBe(204)
  expect((await page.request.get(`${ACCOUNT}/__e2e/clock?advance_seconds=120`)).status()).toBe(204)
  await runNotifications(page)
  const notificationPage = (await (await page.request.get(`${ACCOUNT}/api/v1/notifications`)).json()) as {
    notifications: Array<{ kind: string; subject_id: string }>
  }
  expect(notificationPage.notifications.filter((item) => item.kind === 'credit_expired')).toHaveLength(1)
  expect(notificationPage.notifications.some((item) => item.subject_id === requestId)).toBeTruthy()
  expect((await emailCapture(page)).length).toBe(emailsBeforeExpiry + 1)

  const holdResponse = await page.request.get(
    `${ACCOUNT}/__e2e/retention/hold?user=${encodeURIComponent(retentionUserId)}&class=call_health&reason_code=pilot_hold&ticket=E2E-HOLD`,
  )
  expect(holdResponse.status()).toBe(200)
  const hold = (await holdResponse.json()) as { id: string }
  expect((await page.request.get(`${ACCOUNT}/__e2e/clock?advance_seconds=172800`)).status()).toBe(204)
  const firstRun = await page.request.get(`${ACCOUNT}/__e2e/retention/run`)
  expect(firstRun.ok()).toBeTruthy()
  const firstRunBody = (await firstRun.json()) as { claimed: boolean; counts: Record<string, number> }
  expect(firstRunBody.claimed).toBeTruthy()
  expect(firstRunBody.counts.transcript).toBeGreaterThan(0)
  expect(firstRunBody.counts.notifications).toBeGreaterThan(0)
  const heldCounts = await counts()
  expect(heldCounts.transcript).toBe(0)
  expect(heldCounts.notifications).toBe(0)
  expect(heldCounts.call_health).toBeGreaterThan(0)
  expect(heldCounts.financial_records).toBeGreaterThan(0)

  expect((await page.request.get(`${ACCOUNT}/__e2e/retention/hold/release?id=${encodeURIComponent(hold.id)}`)).status()).toBe(204)
  const secondRun = await page.request.get(`${ACCOUNT}/__e2e/retention/run`)
  expect(secondRun.ok()).toBeTruthy()
  const secondRunBody = (await secondRun.json()) as { counts: Record<string, number> }
  expect(secondRunBody.counts.call_health).toBeGreaterThan(0)
  const finalCounts = await counts()
  expect(finalCounts.call_health).toBe(0)
  expect(finalCounts.financial_records).toBeGreaterThan(0)
  const lastRun = await (await page.request.get(`${ACCOUNT}/__e2e/retention/last-run`)).json() as {
    found: boolean
    state: string
    policy_version: string
  }
  expect(lastRun.found).toBeTruthy()
  expect(lastRun.state).toBe('completed')
  expect(lastRun.policy_version).toBe('synthetic-e2e-pilot-policy')
})

test('pilot account deletion is provider-once, session-revoking, proof-bearing and idempotent', async ({ page, request }) => {
  test.setTimeout(120_000)
  // Monday morning in the fixture practice's opening window, after the earlier source
  // watermarks so the new completed call is a new fact.
  await request.get(`${ACCOUNT}/__e2e/clock?offset_seconds=3000`)
  const suffix = unique('delete')
  const email = `pilot-delete-${suffix}@example.test`
  const uid = `e2e-uid-${Buffer.from(email).toString('hex')}`
  await installFirebaseMock(page)
  await seedSession(page, email, uid, { phone: true })
  const deleteUserId = await userId(page)
  const deleteRequestId = await createRequestViaAPI(page, 'delete')
  await driveCall(page, email)
  const deleteDriven = (await (await page.request.get(`${ACCOUNT}/api/v1/call-requests/${deleteRequestId}`)).json()) as { status: string }
  expect(deleteDriven.status).toBe('completed')
  // Create the pending notification/outbox row without delivering it, then leave a
  // second confirmed (non-terminal) request for deletion cancellation.
  expect((await page.request.get(`${ACCOUNT}/__e2e/notifications/sweep`)).status()).toBe(204)
  const pendingStatus = (await (await page.request.get(`${ACCOUNT}/__e2e/notifications/status`)).json()) as {
    pending: number
  }
  expect(pendingStatus.pending).toBeGreaterThan(0)
  const second = await createRequestViaAPI(page, 'delete-pending')
  expect(second).toBeTruthy()
  const activeResponse = await request.get(
    `${ACCOUNT}/__e2e/calls/seed-active?email=${encodeURIComponent(email)}&request=${encodeURIComponent(second)}`,
  )
  expect(activeResponse.status()).toBe(200)
  const activeAttempt = (await activeResponse.json()) as { attempt_id: string }
  const emailsBeforeDeletion = (await emailCapture(page)).length

  await page.goto('/app/privacy')
  await expect(page.getByRole('heading', { name: 'Privacy & data' })).toBeVisible()
  await page.getByRole('checkbox', { name: /I understand sign-in will be removed immediately/ }).check()
  await page.getByRole('button', { name: 'Delete my account' }).click()
  await expect(page.getByRole('heading', { name: 'Confirm your identity' })).toBeVisible()
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('button', { name: 'Confirm identity' }).click()
  await expect(page).toHaveURL(/\/app\/sign-in\?deleted=1$/)

  const identityState = (await (await request.get(`${ACCOUNT}/__e2e/identity/state?uid=${encodeURIComponent(uid)}`)).json()) as {
    deleted: number
    calls: number
  }
  expect(identityState.deleted).toBe(1)
  expect(identityState.calls).toBe(1)
  const userState = (await (await request.get(`${ACCOUNT}/__e2e/user/state?user=${encodeURIComponent(deleteUserId)}`)).json()) as {
    status: string
    email_tombstoned: boolean
  }
  expect(userState.status).toBe('deletion_requested')
  expect(userState.email_tombstoned).toBeTruthy()

  // The data worker must cancel/wait for the synthetic active attempt instead of
  // deleting under it.
  const firstWorker = await request.get(`${ACCOUNT}/__e2e/privacy/deletions/run`)
  expect(firstWorker.ok()).toBeTruthy()
  const blockedResponse = await request.get(
    `${ACCOUNT}/__e2e/privacy/deletion-status?user=${encodeURIComponent(deleteUserId)}`,
  )
  expect(blockedResponse.ok()).toBeTruthy()
  const blocked = (await blockedResponse.json()) as { data_state: string; last_error_class: string }
  expect(blocked.data_state).toBe('blocked')
  expect(blocked.last_error_class).toBe('active_calls')

  expect((await request.get(`${ACCOUNT}/__e2e/calls/finish-active?attempt=${encodeURIComponent(activeAttempt.attempt_id)}`)).status()).toBe(204)
  const secondWorker = await request.get(`${ACCOUNT}/__e2e/privacy/deletions/run`)
  expect(secondWorker.ok()).toBeTruthy()
  const statusResponse = await request.get(
    `${ACCOUNT}/__e2e/privacy/deletion-status?user=${encodeURIComponent(deleteUserId)}`,
  )
  expect(statusResponse.ok()).toBeTruthy()
  const status = (await statusResponse.json()) as {
    found: boolean
    data_state: string
    steps: Array<{ data_class: string; state: string; rows_retained: number }>
  }
  expect(status.found).toBeTruthy()
  expect(status.data_state).toBe('completed')
  const step = (cls: string) => status.steps.find((entry) => entry.data_class === cls)
  expect(step('transcript')?.state).toBe('done')
  expect(step('call_health')?.state).toBe('done')
  expect(step('notifications')?.state).toBe('done')
  expect(step('financial_records')?.state).toBe('retained')
  expect(step('financial_records')?.rows_retained || 0).toBeGreaterThan(0)
  expect(step('support_audit')?.state).toBe('retained')

  const postCounts = (await (await request.get(`${ACCOUNT}/__e2e/privacy/counts?user=${encodeURIComponent(deleteUserId)}`)).json()) as Record<string, number>
  expect(postCounts.call_health).toBe(0)
  expect(postCounts.transcript).toBe(0)
  expect(postCounts.notifications).toBe(0)
  expect(postCounts.legal_acceptances).toBe(0)
  expect(postCounts.financial_records).toBeGreaterThan(0)
  expect(postCounts.identity_session).toBe(0)

  await runNotifications(page)
  const emailsAfterDeletion = await emailCapture(page)
  expect(emailsAfterDeletion.length).toBe(emailsBeforeDeletion)
  expect(emailsAfterDeletion.some((message) => message.recipient === email)).toBeFalsy()

  const repeatWorker = await request.get(`${ACCOUNT}/__e2e/privacy/deletions/run`)
  expect(repeatWorker.ok()).toBeTruthy()
  const repeatStatus = (await (await request.get(`${ACCOUNT}/__e2e/privacy/deletion-status?user=${encodeURIComponent(deleteUserId)}`)).json()) as { data_state: string }
  expect(repeatStatus.data_state).toBe('completed')
  const identityAfter = (await (await request.get(`${ACCOUNT}/__e2e/identity/state?uid=${encodeURIComponent(uid)}`)).json()) as { deleted: number; calls: number }
  expect(identityAfter.deleted).toBe(1)
  expect(identityAfter.calls).toBe(1)
})

test('pilot kill switch requires actor/reason, blocks dialing and can be re-enabled', async ({ page, request }) => {
  test.setTimeout(120_000)
  // Next day in an opening window, past the synthetic per-practice 24h contact limit.
  await request.get(`${ACCOUNT}/__e2e/clock?offset_seconds=88200`)
  const suffix = unique('switch')
  const email = `pilot-switch-${suffix}@example.test`
  const uid = `pilot-switch-uid-${suffix}`
  await seedSession(page, email, uid, { phone: true })
  const requestId = await createRequestViaAPI(page, 'switch')
  expect((await request.get(`${ACCOUNT}/__e2e/calls/switch?mode=disable`)).status()).toBe(400)
  expect((await request.get(`${ACCOUNT}/__e2e/calls/switch?mode=disable&actor=e2e&reason=synthetic%20pilot`)).status()).toBe(204)
  expect((await request.get(`${ACCOUNT}/__e2e/calls/scheduler`)).status()).toBe(204)
  const statusAfterDisable = (await (await page.request.get(`${ACCOUNT}/api/v1/call-requests/${requestId}`)).json()) as { status: string; attempt_count: number }
  expect(statusAfterDisable.status).toBe('confirmed')
  expect(statusAfterDisable.attempt_count).toBe(0)

  expect((await request.get(`${ACCOUNT}/__e2e/calls/switch?mode=cancel-active&actor=e2e&reason=synthetic%20pilot`)).status()).toBe(204)
  expect((await request.get(`${ACCOUNT}/__e2e/calls/scheduler`)).status()).toBe(204)
  const statusAfterCancelActive = (await (await page.request.get(`${ACCOUNT}/api/v1/call-requests/${requestId}`)).json()) as { status: string; attempt_count: number }
  expect(statusAfterCancelActive.status).toBe('confirmed')
  expect(statusAfterCancelActive.attempt_count).toBe(0)

  expect((await request.get(`${ACCOUNT}/__e2e/calls/switch?mode=enable`)).status()).toBe(400)
  expect((await request.get(`${ACCOUNT}/__e2e/calls/switch?mode=enable&actor=e2e&reason=synthetic%20pilot%20clear`)).status()).toBe(204)
  expect((await page.request.get(`${ACCOUNT}/__e2e/credits/grant?email=${encodeURIComponent(email)}&credits=2&expires_in_seconds=3600`)).status()).toBe(204)
  expect((await request.get(`${ACCOUNT}/__e2e/calls/scheduler`)).status()).toBe(204)
  expect((await request.get(`${ACCOUNT}/__e2e/calls/scheduler`)).status()).toBe(204)
  await expect
    .poll(async () => {
      const response = await page.request.get(`${ACCOUNT}/api/v1/call-requests/${requestId}`)
      const body = (await response.json()) as { status: string }
      return body.status
    })
    .toBe('completed')
})
