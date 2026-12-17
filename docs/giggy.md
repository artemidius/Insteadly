# Giggy adapters — TTS, STT, integration, and live-protocol fixes

Stage 1 adds a text-to-speech adapter for Giggy's REST synthesis. It implements the unchanged
`ports.TextToSpeech` / `ports.SpeechStream` ports and produces the canonical **PCM16
little-endian, mono, 16 kHz** stream (640 bytes = 20 ms per frame). No Giggy wire format
crosses a port boundary. Stage 6 makes the synthesis mode configurable: `fast` (default; a
303 redirect to a signed MP3 decoded with the pure-Go `go-mp3` decoder) or `streaming`
(progressive 24 kHz PCM). Both modes converge on the same canonical conversion pipeline.

```
internal/adapters/tts/giggy/   REST fast/streaming synthesis, int16 24→16 kHz conversion
internal/adapters/stt/giggy/   live WebSocket transcription + batch raw-WAV, WAV wrapping
```

Stage 2 adds the matching speech-to-text adapter behind the unchanged
`ports.SpeechToText` / `ports.TranscriptionStream` ports. It is selected with
`INSTEADLY_STT_PROVIDER=giggy`; no STT-specific env var is required. Stage 3 proves
swapability with fake-server integration tests and adds the gated live smoke below.

Stage 4 fixes the protocol mismatches found by the gated live smoke: TTS now uses the working
REST `mode=streaming` path (`POST /v1/text-to-speech`, raw 24 kHz `audio/pcm`) instead of the
text-input WebSocket, which the live API answers with 503; the STT handshake tolerates
`generation_updated` frames before `ready`; and the default voice is the confirmed German voice
(`Adler B.`). Stage 6 adds the fast TTS path and moves the batch STT path to `mode=fast`; both
use the same ports and buffered-at-`Close` flow.

## Configuration

All settings use the `INSTEADLY_GIGGY_*` prefix. Precedence is process environment > `.env` >
defaults; unknown `INSTEADLY_*` names are a startup error. The app reads **only**
`INSTEADLY_GIGGY_API_KEY` — the unprefixed `GIGGY_API_KEY` in `.env` is ignored by the app and
must be mirrored by the operator:

```bash
export INSTEADLY_GIGGY_API_KEY="$GIGGY_API_KEY"
```

| Variable | Default | Notes |
|---|---|---|
| `INSTEADLY_GIGGY_API_KEY` | — | **secret**; required when `tts.provider=giggy` or `stt.provider=giggy` |
| `INSTEADLY_GIGGY_API_BASE_URL` | `https://api.giggy.ai` | absolute **https** origin, no path/query/fragment |
| `INSTEADLY_GIGGY_TTS_VOICE` | `912cc55b-d819-5eda-9d89-df2ec59bb565` | Giggy voice UUID, `Adler B.` (confirmed in the live voice list) |
| `INSTEADLY_GIGGY_TTS_MODE` | `fast` | `fast` (signed-MP3, default) or `streaming` (progressive PCM); compared verbatim |

There is no STT mode knob: `TranscribeFile` always uses `mode=fast`.

Select the TTS provider with `INSTEADLY_TTS_PROVIDER=giggy` and the STT provider with
`INSTEADLY_STT_PROVIDER=giggy`; both reuse the key and base URL above. A per-call
`SpeakOptions.Voice` overrides the configured default voice; the voice is not format-validated
in config (a bad id surfaces as a provider error at synthesis time, i.e. at `Close`, exactly
like the Mistral adapter).

## Endpoint and authentication

Production base URL `https://api.giggy.ai`. The speech endpoints authenticate with the
`xi-api-key` header, **not** `Authorization: Bearer` (Bearer is only for the OpenAI/Vapi
compatibility endpoints). The key never appears in a URL.

| Capability | Endpoint |
|---|---|
| Fast TTS | `POST /v1/text-to-speech` with `voice_id`, `mode:"fast"`, `output_format:"mp3_24000_160"` → `303` signed MP3 URL |
| Streaming TTS | `POST /v1/text-to-speech` with `voice_id`, `mode:"streaming"`, `output_format:"pcm_24000"` |
| Live STT | `wss://api.giggy.ai/v1/audio/transcriptions` |
| Batch STT | `POST /v1/audio/transcriptions?mode=fast` → `GET /v1/generations/{uuid}` → signed `result.url` |

`New` validates the configuration and performs no network I/O. TTS `Speak` also performs no
network I/O; it resolves the voice and starts the session reader, and the synthesis request is
issued by `Close` (see "Port behaviour").

