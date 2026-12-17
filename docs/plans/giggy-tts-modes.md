# Giggy TTS mode switch + STT batch fast (Stage 6)

- **Status:** pending
- **Branch:** `feat/giggy-tts-modes`
- **Base:** `main` @ `1c5128b`
- **Trigger:** user decision — Giggy TTS must be configurable: `fast` (default, significantly
  cheaper) or `streaming` (progressive PCM). Batch STT `TranscribeFile` moves from `mode=batch`
  to `mode=fast`.

**Binding constraints (unchanged):** no changes to `internal/core/ports`, `domain`,
telephony/Twilio/Telnyx, dialogue, runner/agent, scheduler, web UI, Mistral adapters, or the
DeepSeek adapter; no port/domain changes; default tests all fake (loopback `httptest`); no real
provider traffic this stage; no-env boot + `make verify` green; `CGO_ENABLED=0` builds; do not
commit stray `internal/app/data/` (currently untracked). **One new dep allowed:** a pure-Go MP3
decoder (`github.com/hajimehoshi/go-mp3`); `ffmpeg`/`lame` exist on this machine only to generate
one committed test fixture (runtime never shells out). In scope: the Giggy TTS/STT adapters and
their tests/config/docs.

---

## 1. TTS — `INSTEADLY_GIGGY_TTS_MODE` = `fast` (default) | `streaming`

### 1.1 Config plumbing

- `internal/core/config/config.go`: add `Mode string // "fast" | "streaming"` to `GiggyTTS`;
  add `giggyTTSModes = []string{"fast", "streaming"}` beside `mistralTTSModes`; in
  `validateGiggy` add unconditional `checkEnum("giggy.tts.mode", c.Giggy.TTS.Mode, giggyTTSModes)`
  (mirror `mistral.tts.mode`); add `"giggy.tts.mode": c.Giggy.TTS.Mode` to `Summary()`.
- `internal/core/config/env.go`: `defaults()` → `GiggyTTS{DefaultVoice: "912cc55b-…", Mode: "fast"}`;
  add `"INSTEADLY_GIGGY_TTS_MODE": strSetter(func(c *Config, v string) { c.Giggy.TTS.Mode = v })`
  (no `secret`, no trim — enum compared verbatim).
- `internal/app/providers.go` `buildTTS` giggy case: pass `Mode: giggy.TTS.Mode` into
  `ttsgiggy.Config{…}`.
- `internal/adapters/tts/giggy/adapter.go` `Config`: add `Mode string`; in `New`, normalize
  `"" → "fast"` (direct constructions + live test get the cheap default), reject anything not
  `fast`/`streaming` (`giggy tts: invalid mode`). Store resolved `mode` + derived
  `outputFormat` (`fast`→`mp3_24000_160`, `streaming`→`pcm_24000`) on `Adapter`.

### 1.2 Wire contract (both live-verified)

```
POST {base}/v1/text-to-speech
xi-api-key: <key>            # never Authorization; key never in URL
Content-Type: application/json
{"text":"<accumulated>","voice_id":"<voice>","mode":<mode>,"output_format":<output_format>}
```

- **streaming** (`pcm_24000`): HTTP **200** `audio/pcm;rate=24000;channels=1;bits=16`,
  progressive int16-LE mono 24 kHz body → unchanged `streamBody` (existing).
- **fast** (`mp3_24000_160`): HTTP **303 See Other**, `Location:` a short-lived signed absolute
  `https` MP3 URL. The client **must not auto-follow and must not forward `xi-api-key`** to the
  artifact host. `pcm_*` is rejected outside `streaming` (422). Fast MP3 is mono 24 kHz 160 kbps
  and is **not progressive** — the complete MP3 arrives after synthesis (POST still at `Close`).

### 1.3 Fast reader flow (exact)

In `realtime.go` `reader()`, after `endCh` and abort checks, branch on `s.adapter.mode`:

1. Marshal `synthesizeRequest` with `s.adapter.mode`/`s.adapter.outputFormat` (replace the
   hardcoded `ttsMode`/`ttsOutputFormat` consts with the Adapter fields).
