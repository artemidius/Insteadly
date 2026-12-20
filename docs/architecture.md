# Architecture

Insteadly is a **hexagon**: a provider-agnostic core, adapter packages for every
external capability, and a single composition root. The same rules apply as long as the
project exists — see `make check-deps` and [../DESIGN.md](../DESIGN.md).

## Layers and dependency rule

```
                 cmd/insteadly
                      │
        ┌─────────────┴─────────────┐
        ▼                           ▼
  internal/httpapi            internal/core/config
        │                           │
        └──────────────┬────────────┘
                       ▼
                 internal/app  ◄── the only package importing both
                  │        │        core and adapters
                  ▼        ▼
        internal/core/*   internal/adapters/*
        (domain, ports,   (storage/local,
         config, recorder, stub, twilio, telnyx,
         notify, agent…)   openai, notify/*, …)
```

- `internal/core/domain` imports **stdlib only** (plus nothing else).
- `internal/core/ports` imports `domain` only.
- `internal/core/{events,scheduler}` import `domain`/`ports` and stdlib only;
  `internal/core/auth` imports only `core/{ports,domain}` + stdlib (crypto/rand,
  crypto/sha256, encoding/base64); bcrypt lives in `internal/adapters/password/bcrypt`.
- `internal/core/recorder` (C7) imports only `domain`/`ports` + stdlib; it never imports
  `config` or an adapter. `internal/core/notify` (C7) imports `domain`/`ports`/`events` +
  stdlib. Both are covered by `make check-deps`.
- `internal/core/config` stays stdlib-only (it never imports pgx, stripe-go, or bcrypt).
- `internal/core/catalogue` resolves effective-dated pack/market snapshots through
  `ports.CatalogueSource`; `internal/core/validity` is stdlib-only expiry arithmetic.
- `internal/publicsite` (MVP Stage 1) renders the public site from embedded JSON content
  and receives only the catalogue source/port and public-site config. It never imports
  `internal/app` or an adapter. `internal/adapters/catalogue/embedded` is the only place
  the committed pack numbers live.
- Adapters import `ports` + `domain` only (plus vetted third-party libraries used entirely
  inside the adapter); they never import each other or `app`.
- `internal/httpapi` talks to ports through `*app.App`; it contains no business rules.
- Nothing outside `internal/core` implements core logic; nothing outside
  `internal/adapters` knows a provider SDK.

## Domain model

`Order` is the spine. Statuses move forward only:

```
created → paid → scheduled → dialing → ringing → in_call → finished
```

`finished` is reachable **only** through `Finish(Outcome)`, which validates the outcome:

| Outcome | Requires |
|---|---|
| `booked` | `booked_slot.date_time` (and doctor/practice as available) |
| `callback_needed` | `callback_at` |
| `failed` | `fail_reason` (busy, no_answer, rejected, ivr_dead_end, …) |
| `aborted` | nothing else |

`Transition` and `Finish` stamp `updated_at`. Retry-from-`failed` is a scheduler
concern (C5) and is deliberately absent from the state machine. Corrupt or illegal
transitions return `domain.ErrInvalidTransition`; bad outcomes return
`domain.ErrInvalidOutcome`.

C5 adds two **additive** order fields and two methods:

- `next_attempt_at` (scheduled due time; nil = due now) and `attempt_history`
  (append-only `AttemptRecord`s of prior finished attempts).
- `Schedule(next)` is the only `paid → scheduled` path besides `Requeue(next)`, which
  re-opens a **finished** order with a retryable outcome (`callback_needed` or
  `failed/{busy,no_answer,ivr_dead_end,error}`) while appending the finished attempt to
  history. `booked`/`aborted`/`rejected`/`other` are never requeued. The spine transition
  table is unchanged. `callback_needed` remains a terminal outcome, not a status.

C6 adds an ownership/payment dimension to the same spine, additively:

- `Order.UserID` (`domain.UserID`, empty when auth is off or a machine created the order),
  `Order.PaidAt`, and `Order.PaymentReference` (the provider's opaque payment id, unique per
  paid order).
- `Order.MarkPaid(reference, at)` is the **only** C6 `created → paid` writer. It is
  idempotent: an order already past `created` is returned unchanged, so a redelivered
  webhook is a no-op. It uses `Transition(OrderPaid)`, so the spine table is unchanged.
- `domain.User`/`domain.UserID`/`domain.Session`. `User.PasswordHash` and
  `Session.TokenHash` are `json:"-"`: neither a password hash nor a raw session token is
  ever serialized. `NewUserID` is 32 lowercase hex.
- `domain.PaymentEvent` gains the additive `Reference` field (the Stripe checkout session
  id) so the webhook bridge can persist `payment_reference`.

Other domain shapes: `CallEvent`/`EndReason` (normalized telephony, including
`EventPlaybackMark` with an opaque `PlaybackID`), `Transcript`,
`AudioChunk` + canonical audio constants, `BlobKey`, `Tool`, `Notification`,
`PaymentEvent`.

### Canonical audio

Every audio stream inside the core is **PCM16 little-endian, mono, 16 kHz**
(`domain.SampleRate` etc.). 20 ms frames are `FrameBytes = 640`. All codec, container,
and sample-rate conversions happen inside adapters — Twilio's 8 kHz µ-law never crosses
the port boundary.

## Ports

| Port | File | Consumer | Notes |
|---|---|---|---|
| `Telephony` / `CallSession` | `ports/telephony.go` | call runner (C3/C4) | normalized events incl. playback marks, duplex canonical audio, DTMF, ordered `ClearAudio`/`MarkPlayback`, idempotent hangup |
| `SpeechToText` / `TranscriptionStream` | `ports/speech.go` | conversation engine (C4) | one stream per VAD utterance; final flush on `Close` |
| `TextToSpeech` / `SpeechStream` | `ports/speech.go` | conversation engine (C4) | feed text, canonical audio out, non-flushing `Abort` for barge-in; not 1:1 |
| `Dialogue` / `DialogueSession` / `AssistantTurn` | `ports/dialogue.go` | conversation engine (C4) | text + tools in, streamed text + tool calls + outcome out; `Interrupt`/`SendControl` reconciliation |
| `Storage` → `OrderStore`, `BlobStore` | `ports/storage.go` | API, runner, scheduler | orders + blobs; no provider types |
| `SchedulerStore` | `ports/storage.go` | scheduler | list due orders, lease-claim (`ports.ErrNotEligible`), release; a claim never changes status |
| `Payments` | `ports/payments.go` | API/webhook (C6) | Checkout redirect + signed webhook; `stub` (dev) or `stripe` adapter |
| `AuthStore` / `PasswordHasher` | `ports/auth.go` | core auth service (C6) | users/sessions persistence + password hashing; local/Postgres + bcrypt adapters |
| `Notifier` | `ports/notify.go` | `core/notify` worker (C7) | terminal outcome → one notification; `log`/`webhook` adapters, `off` by default |
| `CatalogueSource` | `ports/catalogue.go` | `core/catalogue` (MVP Stage 1) | read-only pack/market snapshot; embedded seed now, DB-backed later |

Sentinel errors shared by adapters: `ports.ErrNotFound`, `ports.ErrConflict`,
`ports.ErrNotImplemented`, `ports.ErrNotEligible`. Channel closure and backpressure rules
are written in the interface doc comments and must be honored by every adapter.

## Composition root

`internal/app.New` turns a validated `config.Config` into the `App` object graph:

- `Storage`: `local`, or `postgres` (orders in Postgres, **blobs still local** via a
  composite `ports.Storage`). The Postgres adapter runs embedded migrations at startup.
- `Telephony`: `stub`, `twilio` in `voice-api` mode (C1), or `telnyx` (C7). Twilio
  `sip-trunk` still returns `ports.ErrNotImplemented`.
- `STT`/`TTS`: `stub` or `giggy`; `Dialogue`: `stub`, `openai`, or `deepseek`. The original
  C2 `mistral` adapters are retired; git history keeps them.
- `Payments` is `stub` (default) or `stripe`; `Auth` is one `core/auth.Service` built from
  the storage `AuthStore` + the bcrypt `PasswordHasher`.
- `Notify` (C7) is `nil` when `notify.provider=off` (the default); otherwise it is a
  `log`/`webhook` `ports.Notifier` plus one `core/notify.Worker` subscribed to the hub.
- `Recorder` (C7) is always injected into the runner: with every recording flag off it
  returns the dialed session unchanged, and a per-order override can still enable capture.
- `Agent` is one stateless `internal/core/agent.Agent` around the selected STT/TTS/
  Dialogue/Orders ports; `Runner` is one `internal/core/runner.Runner` around telephony,
  orders, and the agent.
- `Events` is one `internal/core/events.Hub`; the runner and scheduler publish to it and
  the HTTP SSE handler subscribes. `Scheduler` is one `internal/core/scheduler.Scheduler`
  around the scheduler store, the order store, and the runner.
- `App.Start(ctx)` starts the notify worker (when configured), then the scheduler
  (idempotent, no-op when disabled).
  `App.Close(ctx)` stops the scheduler, drains the runner, stops the notify worker (so it
  can still deliver a final finished event), then closes the hub — in that order.
  `App.CloseStorage()` releases the Postgres pool **last**, after HTTP shutdown.
- `App.Webhooks` carries the telephony adapter's HTTP surface (nil for stub);
  `internal/httpapi` mounts it, so the JSON API package never imports an adapter.
- `App.Catalogue` is the embedded read-only catalogue source; `App.PublicSite` is the
  SSR handler built from it. `httpapi` mounts the public site at `/` and the SPA at
  `/app/`; `app.New` fails fast if embedded content validation fails. Hand-built
  `&app.App{}` fixtures tolerate a nil catalogue/public site.

Adding a provider = one adapter package + one `case` in `internal/app/providers.go`.
No core changes, by design.

## Local storage adapter

```
<dir>/
├── orders/<32-hex-id>.json          # 0600, JSON indent 2
├── blobs/<32-hex-id|_system>/<kind>/<name>
└── auth/users.json                  # 0600, users + identity/legal/deletion fields
```

- `_system` holds blobs without an order ID; it cannot collide with a 32-hex ID.
- **Path safety:** IDs must match `^[0-9a-f]{32}$`; blob kinds are allowlisted to
  `recording`/`transcript`; names are plain filenames (no separators, `.`/`..`, NUL).
  Invalid IDs on read paths are reported as `ErrNotFound` (they cannot exist).
- **Atomic writes:** same-directory temp file → chmod `0600` → fsync → rename. A crash
  leaves at worst a temp file, never a torn record.
- `Create` assigns IDs/timestamps and forces status `created`. `List` is newest-first
  and fails loudly on a corrupt file. `Update` runs the callback under the store lock,
  so callbacks must be fast, I/O-free, and must not re-enter the store.
- One `sync.RWMutex` for the whole store: fine at prototype scale; per-key sharding is
  a later optimization.
- The local store also implements `ports.SchedulerStore`: `ListEligible` selects paid or
  due scheduled orders, `Claim` records an **in-memory** lease (single-process only), and
  `Release` clears it. `next_attempt_at`/`attempt_history` persist through the normal JSON
  file.
- It also implements `ports.AuthStore` (C6) and `ports.IdentityStore` (MVP Stage 2).
  Users, verified identity, legal acceptances and deletion-request state persist in
  `auth/users.json` (written atomically, 0600); the file uses an adapter-local record
  because password hash/UID/source/status are intentionally not `domain.User` JSON fields.
  Sessions and one-time token hashes are **in memory**, keyed by `sha256(raw token)`; a
  restart logs everyone out and clears replay hashes (fine for dev). The email is replaced
  by a unique non-deliverable tombstone on deletion.

## HTTP layer

`internal/httpapi` builds a stdlib `http.ServeMux` with Go 1.22 method patterns:

| Route | Purpose |
|---|---|
| `GET /healthz` | liveness + version + uptime + provider names (never secrets) |
| `GET /api/v1/orders` | list, newest first, `[]` when empty |
| `POST /api/v1/orders` | create (server-assigned ID, strict JSON, 1 MiB cap) |
| `GET /api/v1/orders/{id}` | fetch one |
| `POST /api/v1/orders/{id}/call` | make an order eligible to dial now (`202`); API-key-gated when configured |
| `GET /api/v1/orders/{id}/events` | SSE: one order snapshot, then live status events |
| `POST /api/v1/auth/register` | create account + session cookie (`auth.mode=cookie`; `501` when off) |
| `POST /api/v1/auth/login` | verify credentials + session cookie |
| `POST /api/v1/auth/logout` | revoke session + clear cookie (`204`) |
| `GET /api/v1/auth/me` | bootstrap the SPA session |
| `GET /api/v1/public/client-config` | SPA runtime locales/auth/legal/analytics bootstrap (`no-store`) |
| `POST /api/v1/auth/firebase/exchange` | verify Firebase ID token → opaque app session (`firebase` mode) |
| `POST /api/v1/account/identity-sync` | session-owned identity/phone claim sync |
| `GET /api/v1/account/consents` | current/accepted legal versions for the session user |
| `POST /api/v1/account/legal-acceptances` | record current server legal versions |
| `POST /api/v1/account/deletion-requests` | delete provider identity + revoke sessions; Phase 4 owns remaining data |
| `POST /api/v1/orders/{id}/checkout` | payment redirect URL (owner-scoped) |
| `GET /api/v1/orders/{id}/checkout/simulate` | stub payments: mark paid + `303` dashboard |
| `POST /webhooks/payments/stripe` | signed Stripe webhook (mounted only in stripe mode) |
| `GET /api/v1/public/catalogue` | read-only pack projection (no auth, `no-store`) |
| `GET /api/v1/public/markets` | read-only market availability projection |
| `GET /` | `302` to the default locale (`/en/`) |
| `GET /{locale}/...` | Go SSR public pages (`en` only in Stage 1) |
| `GET /robots.txt`, `/sitemap.xml`, `/sitemaps/{locale}.xml` | SEO artifacts from reviewed content |
| `GET /site/assets/*` | embedded public CSS/JS/SVG |
| `GET /app`, `/app/*` | embedded SPA, every response `X-Robots-Tag: noindex, nofollow` |
| `GET /dashboard`, `/orders` | legacy SPA checkout return paths, also noindex |
| `GET /assets/*` | SPA build assets (noindex header) |
| unmatched GET | public noindex HTML 404, except `/api/`/`/webhooks/` JSON 404 |