## Wire protocol (TTS)

The mode is `INSTEADLY_GIGGY_TTS_MODE` (config; adapter `Config.Mode`): `fast` uses
`output_format:"mp3_24000_160"`, `streaming` uses `output_format:"pcm_24000"`. Request:

```
POST {base}/v1/text-to-speech
xi-api-key: <key>
Content-Type: application/json

{"text":"<accumulated text>","voice_id":"<voice>","mode":"fast","output_format":"mp3_24000_160"}
```

The whole accumulated segment text is sent in one body at `Close`; there are no per-delta text
frames and no WebSocket. The voice travels in the JSON body, never in the URL.

**Streaming** (`mode:"streaming"`): success is HTTP **200** with
`Content-Type: audio/pcm;rate=24000;channels=1;bits=16`; the body is **raw little-endian int16
mono 24 kHz PCM** streamed progressively (chunked). Its length is unknown, so the adapter loops
`resp.Body.Read` until `io.EOF` and never trusts `Content-Length`. EOF is terminal: there is no
`isFinal`, no base64, and no JSON audio frames.

**Fast** (`mode:"fast"`): success is HTTP **303 See Other** whose `Location` is a short-lived
signed absolute `https` MP3 URL (mono 24 kHz, 160 kbps). The adapter stops automatic redirects
on the POST and issues a separate `GET Location` with a fresh, empty request header; neither
`xi-api-key` nor `Authorization` is ever forwarded to the artifact host. Fast MP3 is the
complete artifact, not a progressive stream, so audio still arrives only after synthesis (the
synthesis request remains issued at `Close`). `pcm_*` is rejected outside `streaming` (422).

Any non-2xx response is decoded into the existing safe `APIError` (status + type/code/param +
`Retry-After`), with no response text retained; both the native
`{"detail":{"code":…,"message":…}}` and the OpenAI-compatible `{"error":{…}}` shapes are
accepted. Error mapping for the fast handshake:

| Hop | Result |
|---|---|
| fast POST 303 with an absolute http(s) `Location` | proceed to the keyless GET |
| fast POST 303 with a missing/invalid/non-http(s) `Location` | `ProtocolError{"missing redirect location"}` |
| fast POST 200 | `ProtocolError{"unexpected 200 in fast mode"}` |
| fast POST other non-2xx | `APIError` |
| fast GET 200 | decode the MP3 |
| fast GET non-2xx | `APIError` |
| streaming POST 200 | stream the PCM body (unchanged) |
| streaming POST 303 | `ProtocolError{"unexpected redirect in streaming mode"}` |
| streaming POST other non-2xx | `APIError` |
| fast decode bad MP3 / oversize / sample rate ≠ 24000 | `ProtocolError` (codes below) |

## Audio conversion

Giggy's `pcm_24000` output is **signed 16-bit little-endian, mono, 24 kHz** (int16). The raw body
bytes feed `decodeInt16LE` directly (the earlier base64 step is gone). The pipeline is:

```
int16 LE 24 kHz → float64 → 15-tap Hamming-windowed sinc low-pass (7.2 kHz)
→ 3:2 polyphase 24→16 kHz decimation → int16 LE 16 kHz → 640-byte frames
```

The conversion code (resampler, framer, int16 encoder) is copied from the Mistral TTS
adapter; only the decoder differs (`decodeInt16LE`, rejecting an odd byte count). The body is
read in ~8 KiB chunks; a trailing odd byte is carried across reads so a network chunk boundary
never splits a sample, while an odd **total** body is a `ProtocolError`. Filter state, phase,
and history persist across reads; the tail is flushed on EOF and a residual frame is
zero-padded to exactly 640 bytes. Every `Audio()` value has `len == 640`.

Fast mode decodes the complete MP3 before conversion, bounded at 8 MiB (oversize →
`ProtocolError{"audio too large"}`), using the pure-Go `github.com/hajimehoshi/go-mp3` decoder.
The sample rate comes from the first frame and must be 24 kHz (otherwise
`ProtocolError{"unexpected sample rate"}`). `go-mp3` always emits stereo 16-bit little-endian
(4 bytes per sample, `L==R` for mono sources), so the adapter takes the **left** channel,
normalizes by 32768, and feeds the same resampler/framer. A malformed MP3, a non-4-byte read
remainder, or a decoder error is `ProtocolError{"malformed audio"}`. The MP3 fixture and its
generator command are in `internal/adapters/tts/giggy/testdata/README.md`.

