import { test } from './support'

// Screenshots are written under the ignored test-results directory, never committed.
test('capture pricing desktop, mobile and RTL evidence', async ({ page }, testInfo) => {
  await page.goto('/en/pricing')
  await page.screenshot({ path: testInfo.outputPath('pricing-desktop.png'), fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.reload()
  await page.screenshot({ path: testInfo.outputPath('pricing-mobile.png'), fullPage: true })
  await page.locator('#consent-open-footer').click()
  await page.screenshot({ path: testInfo.outputPath('consent-mobile.png') })
  await page.keyboard.press('Escape')
  await page.evaluate(() => { document.documentElement.dir = 'rtl' })
  await page.screenshot({ path: testInfo.outputPath('pricing-mobile-rtl.png'), fullPage: true })
})
