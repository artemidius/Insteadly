import { useEffect, useMemo, useState } from 'react'

import { api } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { phoneRequirementMet } from '../auth/phoneGate'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { PageHeader } from '../shell/AppShell'
import type { Practice } from '../types'
import { CallCardForm } from './CallCardForm'

export function CallCardNewPage() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  const { user, config } = useAuth()
  const phoneReady = phoneRequirementMet(user, config)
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

  return (
    <div className="app-page">
      <PageHeader title={t('card_new_title')} description={t('card_body')} />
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
      </div>
      )}
    </div>
  )
}
