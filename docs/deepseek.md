# DeepSeek dialogue adapter (Stage 5)

`internal/adapters/dialogue/deepseek` is the **third** `ports.Dialogue` adapter. It mirrors
the OpenAI adapter's session, protocol, outcome, and error machinery; `ports.Dialogue` and
`ports.DialogueSession` are unchanged. The core still sees only streamed text, tool calls,
and a validated `domain.Outcome`.

## Selecting it

```bash
INSTEADLY_DIALOGUE_PROVIDER=deepseek
INSTEADLY_DEEPSEEK_API_KEY=sk-…                               # secret
INSTEADLY_DEEPSEEK_API_BASE_URL=https://api.deepseek.com      # default
INSTEADLY_DEEPSEEK_DIALOGUE_MODEL=deepseek-flash              # default
```

Models: `deepseek-flash` (default) and `deepseek-v4-pro`. `config.Validate` requires the
API key only when `dialogue.provider=deepseek`. The base URL must be an absolute **https**
origin with no path, query, userinfo, or fragment — unlike OpenAI, the base does not include
`/v1` because the adapter appends `/chat/completions` to the origin. The adapter additionally
permits plain `http` **only for loopback hosts**, so tests can point it at `httptest` while a
real key can never be sent over plaintext.

The default dialogue provider remains `stub`.

## Protocol surface

- `POST {base}/chat/completions`, `Authorization: Bearer <api_key>`,
  `Content-Type: application/json`, `Accept: text/event-stream`.
- Request body: `model`, `messages`, `tools` (`{type:"function",function:{name,
  description,parameters}}`), `tool_choice:"auto"`, `stream:true`, `temperature:0.1`,
  **`max_tokens`**, and **`thinking:{"type":"disabled"}`** (non-thinking mode for low
  latency). DeepSeek does not accept OpenAI's `max_completion_tokens` and has no
  `parallel_tool_calls` request field, so neither is sent; a test pins these field names.
- SSE response: `data:` frames terminated by `data: [DONE]`,
  `choices[].delta.{role,content,tool_calls[]}`, `choices[].finish_reason`. `stop` and
  `tool_calls` are valid; `length`, `insufficient_system_resource`, and `aborted` map to
  `ErrTurnTruncated`; `content_filter` and any other reason are errors. EOF before `[DONE]`
  is truncation.
- Tool-call fragments are assembled by `index`; arguments must be exactly one JSON object;
  unknown tool names are rejected. The reserved `finish_call` tool carries the caller's
  outcome JSON Schema and is decoded into a strictly validated `domain.Outcome` with the
  same rules as the OpenAI/Mistral adapters (unknown fields rejected, conditional fields
  checked, `booked` requires a slot, `callback_needed` a callback time, `failed` a reason).
- `Interrupt(confirmedText)` and `SendControl(instruction)` implement the same conservative
  history reconciliation as the OpenAI adapter: only provider-confirmed assistant text is
  retained, unexecuted tool calls/outcomes from an interrupted turn are dropped, and a
  control instruction is a system-role message, never user speech.

Errors are `*APIError` with only the HTTP status, `type`, `code`, `param`, and
`Retry-After` — the provider's message text (which can echo request content) is never
retained or logged. `Temporary()` classifies 429/5xx. DeepSeek's HTTP **402 (Insufficient
Balance)** is intentionally non-temporary: a billing failure is not retryable, so retrying
cannot fix it. Operators must top up the DeepSeek account before calls recover.

## Testing

`internal/adapters/dialogue/deepseek` is tested against a single `httptest` SSE server:
request-body shape (`max_tokens`, `thinking`, absence of `max_completion_tokens` and
`parallel_tool_calls`), streamed text chunks, fragmented tool-call assembly, `finish_call`
outcome decoding, truncation and `finish_reason` error paths, HTTP errors (401/402/429/500),
SSE parsing, interrupt/control reconciliation, and caller-slice immutability. Zero network,
zero key.

`internal/app/app_test.go`'s `TestNewWiresDeepSeek` constructs the adapter through the
composition root without network and checks missing-key rejection. No real DeepSeek traffic
is used in this stage.
