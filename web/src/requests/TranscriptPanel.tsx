import { useCallback, useEffect, useState } from 'react'

import { api, ApiError } from '../api'
import { useI18n } from '../i18n'
import type { CallRequestTranscript, CallTranscriptSegment } from '../types'

type LoadState = 'loading' | 'ready' | 'unavailable' | 'not_consented' | 'error'
type StreamState = 'connecting' | 'live' | 'error' | 'ended'

interface TranslationEvent {
  segment_id: string
  translation_state: string
  translated_text?: string | null
  translated_language?: string | null
}

function sorted(transcript: CallRequestTranscript): CallRequestTranscript {
  return {
    ...transcript,
    segments: [...transcript.segments].sort((a, b) => a.seq - b.seq),
  }
}

function upsertSegment(transcript: CallRequestTranscript, segment: CallTranscriptSegment): CallRequestTranscript {
  const byID = new Map(transcript.segments.map((item) => [item.id, item]))
  byID.set(segment.id, segment)
  return sorted({ ...transcript, segments: [...byID.values()] })
}

function applyTranslation(transcript: CallRequestTranscript, event: TranslationEvent): CallRequestTranscript {
  return {
    ...transcript,
    segments: transcript.segments.map((segment) =>
      segment.id === event.segment_id
        ? {
            ...segment,
            translation_state: event.translation_state,
            translated_text: event.translated_text ?? null,
            translated_language: event.translated_language ?? null,
          }
        : segment,
    ),
  }
}

function parseData<T>(event: Event): T | null {
  const data = (event as MessageEvent<string>).data
  if (typeof data !== 'string') return null
  try {
    return JSON.parse(data) as T
  } catch {
    return null
  }
}

/**
 * Owner-only live transcript panel. It never writes text to URLs, storage or analytics;
 * the server snapshot is authoritative on every reconnect.
 */