2. **fast only** — POST with a redirect-stopping client: `c := *a.httpClient;
   c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }`.
   On `Do`:
   - `303` with a valid absolute `http(s)` `Location` → continue; else
     `ProtocolError{"missing redirect location"}`.
   - `200` → `ProtocolError{"unexpected 200 in fast mode"}` (fast always redirects).
   - any other non-2xx/3xx → `decodeAPIError(resp)`.
   - Then `GET Location` via a **fresh** `http.NewRequest` with an **empty Header** (never clone
     the POST header) using `a.httpClient`; non-2xx → `decodeAPIError(resp)`.
3. **streaming only** — existing path: normal `Do`, `200` → `streamBody(resp.Body)`;
   non-2xx → `decodeAPIError`; a `303` → `ProtocolError{"unexpected redirect in streaming mode"}`.
4. **fast decode → canonical** (new helper, e.g. `decodeMP3ToFrames(body io.Reader)`):
   - Read the MP3 fully, bounded: `io.Copy` into `io.LimitReader(resp.Body, maxMP3Bytes+1)`;
     `> maxMP3Bytes` (use `8<<20`) → `ProtocolError{"audio too large"}`.
   - `dec, err := mp3.NewDecoder(bytes.NewReader(mp3))`; err → `ProtocolError{"malformed audio"}`.
   - `sr := dec.SampleRate()`; `sr != ttsInputRate (24000)` → `ProtocolError{"unexpected sample rate"}`.
   - Loop `dec.Read(buf)` (8 KiB, multiple of 4): each 4 bytes = L int16-LE + R int16-LE
     (**go-mp3 always emits stereo 16-bit LE; L==R for mono**). Take the **left** channel →
     `float64/32768`, accumulate, then `out := s.res.feed(samples)` →
     `emitFrames(s.fr.push(int16LE(out)))`. `io.EOF` ends the loop; a `len%4 != 0` partial →
     `ProtocolError{"malformed audio"}`.
5. Both modes converge on the existing `resampler`+`framer`+`emitFrames`, and `finalFlush()`
   already runs in the `reader()` defer when not aborted. `Abort`/`Close`/caps/lifecycle in
   `realtime.go` are unchanged; `audio.go` (resampler/framer/`decodeInt16LE`) is **unchanged** —
   add the MP3 decode helper only.

### 1.4 Error mapping (explicit)

| hop | status | result |
|---|---|---|
| fast POST | 303 + absolute http(s) Location | proceed to keyless GET |
| fast POST | 303, missing/non-http(s) Location | `ProtocolError{"missing redirect location"}` |
| fast POST | 200 | `ProtocolError{"unexpected 200 in fast mode"}` |
| fast POST | other non-2xx/3xx | `decodeAPIError` |
| fast GET | 200 | decode MP3 |
| fast GET | non-2xx | `decodeAPIError` |
| streaming POST | 200 | `streamBody` (unchanged) |
| streaming POST | 303 | `ProtocolError{"unexpected redirect in streaming mode"}` |
| streaming POST | other non-2xx | `decodeAPIError` |
| decode | bad MP3 / oversize / sr≠24000 / partial | `ProtocolError` (codes above) |

---

## 2. STT batch — `mode=batch` → `mode=fast`

- `internal/adapters/stt/giggy/batch.go`: change `batchMode = "batch"` → `"fast"` (comment:
  Fast and Batch share the 202 → poll `GET /v1/generations/{uuid}` → signed `result.url` →
  keyless text fetch flow, confirmed against the OpenAPI; Fast is faster/lower-latency).
  Nothing else changes; the POST body is still raw WAV, polling/artifact fetch/`decodeAPIError`
  are identical. **No new config knob.**
- `internal/adapters/stt/giggy/batch_test.go`: update the two `mode == "batch"` assertions
  (`TestTranscribeFileRawWavBatch`, `TestTranscribeFileEmptyTextAndNoLanguage`) to `"fast"`.
  The fake server ignores the mode value, so no fake change.

---

## 3. Dep

- `go.mod`/`go.sum`: add `github.com/hajimehoshi/go-mp3 v0.3.4` (latest tag; pure Go, stdlib-only,
  `CGO_ENABLED=0` safe). **Verified from its source:** `mp3.NewDecoder` doc states the stream is
  "always formatted as 16bit (little endian) 2 channels even if the source is single channel
  MP3" (4 bytes/sample); `SampleRate()` reads the first frame; `SamplingFrequencyValue()`
  returns `48000>>1 = 24000` for MPEG-2 LSF, and the MPEG-2 Layer-III bitrate table includes
  `160000` — so mono 24 kHz 160 kbps decodes correctly. No other new dependency.

