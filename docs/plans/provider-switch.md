# Stage 7 — Retire Mistral, switch active stack to Giggy + DeepSeek

Base `main` @ `5427a56`. Stages 5–6 merged (DeepSeek dialogue adapter, Giggy TTS modes + STT
batch fast). Objective: active stack = Giggy STT/TTS + DeepSeek `deepseek-flash` dialogue;
Mistral retired everywhere (config, wiring, live harnesses, docs, adapter packages).

## Decision: (a) migrate the M0/M1 integration fakes now, then delete Mistral entirely

Choose **(a)**: migrate `m0/m1_integration_test.go` off the fake Mistral server onto the
already-existing fake Giggy server + a new fake DeepSeek SSE chat server, then delete the
Mistral adapter packages in this same stage.

Rationale:
- `internal/app/giggy_integration_test.go` **already** provides a proven loopback `giggyFake`
  (TTS REST fast + streaming, STT WebSocket) and a hand-rolled `ports.Dialogue`, and already
  reuses the m0 fixtures (`integrationHarness`, `integrationTelephony`, `integrationSession`,
  `utteranceFrames`, `slotStart/End`, `integrationClinic`). All files share `package app_test`,
  so the fakes are already package-visible.
- DeepSeek's chat protocol is OpenAI-compatible SSE (`choices[].delta.{content,tool_calls}` +
  `finish_reason`), i.e. the **same** SSE shape the current fake Mistral `serveChat` emits.
  Only the request path (`/chat/completions` vs `/v1/chat/completions`) and extra request
  fields (`thinking`, `tool_choice`, `max_tokens`, `model`, `stream`, `temperature`) differ;
  the fake can ignore the extra fields.
- The M0/M1 assertions are mostly transport-agnostic (outcome/attempts/clears/hangup/history
  roles/tool-results). Only two Mistral-specific observations need adaptation (see Risks):
  STT `context_bias` hints (drop; Giggy has none) and the barge-in `ttsDelay` (use Giggy
  **streaming** TTS for that one test).
- (b) performs the same config/live/docs/Makefile work but leaves `internal/adapters/*/mistral`
  + the m0/m1 integration tests importing them, deferring risk with no net reduction and
  violating "no Mistral in the active stack" until an extra stage.

## File list

### Delete
- `internal/adapters/stt/mistral/` (11 files)
- `internal/adapters/tts/mistral/` (16 files)
- `internal/adapters/dialogue/mistral/` (15 files)
- `internal/app/mistral_live_test.go` (also the sole home of `captureInfoLiveTool`/`liveOutcomeSchema`)
- `docs/mistral.md`

### Edit — config
- `internal/core/config/config.go`: remove `Mistral`/`MistralSTT`/`MistralTTS`/`MistralDialogue`
  structs, the `Config.Mistral` field, `mistralTTSModes`, `validateMistral`,
  `validateMistralBaseURL`, the `validateMistral()` call, and the 8 `mistral.*` `Summary` keys.
  Provider enums → `aiProviders = {stub, giggy}`, `ttsProviders = {stub, giggy}`,
  `dialogueProviders = {stub, openai, deepseek}`. Update the `STT`/`TTS`/`Dialogue` type
  comments and the package doc (drop "Mistral").
- `internal/core/config/env.go`: remove the 9 `INSTEADLY_MISTRAL_*` registry entries, the
  Mistral block in `defaults()`, and the `c.Mistral.BaseURL` trim in `load()`.

### Edit — app wiring
- `internal/app/providers.go`: drop `dialoguemistral`/`sttmistral`/`ttsmistral` imports; remove
  the `mistral` cases and the `mistral config.Mistral` params from `buildSTT`, `buildTTS`,
  `buildDialogue`.
- `internal/app/app.go`: update the three `build*` call sites to stop passing `cfg.Mistral`
  (`buildSTT(cfg.STT, cfg.Giggy, log)`, `buildTTS(cfg.TTS, cfg.Giggy, log)`,
  `buildDialogue(cfg.Dialogue, cfg.OpenAI, cfg.DeepSeek, log)`).

