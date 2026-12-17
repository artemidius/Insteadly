# DeepSeek dialogue adapter (Stage 5)

Add `internal/adapters/dialogue/deepseek` — a **third** `ports.Dialogue` adapter — selected by
`INSTEADLY_DIALOGUE_PROVIDER=deepseek`. It is a near-copy of the C7 `dialogue/openai` adapter
(same session/protocol/outcome/error machinery) with only the DeepSeek wire deltas below.
`ports.Dialogue` and `ports.DialogueSession` are unchanged; the core sees only text, tool
calls, and a validated `domain.Outcome`.

Base: `main` `357c1a2`. Branch `feat/deepseek-dialogue`. **No new deps** (stdlib only; SSE is
hand-rolled exactly like the OpenAI adapter). No changes to `internal/core/ports`,
`internal/core/domain`, telephony/Twilio/Telnyx, runner/agent, scheduler, web UI, Mistral
adapters, or the Giggy adapters. Mistral stays in place (retired in Stage 7). Default
provider stays `stub`.

## 1. Port contract mapping (unchanged, for reference)

- `NewSession(ctx, ports.SessionRequest) (ports.DialogueSession, error)` — validates `OrderID`
  non-empty, deep-copies `Tools`/`OutcomeSchema`, appends the German booking prompt +
  `finish_call` protocol sentence, builds one OpenAI-shape `tools` array (caller tools +
  reserved `finish_call` whose `parameters` = the outcome schema), returns a session.
- `SendUserTurn` / `SubmitToolResults` / `SendControl` / `Interrupt` / `Close` — identical
  semantics to the OpenAI adapter: committed history, one in-flight turn at a time
  (`ErrTurnInProgress`), exact tool-result continuation, terminal `finish_call` state
  (`ErrSessionFinished`), conservative interrupt/control reconciliation.
- `AssistantTurn`: `TextChunks()` streams deltas, `Wait()` returns `TurnResult{ToolCalls,
  Outcome}`. The sole `finish_call` call is decoded into `*domain.Outcome` (strict JSON +
  §3.8 conditional rules) and never surfaces as a `ToolCall`.

## 2. DeepSeek wire contract (verified against api-docs.deepseek.com)

- **Endpoint** `POST {base}/chat/completions`, `Authorization: Bearer <key>`,
  `Content-Type: application/json`, `Accept: text/event-stream`. Base is an **origin**
  (`https://api.deepseek.com`), not origin+`/v1`.
- **Request body**: `model`, `messages`, `tools` (`{type:"function",function:{name,
  description,parameters}}`), `tool_choice:"auto"`, `stream:true`, `temperature:0.1`,
  **`max_tokens`** (DeepSeek field; 1..393216), and **`thinking:{"type":"disabled"}`** to
  force non-thinking low-latency dialogue.
- **SSE response**: `data:` frames, terminated by `data: [DONE]`. `choices[].delta.{role,
  content, tool_calls[]}`, `choices[].finish_reason`. Tool-call fragments are assembled by
  `index` (`id`/`type`/`function.name`/`function.arguments`), identical to OpenAI.
- **Models**: `deepseek-flash` (default) / `deepseek-v4-pro`.

### Deltas from the OpenAI adapter