---

## 4. Fakes / tests

- **Adapter helper** (`helpers_test.go`): keep `newTestAdapter`/`newRealtimeServer` for the
  streaming path by pinning `Mode: "streaming"` (default flipped to fast). Add `newFastServer`
  + a fast capture that serves `303 → {srv}/fast.mp3` from the fixture and records the GET's
  headers (assert **no `xi-api-key`/`Authorization`** on the GET).
- **testdata fixture**: `internal/adapters/tts/giggy/testdata/fast_mono_24k.mp3` — a short
  (~0.2–0.5 s) mono 24 kHz 160 kbps sine MP3 generated **once locally** with ffmpeg/lame
  (record the exact generator command in a comment or the plan; never run at test/runtime).
  Tests assert: `SampleRate()==24000`; decoded length > 0; all canonical frames 640 bytes;
  non-silent; duration ≈ source (±10%). Add a direct `decodeMP3` unit test asserting stereo
  L==R and 4-byte frames on the committed fixture.
- **New fast tests** (`fast_test.go`): body `mode=fast`/`output_format=mp3_24000_160`; 303→GET
  keyless; 200-no-redirect → `ProtocolError`; missing Location → `ProtocolError`; GET non-2xx →
  `APIError`; oversize → `ProtocolError`; sr≠24000 → `ProtocolError`; malformed MP3 →
  `ProtocolError`; `Abort` during fast GET cancels without flush; `New` mode validation
  (`fast`/`streaming`/`""→fast`/`bogus`).
- **App integration** (`giggy_integration_test.go`): the harness now uses the default (fast)
  mode — update `serveTTS` to return `303` to `{fake}/fast.mp3` (served from the fixture) and
  record both the POST body and the redirect GET headers. Assert the POST body
  `mode=fast`/`output_format=mp3_24000_160`, the GET carries **no key**, and 640-byte non-silent
  outbound still holds. Add a streaming-variant harness/test (`Mode:"streaming"`) that keeps the
  existing PCM body assertions.
- **Live smoke** (`giggy_live_test.go`, `//go:build live`): run the TTS→canonical-frames section
  for **both** `Mode:"fast"` and `Mode:"streaming"` (a `[]string{"fast","streaming"}` loop or
  `t.Run`); assert 640-byte frames for each, then live STT + `TranscribeFile` (now mode=fast)
  against the fast frames. Gated — never run by `make verify`.

---

## 5. Ordered steps (each with verify)

1. Config + providers: `GiggyTTS.Mode`, defaults, env var, enum, Summary, `buildTTS` wiring.
   Verify: `go test ./internal/core/config/ -run Giggy -count=1`.
2. Adapter mode plumbing (`adapter.go`, `realtime.go`): `Mode` normalization + `outputFormat`
   derivation; replace hardcoded consts; dispatch `reader()` on mode; keep streaming identical.
   Verify: `go test ./internal/adapters/tts/giggy/ -run 'Test' -count=1` (streaming tests still
   pass after the helper is pinned to streaming).
3. Add dep + fast decode helper + fixture. Verify `CGO_ENABLED=0 go build ./...` and
   `go mod tidy` is a no-op beyond the new module; decode fixture in a unit test.
4. Fast fake-server tests + helpers update (`helpers_test.go`, `fast_test.go`).
   Verify: `go test ./internal/adapters/tts/giggy/ -race -count=1`.
5. STT `mode=fast` + batch_test assertions. Verify:
   `go test ./internal/adapters/stt/giggy/ -race -count=1`.
6. App integration fake → fast 303+MP3 default, streaming variant, redirect-auth assertions.
   Verify: `go test ./internal/app/ -run Giggy -count=1 -race`.
7. Live smoke both modes (edit only; do not run). Verify: `go vet -tags live ./internal/app`.
8. Docs (`docs/giggy.md`, `README.md`), `PROGRESS.md`; leave `docs/plans/README.md` stage-6 row
   `pending`. Verify: `git diff --stat` (no stray files, no `internal/app/data/`).
9. Full gate: `make verify` and a no-env boot smoke green.

---

## 6. Test matrix

