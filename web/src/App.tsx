import { useEffect, type ReactNode } from 'react'

import { Account } from './account/Account'
import { AdminPage } from './admin/AdminPage'
import { PrivacyPage } from './account/PrivacyPage'
import { initializeConsentAnalytics } from './analytics'
import { AuthLayout } from './auth/AuthLayout'
import { FirebaseSignIn } from './auth/FirebaseSignIn'
import { ForgotPassword } from './auth/ForgotPassword'
import { VerifyEmail } from './auth/VerifyEmail'
import { Consent } from './auth/Consent'
import { useAuth } from './auth/AuthProvider'
import { CallCardDetailPage } from './callcards/CallCardDetailPage'
import { CallCardListPage } from './callcards/CallCardListPage'
import { CallCardNewPage } from './callcards/CallCardNewPage'
import { CreditsPage } from './credits/CreditsPage'
import { AppointmentsPage } from './appointments/AppointmentsPage'
import { Dashboard } from './dashboard/Dashboard'
import { NotificationsPage } from './notifications/NotificationsPage'
import { SupportPage } from './support/SupportPage'
import { SupportRequestsPage } from './support/SupportRequestsPage'
import { SearchPage } from './directory/SearchPage'
import { RequestDetailPage } from './requests/RequestDetailPage'
import { RequestsPage } from './requests/RequestsPage'
import { I18nProvider, useI18n } from './i18n'
import { RouterProvider, returnPathFromSearch, signInPath, useRouter } from './router'
import { AppShell, PageHeader } from './shell/AppShell'

function Redirect({ to, replace = true }: { to: string; replace?: boolean }) {
  const { navigate } = useRouter()
  useEffect(() => {
    navigate(to, { replace })
  }, [navigate, replace, to])
  return null
}

function FocusOnRoute() {
  const { path, search } = useRouter()
  useEffect(() => {
    const heading = document.querySelector<HTMLElement>('main h1, [data-route-heading], main h2, h1')
    if (heading) {
      heading.tabIndex = -1
      heading.focus({ preventScroll: true })
    }
  }, [path, search])
  return null
}

function UnsupportedMode({ mode }: { mode: 'off' | 'cookie' }) {
  const { t } = useI18n()
  const title = mode === 'off' ? t('disabled_title') : t('legacy_unavailable_title')
  const body = mode === 'off' ? t('disabled_body') : t('legacy_unavailable_body')
  return (
    <AuthLayout title={title}>
      <p className="muted">{body}</p>
    </AuthLayout>
  )
}

function NotFound() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  return (
    <AuthLayout title={t('not_found_title')}>
      <p className="muted">{t('not_found_body')}</p>
      <button type="button" className="ds-button ds-button--secondary" onClick={() => navigate('/app/')}>
        {t('not_found_link')}
      </button>
    </AuthLayout>
  )
}

function SignInRoute() {
  const { config, user } = useAuth()
  const { search } = useRouter()
  const returnTo = returnPathFromSearch(search)
  if (user) return <Redirect to={returnTo ?? '/app/'} />
  if (!config) return null
  if (config.auth.mode !== 'firebase') return <UnsupportedMode mode={config.auth.mode} />
  return <FirebaseSignIn />
}

function SignUpRoute() {
  const { config, user } = useAuth()
  const { search } = useRouter()
  const returnTo = returnPathFromSearch(search)
  if (user) return <Redirect to={returnTo ?? '/app/'} />
  if (!config) return null
  if (config.auth.mode !== 'firebase') return <UnsupportedMode mode={config.auth.mode} />
  return <Redirect to={signInPath(returnTo)} />
}

function CallsUnavailable() {
  const { t } = useI18n()
  const { config } = useAuth()
  const notice = config?.operations?.pre_call_notice?.trim()
  return (
    <div className="app-page">
      <PageHeader title={t('calls_unavailable_title')} />
      <div className="page-body">
        <p className="notice" role="note">
          {notice || t('calls_unavailable_body')}
        </p>
      </div>
    </div>
  )
}

// Customer app routes require a Firebase account session and render inside the app
// shell. Non-Firebase/legacy modes stay explicit fail-closed screens.
function FirebaseRequired({ children }: { children: ReactNode }) {
  const { config, user } = useAuth()
  const { path, search } = useRouter()
  if (!config) return null
  if (config.auth.mode !== 'firebase') return <UnsupportedMode mode={config.auth.mode} />
  if (!user) return <Redirect to={signInPath(`${path}${search}`)} />
  return <>{children}</>
}

function CustomerRoute({ children }: { children: ReactNode }) {
  return (
    <FirebaseRequired>
      <AppShell>{children}</AppShell>
    </FirebaseRequired>
  )
}

function CallCardRoute() {
  const { path } = useRouter()
  const segments = path.split('/').filter(Boolean)
  if (segments.length === 3 && segments[2] === 'new') return <CallCardNewPage />
  if (segments.length === 3) return <CallCardDetailPage />
  return <CallCardListPage />
}

