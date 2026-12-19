# MVP Phase 3 (Stage 4) — call requests, call execution, appointments and live translated transcript

**Status:** revised after plan review; ready for approval · 2026-12-19
**Revision 3 (credit-source consistency):** a connected abort consumes only for a
trusted connected source (`consumer`, `far_end`/practice, `agent`, or an
engine/provider-classified connected abort); an unrecognized/unknown/empty connected
abort defaults to a system-failed release (do not charge without attribution). Trusted
`system`/`operator`/`runner_shutdown`/`kill_switch` aborts and pre-connect/system-failed
attempts release; legacy nil-brief outcomes are unchanged. Revision 2's owner-cancel
endpoint and pre-dial `cancelled` path remain.
**Planning branch:** `feat/mvp-phase4`, based on Stage 3B merge `920f51c` and the Stage 3
close docs commit `2edf8a7`. This planning task commits only this document.
**Scope:** Phase 3 of the MVP brief, delivered as **two separately reviewed increments**:
**4A scheduling, call execution, credits integration, structured outcomes and appointments**
and **4B the owner-only live translated transcript**. This plan is one contract for both.
**Inputs:** [MVP brief](../mvp/agent-team-brief.md) ·
[product definition](../mvp/README.md) ·
[implementation plan](../mvp/implementation-plan.md) ·
[SEO/LLM plan](../mvp/seo-and-llm-visibility.md) ·
[Stage 1 plan](mvp-phase1.md) · [Stage 2 plan](mvp-phase2.md) ·
[Stage 3 plan](mvp-phase3.md) ·
[architecture](../architecture.md) · [API](../api.md) ·
[directory and call cards](../directory-and-call-cards.md) · [credits](../credits.md) ·
[agent](../agent.md) · [recording](../recording.md) ·
[recorded stages](README.md).

Naming: the stage list calls this **Phase 3 / Stage 4**, branch `feat/mvp-phase4`. This plan
uses **4A/4B** for its two reviewable PRs. It does not close any external gate and does not
implement feature code. No real clinic is called, no live telephony/LLM/translation/Stripe
path is enabled or exercised, and no new provider is approved.

---

## 0. Stage boundary and review split

| | **4A — scheduling, call execution, credits, outcomes, appointments** | **4B — live translated transcript** |
|---|---|---|
| Branch / PR | `feat/mvp-phase4a` from `main` after this plan is accepted; one reviewed PR (ordered commit series) | `feat/mvp-phase4b` from merged 4A; one reviewed PR |
| Includes | Call-request scheduling states; candidate resolution for specific/any-suitable; per-practice opening hours, card preferences/quiet hours, contact limits and backoff; durable attempt records; reuse of the existing runner/agent/telephony/speech/dialogue/IVR/barge-in/structured-outcome engine through a second engine composition; credit reserve/consume/release integration; safe outcome mapping; Appointment creation from tool-confirmed booked outcomes; appointment/request/call APIs; request/attempt status SSE; `/app/requests` UI; kill switch; migration `0007` | Transcript segment model and store; capture of final assistant utterances and final practice STT text; translation port, deterministic fake, provider-gated adapter; async translation worker; owner-only transcript JSON and snapshot-first SSE; retention metadata and read boundary; `/app/requests/:id` live view; migration `0008` |
| Not included | Transcript capture/translation/streaming, translation provider, audio recording, notifications, retention/export/delete implementation, support/admin console, live telephony/clinic calls, new markets/locales, subscription billing | Any change to scheduling, credit, outcome or appointment semantics; audio recording; live translation; new provider approval; notifications; retention/export/delete implementation |
| Migration | `0007_call_requests_scheduling.sql` | `0008_transcript_segments.sql` |
| Applied migration set | `{1,2,4,5,6,7}` | `{1,2,4,5,6,7,8}` |
| Test fixture | Synthetic directory/legal/catalogue, fake telephony, fake credits-granted user, test call-control switch | Adds deterministic fake translator and scripted final utterances; no raw audio |

The split is branch-and-PR separation, not two contracts. **4A must not import 4B packages.**
**4B must not change 4A's scheduling, credit, outcome or appointment semantics.** 4B may add
the call-time gate that a production composition with calls enabled also has a reviewed
transcript-capture policy; that gate is a composition rule, not a scheduling rewrite.

**Not in this stage:** notifications/transactional email or an in-app notification centre
(Stage 5); retention/export/deletion *implementation* (Stage 5; 4B only defines the boundary
and read filter); support/admin console or audited support access (Stage 5; an operator
kill-switch CLI is operational control, not a support console); WhatsApp/Telegram; mid-call
questions; new markets or new call-language packs beyond extracting the existing German
pack; subscription/trial/coupon billing; live telephony, live LLM/translation or live clinic
calls; audio recording; self-service reschedule/cancel with a clinic; inbound callbacks;
clinic portal; native apps; medical records/insurance; a rewrite of the call engine; and
any internal commercial analysis.

---

## 1. Verified current state and gate assessment

### 1.1 Facts in this worktree

Verified at plan time against the repository, not copied from older status prose:

- **Clean base.** `feat/mvp-phase4` is based on merged Stage 3B `920f51c` plus the Stage 3
  close docs commit `2edf8a7`. Only this plan is added by the planning task. The primary
  checkout `/Users/q/Insteadly` is not read or modified. The migration directory contains
  `0001_orders.sql`, `0002_users.sql`, `0004_firebase_identity.sql`,
  `0005_directory_call_cards.sql`, `0006_purchases_credits.sql`. **Version 3 is absent and
  stays absent.** Existing Postgres tests assert the exact set `[1 2 4 5 6]`.
- **Engine shape.** The call engine is a working ports-and-adapters implementation:
  `internal/core/runner` owns claim → dial → event-driven status transitions → agent
  handoff → one hangup → one `Finish(outcome)`; `internal/core/agent` owns streaming STT,
  TTS segmentation/playback confirmation, VAD/turn-taking, barge-in, IVR, hold and bounded
  structured-outcome repair; `internal/core/scheduler` owns opening windows, leases, retry
  backoff and callback requeue for legacy Orders; telephony (Twilio/Telnyx/stub), speech
  (Giggy/stub), dialogue (DeepSeek/OpenAI/stub) and recorder/notify adapters are swappable.
  Existing tests are fake/loopback and no real-phone M0/M1 walk is evidenced.
- **The engine is Order-oriented in exactly four places.** `runner.Run(ctx, OrderID)` and
  `runner.Config.Orders ports.OrderStore`; `agent.Engine.Run(ctx, order domain.Order, …)`
  and `agent.Config.Orders ports.OrderStore` (used by `capture_info`); telephony
  `Dial(ctx, order)` only reads `order.Clinic.Phone`; and `agent`'s prompt/greeting/time zone
  use the legacy Order fields with fixed German strings. `sttLanguage` is fixed to
  `de-AT`; TTS uses the provider default voice. The telephony adapter generates its own
  provider call ID internally and does not expose it.
- **Abort classification.** The engine currently persists `aborted` outcomes with a fixed
  safe `Detail` but no actor/source: the runner maps caller/runner context cancellation to
  `aborted` and the overall call deadline to `failed/other`, the agent can return
  `aborted`, and the fallback maps provider `EndAborted` to `aborted`. The Stage 4 plan
  adds an additive `AbortSource` on the engine outcome (new call-request path only) and
  typed context causes so consumer/operator/system/runner/kill-switch causes are
  distinguishable. Legacy nil-brief outcomes are unchanged.
- **Existing Order flow.** The legacy `Order` state machine, `/api/v1/orders*` routes,
  cookie/off auth, legacy `ports.Payments`/Stripe order adapter, `Order.MarkPaid` and the
  legacy scheduler are live code and must keep their existing behavior.
- **Stage 3A request seam.** Confirmation atomically sets a card confirmed, creates an
  unscheduled `CallRequest` (status `confirmed`), stores the specific-practice candidate
  snapshot or the any-suitable policy, and records an authorization row plus call-consent
  rows. Any-suitable has **no candidates** yet. The `Appointment` table/domain exists with
  no writer. `call_requests.status` is constrained to `confirmed|cancelled`. The request
  domain/table has no Locale, outcome, next-attempt, attempt-count or lease state. Shipping
  directory, call-language, legal/consent and market gates are false; production composes
  no call-consent source and no synthetic directory.
- **Stage 3B credits.** `internal/core/credits` owns purchases, per-purchase expiring lots,
  the append-only ledger, reservations, expiry, refunds and derived balances. The existing
  primitives are `Reserve`, `Consume`, `Release`, `ExpireDue`, with reservation state
  `reserved|consumed|released` and request/call linkage fields. **`Reserve` currently
  requires request status `confirmed`, does not accept/set a call ID, and does not enforce
  one outstanding reservation or the card's `max_credit_spend`.** The reservation table has
  no uniqueness on request/call. Credits are market-scoped. Earliest-expiring-first,
  reservation-before-expiry consume, release-after-expiry and expiry sweep are already
  tested.
- **Transcript state.** There is no transcript stream, translation port, transcript store,
  transcript API or live UI. Recording/transcript flags and post-call blob artifacts exist
  for legacy orders behind flags that are off by default. The order SSE endpoint is
  snapshot-then-live with no replay; `Last-Event-ID` is ignored and a slow subscriber is
  dropped. The SPA has no live transcript or appointment screen.
- **Web.** `/app/requests` and `/app/requests/:id` are authenticated, verified-phone,
  noindex read-only views of confirmed requests/candidates. `/app/call-cards`,
  `/app/search` and `/app/credits` exist. There is no appointment UI and no transcript UI.
  Routes, i18n (English reviewed only), router, analytics facade and RTL test seam are
  existing conventions.
- **Tests/tooling.** `make verify` (gofmt/vet/race/dependency guard/Node-free build),
  `make test-postgres` (Docker/testcontainers), web Vitest/typecheck/build, and
  `make web-e2e` (embedded binary + Playwright/axe, loopback-only). The browser fixture
  server is test-only and composes fake identity/legal/directory/catalogue/session state.
- **Gates.** The real-phone M0/M1 walk, production telephony/caller ID, legal call/
  transcript consent, directory, AI/provider health-data approval, Firebase/phone providers,
  tax/consumer/refund/credit terms, production deployment/secrets and retention/deletion are
  open. Stage 3B has real Stripe test-mode purchase/refund evidence but dispute evidence is
  still unrun. None of this changes the open status below.

### 1.2 Gate register (nothing here is closed by this plan)

| Gate / input | Status now | Missing / owner | Stage 4 treatment |
|---|---|---|---|
| **Real-phone M0/M1 + production telephony/caller ID** | **OPEN** — code and fakes only; no real-phone walk, number, signature-verified production webhook/tunnel or provider decision | Owner/provider; controlled test destination; runbook | 4A reuses the existing adapter contracts. The new scheduler is gated by `calls.enabled` and a durable switch default-off. Normal tests use fake telephony/loopback only. No live calls. |
| **G1 legal/counsel + call/transcript consent** | **OPEN** — shipping call-consent scope absent; no DPIA/DPA/subprocessor/retention decision | Owner/counsel | Scheduling rechecks the reviewed call-consent scope and the stored authorization snapshot; fail closed when unavailable/stale. 4B transcript storage requires a reviewed transcript-policy/retention configuration; shipping composition has none. |
| **Call-language/voice certification + provider approval (D6)** | **OPEN** — only the existing German behavior; no provider is approved for health data | Owner/counsel | 4A extracts the existing German strings into one reviewed language pack and makes language/STT/voice profile data. A request whose call language has no configured certified profile is not dialed. No new language is claimed. 4B's real translator is provider-gated and off; no approval is implied. |
| **G2 directory readiness** | **OPEN** — synthetic fixture only; market disabled | Owner/licensing | Candidate resolution reuses the 3A visibility rule. Production has no visible records; any-suitable resolves to nothing and fails closed. Fixture candidates are test-only. |
| **G4 payments / tax / consumer / refund / credit terms** | **OPEN/PARTIAL** — test purchase/refund evidenced; dispute unrun; final terms open | Owner/counsel/Stripe | 4A consumes the Stage 3B ledger primitives; no new payment path. The credit-rule wording, callback handling and no-charge edges remain subject to final terms approval. |
| **Firebase/phone provider** | **OPEN** from Stage 2 | External account/config | No new provider claim. Scheduling rechecks server-side phone verification. Browser fixtures use the test-only seeded session. |
| **Production deployment / secrets / distributed rate limits** | **OPEN** | Host/region/secret store | No deployment claim. The request scheduler is single-runner, in-process with durable leases; no autoscaling promise. |
| **Retention/deletion/export + support audit** | **OPEN (Stage 5)** | Policy and jobs | 4B stores `retention_expires_at`, filters expired reads and leaves deletion jobs to Stage 5. No support/admin HTTP surface. |
| **Real translator health-data approval** | **OPEN — no provider approved** | Owner/counsel | 4B ships a deterministic fake for tests and a provider-gated adapter that is disabled by default; no live translation test is run. |

**No fake gate.** 4A/4B may merge with tests green while these external gates are open.
"Code complete" is not a Phase 3 exit and is not a launch.

---

## 2. Architecture and decisions

### 2.1 Shape

Extend the existing Go hexagon and React SPA; add no second backend:

```
/app requests + live transcript (Stage 4 UI, noindex)
        │ HTTPS JSON / SSE, same-origin HttpOnly session
        ▼
internal/httpapi (owner-scoped, q, verified-phone, fail-closed auth)
        ▼
internal/core
  ├─ calls        scheduling, candidate selection, attempt lifecycle, credit
  │               lifecycle, outcome mapping, appointment creation, kill switch
  ├─ transcript   (4B) owned segments, translation state, read boundary
  └─ agent/runner (existing engine, one new composition over call attempts)
        ▼
ports + adapters
  ├─ storage/local, storage/postgres   (migration 0007 then 0008)
  ├─ directory (fixture test-only; visibility rule in core/directory)
  ├─ legal (fixture test-only call-consent scope)
  ├─ telephony/speech/dialogue (existing adapters, unchanged ports)
  └─ translator/fake (test-only), translator/llm (provider-gated, 4B)
```

