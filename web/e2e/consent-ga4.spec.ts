import { expect, test } from './support'

const GA4_FIXTURE = `http://127.0.0.1:${process.env.INSTEADLY_E2E_GA4_PORT || '18081'}`
const GA4_ID = 'G-E2ETEST'
const GA_SCRIPT = `https://www.googletagmanager.com/gtag/js?id=${GA4_ID}`

function isLoopback(url: string): boolean {
  const parsed = new URL(url)
  return parsed.hostname === '127.0.0.1' || parsed.hostname === 'localhost'
}

// This fixture has reviewed privacy/cookies pages and a fake GA4 id, so the real
// consent/analytics JS can be exercised. Production still refuses to emit GA4 while the
// shipped legal pages are drafts.
test.describe('fake-GA4 consent fixture', () => {
  test('no GA before choice, none after reject/reload, allowlisted events after accept', async ({ page }) => {
    const external: string[] = []
    const failed: string[] = []
    page.on('request', (request) => {
      if (!isLoopback(request.url())) external.push(request.url())
    })
    page.on('requestfailed', (request) => {
      if (!isLoopback(request.url())) failed.push(request.url())
    })

    await page.goto(`${GA4_FIXTURE}/en/pricing`)
    const config = JSON.parse((await page.locator('#insteadly-site-config').textContent()) || '{}')
    expect(config.analytics).toEqual({ provider: 'ga4', measurementId: GA4_ID })
    await expect(page.locator('#consent-dialog')).toBeVisible()
    await expect(page.locator('script[src*="googletagmanager"]')).toHaveCount(0)
    expect(await page.evaluate(() => 'dataLayer' in window)).toBe(false)
    expect(external).toEqual([])

    await page.locator('#consent-reject').click()
    await expect(page.locator('#consent-dialog')).toBeHidden()
    expect(
      JSON.parse((await page.evaluate(() => localStorage.getItem('insteadly.consent.v1'))) || '{}'),
    ).toEqual({ version: 1, analytics: 'rejected' })
    expect(external).toEqual([])

    await page.reload()
    await expect(page.locator('#consent-dialog')).toBeHidden()
    await expect(page.locator('script[src*="googletagmanager"]')).toHaveCount(0)
    expect(await page.evaluate(() => 'dataLayer' in window)).toBe(false)
    expect(external).toEqual([])

    // Make a fresh choice: clear the stored preference, reload, then accept.
    await page.evaluate(() => localStorage.removeItem('insteadly.consent.v1'))
    await page.reload()
    await expect(page.locator('#consent-dialog')).toBeVisible()
    await page.locator('#consent-accept').click()
    await expect.poll(() => external.length).toBe(1)
    expect(external[0]).toBe(GA_SCRIPT)
    await expect.poll(() => failed).toContain(GA_SCRIPT)
    expect(
      JSON.parse((await page.evaluate(() => localStorage.getItem('insteadly.consent.v1'))) || '{}'),
    ).toEqual({ version: 1, analytics: 'accepted' })

    const data = await page.evaluate(() => {
      const layer = (window as unknown as { dataLayer?: unknown[] }).dataLayer || []
      const events = Array.from(layer)
        .map((entry) => Array.from(entry as ArrayLike<unknown>))
        .filter((entry) => entry[0] === 'event')
        .map((entry) => ({ name: entry[1], params: entry[2] }))
      const analytics = (window as unknown as { InsteadlyAnalytics: { allowedEvents: string[] } }).InsteadlyAnalytics
      return { events, allowed: analytics.allowedEvents }
    })
    expect(data.events.map((event) => event.name).sort()).toEqual(['page_view', 'pricing_viewed'])
    for (const event of data.events) {
      expect(data.allowed).toContain(event.name)
    }
    const pageView = data.events.find((event) => event.name === 'page_view')
    const pricingView = data.events.find((event) => event.name === 'pricing_viewed')
    expect(pageView).toBeDefined()
    expect(pricingView).toBeDefined()
    expect(Object.keys(pageView?.params as Record<string, unknown>).sort()).toEqual([
      'locale', 'page_id', 'path',
    ])
    expect(Object.keys(pricingView?.params as Record<string, unknown>).sort()).toEqual([
      'catalogue_version', 'locale',
    ])
    expect(JSON.stringify(data.events)).not.toContain('email')

    const filtered = await page.evaluate(() => {
      const api = (window as unknown as {
        InsteadlyAnalytics: { filterEvent: (name: string, props: Record<string, unknown>) => unknown }
      }).InsteadlyAnalytics
      return {
        unknown: api.filterEvent('unknown_event', { page_id: 'pricing' }),
        extra: api.filterEvent('page_view', {
          page_id: 'pricing', path: '/en/pricing', locale: 'en', email: 'x@example.test',
        }),
      }
    })
    expect(filtered.unknown).toBeNull()
    expect(filtered.extra).toEqual({
      name: 'page_view',
      params: { page_id: 'pricing', path: '/en/pricing', locale: 'en' },
    })
  })
})
