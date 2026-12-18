import type { PublicClientConfig } from './types'

interface AnalyticsEvent {
  name: string
  params: Record<string, string | number>
}

interface AnalyticsFacade {
  setConsent(accepted: boolean): void
  track(name: string, props: Record<string, string | number>): AnalyticsEvent | null
}

interface AnalyticsNamespace {
  create(config: { provider: string; measurementId: string }): AnalyticsFacade
}

declare global {
  interface Window {
    InsteadlyAnalytics?: AnalyticsNamespace
  }
}

const CONSENT_KEY = 'insteadly.consent.v1'
let facade: AnalyticsFacade | null = null
let initializedMeasurementID = ''

export function readAnalyticsConsent(): boolean {
  try {
    const raw = window.localStorage.getItem(CONSENT_KEY)
    if (!raw) return false
    const parsed = JSON.parse(raw) as { version?: unknown; analytics?: unknown }
    return parsed.version === 1 && parsed.analytics === 'accepted'
  } catch {
    return false
  }
}

function loadScript(): Promise<void> {
  const existing = document.querySelector<HTMLScriptElement>('script[data-insteadly-analytics]')
  if (existing) {
    if (window.InsteadlyAnalytics) return Promise.resolve()
    return new Promise((resolve) => {
      existing.addEventListener('load', () => resolve(), { once: true })
      existing.addEventListener('error', () => resolve(), { once: true })
    })
  }
  return new Promise((resolve) => {
    const script = document.createElement('script')
    script.src = '/site/assets/analytics.js'
    script.async = true
    script.dataset.insteadlyAnalytics = 'true'
    script.addEventListener('load', () => resolve(), { once: true })
    script.addEventListener('error', () => resolve(), { once: true })
    document.head.appendChild(script)
  })
}

// initializeConsentAnalytics loads the Stage 1 facade only when GA4 is configured. It
// never creates a tracker or loads the third-party script without an accepted preference.
export async function initializeConsentAnalytics(config: PublicClientConfig): Promise<void> {
  const measurementID = config.analytics.measurement_id
  if (config.analytics.provider !== 'ga4' || !measurementID) {
    facade = null
    initializedMeasurementID = ''
    return
  }
  if (facade && initializedMeasurementID === measurementID) return
  if (!window.InsteadlyAnalytics) {
    await loadScript()
  }
  if (!window.InsteadlyAnalytics) {
    facade = null
    return
  }
  facade = window.InsteadlyAnalytics.create({ provider: 'ga4', measurementId: measurementID })
  initializedMeasurementID = measurementID
  facade.setConsent(readAnalyticsConsent())
}

// trackConsentEvent re-reads the same versioned preference on every call, so an unset,
// rejected or revoked consent never emits an event even if a tracker was initialized.
export function trackConsentEvent(
  name: 'signup_completed' | 'phone_verified',
  props: Record<string, string | number>,
): AnalyticsEvent | null {
  if (!facade) return null
  const accepted = readAnalyticsConsent()
  facade.setConsent(accepted)
  if (!accepted) return null
  return facade.track(name, props)
}
