import { expect, test } from './support'

test.describe('consent and analytics facade', () => {
  test('analytics is off by default and no third-party request occurs before a choice', async ({ page }) => {
    const thirdParty: string[] = []
    page.on('request', (request) => {
      const url = new URL(request.url())
      if (url.hostname !== '127.0.0.1' && url.hostname !== 'localhost') thirdParty.push(request.url())
    })
    await page.goto('/en/')
    await expect(page.locator('#consent-dialog')).toBeHidden()
    const config = await page.locator('#insteadly-site-config').textContent()
    expect(JSON.parse(config || '{}').analytics.provider).toBe('off')
    await expect(page.locator('#consent-open-footer')).toBeVisible()
    expect(thirdParty).toEqual([])
  })

  test('cookie settings is keyboard accessible and stores a versioned preference', async ({ page }) => {
    const thirdParty: string[] = []
    page.on('request', (request) => {
      const url = new URL(request.url())
      if (url.hostname !== '127.0.0.1' && url.hostname !== 'localhost') thirdParty.push(request.url())
    })
    await page.goto('/en/')
    await page.locator('#consent-open-footer').focus()
    await page.keyboard.press('Enter')
    await expect(page.locator('#consent-dialog')).toBeVisible()
    await expect(page.locator('#consent-accept')).toBeVisible()
    await expect(page.locator('#consent-reject')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.locator('#consent-dialog')).toBeHidden()

    await page.locator('#consent-open-footer').click()
    await page.locator('#consent-accept').click()
    await expect(page.locator('#consent-dialog')).toBeHidden()
    const accepted = JSON.parse((await page.evaluate(() => localStorage.getItem('insteadly.consent.v1'))) || '{}')
    expect(accepted).toEqual({ version: 1, analytics: 'accepted' })
    await page.reload()
    const stored = JSON.parse((await page.evaluate(() => localStorage.getItem('insteadly.consent.v1'))) || '{}')
    expect(stored.analytics).toBe('accepted')

    await page.locator('#consent-open-footer').click()
    await page.locator('#consent-reject').click()
    const rejected = JSON.parse((await page.evaluate(() => localStorage.getItem('insteadly.consent.v1'))) || '{}')
    expect(rejected).toEqual({ version: 1, analytics: 'rejected' })
    await page.reload()
    expect(
      JSON.parse((await page.evaluate(() => localStorage.getItem('insteadly.consent.v1'))) || '{}').analytics,
    ).toBe('rejected')
    expect(thirdParty).toEqual([])
  })

  test('event allowlist drops unknown events and properties', async ({ page }) => {
    await page.goto('/en/')
    const result = await page.evaluate(() => {
      const api = (window as unknown as { InsteadlyAnalytics: {
        allowedEvents: string[]
        filterEvent: (name: string, props: Record<string, unknown>) => unknown
      } }).InsteadlyAnalytics
      return {
        allowedEvents: api.allowedEvents,
        unknown: api.filterEvent('unknown_event', { page_id: 'home' }),
        filtered: api.filterEvent('page_view', {
          page_id: 'home', path: '/en/', locale: 'en', email: 'a@example.test', query: 'x',
        }),
        invalidSignupMethod: api.filterEvent('signup_completed', { locale: 'en', method: 'email' }),
        validSignupMethod: api.filterEvent('signup_completed', { locale: 'en', method: 'password' }),
      }
    })
    expect(result.allowedEvents.sort()).toEqual(
      ['cta_clicked', 'language_changed', 'page_view', 'pricing_viewed', 'phone_verified', 'signup_completed'].sort(),
    )
    expect(result.unknown).toBeNull()
    expect(result.filtered).toEqual({
      name: 'page_view',
      params: { page_id: 'home', path: '/en/', locale: 'en' },
    })
    expect(result.invalidSignupMethod).toBeNull()
    expect(result.validSignupMethod).toEqual({
      name: 'signup_completed',
      params: { locale: 'en', method: 'password' },
    })
  })
})