Middleware order is `recoverer → requestID → logger`; user routes additionally pass through
`sessionAuth` in `cookie`/`firebase` modes. `sessionAuth` stores the resolved user in the
request context; handlers enforce ownership and answer `404` for non-owned orders. In
`auth.mode=off` it is a passthrough, preserving the C5 API. Stage 2 account routes instead
use the dedicated fail-closed `requireAccountSession` (never the off passthrough). Every
response carries `X-Request-Id` (inbound value honored). Errors use one envelope:
`{"error":{"code":"<snake_case>","message":"<human>"}}`, mapping
`ErrNotFound → 404`, `ErrConflict → 409`, oversized body → 413, decode/validation →
400, everything else → 500 (detail logged, never returned).

`config.Load` validates enums/required fields before adapters are built; the HTTP layer
adds request-shape validation (required clinic/patient fields, birth-date format,
preferred-slot ordering) and reports all violations in one 400.

## Public SSR site (MVP Stage 1)

The public pages are rendered by the Go binary from embedded JSON content and
`html/template`; no Node/SSG step is involved. The route set is the locale-prefixed
public site (`/{locale}/...`), host-root `robots.txt`, sitemap index/per-locale sitemaps,
and public assets. The authenticated SPA moved to `/app/`, keeping legacy `/dashboard`
and `/orders` return paths. API and webhook routes win over the public catch-all, and an
unknown API/webhook path still returns the JSON error envelope.

The indexability gate is fail-closed and requires all of: review-enabled locale,
reviewed page, page id in `content/indexable.json`, a configured absolute
`INSTEADLY_PUBLIC_SITE_ORIGIN`, and a matching request host. Otherwise the response is
`noindex,nofollow` with no canonical/hreflang and is absent from sitemaps. The release
allowlist is separate from the `reviewed` flag; validation rejects an allowlist entry
that is missing or unreviewed. The five Stage 1 indexable ids are `home`, `how-it-works`,
`pricing`, `markets` and `safety`; Help/About and all legal drafts stay unreviewed,
noindex and unlinked.

Content is typed (heading/paragraph/list/note/table/links plus catalogue-driven
`pack_table` and `market_table`); raw HTML/Markdown is not a block type, and text is
escaped by `html/template`. English (`en`, ltr, reviewed) is the only locale; a synthetic
RTL fixture proves `lang`/`dir` rendering and the noindex gate. Legal identity fields stay
empty until the owner/counsel supply them; draft legal pages render a visible draft notice
and never raw placeholders.

Public analytics is consent-gated and off by default (`INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=off`).
The framework-agnostic facade is served from `/site/assets/`; GA4 config is refused unless
privacy and cookie pages are reviewed, no third-party script loads before consent, and
unknown events/properties are dropped by a versioned allowlist. No user ids, emails, phone
numbers, query strings or health data are sent. CSP allows self assets plus a per-response
nonce for JSON-LD/config; GA4 domains are added only when analytics is configured and the
privacy/cookie prerequisite is reviewed.

The catalogue seed (`internal/adapters/catalogue/embedded/catalogue.json`) is the only
place the pack facts live. The resolver applies effective windows in UTC, a market-specific
offer overrides the market-agnostic family, and an active disabled winner suppresses the
family. `internal/core/validity.ExpiresAt` implements the deterministic calendar-month
expiry contract with month-end clamping and local-date semantics (DST-safe). Stage 1 adds
no purchase/checkout, credits ledger, Firebase auth, directory or call changes.

See [public-site.md](public-site.md) for the content, gate, analytics and open-gate detail.

## Twilio telephony adapter (C1)

`internal/adapters/telephony/twilio` implements `ports.Telephony` + `ports.CallSession`
using Twilio Programmable Voice and bidirectional Media Streams. Provider concepts
(`CallSid`, µ-law, TwiML, signatures) never leave the package.

### Outbound call flow

1. `Dial` validates the clinic number (E.164), creates a `domain.CallID`, registers a
   session, and `POST`s to the Twilio Calls resource with:
   - `Url` → our voice webhook;
   - `StatusCallback` → our status webhook (`initiated`, `ringing`, `answered`,
     `completed`);
   - `Timeout`, `From`, `To`.
2. Twilio status callbacks are normalized to `dialing → ringing → answered`; callbacks may
   arrive out of order, so progress is monotonic and gaps are synthesized.
3. On answer, Twilio fetches `<Response><Connect><Stream url="wss://…">` and opens a
   WebSocket. The adapter validates `start` (AccountSID, CallSid, the `call_id` custom
   parameter, µ-law/8000/1) before accepting media.
4. Inbound µ-law 20 ms frames are decoded, upsampled 8→16 kHz, and delivered as 640-byte
   canonical chunks. Outbound canonical chunks are downsampled with an anti-alias filter,
   µ-law encoded, and sent as 160-byte media frames.
5. Terminal callbacks (`completed`, `busy`, `no-answer`, `canceled`, `failed`) produce
   exactly one `EventEnded` with a normalized `domain.EndReason`; the event and audio
   channels are then closed. Finished sessions stay addressable for 5 minutes so late
   callbacks get a clean response, then are removed.

### HTTP surface

Mounted by `httpapi` only when `telephony.provider=twilio`:

| Route | Purpose |
|---|---|
| `POST /webhooks/telephony/twilio/voice/{callID}` | TwiML: connect the call to a Media Stream (or hang up a finished one) |
| `POST /webhooks/telephony/twilio/status/{callID}` | call progress callbacks |
| `POST /webhooks/telephony/twilio/stream-status/{callID}` | stream started/stopped/error (diagnostics) |
| `GET /webhooks/telephony/twilio/stream/{callID}` | bidirectional Media Streams WebSocket |

Status callbacks require a valid `X-Twilio-Signature` (HMAC-SHA1 over the public URL and
all form parameters). Twilio does **not** sign the TwiML `Url` fetch (verified live), so
that route is guarded by the unguessable call ID plus matching `AccountSid`/`CallSid` form
fields; if a signature is present it must still validate. Stream status callbacks are
diagnostic and accept a signature when Twilio sends one. The WebSocket handshake is
unsigned and is validated by the call ID plus the `start` payload. The public base URL
(`INSTEADLY_HTTP_PUBLIC_URL`) must exactly match the URL configured at Twilio, otherwise
status signatures fail with 403.

### Trial accounts

Twilio strips the `<Stream>` verb from custom TwiML on trial accounts and replaces it with
a "not available on trial accounts" message. Dialing, status callbacks, and TwiML fetching
work on trial; live Media Streams audio requires an upgraded account.

### DTMF

Inbound digits arrive as `dtmf` WebSocket messages and become `EventDTMF`. Twilio's
Media Streams socket cannot send DTMF, so `SendDTMF` updates the call with TwiML that plays
`<Play digits="…">` and reconnects the stream; the session is reconnect-safe across stream
IDs. This remains a C1 stopgap: C4's core IVR policy presses one evidence-backed digit at a
time, but the real outbound-DTMF path is still unproven on the Twilio trial.

### Playback clear and marks (C4)

C4 adds the Media Streams outbound `{event:"clear",streamSid}` and
`{event:"mark",streamSid,mark:{name}}` messages. One writer goroutine owns media/mark/clear
order; `ClearAudio` advances a playback epoch, purges queued actions, resets residual encoder
bytes, and sends `clear`, so old audio cannot race past it. Inbound `mark` becomes exactly
one `EventPlaybackMark` with the opaque core ID; late marks from a cleared generation are
valid races ignored by ID in the core. With no attached stream, clearing local playback
succeeds; after call end the established safe-end semantics apply. µ-law conversion, inbound
DTMF, `StreamReady`, reconnect, and `stop`-is-not-call-end are unchanged.

