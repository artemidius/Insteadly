import { expect, test } from './support'

const evidencePages = [
  { name: 'home', path: '/en/' },
  { name: 'how-it-works', path: '/en/how-it-works' },
  { name: 'pricing', path: '/en/pricing' },
  { name: 'markets', path: '/en/markets' },
  { name: 'safety', path: '/en/safety' },
  { name: 'help', path: '/en/help' },
  { name: 'about', path: '/en/about' },
  { name: 'legal-terms', path: '/en/legal/terms' },
]

// Screenshots are written under the ignored test-results directory. Approved key
// screenshots are copied to docs/evidence/phase6b after review.
for (const item of evidencePages) {
  test(`capture ${item.name} desktop and mobile evidence`, async ({ page }, testInfo) => {
    const consoleErrors: string[] = []
    const pageErrors: string[] = []
    const failedRequests: string[] = []
    page.on('console', (message) => {
      if (message.type() === 'error') consoleErrors.push(message.text())
    })
    page.on('pageerror', (error) => pageErrors.push(error.message))
    page.on('requestfailed', (request) => failedRequests.push(request.url()))
    page.on('response', (response) => {
      if (
        response.url().startsWith('http://127.0.0.1:18080') &&
        response.status() >= 400
      ) {
        failedRequests.push(`${response.status()} ${response.url()}`)
      }
    })

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(item.path)
    await page.screenshot({ path: testInfo.outputPath(`${item.name}-desktop.png`), fullPage: true })

    await page.setViewportSize({ width: 390, height: 844 })
    await page.reload()
    await page.screenshot({ path: testInfo.outputPath(`${item.name}-mobile.png`), fullPage: true })

    expect(consoleErrors).toEqual([])
    expect(pageErrors).toEqual([])
    expect(failedRequests).toEqual([])
  })
}

test('capture consent dialog mobile evidence', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/en/')
  await page.locator('#consent-open-footer').click()
  await page.screenshot({ path: testInfo.outputPath('consent-mobile.png') })
  await expect(page.locator('#consent-dialog')).toBeVisible()
  await page.keyboard.press('Escape')
})
