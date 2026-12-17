# Plans — team-zygote runs

## Giggy speech adapters (2026-12-17)

Approved at kickoff. Repo `artemidius/Insteadly`, base `main` (`79d0402`).
Merge authority: granted for this run (squash, delete branch after merge).

**Boundaries:** no changes to telephony/Twilio, dialogue, runner/agent, scheduler,
web UI, or the existing Mistral adapters. No port/domain changes unless the plan flags
them and the user approves. Default tests use fake servers only; no real provider
traffic except an explicitly gated live smoke (run only with user approval).

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| 1 | Giggy TTS adapter (`internal/adapters/tts/giggy`) + its config enum/wiring — streaming WS TTS → canonical PCM16 16k, voice/config, Abort, fake-WS tests | `feat/giggy-tts` | `docs/plans/giggy-tts.md` | ✅ merged PR #19 (0d6eecf) |
| 2 | Giggy STT adapter (`internal/adapters/stt/giggy`) + its config enum/wiring — live WS + batch `TranscribeFile`, config, fake-WS/HTTP tests | `feat/giggy-stt` | `docs/plans/giggy-stt.md` | ✅ merged PR #20 (fe9a9f3) |
| 3 | Integration + live smoke + docs — swapability integration test, gated live smoke (explicit approval only), docs + PROGRESS | `feat/giggy-integration` | `docs/plans/giggy-integration.md` | ✅ merged PR #21 (a1b8ada) |
| 4 | **Live-protocol fixes (from the gated live smoke)** — STT handshake tolerates `generation_updated` before `ready`; TTS switches from the 503 WS `stream-input` to working REST `mode=streaming`; valid German default voice; live smoke passes | `feat/giggy-live-fixes` | `docs/plans/giggy-live-fixes.md` | ✅ merged PR #22 (0dde76b) |
