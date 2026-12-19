# MVP Phase 4 (Stage 5) — pilot readiness: notifications, support, retention, operations and SEO/LLM launch

**Status:** code complete — 5A/5B/5C merged; live gates, policy/sign-offs and pilot launch remain open · 2026-12-19
**Planning branch:** `feat/mvp-phase5`, based on merged Stage 4B `e53d6bd` and the Stage 4
close docs commit `ce65780`. This planning task commits only this document and does not
implement feature code.
**Scope:** Phase 4 of the MVP brief, delivered as three separately reviewed increments:
**5A notifications + audited support**, **5B retention/export/delete + operations**, and
**5C SEO/LLM launch measurement and pilot readiness**. This plan is one contract for all
three.
**Inputs:** [MVP brief](../mvp/agent-team-brief.md) ·
[product definition](../mvp/README.md) ·
[implementation plan](../mvp/implementation-plan.md) ·
[SEO/LLM plan](../mvp/seo-and-llm-visibility.md) ·
[Stage 1 plan](mvp-phase1.md) · [Stage 2 plan](mvp-phase2.md) ·
[Stage 3 plan](mvp-phase3.md) · [Stage 4 plan](mvp-phase4.md) ·
[architecture](../architecture.md) · [API](../api.md) ·
[identity](../identity.md) · [directory and call cards](../directory-and-call-cards.md) ·
[credits](../credits.md) · [recording](../recording.md) ·
[public site](../public-site.md) · [notifications](../notifications.md) ·
[recorded stages](README.md).

Naming: the stage list calls this **Phase 4 / Stage 5**, branch `feat/mvp-phase5`. This plan
uses **5A/5B/5C** for its three reviewable PRs. No external gate is closed by this plan. No
real clinic is called, no live telephony/LLM/translation/Stripe/Firebase/email/analytics
path is enabled or exercised, and no production credential or real user/health data is
added. Live gates are listed in §1.2 and §10.2 and remain open.

---

## 0. Stage boundary and review split

| | **5A — notifications + audited support** | **5B — retention/export/delete + operations** | **5C — SEO/LLM launch + pilot readiness** |
|---|---|---|---|
| Branch / PR | `feat/mvp-phase5a` from `main` after this plan is accepted; one reviewed PR (ordered commit series) | `feat/mvp-phase5b` from merged 5A; one reviewed PR | `feat/mvp-phase5c` from merged 5B; one reviewed PR |
| Includes | Durable notification events/outbox and in-app notifications; preferences/consent policy; call-outcome and credit-expiry event derivation; email worker with retry/lease/bounce handling; test-only fake and log senders; notification centre and preferences; appointments dashboard view; audited, least-privilege support read path with just-in-time grants and append-only operator audit; operator/notify CLIs; migrations `0009`, `0010` | Retention policy + scheduled retention and account-deletion workers with holds/proof; owner export; account-deletion job integrated with Stage 2 provider deletion; financial-record retention and FK detach; per-user abuse restrictions; HTTP rate limits; metrics listener, logs/alerts runbooks; backup/restore scripts + local restore drill; incident/kill-switch and other runbooks; migration `0011` | Reviewed-locale/private-route noindex tests and SEO/LLM measurement runbooks; Search Console/Bing/GA4/prompt-baseline owner checklist; pilot preflight CLI; deterministic end-to-end pilot smoke; pilot-readiness/sign-off checklist; docs close. No migration |
| Not included | SMS/WhatsApp, live email provider/domain/credentials, real support credentials/admin portal, retention/deletion/export implementation, payments live, production deployment, SEO changes | SEO changes, live backup/restore on production, live alerting provider, production secrets/store, live payment or provider activation, new public pages/locales | Feature changes to product/payment/call engines; content/legal review authoring; live external checks; launch claim |
| Migration | `0009_notifications.sql`, `0010_support_audit.sql` | `0011_retention_deletion.sql` | none |
| Applied migration set | `{1,2,4,5,6,7,8,9,10}` | `{1,2,4,5,6,7,8,9,10,11}` | unchanged; **version 3 remains absent** |
| Test fixture | Synthetic users/requests/lots; test-only email fake, seeded staff/grant fixture, deterministic clock | Synthetic retention policy values explicitly marked test-only; synthetic data; no content in proof | Existing public-site fixture and browser fixture extended with test-only notification/support/data-rights/retention/worker hooks |

The split is branch-and-PR separation, not three contracts. **5B must not change 5A's
notification event/email semantics or audit access rules without an explicit contract
amendment. 5C must not change product behavior or indexability.** Each PR must leave all
prior-stage tests green.

**Not in this stage:** see §12 for the explicit boundary. No live provider, email, payment,
phone, LLM or production deployment is claimed anywhere in this plan.

---

## 1. Verified current state and gate assessment

### 1.1 Facts in this worktree

Verified at plan time against the repository, not copied from older status prose:

- **Clean base.** `feat/mvp-phase5` is based on merged Stage 4B `e53d6bd` plus the Stage 4
  close docs commit `ce65780`. Only this plan is added by the planning task. The primary
  checkout `/Users/q/Insteadly` is not read or modified. The migration directory contains
  `0001_orders.sql`, `0002_users.sql`, `0004_firebase_identity.sql`,
  `0005_directory_call_cards.sql`, `0006_purchases_credits.sql`,
  `0007_call_requests_scheduling.sql`, `0008_transcript_segments.sql`. **Version 3 is absent
  and stays absent.** Postgres tests assert the exact set `[1 2 4 5 6 7 8]` and explicitly
  check the version-3 gap.
- **Notifications are legacy-Order-only.** `internal/core/notify` subscribes to the legacy
  order-status hub, sends one best-effort notification for a finished order (in-memory
  dedupe keyed by order/attempts, FIFO-bounded), and has no durable outbox, retry policy,
  lease, delivery state or email adapter. `internal/adapters/notify/log` logs the envelope
  and body length and never contacts a provider; `internal/adapters/notify/webhook` POSTs
  JSON and has **no signature scheme**. The selected channel can be `sms`, and the recipient
  fallback order is user email then patient phone. The fixed summaries are German and
  include practice/doctor/appointment/callback detail in the legacy body. Provider,
  webhook URL/channel and the worker default to off. None of this is wired to call-request
  outcomes or credit lots.
- **Call-request state exists but has no notification seam.** `internal/core/calls` owns
  durable request, candidate, attempt, outcome and appointment state; request status
  `completed` is terminal and carries `outcome`; `cancelled` is the pre-dial owner path.
  `calls.StatusHub` is an in-process status fan-out with no persistence and no outcome
  payload. There is no durable event emitted on completion, no outbox, no notification
  preference, and no email sender for Stage 4 requests.
- **Credit expiry exists but is not scheduled.** `internal/core/credits` has per-purchase
  lots, the append-only ledger and `ExpireDue`/`ExpireDueAs`/`ExpireDueAll`/
  `ExpireDueAllAs`; `cmd/insteadly-credits` exposes operator `expire` and `reconcile`
  commands. The composition root does not run a periodic expiry sweep. There are no
  credit-expiry notifications or reminder events. Reservation/consume/release/expiry
  semantics must not change here.
- **Account deletion is only the Stage 2 boundary.** `POST /api/v1/account/deletion-requests`
  requires an explicit `confirm:true` and a fresh (≤10 minute) Firebase ID token for the
  same UID, creates the durable request, deletes the Firebase identity, then scrubs identity
  fields (unique `.invalid` tombstone email), revokes sessions and returns `202`. Provider
  failure keeps the session so the request can be retried. `docs/identity.md` states that
  orders/calls/transcripts remain linked by internal user ID for Phase 4, and deletion
  cannot be cancelled. There is **no export**, no data-deletion job, no proof/status beyond
  the request row, and no retention policy. Deleting a user's call/request rows is
  currently blocked by `ON DELETE RESTRICT` references from credit reservations, ledger
  entries, transcripts and attempts.
- **Retention is only a read boundary.** Transcript segments carry
  `retention_expires_at` computed from the reviewed `INSTEADLY_CALL_TRANSCRIPT_RETENTION`
  and are read-filtered; no job deletes expired rows. Call/request/appointment/notification
  retention, financial/legal holds, deletion proof and scheduled cleanup do not exist.
- **Support/admin and access audit do not exist.** There is no support route, staff role,
  grant, audit table or operator audit view. Operator-only CLIs exist for directory import,
  credits and the call dialing switch (`cmd/insteadly-directory-import`,
  `cmd/insteadly-credits`, `cmd/insteadly-calls`); they take a self-declared `-actor` and
  `-reason` and write their own state/audit fields. No general operator authentication
  model is in the repo.
- **Kill switch exists.** `call_control` is a durable singleton
  (`dialing_enabled`, `cancel_active`, `actor`, `reason`, updated_at) managed only by
  `cmd/insteadly-calls` (`status`, `enable`, `disable`, `cancel-active`), not an HTTP
  admin surface. Absence means dialing disabled. This is the incident switch and is reused.
- **Rate limits are partial.** Call caps/maxima/quiet hours and credit spend caps are
  durable scheduling/credit controls. The intake assistant has an in-process per-user hourly
  limit and process-wide concurrency bound (deliberately single-process; distributed limits
  are a gate). There is no general HTTP rate limiter, no login/checkout/export/support
  limiter and no per-user abuse restriction.
- **Logs exist; metrics/alerts/backups do not.** The process uses `log/slog` text/JSON with
  request IDs on HTTP logs. No metrics registry/endpoint, alert definitions, backup/restore
  script, restore drill or ops runbook exists in the repo. Production deployment, secret
  store, data region, monitoring and backup storage are open owner gates.
- **Web/account surfaces.** The SPA serves `/app/` and the legacy `/dashboard`/`/orders`
  paths, all noindex. It has account/consents/deletion UI and `/app/requests`,
  `/app/call-cards`, `/app/search`, `/app/credits`; it has **no notification centre or
  preferences, no appointments page, no support view and no export action**. The
  authenticated dashboard surface is the Stage 1 `/app/` landing plus Stage 2/3/4 routes;
  the old `/dashboard` screen is still the legacy Order form/dashboard. `/app/requests`
  shows request status, outcomes, cancellation and the owner transcript view.
- **SEO foundation is Stage 1 only.** The Go SSR public site publishes reviewed English
  `home`, `how-it-works`, `pricing`, `markets` and `safety`, with reviewed+allowlisted+
  origin/host gating, hreflang/x-default, host-root robots, per-locale sitemap and truthful
  JSON-LD. `help`, `about` and the legal pages remain `reviewed:false`, noindex and outside
  sitemaps; only `en` is in the reviewed locale registry. GA4 is configured off by default
  and refused until privacy/cookie pages are reviewed. There is no Search Console/Bing
  verification, sitemap submission, prompt panel, referral/crawler-log measurement or
  reviewed-locale launch checklist.
- **Tests/tooling.** `make verify` (gofmt/vet/race/dependency guard/Node-free build),
  `make test-postgres` (Docker/testcontainers), web Vitest/typecheck/build and
  `make web-e2e` (embedded binary + Playwright/axe, loopback-only) exist. The browser
  fixture server is test-only and composes fake identity/legal/directory/catalogue/session
  state, a fixed clock, fake Stripe and a fake call runner. Its browser journeys already
  cover auth/account, call cards, requests, transcript, credits, consent/GA4 fixture,
  accessibility/mobile/RTL and public content. It is loopback-only and makes no live
  provider calls.
- **Dependencies.** No email library or metrics/alerting client is present. This stage needs
  no new Go dependency: the email port, metrics text exposition and rate limiter are small
  in-repo code; backups use the existing Postgres image/tooling in tests and standard
  `pg_dump`/`pg_restore` in the runbook.

### 1.2 Gate register (nothing here is closed by this plan)