| Layer | Cases |
|---|---|
| Config | default `fast`; `INSTEADLY_GIGGY_TTS_MODE=streaming` override; invalid mode rejected (`giggy.tts.mode`); Summary exposes `giggy.tts.mode`; provider-selectable unchanged |
| TTS fast (fake HTTP) | POST body `mode=fast`/`output_format=mp3_24000_160`; 303→keyless GET (**no key on GET**); 200-no-redirect / missing-Location / GET-non-2xx / oversize / sr≠24000 / malformed-MP3 → mapped errors; full text→640-byte-frame flow via fixture; `Abort` during GET; goroutine exit; mode validation in `New` |
| TTS streaming (fake HTTP) | existing suite preserved (`Mode:"streaming"`): path/auth/body, concatenation, 24→16 resample golden, odd-byte/non-2xx, Abort/Close/race — all green unchanged |
| STT batch | `mode=fast` in query; full 202→poll→signed-artifact→text; poll backoff; API errors; input validation; empty text; no new knob |
| Integration | full chain booked/finished with default fast TTS (303+MP3) + streaming variant; 640-byte non-silent outbound; redirect GET leaks no key; key never logged |
| Live smoke (gated) | both TTS modes → 640-byte frames; live STT final; `TranscribeFile` (fast) transcript; ≥4-word German; not in `make verify` |

---

## 7. Definition of done

- `make verify` green (lint → test → check-deps → build-go) and `CGO_ENABLED=0 go build ./...` green;
  no-env boot works.
- `INSTEADLY_GIGGY_TTS_MODE` defaults `fast`, `streaming` selectable; config tests + Summary cover it.
- Fast TTS follows 303→keyless GET→MP3 decode→canonical 640-byte frames with explicit error
  mapping; streaming unchanged; `Abort`/`Close`/caps lifecycle intact.
- STT `TranscribeFile` uses `mode=fast` with the same 202→poll→artifact flow; no new config knob.
- Committed MP3 fixture + both-mode fakes/tests; gated live smoke covers both modes.
- `ports`/`domain`, telephony/Twilio/Telnyx, runner/agent, scheduler, web UI, Mistral + DeepSeek
  adapters untouched; only `go-mp3` added as a dep; no stray `internal/app/data/`.
- Docs (`docs/giggy.md`, `README.md` env table + provider notes), `PROGRESS.md`, and the plan file
  updated; `docs/plans/README.md` stage-6 row left `pending`.

---

## 8. Risks

- **Key leak on redirect:** Go's default client forwards custom headers (`xi-api-key`) across
  host-changing redirects. Mitigation: stop auto-follow (`CheckRedirect → ErrUseLastResponse`)
  and issue a fresh keyless GET; integration test asserts the GET has no key.
- **go-mp3 always emits stereo** (L==R for mono): must downmix to the left channel. Covered by
  the fixture + a direct decode test.
- **24 kHz needs MPEG-2 LSF** — confirmed go-mp3 supports it; the fixture test proves it. If the
  fixture failed to decode, the Coder flags it (do not weaken the sr check).
- **Lossy MP3** — decoded PCM ≠ any PCM reference; assert structure/duration/non-silence, not
  exact samples.
- **Default flips to fast** — every existing streaming test and the integration fake must opt
  into `streaming` explicitly, or the suite goes red; the shared helper is pinned to streaming.
- **Binary fixture** committed to `testdata/`; generated once via ffmpeg/lame (machine-only,
  never at runtime) and kept small/deterministic.
- **Fast is not progressive** — audio arrives only at `Close` (same POST-at-Close as today); no
  agent change, documented in `docs/giggy.md`.

## Amendments

- **2026-12-17:** the committed fast-mode fixture is a 0.504 s mono 24 kHz 160 kbps sine MP3
  generated once with `ffmpeg -write_xing 0` (exact command in
  `internal/adapters/tts/giggy/testdata/README.md`). Omitting the Xing/Info frame keeps
  go-mp3 from decoding it as an extra audio frame, and the 0.504 s source is frame-aligned
  so the decoded duration stays within the ±10% source tolerance; 0.2–0.5 s sources decode
  with fixed encoder-delay overhead that exceeds that tolerance. The duration assertion is
  on the decoded MP3 (±10%), while canonical frames are separately asserted to be 640 bytes
  and non-silent.