### 2.2 Engine reuse seam (the central decision)

**The existing engine's control flow is reused, not rewritten.** A **second engine
composition** is built from the same runner and agent types (with the additive brief/
outcome/sink hooks below), but wired to a new **call-attempt store** instead of the legacy
order store:

- The new `internal/core/calls` scheduler owns the product request, candidate, attempt,
  outcome, appointment and credit lifecycle. It invokes the existing
  `Runner.Run(ctx, id)` for one attempt at a time.
- A new storage adapter implements `ports.OrderStore` for the engine over the
  `call_attempts` table. `Get` projects one attempt into the existing `domain.Order`
  engine DTO (status, clinic, patient, preferences, outcome); `Update` persists only the
  engine state and the allowed captured fields. It **never writes the `orders` table** and
  is not reachable through `/api/v1/orders*` or the legacy scheduler.
- The attempt ID is a `domain.CallID` (32 lowercase hex). At the single engine boundary it
  is explicitly converted to `domain.OrderID` solely because the existing engine's
  signature uses that type. No other code treats an attempt as an Order; no legacy order
  row, `Order.MarkPaid`, order payment or legacy scheduler is involved.
- The new runner and its agent are separate instances from the legacy runner/agent. They
  share the telephony/speech/dialogue adapters (which are concurrent-safe) and use the new
  attempt store. The legacy runner/agent, legacy scheduler, legacy event hub and legacy
  order routes remain unchanged. `App.Start`/`App.Close` own both instances; the new
  instances are constructed only when the call feature is enabled.
- The engine's existing `ports.Telephony`, `CallSession`, STT/TTS/dialogue ports and IVR/
  barge-in/structured-outcome logic are untouched. The telephony adapter keeps generating
  its internal provider call ID; the stable product call/attempt ID is the new `CallID`
  used by the ledger, appointment and transcript. Provider call IDs never become product
  links.
- The attempt's immutable call context is **reconstructed** from the confirmed card,
  request, candidate snapshot and server-verified account phone when the engine loads it.
  It is not duplicated as a second copy of the card in the attempt row. Only the call's
  captured overrides and engine/outcome state are stored per attempt.
- The engine's prompts/policy/greeting are parameterized through an optional
  `domain.CallBrief` carried on the engine `Order` (`json:"-"`, nil for legacy orders). The
  brief carries the request's call language profile, practice/market timezones, approved
  card preferences/notes/exclusions/requester and the language pack. Legacy nil-brief
  behavior is byte-for-byte preserved. The existing German policy/greeting/repeat strings
  are extracted into the one reviewed German pack; no new language is added.
- The attempt store records when the engine reaches `in_call` (`connected_at`) and when
  the runner returns. The calls scheduler uses those plus the runner's returned error to
  apply the exact credit rule (§3.4) and to create an appointment only from a validated
  tool-confirmed `booked` outcome.
- Additive engine capabilities: (a) the brief-aware language/preference path; (b) additive
  omitempty `ends_at`/`confirmation_code` on `BookedSlot`, populated only on the
  call-request path from the tool-confirmed booking; (c) additive `AbortSource` on the
  outcome plus typed context causes, so the calls scheduler can classify a cancellation
  without parsing free text; and (d) in 4B the optional final-utterance transcript sink.
  The legacy outcome shape is unchanged when the brief is nil and no typed abort cause is
  supplied. The engine's abort source exposure is specified in §3.4; the model can never
  supply a trusted system/operator/kill-switch source.
- The new runner's recorder is **nil** for call requests; audio recording remains off and
  no audio blobs are written. The legacy recorder path is untouched.

**Rejected alternatives:** writing CallRequest attempts into the legacy `orders` table or
using the legacy Order scheduler; making the CallRequest itself an Order; changing the
engine's public ports to a new generic type in this stage; a second copy of the call
engine/agent; per-call provider voice adapters; and storing a duplicate full call card in
the attempt row. The chosen seam keeps the engine control flow and the legacy compositions
intact, restricts the changes to explicit additive hooks, and keeps the two product flows
separate.

### 2.3 Decisions

| ID | Decision | Rationale |
|---|---|---|
| **4A-1** | Second engine composition over a `call_attempts` `ports.OrderStore` adapter; no Order rows, no legacy scheduler/API use, no engine rewrite (§2.2). | Reuses the call engine without overloading the prototype's Order aggregate; legacy behavior stays untouched. |
| **4A-2** | Add explicit request states `confirmed`, `needs_credits`, `scheduled`, `calling`, `completed`, `cancelled`; request outcome is set only on `completed`. Specific/any_suitable candidates are snapshotted and ordered. | `scheduled` means a durable attempt + reservation exists; `needs_credits` makes the reservation rule visible and keeps no-call-without-credit fail-closed. |
| **4A-3** | Reserve **when the next attempt is scheduled**, which may be before its allowed dial window; hold it through waiting/backoff and the call. A request that cannot reserve enters `needs_credits` and is retried. Release only for a cancelled/unused attempt or a non-chargeable result. | Matches Stage 3B's reservation-before-expiry rule (a reserved credit survives a scheduled call after lot expiry) and prevents no-call-without-a-durable-reservation. |
| **4A-4** | Credit rule: consume one credit per connected call only when the attempt is specifically attributable as connected. Release pre-connect failures (no-answer, busy, rejected-before-answer, dial/provider failure, no usable session), system-failed attempts (runner operational error, provider failure, `failed/error`, overall timeout, abandoned attempt), and connected aborts whose source is unknown/empty or trusted `system`/`operator`/`runner_shutdown`/`kill_switch`. A connected abort **consumes** only for trusted connected sources `consumer`, `far_end`/practice, `agent`, or an engine/provider-classified connected abort. Booked/callback consume; connected non-system failures consume. Unknown/empty is a system-failed release (no charge without attribution). Exact predicate in §3.4. | Aligns the brief §2.1 and README PAY-4 "one credit per connected call"; a user/consumer hang-up after connection is a connected call and consumes because its source is consumer, not because unknown defaults to consume. A free user-abort rule would be an owner/legal term change, not this default. |
| **4A-5** | One active attempt per request enforced by a unique active-attempt index, request lease and the engine's scheduled→dialing fence; one outstanding reservation per request/attempt. Crash recovery never auto-retries an unfinished, possibly-connected attempt. | No duplicate calls/spend; conservative recovery after uncertainty. |
| **4A-6** | Recheck at scheduling: server-verified phone, current reviewed call consent + authorization snapshot, market enabled/all gates, call language profile certified, directory visibility, contact limits and kill switch. | "No calls without server-confirmed phone/consent/credits/market gates"; fail closed. |
| **4A-7** | User call windows are the card's existing preferred days/time windows; quiet hours are their complement and the practice's stated hours. A separate call-contact-preference field/UI is not added in this stage. | Uses the single preference set the card already has; no invented appointment/availability claim. Flagged for product review if appointment vs contact preferences must split later. |
| **4A-8** | Cards' appointment preferences are also the contact windows; appointments come only from the tool-confirmed `booked` outcome with start, end, doctor string and confirmation code copied from tool state; practice is the dialed candidate; doctor ID is not invented. | No time/date/doctor invention; preserves exact confirmation evidence. |
| **4A-9** | Any-suitable candidates are resolved once at scheduling under the 3A visibility rule, bounded and ordered deterministically; "available now" is never claimed. One active call per request; candidates advance sequentially after a connected non-booked failure only if credit budget remains. | Bounded multi-candidate orchestration without duplicate booking risk. |
| **4A-10** | `callback_needed` is terminal for the request: the exact callback time is stored, no further call is made and no additional credit is reserved. A future callback would be a new confirmed request. | Avoids surprise charges and duplicates; user sees the action. Callback automation is not in this stage. |
| **4A-11** | A provider-gated language-profile config and one extracted German pack; STT language/TTS voice come from the profile; legacy nil-brief behavior is preserved. No new provider/language. | Parameterizes the hard-coded call language without claiming new locale coverage. |
| **4A-12** | Owner cancellation is an explicit owner+verified-phone `POST /api/v1/call-requests/{id}/cancel` endpoint and UI. `confirmed`/`needs_credits`/`scheduled` → `cancelled` with no call and any reservation released. `calling` sets a durable cancel request and cancels the active attempt with consumer cause; the attempt ends `aborted` (source consumer), the request `completed` with that outcome, and the credit follows the connected rule. `cancelled` is only this pre-dial owner path; in-flight system/operator/runner/kill-switch aborts are `completed/aborted` with their trusted source, not `cancelled`. Terminal `completed` is `409 already_completed`; repeats are idempotent. | Every `cancelled` path has an owner/actor and a route; no hidden system cancellation. No call/no charge before dial; connected consumer cancellation consumes (per 4A-4) unless approved terms later change it. |
| **4A-13** | Expose the engine's abort actor additively: `Outcome.AbortSource` (omitempty) + typed context causes (`context.WithCancelCause`) set by the calls scheduler; the runner maps caller cause / runner close / fallback, the agent labels agent aborts. The new call-request path records sources; legacy nil-brief outcomes stay empty/unchanged. The credit predicate trusts only these server-side sources, never model text. | The existing engine only said `aborted`; the credit rule needs the actor. Additive, no new engine port; the scheduler owns the trusted causes. |
| **4B-1** | Capture final assistant segments only after the existing playback-confirmation mark, and final practice text only from STT final events. No partials, no raw audio, no tool args/model reasoning, no internal prompt. | Transcript is what was actually said/recognised; privacy and truthfulness. |
| **4B-2** | Transcript append is asynchronous and non-blocking to the voice loop: a bounded in-memory queue plus a writer; overflow records a text-free "incomplete" marker. Originals persist before translation. | Translation/DB must never stall turn-taking/barge-in; failures are visible, not silent. |
| **4B-3** | Translation is a separate port with a deterministic test-only fake and a provider-gated real adapter reusing existing OpenAI/DeepSeek configuration only with explicit health-data approval; default off. Same primary language means `not_needed`; otherwise a failure degrades to original text with a machine-translation-unavailable state. | No unapproved processor; safe degradation; no live calls. |
| **4B-4** | Transcript stored owner-scoped with a per-request monotonically increasing segment sequence and translation state; `retention_expires_at` computed from a reviewed config (disabled by default); expired reads hidden; no deletion job in this stage. | Health-data boundary and future Stage 5 retention; no invented retention period. |
| **4B-5** | Transcript SSE is snapshot-first and reconnect-safe: every connect/reconnect sends the complete current transcript/translation snapshot; `Last-Event-ID`/cursor is accepted as advisory only and never skips data. Ordering is request sequence; slow subscribers are dropped and reconnect. | Async translation can update older segments; snapshotting avoids missed/out-of-order updates. Matches the existing SSE model while adding durable data. |
| **4B-6** | Owner + server-verified phone for every transcript/request SSE route; cross-user is 404; no public route, sitemap, analytics or indexed page; transcript text never enters logs/URLs/analytics/localStorage. | Health-data access control and noindex boundaries. |

**Rejected alternatives:** automatic callback dialing (unexpected spend and duplicate risk);
reserving only at dial time (we keep reservation at scheduling to honour the
reservation-before-expiry contract); using the legacy Order scheduler for new requests;
storing the full card in attempts; a live translator default; audio recording; replayable
event-log cursors in this stage; changing the engine's public ports; a free connected
consumer-abort default without an approved term change; and any hidden/system `cancelled`
path without an actor and route.

---

## 3. 4A contracts

### 3.1 Domain additions

New/changed pure-core types in `internal/core/domain` (new file `callrequest.go` for the
new lifecycle; additive fields on existing types):