| Gate / input | Status now | Missing / owner | Stage 5 treatment |
|---|---|---|---|
| **Live email provider, sender domain, SPF/DKIM/DMARC, DPA** | **OPEN** — no email adapter/domain/provider; only the legacy webhook/log notifier exists | Owner/ops/provider/counsel | The email port, outbox, templates, retries and bounce handling are built and tested with a test-only fake plus a no-network `log` sender. No real provider adapter/credential/domain is selected or called. Enabling email remains an owner gate. |
| **Notification/lifecycle legal basis, policy defaults, consent wording** | **OPEN** — no reviewed notification policy or email consent terms | Owner/counsel | Policy values/defaults are an owner-supplied reviewed file, not hard-coded. No policy file is committed. Enabling requires the reviewed file; no recipient/provider is configured. |
| **Support/admin credentials, staff allowlist and operating model** | **OPEN** — no staff accounts, allowlist, IdP flow or production admin credential | Owner/ops/security | Staff use the existing Firebase account/session plus a DB allowlist and a just-in-time grant created by another privacy admin. Production allowlist/staff accounts/grant operators and admin credentials remain owner gates. No live staff account is in the repo. |
| **Legal/privacy: retention schedule, financial/legal holds, export scope, support audit retention** | **OPEN** — no retention schedule or reviewed policy; no decision on export inclusion of support-audit/third-party speech | Owner/counsel/DPO | Retention policy is owner/counsel-supplied and required before jobs run. No legal period is encoded in the repo. Financial records are retained in this stage; support audit is retained and append-only. Export content questions remain flagged. |
| **Production deployment, data region, secret store, backups/restore, monitoring/alerting/on-call** | **OPEN** | Owner/ops | Scripts/runbooks and a local/test restore drill only. No production deployment, secret store, backup target, alert route or restore claim. Metrics listener defaults off/loopback. |
| **Search Console, Bing, GA4 property/privacy, crawler/CDN/WAF logs, prompt baseline** | **OPEN** — no verification, submission, baseline or production crawler log evidence | Owner/content/ops | 5C provides tests, owner steps and a prompt/measurement template. No live Search Console/Bing/GA4/crawler call is made; no ranking/citation guarantee. |
| **Content/legal review for Help/About/legal pages and reviewed locales** | **OPEN** — those pages are drafts/noindex; only English reviewed | Owner/counsel/content reviewer | No new public content or locale is authored. Only reviewed pages remain indexable; tests lock the boundary. Additional locales require the documented review gate. |
| **Existing Stage 3/4 gates: real-phone/telephony, directory/licensing, AI-provider health-data approval, live translation provider** | **OPEN** — code/tests/fakes only (Stage 3/4 evidence separate) | Owner/provider/counsel | No change to call/transcript/provider behavior. Notification/support/retention work uses only committed state and synthetic fixtures. |
| **Payment live/tax/refund/dispute/receipts, credit/refund terms** | **OPEN/PARTIAL** — Stage 3B test purchase/refund evidence exists; dispute unrun; terms open | Owner/counsel/Stripe | No payment path change. Existing credit expiry semantics are reused; notifications/support may inspect existing records only. No live Stripe call. |
| **Pilot cohort/invite mechanism and success-metric owners** | **OPEN** — no cohort/invite mechanism defined | Owner | 5C defines an owner-operated checklist and metric definitions; it does not add a self-service invite/cohort system. |
| **Production admin credentials, staff accounts and backup retention** | **OPEN** | Owner | Explicitly stays an owner gate; no credential is created or tested live. |

**No fake gate.** Merging 5A/5B/5C with tests green is **not** a pilot launch or a Stage 5
exit. "Code complete" is not an exit. See §10 and §11.

---

## 2. Architecture and decisions

### 2.1 Shape

Extend the existing Go hexagon and React SPA; add no second backend and no rewrite:

```
/app notifications, appointments, support (staff), account export (noindex)
        │ HTTPS JSON, same-origin HttpOnly session, fresh-token reauth for export/delete
        ▼
internal/httpapi (owner-scoped; staff allowlist + JIT grants; rate-limit middleware)
        ▼
internal/core
  ├─ notifications   event sweep, preferences, outbox, email worker, in-app read model
  ├─ support         staff authz, JIT grants, audited read views
  ├─ dataprivacy     retention policy, holds, retention/deletion jobs, export
  ├─ calls           existing scheduling/outcome/appointment state; read by sweeps only
  ├─ credits         existing lots/ledger/expiry; read by sweeps only
  └─ transcript      existing owner-only transcript; retention read filter preserved
        ▼
ports + adapters
  ├─ storage/local, storage/postgres   (migrations 0009, 0010, 0011)
  ├─ email/{fake,log}                  (fake is test-only; no live provider)
  ├─ legacy notify/{log,webhook}       (unchanged, Order-only)
  └─ httpapi/observability             (metrics listener; no new dependency)
workers (composition root, single-process with durable claims/leases):
  notification dispatcher + email worker; credit-expiry sweep; retention; account deletion
operator commands: insteadly-support, insteadly-retention, insteadly-notify,
  insteadly-preflight; existing insteadly-calls, insteadly-credits, insteadly-directory-import
```

The Stage 4 call/credit/transcript control flow, ports and persisted semantics are **not**
rewritten. Stage 5 reads committed state for notifications and adds additive tables/jobs.
The legacy Order flow, legacy notify worker, legacy payment path and legacy scheduler stay
unchanged.

### 2.2 Decisions

| ID | Decision | Rationale |
|---|---|---|
| **5A-1** | Keep `internal/core/notify` Order-only and unchanged. Add a separate durable notification module for Stage 4 call requests and credit lots. No SMS/WhatsApp and no reuse of the patient-phone fallback. | Avoids changing prototype notification behavior or sending health-adjacent SMS; the Stage 5 model needs durable idempotency and preferences the legacy worker does not have. |
| **5A-2** | Notification events are derived by idempotent **sweeps over committed source state**, not by changing call/credit transactions. A unique `dedupe_key` plus a durable source watermark prevents duplicates and historical backfill. | Keeps Stage 4 scheduling/credit semantics untouched; sweep-after-commit is crash-safe (the committed source is re-read), and exactness comes from immutable terminal state plus unique keys. |
| **5A-3** | Exact event set: one `call_outcome` per call request that reaches terminal `completed` (booked/callback-needs/failed/aborted), except owner-initiated consumer/cancel outcomes; one `credit_expired` per expired lot and, when configured, one `credit_expiring` reminder per lot/expiry. No speculative scheduled/attempt/in-flight events. | Matches the requested scope and avoids retry noise; the user already sees request state. Pre-dial owner cancel and completion-by-owner-cancel do not surprise-notify. |
| **5A-4** | Per-category/channel preferences (`call_outcomes`, `credit_expiry`; email/in-app) with defaults and reminder lead loaded from an **owner-reviewed policy file**. Policy version is required when notifications are enabled; no period/default is hard-coded in code. | Responds to consent/preferences without inventing legal basis or defaults. The policy file is the reviewable owner control. |
| **5A-5** | Email is provider-gated and off: only `log` and a test-only `fake` sender exist in this stage. Content is fixed, generic and free of health/card/transcript/practice/doctor/appointment/reason data; no tracking, no IDs in links, no attachments. | Meets no-sensitive-content/no-live-provider constraints. Provider/domain/SPF/DKIM remain an owner gate. |
| **5A-6** | Email delivery is durable at-least-once with a per-message idempotency key, bounded retries/backoff, lease/claim and terminal state. Bounce/complaint suppresses future sends by keyed recipient hash; feedback is an internal service call, not a live provider webhook in this stage. | Retries must not duplicate user notices; suppression must work without storing raw bounced addresses; real provider idempotency/feedback is part of the open provider gate. |
| **5A-7** | Credit-expiry notifications are tied to the **actual ledger expiry** materialized by the existing `ExpireDue*` primitives; wire a periodic expiry sweep (off by default) and an idempotent reminder sweep. The expiry rules themselves are unchanged. | "Credit-expiry events must be exact": a notice is derived only from an actual expiry/ledger fact, and a reminder only for a lot with available credits at the reviewed lead time. |
| **5A-8** | Support is staff-authenticated through the existing Firebase account/session plus a DB staff allowlist; **no standing content access**. A privacy admin creates a scoped, expiring grant for a *different* staff actor for one subject and scope (metadata/transcript/credits). No free-text user search; reads are GET-only, owner-observable and audited in the same transaction/atomic write. | Least privilege, no broad standing access and no health-data browsing. The production staff/credential/IdP gate remains open. |
| **5A-9** | Operator audit is append-only (insert-only port; Postgres trigger rejects update/delete; local file is append-only). Audit records contain actor/action/subject/outcome/reason codes, never transcript/card text. Audit retention is an open policy gate. | Audit must be trustworthy but must not become another health-data copy. Retention is not invented here. |
| **5A-10** | Dashboard additions use existing owner APIs: `/app/notifications`, its preferences, `/app/appointments` and the staff-only `/app/support`. All are under `/app`, noindex/no-store where applicable; no public route, sitemap, JSON-LD or analytics change. | Completes the Phase 4 visible surfaces without touching the Stage 1 public boundary. |
| **5B-1** | Retention is **fail-closed**: jobs start only with an enabled switch and a complete, versioned owner/counsel policy file. No retention/financial/legal period is hard-coded or committed. A dry-run plan shows counts first. | No destructive defaults and no invented legal periods. |
| **5B-2** | Account deletion extends, not replaces, Stage 2: provider deletion + tombstone + session revocation happen first and are never retried by the new job. A durable data-deletion state machine then cancels/waits for active calls and deletes health data, retaining financial records and proof. Steps are idempotent and cannot be cancelled. | Preserves the existing explicit reauth/confirm flow and provider contract while completing the Phase 4 deletion boundary. Active-call handling avoids racing a live call. |
| **5B-3** | Financial/purchase/credit records are retained in this stage. Migration `0011` detaches credit reservations/ledger from deleted call requests with `ON DELETE SET NULL`, while the tombstoned user row and ledger remain. Financial purge is code-disabled/open. | Respects financial-record retention without inventing a period or destroying reconciliation/idempotency records. |
| **5B-4** | Export is owner-scoped, fresh-reauth + explicit-confirm, generated **synchronously** and streamed as a versioned JSON attachment with no server-side copy. An audit row records format/size/state. No async stored export artifact in this stage. | Avoids a second persistent health-data copy and new encryption/key-management obligations; still auditable and rate-limited. A future stored/async export needs a reviewed storage/encryption gate. |
| **5B-5** | Retention/deletion jobs are in-process workers with durable run/step state, batch bounds and crash recovery; the operator CLI defaults to dry-run and requires explicit apply/actor/reason. Active legal/financial holds block the affected class; deletion remains pending until resolved. | No silent destructive action; recovery/idempotency; proof without content. |
| **5B-6** | Operations: a separate loopback-only metrics listener (default off) with fixed low-cardinality labels; existing structured logs extended and redacted; alert rules documented/configurable, not deployed; in-process HTTP rate limits (default off) over existing durable call/credit caps; audited per-user call/checkout restrictions; existing durable kill switch reused. | Minimal pilot-operable surface without a live monitoring/infra dependency or sensitive labels. Distributed limits/proxy trust/production monitoring stay gates. |
| **5B-7** | Backup/restore is a reviewed script/runbook plus a local/test container restore drill. Restore refuses a non-empty target without explicit confirmation; scripts read the DSN from the environment and never print it. Production backup storage/encryption/offsite/restore is an owner gate. | Proves the procedure works without claiming production backup readiness or handling production secrets. |
| **5C-1** | No new public pages, locales or indexability changes. Reuse the Stage 1 reviewed pages/sitemaps/robots/JSON-LD and add tests that keep private/new routes out; add reviewed-locale readiness and measurement runbooks. | Preserves Stage 1 boundaries; content/legal review and external verification remain owner gates. |
| **5C-2** | SEO/LLM measurement is an owner-run baseline (Search Console/Bing/GA4/crawler logs/prompt panel) with no ranking/citation promise. Baseline is recorded even when zero; genuine review is required before indexing new content/locales. | Measurement, not guarantees; avoids thin/unreviewed content. |
| **5C-3** | Pilot readiness is a preflight command plus an exact local end-to-end checklist and live-gate sign-off list. The plan does not claim pilot/production launch; live gates and sign-off owners remain explicit. | Separates code-complete from launch and prevents accidental gate closure. |

