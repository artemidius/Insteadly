import AxeBuilder from '@axe-core/playwright'

import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`

test.use({ baseURL: ACCOUNT })

async function seed(page: import('@playwright/test').Page, phoneVerified: boolean) {
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const email = `stage3a-${unique}@example.test`
  const uid = `stage3a-uid-${unique}`
  const query = new URLSearchParams({ email, uid })
  if (phoneVerified) query.set('phone', 'verified')
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account/)
}

test.beforeEach(async ({ request }) => {
  await request.get(`${ACCOUNT}/__e2e/call-consent?mode=ready`)
  await request.get(`${ACCOUNT}/__e2e/assistant?mode=on`)
})

test('synthetic search, card draft, assistant proposal, explicit confirm and request', async ({ page }) => {
  const errors: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text())
  })
  await seed(page, true)
  const response = await page.request.get(`${ACCOUNT}/app/search`)
  expect(response.ok()).toBeTruthy()
  expect(response.headers()['x-robots-tag']).toBe('noindex, nofollow')

  await page.goto('/app/search')
  await expect(page.getByRole('heading', { name: 'Find a practice' })).toBeVisible()
  await expect(page.getByText('Synthetic Practice One')).toBeVisible()
  await expect(page.getByTestId('synthetic-banner')).toBeVisible()
  await expect(page.getByText(/Availability is confirmed by calling/).first()).toBeVisible()
  await page.getByRole('button', { name: 'Use this practice' }).first().click()
  await expect(page).toHaveURL(/\/app\/call-cards\/new\?practice=[a-f0-9]{32}&market=at-vienna$/)
  await expect(page.getByRole('heading', { name: 'New call card' })).toBeVisible()

  await page.getByLabel('Requester full name').fill('Synthetic Requester')
  await page.getByLabel('Patient full name').fill('Synthetic Patient')
  await page.getByLabel('Reason for the call').fill('Synthetic check-up')
  await page.getByLabel('Call language').selectOption('en')
  await page.getByLabel('Describe what you want in your own words').fill('Synthetic appointment reason')
  await page.getByRole('button', { name: 'Get suggestions' }).click()
  await expect(page.getByText('Reason: Synthetic appointment reason')).toBeVisible()
  await page.getByRole('button', { name: 'Apply' }).first().click()
  await expect(page.getByLabel('Reason for the call')).toHaveValue('Synthetic appointment reason')
  await page.getByRole('button', { name: 'Save draft' }).click()
  await expect(page).toHaveURL(/\/app\/call-cards\/[a-f0-9]{32}$/)
  await expect(page.getByRole('heading', { name: 'Edit call card' })).toBeVisible()

  await page.getByLabel('I reviewed this call card revision.').check()
  await page.getByLabel('I am authorized to request this call.').check()
  await page.getByLabel(/I accept Fixture call consent/).check()
  await page.getByLabel(/I accept Fixture health data consent/).check()
  await page.getByLabel(/I accept Fixture call and transcript consent/).check()
  await page.getByRole('button', { name: 'Review and confirm' }).click()
  await expect(page).toHaveURL(/\/app\/requests\/[a-f0-9]{32}$/)
  await expect(page.getByRole('heading', { name: 'Call request' })).toBeVisible()
  await expect(page.getByText('Synthetic Practice One')).toBeVisible()
  await expect(page.getByText('Demo data — not real practices').first()).toBeVisible()

  const stored = await page.evaluate(() => `${JSON.stringify({ ...localStorage })}${JSON.stringify({ ...sessionStorage })}`)
  expect(stored).not.toContain('Synthetic appointment reason')
  expect(stored).not.toContain('Synthetic Patient')
  expect(page.url()).not.toContain('Synthetic')
  expect(errors).toEqual([])
})

test('unverified phone still searches but call cards show the phone gate', async ({ page }) => {
  await seed(page, false)
  await page.goto('/app/search')
  await expect(page.getByRole('heading', { name: 'Find a practice' })).toBeVisible()
  await expect(page.getByText('Synthetic Practice One')).toBeVisible()
  await page.goto('/app/call-cards')
  await expect(page.getByRole('heading', { name: 'Phone verification required' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Go to account' })).toBeVisible()
})

test('unavailable call consent is a safe state', async ({ page, request }) => {
  await seed(page, true)
  await request.get(`${ACCOUNT}/__e2e/call-consent?mode=unavailable`)
  await page.goto('/app/call-cards')
  await expect(page.getByText('Call consent documents are not available yet, so confirmation is disabled.')).toBeVisible()
  await request.get(`${ACCOUNT}/__e2e/call-consent?mode=ready`)
})

test('assistant off leaves the form usable', async ({ page, request }) => {
  await seed(page, true)
  await request.get(`${ACCOUNT}/__e2e/assistant?mode=off`)
  await page.goto('/app/call-cards/new?any=1&market=at-vienna')
  await expect(page.getByRole('heading', { name: 'New call card' })).toBeVisible()
  await expect(page.getByText(/Availability is confirmed by calling/).first()).toBeVisible()
  await expect(page.getByTestId('card-synthetic-banner')).toBeVisible()
  await page.getByLabel('Describe what you want in your own words').fill('Synthetic message')
  await page.getByRole('button', { name: 'Get suggestions' }).click()
  await expect(page.getByText('The assistant is not available. You can continue with the form.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Save draft' })).toBeVisible()
  await request.get(`${ACCOUNT}/__e2e/assistant?mode=on`)
})

test('3A screens pass axe and keyboard focus', async ({ page }) => {
  await seed(page, true)
  await page.goto('/app/search')
  await expect(page.getByRole('heading', { name: 'Find a practice' })).toBeVisible()
  await expect(page.getByText('Synthetic Practice One')).toBeVisible()
  const results = await new AxeBuilder({ page }).analyze()
  const serious = results.violations.filter((violation) => violation.impact === 'serious' || violation.impact === 'critical')
  expect(serious, JSON.stringify(serious, null, 2)).toEqual([])

  await page.goto('/app/call-cards/new?any=1&market=at-vienna')
  await expect(page.getByRole('heading', { name: 'New call card' })).toBeVisible()
  await page.keyboard.press('Tab')
  await expect(page.locator(':focus')).toBeVisible()
  const formResults = await new AxeBuilder({ page }).analyze()
  const formSerious = formResults.violations.filter((violation) => violation.impact === 'serious' || violation.impact === 'critical')
  expect(formSerious, JSON.stringify(formSerious, null, 2)).toEqual([])
})

test('3A screens have no mobile overflow and handle synthetic RTL', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await seed(page, true)
  for (const path of ['/app/search', '/app/call-cards', '/app/call-cards/new?any=1&market=at-vienna']) {
    await page.goto(path)
    await expect(page.locator('h1')).toBeVisible()
    const overflow = await page.evaluate(() => ({
      scrollWidth: document.documentElement.scrollWidth,
      clientWidth: document.documentElement.clientWidth,
    }))
    expect(overflow.scrollWidth, JSON.stringify(overflow)).toBeLessThanOrEqual(overflow.clientWidth)
    await page.evaluate(() => {
      document.documentElement.dir = 'rtl'
    })
    const rtlOverflow = await page.evaluate(() => ({
      scrollWidth: document.documentElement.scrollWidth,
      clientWidth: document.documentElement.clientWidth,
    }))
    expect(rtlOverflow.scrollWidth, JSON.stringify(rtlOverflow)).toBeLessThanOrEqual(rtlOverflow.clientWidth)
  }
})
