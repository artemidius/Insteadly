# Giggy STT adapter — Stage 2 plan

Base `main` @ `dbeafa6` (Stage 1 merged as PR #19). Branch `feat/giggy-stt`. Independently
shippable. Stage 1's Giggy TTS adapter/config/wiring already exists and is **not modified**.

## 1. Goal & scope

Add a Giggy STT adapter at `internal/adapters/stt/giggy` that implements the **unchanged**
`ports.SpeechToText` / `ports.TranscriptionStream` (live streaming transcription +
batch `TranscribeFile`), selectable via `INSTEADLY_STT_PROVIDER=giggy`, plus its config
enum/validation/`Summary`, `internal/app` wiring, fake-WS/HTTP tests, and docs. No live
provider traffic in this stage (Stage 3 is gated). The reference contract is the C2 Mistral
STT adapter (`internal/adapters/stt/mistral/{adapter,realtime,batch,wav,language,errors}.go`);
the Stage 1 Giggy adapter (`internal/adapters/tts/giggy`) is the Giggy-specific reference for
auth/base-URL/error handling.

## 2. Binding constraints (checked)

- **No port/domain change.** `ports.SpeechToText` (`TranscribeStream`, `TranscribeFile`) and
  `ports.TranscriptionStream` (`Feed`, `Results`, `Close`) suffice unchanged. No conflict.
- **No new Go deps.** stdlib + `github.com/coder/websocket v1.8.15` (already in `go.mod`).
- **No real traffic in default tests.** `httptest` loopback WS/HTTP servers; never read the key.
- **No edits** to telephony/Twilio, dialogue, runner/agent, scheduler, web UI, the Mistral
  adapters, or the Stage 1 Giggy TTS adapter.
- **`INSTEADLY_*` only.** The adapter never reads `.env`; reuse `INSTEADLY_GIGGY_API_KEY` /
  `INSTEADLY_GIGGY_API_BASE_URL` (already registered in Stage 1). No new env vars required.
- **No-env boot green** (`INSTEADLY_STT_PROVIDER=stub` default) and `make verify` green without
  Docker/Node/credentials.

## 3. Verified Giggy facts (OpenAPI + `docs/speech-api` + `docs/api-reference`)

- **Batch is the deliberate `TranscribeFile` mode.** The native endpoint
  `POST /v1/audio/transcriptions?mode=batch` accepts a raw WAV body (`Content-Type: audio/wav`,
  `xi-api-key`) → HTTP **202** `{"generation":{"generation_uuid":…}}` → poll
  `GET /v1/generations/{uuid}` until `status=="completed"` → fetch `generation.result.url` for
  the final transcript JSON. Batch costs 2,000 credits/audio-hour vs Fast 2,100 and runs at the
  lowest queue priority — cheaper, and post-call transcription is latency-tolerant. The
  **OpenAI-compatible multipart shape is rejected as the fit**: it is Fast-priced only, capped
  at 25 MB, and returns a synchronous final JSON within 55 s; our canonical post-call recordings
  can be larger (Mistral caps at 64 MiB) and we want the cheaper batch tier. So: **raw-WAV
  `mode=batch` only**, hardcoded (no config knob).
- **Live WS.** `wss://api.giggy.ai/v1/audio/transcriptions`; auth `Authorization: Bearer` **or**
  `xi-api-key` in the upgrade headers. We use `xi-api-key` (matches Stage 1's `authHeader`).
  Client sends `start`, waits for `generation_created` then `ready`, sends headerless binary
  mono **LINEAR16 16 kHz** (canonical — no resampling, unlike Stage 1 TTS), then `stop`. Live
  input is the paid Streaming tier.
- **Live events** (semantics; exact field names pinned in §5): `generation_created` (carries the
  generation UUID), `ready`, cumulative `transcription` revisions (validate `generation_uuid`,
  `attempt`, increasing `sequence`, `is_final`), `input_complete`, final. **Require
  `input_complete` before publishing the final text.** Closing unfinished live input cancels it.
  `credits_low` / `credits_exhausted` are surfaced as errors, never as a verified final.
- **No segments/diarization/timestamps.** Docs: "Speaker labels, word timestamps, confidence …
  have no equivalent in this API." So `BatchOptions.Timestamps`/`Diarization` are best-effort
  ignored (empty `Segments`), and `BatchOptions.Hints` / `StreamOptions.Hints` are ignored too
  (the port already says hints "may be ignored"; Giggy live `start` has no hints field and would
  reject unknown fields). Document this limitation; do not invent fields.
- **Languages.** 27 codes, all 2-letter except `yue` (Cantonese) and `fil` (Filipino):
  `ar yue zh cs nl en fil fr de el hi hu id it ja ko ms fa pl pt ro ru es sv th tr vi`. A plain
  2-letter BCP-47 rule (Mistral's) would reject `yue`/`fil`, so Giggy needs its own allowlist.
- **Errors.** Native shape `{"detail":{"type","code","message","status","request_id","param",…}}`;
  OpenAI-compat shape `{"error":{"message","type","param","code",…}}`. Both are decoded without
  retaining `message` (Stage 1 `errors.go` already does this — copy it).
- **Generation envelope.** `GET /v1/generations/{uuid}` → `{"api_version":"v1","generation":{
  "generation_uuid","status": queued|processing|completed|failed, "error_code",
  "result":{"url","thumbnail_url"}}}`. A `failed` generation returns HTTP 200 with
  `status=="failed"` and a null `result`. The final transcript JSON is
  `{"text","languages","audio_duration_ms","model","model_revision","source_commit"}`; empty
  `text` means no speech. The signed `result.url` is fetched **without** the API key.

## 4. Port contract (how giggy maps it)

`New(cfg) (*Adapter, error)` validates and performs **no network I/O**. `Config` is minimal
(no model/delay fields — Giggy native STT has none):

```go
type Config struct {
    APIKey     string
    BaseURL    string // https origin, no path; default https://api.giggy.ai
    HTTPClient *http.Client
    Logger     *slog.Logger
}
```

`Adapter` holds `cfg`, normalized `baseURL`, `httpClient`, `log`; `authHeader()` returns
`xi-api-key` (copied from Stage 1). `realtimeURL()` swaps scheme https→wss/http→ws and appends
`/v1/audio/transcriptions` (no query). `batchURL()` appends `/v1/audio/transcriptions`.

- `TranscribeStream(ctx, opts)` → normalizes language (Giggy allowlist), then dials + handshakes
  (client-first, §5), starts writer/reader goroutines, returns `*transcriptionStream`.
- `TranscribeFile(ctx, r, opts)` → `readCapped` (64 MiB) → validate even byte count → WAV wrap →
  `POST ?mode=batch[&language=xx]` → 202 → poll → `result.url` → map `text` to
  `domain.Transcript{Text, Segments: []}` (segments always empty). Ignore `Timestamps`/
  `Diarization`/`Hints`. No automatic resubmission on timeout.

`*transcriptionStream` (`ports.TranscriptionStream`) mirrors `mistral/realtime.go` lifecycle
(closeOnce, `mu` for `closeErr`/`feedClosed`, drop-oldest audio queue, one-final semantics):

- `Feed(ctx, chunk)`: reject empty/odd chunks; clone+enqueue to `audioQ` (cap 100) with
  drop-oldest backpressure; `dropped` counter logged on `Close`. After `Close`/failure returns
  `ErrStreamClosed` (or the stored error). Atomic with `Close` (never enqueue-after-stop).
- `Results() <-chan ports.TranscriptionEvent`: buffered (64); closed **only** by the reader.
  Cumulative partials `{Final:false}`; exactly one `{Final:true}`.
- `Close(ctx)`: idempotent. Marks feed closed, signals end, writer drains queued audio then sends
  `{"type":"stop"}`; bounded (final-drain limit + `ctx`) wait for the reader to deliver the final;
  returns stored `ProtocolError` if the socket ended without `input_complete`+final. Closing
  unfinished live input cancels it (we never reconnect or replay ambiguous PCM).

## 5. WS protocol steps (exact, for the fake server + implementation)

1. `websocket.Dial` to `/v1/audio/transcriptions` with `xi-api-key: <key>`. Non-101 → decode
   `{"detail":{…}}`/`{"error":{…}}` → `APIError`.
2. Client sends `{"type":"start","format":"raw","encoding":"LINEAR16","sampleRateHz":16000,
   "interimResults":true,"options":{"endpointing":"external"}}` (+ `"language":"<code>"` when
   set). `endpointing=external` gives the core turn control (VAD lives in the core).
3. Handshake: read `generation_created` (capture `generation_uuid`), then read `ready`.
4. Writer sends headerless binary LINEAR16 16 kHz frames (raw `chunk.Data`, no base64 — unlike
   Mistral, which base64-encodes; no resampling — unlike Stage 1 TTS).
5. `Close` drain → writer sends `{"type":"stop"}` after the real tail.
6. Reader state machine (only goroutine that closes `Results`):
   - `generation_created` → store `generation_uuid`.
   - `transcription` → validate `generation_uuid` matches, `attempt` consistent (a new attempt
     resets the sequence expectation), `sequence` strictly increasing within an attempt, then
     **replace** the cumulative text and emit a `{Final:false}` partial. A mismatch/regression →
     `ProtocolError`.
   - `input_complete` → mark input complete (required before any final).
   - final (`transcription` with `is_final:true`, or a terminal `final` event) **only after
     `input_complete`** → `emitFinal(text)` + `conn.CloseNow()` + return (mirror Mistral's
     `transcription.done` handling). A final without `input_complete` is not published.
   - `error` → `ProtocolError{Code}` + `CloseNow`. `credits_low`/`credits_exhausted` → error.
   - close frame / read error without `input_complete`+final → `ProtocolError{"final transcript
     missing"}` (no final emitted). Unknown frames logged and ignored.

Exact field names (`type`, `generation_uuid`, `attempt`, `sequence`, `is_final`, `text`) are the
contract we mirror; pin them against the locked Node reference client
(https://giggy.ai/examples/live-stt.zip) during implementation, and confirm in the Stage-3 live
smoke. The "canonical completion / saved text+duration" verification (reconciling against the
durable generation) is exercised only in the Stage-3 live smoke; the port requires only the
final text, so the fake-server test encodes the full event sequence through `input_complete` →
final → close.

## 6. Batch flow (exact, for the fake server + implementation)

1. `readCapped` canonical PCM (≤64 MiB), reject empty/odd (not PCM16).
2. Wrap in the 44-byte RIFF/WAVE PCM16 mono 16 kHz header (copy `mistral/wav.go` verbatim).
3. `POST {base}/v1/audio/transcriptions?mode=batch[&language=<code>]`, header
   `Content-Type: audio/wav`, `xi-api-key: <key>` (batch mode is a fixed constant `batchMode`).
4. Expect 202; parse `{"generation":{"generation_uuid":"<uuid>"}}` (reject non-202 → `APIError`;
   a missing UUID → `ProtocolError`).
5. Poll `GET {base}/v1/generations/{uuid}` (xi-api-key) until `status=="completed"`/`"failed"`;
   first poll is immediate, then backoff-sleep between polls (so happy-path tests finish with
   zero sleep). Bound by `ctx`; honor `Retry-After` on 429; a `failed` status → error with
   `error_code`. A timeout is **not** permission to resubmit.
6. On completed: `GET generation.result.url` (**no** API key on the signed artifact host) →
   transcript JSON; map `text` → `domain.Transcript` (empty `Segments`). Empty `text` = no speech
   (still a valid transcript).

## 7. Config (enum / validation / Summary)

`internal/core/config/config.go`:

- `aiProviders = []string{"mistral", "stub", "giggy"}` (used only by
  `checkEnum("stt.provider", …)`, so this widens **STT only**; `ttsProviders` already has giggy,
  `dialogueProviders` is untouched). Update the `STT` struct comment to
  `// "mistral" | "stub" | "giggy"`.
- **No new config struct** — Giggy STT reuses `Giggy.APIKey` + `Giggy.BaseURL` (no model/voice/
  mode fields needed; `mode=batch` is an adapter constant).
- `validateGiggy()`: change the key guard to
  `if (c.TTS.Provider == "giggy" || c.STT.Provider == "giggy") && strings.TrimSpace(c.Giggy.APIKey) == ""`
  → `giggy.api_key: required when a giggy provider is selected`. Base-URL/voice validation
  unchanged.
- `Summary()` unchanged (already exposes `giggy.api_base_url`, `giggy.tts.voice`, and redacts
  `giggy.api_key`).

`internal/core/config/env.go`: **unchanged** (reuse `INSTEADLY_GIGGY_API_KEY`,
`INSTEADLY_GIGGY_API_BASE_URL`). No new registry entries.

## 8. Wiring (`internal/app`)

- `providers.go`: `buildSTT(c config.STT, mistral config.Mistral, giggy config.Giggy, log)`;
  add `case "giggy": sttgiggy.New(sttgiggy.Config{APIKey: giggy.APIKey, BaseURL: giggy.BaseURL,
  Logger: log})`; import `sttgiggy "github.com/artemidius/insteadly/internal/adapters/stt/giggy"`.
- `app.go`: call site becomes `buildSTT(cfg.STT, cfg.Mistral, cfg.Giggy, log)`.

## 9. Files

New (`internal/adapters/stt/giggy/`):
- `errors.go` — package doc; `ErrStreamClosed`; `APIError{StatusCode,Type,Code,Param,RetryAfter}`
  (`Temporary()` 429/5xx, `RetryDelay()`); `ProtocolError{Code}`; `decodeAPIError` parsing
  `{"detail":{…}}` and `{"error":{…}}` without retaining `message` (copy Stage 1, prefix
  `giggy stt:`).
- `adapter.go` — `Config`, `New` (no I/O), `realtimeURL()`/`batchURL()`, `authHeader()`
  (`xi-api-key`), `TranscribeStream`/`TranscribeFile`.
- `realtime.go` — `wsEvent` (incl. `generation_uuid`/`attempt`/`sequence`/`is_final`/`text`),
  `transcriptionStream`, writer/reader (bounded queues, one final, `input_complete` gate).
- `batch.go` — WAV wrap, POST 202, poll loop, `result.url` fetch, `mapTranscript`;
  `readCapped`/`decodeSingleJSON` helpers copied from Mistral.
- `wav.go` — copy of `mistral/wav.go` (44-byte canonical PCM16 mono 16 kHz header).
- `language.go` — `normalizeLanguage` against the 27-code allowlist (accepts `yue`/`fil`;
  lowercase primary subtag; empty → autodetect; non-member → error before dial).
- Tests: `helpers_test.go`, `realtime_test.go`, `batch_test.go`, `language_test.go`,
  `wav_test.go`, `race_test.go`, `integration_test.go`.

Modified:
- `internal/core/config/{config.go, config_test.go}`
- `internal/app/{providers.go, app.go, app_test.go}`
- `docs/giggy.md` (add the STT section); `README.md` (STT provider row + env table + "Giggy STT
  is not wired yet" sentence)

This plan: `docs/plans/giggy-stt.md`.

## 10. Ordered implementation steps (each with verify)

1. `giggy/errors.go` + `giggy/wav.go` + `giggy/language.go` (+ `wav_test.go`, `language_test.go`).
   → `go test -race -count=1 ./internal/adapters/stt/giggy/...`
2. `giggy/adapter.go` + `giggy/realtime.go` (full `ports.TranscriptionStream`).
3. `giggy/helpers_test.go` + `realtime_test.go` + `integration_test.go` + `race_test.go`
   (fake loopback WS via `httptest` + `websocket.Accept`, replaying the §5 sequence).
   → `go test -race -count=1 ./internal/adapters/stt/giggy/...`
4. `giggy/batch.go` + `batch_test.go` (fake loopback HTTP: 202 → poll → result.url → JSON).
   → `go test -race -count=1 ./internal/adapters/stt/giggy/...`
5. Config: widen `aiProviders` + `STT` comment + `validateGiggy` key guard; `config_test.go`
   (flip `TestGiggyTTSProviderSelectableButSTTNot`, key-required-for-STT, enum/Summary).
   → `go test -race -count=1 ./internal/core/config/...`
6. Wiring: `buildSTT` giggy case + `app.go` call site + `TestNewWiresGiggySTT`.
   → `go test -race -count=1 ./internal/app/...`
7. Docs: `docs/giggy.md` + `README.md`.
8. Full gate: `make verify` + no-env boot (`go run ./cmd/insteadly` with no env → stub providers).
   → `make verify` green; no unknown `INSTEADLY_*` errors.

## 11. Test matrix (all fake, no real traffic)

Adapter (`giggy`, `-race`): dial path/query/auth (`xi-api-key`; not `Authorization`); start
message shape (format/encoding/sampleRateHz/interimResults/endpointing + optional language);
handshake ordering (`generation_created` then `ready`); binary headerless frames (no base64);
`stop` sent once after drain; cumulative partials replace (not append); `input_complete` gate
(final without it → `ProtocolError`, not published); exactly one `Final:true`; UUID mismatch /
attempt change / sequence regression → `ProtocolError`; `credits_exhausted`/`error` → error;
close without final → `ProtocolError`; `Feed` validation (empty/odd, after-close `ErrStreamClosed`,
drop-oldest backpressure); close/feed race under `-race`; dial failure surfaces (no fallback).
Batch: raw-WAV body + `Content-Type: audio/wav` + `mode=batch` + language query; 202 → poll →
`result.url` → text mapped (empty `Segments`); poll backoff with a `failed` generation → error;
non-202/missing UUID → error; oversized/odd input → error; `result.url` fetched **without** the
key. Language: `en`/`yue`/`fil` accepted, `xx`/`en-US`-with-unknown-primary rejected, empty →
autodetect. WAV header: 44 bytes, correct RIFF/fmt/data fields for 16 kHz mono PCM16.

Config: `stt.provider=giggy` valid (was invalid in Stage 1); `giggy.api_key` required when
`stt.provider=giggy`; `Summary` still redacts `giggy.api_key`; `INSTEADLY_GIGGY_*` applied and
unprefixed `GIGGY_API_KEY` ignored; `tts.provider` still `giggy`-capable (no regression).

## 12. Definition of done

- `INSTEADLY_STT_PROVIDER=giggy` + `INSTEADLY_GIGGY_API_KEY` boots and wires a giggy STT
  (`New` does zero I/O); `INSTEADLY_STT_PROVIDER=stub` (default) still boots with no env.
- Fake-WS/HTTP tests green under `-race`; **zero** real provider traffic in default tests.
- `make verify` green without Docker/Node/credentials; `check-deps` still passes (core imports
  no adapters).
- No port/domain change, no new Go deps, no Mistral/telephony/dialogue/runner/scheduler/web
  edits, no Stage 1 Giggy TTS edits.
- `docs/giggy.md` + `README.md` updated.

## 13. Risks / open questions

1. **Exact live-event field names** (`generation_uuid` vs camelCase, `attempt`/`sequence`/
   `is_final`/`text`) are not in the OpenAPI (it covers REST only). Pin them from the locked
   Node reference client (`/examples/live-stt.zip`) during implementation; the fake server
   encodes the chosen names, and the Stage-3 live smoke confirms them.
2. **`input_complete`→final ordering.** The docs require `input_complete` before the final; the
   exact ordering relative to a trailing terminal `final`/close frame is unconfirmed. We gate on
   `input_complete` and treat close-without-final as `ProtocolError`; Stage 3 confirms.
3. **Batch latency.** Batch runs at the lowest queue priority, so `TranscribeFile` can be slow;
   the poll loop is bounded by `ctx` and never auto-resubmits. `mode=batch` is hardcoded — a
   future `INSTEADLY_GIGGY_STT_MODE` knob is possible if Fast is ever required (not now).
4. **No timestamps/diarization/hints.** Giggy has no equivalents; the adapter returns empty
   `Segments` and ignores hints (documented, not a port change). Confirm with the operator that
   empty segments are acceptable for giggy orders.
5. **Credits/pricing.** Live STT is the paid Streaming tier (8,000 credits/hr) and holds
   five-minute credit blocks; surface `credits_low`/`credits_exhausted` as errors so a call never
   publishes unverified final text. Cost only — not a test concern.
6. **No live smoke in Stage 2** — close-code mapping and the `input_complete`/final/sequence
   behavior are validated against the fake server only; the gated Stage 3 smoke confirms them.

Sources: <https://api.giggy.ai/v1/openapi.json> · <https://giggy.ai/docs/speech-api> ·
<https://giggy.ai/docs/api-reference>
