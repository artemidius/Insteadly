import AxeBuilder from '@axe-core/playwright'

import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`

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

test('test-mode purchase, balance, lot, ledger, receipt and refund', async ({ page }) => {
  const errors: string[] = []
  page.on('console', (message) => {
    if (message.type() === 'error') errors.push(message.text())
  })
  await seed(page)
  const headers = await page.request.get(`${ACCOUNT}/app/credits`)
  expect(headers.ok()).toBeTruthy()
  expect(headers.headers()['x-robots-tag']).toBe('noindex, nofollow')

  await page.goto('/app/credits')
  await expect(page.getByRole('heading', { name: 'Call credits' })).toBeVisible()
  await expect(page.getByText(/Test mode: payments use Stripe test mode/)).toBeVisible()
  const buy = page.getByRole('button', { name: 'Buy' }).first()
  await expect(buy).toBeVisible()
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
