import { expect, reviewedPages, test } from './support'

test.describe('public content', () => {
  for (const path of reviewedPages) {
    test(`initial HTML is readable at ${path}`, async ({ page }) => {
      const consoleErrors: string[] = []
      const pageErrors: string[] = []
      const failedRequests: string[] = []
      page.on('console', (message) => {
        if (message.type() === 'error') consoleErrors.push(message.text())
      })
      page.on('pageerror', (error) => pageErrors.push(error.message))
      page.on('requestfailed', (request) => failedRequests.push(request.url()))

      const response = await page.goto(path)
      expect(response?.status()).toBe(200)
      await expect(page.locator('h1')).toBeVisible()
      await expect(page.locator('main#main')).toBeVisible()
      await expect(page.locator('header nav')).toBeVisible()
      await expect(page.locator('footer')).toBeVisible()
      await expect(page.locator('meta[name="robots"]')).toHaveAttribute('content', 'index,follow')
      await expect(page.locator('link[rel="canonical"]')).toHaveAttribute(
        'href',
        `http://127.0.0.1:18080${path}`,
      )
      await expect(page.locator('a[href="/en/help"], a[href="/en/about"], a[href^="/en/legal/"]')).toHaveCount(0)
      expect(consoleErrors).toEqual([])
      expect(pageErrors).toEqual([])
      expect(failedRequests).toEqual([])
    })
  }

  test('query strings do not alter canonical or content', async ({ page }) => {
    await page.goto('/en/pricing?utm_source=test&x=1')
    await expect(page.locator('link[rel="canonical"]')).toHaveAttribute(
      'href',
      'http://127.0.0.1:18080/en/pricing',
    )
    await expect(page.locator('h1')).toHaveText('Pricing')
  })
})