## Call runner and conversation engine (C4)

`internal/core/runner` owns one order attempt: atomic claim
(`scheduled → dialing`, `Attempts++`), one `Dial` on a call-lifetime context, event-driven
status transitions, the optional C1 `StreamReady()` wait, agent handoff, exactly one
`Hangup`, and exactly one `Finish(outcome)`. A valid dialogue outcome always wins over the
local Hangup reason (`EndAborted`); otherwise a fixed fallback maps the terminal
`EndReason`/provider error to `aborted` or `failed/{busy,no_answer,rejected,ivr_dead_end,
error,other}`. Post-answer `EventDTMF`/`EventPlaybackMark` are relayed on a separate
capacity-64 control channel; overflow closes it and fails the attempt rather than silently
losing a digit or mark — even if the agent raced to a valid outcome, the runner checks the
relay error and refuses to persist it. The terminal `EventEnded` signal stays capacity-one and independent.
`Runner.Run` is synchronous; `Runner.Close` rejects new runs, cancels and waits for active
calls, and `cmd/insteadly` drains it before `http.Server.Shutdown`.

`internal/core/agent` owns the streaming conversation engine (C4): continuous 20 ms framing
and stdlib DSP, adaptive noise/VAD with 60 ms onset and 700 ms hangover, one STT stream per
utterance with live pre-roll+frame feeding, full-duplex barge-in with bounded TTS
`Abort`/`ClearAudio`, per-segment playback marks and conservative confirmed-text history,
deterministic evidence-gated IVR navigation, conservative 3 s hold tone/music detection, and
at most two structured-outcome recovery controls per call. C3's greeting, core-owned tools,
`ValidateOutcome`, booking invariants, and exactly-once runner finalization are preserved.
The agent's narrow `AudioSession` can read/send audio, send DTMF, clear queued audio, and
place marks; it still cannot consume telephony events or hang up. The agent stops/joins its
audio workers before closing the dialogue session; cleanup is 35 s to exceed C2's 30 s TTS
final drain, while interruption is bounded separately at 2 s.

Both packages import only `internal/core/{ports,domain}` (plus the agent from the runner);
`internal/app` is the only composer. There is deliberately **no** public place-call
endpoint in C4 — `Runner.Run` is the invocation surface until C5 owns authenticated,
idempotent scheduling. Exact state machine, DSP constants, barge/hold/IVR/recovery rules,
privacy constraints, and live-test recipes are in [agent.md](agent.md).

## Orchestration (C5)

### Event hub

`internal/core/events.Hub` is a bounded fan-out (64 events per subscriber by default).
`Publish` is non-blocking: a slow subscriber's channel is closed and counted as dropped
rather than stalling a call. The runner publishes after every persisted status change
(dialing/ringing/in_call/finished); the scheduler publishes `paid → scheduled`, requeues,
and exhausted decisions. The HTTP layer only subscribes. A closed subscription is the
client-visible signal to reconnect and re-snapshot.

### Scheduler

`internal/core/scheduler` is one in-process loop (the C7 seam is River):

1. On each tick, if the configured opening windows allow `now`, list up to the free
   concurrency slots from `SchedulerStore`.
2. Lease-claim each candidate (never changing status). A paid order is moved to
   `scheduled(next_attempt_at = now)` via the domain method; a scheduled one goes straight
   to `Runner.Run`.
3. `Runner.Run` remains the **only** `scheduled → dialing` transition and `Attempts++`.
4. After the attempt, classify the persisted outcome: `booked`/`aborted`/`rejected`/`other`
   are terminal; `callback_needed` requeues at `callback_at`; `busy` (15m),
   `no_answer`/`ivr_dead_end` (30m), and `error` (5m) requeue with a linear
   attempt multiplier, advanced to the next opening window. At `max_attempts` a retryable
   outcome becomes terminal `failed/attempts_exhausted`.
5. Every lease is released when the attempt returns; lease expiry is the crash-safety net.

Clocks are injectable (`scheduler.Clock`, `scheduler.FakeClock`), windows are a config JSON
list (Mon–Fri 08:00–18:00 Europe/Vienna by default) and quiet hours are simply the
complement of the windows. The loop is bounded by `max_concurrent`; `Close` stops issuing,
cancels in-flight attempts, and waits for them. `Scheduler.RunOnce`/`Wait` exist so tests
drive scans deterministically under a fake clock.

### Postgres adapter

`internal/adapters/storage/postgres` implements `ports.OrderStore` and
`ports.SchedulerStore` with pgx v5 only (no ORM):

- `orders` table with JSONB `clinic`/`patient`/`outcome`/`recording`/`attempt_history`,
  timestamptz columns, and adapter-local `lease_owner`/`lease_until`.
- Embedded migrations (`migrations/0001_orders.sql`) applied in one transaction under a
  `schema_migrations` version table and an advisory lock, so startup is idempotent and
  concurrent instances do not race.
- `Update` runs `SELECT … FOR UPDATE`, the callback, and the write in one transaction —
  the runner's duplicate-dial fence stays intact cross-process.
- `ListEligible` uses `FOR UPDATE SKIP LOCKED`; `Claim` locks the row, re-checks
  status/lease/due-ness, and updates only the lease columns.
- Postgres mode does **not** expose a blob store; the composition root composes it with
  the local blob adapter.

### Lifecycle

`cmd/insteadly` starts the scheduler before serving HTTP. On SIGTERM/SIGINT it runs:
scheduler → runner → event hub → `http.Server.Shutdown` → Postgres pool close. The pool is
last so a persisting runner/scheduler never touches a closed pool; HTTP drains after the
runner because an active call needs the telephony HTTP/WebSocket surface while it cancels
and hangs up.

## Web app, auth, and payments (C6)

### Auth

`internal/core/auth.Service` is provider-neutral: register/login/logout and cookie-session
validation, with an injectable clock and TTL. It stores only `sha256(hex)` of a 256-bit
random token and relies on `ports.AuthStore` for persistence and `ports.PasswordHasher` for
hashing; bcrypt is the C6 adapter (`internal/adapters/password/bcrypt`, cost 12 by default,
validated 4..31). Login returns the same `ErrBadCredentials` for an unknown email and a
wrong password (no existence oracle), and a malformed hash verifies as `false`.

Cookies are `HttpOnly`, `SameSite=Lax`, `Path=/`, with `Max-Age` equal to the session TTL;
`Secure` is derived from an `https://` `INSTEADLY_HTTP_PUBLIC_URL`. A dedicated CSRF token,
password reset, email verification, and rate limiting are documented C7 hardening; JSON
bodies and SameSite raise the CSRF bar for C6.

`auth.mode=off` (the default) keeps the C5 no-env behavior: unauthenticated orders with
`user_id` empty, and auth/checkout routes answering `501 not_implemented`.
`auth.mode=cookie` enables the full web flow and scopes order list/get/events/checkout to
the session user. The C5 `POST /orders/{id}/call` route and `INSTEADLY_API_KEY` are
unchanged (dev/ops only).

### Identity, consent and account (MVP Stage 2)

`internal/core/ports/identity.go` adds `IdentityProvider`, `IdentityStore` and
`LegalDocumentSource` without widening `AuthStore`/`PasswordHasher`. `domain.User` gains
server-derived email/phone verification and internal UID/source/status fields; the public
JSON still exposes only `id`, `email`, `email_verified`, optional `phone_number`,
`phone_verified` and `created_at`.

