import { useState } from 'react'

import { api } from '../api'
import { flowErrorMessage } from '../auth/firebaseFlow'
import { useI18n } from '../i18n'
import type { User } from '../types'

const e164 = /^\+[1-9][0-9]{6,14}$/

interface TestPhonePanelProps {
  phone: string
  disabled?: boolean
  onVerified: (user: User) => void
}

// Isolated test-only panel. It is shown only after the real provider send reports a
// billing/phone limitation and only when the server exposes the non-production flag.
export function TestPhonePanel({ phone, disabled, onVerified }: TestPhonePanelProps) {
  const { t } = useI18n()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  async function handleVerify() {
    setError(null)
    if (!e164.test(phone.trim())) {
      setError(t('auth_invalid_phone'))
      return
    }
    setBusy(true)
    try {
      onVerified(await api.testPhoneVerification(phone.trim()))
    } catch (err) {
      setError(flowErrorMessage(err, t))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="ds-notice ds-notice--warning test-phone-panel" role="note">
      <p className="test-phone-panel__title">{t('phone_test_mode_title')}</p>
      <p>{t('phone_test_mode_body')}</p>
      <button
        type="button"
        className="ds-button ds-button--secondary"
        disabled={disabled || busy}
        onClick={() => void handleVerify()}
      >
        {busy ? t('phone_test_mode_working') : t('phone_test_mode_action')}
      </button>
      {error && (
        <p className="auth-error" role="alert">
          {error}
        </p>
      )}
    </div>
  )
}
