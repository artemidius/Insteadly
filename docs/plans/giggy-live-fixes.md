# Giggy live-protocol fixes (Stage 4)

- **Status:** pending
- **Branch:** `feat/giggy-live-fixes`
- **Base:** `main` @ `a97446a`
- **Trigger:** the gated live smoke ran against the real Giggy API and failed. This stage
  fixes the live-discovered protocol mismatches so `LIVE_GIGGY=1 GIGGY_API_KEY=… make
  live-test-giggy` passes.

**Binding constraints (unchanged from kickoff):** no changes to `internal/core/ports`,
`internal/core/domain`, telephony/Twilio, dialogue, runner/agent, scheduler, web UI, or the
Mistral adapters; no new Go deps; default tests all fake (loopback `httptest` HTTP for the
TTS REST body + WS for STT); `INSTEADLY_*` only in app config; live test may read only
`LIVE_GIGGY`/`GIGGY_API_KEY`; no-env boot + `make verify` green; no real phone/Twilio; do
not commit stray `internal/app/data/` (it is currently untracked — leave it out of the PR).
In scope: the Giggy TTS/STT adapters, their tests, config, and docs.

---

## 1. TTS — replace 503 WS `stream-input` with REST `mode=streaming`

### 1.1 Pinned wire contract (verified live)

```
POST {base}/v1/text-to-speech
xi-api-key: <key>            # never Authorization: Bearer; key never in URL
Content-Type: application/json

{"text":"<accumulated text>","voice_id":"<voice>","mode":"streaming","output_format":"pcm_24000"}
```

- Success: HTTP **200**, `Content-Type: audio/pcm;rate=24000;channels=1;bits=16`, body is
  **raw little-endian int16 mono 24 kHz** PCM streamed progressively (chunked; do **not**
  trust `Content-Length` — loop `resp.Body.Read` until `io.EOF`). Terminal = EOF (no
  `isFinal`, no base64, no JSON frames).
- Errors: any non-2xx → existing `decodeAPIError` (already handles `{"detail":…}` and
  `{"error":…}`). `pcm_24000` is rejected with non-streaming modes (422) and `mode:"fast"`
  redirects to a signed MP3 — neither is used.

### 1.2 `output_format` decision: **`pcm_24000` + existing resampler**

Keep the current 24→16 kHz conversion pipeline (`audio.go` resampler/framer/`decodeInt16LE`,
already golden-tested in `audio_test.go`) **unchanged**. Only the transport changes: raw body
bytes feed `decodeInt16LE` directly (the base64 step is dropped). This is the smallest diff,
reuses proven code, and both `pcm_16000` and `pcm_24000` were confirmed to work live.
Choosing `pcm_16000` would force removing/bypassing the resampler — more churn, no benefit.

### 1.3 Transport removal

Delete the WS `stream-input` path cleanly (dead code): `streamInputURL`, `streamInputPrefix/
Suffix`, `outputFormat`/`inactivityTimeout` consts, `wsEvent`/`clientMessage`/`voiceSettings`
types, `speakRealtime`'s `websocket.Dial`, and the `github.com/coder/websocket` import from
the TTS package. The module dep stays in `go.mod` (STT still imports it) — no dep change.

### 1.4 Lifecycle (ports unchanged)

Replace `realtimeStream` (WS) with a buffering REST stream (rename `restStream` or keep the
name). `Speak` performs **no network I/O** (like `New`): it resolves the voice, then starts
one reader goroutine that blocks on an internal `endCh` signal.

- `FeedText(ctx, text)`: validate (ctx, UTF-8, empty no-op, 64 KiB delta cap, 8000-char
  total cap), then append to a mutex-guarded `strings.Builder`. No writer goroutine, no
  `textQ` channel. After `Close`/`Abort`/terminal failure → `ErrStreamClosed`/stored error.
- `Close(ctx)` (idempotent): mark feed-closed, `close(endCh)`. The reader goroutine then
  builds the JSON body, `POST`s it, checks status (non-2xx → `fail(decodeAPIError(resp))`),
  streams the body: read ~8 KiB chunks → `decodeInt16LE` → `res.feed` → `framer.push` →
  `emitFrames` (backpressure-preserving, never drops) → on EOF `finalFlush` (resampler tail +
  zero-padded residual 640-byte frame) → `close(audio)` → `close(readerDone)`. `Close`
  waits for `readerDone` bounded by `ctx` and `finalDrainLimit` (30 s), then returns the
  stored error.
- `Abort(ctx)` (idempotent, non-flushing): set `aborted`, mark feed-closed, `cancel()` the
  session ctx. If called **before** `Close`, the reader sees `ctx.Done()` and closes `audio`
  without ever POSTing. If called **during** body streaming, the cancel aborts the in-flight
  request/body read and discards partial audio. `Abort` waits for `readerDone` bounded by
  `ctx`. Safe before/during/after `Close`.