`internal/core/auth.FirebaseService` owns verification-before-consent, one-time token-hash
consumption, UID-only upsert, legal acceptance, session issue, UID-checked sync, deletion
and the `RequireVerifiedPhone` seam. `internal/adapters/identity/firebase` wraps the Admin
SDK verifier/deletion calls; `internal/adapters/identity/fake` is the normal test seam.
`internal/adapters/legal/fake` is a compile/test-only reviewed fixture. The composition
root builds the Admin adapter only in firebase mode, leaves `app.Auth` nil and constructs no
bcrypt hasher. `app.New` enforces production mode, reviewed legal availability and zero
legacy password rows; dev serves the explicit legal-unavailable state.

`httpapi` adds `/api/v1/public/client-config`, exchange, sync, consents/acceptance and
deletion. The four account routes use the dedicated fail-closed `requireAccountSession`;
`off` is `501`, legacy `cookie` is `404`, firebase without a session is `401` and a missing
identity service is `501`. The legacy off-mode order passthrough is unchanged. Auth/account
responses are `no-store`; tokens/emails/phones/request bodies are never logged. The SPA
gets a minimal first-party history router and keyed i18n/RTL seam, initializes the Firebase
Web SDK with in-memory persistence, and adds consent-gated `signup_completed`/
`phone_verified` events through the Stage 1 facade. See [identity.md](identity.md).

### Payments

Two adapters implement `ports.Payments`:

- `internal/adapters/payments/stub` (default): `CreateCheckout` returns the authenticated
  simulate URL. The simulate endpoint performs the same `Order.MarkPaid` update the Stripe
  webhook does, so the scheduler path is identical without Stripe credentials.
- `internal/adapters/payments/stripe`: Checkout Sessions via
  `stripe-go/v87` (`stripe.Client`), and `checkout.session.completed` verification through
  `webhook.ConstructEventWithOptions` (HMAC-SHA256, API-version mismatch tolerated). The
  session is correlated by `metadata.order_id` / `client_reference_id`; the webhook bridge
  marks the order paid with the session id as `payment_reference`.

Durable replay safety comes from the domain (`MarkPaid` is a no-op outside `created`) plus a
partial unique index on `orders.payment_reference`. The webhook route exists only in stripe
mode; a bad signature is a `400` (not retryable), and an unknown order is acknowledged with
`200`. Stripe keys/secret are trimmed and non-empty-checked by config, parsed only inside
the adapter, redacted in `Summary`, and never logged.

### SPA serving and build tags

`web/` is a React 19 + TypeScript + Vite app. It consumes the snake_case JSON API verbatim
(no DTO layer), bootstraps the session with `/auth/me`, subscribes to
`/orders/{id}/events` with `EventSource`, and (Stage 2) uses a small first-party history
router and keyed i18n catalog for `/app/*`. The Firebase Web SDK is the only new SPA
runtime dependency and uses in-memory persistence; the app cookie remains the durable
session.

`web/embed.go` (`//go:build webembed`) embeds `all:dist`; `web/noembed.go` (`!webembed`)
returns a placeholder, and `web/serve.go` always compiles and serves either the embedded SPA
with an `index.html` fallback or the placeholder. This keeps `go build ./...` and
`make verify` green without Node. `make build` runs the npm build first and compiles with
`-tags webembed`; `make build-go` is the Node-free backend build. Release artifacts are
built with `webembed`.

### Postgres schema

Migration `0002_users.sql` adds `users` (unique normalized email, legacy bcrypt hash),
`sessions` (token hash primary key, `ON DELETE CASCADE` to users, expiry index), and the
`orders.user_id`/`paid_at`/`payment_reference` columns with an owner index and the partial
unique payment-reference index. `orders.user_id` references `users(id)`; pre-C6 rows keep
`NULL`. Stage 2 migration `0004_firebase_identity.sql` makes the legacy hash nullable and
adds Firebase identity/status columns and checks, `legal_acceptances`,
`identity_token_uses` and `account_deletion_requests`. Version 3 is reserved outside this
branch. Stage 3A adds `0005_directory_call_cards.sql` and Stage 3B adds
`0006_purchases_credits.sql`; Stage 3B applied `{1,2,4,5,6}`; Stage 4A added `0007`
and Stage 4B adds `0008_transcript_segments.sql` for the set at that point
`{1,2,4,5,6,7,8}`; version 3 remains absent. The migration runner applies versions independently, so a later reviewed
version 3 applies after 4. The identity stores and tests
cover UID-only mapping, email conflict, one-time token races and deletion/session
revocation.

## Speech and dialogue adapters

The active speech adapters are `internal/adapters/stt/giggy` and
`internal/adapters/tts/giggy`; the active dialogue adapters are
`internal/adapters/dialogue/openai` and `internal/adapters/dialogue/deepseek`. They implement
the unchanged `ports.SpeechToText`, `ports.TextToSpeech`, and `ports.Dialogue` contracts, so
no provider concept crosses a port boundary. The original C2
`internal/adapters/{stt,tts,dialogue}/mistral` adapters were retired in Stage 7; their
protocols and tests remain in git history. See [giggy.md](giggy.md), [deepseek.md](deepseek.md),
and [openai.md](openai.md).

## Giggy speech adapters

`internal/adapters/tts/giggy` and `internal/adapters/stt/giggy` implement the **unchanged**
`ports.TextToSpeech` / `ports.SpeechStream` and `ports.SpeechToText` /
`ports.TranscriptionStream` contracts, selected with `INSTEADLY_TTS_PROVIDER=giggy` and
`INSTEADLY_STT_PROVIDER=giggy` (Stage 1 TTS, Stage 2 STT). Giggy's REST streaming TTS
(`POST /v1/text-to-speech`, `mode=streaming`) returns int16 LE 24 kHz PCM that the adapter
converts to the canonical 640-byte 16 kHz frames; live STT is a WebSocket with headerless
LINEAR16 frames and a cumulative partial → final state machine; `TranscribeFile` uses the
raw-WAV `mode=batch` POST → poll → signed `result.url` flow.
No port or domain type changed and no Giggy wire concept crosses a boundary. The adapters are
covered by fake-server suites; `internal/app/giggy_integration_test.go` (Stage 3) drives both
real adapters through the real agent/runner against loopback fake Giggy servers, and the gated
`make live-test-giggy` smoke is the only real-provider path (not part of `make verify`). See
[giggy.md](giggy.md) for the exact protocols, limits, costs, and live-test recipe.

## Telnyx telephony adapter (C7)

`internal/adapters/telephony/telnyx` is the second `ports.Telephony`/`ports.CallSession`
adapter. It uses Telnyx Call Control REST + call-control webhooks and is the **server** for
Telnyx's bidirectional Media Streams WebSocket. Provider concepts (`call_control_id`,
`connection_id`, `stream_id`, µ-law, Ed25519 signatures) never leave the package.

- Dial `POST /v2/calls` → `call.initiated`/`call.answered`/`call.hangup` webhooks; on
  answer, `POST /v2/calls/{id}/actions/streaming_start` with `stream_track=both_tracks`,
  `stream_bidirectional_mode=rtp`, `stream_bidirectional_codec=PCMU`.