```go
const (
    RequestConfirmed   = "confirmed"
    RequestNeedsCredits = "needs_credits"
    RequestScheduled   = "scheduled"
    RequestCalling     = "calling"
    RequestCompleted   = "completed"
    RequestCancelled   = "cancelled"
)

type CallRequest struct {
    ID                  CallRequestID
    UserID              UserID          `json:"-"`
    CardID              CallCardID
    MarketID            string
    Locale              string          // reviewed UI locale snapshotted from the card
    Target              CallCardTarget
    CallLanguage        string
    ExcludedPracticeIDs []PracticeID
    Status              string          // the six states above
    Outcome             *Outcome        // nil until completed
    NextAttemptAt       *time.Time      // next due time for scheduling/call/credit retry
    Attempts            int             // dial attempts made
    BlockedReason       string          // safe code, e.g. insufficient_credits
    ConfirmedAt         time.Time
    CompletedAt         *time.Time
    CancelRequestedAt   *time.Time      // owner asked to cancel while calling
    CancelledAt         *time.Time      // pre-dial owner cancellation terminal time
    CancelledBy         string          // "owner" for the only pre-dial cancel path
    CreatedAt, UpdatedAt time.Time
    Candidates          []CallRequestCandidate
    Consents            []LegalAcceptance
    // Internal scheduling state; never in owner JSON:
    LeaseOwner string    `json:"-"`
    LeaseUntil *time.Time `json:"-"`
}

// AbortSource is the trusted actor/source of an engine aborted outcome. It is set by
// the runner/agent (never by the model or client) and is additive/omitempty.
type AbortSource string
const (
    AbortUnknown        AbortSource = ""            // legacy/absent; unclassified => system-failed release (new path); legacy nil-brief unchanged
    AbortConsumer       AbortSource = "consumer"    // owner cancel of an in-flight call
    AbortFarEnd         AbortSource = "far_end"     // provider/other party ended the call
    AbortAgent          AbortSource = "agent"       // agent labelled the conversation aborted
    AbortSystem         AbortSource = "system"      // runner/system default; release
    AbortOperator       AbortSource = "operator"    // operator command; release
    AbortRunnerShutdown AbortSource = "runner_shutdown" // Runner.Close; release
    AbortKillSwitch     AbortSource = "kill_switch" // durable control switch; release
)

// Additive engine outcome field; only set on the call-request path so legacy JSON is
// unchanged when the brief is nil and no typed cause is supplied.
type Outcome struct {
    // existing fields ...
    AbortSource AbortSource `json:"abort_source,omitempty"`
}

// Trusted context causes used with context.WithCancelCause by the calls scheduler.
var (
    ErrAbortConsumer       = errors.New("insteadly: consumer aborted call")
    ErrAbortOperator       = errors.New("insteadly: operator aborted call")
    ErrAbortRunnerShutdown = errors.New("insteadly: runner shutdown")
    ErrAbortKillSwitch     = errors.New("insteadly: kill switch")
)

// AbortSourceFromCause maps a context.Cause/trusted internal cause to the actor; an
// unrecognized cause is AbortSystem (safe default: release, not a free consumer rule).
func AbortSourceFromCause(err error) AbortSource { /* errors.Is for the four sentinels */ }

const (
    CandidateSelected = "selected"
    CandidateActive   = "active"
    CandidateExhausted = "exhausted"
    CandidateBooked   = "booked"
    CandidateCallback = "callback"
    CandidateSkipped  = "skipped"
)

type CallAttemptStatus string
const (
    AttemptPreparing CallAttemptStatus = "preparing"
    AttemptScheduled CallAttemptStatus = "scheduled"
    AttemptDialing   CallAttemptStatus = "dialing"
    AttemptRinging   CallAttemptStatus = "ringing"
    AttemptInCall    CallAttemptStatus = "in_call"
    AttemptFinished  CallAttemptStatus = "finished"
    AttemptCancelled CallAttemptStatus = "cancelled"
)

type CallAttempt struct {
    ID                   CallID
    RequestID            CallRequestID
    UserID               UserID
    CandidateID          string
    PracticeID           PracticeID
    AttemptNumber        int
    Status               CallAttemptStatus // orchestrator + engine state
    Outcome              *Outcome          // engine result
    DialPractice         Practice          // current verified target actually dialed (public)
    ConnectedAt          *time.Time        // first engine in_call; durable evidence
    RunnerError          bool              // runner returned an operational error
    CreditReservationID  *CreditReservationID
    FinalizationState    string            // pending | finalized
    ScheduledFor         time.Time
    StartedAt, FinishedAt *time.Time
    CreatedAt, UpdatedAt time.Time
    // Captured fields are internal health data, never exposed in owner JSON.
    Captured            map[string]string `json:"-"`
}

type Appointment struct {
    // existing fields ...
    CandidateID *string
    DoctorName  string // exact tool-confirmed doctor string; may be empty
}

// AttemptFinalization is the request-store transaction input produced by the calls
// service after the idempotent credit step. A terminal outcome sets RequestStatus
// completed and RequestOutcome; a retryable result sets needs_credits with the next
// due/backoff hint and no appointment; a booked result carries the validated Appointment.
type AttemptFinalization struct {
    AttemptID       CallID
    RequestID       CallRequestID
    UserID          UserID
    CandidateID     string
    CandidateStatus string
    RequestStatus   string
    RequestOutcome  *Outcome
    NextAttemptAt   *time.Time
    BlockedReason   string
    Appointment     *Appointment // only for a validated booked outcome
    PostAttempts    int
    Now             time.Time
}

// CallControl is the durable operator dialing/kill switch; absence = disabled.
type CallControl struct {
    DialingEnabled bool
    CancelActive   bool
    Actor, Reason  string
    UpdatedAt      time.Time
}
```

**Request state machine (only these transitions; any other transition is a store error):**

| From | To | Trigger |
|---|---|---|
| `confirmed` | `scheduled` | next attempt prepared + reservation durably committed + allowed dial time set |
| `confirmed` | `needs_credits` | no eligible credit; no attempt is runnable and no call is made |
| `confirmed` | `completed` | hard gate/candidate/language/consent failure (safe outcome set) |
| `confirmed` | `cancelled` | owner cancel endpoint before any dialed attempt (any preparing/scheduled attempt cancelled); no call; no reservation retained |
| `needs_credits` | `scheduled` | an eligible credit is reserved for a new attempt |
| `needs_credits` | `completed` | hard terminal condition (no candidate/market/language/consent/spend limit) |
| `needs_credits` | `cancelled` | owner cancel endpoint; no call; no reservation |
| `scheduled` | `calling` | the durable scheduled attempt is due and the runner starts |
| `scheduled` | `needs_credits` | the scheduled attempt is cancelled before dial (e.g. candidate/gate invalidation) and its reservation released; a new attempt needs a reservation |
| `scheduled` | `completed` | terminal invalidation/no remaining candidate |
| `scheduled` | `cancelled` | owner cancel endpoint before the runner starts; scheduled attempt cancelled and reservation released; no call |
| `calling` | `needs_credits` | attempt ended retryably with no active attempt; a new attempt needs a reservation |
| `calling` | `completed` | terminal booked/callback/failed/aborted result, including a consumer cancel whose attempt ends aborted with source consumer |
| `completed`, `cancelled` | — | terminal |

`CallAttempt` transitions are `preparing → scheduled → dialing → ringing → in_call →
finished`, with `preparing|scheduled → cancelled` before a dial and the engine's existing
no-answer/busy/error paths going directly to `finished`; no attempt is ever requeued, a
retry is a new attempt. `CallRequest.Outcome` is set only on the `completed` transition.
`needs_credits` and `scheduled` may be visible to the owner but never make a dial by
themselves: only a `scheduled` attempt with a committed reservation and all gates is handed
to the runner.

**Cancellation actor/path rule:** `cancelled` is set only by the owner cancel endpoint
before the runner starts (and only through the request store's pre-dial cancel
transaction). There is no hidden "system cancellation" that sets `cancelled`. An in-flight
owner cancel sets `cancel_requested_at`, aborts the attempt with source `consumer`, and
ends the request `completed` with an `aborted` outcome; system/operator/runner-shutdown/
kill-switch aborts likewise end `completed/aborted` with their trusted source and never
`cancelled`. A pre-dial cancel sets `cancelled_at` and `cancelled_by="owner"`. A
`completed` request cannot be cancelled (409). This gives every terminal path an actor
and a route.

`CallRequest.Locale` is set from the card at confirmation (backfilled for existing
requests). It is the translation target snapshot for 4B; changing the account UI locale
later does not silently re-translate a past call.

`CallAttempt.DialPractice` is the current verified directory record used for the dial
(public data: name, phone, hours, timezone, languages, provenance/verification). It is
frozen on the attempt so the actually-called target is auditable even if the directory
record later changes. The candidate snapshot remains the user-reviewed target/link.

`BookedSlot` gains `EndsAt time.Time` and `ConfirmationCode string` (omitempty). The
existing `ValidateOutcome` requirement that booked requires a `DateTime` stays; the
call-request agent path additionally canonicalizes `EndsAt`/`ConfirmationCode` from the
tool-confirmed slot. Legacy nil-brief outcomes keep their existing shape.

`CallBrief` is the engine-facing optional context on `Order`:

```go
type CallBrief struct {
    CallLanguage, LanguagePack string
    STTLanguage, TTSVoice      string
    PracticeTimezone, MarketTimezone string
    PreferredDays              []string      // mon..sun; empty = any
    PreferredTimeWindows       []TimeWindow  // market-local same-day, end exclusive
    Exclusions, Notes          string
    Requester                  Requester
}
```

The brief is populated from the confirmed card/request/candidate/profile by the attempt
adapter and is `json:"-"` on the legacy Order. It is not persisted as a second card copy.

### 3.2 Ports and services

New ports in `internal/core/ports/calls.go` (semantics are contractual; method names may
follow local idiom):

```go
// Engine-facing migration seam: implemented by the attempt store over call_attempts,
// NOT by the legacy order store. Get/Update project one attempt as a domain.Order.
type CallAttemptStore interface {
    OrderStore // this file's package; Get/Update project the attempt, Create/List return ErrUnsupported
}

type CallRequestSchedulerStore interface {
    // ListDue returns confirmed/needs_credits requests needing preparation and scheduled
    // requests whose next_attempt_at is due, with lease free, bounded.
    ListDueRequests(ctx context.Context, now time.Time, limit int) ([]domain.CallRequest, error)
    ClaimRequest(ctx context.Context, id domain.CallRequestID, owner string, until time.Time) (domain.CallRequest, error)
    ReleaseRequestLease(ctx context.Context, id domain.CallRequestID, owner string) error

    // CreateAttempt persists an attempt in preparing state; GetAttempt/UpdateAttempt
    // are used by the scheduler and engine adapter.
    CreateAttempt(ctx context.Context, a domain.CallAttempt) (domain.CallAttempt, error)
    GetAttempt(ctx context.Context, id domain.CallID) (domain.CallAttempt, error)
    UpdateAttempt(ctx context.Context, id domain.CallID, fn func(*domain.CallAttempt) error) (domain.CallAttempt, error)
    ListCandidates(ctx context.Context, requestID domain.CallRequestID) ([]domain.CallRequestCandidate, error)
    SaveCandidates(ctx context.Context, requestID domain.CallRequestID, practices []domain.Practice) ([]domain.CallRequestCandidate, error)

    // FinalizeAttempt atomically applies the idempotent request/candidate/appointment
    // terminal or retry result and marks the attempt finalized. It never writes credit
    // ledger rows; the caller performs the idempotent credit step around it.
    FinalizeAttempt(ctx context.Context, in domain.AttemptFinalization) (domain.CallRequest, error)

    // CancelRequestPreDial atomically transitions an owner request in confirmed/
    // needs_credits/scheduled to cancelled, cancels any preparing/scheduled attempt that
    // has not reached dialing, and returns the reservation (if any) that the caller must release.
    // It enforces owner scope, sets cancelled_at and cancelled_by, and is idempotent for
    // an already-cancelled request. calling/completed are not handled here.
    CancelRequestPreDial(ctx context.Context, userID domain.UserID, id domain.CallRequestID,
        actor string, now time.Time) (domain.CallRequest, *domain.CreditReservationID, error)
    // MarkCancelRequested durably marks a calling owner request with cancel_requested_at
    // (idempotent); the scheduler/recovery cancels its active attempt with consumer cause.
    MarkCancelRequested(ctx context.Context, userID domain.UserID, id domain.CallRequestID,
        now time.Time) (domain.CallRequest, error)

    // Control is the durable dialing/kill switch. Absence means dialing disabled.
    ReadCallControl(ctx context.Context) (domain.CallControl, error)
    ListActiveAttempts(ctx context.Context) ([]domain.CallAttempt, error)
}
```

```go
type CandidateResolver interface {
    // ResolveCallCandidates returns visible, verified practices for an any-suitable
    // request under the directory visibility rule and market/call-language gates.
    ResolveCallCandidates(ctx context.Context, target domain.CallCardTarget, marketID, callLanguage string,
        excluded []domain.PracticeID, limit int) ([]domain.Practice, error)
    // ResolveCallPractice re-resolves one visible verified practice for a specific
    // request; ErrNotFound/ErrPracticeUnavailable means do not dial.
    ResolveCallPractice(ctx context.Context, marketID string, id domain.PracticeID,
        callLanguage string) (domain.Practice, error)
}
```

Supporting ports: `CandidateResolver` (implemented by `internal/core/directory`, using the
existing visibility rule and market/language gates) and the store's control methods.
`ports.AuthStore.GetUser` supplies the server-verified account phone; the existing
`ports.CallConsentSource` supplies the current reviewed call-consent manifest; the
existing `ports.CatalogueSource` supplies market gates. The calls service takes these as
interfaces and a `Clock`.

`calls.Service` owns the owner-cancel operation and an optional in-process map of active
attempt cancel-cause functions (registered by the scheduler for one-runner deployments).
For a pre-dial request it performs `CancelRequestPreDial` and releases any returned
reservation; for a `calling` request it performs `MarkCancelRequested` and, when the
attempt is active in this process, calls the registered cancel function with
`domain.ErrAbortConsumer`. The scheduler also rechecks `cancel_requested_at`/status under
its claim before producing or running a dialed attempt, and its tick/recovery reads the
durable flag if the process was restarted. The scheduler creates each runner context with
`context.WithCancelCause`; the kill switch, operator/system shutdown and consumer cancel
use distinct trusted causes. The engine maps those causes to `Outcome.AbortSource` (new
call-request path only) as described in §3.4. No caller can set an abort source through
the API.

New/changed credit integration (no ledger duplication):

- Extend `credits.ReserveInput` with `CallID *domain.CallID`. The reservation and its
  reserve ledger entry carry that call ID.
- The existing `credits.Service` remains the sole writer of the ledger. Add an additive
  read `RequestCreditUsage(ctx, userID, requestID) (reserved, consumed int, error)` used by
  the calls service for max-spend/candidate decisions; it derives from the existing ledger
  and reservations.
- `Reserve` accepts a request in `confirmed` or `needs_credits` (not scheduled/calling/
  terminal), requires no other outstanding reservation for that request, requires the
  call ID (new path), chooses the earliest-expiring eligible market lot, and rejects when
  the request's consumed credits already reach `Target.MaxCreditSpend`. It is idempotent
  by key. The existing 3B semantics (expiry, earliest-expiring-first, reservation-before-
  expiry, release-after-expiry, one reservation = one credit) are unchanged.
- `Consume`/`Release` remain idempotent and use the reservation's call/request links. The
  calls service uses the reservation returned by `Reserve` and never writes ledger rows.
- The one-outstanding-reservation and unique-call-ID constraints are also database
  constraints (§5). Operator-created reservations that the scheduler did not create are
  treated as a conflict and stop scheduling for that request; support releases them.
- No user HTTP reserve/consume/release route is added.

`internal/core/calls` owns:

- request scheduling and candidate resolution;
- window/quiet-hour arithmetic and contact-limit checks;
- attempt preparation, lease renewal and recovery;
- reserve/consume/release calls with exact idempotency keys;
- the outcome/credit predicate and retry/candidate policy;
- tool-confirmed `booked` validation and idempotent Appointment creation;
- request/attempt status event publication;
- the durable dialing/kill-switch check.

### 3.3 Scheduling, gates and candidate selection