- `Audio()`: canonical PCM16 16 kHz 640-byte frames; closed only by the reader goroutine.

**Behavior note (acceptable, documented):** `Speak` no longer fails at open — a bad voice /
5xx now surfaces at `Close`. The agent already feeds the whole segment text in one
`FeedText`, starts draining `Audio()`, then calls `Close` (`agent/speak.go play()`), so a
single POST-at-Close matches the existing caller flow exactly and introduces no agent change.

### 1.5 Files changed

- `internal/adapters/tts/giggy/adapter.go` — drop `streamInput*`/`outputFormat`/
  `inactivityTimeout`; `Speak` returns the buffering stream; `defaultVoice` → §3.
- `internal/adapters/tts/giggy/realtime.go` — rewrite as the REST reader lifecycle (§1.4);
  add a `synthesizeURL()` returning `{base}/v1/text-to-speech`.
- `internal/adapters/tts/giggy/errors.go` — package doc comment update (REST, not WS).
- `internal/adapters/tts/giggy/audio.go` — **unchanged**.
- Tests rewritten to an `httptest` HTTP handler (see §5).

---

## 2. STT — tolerate `generation_updated` before `ready`

Live order: `generation_created` → `generation_updated(status:"queued")` →
`generation_updated(status:"processing")` → `ready(attempt:1, sampleRateHz:16000,
generation_uuid)`. The adapter currently demands `ready` immediately after
`generation_created`; the fake server omitted the `generation_updated` frames.

Fix `handshake()` in `internal/adapters/stt/giggy/realtime.go`: after the
`generation_created` + UUID admission, loop `readWS` (bounded by `handshakeTimeout`) until
`ready`:

- `generation_updated` (any `status`) and other unknown benign frames → log at debug and
  continue; if a skipped frame carries a generation UUID, it must match the admitted one
  (`generationID()` already reads both `generation_uuid` and `generation.generation_uuid`),
  else `ProtocolError{"generation uuid mismatch"}`.
- `ready` → existing validation (UUID match, `sampleRateHz` 0-or-16000) and return
  `(id, attempt)`.
- `transcription` / `final` / `error` / `credits_*` before `ready` → `ProtocolError`.

No new event fields required (the `status` field is ignored). Post-`ready` reader loop already
ignores `generation_updated` via its `default` case — no change there.

---

## 3. Voice default — valid German voice

Replace the stale docs-example UUID `93d2b122-9dc4-53a6-8ad9-44ebd14e229d` (not in the live
`GET /v1/voices` list) with the confirmed German voice **`912cc55b-d819-5eda-9d89-df2ec59bb565`
("Adler B.")** in:

- `internal/adapters/tts/giggy/adapter.go` `defaultVoice`
- `internal/core/config/env.go` `defaults()` `Giggy.TTS.DefaultVoice`
- `internal/core/config/config_test.go` `TestGiggyDefaults` assertion
- `docs/giggy.md` + `README.md` env table
- (historical `docs/plans/giggy-tts.md` is read-only; leave it)

`SpeakOptions.Voice` and `INSTEADLY_GIGGY_TTS_VOICE` continue to override; a bad id still
surfaces at synthesis time (§1.4).

---

## 4. Live smoke + docs

- `internal/app/giggy_live_test.go`: no structural change needed (it already checks `Close`
  err and drains `Audio()` after `Close`, paces 20 ms, uses ≥4-word German, runs TTS→live
  STT→batch). Confirm it still passes with the new REST transport and the new default voice;
  if the voice must be pinned explicitly, pass `ports.SpeakOptions{Voice: …}` — but the new
  default should be used as-is.
- `docs/giggy.md`: rewrite §"Endpoint and authentication", §"Wire protocol" (TTS REST body +
  `audio/pcm;rate=24000`, drop WS `stream-input`/`isFinal`), §"Audio conversion" (body bytes,
  no base64), §"Port behaviour" (POST-at-Close, Speak does no I/O), §"STT handshake"
  (`generation_updated` tolerated), §"Known caveats" (default voice is "Adler B."; audio is
  emitted after Close). Fix the stale default voice UUID in the config table.
- `README.md`: update `INSTEADLY_GIGGY_TTS_VOICE` default.
- `PROGRESS.md`: append the session entry (what was done, files, exact commands + results,
  what remains) and update "Status at a glance" / chunk table.
- `docs/plans/README.md`: stage-4 row already present — leave `pending` (Orchestrator marks
  merged).

---

## 5. Ordered steps (each with verify)

1. **TTS transport rewrite** (`adapter.go` + `realtime.go`): REST reader lifecycle, drop WS.
   Verify: `go test ./internal/adapters/tts/giggy/ -run 'Test' -count=1`.
