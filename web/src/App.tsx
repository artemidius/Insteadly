import { useEffect, type ReactNode } from 'react'

import { Account } from './account/Account'
import { initializeConsentAnalytics } from './analytics'
import { FirebaseSignIn } from './auth/FirebaseSignIn'
import { FirebaseSignUp } from './auth/FirebaseSignUp'
import { Consent } from './auth/Consent'
import { Login } from './auth/Login'
import { Register } from './auth/Register'
import { useAuth } from './auth/AuthProvider'
import { CallCardDetailPage } from './callcards/CallCardDetailPage'
import { CallCardListPage } from './callcards/CallCardListPage'
import { CallCardNewPage } from './callcards/CallCardNewPage'
import { CreditsPage } from './credits/CreditsPage'
import { AppointmentsPage } from './appointments/AppointmentsPage'
import { Dashboard } from './dashboard/Dashboard'
import { NotificationsPage } from './notifications/NotificationsPage'
import { SupportPage } from './support/SupportPage'
import { SearchPage } from './directory/SearchPage'
import { RequestDetailPage } from './requests/RequestDetailPage'
import { RequestsPage } from './requests/RequestsPage'
import { I18nProvider, useI18n } from './i18n'
import { RouterProvider, pathWithReturn, returnPathFromSearch, signInPath, useRouter } from './router'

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

function Disabled() {
  const { t } = useI18n()
  return (
    <main className="centered">
      <section className="auth-form">
        <h1>{t('disabled_title')}</h1>
        <p>{t('disabled_body')}</p>
      </section>
    </main>
  )
}

function NotFound() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  return (
    <main className="centered">
      <section className="auth-form">
        <h1>{t('not_found_title')}</h1>
        <p>{t('not_found_body')}</p>
        <button type="button" onClick={() => navigate('/app/')}>
          {t('not_found_link')}
        </button>
      </section>
    </main>
  )
}

function SignInRoute() {
  const { config, user } = useAuth()
  const { search, navigate } = useRouter()
  const returnTo = returnPathFromSearch(search)
  if (user) return <Redirect to={returnTo ?? '/app/'} />
  if (!config) return null
  if (config.auth.mode === 'off') return <Disabled />
  if (config.auth.mode === 'cookie') {
    return (
      <main className="centered">
        <Login onSwitch={() => navigate(pathWithReturn('/app/sign-up', returnTo))} />
      </main>
    )
  }
  return <FirebaseSignIn />
}

function SignUpRoute() {
  const { config, user } = useAuth()
  const { search, navigate } = useRouter()
  const returnTo = returnPathFromSearch(search)
  if (user) return <Redirect to={returnTo ?? '/app/'} />
  if (!config) return null
  if (config.auth.mode === 'off') return <Disabled />
  if (config.auth.mode === 'cookie') {
    return (
      <main className="centered">
        <Register onSwitch={() => navigate(pathWithReturn('/app/sign-in', returnTo))} />
      </main>
    )
  }
  return <FirebaseSignUp />
}

function AuthRequired({ children }: { children: ReactNode }) {
  const { user } = useAuth()
  const { path, search } = useRouter()
  if (!user) {
    return <Redirect to={signInPath(`${path}${search}`)} />
  }
  return <>{children}</>
}

function AccountRoute() {
  const { config, user } = useAuth()
  if (!config) return null
  if (!user) return <Redirect to={signInPath('/app/account')} />
  if (config.auth.mode !== 'firebase') return <Redirect to="/app/" />
  return <Account />
}

function FirebaseRequired({ children }: { children: ReactNode }) {
  const { config, user } = useAuth()
  const { path, search, navigate } = useRouter()
  const { t } = useI18n()
  if (!config) return null
  if (config.auth.mode !== 'firebase') {
    return (
      <main className="centered">
        <section className="auth-form">
          <h1>{t('firebase_required_title')}</h1>
          <p>{t('firebase_required_body')}</p>
          <button type="button" onClick={() => navigate('/app/')}>
            {t('back_to_app')}
          </button>
        </section>
      </main>
    )
  }
  if (!user) return <Redirect to={signInPath(`${path}${search}`)} />
  return <>{children}</>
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
  if (config.auth.mode !== 'firebase') return <Redirect to="/app/" />
  if (user && !pendingIdentity) return <Redirect to="/app/account" />
  return <Consent />
}

function Routes() {
  const { config } = useAuth()
  const { path } = useRouter()
  const authMode = config?.auth.mode
  if (path === '/app/sign-in') return <SignInRoute />
  if (path === '/app/sign-up') return <SignUpRoute />
  if (path === '/app/consent') return <ConsentRoute />
  if (path === '/app/account') return <AccountRoute />
  if (path === '/app/search') {
    return (
      <FirebaseRequired>
        <SearchPage />
      </FirebaseRequired>
    )
  }
  if (path === '/app/call-cards' || path === '/app/call-cards/' || path.startsWith('/app/call-cards/')) {
    return (
      <FirebaseRequired>
        <CallCardRoute />
      </FirebaseRequired>
    )
  }
  if (path === '/app/requests' || path === '/app/requests/' || path.startsWith('/app/requests/')) {
    return (
      <FirebaseRequired>
        <RequestRoute />
      </FirebaseRequired>
    )
  }
  if (path === '/app/credits' || path === '/app/credits/') {
    return (
      <FirebaseRequired>
        <CreditsPage />
      </FirebaseRequired>
    )
  }
  if (path === '/app/notifications' || path === '/app/notifications/') {
    return (
      <FirebaseRequired>
        <NotificationsPage />
      </FirebaseRequired>
    )
  }
  if (path === '/app/appointments' || path === '/app/appointments/') {
    return (
      <FirebaseRequired>
        <AppointmentsPage />
      </FirebaseRequired>
    )
  }
  if (path === '/app/support' || path === '/app/support/') {
    return (
      <FirebaseRequired>
        <SupportPage />
      </FirebaseRequired>
    )
  }
  if (path === '/app' || path === '/app/' || path === '/dashboard' || path.startsWith('/dashboard/') || path === '/orders' || path.startsWith('/orders/')) {
    return (
      <AuthRequired>
        <Dashboard />
      </AuthRequired>
    )
  }
  if (path.startsWith('/app/')) return <NotFound />
  if (authMode === 'off') return <Disabled />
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
