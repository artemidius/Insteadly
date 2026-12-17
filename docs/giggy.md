# Giggy adapter — Stage 1 (TTS)

Stage 1 adds a text-to-speech adapter for Giggy's streaming text-input WebSocket. It
implements the unchanged `ports.TextToSpeech` / `ports.SpeechStream` ports and produces the
canonical **PCM16 little-endian, mono, 16 kHz** stream (640 bytes = 20 ms per frame). No Giggy
wire format crosses a port boundary.

```
internal/adapters/tts/giggy/   streaming synthesis, int16 24→16 kHz conversion
```

Giggy STT (realtime and batch) arrives in Stage 2 and is not wired in this stage:
`INSTEADLY_STT_PROVIDER=giggy` still fails validation. Giggy's REST `mode=streaming` and
batch/fast synthesis paths are deliberately out of scope here because no port operation maps
to them.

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
| `INSTEADLY_GIGGY_API_KEY` | — | **secret**; required only when `tts.provider=giggy` |
| `INSTEADLY_GIGGY_API_BASE_URL` | `https://api.giggy.ai` | absolute **https** origin, no path/query/fragment |
| `INSTEADLY_GIGGY_TTS_VOICE` | `93d2b122-9dc4-53a6-8ad9-44ebd14e229d` | Giggy voice UUID (the docs' public example voice) |

Select the provider with `INSTEADLY_TTS_PROVIDER=giggy`. A per-call `SpeakOptions.Voice`
overrides the configured default voice; the voice is not format-validated in config (a bad id
surfaces as a provider error at open, exactly like the Mistral adapter).

## Endpoint and authentication

Production base URL `https://api.giggy.ai`. The text-input WebSocket authenticates with the
`xi-api-key` upgrade header, **not** `Authorization: Bearer` (Bearer is only for the
OpenAI/Vapi compatibility endpoints). The key never appears in a URL.

| Capability | Endpoint |
|---|---|
| Streaming TTS | `wss://api.giggy.ai/v1/text-to-speech/{voice_id}/stream-input?output_format=pcm_24000&inactivity_timeout=180` |

`inactivity_timeout=180` is the documented maximum and a fixed constant. The provider default
of 20 s would drop a live call during a user pause or hold. `New` validates the configuration
and performs no network I/O; `Speak` dials the WebSocket.

## Wire protocol

Client → server messages are JSON text (unknown fields are rejected by Giggy):

1. The **first** message carries the settings together with the first text:
   `{"text":"Guten ","voice_settings":{"speed":1}}`. Settings are sent only on the first
   message. If `Close` arrives before any text, the single first and final message is
   `{"text":"","voice_settings":{"speed":1}}`.
2. Subsequent frames are `{"text":"<chunk>"}`.
3. End of input is `{"text":""}`; the server flushes the remainder and sends
   `{"isFinal":true}`.

Server → client messages:

- `{"audio":"<base64>","segment":n,"generation_uuid":"…"}` — base64 PCM16 LE 24 kHz audio.
- `{"isFinal":true}` — terminal. The adapter closes its side immediately and flushes the
  resampler tail locally; it never waits for a provider close frame.
- `{"error":{"code":…,"message":…}}` — recorded as a `ProtocolError` with the code; the
  message is not retained.
- A close frame without `isFinal` is a `ProtocolError` carrying the WebSocket close status.
- Unknown frames (including `{"type":"cancelled"}`, which Stage 1 never requests) are logged
  and ignored.

A refused upgrade returns the native `{"detail":{"code":…,"message":…}}`; that and the OpenAI
`{"error":{…}}` shape are both decoded into a safe `APIError` (status + type/code/param +
`Retry-After`), with no response text retained.

## Audio conversion

Unlike Mistral's float32 output, Giggy `pcm_24000` is **signed 16-bit little-endian, mono,
24 kHz** (int16). The pipeline is:

```
int16 LE 24 kHz → float64 → 15-tap Hamming-windowed sinc low-pass (7.2 kHz)
→ 3:2 polyphase 24→16 kHz decimation → int16 LE 16 kHz → 640-byte frames
```

The conversion code (resampler, framer, int16 encoder) is copied from the Mistral TTS
adapter; only the decoder differs (`decodeInt16LE`, rejecting an odd byte count). Filter
state, phase, and history persist across arbitrary audio-message boundaries; the tail is
flushed on `isFinal` and a residual frame is zero-padded to exactly 640 bytes. Every
`Audio()` value has `len == 640`.

## Port behaviour

- `FeedText` validates UTF-8, caps each delta at 64 KiB and the session at Giggy's documented
  8,000-character text buffer, then blocking-enqueues to the writer. Empty text is a no-op.
  After `Close` or a terminal failure it returns `ErrStreamClosed` or the stored error.
- `Close` is idempotent: it marks feed closed, drains already-queued text, sends the terminal
  frame, waits for `isFinal` (bounded by `ctx` and a final-drain limit), and returns the
  stored `ProtocolError` if the socket ended without `isFinal`.
- `Abort` is the explicit non-flushing stop for barge-in/hold: it marks the feed closed,
  cancels the session, closes the WebSocket, and waits (bounded by `ctx`) for `Audio` to
  close. It never sends `{"text":""}` or the cancel frame. It is idempotent and safe before,
  during, or after `Close`.
- Audio chunks already returned to a caller remain the caller's to discard.

No automatic retries, reconnects, or fallbacks: a dial or synthesis failure surfaces as an
error. `APIError.Temporary()` (429/5xx) and `RetryDelay()` remain classification only for a
future core retry policy.

## Tests

Default tests use a loopback `httptest` WebSocket server; there is **no** real Giggy traffic
and no `.env` read. They cover path/query/auth, settings on the first message (including the
empty-input edge), full text→audio flow, split-delta equivalence, int16 (not float32) decoding,
missing `isFinal`, provider/audio errors, `FeedText` validation, non-flushing `Abort`, dial
failure, and the close/abort/feed race under `-race`.

## Live smoke (later stage)

No live Giggy smoke is part of Stage 1. The gated live smoke, including confirmation of the
settings message shape and `isFinal`/close-code behaviour, is Stage 3 and requires explicit
approval.
