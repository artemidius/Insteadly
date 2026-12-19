import { installFirebaseMock, uidFor } from './firebase-mock'
import { expect, test } from './support'

const TEST_PHONE = `http://127.0.0.1:${process.env.INSTEADLY_E2E_TEST_PHONE_PORT || '18084'}`
const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`

test.use({ baseURL: TEST_PHONE })

test('test-only phone fallback appears only after the real send reports billing and never sets real verification', async ({ page }) => {
  await page.addInitScript(() => {
    const callbacks = new Map<number, (token: string) => void>()
    ;(window as unknown as { grecaptcha: unknown }).grecaptcha = {
      render: (_container: unknown, params: { callback?: (token: string) => void }) => {
        if (params.callback) callbacks.set(1, params.callback)
        return 1
      },
      getResponse: () => '',
      execute: (id: number) => {
        const callback = callbacks.get(id)
        if (callback) window.setTimeout(() => callback('e2e-recaptcha-token'), 0)
      },
      reset: () => undefined,
    }
  })
  await installFirebaseMock(page, TEST_PHONE, { phoneBillingError: true })
  const email = `testphone-${Date.now()}@example.test`
  const query = new URLSearchParams({ email, uid: uidFor(email) })
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account$/)
  await expect(page.getByRole('heading', { name: 'Confirm your identity' })).toBeVisible()
  await page.getByLabel('Password').fill('password123')
  await page.getByRole('button', { name: 'Confirm identity' }).click()

  const phone = page.getByLabel('Phone number')
  await expect(phone).toBeVisible()
  await phone.fill('+99900000002')
  await expect(page.getByText('Test mode — no SMS is sent')).toHaveCount(0)
  await page.getByRole('button', { name: 'Send verification code' }).click()
  await expect(page.getByRole('alert')).toContainText('BILLING_NOT_ENABLED')
  await expect(page.getByText('Test mode — no SMS is sent')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Send verification code' })).toBeVisible()

  await page.getByRole('button', { name: 'Verify test phone without SMS' }).click()
  await expect(page.getByText(/Test mode — no SMS was sent/)).toBeVisible()
  const me = await page.request.get(`${TEST_PHONE}/api/v1/auth/me`)
  const body = (await me.json()) as {
    user: { phone_number?: string; phone_verified: boolean; phone_test_verified: boolean }
  }
  expect(body.user.phone_number).toBe('+99900000002')
  expect(body.user.phone_test_verified).toBe(true)
  expect(body.user.phone_verified).toBe(false)
})

test('the default fixture does not expose the test phone fallback', async ({ request }) => {
  const response = await request.get(`${ACCOUNT}/api/v1/public/client-config`)
  const body = (await response.json()) as { auth: { test_phone_fallback?: boolean } }
  expect(body.auth.test_phone_fallback).toBeUndefined()
})
