import AxeBuilder from '@axe-core/playwright'

import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`

test.use({ baseURL: ACCOUNT })

async function createConfirmedRequest(page: import('@playwright/test').Page, request: import('@playwright/test').APIRequestContext, label: string) {
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const email = `stage4b-${label}-${unique}@example.test`
  const uid = `stage4b-uid-${label}-${unique}`
  await request.get(`${ACCOUNT}/__e2e/call-consent?mode=ready`)
  await page.goto(`/__e2e/seed-session?${new URLSearchParams({ email, uid, phone: 'verified' }).toString()}`)
  await expect(page).toHaveURL(/\/app\/account/)
  await page.goto('/app/search')
  await expect(page.getByText('Synthetic Practice One')).toBeVisible()
  await page.getByRole('button', { name: 'Use this practice' }).first().click()
  await expect(page.getByRole('heading', { name: 'New call card' })).toBeVisible()
  await page.getByLabel('Requester full name').fill('Synthetic Requester')
  await page.getByLabel('Patient full name').fill('Synthetic Patient')
  await page.getByLabel('Reason for the call').fill('Synthetic check-up')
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
  await expect(page.getByRole('heading', { name: 'Call request' })).toBeVisible()
  await expect(page.getByText('Confirmed').first()).toBeVisible()
  return { email, requestId: page.url().split('/').pop()! }
}

test('live transcript shows confirmed assistant/STT finals, labelled machine translation and survives reconnect', async ({ page, request }) => {
  // Abort the first transcript stream connection: EventSource reconnects and the
  // server's snapshot is authoritative, so the transcript must still appear.
  let aborted = false
  await page.route('**/transcript/stream', async (route) => {
    if (!aborted) {
      aborted = true
      await route.abort()
      return
    }
    await route.continue()
  })
  const { email, requestId } = await createConfirmedRequest(page, request, 'live')
  // Collect only the request-page console/network errors; setup navigations may abort
  // their own in-flight account requests.
  const errors: string[] = []
  const failedRequests: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text())
  })
  page.on('requestfailed', (failed) => failedRequests.push(failed.url()))

  const driven = request.get(`${ACCOUNT}/__e2e/calls/drive?email=${encodeURIComponent(email)}`)
  // The fixture runner emits while the attempt is still in_call; the panel opens from
  // the scheduled/calling request SSE and receives live segment events.
  await expect(page.getByRole('heading', { name: 'Live transcript' })).toBeVisible({ timeout: 10_000 })
  await expect(page.getByText('Guten Tag, ich bin der KI-Assistent.', { exact: true })).toBeVisible({ timeout: 10_000 })
  await expect(page.getByText('Ich hätte gern einen Termin.', { exact: true })).toBeVisible()
  await expect(page.getByText('Machine translation').first()).toBeVisible({ timeout: 10_000 })
  await expect(page.getByText('[fake en] Ich hätte gern einen Termin.')).toBeVisible()
  const response = await driven
  expect(response.status()).toBe(204)

  await expect(page.getByText('Completed')).toBeVisible({ timeout: 10_000 })
  await expect(page.getByRole('heading', { name: 'Live transcript' })).toBeVisible()
  await expect(page.getByText('[fake en] Guten Tag, ich bin der KI-Assistent.')).toBeVisible()
  expect(aborted).toBe(true)

  // A reload re-snapshots history from the server; the transcript is still owner-only.
  await page.reload()
  await expect(page.getByText('Completed')).toBeVisible({ timeout: 10_000 })
  await expect(page.getByRole('heading', { name: 'Live transcript' })).toBeVisible()
  await expect(page.getByText('[fake en] Ich hätte gern einen Termin.')).toBeVisible({ timeout: 10_000 })
  const responsePage = await page.request.get(`${ACCOUNT}/app/requests/${requestId}`)
  expect(responsePage.ok()).toBeTruthy()
  expect(responsePage.headers()['x-robots-tag']).toBe('noindex, nofollow')
  const stored = await page.evaluate(() => `${JSON.stringify({ ...localStorage })}${JSON.stringify({ ...sessionStorage })}`)
  expect(stored).not.toContain('Ich hätte gern einen Termin')
  expect(page.url()).not.toContain('Ich hätte gern einen Termin')

  // The transcript panel has no serious/critical axe issues.
  const axe = await new AxeBuilder({ page }).include('[data-testid="transcript-panel"]').analyze()
  const serious = axe.violations.filter(
    (violation) => violation.impact === 'serious' || violation.impact === 'critical',
  )
  expect(serious, JSON.stringify(serious, null, 2)).toEqual([])

  // Mobile and synthetic RTL layouts must not overflow horizontally.
  await page.setViewportSize({ width: 390, height: 844 })
  const mobileOverflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(mobileOverflow.scrollWidth).toBeLessThanOrEqual(mobileOverflow.clientWidth)
  await page.evaluate(() => {
    document.documentElement.dir = 'rtl'
  })
  const rtlOverflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(rtlOverflow.scrollWidth).toBeLessThanOrEqual(rtlOverflow.clientWidth)
  // Aborting the first EventSource connection is the only expected failed request and
  // console error; everything else must be clean.
  expect(failedRequests.length).toBeGreaterThan(0)
  expect(failedRequests.some((url) => url.includes('/transcript/stream'))).toBe(true)
  // Page reload also aborts the request-status EventSource, which is expected.
  expect(
    failedRequests.filter(
      (url) => !url.includes('/transcript/stream') && !url.endsWith('/events'),
    ),
  ).toEqual([])
  expect(
    errors.filter(
      (message) => !message.includes('transcript/stream') && !message.includes('Failed to load resource'),
    ),
  ).toEqual([])
})
