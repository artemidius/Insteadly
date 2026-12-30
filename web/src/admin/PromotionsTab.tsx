import { useCallback, useEffect, useState, type FormEvent } from 'react'

import { api, errorMessage } from '../api'
import { useI18n } from '../i18n'
import type { PromoCode } from '../types'

const MAX_PROMO_INTEGER = 2147483647

function positiveInteger(value: string): number | null {
  if (!/^[0-9]+$/.test(value)) return null
  const parsed = Number(value)
  if (!Number.isSafeInteger(parsed) || parsed < 1 || parsed > MAX_PROMO_INTEGER) return null
  return parsed
}

interface PromoFieldErrors {
  points?: string
  activate_before?: string
  limit?: string
}

export function PromotionsTab() {
  const { t, formatDateTime } = useI18n()
  const [promos, setPromos] = useState<PromoCode[]>([])
  const [cursorStack, setCursorStack] = useState<string[]>([''])
  const [nextCursor, setNextCursor] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [refreshKey, setRefreshKey] = useState(0)
  const [points, setPoints] = useState('')
  const [activateBefore, setActivateBefore] = useState('')
  const [limit, setLimit] = useState('1')
  const [fieldErrors, setFieldErrors] = useState<PromoFieldErrors>({})
  const [formError, setFormError] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState<PromoCode | null>(null)
  const cursor = cursorStack[cursorStack.length - 1] ?? ''

  const load = useCallback(async (next: string) => {
    setLoading(true)
    try {
      const response = await api.adminPromotions(25, next)
      setPromos(response.promo_codes)
      setNextCursor(response.next_cursor)
      setError(null)
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load(cursor)
  }, [cursor, load, refreshKey])

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const pointsValue = positiveInteger(points.trim())
    const limitValue = positiveInteger(limit.trim())
    const errors: PromoFieldErrors = {}
    if (pointsValue === null) errors.points = t('admin_promo_points_error')
    if (!activateBefore) errors.activate_before = t('admin_promo_activate_before_error')
    if (limitValue === null) errors.limit = t('admin_promo_limit_error')
    setFieldErrors(errors)
    if (Object.keys(errors).length > 0 || pointsValue === null || limitValue === null) return

    setCreating(true)
    setFormError(null)
    setCreated(null)
    try {
      const promo = await api.adminCreatePromotion({
        points: pointsValue,
        activate_before: activateBefore,
        activation_limit: limitValue,
      })
      setCreated(promo)
      setPoints('')
      setActivateBefore('')
      setLimit('1')
      setFieldErrors({})
      setCursorStack([''])
      setRefreshKey((key) => key + 1)
    } catch (err) {
      setFormError(errorMessage(err))
    } finally {
      setCreating(false)
    }
  }

  return (
    <>
      <section className="ds-card">
        <h2 className="ds-card__title">{t('admin_promo_form_title')}</h2>
        {created && (
          <div role="status" className="ds-state ds-state--success">
            <div>
              <strong>{t('admin_promo_created_title')}</strong>
              <p>{t('admin_promo_generated_code_label')}</p>
              <code>
                <strong>{created.code}</strong>
              </code>
            </div>
          </div>
        )}
        <form className="auth-form-body" noValidate onSubmit={(event) => void submit(event)}>
          <div className={`ds-field${fieldErrors.points ? ' ds-field--error' : ''}`}>
            <label className="ds-field__label" htmlFor="admin-promo-points">
              {t('admin_promo_points_label')}
            </label>
            <input
              id="admin-promo-points"
              className="ds-input"
              type="number"
              min="1"
              step="1"
              inputMode="numeric"
              value={points}
              aria-invalid={fieldErrors.points ? true : undefined}
              aria-describedby="admin-promo-points-help admin-promo-points-error"
              onChange={(event) => setPoints(event.target.value)}
              disabled={creating}
            />
            <p className="ds-field__help" id="admin-promo-points-help">
              {t('admin_promo_points_help')}
            </p>
            {fieldErrors.points && (
              <p className="ds-field__error" id="admin-promo-points-error">
                {fieldErrors.points}
              </p>
            )}
          </div>
          <div className={`ds-field${fieldErrors.activate_before ? ' ds-field--error' : ''}`}>
            <label className="ds-field__label" htmlFor="admin-promo-activate-before">
              {t('admin_promo_activate_before_label')}
            </label>
            <input
              id="admin-promo-activate-before"
              className="ds-input"
              type="date"
              value={activateBefore}
              aria-invalid={fieldErrors.activate_before ? true : undefined}
              aria-describedby="admin-promo-activate-before-help admin-promo-activate-before-error"
              onChange={(event) => setActivateBefore(event.target.value)}
              disabled={creating}
            />
            <p className="ds-field__help" id="admin-promo-activate-before-help">
              {t('admin_promo_activate_before_help')}
            </p>
            {fieldErrors.activate_before && (
              <p className="ds-field__error" id="admin-promo-activate-before-error">
                {fieldErrors.activate_before}
              </p>
            )}
          </div>
          <div className={`ds-field${fieldErrors.limit ? ' ds-field--error' : ''}`}>
            <label className="ds-field__label" htmlFor="admin-promo-limit">
              {t('admin_promo_limit_label')}
            </label>
            <input
              id="admin-promo-limit"
              className="ds-input"
              type="number"
              min="1"
              step="1"
              inputMode="numeric"
              value={limit}
              aria-invalid={fieldErrors.limit ? true : undefined}
              aria-describedby="admin-promo-limit-help admin-promo-limit-error"
              onChange={(event) => setLimit(event.target.value)}
              disabled={creating}
            />
            <p className="ds-field__help" id="admin-promo-limit-help">
              {t('admin_promo_limit_help')}
            </p>
            {fieldErrors.limit && (
              <p className="ds-field__error" id="admin-promo-limit-error">
                {fieldErrors.limit}
              </p>
            )}
          </div>
          {formError && (
            <p role="alert" className="error">
              {t('admin_promo_create_error')} {formError}
            </p>
          )}
          <div className="ds-actions">
            <button type="submit" className="ds-button ds-button--primary" disabled={creating}>
              {creating ? t('admin_promo_creating_button') : t('admin_promo_create_button')}
            </button>
          </div>
        </form>
      </section>

      <section className="ds-card">
        <h2 className="ds-card__title">{t('admin_promo_list_title')}</h2>
        {loading && (
          <div className="ds-state ds-state--loading" role="status">
            {t('admin_promo_loading')}
          </div>
        )}
        {!loading && error && (
          <div className="ds-state ds-state--error" role="alert">
            <p>{t('admin_promo_list_error')}</p>
            <p>{error}</p>
            <button
              type="button"
              className="ds-button ds-button--secondary"
              onClick={() => setRefreshKey((key) => key + 1)}
            >
              {t('admin_retry')}
            </button>
          </div>
        )}
        {!loading && !error && promos.length === 0 && (
          <div className="ds-state ds-state--empty">{t('admin_promo_empty')}</div>
        )}
        {!loading && !error && promos.length > 0 && (
          <>
            <div className="ds-table-wrap">
              <table className="ds-table">
                <thead>
                  <tr>
                    <th scope="col">{t('admin_promo_code')}</th>
                    <th scope="col">{t('admin_promo_points')}</th>
                    <th scope="col">{t('admin_promo_activate_before')}</th>
                    <th scope="col">{t('admin_promo_limit')}</th>
                    <th scope="col">{t('admin_promo_used')}</th>
                    <th scope="col">{t('admin_promo_created')}</th>
                  </tr>
                </thead>
                <tbody>
                  {promos.map((promo) => (
                    <tr key={promo.id}>
                      <td>
                        <code>{promo.code}</code>
                      </td>
                      <td>{promo.points}</td>
                      <td>{promo.activate_before}</td>
                      <td>{promo.activation_limit}</td>
                      <td>
                        {promo.activations_used} / {promo.activation_limit}
                      </td>
                      <td>{formatDateTime(promo.created_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <nav className="ds-actions" aria-label={t('admin_promo_pagination_label')}>
              <button
                type="button"
                className="ds-button ds-button--secondary"
                disabled={cursorStack.length <= 1 || loading}
                onClick={() => setCursorStack((stack) => stack.slice(0, -1))}
              >
                {t('admin_previous')}
              </button>
              <button
                type="button"
                className="ds-button ds-button--secondary"
                disabled={!nextCursor || loading}
                onClick={() => setCursorStack((stack) => [...stack, nextCursor])}
              >
                {t('admin_next')}
              </button>
            </nav>
          </>
        )}
      </section>
    </>
  )
}