## Port behaviour

- `Speak` resolves the voice and starts a reader goroutine that blocks on an internal close
  signal. It performs **no network I/O** and no longer fails at open: a bad voice, a 5xx, or a
  connection failure surfaces at `Close`.
- `FeedText` validates UTF-8, caps each delta at 64 KiB and the session at Giggy's documented
  8,000-character text buffer, then appends to a mutex-guarded in-memory buffer. Empty text is
  a no-op. After `Close`, `Abort`, or a terminal failure it returns `ErrStreamClosed` or the
  stored error. There is no writer goroutine or text channel.
- `Close` is idempotent: it marks feed closed, wakes the reader, builds the JSON body, POSTs
  it, then follows the selected mode (streaming: checks the status and streams the PCM body;
  fast: requires the 303, performs the keyless artifact GET, and decodes the MP3). Non-2xx →
  stored `APIError`; protocol violations → stored `ProtocolError`. It flushes the resampler
  tail and closes `Audio()`. `Close` waits for the reader bounded by `ctx` and a 30 s
  final-drain limit, then returns the stored error. Concurrent callers share one result.
- `Abort` is the explicit non-flushing stop for barge-in/hold: it marks the feed closed and
  cancels the session. If called before `Close`, the reader never POSTs; if called during body
  streaming or the fast artifact GET, the in-flight request/read is cancelled and partial
  audio is discarded without a flush. It waits (bounded by `ctx`) for `Audio` to close, is idempotent, and is safe before,
  during, or after `Close`.
- `Audio()` is the canonical PCM16 16 kHz 640-byte chunk channel, closed only by the reader
  goroutine. Chunks already returned to a caller remain the caller's to discard.

The buffering request matches the existing caller flow: the agent feeds the whole segment text
in one `FeedText`, starts draining `Audio()`, then calls `Close` (`agent/speak.go play()`), so no
agent change is needed. Audio is therefore emitted after `Close`, not incrementally during
`FeedText`.

No automatic retries, reconnects, or fallbacks: a dial or synthesis failure surfaces as an
error. `APIError.Temporary()` (429/5xx) and `RetryDelay()` remain classification only for a
future core retry policy.

## STT (stage 2)

`internal/adapters/stt/giggy` implements the unchanged `ports.SpeechToText` /
`ports.TranscriptionStream`. `New` validates the configuration and performs no network I/O.
`Hints` are ignored on both paths (Giggy's live `start` accepts no hints field and rejects
unknown fields). `BatchOptions.Timestamps` and `BatchOptions.Diarization` are accepted and
ignored, and `domain.Transcript.Segments` is always non-nil and empty: Giggy has no
segments, word timestamps, speaker labels, or confidence. Empty batch `text` is a valid
transcript meaning no speech.

Giggy's language allowlist has 27 codes: `ar yue zh cs nl en fil fr de el hi hu id it ja ko
ms fa pl pt ro ru es sv th tr vi`. The adapter matches the lowercased primary BCP-47 subtag
against that list (so `yue` and `fil` work where a generic two-letter rule would fail);
unknown codes are rejected before any dial or request. Empty means autodetect.

### Live WebSocket

1. Dial `wss://api.giggy.ai/v1/audio/transcriptions` with the `xi-api-key` upgrade header and
   send:
   ```json
   {"type":"start","format":"raw","encoding":"LINEAR16","sampleRateHz":16000,"interimResults":true,"language":"de","options":{"endpointing":"external"}}
   ```
   (`language` is present only when set). `endpointing=external` keeps turn control in the
   core.
2. Read `generation_created` (the admitted UUID is `generation_uuid` or
   `generation.generation_uuid`) and then tolerate benign frames until `ready`: the live order
   is `generation_updated(status:"queued")` → `generation_updated(status:"processing")` →
   `ready(attempt, sampleRateHz, generation_uuid)`. `generation_updated` (any status) and other
   unknown frames are logged at debug and skipped; any skipped frame that carries a generation
   UUID must match the admitted one or the handshake fails with
   `ProtocolError{"generation uuid mismatch"}`. `ready` is validated (`generation_uuid` match,
   `sampleRateHz` 0 or 16000). A `transcription`, `final`, `error`, or `credits_*` event before
   `ready` is a `ProtocolError`.
3. Send headerless binary mono LINEAR16 16 kHz frames: the raw canonical `chunk.Data`, with
   no base64 and no resampling.
