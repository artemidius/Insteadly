import AxeBuilder from '@axe-core/playwright'

import { installFirebaseMock } from './firebase-mock'
import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`
const PILOT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_PILOT_PORT || '18083'}`

test.use({ baseURL: ACCOUNT })

async function seed(page: import('@playwright/test').Page) {
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const email = `credits-${unique}@example.test`
  const uid = `credits-uid-${unique}`
  const query = new URLSearchParams({ email, uid, phone: 'verified' })
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account/)
}

async function expectNoOverflow(page: import('@playwright/test').Page) {
  const overflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(overflow.scrollWidth, JSON.stringify(overflow)).toBeLessThanOrEqual(overflow.clientWidth)
}

async function tabUntil(page: import('@playwright/test').Page, label: string) {
  for (let i = 0; i < 100; i++) {
    await page.keyboard.press('Tab')
    const matches = await page.evaluate(
      (target) => (document.activeElement as HTMLElement | null)?.textContent?.trim() === target,
      label,
    )
    if (matches) return
  }
  throw new Error(`keyboard focus did not reach ${label}`)
}

test.afterEach(async ({ request }) => {
  await request.get(`${ACCOUNT}/__e2e/credits?mode=test`)
})

test('public pricing CTA leads to the preselected test-mode purchase, balance, lot, ledger, receipt and refund', async ({ page }) => {
  const errors: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text())
  })
  await seed(page)
  const headers = await page.request.get(`${ACCOUNT}/app/credits`)
  expect(headers.ok()).toBeTruthy()
  expect(headers.headers()['x-robots-tag']).toBe('noindex, nofollow')

  await page.goto('/en/pricing')
  await expect(page.getByRole('heading', { name: 'Pricing' })).toBeVisible()
  await page.locator('a[href="/app/credits?pack=calls-5"]').click()
  await expect(page).toHaveURL(/\/app\/credits\?pack=calls-5$/)
  await expect(page.getByRole('heading', { name: 'Call credits' })).toBeVisible()
  const selectedRow = page.locator('tr.credits-pack-selected')
  await expect(selectedRow).toContainText('5')
  const buy = selectedRow.getByRole('button', { name: 'Buy' })
  await expect(buy).toBeVisible()
  await expect(buy).toBeFocused()
  await buy.click()
  await expect(page).toHaveURL(/\/__e2e\/fake-stripe\/checkout/)
  await page.getByRole('link', { name: 'Pay (test)' }).click()
  await expect(page).toHaveURL(/\/app\/credits\?checkout=success&purchase=[a-f0-9]{32}$/)
  await expect(page.getByRole('heading', { name: 'Purchase confirmed' })).toBeVisible()
  await expect(page.getByText('Grant').first()).toBeVisible()
  await expect(page.getByText('Active').first()).toBeVisible()
  await expect(page.getByRole('link', { name: 'View receipt' })).toHaveAttribute('href', /receipt\.e2e\.test/)
  const purchaseID = new URL(page.url()).searchParams.get('purchase')
  expect(purchaseID).toBeTruthy()

  await page.goto(`/__e2e/fake-stripe/refund?purchase=${purchaseID}`)
  await expect(page).toHaveURL(/\/app\/credits\?checkout=success&purchase=/)
  await expect(page.getByText('Refunded').first()).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Payment processing' })).toHaveCount(0)
  const bodyText = await page.locator('body').innerText()
  expect(bodyText).not.toContain('cs_test_')
  expect(bodyText).not.toContain('pi_test_')
  expect(bodyText).not.toContain('cs_test_')
  const results = await new AxeBuilder({ page }).analyze()
  const serious = results.violations.filter(
    (violation) => violation.impact === 'serious' || violation.impact === 'critical',
  )
  expect(serious, JSON.stringify(serious, null, 2)).toEqual([])
  expect(errors).toEqual([])
})

