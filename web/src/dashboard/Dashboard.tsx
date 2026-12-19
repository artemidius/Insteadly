import { useEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react'

import { api } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { phoneIsTestVerified, phoneRequirementMet } from '../auth/phoneGate'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { PageHeader } from '../shell/AppShell'
import type {
  Appointment,
  CallRequest,
  CreditBalance,
  CreditPurchase,
  NotificationPage,
} from '../types'

interface Section<T> {
  loading: boolean
  error: boolean
  data: T | null
  retry: () => void
}

function useSection<T>(enabled: boolean, loader: () => Promise<T>): Section<T> {
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(false)
  const [data, setData] = useState<T | null>(null)
  const [reload, setReload] = useState(0)
  const loaderRef = useRef(loader)
  loaderRef.current = loader

  useEffect(() => {
    if (!enabled) {
      setLoading(false)
      setError(false)
      setData(null)
      return
    }
    let cancelled = false
    setLoading(true)
    setError(false)
    loaderRef
      .current()
      .then((result) => {
        if (cancelled) return
        setData(result)
        setLoading(false)
      })
      .catch(() => {
        if (cancelled) return
        setError(true)
        setLoading(false)
        setData(null)
      })
    return () => {
      cancelled = true
    }
  }, [enabled, reload])

  return { loading: enabled && loading, error, data, retry: () => setReload((count) => count + 1) }
}

function AppAnchor({
  href,
  className,
  children,
}: {
  href: string
  className?: string
  children: ReactNode
}) {
  const { navigate } = useRouter()
  function onClick(event: MouseEvent<HTMLAnchorElement>) {
    if (
      event.defaultPrevented ||
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey
    ) {
      return
    }
    event.preventDefault()
    navigate(href)
  }
  return (
    <a href={href} className={className} onClick={onClick}>
      {children}
    </a>
  )
}

function Loading({ label }: { label: string }) {
  return (
    <p className="ds-state ds-state--loading" role="status">
      {label}
    </p>
  )
}

function SectionError({ message, onRetry }: { message: string; onRetry: () => void }) {
  const { t } = useI18n()
  return (
    <div className="ds-state ds-state--error">
      <p role="alert">{message}</p>
      <button type="button" className="ds-button ds-button--secondary" onClick={onRetry}>
        {t('try_again')}
      </button>
    </div>
  )
}

function Empty({ message }: { message: string }) {
  return <p className="ds-state ds-state--empty">{message}</p>
}

function formatMoney(minor: number, currency: string): string {
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: currency.toUpperCase() }).format(
      minor / 100,
    )
  } catch {
    return `${(minor / 100).toFixed(2)} ${currency}`
  }
}

function requestStatusLabel(status: string, t: (key: string) => string): string {
  const key = `request_status_${status}`
  return t(key) === key ? status : t(key)
}

function outcomeLabel(kind: string, t: (key: string) => string): string {
  const key = `outcome_${kind}`
  return t(key) === key ? kind : t(key)
}

function purchaseStatusLabel(status: string, t: (key: string) => string): string {
  const key = `credits_status_${status}`
  return t(key) === key ? status : t(key)
}

function notificationKindLabel(kind: string, t: (key: string) => string): string {
  const key = `notifications_kind_${kind}`
  return t(key) === key ? kind : t(key)
}

