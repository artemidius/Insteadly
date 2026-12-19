import { useState, type FormEvent } from 'react'

import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { AuthLayout } from './AuthLayout'
import { useAuth } from './AuthProvider'
import { firebaseErrorMessage, firebaseErrorCode, sendPasswordResetFor } from './firebase'

export function ForgotPassword() {
  const { config } = useAuth()
  const { navigate } = useRouter()
  const { t } = useI18n()
  const [email, setEmail] = useState('')
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState(false)
  const [error, setError] = useState<string | null>(null)

  if (!config) return null
  if (config.auth.mode !== 'firebase' || !config.auth.available) {
    return (
      <AuthLayout title={t('forgot_password_title')}>
        <p className="muted">{t('forgot_password_unavailable')}</p>
        <button type="button" className="ds-button ds-button--secondary" onClick={() => navigate('/app/sign-in')}>
          {t('forgot_password_back')}
        </button>
      </AuthLayout>
    )
  }
  const canReset = config.auth.methods.includes('password')

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError(null)
    if (!email.trim()) {
      setError(t('auth_invalid_credentials'))
      return
    }
    setBusy(true)
    try {
      await sendPasswordResetFor(email.trim(), `${window.location.origin}/app/sign-in`)
      setDone(true)
    } catch (err) {
      // Never reveal whether the address exists; user-not-found is a generic success.
      if (firebaseErrorCode(err) === 'auth/user-not-found') {
        setDone(true)
      } else {
        setError(firebaseErrorMessage(err))
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <AuthLayout title={t('forgot_password_title')} description={t('forgot_password_body')}>
      {done ? (
        <p className="ds-state ds-state--success" role="status">
          {t('forgot_password_success')}
        </p>
      ) : (
        <form className="auth-form-body" onSubmit={handleSubmit}>
          <div className="ds-field">
            <label className="ds-field__label" htmlFor="forgot-password-email">
              {t('email_label')}
            </label>
            <input
              id="forgot-password-email"
              className="ds-input"
              type="email"
              autoComplete="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              disabled={busy}
            />
          </div>
          <button
            type="submit"
            className="ds-button ds-button--primary ds-button--block"
            disabled={busy || !canReset}
          >
            {busy ? t('forgot_password_sending') : t('forgot_password_submit')}
          </button>
        </form>
      )}
      {!canReset && <p className="muted">{t('forgot_password_unavailable')}</p>}
      {error && (
        <p className="auth-error" role="alert">
          {error}
        </p>
      )}
      <p className="auth-switch">
        <button
          type="button"
          className="ds-button ds-button--quiet auth-switch-action"
          onClick={() => navigate('/app/sign-in')}
        >
          {t('forgot_password_back')}
        </button>
      </p>
    </AuthLayout>
  )
}