test('signed-out pricing Buy follows the auth return path to the preselected pack and phone gate', async ({ page }) => {
  await installFirebaseMock(page, ACCOUNT)
  const email = `credits-auth-${Date.now()}-${Math.random().toString(36).slice(2)}@example.test`
  await page.goto('/en/pricing')
  await page.locator('a[href="/app/credits?pack=calls-10"]').click()
  await expect(page).toHaveURL(/\/app\/sign-in\?return=/)
  const signIn = new URL(page.url())
  expect(signIn.pathname).toBe('/app/sign-in')
  expect(signIn.searchParams.get('return')).toBe('/app/credits?pack=calls-10')
  await page.getByLabel('Email').fill(email)
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/app\/consent$/)
  await page.getByRole('checkbox').nth(0).check()
  await page.getByRole('checkbox').nth(1).check()
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page).toHaveURL(/\/app\/credits\?pack=calls-10$/)
  const selectedRow = page.locator('tr.credits-pack-selected')
  await expect(selectedRow).toContainText('10')
  await expect(selectedRow.getByRole('button', { name: 'Buy' })).toBeDisabled()
  await expect(page.getByText(/Verify your phone in your account before buying call credits/)).toBeVisible()
})

test('cancel and failed payment states are display-only', async ({ page }) => {
  await seed(page)
  await page.goto('/app/credits')
  await page.getByRole('button', { name: 'Buy' }).first().click()
  await expect(page).toHaveURL(/\/__e2e\/fake-stripe\/checkout/)
  await page.getByRole('link', { name: 'Cancel' }).click()
  await expect(page).toHaveURL(/\/app\/credits\?checkout=cancelled$/)
  await expect(page.getByRole('heading', { name: 'Checkout cancelled' })).toBeVisible()

  await page.goto('/app/credits')
  await page.getByRole('button', { name: 'Buy' }).first().click()
  await expect(page).toHaveURL(/\/__e2e\/fake-stripe\/checkout/)
  await page.getByRole('link', { name: 'Fail payment (test)' }).click()
  await expect(page).toHaveURL(/\/app\/credits\?checkout=success&purchase=/)
  await expect(page.getByText('Payment failed').first()).toBeVisible()
})

test('disabled checkout state is explained and grants nothing', async ({ page, request }) => {
  await seed(page)
  await request.get(`${ACCOUNT}/__e2e/credits?mode=disabled`)
  await page.goto('/app/credits')
  await expect(page.getByText('Call-pack checkout is not enabled in this deployment.').first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'Buy' })).toHaveCount(0)
})


test('keyboard purchase and public-pricing navigation path', async ({ page }) => {
  await seed(page)
  await page.goto('/app/credits')
  await expect(page.getByRole('heading', { name: 'Call credits' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Buy' }).first()).toBeVisible()
  await tabUntil(page, 'Buy')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/__e2e\/fake-stripe\/checkout/)
  await tabUntil(page, 'Pay (test)')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/app\/credits\?checkout=success&purchase=/)
  await expect(page.getByRole('heading', { name: 'Purchase confirmed' })).toBeVisible()

  await page.goto('/app/credits')
  await expect(page.getByRole('link', { name: 'Read the public pricing page' })).toBeVisible()
  await tabUntil(page, 'Read the public pricing page')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/en\/pricing$/)
  await expect(page.getByRole('heading', { name: 'Pricing' })).toBeVisible()
})

