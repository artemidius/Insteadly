import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`

test.use({ baseURL: ACCOUNT })

test('completed call request appears once in the notification centre and can be marked read', async ({ page, request }) => {
  const errors: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text())
  })
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const email = `stage5a-${unique}@example.test`
  const uid = `stage5a-uid-${unique}`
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
  await page.getByLabel(/I accept Fixture call and transcript consent/).check()
  await page.getByRole('button', { name: 'Review and confirm' }).click()
  await expect(page).toHaveURL(/\/app\/requests\/[a-f0-9]{32}$/)
  await expect(page.getByText('Confirmed').first()).toBeVisible()
  const driven = await request.get(`${ACCOUNT}/__e2e/calls/drive?email=${encodeURIComponent(email)}`)
  expect(driven.status()).toBe(204)
  await expect(page.getByText('Completed')).toBeVisible()

  // The test-only sweep derives the event from the committed terminal request exactly
  // once. Running it twice must not duplicate the in-app row.
  expect((await request.get(`${ACCOUNT}/__e2e/notifications/run`)).status()).toBe(204)
  expect((await request.get(`${ACCOUNT}/__e2e/notifications/run`)).status()).toBe(204)
  await page.goto('/app/notifications')
  await expect(page.getByRole('heading', { name: 'Notifications' })).toBeVisible()
  await expect(page.getByText('Call request update')).toHaveCount(1)
  await expect(page.getByText('Booked')).toBeVisible()
  await expect(page.getByText('Unread', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Mark as read' }).click()
  await expect(page.getByText('Read', { exact: true })).toBeVisible()
  // The owner preference form is available and email is clearly off in this fixture.
  await expect(page.getByText(/Email delivery is not enabled/)).toBeVisible()

  const response = await request.get(`${ACCOUNT}/app/notifications`)
  expect(response.ok()).toBeTruthy()
  expect(response.headers()['x-robots-tag']).toBe('noindex, nofollow')
  const stored = await page.evaluate(() => `${JSON.stringify({ ...localStorage })}${JSON.stringify({ ...sessionStorage })}`)
  expect(stored).not.toContain('Synthetic Patient')
  expect(stored).not.toContain('Synthetic Practice')
  expect(errors).toEqual([])
})
