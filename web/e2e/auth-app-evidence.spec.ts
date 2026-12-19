import { mkdirSync } from 'node:fs'
import path from 'node:path'

import { installFirebaseMock } from './firebase-mock'
import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`
const EVIDENCE = path.resolve(process.cwd(), '../docs/evidence/phase6c')

test.use({ baseURL: ACCOUNT })

mkdirSync(EVIDENCE, { recursive: true })

async function capture(page: import('@playwright/test').Page, name: string) {
  for (const [suffix, width, height] of [
    ['desktop', 1440, 900],
    ['mobile', 390, 844],
    ['mobile-320', 320, 720],
  ] as const) {
    await page.setViewportSize({ width, height })
    await page.reload()
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await page.waitForLoadState('networkidle')
    const overflow = await page.evaluate(() => ({
      scrollWidth: document.documentElement.scrollWidth,
      clientWidth: document.documentElement.clientWidth,
    }))
    expect(overflow.scrollWidth, `${name}-${suffix}`).toBeLessThanOrEqual(overflow.clientWidth)
    await page.screenshot({ path: path.join(EVIDENCE, `${name}-${suffix}.png`), fullPage: true })
  }
}

async function seedSession(page: import('@playwright/test').Page, phone: boolean) {
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const email = `evidence-${unique}@example.test`
  const uid = `evidence-uid-${unique}`
  const query = new URLSearchParams({ email, uid })
  if (phone) query.set('phone', 'verified')
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account$/)
}

function collectErrors(page: import('@playwright/test').Page) {
  const pageErrors: string[] = []
  const failedRequests: string[] = []
  page.on('pageerror', (error) => pageErrors.push(error.message))
  page.on('requestfailed', (request) => failedRequests.push(request.url()))
  return { pageErrors, failedRequests }
}

for (const [name, pathName, heading] of [
  ['sign-in', '/app/sign-in', 'Sign in'],
  ['sign-up', '/app/sign-up', 'Create an account'],
] as const) {
  test(`capture ${name} desktop and mobile evidence`, async ({ page }) => {
    const errors = collectErrors(page)
    await installFirebaseMock(page, ACCOUNT)
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(pathName)
    await expect(page.getByRole('heading', { name: heading })).toBeVisible()
    await page.waitForLoadState('networkidle')
    errors.pageErrors.length = 0
    errors.failedRequests.length = 0
    await capture(page, name)
    expect(errors.pageErrors).toEqual([])
    expect(errors.failedRequests).toEqual([])
  })
}

for (const [name, pathName, heading] of [
  ['dashboard', '/app/', 'Overview'],
  ['account', '/app/account', 'Account'],
  ['privacy', '/app/privacy', 'Privacy & data'],
] as const) {
  test(`capture ${name} desktop and mobile evidence`, async ({ page }) => {
    const errors = collectErrors(page)
    await installFirebaseMock(page, ACCOUNT)
    await seedSession(page, true)
    await page.goto(pathName)
    await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible()
    await page.waitForLoadState('networkidle')
    errors.pageErrors.length = 0
    errors.failedRequests.length = 0
    await capture(page, name)
    expect(errors.pageErrors).toEqual([])
    expect(errors.failedRequests).toEqual([])
  })
}