**Rejected alternatives:** rewriting the legacy notify worker or using it for Stage 4 health
events; SMS/WhatsApp; transacting notification rows inside call/credit finalization (more
risk to Stage 4 semantics); a real email provider/credential now; embedding health/card/
transcript content in email or logs; broad admin search/standing support access; an HTTP
support write/admin portal; invented retention/consent/financial periods; deleting
purchase/ledger rows or breaking financial read/reconciliation for deletion; async stored
export artifacts without a storage/encryption decision; a new external monitoring/queue
dependency; altering Stage 1 public pages/locales or adding content farms; and claiming any
live gate from a fake/loopback test.

---

## 3. 5A contracts

### 3.1 Domain additions

New domain file(s) under `internal/core/domain` (no adapter imports):

- **`NotificationKind`**: `call_outcome`, `credit_expiring`, `credit_expired`.
- **`NotificationOutcome`** (safe category, call outcome only): `booked`,
  `callback_needed`, `failed`, `aborted`. Never detail/fail text, practice/doctor names,
  card fields, appointment times or transcript.
- **`NotificationSubjectType`**: `call_request`, `credit_lot`. Subject IDs are internal IDs.
- **`NotificationEvent`**: id, user_id, kind, subject_type, subject_id, safe outcome
  (call only), credit expiry instant (credit only), occurred_at, created_at, unique
  dedupe_key. No free-text payload. The dedupe keys are exact and fixed:
  `call_outcome:<request_id>`, `credit_expired:<lot_id>`,
  `credit_expiring:<lot_id>:<expires_at_unix>`.
- **`NotificationPreference`**: user_id, locale, four booleans for
  `call_outcomes.email`, `call_outcomes.in_app`, `credit_expiry.email`,
  `credit_expiry.in_app`, updated_at. Absence of a row means the current reviewed policy
  defaults; a saved row stores all values.
- **`InAppNotification`**: id, event_id (unique), user_id, kind, safe outcome, subject
  type/id, credit expiry instant, created_at, read_at. Read projection is owner-scoped.
- **`EmailOutboxItem`**: id, event_id (unique), user_id, kind, state
  (`pending|sending|retry|sent|failed|suppressed|cancelled`), attempts, next_attempt_at,
  lease_owner/lease_until, last_error_class, provider_message_id, keyed recipient hash,
  created_at, updated_at, sent_at. The recipient address is **not** stored; it is resolved
  at send time and only its keyed hash is kept for feedback/suppression mapping.
- **`EmailSuppression`**: keyed recipient hash, reason (`bounce|complaint`), source,
  created_at. No raw email address.
- **`NotificationFact`** read models for sweeps: call outcome fact (request id, user id,
  completed_at, outcome kind, abort source), credit expiry fact (lot id, user id,
  expires_at, expired credits), and credit reminder fact (lot id, user id, expires_at,
  available credits). Facts contain no card/transcript/practice text.

### 3.2 Ports

- **`ports.EmailSender`** — `Send(ctx, EmailMessage) (providerMessageID, error)`.
  `EmailMessage` carries idempotency key, recipient, fixed subject, and text/optional HTML
  body from a server template. Errors expose safe retry/permanent classification; no
  provider body, recipient or content is included in error strings. The test-only fake and
  `log` sender implement it; production composition wires only `log` or nothing.
