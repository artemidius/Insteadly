import { useCallback, useEffect, useState } from 'react'

import { api, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type { CallRequest } from '../types'
import { outcomeLabel, requestStatusLabel } from './labels'

export function RequestsPage() {
  const { t, formatDateTime } = useI18n()
  const { navigate } = useRouter()
  const { user } = useAuth()
  const [requests, setRequests] = useState<CallRequest[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      setRequests(await api.listCallRequests())
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (user?.phone_verified) void load()
    else setLoading(false)
  }, [load, user?.phone_verified])

  return (
    <div className="page">
      <header className="topbar">
        <div>
          <h1 data-route-heading>{t('requests_title')}</h1>
          <p className="muted">{t('requests_body')}</p>
        </div>
        <div className="account">
          <button type="button" className="link" onClick={() => navigate('/app/call-cards')}>
            {t('nav_call_cards')}
          </button>
          <button type="button" className="link" onClick={() => navigate('/app/')}>
            {t('back_to_app')}
          </button>
        </div>
      </header>
      {!user?.phone_verified ? (
        <main className="page-body">
          <h2>{t('phone_gate_title')}</h2>
          <p>{t('phone_gate_body')}</p>
          <button type="button" onClick={() => navigate('/app/account')}>
            {t('phone_gate_link')}
          </button>
        </main>
      ) : (
        <main className="page-body">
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
          {!loading && !error && requests.length === 0 && <p>{t('requests_empty')}</p>}
          {requests.length > 0 && (
            <ul className="result-list">
              {requests.map((request) => (
                <li key={request.id} className="result-card">
                  <h2>{request.target.mode === 'specific_practice' ? t('cards_target_specific') : t('cards_target_any')}</h2>
                  <dl>
                    <dt>{t('request_status')}</dt>
                    <dd>{requestStatusLabel(t, request.status)}</dd>
                    {request.cancel_requested_at && request.status === 'calling' && (
                      <>
                        <dt>{t('request_cancel_requested')}</dt>
                        <dd>{t('request_cancelling')}</dd>
                      </>
                    )}
                    {request.outcome && (
                      <>
                        <dt>{t('request_outcome_title')}</dt>
                        <dd>{outcomeLabel(t, request.outcome)}</dd>
                      </>
                    )}
                    <dt>{t('request_confirmed_at')}</dt>
                    <dd>{formatDateTime(request.confirmed_at)}</dd>
                    {request.next_attempt_at && ['scheduled', 'needs_credits'].includes(request.status) && (
                      <>
                        <dt>{t('request_next_attempt')}</dt>
                        <dd>{formatDateTime(request.next_attempt_at)}</dd>
                      </>
                    )}
                    {request.appointment && (
                      <>
                        <dt>{t('request_appointment_title')}</dt>
                        <dd>{formatDateTime(request.appointment.starts_at)}</dd>
                      </>
                    )}
                    <dt>{t('request_market')}</dt>
                    <dd>{request.market_id}</dd>
                  </dl>
                  {request.status === 'needs_credits' && (
                    <p role="note" className="notice-warning">
                      <button type="button" className="link" onClick={() => navigate('/app/credits')}>
                        {t('request_credits_link')}
                      </button>
                    </p>
                  )}
                  <button type="button" onClick={() => navigate(`/app/requests/${encodeURIComponent(request.id)}`)}>
                    {t('request_title')}
                  </button>
                </li>
              ))}
            </ul>
          )}
        </main>
      )}
    </div>
  )
}
