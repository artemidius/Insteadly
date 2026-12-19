import AxeBuilder from '@axe-core/playwright'
import { expect, publicPages, test } from './support'

for (const path of publicPages) {
  test(`axe has no serious/critical issues at ${path}`, async ({ page }) => {
    await page.goto(path)
    const results = await new AxeBuilder({ page }).analyze()
    const serious = results.violations.filter(
      (violation) => violation.impact === 'serious' || violation.impact === 'critical',
    )
    expect(serious, JSON.stringify(serious, null, 2)).toEqual([])
  })
}

test('consent dialog has no serious/critical axe issues', async ({ page }) => {
  await page.goto('/en/')
  await page.locator('#consent-open-footer').click()
  await expect(page.locator('#consent-dialog')).toBeVisible()
  const results = await new AxeBuilder({ page }).analyze()
  const serious = results.violations.filter(
    (violation) => violation.impact === 'serious' || violation.impact === 'critical',
  )
  expect(serious, JSON.stringify(serious, null, 2)).toEqual([])
})

test('skip link and keyboard dialog path work', async ({ page }) => {
  await page.goto('/en/')
  await page.keyboard.press('Tab')
  await expect(page.locator('.skip-link')).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/#main$/)
  await page.locator('#consent-open-footer').focus()
  await page.keyboard.press('Enter')
  await expect(page.locator('#consent-dialog')).toBeVisible()
  await expect(page.locator('#consent-accept')).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(page.locator('#consent-dialog')).toBeHidden()
  await expect(page.locator('#consent-open-footer')).toBeFocused()
})