- Webhooks are Ed25519-signed (`telnyx-signature-ed25519` + `telnyx-timestamp`, message
  `{ts}|{body}`); the media-stream handshake is signed over `{ts}|{stream_url}`. With the
  optional `INSTEADLY_TELNYX_WEBHOOK_PUBLIC_KEY`, signed requests must verify (fail closed);
  unsigned callbacks rely on the unguessable per-call path plus a `call_control_id` (and,
  when present, `connection_id`) match.
- Media stream: `start`/`media`(µ-law 8 kHz)/`dtmf`/`mark`(echo)/`stop`/`error` inbound;
  `media`/`mark`/`clear` outbound. The adapter has a self-contained G.711 + 8↔16 kHz codec
  (a copy, not an import, of the Twilio conversion).
- Outbound DTMF uses `POST /v2/calls/{id}/actions/send_dtmf`; hangup treats `90018`
  (already ended) as success.

Mounted by `httpapi` when `telephony.provider=telnyx`:

| Route | Purpose |
|---|---|
| `POST /webhooks/telephony/telnyx/webhook/{callID}` | call-control events |
| `GET /webhooks/telephony/telnyx/stream/{callID}` | bidirectional media-stream WebSocket |

All tests use in-repo fake REST/WebSocket servers — no account or live call. See
[telnyx.md](telnyx.md) for the verified protocol, signatures, and plan deviations.

## OpenAI dialogue adapter (C7)

`internal/adapters/dialogue/openai` is the second `ports.Dialogue` adapter and the C7
"alternative AI provider". It is structurally parallel to `dialogue/deepseek`: Chat
Completions SSE over stdlib `net/http` + `bufio`, local history, fragmented tool-call
assembly, and the reserved `finish_call` outcome with strict `domain.Outcome` validation.
The OpenAI-specific differences are the base URL (`https://api.openai.com/v1`), the model
(`gpt-4o-mini` default), and the `max_completion_tokens` request field (a test pins it).

STT/TTS stayed on Mistral in C7; that adapter is now retired and the active speech stack is
Giggy (Stage 7). One alternative AI port was enough to prove the swap promise.
All tests use a single `httptest` SSE server — no key, no network. See
[openai.md](openai.md).

## Recording and notifications (C7)

The recording seam is one optional `runner.Config.Recorder` field. `internal/core/recorder`
resolves `recording` as the master gate over the per-order `domain.RecordingFlags`, tees the
dialed `ports.CallSession` (forwarding every method, including optional `StreamReady`), and
on finalize persists two mono WAVs and/or a batch transcript through `ports.BlobStore`.
Flags off ⇒ the original session, no goroutine, zero bytes. `internal/core/notify` is a core
worker over the existing `events.Hub`: `finished` + non-nil `Outcome`, deduped by
`(OrderID, Attempts)`, resolved recipient, best-effort `Notifier.Send`. See
[recording.md](recording.md) and [notifications.md](notifications.md).

## Extension points

| Chunk | Change |
|---|---|
| C1 | ✅ (code) `internal/adapters/telephony/twilio` + `buildTelephony` case + `App.Webhooks`; live audio awaits a Twilio account upgrade |
| C2 | ✅ historical: `internal/adapters/{stt,tts,dialogue}/mistral` + three `build*` cases; live Mistral smoke passed; adapters retired in Stage 7 (git history) |
| C3 | ✅ code complete (historical real-Mistral no-phone gate passed; active stack now Giggy + DeepSeek) `internal/core/agent` + `internal/core/runner`; no new API route |
| C4 | ✅ code complete (historical real-Mistral no-phone gate passed; Mistral adapters retired, active stack now Giggy + DeepSeek): streaming VAD/turn-taking, barge-in, Twilio clear/mark, interrupt/control, TTS abort, IVR, hold, recovery; no new module/env/API surface |
| C5 | 🔵 code complete pending conductor verification: `internal/adapters/storage/postgres`, `internal/core/{scheduler,events}`, place-call + SSE in `httpapi`, Postgres-gated testcontainers suites |
| C6 | 🔵 code complete pending conductor verification: users/sessions + cookie auth, Stripe Checkout + signed webhook + stub, ownership scoping, React+TS SPA embedded behind `webembed` |
| C7 | 🔵 code complete pending conductor verification: `telephony/telnyx`, `dialogue/openai`, `core/recorder` + `runner.Config.Recorder`, `core/notify` + `notify/{log,webhook}`, config/env wiring; **no port/domain change**; no new module dep. Still later: durable outbox, CSRF/reset/rate limiting, Postgres blobs, deployment (Q5) |

## Directory and call cards (MVP Stage 3A)

Stage 3A extends the existing hexagon without changing the order spine:

- Core: `internal/core/directory` (market/visibility/search/import validation),
  `internal/core/callcard` (field validation, drafts/revisions, legal/phone revalidation,
  explicit confirmation, request reads) and `internal/core/intake` (bounded assistant
  service, strict proposal validation, safety and per-user rate limiting).
- Ports: `DirectoryReader`/`DirectoryStore`, `CallConsentSource`, `IntakeAssistant`,
  `CallCardStore`. Core imports no adapter; `make check-deps` stays green.
- Adapters: `directory/fixture` (clearly synthetic test-only data), `catalogue/fixture`
  (test-only enabled market), `intake/fake` (deterministic test fake), `intake/llm`
  (provider-gated existing OpenAI/DeepSeek config over HTTP), and the existing legal fake
  with a separate fixture call-consent scope. Local and Postgres stores implement the new
  directory/call-card ports; migration `0005_directory_call_cards.sql` adds their tables
  plus the appointment seam. Applied set is `{1,2,4,5}`; version 3 remains absent.
- Composition (`internal/app`): production always builds `directory.Service` with
  `AllowSynthetic=false`, leaves `CallCards.Legal` nil (shipping call consent absent) and
  builds the assistant only when a provider is selected with explicit health-data approval
  and existing credentials. The fixture/fakes are never selected by configuration.
- Confirmation is one store transaction over the stored card revision: it marks the card
  confirmed/immutable, creates an unscheduled `CallRequest`, stores the resolved practice
  snapshot for a specific target (or the any-suitable policy) and appends the authorization
  and consent rows. The service resolves the reviewed practice snapshot with the directory
  visibility rule before the transaction; the store only persists it. No Order, credit,
  schedule, call or appointment is written. The legacy `Order.MarkPaid` path is untouched.
- The browser fixture server (`internal/httpapi/e2e_account_fixture_test.go`, test-only)
  composes the synthetic directory/catalogue, fixture legal scope, deterministic assistant
  and seeded sessions. Production composition does not import these modules.


## Call-pack purchases and credits (MVP Stage 3B)

Stage 3B adds a separate payment path without changing the legacy order path:

- Core: `internal/core/credits` owns checkout validation/creation, payment-event
  application, purchases, exactly-one expiring per-purchase lots, the append-only ledger,
  reservations, expiry, refunds/chargebacks, admin grants/adjustments and derived balances.
  It reuses `internal/core/validity.ExpiresAt` and imports no adapter/Stripe type.
- Ports: `CallPackPayments` (separate from `ports.Payments`), optional
  `PackPaymentReconciler` for the operator report, and `CreditStore`/`CreditTx` for
  transactional access. `ports.Payments`, the legacy Stripe order adapter, the stub,
  `Order.MarkPaid` and `/webhooks/payments/stripe` are untouched.
