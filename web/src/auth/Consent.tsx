import { useState } from 'react'

import { useI18n } from '../i18n'
import { signInPath, useRouter, verifyEmailPath } from '../router'
import { AuthLayout } from './AuthLayout'
import { useAuth } from './AuthProvider'
import { LegalCheckboxes, legalDocumentKey } from './LegalCheckboxes'
import { currentFirebaseUser, deleteCurrentFirebaseUser, freshFirebaseIDToken, signOutFirebase } from './firebase'
import { exchangeWithRecovery, flowErrorMessage, isConsentRequired } from './firebaseFlow'

export function Consent() {
  const { config, pendingIdentity, setPendingIdentity, setUser, refreshConfig } = useAuth()
  const { navigate } = useRouter()
  const { t, locale } = useI18n()
  const [checked, setChecked] = useState<Record<string, boolean>>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  if (!config) return null
  if (!pendingIdentity) {
    return (
      <AuthLayout title={t('consent_title')}>
        <p className="muted">{t('consent_no_pending')}</p>
        <button type="button" className="ds-button ds-button--secondary" onClick={() => navigate(signInPath())}>
          {t('consent_return_sign_in')}
        </button>
      </AuthLayout>
    )
  }
  if (!config.legal.ready || config.legal.required.length === 0) {
    return (
      <AuthLayout title={t('legal_blocked_title')}>
        <p className="muted">{t('consent_unavailable')}</p>
        <button
          type="button"
          className="ds-button ds-button--secondary"
          onClick={() => navigate(signInPath(pendingIdentity.returnTo))}
        >
          {t('consent_return_sign_in')}
        </button>
      </AuthLayout>
    )
  }
  const required = config.legal.required
  const allAccepted = required.length > 0 && required.every((document) => checked[legalDocumentKey(document)] === true)
  const acceptedLegal = required.map((document) => ({ document_id: document.document_id, version: document.version }))

  async function getToken(): Promise<string> {
    const firebaseUser = currentFirebaseUser()
    if (firebaseUser) return freshFirebaseIDToken(firebaseUser)
    return pendingIdentity?.idToken ?? ''
  }

  async function handleContinue() {
    if (!allAccepted || !pendingIdentity) {
      setError(t('consent_need_all'))
      return
    }
    setBusy(true)
    setError(null)
    try {
      const outcome = await exchangeWithRecovery({
        getToken,
        acceptedLegal,
        method: pendingIdentity.method,
        locale,
        setUser,
      })
      const destination = outcome.user.email_verified
        ? pendingIdentity.returnTo ?? '/app/'
        : verifyEmailPath(pendingIdentity.returnTo)
      setPendingIdentity(null)
      navigate(destination)
    } catch (err) {
      if (isConsentRequired(err)) {
        await refreshConfig()
        setError(t('consent_need_all'))
        return
      }
      if (pendingIdentity.signupIntent && pendingIdentity.method === 'password') {
        try {
          await deleteCurrentFirebaseUser()
        } catch {
          // Best effort: sign-in is still cleared below if provider deletion fails.
        }
      }
      await signOutFirebase()
      setError(flowErrorMessage(err, t, pendingIdentity.method))
    } finally {
      setBusy(false)
    }
  }

  function returnToSignIn() {
    const destination = signInPath(pendingIdentity?.returnTo)
    setPendingIdentity(null)
    void signOutFirebase().catch(() => undefined)
    navigate(destination)
  }

  return (
    <AuthLayout title={t('consent_title')} description={t('consent_body')}>
      <LegalCheckboxes
        documents={required}
        checked={checked}
        onChange={(documentKey, isChecked) => setChecked((previous) => ({ ...previous, [documentKey]: isChecked }))}
        idPrefix="consent-legal"
      />
      {!allAccepted && <p className="muted">{t('consent_need_all')}</p>}
      <button
        type="button"
        className="ds-button ds-button--primary ds-button--block"
        onClick={handleContinue}
        disabled={busy || !allAccepted}
      >
        {busy ? t('signing_in') : t('consent_continue')}
      </button>
      <p className="auth-switch">
        <button
          type="button"
          className="ds-button ds-button--quiet auth-switch-action"
          onClick={returnToSignIn}
          disabled={busy}
        >
          {t('consent_return_sign_in')}
        </button>
      </p>
      {error && (
        <p className="auth-error" role="alert">
          {error}
        </p>
      )}
    </AuthLayout>
  )
}
