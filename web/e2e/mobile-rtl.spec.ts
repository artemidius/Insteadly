import { expect, publicPages, test } from './support'

test.use({ viewport: { width: 390, height: 844 } })

async function expectNoOverflow(page: import('@playwright/test').Page) {
  const overflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(overflow.scrollWidth, JSON.stringify(overflow)).toBeLessThanOrEqual(overflow.clientWidth)
}

test.describe('mobile and RTL layout', () => {
  for (const path of publicPages) {
    test(`no horizontal overflow at ${path}`, async ({ page }) => {
      await page.goto(path)
      await expectNoOverflow(page)
      await page.locator('#consent-open-footer').click()
      await expect(page.locator('#consent-dialog')).toBeVisible()
      await expectNoOverflow(page)
      await page.keyboard.press('Escape')
      await page.evaluate(() => { document.documentElement.dir = 'rtl' })
      await expectNoOverflow(page)
    })
  }

  test('mobile header keeps nav and actions usable at 320px', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 720 })
    await page.goto('/en/')
    await expectNoOverflow(page)
    const nav = page.locator('.site-header nav[aria-label="Primary navigation"]')
    await expect(nav).toBeVisible()
    await expect(nav.locator('a')).toHaveCount(5)
    for (const link of await nav.locator('a').all()) {
      await expect(link).toBeVisible()
    }
    await expect(page.locator('.site-header a[href="/app/sign-in"]')).toBeVisible()
    await expect(page.locator('.site-header a[href="/app/sign-up"]')).toBeVisible()
    await page.locator('.site-header nav a[href="/en/pricing"]').focus()
    await page.keyboard.press('Enter')
    await expect(page).toHaveURL(/\/en\/pricing$/)
    await expectNoOverflow(page)
  })

  test('CSS uses logical layout properties', async ({ request }) => {
    for (const path of ['/site/assets/site.css', '/site/assets/design-system.css']) {
      const response = await request.get(path)
      expect(response.ok(), path).toBeTruthy()
      const css = await response.text()
      expect(css, path).toContain('margin-inline')
      expect(css, path).toContain('padding-inline')
      expect(css, path).toContain('inset-inline')
      expect(css, path).not.toMatch(/(^|[;{])\s*(margin-left|margin-right|padding-left|padding-right)\s*:/)
    }
  })
})
