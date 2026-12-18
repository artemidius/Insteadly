import { useState, type FormEvent } from 'react'

import { useI18n } from '../i18n'
import { pathWithReturn, returnPathFromSearch, useRouter } from '../router'
import { AuthMethodButtons } from './AuthMethodButtons'
import { useAuth } from './AuthProvider'
import {
  freshFirebaseIDToken,
  signInEmailPassword,
  signInProvider,
  signOutFirebase,
} from './firebase'
import { exchangeWithRecovery, flowErrorMessage, isConsentRequired } from './firebaseFlow'

export function FirebaseSignIn() {
  const { config, setUser, setPendingIdentity, refreshConfig } = useAuth()
  const { navigate, search } = useRouter()
  const { t, locale } = useI18n()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const returnTo = returnPathFromSearch(search)
  const justDeleted = new URLSearchParams(search).get('deleted') === '1'

  if (!config) return null

  if (!config.legal.ready || config.legal.required.length === 0) {
    return (
      <main className="centered">
        <section className="auth-form">
          <h1>{t('legal_blocked_title')}</h1>
          <p>{t('legal_blocked_body')}</p>
        </section>
      </main>
    )
  }
  if (config.auth.mode !== 'firebase' || !config.auth.available || !config.auth.firebase) {
    return (
      <main className="centered">
        <section className="auth-form">
          <h1>{t('auth_unavailable_title')}</h1>
          <p>{t('auth_unavailable_body')}</p>
        </section>
      </main>
    )
  }
  const methods = config.auth.methods.filter((method) => method === 'password' || method === 'google' || method === 'apple')
  const hasProvider = methods.includes('google') || methods.includes('apple')
  if (methods.length === 0) {
    return (
      <main className="centered">
        <section className="auth-form">
          <h1>{t('auth_unavailable_title')}</h1>
          <p>{t('auth_unavailable_body')}</p>
        </section>
      </main>
    )
  }

  async function completeSignIn(firebaseUser: Parameters<typeof freshFirebaseIDToken>[0], method: 'password' | 'google' | 'apple') {
    try {
      await exchangeWithRecovery({
        getToken: () => freshFirebaseIDToken(firebaseUser),
        acceptedLegal: [],
        method,
        locale,
        setUser,
      })
      navigate(returnTo ?? '/app/')
    } catch (err) {
      if (isConsentRequired(err)) {
        try {
          const idToken = await freshFirebaseIDToken(firebaseUser)
          setPendingIdentity({ idToken, method, signupIntent: false, returnTo })
          await refreshConfig()
          navigate('/app/consent')
        } catch (refreshError) {
          await signOutFirebase()
          setError(flowErrorMessage(refreshError, t))
        }
        return
      }
      await signOutFirebase()
      setError(flowErrorMessage(err, t))
    }
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError(null)
    if (!email.trim() || !password) {
      setError(t('auth_invalid_credentials'))
      return
    }
    setBusy(true)
    try {
      const firebaseUser = await signInEmailPassword(email.trim(), password)
      await completeSignIn(firebaseUser, 'password')
    } catch (err) {
      await signOutFirebase()
      setError(flowErrorMessage(err, t))
    } finally {
      setBusy(false)
    }
  }

  async function handleProvider(method: 'google' | 'apple') {
    setError(null)
    setBusy(true)
    try {
      const firebaseUser = await signInProvider(method)
      await completeSignIn(firebaseUser, method)
    } catch (err) {
      await signOutFirebase()
      setError(flowErrorMessage(err, t))
    } finally {
      setBusy(false)
    }
  }

  const signUpHref = pathWithReturn('/app/sign-up', returnTo)

  return (
    <main className="centered">
      <section className="auth-form">
        <h1>{t('sign_in_title')}</h1>
        <p className="muted">{t('sign_in_body')}</p>
        {justDeleted && (
          <div role="status" className="notice">
            <strong>{t('account_deleted_title')}</strong>
            <p>{t('account_deleted_body')}</p>
          </div>
        )}
        {methods.includes('password') && (
          <form onSubmit={handleSubmit}>
            <label htmlFor="firebase-signin-email">{t('email_label')}</label>
            <input
              id="firebase-signin-email"
              type="email"
              autoComplete="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              disabled={busy}
            />
            <label htmlFor="firebase-signin-password">{t('password_label')}</label>
            <input
              id="firebase-signin-password"
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              disabled={busy}
            />
            <button type="submit" disabled={busy}>
              {busy ? t('signing_in') : t('sign_in_button')}
            </button>
          </form>
        )}
        <AuthMethodButtons methods={hasProvider ? methods : []} disabled={busy} onProvider={handleProvider} />
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <p className="switch">
          {t('need_account')}{' '}
          <button
            type="button"
            className="link"
            onClick={() => navigate(signUpHref)}
            disabled={busy}
          >
            {t('create_one')}
          </button>
        </p>
      </section>
    </main>
  )
}
