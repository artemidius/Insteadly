import { useCallback, useEffect, useRef, useState } from 'react'

import { ApiError, api, errorMessage } from '../api'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type {
  SupportAuditEvent,
  SupportCallRequest,
  SupportGrant,
  SupportLot,
  SupportMe,
  SupportPurchase,
  SupportRequestMessage,
  SupportRequestMetadata,
  SupportRequestStatus,
  SupportSegment,
} from '../types'

type SupportView =
  | { kind: 'call_request'; data: SupportCallRequest }
  | { kind: 'purchase'; data: SupportPurchase }
  | { kind: 'credit_lot'; data: { lot: SupportLot; ledger: SupportPurchase['ledger'] } }

export function SupportPage() {
  const { t, formatDateTime } = useI18n()
  const { navigate } = useRouter()
  const [me, setMe] = useState<SupportMe | null>(null)
  const [loading, setLoading] = useState(true)
  const [unavailable, setUnavailable] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [selected, setSelected] = useState<SupportGrant | null>(null)
  const [view, setView] = useState<SupportView | null>(null)
  const [segments, setSegments] = useState<SupportSegment[] | null>(null)
  const [audit, setAudit] = useState<SupportAuditEvent[] | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [queue, setQueue] = useState<SupportRequestMetadata[] | null>(null)
  const [queueCursor, setQueueCursor] = useState('')
  const [selectedRequest, setSelectedRequest] = useState<SupportRequestMetadata | null>(null)
  const [requestMessage, setRequestMessage] = useState<
    { requestId: string; data: SupportRequestMessage } | null
  >(null)
  const selectionRef = useRef(0)

  const hasActiveMessageGrant = (requestId: string) =>
    me?.grants.some(
      (grant) =>
        grant.subject_type === 'support_request' &&
        grant.subject_id === requestId &&
        grant.scope === 'message' &&
        !grant.revoked_at &&
        Date.parse(grant.expires_at) > Date.now(),
    ) ?? false

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    setUnavailable(false)
    try {
      setMe(await api.supportMe())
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

  const openGrant = async (grant: SupportGrant) => {
    const token = ++selectionRef.current
    setSelected(grant)
    setView(null)
    setSegments(null)
    setSelectedRequest(null)
    setRequestMessage(null)
    setActionError(null)
    try {
      if (grant.subject_type === 'call_request') {
        const data = await api.supportCallRequest(grant.subject_id)
        if (selectionRef.current === token) setView({ kind: 'call_request', data })
      } else if (grant.subject_type === 'purchase') {
        const data = await api.supportPurchase(grant.subject_id)
        if (selectionRef.current === token) setView({ kind: 'purchase', data })
      } else if (grant.subject_type === 'support_request') {
        const meta = await api.supportQueueRequest(grant.subject_id)
        if (selectionRef.current !== token) return
        setSelectedRequest(meta)
        const data = await api.supportQueueMessage(grant.subject_id)
        if (selectionRef.current !== token) return
        setRequestMessage({ requestId: meta.id, data })
      } else {
        const data = await api.supportCreditLot(grant.subject_id)
        if (selectionRef.current === token) setView({ kind: 'credit_lot', data })
      }
    } catch (err) {
      if (selectionRef.current === token) setActionError(errorMessage(err))
    }
  }

  const openTranscript = async () => {
    if (!selected || selected.subject_type !== 'call_request') return
    setActionError(null)
    try {
      setSegments(await api.supportCallRequestTranscript(selected.subject_id))
    } catch (err) {
      setActionError(errorMessage(err))
    }
  }

  const loadAudit = async () => {
    setActionError(null)
    try {
      const page = await api.supportAudit()
      setAudit(page.events)
    } catch (err) {
      setActionError(errorMessage(err))
    }
  }

  const loadQueue = async (cursor = '') => {
    setActionError(null)
    try {
      const page = await api.supportQueue(cursor)
      setQueue((current) => (cursor && current ? [...current, ...page.requests] : page.requests))
      setQueueCursor(page.next_cursor ?? '')
    } catch (err) {
      setActionError(errorMessage(err))
    }
  }

  const openQueueRequest = async (request: SupportRequestMetadata) => {
    const token = ++selectionRef.current
    setSelectedRequest(request)
    setRequestMessage(null)
    setSelected(null)
    setView(null)
    setSegments(null)
    setActionError(null)
    try {
      const meta = await api.supportQueueRequest(request.id)
      if (selectionRef.current === token) setSelectedRequest(meta)
    } catch (err) {
      if (selectionRef.current === token) setActionError(errorMessage(err))
    }
  }

  const openRequestMessage = async () => {
    if (!selectedRequest) return
    const targetID = selectedRequest.id
    const token = ++selectionRef.current
    setActionError(null)
    setRequestMessage(null)
    try {
      const data = await api.supportQueueMessage(targetID)
      if (selectionRef.current !== token) return
      setRequestMessage({ requestId: targetID, data })
    } catch (err) {
      if (selectionRef.current === token) setActionError(errorMessage(err))
    }
  }

  const updateRequestStatus = async (status: SupportRequestStatus, reasonCode: string) => {
    if (!selectedRequest) return
    const targetID = selectedRequest.id
    const token = selectionRef.current
    setActionError(null)
    try {
      const updated = await api.supportQueueStatus(targetID, { status, reason_code: reasonCode })
      if (selectionRef.current === token) setSelectedRequest(updated)
      setQueue((current) =>
        current ? current.map((item) => (item.id === updated.id ? updated : item)) : current,
      )
    } catch (err) {
      if (selectionRef.current === token) setActionError(errorMessage(err))
    }
  }

  return (
    <div className="page">
      <header className="topbar">
        <div>
          <h1 data-route-heading>{t('support_title')}</h1>
          <p className="muted">{t('support_body')}</p>
        </div>
        <div className="account">
          <button type="button" className="link" onClick={() => navigate('/app/')}>
            {t('back_to_app')}
          </button>
        </div>
      </header>
      <main className="page-body">
        {loading && <p>{t('support_loading')}</p>}
        {unavailable && <p>{t('support_unavailable')}</p>}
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
        {me && (
          <>
            <p>
              {t('support_role')}: <strong>{me.role}</strong>
            </p>
            <section aria-labelledby="support-queue">
              <h2 id="support-queue">{t('support_queue_title')}</h2>
              <button type="button" onClick={() => void loadQueue()}>
                {t('support_queue_load')}
              </button>
              {queue && queue.length === 0 && <p>{t('support_queue_empty')}</p>}
              {queue && queue.length > 0 && (
                <ul className="result-list">
                  {queue.map((request) => (
                    <li key={request.id} className="result-card">
                      <dl>
                        <dt>{t('support_request_receipt')}</dt>
                        <dd>{request.receipt_reference}</dd>
                        <dt>{t('support_request_category')}</dt>
                        <dd>{request.category}</dd>
                        <dt>{t('support_request_status')}</dt>
                        <dd>{request.status}</dd>
                        <dt>{t('support_request_source')}</dt>
                        <dd>{request.source}</dd>
                      </dl>
                      <button type="button" onClick={() => void openQueueRequest(request)}>
                        {t('support_queue_open')}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
              {queueCursor && (
                <button type="button" onClick={() => void loadQueue(queueCursor)}>
                  {t('support_queue_load')}
                </button>
              )}
            </section>

            {selectedRequest && (
              <section aria-labelledby="support-request-details">
                <h2 id="support-request-details">{t('support_request_details_title')}</h2>
                <dl>
                  <dt>{t('support_request_receipt')}</dt>
                  <dd>{selectedRequest.receipt_reference}</dd>
                  <dt>{t('support_request_category')}</dt>
                  <dd>{selectedRequest.category}</dd>
                  <dt>{t('support_request_status')}</dt>
                  <dd>{selectedRequest.status}</dd>
                  <dt>{t('support_request_source')}</dt>
                  <dd>{selectedRequest.source}</dd>
                </dl>
                {selectedRequest.status !== 'closed' && (
                  <div>
                    <h3>{t('support_request_actions_title')}</h3>
                    {selectedRequest.status === 'received' && (
                      <button type="button" onClick={() => void updateRequestStatus('under_review', 'triage')}>
                        {t('support_request_start_review')}
                      </button>
                    )}
                    {(selectedRequest.status === 'received' || selectedRequest.status === 'under_review') && (
                      <button type="button" onClick={() => void updateRequestStatus('resolved', 'handled')}>
                        {t('support_request_resolve')}
                      </button>
                    )}
                    <button type="button" onClick={() => void updateRequestStatus('closed', 'duplicate')}>
                      {t('support_request_close_duplicate')}
                    </button>
                    <button type="button" onClick={() => void updateRequestStatus('closed', 'withdrawn')}>
                      {t('support_request_close_withdrawn')}
                    </button>
                    <button type="button" onClick={() => void updateRequestStatus('closed', 'no_response')}>
                      {t('support_request_close_no_response')}
                    </button>
                    <button type="button" onClick={() => void updateRequestStatus('closed', 'spam')}>
                      {t('support_request_close_spam')}
                    </button>
                  </div>
                )}
                {selectedRequest.has_message && hasActiveMessageGrant(selectedRequest.id) && (
                  <button type="button" onClick={() => void openRequestMessage()}>
                    {t('support_request_view_message')}
                  </button>
                )}
                {requestMessage &&
                  selectedRequest &&
                  requestMessage.requestId === selectedRequest.id &&
                  hasActiveMessageGrant(selectedRequest.id) && (
                    <section aria-labelledby="support-request-message">
                      <h3 id="support-request-message">{t('support_request_message_title')}</h3>
                      <p>{requestMessage.data.message || t('support_request_no_message')}</p>
                    </section>
                  )}
              </section>
            )}

            <section aria-labelledby="support-grants">
              <h2 id="support-grants">{t('support_grants_title')}</h2>
              {me.grants.length === 0 && <p>{t('support_grants_empty')}</p>}
              {me.grants.length > 0 && (
                <ul className="result-list">
                  {me.grants.map((grant) => (
                    <li key={grant.id} className="result-card">
                      <dl>
                        <dt>{t('support_subject')}</dt>
                        <dd>
                          {grant.subject_type}: {grant.subject_id}
                        </dd>
                        <dt>{t('support_scope')}</dt>
                        <dd>{grant.scope}</dd>
                        <dt>{t('support_expires')}</dt>
                        <dd>
                          <time dateTime={grant.expires_at}>{formatDateTime(grant.expires_at)}</time>
                        </dd>
                      </dl>
                      <button type="button" onClick={() => void openGrant(grant)}>
                        {t('support_open')}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </section>

            {actionError && (
              <p role="alert" className="error">
                {actionError}
              </p>
            )}
            {view?.kind === 'call_request' && (
              <section aria-labelledby="support-view">
                <h2 id="support-view">{view.data.id}</h2>
                <dl>
                  <dt>{t('appointments_status')}</dt>
                  <dd>{view.data.status}</dd>
                  {view.data.outcome && (
                    <>
                      <dt>{t('notifications_kind_call_outcome')}</dt>
                      <dd>{view.data.outcome}</dd>
                    </>
                  )}
                  <dt>{t('support_credits_reserved')}</dt>
                  <dd>{view.data.credits_reserved}</dd>
                  <dt>{t('support_credits_consumed')}</dt>
                  <dd>{view.data.credits_consumed}</dd>
                  <dt>{t('support_segments')}</dt>
                  <dd>{view.data.transcript_segments}</dd>
                  <dt>{t('support_attempts')}</dt>
                  <dd>{view.data.attempts.length}</dd>
                </dl>
                {selected?.scope === 'transcript' && (
                  <button type="button" onClick={() => void openTranscript()}>
                    {t('support_transcript_action')}
                  </button>
                )}
              </section>
            )}
            {view?.kind === 'purchase' && (
              <section aria-labelledby="support-view">
                <h2 id="support-view">{view.data.id}</h2>
                <dl>
                  <dt>{t('appointments_status')}</dt>
                  <dd>{view.data.status}</dd>
                  <dt>{t('credits_pack_credits')}</dt>
                  <dd>{view.data.credits}</dd>
                  <dt>{t('credits_pack_price')}</dt>
                  <dd>
                    {view.data.price_minor} {view.data.currency}
                  </dd>
                  <dt>{t('support_attempts')}</dt>
                  <dd>{view.data.lots.length}</dd>
                </dl>
              </section>
            )}
            {view?.kind === 'credit_lot' && (
              <section aria-labelledby="support-view">
                <h2 id="support-view">{view.data.lot.id}</h2>
                <dl>
                  <dt>{t('appointments_status')}</dt>
                  <dd>{view.data.lot.state}</dd>
                  <dt>{t('credits_lot_available')}</dt>
                  <dd>{view.data.lot.available}</dd>
                  <dt>{t('credits_lot_granted')}</dt>
                  <dd>{view.data.lot.credits_granted}</dd>
                </dl>
              </section>
            )}
            {segments && (
              <section aria-labelledby="support-transcript">
                <h2 id="support-transcript">{t('support_segments')}</h2>
                <ul className="result-list">
                  {segments.map((segment) => (
                    <li key={segment.id} className="result-card">
                      <p>{segment.original_text}</p>
                      {segment.translated_text && <p>{segment.translated_text}</p>}
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {me.role === 'privacy_admin' && (
              <section aria-labelledby="support-audit">
                <h2 id="support-audit">{t('support_audit_title')}</h2>
                <button type="button" onClick={() => void loadAudit()}>
                  {t('support_audit_load')}
                </button>
                {audit && audit.length === 0 && <p>{t('support_audit_empty')}</p>}
                {audit && audit.length > 0 && (
                  <ul className="result-list">
                    {audit.map((event) => (
                      <li key={event.id} className="result-card">
                        <dl>
                          <dt>{t('support_audit_action')}</dt>
                          <dd>{event.action}</dd>
                          <dt>{t('support_audit_outcome')}</dt>
                          <dd>{event.outcome}</dd>
                          <dt>{t('support_audit_reason')}</dt>
                          <dd>{event.reason_code}</dd>
                        </dl>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            )}
          </>
        )}
      </main>
    </div>
  )
}