function RequestRoute() {
  const { path } = useRouter()
  const segments = path.split('/').filter(Boolean)
  if (segments.length === 3) return <RequestDetailPage />
  return <RequestsPage />
}

function ConsentRoute() {
  const { config, user, pendingIdentity } = useAuth()
  if (!config) return null
  if (config.auth.mode !== 'firebase') return <UnsupportedMode mode={config.auth.mode} />
  if (user && !pendingIdentity) return <Redirect to="/app/account" />
  return <Consent />
}

function VerifyEmailRoute() {
  const { config, user } = useAuth()
  const { path, search } = useRouter()
  if (!config) return null
  if (config.auth.mode !== 'firebase') return <UnsupportedMode mode={config.auth.mode} />
  if (!user) return <Redirect to={signInPath(`${path}${search}`)} />
  return <VerifyEmail />
}

function AuthOnlyRoute({ children }: { children: ReactNode }) {
  const { config } = useAuth()
  if (!config) return null
  if (config.auth.mode !== 'firebase') return <UnsupportedMode mode={config.auth.mode} />
  return <>{children}</>
}

function Routes() {
  const { config } = useAuth()
  const { path } = useRouter()
  const authMode = config?.auth.mode
  const callsAvailable = config?.operations?.calls_available !== false
  if (path === '/app/sign-in') return <SignInRoute />
  if (path === '/app/sign-up') return <SignUpRoute />
  if (path === '/app/forgot-password') {
    return (
      <AuthOnlyRoute>
        <ForgotPassword />
      </AuthOnlyRoute>
    )
  }
  if (path === '/app/consent') return <ConsentRoute />
  if (path === '/app/verify-email') return <VerifyEmailRoute />
  if (path === '/app/account') {
    return (
      <CustomerRoute>
        <Account />
      </CustomerRoute>
    )
  }
  if (path === '/app/privacy') {
    return (
      <CustomerRoute>
        <PrivacyPage />
      </CustomerRoute>
    )
  }
  if (path === '/app/admin' || path === '/app/admin/') {
    return (
      <CustomerRoute>
        <AdminPage />
      </CustomerRoute>
    )
  }
  if (path === '/app/search') {
    return (
      <CustomerRoute>
        {callsAvailable ? <SearchPage /> : <CallsUnavailable />}
      </CustomerRoute>
    )
  }
  if (path === '/app/call-cards' || path === '/app/call-cards/' || path.startsWith('/app/call-cards/')) {
    return (
      <CustomerRoute>
        {callsAvailable ? <CallCardRoute /> : <CallsUnavailable />}
      </CustomerRoute>
    )
  }
  if (path === '/app/requests' || path === '/app/requests/' || path.startsWith('/app/requests/')) {
    return (
      <CustomerRoute>
        {callsAvailable ? <RequestRoute /> : <CallsUnavailable />}
      </CustomerRoute>
    )
  }
  if (path === '/app/credits' || path === '/app/credits/') {
    return (
      <CustomerRoute>
        <CreditsPage />
      </CustomerRoute>
    )
  }
  if (path === '/app/notifications' || path === '/app/notifications/') {
    return (
      <CustomerRoute>
        <NotificationsPage />
      </CustomerRoute>
    )
  }
  if (path === '/app/appointments' || path === '/app/appointments/') {
    return (
      <CustomerRoute>
        {callsAvailable ? <AppointmentsPage /> : <CallsUnavailable />}
      </CustomerRoute>
    )
  }
  if (path === '/app/support-requests' || path === '/app/support-requests/') {
    return (
      <CustomerRoute>
        <SupportRequestsPage />
      </CustomerRoute>
    )
  }
  if (path === '/app/support' || path === '/app/support/') {
    return (
      <FirebaseRequired>
        <SupportPage />
      </FirebaseRequired>
    )
  }
  if (
    path === '/dashboard' ||
    path.startsWith('/dashboard/') ||
    path === '/orders' ||
    path.startsWith('/orders/')
  ) {
    return <Redirect to="/app/" />
  }
  if (path === '/app' || path === '/app/') {
    return (
      <CustomerRoute>
        <Dashboard />
      </CustomerRoute>
    )
  }
  if (path.startsWith('/app/')) return <NotFound />
  if (authMode === 'off') return <UnsupportedMode mode="off" />
  return <NotFound />
}

function AppContent() {
  const { loading, config } = useAuth()
  useEffect(() => {
    if (config) void initializeConsentAnalytics(config)
  }, [config])
  if (loading) {
    return (
      <main className="centered">
        <p className="muted">Loading Insteadly…</p>
      </main>
    )
  }
  if (!config) {
    return (
      <main className="centered">
        <p className="muted">Loading Insteadly…</p>
      </main>
    )
  }
  return (
    <I18nProvider serverLocales={config.locales}>
      <FocusOnRoute />
      <Routes />
    </I18nProvider>
  )
}

export default function App() {
  return (
    <RouterProvider>
      <AppContent />
    </RouterProvider>
  )
}
