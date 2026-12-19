import { useCallback, useEffect, useState } from 'react'

import { api, ApiError, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { phoneRequirementMet } from '../auth/phoneGate'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { PageHeader } from '../shell/AppShell'
import type { CallCard, CallCardRequirements } from '../types'
import { CallCardForm } from './CallCardForm'

function cardIDFromPath(): string {
  const match = window.location.pathname.match(/^\/app\/call-cards\/([^/]+)$/)
  return match ? decodeURIComponent(match[1]) : ''
}

function StopCallCardSummary({ card }: { card: CallCard }) {
  const { t } = useI18n()
  return (
    <section aria-labelledby="confirmed-card-heading">
      <h2 id="confirmed-card-heading">{t('card_confirmed_title')}</h2>
      <p>{t('card_confirmed_body')}</p>
      <dl>
        <dt>{t('card_market')}</dt>
        <dd>{card.market_id}</dd>
        <dt>{t('cards_revision', { revision: card.revision })}</dt>
        <dd>{card.status}</dd>
        <dt>{t('card_target_mode')}</dt>
        <dd>{card.target.mode === 'specific_practice' ? t('cards_target_specific') : t('cards_target_any')}</dd>
        <dt>{t('card_reason')}</dt>
        <dd>{card.reason}</dd>
      </dl>
    </section>
  )
}

export function CallCardDetailPage() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  const { user, config } = useAuth()
  const phoneReady = phoneRequirementMet(user, config)
  const demoMode = config?.demo?.mode === 'mock'
  const [card, setCard] = useState<CallCard | null>(null)
  const [requirements, setRequirements] = useState<CallCardRequirements | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [reviewed, setReviewed] = useState(false)
  const [authorized, setAuthorized] = useState(false)
  const [accepted, setAccepted] = useState<Record<string, boolean>>({})
  const [confirming, setConfirming] = useState(false)
  const [confirmError, setConfirmError] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const loaded = await api.getCallCard(cardIDFromPath())
      setCard(loaded)
      if (loaded.status === 'draft') {
        const loadedRequirements = await api.callCardRequirements(loaded.locale)
        setRequirements(loadedRequirements)
      }
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (phoneReady) void load()
    else setLoading(false)
  }, [load, phoneReady])

  async function confirm() {
    if (!card || !requirements?.legal.ready) return
    setConfirming(true)
    setConfirmError(null)
    try {
      const result = await api.confirmCallCard(card.id, {
        expected_revision: card.revision,
        reviewed,
        authorized_to_book: authorized,
        accepted_consent: requirements.legal.required
          .filter((doc) => accepted[`${doc.document_id}:${doc.version}`])
          .map((doc) => ({ document_id: doc.document_id, version: doc.version })),
      })
      navigate(`/app/requests/${encodeURIComponent(result.call_request.id)}`)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'consent_required') setConfirmError(t('card_consent_required'))
      else if (err instanceof ApiError && err.code === 'card_changed') setConfirmError(t('card_changed'))
      else if (err instanceof ApiError && err.code === 'legal_unavailable') setConfirmError(t('legal_unavailable_title'))
      else setConfirmError(errorMessage(err))
    } finally {
      setConfirming(false)
    }
  }

  if (!phoneReady) {
    return (
      <div className="app-page">
        <PageHeader title={t('phone_gate_title')} />
        <section className="page-body">
          <p>{t('phone_gate_body')}</p>
          <button type="button" onClick={() => navigate('/app/account')}>
            {t('phone_gate_link')}
          </button>
        </section>
      </div>
    )
  }

  return (
    <div className="app-page">
      <PageHeader
        title={card?.status === 'confirmed' ? t('card_confirmed_title') : t('card_edit_title')}
        description={t('card_body')}
      />
      <div className="page-body">
        <p role="note" className="notice">
          {t('search_availability')}
        </p>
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
        {card && (
          <>
            {card.status === 'draft' && (
              <CallCardForm key={card.revision} card={card} onSaved={(saved) => setCard(saved)} />
            )}
            {card.status === 'confirmed' && (
              <div>
                <StopCallCardSummary card={card} />
                <button type="button" onClick={() => navigate('/app/requests')}>
                  {t('card_request_link')}
                </button>
              </div>
            )}
            {card.status === 'draft' && (
              <section className="confirm-panel" aria-labelledby="confirm-heading">
                <h2 id="confirm-heading">{t('card_review_title')}</h2>
                <p>{t('card_review_body')}</p>
                {demoMode && (
                  <p className="notice" data-testid="card-consent-demo-note">
                    {t('card_consent_demo_note')}
                  </p>
                )}
                {requirements && !requirements.legal.ready ? (
                  <div role="note" className="notice">
                    <h3>{t('legal_unavailable_title')}</h3>
                    <p>{t('legal_unavailable_body')}</p>
                  </div>
                ) : (
                  requirements && (
                    <>
                      <label>
                        <input type="checkbox" checked={reviewed} onChange={(event) => setReviewed(event.target.checked)} />
                        {t('card_review_checkbox')}
                      </label>
                      <label>
                        <input type="checkbox" checked={authorized} onChange={(event) => setAuthorized(event.target.checked)} />
                        {t('card_authorize_checkbox')}
                      </label>
                      <fieldset>
                        <legend>{t('card_review_title')}</legend>
                        {requirements.legal.required.map((doc) => {
                          const key = `${doc.document_id}:${doc.version}`
                          return (
                            <div key={key} className="consent-row">
                              <label>
                                <input
                                  type="checkbox"
                                  checked={Boolean(accepted[key])}
                                  onChange={(event) => setAccepted((previous) => ({ ...previous, [key]: event.target.checked }))}
                                />
                                {t('card_consent_checkbox', { title: doc.title, version: doc.version })}
                              </label>
                              <a href={doc.path}>{t('card_consent_link', { title: doc.title })}</a>
                            </div>
                          )
                        })}
                      </fieldset>
                    </>
                  )
                )}
                {confirmError && (
                  <p role="alert" className="error">
                    {confirmError}
                  </p>
                )}
                <button
                  type="button"
                  disabled={confirming || !requirements?.legal.ready || !reviewed || !authorized ||
                    requirements.legal.required.some((doc) => !accepted[`${doc.document_id}:${doc.version}`])}
                  onClick={() => void confirm()}
                >
                  {confirming ? t('card_confirming') : t('card_confirm_button')}
                </button>
              </section>
            )}
          </>
        )}
      </div>
    </div>
  )
}