| Concern | OpenAI (C7) | DeepSeek (this stage) |
|---|---|---|
| Base URL default | `https://api.openai.com/v1` (path allowed in config) | `https://api.deepseek.com` (**origin**; config rejects a path) |
| Endpoint path | `/chat/completions` appended to `/v1` base | `/chat/completions` appended to origin base |
| Max-output field | `max_completion_tokens` | **`max_tokens`** (OpenAI's field is not valid here) |
| `parallel_tool_calls` | sent as `false` | **omitted** (not a DeepSeek request field) |
| Thinking | (n/a) | **`thinking:{"type":"disabled"}`** added (non-thinking = low latency) |
| `finish_reason` valid set | `stop`, `tool_calls` | `stop`, `tool_calls` |
| `finish_reason` truncation set | `length`, `model_length` | `length`, `insufficient_system_resource`, `aborted` |
| `finish_reason` other | anything else → error | `content_filter` → error (safety); no `model_length` |
| `reasoning_content` | (n/a) | present only in thinking mode; we disable thinking, so absent — the JSON decoder ignores it regardless (no code change) |
| Error body | `{"error":{type,code,param}}` | same OpenAI-compatible shape (verified); `decodeAPIError` reused verbatim |

- **Error codes (HTTP)**: 400, 401, **402 (Insufficient Balance)**, 408, 413, 422, 429, 500,
  503, 504. `Temporary()` = 429/5xx (as today). 402 stays non-temporary — correct: a billing
  failure is not retryable.
- **finish_reason switch** (in `stream.go`): `stop`/`tool_calls` → ok; `length`,
  `insufficient_system_resource`, `aborted` → `ErrTurnTruncated`; `content_filter` (and any
  other) → `fmt.Errorf("deepseek dialogue: unexpected finish_reason %q", …)`. No
  `model_length` branch.

## 3. Config surface

New struct (mirrors `config.OpenAI`):

```go
type DeepSeek struct {
    APIKey        string // secret; redacted in Summary
    BaseURL       string // https origin, no path/query/userinfo/fragment
    DialogueModel string
}
```

- `Config` gains field `DeepSeek DeepSeek`.
- `dialogueProviders = []string{"mistral", "stub", "openai", "deepseek"}` (Mistral retained).
- `defaults()`: `DeepSeek{BaseURL: "https://api.deepseek.com", DialogueModel: "deepseek-flash"}`.
- Env (`registry` in `env.go`):
  - `INSTEADLY_DEEPSEEK_API_KEY` (secret)
  - `INSTEADLY_DEEPSEEK_API_BASE_URL` (default `https://api.deepseek.com`)
  - `INSTEADLY_DEEPSEEK_DIALOGUE_MODEL` (default `deepseek-flash`)
- `load()` normalization: trim `DeepSeek.BaseURL` trailing slash + whitespace; trim
  `DeepSeek.APIKey` whitespace (model validated with `checkNonEmptyTrim`, never trimmed).
- `validateDeepSeek()` mirrors `validateOpenAI()`: base URL and model validated
  **unconditionally**; `DeepSeek.APIKey` required only when `dialogue.provider=deepseek`.
  `validateDeepSeekBaseURL()` uses the **origin** validator (reject `Path != "" && Path != "/"`),
  i.e. copy `validateGiggyBaseURL`/`validateMistralBaseURL` — *not* `validateOpenAIBaseURL`.
- `Summary()` adds `deepseek.base_url`, `deepseek.dialogue_model`, `deepseek.api_key`
  (redacted). Update `config_test.go` `TestSummaryContainsNoSecrets` wantKeys + the
  `INSTEADLY_DEEPSEEK_API_KEY` secret fixture.

## 4. Files

New (copy `dialogue/openai` → `dialogue/deepseek`, package `deepseek`, error prefix
`deepseek dialogue:`, apply §2 deltas):

- `internal/adapters/dialogue/deepseek/adapter.go` — `defaultBaseURL="https://api.deepseek.com"`,
  `defaultModel="deepseek-flash"`, `chatCompletionsPath="/chat/completions"`; rest identical.
- `internal/adapters/dialogue/deepseek/protocol.go` — `chatRequest` drops `ParallelToolCalls`,
  adds `Thinking` (`json:"thinking"` → `{"type":"disabled"}`), `MaxTokens int json:"max_tokens"`.
- `internal/adapters/dialogue/deepseek/stream.go` — `finish_reason` switch per §2; request
  builds `MaxTokens: maxTokens` and `Thinking: disabled`; no `parallel_tool_calls`.
- `internal/adapters/dialogue/deepseek/session.go`, `sse.go`, `outcome.go`, `errors.go` —
  verbatim except package/error-string prefix.
- Tests: `helpers_test.go`, `integration_test.go`, `outcome_test.go`, `protocol_test.go`,
  `race_test.go`, `session_test.go`, `sse_test.go`, `stream_test.go` — mirror the OpenAI
  tests; `helpers_test.go` key becomes `test-deepseek-api-key`; `session_test.go`'s
  field-name pin **inverts** to assert `max_tokens` present, `max_completion_tokens` absent,
  `thinking` == `{"type":"disabled"}`, `parallel_tool_calls` absent.

Edited:

- `internal/core/config/config.go` — struct, enum, defaults, `validateDeepSeek*`, `Summary`.
- `internal/core/config/env.go` — 3 registry entries + `load()` normalization.
- `internal/core/config/config_test.go` + `internal/core/config/c7_test.go` (or a new
  `internal/core/config/deepseek_test.go`) — defaults/env/validation/secret-redaction tests.
- `internal/app/providers.go` — import `dialoguedeepseek`, `buildDialogue(..., deepseek
  config.DeepSeek, ...)` + `case "deepseek"`.
- `internal/app/app.go` — pass `cfg.DeepSeek` to `buildDialogue`.
- `internal/app/app_test.go` — `TestNewWiresDeepSeek` (constructs adapter, no network; asserts
  `*dialoguedeepseek.Adapter`, missing-key rejection).
- `docs/deepseek.md` — new (mirror `docs/openai.md`).
- `README.md` — env table rows + `dialogue.provider` allowed values + link to `docs/deepseek.md`.
- `docs/plans/README.md` — leave the Stage-5 row `pending` (do not touch in this stage).

Do **not** commit the stray untracked `internal/app/data/`.

## 5. Ordered steps + verify

1. Copy the OpenAI adapter package to `deepseek`, rename package/error strings, apply §2 wire
   deltas (protocol `max_tokens` + `thinking`, drop `parallel_tool_calls`, finish_reason switch).
   `go build ./internal/adapters/dialogue/deepseek/`
2. Mirror the 8 test files with the request-shape/finish-reason/outcome assertions adjusted.
   `go test -race -count=1 ./internal/adapters/dialogue/deepseek/`
3. Config: struct + enum + defaults + `validateDeepSeek*` + `Summary` + env registry +
   normalization. `go test -race -count=1 ./internal/core/config/`
4. App wiring: `providers.go` + `app.go` + `app_test.go`.
   `go test -race -count=1 ./internal/app/`
5. Docs (`docs/deepseek.md`, `README.md`).
6. Full gate: `make verify` (gofmt + `go vet` + `go test -race ./...` + `check-deps` +
   `build-go`). No-env boot green: `go run ./cmd/insteadly` boots to `stub` without any key.

## 6. Test matrix

| Area | Test (deepseek) |
|---|---|
| Tool translation | `TestTranslateTools`, `TestTranslateToolsRejects`, `TestIsJSONObjectSchema` |
| Request body shape | `TestRequestSendsMaxTokensNotMaxCompletionTokens` (asserts `max_tokens`, `thinking`, no `max_completion_tokens`/`parallel_tool_calls`) |
| Streamed text | chunk assembly + `TestDecodeContent` |
| Tool-call assembly | `TestFinalizeCalls*` (single/`finish_call`/rejects) |
| Outcome decode | `Test*` strict decode + §3.8 conditional validation |
| Truncation | premature EOF, `length`, `insufficient_system_resource`, `aborted`, no-`[DONE]` |
| finish_reason errors | `content_filter` and unknown → error |
| Errors | `TestAPIErrorParse` (429/Retry-After), `TestDialogueHTTPErrors` (401/402/429/500) |
| Session | `session_test.go` (turn/tool/control/interrupt/close/race) |
| SSE | `sse_test.go` (LF/CRLF/comment/keepalive/size-cap) |
| Config | defaults, env overrides, base-URL validation (origin-only), key-required-per-provider, `Summary` redaction, unprefixed `DEEPSEEK_API_KEY` ignored |
| App | `TestNewWiresDeepSeek` (wiring + missing-key rejection) |

All fake: single `httptest` SSE server, zero network, zero key.

## 7. Definition of done

- `deepseek` adapter implements `ports.Dialogue`/`DialogueSession`/`AssistantTurn` (compile-time
  assertions), selectable via `INSTEADLY_DIALOGUE_PROVIDER=deepseek`; `stub` default untouched.
- Wire contract pinned by tests (`max_tokens`, `thinking:{"type":"disabled"}`, no
  `parallel_tool_calls`/`max_completion_tokens`); `finish_reason`/error mapping per §2.
- `make verify` green; no-env boot green; `internal/core` still imports no adapters
  (`check-deps`); no new deps; no port/domain edits; Mistral/Giggy/telephony/runner untouched.
- `docs/deepseek.md` + `README.md` updated; `docs/plans/README.md` Stage-5 row left `pending`.

## 8. Risks

- **Wire drift**: docs may change `max_tokens` bounds or add fields; the field-name test locks
  the contract. DeepSeek tolerates unknown fields, so a removed `thinking` would silently
  re-enable thinking → latency; the `thinking` assertion guards this.
- **`/v1` ambiguity**: config rejects a path, so an operator cannot silently point at
  `…/v1/chat/completions`; the adapter always appends `/chat/completions` to the origin.
- **`content_filter`**: treated as an error (turn fails → agent retries) rather than truncated;
  matches "no content was produced" semantics. No new sentinel added.
- **402 non-temporary**: correct (billing), but worth an ops note in `docs/deepseek.md`.
- **Copy drift**: the deepseek package must diverge from openai only where §2 lists it; a
  reviewer diff against `dialogue/openai` catches accidental divergence.
