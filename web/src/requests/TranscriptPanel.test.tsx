import { act, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { I18nProvider } from '../i18n'
import type { CallRequestTranscript } from '../types'
import { TranscriptPanel } from './TranscriptPanel'

class FakeEventSource {
  static instances: FakeEventSource[] = []
  readonly url: string
  closed = false
  private listeners = new Map<string, ((event: Event) => void)[]>()

  constructor(url: string) {
    this.url = url
    FakeEventSource.instances.push(this)
  }

  addEventListener(type: string, listener: EventListenerOrEventListenerObject) {
    const callback =
      typeof listener === 'function' ? listener : (event: Event) => listener.handleEvent(event)
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), callback])
  }

  removeEventListener() {}

  close() {
    this.closed = true
  }

  emit(type: string, data?: unknown) {
    const event = { data: data === undefined ? undefined : JSON.stringify(data) } as MessageEvent
    for (const callback of this.listeners.get(type) ?? []) callback(event as unknown as Event)
  }
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function transcriptFixture(overrides: Partial<CallRequestTranscript> = {}): CallRequestTranscript {
  return {
    request_id: 'r1',
    call_language: 'de',
    locale: 'en',
    generated_at: '2026-12-19T09:04:00Z',
    calls: [
      {
        call_id: 'call1',
        candidate_id: 'c1',
        status: 'finished',
        started_at: '2026-12-19T09:02:00Z',
        finished_at: '2026-12-19T09:04:00Z',
        transcript_incomplete: false,
      },
    ],
    segments: [
      {
        id: 's1',
        call_id: 'call1',
        seq: 1,
        speaker: 'assistant',
        original_text: 'Guten Tag, ich bin der KI-Assistent.',
        original_language: 'de',
        translation_state: 'ready',
        translated_text: 'Good day, I am the AI assistant.',
        translated_language: 'en',
        occurred_at: '2026-12-19T09:02:01Z',
      },
      {
        id: 's2',
        call_id: 'call1',
        seq: 2,
        speaker: 'practice',
        original_text: 'Einen Moment bitte.',
        original_language: 'de',
        translation_state: 'pending',
        occurred_at: '2026-12-19T09:02:04Z',
      },
      {
        id: 's3',
        call_id: 'call1',
        seq: 3,
        speaker: 'assistant',
        original_text: 'Ich möchte einen Termin vereinbaren.',
        original_language: 'de',
        translation_state: 'failed',
        occurred_at: '2026-12-19T09:02:08Z',
      },
      {
        id: 's4',
        call_id: 'call1',
        seq: 4,
        speaker: 'practice',
        original_text: 'Pas de traduction disponible.',
        original_language: 'fr',
        translation_state: 'unavailable',
        occurred_at: '2026-12-19T09:02:10Z',
      },
      {
        id: 's5',
        call_id: 'call1',
        seq: 5,
        speaker: 'assistant',
        original_text: 'Auf Wiederhören.',
        original_language: 'de',
        translation_state: 'not_needed',
        occurred_at: '2026-12-19T09:02:12Z',
      },
    ],
    next_seq: 5,
    ...overrides,
  }
}

