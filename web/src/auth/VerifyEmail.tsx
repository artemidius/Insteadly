import { useState } from 'react'
import type { User as FirebaseUser } from 'firebase/auth'

import { api } from '../api'
import { useI18n } from '../i18n'
import { returnPathFromSearch, useRouter } from '../router'
import { AuthLayout } from './AuthLayout'
import { useAuth } from './AuthProvider'
import { ReauthPanel } from './ReauthPanel'
import {
  currentFirebaseUser,
  firebaseErrorMessage,
  freshFirebaseIDToken,
  reloadFirebaseUser,
  sendEmailVerificationFor,
} from './firebase'
import { flowErrorMessage } from './firebaseFlow'

export function VerifyEmail() {
  const { config, user, setUser } = useAuth()
  const { search, navigate } = useRouter()
  const { t } = useI18n()
  const returnTo = returnPathFromSearch(search)
  const [hasFirebaseUser, setHasFirebaseUser] = useState(() => currentFirebaseUser() !== null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [status, setStatus] = useState<string | null>(null)

  if (!config || !user) return null

  function continueToApp() {
    navigate(returnTo ?? '/app/')
  }

  async function refreshVerification(firebaseUser: FirebaseUser) {
    setBusy(true)
    setError(null)
    setStatus(null)
    try {
      await reloadFirebaseUser(firebaseUser)
      if (!firebaseUser.emailVerified) {
        setError(t('verify_email_not_yet'))
        return
      }
      const token = await freshFirebaseIDToken(firebaseUser)
      const updated = await api.identitySync(token)
      setUser(updated)
      setStatus(t('verify_email_success'))
      navigate(returnTo ?? '/app/')
    } catch (err) {
      setError(flowErrorMessage(err, t, 'password'))
    } finally {
      setBusy(false)
    }
  }

  async function handleRefresh() {
    const firebaseUser = currentFirebaseUser()
    if (!firebaseUser) {
      setHasFirebaseUser(false)
      return
    }
    await refreshVerification(firebaseUser)
  }

  async function handleResend() {
    const firebaseUser = currentFirebaseUser()
    if (!firebaseUser) {
      setHasFirebaseUser(false)
      return
    }
    setBusy(true)
    setError(null)
    setStatus(null)
    try {
      await sendEmailVerificationFor(firebaseUser, `${window.location.origin}/app/verify-email`)
      setStatus(t('verify_email_sent'))
    } catch (err) {
      setError(firebaseErrorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  async function handleReauthenticated(firebaseUser: FirebaseUser) {
    setHasFirebaseUser(true)
    await refreshVerification(firebaseUser)
  }

  return (
    <AuthLayout title={t('verify_email_title')} description={t('verify_email_body', { email: user.email })}>
      {user.email_verified ? (
        <p className="ds-state ds-state--success" role="status">
          {t('verify_email_success')}
        </p>
      ) : (
        <>
          {!hasFirebaseUser ? (
            <>
              <p className="muted">{t('verify_email_reauth')}</p>
              <ReauthPanel
                email={user.email}
                methods={config.auth.methods}
                idPrefix="verify-email-reauth"
                onAuthenticated={handleReauthenticated}
              />
            </>
          ) : (
            <div className="ds-actions auth-actions">
              <button
                type="button"
                className="ds-button ds-button--primary"
                onClick={() => void handleResend()}
                disabled={busy}
              >
                {busy ? t('verify_email_resending') : t('verify_email_resend')}
              </button>
              <button
                type="button"
                className="ds-button ds-button--secondary"
                onClick={() => void handleRefresh()}
                disabled={busy}
              >
                {busy ? t('verify_email_refreshing') : t('verify_email_refresh')}
              </button>
            </div>
          )}
        </>
      )}
      {status && (
        <p className="ds-state ds-state--success" role="status">
          {status}
        </p>
      )}
      {error && (
        <p className="auth-error" role="alert">
          {error}
        </p>
      )}
      <p className="auth-switch">
        <button
          type="button"
          className="ds-button ds-button--quiet auth-switch-action"
          onClick={continueToApp}
          disabled={busy}
        >
          {t('verify_email_skip')}
        </button>
      </p>
    </AuthLayout>
  )
}
