import { expect, provisionalLegalPages, publicPages, test } from './support'

const bannedCopy = [
  'coming soon',
  'not yet',
  'orderable',
  'information only',
  'not available in this stage',
  'readiness gate',
  'under review',
  'this stage',
  'must be reviewed',
  'draft',
]

test.describe('public content', () => {
  for (const path of publicPages) {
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
      await expect(page.locator('h1')).toHaveCount(1)
      await expect(page.locator('h1')).toBeVisible()
      await expect(page.locator('main#main')).toBeVisible()
      await expect(page.locator('.site-header nav[aria-label="Primary navigation"]')).toBeVisible()
      await expect(page.locator('footer')).toBeVisible()
      await expect(page.locator('.site-header a[href="/app/sign-in"]')).toBeVisible()
      await expect(page.locator('.site-header a[href="/app/sign-up"]')).toBeVisible()
      for (const href of ['/en/help', '/en/about', '/en/legal/privacy', '/en/legal/terms', '/en/legal/cookies', '/en/legal/imprint', '/en/legal/subprocessors']) {
        expect(await page.locator(`footer a[href="${href}"]`).count(), href).toBeGreaterThan(0)
      }

      const legal = provisionalLegalPages.includes(path)
      if (legal) {
        await expect(page.locator('meta[name="robots"]')).toHaveAttribute('content', 'noindex,nofollow')
        await expect(page.locator('link[rel="canonical"]')).toHaveCount(0)
        expect(response?.headers()['x-robots-tag']).toBe('noindex, nofollow')
        await expect(page.locator('.ds-legal-banner')).toBeVisible()
        await expect(page.locator('.ds-legal-banner')).toContainText('not final legal or compliance approval')
        await expect(page.locator('.ds-legal__meta')).toContainText('Provisional')
        await expect(page.locator('.ds-legal__meta')).toContainText('Version: phase6-placeholder-1')
        await expect(page.locator('.ds-legal__meta')).toContainText('Effective: 2026-12-19')
      } else {
        await expect(page.locator('meta[name="robots"]')).toHaveAttribute('content', 'index,follow')
        await expect(page.locator('link[rel="canonical"]')).toHaveAttribute(
          'href',
          `http://127.0.0.1:18080${path}`,
        )
        expect(response?.headers()['x-robots-tag']).toBeUndefined()
      }

      const visibleText = (await page.locator('body').innerText()).toLowerCase()
      for (const phrase of bannedCopy) {
        expect(visibleText, phrase).not.toContain(phrase)
      }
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

  test('hero and pricing CTAs target the existing app routes without a dead Buy action', async ({ page }) => {
    await page.goto('/en/')
    await expect(page.locator('[data-cta-id="home-hero-signup"]')).toHaveAttribute('href', '/app/sign-up')
    await page.goto('/en/pricing')
    await expect(page.locator('[data-cta-id="pricing-cta"]')).toHaveAttribute('href', '/app/credits')
    // The default shipping composition has no purchasable market, so pricing must not
    // render a per-pack Buy action that checkout would refuse.
    await expect(page.locator('[data-cta-id="pricing-pack-cta"]')).toHaveCount(0)
    await expect(page.locator('a[href^="/app/credits?pack="]')).toHaveCount(0)
  })
})
