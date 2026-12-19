import { useCallback, useEffect, useState } from 'react'

import { api, ApiError, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type { CallCard, CallCardRequirements } from '../types'

function Gate() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  return (
    <main className="page-body">
      <h2>{t('phone_gate_title')}</h2>
      <p>{t('phone_gate_body')}</p>
      <button type="button" onClick={() => navigate('/app/account')}>
        {t('phone_gate_link')}
      </button>
    </main>
  )
}

export function CallCardListPage() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  const { user } = useAuth()
  const [cards, setCards] = useState<CallCard[]>([])
  const [requirements, setRequirements] = useState<CallCardRequirements | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      const [loadedCards, loadedRequirements] = await Promise.all([
        api.listCallCards(),
        api.callCardRequirements('en').catch(() => null),
      ])
      setCards(loadedCards)
      setRequirements(loadedRequirements)
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'phone_verification_required' ? t('phone_gate_body') : errorMessage(err))
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    if (user?.phone_verified) void load()
    else setLoading(false)
  }, [load, user?.phone_verified])

  return (
    <div className="page">
      <header className="topbar">
        <div>
          <h1 data-route-heading>{t('cards_title')}</h1>
          <p className="muted">{t('cards_body')}</p>
        </div>
        <div className="account">
          <button type="button" className="link" onClick={() => navigate('/app/search')}>
            {t('nav_search')}
          </button>
          <button type="button" className="link" onClick={() => navigate('/app/requests')}>
            {t('nav_requests')}
          </button>
          <button type="button" className="link" onClick={() => navigate('/app/')}>
            {t('back_to_app')}
          </button>
        </div>
      </header>
      {!user?.phone_verified ? (
        <Gate />
      ) : (
        <main className="page-body">
          <p role="note" className="notice">
            {t('search_availability')}
          </p>
          <p role="note" className="notice-warning">
            {t('not_for_emergencies')}
          </p>
          {requirements && !requirements.legal.ready && (
            <p role="note" className="notice">
              {t('cards_legal_unavailable')}
            </p>
          )}
          <div className="form-actions">
            <button type="button" onClick={() => navigate('/app/search')}>
              {t('search_title')}
            </button>
            <button type="button" onClick={() => navigate('/app/call-cards/new')}>
              {t('cards_new')}
            </button>
          </div>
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
          {!loading && !error && cards.length === 0 && <p>{t('cards_empty')}</p>}
          {cards.length > 0 && (
            <ul className="result-list">
              {cards.map((card) => (
                <li key={card.id} className="result-card">
                  <h2>
                    {card.target.mode === 'specific_practice' ? t('cards_target_specific') : t('cards_target_any')}
                  </h2>
                  <p>
                    {card.status === 'draft' ? t('cards_status_draft') : t('cards_status_confirmed')} ·{' '}
                    {t('cards_revision', { revision: card.revision })}
                  </p>
                  <p>{card.market_id}</p>
                  <button type="button" onClick={() => navigate(`/app/call-cards/${encodeURIComponent(card.id)}`)}>
                    {card.status === 'draft' ? t('card_edit_draft') : t('card_confirmed_title')}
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
