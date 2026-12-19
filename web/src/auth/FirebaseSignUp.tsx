import { useState, type FormEvent } from 'react'
import type { User as FirebaseUser } from 'firebase/auth'

import { useI18n } from '../i18n'
import { pathWithReturn, returnPathFromSearch, useRouter, verifyEmailPath } from '../router'
import { AuthLayout } from './AuthLayout'
import { AuthMethodButtons } from './AuthMethodButtons'
import { useAuth } from './AuthProvider'
import { LegalCheckboxes, legalDocumentKey } from './LegalCheckboxes'
import {
  createEmailPassword,
  deleteCurrentFirebaseUser,
  freshFirebaseIDToken,
  sendEmailVerificationFor,
  signInProvider,
  signOutFirebase,
} from './firebase'
import { exchangeWithRecovery, flowErrorMessage, isConsentRequired } from './firebaseFlow'

export function FirebaseSignUp() {
  const { config, setUser, setPendingIdentity, refreshConfig } = useAuth()
  const { navigate, search } = useRouter()
  const { t, locale } = useI18n()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [checked, setChecked] = useState<Record<string, boolean>>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const returnTo = returnPathFromSearch(search)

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
  if (methods.length === 0) {
    return (
      <AuthLayout title={t('auth_unavailable_title')}>
        <p className="muted">{t('auth_unavailable_body')}</p>
      </AuthLayout>
    )
  }
  const required = config.legal.required
  const allAccepted = required.length > 0 && required.every((document) => checked[legalDocumentKey(document)] === true)
  const acceptedLegal = required.map((document) => ({ document_id: document.document_id, version: document.version }))

  async function completeSignUp(firebaseUser: FirebaseUser, method: 'password' | 'google' | 'apple', createdWithPassword: boolean) {
    try {
      const outcome = await exchangeWithRecovery({
        getToken: () => freshFirebaseIDToken(firebaseUser),
        acceptedLegal,
        method,
        locale,
        setUser,
      })
      navigate(outcome.user.email_verified ? returnTo ?? '/app/' : verifyEmailPath(returnTo))
    } catch (err) {
      if (isConsentRequired(err)) {
        try {
          const idToken = await freshFirebaseIDToken(firebaseUser)
          setPendingIdentity({ idToken, method, signupIntent: true, returnTo })
          await refreshConfig()
          navigate('/app/consent')
        } catch (refreshError) {
          await signOutFirebase()
          setError(flowErrorMessage(refreshError, t, method))
        }
        return
      }
      if (createdWithPassword) {
        try {
          await deleteCurrentFirebaseUser()
        } catch {
          // Best effort: signing out below prevents a local orphan from acting as a session.
        }
      }
      await signOutFirebase()
      setError(flowErrorMessage(err, t, method))
    }
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError(null)
    if (!allAccepted) {
      setError(t('signup_legal_need_all'))
      return
    }
    setBusy(true)
    try {
      const firebaseUser = await createEmailPassword(email.trim(), password)
      // The account is kept when the verification email cannot be sent; the verify page
      // offers a resend action instead of dropping the new identity.
      try {
        await sendEmailVerificationFor(firebaseUser, `${window.location.origin}/app/verify-email`)
      } catch {
        // Resend remains available on /app/verify-email.
      }
      await completeSignUp(firebaseUser, 'password', true)
    } catch (err) {
      await signOutFirebase()
      setError(flowErrorMessage(err, t, 'password'))
    } finally {
      setBusy(false)
    }
  }

  async function handleProvider(method: 'google' | 'apple') {
    if (!allAccepted) {
      setError(t('signup_legal_need_all'))
      return
    }
    setError(null)
    setBusy(true)
    try {
      const firebaseUser = await signInProvider(method)
      await completeSignUp(firebaseUser, method, false)
    } catch (err) {
      await signOutFirebase()
      setError(flowErrorMessage(err, t, method))
    } finally {
      setBusy(false)
    }
  }

  const signInHref = pathWithReturn('/app/sign-in', returnTo)

  return (
    <AuthLayout title={t('sign_up_title')} description={t('sign_up_body')}>
      <LegalCheckboxes
        documents={required}
        checked={checked}
        onChange={(documentKey, isChecked) => setChecked((previous) => ({ ...previous, [documentKey]: isChecked }))}
        idPrefix="signup-legal"
      />
      {!allAccepted && <p className="muted">{t('signup_legal_need_all')}</p>}
      {methods.includes('password') && (
        <form className="auth-form-body" onSubmit={handleSubmit}>
          <div className="ds-field">
            <label className="ds-field__label" htmlFor="firebase-signup-email">
              {t('email_label')}
            </label>
            <input
              id="firebase-signup-email"
              className="ds-input"
              type="email"
              autoComplete="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              disabled={busy}
            />
          </div>
          <div className="ds-field">
            <label className="ds-field__label" htmlFor="firebase-signup-password">
              {t('password_label')}
            </label>
            <input
              id="firebase-signup-password"
              className="ds-input"
              type="password"
              autoComplete="new-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              disabled={busy}
            />
          </div>
          <button
            type="submit"
            className="ds-button ds-button--primary ds-button--block"
            disabled={busy || !allAccepted}
          >
            {busy ? t('creating_account') : t('sign_up_button')}
          </button>
        </form>
      )}
      <AuthMethodButtons methods={methods} disabled={busy || !allAccepted} onProvider={handleProvider} />
      {error && (
        <p className="auth-error" role="alert">
          {error}
        </p>
      )}
      <p className="auth-switch">
        {t('have_account')}{' '}
        <button
          type="button"
          className="ds-button ds-button--quiet auth-switch-action"
          onClick={() => navigate(signInHref)}
          disabled={busy}
        >
          {t('sign_in_link')}
        </button>
      </p>
    </AuthLayout>
  )
}