### Edit — non-live tests (must stay green)
- `internal/core/config/config_test.go`: remove `TestMistralDefaults`, `mistralProviderEnv`,
  `TestMistralEnvOverrides`, `TestMistralBaseURLValidation`, `TestMistralDelayValidation`,
  `TestMistralModelAndVoiceValidation`, `TestMistralTTSModeValidation`,
  `TestMistralAPIKeyRequiredPerProvider`, `TestMistralAPIKeyOptionalForAllStub`,
  `TestUnprefixedMistralKeyIgnored`; drop the Mistral lines from `TestSummaryNoSecrets`
  (env + `wantKeys`) and the two `mistral tts/stt without giggy key` blocks (919–930).
- `internal/core/config/c7_test.go` (line 165) and `deepseek_test.go` (line 55): reword the
  one-line comment ("stub/mistral" → "stub").
- `internal/app/app_test.go`: remove `mistralCfg`, `TestNewWiresMistralProviders`, the
  all-mistral wiring test, `TestNewRejectsMistralMissingKey`; replace with a
  `giggy+deepseek` wiring/rejection test (mirror `TestNewWiresMistralProviders` for the new
  providers) and keep the "missing key rejected" coverage for giggy/deepseek.
- `internal/httpapi/server_test.go` (line 45): drop `Mistral:` from the hand-built `Config`.
- `internal/core/recorder/wav.go` (line 10) and `internal/core/agent/vad_test.go` (line 222) and
  `internal/adapters/dialogue/openai/session_test.go` (line 548): reword the historical
  "Mistral" comment references (no behavior change).

### Edit — integration fakes (decision (a))
- `internal/app/m0_integration_test.go`: delete `fakeMistral`/`serveSTT`/`serveTTS`/`serveChat`,
  `integrationAPIKey`, and the `dialoguemistral`/`sttmistral`/`ttsmistral` imports. Rewrite
  `integrationHarness` to hold `speech *giggyFake` + `chat *fakeDeepSeek` (drop the `mistral`
  field); rewrite `newHarness`/`newHarnessWith` to wire `sttgiggy` + `ttsgiggy` (fast) +
  `dialoguedeepseek` against the loopback servers. Keep the telephony/session/fixture code
  (`integrationTelephony`, `integrationSession`, `utteranceFrames`, `speechPCMFrame`,
  `tonePCMFrame`, `holdTonePCM`, `slotStart/End`, `integrationClinic`, `bookedScript`).
  Add a new `fakeDeepSeek` SSE server (reuse `sseLine`; path `/chat/completions`; parse only
  `messages`/`tools`, ignore the extra DeepSeek request fields).
- `internal/app/m1_integration_test.go`: replace every `h.mistral.*` with the new harness
  fields (`h.speech.sttFinals`, `h.speech.ttsDelay`, `h.chat.chatHistory`, `h.speech.sttStreams`,
  `h.chat.chatCount`, `h.chat.toolResults`). Add the `sttFinals`/`ttsDelay` knobs to `giggyFake`
  (per-connection finals; per-text delay on the **streaming** TTS path).
- `internal/app/giggy_integration_test.go`: `newGiggyHarness` builds `integrationHarness`
  inline and does not reference the `mistral` field — confirm it still compiles after the
  field rename; no logic change.

### Edit — live harnesses (`//go:build live`)
- `internal/app/m0_live_test.go`, `m1_live_test.go`: swap `ttsmistral`/`sttmistral`/
  `dialoguemistral` → `ttsgiggy`(fast)/`sttgiggy`/`dialoguedeepseek`. Gates: `LIVE_GIGGY=1` +
  `GIGGY_API_KEY` and `LIVE_DEEPSEEK=1` + `DEEPSEEK_API_KEY`. Keep M0/M1 assertions
  (booked/outcome, barge-in clear, exactly-one attempt, non-zero outbound audio, key hygiene).
  Verify `synthesizeInbound` (m1) works with Giggy fast TTS (audio only at `Close` — same
  `Speak→FeedText→Audio()→Close` shape already proven by `TestLiveGiggy`).
- `internal/app/m0_phone_live_test.go`, `m1_phone_live_test.go`: assert
  `cfg.STT/TTS.Provider == "giggy"` and `cfg.Dialogue.Provider == "deepseek"`. Gates:
  `LIVE_GIGGY=1`+`GIGGY_API_KEY`, `LIVE_DEEPSEEK=1`+`DEEPSEEK_API_KEY`, plus `LIVE_TWILIO=1`
  (keep `LIVE_M0_PHONE`/`LIVE_M1_PHONE`, `TEST_PHONE`, `LIVE_M1_IVR`/`TEST_IVR_PHONE`). Update
  the operator comment to document that `config.Load()` reads `INSTEADLY_STT_PROVIDER=giggy`,
  `INSTEADLY_TTS_PROVIDER=giggy`, `INSTEADLY_DIALOGUE_PROVIDER=deepseek`,
  `INSTEADLY_GIGGY_API_KEY`, `INSTEADLY_DEEPSEEK_API_KEY`.