**Eligible requests only:** drafts are never scheduled. The scheduler scans only
non-terminal confirmed-derived requests:
`confirmed` (not yet scheduled), `needs_credits` (awaiting an eligible credit) and
`scheduled` (a durable scheduled attempt exists with `next_attempt_at` due). Completed,
cancelled, active `calling`, unconfirmed cards and any legacy Order are excluded.

**Pre-dial gate (checked at scheduling and again immediately before invoking the engine):**

1. request owned by the user and non-terminal; server-verified phone from the account
   store is still true (not a client flag); the verified account phone is used as the
   call-context contact number;
2. current reviewed call-consent manifest is available and the stored consent/authorization
   snapshot covers the current document versions; authorization attestation row exists;
   a changed/missing manifest blocks with a safe terminal/blocked code (no call);
3. the request market is enabled with all market gates true; the market's call language
   list and the candidate practice's languages include the request call language;
4. a configured certified call-language profile exists for that call language, with a
   known embedded language pack, and the provider/telephony configuration is present
   (no provider approval is claimed; calls remain config/control gated);
5. the candidate practice is currently visible under the 3A directory rule, verified and
   in the same market, and supports the language; a specific candidate is not silently
   substituted; an any-suitable candidate is resolved under the same rule;
6. contact limits, per-user/per-practice active-call limits and the global concurrency
   limit pass;
7. the durable call-control switch permits dialing. If the switch is absent/unreadable,
   fail closed.
8. the request is not `cancelled` and has no `cancel_requested_at`; the claim rechecks the
   request status/cancel flag under its lock immediately before creating a dialed attempt
   or invoking the runner. A pre-dial owner cancel wins the race and no call is made.
Failure of the hard gates (phone/consent/market/language/practice) never dials; it is
recorded as a safe blocked/terminal reason. A transient credit/limit/switch condition does
not dial and is retried later.

**Candidate resolution:**

- specific practice: use the already-confirmed single candidate, revalidate the current
  visible practice; refresh the attempt's `DialPractice` to the current verified record.
- any suitable: resolve once at scheduling via `CandidateResolver` using the request's
  market, optional specialty, call language and excluded practice IDs. It returns only
  visible/verified practices, ordered deterministically by the directory's existing
  lexical order; the scheduler stores at most `calls.max_candidates` snapshots as
  candidates with positions. It never presents or checks real-time availability and
  never claims "open now". If resolution returns none → terminal failed with
  `no_candidate`.
- Sequential policy: process candidates in position order; one active attempt per request;
  stop immediately on booked or callback; after a connected non-booked failure, advance to
  the next candidate only when credit budget and attempt/candidate caps allow. Pre-connect
  failures retry the same candidate within its attempt cap before advancing.

**Allowed dial window:** A call may start only when both:

- the current instant is inside the practice's stated weekly `OpeningHours` (practice
  timezone; multiple ranges/day; end exclusive) — the hours are directory data, never a
  real-time availability claim; and
- the current instant is inside the card's `PreferredDays`/`PreferredTimeWindows` for the
  market timezone (empty days/windows means no restriction). Quiet hours are the
  complement: no call starts outside the intersection. Timezone conversions use the IANA
  zones on the candidate/card; scheduling uses UTC instants and handles DST.

`NextAllowed` finds the earliest valid start after a given instant, bounded by
`calls.window_horizon_days` (default 28). If no intersection exists within the horizon,
the request fails closed with `no_call_window`. The appointment itself is not required to
fall in the practice's opening hours by this scheduler (the practice's receptionist
confirms it); the user's preferred windows are used as appointment preferences by the
engine and as the call-contact windows. This is the MVP interpretation of the single
preference set (decision 4A-7).

**Contact/cap limits (all server-side, config-driven, fail closed):**

- per request: `Target.MaxCreditSpend` consumed credits (hard), max candidates, max
  attempts per candidate for pre-connect retries, max attempts per request;
- per user: active calls ≤ configured value (default 1), rolling-24h attempts ≤ configured
  value;
- per user+practice: active calls ≤ configured value (default 1), rolling-24h attempts ≤
  configured value (default 3);
- per practice: active calls ≤ configured value (default 1), rolling-24h attempts across
  users ≤ configured value (default 5);
- global: scheduler max concurrent attempts; per-request one active attempt; the durable
  kill switch; existing hard engine call-duration/agent turn caps.
When a rolling-limit conflict is the only blocker, the request remains scheduled/
needs_credits and is retried when the limit clears (bounded by the configured horizon);
it does not dial during the limit. The scheduler records only safe reason codes.

**Backoff:** pre-connect/retryable failed attempts use the existing classes and linear
attempt multiplier — busy 15m, no-answer 30m, error 5m — advanced to the next allowed
window; these are configurable like the legacy scheduler. A connected non-booked failure
does not retry the same candidate; it advances (any) or terminates (specific/budget
exhausted). A connected system failure may retry the same candidate within the attempt
caps (no charge, §3.4) after backoff. Retry decisions use persisted attempt numbers, never
guessed state.

**One active attempt and leases:**

- A request is claimed with a lease (owner + expiry) before scheduling/preparing. The lease
  is renewed while preparing/running and released on any return. Lease expiry is the
  crash-safety net. Claim rechecks status/due-ness under a row lock; `SKIP LOCKED` on
  Postgres; local storage uses its store lock.
- A unique partial index allows at most one active attempt per request
  (`preparing|scheduled|dialing|ringing|in_call`). Attempt numbers are unique per request.
- The existing runner's scheduled→dialing claim remains the final duplicate-dial fence.
  The scheduler calls the runner only for a scheduled attempt that has a reserved credit
  and is due; a second worker cannot create/claim another.
- Only attempts that reach `dialing` count toward the request/candidate dial-attempt caps
  and `CallRequest.Attempts`; a `preparing`/`scheduled` attempt cancelled before dial is
  audit-only, releases its reservation and does not count as a call attempt.
- Attempt scheduling creates the attempt and reservation together in the sequence below;
  no runner call is made from a `preparing` attempt.

**Owner cancellation (the only pre-dial `cancelled` actor/path):**

- The operation is owner+verified-phone only (`POST /api/v1/call-requests/{id}/cancel`;
  §3.6). It never accepts a user ID, attempt/call ID, credit reservation or abort source
  from the client.
- `confirmed`/`needs_credits`/`scheduled`: under the request store transaction, set the
  request `cancelled` with `cancelled_at`/`cancelled_by="owner"`; cancel any
  preparing/scheduled attempt before dial; return the reservation (if any) for release.
  The scheduler rechecks status/cancel under its lock and cannot start the runner
  afterwards. No call, no charge. If the cancel transaction commits but the credit release
  fails, the request stays cancelled and the scheduler/recovery (or a retry) releases that
  outstanding reservation idempotently; the no-charge contract is not weakened.
  Already-cancelled is idempotent; `completed` is `409 already_completed`.
- `calling`: set durable `cancel_requested_at` (idempotent), then signal the active
  attempt's cancel-cause function with `domain.ErrAbortConsumer` if it is local. The
  scheduler also reads the durable flag each tick and on recovery. The attempt ends
  `aborted` with `Outcome.AbortSource=consumer`; the request ends `completed` with that
  outcome; no appointment and no retry. The credit is consumed if the attempt had
  connected evidence, otherwise released (the call was not connected). A repeated cancel
  request is idempotent while the request is still `calling`.
- `cancelled` is never set by system/operator/runner/kill-switch in-flight paths. Those
  paths end `completed/aborted` with their trusted `AbortSource` and release per §3.4.
  There is no hidden cancellation path in this stage.
- A cancel request that loses the race with the scheduler is resolved by state: if the
  request is still pre-dial, the transaction wins and no call starts; if the runner has
  already started, the in-flight consumer-abort rule applies (and the call, if connected,
  consumes). No double release/consume and no second attempt. If the attempt finishes
  with a terminal outcome (e.g. booked) before the abort is applied, that outcome wins:
  the cancel flag is ignored/cleared, the completed request cannot be cancelled, and the
  cancel endpoint does not cancel an appointment. (Clinic appointment cancellation is
  out of scope.)

**Kill switch:** the durable `call_control` row has `dialing_enabled` and `cancel_active`
(operator CLI, no HTTP admin). Absent/unreadable = dialing disabled. With dialing disabled
the scheduler creates no new attempts/reservations and dials nothing; scheduled attempts
are paused and their reservations held. With `cancel_active` true the scheduler cancels
in-flight attempt contexts with `domain.ErrAbortKillSwitch` and finalizes them as
`completed/aborted` with source `kill_switch`, releasing the credit; it also stops
dialing. Turning the switch off is the emergency stop for new calls; process shutdown uses
the existing `App.Close`/`Runner.Close` path with source `runner_shutdown` (also released).
No provider credential or real number is enabled by this stage.

**Crash/recovery:**

- An attempt that is finished but not finalized is finalized idempotently (appointment/
  outcome/credit), regardless of lease expiry.
- A `preparing`/`scheduled` attempt that never dialed can be cancelled/released and the
  request rescheduled; no call occurred. If the request is `cancelled` by the owner, the
  recovery finalizes the pre-dial cancellation and releases its reservation (no charge).
- An unfinished attempt in `dialing`/`ringing`/`in_call` after lease expiry:
  - if the request has a durable owner cancel request (`cancel_requested_at`), finalize it
    as `completed/aborted` with source `consumer`: consume if `connected_at` exists,
    otherwise release; never auto-retry. This preserves the connected-consumer rule even
    though the process that would have returned the engine outcome died;
  - otherwise mark it failed/system, release its reservation (system failure) and complete
    the request failed with safe `attempt_abandoned`. **It is never auto-retried**, because
    the call may have connected and a second dial could duplicate it.
  The user creates a new request if needed. This is a deliberate safety trade-off.
- Recovery never creates a second appointment or ledger entry; the unique constraints and
  idempotency keys are the final fences.

### 3.4 Credit lifecycle (exact)

The Stage 3B service/store remains the only ledger writer. The calls service orchestrates
it; it does not copy ledger logic.

**Reserve (at scheduling):**

1. transition/prepare the next attempt with idempotency key `call-reserve:<attemptID>` and
   the attempt's CallID, request ID, owner and request market;
2. the credits service, under its per-user lock/transaction, rechecks the request status
   (`confirmed` or `needs_credits`), ownership, one-outstanding-reservation rule and
   consumed < `Target.MaxCreditSpend`, then chooses the earliest-expiring eligible active
   lot in that market. Expired/refunded/chargeback-lost lots are ineligible; `now ==
   ExpiresAt` is expired; no partial split across lots;
3. the attempt is not made runnable until the reservation is durably committed. The
   reservation's call ID is the attempt's stable CallID. A failed reserve/cancelled
   preparing attempt has no call;
4. if no eligible credit: no attempt is runnable; the request enters `needs_credits`
   (`blocked_reason=insufficient_credits`) with a bounded retry. It never dials.

**Hold:** A reservation made for a scheduled attempt is held across the wait for the
allowed window, backoff/contact-limit waits and the call. If the lot expires while the
reservation exists, the reservation remains consumable for **that attempt** (the Stage 3B
reservation-before-expiry exception). If the attempt is cancelled before dial or is
released, an expired/refunded lot does not restore availability: the existing Stage 3B
release+expire entries apply.

**Consume / release decision:** applied exactly once at attempt finalization after the
engine has persisted the outcome and the attempt has durable connection evidence
(`connected_at` from the engine's first `in_call`; `runner_error` from the returned
operational error). Let `connected = ConnectedAt != nil`. The default follows the
documented rule — one credit per connected call; the four documented free classes are
no-answer, busy, pre-connect-failed and system-failed attempts:

| Attempt result | Credit |
|---|---|
| not connected (busy, no-answer, rejected pre-connect, dial/provider failure, no usable session) | **release** |
| connected, outcome `aborted` with trusted source `system`, `operator`, `runner_shutdown` or `kill_switch`, **or with unknown/empty source** | **release** (system-failed/unattributed default; do not charge without attribution) |
| connected, outcome `aborted` with trusted connected source `consumer`, `far_end`, `agent`, or an engine/provider-classified connected abort | **consume** (a connected call; consumer/agent/far-end aborts are not a free default) |
| connected, runner returned an operational error / engine provider failure, or outcome `failed` with fail reason `error` / timeout / attempt-fault classification | **release** (system-failed attempt; retry may occur within caps) |
| connected, outcome `booked` or `callback_needed` | **consume** |
| connected, outcome `failed` with a non-system conversational reason (e.g. rejected, ivr_dead_end, other) | **consume** |
| outcome `booked` but appointment validation fails (invalid end/practice/time/confirmation shape) | **release**, no appointment, terminal failed `appointment_invalid`, no auto-retry |
| pre-dial owner cancellation (`cancelled`; no dial, no outcome) | **release**, no charge |
| unfinished attempt recovered after lease expiry, with a durable owner cancel request | **consume if connected**, otherwise release; request `completed/aborted` source `consumer`; no auto-retry |
| unfinished attempt recovered after lease expiry, no owner cancel request | **release** as system failure; request terminal, no auto-retry |

A free consumer/user-abort rule is **not** the default and is not implementable by changing
this predicate alone: it is an owner/legal consumer-term decision that would also require
updating `docs/credits.md`, the consumer terms and any public "what a credit covers" copy.
No such change is in this stage. No-answer/busy/pre-connect/system-failed remain the four
documented free classes. The public copy must state the same attribution default: a
connected abort consumes only for a trusted connected source; an unknown/unattributed
connected abort is a system-failed release, while consumer/far-end/agent connected aborts
consume.

**Abort source exposure (additive engine change):**

- `domain.AbortSource` values and `Outcome.AbortSource` (omitempty) are in §3.1. The
  agent's existing outcome schema does **not** include this field; the model cannot set it.
- The calls scheduler creates each engine attempt context with `context.WithCancelCause`
  and keeps its cancel-cause function (in the active-attempt registry). Owner cancellation
  calls it with `domain.ErrAbortConsumer`; the kill switch with
  `domain.ErrAbortKillSwitch`; operator/system shutdown with `domain.ErrAbortOperator`;
  the runner's own `Close` uses its internal `runCtx` cancellation. The helpers
  `domain.AbortSourceFromCause` / `context.Cause` map these to the source.