function installFetch(snapshot: CallRequestTranscript) {
  const fetchMock = vi.fn(async () => json(snapshot))
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderPanel() {
  return render(
    <I18nProvider serverLocales={[{ code: 'en', dir: 'ltr', reviewed: true }]}>
      <TranscriptPanel requestId="r1" />
    </I18nProvider>,
  )
}

beforeEach(() => {
  FakeEventSource.instances = []
  vi.stubGlobal('EventSource', FakeEventSource)
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.clear()
  window.sessionStorage.clear()
  window.history.replaceState({}, '', '/')
  document.documentElement.dir = 'ltr'
})

describe('TranscriptPanel', () => {
  it('shows labelled originals and machine translation states with accessible semantics', async () => {
    installFetch(transcriptFixture())
    renderPanel()
    expect(await screen.findByText('Guten Tag, ich bin der KI-Assistent.')).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Live transcript' })).toBeInTheDocument()
    expect(screen.getAllByText('Machine translation')).toHaveLength(1)
    expect(screen.getByText('Good day, I am the AI assistant.')).toBeInTheDocument()
    expect(screen.getByText('Translation pending…')).toBeInTheDocument()
    expect(screen.getByText('Machine translation failed; the original is shown.')).toBeInTheDocument()
    expect(screen.getByText('Machine translation is unavailable; the original is shown.')).toBeInTheDocument()
    expect(screen.getByText('No translation needed (same language).')).toBeInTheDocument()
    expect(screen.getAllByRole('heading', { name: /Assistant|Practice/ })).toHaveLength(5)
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1))
    expect(FakeEventSource.instances[0].url).toBe('/api/v1/call-requests/r1/transcript/stream')
  })

  it('merges live segment and translation events without duplicates and refreshes from a reconnect snapshot', async () => {
    installFetch(transcriptFixture({ segments: [], next_seq: 0 }))
    renderPanel()
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1))
    const source = FakeEventSource.instances[0]
    act(() => {
      source.emit('snapshot', transcriptFixture({ segments: [], next_seq: 0 }))
      source.emit('segment', {
        id: 's1',
        call_id: 'call1',
        seq: 1,
        speaker: 'assistant',
        original_text: 'Guten Tag.',
        original_language: 'de',
        translation_state: 'pending',
        occurred_at: '2026-12-19T09:02:01Z',
      })
      source.emit('segment', {
        id: 's2',
        call_id: 'call1',
        seq: 2,
        speaker: 'practice',
        original_text: 'Einen Moment.',
        original_language: 'de',
        translation_state: 'pending',
        occurred_at: '2026-12-19T09:02:02Z',
      })
      source.emit('translation', {
        segment_id: 's1',
        translation_state: 'ready',
        translated_text: 'Good day.',
        translated_language: 'en',
      })
    })
    expect(await screen.findByText('Good day.')).toBeInTheDocument()
    expect(screen.getByText('Guten Tag.')).toBeInTheDocument()
    expect(screen.getByText('Einen Moment.')).toBeInTheDocument()
    expect(screen.getAllByText('Guten Tag.')).toHaveLength(1)
    expect(screen.getAllByText(/\(same language\)|Translation pending/)).toHaveLength(1)

    // A reconnect snapshot is authoritative and replaces the segment list.
    act(() => {
      source.emit('snapshot', transcriptFixture({
        segments: [{
          id: 's1',
          call_id: 'call1',
          seq: 1,
          speaker: 'assistant',
          original_text: 'Guten Tag.',
          original_language: 'de',
          translation_state: 'ready',
          translated_text: 'Good day.',
          translated_language: 'en',
          occurred_at: '2026-12-19T09:02:01Z',
        }],
        next_seq: 1,
      }))
    })
    await waitFor(() => expect(screen.queryByText('Einen Moment.')).not.toBeInTheDocument())
    expect(screen.getAllByText('Guten Tag.')).toHaveLength(1)
    expect(screen.getByText('Good day.')).toBeInTheDocument()
  })

  it('buffers an early translation event and never downgrades a ready segment to pending', async () => {
    installFetch(transcriptFixture({ segments: [], next_seq: 0 }))
    renderPanel()
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1))
    const source = FakeEventSource.instances[0]
    act(() => {
      source.emit('snapshot', transcriptFixture({ segments: [], next_seq: 0 }))
      // The worker's translation event reaches the client before the original segment.
      source.emit('translation', {
        segment_id: 's1',
        translation_state: 'ready',
        translated_text: 'Good day.',
        translated_language: 'en',
      })
      source.emit('segment', {
        id: 's1',
        call_id: 'call1',
        seq: 1,
        speaker: 'assistant',
        original_text: 'Guten Tag.',
        original_language: 'de',
        translation_state: 'pending',
        occurred_at: '2026-12-19T09:02:01Z',
      })
    })
    expect(await screen.findByText('Good day.')).toBeInTheDocument()
    expect(screen.getByText('Guten Tag.')).toBeInTheDocument()
    expect(screen.queryByText('Translation pending…')).not.toBeInTheDocument()
  })

  it('does not let a stale pending segment overwrite a snapshot-ready translation', async () => {
    installFetch(transcriptFixture({ segments: [transcriptFixture().segments[0]], next_seq: 1 }))
    renderPanel()
    expect(await screen.findByText('Good day, I am the AI assistant.')).toBeInTheDocument()
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1))
    const source = FakeEventSource.instances[0]
    act(() => {
      source.emit('segment', {
        id: 's1',
        call_id: 'call1',
        seq: 1,
        speaker: 'assistant',
        original_text: 'Guten Tag, ich bin der KI-Assistent.',
        original_language: 'de',
        translation_state: 'pending',
        occurred_at: '2026-12-19T09:02:01Z',
      })
    })
    await waitFor(() => expect(screen.getByText('Good day, I am the AI assistant.')).toBeInTheDocument())
    expect(screen.queryByText('Translation pending…')).not.toBeInTheDocument()
  })

  it('shows incomplete and overrun notices and ends the stream on the terminal event', async () => {
    installFetch(transcriptFixture({ calls: transcriptFixture().calls.map((call) => ({ ...call, transcript_incomplete: true })) }))
    renderPanel()
    expect(await screen.findByText(/transcript may be incomplete/)).toBeInTheDocument()
    await waitFor(() => expect(FakeEventSource.instances).toHaveLength(1))
    const source = FakeEventSource.instances[0]
    act(() => source.emit('error', { code: 'overrun' }))
    expect(await screen.findByText(/Live updates were interrupted/)).toBeInTheDocument()
    act(() => source.emit('end', { request_id: 'r1' }))
    expect(await screen.findByText('Transcript stream ended.')).toBeInTheDocument()
    expect(source.closed).toBe(true)
  })

  it('shows disabled and unconsented transcript states without opening a stream', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json({ error: { code: 'transcript_unavailable', message: 'no' } }, 503)))
    const first = renderPanel()
    expect(await screen.findByText('The transcript is not available for this request.')).toBeInTheDocument()
    expect(FakeEventSource.instances).toHaveLength(0)
    first.unmount()

    vi.stubGlobal('fetch', vi.fn(async () => json({ error: { code: 'transcript_not_consented', message: 'no' } }, 403)))
    renderPanel()
    expect(await screen.findByText(/requires recorded call and transcript consent/)).toBeInTheDocument()
    expect(FakeEventSource.instances).toHaveLength(0)
  })

  it('keeps transcript text out of the URL and browser storage and supports RTL text', async () => {
    const secret = 'Synthetic vertraulicher Befund'
    installFetch(transcriptFixture({
      segments: [{
        id: 's1',
        call_id: 'call1',
        seq: 1,
        speaker: 'practice',
        original_text: secret,
        original_language: 'de',
        translation_state: 'not_needed',
        occurred_at: '2026-12-19T09:02:01Z',
      }],
    }))
    renderPanel()
    expect(await screen.findByText(secret)).toBeInTheDocument()
    const stored = `${JSON.stringify({ ...window.localStorage })}${JSON.stringify({ ...window.sessionStorage })}`
    expect(window.location.href).not.toContain(secret)
    expect(stored).not.toContain(secret)

    act(() => sourceElement(document).setAttribute('dir', 'rtl'))
    const text = screen.getByText(secret)
    expect(text).toHaveAttribute('dir', 'auto')
    expect(text).toHaveAttribute('lang', 'de')
    expect(document.documentElement.dir).toBe('rtl')
  })

  it('offers a keyboard-reachable retry when loading fails', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json({ error: { code: 'boom', message: 'failed' } }, 500)))
    renderPanel()
    const retry = await screen.findByRole('button', { name: 'Try again' })
    retry.focus()
    expect(retry).toHaveFocus()
  })
})

function sourceElement(doc: Document): HTMLElement {
  return doc.documentElement
}
