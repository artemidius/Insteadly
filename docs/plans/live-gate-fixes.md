# Stage 8 — Live-gate robustness (fix the first real-run failures)

Base `main` @ `22d818d`. Stage 7 merged (Giggy STT/TTS + DeepSeek `deepseek-flash`; Mistral
retired). Objective: make the three failed live gates green without touching adapters,
telephony, runner, scheduler, or web UI.

## Root cause (confirmed)

- `TestLiveM0NoPhone` + `TestLiveM1NoPhone`: `agent: utterance queue overflow`. The
  listener's per-utterance worker queue `audioFeedBuffer = 64` (~1.28 s @ 50 fps,
  `internal/core/agent/listen.go:18`) was sized for Mistral's fast STT handshake. Giggy's
  live STT handshake blocks `TranscribeStream` for up to `handshakeTimeout = 10 s`
  (`internal/adapters/stt/giggy/adapter.go:20`), so while the worker blocks, the audio pump
  keeps forwarding frames into the 64-slot queue and overflows on frame 65. This is a real
  product risk (any first utterance started during a >~1.28 s Giggy handshake), not only a
  harness artifact.
- `TestLiveDeepSeek`: the scripted turn (`deepseek_live_test.go:50`) asks only to capture the
  reason, never to finish. After `SubmitToolResults` the model has nothing left to do and
  returns 0 tool calls and no outcome; the assertion at line 92 fails.

## Changes (minimal; one product-code line)

### 1. `internal/core/agent/listen.go`
- `audioFeedBuffer = 64` → `audioFeedBuffer = 512` (~10.24 s @ 50 fps).
- Rewrite the comment: buffer must cover the Giggy STT handshake timeout (10 s) so a first
  utterance started during the handshake cannot overflow inbound consumption. (No other code
  references the value; only the `make(chan []byte, audioFeedBuffer)` use at line 71.)
- Update the now-stale comment in `TestListenerDelayedHandshakeDrainsEveryAcceptedFrame`
  ("below the bounded 64-frame worker queue" → "below the bounded worker queue"; 57 frames
  still < 512, test unchanged).

### 2. `internal/core/agent/listen_test.go` — new focused regression test
Add `TestListenerSlowHandshakeDoesNotOverflow` (mirror the existing
`TestListenerDelayedHandshakeDrainsEveryAcceptedFrame`, but push **>64** accepted frames):
`fakeSTT{openGate: gate, script: {finals: ["spaet"]}}`, inbound =
`flatten(frames(15, silence), speechFrames(80), frames(35, silence))` → ~130 accepted frames.
Sleep 30 ms, `close(gate)`, `waitResult` → assert text `"spaet"`, no error channel, and every
accepted frame drained as one contiguous ordered window. This test FAILS at 64 and PASSES at
512, proving the fix. `fakeSTT.openGate` already blocks `TranscribeStream` (no new fake needed).

### 3. `internal/app/m0_live_test.go` — paced live feed
Start `run.Run` in a goroutine (copy M1's `runDone` pattern), `session.sendProgress()`, then
call the existing `feedPacedWhileRunning(t, session, inboundFrames, runDone)` (same
`app_test` package, `//go:build live`, defined in `m1_live_test.go:247`) instead of the
pre-run burst `for _, frame := range inboundFrames { session.inbound <- … }`. Then `<-runDone`
with a timeout and keep every existing assertion. Do **not** change
`integrationSession.sendFrames` or the credential-free fixtures' instant burst.

### 4. `internal/app/deepseek_live_test.go` — script asks to finish
Change the `SendUserTurn` text (line 50) to append:
`" Beenden Sie danach den Anruf mit dem Ergebnis abgebrochen, denn dies ist ein automatischer Test."`
and, after the second `Wait`, assert `res.Outcome != nil` **and**
`res.Outcome.Kind == domain.OutcomeAborted` (import `domain` already present).

### 5. Docs
- `PROGRESS.md`: append session log entry (Stage 8 done: buffer 512 rationale, paced M0
  feed, DeepSeek smoke script, exact commands + observed results).
- `docs/plans/README.md`: leave Stage-8 row `pending` (mark ✅ only after merge; no edit
  required this stage beyond keeping it consistent).

## Ordered steps + verify

1. Edit `listen.go` (buffer + comment) → `go test -race -count=1 ./internal/core/agent/`
2. Add + run the new test → `go test -race -count=1 -run 'TestListenerSlowHandshakeDoesNotOverflow' ./internal/core/agent/` (red at 64, green at 512).
3. Edit `m0_live_test.go` + `deepseek_live_test.go` → `go vet ./...` and
   `go test -race -count=1 -run 'TestLiveM0NoPhone|TestLiveDeepSeek' -tags '' ./internal/app` (skips, compiles only) plus a compile check with `go test -tags live -count=1 -run '^$' ./internal/app`.
4. Full: `make verify` (lint + `go test -race ./...` + check-deps + build-go) and a no-env
   boot of `cmd/insteadly` (must stay green; no provider key required to start).
5. Do not commit; leave `internal/app/data/` out of any commit (already untracked).

## Test matrix

| Scope | Command | Expect |
|---|---|---|
| agent (unit, fake-only) | `go test -race -count=1 ./internal/core/agent/` | green, incl. new slow-handshake test |
| whole repo | `make verify` | green |
| live compile | `go test -tags live -count=1 -run '^$' ./internal/app` | compiles (no live calls) |
| live gates (Orchestrator only, real keys) | `make live-test-m0`, `make live-test-m1`, `make live-test-deepseek`, `make live-test-giggy` | all pass after merge |

## DoD

- `audioFeedBuffer == 512` with a comment naming the 10 s Giggy handshake; no other
  product-code change; no adapter/port/domain/telephony/runner/scheduler/web edits; no new deps.
- New listener test proves no overflow with a blocked handshake and >64 frames; all fake tests green.
- M0 live harness feeds paced at 20 ms/frame via the shared helper; DeepSeek smoke asks to
  finish and asserts `aborted`.
- `make verify` + no-env boot green; PROGRESS updated; Stage-8 README row still `pending`;
  no `internal/app/data/` committed.

## Risks

- Buffer raise only widens the worker queue; the credential-free instant-burst tests are
  unaffected (fake STT opens instantly, and a larger queue is strictly more tolerant — no
  regression). Keep them unchanged.
- If Giggy's handshake ever exceeds ~10.24 s of buffered audio the overflow could recur; that
  is an adapter-contract edge, out of scope here (flag, don't guess).
- The DeepSeek smoke is prompt-dependent; the strengthened German instruction mirrors the
  already-passing M0/M1 wording to keep the model ending the call.