export function TranscriptPanel({ requestId }: { requestId: string }) {
  const { t, formatDateTime } = useI18n()
  const [transcript, setTranscript] = useState<CallRequestTranscript | null>(null)
  const [loadState, setLoadState] = useState<LoadState>('loading')
  const [streamState, setStreamState] = useState<StreamState>('connecting')
  const [notice, setNotice] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoadState('loading')
    setNotice(null)
    try {
      const next = await api.getCallRequestTranscript(requestId)
      setTranscript(sorted(next))
      setLoadState('ready')
      setStreamState('connecting')
    } catch (err) {
      if (err instanceof ApiError && err.code === 'transcript_unavailable') {
        setLoadState('unavailable')
      } else if (err instanceof ApiError && err.code === 'transcript_not_consented') {
        setLoadState('not_consented')
      } else {
        setLoadState('error')
      }
      setTranscript(null)
    }
  }, [requestId])

  useEffect(() => {
    void load()
  }, [load])

  useEffect(() => {
    if (loadState !== 'ready' || !transcript || typeof EventSource === 'undefined') return
    const source = new EventSource(api.callRequestTranscriptStreamURL(requestId))
    setStreamState('connecting')

    const handleSnapshot = (event: Event) => {
      const next = parseData<CallRequestTranscript>(event)
      if (!next || !Array.isArray(next.segments)) return
      setTranscript(sorted(next))
      setStreamState('live')
      setNotice(null)
    }
    const handleSegment = (event: Event) => {
      const segment = parseData<CallTranscriptSegment>(event)
      if (!segment || !segment.id) return
      setTranscript((current) => (current ? upsertSegment(current, segment) : current))
      setStreamState('live')
    }
    const handleTranslation = (event: Event) => {
      const update = parseData<TranslationEvent>(event)
      if (!update || !update.segment_id) return
      setTranscript((current) => (current ? applyTranslation(current, update) : current))
      setStreamState('live')
    }
    const handleEnd = () => {
      setStreamState('ended')
      source.close()
    }
    const handleOpen = () => {
      setStreamState((state) => (state === 'ended' ? state : 'live'))
    }
    const handleError = (event: Event) => {
      const payload = parseData<{ code?: string }>(event)
      if (payload?.code === 'overrun') setNotice(t('transcript_stream_overrun'))
      setStreamState((state) => (state === 'ended' ? state : 'error'))
    }

    source.addEventListener('snapshot', handleSnapshot)
    source.addEventListener('segment', handleSegment)
    source.addEventListener('translation', handleTranslation)
    source.addEventListener('end', handleEnd)
    source.addEventListener('open', handleOpen)
    source.addEventListener('error', handleError)
    return () => source.close()
  }, [loadState, transcript?.request_id, requestId, t])

  const streamLabel =
    streamState === 'live'
      ? t('transcript_stream_live')
      : streamState === 'ended'
        ? t('transcript_stream_ended')
        : streamState === 'error'
          ? t('transcript_stream_error')
          : t('transcript_stream_connecting')

  const anyIncomplete = transcript?.calls.some((call) => call.transcript_incomplete) ?? false

  function translationStateLabel(state: string): string {
    switch (state) {
      case 'not_needed':
        return t('transcript_state_not_needed')
      case 'pending':
        return t('transcript_state_pending')
      case 'failed':
        return t('transcript_state_failed')
      default:
        return t('transcript_state_unavailable')
    }
  }

  return (
    <section aria-labelledby="request-transcript-heading" data-testid="transcript-panel">
      <h2 id="request-transcript-heading">{t('transcript_title')}</h2>
      <p role="note">{t('transcript_only_final')}</p>
      {loadState === 'ready' && (
        <p className="stream" role="status" aria-live="polite" data-testid="transcript-stream-state">
          {streamLabel}
        </p>
      )}
      {notice && (
        <p role="note" className="notice-warning">
          {notice}
        </p>
      )}
      {loadState === 'loading' && <p>{t('transcript_loading')}</p>}
      {loadState === 'unavailable' && (
        <p role="note" className="notice">
          {t('transcript_unavailable')}
        </p>
      )}
      {loadState === 'not_consented' && (
        <p role="note" className="notice">
          {t('transcript_not_consented')}
        </p>
      )}
      {loadState === 'error' && (
        <div>
          <p role="alert" className="error">
            {t('transcript_error')}
          </p>
          <button type="button" onClick={() => void load()}>
            {t('try_again')}
          </button>
        </div>
      )}
      {loadState === 'ready' && transcript && (
        <>
          {anyIncomplete && (
            <p role="note" className="notice-warning">
              {t('transcript_incomplete')}
            </p>
          )}
          {transcript.segments.length === 0 ? (
            <p>{t('transcript_empty')}</p>
          ) : (
            <ol className="transcript-list">
              {transcript.segments.map((segment) => (
                <li className="transcript-segment" key={segment.id} data-testid={`transcript-segment-${segment.id}`}>
                  <h3>
                    {segment.speaker === 'assistant'
                      ? t('transcript_speaker_assistant')
                      : t('transcript_speaker_practice')}
                    <span className="muted transcript-meta"> {formatDateTime(segment.occurred_at)}</span>
                  </h3>
                  <p className="transcript-label">{t('transcript_original')}</p>
                  <p className="transcript-text" lang={segment.original_language} dir="auto">
                    {segment.original_text}
                  </p>
                  {segment.translation_state === 'ready' && segment.translated_text && (
                    <div className="transcript-translation">
                      <p className="transcript-label">
                        {t('transcript_translation')}
                        {segment.translated_language && (
                          <span className="muted transcript-meta"> {segment.translated_language}</span>
                        )}
                      </p>
                      <p className="transcript-text" lang={segment.translated_language ?? undefined} dir="auto">
                        {segment.translated_text}
                      </p>
                    </div>
                  )}
                  {segment.translation_state !== 'ready' && (
                    <p className="muted transcript-state">{translationStateLabel(segment.translation_state)}</p>
                  )}
                </li>
              ))}
            </ol>
          )}
        </>
      )}
    </section>
  )
}