4. On `Close`, the writer drains queued audio and sends `{"type":"stop"}` exactly once.
5. Reader state machine:
   - `transcription`: require the admitted `generation_uuid`, `attempt` equal to `ready`'s
     attempt, an integer `sequence` strictly greater than the previous one, and
     `replace=true`; the cumulative text is `alternatives[0].transcript`. Non-final events
     emit cumulative `{Final:false}` previews (they replace, never append).
   - `input_complete` marks input complete and is required before any final.
   - A final (`transcription` with `is_final:true`, or a terminal `final` event) is published
     only after `input_complete`; the adapter emits exactly one `{Final:true}` and closes its
     side immediately. A final before `input_complete` is a `ProtocolError` and is never
     published.
   - `error` (code from `error.code`, else top-level `code`) and `credits_low` /
     `credits_exhausted` become a `ProtocolError`; provider message text is not retained.
   - A close or read error without `input_complete` + final is
     `ProtocolError{"final transcript missing"}`; unknown event types are logged and ignored
     (including `generation_updated` after `ready`).
   - Closing unfinished live input cancels it; the adapter never reconnects or replays
     ambiguous PCM. `Close` is bounded by its context and a final-drain limit.

The exact event field names above were pinned to the locked Node reference client
(`https://giggy.ai/examples/live-stt.zip`) and its protocol fences; the Stage 3 gated live
smoke confirmed them against the production service, and Stage 4 added the
`generation_updated`-before-`ready` tolerance it exposed.

### Batch (mode=fast)

1. Read canonical PCM (≤ 64 MiB), reject empty or odd byte counts, and wrap it in the
   44-byte RIFF/WAVE PCM16 mono 16 kHz header.
2. `POST /v1/audio/transcriptions?mode=fast[&language=<code>]` with
   `Content-Type: audio/wav` and `xi-api-key`. `mode=fast` is a fixed constant (no config
   knob). Fast and Batch share the 202 → poll `GET /v1/generations/{uuid}` → signed
   `result.url` → keyless text fetch flow, confirmed against the OpenAPI; Fast is faster and
   lower-latency. The multipart OpenAI-compatible shape is deliberately not used.
3. Expect HTTP 202 with `generation.generation_uuid`; a non-202 is an `APIError`, and a
   missing UUID is a `ProtocolError`.
4. Poll `GET /v1/generations/{uuid}` with `xi-api-key`: the first poll is immediate, later
   polls back off, `Retry-After` is honored on 429, and the loop is bounded by `ctx`. A
   `failed` generation returns its `error_code`; a timeout is never permission to resubmit.
5. On `completed`, fetch `generation.result.url` **without** the API key (it is a signed
   artifact URL) and map its `text` to `domain.Transcript{Text, Segments: []}`.

## Tests

TTS tests use loopback `httptest` HTTP servers that record each synthesis request; there is
**no** real Giggy traffic and no `.env` read. The streaming suite pins `Mode:"streaming"` and
covers the POST path `/v1/text-to-speech`, `xi-api-key` (never `Authorization`), the JSON body
(`text`, `voice_id`, `mode:"streaming"`, `output_format:"pcm_24000"`), default vs override
voice, no I/O at `Speak`, one request at `Close`, concatenated `FeedText` equivalence, the
full text→640-byte-frame flow, chunked-body reassembly across odd reads, int16 (not float32)
decoding, an odd-byte body as a `ProtocolError`, non-2xx `detail`/`error` decoding, close
context deadline, connect failure at `Close`, `FeedText` validation, non-flushing `Abort` (no
POST before `Close`, cancellation during the body), and the close/abort/feed races under
`-race`.

The fast suite uses `Mode:"fast"` (and checks that an empty mode resolves to fast) against a
303 → signed-MP3 loopback fake. It asserts the JSON body (`mode:"fast"`,
`output_format:"mp3_24000_160"`), that the artifact `GET` carries no `xi-api-key` or
`Authorization`, the full text→640-byte non-silent frame flow, every mapped failure
(`unexpected 200 in fast mode`, `missing redirect location`, artifact non-2xx `APIError`,
oversize, unexpected sample rate, malformed MP3), non-flushing `Abort` during the GET, and
mode validation in `New`. The committed fixture `testdata/fast_mono_24k.mp3` (generated once
with ffmpeg/lame at development time, never at test/runtime) is also decoded directly to
assert 24 kHz, stereo 4-byte samples with `L==R`, and a decoded duration within 10% of the
source duration.

