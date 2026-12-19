import { expect, test as base } from '@playwright/test'

export const test = base.extend({
  context: async ({ context }, use) => {
    await context.route('**/*', (route) => {
      const url = new URL(route.request().url())
      if (url.hostname === '127.0.0.1' || url.hostname === 'localhost') {
        return route.continue()
      }
      return route.abort()
    })
    await use(context)
  },
})

export { expect }

export const reviewedPages = [
  '/en/',
  '/en/how-it-works',
  '/en/pricing',
  '/en/markets',
  '/en/safety',
  '/en/help',
  '/en/about',
]

export const provisionalLegalPages = [
  '/en/legal/privacy',
  '/en/legal/terms',
  '/en/legal/cookies',
  '/en/legal/imprint',
  '/en/legal/subprocessors',
]

export const publicPages = [...reviewedPages, ...provisionalLegalPages]
