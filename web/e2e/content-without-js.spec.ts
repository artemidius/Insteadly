import { expect, publicPages, test } from './support'

test.use({ javaScriptEnabled: false })

test.describe('public content without JavaScript', () => {
  for (const path of publicPages) {
    test(`page ${path} is meaningful without JS`, async ({ page }) => {
      const response = await page.goto(path)
      expect(response?.status()).toBe(200)
      await expect(page.locator('h1')).toHaveCount(1)
      await expect(page.locator('h1')).toBeVisible()
      await expect(page.locator('main#main')).toBeVisible()
      await expect(page.locator('.site-header nav[aria-label="Primary navigation"]')).toBeVisible()
      await expect(page.locator('footer')).toBeVisible()
      await expect(page.locator('#consent-dialog')).toBeHidden()
      // No login wall or consent gate hides the content.
      await expect(page.locator('main#main')).toContainText(/Insteadly|credit|market|call/i)
    })
  }

  test('primary navigation still works without JavaScript at 320px', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 720 })
    await page.goto('/en/')
    const nav = page.locator('.site-header nav[aria-label="Primary navigation"]')
    await expect(nav).toBeVisible()
    await expect(nav.locator('a')).toHaveCount(5)
    for (const link of await nav.locator('a').all()) {
      await expect(link).toBeVisible()
    }
    await nav.locator('a[href="/en/pricing"]').click()
    await expect(page).toHaveURL(/\/en\/pricing$/)
    await expect(page.locator('h1')).toHaveText('Pricing')
  })
})
