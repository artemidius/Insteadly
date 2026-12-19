import { useCallback, useEffect, useMemo, useRef, useState } from 'react'

import { api, ApiError } from '../api'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type { DirectorySearchResponse, Practice, PublicMarket } from '../types'

const DAY_KEYS = ['card_day_mon', 'card_day_tue', 'card_day_wed', 'card_day_thu', 'card_day_fri', 'card_day_sat', 'card_day_sun']

function AccessBanner({ synthetic }: { synthetic: boolean }) {
  const { t } = useI18n()
  return (
    <div role="note" className="notice">
      <p>{t('search_availability')}</p>
      {synthetic && (
        <p className="notice-warning" data-testid="synthetic-banner">
          {t('search_synthetic_banner')}
        </p>
      )}
    </div>
  )
}

function PracticeSummary({ practice, onUse }: { practice: Practice; onUse: (practice: Practice) => void }) {
  const { t, formatDate } = useI18n()
  const hours = useMemo(
    () =>
      practice.opening_hours.days.map((day) => ({
        day,
        label: t(DAY_KEYS[Math.max(0, Math.min(6, day.day - 1))]),
      })),
    [practice.opening_hours.days, t],
  )
  return (
    <li className="result-card">
      <h2>{practice.name}</h2>
      {practice.synthetic && <p className="notice-warning">{t('search_synthetic_banner')}</p>}
      <p>
        {practice.address.line1}
        {practice.address.line2 ? `, ${practice.address.line2}` : ''}, {practice.address.postal_code}{' '}
        {practice.address.city}
        {practice.address.district ? `, ${practice.address.district}` : ''}
      </p>
      <dl>
        <dt>{t('search_phone')}</dt>
        <dd>{practice.phone_e164}</dd>
        <dt>{t('search_languages')}</dt>
        <dd>{(practice.supported_call_languages ?? []).join(', ') || practice.languages.join(', ')}</dd>
        {practice.specialty_labels && practice.specialty_labels.length > 0 && (
          <>
            <dt>{t('search_specialties')}</dt>
            <dd>{practice.specialty_labels.join(', ')}</dd>
          </>
        )}
        {practice.doctors && practice.doctors.length > 0 && (
          <>
            <dt>{t('search_doctors')}</dt>
            <dd>{practice.doctors.map((doctor) => doctor.display_name).join(', ')}</dd>
          </>
        )}
        <dt>{t('search_hours')}</dt>
        <dd>
          {hours.map(({ day, label }) => (
            <span key={day.day} className="hours-day">
              {label}: {day.ranges.map((range) => `${range.open}–${range.close}`).join(', ') || '—'}
            </span>
          ))}
        </dd>
        <dt>{t('search_source')}</dt>
        <dd>
          {practice.provenance.source_name} · {t('search_last_verified')} {formatDate(practice.provenance.last_verified_at.slice(0, 10))}
        </dd>
      </dl>
      <button type="button" onClick={() => onUse(practice)}>
        {t('search_use_practice')}
      </button>
    </li>
  )
}

