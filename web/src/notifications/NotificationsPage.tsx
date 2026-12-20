import { useCallback, useEffect, useState } from 'react'

import { api, errorMessage } from '../api'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { PageHeader } from '../shell/AppShell'
import type { NotificationItem, NotificationPreferences, NotificationPreferenceUpdate } from '../types'

function kindLabel(t: (key: string) => string, kind: NotificationItem['kind']): string {
  switch (kind) {
    case 'call_outcome':
      return t('notifications_kind_call_outcome')
    case 'credit_expiring':
      return t('notifications_kind_credit_expiring')
    case 'withdrawal_received':
      return t('notifications_kind_withdrawal_received')
    case 'withdrawal_status':
      return t('notifications_kind_withdrawal_status')
    default:
      return t('notifications_kind_credit_expired')
  }
}

function outcomeLabel(t: (key: string) => string, outcome?: NotificationItem['outcome']): string {
  switch (outcome) {
    case 'booked':
      return t('notifications_outcome_booked')
    case 'callback_needed':
      return t('notifications_outcome_callback')
    case 'failed':
      return t('notifications_outcome_failed')
    case 'aborted':
      return t('notifications_outcome_aborted')
    default:
      return ''
  }
}

export function NotificationsPage() {
  const { t, formatDateTime } = useI18n()
  const { navigate } = useRouter()
  const [items, setItems] = useState<NotificationItem[]>([])
  const [prefs, setPrefs] = useState<NotificationPreferences | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)
  const [readError, setReadError] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const [page, preferences] = await Promise.all([api.notifications(), api.notificationPreferences()])
      setItems(page.notifications)
      setPrefs(preferences)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const toggle = (key: keyof Omit<NotificationPreferenceUpdate, 'locale'>) => {
    if (!prefs) return
    setPrefs({ ...prefs, [key]: !prefs[key] })
    setSaved(false)
  }

  const save = async () => {
    if (!prefs) return
    setSaving(true)
    setSaveError(null)
    setSaved(false)
    try {
      const updated = await api.updateNotificationPreferences({
        locale: prefs.locale,
        call_outcomes_email: prefs.call_outcomes_email,
        call_outcomes_in_app: prefs.call_outcomes_in_app,
        credit_expiry_email: prefs.credit_expiry_email,
        credit_expiry_in_app: prefs.credit_expiry_in_app,
      })
      setPrefs(updated)
      setSaved(true)
    } catch (err) {
      setSaveError(errorMessage(err))
    } finally {
      setSaving(false)
    }
  }

  const markRead = async (id: string) => {
    setReadError(null)
    try {
      await api.markNotificationRead(id)
      setItems((current) =>
        current.map((item) => (item.id === id ? { ...item, read_at: new Date().toISOString() } : item)),
      )
    } catch (err) {
      setReadError(errorMessage(err))
    }
  }

  const open = (item: NotificationItem) => {
    if (item.kind === 'call_outcome') {
      navigate(`/app/requests/${encodeURIComponent(item.subject_id)}`)
    } else {
      navigate('/app/credits')
    }
  }

  const locales = prefs?.reviewed_locales?.length ? prefs.reviewed_locales : prefs ? [prefs.locale] : []
  const required = (kinds: string[]) =>
    Boolean(
      prefs?.categories?.some(
        (category) => kinds.includes(category.kind) && category.classification === 'required_confirmation',
      ),
    )
  const callOutcomesRequired = required(['call_outcome'])
  const creditExpiryRequired = required(['credit_expiring', 'credit_expired'])

  return (
    <div className="app-page">
      <PageHeader title={t('notifications_title')} description={t('notifications_body')} />
      <div className="page-body">
        {loading && <p>{t('loading')}</p>}
        {error && (
          <div>
            <p role="alert" className="error">
              {error}
            </p>
            <button type="button" onClick={() => void load()}>
              {t('try_again')}
            </button>
          </div>
        )}
        {readError && (
          <p role="alert" className="error">
            {readError}
          </p>
        )}
        {!loading && !error && items.length === 0 && <p>{t('notifications_empty')}</p>}
        {items.length > 0 && (
          <ul className="result-list">
            {items.map((item) => (
              <li key={item.id} className="result-card">
                <h2>{kindLabel(t, item.kind)}</h2>
                {item.outcome && <p>{outcomeLabel(t, item.outcome)}</p>}
                <p>
                  <time dateTime={item.created_at}>{formatDateTime(item.created_at)}</time>
                </p>
                {item.credit_expires_at && (
                  <p>
                    {t('notifications_kind_credit_expiring')}: {formatDateTime(item.credit_expires_at)}
                  </p>
                )}
                <p>{item.read_at ? t('notifications_read') : t('notifications_unread')}</p>
                <div>
                  {!item.read_at && (
                    <button type="button" onClick={() => void markRead(item.id)}>
                      {t('notifications_mark_read')}
                    </button>
                  )}
                  <button type="button" onClick={() => open(item)}>
                    {t('notifications_open')}
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}

        {prefs && (
          <section aria-labelledby="notification-preferences">
            <h2 id="notification-preferences">{t('notifications_preferences_title')}</h2>
            {!prefs.email_available && <p className="muted">{t('notifications_email_unavailable')}</p>}
            <fieldset>
              <legend>{t('notifications_call_outcomes')}</legend>
              {callOutcomesRequired && <p className="muted">{t('notifications_required_note')}</p>}
              <label>
                <input
                  type="checkbox"
                  checked={prefs.call_outcomes_email}
                  disabled={callOutcomesRequired}
                  onChange={() => toggle('call_outcomes_email')}
                />
                {t('notifications_email')}
              </label>
              <label>
                <input
                  type="checkbox"
                  checked={prefs.call_outcomes_in_app}
                  disabled={callOutcomesRequired}
                  onChange={() => toggle('call_outcomes_in_app')}
                />
                {t('notifications_in_app')}
              </label>
            </fieldset>
            <fieldset>
              <legend>{t('notifications_credit_expiry')}</legend>
              {creditExpiryRequired && <p className="muted">{t('notifications_required_note')}</p>}
              <label>
                <input
                  type="checkbox"
                  checked={prefs.credit_expiry_email}
                  disabled={creditExpiryRequired}
                  onChange={() => toggle('credit_expiry_email')}
                />
                {t('notifications_email')}
              </label>
              <label>
                <input
                  type="checkbox"
                  checked={prefs.credit_expiry_in_app}
                  disabled={creditExpiryRequired}
                  onChange={() => toggle('credit_expiry_in_app')}
                />
                {t('notifications_in_app')}
              </label>
            </fieldset>
            <label htmlFor="notification-locale">{t('notifications_locale')}</label>
            <select
              id="notification-locale"
              value={prefs.locale}
              onChange={(event) => {
                setPrefs({ ...prefs, locale: event.target.value })
                setSaved(false)
              }}
            >
              {locales.map((locale) => (
                <option key={locale} value={locale}>
                  {locale}
                </option>
              ))}
            </select>
            <button type="button" onClick={() => void save()} disabled={saving}>
              {saving ? t('notifications_saving') : t('notifications_save')}
            </button>
            {saved && <p role="status">{t('notifications_saved')}</p>}
            {saveError && (
              <p role="alert" className="error">
                {saveError}
              </p>
            )}
          </section>
        )}
      </div>
    </div>
  )
}
