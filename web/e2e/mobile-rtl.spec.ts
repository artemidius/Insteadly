import { expect, reviewedPages, test } from './support'

test.use({ viewport: { width: 390, height: 844 } })

async function expectNoOverflow(page: import('@playwright/test').Page) {
  const overflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(overflow.scrollWidth, JSON.stringify(overflow)).toBeLessThanOrEqual(overflow.clientWidth)
}

test.describe('mobile and RTL layout', () => {
  for (const path of reviewedPages) {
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

  test('CSS uses logical layout properties', async ({ request }) => {
    const response = await request.get('/site/assets/site.css')
    expect(response.ok()).toBeTruthy()
    const css = await response.text()
    expect(css).toContain('margin-inline')
    expect(css).toContain('padding-inline')
    expect(css).toContain('inset-inline')
    expect(css).not.toMatch(/(^|[;{])\s*(margin-left|margin-right|padding-left|padding-right)\s*:/)
  })
})
