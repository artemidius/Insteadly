import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'

import { api, ApiError, errorMessage } from '../api'
import { useI18n } from '../i18n'
import { PageHeader } from '../shell/AppShell'
import type { SupportNotice, SupportRequestCategory, SupportRequestRecord } from '../types'

function newIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `support-${Date.now()}-${Math.random().toString(36).slice(2)}`
}

const categories: SupportRequestCategory[] = [
  'account',
  'call',
  'credits',
  'technical',
  'privacy',
  'other',
]

export function SupportRequestsPage() {
  const { t, formatDateTime } = useI18n()
  const [requests, setRequests] = useState<SupportRequestRecord[] | null>(null)
  const [notice, setNotice] = useState<SupportNotice | null>(null)
  const [loading, setLoading] = useState(true)
  const [unavailable, setUnavailable] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [category, setCategory] = useState<SupportRequestCategory>('account')
  const [message, setMessage] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [received, setReceived] = useState<SupportRequestRecord | null>(null)
  const idempotencyKey = useRef(newIdempotencyKey())

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const result = await api.supportRequests()
      setRequests(result.requests)
      setNotice(result.notice ?? null)
      setUnavailable(false)
    } catch (err) {
      if (err instanceof ApiError && (err.status === 404 || err.code === 'not_found')) {
        setUnavailable(true)
      } else {
        setError(errorMessage(err))
      }
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setSubmitting(true)
    setSubmitError(null)
    setReceived(null)
    try {
      const created = await api.submitSupportRequest({
        category,
        message,
        idempotency_key: idempotencyKey.current,
      })
      idempotencyKey.current = newIdempotencyKey()
      setReceived(created)
      setMessage('')
      await load()
    } catch (err) {
      setSubmitError(errorMessage(err))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="app-page">
      <PageHeader title={t('support_requests_title')} description={t('support_requests_body')} />
      {unavailable && <p>{t('support_unavailable')}</p>}
      {!unavailable && (
        <div className="app-page__grid">
          <section className="ds-card" aria-labelledby="support-request-form-heading">
            <h2 id="support-request-form-heading" className="ds-card__title">
              {t('support_request_form_title')}
            </h2>
            <form onSubmit={(event) => void submit(event)}>
              <div className="ds-field">
                <label className="ds-field__label" htmlFor="support-request-category">
                  {t('support_request_category_label')}
                </label>
                <select
                  id="support-request-category"
                  className="ds-select"
                  value={category}
                  onChange={(event) => setCategory(event.target.value as SupportRequestCategory)}
                >
                  {categories.map((code) => (
                    <option key={code} value={code}>
                      {t(`support_request_category_${code}`)}
                    </option>
                  ))}
                </select>
              </div>
              <div className="ds-field">
                <label className="ds-field__label" htmlFor="support-request-message">
                  {t('support_request_message_label')}
                </label>
                <textarea
                  id="support-request-message"
                  value={message}
                  maxLength={2000}
                  aria-describedby={notice ? 'support-request-message-notice' : undefined}
                  onChange={(event) => setMessage(event.target.value)}
                />
              </div>
              {notice && (
                <p
                  id="support-request-message-notice"
                  className="muted"
                  role="note"
                  data-notice-status={notice.status}
                  data-notice-version={notice.version}
                >
                  {notice.text}
                </p>
              )}
              {submitError && (
                <p role="alert" className="error">
                  {submitError}
                </p>
              )}
              {received && (
                <p role="status" className="muted">
                  {t('support_request_received')} {received.receipt_reference}
                </p>
              )}
              <button type="submit" className="ds-button ds-button--primary" disabled={submitting}>
                {submitting ? t('support_request_sending') : t('support_request_submit')}
              </button>
            </form>
          </section>

          <section className="ds-card" aria-labelledby="support-request-list-heading">
            <h2 id="support-request-list-heading" className="ds-card__title">
              {t('support_request_list_title')}
            </h2>
            {loading && <p>{t('support_loading')}</p>}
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
            {requests && requests.length === 0 && <p>{t('support_request_empty')}</p>}
            {requests && requests.length > 0 && (
              <ul className="result-list">
                {requests.map((request) => (
                  <li key={request.id} className="result-card">
                    <dl>
                      <dt>{t('support_request_receipt')}</dt>
                      <dd>{request.receipt_reference}</dd>
                      <dt>{t('support_request_category')}</dt>
                      <dd>{request.category}</dd>
                      <dt>{t('support_request_status')}</dt>
                      <dd>{request.status}</dd>
                      <dt>{t('support_request_created')}</dt>
                      <dd>
                        <time dateTime={request.created_at}>{formatDateTime(request.created_at)}</time>
                      </dd>
                    </dl>
                    <p>{request.message || t('support_request_message_missing')}</p>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      )}
    </div>
  )
}
