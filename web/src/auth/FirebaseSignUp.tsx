import { useState, type FormEvent } from 'react'
import type { User as FirebaseUser } from 'firebase/auth'

import { useI18n } from '../i18n'
import { pathWithReturn, returnPathFromSearch, useRouter } from '../router'
import { AuthMethodButtons } from './AuthMethodButtons'
import { useAuth } from './AuthProvider'
import { LegalCheckboxes, legalDocumentKey } from './LegalCheckboxes'
import {
  createEmailPassword,
  deleteCurrentFirebaseUser,
  freshFirebaseIDToken,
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
  const required = config.legal.required
  const allAccepted = required.length > 0 && required.every((document) => checked[legalDocumentKey(document)] === true)
  const acceptedLegal = required.map((document) => ({ document_id: document.document_id, version: document.version }))

  async function completeSignUp(firebaseUser: FirebaseUser, method: 'password' | 'google' | 'apple', createdWithPassword: boolean) {
    try {
      await exchangeWithRecovery({
        getToken: () => freshFirebaseIDToken(firebaseUser),
        acceptedLegal,
        method,
        locale,
        setUser,
      })
      navigate(returnTo ?? '/app/')
    } catch (err) {
      if (isConsentRequired(err)) {
        try {
          const idToken = await freshFirebaseIDToken(firebaseUser)
          setPendingIdentity({ idToken, method, signupIntent: true, returnTo })
          await refreshConfig()
          navigate('/app/consent')
        } catch (refreshError) {
          await signOutFirebase()
          setError(flowErrorMessage(refreshError, t))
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
      setError(flowErrorMessage(err, t))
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
      await completeSignUp(firebaseUser, 'password', true)
    } catch (err) {
      await signOutFirebase()
      setError(flowErrorMessage(err, t))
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
      setError(flowErrorMessage(err, t))
    } finally {
      setBusy(false)
    }
  }

  const signInHref = pathWithReturn('/app/sign-in', returnTo)

  return (
    <main className="centered">
      <section className="auth-form">
        <h1>{t('sign_up_title')}</h1>
        <p className="muted">{t('sign_up_body')}</p>
        <LegalCheckboxes
          documents={required}
          checked={checked}
          onChange={(documentKey, isChecked) => setChecked((previous) => ({ ...previous, [documentKey]: isChecked }))}
          idPrefix="signup-legal"
        />
        {!allAccepted && <p className="muted">{t('signup_legal_need_all')}</p>}
        {methods.includes('password') && (
          <form onSubmit={handleSubmit}>
            <label htmlFor="firebase-signup-email">{t('email_label')}</label>
            <input
              id="firebase-signup-email"
              type="email"
              autoComplete="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              disabled={busy}
            />
            <label htmlFor="firebase-signup-password">{t('password_label')}</label>
            <input
              id="firebase-signup-password"
              type="password"
              autoComplete="new-password"
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              disabled={busy}
            />
            <button type="submit" disabled={busy || !allAccepted}>
              {busy ? t('creating_account') : t('sign_up_button')}
            </button>
          </form>
        )}
        <AuthMethodButtons methods={methods} disabled={busy || !allAccepted} onProvider={handleProvider} />
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <p className="switch">
          {t('have_account')}{' '}
          <button type="button" className="link" onClick={() => navigate(signInHref)} disabled={busy}>
            {t('sign_in_link')}
          </button>
        </p>
      </section>
    </main>
  )
}
