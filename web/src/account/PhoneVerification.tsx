import { useEffect, useRef, useState, type FormEvent } from 'react'
import type { ConfirmationResult, RecaptchaVerifier, User as FirebaseUser } from 'firebase/auth'

import { api, ApiError } from '../api'
import { trackConsentEvent } from '../analytics'
import { useI18n } from '../i18n'
import { useAuth } from '../auth/AuthProvider'
import { ReauthPanel } from '../auth/ReauthPanel'
import {
  confirmPhoneLinkCode,
  createRecaptchaVerifier,
  currentFirebaseUser,
  freshFirebaseIDToken,
  sendPhoneLinkCode,
  signOutFirebase,
} from '../auth/firebase'
import { flowErrorMessage } from '../auth/firebaseFlow'
import type { PublicClientConfig, User } from '../types'

interface PhoneVerificationProps {
  user: User
  config: PublicClientConfig
}

const e164 = /^\+[1-9][0-9]{6,14}$/

export function PhoneVerification({ user, config }: PhoneVerificationProps) {
  const { t, locale } = useI18n()
  const { setUser } = useAuth()
  const [needsReauth, setNeedsReauth] = useState(() => config.auth.methods.includes('phone') && !user.phone_verified && !currentFirebaseUser())
  const [phone, setPhone] = useState('')
  const [code, setCode] = useState('')
  const [confirmation, setConfirmation] = useState<ConfirmationResult | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [status, setStatus] = useState<string | null>(null)
  const verifier = useRef<RecaptchaVerifier | null>(null)

  useEffect(() => {
    return () => {
      if (verifier.current) {
        void verifier.current.clear()
        verifier.current = null
      }
    }
  }, [])

  if (!config.auth.methods.includes('phone')) {
    return (
      <section aria-labelledby="phone-heading">
        <h2 id="phone-heading">{t('account_phone_title')}</h2>
        <p className="muted">{t('account_phone_unavailable')}</p>
      </section>
    )
  }

  if (user.phone_verified) {
    return (
      <section aria-labelledby="phone-heading">
        <h2 id="phone-heading">{t('account_phone_title')}</h2>
        <p>
          {user.phone_number} · {t('account_phone_verified')}
        </p>
      </section>
    )
  }

  function applyServerUser(updated: User) {
    if (!user.phone_verified && updated.phone_verified) {
      trackConsentEvent('phone_verified', { locale })
    }
    setUser(updated)
  }

  async function syncWithUser(firebaseUser: FirebaseUser): Promise<User> {
    const token = await freshFirebaseIDToken(firebaseUser)
    try {
      return await api.identitySync(token)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'identity_mismatch') {
        await signOutFirebase()
        setNeedsReauth(true)
      }
      throw err
    }
  }

  async function handleReauthenticated(firebaseUser: FirebaseUser) {
    setBusy(true)
    setError(null)
    try {
      const updated = await syncWithUser(firebaseUser)
      applyServerUser(updated)
      setNeedsReauth(false)
      if (updated.phone_verified) setStatus(t('account_phone_success'))
    } catch (err) {
      setError(flowErrorMessage(err, t))
    } finally {
      setBusy(false)
    }
  }

  async function handleSend(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError(null)
    setStatus(null)
    if (!e164.test(phone.trim())) {
      setError(t('auth_invalid_phone'))
      return
    }
    const firebaseUser = currentFirebaseUser()
    if (!firebaseUser) {
      setNeedsReauth(true)
      setError(t('account_phone_need_reauth'))
      return
    }
    setBusy(true)
    try {
      const updated = await syncWithUser(firebaseUser)
      applyServerUser(updated)
      if (updated.phone_verified) {
        setStatus(t('account_phone_success'))
        return
      }
      if (verifier.current) {
        await verifier.current.clear()
        verifier.current = null
      }
      verifier.current = createRecaptchaVerifier('phone-recaptcha-container')
      const result = await sendPhoneLinkCode(firebaseUser, phone.trim(), verifier.current)
      setConfirmation(result)
      setStatus(t('account_phone_code_sent'))
    } catch (err) {
      setError(flowErrorMessage(err, t))
    } finally {
      setBusy(false)
    }
  }

  async function handleVerify(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError(null)
    setStatus(null)
    if (!confirmation || !code.trim()) {
      setError(t('account_phone_not_confirmed'))
      return
    }
    setBusy(true)
    try {
      await confirmPhoneLinkCode(confirmation, code.trim())
      const firebaseUser = currentFirebaseUser()
      if (!firebaseUser) {
        setNeedsReauth(true)
        setError(t('account_phone_need_reauth'))
        return
      }
      const updated = await syncWithUser(firebaseUser)
      applyServerUser(updated)
      if (!updated.phone_verified) {
        setError(t('account_phone_not_confirmed'))
        return
      }
      setConfirmation(null)
      setCode('')
      setStatus(t('account_phone_success'))
      if (verifier.current) {
        await verifier.current.clear()
        verifier.current = null
      }
    } catch (err) {
      setError(flowErrorMessage(err, t))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section aria-labelledby="phone-heading">
      <h2 id="phone-heading">{t('account_phone_title')}</h2>
      <p className="muted">{t('account_phone_body')}</p>
      {needsReauth && (
        <ReauthPanel
          email={user.email}
          methods={config.auth.methods}
          idPrefix="phone-reauth"
          onAuthenticated={handleReauthenticated}
        />
      )}
      {!needsReauth && (
        <>
          <form onSubmit={handleSend} aria-label={t('account_phone_send')}>
            <label htmlFor="phone-number">{t('account_phone_label')}</label>
            <input
              id="phone-number"
              type="tel"
              inputMode="tel"
              autoComplete="tel"
              value={phone}
              onChange={(event) => setPhone(event.target.value)}
              disabled={busy}
            />
            <div id="phone-recaptcha-container" />
            <button type="submit" disabled={busy}>
              {t('account_phone_send')}
            </button>
          </form>
          {confirmation && (
            <form onSubmit={handleVerify} aria-label={t('account_phone_verify')}>
              <label htmlFor="phone-code">{t('account_phone_code_label')}</label>
              <input
                id="phone-code"
                inputMode="numeric"
                autoComplete="one-time-code"
                value={code}
                onChange={(event) => setCode(event.target.value)}
                disabled={busy}
              />
              <button type="submit" disabled={busy || !code.trim()}>
                {t('account_phone_verify')}
              </button>
            </form>
          )}
        </>
      )}
      {status && (
        <p role="status" className="notice">
          {status}
        </p>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </section>
  )
}