- The runner's `contextAbort` (a new call-request-path behavior; legacy nil-brief runs
  keep existing outcomes): caller-context cancellation reads `context.Cause(callerCtx)` →
  `AbortSource` (unknown → `system`, the safe release default); runner `runCtx`
  cancellation → `runner_shutdown`; the provider `EndAborted` fallback → `far_end`. The
  agent sets `agent` when its dialogue returns an explicit `aborted` outcome. The overall
  call deadline remains `failed/other` with the runner's operational error and is released
  as a system failure; provider errors remain `failed/error`. The runner/attempt store
  persists the source with the outcome; the predicate above reads it.
- The new engine composition records sources only when the call brief is present. Legacy
  nil-brief outcomes remain empty/unchanged, and no new engine port or provider dependency
  is added. The old engine's public `Outcome` JSON gains only an omitempty field.

Consume/release use the reservation idempotently (a repeated finalize cannot append a
second consume/release). Keys are deterministic per attempt
(`call-consume:<attemptID>`, `call-release:<attemptID>`); the ledger references request,
call and reservation. A connected call whose credit was reserved before lot expiry may
consume after expiry. A release after expiry appends the existing release+expire pair and
never makes the credit available again. Max-spend is counted from consumed credits, not
reservations, so a released free failure does not consume budget; a consumed connected
failure does.

**Finalization sequence (no distributed transaction is invented):**

1. the engine's attempt row has the terminal outcome and connection/fault evidence; the
   calls service validates the outcome and, for booked, the appointment shape/practice/
   time/confirmation (invalid booked is handled before any consume, per §3.4);
2. the calls service performs the idempotent credit consume/release;
3. it calls `FinalizeAttempt` to atomically update the request/candidate/attempt and, only
   for a validated booked outcome, insert the unique Appointment — all in the request
   store transaction. A terminal result sets `completed` + outcome. A retryable result
   sets the request to `needs_credits` with a no-active-attempt state and the backoff/
   next-due hint; the scheduler then prepares and reserves the next attempt (transition
   to `scheduled` after a successful reserve) in its next pass, never while the previous
   attempt is active;
4. if the process dies between steps, recovery repeats the idempotent steps. There is at
   most one reservation, one consume/release and one appointment per request/attempt. No
   second ledger logic exists in `calls`.

### 3.5 Outcomes, outcomes mapping and appointments

The engine's `domain.Outcome` remains the structured outcome. The calls service maps it,
never the raw model `Detail`, onto the product state:

- **booked** → validate and create the Appointment; request `completed` with outcome
  booked; candidate `booked`; attempt finished; no further candidate. Appointment fields:
  `UserID` from request; `RequestID`; `CandidateID` (new); `PracticeID` from the dialed
  candidate; `DoctorID` nil (no inferred directory link); `DoctorName` exactly the
  tool-confirmed doctor string if any; `StartsAt`/`EndsAt` exactly the tool-confirmed
  start/end (UTC); `Timezone` from the practice; `ConfirmationReference` exactly the
  tool-confirmed confirmation code (empty if the practice supplied none — never generated);
  `SourceCallID` = attempt CallID; `Status` confirmed. The orchestrator requires:
  the attempt has durable connected evidence; outcome kind booked; nonzero start and end;
  end after start; the start is after the attempt started (the agent enforces "future at
  proposal/time of booking"; finalization never turns a valid booking made minutes earlier
  into a past-time rejection); `BookedSlot.Practice`, if non-empty, matches the dialed
  practice snapshot name case-insensitively (the tool may leave it blank); the outcome's
  confirmation was produced by the engine's existing booking-tool invariant. A
  mismatch/invalid shape is `appointment_invalid`: no appointment, release, terminal
  failed, no retry.
- **callback_needed** → request `completed` with outcome callback_needed; exact
  `CallbackAt` preserved; candidate `callback`; no Appointment; no further dial/credit.
- **failed** based on the engine's `FailReason` and the credit predicate:
  - pre-connect retryable reasons (busy/no_answer/rejected/error etc. while not
    connected) → release; retry same candidate within its attempt cap and backoff, then
    advance/terminal as applicable;
  - connected system/error results → release; retry same candidate within attempt caps;
  - connected non-system failures → consume; for any-suitable with remaining budget and
    candidates, advance to the next candidate; for a specific practice (max spend 1) or
    exhausted budget/candidates, complete failed;
  - exhausted attempts/candidates → complete failed with a safe synthesized reason
    (`attempts_exhausted`, `candidates_exhausted`, `no_candidate`, `spend_limit`,
    `no_call_window`, `consent_required`, `phone_verification_required`,
    `call_language_unsupported`, `market_unavailable`, `attempt_abandoned`, etc.).
- **aborted** → request `completed` with outcome aborted and the engine's trusted
  `AbortSource` preserved; terminal; no appointment/retry. Credit follows §3.4: a connected
  trusted consumer/far-end/agent (or provider-classified) abort consumes; a connected
  source of unknown/empty or system/operator/runner-shutdown/kill-switch releases; a
  pre-connect abort releases; a pre-dial owner cancel is `cancelled` with no outcome/call,
  not this path. A consumer cancel while `calling` produces this outcome with source
  consumer and consumes only if connected.

A failure is never represented as a booking. The owner API exposes only a safe outcome
summary (`kind`, `fail_reason`, `callback_at`, a safe `abort_source` label for aborted
outcomes, appointment link); it never exposes model `Detail`, captured health fields,
runner/provider errors, reasoning or tool arguments. The abort source label is a trusted
server value (consumer/system/operator/practice/agent/unknown), never provider text.
`callback_needed` is terminal (decision 4A-10); a callback follow-up is a future confirmed
request, not an automatic charge.

### 3.6 HTTP contracts (4A)

All routes remain same-origin JSON/SSE, owner-scoped, `Cache-Control: no-store`, strict
JSON for mutations. They use the existing account-session + server-verified-phone
middleware: `off` → `501`, legacy `cookie` → `404`, Firebase with no session → `401`,
unverified phone → `403`, missing service → `503`; cross-user/unknown → `404`. No client
user ID is accepted. Existing Stage 3A/3B route behavior is preserved.

| Method / path | Auth | Contract |
|---|---|---|
| `GET /api/v1/call-requests` | account + verified phone | Existing owner list, newest first; additive fields: `locale`, `status` (six values), outcome summary (including safe `abort_source`), `next_attempt_at`, `attempt_count`, `blocked_reason`, `cancel_requested_at`, `cancelled_at`, `cancelled_by`, `completed_at`, candidate status/position, call summaries, appointment summary. No transcript text. |
| `GET /api/v1/call-requests/{id}` | account + verified phone | Existing owner request projection plus the additive fields, `calls[]` (attempt ID, candidate/practice, number, status, safe outcome including `abort_source`, connected, started/finished, dial practice public snapshot), cancel fields and `appointment` (if any). Internal lease/finalization/credit-reservation/captured/runner fields are never returned. |
| `POST /api/v1/call-requests/{id}/cancel` | account + verified phone | Body `{}` (strict, no client fields). Pre-dial `confirmed`/`needs_credits`/`scheduled` → `200` request now `cancelled` with `cancelled_at`/`cancelled_by=owner`, any scheduled attempt cancelled and its reservation released (no call, no charge). `calling` → durable `cancel_requested_at` + best-effort cancellation of the active attempt with source consumer → `202` request projection; the attempt/request finish asynchronously (`completed` + `aborted`, source consumer); repeated cancel while calling is idempotent `202`. Already `cancelled` → idempotent `200`; `completed` → `409 already_completed`; cross-user/unknown → `404`. Never creates a call/credit/appointment. |
| `GET /api/v1/call-requests/{id}/events` | account + verified phone | SSE status. First `event: request` with the full owner request projection; subsequent `event: request` on changes; `retry: 3000`; `: ping` every 15s. No replay: every reconnect re-snapshots. Slow subscriber ends with `event: error` `{"code":"overrun"}`. Never carries transcript text. |
| `GET /api/v1/appointments` | account + verified phone | `200` owner appointments newest first: id, request/candidate/practice IDs, practice name snapshot fields as available, doctor name, start/end, timezone, confirmation reference, source call, status, timestamps. Cross-user data excluded; no raw model text. |
| `GET /api/v1/appointments/{id}` | account + verified phone | One owner appointment; unknown/cross-user → `404`. No appointment HTTP create/update/cancel route. |

New endpoints do not create Calls, Orders, credits or appointments from user input; only
the scheduler/call outcome creates appointments. The only new user mutation is the
request-cancel endpoint, which never creates a call/credit/appointment and follows the
credits/ownership rules above. The legacy order routes and payment webhook contracts are
unchanged. The request detail SSE is additive; the existing 3A read/list shapes stay valid.

### 3.7 Configuration (4A)

New `calls` config section (existing strict env registry; values are never secrets except
where already secret). Exact names:

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_CALLS_ENABLED` | `false` | Master feature switch. Production composition defaults false; it cannot by itself satisfy phone/legal/market gates. |
| `INSTEADLY_CALLS_TICK` | `5s` | Scheduler scan tick. |
| `INSTEADLY_CALLS_MAX_CONCURRENT` | `4` | Global active-attempt concurrency for the call-request scheduler. |
| `INSTEADLY_CALLS_MAX_CANDIDATES` | `5` | Max any-suitable candidates snapshotted; bounded. |
| `INSTEADLY_CALLS_MAX_ATTEMPTS_PER_CANDIDATE` | `3` | Pre-connect retry cap per candidate. |
| `INSTEADLY_CALLS_MAX_ATTEMPTS_PER_REQUEST` | `6` | Overall dial-attempt cap per request. |
| `INSTEADLY_CALLS_LEASE` | `10m` | Request scheduler lease; renewal keeps a live call leased. |
| `INSTEADLY_CALLS_BUSY_BACKOFF` | `15m` | Busy class base backoff. |
| `INSTEADLY_CALLS_NO_ANSWER_BACKOFF` | `30m` | No-answer class base backoff. |
| `INSTEADLY_CALLS_ERROR_BACKOFF` | `5m` | Error class base backoff. |
| `INSTEADLY_CALLS_MAX_ACTIVE_PER_USER` | `1` | Per-user active call cap. |
| `INSTEADLY_CALLS_MAX_ACTIVE_PER_PRACTICE` | `1` | Per-practice active call cap. |
| `INSTEADLY_CALLS_MAX_ATTEMPTS_PER_USER_24H` | `10` | Rolling-24h per-user attempt cap. |
| `INSTEADLY_CALLS_MAX_ATTEMPTS_PER_USER_PRACTICE_24H` | `3` | Rolling-24h per-user+practice attempt cap. |
| `INSTEADLY_CALLS_MAX_ATTEMPTS_PER_PRACTICE_24H` | `5` | Rolling-24h per-practice attempt cap across users. |
| `INSTEADLY_CALLS_WINDOW_HORIZON_DAYS` | `28` | Max search horizon for an allowed call window. |
| `INSTEADLY_CALLS_CREDIT_RETRY` | `5m` | Retry interval for `needs_credits` requests; no call is made while no credit exists. |
| `INSTEADLY_CALL_LANGUAGE_PROFILES` | JSON array with the existing `de` profile (`prompt_pack=de`, `stt_language=de-AT`, empty TTS voice = provider default) | Validated list of certified call-language profiles. Unknown pack/invalid value fails startup or blocks the call language; no new language packs in this stage. |

`CallControl` is not env: the durable row (`dialing_enabled`, `cancel_active`, actor,
reason, updated_at) is written only by the operator CLI (`cmd/insteadly-calls`) and
test/composition setup. Absence means dialing disabled. The CLI is not an HTTP admin
surface and requires explicit actor/reason (the same convention as the credits CLI).

Existing config (`INSTEADLY_CALL_CARD_MAX_CREDIT_SPEND`, scheduler config, telephony/
speech/dialogue/auth/storage config) is reused. No new provider is configured by this
stage. Production calls remain off; even enabling the flag cannot pass missing legal/
directory/market gates.

### 3.8 SPA/UI (4A)

Use the existing first-party router/i18n/analytics conventions. Routes remain under
`/app/requests` and `/app/requests/:id` (noindex). Show:

- request status including `needs_credits` with a clear action link to `/app/credits`,
  `scheduled` with next call time, `calling`, `completed` with outcome, `cancelled`;
  show `cancel_requested_at`/“Cancelling…” while a calling request is being aborted;
- explicit Cancel action on the request detail for `confirmed`/`needs_credits`/`scheduled`/
  `calling` (owner+verified phone), behind a confirmation dialog that states: pre-dial
  cancellation is free and no call is made; cancelling a connected call consumes the call
  credit because it was a connected call; a completed request cannot be cancelled. On
  `calling` the UI shows the asynchronous aborted/consumer result via the status SSE; on
  `completed` it refreshes and shows the completed state rather than pretending to cancel;
- booked outcome: appointment card (practice, doctor name if confirmed, start/end in
  practice/market locale, timezone, confirmation reference or “no reference supplied”,
  source call/request links), upcoming/appointment status;
- callback: exact callback time and explanation that no automatic callback is placed;
- failed: safe reason label, not raw model/provider text; aborted cleanly, with a safe
  consumer/system/operator/practice/agent label where applicable;
- call history attempts with statuses/outcomes and timeline; candidates with clean
  statuses; explicit “availability is confirmed by calling” wording and synthetic-data
  labelling in test fixtures;
- loading/empty/error/reconnect states. The request status SSE re-snapshots on reconnect.
  No transcript panel in 4A (4B adds it).

No new public pages; no analytics events containing health data, free text, phone numbers
or transcript text. Payment/credit links use existing routes. Accessibility/keyboard/
mobile and synthetic RTL tests cover the new states. No appointment-creation button.

---

## 4. 4B contracts

### 4.1 Domain and persistence

New `TranscriptSegment` (owner health data; no audio) in `internal/core/domain`:

```go
type TranscriptSpeaker string // assistant | practice
const (
    SpeakerAssistant TranscriptSpeaker = "assistant"
    SpeakerPractice  TranscriptSpeaker = "practice"
)