- Adapter: `internal/adapters/payments/stripe` adds `PackAdapter` for test-mode one-time
  Checkout, its own signed webhook normalization and reconciliation reads. It rejects live
  keys and carries no card data; Stripe types never cross the port.
- Storage: migration `0006_purchases_credits.sql` adds purchases, credit lots, the ledger,
  reservations and processed Stripe events; local storage persists the equivalent state
  under the existing data directory for development/e2e. Owner row locks serialize credit
  writes per user in Postgres. Stage 3B's applied set was `{1,2,4,5,6}`; Stage 4A added `0007` and Stage 4B adds `0008`, so the set at that point is `{1,2,4,5,6,7,8}`; version 3 stays
  absent.
- Composition: `internal/app` always wires the credit service for reads; pack checkout and
  the pack webhook are wired only when `call_packs.mode=test` in development with the
  test-key/webhook/public-URL/price-binding gates satisfied. Production remains disabled.
- API/UI: `/api/v1/credits/{packs,checkout,balance,ledger,purchases}` and the authenticated
  `/app/credits` screen; the public pricing page has a server-rendered CTA to `/app/credits`.
  Operator actions use `cmd/insteadly-credits`, not HTTP admin routes.
- Test-mode evidence: Products/Prices are bound in the server catalogue; the gated real
  Stripe test purchase/refund run and all external tax/legal/consumer gates remain open.
  See [credits.md](credits.md).

## Call requests, scheduling and appointments (MVP Stage 4A)

Stage 4A adds a separate call-request product flow without changing the legacy Order spine,
legacy scheduler, payment path or order APIs. `internal/core/calls` owns request states
(`confirmed`, `needs_credits`, `scheduled`, `calling`, `completed`, `cancelled`), candidate
snapshots, durable attempts, lease-claiming worker coordination, windows/backoff/limits,
credit orchestration, recovery, owner cancellation and the durable dialing switch.

- The existing runner/agent engine is reused through a **second composition**: a separate
  agent and runner are built over a `call_attempts` `ports.OrderStore` adapter. That adapter
  projects one attempt into the engine DTO, persists only engine state/captured overrides,
  and never reads or writes the `orders` table. The attempt ID is converted to an
  `OrderID` only at that boundary.
- A unique partial index permits one active attempt per request; a unique reservation index
  permits one outstanding reservation per request and one call ID per reservation. A
  request lease plus the runner's scheduled→dialing fence prevents duplicate calls. Crash
  recovery finalizes finished-pending attempts idempotently; an uncertain connected attempt
  is never auto-retried.
- Additive engine hooks: `domain.CallBrief` (language profile, timezone/preferences,
  requester/notes) is nil for legacy orders; `BookedSlot` gains optional end/confirmation
  fields copied from tool state; `Outcome.AbortSource` plus trusted typed context causes
  identify consumer/far-end/agent/system/operator/runner-shutdown/kill-switch aborts. The
  model cannot supply a source. Legacy nil-brief outcomes stay empty/unchanged.
- Finalization decides the owner-cancel fence under the credit user lock and persists a
  durable plan (`finalization_state=crediting`) before applying and committing the
  idempotent ledger action. Only then does it write the request/attempt finalization; a
  failure at either step leaves a recoverable crediting plan. Owner cancel is refused
  while the request has a crediting attempt. Terminal outcomes are preserved; only
  retryable/non-terminal attempts become `completed/aborted/consumer`. See
  [credits.md](credits.md).
- `internal/core/calls` uses the Stage 3B credit service as the sole ledger writer. The
  exact consume/release rule is in [credits.md](credits.md). Appointments are created only
  from a connected, tool-confirmed `booked` outcome; failed/aborted/callback never create
  one. Callback is terminal. The operator-only `cmd/insteadly-calls` writes the durable
  `call_control` switch; no HTTP admin route exists.
- Migration `0007_call_requests_scheduling.sql` is additive; applied set after 4A was
  `{1,2,4,5,6,7}` and after 4B is `{1,2,4,5,6,7,8}`, version 3 stays absent. Production
  composition defaults `calls.enabled=false` and has no shipping call-consent scope, so it
  fails closed. Tests use fake telephony/loopback fixtures only. Real-phone, G3a/b/c,
  legal/provider and translation gates remain open.

## Owner transcript and translation (MVP Stage 4B)

Stage 4B adds `internal/core/transcript` (owner-checked append/read, per-request sequence,
retention read filter, translation state, bounded queue/overflow marker, async translation
worker and snapshot-first SSE hub) and `internal/adapters/translator/{fake,llm}`. The
optional agent final-utterance sink is the only engine change. `transcript_segments` stores
text only (no audio/BLOB, prompt, tool or reasoning columns) with a per-request sequence
unique constraint and translation lease fields; `call_attempts` gains a text-free
`transcript_incomplete` flag. Translation never changes scheduling, credit, outcome,
appointment or cancel state. Stage 4B shipped composition leaves capture off with no
reviewed retention/consent configuration; the translator defaults `off`, the fake is
test-composition only, and the real adapter requires explicit health-data approval plus
existing provider configuration. No live provider, recording or retention deletion/export
job is added. See [api.md](api.md), [agent.md](agent.md) and
[plans/mvp-phase4.md](plans/mvp-phase4.md).


## Durable notifications and audited support (MVP Stage 5A)

The Stage 5A additions stay inside the existing hexagon. `internal/core/notifications`
depends on `NotificationStore`/`NotificationSource`/`EmailSender`/`AuthStore` ports and
derives events only by sweeping committed call-request and credit-ledger state; call and
credit finalization code is unchanged. The source adapters expose read-only facts; the
store adapters own event/channel atomic inserts, preferences, in-app reads, outbox
claim/lease state, keyed suppressions and source watermarks (`migrations/0009`). Email
senders are `internal/adapters/email/log` (no network), the Stage 6F development
`internal/adapters/email/resend` adapter, and a test-only `fake`; production notifications
remain fail-closed behind the Stage 7E approval/legal gate and the final policy,
approval and secret inputs. Stage 7E PR1 adds versioned category/template classification,
optional-category preference/unsubscribe and one-click tokens, the signed Resend feedback
route and committed-state confirmation triggers (`migrations/0017`).

`internal/core/support` owns staff authorization, grant rules (different actor, scope,
TTL ceiling), least-privilege projections and the audit-before-return rule over
`SupportStore`. `migrations/0010` adds the allowlist, grants and append-only audit; the
Postgres audit table rejects UPDATE/DELETE with a trigger and the local adapter uses an
append-only JSONL file. Stage 7E PR2 adds owner-scoped support intake with a durable
receipt and optional bounded message, operator email/post intake, the staff queue and
fixed-code status actions (`migrations/0018`, local/Postgres stores). Staff queue
metadata is an active-operator read with no message; message content requires the
existing JIT grant with subject `support_request` and scope `message`, is audited before
return and is never in audit metadata or logs. Operator mailbox intake/status writes commit
their operator audit row in the same store transaction; a failed audit rolls back the
write. Support-request event history is appended immutably, classified as `support_audit`
(counted by the account-deletion proof), and has no request-row foreign key so it survives
a later approved request deletion; operator-audit owner resolution falls back to this
retained `request_id` -> `user_id` mapping. Atomic operator writes also emit the
content-free support-access metric after success (including duplicate intake retries).
Customer notice copy is an explicitly versioned artifact loaded via `INSTEADLY_SUPPORT_NOTICE_FILE`; there is no built-in notice and
unapproved/provisional artifacts are refused in production. The operator CLI
`cmd/insteadly-support` records mailbox intake and status actions; no staff credential,
mailbox send, free-text search, bulk export or attachment path is added. Support stays
refused in production.

