import { useCallback, useEffect, useState } from 'react'

import { api, ApiError, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type { CallRequest, CallRequestOutcome } from '../types'
import { TranscriptPanel } from './TranscriptPanel'
import {
  abortSourceLabel,
  attemptStatusLabel,
  outcomeLabel,
  requestStatusLabel,
  safeFailReason,
} from './labels'

function requestIDFromPath(): string {
  const match = window.location.pathname.match(/^\/app\/requests\/([^/]+)$/)
  return match ? decodeURIComponent(match[1]) : ''
}

type StreamState = 'connecting' | 'live' | 'error'

function appointmentTime(locale: string, value: string, timeZone: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  try {
    return new Intl.DateTimeFormat(locale, {
      dateStyle: 'medium',
      timeStyle: 'short',
      timeZone: timeZone || undefined,
    }).format(date)
  } catch {
    return date.toLocaleString()
  }
}

export function RequestDetailPage() {
  const { t, locale, formatDateTime } = useI18n()
  const { navigate } = useRouter()
  const { user } = useAuth()
  const [request, setRequest] = useState<CallRequest | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [streamState, setStreamState] = useState<StreamState>('connecting')
  const [confirmingCancel, setConfirmingCancel] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const [cancelError, setCancelError] = useState<string | null>(null)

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

  useEffect(() => {
    if (!request?.id || !user?.phone_verified || typeof EventSource === 'undefined') return
    const source = new EventSource(api.callRequestEventsURL(request.id))
    const handleRequest = (event: Event) => {
      try {
        const next = JSON.parse((event as MessageEvent<string>).data) as CallRequest
        if (!next || !next.id) return
        setRequest(next)
        setStreamState('live')
      } catch {
        // A malformed frame is ignored; reconnect re-snapshots.
      }
    }
    const handleOpen = () => setStreamState('live')
    const handleError = () => setStreamState('error')
    source.addEventListener('request', handleRequest)
    source.addEventListener('open', handleOpen)
    source.addEventListener('error', handleError)
    return () => source.close()
  }, [request?.id, user?.phone_verified])

  async function submitCancel() {
    if (!request) return
    setCancelling(true)
    setCancelError(null)
    try {
      setRequest(await api.cancelCallRequest(request.id))
      setConfirmingCancel(false)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'already_completed') {
        setConfirmingCancel(false)
        setCancelError(t('request_cancel_completed_error'))
        try {
          setRequest(await api.getCallRequest(request.id))
        } catch {
          // Keep the last authoritative projection; the SSE reconnect will refresh it.
        }
      } else {
        setCancelError(t('request_cancel_error'))
      }
    } finally {
      setCancelling(false)
    }
  }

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

  const cancellableStatus =
    request !== null &&
    ['confirmed', 'needs_credits', 'scheduled', 'calling'].includes(request.status) &&
    !request.cancel_requested_at

  function outcomeDetails(outcome: CallRequestOutcome) {
    return (
      <section aria-labelledby="request-outcome-heading">
        <h2 id="request-outcome-heading">{t('request_outcome_title')}</h2>
        <p>{outcomeLabel(t, outcome)}</p>
        {outcome.kind === 'failed' && (
          <dl>
            <dt>{t('request_fail_reason')}</dt>
            <dd>{safeFailReason(outcome.fail_reason)}</dd>
          </dl>
        )}
        {outcome.kind === 'aborted' && (
          <dl>
            <dt>{t('request_abort_source')}</dt>
            <dd>{abortSourceLabel(t, outcome.abort_source)}</dd>
          </dl>
        )}
        {outcome.kind === 'callback_needed' && (
          <div role="note" className="notice">
            <h3>{t('request_callback_title')}</h3>
            <p>{t('request_callback_body')}</p>
            <dl>
              <dt>{t('request_callback_at')}</dt>
              <dd>{outcome.callback_at ? formatDateTime(outcome.callback_at) : '—'}</dd>
            </dl>
          </div>
        )}
      </section>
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
          <>
            <p className="stream" role="status" aria-live="polite">
              {streamState === 'error'
                ? t('request_stream_error')
                : streamState === 'live'
                  ? t('request_stream_live')
                  : t('request_stream_connecting')}
            </p>
            <section>
              <dl>
                <dt>{t('request_status')}</dt>
                <dd>{requestStatusLabel(t, request.status)}</dd>
                {request.status === 'calling' && request.cancel_requested_at && (
                  <>
                    <dt>{t('request_cancel_requested')}</dt>
                    <dd>{t('request_cancelling')}</dd>
                  </>
                )}
                {request.status === 'completed' && request.completed_at && (
                  <>
                    <dt>{t('request_outcome_title')}</dt>
                    <dd>{formatDateTime(request.completed_at)}</dd>
                  </>
                )}
                {request.status === 'cancelled' && (
                  <>
                    <dt>{t('request_cancelled_at')}</dt>
                    <dd>{request.cancelled_at ? formatDateTime(request.cancelled_at) : '—'}</dd>
                    <dt>{t('request_cancelled_by')}</dt>
                    <dd>{request.cancelled_by || '—'}</dd>
                  </>
                )}
                {request.next_attempt_at && request.status === 'scheduled' && (
                  <>
                    <dt>{t('request_next_attempt')}</dt>
                    <dd>{formatDateTime(request.next_attempt_at)}</dd>
                  </>
                )}
                {request.blocked_reason && (
                  <>
                    <dt>{t('request_blocked_reason')}</dt>
                    <dd>{safeFailReason(request.blocked_reason)}</dd>
                  </>
                )}
                <dt>{t('request_attempt_count')}</dt>
                <dd>{request.attempt_count ?? 0}</dd>
                <dt>{t('request_confirmed_at')}</dt>
                <dd>{formatDateTime(request.confirmed_at)}</dd>
                <dt>{t('request_market')}</dt>
                <dd>{request.market_id}</dd>
                <dt>{t('request_call_language')}</dt>
                <dd>{request.call_language}</dd>
                <dt>{t('request_max_spend')}</dt>
                <dd>{request.target.max_credit_spend}</dd>
                <dt>{t('request_exclusions')}</dt>
                <dd>{(request.excluded_practice_ids ?? []).join(', ') || '—'}</dd>
              </dl>
              {request.status === 'needs_credits' && (
                <p role="note" className="notice-warning">
                  <button type="button" onClick={() => navigate('/app/credits')}>
                    {t('request_credits_action')}
                  </button>
                </p>
              )}
              <p role="note" className="notice">
                {t('request_policy')}
              </p>
            </section>

            {request.outcome && outcomeDetails(request.outcome)}

            {request.appointment && (
              <section aria-labelledby="request-appointment-heading">
                <h2 id="request-appointment-heading">{t('request_appointment_title')}</h2>
                <dl>
                  <dt>{t('request_appointment_practice')}</dt>
                  <dd>{request.appointment.practice_name || request.appointment.practice_id}</dd>
                  <dt>{t('request_appointment_doctor')}</dt>
                  <dd>{request.appointment.doctor_name || '—'}</dd>
                  <dt>{t('request_appointment_start')}</dt>
                  <dd>{appointmentTime(locale, request.appointment.starts_at, request.appointment.timezone)}</dd>
                  <dt>{t('request_appointment_end')}</dt>
                  <dd>{appointmentTime(locale, request.appointment.ends_at, request.appointment.timezone)}</dd>
                  <dt>{t('request_appointment_timezone')}</dt>
                  <dd>{request.appointment.timezone}</dd>
                  <dt>{t('request_appointment_confirmation')}</dt>
                  <dd>{request.appointment.confirmation_reference || t('request_appointment_no_reference')}</dd>
                  <dt>{t('request_appointment_source_call')}</dt>
                  <dd>{request.appointment.source_call_id || '—'}</dd>
                  <dt>{t('request_appointment_source_request')}</dt>
                  <dd>{request.id}</dd>
                  <dt>{t('request_appointment_status')}</dt>
                  <dd>{request.appointment.status}</dd>
                </dl>
              </section>
            )}

            {['scheduled', 'calling', 'completed'].includes(request.status) && (
              <TranscriptPanel requestId={request.id} />
            )}

            <section aria-labelledby="request-calls-heading">
              <h2 id="request-calls-heading">{t('request_calls_title')}</h2>
              {!request.calls || request.calls.length === 0 ? (
                <p>{t('request_calls_empty')}</p>
              ) : (
                <ul className="result-list">
                  {request.calls.map((call) => (
                    <li key={call.id} className="result-card">
                      <h3>
                        {t('request_attempt')} {call.number}
                      </h3>
                      <dl>
                        <dt>{t('request_status')}</dt>
                        <dd>{attemptStatusLabel(t, call.status)}</dd>
                        <dt>{t('request_connected')}</dt>
                        <dd>{call.connected ? t('request_connected') : t('request_not_connected')}</dd>
                        {call.started_at && (
                          <>
                            <dt>{t('request_appointment_start')}</dt>
                            <dd>{formatDateTime(call.started_at)}</dd>
                          </>
                        )}
                        {call.finished_at && (
                          <>
                            <dt>{t('request_appointment_end')}</dt>
                            <dd>{formatDateTime(call.finished_at)}</dd>
                          </>
                        )}
                        {call.outcome && (
                          <>
                            <dt>{t('request_outcome_title')}</dt>
                            <dd>{outcomeLabel(t, call.outcome)}</dd>
                          </>
                        )}
                      </dl>
                      <p>
                        {call.dial_practice.name} · {call.dial_practice.address.city}
                      </p>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            <section aria-labelledby="request-cancel-heading">
              <h2 id="request-cancel-heading">{t('request_cancel_heading')}</h2>
              {request.status === 'calling' && request.cancel_requested_at && (
                <p role="note" className="notice">
                  {t('request_cancel_requested_note')}
                </p>
              )}
              {cancellableStatus && (
                <button type="button" onClick={() => setConfirmingCancel(true)}>
                  {t('request_cancel_button')}
                </button>
              )}
              {confirmingCancel && (
                <div className="confirm-panel" role="dialog" aria-labelledby="cancel-dialog-heading">
                  <h2 id="cancel-dialog-heading">{t('request_cancel_title')}</h2>
                  <p>{t('request_cancel_free')}</p>
                  <p>{t('request_cancel_connected')}</p>
                  <p>{t('request_cancel_completed')}</p>
                  <button type="button" onClick={() => void submitCancel()} disabled={cancelling}>
                    {cancelling ? t('request_cancelling') : t('request_cancel_confirm')}
                  </button>
                  <button type="button" onClick={() => setConfirmingCancel(false)} disabled={cancelling}>
                    {t('request_cancel_keep')}
                  </button>
                </div>
              )}
              {cancelError && (
                <p role="alert" className="error">
                  {cancelError}
                </p>
              )}
            </section>

            <section>
              <h2>{t('request_candidates')}</h2>
              <p role="note">{t('request_candidates_availability')}</p>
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
                        <dt>{t('request_candidate_status')}</dt>
                        <dd>{candidate.status}</dd>
                        <dt>{t('request_candidate_position')}</dt>
                        <dd>{candidate.position ?? '—'}</dd>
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
          </>
        )}
      </main>
    </div>
  )
}