- Add `internal/app/deepseek_live_test.go`: small gated `TestLiveDeepSeek` smoke (real chat →
  one `capture_info` tool call → `finish_call` outcome), replacing the lost real-dialogue
  evidence; re-add `captureInfoLiveTool`/`liveOutcomeSchema` helpers there.

### Edit — Makefile
- Remove `live-test-mistral` target + its `.PHONY` entry. Keep `live-test-m0`,
  `live-test-m1`, `live-test-m0-phone`, `live-test-m1-phone`, `live-test-giggy`. Add
  `live-test-deepseek` (for the new smoke). Update any inline env comments.

### Edit — docs
- `README.md`: remove the 8 `INSTEADLY_MISTRAL_*` env rows; set
  `INSTEADLY_STT_PROVIDER`/`INSTEADLY_TTS_PROVIDER` enum to `stub, giggy`,
  `INSTEADLY_DIALOGUE_PROVIDER` to `stub, openai, deepseek`; rewrite the provider-list paragraph
  and the live-test table (drop `live-test-mistral`; m0/m1/phone → Giggy+DeepSeek gates; add
  `live-test-deepseek`); update the adapter tree line and the status header to "Giggy STT/TTS +
  DeepSeek dialogue active". Leave the historical C2–C4 "real-Mistral gate passed" status rows.
- `docs/architecture.md`: update the provider-enum line (126–127); replace the "Mistral adapters
  (C2)" section (442–463) with a short "speech/dialogue adapters" pointer to `giggy.md`/
  `deepseek.md`/`openai.md`; fix the "STT/TTS stay on Mistral in C7" note (522) and the chunk
  table (542–544) to mark Mistral as retired history.
- `DESIGN.md`: add a one-line note at the top that the active stack is now Giggy (STT/TTS) +
  DeepSeek (dialogue); leave §3.2 Mistral product research and C1–C4 historical text as-is.
- `PROGRESS.md`: add a Stage-7 session entry and update "Status at a glance" / "Current chunk" /
  "First action of the next session": Mistral retired, Giggy+DeepSeek active; remove the "phone
  harnesses still hard-require mistral" note.
- `docs/plans/README.md`: leave the stage-7 row `pending` (Orchestrator marks merged).
- Historical `plans/*` and cross-reference mentions in `docs/{agent,giggy,deepseek,openai,recording}.md`
  stay as design history; only fix `docs/agent.md`'s live-test recipe (300–306) if time permits
  (low-risk env-string update).

## Live-gate / env matrix

| Harness | Arming gates | Keys (gate check) | Config source |
|---|---|---|---|
| `TestLiveGiggy` (unchanged) | `LIVE_GIGGY=1` | `GIGGY_API_KEY` | direct `ttsgiggy`/`sttgiggy` |
| `TestLiveDeepSeek` (new) | `LIVE_DEEPSEEK=1` | `DEEPSEEK_API_KEY` | direct `dialoguedeepseek` |
| `TestLiveM0NoPhone` | `LIVE_GIGGY=1`, `LIVE_DEEPSEEK=1` | `GIGGY_API_KEY`, `DEEPSEEK_API_KEY` | direct adapters |
| `TestLiveM1NoPhone` | `LIVE_GIGGY=1`, `LIVE_DEEPSEEK=1` | `GIGGY_API_KEY`, `DEEPSEEK_API_KEY` | direct adapters |
| `TestLiveM0Phone` | `LIVE_M0_PHONE=1`, `LIVE_TWILIO=1`, `LIVE_GIGGY=1`, `LIVE_DEEPSEEK=1` | `GIGGY_API_KEY`, `DEEPSEEK_API_KEY`, `TEST_PHONE` | `config.Load()` → `STT=giggy`,`TTS=giggy`,`Dialogue=deepseek`, Twilio + tunnel, `INSTEADLY_GIGGY_API_KEY`, `INSTEADLY_DEEPSEEK_API_KEY` |
| `TestLiveM1Phone` | `LIVE_M1_PHONE=1`, `LIVE_TWILIO=1`, `LIVE_GIGGY=1`, `LIVE_DEEPSEEK=1` (+`LIVE_M1_IVR=1`→`TEST_IVR_PHONE`) | `GIGGY_API_KEY`, `DEEPSEEK_API_KEY`, `TEST_PHONE` | `config.Load()` as above |

