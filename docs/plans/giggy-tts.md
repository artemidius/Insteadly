# Giggy TTS adapter — Stage 1 plan

Base `main` @ `79d0402` (C7 done). Branch `feat/giggy-tts`. Independently shippable.

## 1. Goal & scope

Add a Giggy TTS adapter at `internal/adapters/tts/giggy` that implements the **unchanged**
`ports.TextToSpeech` / `ports.SpeechStream` (streamed text → canonical PCM16 LE mono 16 kHz),
selectable via `INSTEADLY_TTS_PROVIDER=giggy`, plus its config enum/validation/`Summary`,
`internal/app` wiring, fake-WS tests, and docs. No live provider traffic in this stage
(that is Stage 3, gated). The reference contract is the C2 Mistral TTS adapter
(`internal/adapters/tts/mistral/{adapter,realtime,audio,errors}.go`).

Stage 1 implements **only the Giggy text-input WebSocket** (`stream-input`) — the streaming
path that matches `SpeechStream.FeedText` semantics. Giggy's REST `mode=streaming` and
batch/fast paths are out of scope (no port operation maps to them; they would be a future
`offline`-style addition, not required here).

## 2. Binding constraints (checked)

- **No port/domain change.** `ports.TextToSpeech` (`Speak`) and `ports.SpeechStream`
  (`FeedText`, `Audio`, `Abort`, `Close`) suffice unchanged. No conflict.
- **No new Go deps.** stdlib + `github.com/coder/websocket v1.8.15` (already in `go.mod`).
- **No real traffic in default tests.** `httptest` loopback WS server; never read the real key.
- **No edits** to telephony/Twilio, dialogue, runner/agent, scheduler, web UI, or Mistral adapters.
- **`INSTEADLY_*` only.** The adapter never reads `.env`; the operator's unprefixed
  `GIGGY_API_KEY` is mirrored as `INSTEADLY_GIGGY_API_KEY` (same convention as Mistral).
- **No-env boot green** (`INSTEADLY_TTS_PROVIDER=stub` default) and `make verify` green
  without Docker/Node/credentials.

## 3. Verified Giggy facts (OpenAPI + `docs/speech-api` + `docs/api-reference`)

Decisions below rest on the fetched sources, cited in the risks section.

- **Audio format — the key finding.** Giggy `pcm_24000` is **signed 16-bit little-endian,
  mono, 24 kHz** (int16), **not** float32. Evidence: the streaming `ffplay` example decodes
  with `-f s16le -ar 24000 -ac 1`; the OpenAI-compat `/v1/audio/speech` says "PCM uses
  Streaming PCM16 LE"; the Vapi endpoint returns "PCM16 LE"; STT input is "PCM16 LE". There
  is no float32 anywhere in the Giggy API. **Consequence:** the giggy audio pipeline decodes
  `int16 → float64` and then reuses the identical 24 kHz→16 kHz sinc resampler; it does not
  call the Mistral `decodeFloat32LE`.
- **Auth.** The text-input WS authenticates with `xi-api-key: <key>` in the upgrade headers
  (**not** `Authorization: Bearer` — Bearer is only for the OpenAI/Vapi compatibility
  endpoints). Never put the key in the URL.
- **Endpoint.** `wss://api.giggy.ai/v1/text-to-speech/{voice_id}/stream-input?output_format=pcm_24000`.
  Query also accepts `language_code` and `inactivity_timeout` (1–180 s, default **20 s**).
- **Client→server messages** (JSON text, ≤64 KB each, unknown fields rejected):
  1. First message carries settings: `voice_settings` (`{"speed": 1}`) plus the first `text`
     (doc example: `{"text": "Hello, ", "voice_settings": {"speed": 1}}`). Settings must be in
     the first message; a later *different* value closes with `invalid_message`.
  2. Subsequent frames: `{"text": "<chunk>"}`.
  3. End of input: `{"text": ""}` → server flushes the remainder then sends `{"isFinal": true}`.
  - Optional `{"type":"cancel"}` exists (throws away unspoken text) but is **not used** for
    `Abort` (see §5).
  - Buffers: up to **8,000 chars** waiting to be spoken (`text_buffer_full` beyond that).
- **Server→client messages:**
  - `{"audio": "<base64>", "segment": <n>, "generation_uuid": "<uuid>"}` — audio in the chosen
    `output_format` (base64 int16 LE 24 kHz); `segment` is the sentence number from 0.
  - `{"isFinal": true}` — terminal; **close the connection on receipt**.
  - `{"error": {"code": ..., "message": ..., "param": ...}}` — no more audio; close.
  - `{"type": "cancelled"}` — reply to a cancel (unused in Stage 1).