export function SearchPage() {
  const { t } = useI18n()
  const { navigate } = useRouter()
  const [markets, setMarkets] = useState<PublicMarket[]>([])
  const [marketID, setMarketID] = useState('')
  const [query, setQuery] = useState('')
  const [specialty, setSpecialty] = useState('')
  const [city, setCity] = useState('')
  const [district, setDistrict] = useState('')
  const [result, setResult] = useState<DirectorySearchResponse | null>(null)
  const [loading, setLoading] = useState(false)
  const [errorKey, setErrorKey] = useState<string | null>(null)
  const requestID = useRef(0)

  useEffect(() => {
    let cancelled = false
    api
      .publicMarkets()
      .then((loaded) => {
        if (cancelled) return
        setMarkets(loaded)
        const firstAvailable = loaded.find((market) => market.available) ?? loaded[0]
        setMarketID(firstAvailable?.id ?? '')
      })
      .catch(() => {
        if (!cancelled) setErrorKey('search_error')
      })
    return () => {
      cancelled = true
    }
  }, [])

  const runSearch = useCallback(
    async (cursor?: string) => {
      if (!marketID) {
        setErrorKey('search_market_required')
        return
      }
      const id = ++requestID.current
      setLoading(true)
      setErrorKey(null)
      try {
        const page = await api.directorySearch({
          market_id: marketID,
          query: query.trim() || undefined,
          specialty_code: specialty || undefined,
          city: city.trim() || undefined,
          district: district.trim() || undefined,
          cursor,
        })
        if (id !== requestID.current) return
        setResult((previous) =>
          cursor && previous
            ? { ...page, practices: [...previous.practices, ...page.practices] }
            : page,
        )
      } catch (err) {
        if (id !== requestID.current) return
        const code = err instanceof ApiError ? err.code : ''
        setErrorKey(code === 'market_unavailable' ? 'search_market_unavailable' : 'search_error')
      } finally {
        if (id === requestID.current) setLoading(false)
      }
    },
    [city, district, marketID, query, specialty],
  )

  useEffect(() => {
    if (!marketID) return
    void runSearch()
    // Only the market change should trigger the initial load; the form submits explicitly.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [marketID])

  const selectedMarket = markets.find((market) => market.id === marketID) ?? null
  const available = selectedMarket?.available ?? false
  const synthetic = Boolean(result?.practices.some((practice) => practice.synthetic))

  function openNewCard(path: string) {
    navigate(path)
  }

  return (
    <div className="page">
      <header className="topbar">
        <div>
          <h1 data-route-heading>{t('search_title')}</h1>
          <p className="muted">{t('search_body')}</p>
        </div>
        <button type="button" className="link" onClick={() => navigate('/app/')}>
          {t('back_to_app')}
        </button>
      </header>
      <main className="page-body">
        <p role="note" className="notice-warning">
          {t('not_for_emergencies')}
        </p>
        <form
          className="card-form"
          onSubmit={(event) => {
            event.preventDefault()
            void runSearch()
          }}
        >
          <div className="field">
            <label htmlFor="search-market">{t('search_market')}</label>
            <select
              id="search-market"
              value={marketID}
              onChange={(event) => {
                setMarketID(event.target.value)
                setSpecialty('')
                setResult(null)
              }}
            >
              {markets.map((market) => (
                <option key={market.id} value={market.id}>
                  {market.city} ({market.id}){market.available ? '' : ' — unavailable'}
                </option>
              ))}
            </select>
          </div>
          <div className="field">
            <label htmlFor="search-query">{t('search_query')}</label>
            <input id="search-query" value={query} onChange={(event) => setQuery(event.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="search-specialty">{t('search_specialty')}</label>
            <select id="search-specialty" value={specialty} onChange={(event) => setSpecialty(event.target.value)}>
              <option value="">{t('search_any_specialty')}</option>
              {(result?.specialties ?? []).map((item) => (
                <option key={item.code} value={item.code}>
                  {item.label}
                </option>
              ))}
            </select>
          </div>
          <div className="field">
            <label htmlFor="search-city">{t('search_city')}</label>
            <input id="search-city" value={city} onChange={(event) => setCity(event.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="search-district">{t('search_district')}</label>
            <input id="search-district" value={district} onChange={(event) => setDistrict(event.target.value)} />
          </div>
          <div className="form-actions">
            <button type="submit" disabled={loading || !marketID}>
              {loading ? t('search_searching') : t('search_submit')}
            </button>
          </div>
        </form>
        {errorKey && (
          <p role="alert" className="error">
            {t(errorKey)}
          </p>
        )}
        {selectedMarket && !available && <p className="notice">{t('search_market_unavailable')}</p>}
        {result && (
          <section aria-labelledby="search-results-heading">
            <h2 id="search-results-heading">{t('search_results')}</h2>
            <AccessBanner synthetic={synthetic} />
            {result.practices.length === 0 ? (
              <p>{t('search_empty')}</p>
            ) : (
              <ul className="result-list">
                {result.practices.map((practice) => (
                  <PracticeSummary
                    key={practice.id}
                    practice={practice}
                    onUse={(selected) =>
                      openNewCard(`/app/call-cards/new?practice=${encodeURIComponent(selected.id)}&market=${encodeURIComponent(selected.market_id)}`)
                    }
                  />
                ))}
              </ul>
            )}
            <div className="form-actions">
              <button
                type="button"
                onClick={() => openNewCard(`/app/call-cards/new?any=1&market=${encodeURIComponent(marketID)}`)}
                disabled={!available}
              >
                {t('search_any')}
              </button>
              {result.next_cursor && (
                <button type="button" onClick={() => void runSearch(result.next_cursor)} disabled={loading}>
                  {t('search_load_more')}
                </button>
              )}
            </div>
          </section>
        )}
      </main>
    </div>
  )
}
