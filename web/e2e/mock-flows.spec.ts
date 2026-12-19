import { expect, test } from './support'

const DEMO = `http://127.0.0.1:${process.env.INSTEADLY_E2E_DEMO_PORT || '18085'}`

test.use({ baseURL: DEMO })

async function seedDemoSession(page: import('@playwright/test').Page) {
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const email = `demo-flow-${unique}@example.test`
  const uid = `demo-flow-uid-${unique}`
  const query = new URLSearchParams({ email, uid, phone: 'verified' })
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account$/)
}

test('demo seed, search, assistant, provisional consent, live transcript, booked outcome and appointment', async ({ page }) => {
  const consoleErrors: string[] = []
  const pageErrors: string[] = []
  const requests: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') consoleErrors.push(message.text())
  })
  page.on('pageerror', (error) => pageErrors.push(error.message))
  page.on('request', (request) => requests.push(request.url()))

  await seedDemoSession(page)

  // First visit seeds through the real services and refetches the owner dashboard.
  await page.goto('/app/')
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
  await expect(page.getByTestId('demo-banner')).toContainText('Demo data.')
  await expect(page.getByText('Demo General Medicine Practice One').first()).toBeVisible()
  await expect(page.getByText('Appointment booked').first()).toBeVisible()
  await expect(page.getByTestId('demo-seed-error')).toHaveCount(0)

  // Search is the labelled demo directory, never real contact data.
  await page.goto('/app/search')
  await expect(page.getByRole('heading', { name: 'Find a practice' })).toBeVisible()
  await expect(page.getByText('Demo General Medicine Practice One')).toBeVisible()
  await expect(page.getByTestId('synthetic-banner')).toHaveText('Demo data — not real practices')
  await expect(page.getByRole('button', { name: 'Use this practice' }).first()).toBeVisible()

  // Any-suitable call card with the deterministic demo assistant.
  await page.goto('/app/call-cards/new?any=1&market=at-vienna')
  await expect(page.getByRole('heading', { name: 'New call card' })).toBeVisible()
  await expect(page.getByTestId('card-synthetic-banner')).toBeVisible()
  await page.getByLabel('Requester full name').fill('Demo Requester')
  await page.getByLabel('Patient full name').fill('Demo Patient')
  await page.getByLabel('Reason for the call').fill('Demo appointment reason')
  await page.getByLabel('Call language').selectOption('de')
  await page.getByLabel('Describe what you want in your own words').fill('Haut Termin Demo')
  await page.getByRole('button', { name: 'Get suggestions' }).click()
  await expect(page.getByText('Reason: Demo appointment reason')).toBeVisible()
  await page.getByRole('button', { name: 'Apply' }).first().click()
  await page.getByRole('button', { name: 'Save draft' }).click()
  await expect(page).toHaveURL(/\/app\/call-cards\/[a-f0-9]{32}$/)

  await page.getByLabel('I reviewed this call card revision.').check()
  await page.getByLabel('I am authorized to request this call.').check()
  await page.getByLabel(/I accept Call consent and AI disclosure \(provisional\)/).check()
  await page.getByLabel(/I accept Health data consent \(provisional\)/).check()
  await page.getByLabel(/I accept Call transcript consent \(provisional\)/).check()
  await page.getByRole('button', { name: 'Review and confirm' }).click()
  await expect(page).toHaveURL(/\/app\/requests\/[a-f0-9]{32}$/)

  // The real scheduler + non-dialling mock runner produce a booked outcome, appointment,
  // live transcript and confirmation reference through the existing request page.
  await expect(page.getByRole('heading', { name: 'Call request' })).toBeVisible()
  await expect(page.getByText('Appointment booked').first()).toBeVisible()
  await expect(page.getByText(/DEMO-[A-Z0-9]+/).first()).toBeVisible()
  await expect(page.getByText('Demo Doctor').first()).toBeVisible()
  await expect(page.getByText('Live transcript')).toBeVisible()
  await expect(page.getByText('Guten Tag, ich bin ein KI-Assistent. Dieser Anruf ist ein Demo-Anruf mit Demo-Daten.')).toBeVisible()
  await expect(page.getByText('Hello, I am an AI assistant. This call is a demo call with demo data.')).toBeVisible()

  // Mobile layout has no horizontal overflow on the demo surfaces.
  await page.setViewportSize({ width: 390, height: 844 })
  for (const path of ['/app/', '/app/search', page.url()]) {
    await page.goto(path)
    await expect(page.locator('h1')).toBeVisible()
    const overflow = await page.evaluate(() => ({
      scrollWidth: document.documentElement.scrollWidth,
      clientWidth: document.documentElement.clientWidth,
    }))
    expect(overflow.scrollWidth, path).toBeLessThanOrEqual(overflow.clientWidth)
  }

  expect(consoleErrors).toEqual([])
  expect(pageErrors).toEqual([])
  for (const url of requests) {
    const parsed = new URL(url)
    expect(['127.0.0.1', 'localhost']).toContain(parsed.hostname)
  }
})

test('demo seed is idempotent and the unverified-phone gate is not bypassed', async ({ page }) => {
  await seedDemoSession(page)
  await page.goto('/app/')
  await expect(page.getByText('Demo General Medicine Practice One').first()).toBeVisible()
  const first = await page.request.post(`${DEMO}/api/v1/demo/seed`)
  expect(first.ok()).toBeTruthy()
  const firstBody = (await first.json()) as { request_id: string; already_seeded: boolean }
  expect(firstBody.already_seeded).toBe(true)
  const second = await page.request.post(`${DEMO}/api/v1/demo/seed`)
  const secondBody = (await second.json()) as { request_id: string; already_seeded: boolean }
  expect(secondBody.request_id).toBe(firstBody.request_id)
  expect(secondBody.already_seeded).toBe(true)

  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  await page.goto(`/__e2e/seed-session?email=no-phone-${unique}@example.test&uid=no-phone-uid-${unique}`)
  await expect(page).toHaveURL(/\/app\/account$/)
  const blocked = await page.request.post(`${DEMO}/api/v1/demo/seed`)
  expect(blocked.status()).toBe(403)
})