- **Refused upgrade** → HTTP `{"detail": {"code","message"}}` (native shape). Post-upgrade
  errors arrive as `{"error": {...}}` then the socket closes. Close codes: `1008`
  (`invalid_message`, `text_buffer_full`, `inactivity_timeout`), `1000` (`connection_expired`),
  `1011/1012/1013` (speech/credit errors); `429` `too_many_connections` at open.

## 4. Port contract (how giggy maps it)

`New(cfg) (*Adapter, error)` validates and performs **no network I/O** ("lazy open" at the
constructor level — the same guarantee Mistral's `New` makes). `Speak(ctx, opts)` resolves
the voice (`opts.Voice` else `DefaultVoice`), dials the WS, sends the settings message, and
returns a `*stream`. This mirrors Mistral *realtime* mode (there is no Stage-1 offline/batch
equivalent; that is a deliberate scope boundary, not a silent fallback).

`*stream` (`ports.SpeechStream`) mirrors `mistral.realtimeStream`:

- `FeedText(ctx, text)`: validates UTF-8 + caps (per-delta ≤64 KiB; total-waiting ≤8000 chars,
  Giggy's documented buffer), then blocking-enqueues to the writer. Empty text is a no-op.
  After `Close`/failure returns `ErrStreamClosed` (or the stored error).
- `Audio() <-chan domain.AudioChunk`: canonical 640-byte PCM16 LE mono 16 kHz frames; closed
  **only** by the reader goroutine.
- `Abort(ctx)`: non-flushing. Sets aborted, marks feed closed, cancels the session context,
  `conn.CloseNow()` (does **not** send `{"text":""}` or `{"type":"cancel"}`), then waits
  (bounded by `ctx`) for the reader to close `Audio`. Idempotent; safe before/during/after
  `Close`. Chunks already returned remain the caller's to discard.
- `Close(ctx)`: idempotent. Marks feed closed, signals end-of-input, the writer drains queued
  text and sends the terminal `{"text":""}`; then waits (bounded by a final-drain limit and
  `ctx`) for the reader to see `{"isFinal":true}` and close. Returns the stored `ProtocolError`
  if the socket closed without `isFinal`.

Reader/writer lifecycle, `closeOnce`/`abortOnce`, `errMu` vs `mu` split, and
`Close`-drains-then-ends ordering are copied verbatim from `mistral/realtime.go`.

## 5. WS protocol steps (exact, for the fake server + implementation)

1. `Speak`: `websocket.Dial` to
   `/v1/text-to-speech/{url.PathEscape(voice)}/stream-input?output_format=pcm_24000&inactivity_timeout=180`
   with header `xi-api-key: <key>` (scheme swap https→wss, http→ws for loopback tests; base
   URL is the **origin** `https://api.giggy.ai`, the adapter appends `/v1/...` exactly like
   Mistral). On a non-101 response, decode `{"detail":{...}}` → `APIError`.
2. Writer, first message: `{"text":"<first chunk>","voice_settings":{"speed":1}}` — settings
   ride on the **first** message together with the first text (doc-literal). Subsequent
   `FeedText` → `{"text":"<chunk>"}`. Empty-input edge: if `Close` arrives with no text sent,
   send `{"text":"","voice_settings":{"speed":1}}` as the single first+final message.
3. `Close` (drain): after the queued text is flushed, send `{"text":""}`.
4. Reader: `audio` → base64-decode → `decodeInt16LE` → `resampler.feed` → `int16LE` → `framer`
   → emit 640-byte frames; `isFinal:true` → `conn.CloseNow()` and return (deferred
   `finalFlush` finishes the resampler tail and pads a residual frame); `error` →
   `fail(&ProtocolError{Code: error.code})` + `CloseNow()`; close frame without `isFinal` →
   `ProtocolError` (code from `websocket.CloseStatus`). Unknown frames are logged and ignored.

`inactivity_timeout=180` (the documented max) is a fixed constant, not config: a default of
20 s would drop a live call during a user pause/hold. It can be exposed later if needed.

## 6. Audio conversion (int16 24 kHz → int16 16 kHz)

Copy `mistral/audio.go` into `giggy/audio.go` **unchanged except the decoder**:

- `decodeInt16LE(b []byte) ([]float64, error)`: reject odd `len(b)`, then
  `int16(binary.LittleEndian.Uint16(...)) / 32768.0` → `float64` in [-1, 1]. No NaN/Inf check
  (int16 cannot be NaN). Replaces `decodeFloat32LE`.
- Keep `resampler`, `resamplerCoeffs`, `floatToInt16`, `int16LE`, `framer`, `frameBytes = 640`
  exactly as-is (15-tap Hamming-windowed sinc, cutoff 7.2 kHz, 3:2 polyphase decimation).
  The resampler/framer are unexported in the Mistral package, so they must be copied (no
  adapter→adapter import; "don't touch Mistral" holds).

The net pipeline is `int16(24k) → float64 → sinc 24k→16k → int16(16k) → 640-byte frames`,
producing the same canonical stream the core already consumes.

## 7. Config (enum / validation / Summary)

`internal/core/config/config.go`:

```go
type Giggy struct {
    APIKey  string // secret; required only when a giggy provider is selected
    BaseURL string // https origin, no path (default https://api.giggy.ai)
    TTS     GiggyTTS
}
type GiggyTTS struct {
    DefaultVoice string // Giggy voice UUID; non-secret
}
```

- New enum: `ttsProviders = []string{"mistral", "stub", "giggy"}`; change **only**
  `checkEnum("tts.provider", c.TTS.Provider, ttsProviders)`. `stt.provider` stays on
  `aiProviders` (`mistral`,`stub`) so `INSTEADLY_STT_PROVIDER=giggy` still fails validation
  until Stage 2 — no half-wired STT.
- `validateGiggy()` (called from `Validate()`), mirroring `validateMistral`:
  - `validateGiggyBaseURL` = the exact https-origin/no-path/query/fragment rule (reuse the
    Mistral body; never empty because defaults supply it).
  - `checkNonEmptyTrim("giggy.tts.voice", ...)` (no UUID-format check — a bad voice id surfaces
    as a provider 422 at open, a live concern, exactly like Mistral's voice).
  - `if c.TTS.Provider == "giggy" && strings.TrimSpace(c.Giggy.APIKey) == ""` → error
    (`giggy.api_key: required when tts.provider is giggy`).
- `Summary()` adds (voice id is non-secret, key is redacted):
  `"giggy.api_base_url"`, `"giggy.tts.voice"`, `"giggy.api_key": redacted(c.Giggy.APIKey)`.

`internal/core/config/env.go`:

- Registry: `INSTEADLY_GIGGY_API_KEY` (secret), `INSTEADLY_GIGGY_API_BASE_URL`,
  `INSTEADLY_GIGGY_TTS_VOICE`.
- `defaults()`: `Giggy{BaseURL: "https://api.giggy.ai", TTS: GiggyTTS{DefaultVoice: "93d2b122-9dc4-53a6-8ad9-44ebd14e229d"}}`
  (the docs' public example voice; confirmed live in Stage 3).
- `load()` normalization: `c.Giggy.BaseURL = strings.TrimRight(strings.TrimSpace(c.Giggy.BaseURL), "/")`.

## 8. Wiring (`internal/app`)

- `providers.go`: `buildTTS(c config.TTS, mistral config.Mistral, giggy config.Giggy, log *slog.Logger)`;
  add `case "giggy": ttsgiggy.New(ttsgiggy.Config{APIKey: giggy.APIKey, BaseURL: giggy.BaseURL,
  DefaultVoice: giggy.TTS.DefaultVoice, Logger: log})`; import `ttsgiggy`.
- `app.go`: call site becomes `buildTTS(cfg.TTS, cfg.Mistral, cfg.Giggy, log)`.

## 9. Files

New (`internal/adapters/tts/giggy/`):
- `errors.go` — package doc; `ErrStreamClosed`; `APIError{StatusCode, Type, Code, Param, RetryAfter}`
  (`Temporary()` 429/5xx, `RetryDelay()`); `ProtocolError{Code}`; `decodeAPIError` parsing both
  `{"detail":{...}}` (native) and `{"error":{...}}` (OpenAI shape) without retaining `message`.
- `adapter.go` — `Config`, `New` (no I/O), `streamInputURL()`, `authHeader()` (`xi-api-key`), `Speak`.
- `realtime.go` — `wsEvent`, `realtimeStream` (`FeedText`/`Audio`/`Abort`/`Close`), writer/reader.
- `audio.go` — `decodeInt16LE` + copied resampler/framer/int16 codec.
- Tests: `helpers_test.go`, `realtime_test.go`, `audio_test.go`, `integration_test.go`,
  `abort_test.go`, `race_test.go`.

Modified:
- `internal/core/config/{config.go, env.go, config_test.go}`
- `internal/app/{providers.go, app.go}` (+ one wiring test)
- `docs/giggy.md` (new, mirror `docs/mistral.md`); `README.md` (env table + TTS provider row)

This plan: `docs/plans/giggy-tts.md`.

## 10. Ordered implementation steps (each with verify)

1. `giggy/errors.go` + `giggy/audio.go` (+ `audio_test.go` for `decodeInt16LE`/resampler).
   → `go test -race -count=1 ./internal/adapters/tts/giggy/...`
2. `giggy/adapter.go` + `giggy/realtime.go` (full `ports.SpeechStream`).
3. `giggy/helpers_test.go` + `realtime_test.go` + `integration_test.go` + `abort_test.go` +
   `race_test.go` (fake loopback WS via `httptest` + `websocket.Accept`, mirroring Mistral).
   → `go test -race -count=1 ./internal/adapters/tts/giggy/...`
4. Config: structs + `ttsProviders` + `validateGiggy` + `Summary`; env registry + defaults +
   normalization; `config_test.go` additions.
   → `go test -race -count=1 ./internal/core/config/...`
5. Wiring: `buildTTS` giggy case + `app.go` call site + a wiring test (app.New with
   `tts.provider=giggy` + key builds a non-nil giggy TTS, no network).
   → `go test -race -count=1 ./internal/app/...`
6. Docs: `docs/giggy.md` + `README.md` rows.
7. Full gate: `make verify` (lint + go vet + `go test -race -count=1 ./...` + `check-deps` +
   `build-go`), and a no-env boot (`go run ./cmd/insteadly` with no env → stub providers).
   → `make verify` green; no `INSTEADLY_*` unknown-var errors.

## 11. Test matrix (all fake, no real traffic)

Adapter (`giggy`, `-race`): dial path/query/auth (`xi-api-key`, not `Authorization`; voice from
opts and default); settings-on-first-message + merged first text; full flow (FeedText → text
frames → split int16 audio + `isFinal` → 640-byte frames; `Audio` closed after `Close`);
`isFinal` missing → `ProtocolError`; `{"error":{...}}` → `ProtocolError` with code; malformed
audio (bad base64 / odd length) → `ProtocolError`; **int16-not-float32 decode** (a 0x4000 int16
must map to +0.5, not the float32 reading); split-delta output == reference decode+resample;
`FeedText` validation (empty no-op, invalid UTF-8, oversized delta, >8000 total, after-close
`ErrStreamClosed`); `Abort` non-flushing (no `{"text":""}` sent, `Audio` closed, idempotent,
safe after `Close`); dial failure surfaces an error (no silent fallback); goroutines exit;
abort/close/feed race under `-race`.

Config: giggy defaults; `tts.provider=giggy` valid / `stt.provider=giggy` invalid;
`giggy.api_key` required only when `tts.provider=giggy`; base-URL https-origin validation;
voice non-empty; `Summary` redacts `giggy.api_key` and exposes `giggy.tts.voice`;
`INSTEADLY_GIGGY_*` applied and unprefixed `GIGGY_API_KEY` ignored.

## 12. Definition of done

- `INSTEADLY_TTS_PROVIDER=giggy` + `INSTEADLY_GIGGY_API_KEY` boots and wires a giggy TTS
  (`New` does zero I/O); `INSTEADLY_TTS_PROVIDER=stub` (default) still boots with no env.
- Fake-WS tests green under `-race`; **zero** real provider traffic in default tests.
- `make verify` green without Docker/Node/credentials; `check-deps` still passes (core imports
  no adapters).
- No port/domain change, no new Go deps, no Mistral/telephony/dialogue/runner/scheduler/web edits.
- `docs/giggy.md` + `README.md` rows committed.

## 13. Risks / open questions

1. **`pcm_24000` = int16 LE (resolved).** OpenAPI `ffplay -f s16le`, OpenAI "PCM16 LE", Vapi
   "PCM16 LE" all confirm signed 16-bit. The adapter decodes int16, never float32. A dedicated
   test pins this.
2. **Settings message shape.** Doc example merges `voice_settings` with the first `text`;
   whether a settings-only first frame is accepted is unconfirmed. We send settings merged with
   the first text (doc-literal). Flag for Stage 3 live confirmation.
3. **`inactivity_timeout` default 20 s** would drop idle calls mid-pause; we set `=180`.
4. **Auth header is `xi-api-key`**, not Bearer (Bearer would 401 on `stream-input`).
5. **Default voice UUID** is the docs' public example; verify it is still valid in the Stage 3
   live smoke (no live smoke allowed here).
6. **Streaming billing** (~$10/M chars, min charge per 10-char block) — cost only, not a test
   concern; surfaced so operators know `giggy` TTS is the paid streaming tier.
7. **No live smoke in Stage 1** — WS close-code mapping and `isFinal`-terminal behavior are
   validated against the fake server only; the gated Stage 3 smoke must confirm them.

Sources: <https://api.giggy.ai/v1/openapi.json> · <https://giggy.ai/docs/speech-api> ·
<https://giggy.ai/docs/api-reference>
