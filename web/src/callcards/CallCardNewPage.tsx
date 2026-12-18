import { useEffect, useMemo, useState } from 'react'

import { api } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type { Practice } from '../types'
import { CallCardForm } from './CallCardForm'

export function CallCardNewPage() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  const { user } = useAuth()
  const params = useMemo(() => new URLSearchParams(window.location.search), [])
  const practiceID = params.get('practice')
  const marketID = params.get('market') ?? ''
  const anyMode = params.get('any') === '1'
  const [practice, setPractice] = useState<Practice | null>(null)
  const [loading, setLoading] = useState(Boolean(practiceID))

  useEffect(() => {
    if (!practiceID) return
    let cancelled = false
    api
      .getPractice(practiceID)
      .then((loaded) => {
        if (!cancelled) setPractice(loaded)
      })
      .catch((err: unknown) => {
        if (!cancelled) setPractice(null)
        void err
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [practiceID])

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
          <h1 data-route-heading>{t('card_new_title')}</h1>
          <p className="muted">{t('card_body')}</p>
        </div>
        <button type="button" className="link" onClick={() => navigate('/app/call-cards')}>
          {t('card_back_to_list')}
        </button>
      </header>
      <main className="page-body">
        {loading ? (
          <p>{t('loading')}</p>
        ) : practiceID && !practice ? (
          <div>
            <p role="alert" className="error">
              {t('search_practice_unavailable')}
            </p>
            <button type="button" onClick={() => navigate('/app/search')}>
              {t('search_title')}
            </button>
          </div>
        ) : (
          <CallCardForm
            initialMode={anyMode ? 'any_suitable' : practice ? 'specific_practice' : 'any_suitable'}
            initialPractice={practice}
            initialMarket={practice?.market_id || marketID}
          />
        )}
      </main>
    </div>
  )
}
