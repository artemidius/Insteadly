import { useState, type FormEvent } from 'react'
import type { User as FirebaseUser } from 'firebase/auth'

import { useI18n } from '../i18n'
import { flowErrorMessage } from './firebaseFlow'
import { signInEmailPassword, signInProvider } from './firebase'

interface ReauthPanelProps {
  email: string
  methods: string[]
  idPrefix: string
  onAuthenticated: (user: FirebaseUser) => void | Promise<void>
}

export function ReauthPanel({ email, methods, idPrefix, onAuthenticated }: ReauthPanelProps) {
  const { t } = useI18n()
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function run(action: () => Promise<FirebaseUser>) {
    setBusy(true)
    setError(null)
    try {
      const firebaseUser = await action()
      await onAuthenticated(firebaseUser)
    } catch (err) {
      setError(flowErrorMessage(err, t))
    } finally {
      setBusy(false)
    }
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!password) {
      setError(t('auth_invalid_credentials'))
      return
    }
    await run(() => signInEmailPassword(email, password))
  }

  return (
    <div className="reauth">
      <h3>{t('account_reauth_title')}</h3>
      <p className="muted">{t('account_reauth_body')}</p>
      <p className="muted">{t('account_reauth_email', { email })}</p>
      {methods.includes('password') && (
        <form onSubmit={handleSubmit} aria-label={t('account_reauth_title')}>
          <label htmlFor={`${idPrefix}-password`}>{t('password_label')}</label>
          <input
            id={`${idPrefix}-password`}
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            disabled={busy}
          />
          <button type="submit" disabled={busy || !password}>
            {busy ? t('signing_in') : t('account_reauth_button')}
          </button>
        </form>
      )}
      <div className="provider-actions">
        {methods.includes('google') && (
          <button
            type="button"
            className="secondary"
            disabled={busy}
            onClick={() => run(() => signInProvider('google'))}
          >
            {t('account_reauth_provider')}
          </button>
        )}
        {methods.includes('apple') && (
          <button
            type="button"
            className="secondary"
            disabled={busy}
            onClick={() => run(() => signInProvider('apple'))}
          >
            {t('account_reauth_apple')}
          </button>
        )}
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
    </div>
  )
}
