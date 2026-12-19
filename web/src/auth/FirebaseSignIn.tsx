import { useState, type FormEvent } from 'react'

import { useI18n } from '../i18n'
import { pathWithReturn, returnPathFromSearch, useRouter, verifyEmailPath } from '../router'
import { AuthLayout } from './AuthLayout'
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
      <AuthLayout title={t('legal_blocked_title')}>
        <p className="muted">{t('legal_blocked_body')}</p>
      </AuthLayout>
    )
  }
  if (config.auth.mode !== 'firebase' || !config.auth.available || !config.auth.firebase) {
    return (
      <AuthLayout title={t('auth_unavailable_title')}>
        <p className="muted">{t('auth_unavailable_body')}</p>
      </AuthLayout>
    )
  }
  const methods = config.auth.methods.filter((method) => method === 'password' || method === 'google' || method === 'apple')
  const hasProvider = methods.includes('google') || methods.includes('apple')
  if (methods.length === 0) {
    return (
      <AuthLayout title={t('auth_unavailable_title')}>
        <p className="muted">{t('auth_unavailable_body')}</p>
      </AuthLayout>
    )
  }

  async function completeSignIn(firebaseUser: Parameters<typeof freshFirebaseIDToken>[0], method: 'password' | 'google' | 'apple') {
    try {
      const outcome = await exchangeWithRecovery({
        getToken: () => freshFirebaseIDToken(firebaseUser),
        acceptedLegal: [],
        method,
        locale,
        setUser,
      })
      navigate(outcome.user.email_verified ? returnTo ?? '/app/' : verifyEmailPath(returnTo))
    } catch (err) {
      if (isConsentRequired(err)) {
        try {
          const idToken = await freshFirebaseIDToken(firebaseUser)
          setPendingIdentity({ idToken, method, signupIntent: false, returnTo })
          await refreshConfig()
          navigate('/app/consent')
        } catch (refreshError) {
          await signOutFirebase()
          setError(flowErrorMessage(refreshError, t, method))
        }
        return
      }
      await signOutFirebase()
      setError(flowErrorMessage(err, t, method))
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
      setError(flowErrorMessage(err, t, 'password'))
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
      setError(flowErrorMessage(err, t, method))
    } finally {
      setBusy(false)
    }
  }

  const signUpHref = pathWithReturn('/app/sign-up', returnTo)

  return (
    <AuthLayout title={t('sign_in_title')} description={t('sign_in_body')}>
      {justDeleted && (
        <div role="status" className="ds-state ds-state--success">
          <strong>{t('account_deleted_title')}</strong>
          <p>{t('account_deleted_body')}</p>
        </div>
      )}
      {methods.includes('password') && (
        <form className="auth-form-body" onSubmit={handleSubmit}>
          <div className="ds-field">
            <label className="ds-field__label" htmlFor="firebase-signin-email">
              {t('email_label')}
            </label>
            <input
              id="firebase-signin-email"
              className="ds-input"
              type="email"
              autoComplete="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              disabled={busy}
            />
          </div>
          <div className="ds-field">
            <label className="ds-field__label" htmlFor="firebase-signin-password">
              {t('password_label')}
            </label>
            <input
              id="firebase-signin-password"
              className="ds-input"
              type="password"
              autoComplete="current-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              disabled={busy}
            />
          </div>
          <div>
            <a
              className="auth-link"
              href="/app/forgot-password"
              onClick={(event) => {
                if (event.defaultPrevented || event.button !== 0) return
                event.preventDefault()
                navigate('/app/forgot-password')
              }}
            >
              {t('forgot_password_link')}
            </a>
          </div>
          <button type="submit" className="ds-button ds-button--primary ds-button--block" disabled={busy}>
            {busy ? t('signing_in') : t('sign_in_button')}
          </button>
        </form>
      )}
      <AuthMethodButtons methods={hasProvider ? methods : []} disabled={busy} onProvider={handleProvider} />
      {error && (
        <p className="auth-error" role="alert">
          {error}
        </p>
      )}
      <p className="auth-switch">
        {t('need_account')}{' '}
        <button
          type="button"
          className="ds-button ds-button--quiet auth-switch-action"
          onClick={() => navigate(signUpHref)}
          disabled={busy}
        >
          {t('create_one')}
        </button>
      </p>
    </AuthLayout>
  )
}
