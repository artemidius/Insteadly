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

## Provider switch: Giggy speech + DeepSeek dialogue (2026-12-17, run 2)

Approved at kickoff: drop Mistral; Giggy for STT/TTS; DeepSeek `deepseek-flash` for dialogue.
Repo `artemidius/Insteadly`, base `main` (`357c1a2`). Merge authority: granted (squash, delete branch).

**Decisions:** Giggy TTS mode is configurable (`INSTEADLY_GIGGY_TTS_MODE`): default `fast`
(cheap; MP3), switchable to `streaming` (progressive PCM). Live STT stays streaming; batch
`TranscribeFile` moves to `mode=fast`. Mistral adapters/config/env/live tests/docs are retired
(removed) — git history keeps them. Merge authority is the same as run 1.

**Boundaries:** no Twilio adapter changes; no runner/agent/scheduler/web UI changes; no
port/domain changes; all default tests fake; live tests gated; no new deps except a pure-Go
MP3 decoder required for the Giggy Fast TTS mode.

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| 5 | DeepSeek dialogue adapter (`internal/adapters/dialogue/deepseek`) + config/wiring — OpenAI-compatible SSE, tool calls, non-thinking low-latency, model `deepseek-flash` | `feat/deepseek-dialogue` | `docs/plans/deepseek-dialogue.md` | ✅ merged PR #23 (26b7e7d) |
| 6 | Giggy TTS mode switch + batch STT fast — `INSTEADLY_GIGGY_TTS_MODE` fast(default)/streaming; fast via MP3 (pure-Go decode), streaming via PCM; STT `TranscribeFile` mode=fast | `feat/giggy-tts-modes` | `docs/plans/giggy-tts-modes.md` | ✅ merged PR #24 (2dd31ec) |
| 7 | Retire Mistral + provider switch — remove Mistral adapters/env/config/live tests/targets/docs; add `deepseek` dialogue provider; phone/no-phone live harnesses → Giggy+DeepSeek gates; docs + PROGRESS | `feat/provider-switch` | `docs/plans/provider-switch.md` | ✅ merged PR #25 (5ac2560) |
| 8 | **Live-gate robustness (from the first real runs)** — STT handshake buffer (64→~10 s) so Giggy's 10 s STT handshake can't overflow the listener; M0 live harness paced feeding; DeepSeek live-smoke script asks to finish | `feat/live-gate-fixes` | `docs/plans/live-gate-fixes.md` | ✅ merged PR #26 (cb8ea5c) |
