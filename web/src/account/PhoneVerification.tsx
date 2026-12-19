import { useEffect, useRef, useState, type FormEvent } from 'react'
import type { ConfirmationResult, RecaptchaVerifier, User as FirebaseUser } from 'firebase/auth'

import { api, ApiError } from '../api'
import { trackConsentEvent } from '../analytics'
import { useI18n } from '../i18n'
import { useAuth } from '../auth/AuthProvider'
import { ReauthPanel } from '../auth/ReauthPanel'
import { phoneIsTestVerified, phoneRequirementMet, testPhoneFallbackEnabled } from '../auth/phoneGate'
import {
  confirmPhoneLinkCode,
  createRecaptchaVerifier,
  currentFirebaseUser,
  freshFirebaseIDToken,
  phoneSendFailure,
  phoneSendFailureMessage,
  sendPhoneLinkCode,
  signOutFirebase,
  type PhoneSendFailure,
} from '../auth/firebase'
import { flowErrorMessage } from '../auth/firebaseFlow'
import type { PublicClientConfig, User } from '../types'
import { TestPhonePanel } from './TestPhonePanel'

interface PhoneVerificationProps {
  user: User
  config: PublicClientConfig
}

const e164 = /^\+[1-9][0-9]{6,14}$/

export function PhoneVerification({ user, config }: PhoneVerificationProps) {
  const { t, locale } = useI18n()
  const { setUser } = useAuth()
  const satisfied = phoneRequirementMet(user, config)
  const [needsReauth, setNeedsReauth] = useState(
    () => config.auth.methods.includes('phone') && !satisfied && !currentFirebaseUser(),
  )
  const [phone, setPhone] = useState('')
  const [code, setCode] = useState('')
  const [confirmation, setConfirmation] = useState<ConfirmationResult | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [status, setStatus] = useState<string | null>(null)
  const [sendFailure, setSendFailure] = useState<PhoneSendFailure | null>(null)
  const verifier = useRef<RecaptchaVerifier | null>(null)

  useEffect(() => {
    return () => {
      if (verifier.current) {
        void verifier.current.clear()
        verifier.current = null
      }
    }
  }, [])

  if (satisfied) {
    return (
      <section aria-labelledby="phone-heading">
        <h2 id="phone-heading">{t('account_phone_title')}</h2>
        <p>
          {user.phone_number} ·{' '}
          {phoneIsTestVerified(user, config) ? t('account_phone_test_verified') : t('account_phone_verified')}
        </p>
      </section>
    )
  }

  if (!config.auth.methods.includes('phone')) {
    return (
      <section aria-labelledby="phone-heading">
        <h2 id="phone-heading">{t('account_phone_title')}</h2>
        <p className="muted">{t('account_phone_unavailable')}</p>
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
      setError(flowErrorMessage(err, t, 'phone'))
    } finally {
      setBusy(false)
    }
  }

  async function handleSend(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError(null)
    setStatus(null)
    setSendFailure(null)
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
      if (phoneRequirementMet(updated, config)) {
        setStatus(t('account_phone_success'))
        return
      }
      if (verifier.current) {
        await verifier.current.clear()
        verifier.current = null
      }
      verifier.current = createRecaptchaVerifier('phone-recaptcha-container')
      let result: ConfirmationResult
      try {
        result = await sendPhoneLinkCode(firebaseUser, phone.trim(), verifier.current)
      } catch (err) {
        const failure = phoneSendFailure(err)
        if (failure) {
          // Show the provider's real limitation; never substitute automatically.
          setSendFailure(failure)
          setError(phoneSendFailureMessage(err))
          return
        }
        throw err
      }
      setConfirmation(result)
      setStatus(t('account_phone_code_sent'))
    } catch (err) {
      setError(flowErrorMessage(err, t, 'phone'))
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
      setError(flowErrorMessage(err, t, 'phone'))
    } finally {
      setBusy(false)
    }
  }

  function handleTestVerified(updated: User) {
    setUser(updated)
    setSendFailure(null)
    setError(null)
    setStatus(t('phone_test_mode_success'))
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
          <form className="auth-form-body" onSubmit={handleSend} aria-label={t('account_phone_send')}>
            <div className="ds-field">
              <label className="ds-field__label" htmlFor="phone-number">
                {t('account_phone_label')}
              </label>
              <input
                id="phone-number"
                className="ds-input"
                type="tel"
                inputMode="tel"
                autoComplete="tel"
                value={phone}
                onChange={(event) => setPhone(event.target.value)}
                disabled={busy}
              />
            </div>
            <div id="phone-recaptcha-container" />
            <button type="submit" className="ds-button ds-button--primary" disabled={busy}>
              {t('account_phone_send')}
            </button>
          </form>
          {confirmation && (
            <form className="auth-form-body" onSubmit={handleVerify} aria-label={t('account_phone_verify')}>
              <div className="ds-field">
                <label className="ds-field__label" htmlFor="phone-code">
                  {t('account_phone_code_label')}
                </label>
                <input
                  id="phone-code"
                  className="ds-input"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  value={code}
                  onChange={(event) => setCode(event.target.value)}
                  disabled={busy}
                />
              </div>
              <button
                type="submit"
                className="ds-button ds-button--primary"
                disabled={busy || !code.trim()}
              >
                {t('account_phone_verify')}
              </button>
            </form>
          )}
        </>
      )}
      {sendFailure && testPhoneFallbackEnabled(config) && (
        <TestPhonePanel phone={phone} disabled={busy} onVerified={handleTestVerified} />
      )}
      {status && (
        <p role="status" className="ds-state ds-state--success">
          {status}
        </p>
      )}
      {error && (
        <p className="auth-error" role="alert">
          {error}
        </p>
      )}
    </section>
  )
}
