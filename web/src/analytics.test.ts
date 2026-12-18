import { afterEach, describe, expect, it, vi } from 'vitest'

import type { PublicClientConfig } from './types'

function config(provider: 'off' | 'ga4'): PublicClientConfig {
  return {
    locales: [],
    default_locale: 'en',
    auth: { mode: 'firebase', available: true, methods: ['password'] },
    legal: { ready: true, required: [] },
    analytics: { provider, measurement_id: provider === 'ga4' ? 'G-TEST' : '' },
  }
}

async function importAnalytics() {
  vi.resetModules()
  return import('./analytics')
}

afterEach(() => {
  window.localStorage.clear()
  document.head.innerHTML = ''
  delete window.InsteadlyAnalytics
})

describe('consent-gated SPA analytics', () => {
  it('loads no facade or script when GA4 is off', async () => {
    const { initializeConsentAnalytics, trackConsentEvent } = await importAnalytics()
    await initializeConsentAnalytics(config('off'))
    expect(document.querySelectorAll('script[data-insteadly-analytics]')).toHaveLength(0)
    expect(trackConsentEvent('signup_completed', { locale: 'en', method: 'password' })).toBeNull()
  })

  it('tracks signup only after the shared preference is accepted', async () => {
    const track = vi.fn((name: string, params: Record<string, string | number>) => ({ name, params }))
    const setConsent = vi.fn()
    window.InsteadlyAnalytics = {
      create: vi.fn(() => ({ setConsent, track })),
    }
    const { initializeConsentAnalytics, trackConsentEvent } = await importAnalytics()
    await initializeConsentAnalytics(config('ga4'))
    expect(window.InsteadlyAnalytics.create).toHaveBeenCalledWith({ provider: 'ga4', measurementId: 'G-TEST' })
    expect(setConsent).toHaveBeenLastCalledWith(false)
    expect(trackConsentEvent('signup_completed', { locale: 'en', method: 'password' })).toBeNull()
    expect(track).not.toHaveBeenCalled()

    window.localStorage.setItem('insteadly.consent.v1', JSON.stringify({ version: 1, analytics: 'accepted' }))
    const result = trackConsentEvent('signup_completed', { locale: 'en', method: 'password' })
    expect(result).toEqual({ name: 'signup_completed', params: { locale: 'en', method: 'password' } })
    expect(track).toHaveBeenCalledTimes(1)
    expect(track).toHaveBeenCalledWith('signup_completed', { locale: 'en', method: 'password' })
    expect(window.localStorage.length).toBe(1)
  })

  it('tracks nothing while unset, rejected or malformed', async () => {
    const track = vi.fn()
    const setConsent = vi.fn()
    window.InsteadlyAnalytics = {
      create: vi.fn(() => ({ setConsent, track })),
    }
    const { initializeConsentAnalytics, trackConsentEvent } = await importAnalytics()
    await initializeConsentAnalytics(config('ga4'))
    expect(trackConsentEvent('phone_verified', { locale: 'en' })).toBeNull()

    window.localStorage.setItem('insteadly.consent.v1', JSON.stringify({ version: 1, analytics: 'rejected' }))
    expect(trackConsentEvent('phone_verified', { locale: 'en' })).toBeNull()

    window.localStorage.setItem('insteadly.consent.v1', JSON.stringify({ version: 2, analytics: 'accepted' }))
    expect(trackConsentEvent('phone_verified', { locale: 'en' })).toBeNull()
    expect(track).not.toHaveBeenCalled()
    expect(setConsent).toHaveBeenLastCalledWith(false)
  })
})