type TranslationState string
// not_needed | pending | ready | failed | unavailable

type TranscriptSegment struct {
    ID                 string
    RequestID          CallRequestID
    CallID             CallID
    UserID             UserID `json:"-"`
    Seq                int64  // strictly increasing per request, across attempts
    Speaker            TranscriptSpeaker
    OriginalText       string
    OriginalLanguage   string
    TranslatedText     *string
    TranslatedLanguage *string
    TranslationState   TranslationState
    OccurredAt         time.Time
    TranslatedAt       *time.Time
    RetentionExpiresAt *time.Time // nil = retention policy disabled (no persistence)
    CreatedAt          time.Time
}
```

`UserID` is derived server-side from the request; no client ID. The transcript is
request/call scoped and owner-scoped. `Seq` is allocated transactionally per request;
`(request_id, seq)` is unique, and the live/snapshot order is ascending `seq` (across
multiple call attempts). The original text and language are immutable; translation only
changes the translation fields/state. `retention_expires_at` is set at insert from the
reviewed transcript retention config; reads hide expired segments. No deletion/export job
is added (Stage 5 owns it).

The transcript store is a new port `TranscriptStore` with owner-scoped append/read, a
pending-translation claim/complete/fail lease, and a call-context lookup (call → request,
owner, call language, request locale, transcript eligibility). It is implemented in local
and Postgres stores; the Postgres migration is `0008` (§5). The transcript service never
consults any adapter type.

### 4.2 Capture points and engine changes

The existing agent is reused. Add one optional, non-blocking `TranscriptSink` port to the
new engine composition's `agent.Config` (the legacy agent is not wired with it). The sink
receives an opaque final-utterance record; it does not receive audio, partials, prompt,
tool arguments, tool results, model reasoning or internal policy.

Capture points:

1. **Assistant final text:** in the existing segment player, **after** the playback mark
   is confirmed and the segment text is appended to the confirmed text (the same place
   `confirmedSegments` is populated). This covers the fixed greeting too. Text that was
   cleared/barged in before confirmation is not emitted. The text is the exact confirmed
   segment, not the model's raw stream or reasoning.
2. **Practice final text:** when the listener accepts exactly one final STT result for an
   utterance (the place the existing turn loop consumes the final user text). Partials,
   empty/barge-discarded speech and STT errors are not emitted. The text is stored as
   original in the call language.

The sink call is synchronous only in the sense of a bounded in-memory enqueue; it must
return promptly. The agent passes its engine job id (the attempt CallID in this
composition); the sink never trusts that id as an owner, it resolves the call/request/
owner/consent/locale context server-side. The legacy agent is not configured with the
sink. The transcript service runs a writer/worker:
- resolve call context (request owner, locale, consent/transcript eligibility, language);
- drop/ignore if the call is not a call-request attempt, the transcript consent is absent,
  or the transcript feature is disabled;
- persist original first (append + sequence), then publish the live original event;
- queue translation as a separate pending state.

A bounded queue overflow records a **text-free** `transcript_incomplete` marker on the
call/transcript read model (and a safe counter/log) so the UI can say the transcript may be
incomplete; the call itself is never stalled. The exact queue depth is a constant/test
knob, not a new user setting. The call engine's turn-taking, VAD, barge-in and IVR code is
otherwise unchanged.

The outcome addition (`EndsAt`, `ConfirmationCode`) and brief-aware prompt/voice profile
are 4A engine changes; 4B adds only the optional sink plus the transcript worker/composition.

### 4.3 Translation port, adapters and worker

`ports.Translator`:

```go
type TranslateInput struct {
    Text, SourceLanguage, TargetLanguage string
}
type TranslateResult struct { Text string }
type Translator interface {
    Translate(ctx context.Context, in TranslateInput) (TranslateResult, error)
}
```

The port receives only one utterance and the language pair; no owner, patient, phone,
request metadata, transcript history, prompt or tool data. Errors are safe codes; never
log the text or provider body.

Adapters:
- `internal/adapters/translator/fake` — deterministic, no network, test-only composition;
  clearly named; never selectable by production config;
- `internal/adapters/translator/llm` — provider-gated, reuse-existing-config adapter
  (`openai`/`deepseek` already configured for dialogue, no new provider/new credential
  path). It requires an explicit `translator.health_data_approved=true` plus provider
  configuration; default `off`. It sends a single-utterance translation request, no
  streaming/tools, and records no raw provider response. The adapter is not an approval;
  no live test is run.

State policy at append:
- if source and target primary language are equal → `not_needed` (no provider);
- else if a translator is configured/approved → `pending` and a durable translation job;
- else → `unavailable` (original text remains; UI says translation is unavailable).

The translation worker is in-process, scans pending segments with a lease, translates
outside the call goroutine, and marks ready/failed. It uses bounded attempts/backoff
(configurable; failures become `failed`). A worker crash leaves pending rows for the next
run; a lease prevents two workers translating the same segment. Translation never blocks
the voice loop, never alters the original, and never changes scheduling/credit/appointment
state. Recovery/retry emits only the translation-state event. Same-language/no-provider
states are explicit; no fake translation is shown as real in production.

### 4.4 Persistence, retention, privacy boundary

- **Storage:** original text, source language, target language, translated text/state,
  request/call/owner links, sequence/timestamps, retention expiry. No audio is recorded
  or stored for call requests (new runner recorder nil; existing recording flags remain
  untouched/off). No tool/model internals.
- **Eligibility:** a transcript segment is written only for an owner request that passed
  the recorded call/transcript consent and for a call attempt; the sink resolves this from
  the server-side call context, never from client input. No transcript for legacy Orders or
  unconsented calls.
- **Retention:** `transcript.retention` is required when transcript is enabled; there is no
  invented default. The 4B shipping composition leaves transcript off and no reviewed
  retention value. `retention_expires_at` is set at insert; owner reads/SSE snapshots filter
  expired rows as defense in depth. Deletion/export implementation is Stage 5 and the data
  model is ready for it. Audio-off is a product boundary, not a promise that text is not
  health data: text is owner-scoped, noindex/no-store and protected like the card.
- **No public indexing:** no public route/sitemap/JSON-LD/analytics. Request/transcript
  routes live under authenticated `/api/v1` and `/app` (noindex). Transcript text never
  enters URLs, logs, analytics, localStorage or exported public artifacts. Provider calls
  use only the utterance text and language pair; the provider must be separately approved
  for health data.

### 4.5 HTTP/SSE contracts (4B)

New routes, same auth/ownership/verified-phone/no-store matrix as 4A:

| Method / path | Contract |
|---|---|
| `GET /api/v1/call-requests/{id}/transcript` | Owner + verified phone. `200 {request_id, call_language, locale, generated_at, calls:[{call_id, candidate_id, status, started_at, finished_at, transcript_incomplete}], segments:[{id, call_id, seq, speaker, original_text, original_language, translated_text?, translated_language?, translation_state, occurred_at}], next_seq}`. Segments ordered by per-request `seq`; expired rows omitted. Cross-user/unknown → 404; transcript disabled → 503 `transcript_unavailable`; missing consent → 403 `transcript_not_consented`. |
| `GET /api/v1/call-requests/{id}/transcript/stream` | SSE. Auth/ownership checks before any header; same 404/503/403 matrix. First sends `event: snapshot` with the complete current transcript (`segments`, `calls`, `next_seq`, language/locale, incomplete flag). Then `event: segment` for new originals and `event: translation` for state/text updates; `retry: 3000`, `: ping` every 15s; `event: end` when the request reaches a terminal state (the stream may close after it); slow subscriber → `event: error {"code":"overrun"}` then close. |

Semantics:
- **Ordering:** snapshot segments ascending by `(seq)`; live original events are emitted
  after the DB append in that order. Translation events reference `{segment_id, call_id,
  seq, translation_state, translated_text?, translated_language?, at}` and may arrive
  later; clients merge by segment ID/seq and never reorder/duplicate originals.
- **Cursor/reconnect:** the SSE `id` is the segment sequence (advisory). The client may
  send `Last-Event-ID` (EventSource does automatically); the server accepts it but
  **always re-snapshots on every connect** rather than replaying deltas, because async
  translation can update older segments. Clients replace their segment list from the
  snapshot. This is deliberate and mirrors the existing order SSE's snapshot-first rule;
  no replay buffer is added. A missed/unknown translation update is resolved by the next
  snapshot.
- No raw audio/tool/reasoning frames. No transcript text in event names; data only.
  `Cache-Control: no-store`/`no-cache`, `X-Accel-Buffering: no`, flush after each event.
- If a transcript hub subscriber is dropped, the UI shows reconnect and the existing
  EventSource reconnects; the snapshot is authoritative. Ownership is checked before the
  stream; no existence oracle.

### 4.6 Configuration (4B)

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_TRANSCRIPT_ENABLED` | `false` | Turn on capture/store/history/live stream. Requires a reviewed retention value and legal/consent gates; production shipping config remains false. |
| `INSTEADLY_TRANSCRIPT_RETENTION` | empty | Required when enabled; duration (not a number invented by this plan). Used for `retention_expires_at`; no default. |
| `INSTEADLY_TRANSLATOR_PROVIDER` | `off` | `off|openai|deepseek` (existing provider config, no new provider credential). |
| `INSTEADLY_TRANSLATOR_HEALTH_DATA_APPROVED` | `false` | Explicit health-data approval flag required for a real translator; provider configuration alone is insufficient. |
| `INSTEADLY_TRANSLATOR_TIMEOUT` | `20s` | Translator request bound; translation never blocks the call regardless. |
| `INSTEADLY_TRANSLATOR_MAX_ATTEMPTS` | `3` | Bounded translation retries before the segment becomes `failed`. |

The translator fake is composition/test-only; no env selects it in production. A
production composition with calls enabled after 4B requires transcript capture enabled
with a reviewed retention policy; missing transcript capability keeps calls off/fail
closed. Translator unavailability degrades text (original only) but is not silently
reported as translated. No new provider is approved by any of these flags.

### 4.7 UI (4B)

Extend `/app/requests/:id` (and the request list where useful) with a transcript panel:
- open the transcript SSE while the request is scheduled/calling and on completed history;
- show a labelled machine translation per segment (e.g. “machine translation”), original
  and translated text, speaker labels, pending/failed/unavailable/same-language states;
- reconnect/snapshot handling, loading/empty, retention-hidden/not available states,
  overrun/reconnect notices;
- do not show tool/model/prompt internals; never write text to URL, localStorage or
  analytics; no unverified-phone access (existing gate);
- keyboard/screen-reader semantics, mobile and synthetic RTL tests; English reviewed
  catalog only. No public share/export UI (Stage 5).

---

## 5. Persistence, migrations and compatibility

### 5.1 Migration `0007_call_requests_scheduling.sql` (4A)

Additive, depends on 0005/0006, no data seeds, no secrets/price/card/customer data, **no
version 3**. Outline:

- Alter `call_requests`: add `locale text NOT NULL DEFAULT ''` (backfill from
  `call_cards.locale`), `outcome jsonb`, `next_attempt_at timestamptz`, `attempt_count
  integer NOT NULL DEFAULT 0 CHECK (>=0)`, `blocked_reason text NOT NULL DEFAULT ''`,
  `lease_owner text NOT NULL DEFAULT ''`, `lease_until timestamptz`, `completed_at
  timestamptz`, `cancel_requested_at timestamptz`, `cancelled_at timestamptz`,
  `cancelled_by text NOT NULL DEFAULT ''`. Replace the status check with
  `confirmed|needs_credits|scheduled|calling|completed|cancelled`. Add a completed check
  (completed ⇒ outcome + completed_at) and a cancelled check (`cancelled ⇒ cancelled_at
  and cancelled_by='owner'` in this stage; no other actor writes cancelled) and due/lease
  indexes. `cancel_requested_at` is set only for a calling request awaiting consumer
  abort; it is not a new status.
- Alter `call_request_candidates`: add `position integer NOT NULL DEFAULT 1 CHECK (>=1)`,
  `attempt_count integer NOT NULL DEFAULT 0`; add a status check
  `selected|active|exhausted|booked|callback|skipped`; unique `(request_id, position)`;
  index `(request_id, position)`. Existing specific candidates are position 1.
- Create `call_attempts` (id PK; `request_id`/`candidate_id`/`practice_id`/`user_id`
  references; `attempt_number`; `status` with the attempt states; `outcome jsonb`;
  `dial_practice jsonb NOT NULL` public snapshot; `connected_at`; `runner_error boolean`;
  `credit_reservation_id` FK to credit_reservations; `finalization_state`; `scheduled_for`;
  `started_at`/`finished_at`; timestamps; unique `(request_id, attempt_number)`; unique
  partial active index on request for `preparing|scheduled|dialing|ringing|in_call`;
  unique reservation index where non-null; indexes for owner/practice/contact and
  recovery). No full card/brief copy; only captured overrides jsonb.
- Alter `appointments`: add `candidate_id` (FK to candidates, nullable for the 3A seam),
  `doctor_name text NOT NULL DEFAULT ''`; add a unique partial index for one confirmed
  appointment per request and for unique non-null `source_call_id`; add relevant FKs.
  No appointment rows are seeded/written by this migration.
- Add unique partial index `credit_reservations(request_id) WHERE state='reserved'`;
  unique index on non-null `credit_reservations.call_id`; keep 0006 semantics. This is
  additive and the cause of the new one-outstanding/one-call constraints; existing data
  is expected to comply (test fixtures are updated).
- Create `call_control` singleton (`id='global'`, `dialing_enabled`, `cancel_active`,
  `actor`, `reason`, `updated_at`); no seed, absence = dialing disabled.

No modification to 0001/0002/0004/0005/0006. The migration runner applies gaps
independently; exact applied set after 4A is `{1,2,4,5,6,7}`; tests that assert the exact
set are updated, and the reserved-version-3 gap test remains.

### 5.2 Migration `0008_transcript_segments.sql` (4B)

Additive, depends on 0007:

- Create `transcript_segments` with id PK, request_id/owner/call FKs, `seq bigint NOT
  NULL CHECK (seq > 0)`, speaker/state checks, original text/language, translated
  text/language, `translation_attempts`, `translation_lease_owner`,
  `translation_lease_until`, `translated_at`, occurred_at/created_at,
  `retention_expires_at`, and unique `(request_id, seq)`, owner/request read index and
  pending-translation index. No audio/BLOB columns; no text is seeded.
- Add the text-free `transcript_incomplete boolean NOT NULL DEFAULT false` to
  `call_attempts`; it records a capture-queue gap for that call. No provider keys, no
  card data, no version 3.
- After 4B the exact applied set is `{1,2,4,5,6,7,8}`.

### 5.3 Local storage and compatibility

Local development/e2e storage extends its existing single-process callcard state (same
lock/atomic file pattern) with attempts, appointments, control and transcript state; it
implements the same ports, one-active-attempt, one-outstanding-reservation and
idempotency rules. It is not a production system of record and never composes synthetic
directory/legal/translator state into `app.New`. Postgres remains the system of record.
Existing Stage 1/2/3 public pages, auth/session, account/legal, directory/card/request,
credit/purchase/ledger and noindex behavior are preserved; only additive request fields,
the credit scheduling eligibility additions and new owner routes are introduced. The legacy
Order flow, payment path, scheduler and order tests stay green.

---

## 6. Security, privacy and observability

- Owner scoping is enforced in every store/query and before SSE headers; cross-user/unknown
  IDs are 404; no client user ID/status/outcome/call ID can be set. Auth mode matrix and
  verified-phone rechecks remain fail-closed. No public directory/request/transcript
  route; `/app` and new routes remain noindex; no new sitemap/JSON-LD.
- Health data (card/captured fields/outcome/transcript) is never logged. Logs use
  request/call/attempt IDs, statuses, safe reason codes and counts. No raw tokens,
  cookies, phone numbers, card data, transcript text, provider bodies or model
  reasoning in logs/errors/metrics. The transcript queue overflow marker contains no
  text. Tests capture logs and assert absence of sensitive synthetic values.
- No real health data, real phone numbers or real PII in tests/fixtures; synthetic
  fixtures use reserved dummy numbers/`.invalid` sources. No live telephony/LLM/
  translation/Stripe/Firebase calls in normal suites; no real clinic call. The new runner
  has no recorder; audio stays off. Provider/health-data approval gates remain open.
- Kill switch/operator CLI require actor/reason and write only control state; no HTTP
  admin. Payment/credit and call state stay separate. No new provider credential path.
- Rate/abuse controls: per-user/per-practice limits, max attempts/candidates/spend,
  per-practice hours, server-side verified phone, credit entitlement, durable switch and
  contact-limit windows. Distributed rate limiting remains a Stage 5/ops gate; the
  scheduler is single-runner and its leases are crash/recovery fences, not a multi-region
  scaling claim.

---

## 7. Delivery: branches, commits and files

### 7.1 Branch/PR plan

This planning commit is only `docs/plans/mvp-phase4.md` on `feat/mvp-phase4`, no push.
After acceptance/merge: **4A** on `feat/mvp-phase4a` from `main`, **4B** on
`feat/mvp-phase4b` from merged 4A. Each PR is independently reviewed against its acceptance
criteria; 4A must be merged before 4B. Update [the stage list](README.md), README, PROGRESS
and architecture/API docs at each merge. No feature branch touches the primary checkout.

### 7.2 4A commits (suggested ordered series)

| # | Commit | Files/areas | Review focus |
|---|---|---|---|
| 1 | `feat(domain,ports): add call-request scheduling, attempt, cancellation and appointment contracts` | `internal/core/domain/{callrequest.go,callcard.go,order.go,ids.go}`, `internal/core/ports/{calls.go,credits.go}`; domain tests | Brief/state/cancel types, abort sources, no Order rows, explicit ID mapping, additive `BookedSlot` fields, no version-3 refs. |
| 2 | `feat(agent): parameterize call brief language, tool-confirmed booking detail and abort source` | `internal/core/agent/{agent,prompt,speak,listen,booking_tools,schema}.go`, runner/agent abort-source handling, new embedded language-pack package; no engine port changes | Legacy nil-brief prompts/outcomes abort sources empty/unchanged; one German pack; STT/TTS profile, weekly prefs/timezone; practice/no-invention; agent/far-end labels; no model-supplied source; transcript hook absent in 4A. |
| 3 | `feat(storage): add call-attempt store and migration 0007` | `migrations/0007_call_requests_scheduling.sql`; `storage/postgres/{callattempts,calls}.go`; `storage/local/{callattempts,calls}.go`; migration/local tests | Engine `OrderStore` adapter over attempts only; reconstruction from card/candidate; captured overrides; unique active attempt/one reservation; lease/claim; cancel fields/checks; exact applied set. |
| 4 | `feat(calls): schedule confirmed requests through the existing engine and credit lifecycle` | `internal/core/calls/*`; `internal/core/credits/service.go` (additive Reserve/read); `internal/app/app.go`, storage composition; tests | Gates, windows/limits/backoff, candidate sequencing, reserve-before-call and exact consume/release (connected-abort source split), owner cancel pre-dial/in-flight, idempotent finalization, no duplicate calls/no double spend, appointment from tool-confirmed booking. |
| 5 | `feat(httpapi,web): expose scheduled requests, outcomes, cancellation and appointments` | `internal/httpapi/{calls,requests,sse,appointments}.go`, router middleware; `web/src/{api.ts,types.ts,requests/*,i18n}`, tests | Auth/owner matrix, cancel endpoint/UI and `cancelled` actor path, no internal fields, status SSE, appointment read, noindex/no text leaks. |
| 6 | `feat(calls): add durable dialing kill switch and operator CLI` | `call_control` store, `cmd/insteadly-calls`, composition/tests | Fail-closed switch, actor/reason, cancel-active with kill_switch source (release), no HTTP admin. |
| 7 | `docs: record Stage 4A contracts and evidence` | `docs/architecture.md`, `docs/api.md`, `docs/credits.md`, `docs/directory-and-call-cards.md`, `docs/agent.md`, `README.md`, `PROGRESS.md`, stage list | Matches implemented reality; public credit copy says one credit per connected call, trusted consumer/far-end/agent connected aborts consume, unknown/unattributed connected aborts release as system-failed, and no free consumer-abort default; no gate closure claims. |

### 7.3 4B commits

| # | Commit | Files/areas | Review focus |
|---|---|---|---|
| 1 | `feat(transcript): add owner transcript storage and translation contracts` | `internal/core/domain/transcript.go`, `internal/core/ports/transcript.go`, `internal/core/transcript/*`, migration `0008`, local/postgres stores, tests | Per-request sequence, owner scope, eligibility, retention metadata, translation state, claim/lease, no audio. |
| 2 | `feat(agent): emit final utterances to an optional non-blocking transcript sink` | `internal/core/agent/{agent,speak,listen}.go`, new sink port; tests | Only confirmed assistant text and final STT; no partial/tool/reasoning; non-blocking; legacy orders unaffected. |
| 3 | `feat(transcript): add async translation worker and provider-gated adapter` | `internal/core/transcript/worker.go`, `internal/adapters/translator/{fake,llm}`, config/composition; tests | Fake only in tests; health-data approval/off default; no blocking; failure/degradation; no text logs; no live network. |
| 4 | `feat(httpapi,web): stream owner transcript snapshots and live updates` | `internal/httpapi/{transcript,sse}.go`, `web/src/requests/*`, API/types/i18n; tests | Snapshot-first/reconnect/cursor semantics, auth 404/403/503, no raw data in URLs/logs, machine-translation labels, accessibility. |
| 5 | `docs: record Stage 4B transcript/retention boundary and evidence` | docs + PROGRESS/stage list | No provider/gate closure claim; retention boundary clear; no audio. |

Tests accompany the packages: 4A adds `internal/core/calls/{scheduling,cancel,abort}_test.go`,
`internal/adapters/storage/{local,postgres}/*call*_test.go`,
`internal/core/credits/*_test.go` additions, `internal/app/stage4a_test.go`,
`internal/httpapi/stage4a_test.go` (including cancel/abort-source cases) and extends the
test-only `internal/httpapi/e2e_account_fixture_test.go`,
`web/src/requests/*.test.tsx` and `web/e2e/requests.spec.ts`; 4B adds
`internal/core/transcript/*_test.go`,
`internal/adapters/translator/*_test.go`, `internal/app/stage4b_test.go`,
`internal/httpapi/stage4b_test.go`, transcript web components/tests and
`web/e2e/transcript.spec.ts`. Existing test files are not weakened; migration exact-set
assertions and browser fixture selectors are updated for the new reviewed set/features.

### 7.4 Files/areas not to change

No changes to the primary checkout, `orders` table/migration, legacy order endpoints/
payment logic, version-3 migration, public SSR site/SEO artifacts, Stage 1/2 account
behavior or the existing engine's IVR/barge-in/VAD/telephony logic beyond the additive
brief/outcome/sink hooks above. No new provider dependencies; no new subscription or
notification feature.

---

## 8. Test plan

### 8.1 4A Go/unit/integration

- **Domain/engine seam:** attempt/outcome/request transitions; brief construction from
  card/candidate/verified phone; no insurance/DOB inference; no Order row created; engine
  `OrderStore` Get/Update over attempts and captured overrides; create/list unsupported;
  legacy order/legacy prompt golden tests unchanged; language-profile selection and
  fail-closed unknown language; tool-confirmed appointment fields copied; practice
  mismatch/no-doctor-ID/end-before-start/agent-past-time rejection; additive
  `AbortSource` mapping from typed context causes (consumer/operator/kill-switch/runner
  shutdown) and fallback (far_end/agent/system default); legacy nil-brief abort outcomes
  remain empty/unchanged; the model cannot set a trusted source.
- **Scheduling/windows/limits:** confirmed-only selection; needs_credits/lapsed retry;
  specific/any resolution and exclusions; candidate order/positions; per-practice hours
  with multiple ranges; card days/time windows and quiet-hours complement; market/practice
  timezone conversion and DST; horizon/no-window; per-user/per-practice active limits and
  rolling-24h attempts; max attempts per candidate/request, max candidates, max spend;
  backoff classes and next-allowed; sequential candidates; stop on booked/callback;
  system-failure retry vs connected non-booked advance; specific single connected call;
  no duplicate claim/dial under concurrency; lease expiry/recovery; kill-switch dialing
  pause and cancel-active with source kill_switch; no dial before a durable reservation;
  owner cancel pre-dial (no call/no charge, reservation released), owner cancel in-flight
  (consumer source; connected consumes, not-connected releases), cancel/scheduler race,
  idempotency, cancelled actor/path and no hidden `cancelled` writes.
- **Credits:** reserve accepts only eligible request states; correct market/earliest
  expiry; one outstanding reservation; call ID link; max-spend enforcement; consume/
  release predicate for every row of §3.4; no-answer/busy/pre-connect/system-failure
  release; **connected trusted consumer/far-end/agent/provider-classified aborts
  consume**; **connected system/operator/runner-shutdown/kill-switch and unknown/empty
  aborts release**; booked/callback and
  connected non-system failure consume; connected failure release then retry; reservation
  before lot expiry with scheduled call after expiry; release-after-expiry; one consume
  per attempt; idempotent replay; crash at each finalization step (including consumer
  cancel requested before crash); concurrent reserve/consume/release; no double spend;
  insufficient credits never dials; cross-market denied; Stage 3B grant/reserve/consume/
  release/expiry/refund behaviors and CLI remain green (fixtures set
  Target.MaxCreditSpend); docs/credits and consumer-term copy match the connected-call
  rule (including unknown/unattributed connected aborts releasing as system-failed) and
  no free consumer abort is introduced.
- **Appointments:** only tool-confirmed booked; exact start/end/code/doctor; practice from
  candidate; one confirmed per request; idempotent repeat; no appointment for failed/
  aborted/callback/invalid booked; source call/request/candidate links; owner isolation.
- **HTTP/app:** auth mode matrix, verified phone 403, owner/404, strict JSON, no-store,
  additive request fields and no internal fields, appointment GET, request status SSE
  snapshot/reconnect/overrun, no transcript fields, existing 3A/3B routes and legacy order
  tests; owner cancel endpoint matrix (`200` pre-dial, `202` calling, idempotent repeats,
  `409` completed, cross-user `404`, unverified phone `403`, no client actor/source),
  no cancellation effect from another user, cancel UI warning/copy and no appointment
  creation.
- **Storage/app:** migration 0007 exact applied set and constraints (statuses, cancel
  fields/check, one active attempt/one outstanding reservation); `orders` table
  unchanged/no rows from requests; lease claims and finalization transaction; local
  equivalents; production composition calls feature disabled/default switch absent;
  existing app Stage 3 tests green; migration 0003 absent.

### 8.2 4B Go/unit/integration

- **Capture:** assistant greeting/confirmed segments only after playback confirmation;
  pre-confirmation/cleared text not emitted; practice final STT only (no partials/empty);
  order/spacing; no prompt/tool/reasoning; non-blocking sink and overflow gap marker;
  legacy order agent has no transcript.
- **Store/worker:** per-request sequence across attempts; owner scope; only consented
  request calls; request locale/call language; same-primary `not_needed`; translator off →
  `unavailable`; fake deterministic; pending/ready/failed; provider failure/retry/lease
  crash recovery; no raw text logs; retention expiry hidden; no audio/blob writes.
- **Translation adapter:** fake only in test composition; real adapter default off,
  approval required, loopback fake-provider test only, no metadata, no streaming/tools,
  bounded timeout; production composition fails closed; no live translation.
- **HTTP/SSE:** auth matrix and verified phone; cross-user 404; disabled 503; missing
  consent 403; snapshot-first ordering; live segment/translation events; reconnect always
  re-snapshots; `Last-Event-ID` advisory; slow overrun; terminal end; no public route/
  noindex; no text in logs/URLs.
- **Storage/app:** migration 0008 exact applied set/constraints; owner/sequence/translation
  state/local equivalents; transcript composition requires retention/feature gates;
  full-chain loopback test with fake telephony and scripted speech/dialogue emitting both
  speakers, translation, and no audio.

