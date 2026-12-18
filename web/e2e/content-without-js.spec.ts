import { expect, reviewedPages, test } from './support'

test.use({ javaScriptEnabled: false })

test.describe('public content without JavaScript', () => {
  for (const path of reviewedPages) {
    test(`page ${path} is meaningful without JS`, async ({ page }) => {
      const response = await page.goto(path)
      expect(response?.status()).toBe(200)
      await expect(page.locator('h1')).toBeVisible()
      await expect(page.locator('main#main')).toBeVisible()
      await expect(page.locator('header nav')).toBeVisible()
      await expect(page.locator('footer')).toBeVisible()
      await expect(page.locator('#consent-dialog')).toBeHidden()
      // No login wall or consent gate hides the content.
      await expect(page.locator('main#main')).toContainText(/Insteadly|credit|market|call/i)
    })
  }
})
