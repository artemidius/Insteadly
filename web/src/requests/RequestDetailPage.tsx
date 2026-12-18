import { useCallback, useEffect, useState } from 'react'

import { api, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type { CallRequest } from '../types'

function requestIDFromPath(): string {
  const match = window.location.pathname.match(/^\/app\/requests\/([^/]+)$/)
  return match ? decodeURIComponent(match[1]) : ''
}

export function RequestDetailPage() {
  const { t, formatDateTime } = useI18n()
  const { navigate } = useRouter()
  const { user } = useAuth()
  const [request, setRequest] = useState<CallRequest | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      setRequest(await api.getCallRequest(requestIDFromPath()))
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

  if (!user?.phone_verified) {
    return (
      <main className="page-body">
        <h1 data-route-heading>{t('phone_gate_title')}</h1>
        <p>{t('phone_gate_body')}</p>
        <button type="button" onClick={() => navigate('/app/account')}>
          {t('phone_gate_link')}
        </button>
      </main>
    )
  }

  return (
    <div className="page">
      <header className="topbar">
        <div>
          <h1 data-route-heading>{t('request_title')}</h1>
          <p className="muted">{t('requests_body')}</p>
        </div>
        <button type="button" className="link" onClick={() => navigate('/app/requests')}>
          {t('request_back')}
        </button>
      </header>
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
        {request && (
          <section>
            <dl>
              <dt>{t('request_status')}</dt>
              <dd>{request.status}</dd>
              <dt>{t('request_confirmed_at')}</dt>
              <dd>{formatDateTime(request.confirmed_at)}</dd>
              <dt>{t('request_market')}</dt>
              <dd>{request.market_id}</dd>
              <dt>{t('request_target')}</dt>
              <dd>{request.target.mode === 'specific_practice' ? t('cards_target_specific') : t('cards_target_any')}</dd>
              <dt>{t('request_call_language')}</dt>
              <dd>{request.call_language}</dd>
              <dt>{t('request_max_spend')}</dt>
              <dd>{request.target.max_credit_spend}</dd>
              <dt>{t('request_exclusions')}</dt>
              <dd>{(request.excluded_practice_ids ?? []).join(', ') || '—'}</dd>
            </dl>
            <p role="note" className="notice">
              {t('request_policy')}
            </p>
            <h2>{t('request_candidates')}</h2>
            {!request.candidates || request.candidates.length === 0 ? (
              <p>{t('request_no_candidates')}</p>
            ) : (
              <ul className="result-list">
                {request.candidates.map((candidate) => (
                  <li key={candidate.id} className="result-card">
                    <h3>{candidate.practice_snapshot.name}</h3>
                    {candidate.practice_snapshot.synthetic && (
                      <p className="notice-warning">{t('search_synthetic_banner')}</p>
                    )}
                    <p>
                      {candidate.practice_snapshot.address.line1},{' '}
                      {candidate.practice_snapshot.address.postal_code} {candidate.practice_snapshot.address.city}
                    </p>
                    <dl>
                      <dt>{t('search_phone')}</dt>
                      <dd>{candidate.practice_snapshot.phone_e164}</dd>
                      <dt>{t('search_languages')}</dt>
                      <dd>
                        {(candidate.practice_snapshot.supported_call_languages ?? []).join(', ') ||
                          candidate.practice_snapshot.languages.join(', ')}
                      </dd>
                    </dl>
                  </li>
                ))}
              </ul>
            )}
          </section>
        )}
      </main>
    </div>
  )
}
