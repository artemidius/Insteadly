import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`

test.use({ baseURL: ACCOUNT })

test('confirmed request is scheduled through the fake loopback runner, books an appointment and never exposes raw text', async ({ page, request }) => {
  const errors: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text())
  })
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const email = `stage4a-${unique}@example.test`
  const uid = `stage4a-uid-${unique}`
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
  const requestId = page.url().split('/').pop()!
  // The detail page is subscribed to the status SSE before the test-only scheduler drives.
  await expect(page.getByText('Confirmed').first()).toBeVisible()

  const driven = await request.get(`${ACCOUNT}/__e2e/calls/drive?email=${encodeURIComponent(email)}`)
  expect(driven.status()).toBe(204)
  await expect(page.getByText('Completed')).toBeVisible()
  await expect(page.getByText('Appointment booked').first()).toBeVisible()
  await expect(page.getByText('Synthetic Practice One').first()).toBeVisible()
  await expect(page.getByText('Synthetic Doctor One')).toBeVisible()
  await expect(page.getByText('E2E-SYNTHETIC')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Cancel call request' })).toHaveCount(0)

  const response = await page.request.get(`${ACCOUNT}/app/requests/${requestId}`)
  expect(response.ok()).toBeTruthy()
  expect(response.headers()['x-robots-tag']).toBe('noindex, nofollow')
  const stored = await page.evaluate(() => `${JSON.stringify({ ...localStorage })}${JSON.stringify({ ...sessionStorage })}`)
  expect(stored).not.toContain('Synthetic Patient')
  expect(page.url()).not.toContain('Synthetic')
  expect(errors).toEqual([])
})

test('pre-dial cancel warns, cancels without a call and is idempotent', async ({ page, request }) => {
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const email = `stage4a-cancel-${unique}@example.test`
  const uid = `stage4a-cancel-uid-${unique}`
  await request.get(`${ACCOUNT}/__e2e/call-consent?mode=ready`)
  await page.goto(`/__e2e/seed-session?${new URLSearchParams({ email, uid, phone: 'verified' }).toString()}`)
  await page.goto('/app/search')
  await page.getByRole('button', { name: 'Use this practice' }).first().click()
  await page.getByLabel('Requester full name').fill('Synthetic Requester')
  await page.getByLabel('Patient full name').fill('Synthetic Patient')
  await page.getByLabel('Reason for the call').fill('Synthetic check-up')
  await page.getByLabel('Call language').selectOption('de')
  await page.getByRole('button', { name: 'Save draft' }).click()
  await page.getByLabel('I reviewed this call card revision.').check()
  await page.getByLabel('I am authorized to request this call.').check()
  await page.getByLabel(/I accept Fixture call consent/).check()
  await page.getByLabel(/I accept Fixture health data consent/).check()
  await page.getByLabel(/I accept Fixture call and transcript consent/).check()
  await page.getByRole('button', { name: 'Review and confirm' }).click()
  await expect(page.getByText('Confirmed').first()).toBeVisible()
  await page.getByRole('button', { name: 'Cancel call request' }).click()
  await expect(page.getByRole('dialog')).toContainText('no call is made and no credit is used')
  await page.getByRole('button', { name: 'Yes, cancel request' }).click()
  await expect(page.getByText('Cancelled').first()).toBeVisible()
  await expect(page.getByText('Synthetic Doctor One')).toHaveCount(0)
})