Composition (`app.New`) only builds the notification service when
`notifications.enabled` plus a valid policy are present (the only committed one is the
provisional/unreviewed Stage 6F development fixture), and only builds support when
`support.enabled` is true with Firebase auth mode. Notifications/support and any email
sender are refused in production. `App.Start` starts the notification loop
(idempotent sweeps + email worker) and `App.Close` stops it. The legacy
`internal/core/notify` worker, SMS/patient-phone fallback and Order semantics are
untouched. After 5A the applied set was `{1,2,4,5,6,7,8,9,10}`; version 3 stays absent.
The compiled release now includes `0015`–`0018`; production's verified baseline remains
1–16/44 tables until the owner-authorized 7E migration window. Stage 7E PR4 adds the
controlled operator path `cmd/insteadly-migrate` (`--check`, `--clean-store`, explicit
`--apply`): it verifies the exact compiled migration set and table count (1–18/47 public
base tables including `schema_migrations`), refuses unknown baselines and runs a
read-only clean-store count check covering demo/test accounts, test-mode purchases,
demo-seeded credits/requests/appointments/notifications and synthetic directory rows.
Production app startup and the Postgres operator CLIs no longer call `Migrate`: they
verify the exact compiled migration set, table count and clean-store state and refuse
otherwise, with the 7A legal gate running before storage is opened. Only
`insteadly-migrate --apply` applies pending migrations in production.
`insteadly-preflight` reports the same expected/applied table count and clean-store
state and fails on drift. Existing plain local backup/restore scripts remain interim;
`pg-backup-encrypted.sh`/`pg-restore-encrypted.sh` add owner-supplied encryption and
off-site command capability, and the runbooks document the still-open owner gates and the
Postgres 18 production restore drill recipe. No production migration, credential
installation, restore or enablement is performed by the code.

Stage 7E PR5 adds monitoring/readiness and proxy-aware limits without enabling production.
`App.Start` serves `/readyz` on the same loopback metrics listener as `/metrics`: the store
readiness probe pings storage, Postgres additionally requires the exact compiled migration
set, and an owner-supplied backup marker is checked against an owner-supplied
`INSTEADLY_BACKUP_MAX_AGE` (unconfigured/missing/stale makes readiness `503`, so green
readiness always asserts backup freshness). The backup scripts write the non-secret
mode-`0644` RFC3339 marker only after a successful dump (the encrypted wrapper only after
the off-site put), and the registry exposes fixed backup timestamp/age gauges. `httpapi` rate
limits now derive anonymous client IPs from `X-Forwarded-For` only when the immediate peer
is in the explicit trusted-proxy list, walking the chain right-to-left to ignore spoofed
prefixes; the bucket map is bounded with expired eviction. Production rate limits refuse a
missing trusted-proxy list or an unset per-class value, and no final production rate-limit
value, alert provider, threshold, on-call owner, monitoring account or backup marker path
is committed. See [runbooks/monitoring-rate-limits.md](runbooks/monitoring-rate-limits.md),
[runbooks/logs-metrics-alerts.md](runbooks/logs-metrics-alerts.md) and
[runbooks/production-account-ops.md](runbooks/production-account-ops.md).

Stage 5B adds `internal/core/dataprivacy` and migration `0011_retention_deletion.sql`
(applied set `{1,2,4,5,6,7,8,9,10,11}`; version 3 absent). `app.New` builds the privacy
service only when a valid owner/counsel policy file is configured (export then exists);
retention and account-deletion workers additionally require `retention.enabled`; in
production the data-deletion worker and owner export require the explicit policy approval
record matched to the final legal versions, while the 7A legal gate runs first. The
Stage 2 provider-first sign-in/account deletion request remains available with the
Firebase identity path and leaves data deletion pending for that gated worker. `App.Start` runs the leased retention/deletion loops and the
optional loopback metrics listener; `App.Close` stops them. The Stage 2 provider-first
deletion boundary is unchanged and the data worker never calls the provider. Financial
rows stay with `request_id` detached; support audit/proof are content-free. HTTP rate
limits are default-off in-process middleware, and audited restrictions are enforced by the
existing call scheduler/checkout service without weakening existing caps. Backup/restore
scripts and runbooks are local/test-only; no 5C/SEO/pilot work was included in 5B.

Stage 5C adds no migration, runtime worker or product behavior. The existing publicsite
and httpapi boundaries are locked by tests: only the reviewed English pages remain
indexable and the new /app surfaces, account/export APIs and other private routes stay
noindex/no-store or robots-disallowed with no private path in sitemaps, hreflang, JSON-LD
or robots allow rules. `cmd/insteadly-preflight` is read-only: it uses
`local.OpenReadOnly` or `postgres.New` plus `AppliedMigrationVersions`, `TableCount` and
`CleanStoreCounts` (no migration), loads configured policies, prints safe state/counts and
marks external owner gates open.
`web/e2e/pilot.spec.ts` runs a deterministic loopback smoke against an isolated test-only
fixture instance with fake email capture, staff/grant fixture, synthetic retention policy,
shared fixture clock and deterministic hooks; all live/legal/provider/backup/support gates
remain open. See [runbooks/pilot-readiness.md](runbooks/pilot-readiness.md),
[runbooks/pilot-smoke.md](runbooks/pilot-smoke.md),
[runbooks/seo-measurement.md](runbooks/seo-measurement.md) and
[seo/prompt-baseline.md](seo/prompt-baseline.md).

Stage 6C adds `0012_test_phone_verification.sql` for its isolated test-phone marker. Stage
7B PR 1 removes that fallback and adds `0013_drop_test_phone_verification.sql`, which clears
test-only phone numbers that never had provider verification and drops the marker column.
The removed flag, endpoint, client field and UI are described in
[docs/identity.md](identity.md). The current applied set is
`{1,2,4,5,6,7,8,9,10,11,12,13}`; version 3 remains absent.

## Stage 6F development transactional email

Stage 6F adds `internal/adapters/email/resend`, implementing the existing
`ports.EmailSender` without a new port or retry loop. `notifications.email_provider=resend`
requires the registered secret `INSTEADLY_RESEND_API_KEY` plus the existing sender, hash
key and public origin. The adapter posts the fixed server template to Resend, forwards the
stable outbox ID as `Idempotency-Key`, disables redirects, bounds request/response bodies,
maps provider failures to the safe `ports.EmailDeliveryError` classes and never logs or
returns the key, recipient, subject, body or provider response body. Config summary and
preflight report provider and key-presence status only, never the secret value; a missing
key fails configuration with a key-free error.

The only committed notification policy is
`deploy/phase6f/notifications-policy.provisional.json`
(`PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed`), a development-only, not
owner/counsel-reviewed fixture (in-app default on, email default off). The product sender
is `Insteadly <contact@insteadly.org>` and the public contact is
`contact@insteadly.org`. Production notifications/email remain fail-closed without the
approved policy/approval and 7A legal gate; the signed bounce/complaint route and
approved confirmation triggers are implemented but not configured on the live host,
which remains `environment=development`.
The existing preference/outbox/suppression machinery is reused; the notification page
reports `email_available=true` when a sender is wired.
