# Giggy speech adapters — Stage 3 (integration + gated live smoke + docs)

Base `main` @ `84621da` (Stage 1 merged PR #19, Stage 2 merged PR #20). Branch
`feat/giggy-integration`. Both adapters exist and are **not** rewritten unless a genuine bug
is exposed (flagged in §11). This stage proves swapability and readiness, then finalizes docs.

## 1. Goal & scope

1. **Swapability integration test** (default, zero real traffic): real `ttsgiggy` + real
   `sttgiggy` adapters wired through the real `agent` + `runner` core path, driven against
   in-repo loopback fake Giggy WebSocket servers, proving the full chain
   *caller canonical audio → Giggy live STT final → dialogue → Giggy stream-input TTS →
   canonical outbound audio → booked/finished*.
2. **Gated live smoke** (`//go:build live`): real Giggy TTS → canonical frames → real Giggy
   live STT round-trip, plus a batch `TranscribeFile` case. SKIPs without the gates; **not**
   run by the Coder — the Orchestrator runs it post-merge with user approval.
3. **Docs + PROGRESS**: finalize `docs/giggy.md` (limits, costs, protocol caveats),
   `README.md` (live-test row), `docs/architecture.md` (provider list + Giggy section),
   `PROGRESS.md` session entry, `docs/plans/README.md` stage-3 row.

## 2. Binding constraints (checked)

- **No edits** to telephony/Twilio, dialogue, runner/agent, scheduler, web UI, or the Mistral
  adapters. Giggy adapters are read-only here.
- **No port/domain change**, **no new Go deps**, **no port/domain/port change**, no
  `INSTEADLY_*` additions. Default tests use fake servers only; the live smoke is gated and
  skipped by default.
- Live tests read `LIVE_GIGGY` / `GIGGY_API_KEY` unprefixed (exactly like `LIVE_MISTRAL` /
  `MISTRAL_API_KEY` in `mistral_live_test.go`); never app config, never `.env`.
- `make verify` green without Docker/Node/credentials; no-env boot green; no real-phone/Twilio
  live work in this stage.

## 3. Verified wire facts (pin the fake servers to these)

Both adapters allow loopback `http` base URLs (`isLoopbackHost`), so a single `httptest.Server`
is a valid `BaseURL` for both. Auth is `xi-api-key`, never `Authorization`.

**TTS stream-input WS** (`/v1/text-to-speech/{voice}/stream-input?output_format=pcm_24000&inactivity_timeout=180`):
client first frame merges `{"text":"…","voice_settings":{"speed":1}}`, later `{"text":"…"}`,
terminal `{"text":""}`; server replies `{"audio":"<b64 int16 LE 24 kHz>","segment":n}` then
`{"isFinal":true}` (terminal — adapter closes its side and flushes the resampler tail locally).

**STT live WS** (`/v1/audio/transcriptions`): client sends `start`, server replies
`generation_created` (`generation_uuid`) then `ready` (`generation_uuid`, `attempt`,
`sampleRateHz:16000`); client sends headerless binary LINEAR16 16 kHz frames then
`{"type":"stop"}`; server replies cumulative `transcription` previews
(`generation_uuid`,`attempt`,`sequence` strictly increasing,`is_final:false`,`replace:true`,
`alternatives[0].transcript`) → `input_complete` → final `transcription` (`is_final:true`).
The adapter's own `defaultScript` (realtime_test.go) is the exact shape to mirror (attempt=1).

**STT batch HTTP** (live smoke only; adapter `batch_test.go` already covers it): POST
`/v1/audio/transcriptions?mode=batch` (raw WAV, `xi-api-key`) → 202 `generation.generation_uuid`
→ poll `GET /v1/generations/{uuid}` → `completed` + `result.url` → fetch artifact **without**
the key → `{"text":"…"}`.

## 4. Integration test (`internal/app/giggy_integration_test.go`, `package app_test`, no tag)

Reuse from `m0_integration_test.go` (same package): `integrationSession`,
`readyIntegrationSession`, `integrationTelephony`, `newIntegrationSession`, `utteranceFrames`,
`speechPCMFrame`, `wsWriteJSON`, `wsReadJSON`, `writeWSBestEffort`. Add only Giggy-specific
pieces:

- `giggyFake` — one `httptest.Server` + `http.ServeMux`:
  - `HandleFunc("/v1/text-to-speech/", …)` records `xi-api-key` (asserts non-`Authorization`),
    the voice path and `output_format`/`inactivity_timeout` query, drains text frames to the
    empty terminal, then emits a split int16-LE-24 kHz audio delta + `{"isFinal":true}` (local
    `sineInt16`/`int16SamplesBytes`, copied from the TTS adapter's helpers).
  - `HandleFunc("/v1/audio/transcriptions", …)` records `xi-api-key`, reads `start`, replies
    `generation_created` + `ready`, reads binary frames until `stop`, replies one partial +
    `input_complete` + final `transcription` (mirror the adapter's `defaultScript`, attempt=1).
- `giggyFakeDialogue` — hand-rolled `ports.Dialogue`/`DialogueSession`/`AssistantTurn` with the
  deterministic 3-step booked script (mirror `bookedScript()`): turn 1 text `"Einen Moment
  bitte."` + `propose_slot`; turn 2 `confirm_booking`; turn 3 text `"Gerne, der Termin ist
  gebucht."` + `finish_call(booked)`. This keeps the subject on the two Giggy adapters and
  avoids coupling the test to Mistral/OpenAI.
- `newGiggyHarness(t)` — `ttsgiggy.New` + `sttgiggy.New` against `srv.URL` (loopback http
  allowed), `local.New(t.TempDir())`, seed a `scheduled` order, `agent.New`, `runner.New` with
  `integrationTelephony` (exactly the m0 wiring, minus Mistral).
- `TestGiggySwapabilityFullChain` — `sendProgress()` → `session.sendFrames(utteranceFrames())`
  → `runner.Run` → assert booked/finished + `attempts==1`; STT saw headerless binary canonical
  frames + `xi-api-key` + `stop` once; TTS saw `xi-api-key` + the 4 expected texts (disclosure,
  purpose, two replies) and emitted non-silent 640-byte frames to telephony; `hangup==1`;
  hygiene (fake key absent from logs).

## 5. Gated live smoke (`internal/app/giggy_live_test.go`, `package app_test`, `//go:build live`)

`TestLiveGiggy` mirrors `TestLiveMistral`. Gate + skip:
`os.Getenv("LIVE_GIGGY") != "1"` or `GIGGY_API_KEY == ""` → `t.Skip`. Single 3–4 min ctx.

1. **TTS**: `ttsgiggy.New({APIKey: key})` → `Speak` →
   `FeedText("Guten Tag. Ich möchte bitte einen Termin vereinbaren.")` (Giggy requires 4+
   words per request; shorter text can clip/rush/fail) → drain `Audio()` → assert all frames
   `len==domain.FrameBytes` and non-empty; log only the count.
2. **Live STT**: `sttgiggy.New({APIKey: key})` → `TranscribeStream({Language:"de"})` → feed
   the frames **paced 20 ms/frame** → `Close` → collect events; assert the final (lowercased)
   contains `"guten"`.
3. **Batch**: `TranscribeFile` over the concatenated raw canonical PCM (adapter wraps the WAV)
   → assert non-empty text containing `"guten"` (batch is lowest priority; bounded by ctx).
No key, transcript, or audio is ever logged.

`Makefile`: add `live-test-giggy: go test -tags live -count=1 -run '^TestLiveGiggy$$' -v
./internal/app` and append to `.PHONY`. Runs `go vet -tags live ./...` clean and skips with no
env (like the other live targets).

## 6. Docs + PROGRESS changes

- `docs/giggy.md` — replace "Live smoke (later stage)" with "Integration & swapability test"
  and "Live smoke (gated)" (`LIVE_GIGGY=1 GIGGY_API_KEY=… make live-test-giggy`); add "Limits
  & costs" (8,000-char TTS text buffer, ≤64 KiB delta, `inactivity_timeout=180` fixed, live
  STT 8,000 credits/hr + 5-minute blocks, batch 2,000 credits/hr lowest priority) and "Known
  protocol caveats" (settings merged on first text frame; `input_complete` before final; no
  segments/timestamps/diarization; `xi-api-key` not Bearer; default voice is the docs' public
  example — confirm live; minimum 4 words per TTS request or it clips/rushes/fails).
- `README.md` — add the `make live-test-giggy` row to the Makefile table (Giggy provider/env
  rows already exist from Stage 1/2).
- `docs/architecture.md` — add `giggy` to the `STT`/`TTS` provider list in the composition-root
  section, and a short "Giggy speech adapters" paragraph after "Mistral adapters (C2)".
- `PROGRESS.md` — new session entry (Europe/Vienna): Stage 3 merged (PR #21); Giggy STT/TTS
  swapability proven with fake servers, gated live smoke ready but not yet run (needs
  `LIVE_GIGGY=1` + `GIGGY_API_KEY` + approval); note real-phone M0/M1 still need live runs —
  Twilio works now but Mistral credit is blocked; this run covers Giggy for STT/TTS only.
- `docs/plans/README.md` — **leave the stage-3 row `pending`**; the Orchestrator marks it
  `✅ merged` after merge (as for stages 1–2). The Coder PR does not touch it.

## 7. Files

New: `internal/app/giggy_integration_test.go`, `internal/app/giggy_live_test.go`
(`//go:build live`), `docs/plans/giggy-integration.md` (this file).
Modified: `Makefile`, `docs/giggy.md`, `README.md`, `docs/architecture.md`, `PROGRESS.md`.
(`docs/plans/README.md` is left to the Orchestrator — the Coder PR does not touch it.)

## 8. Ordered implementation steps (each with verify)

1. Write `internal/app/giggy_integration_test.go` (fake servers + fake dialogue + harness +
   `TestGiggySwapabilityFullChain`).
   → `go test -race -count=1 -run TestGiggySwapabilityFullChain ./internal/app`
2. Write `internal/app/giggy_live_test.go` (`//go:build live`) + Makefile target.
   → `go vet -tags live ./...`; `go test -tags live -count=1 -run '^TestLiveGiggy$' ./internal/app` → **SKIP** (no env).
3. Docs: `docs/giggy.md`, `README.md`, `docs/architecture.md` (NOT `docs/plans/README.md` —
   the Orchestrator flips the stage-3 row to merged).
4. `PROGRESS.md` session entry.
5. Full gate: `make verify` + no-env boot (`go run ./cmd/insteadly` → stub providers) +
   `go test -race -count=1 ./...` green.

## 9. Test matrix (all fake, zero real traffic)

Integration (default): booked full chain with real Giggy STT+TTS (fake telephony + fake
dialogue); `xi-api-key` (never `Authorization`) on both upgrade paths; TTS query
`output_format=pcm_24000`/`inactivity_timeout=180`; TTS settings-merged first frame + terminal
`{"text":""}`; STT `start` + headerless binary frames + single `stop`; partial→`input_complete`
→final with `attempt`/`sequence`/`replace` fences; outbound 640-byte non-silent frames; hangup
==1; booked/finished + attempts==1; key never in logs. Batch `TranscribeFile` remains covered
by the adapter's own `batch_test.go` (Stage 2) and the live smoke.
Live (`-tags live`, SKIP without gates): 4+ word TTS input → canonical frames → live STT
round-trip final contains `"guten"`; `TranscribeFile` batch text contains `"guten"`;
key/transcript/audio never logged.

## 10. Definition of done

- `TestGiggySwapabilityFullChain` green under `-race` with **zero** real provider traffic.
- `TestLiveGiggy` compiles and **SKIPs** without `LIVE_GIGGY=1`/`GIGGY_API_KEY`; `make
  live-test-giggy` is the explicit opt-in.
- `make verify` green without Docker/Node/credentials; no-env boot green; `go vet -tags live
  ./...` clean.
- No port/domain change, no new Go deps, no Mistral/telephony/dialogue/runner/agent/scheduler/
  web edits, no Giggy adapter rewrite unless a bug is flagged.
- `docs/giggy.md`, `README.md`, `docs/architecture.md`, `PROGRESS.md` updated and committed
  (`docs/plans/README.md` is updated by the Orchestrator, not this PR).

## 11. Risks / open questions

1. **Genuine adapter bug** — if the integration test exposes one in `ttsgiggy`/`sttgiggy`,
   flag it in the PR rather than silently working around it; the fix stays scoped to that bug.
2. **Live protocol confirmation** — the TTS settings-merged-first-frame, `isFinal` terminal
   behavior, STT `generation_created`/`ready`/`input_complete`/final ordering, and the default
   voice UUID are fake-pinned today; the gated live smoke is the first real confirmation.
3. **Batch latency/cost** — `mode=batch` is lowest priority and live STT is the paid tier; the
   smoke bounds everything by ctx and never auto-resubmits.
4. **Dialogue fake fidelity** — the hand-rolled fake dialogue replays the booked script; it
   proves STT/TTS wiring, not dialogue, which is out of scope by constraint.