### 8.3 Postgres, SPA, browser, full-chain

- Postgres: migration sets `{1,2,4,5,6,7}` then `{1,2,4,5,6,7,8}`; no version 3;
  round-trips, ownership, unique/lease/concurrency constraints; transcript sequence/
  translation claims/retention. Local equivalents.
- Full-chain (normal suite, no network beyond loopback): app composition with synthetic
  identity/directory/legal, fake telephony, real runner/agent with deterministic
  fake/loopback speech/dialogue, fake translator in 4B: confirmed request → scheduled →
  connected call → transcript live → booked/callback/failed/aborted mapping → appointment
  and exact ledger transitions; owner cancel before dial (no call/no charge) and while
  connected (consumer abort consumes) plus system/operator/kill-switch abort release.
  Add a loopback-provider variant for the real adapter contracts; no live credentials.
- SPA: Vitest/typecheck/build for request states, outcome labels (including safe abort
  source), appointment card, cancel action/confirmation/warning and 409/idempotent
  states, live transcript states, reconnect, machine-translation label, pending/failed/
  unavailable, loading/empty/error, no text in URL/storage/analytics,
  keyboard/axe/mobile/synthetic RTL.
- Browser: `make web-e2e` against the embedded binary with the test-only fixture server;
  fake call scheduler/telephony/translator and scripted utterances; request→scheduled→call
  →outcome/appointment and live transcript/reconnect; console/failed-request checks; no
  real provider/Firebase/Stripe/telephony network (Playwright blocks non-loopback).

### 8.4 Exact commands (run from `/Users/q/Insteadly-mvp`)

```bash
make verify

# 4A targeted race (in addition to verify's full suite)
go test -race -count=1 \
  ./internal/core/calls/... ./internal/core/callcard/... ./internal/core/directory/... \
  ./internal/core/credits/... ./internal/core/runner/... ./internal/core/agent/... \
  ./internal/core/scheduler/... ./internal/core/config/... ./internal/core/domain/... \
  ./internal/httpapi/... ./internal/app/... \
  ./internal/adapters/storage/local/... ./internal/adapters/telephony/... \
  ./internal/adapters/dialogue/... ./internal/adapters/stt/... ./internal/adapters/tts/... \
  ./cmd/insteadly-calls/...

# 4B targeted race
go test -race -count=1 \
  ./internal/core/transcript/... ./internal/core/agent/... ./internal/core/config/... \
  ./internal/adapters/translator/... ./internal/adapters/storage/local/... \
  ./internal/httpapi/... ./internal/app/...

make test-postgres

cd web
npm ci
npm test
npm run typecheck
npm run build
cd ..
make web-e2e
```

`make verify` runs lint (gofmt/vet/golangci-lint when installed), race tests, dependency
guard and the Node-free build. `make test-postgres` requires Docker/testcontainers and is
not part of verify. `make web-e2e` builds the embedded binary and runs Playwright/axe
against loopback-only fixtures. Expected evidence: all green, no live provider/telephony/
LLM/Firebase/Stripe calls, no credentials/real PII/health data/audio, existing Stage 1/2/3
tests green. Report any unavailable Docker/Playwright/lint rather than substituting mocks.

### 8.5 Gated live tests left unrun

No live tests are added or run by this stage. The existing gated targets
(`make live-test-m0-phone`, `live-test-m1-phone`, `live-test-giggy`,
`live-test-deepseek` and the other live targets) remain unrun; no real Stripe event,
Firebase account, telephony number, clinic call or translation-provider call is made.
G3a (controlled test line with production telephony/speech and live translated segments),
G3b (supervised partner-clinic call after legal clearance) and G3c (full dashboard journey)
remain open and are not evidenced by 4A/4B tests. A future live run must be explicitly
gated and approved.

---

## 9. Risks, open gates and rollback

### 9.1 Risks and mitigations

- **Engine seam/state divergence:** attempt store vs legacy order store. Mitigation:
  explicit adapter, ID conversion at one boundary, no `orders` writes, legacy tests,
  round-trip/reconstruction tests and no legacy scheduler/API wiring.
- **Language parameterization changing legacy behavior:** nil-brief path and golden
  tests keep legacy prompts/outcomes byte-identical; one extracted German pack; new
  languages require a reviewed pack/profile, not a fork.
- **Credit/request cross-store finalization:** no distributed transaction is invented;
  idempotent consume/release + `FinalizationState` + unique appointment/one-reservation
  constraints; crash-at-each-step tests. This is the largest correctness risk; review must
  verify keys and recovery.
- **Duplicate calls/bookings:** request lease, unique active attempt, runner claim fence,
  one reservation per attempt, no auto-retry after an uncertain unfinished attempt, stop
  on booked/callback. Tests simulate concurrent workers/crashes.
- **Surprise charges/callback/cancellation semantics:** callback terminal (4A-10); no
  free consumer-abort default — connected trusted consumer/far-end/agent (or
  provider-classified) aborts consume, while unknown/empty, trusted system/operator/
  runner-shutdown/kill-switch aborts and pre-connect/system failures release (4A-4/§3.4);
  owner cancel pre-dial is free and in-flight consumer cancel consumes only after
  connection. Owner/legal approval is needed for the consumer terms and public credit
  copy; changing to a free user-abort rule requires that approval and is not the technical
  default. Do not silently change the predicate/copy.
- **Health-data exposure:** transcript/health data in owner-only stores, no logs/URLs/
  analytics, verified phone + auth before SSE, no public routes, no audio, retention read
  filter; tests scan logs/URLs. Provider approval remains open.
- **Translation latency/failure:** async worker outside the call, bounded queue, durable
  state, same-language/unavailable/failed states, no blocking; no live provider.
- **Contact-limit waits/credit holds:** reservations held for scheduled waits; kill
  switch/operator release and limits bound; a scheduled call whose lot expires still has a
  valid reservation by contract. Tests cover wait/expiry.
- **Legacy prototype path:** the legacy Order scheduler can still dial if configured; it
  is untouched and not production-ready. Production enablement of calls requires the
  legacy path disabled and the new gates; this plan does not claim it.
- **Migration/version conflict:** additive 0007/0008, no 0003, exact-set/gap tests, no
  modification of prior migrations, no down migration; forward-fix/rollback below.

### 9.2 Open gates (owner actions; none closed here)

Real-phone M0/M1 + production telephony/local caller ID; G1 legal/counsel, current call/
transcript consent and DPIA/DPA/subprocessor/retention decisions; G2 licensed/verified
directory and enabled market gates; G3a/G3b/G3c live/partner-clinic evidence; D6
provider/data-protection approval for dialogue and translation (and any real translator);
Stripe dispute evidence and final tax/consumer/refund/credit-expiry/callback wording,
including the connected-abort/consumer-cancellation credit wording (no free user-abort
default); production deployment/secrets/data-residency; distributed limits/abuse runbook;
Stage 5 retention/export/deletion and support/audit. No live call, clinic, charge or
provider approval is claimed by this stage.

### 9.3 Rollback/cutover

- **4A code rollback:** turn the durable switch off (and `calls.enabled=false`), redeploy
  the prior binary. Scheduled attempts pause; in-flight attempts are drained/cancelled by
  the existing runner close on shutdown; reservations for cancelled/unscheduled attempts
  can be released with the existing credits operator CLI. Keep request/attempt/appointment/
  ledger rows for audit and reconciliation; never drop them to roll back. Migration 0007
  is additive; old binaries ignore it. No down migration; forward-fix if needed.
- **4B code rollback:** disable transcript capture/translation (feature config/provider
  off), redeploy the prior binary; keep segments for Stage 5 retention (do not delete to
  roll back). Audio remains off; no provider call is made by rollback. Migration 0008 is
  additive.
- **Cutover:** apply and verify migrations before enabling the new code; leave
  `calls.enabled` false, the control row absent/off, transcript off and no live provider
  by default. Enabling any live path is a separate owner/legal/real-phone gate exercise,
  not part of this plan.

---

## 10. Acceptance criteria

### 10.1 4A acceptance

- A confirmed request can be scheduled and dialed through the existing engine with no
  legacy Order row/API/scheduler involvement; one active call per request; no duplicate
  calls under concurrent schedulers; legacy order flow/tests unchanged.
- Specific and any-suitable selection, practice hours, card preferences/quiet hours,
  timezones/DST, per-user/per-practice limits, attempt/candidate/spend caps, bounded
  backoff, idempotency and leases are implemented and tested; calls never start without
  server-verified phone, current consent/authorization, entitled credit reservation,
  market gates, certified language profile and an open switch.
- Credits integrate with the existing ledger only: exactly one reservation before a call,
  no call before durable reservation, correct market/earliest-expiry/max-spend, exact
  consume/release predicate, reservation-before-expiry, one consume per connected call,
  no double spend; finalization/recovery is idempotent. **One credit per connected call**:
  connected trusted consumer/far-end/agent (or provider-classified) aborts consume;
  unknown/empty and trusted connected system/operator/runner-shutdown/kill-switch aborts
  and no-answer/busy/pre-connect/system-failed attempts release; no free consumer-abort
  default is added to the code or public copy.
- Owner cancellation exists and is safe: pre-dial `confirmed`/`needs_credits`/`scheduled`
  cancel makes no call, releases any reservation and returns `cancelled` with an owner
  actor/path; `calling` cancel sets a durable request, ends `completed/aborted` with
  source consumer and follows the connected credit rule; `completed` is `409`; repeats
  are idempotent; no double release/consume and no hidden `cancelled` path.
- Booked outcomes create exactly one Appointment only from a validated tool-confirmed
  booked outcome with exact time/end/doctor string/confirmation reference and
  request/candidate/source-call links; no date/time/doctor invention; failed, aborted and
  callback outcomes never create appointments; one booked request cannot duplicate it.
- Owner-only request/appointment APIs and UI show safe status/outcome/appointment content,
  including the cancel action and safe abort source; auth/phone/404/no-store/noindex and
  no sensitive-log boundaries hold; existing Stage 1/2/3 suites and migration sets
  `{1,2,4,5,6,7}` with no version 3 are green. No live calls/providers are used.

### 10.2 4B acceptance

- Only playback-confirmed assistant text and final practice STT text are captured; no
  partials, audio, tool args, model reasoning or prompt internals; the voice loop is not
  blocked; queue failure is visible as an incomplete marker.
- Owner-only transcript history and snapshot-first SSE work with auth/verified-phone
  checks before headers, cross-user 404, disabled 503, missing consent 403, correct
  per-request ordering, live original/translation events, reconnect re-snapshot, advisory
  cursor, terminal end and overrun behavior; no public route/noindex leak.
- Translation is asynchronous and provider-gated with deterministic fake for normal tests;
  no live provider is called or claimed approved; same-language, unavailable, pending,
  failed and ready states degrade safely and are labelled machine translation; no raw text
  in logs/URLs/analytics/localStorage.
- Segment persistence is owner/request/call scoped with retention metadata and read
  filtering; audio remains off; deletion/export is explicitly Stage 5; Stage 1/2/3/4A
  behavior remains green; migration set `{1,2,4,5,6,7,8}` and no version 3.

### 10.3 Phase 3 exit gate

Merging 4A/4B with tests green is **not** the Phase 3 exit. The exit still requires the
real gates: a confirmed request scheduled/called with a production caller ID; a controlled
test line (G3a) and a supervised consenting partner-clinic call after legal clearance
(G3b) with no unannounced clinic calls; live translated transcript within the agreed
latency; correct structured outcome and appointment verified against the practice record;
the full dashboard journey (G3c); duplicate/cap/credit/ledger reconciliation evidence;
legal sign-off for the real call and transcript handling, including the consumer
cancellation/connected-abort credit wording (no free consumer-abort default); and all
applicable provider/data-protection/market gates. Those are open and unrun; no evidence
is implied by this plan.

### 10.4 Requirement traceability (summary)

| Requirement area | Owner in this plan | Gate/status |
|---|---|---|
| CALL-2 brief/language/AI disclosure/approved facts | 4A brief/language profile + existing agent policy/tests | Real provider approval open |
| CALL-3 hours/preferences/quiet hours/contact limits/backoff | 4A scheduler | Fixture/market gates open |
| CALL-4 specific/any, sequential candidates, one active, stop on success | 4A scheduler/attempts | Directory gate open |
| CALL-5 final utterances live, non-blocking translation | 4B capture/worker/SSE | Translator provider open |
| CALL-6 booked only on explicit confirmation; appointment | 4A outcome/appointment | Real call/partner gate open |
| CALL-7 no medical advice/emergency/instructions override | Existing agent policy, preserved tests | Provider/legal open |
| CALL-8 duration/concurrency/retry bounds + stop | 4A limits/kill switch + owner cancel + existing caps | Production ops open |
| PAY-3/PAY-4 credits | Stage 3B ledger + 4A integration + connected-abort rule | Terms/consumer approval open |
| API-4/API-5/API-6 request/cancel/appointment/transcript | 4A APIs + 4B transcript | Auth/legal open |
| WEB-9 live translated view | 4B `/app` UI | Translation provider open |
| G3a/G3b/G3c | Not run | All open |
| Retention/deletion/export | 4B boundary only | Stage 5 |
| Notifications/support | Not included | Stage 5 |

---

## 11. Not in this stage (explicit boundary)

Notifications/transactional email or in-app notification centre; retention/export/delete
implementation or jobs; support/admin console/audited support access; WhatsApp/Telegram or
mid-call questions; new markets, cities, locales or call-language packs beyond the
extracted existing German pack; subscription/trial/coupon billing; live payments,
telephony, LLM/translation or provider rollout; audio recording; real clinic calls;
self-service clinic rescheduling/cancellation (the owner request-cancel endpoint is in
scope; cancelling a clinic appointment is not); inbound callbacks; clinic portal; native
apps; medical records/insurance; a rewrite of the call engine/scheduler/speech/dialogue;
public directory pages; and internal commercial analysis. The Stage 1/2/3 public/auth/
account/credit/directory behavior and noindex boundaries, the legacy Order flow and the
reserved absence of migration version 3 remain unchanged.