2. **TTS fake-server tests** (`realtime_test.go`, `helpers_test.go`, `abort_test.go`,
   `race_test.go`, `integration_test.go`): replace `newRealtimeServer` (WS) with an
   `httptest` handler that records method/path/headers/JSON body and streams a progressive
   `audio/pcm` 24 kHz body (a sine/int16 buffer, optionally split across multiple `Write`s +
   `Flush`). `audio_test.go` stays. Verify: `go test ./internal/adapters/tts/giggy/ -race -count=1`.
3. **STT handshake fix + regression test** (`realtime.go` `handshake`; `realtime_test.go`):
   insert `generation_updated(queued)` + `generation_updated(processing)` into `defaultScript`
   and the ordering table; add `TestRealtimeHandshakeToleratesGenerationUpdated` (positive)
   and a `generation_updated` UUID-mismatch negative. Verify:
   `go test ./internal/adapters/stt/giggy/ -race -count=1`.
4. **Voice default + config**: update §3 files. Verify: `go test ./internal/core/config/ -run Giggy -count=1`.
5. **Integration fake** (`internal/app/giggy_integration_test.go`): fake TTS becomes an HTTP
   handler at exact `/v1/text-to-speech` (assert method/path/auth/body `mode=streaming`/
   `output_format=pcm_24000`/`voice_id`; stream a body), fake STT emits the real handshake
   sequence. Update assertions (TTS path/body, STT handshake). Verify:
   `go test ./internal/app/ -run Giggy -count=1 -race`.
6. **Docs + PROGRESS** (§4). Verify: no diff surprises (`git diff --stat`).
7. **Full gate**: `make verify` (lint → test → check-deps → build-go) and a no-env boot
   (`go run ./cmd/...` smoke or the existing no-env boot test) green.
8. **Gated live smoke** (user approval, real key, once):
   `LIVE_GIGGY=1 GIGGY_API_KEY=… make live-test-giggy` → PASS.

---

## 6. Test matrix

| Layer | Cases |
|---|---|
| TTS fake HTTP | POST path `/v1/text-to-speech`; `xi-api-key` (no `Authorization`); body `text`/`voice_id`/`mode:"streaming"`/`output_format:"pcm_24000"`; default vs override voice; full text→640-byte-frame flow; concatenated-`FeedText` == single-`FeedText` (split-delta equivalence); 24→16 resample golden (reuse `audio_test`); odd-byte body → `ProtocolError`; non-2xx → `APIError` (detail + error shapes); `Close` ctx deadline; `Abort` before text (no POST) / during body (cancel, no flush) / after `Close`; `FeedText` after close/abort; feed validation; `-race` feed/close, abort/close/feed, concurrent `Close`; goroutine exit |
| STT fake WS | handshake ordering negatives still fail; **new** `generation_updated`(queued/processing) between `generation_created` and `ready` → success; `generation_updated` UUID mismatch → error; `transcription` before `ready` → error; full flow with real sequence |
| Integration | full chain booked/finished; TTS REST body/query/auth; STT handshake sequence; 640-byte non-silent outbound; single `stop`; key never logged |
| Live smoke (gated) | TTS→canonical frames→live STT final→batch; ≥4-word German; 20 ms pacing; not run by `make verify` |

---

## 7. Definition of done

- `LIVE_GIGGY=1 GIGGY_API_KEY=… make live-test-giggy` passes (verified once, user approval).
- `make verify` green; no-env boot works.
- `internal/core/ports`, `domain`, telephony/Twilio, dialogue, runner/agent, scheduler, web
  UI, Mistral adapters untouched; no new Go deps; `INSTEADLY_*` only in app config; live test
  reads only `LIVE_GIGGY`/`GIGGY_API_KEY`; no stray `internal/app/data/` committed.
- Docs (`docs/giggy.md`, `README.md`), `PROGRESS.md`, `docs/plans/README.md` (pending row)
  updated; `docs/plans/giggy-live-fixes.md` committed with the PR.

---

## 8. Risks

- **REST is not incremental:** audio is produced only after `Close` (one POST). Mitigation:
  the agent already feeds full-segment text then `Close`+drains `Audio()` (`speak.go`), so no
  agent change and no latency regression vs current usage; documented in `docs/giggy.md`.
- **Chunked/unknown-length body:** reader must loop `Read` to `io.EOF`; never size by
  `Content-Length`. Covered by a fake that streams in multiple writes.
- **Speak no longer fails at open:** provider errors move to `Close`. The live test and agent
  already check `Close`; documented.
- **Default voice ("Adler B.") availability:** confirmed in the live account today; if it is
  later removed, the live smoke fails → the operator pins `INSTEADLY_GIGGY_TTS_VOICE` or a
  per-call `SpeakOptions.Voice`. No runtime voice lookup is added (keeps `Speak` I/O-free).
- **Dead-code removal:** deleting WS keeps the codebase clean but must not drop the shared
  `coder/websocket` dep (STT still needs it) — verify with `go mod tidy`-noop + `check-deps`.
