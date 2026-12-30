import { expect, test } from './support'

const ACCOUNT = `http://127.0.0.1:${process.env.INSTEADLY_E2E_ACCOUNT_PORT || '18082'}`
test.use({ baseURL: ACCOUNT })

function uniqueEmail(prefix: string): string {
  return `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}@example.test`
}

function seedQuery(email: string, admin = false): string {
  const query = new URLSearchParams({ uid: `e2e-admin-${email}`, email })
  if (admin) query.set('admin', '1')
  return query.toString()
}

test('admin account menu reaches the Users tab and promotes another user', async ({ page, request }) => {
  const adminEmail = uniqueEmail('admin')
  const targetEmail = uniqueEmail('target')

  // Seed a second ordinary account without changing the browser session.
  const target = await request.get(`/__e2e/seed-session?${seedQuery(targetEmail)}`)
  expect(target.ok()).toBeTruthy()

  await page.goto(`/__e2e/seed-session?${seedQuery(adminEmail, true)}`)
  await expect(page).toHaveURL(/\/app\/account$/)

  await page.getByRole('button', { name: 'Account' }).click()
  const menu = page.getByRole('menu')
  await expect(menu.getByRole('menuitem', { name: 'Admin' })).toHaveAttribute('href', '/app/admin')
  await menu.getByRole('menuitem', { name: 'Admin' }).click()

  await expect(page).toHaveURL(/\/app\/admin$/)
  await expect(page.getByRole('heading', { name: 'Admin' })).toBeVisible()
  await expect(page.getByRole('tab', { name: 'Users' })).toHaveAttribute('aria-selected', 'true')
  const row = page.getByRole('row').filter({ hasText: targetEmail })
  await expect(row).toBeVisible()
  await expect(row.getByRole('button', { name: 'Promote' })).toBeEnabled()

  await row.getByRole('button', { name: 'Promote' }).click()
  const dialog = page.getByRole('dialog', { name: 'Promote to admin?' })
  await dialog.getByRole('button', { name: 'Promote' }).click()
  await expect(dialog).toBeHidden()
  await expect(row.getByRole('button', { name: 'Demote' })).toBeVisible()

  await page.getByRole('tab', { name: 'Promotions' }).click()
  await expect(page.getByRole('heading', { name: 'Create a promo code' })).toBeVisible()
  await page.getByLabel('Points').fill('250')
  await page.getByLabel('Activate before (UTC)').fill('2030-01-01')
  await expect(page.getByLabel('Activation limit')).toHaveValue('1')
  await page.getByRole('button', { name: 'Create promo code' }).click()
  const success = page.getByRole('status').filter({ hasText: 'Promo code created' })
  await expect(success).toBeVisible()
  const code = (await success.locator('code').innerText()).trim()
  expect(code).toMatch(/^[0123456789ABCDEFGHJKMNPQRSTVWXYZ]{12}$/)
  const promoRow = page.getByRole('row').filter({ hasText: code })
  await expect(promoRow).toBeVisible()
  await expect(promoRow).toContainText('250')
  await expect(promoRow).toContainText('2030-01-01')
  await expect(promoRow).toContainText('0 / 1')
})

test('a non-admin account has no Admin menu item and is refused the route', async ({ page }) => {
  const email = uniqueEmail('plain')
  await page.goto(`/__e2e/seed-session?${seedQuery(email)}`)
  await expect(page).toHaveURL(/\/app\/account$/)
  await page.getByRole('button', { name: 'Account' }).click()
  await expect(page.getByRole('menu').getByRole('menuitem', { name: 'Admin' })).toHaveCount(0)
  await page.goto('/app/admin')
  await expect(page.getByText('Admin access required')).toBeVisible()
})