STT tests also use loopback `httptest` WebSocket and HTTP servers, with no real Giggy traffic
and no `.env` read. They cover dial path/query/auth (`xi-api-key`, never `Authorization`),
the `start` shape and optional language, handshake ordering (including
`generation_updated(queued/processing)` tolerated before `ready` and a
`generation_updated` UUID mismatch rejected), binary headerless frames, the `stop`-after-drain
sequence, cumulative previews, the `input_complete` gate with exactly one final,
UUID/attempt/sequence fences, provider and credit errors, close without a final, `Feed`
validation and drop-oldest backpressure, the close/feed race under `-race`, dial failure (no
fallback), raw-WAV batch requests with `mode=fast` and 202 → poll → `result.url` and a key-less
artifact fetch,
failed/backoff polling, malformed-input rejection, the language allowlist, and the 44-byte WAV
header.

## Integration & swapability test

`internal/app/giggy_integration_test.go` runs the real `ttsgiggy` + `sttgiggy` adapters through
the real `agent` + `runner` core against in-repo loopback fake Giggy servers (a REST HTTP TTS
handler and a live STT WebSocket), with fake telephony and a hand-rolled booked dialogue. The
default harness leaves the TTS mode unset (fast) and the fake answers with a 303 to a signed
MP3 served from the committed fixture. It proves the full chain caller canonical audio → Giggy
live STT final → dialogue → Giggy REST fast TTS → canonical outbound audio → booked/finished,
and asserts both adapters' `xi-api-key` auth (never `Authorization`), the TTS POST
`/v1/text-to-speech` path and body (`text`, `voice_id`, `mode:"fast"`,
`output_format:"mp3_24000_160"`), that each artifact GET is keyless, the STT handshake with
`generation_updated` before `ready`, headerless binary STT frames with exactly one `stop`, the
partial → `input_complete` → final ordering with the `attempt`/`sequence`/`replace` fences,
640-byte non-silent outbound frames, one hangup, and that the key never appears in the logs. A
streaming-variant harness (`Mode:"streaming"`) runs the same chain with the progressive PCM TTS
response and keeps the streaming body assertions. No real Giggy traffic is generated.

## Live smoke (gated)

`make live-test-giggy` runs `TestLiveGiggy` (`//go:build live`): real Giggy TTS in **both**
modes (`fast` and `streaming`, each with a 4+ word German sentence) → canonical 640-byte
frames → real Giggy live STT final over the fast frames, then `TranscribeFile` (now
`mode=fast`). It is the explicit confirmation run for the protocol details pinned by the fake
servers above, including the Stage 4 REST TTS and STT handshake fixes, the new default voice,
and the Stage 6 fast/streaming modes.

```bash
LIVE_GIGGY=1 GIGGY_API_KEY=… make live-test-giggy
```

Both gates are required; without them the test SKIPs. The key, transcripts, and raw audio are
never logged. The live smoke requires explicit approval and is not part of `make verify`.

## Limits & costs

- TTS text buffer: 8,000 characters per session; each `FeedText` delta is capped at 64 KiB.
  The whole text is sent in one request at `Close`.
- TTS defaults to `fast` (significantly cheaper); `streaming` is progressive 24 kHz PCM, but
  the agent still receives audio only after `Close`.
- Live STT is the paid streaming tier: 8,000 credits per audio-hour, and it holds five-minute
  credit blocks.
- `TranscribeFile` uses `mode=fast`; it is bounded by its context and never auto-resubmits.

## Known protocol caveats

- The TTS request body is one accumulated text POSTed at `Close`: audio is emitted only after
  `Close`, not incrementally during `FeedText`. This matches the existing agent flow; fast MP3
  is also not progressive.
- `Speak` no longer fails at open; provider errors (bad voice, 5xx, network) surface at
  `Close`.
- STT emits `input_complete` before the final `transcription`; a final before it is rejected.
- Giggy has no segments, word timestamps, speaker labels, or confidence; those port fields stay
  empty.
- Auth is `xi-api-key`, never `Authorization: Bearer`, on the speech endpoints. Signed
  artifacts — the fast TTS MP3 `Location` and the batch `result.url` — are fetched without the
  key. Fast TTS deliberately stops redirects on the POST so the key cannot follow the redirect.
- The default voice is `Adler B.` (`912cc55b-d819-5eda-9d89-df2ec59bb565`), confirmed in the
  live voice list. If it is later removed, pin `INSTEADLY_GIGGY_TTS_VOICE` or a per-call
  `SpeakOptions.Voice`.
- Unknown server frames are ignored; there is no automatic reconnect, retry, or resubmit.
- A TTS request needs at least 4 words; shorter text can clip, rush, or fail.