test('promo code redemption adds a real promo lot, clears the input and refuses replay without echo', async ({ page, request }) => {
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const adminEmail = `promo-admin-${unique}@example.test`
  const seedAdmin = new URLSearchParams({ email: adminEmail, uid: `promo-admin-uid-${unique}`, admin: '1' })
  expect((await request.get(`${ACCOUNT}/__e2e/seed-session?${seedAdmin.toString()}`)).ok()).toBeTruthy()
  const created = await request.get(
    `${ACCOUNT}/__e2e/promos/create?${new URLSearchParams({
      email: adminEmail,
      points: '25',
      activate_before: '2035-01-01',
    }).toString()}`,
  )
  expect(created.ok()).toBeTruthy()
  const { code } = (await created.json()) as { id: string; code: string; points: number }
  expect(code).toMatch(/^[0123456789ABCDEFGHJKMNPQRSTVWXYZ]{12}$/)

  const errors: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text())
  })
  const email = `credits-promo-${unique}@example.test`
  const query = new URLSearchParams({ email, uid: `credits-promo-uid-${unique}`, phone: 'verified' })
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account/)
  await page.goto('/app/credits')
  const input = page.getByRole('textbox', { name: 'Promo code' })
  const formatted = code.toLowerCase().replace(/(.{4})(?=.)/g, '$1-')
  await input.fill(` ${formatted} `)
  await page.getByRole('button', { name: 'Apply code' }).click()
  const status = page.getByRole('status').filter({ hasText: 'Promo code applied' })
  await expect(status).toContainText('25')
  await expect(input).toHaveValue('')
  expect(page.url()).not.toContain(code)
  const balance = page.locator('section[aria-labelledby="credits-balance-heading"]')
  await expect(balance.getByText('Promo code').first()).toBeVisible()
  await expect(balance.locator('dd').first()).toHaveText('25')
  expect(await page.evaluate(() => `${JSON.stringify(window.localStorage)}${JSON.stringify(window.sessionStorage)}`)).not.toContain(
    code,
  )

  await input.fill(code)
  await page.getByRole('button', { name: 'Apply code' }).click()
  await expect(page.getByText('You have already activated this promo code.')).toBeVisible()
  await expect(page.locator('body')).not.toContainText(code)
  await expect(balance.locator('dd').first()).toHaveText('25')
  expect(errors.filter((text) => !text.includes('409 (Conflict)'))).toEqual([])
})

test.describe('credits expiry via the fixture clock', () => {
  test.use({ baseURL: PILOT })

  test('advancing past validity expires the lot and records an expire entry', async ({ page, request }) => {
    await request.get(`${PILOT}/__e2e/clock?reset=1`)
    try {
      await seed(page)
      await page.goto('/app/credits?pack=calls-5')
      const selectedRow = page.locator('tr.credits-pack-selected')
      await expect(selectedRow).toContainText('5')
      await selectedRow.getByRole('button', { name: 'Buy' }).click()
      await expect(page).toHaveURL(/\/__e2e\/fake-stripe\/checkout/)
      await page.getByRole('link', { name: 'Pay (test)' }).click()
      await expect(page).toHaveURL(/\/app\/credits\?checkout=success&purchase=/)
      await expect(page.getByRole('heading', { name: 'Purchase confirmed' })).toBeVisible()
      const balance = page.locator('section[aria-labelledby="credits-balance-heading"]')
      await expect(balance.getByText('Active').first()).toBeVisible()
      await expect(balance.locator('dd').first()).toHaveText('5')

      expect((await request.get(`${PILOT}/__e2e/clock?advance_seconds=${60 * 24 * 60 * 60}`)).status()).toBe(204)
      await page.reload()
      await expect(page.getByRole('heading', { name: 'Call credits' })).toBeVisible()
      await expect(balance.getByText('Expired').first()).toBeVisible()
      await expect(balance.locator('dd').first()).toHaveText('0')
      await expect(page.getByText('Expire').first()).toBeVisible()
      await expect(balance.getByText('Active')).toHaveCount(0)
    } finally {
      await request.get(`${PILOT}/__e2e/clock?reset=1`)
    }
  })
})

test.describe('credits mobile and synthetic RTL', () => {
  test.use({ viewport: { width: 390, height: 844 } })

  test('has no horizontal overflow in LTR or synthetic RTL', async ({ page }) => {
    await seed(page)
    await page.goto('/app/credits')
    await expect(page.getByRole('heading', { name: 'Call credits' })).toBeVisible()
    await page.getByRole('button', { name: 'Buy' }).first().click()
    await expect(page).toHaveURL(/\/__e2e\/fake-stripe\/checkout/)
    await page.getByRole('link', { name: 'Pay (test)' }).click()
    await expect(page.getByRole('heading', { name: 'Purchase confirmed' })).toBeVisible()
    await expectNoOverflow(page)

    await page.evaluate(() => {
      document.documentElement.dir = 'rtl'
    })
    await expect(page.locator('html')).toHaveAttribute('dir', 'rtl')
    await expectNoOverflow(page)
  })
})
