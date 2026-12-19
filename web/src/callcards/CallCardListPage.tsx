import { useCallback, useEffect, useState } from 'react'

import { api, ApiError, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { phoneRequirementMet } from '../auth/phoneGate'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { PageHeader } from '../shell/AppShell'
import type { CallCard, CallCardRequirements } from '../types'

export function CallCardListPage() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  const { user, config } = useAuth()
  const phoneReady = phoneRequirementMet(user, config)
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
    if (phoneReady) void load()
    else setLoading(false)
  }, [load, phoneReady])

  return (
    <div className="app-page">
      <PageHeader title={t('cards_title')} description={t('cards_body')} />
      {!phoneReady ? (
        <section className="page-body">
          <h2>{t('phone_gate_title')}</h2>
          <p>{t('phone_gate_body')}</p>
          <button type="button" onClick={() => navigate('/app/account')}>
            {t('phone_gate_link')}
          </button>
        </section>
      ) : (
        <div className="page-body">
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
        </div>
      )}
    </div>
  )
}