// The dashboard reads only existing owner-scoped APIs. Each section loads independently,
// and phone-gated data is never requested until the shared phone gate is satisfied.
export function Dashboard() {
  const { user, config } = useAuth()
  const { t, formatDate, formatDateTime } = useI18n()
  const phoneReady = phoneRequirementMet(user, config)
  const balance = useSection(Boolean(user), () => api.creditBalance())
  const purchases = useSection(Boolean(user), () => api.creditPurchases())
  const requests = useSection(phoneReady, () => api.listCallRequests())
  const appointments = useSection(phoneReady, () => api.appointments())
  const notifications = useSection(Boolean(user), () => api.notifications())
  const demoMode = config?.demo?.mode === 'mock'
  const [seedState, setSeedState] = useState<'idle' | 'running' | 'done' | 'error'>('idle')
  const [seedAttempt, setSeedAttempt] = useState(0)
  const seededFor = useRef<string | null>(null)

  useEffect(() => {
    if (!demoMode || !user || !phoneReady) return
    const key = `insteadly-demo-seed:${user.id}`
    if (seededFor.current === user.id) return
    try {
      if (window.sessionStorage.getItem(key) === '1') {
        seededFor.current = user.id
        setSeedState('done')
        return
      }
    } catch {
      // Storage may be unavailable; the server seed is idempotent either way.
    }
    seededFor.current = user.id
    setSeedState('running')
    api
      .demoSeed()
      .then(() => {
        try {
          window.sessionStorage.setItem(key, '1')
        } catch {
          // Ignore storage failures; the server remains idempotent.
        }
        setSeedState('done')
        balance.retry()
        purchases.retry()
        requests.retry()
        appointments.retry()
        notifications.retry()
      })
      .catch(() => {
        seededFor.current = null
        setSeedState('error')
      })
    // The retry callback bumps seedAttempt to run the same once-per-user flow again.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [demoMode, user, phoneReady, seedAttempt])

  if (!user || !config) return null

  const balanceData: CreditBalance | null = balance.data
  const lots = (balanceData?.lots ?? [])
    .filter((lot) => lot.available > 0 && lot.expires_at)
    .slice()
    .sort((a, b) => new Date(a.expires_at).getTime() - new Date(b.expires_at).getTime())
  const nearestExpiry = lots[0]?.expires_at
  const purchasesData: CreditPurchase[] | null = purchases.data
  const requestsData: CallRequest[] | null = requests.data
  const appointmentsData: Appointment[] | null = appointments.data
  const notificationsData: NotificationPage | null = notifications.data

  const activeRequests = (requestsData ?? []).filter((request) =>
    ['confirmed', 'needs_credits', 'scheduled', 'calling'].includes(request.status),
  )
  const recentOutcomes = (requestsData ?? []).filter((request) => Boolean(request.outcome))
  const upcoming = (appointmentsData ?? [])
    .filter((appointment) => new Date(appointment.starts_at).getTime() >= Date.now())
    .slice()
    .sort((a, b) => new Date(a.starts_at).getTime() - new Date(b.starts_at).getTime())
  const nextAppointment = upcoming[0]
  const unread = (notificationsData?.notifications ?? []).filter((item) => !item.read_at)

  return (
    <div className="app-page dashboard">
      <PageHeader
        title={t('nav_overview')}
        description={t('dashboard_greeting', { email: user.email })}
        actions={
          <>
            <AppAnchor className="ds-button ds-button--primary" href="/app/search">
              {t('dashboard_primary_find')}
            </AppAnchor>
            <AppAnchor className="ds-button ds-button--secondary" href="/app/call-cards/new">
              {t('dashboard_primary_call_card')}
            </AppAnchor>
            <AppAnchor className="ds-button ds-button--secondary" href="/app/credits">
              {t('dashboard_primary_buy')}
            </AppAnchor>
          </>
        }
      />

      {demoMode && phoneReady && seedState === 'running' && (
        <p className="ds-state ds-state--loading" role="status" data-testid="demo-seed-preparing">
          {t('demo_seed_preparing')}
        </p>
      )}
      {demoMode && phoneReady && seedState === 'error' && (
        <div className="ds-notice ds-notice--warning" role="note" data-testid="demo-seed-error">
          <p>{t('demo_seed_error')}</p>
          <button
            type="button"
            className="ds-button ds-button--secondary"
            onClick={() => setSeedAttempt((count) => count + 1)}
          >
            {t('demo_seed_retry')}
          </button>
        </div>
      )}
      {demoMode && !phoneReady && (
        <div className="ds-notice" role="note" data-testid="demo-seed-phone">
          <p>{t('demo_seed_phone')}</p>
          <AppAnchor className="ds-button ds-button--secondary" href="/app/account">
            {t('dashboard_verify_phone')}
          </AppAnchor>
        </div>
      )}

      {!user.email_verified && (
        <div className="ds-notice ds-notice--warning" role="note">
          <p>{t('verify_email_banner')}</p>
          <AppAnchor href="/app/verify-email">{t('verify_email_banner_link')}</AppAnchor>
        </div>
      )}

      <div className="dashboard-grid">
        <section className="ds-card dashboard-card" aria-labelledby="dashboard-credits">
          <div className="dashboard-card__header">
            <h2 id="dashboard-credits" className="ds-card__title">
              {t('dashboard_credits_title')}
            </h2>
            <AppAnchor href="/app/credits">{t('dashboard_view_all')}</AppAnchor>
          </div>
          {balance.loading ? (
            <Loading label={t('dashboard_loading')} />
          ) : balance.error ? (
            <SectionError message={t('dashboard_credit_error')} onRetry={balance.retry} />
          ) : balanceData ? (
            <>
              <dl className="app-details">
                <dt>{t('dashboard_credit_available')}</dt>
                <dd>{balanceData.available}</dd>
                <dt>{t('dashboard_nearest_expiry')}</dt>
                <dd>
                  {nearestExpiry
                    ? formatDate(nearestExpiry.slice(0, 10))
                    : t('dashboard_no_expiry')}
                </dd>
              </dl>
              {lots.length === 0 && <Empty message={t('dashboard_expiry_none')} />}
              <dl className="app-details">
                <dt>{t('dashboard_status_reserved')}</dt>
                <dd>{balanceData.reserved}</dd>
              </dl>
            </>
          ) : null}
        </section>

        <section className="ds-card dashboard-card" aria-labelledby="dashboard-purchases">
          <div className="dashboard-card__header">
            <h2 id="dashboard-purchases" className="ds-card__title">
              {t('dashboard_purchases_title')}
            </h2>
            <AppAnchor href="/app/credits">{t('dashboard_view_all')}</AppAnchor>
          </div>
          {purchases.loading ? (
            <Loading label={t('dashboard_loading')} />
          ) : purchases.error ? (
            <SectionError message={t('dashboard_purchases_error')} onRetry={purchases.retry} />
          ) : purchasesData ? (
            purchasesData.length === 0 ? (
              <Empty message={t('dashboard_purchases_empty')} />
            ) : (
              <ul className="app-list">
                {purchasesData.slice(0, 5).map((purchase) => (
                  <li key={purchase.id}>
                    {formatDateTime(purchase.created_at)} · {purchaseStatusLabel(purchase.status, t)} ·{' '}
                    {t('dashboard_purchase_credits')}: {purchase.credits} ·{' '}
                    {formatMoney(purchase.price_minor, purchase.currency)}
                  </li>
                ))}
              </ul>
            )
          ) : null}
        </section>

        <section className="ds-card dashboard-card" aria-labelledby="dashboard-requests">
          <div className="dashboard-card__header">
            <h2 id="dashboard-requests" className="ds-card__title">
              {t('dashboard_requests_title')}
            </h2>
            <AppAnchor href="/app/requests">{t('dashboard_view_all')}</AppAnchor>
          </div>
          {!phoneReady ? (
            <div className="ds-notice" role="note">
              <p>{t('dashboard_phone_gated')}</p>
              <AppAnchor className="ds-button ds-button--secondary" href="/app/account">
                {t('dashboard_verify_phone')}
              </AppAnchor>
            </div>
          ) : requests.loading ? (
            <Loading label={t('dashboard_loading')} />
          ) : requests.error ? (
            <SectionError message={t('dashboard_requests_error')} onRetry={requests.retry} />
          ) : requestsData ? (
            requestsData.length === 0 ? (
              <Empty message={t('dashboard_requests_empty')} />
            ) : (
              <>
                <h3>{t('dashboard_active_requests')}</h3>
                {activeRequests.length === 0 ? (
                  <Empty message={t('dashboard_request_empty_active')} />
                ) : (
                  <ul className="app-list">
                    {activeRequests.slice(0, 5).map((request) => (
                      <li key={request.id}>
                        {requestStatusLabel(request.status, t)}{' '}
                        <AppAnchor href={`/app/requests/${encodeURIComponent(request.id)}`}>
                          {t('dashboard_open_request')}
                        </AppAnchor>
                      </li>
                    ))}
                  </ul>
                )}
                {recentOutcomes.length > 0 && (
                  <>
                    <h3>{t('dashboard_recent_outcomes')}</h3>
                    <ul className="app-list">
                      {recentOutcomes.slice(0, 5).map((request) => (
                        <li key={request.id}>
                          {request.outcome ? outcomeLabel(request.outcome.kind, t) : ''}{' '}
                          <AppAnchor href={`/app/requests/${encodeURIComponent(request.id)}`}>
                            {t('dashboard_open_request')}
                          </AppAnchor>
                        </li>
                      ))}
                    </ul>
                  </>
                )}
              </>
            )
          ) : null}
        </section>

        <section className="ds-card dashboard-card" aria-labelledby="dashboard-appointments">
          <div className="dashboard-card__header">
            <h2 id="dashboard-appointments" className="ds-card__title">
              {t('dashboard_appointments_title')}
            </h2>
            <AppAnchor href="/app/appointments">{t('dashboard_view_all')}</AppAnchor>
          </div>
          {!phoneReady ? (
            <div className="ds-notice" role="note">
              <p>{t('dashboard_phone_gated')}</p>
              <AppAnchor className="ds-button ds-button--secondary" href="/app/account">
                {t('dashboard_verify_phone')}
              </AppAnchor>
            </div>
          ) : appointments.loading ? (
            <Loading label={t('dashboard_loading')} />
          ) : appointments.error ? (
            <SectionError message={t('dashboard_appointments_error')} onRetry={appointments.retry} />
          ) : appointmentsData ? (
            nextAppointment ? (
              <dl className="app-details">
                <dt>{t('dashboard_appointment_practice')}</dt>
                <dd>{nextAppointment.practice_name ?? nextAppointment.practice_id}</dd>
                <dt>{t('appointments_starts')}</dt>
                <dd>
                  {formatDateTime(nextAppointment.starts_at)}
                  {nextAppointment.doctor_name ? ` · ${nextAppointment.doctor_name}` : ''}
                </dd>
                <dt>{t('dashboard_request_status')}</dt>
                <dd>{nextAppointment.status}</dd>
              </dl>
            ) : (
              <Empty message={t('dashboard_appointments_empty')} />
            )
          ) : null}
        </section>

        <section className="ds-card dashboard-card" aria-labelledby="dashboard-notifications">
          <div className="dashboard-card__header">
            <h2 id="dashboard-notifications" className="ds-card__title">
              {t('dashboard_notifications_title')}
            </h2>
            <AppAnchor href="/app/notifications">{t('dashboard_view_all')}</AppAnchor>
          </div>
          {notifications.loading ? (
            <Loading label={t('dashboard_loading')} />
          ) : notifications.error ? (
            <SectionError message={t('dashboard_notifications_error')} onRetry={notifications.retry} />
          ) : notificationsData ? (
            unread.length === 0 ? (
              <Empty message={t('dashboard_notifications_empty')} />
            ) : (
              <ul className="app-list">
                {unread.slice(0, 5).map((notification) => (
                  <li key={notification.id}>
                    {notificationKindLabel(notification.kind, t)} · {formatDateTime(notification.created_at)}
                  </li>
                ))}
              </ul>
            )
          ) : null}
        </section>

        <section className="ds-card dashboard-card" aria-labelledby="dashboard-account">
          <div className="dashboard-card__header">
            <h2 id="dashboard-account" className="ds-card__title">
              {t('dashboard_account_title')}
            </h2>
          </div>
          <p className="muted">{t('dashboard_account_body')}</p>
          <dl className="app-details">
            <dt>{t('account_email_status')}</dt>
            <dd>{user.email_verified ? t('account_email_verified') : t('account_email_unverified')}</dd>
            <dt>{t('account_phone')}</dt>
            <dd>
              {phoneReady
                ? `${user.phone_number ?? ''} · ${
                    phoneIsTestVerified(user, config)
                      ? t('account_phone_test_verified')
                      : t('account_phone_verified')
                  }`
                : user.phone_number
                  ? `${user.phone_number} · ${t('account_phone_unverified')}`
                  : t('account_phone_none')}
            </dd>
          </dl>
          <div className="ds-actions">
            <AppAnchor className="ds-button ds-button--secondary" href="/app/account">
              {t('dashboard_link_account')}
            </AppAnchor>
            <AppAnchor className="ds-button ds-button--secondary" href="/app/privacy">
              {t('dashboard_link_privacy')}
            </AppAnchor>
          </div>
        </section>
      </div>
    </div>
  )
}