No-env boot stays `stub` (defaults already stub for STT/TTS/Dialogue).

## Ordered steps (with verify)

1. Config removal (`config.go`, `env.go`) → `go test ./internal/core/config/...` after updating
   `config_test.go`/`c7_test.go`/`deepseek_test.go`.
2. Wiring removal (`providers.go`, `app.go`, `app_test.go`, `httpapi/server_test.go`) →
   `go test ./internal/app/... ./internal/httpapi/...`.
3. Integration-fake migration (decision (a)): rewrite `m0_integration_test.go`, add `fakeDeepSeek`,
   extend `giggyFake` with `sttFinals`/`ttsDelay`, migrate `m1_integration_test.go` →
   `go test -race -count=1 ./internal/app/...` (M0/M1 + Giggy swapability all fake-only, green).
4. Delete Mistral adapter packages + `mistral_live_test.go` → `go build ./...` + `go vet ./...`.
5. Live harness rewrite + new `deepseek_live_test.go` →
   `go vet -tags live ./internal/app/...` (compile-only; **no live call in this stage**).
6. Makefile targets → `make -n live-test-m0 live-test-m1 live-test-giggy live-test-deepseek`
   (dry-run resolves).
7. Docs (README, architecture, delete mistral.md, DESIGN note, PROGRESS, plans/README).
8. Full gate: `make verify` (lint + `go test -race ./...` + check-deps + build-go) green; confirm
   `internal/app/data/` stays untracked.

## Test matrix

| Suite | Kind | Expected |
|---|---|---|
| `internal/core/config` | unit | all green, no `mistral` symbol |
| `internal/app` (default, no live tag) | fake-only integration | M0/M1 booked/outcome/barge/IVR/hold/repair + `TestGiggySwapability*` + `app_test` wiring |
| `internal/httpapi` | fake | `server_test` green |
| `go test -race -count=1 ./...` | full | green (fake-only) |
| `go vet ./...` + `go vet -tags live ./internal/app` | static | clean |
| `make verify` | lint+test+deps+build | green |
| gated live (`-tags live`) | real | **run only by Orchestrator after merge** |

## Definition of Done

- `grep -rni mistral --include='*.go'` returns **nothing** outside historical `plans/*` and the
  DESIGN/history notes (and any intentionally-kept historical comments). `docs/mistral.md` gone;
  no `INSTEADLY_MISTRAL_*` in env registry/README.
- `config` enums: STT/TTS `{stub, giggy}`, dialogue `{stub, openai, deepseek}`; `Summary()` has no
  `mistral.*` keys; no-env `config.Load()` boots `stub` and validates.
- `make verify` green; default tests fake-only; no live call in this stage; no new Go deps.
- Live harnesses compile under `-tags live` with the Giggy/DeepSeek gates documented; `make`
  targets `live-test-m0|m1|m0-phone|m1-phone|giggy|deepseek` exist; `live-test-mistral` gone.
- `internal/app/data/` remains untracked (not committed).

## Risks

1. **M1 barge-in timing** — Mistral WS-TTS `ttsDelay` held a segment in-flight; Giggy fast TTS
   delivers at `Close`. Mitigation: run the barge-in integration test on Giggy **streaming** TTS
   (fake already streams PCM) with a per-text delay; keep other M1 tests on fast mode.
2. **STT hint loss** — Giggy STT rejects `context_bias`, so the M0 `hints == [clinic]` assertion
   has no equivalent; drop it and rely on the prompt/capture path for clinic-name coverage.
3. **DeepSeek request shape** — fake must ignore `thinking`/`tool_choice`/`max_tokens`/`model`/
   `stream`/`temperature` and only read `messages`/`tools`; SSE emitter is otherwise reusable.
4. **Shared-harness coupling** — `integrationHarness` field rename must keep `newGiggyHarness`
   (giggy_integration_test.go) compiling; verify the full `./internal/app` package together.
5. **Phone harness key split** — operator must export both the arming key and the
   `INSTEADLY_*` config key; document the exact export line in the harness comment to avoid a
   silent `stub` boot.
