import { useCallback, useEffect, useMemo, useState } from 'react'

import { api, ApiError, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { phoneRequirementMet } from '../auth/phoneGate'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type {
  AssistantDraftResponse,
  CallCard,
  CallCardFields,
  DirectorySpecialty,
  Practice,
  PublicMarket,
} from '../types'
import { DAY_KEYS, PREFERRED_DAYS, RELATIONSHIP_KEYS, RELATIONSHIPS, emptyFields, fieldsFromCard, toPayload } from './fields'

interface Props {
  card?: CallCard
  initialMode?: 'specific_practice' | 'any_suitable'
  initialPractice?: Practice | null
  initialMarket?: string
  onSaved?: (card: CallCard) => void
}

interface Suggestion {
  key: string
  label: string
  value: string
  apply: () => void
}

export function CallCardForm({ card, initialMode, initialPractice, initialMarket, onSaved }: Props) {
  const { t, locale } = useI18n()
  const { navigate } = useRouter()
  const { user, config } = useAuth()
  const phoneReady = phoneRequirementMet(user, config)
  const demoMode = config?.demo?.mode === 'mock'
  const [markets, setMarkets] = useState<PublicMarket[]>([])
  const [specialties, setSpecialties] = useState<DirectorySpecialty[]>([])
  const [directorySynthetic, setDirectorySynthetic] = useState(false)
  const [practice, setPractice] = useState<Practice | null>(initialPractice ?? null)
  const [maxSpendCap, setMaxSpendCap] = useState(1)
  const [fields, setFields] = useState<CallCardFields>(() => {
    if (card) return fieldsFromCard(card)
    return emptyFields(
      initialMarket || initialPractice?.market_id || '',
      locale,
      initialMode || (initialPractice ? 'specific_practice' : 'any_suitable'),
      initialPractice ?? null,
    )
  })
  const [excludedInput, setExcludedInput] = useState(() =>
    (card?.preferences.excluded_practice_ids ?? []).join(', '),
  )
  const [assistantMessage, setAssistantMessage] = useState('')
  const [assistantResult, setAssistantResult] = useState<AssistantDraftResponse | null>(null)
  const [assistantLoading, setAssistantLoading] = useState(false)
  const [assistantError, setAssistantError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false
    api
      .publicMarkets()
      .then((loaded) => {
        if (cancelled) return
        setMarkets(loaded)
        if (!fields.market_id) {
          const first = loaded.find((market) => market.available) ?? loaded[0]
          if (first) setFields((previous) => ({ ...previous, market_id: first.id }))
        }
      })
      .catch(() => undefined)
    api
      .callCardRequirements(locale)
      .then((requirements) => {
        if (!cancelled) setMaxSpendCap(requirements.max_credit_spend_cap)
      })
      .catch(() => undefined)
    return () => {
      cancelled = true
    }
    // Initial market/cap load only.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  useEffect(() => {
    if (!fields.market_id) return
    let cancelled = false
    api
      .directorySearch({ market_id: fields.market_id, limit: 1 })
      .then((page) => {
        if (!cancelled) {
          setSpecialties(page.specialties)
          setDirectorySynthetic(page.practices.some((item) => item.synthetic))
        }
      })
      .catch(() => {
        if (!cancelled) {
          setSpecialties([])
          setDirectorySynthetic(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [fields.market_id])

  useEffect(() => {
    if (fields.target.mode !== 'specific_practice' || !fields.target.practice_id) {
      if (fields.target.mode !== 'specific_practice') setPractice(null)
      return
    }
    if (practice?.id === fields.target.practice_id) return
    let cancelled = false
    api
      .getPractice(fields.target.practice_id)
      .then((loaded) => {
        if (!cancelled) setPractice(loaded)
      })
      .catch(() => {
        if (!cancelled) {
          setPractice(null)
          setError(t('search_practice_unavailable'))
        }
      })
    return () => {
      cancelled = true
    }
  }, [fields.target.mode, fields.target.practice_id, practice?.id, t])

  const marketInfo = markets.find((market) => market.id === fields.market_id) ?? null
  const mode = fields.target.mode || 'any_suitable'
  const callLanguages = useMemo(() => {
    if (mode === 'specific_practice') return practice?.supported_call_languages ?? []
    return marketInfo?.call_languages ?? []
  }, [marketInfo, mode, practice])
  const specialtyOptions = useMemo(() => {
    if (mode === 'specific_practice') {
      if (!practice) return []
      return specialties.filter((item) => item.active && practice.specialty_codes.includes(item.code))
    }
    return specialties.filter((item) => item.active)
  }, [mode, practice, specialties])

  const update = useCallback((updater: (previous: CallCardFields) => CallCardFields) => {
    setFields(updater)
  }, [])

  function changeMarket(marketID: string) {
    update((previous) => ({
      ...previous,
      market_id: marketID,
      target: { ...previous.target, practice_id: null, specialty_code: null, max_credit_spend: 1 },
      preferences: { ...previous.preferences, call_language: '' },
    }))
    setPractice(null)
  }

  function changeMode(next: 'specific_practice' | 'any_suitable') {
    update((previous) => {
      const nextLanguages = next === 'specific_practice' ? practice?.supported_call_languages ?? [] : marketInfo?.call_languages ?? []
      return {
        ...previous,
        target: {
          ...previous.target,
          mode: next,
          practice_id: next === 'specific_practice' ? previous.target.practice_id ?? null : null,
          specialty_code: null,
          max_credit_spend: 1,
        },
        preferences: {
          ...previous.preferences,
          call_language: nextLanguages.includes(previous.preferences.call_language)
            ? previous.preferences.call_language
            : nextLanguages[0] ?? '',
        },
      }
    })
  }

  function payload(): CallCardFields {
    const base = toPayload(fields)
    base.preferences.preferred_time_windows = (base.preferences.preferred_time_windows ?? []).filter(
      (window) => window.start.trim() !== '' && window.end.trim() !== '',
    )
    base.preferences.excluded_practice_ids = excludedInput
      .split(',')
      .map((value) => value.trim())
      .filter((value) => value !== '')
    return base
  }

  async function collectAssistant() {
    if (assistantMessage.trim() === '') {
      setAssistantError(t('card_required'))
      return
    }
    setAssistantLoading(true)
    setAssistantError(null)
    try {
      const response = await api.assistantDraft({
        locale,
        market_id: fields.market_id,
        message: assistantMessage.trim(),
        draft: payload(),
      })
      setAssistantResult(response)
    } catch (err) {
      setAssistantResult(null)
      if (err instanceof ApiError && err.code === 'rate_limited') setAssistantError(t('assistant_rate_limited'))
      else if (err instanceof ApiError && err.code === 'assistant_unavailable') setAssistantError(t('assistant_unavailable'))
      else if (err instanceof ApiError && err.code === 'assistant_invalid_response') setAssistantError(t('assistant_invalid'))
      else setAssistantError(errorMessage(err))
    } finally {
      setAssistantLoading(false)
    }
  }

  const suggestions = useMemo<Suggestion[]>(() => {
    const draft = assistantResult?.draft
    if (!draft || assistantResult?.safety.blocked) return []
    const list: Suggestion[] = []
    if (draft.reason) {
      list.push({
        key: 'reason',
        label: t('assistant_apply_reason'),
        value: draft.reason,
        apply: () => update((previous) => ({ ...previous, reason: draft.reason })),
      })
    }
    if (draft.preferences.call_language && callLanguages.includes(draft.preferences.call_language)) {
      list.push({
        key: 'call_language',
        label: t('assistant_apply_call_language'),
        value: draft.preferences.call_language,
        apply: () =>
          update((previous) => ({
            ...previous,
            preferences: { ...previous.preferences, call_language: draft.preferences.call_language },
          })),
      })
    }
    if (draft.requester.full_name) {
      list.push({
        key: 'requester_name',
        label: t('assistant_apply_requester_name'),
        value: draft.requester.full_name,
        apply: () =>
          update((previous) => ({
            ...previous,
            requester: { ...previous.requester, full_name: draft.requester.full_name },
          })),
      })
    }
    if (draft.patient.full_name) {
      list.push({
        key: 'patient_name',
        label: t('assistant_apply_patient_name'),
        value: draft.patient.full_name,
        apply: () =>
          update((previous) => ({
            ...previous,
            patient: { ...previous.patient, full_name: draft.patient.full_name },
          })),
      })
    }
    if (draft.preferences.notes) {
      list.push({
        key: 'notes',
        label: t('assistant_apply_notes'),
        value: draft.preferences.notes,
        apply: () =>
          update((previous) => ({
            ...previous,
            preferences: { ...previous.preferences, notes: draft.preferences.notes ?? '' },
          })),
      })
    }
    if (draft.target.specialty_code && specialtyOptions.some((item) => item.code === draft.target.specialty_code)) {
      list.push({
        key: 'specialty',
        label: t('assistant_apply_specialty'),
        value: draft.target.specialty_code,
        apply: () =>
          update((previous) => ({
            ...previous,
            target: { ...previous.target, specialty_code: draft.target.specialty_code ?? null },
          })),
      })
    }
    const days = (draft.preferences.preferred_days ?? []).filter((day) => (PREFERRED_DAYS as readonly string[]).includes(day))
    if (days.length > 0) {
      list.push({
        key: 'days',
        label: t('assistant_apply_days'),
        value: days.join(', '),
        apply: () =>
          update((previous) => ({
            ...previous,
            preferences: { ...previous.preferences, preferred_days: days },
          })),
      })
    }
    const windows = (draft.preferences.preferred_time_windows ?? []).filter(
      (window) => window.start && window.end && window.start < window.end,
    )
    if (windows.length > 0) {
      list.push({
        key: 'windows',
        label: t('assistant_apply_windows'),
        value: windows.map((window) => `${window.start}–${window.end}`).join(', '),
        apply: () =>
          update((previous) => ({
            ...previous,
            preferences: { ...previous.preferences, preferred_time_windows: windows },
          })),
      })
    }
    return list
  }, [assistantResult, callLanguages, specialtyOptions, t, update])

  async function saveDraft() {
    setError(null)
    const draft = payload()
    if (
      !draft.market_id ||
      !draft.requester.full_name.trim() ||
      !draft.patient.full_name.trim() ||
      !draft.reason.trim() ||
      !draft.preferences.call_language ||
      (draft.target.mode === 'specific_practice' && !draft.target.practice_id)
    ) {
      setError(t('card_required'))
      return
    }
    if (draft.target.mode === 'specific_practice') draft.target.max_credit_spend = 1
    if (draft.preferences.excluded_practice_ids?.length === 0) delete draft.preferences.excluded_practice_ids
    setSaving(true)
    try {
      const saved = card ? await api.updateCallCard(card.id, card.revision, draft) : await api.createCallCard(draft)
      if (onSaved) onSaved(saved)
      else navigate(`/app/call-cards/${encodeURIComponent(saved.id)}`)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'card_changed') setError(t('card_changed'))
      else if (err instanceof ApiError && err.code === 'card_confirmed') setError(t('card_confirmed'))
      else setError(errorMessage(err))
    } finally {
      setSaving(false)
    }
  }

  function addWindow() {
    update((previous) => ({
      ...previous,
      preferences: {
        ...previous.preferences,
        preferred_time_windows: [...(previous.preferences.preferred_time_windows ?? []), { start: '', end: '' }],
      },
    }))
  }

  function updateWindow(index: number, part: 'start' | 'end', value: string) {
    update((previous) => ({
      ...previous,
      preferences: {
        ...previous.preferences,
        preferred_time_windows: (previous.preferences.preferred_time_windows ?? []).map((window, i) =>
          i === index ? { ...window, [part]: value } : window,
        ),
      },
    }))
  }

  function removeWindow(index: number) {
    update((previous) => ({
      ...previous,
      preferences: {
        ...previous.preferences,
        preferred_time_windows: (previous.preferences.preferred_time_windows ?? []).filter((_, i) => i !== index),
      },
    }))
  }

  function toggleDay(day: string) {
    update((previous) => {
      const current = previous.preferences.preferred_days ?? []
      return {
        ...previous,
        preferences: {
          ...previous.preferences,
          preferred_days: current.includes(day) ? current.filter((value) => value !== day) : [...current, day],
        },
      }
    })
  }

  return (
    <div className="card-form-wrap">
      <p role="note" className="notice">
        {t('search_availability')}
      </p>
      {(practice?.synthetic || (mode === 'any_suitable' && directorySynthetic)) && (
        <p className="notice-warning" data-testid="card-synthetic-banner">
          {t('search_synthetic_banner')}
        </p>
      )}
      <p role="note" className="notice-warning">
        {t('not_for_emergencies')}
      </p>
      <form
        className="card-form"
        onSubmit={(event) => {
          event.preventDefault()
          void saveDraft()
        }}
      >
        <fieldset>
          <legend>{t('card_target_mode')}</legend>
          <label>
            <input
              type="radio"
              name="target-mode"
              checked={mode === 'specific_practice'}
              onChange={() => changeMode('specific_practice')}
              disabled={!fields.target.practice_id && !practice}
            />
            {t('card_target_specific')}
          </label>
          <label>
            <input
              type="radio"
              name="target-mode"
              checked={mode === 'any_suitable'}
              onChange={() => changeMode('any_suitable')}
            />
            {t('card_target_any')}
          </label>
        </fieldset>
        <div className="field">
          <label htmlFor="card-market">{t('card_market')}</label>
          <select id="card-market" value={fields.market_id} onChange={(event) => changeMarket(event.target.value)}>
            <option value="">—</option>
            {markets.map((market) => (
              <option key={market.id} value={market.id}>
                {market.city} ({market.id}){market.available ? '' : ' — unavailable'}
              </option>
            ))}
          </select>
        </div>
        {mode === 'specific_practice' && (
          <div className="field">
            <span>{t('card_practice')}</span>
            <p>{practice ? practice.name : t('card_practice_none')}</p>
          </div>
        )}
        <div className="field">
          <label htmlFor="card-specialty">{t('card_specialty')}</label>
          <select
            id="card-specialty"
            value={fields.target.specialty_code ?? ''}
            onChange={(event) =>
              update((previous) => ({
                ...previous,
                target: { ...previous.target, specialty_code: event.target.value || null },
              }))
            }
            disabled={specialtyOptions.length === 0}
          >
            <option value="">{t('card_no_specialty')}</option>
            {specialtyOptions.map((item) => (
              <option key={item.code} value={item.code}>
                {item.label}
              </option>
            ))}
          </select>
        </div>
        {mode === 'any_suitable' && (
          <div className="field">
            <label htmlFor="card-max-spend">{t('card_max_spend')}</label>
            <input
              id="card-max-spend"
              type="number"
              min={1}
              max={maxSpendCap}
              value={fields.target.max_credit_spend}
              onChange={(event) =>
                update((previous) => ({
                  ...previous,
                  target: { ...previous.target, max_credit_spend: Number(event.target.value) || 1 },
                }))
              }
            />
          </div>
        )}
        <div className="field">
          <label htmlFor="card-requester-name">{t('card_requester_name')}</label>
          <input
            id="card-requester-name"
            value={fields.requester.full_name}
            onChange={(event) =>
              update((previous) => ({
                ...previous,
                requester: { ...previous.requester, full_name: event.target.value },
              }))
            }
          />
        </div>
        <div className="field">
          <label htmlFor="card-relationship">{t('card_relationship')}</label>
          <select
            id="card-relationship"
            value={fields.requester.relationship}
            onChange={(event) =>
              update((previous) => ({
                ...previous,
                requester: { ...previous.requester, relationship: event.target.value },
              }))
            }
          >
            {RELATIONSHIPS.map((relationship) => (
              <option key={relationship} value={relationship}>
                {t(RELATIONSHIP_KEYS[relationship])}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label htmlFor="card-patient-name">{t('card_patient_name')}</label>
          <input
            id="card-patient-name"
            value={fields.patient.full_name}
            onChange={(event) =>
              update((previous) => ({
                ...previous,
                patient: { ...previous.patient, full_name: event.target.value },
              }))
            }
          />
        </div>
        <div className="field">
          <label htmlFor="card-patient-dob">{t('card_patient_dob')}</label>
          <input
            id="card-patient-dob"
            type="date"
            value={fields.patient.date_of_birth ?? ''}
            onChange={(event) =>
              update((previous) => ({
                ...previous,
                patient: { ...previous.patient, date_of_birth: event.target.value },
              }))
            }
          />
        </div>
        <div className="field">
          <label htmlFor="card-reason">{t('card_reason')}</label>
          <textarea
            id="card-reason"
            value={fields.reason}
            onChange={(event) => update((previous) => ({ ...previous, reason: event.target.value }))}
          />
        </div>
        <div className="field">
          <label htmlFor="card-call-language">{t('card_call_language')}</label>
          <select
            id="card-call-language"
            value={fields.preferences.call_language}
            onChange={(event) =>
              update((previous) => ({
                ...previous,
                preferences: { ...previous.preferences, call_language: event.target.value },
              }))
            }
            disabled={callLanguages.length === 0}
          >
            <option value="">—</option>
            {callLanguages.map((language) => (
              <option key={language} value={language}>
                {language}
              </option>
            ))}
          </select>
        </div>
        <fieldset>
          <legend>{t('card_preferred_days')}</legend>
          {PREFERRED_DAYS.map((day) => (
            <label key={day}>
              <input
                type="checkbox"
                checked={(fields.preferences.preferred_days ?? []).includes(day)}
                onChange={() => toggleDay(day)}
              />
              {t(DAY_KEYS[day])}
            </label>
          ))}
        </fieldset>
        <fieldset>
          <legend>{t('card_preferred_time_windows')}</legend>
          {(fields.preferences.preferred_time_windows ?? []).map((window, index) => (
            <div className="time-window" key={index}>
              <label>
                {t('card_time_window_start')}
                <input type="time" value={window.start} onChange={(event) => updateWindow(index, 'start', event.target.value)} />
              </label>
              <label>
                {t('card_time_window_end')}
                <input type="time" value={window.end} onChange={(event) => updateWindow(index, 'end', event.target.value)} />
              </label>
              <button type="button" className="link" onClick={() => removeWindow(index)}>
                {t('card_remove_window')}
              </button>
            </div>
          ))}
          <button type="button" className="link" onClick={addWindow}>
            {t('card_add_window')}
          </button>
        </fieldset>
        <div className="field">
          <label htmlFor="card-excluded-ids">{t('card_excluded_ids')}</label>
          <input id="card-excluded-ids" value={excludedInput} onChange={(event) => setExcludedInput(event.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="card-exclusions">{t('card_exclusions')}</label>
          <textarea
            id="card-exclusions"
            value={fields.preferences.exclusions ?? ''}
            onChange={(event) =>
              update((previous) => ({
                ...previous,
                preferences: { ...previous.preferences, exclusions: event.target.value },
              }))
            }
          />
        </div>
        <div className="field">
          <label htmlFor="card-notes">{t('card_notes')}</label>
          <textarea
            id="card-notes"
            value={fields.preferences.notes ?? ''}
            onChange={(event) =>
              update((previous) => ({
                ...previous,
                preferences: { ...previous.preferences, notes: event.target.value },
              }))
            }
          />
        </div>
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        <div className="form-actions">
          <button type="submit" disabled={saving || !phoneReady}>
            {saving ? t('card_saving') : t('card_save')}
          </button>
          <button type="button" className="link" onClick={() => navigate('/app/call-cards')}>
            {t('card_back_to_list')}
          </button>
        </div>
      </form>

      <section className="assistant-panel" aria-labelledby="assistant-heading">
        <h2 id="assistant-heading">{t('assistant_title')}</h2>
        <p>{t('assistant_body')}</p>
        {demoMode && (
          <p className="notice-warning" data-testid="assistant-demo-label">
            {t('assistant_demo_label')}
          </p>
        )}
        <div className="field">
          <label htmlFor="assistant-message">{t('assistant_message')}</label>
          <textarea
            id="assistant-message"
            value={assistantMessage}
            onChange={(event) => setAssistantMessage(event.target.value)}
          />
        </div>
        {assistantError && (
          <p role="alert" className="error">
            {assistantError}
          </p>
        )}
        <button type="button" onClick={() => void collectAssistant()} disabled={assistantLoading || !phoneReady}>
          {assistantLoading ? t('assistant_loading') : t('assistant_button')}
        </button>
        {assistantResult && (
          <div>
            {assistantResult.safety.blocked ? (
              <p role="alert" className="notice-warning">
                {t('assistant_blocked')}
              </p>
            ) : (
              <>
                {assistantResult.follow_up_questions.length > 0 && (
                  <>
                    <h3>{t('assistant_followups')}</h3>
                    <ul>
                      {assistantResult.follow_up_questions.map((question) => (
                        <li key={question}>{question}</li>
                      ))}
                    </ul>
                  </>
                )}
                {suggestions.length === 0 ? (
                  <p>{t('assistant_no_suggestions')}</p>
                ) : (
                  <ul className="suggestion-list">
                    {suggestions.map((suggestion) => (
                      <li key={suggestion.key}>
                        <span>
                          <strong>{suggestion.label}:</strong> {suggestion.value}
                        </span>
                        <button type="button" className="link" onClick={suggestion.apply}>
                          {t('assistant_apply')}
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </>
            )}
          </div>
        )}
      </section>
    </div>
  )
}