- **`ports.NotificationStore`** — atomic `EnqueueEvent(event, channels)` (unique dedupe key;
  creates in-app rows and email outbox rows in the same store transaction; repeated calls
  are no-ops); preference read/save; owner in-app list/mark-read; email claim (lease),
  mark sent/retry/failed/suppressed/cancelled, find by provider message ID; suppression
  check/record; source watermark read/advance (under the dispatcher's claim); read-only
  status counts for operator commands/preflight. It has no API for content text.
- **`ports.NotificationSource`** — read-only sweeps after a watermark: completed call
  outcome facts, expired-credit facts, lots approaching expiry with available credits.
  Implementations are the same storage adapters; no legacy Order reads/writes.
- **`ports.NotificationPolicyLoader`** (or a core loader) produces the validated policy:
  version, defaults, reminder lead. Missing/invalid/unknown version disables startup when
  notifications are enabled. No policy file is committed; tests use a synthetic fixture
  explicitly marked test-only.
- Existing `ports.Notifier` and the legacy worker are unchanged and are not used for these
  events.

### 3.3 Worker and delivery contract

- **Composition:** `app.New` builds and starts the notification dispatcher/worker only when
  `notifications.enabled` and a valid policy are present. Graceful `Close` cancels in-flight
  sends and releases leases. The legacy notify worker remains independent and unchanged.
- **Dispatcher:** claims a singleton source lease; scans call outcome and expired-credit
  facts after each source's `(occurred_at, id)` cursor; materializes a `NotificationEvent`
  and the enabled channel rows atomically; advances the cursor only after the transaction
  commits. Insert conflicts mean another pass already handled the fact and are ignored.
  The initial cursor prevents notifying historical terminal requests/lots on first enable;
  a bounded operator backfill is not in this stage. Reminder eligibility is a separate
  keyed scan over lots that are **still future-expiring** inside the reviewed lead with
  available credits and no reminder event for that lot/expiry; it cannot resurrect expired
  lots or backfill old lots.
- **Exactness:** request `completed` state and its outcome/abort source are terminal and
  immutable. One request produces at most one `call_outcome` event. Events are not created
  for pre-dial `cancelled`, and completed outcomes whose trusted abort source is the owner's
  `consumer` cancellation are suppressed (the user initiated it). Failed retry attempts are
  not events. An event row is still recorded (with no channel rows) when preferences or
  provider settings suppress all channels, so a later preference change does not replay it.
- **Credit expiry:** periodic `ExpireDueAll` runs only when its interval is configured;
  it uses the existing expiry rules. `credit_expired` is derived from the resulting ledger
  expiry fact once per lot/expiry. A `credit_expiring` reminder is emitted only when the
  reviewed policy supplies a positive lead, the lot has available credits at that scan, and
  it has not been emitted for that lot/expiry. If the expiry sweep is not configured, no
  expiry/reminder is claimed. Wiring this loop does not change reservation or consume
  semantics.
- **Email worker:** claims due `pending|retry` rows with a lease; re-checks user active
  status, verified email, preference and suppression before send; marks `sending`; sends
  with timeout and a stable idempotency key; marks `sent` with provider message ID or
  schedules retry/terminal failure using a safe error class. Max attempts (5), exponential
  backoff (starting at 1 minute, capped at 6 hours) and lease duration (1 minute) are core
  defaults; tests override the clock. A crash after provider acceptance leaves the row
  retryable with the same idempotency key; the provider/fake must dedupe. No email is sent
  to an unverified or deleted account; a delete/cancel preference removes queued rows.
- **Bounce/complaint handling:** an internal `ApplyEmailFeedback(providerMessageID, type)`
  maps the sent row, uses its stored keyed recipient hash (HMAC with the required server
  secret), records a recipient suppression and cancels/suppresses pending sends for that
  hash. No live provider feedback webhook is added. The future provider adapter must map
  its signed feedback to this method; that mapping and the real provider are an open gate.
- **In-app:** event creation inserts the owner read-model row atomically; there is no
  delivery worker. Read state is owner-scoped and idempotent. Notifications are not a second
  transcript/card store.
- **Logging:** safe fields only (kind, state, ids, counts, error class); no recipient,
  subject/body, transcript/card/reason, or provider payload. Tests capture logs with
  synthetic sentinel values and assert absence.

### 3.4 Migration `0009_notifications.sql` (5A)

Additive, depends on 0008, no seeds, no secrets/card/transcript text, **no version 3**:

- `notification_events`: text id PK; user_id FK; kind/subject/outcome checks; subject_id;
  `dedupe_key` unique not null; optional credit expiry instant; occurred_at/created_at;
  indexes for scan/owner.
- `notification_preferences`: user_id PK FK; locale text; the four channel booleans;
  updated_at. No default policy values in SQL.
- `in_app_notifications`: text id PK; event_id unique FK; user_id FK; kind/outcome/subject
  fields; credit expiry; created_at/read_at; owner read index. No content payload.
- `notification_email_outbox`: text id PK; event_id unique FK; user_id FK; kind; state
  check; attempts/next_attempt_at/lease fields; last_error_class; provider_message_id;
  keyed recipient hash (empty until send); timestamps; state/due index. Unique event→email.
  No raw recipient address.
- `email_suppressions`: keyed recipient hash PK; reason check; source; created_at. No raw
  address.
- `notification_source_state`: source PK; watermark_at; watermark_id (tie-break);
  updated_at. Scans use the `(occurred_at, id)` cursor. No row is seeded; first enable
  initializes it to the enable time.
- Add scan indexes on existing committed source tables only (e.g. terminal
  `call_requests(completed_at, id)`, `credit_ledger_entries(kind, created_at)`); no changes
  to existing columns/constraints.

### 3.5 Migration `0010_support_audit.sql` (5A)

Additive, depends on 0009:

- `support_operators`: user_id PK FK users; role check (`support_agent`, `privacy_admin`);
  status (`active`, `revoked`); created_at/created_by; revoked_at/revoked_by. Only owner/
  privacy-admin CLI writes.
- `support_access_grants`: id PK; operator_user_id FK; subject_type check
  (`call_request`, `purchase`, `credit_lot`); subject_id text; scope check (`metadata`,
  `transcript`, `credits`); ticket_ref/reason fields; created_by_user_id; created_at;
  expires_at; revoked_at/revoked_by; indexes. No unique constraint that would prevent a
  regrant after revocation; active selection is by `revoked_at IS NULL AND expires_at > now`.
- `operator_audit_events`: id PK; occurred_at; actor_kind/actor_user_id/actor_role;
  action; subject_type/subject_id; grant_id; request_id (correlation); outcome; reason_code;
  metadata jsonb (safe scalar/count keys only, validated by core); indexes. **No FK to
  subjects or users** so audit survives account deletion. Postgres trigger rejects UPDATE
  and DELETE (no bypass path in this stage); storage port is insert/list only. Local store
  is append-only. No audit content value may contain card/transcript/request free text.

### 3.6 HTTP contracts (5A)

All routes use the existing fail-closed session middleware; owner routes are no-store;
support routes additionally require an active staff allowlist entry. Cross-user/subject
mismatches are 404. No route is public.

| Route | Auth / body | Contract |
|---|---|---|
| `GET /api/v1/notifications?limit=&cursor=` | owner session | Newest-first owner in-app notifications; safe fields only (id, kind, safe outcome, subject type/id, credit expiry where applicable, created_at, read_at). No card/transcript text. |
| `POST /api/v1/notifications/{id}/read` | owner session | Marks read; idempotent; 404 for other users/unknown; no-store. |
| `GET /api/v1/account/notification-preferences` | owner session | Effective preferences (policy defaults + saved row), locale and whether email delivery is available. Never returns provider/secret configuration. |
| `PUT /api/v1/account/notification-preferences` | owner session; strict JSON | Updates the four booleans and reviewed locale; validates reviewed locale (fallback/default policy otherwise); no-store; idempotent. |
| `GET /api/v1/support/me` | staff session | Current role and active grant summary only; 404 when support is disabled or not staff. |
| `GET /api/v1/support/grants` | staff session | The caller's own active/expired grants (subject/scope/expiry), no other operator's grants. |
| `GET /api/v1/support/call-requests/{id}` | staff + active grant (`call_request` metadata or transcript) | Minimal diagnostic projection: request status, safe outcome category/abort source, timestamps, attempt statuses, credit reservation/lot state, transcript segment count/translation state. **No card fields, patient/reason/preferences, practice/doctor names, transcript text or notification bodies.** |
| `GET /api/v1/support/call-requests/{id}/transcript` | staff + active `transcript` grant | Owner-equivalent segment text/translation state for the granted request; explicit read; no-store; audited. No transcript text in URLs/logs. |
| `GET /api/v1/support/purchases/{id}` | staff + active `credits` grant | Purchase/credit metadata, amounts/tax/refund/dispute status, lots/reservations/ledger summary and receipt reference; no card data, Stripe secret or raw provider payload. |
| `GET /api/v1/support/credit-lots/{id}` | staff + active `credits` grant | Credit-lot/grant metadata, expiry, available/consumed credits and audited ledger summary for a purchase or operator/pilot grant; no user PII beyond the granted subject. |
| `GET /api/v1/support/audit?limit=&cursor=` | active `privacy_admin` only | Append-only audit list (safe metadata only); reading it is itself audited. No free-text search. |

- Every allowed read inserts its audit row before/with returning data; if the audit write
  fails, the read fails (503) and no content is returned. Denied authenticated attempts
  record a denial row (subject ID if supplied). Unauthenticated attempts do not create
  audit rows.
- No HTTP support write routes. Grants, staff roles, holds, restrictions and credit
  adjustments stay operator-CLI actions. Support routes are read-only and return
  `Cache-Control: no-store`/`X-Content-Type-Options: nosniff`.
- Support UI is the staff-only `/app/support` read view. It has no search-by-name/email, no
  bulk export, no localStorage/analytics writes and no automatic transcript fetch; the
  operator must open a specific grant/subject and explicitly view transcript text.
- `GET /api/v1/notifications` and preferences are owner-only; the support path cannot be
  used as a general user list/search.

### 3.7 Configuration (5A)

Strict `INSTEADLY_` environment additions (validated; secrets never logged):

| Env | Default | Rule |
|---|---|---|
| `INSTEADLY_NOTIFICATIONS_ENABLED` | `false` | Starts the Stage 5 dispatcher/email worker. Requires a valid policy file. Contract/tests only; no live send. |
| `INSTEADLY_NOTIFICATIONS_POLICY_FILE` | empty | Path to the owner-reviewed notification policy JSON. Required when enabled. No policy file is committed. |
| `INSTEADLY_NOTIFICATIONS_TICK` | `30s` | Dispatcher/worker tick; bounded. |
| `INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER` | `off` | Only `off` or `log` in this stage. A `fake` sender exists only via test composition and is never config-selectable. |
| `INSTEADLY_NOTIFICATIONS_EMAIL_FROM` | empty | Required when the email provider is enabled; validated address; owner-supplied, non-secret. |
| `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY` | empty | **Secret**; required for bounce/suppression hashing when email is enabled. Production secret store gate. |
| `INSTEADLY_CREDIT_EXPIRY_INTERVAL` | `0` (off) | Wires periodic `ExpireDueAll`; must be positive to claim expiry/reminders. |
| `INSTEADLY_SUPPORT_ENABLED` | `false` | Enables support routes/UI. Requires Firebase auth mode; staff allowlist is DB state. |
| `INSTEADLY_SUPPORT_MAX_GRANT_TTL` | `1h` | Hard grant TTL ceiling (bounded; not a legal period). A privacy admin can grant less, never more. |

Policy JSON (owner-supplied) shape: `version`; `defaults` for each category/channel;
`credit_expiry_reminder_lead` (ISO-8601 duration, optional; absent/zero = no reminder).
Defaults are not hard-coded in code or SQL. When notifications are enabled without a valid
policy/version, startup fails closed. Email provider/from/hash key and a matching
`INSTEADLY_PUBLIC_SITE_ORIGIN` (for generic app links) are required before email is enabled;
no real provider is available in this stage.

### 3.8 UI (5A)

- `/app/notifications`: owner list, unread/read state, mark-read; preferences toggles for
  both categories/channels and a reviewed-locale selector; clear state when email delivery
  is not enabled. No health detail beyond safe outcome category/link; clicking a call
  notification links to `/app/requests/{id}`, a credit notification to `/app/credits`.
- `/app/appointments`: owner read-only upcoming/all appointments from the existing
  `GET /api/v1/appointments` API; shows practice/doctor/time zone/status that the API
  already exposes; no new appointment semantics. This closes the missing visible
  appointment surface without a new backend.
- `/app/support`: staff-only, noindex, minimal metadata/credit read; explicit transcript
  action; grant/role errors are safe. Normal accounts get a safe not-found/unavailable
  view, never a staff-list leak.
- Topbar/navigation links on app routes; existing `/app` routes remain noindex. No legacy
  `/dashboard` redesign in this stage. UI handles loading/empty/error states, keyboard,
  mobile, RTL-ready logical CSS and screen-reader labels; tests cover denial/empty/read
  state and no localStorage/analytics content.

### 3.9 Operator commands (5A)

- `cmd/insteadly-support`: `operator add|revoke`, `grant create|revoke|list` (privacy
  admin; no self-grant; requires actor/reason/ticket/expiry ≤ ceiling; no raw health data
  in output). `restrict`/`release` are added in 5B. Operator CLI identity is the
  owner-controlled production host/DB access plus the allowlisted actor; the repo does not
  provide production admin authentication (open gate). HTTP support access uses real
  Firebase staff sessions.
- `cmd/insteadly-notify`: `status` (counts/oldest by state, no recipients/body) and
  `cancel --user <id>` (actor/reason, owner-scoped) for incident/support containment. No
  send-to-arbitrary-address command.

---

## 4. 5B contracts

### 4.1 Data classes and retention

No period below is a number in code or the repo. Places marked "policy" require the
owner/counsel-reviewed file; places marked "existing reviewed config" reuse an existing
gate; places marked "retained" are not purged in this stage.

| Class | Records | Clock / trigger | Period source | Holds and behaviour |
|---|---|---|---|---|
| **Identity/session** | `sessions`, `identity_token_uses` | expiry | delete once expired (operational) | Account deletion already revokes sessions; identity provider deletion remains Stage 2. |
| **Transcript** | `transcript_segments` | `retention_expires_at` | existing reviewed transcript retention config; read filter stays | Job deletes expired rows; legal hold can block. Account deletion deletes all segments (subject to a hold). No audio exists. |
| **Call health** | `call_cards`, `call_requests`, candidates, request consents, attempts, outcomes and appointments | terminal/completed/cancelled/created as recorded | policy | Job deletes after period; legal hold blocks; deleting a request detaches financial references (§4.3). Account deletion deletes all. |
| **Notifications** | `notification_events`, in-app rows, preferences, email outbox | created_at | policy | Job deletes after period; account deletion deletes and cancels queued email. No health text is stored. |
| **Email suppressions** | `email_suppressions` (keyed hash only) | created_at | policy | Retained on account deletion (no raw address); legal hold applies. |
| **Legal acceptances** | `legal_acceptances` | accepted_at | policy (period and account-deletion retain/delete choice must be explicit) | Legal/account-deletion decision is owner/counsel supplied; no default. |
| **Data-rights records** | export event rows, deletion request/steps | completed_at/updated_at | policy | No content; deletion proof is retained while the request exists; holds can block. |
| **Support audit** | `operator_audit_events` | occurred_at | retained in this stage (retention period is an open policy gate) | Append-only; never deleted by the account-deletion job or by user request. |
| **Financial** | `purchases`, `credit_lots`, `credit_reservations`, `credit_ledger_entries`, `processed_stripe_events` | created/paid/refunded | financial hold; **purge disabled** in this stage | Retained under financial retention; account deletion keeps them and detaches request references; `processed_stripe_events` fence stays for replay safety. |
| **Users** | tombstoned `users` row | — | retained | Never hard-deleted (FK/anchor); email/phone are already tombstones/empty. |
| **Directory/system** | directory/import tables, `call_control` | — | out of user-retention jobs | Not user personal data; unchanged. Studio/ops retention decision is separate. |

Policy file shape (owner-supplied, versioned, non-secret config path). Exact keys; no
numeric/legal value is committed here:

```json
{
  "version": "<owner-reviewed-version>",
  "retention": {
    "transcript_segments": {"mode": "record_expiry"},
    "call_health": {"period": "<reviewed ISO-8601 duration>"},
    "notifications": {"period": "<reviewed ISO-8601 duration>"},
    "email_suppressions": {"period": "<reviewed ISO-8601 duration>"},
    "legal_acceptances": {
      "period": "<reviewed ISO-8601 duration>",
      "on_account_deletion": "retain|delete"
    },
    "data_rights_records": {"period": "<reviewed ISO-8601 duration>"},
    "support_audit": {"retain": true},
    "financial_records": {"purge": false}
  }
}
```

Missing/unknown keys, a missing version, an unknown mode or a financial purge request fail
validation/startup. `transcript_segments` keeps the existing reviewed transcript-retention
clock (`retention_expires_at`); it does not get a second period. Test fixtures use clearly
synthetic values; they are not a default and must not be copied as production policy.

- **Holds:** `retention_holds` rows have user, data class (or `*`), reason code, ticket/
  actor, placed_at, optional expires_at, released_at/by. Active holds block the affected
  class for both scheduled retention and account deletion; the job records the blocked
  class and remains pending. No hold is created automatically except the financial class
  rule above. Hold management is operator CLI (privacy admin, actor/reason).
- **No destructive default:** retention workers do nothing unless enabled with a valid
  policy; CLI `plan` is read-only; `run` requires explicit apply; deletion is only initiated
  by the user's existing explicit confirmed request; transaction batches are bounded and
  recoverable. A failed/held class never silently deletes other classes out of order.

### 4.2 Account deletion and proof

- **Stage 2 remains the entry point:** `POST /api/v1/account/deletion-requests` keeps its
  fresh-ID-token + `confirm:true` contract, provider deletion-first order, tombstone, session
  revocation and irreversibility. The response remains `202 {deletion:{status:"requested"}}`.
- **Durable job:** after `identity_deleted_at` exists, the data-deletion worker claims the
  request (idempotent state: pending/running/completed/blocked; attempts/last error class/
  policy version). It never calls the identity provider. If provider deletion failed, the
  request is not picked up (the Stage 2 retry path still owns that).
- **Live-call interaction:** before deleting call data, the worker cancels any non-terminal
  requests/active attempts for the user through the existing call cancellation semantics
  (pre-dial release; in-flight consumer cancellation, with existing credit consequences) and
  waits until no active attempt remains. It never deletes data under a live call. No call
  is placed for a deleted account. It does not use new call-engine rules. The worker depends
  on a narrow `ports.AccountDeletionCalls` port (implemented by the existing calls service
  as an additive user-wide helper over its existing owner-cancel/mark-cancel-requested
  operations): `CancelForDeletion(ctx, userID)` and `ActiveAttempts(ctx, userID)`. No engine,
  runner or scheduler interface changes.
- **Classes:** delete transcript, call-health and notification/preferences/queued-email;
  data-rights records follow their policy (they contain no content); retain financial,
  tombstoned user, deletion proof and support audit. Legal acceptance deletion/retention
  follows the explicit policy choice. Cancel pending email before deletion and deny new
  sends for tombstoned accounts.
- **Proof:** per-class step rows record rows deleted/retained and state; no deleted content,
  hashes of content, email/phone or provider payloads. Completion is recorded only when no
  required class remains blocked. Retries are idempotent; a crash after a class step is
  safe to replay.
- **Holds:** any active hold blocks the affected class; the request remains uncompleted and
  is visible to operators/support with the blocked class/code (no health content). The user
  cannot access the account after Stage 2, and deletion cannot be cancelled.
- **Export after deletion:** impossible because the account has no session; pending/failed
  export records are handled by the job per policy.

### 4.3 Financial linkage and migration `0011_retention_deletion.sql`

Additive to 0009/0010, depends on 0007/0008, no seeds, no version 3:

- Alter `credit_reservations.request_id` to nullable and change its FK to `call_requests`
  to `ON DELETE SET NULL`; alter `credit_ledger_entries.request_id` FK to `ON DELETE SET
  NULL` (column already nullable). Existing non-null rows and current writes are unchanged.
  This lets a health call request be deleted while purchases/lots/reservations/ledger/
  Stripe-event fences remain for financial retention/reconciliation. Reservation/ledger
  credit semantics are unchanged; only the reference to deleted request becomes null.
- Extend `account_deletion_requests` with data-deletion state/attempts/last error class/
  policy version/data-completed-at and a state index. Existing rows default to pending;
  only rows with `identity_deleted_at` are eligible; rows with no identity deletion remain
  Stage 2 retries.
- Create `account_deletion_steps` (user_id + data_class PK; state; rows_deleted;
  rows_retained; error_class; updated_at) as proof.
- Create `retention_runs` (id; policy_version; started/completed; dry_run; state; counts
  jsonb; error_class; actor/system; timestamps) and `retention_holds` as in §4.1.
- Create `account_data_exports` (id; user_id; format_version; requested/completed; byte
  size; state; error_class; counts jsonb; no content) for the synchronous export audit.
- Create `account_restrictions` (user_id + scope PK; scope `calls|checkout`; reason code/
  ticket; actor; created_at; expires_at; released_at/by) for audited per-user abuse
  containment. No default rows.
- Add retention scan indexes as needed (e.g. transcript retention expiry, request
  completion/terminal timestamps, notification created/state). No old migration is edited.

### 4.4 Export contract

- `POST /api/v1/account/exports` (dedicated account-session middleware) requires strict
  JSON `{confirm:true, id_token:"..."}` with a fresh token for the same UID (reuse Stage 2
  reauth rules) and a configured supported format version. On success it returns the
  versioned JSON attachment (`Content-Type: application/json`, `Content-Disposition:
  attachment; filename=insteadly-export-<timestamp>.json`) with `Cache-Control: no-store`,
  `X-Content-Type-Options: nosniff`; no browser-usable URL contains the data/token. It is
  rate-limited and audited (`account_data_exports`, no content). No server-side copy.
- Content is owner-scoped and built from committed stores: profile/verified contact fields,
  legal acceptances, consents, notification preferences/events/in-app rows, call cards,
  requests/outcomes/candidates/appointments, transcripts (original + translation with
  machine-translation label), purchases/receipt/tax/refund metadata (owner projection),
  credit lots/balance/ledger owner projection and reservations, and support access audit
  **summaries about the user with staff identifiers reduced to role** unless counsel
  requires exclusion. Excluded: secrets/credentials, raw provider payloads, prompts/model
  reasoning/tool internals, other users' data, internal actor/reason ledger fields,
  security logs, directory license content outside the user's records, and any support
  notes that do not exist in this stage. The inclusion of third-party speech in transcripts
  and support-audit summaries is explicitly a legal-review item; the format supports
  excluding them via the reviewed export policy without inventing a legal decision.
- Missing/invalid confirmation or reauth → 400/401/403; pending/deleted account → 401/403;
  oversized export → a safe bounded error (no partial content); store failure → 503. No
  health data in URL, logs, analytics or error text. `GET` is not used for this download.
- UI: an explicit "Download my data" action in the account area using the existing reauth
  panel and a confirmation step; download is removed from localStorage/analytics; the UI
  states that some financial records may be retained where the reviewed policy requires.
  No new legal wording is invented; owner-reviewed copy is required before launch.

### 4.5 Scheduled jobs, holds and operator CLI

- **Workers:** retention scheduler claims a durable run/lease; processes classes in
  dependency order in bounded batches; records per-class counts; crash/restart resumes
  idempotently; stale claims fail closed and are retried. Account-deletion worker runs
  frequently when a policy is configured. Both are single-process-friendly with durable
  state; multi-instance claims use store locks/leases and do not duplicate destructive
  steps.
- **`cmd/insteadly-retention`:** `plan` (dry-run counts by class/user scope; no mutation),
  `run --apply` (operator; actor/reason; respects holds), `hold add|list|release`
  (privacy admin; actor/reason/ticket), `deletion status --user` (safe counts/state only).
  The scheduled worker is enabled by config; manual runs require explicit apply.
- **`cmd/insteadly-support` additions:** `restrict|release` for user call/checkout
  restrictions with actor/reason/expiry; `audit list` (privacy admin). All operator actions
  write append-only audit rows and require an allowlisted authorized actor. No operator
  write path is exposed over HTTP.
- **`cmd/insteadly-credits report`:** read-only, PII-free counts for purchases by status/
  tax/refund/dispute, credit granted/reserved/consumed/expired, lots approaching expiry,
  needs-review and reconciliation mismatch counts; no live provider call unless explicitly
  gated by an operator. Existing reconcile behavior remains.

### 4.6 Operations contracts

- **Config (5B):**
  - `INSTEADLY_RETENTION_ENABLED` (default false), `INSTEADLY_RETENTION_POLICY_FILE`
    (required when enabled; no periods committed), `INSTEADLY_RETENTION_TICK`,
    `INSTEADLY_RETENTION_BATCH`, `INSTEADLY_ACCOUNT_DELETION_TICK`.
  - `INSTEADLY_METRICS_ENABLED` (default false), `INSTEADLY_METRICS_ADDR` (loopback only;
    default `127.0.0.1:9090`; separate listener, no secrets).
  - `INSTEADLY_RATE_LIMITS_ENABLED` (default false to preserve existing behavior/tests),
    `INSTEADLY_RATE_LIMITS_JSON` (per-class overrides; unknown classes fail startup).
  - No live alerting provider/URL config in this stage; alert rules/thresholds live in the
    runbook and use metrics/SQL/backup markers.
- **HTTP rate limits:** in-process, per-instance fixed-window/token-bucket middleware keyed
  by authenticated user ID where available, otherwise request remote address; the IP is
  not logged or persisted. Route classes: `auth`, `account`, `intake`, `checkout`,
  `export`, `support`, `transcript`, `general`. Proposed defaults are operational starting
  values (e.g. auth 30/min; checkout 10/min; export 5/hour; support 60/min; transcript
  60/min; general 120/min), overridable; 60-minute intake remains the existing service
  limit. A 429 returns a safe code and `Retry-After`. Rate limiting is **not** a security
  boundary for authorization and does not replace durable call/credit caps. Distributed
  limits and trusted-proxy IP semantics are open production gates.
- **Abuse controls:** existing verified-phone gates, call caps/quiet hours, credit/spend
  caps and durable kill switch are reused. 5B adds audited per-user restrictions:
  `calls` makes the scheduler defer/no-dial restricted requests with a safe blocked reason
  (no call), and `checkout` blocks new credit checkouts; existing calls/credits follow their
  existing rules. Release/expiry restores eligibility. No HTTP self-service restriction
  bypass; operator CLI/authorization only. Abuse-response and incident runbooks cover
  disable-dialing, cancel-active, restrictions, holds, evidence preservation, provider/user
  account steps (production owner actions) and recovery. Session revocation for abuse is
  the existing account-deletion/provider path or a production owner action; no new broad
  session-admin UI is added.
- **Logs:** existing JSON/text slog stays; new events use safe structured fields and
  `request_id`. No email address, recipient hash, transcript/card/reason, subject/body,
  support output, provider payload, secret or raw health data in logs/errors/metrics.
  Support/audit/retention/notification tests assert sentinel values are absent.
- **Metrics:** no new dependency; small in-repo registry exposes Prometheus text on the
  loopback listener when enabled. Fixed label sets only: HTTP class/status class; call
  attempts/outcomes; completed requests by outcome; notification events by kind; email
  deliveries by kind/result; outbox pending/oldest age; credit expiry count; translation
  pending age; retention/deletion job results; support access allowed/denied; payment event
  type/result; purchase needs-review. No user/request/subject IDs, emails, free text or
  unbounded label values. Metrics are best-effort observability, not a billing record.
- **Alert runbook:** document alert queries/thresholds for notification backlog/failures,
  stalled call requests/expired leases, provider error ratios, translation lag, retention/
  deletion job failure/backlog, purchase needs-review/ledger mismatches, backup marker
  age, support-denial spikes and disk/DB health. Thresholds are owner-set operational
  values; no alert route is deployed/claimed.
- **Secrets:** document the new secret (`INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY`) and the
  existing provider secrets; production injection/rotation/least privilege and no-secret-in-
  logs checks are owner gates. Preflight/runbooks print presence/status only, never values.
- **Backup/restore:** `scripts/ops/pg-backup.sh` and `pg-restore.sh` (or equivalent exact
  files in the implementation PR) read the DSN from the environment, write a
  custom-format dump to an explicit owner-supplied path, never echo the DSN and never
  default to production. Restore requires an explicit target and `--confirm` and refuses a
  non-empty target unless explicitly accepted; local/test only in this stage. The runbook
  gives exact `pg_dump`/`pg_restore` commands, verification of migration versions/row
  counts/sample synthetic data, and the production schedule/encryption/off-site/restore
  drill as open owner gates. `make test-backup-restore` (new target) runs a Docker/
  testcontainers source→dump→fresh-target→verify drill without production credentials.
- **Kill switch/incident:** reuse `cmd/insteadly-calls status|disable|cancel-active` with
  actor/reason for call incidents; disable notification workers via config restart and
  cancel queued mail with `insteadly-notify`; disable retention jobs/restore from backup per
  runbook; revoke support grants; use holds/restrictions. The runbook records exact
  commands, expected outputs, evidence preservation and owner escalation. No live incident
  is claimed.

### 4.7 Operator/pilot command contract

Exact command names/flags are part of the implementation contract; all output is
safety-filtered (no secrets, recipient addresses, card/transcript/health content) and every
mutation requires actor/reason. CLI actor identity is the production host/DB access boundary
plus the allowlist role; no production admin credential is created here.

| Command | Contract |
|---|---|
| `insteadly-calls status` / `disable --actor <a> --reason <r>` / `enable --actor <a> --reason <r>` / `cancel-active --actor <a> --reason <r>` | Existing durable dialing switch; no HTTP admin. |
| `insteadly-notify status` / `cancel --user <id> --actor <a> --reason <r>` | Outbox/event counts/oldest by state; cancel one user's queued email (owner-scoped). |
| `insteadly-support operator add --user <user-id> --role support_agent\|privacy_admin --actor <a> --reason <r>` / `operator revoke --user <user-id> --actor <a> --reason <r>` | Staff allowlist; initial bootstrap only when no operator exists, recorded. |
| `insteadly-support grant create --operator <user-id> --subject-type call_request\|purchase\|credit_lot --subject-id <id> --scope metadata\|transcript\|credits --ticket <ref> --expires-at <RFC3339> --actor <a> --reason <r>` / `grant revoke --id <id> --actor <a> --reason <r>` / `grant list --actor <a>` | Privacy-admin only; no self-grant, TTL ≤ configured ceiling; audit. |
| `insteadly-support restrict --user <id> --scope calls\|checkout --reason-code <code> --ticket <ref> [--until <RFC3339>] --actor <a> --reason <r>` / `release --user <id> --scope calls\|checkout --actor <a> --reason <r>` | Audited abuse restriction; reversible. |
| `insteadly-retention plan [--user <id>]` / `run --apply --actor <a> --reason <r>` / `hold add --user <id> --class <class> --reason-code <code> --ticket <ref> [--until <RFC3339>] --actor <a> --reason <r>` / `hold release --id <id> --actor <a> --reason <r>` / `deletion status --user <id>` | Dry-run default; policy/hold checks; proof/status only, no content. |
| `insteadly-credits report` | Read-only payment/credit operations counts; no live provider call. |
| `insteadly-preflight` (5C) | Read-only local readiness report. |
| `scripts/ops/pg-backup.sh --service <pg-service> --file <dump-path>` / `scripts/ops/pg-restore.sh --service <pg-service> --file <dump-path> --confirm` | Connection via private service file/env, never DSN in argv/history; restore refuses a non-empty target unless explicitly confirmed; local/test drill uses synthetic data. |

The exact `backup-restore` runbook commands use the same posture:

```bash
# Service entries are owner/ops-provided private connection files; no credential is echoed.
pg_dump --dbname=service=insteadly_source --format=custom --no-owner --no-privileges \
  --file="$BACKUP_FILE"
pg_restore --dbname=service=insteadly_restore_target --no-owner --no-privileges \
  --exit-on-error "$BACKUP_FILE"
```

Production service entries, storage, encryption and restore approval are open gates.

---

## 5. 5C contracts

### 5.1 SEO/LLM launch measurement and reviewed-locale readiness

- **No content/indexability changes:** keep the Stage 1 reviewed English pages, indexable
  allowlist, sitemaps, hreflang/x-default, robots and JSON-LD. `help`, `about`, legal pages
  and any unreviewed locale remain noindex/unlinked/out of sitemaps. No new public pages,
  markets, locales, keyword pages, ratings, reviews or availability claims are added.
- **Private/noindex tests:** add tests verifying the new `/app/notifications`,
  `/app/appointments`, `/app/support` and account export/download actions are under the
  noindex `/app` boundary (and API/export under no-store/robots-disallowed API); no private
  path appears in sitemap, hreflang, JSON-LD, robots allow rules or public navigation.
  Verify the fail-closed behavior when the public origin/host does not match and that
  only reviewed+allowlisted pages are indexable. Verify no transcript/notification/support
  content enters URLs/analytics/localStorage.
- **Reviewed-locale readiness:** keep the locale registry; document the review checklist
  required before any locale/page becomes reviewed/indexable (translation, legal/medical/
  claims review, locale metadata, hreflang/sitemap/allowlist, RTL/QA, support/legal
  contact, market enablement). A locale is never added by a code/config flag alone. Tests
  use the existing unreviewed-locale fixtures.
- **Owner measurement steps (not automated/live here):** Search Console/Bing verification
  tokens already exist as config; owner verifies domains, submits sitemap indexes, reviews
  coverage/hreflang/Core Web Vitals and critical issues; confirms GA4 property, privacy/
  cookie page review and consent mode before enabling the existing analytics config;
  checks production CDN/WAF/crawler access for the crawler policy; records
  organic/AI-referral sources and allowlisted, consent-gated events without health data.
  No Search Console/Bing/GA4/crawler call is made by tests.
- **Prompt baseline:** add a versioned `docs/seo/prompt-baseline.md` template (and keep
  results in an owner-controlled sheet/export outside the repo, or a sanitized reviewed
  doc). Fixed buyer-intent prompts per active market/language and assistant; record
  mention, citation/link, description accuracy/date/reviewer, with baseline even if zero.
  No ranking/citation guarantee, no keyword-stuffed/AI-generated content, no paid AI
  placement/links in this stage. Owner steps/cadence are in the runbook.

### 5.2 Pilot preflight, smoke and sign-off

- **`cmd/insteadly-preflight`:** read-only; uses existing config/stores (no migrations, no
  provider calls). Prints safe status/counts: storage provider/reachability; applied
  migration set and version-3 absence; call switch state; notification enabled/policy
  version/provider/outbox pending-oldest; credit-expiry interval/backlog; retention
  enabled/policy version/last run/blocked deletions; support enabled/operator/grant counts
  (counts only); metrics/rate-limit config; requires owner sign-off for external gates
  rather than checking live providers. It never prints secrets or health data and exits
  non-zero for missing required local config/migration state. No mutation.
- **Local end-to-end smoke:** extend the browser fixture with test-only fake email capture,
  notification workers, staff/grant fixture, retention-policy fixture and deterministic
  hooks (advance clock/run sweeps) and add `web/e2e/pilot.spec.ts`. Checklist (exact steps
  and expected observations are also written in `docs/runbooks/pilot-smoke.md`):
  1. Start from clean synthetic storage; verify public reviewed pages/sitemaps are
     unchanged and the new app routes are noindex.
  2. Create/sign in a synthetic account, accept reviewed legal docs, verify phone, buy a
     test pack (fake Stripe), see credits/lot expiry, create/confirm a call card and a
     request.
  3. Drive a terminal booked outcome; verify the appointment is visible at
     `/app/appointments`; verify one in-app notification and one fake email capture, exact
     count after repeated sweeps, generic email content with no health/card/transcript
     detail and no ID in the link; mark read; repeat no duplicate.
  4. Toggle preferences (email off ⇒ no new email; in-app off ⇒ no new in-app row);
     verify suppression/bounce path in the fake; verify audit/log sentinel absence.
  5. With a seeded staff operator/privacy admin, create a grant and use `/app/support` to
     view metadata and (explicitly) transcript; verify non-staff/no-grant/expired-grant
     denials, audit rows and no content in URL/logs.
  6. Download the synthetic export (fresh reauth + confirm) and verify the reviewed classes
     and exclusions; verify cross-user/IDOR denial and no store of export content.
  7. Run a synthetic credit expiry with the expiry sweep; verify one expiry notice; run the
     retention policy test fixture and verify transcript/call-health/notification removal,
     financial retention, hold blocking and deletion proof.
  8. Delete the synthetic account: provider fake deletion once, sessions revoked, active
     call cancelled/waited, health data deleted, financial rows retained, no further email,
     deletion proof present; repeat worker is idempotent.
  9. Exercise the kill switch: disable dialing/cancel-active; verify no new call; re-enable
     only with actor/reason. Run backup/restore drill separately.
- **Live-gate checklist:** before any pilot launch the owner/counsel/ops sign-off must
  cover the live gates in §1.2/§10.2: real-phone/telephony, legal/consent/DPIA/DPA, market/
  directory, provider health-data approvals, live Stripe payment/tax/refund/dispute/
  receipts/terms, email provider/domain/SPF/DKIM/consent, Firebase/staff credentials,
  production deployment/data region/secrets, production backup/restore drill, monitoring/
  alert routing/on-call, Search Console/Bing/GA4/prompt baseline, reviewed content/locales
  and pilot cohort. These remain open; the local smoke does not substitute for them.
- **Sign-off owners:** product owner (scope, pilot cohort, success metrics, launch);
  counsel/DPO (legal docs, retention/holds/export/support/email policy, notifications);
  security/ops (deployment, secrets, backups/restore, monitoring/alerts, incident/kill
  switch); payments/finance (Stripe live, tax, receipts, refunds/chargebacks, reconciliation
  and published credit terms); support lead (staff allowlist/grant process/runbooks);
  engineering (implementation/tests/migrations/rollback). No sign-off is implied by this
  plan.
- **Pilot cohort/invite:** owner-operated; no self-service invite/cohort system is added.
  The owner defines eligibility/invitation/staffing and the success-metric definitions;
  these are recorded in the pilot checklist with owners, without committing internal
  commercial analysis or targets.

---

## 6. Persistence, migrations and compatibility

| State | Migration | Applied set | Notes |
|---|---|---|---|
| Current base | 0001, 0002, 0004, 0005, 0006, 0007, 0008 | `{1,2,4,5,6,7,8}` | Version 3 absent; tests assert it. |
| After 5A | add `0009_notifications.sql`, `0010_support_audit.sql` | `{1,2,4,5,6,7,8,9,10}` | New tables/indexes and an append-only audit trigger; no old migration edits; no seeds. |
| After 5B | add `0011_retention_deletion.sql` | `{1,2,4,5,6,7,8,9,10,11}` | Additive columns/tables; nullable request FKs with `ON DELETE SET NULL`; no period seeds. |
| After 5C | none | unchanged | No migration. |

- The migration runner applies gaps independently. Tests that assert the exact set must be
  updated in the same PR; the reserved-version-3 gap test remains and must still pass.
  Migrations are forward-only (no down migration); use forward fixes/rollback below.
- **Compatibility:** old binaries ignore the new tables/triggers. New binaries require the
  new migrations. New columns have safe defaults or are nullable; existing non-null writes
  remain valid. The 0011 FK change only behaves differently for call requests deleted by
  the new deletion job; a binary rollback after such deletions can encounter null
  `request_id` in reservations/ledger and must not rely on old code reading those deleted
  rows. Rollback procedure: disable new jobs/workers and keep the new schema/binary or
  forward-fix; do not roll back to an older binary after deletion has begun without an
  explicit compatibility review. Do not delete financial/audit records to make a rollback
  easier.
- **Local storage parity:** local store implements the same notification/support/audit/
  retention/export/preference semantics with the existing lock/atomic-file patterns and
  the same append-only/proof/hold rules. It is for development/e2e only, not production
  system of record.
- **No destructive default:** migrations seed no holds, restrictions, policies, providers,
  staff, grants or financial periods. Enabling any worker requires reviewed config.

---

## 7. Security, privacy and observability

- Every owner resource remains owner-scoped and fail-closed; cross-user/unknown IDs are
  404. Verified-phone and auth-mode matrices are preserved. Support access is an explicit
  staff path with its own allowlist/grant rules, never a bypass of owner scoping for
  normal users. No client-supplied user/role/status/outcome/grant is trusted.
- Health data (call cards, reasons, preferences, outcomes, transcripts, practice/doctor/
  appointment details) is never in email, notification text, audit values, logs, metrics
  labels, URLs or analytics. Email/in-app content is limited to safe categories/dates/
  links; transcript text is only returned to the owner or an explicitly granted staff
  request with audit.
- Emails/in-app are fixed reviewed templates; no user-entered text, HTML injection, tracking
  pixels, open/click tracking, attachments or tokenized link containing subject IDs. Links
  use the configured canonical origin and generic app paths. Links require login.
- No SMS/WhatsApp, no legacy patient-phone fallback, no provider credentials in repo/tests.
  Test fixtures are synthetic and loopback-only; no live Firebase/Stripe/telephony/LLM/
  translator/email/GA4/Search Console/backup calls. Secrets are not printed; logs/tests
  assert redaction. Fresh reauth + explicit confirmation protect export and deletion.
- Support reads are read-only, scoped, expiring, no self-grant, no user search, audited in
  the same transaction (fail-closed if audit cannot be written), and audit is append-only.
  Staff identities/credentials/allowlist provisioning and production access remain owner
  gates.
- Rate limits, existing call/credit caps, verified phone and the durable kill switch are
  enforced; abuse restrictions are audited and reversible. Existing call/spend/credit
  semantics are not weakened. CSRF/session review in 5B verifies the existing HttpOnly
  SameSite=Lax session, strict JSON, no CORS/state-changing GET, fresh reauth for export/
  deletion and no session/role bypass on staff routes; a full token system is not added
  unless the review finds a specific gap (documented).
- Backup/restore and incident runbooks never embed credentials in repo; production
  operations remain owner gates. Structured logs/metrics are safe and low-cardinality.

---

## 8. Delivery: branches, commits and files

### 8.1 Branch/PR plan

This planning task commits only `docs/plans/mvp-phase5.md` on `feat/mvp-phase5` (no push).
After acceptance/merge: **5A** on `feat/mvp-phase5a` from `main`, **5B** on
`feat/mvp-phase5b` from merged 5A, **5C** on `feat/mvp-phase5c` from merged 5B. Each PR is
independently reviewed against its acceptance criteria; 5A must be merged before 5B and 5B
before 5C. Update the stage list (`docs/plans/README.md`), README, PROGRESS, architecture/
API/runbooks at each merge. No feature branch touches `/Users/q/Insteadly`.

### 8.2 5A commits (suggested ordered series)

| # | Commit | Files/areas | Review focus |
|---|---|---|---|
| 1 | `feat(notifications): add durable notification domain, ports and migration 0009` | `internal/core/domain/notify*.go` additions, `internal/core/ports/{notifications,email}.go`, `internal/core/notifications/*`, storage local/postgres notification stores, `0009_notifications.sql`, exact-set tests | Unique event/dedupe/channel constraints, no content payload, watermark/claim, exact migration set/no version 3. |
| 2 | `feat(notifications): sweep exact call-outcome and credit-expiry events and deliver email/in-app` | notification service/dispatcher/email worker/template files, `internal/adapters/email/{log,fake}`, config/env/composition, credit expiry loop wiring, policy loader; tests | Exact event predicates, no duplicates/backfill, preferences, retry/lease/idempotency, bounce suppression, no health/log leaks, no SMS, legacy notify unchanged. |
| 3 | `feat(httpapi,web): add notification centre, preferences and appointments view` | `internal/httpapi/{notifications,sse?}.go`, routes, client types, `web/src/notifications/*`, `web/src/appointments/*`, App/router/i18n/nav, tests | Owner scoping/404/no-store, safe fields, accessibility/empty states, noindex, no new public routes, no sensitive storage/analytics. |
| 4 | `feat(support): add staff allowlist, just-in-time grants and audited read-only views` | domain/ports support, `internal/core/support/*`, storage support/audit, `0010_support_audit.sql`, `internal/httpapi/support.go`, `cmd/insteadly-support`, `web/src/support/*`, tests | Roles/no self-grant/TTL cap/read-only/no search/audit-before-return/append-only/redaction, denial/IDOR/no content in logs, production config off. |
| 5 | `feat(ops): add notification/support operator commands and docs` | `cmd/insteadly-notify/*` (if not in commit 2), runbooks/config docs, README/API/architecture/notifications/PROGRESS, stage list | Commands safe/audited/no secrets, docs match reality, no gate closure claims. |

Tests accompany packages: `internal/core/notifications/*_test.go`,
`internal/adapters/email/*_test.go`, local/postgres `notifications_test.go`,
`support_test.go`, `internal/httpapi/{notifications,support}_test.go`,
`internal/app/stage5a_test.go`, `cmd/insteadly-{support,notify}/main_test.go`,
`web/src/{notifications,appointments,support}/*.test.tsx`, and fixture/e2e updates.

### 8.3 5B commits

| # | Commit | Files/areas | Review focus |
|---|---|---|---|
| 1 | `feat(privacy): add retention policy, holds and deletion state/contracts` | domain/ports dataprivacy, policy parser/validation, storage local/postgres, `0011_retention_deletion.sql`, exact-set tests | No hard-coded periods, fail-closed policy, data classes, holds, FK detach, existing data/lock semantics, no version 3. |
| 2 | `feat(privacy): implement owner export and the account-deletion workflow` | export service/API/UI, deletion worker/service, calls cancellation wait, provider-deletion interaction, audit/proof; tests | Fresh reauth/confirm, owner-only/no content store, exclusions, active-call wait, provider not retried, idempotent steps, holds, financial retention. |
| 3 | `feat(retention): add scheduled retention/deletion jobs and operator CLI` | workers/composition, `cmd/insteadly-retention`, status/plan/apply/holds, credit report; tests | Dry-run default, batch/lease/crash recovery, holds, proof, no destructive defaults, no false completion. |
| 4 | `feat(ops): add rate limits, abuse restrictions, metrics and redaction` | HTTP middleware, config, restrictions CLI/enforcement, metrics package/listener, logging tests; docs | Default-off/loopback, low cardinality, no PII logs, 429/Retry-After, calls/checkout enforcement, agent/operator audit, existing caps preserved. |
| 5 | `feat(ops): add backup/restore scripts and local restore drill` | `scripts/ops/*`, Makefile target, Postgres backup/restore test, runbooks | Explicit DSN/confirm/no secrets, fresh-target verification, migration/row counts, no production claim. |
| 6 | `docs: record Stage 5B contracts, operations and gate status` | README/PROGRESS/API/architecture/identity/credits/public-site/notifications, `docs/runbooks/*`, stage list | Reality vs docs, open gates/owners, no commercial analysis, no launch claim. |

Tests accompany packages: `internal/core/dataprivacy/*_test.go`,
local/postgres data-rights tests, `internal/httpapi/{dataprivacy,ratelimit,metrics}_test.go`,
`internal/app/stage5b_test.go`, `cmd/insteadly-retention/main_test.go`, Postgres backup/
restore test, web account export tests, and runbook command checks.

### 8.4 5C commits

| # | Commit | Files/areas | Review focus |
|---|---|---|---|
| 1 | `test(seo): lock private-route noindex and reviewed-locale boundaries` | publicsite/httpapi tests, e2e fixture route checks | No private path in sitemap/hreflang/JSON-LD/robots; reviewed-only indexability; no new public pages/locales; fail-closed origin/host. |
| 2 | `docs(seo): add launch measurement and prompt-baseline runbooks` | `docs/runbooks/seo-measurement.md`, `docs/seo/prompt-baseline.md`, public-site docs | Owner steps for Search Console/Bing/GA4/crawler logs/Core Web Vitals/prompt panel; no guarantees; no PII/health data. |
| 3 | `feat(ops): add read-only pilot preflight command` | `cmd/insteadly-preflight/*`, tests | No mutation/provider calls/secrets, migration/version-3/policy/backlog checks, owner-gate reporting. |
| 4 | `test(e2e): add deterministic pilot end-to-end smoke` | `web/e2e/pilot.spec.ts`, fixture extension, support data, test-only policy/workers/email capture | Covers notifications exactness, support denial/audit, export, retention/deletion, kill switch; loopback-only/no live data. |
| 5 | `docs: add pilot-readiness/smoke checklist and close Stage 5 docs` | `docs/runbooks/{pilot-readiness,pilot-smoke,backup-restore,incident-kill-switch,retention-deletion,support-access,secrets,logs-metrics-alerts,abuse-response,notifications}.md`, README/PROGRESS, stage list | Exact commands/owners/open gates; no launch claim; repo hygiene; traceability. |

### 8.5 Files/areas not to change

No changes to `/Users/q/Insteadly`, old migrations `0001`–`0008`, version 3, legacy Order/
payment/notify behavior, call engine/scheduler/speech/dialogue/IVR/VAD/barge-in semantics,
credit reservation/consume/release/expiry rules, transcript capture/translation semantics
or read filter, public SSR pages/SEO outputs (except tests), Stage 1/2 legal/content review
state, directory/public pages or the public-repo rule. No new provider dependency, no live
provider activation, no SMS/WhatsApp, no subscription/billing expansion, no internal
commercial analysis. The only commercial facts allowed remain the authoritative pack
numbers already in the repository; this plan adds none.

---

## 9. Test plan

### 9.1 5A Go/unit/integration

- **Event exactness:** one `call_outcome` per terminal request; booked/callback/failed/
  non-consumer aborted emitted exactly once; pre-dial cancelled and owner-consumer-completed
  suppressed; retries/intermediate attempts never emit; repeated/concurrent sweeps and
  crashes never duplicate; source watermark prevents historical backfill and never skips
  an event; event+channel insert is atomic; suppressed-by-preference events are recorded
  once and do not replay.
- **Credit expiry exactness:** `ExpireDueAll` wiring only when configured; one
  `credit_expired` per lot/expiry only after the ledger fact; reminders only for available
  credits at the reviewed lead; consumed/zero lots do not remind; repeated scans/restarts
  are no-ops; reservation-before-expiry/consume/release behavior is unchanged.
- **Email:** preference off/provider off/unverified/revoked account/opt-out/suppression/
  deletion never sends; retry/backoff/lease/max attempts/terminal failure; provider
  idempotency key stable across retries; fake dedupes; crash after send does not duplicate;
  bounce/complaint suppresses future mail; feedback for unknown message is safe; recipient
  resolved at send; no raw address stored; generic template has no health/card/transcript/
  practice/doctor/appointment/reason/ID and no tracking/attachments.
- **In-app/preferences:** policy defaults, per-category/channel opt-out, reviewed-locale
  fallback, owner-only list/mark-read, idempotent read, cross-user 404, no-store, no
  content in logs/charts; policy missing/invalid fails closed.
- **Legacy isolation:** legacy `internal/core/notify` tests unchanged; Stage 4 requests do
  not invoke the Order notifier/patient-phone/SMS path; no new SMS code path.
- **Support/audit:** staff/auth matrix; inactive/revoked staff; missing/expired/revoked/
  wrong-subject/wrong-scope grants; self-grant denied; no free-text search; privacy admin
  without transcript grant denied; metadata has no card/transcript/practice/doctor/
  appointment/notification fields; transcript only with scope; audit written for allowed
  and denied authenticated reads; audit failure fails the read; audit append-only
  (Postgres trigger and local store); audit has no content; no content in logs/URLs; 404/403
  semantics; support-disabled production config; operator CLI actor/reason/TTL/no secrets;
  staff routes noindex/no-store.
- **Postgres/local contracts:** unique dedupe keys, channel uniqueness, claims/leases,
  append-only audit, migration exact set and version-3 gap, local parity.
- **Config/tests:** defaults/policy/email/support validation; no fake provider config
  selector; no version-3 reference; legacy suite green.

### 9.2 5B Go/unit/integration

- **Policy/retention:** missing/invalid/unknown policy, missing periods/version, financial
  purge/unsupported audit retention fail closed; dry-run performs no mutation; scheduled
  retention deletes only configured classes after their clock; batches/leases/crash recovery;
  transcript expiry/read filter preserved; financial/ledger/refund/dispute fences retained;
  holds block affected classes; deletion proof counts; no content in proof/logs.
- **Account deletion:** Stage 2 reauth/confirm/provider-first/tombstone/session rules
  unchanged; job never re-calls provider; active calls cancelled/waited; health data deleted;
  financial kept with request references detached; legal acceptances follow explicit policy;
  pending email cancelled; tombstoned email receives no further mail; holds keep the job
  pending; crash/retry idempotent; cannot be cancelled; legacy deletion requests reconcile;
  user row tombstone remains; no other user's data affected.
- **Export:** requires fresh token + confirm; owner-only/IDOR; includes the reviewed
  owner-visible classes and transcript text; excludes secrets/internal fields/provider
  payloads/other users; bounded/streamed/no server copy/no-store/no analytics; audit row
  without content; pending/deleted account denied; rate limit; log sentinel absence;
  legal-scope exclusion/config tests.
- **Migration compatibility:** 0011 nullable/FK behavior under deletion and normal
  operations; old data reads; migration exact set/no version 3; Postgres null scan/ref
  behavior covered; local parity.
- **Ops:** metrics default-off/loopback/fixed labels/no PII; logs redaction; rate-limit
  classes/429/Retry-After/no IP logs; restrictions enforced in scheduling/checkout and
  audited/released; existing call caps/quiet hours/credit semantics unchanged; credit
  report safe/no provider call; backup/restore drill target verification/no secret output;
  kill-switch/incident commands retain actor/reason and no-call behavior.
- **Financial/credit:** existing ledger/reconciliation tests plus report counts for
  grant/reserve/consume/release/expire/refund/adjustment and needs-review; no live Stripe.

### 9.3 5C and cross-cutting

- **SEO/indexability:** reviewed-page initial HTML/metadata/canonical/hreflang/x-default/
  sitemap/robots/JSON-LD unchanged; all new private routes noindex/no-store/robots-API
  boundary; no private path in public outputs; unreviewed locale noindex; origin/host
  fail-closed; no analytic/auth data in URLs; prompt/measurement docs contain no health/PII
  or guarantees.
- **Preflight:** no mutation/provider calls/secrets; correct migration/policy/backlog/
  support counts; exit codes for missing local prerequisites; owner-gate reporting.
- **Browser/e2e:** existing suites plus the pilot journey in §5.2; axe/accessibility,
  keyboard, mobile and RTL; no non-loopback requests; no live providers/credentials/real
  data.
- **Runbook checks:** exact commands in backup/incident/retention/support runbooks produce
  safe output in test/local fixtures; no credentials echoed; production steps marked open.

### 9.4 Exact commands (run from `/Users/q/Insteadly-mvp`)

```bash
make verify

# 5A targeted race (in addition to verify's full suite)
go test -race -count=1 \
  ./internal/core/notifications/... ./internal/core/support/... \
  ./internal/adapters/email/... ./internal/adapters/storage/local/... \
  ./internal/httpapi/... ./internal/app/... \
  ./cmd/insteadly-support/... ./cmd/insteadly-notify/...

# 5B targeted race
go test -race -count=1 \
  ./internal/core/dataprivacy/... ./internal/core/notifications/... \
  ./internal/core/support/... ./internal/core/calls/... ./internal/core/credits/... \
  ./internal/httpapi/... ./internal/app/... \
  ./internal/adapters/storage/local/... ./cmd/insteadly-retention/... \
  ./cmd/insteadly-support/... ./cmd/insteadly-credits/...

make test-postgres

# New in 5B: Docker/testcontainers dump -> fresh target -> verify drill
make test-backup-restore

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
not part of verify. `make test-backup-restore` is a new target in 5B and must use synthetic
local containers/credentials only. `make web-e2e` builds the embedded binary and runs
Playwright/axe against loopback-only fixtures. Expected evidence: all green, no live
provider/telephony/LLM/Firebase/Stripe/email/GA4/Search Console/backup calls, no
credentials/real PII/health data/audio, legacy and prior-stage tests green. Report any
unavailable Docker/Playwright/lint rather than substituting mocks.

### 9.5 Gated live tests left unrun

No live tests are added or run by this stage. Existing gated targets (`make live-test-*`)
remain unrun, as do all live email/provider, Stripe live/test-mode dispute, Firebase real
accounts, telephony/real-phone, translation provider, Search Console/Bing/GA4, crawler,
production backup/restore and production deployment checks. The local smoke, fake
provider and restore drill do not close any of them. Any future live run requires explicit
owner approval and the relevant gate.

---

## 10. Risks, open gates and rollback

### 10.1 Risks and mitigations

- **Duplicate/stale notifications:** sweep/retry/race could notify twice or after deletion.
  Mitigation: immutable source facts + unique dedupe keys + watermark + atomic channel
  insert + send-time preference/status/suppression re-check + idempotency key; tests for
  concurrency, crashes, repetition, opted-out/deleted users. Provider idempotency support
  is a gate; the fake demonstrates it.
- **Health-data leak:** email/audit/logs/support/export. Mitigation: fixed generic
  templates, no IDs in email links, content allowlists, audit data-category-only, log/URL/
  analytics tests, no transcript fetch by default, no stored export, read-only audited
  support, no live data in tests, legacy notify path not reused.
- **Support over-access:** standing access/IDOR/search. Mitigation: staff allowlist +
  JIT grants for a different actor + TTL ceiling + no self-grant + no free-text search +
  owner-scoped subject + 404/403 + audit-before-return + append-only + no HTTP writes +
  production credential gate.
- **Destructive retention/legal error:** wrong period or FK cascade. Mitigation:
  owner/counsel policy file only, fail-closed enablement, dry-run, held classes blocked,
  transaction/batch/step proof, financial retained, FK SET NULL instead of cascade,
  no seeds, tests for holds/financial retention/crash. No legal period invented.
- **Account deletion incomplete/racing:** active call, provider failure, held class,
  partial crash. Mitigation: Stage 2 provider-first unchanged; job only after identity
  deletion; cancel/wait active calls; per-class proof and idempotent retry; provider not
  re-called; blocked status visible; no silent completion; forward-fix/rollback
  constraints documented.
- **Export scope/oversharing:** other users/internal fields/secrets/large copy. Mitigation:
  owner-scoped reviewed allowlist; fresh token+confirm; no-store streaming; no persistent
  copy; legal-review flags for third-party speech/support audit; tests for exclusions.
- **Rate limit/abuse false confidence:** in-process limits/proxy IP/distributed deployment.
  Mitigation: existing durable caps/kill switch remain; docs mark single-instance/proxy/
  distributed as gates; restrictions audited/reversible; default-off avoids changing
  existing behavior.
- **SEO regression:** new private routes/indexability or unreviewed content. Mitigation:
  no public changes; tests for sitemap/hreflang/JSON-LD/robots/noindex; owner review gate;
  no ranking guarantees/content farms.
- **Backup/ops false confidence:** local drill mistaken for production readiness. Mitigation:
  explicit labels, owner gates, scripts refuse destructive defaults, no production
  credentials/claims; staging/production drill remains exit evidence.

### 10.2 Open gates (owner actions; none closed here)

- **Live email:** provider selection, sender domain, SPF/DKIM/DMARC, sending domain/sender
  address, provider DPA/retention, bounce/complaint feedback webhook/signature mapping,
  idempotency-key support, legal basis/consent/preferences and notification-policy review.
  Only `log`/test fake exist here.
- **Legal/counsel/DPO:** privacy/terms/cookie/imprint/subprocessor and email/notification
  policy, retention schedule/periods, financial/legal holds, legal-acceptance retention,
  export scope (support audit/third-party speech), support access policy, incident
  notification, Help/About/legal content review and reviewed locales.
- **Support/admin:** production staff accounts, allowlist provisioning, privacy-admin
  operators, grant workflow/two-person operation, production admin credentials and
  production host/DB authentication. No production staff credential exists.
- **Operations:** production deployment/data region/secret store, backup schedule/encryption/
  off-site storage/production restore drill, monitoring/alert provider/routing/on-call,
  trusted-proxy/distributed rate limits, production secret injection/rotation, on-call
  incident process.
- **Payments/credits:** live Stripe mode, tax/consumer/refund/chargeback/dispute/receipt
  evidence, reconciliation against a live provider, published credit/refund/expiry terms.
- **SEO/content:** Search Console/Bing verification and sitemap submission, GA4 property/
  privacy/consent review, production crawler/CDN/WAF evidence, Core Web Vitals, prompt
  baseline and referral measurement, content/legal review and market enablement.
- **Pilot:** cohort/invite mechanism, staffing/support process, pilot success-metric owners,
  product-owner/counsel sign-off and all live gates above.
- **Carried Stage 3/4 gates:** real-phone M0/M1, production telephony/local caller ID, G1
  legal/call/transcript consent, G2 directory/licensing, G3a/G3b/G3c live/partner journeys,
  D6 provider/health-data approval, real translator/provider approval and production
  Firebase/Apple/phone setup. None is evidenced or closed by Stage 5 code/tests.

### 10.3 Rollback/cutover

- **5A rollback:** disable `notifications.enabled`/support via config and redeploy the
  prior binary; workers stop and leases expire. Pending email can be cancelled with the
  operator command; no live provider is configured. Keep event/outbox/audit tables and
  audit rows for follow-up; migrations 0009/0010 are additive. Support grants/staff tables
  may remain but routes are disabled; revoke grants as needed. Do not delete audit rows to
  roll back. No provider call is made by rollback.
- **5B rollback:** disable retention/deletion workers and restrictions via config/CLI
  before any code rollback; do not delete financial/audit/proof rows. If deletion jobs have
  run, do not revert to an older binary that assumes non-null request references; use the
  forward-fix/new binary and keep the schema. The 0011 migration is additive/forward-only;
  local/test restore is the recovery path. Export has no stored copy to clean up.
- **5C rollback:** docs/tests/preflight/e2e are non-destructive; revert the commits. Do not
  remove reviewed content or change indexability to roll back; use the existing
  origin/allowlist fail-closed switch only per incident runbook.
- **Cutover:** apply migrations and verify exact sets before enabling workers; default
  notifications/email/support/retention/metrics/rate limits off/loopback, no staff, no
  grants, no live provider, no policy file. Enabling any live path is a separate owner/
  legal/provider gate exercise and is not part of this plan.

---

## 11. Acceptance criteria

### 11.1 5A acceptance

- Notification events are derived exactly once from terminal call-request outcomes and
  actual credit-expiry facts; no duplicate/stale/retry/backfill notices; owner-cancelled
  paths and consumed/zero lots behave as specified; expiry reservation/consume/release
  semantics unchanged.
- Durable outbox/in-app/preferences/policy: reviewed policy required/fail-closed; per-
  category/channel preferences and reviewed locale; email off/fake/log only; no sensitive
  content/tracking/IDs/attachments; retries/backoff/lease/idempotency/bounce suppression;
  no email after opt-out/unverified/deleted account; no SMS/WhatsApp/legacy Order path.
- Audited support path: staff Firebase session + allowlist + JIT grants (no self-grant,
  TTL cap, no user search), read-only metadata/credit/transcript views, transcript explicit
  and scope-gated, audit allowed/denied reads in-transaction, append-only and content-free;
  no HTTP write/admin portal; production credential gate open.
- Notification centre/preferences and appointments dashboard work with loading/empty/error/
  keyboard/mobile/RTL states; all new surfaces noindex/no-store; no health data in
  logs/URLs/analytics/storage; existing stages/legacy tests and migration set
  `{1,2,4,5,6,7,8,9,10}` with no version 3 green. No live provider/email/user data.

### 11.2 5B acceptance

- Retention policy is explicit/reviewed/fail-closed, no hard-coded periods; dry-run,
  scheduled jobs, holds, financial retention, transcript expiry/read filter, batch/lease/
  crash recovery and content-free proof are tested; no destructive default.
- Account deletion extends Stage 2 without changing its explicit provider-first contract;
  active calls are cancelled/waited; health data deleted; financial records retained with
  request links detached; legal acceptances follow explicit policy; proof and holds
  prevent false completion; idempotent/uncancellable; no further email; no provider
  re-call.
- Export is owner-only, fresh-reauth + confirm, versioned/no-store/no persistent copy,
  owner-visible classes included, secrets/internal fields/other users excluded, transcript
  text explicit, audit/proof safe; IDOR/redaction tests pass.
- Operations: metrics default off/loopback/low-cardinality/no PII; rate limits and
  restrictions safe/audited/reversible with existing caps/kill switch intact; logs redact;
  backup/restore script/drill works locally without secrets or production claims; incident/
  kill-switch, secrets, retention, support and alert runbooks are exact and leave live
  gates open. Migration set `{1,2,4,5,6,7,8,9,10,11}`, no version 3; all prior tests green.

### 11.3 5C acceptance and Stage 5 exit

- Public pages/sitemaps/hreflang/robots/JSON-LD remain Stage 1-reviewed-only; new private
  routes/APIs are noindex/no-store/not in public outputs; unreviewed locales remain
  noindex; owner search/GA4/crawler/prompt-baseline steps are documented without guarantees;
  local end-to-end smoke and preflight are deterministic and pass with synthetic data.
- **Merging 5A/5B/5C is not the Stage 5 exit.** The exit still requires the live gates and
  sign-offs in §1.2/§10.2: a pilot user completes the full journey; an operator can
  diagnose and stop a failed request; product/purchase/tax/refund/credit balances/expiry
  and retention/deletion/access controls are exercised with reviewed policy/holds; live
  payment/refund/chargeback/reconciliation and published terms are verified; backup
  restore and incident runbooks are tested in the production environment; Search/LLM
  post-launch baseline exists, reviewed pages are indexable with no private/noindex leak
  and prompt/referral measurement is running; email/provider/domain and support credentials
  are live-approved with reviewed legal policy; product owner and counsel sign off on pilot
  launch. Those are open and unrun; no evidence or launch is implied by this plan.

### 11.4 Requirement traceability (summary)

| Requirement area | Owner in this plan | Gate/status |
|---|---|---|
| API-7 consent/export/deletion/retention | 5B policy/jobs/export/deletion | Legal periods/holds/export scope open |
| API-8 notification outbox/worker/email/in-app/dedupe | 5A notifications/outbox/preferences | Live email/provider/policy open |
| OPS-1 deployment/backups/restore/secrets | 5B runbooks/scripts + owner gates | Production deployment/backup open |
| OPS-2 logs/metrics/alerts | 5B metrics/runbooks + 5A safe logs | Production monitoring/alerting open |
| OPS-3 rate limits/caps/abuse | Existing caps + 5B middleware/restrictions/kill switch | Trusted proxy/distributed limits open |
| OPS-4 retention/deletion + auditable support | 5A support/audit + 5B retention/deletion | Legal policy/staff credentials open |
| OPS-5 QA/evaluation loop | 5C pilot checklist/metrics/owner steps | Live transcript sampling/outcome QA open |
| WEB-8 dashboard/notifications/appointments | 5A `/app` surfaces | Live user evidence open |
| GROW-1..4 public SEO/LLM measurement | 5C tests/runbooks + Stage 1 pages | Search Console/Bing/GA4/content review open |
| Notifications/support | 5A | Production email/support gates open |

---

## 12. Not in this stage (explicit boundary)

SMS and WhatsApp/Telegram; mid-call questions/resume; a live email provider, sender domain
or provider credentials; Email/SMS to real users; production support/admin credentials, a
full admin portal or broad search; HTTP admin write tools; legal/medical decisions or
invented retention/financial/consent periods; stored/async export artifacts or new
encryption/key-management; production deployment, data region, secret store, monitoring/
alerting provider, production backup storage or live restore; distributed rate limiting/
trusted-proxy deployment; new payment/subscription/trial/coupon features or live Stripe;
new call/transcript/translation/provider behavior or audio recording; changing Stage 4
call/credit/transcript semantics; new public pages, locales, programmatic content,
keyword/ranking programmes or paid AI placements; a self-service pilot invite/cohort
system; native apps, clinic portal, medical records/insurance, inbound callbacks, calendar
sync, real-time availability; any internal commercial analysis or commercial numbers
beyond the already authoritative pack facts; and any claim that a live gate, pilot launch
or production readiness has been achieved.
