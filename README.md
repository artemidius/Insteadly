# Insteadly

[![CI](https://github.com/artemidius/Insteadly/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/artemidius/Insteadly/actions/workflows/ci.yml)
[![Release](https://github.com/artemidius/Insteadly/actions/workflows/release.yml/badge.svg)](https://github.com/artemidius/Insteadly/actions/workflows/release.yml)

AI voice assistant that makes phone calls on behalf of users — starting with booking
medical appointments in Vienna, Austria. The backend is a Go service built as a
**hexagon** (ports & adapters): the core owns all business logic and depends only on
interfaces; telephony, speech, dialogue, storage, payments, and notifications are
swappable adapters.

**Status:** the active AI stack is **Giggy STT/TTS + DeepSeek dialogue** —
`INSTEADLY_STT_PROVIDER=giggy`, `INSTEADLY_TTS_PROVIDER=giggy`,
`INSTEADLY_DIALOGUE_PROVIDER=deepseek` (Mistral adapters are retired; git history keeps them).
C2 (historical Mistral STT/TTS/dialogue adapters) is ✅. C3 (call runner + agent engine v0)
is **✅ code complete** after its real-Mistral no-phone live gate. C4 (conversation:
streaming VAD/turn-taking, barge-in, playback marks/clear, deterministic IVR, hold detection,
bounded structured-outcome repair) is **✅ code complete** after its real-Mistral no-phone
M1 live gate. C5 (M2 orchestration: Postgres order store, scheduler with retries and
callback requeue, status API + SSE, place-call eligibility endpoint) is **✅ code complete**.
C6 (M3 web app: React+TS registration/order form/dashboard, cookie auth, Stripe Checkout +
signed webhook, stub payments, SPA embedded in the Go binary) is **✅ code complete**. C7
(M4 swapability + hardening) is **✅ code complete** — see [PROGRESS.md](PROGRESS.md). The
binary still
boots and serves a working API with **no credentials and no external network calls** (all
providers default to deterministic stubs; `auth.mode=off` and `payments.provider=stub` are
the defaults). Selecting `INSTEADLY_TELEPHONY_PROVIDER=twilio` activates the real Twilio
Voice + Media Streams adapter; `INSTEADLY_TELEPHONY_PROVIDER=telnyx` selects the C7 Telnyx
Call Control + Media Streams adapter (see [docs/telnyx.md](docs/telnyx.md)); selecting
`INSTEADLY_STT_PROVIDER=giggy` and `INSTEADLY_TTS_PROVIDER=giggy` activates the Giggy
live/batch (mode=fast) STT and fast-default/streaming TTS adapters (see
[docs/giggy.md](docs/giggy.md)); `INSTEADLY_DIALOGUE_PROVIDER={openai,deepseek}` activates
the selected dialogue provider (see [docs/openai.md](docs/openai.md) and
[docs/deepseek.md](docs/deepseek.md)). The original Mistral C2 stack is retired; its adapters
and protocol doc were removed and remain in git history.

**Doctors/facilities data (standalone, unverified):** a separate `internal/doctors`
package and `cmd/insteadly-doctors-import` CLI download and load the Austrian
hospital/outpatient lists and the City of Vienna ARZTOGD practice list into a
standalone `doctors_data` Postgres schema. The initial local load produced 8,861
facility rows and 7,662 doctor profiles, all `unverified`; the data is not wired into
the HTTP API, directory search, market or calling path, and the source licences remain
`unspecified`. See [docs/doctors-data.md](docs/doctors-data.md).

## Live demo

**<https://insteadly.org>** is live (deployed 2026-12-19) as a **demo**, not a production
or pilot launch. The public SSR site is at `/en/`, the embedded SPA at `/app/`, and health
at `/healthz`; `/` redirects to `/en/`. It runs on the existing owner-managed nginx/TLS
host with `environment=development`, `auth.mode=off`, local storage, stub
payment/telephony/dialogue/STT/TTS providers, and calls, scheduler, call packs,
transcript, notifications, support, retention, metrics and rate limits off. Accounts are
currently disabled: `/app/` loads the real SPA and shows its safe sign-in-disabled state.
Enabling accounts or live features requires the owner legal and Firebase/provider gates
documented in [docs/runbooks/demo-deployment.md](docs/runbooks/demo-deployment.md). No
live calls, payments, email or provider credentials are used. See the
[home screenshot](docs/evidence/live-home.png) and
[app screenshot](docs/evidence/live-app.png). The production/pilot deployment, legal,
Firebase, provider, payment and search-console gates remain open.

**Stage 6F (Resend transactional email, branch `phase6/email-launch`)** is merged
([PR #46](https://github.com/artemidius/Insteadly/pull/46), `ddcf5d2`) and live
deployed/verified on 2026-12-19 as `ddcf5d2-phase6f` on <https://insteadly.org>. It adds
the config-selectable Resend sender (`INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=resend` plus
the secret `INSTEADLY_RESEND_API_KEY`), the checked-in provisional (not owner/counsel
reviewed) policy fixture `deploy/phase6f/notifications-policy.provisional.json`, and
notification preference persistence coverage. Email still requires an enabled account,
verified address, explicit preference, hash key and public origin. Stage 7E PR1 adds the
production approval/legal gate, versioned policy/category/template classification,
signed optional-category preference/unsubscribe and one-click, the signed Resend feedback
webhook and approved confirmation triggers (including a validated status-specific
confirmation catalog); production notifications remain fail-closed because no approved
policy, copy, sender confirmation or final legal gate is installed.
The 6F/7A public-contact material is `contact@insteadly.org`; the owner must confirm the
production sender and monitor address. The live host remains
`environment=development` with test/demo data; the owner-approved live email and the
remaining blockers are recorded in
[docs/evidence/phase6f/live-verification.md](docs/evidence/phase6f/live-verification.md).

**Stage 7E PR2 (support intake, staff queue and audit)** adds migration
`0018_support_requests.sql`: an authenticated owner support request with a durable
in-account receipt and optional bounded message (no attachments/free-text search),
operator email/post intake for the current public contact `contact@insteadly.org` (no
mail send), a staff queue that lists metadata through the existing allowlist, audited
expiry-scoped message reads through a `support_request`/`message` JIT grant, fixed-code
status actions and the `support_request` retention class (retained, with no invented
period). `home`/staff UI and the `insteadly-support` CLI are updated. Customer notice copy
is an explicitly versioned artifact (`INSTEADLY_SUPPORT_NOTICE_FILE`); no built-in notice
is shipped and the committed fixture is clearly provisional/non-production. Operator
intake/status writes commit their audit atomically; support-request events are retained
`support_audit`. Production support and legal gates remain fail-closed; no staff
identity/credential, mailbox credential, real email, retention period or production
enablement is added.

**Stage 7E PR3 (retention, export and deletion enablement)** replaces the blanket
production retention refusal with an explicit owner/counsel approval gate
(`INSTEADLY_RETENTION_APPROVAL_FILE`) matched to the exact policy version, final 7A
terms/privacy versions and a recorded deletion-confirmation decision. Only the safe
`deletion_confirmation: "none"` (no post-deletion email) is implemented; receipt designs
are refused as not implemented. The support-request class follows its explicit
`support_request.retain` account-deletion choice while support audit/events stay retained;
owner export format version `3` records the reviewed scope. The retention CLI uses the
same production gate, preflight reports approval presence only, and the privacy/account
UI renders unavailable states instead of dead controls. No final policy, period, approval
record, legal notice or confirmation copy is committed; production remains blocked. The
provider-first sign-in/account deletion request is the Stage 2 entry point and remains
available when Firebase identity is configured; only the later data-deletion worker and
the owner export are behind the retention policy/approval/legal gate.

**Stage 7F PR2 (temporary checkout-only launch and call-surface shutdown)** pins the temporary
credit checkout to `at-vienna` and `calls-5`/`calls-10`/`calls-20` through a dedicated
resolver while the market stays `enabled:false` with all call gates false; the public
market API/table stays call-unavailable. The temporary scope unmounts call-card, intake,
call-request, appointment, transcript and directory routes (plus call-specific support
reads), refuses active call/scheduler/transcript/provider/GA4 composition, and needs the
owner-approved `INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE` for the live temporary Buy path.
It removes the 6E demo selector/composition/seeder/route/client labels and the
customer test-mode banner/test-market labels; development remains able to exercise
test-mode fixtures. Production auth methods are limited to `password` and `google`; no
phone/Apple, host operation, deployment, live purchase or owner/legal content is added.
See [docs/runbooks/launch-authorization.md](docs/runbooks/launch-authorization.md).

**Stage 7E PR4 (store, migrations, secrets and backups)** adds the controlled
`cmd/insteadly-migrate` operator path (`--check`, `--clean-store`, explicit `--apply`)
with exact compiled migration-set verification (`1,2,4,...,18`; version 3 absent) and
exact table-count verification (47 public base tables including `schema_migrations`,
against the production baseline 1–16/44). It adds the read-only clean-store count check
(demo/test accounts, test-mode purchases, demo-seeded credits/requests/appointments/
notifications, synthetic directory rows), updates `insteadly-preflight` with the table
count and clean-store state, and adds owner-supplied encryption/off-site backup and
restore wrappers (`pg-backup-encrypted.sh`, `pg-restore-encrypted.sh`) requiring
authenticated encryption with a verified ciphertext check and local tamper/wrong-key/
missing-key tests. Production startup and Postgres operator CLIs no longer auto-migrate;
they verify the exact compiled set/table count/clean store and refuse otherwise. The
existing plain local backup remains an interim; encryption method/key custody, off-site
destination, final retention and restore approval remain open owner/ops gates, and no
production migration, credential or enablement is added.
See [docs/runbooks/production-migration.md](docs/runbooks/production-migration.md),
[docs/runbooks/backup-restore.md](docs/runbooks/backup-restore.md) and
[docs/runbooks/secrets.md](docs/runbooks/secrets.md).

**Stage 7E PR5 (monitoring, readiness and rate limits)** adds the loopback `/readyz`
check on the separate metrics listener (store ping, exact Postgres migration-set match,
and owner-configured backup marker age; no marker monitor means `503`/`not_configured`,
so green readiness always asserts backup freshness), backup success-marker support in
the plain/encrypted backup scripts with `insteadly_backup_last_success_timestamp_seconds`
/ `insteadly_backup_age_seconds` gauges, and explicit trusted-proxy client-IP handling
for the in-process rate limiter. `X-Forwarded-For` is honored only from an explicitly listed
immediate proxy, read right-to-left so client-supplied prefixes are ignored; the bucket
map is bounded, `429` stays a clean JSON error with `Retry-After`, and production rate
limits refuse a missing trusted-proxy list or an unset per-class value. Metrics,
readiness, backup age and rate limits remain default-off and no alert provider,
threshold, on-call owner, monitoring account, trusted-proxy address or final production
rate-limit value is invented. See
[docs/runbooks/logs-metrics-alerts.md](docs/runbooks/logs-metrics-alerts.md),
[docs/runbooks/monitoring-rate-limits.md](docs/runbooks/monitoring-rate-limits.md) and
[docs/runbooks/production-account-ops.md](docs/runbooks/production-account-ops.md).

**MVP Stage 4A (call-request scheduling, credit integration, structured outcomes and
appointments) is merged ([PR #32](https://github.com/artemidius/Insteadly/pull/32),
`8bf1034`). Stage 4B (owner-only live translated transcript) is merged as
[PR #33](https://github.com/artemidius/Insteadly/pull/33) (`e53d6bd`).** It adds migration
`0008_transcript_segments.sql` (applied set `{1,2,4,5,6,7,8}`; version 3 stays absent),
owner-scoped transcript storage, playback-confirmed assistant/final-STT practice capture, a
provider-gated translation port with a deterministic test fake, an async translation worker,
and owner transcript JSON + snapshot-first SSE with a noindex SPA panel. Normal tests remain
fake/loopback-only; the real-phone, G3a/b/c, legal/provider, live-translation,
consumer/tax/credit-term and retention/support gates remain open. Transcript capture and the
translator are off by default; no retention deletion/export job, notifications, support
console or live provider call was added in 4B.

**MVP Stage 5A (notifications and audited support) merged as
[PR #34](https://github.com/artemidius/Insteadly/pull/34) (`c257b03`).** It adds migrations `0009_notifications.sql` and
`0010_support_audit.sql` (applied set `{1,2,4,5,6,7,8,9,10}`; version 3 stays absent),
durable notification events/outbox/in-app/preferences, exact call-outcome and credit-expiry
sweeps, a log/test-fake-only email worker, the notification centre/preferences and
appointments views, the staff allowlist + just-in-time grant + append-only audit support
read path, and the `insteadly-support`/`insteadly-notify` operator CLIs. Notifications,
email and support default off and are refused in production; no live email/Firebase staff
account/provider is used. Retention/export/delete/operations (5B) merged as PR #35
(`f7a248c`); SEO/pilot (5C) is in review/open as
[PR #36](https://github.com/artemidius/Insteadly/pull/36). See
[docs/notifications.md](docs/notifications.md) and
[docs/plans/mvp-phase5.md](docs/plans/mvp-phase5.md).

**MVP Stage 5B (retention/export/delete + operations) merged as
[PR #35](https://github.com/artemidius/Insteadly/pull/35) (`f7a248c`).** It adds migration `0011_retention_deletion.sql` (applied set
`{1,2,4,5,6,7,8,9,10,11}`; version 3 stays absent): fail-closed owner/counsel retention
policy and legal holds, bounded leased retention/account-deletion jobs with content-free
proof, the Stage 2 deletion extension (provider-first unchanged, active calls cancelled/
waited, financial rows retained with request references detached), the synchronous owner
export (fresh reauth + explicit confirm, allowlisted versioned JSON attachment, no stored
copy), audited reversible call/checkout restrictions, default-off in-process HTTP rate
limits, an optional loopback metrics listener, backup/restore scripts with a local
restore drill (`make test-backup-restore`) and operations runbooks. Retention/export/
deletion/metrics/rate limits default off; production export and the data-deletion worker now require an explicit approved policy/approval record and final legal versions, and none is committed. The Stage 2 provider-first sign-in/account deletion request remains available and leaves the remaining data deletion pending until the approved worker runs.
No 5C/SEO/pilot work was part of 5B, and no live provider/backup/monitoring/payment call
or production claim was made. See [docs/runbooks/README.md](docs/runbooks/README.md) and
[docs/plans/mvp-phase5.md](docs/plans/mvp-phase5.md).

**MVP Stage 5C (SEO/LLM launch measurement + pilot readiness) is in review/open as
[PR #36](https://github.com/artemidius/Insteadly/pull/36) on `feat/mvp-phase5c`.** It adds no migration and changes no product behavior or
indexability: tests lock the private-route/noindex and reviewed-English-only boundary;
owner-run Search Console/Bing/GA4/crawler/referral and prompt-baseline templates are
documented; `insteadly-preflight` is a read-only local readiness report; a deterministic
loopback pilot smoke covers the synthetic journey; and a pilot sign-off checklist names
owners and leaves every live/legal/provider/backup/support gate open. No live
Search Console/Bing/GA4/crawler/email/Stripe/phone/LLM call is made and no pilot or
production launch is claimed. See [docs/runbooks/pilot-readiness.md](docs/runbooks/pilot-readiness.md),
[docs/runbooks/pilot-smoke.md](docs/runbooks/pilot-smoke.md),
[docs/runbooks/seo-measurement.md](docs/runbooks/seo-measurement.md),
[docs/seo/prompt-baseline.md](docs/seo/prompt-baseline.md) and
[docs/plans/mvp-phase5.md](docs/plans/mvp-phase5.md).

C4's conversation engine is proven credential-free against loopback fake Giggy speech and
DeepSeek chat servers plus scripted fake telephony, and the full C4 unit/race suite is green,
plus the historical real-Mistral no-phone live gate (barge-in with clear, deterministic IVR,
hold, outcome repair) that passed before Mistral was retired. C5 adds
the durable orchestration layer: a Postgres `OrderStore` + lease-claiming `SchedulerStore`
(`FOR UPDATE SKIP LOCKED`), an in-process scheduler with opening windows (Europe/Vienna),
bounded concurrency, retry backoff, history-preserving callback requeue, an order-status SSE
stream, and the API-key-gated place-call eligibility endpoint.

C6 adds the M3 web milestone: a React 19 + TypeScript + Vite SPA (register/login, order
form, dashboard with live SSE), served by the same Go binary with the production bundle
embedded behind the `webembed` build tag (the default Go build still needs no Node). User
auth uses opaque 256-bit session tokens, `sha256`-at-rest, `HttpOnly`/`SameSite=Lax`
cookies, and bcrypt password hashes; `auth.mode=cookie` scopes order routes to the owner and
answers `404` for another user's order. Payments are Stripe Checkout Sessions with a
signature-verified `checkout.session.completed` webhook, or a deterministic `stub` provider
(the default) whose authenticated simulate endpoint drives the same `Order.MarkPaid` seam.
`POST /orders/{id}/call` and `INSTEADLY_API_KEY` remain the unchanged C5 dev/ops path;
`Runner.Run` remains the only dial path. Twilio live audio and outbound DTMF remain blocked
on the current **trial** account, so DESIGN's real-phone M1 exit (and the earlier real-phone
M0 exit) is still deferred. C6 deliberately does **not** implement River/a job queue,
per-clinic opening hours (Q3), notifications, refunds/subscriptions, recording persistence,
or production hardening (CSRF token, password reset, email verification, rate limiting).

C7 proves the DESIGN §1.2 swap-anytime promise with a second adapter per capability — Telnyx
for telephony and OpenAI for dialogue — and closes the two deferred hardening gaps:
**recording/transcript flags end-to-end** (two mono WAVs + a post-call transcript through
`ports.BlobStore`, flags default off) and **notifications** (`log`/`webhook` adapters behind
the existing `ports.Notifier`, driven by a deduped hub worker; `notify.provider=off` remains
the default). It changes **no port or domain contract** and adds no module dependency: the
core gains only `internal/core/recorder`, `internal/core/notify`, and one optional
`runner.Config.Recorder` field. Twilio is untouched, and every C7 test runs against in-repo
fake HTTP/SSE/WebSocket servers — **no live call or Telnyx/OpenAI account was used**. Still
out of scope: River/durable outbox, CSRF/reset/email-verify/rate limiting, a Postgres/S3 blob
store, and the Q5 deployment target. See [docs/architecture.md](docs/architecture.md),
[docs/recording.md](docs/recording.md), and [docs/notifications.md](docs/notifications.md).

**MVP Phase 1 Stage 1 (Phase 1A)** is merged as [PR #28](https://github.com/artemidius/Insteadly/pull/28) (`46c23a4`): a server-rendered
public site in the Go binary at `/en/...`, reviewed English page set with the review +
release-allowlist indexability gate, i18n/RTL infrastructure, review-gated legal drafts,
consent UI and an off-by-default public analytics facade, SEO artifacts, and a
server-owned read-only pack/market catalogue with its deterministic expiry contract.
The authenticated SPA moved from `/` to `/app/` (legacy `/dashboard` and `/orders` remain
noindex). See [docs/public-site.md](docs/public-site.md). Stage 1 does **not** close any
Phase 0 gate: legal/counsel sign-off and legal identity, owner contact details for
Help/About, GA4 property and privacy review, Search Console/Bing verification, canonical
origin/domain/DNS/deployment, Firebase/Apple, Stripe test mode, directory data and the
real-phone gate remain open. No live provider/credential was used.

**MVP Phase 1 Stage 2 (Phase 1B)** is merged as [PR #29](https://github.com/artemidius/Insteadly/pull/29) (`36288b6`). It adds Firebase Web/Admin identity, server-side ID-token
verification and opaque-session exchange, server-owned phone verification and sync, account/
legal acceptance/logout/deletion request, reviewed-legal fail-closed guards, migration
`0004_firebase_identity` and the minimal SPA router/i18n/RTL/auth/account surfaces. The
optional Admin-SDK emulator smoke was not run (`firebase-tools` is absent). All Firebase/
provider/Apple/reCAPTCHA/legal/deployment gates remain open; this stage is not a production
launch. See [docs/identity.md](docs/identity.md) and
[docs/plans/mvp-phase2.md](docs/plans/mvp-phase2.md).

**MVP Phase 2 Stage 3A** is merged as [PR #30](https://github.com/artemidius/Insteadly/pull/30) (`3661e64`). It adds the reviewed-directory
domain/store/import/search, a clearly synthetic test-only directory fixture, the call-card
draft/validation/assistant-proposal/explicit-consent/phone-gated confirmation flow, the
confirmed call-request and candidate snapshot seam, and the appointment schema/domain seam.
Migration `0005_directory_call_cards` is additive; the applied set is `{1,2,4,5}` and
version 3 remains absent. The shipping market/directory gates and the separate shipping
call-consent scope remain unavailable in production, so search and confirmation fail
closed. Assistant provider selection defaults to `off` and requires explicit health-data
approval plus existing provider configuration; test fakes are composition-only and no live
LLM, payment, phone or real directory data is used. No Stripe/credits/purchase/call/
scheduler/appointment-creation behavior is included. All G1/G2/D6/phone/Firebase and
deployment gates remain open. See
[docs/directory-and-call-cards.md](docs/directory-and-call-cards.md).

**MVP Phase 2 Stage 3B** is merged as [PR #31](https://github.com/artemidius/Insteadly/pull/31) (`920f51c`). It adds the separate test-mode
call-pack payment path: server-catalogue test Price bindings, idempotent one-time Checkout,
a signed separate pack webhook, purchases with exactly one expiring per-purchase credit
lot, an append-only grant/reserve/consume/release/expire/refund/adjustment ledger,
market-scoped reservations with earliest-expiring-first and reservation-before-expiry
rules, derived owner balances/ledger/purchase APIs, the `/app/credits` purchase UI, the
public pricing CTA and the operator-only `cmd/insteadly-credits` CLI/reconciliation report.
Migration `0006_purchases_credits` is additive; Stage 3B's applied set was `{1,2,4,5,6}` and
version 3 remains absent. Production pack checkout stays disabled because the shipping
market is disabled and tax treatment is still `pending_review`; normal tests use an
in-repo fake Stripe server. No calls/scheduler/appointments/subscriptions/live payments
are added and the legacy `Order.MarkPaid` path is untouched. **The gated real Stripe
test-mode purchase and full refund were run after merge (purchase
`0ab421796077c18fc68ac867fea36a58`, refund `re_1UoCO6V05U9fZyxlIWZEKi5l`); dispute
evidence is unrun. G4, tax/consumer/refund terms, legal/consumer wording, production auth,
G1/G2 and the real phone gate remain open.** See [docs/credits.md](docs/credits.md).

Design of record: [DESIGN.md](DESIGN.md). Chunk plans live in [`plans/`](plans/).

## Quickstart

Requirements: Go ≥ 1.27.4 (the module's `go` directive) and `make` (optional). Node ≥ 22.12
+ npm are needed only for `make build` (SPA embed), `make web`, and frontend development;
the Go-only `make verify` does not need Node.

```bash
make build                # builds the SPA and embeds it -> bin/insteadly (needs Node/npm)
./bin/insteadly           # listens on 127.0.0.1:8080, data in ./data
# public site: http://127.0.0.1:8080/en/ (set INSTEADLY_PUBLIC_SITE_ORIGIN to index locally)
# web app:     http://127.0.0.1:8080/app/ (auth defaults to off; see below)

curl -s http://127.0.0.1:8080/healthz | jq .
curl -s -X POST http://127.0.0.1:8080/api/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{"clinic":{"name":"Praxis Test","phone":"+431234567"},
       "patient":{"full_name":"Max Mustermann","phone":"+436641234567","reason":"test"}}'
```

Zero configuration is required: all providers default to `stub`, storage to `./data`, and
the scheduler is enabled. In the default `auth.mode=off` the web app is a fail-closed
sign-in-disabled screen. The customer app is Firebase-only: use `INSTEADLY_AUTH_MODE=firebase`
with the Firebase web/Admin configuration described in [docs/identity.md](docs/identity.md),
or run the repository's fake-Firebase/Go Playwright fixture for local interactive work
(`make build`, then `cd web && npm run test:e2e`). `INSTEADLY_AUTH_MODE=cookie` and the order
API remain for legacy server-side tests/tooling; the SPA no longer renders the cookie login,
registration or order screens.

For frontend development with hot reload, run the Go API and Vite separately; Vite proxies
`/api`, `/webhooks`, `/healthz`, and `/site` to `127.0.0.1:8080`:

```bash
INSTEADLY_AUTH_MODE=off ./bin/insteadly          # terminal 1 (public site at /en/)
cd web && npm ci && npm run dev                  # terminal 2 -> http://127.0.0.1:5173/ (SPA; sign-in disabled unless Firebase is configured)
```

The Vite SPA is the Firebase customer app. For a local sign-in flow, point it at a
`auth.mode=firebase` API with Firebase web/Admin config, or use the Playwright fixture; the
legacy cookie/order screens are not part of the customer app.

Backend-only builds and CI do **not** need Node: `make verify` uses `make build-go` and the
`web` package compiles its placeholder handler. `make web` runs `npm ci`, the Vite build,
and Vitest. Public pages are SSR by the Go binary; the Vite dev server still serves the
SPA only, while the public site runs at `http://127.0.0.1:8080/en/`.

To let the scheduler dial an order in the no-env/demo flow, make it eligible through the
place-call endpoint (the scheduler picks it up outside opening windows only when the window
allows; the default is Mon–Fri 08:00–18:00 Europe/Vienna):

```bash
curl -s -X POST http://127.0.0.1:8080/api/v1/orders/<id>/call
curl -N http://127.0.0.1:8080/api/v1/orders/<id>/events   # live status SSE
```

The API is described in [docs/api.md](docs/api.md); internals in
[docs/architecture.md](docs/architecture.md), with the call runner/agent engine in
[docs/agent.md](docs/agent.md). `POST /call` is an **eligibility** endpoint, never a
synchronous dialer: `Runner.Run` remains the only dial path.

> macOS note: `/usr/bin/make` is a shim that may fail while `xcode-select` points at a
> broken Xcode. If `make` errors with `xcodebuild ... -find make`, run
> `/Library/Developer/CommandLineTools/usr/bin/make` instead, or `brew install make`.

## Configuration

Configuration comes from environment variables with the `INSTEADLY_` prefix. A
`./.env` file is read when present (one `KEY=VALUE` per line, `#` comments; no quotes
or escapes). Precedence: **process environment > `.env` > defaults**. Unknown
`INSTEADLY_*` names are a startup error (typo protection). Non-prefixed variables are
ignored.

| Variable | Default | Values / notes |
|---|---|---|
| `INSTEADLY_HTTP_ADDR` | `127.0.0.1:8080` | `host:port` |
| `INSTEADLY_HTTP_PUBLIC_URL` | — | public **https** origin Twilio reaches (tunnel URL); required when telephony is twilio in `voice-api` mode; production requires it for secure cookies |
| `INSTEADLY_PUBLIC_SITE_ORIGIN` | — | canonical public site origin (absolute URL, https; loopback http allowed for local/test). Empty = fail-closed noindex + no sitemap. Separate from `HTTP_PUBLIC_URL`. |
| `INSTEADLY_GOOGLE_SITE_VERIFICATION` | — | owner-supplied Search Console meta token; omitted when empty |
| `INSTEADLY_BING_SITE_VERIFICATION` | — | owner-supplied Bing meta token; omitted when empty |
| `INSTEADLY_PUBLIC_ANALYTICS_PROVIDER` | `off` | `off` or `ga4`; GA4 config is emitted only after reviewed privacy/cookie pages exist |
| `INSTEADLY_PUBLIC_GA4_MEASUREMENT_ID` | — | public GA4 measurement id; required only for `ga4` |
| `INSTEADLY_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `INSTEADLY_LOG_FORMAT` | `text` | `text`, `json` |
| `INSTEADLY_TELEPHONY_PROVIDER` | `stub` | `stub`, `twilio`, `telnyx` |
| `INSTEADLY_TWILIO_ACCOUNT_SID` | — | **secret** |
| `INSTEADLY_TWILIO_AUTH_TOKEN` | — | **secret** |
| `INSTEADLY_TWILIO_PHONE_NUMBER` | — | caller ID, E.164 |
| `INSTEADLY_TWILIO_MODE` | `voice-api` | `voice-api`, `sip-trunk` (not implemented; returns `ErrNotImplemented`) |
| `INSTEADLY_TWILIO_RING_TIMEOUT_SECONDS` | `0` | Twilio `Timeout` (0 = Twilio default ~60 s); trial accounts reject this parameter |
| `INSTEADLY_TELNYX_API_KEY` | — | **secret**; required when provider is `telnyx` |
| `INSTEADLY_TELNYX_CONNECTION_ID` | — | Call Control application/connection id; required when `telnyx` |
| `INSTEADLY_TELNYX_FROM_NUMBER` | — | caller ID, E.164; required when `telnyx` |
| `INSTEADLY_TELNYX_RING_TIMEOUT_SECONDS` | `0` | `timeout_secs` (0 = Telnyx default 30 s, else 5..600) |
| `INSTEADLY_TELNYX_WEBHOOK_PUBLIC_KEY` | — | optional Ed25519 public key (base64 or PEM) for webhook/WebSocket signature checks; signed requests fail closed without it |
| `INSTEADLY_STT_PROVIDER` | `stub` | `stub`, `giggy` |
| `INSTEADLY_TTS_PROVIDER` | `stub` | `stub`, `giggy` |
| `INSTEADLY_DIALOGUE_PROVIDER` | `stub` | `stub`, `openai`, `deepseek` |
| `INSTEADLY_OPENAI_API_KEY` | — | **secret**; required only when `dialogue.provider=openai` |
| `INSTEADLY_OPENAI_BASE_URL` | `https://api.openai.com/v1` | absolute **https** URL (a path is allowed; no query/userinfo) |
| `INSTEADLY_OPENAI_DIALOGUE_MODEL` | `gpt-4o-mini` | |
| `INSTEADLY_DEEPSEEK_API_KEY` | — | **secret**; required only when `dialogue.provider=deepseek` |
| `INSTEADLY_DEEPSEEK_API_BASE_URL` | `https://api.deepseek.com` | absolute **https** origin (no path) |
| `INSTEADLY_DEEPSEEK_DIALOGUE_MODEL` | `deepseek-flash` | `deepseek-flash`, `deepseek-v4-pro` |
| `INSTEADLY_STORAGE_PROVIDER` | `local` | `local`, `postgres`; production requires `postgres` (durable sessions) |
| `INSTEADLY_STORAGE_LOCAL_DIR` | `./data` | storage root; also hosts blobs in postgres mode |
| `INSTEADLY_POSTGRES_DSN` | — | **secret**; full libpq/URL DSN, required when provider is `postgres` and in production; also read by the controlled migration/preflight commands |
| `INSTEADLY_PG_BACKUP_DSN` / `INSTEADLY_PG_RESTORE_DSN` | — | **secret**; owner-provided backup/restore script env names; scripts read the value, never echo or pass it in argv |
| `INSTEADLY_BACKUP_CRYPT_CMD` / `INSTEADLY_BACKUP_OFFSITE_CMD` | — | Stage 7E PR4 owner-supplied executable commands for the authenticated encrypted/off-site wrappers; the crypt command must support `encrypt`/`verify`/`decrypt` with authenticated ciphertext; encryption method, key custody and destination remain open owner/ops gates (see [runbooks/backup-restore.md](docs/runbooks/backup-restore.md)) |
| `INSTEADLY_SCHEDULER_ENABLED` | `true` | run the in-process scheduler |
| `INSTEADLY_SCHEDULER_TICK` | `5s` | eligibility scan interval |
| `INSTEADLY_SCHEDULER_MAX_ATTEMPTS` | `3` | total dial attempts including the first |
| `INSTEADLY_SCHEDULER_MAX_CONCURRENT` | `8` | in-flight `Runner.Run` calls |
| `INSTEADLY_SCHEDULER_LEASE` | `2m` | claim lease (eligibility guard; the call timeout is 6m) |
| `INSTEADLY_SCHEDULER_BUSY_BACKOFF` | `15m` | base retry delay for `busy` |
| `INSTEADLY_SCHEDULER_NO_ANSWER_BACKOFF` | `30m` | base retry delay for `no_answer`/`ivr_dead_end` |
| `INSTEADLY_SCHEDULER_ERROR_BACKOFF` | `5m` | base retry delay for `error` |
| `INSTEADLY_SCHEDULER_WINDOWS` | Mon–Fri 08:00–18:00 Europe/Vienna | JSON opening windows `[{"dow":"mon","start":"08:00","end":"18:00"},…]` |
| `INSTEADLY_API_KEY` | — | **secret**; Bearer key for `POST /call`; empty disables auth (dev only) |
| `INSTEADLY_API_IDEMPOTENCY_TTL` | `10m` | in-process idempotency-key lifetime |
| `INSTEADLY_ENVIRONMENT` | `development` | `development` or `production`; production requires `auth.mode=firebase`, `storage.provider=postgres` and an `https://` `http.public_url` |
| `INSTEADLY_AUTH_MODE` | `off` | `off` (C5 unauthenticated API), legacy dev/test `cookie`, or `firebase` |
| `INSTEADLY_AUTH_METHODS` | `password` | comma list of `password,phone,google,apple`; non-empty in firebase mode; production admits only live-verified `password` and `google` (phone/Apple are refused until their provider configuration and smokes exist) |
| `INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE` | — | owner-approved temporary pre-call/credit-use notice required with the 7F temporary live checkout; no copy is invented here |
| `INSTEADLY_AUTH_SESSION_TTL` | `24h` | session lifetime; also the cookie `Max-Age` |
| `INSTEADLY_AUTH_COOKIE_NAME` | `insteadly_session` | 1–64 letters/digits/`_`/`-` |
| `INSTEADLY_AUTH_BCRYPT_COST` | `12` | bcrypt cost, 4–31 (not built in firebase mode) |
| `INSTEADLY_FIREBASE_PROJECT_ID` | — | Admin SDK project/audience; required in firebase mode |
| `INSTEADLY_FIREBASE_API_KEY` | — | public browser API key; required in firebase mode; never logged/summarized |
| `INSTEADLY_FIREBASE_AUTH_DOMAIN` | — | public Firebase Auth domain; required in firebase mode |
| `INSTEADLY_FIREBASE_APP_ID` | — | public Firebase app id; required in firebase mode |
| `INSTEADLY_FIREBASE_CREDENTIALS_FILE` | — | optional server credentials path; empty = ADC; never committed/logged |
| `FIREBASE_AUTH_EMULATOR_HOST` | unset | standard Admin SDK selector; development/test only; refused in production |
| `INSTEADLY_PAYMENTS_PROVIDER` | `stub` | `stub` (simulate checkout) or `stripe` |
| `INSTEADLY_STRIPE_SECRET_KEY` | — | **secret**; required when provider is `stripe` |
| `INSTEADLY_STRIPE_WEBHOOK_SECRET` | — | **secret**; required when provider is `stripe`; `whsec_…` |
| `INSTEADLY_STRIPE_PRICE_ID` | — | one Stripe Price id for the prototype Checkout Session |
| `INSTEADLY_RECORDING_ENABLED` | `false` | master recording gate (DESIGN.md §3.4); C7 makes it effective |
| `INSTEADLY_TRANSCRIPT_ENABLED` | `false` | legacy C7 post-call transcript flag (requires the master gate); unchanged by 4B |
| `INSTEADLY_CALL_TRANSCRIPT_ENABLED` | `false` | Stage 4B call-request transcript capture/store/SSE; requires a reviewed retention value; production calls require it |
| `INSTEADLY_CALL_TRANSCRIPT_RETENTION` | — | required duration when call-transcript capture is enabled; no invented default |
| `INSTEADLY_TRANSLATOR_PROVIDER` | `off` | `off`, `openai` or `deepseek` (reuses existing dialogue provider credentials) |
| `INSTEADLY_TRANSLATOR_HEALTH_DATA_APPROVED` | `false` | explicit health-data approval required for a real translator; provider config alone is insufficient |
| `INSTEADLY_TRANSLATOR_TIMEOUT` | `20s` | one translation provider request bound; translation never blocks the call |
| `INSTEADLY_TRANSLATOR_MAX_ATTEMPTS` | `3` | bounded translation attempts before the segment becomes `failed` |
| `INSTEADLY_AUDIO_ENABLED` | `false` | persist WAV audio (requires the master gate); see [docs/recording.md](docs/recording.md) |
| `INSTEADLY_NOTIFICATIONS_ENABLED` | `false` | Stage 5A durable notifications; requires a policy file; production requires the Stage 7E approval/7A legal gates and fails closed without them |
| `INSTEADLY_NOTIFICATIONS_POLICY_FILE` | — | notification policy JSON path; required when notifications are enabled; the only committed artifact is the provisional/unreviewed development fixture `deploy/phase6f/notifications-policy.provisional.json` (no owner/counsel-reviewed or production policy is committed). Production requires the versioned categories/templates/catalog shape |
| `INSTEADLY_NOTIFICATIONS_APPROVAL_FILE` | — | owner/counsel approval record naming the exact policy, template, confirmation-catalog and final terms/privacy versions; required for production notifications and refused without enablement |
| `INSTEADLY_NOTIFICATIONS_TICK` | `30s` | notification sweep/email worker tick |
| `INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER` | `off` | `off`, `log` or `resend`; production requires `resend` and remains fail-closed without the approved gate/secrets; `fake` is test-only and never selectable |
| `INSTEADLY_NOTIFICATIONS_EMAIL_FROM` | — | sender address, bare or display-name form; required when email is enabled; the product value is `Insteadly <contact@insteadly.org>` |
| `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY` | — | **secret**; required for keyed bounce/suppression hashing when email is enabled |
| `INSTEADLY_RESEND_API_KEY` | — | **secret**; required when `notifications.email_provider=resend`; registered as a secret and never logged/summarized |
| `INSTEADLY_RESEND_WEBHOOK_SECRET` | — | **secret**; Resend/Svix `whsec_...` feedback-signature secret; required for production notifications and the signed `/webhooks/email/resend` route |
| `INSTEADLY_CREDIT_EXPIRY_INTERVAL` | `0` | `0` = off; positive wires the existing periodic `ExpireDueAll` before notification derivation |
| `INSTEADLY_SUPPORT_ENABLED` | `false` | Stage 5A audited support read path; requires Firebase auth mode; refused in production |
| `INSTEADLY_SUPPORT_MAX_GRANT_TTL` | `1h` | hard just-in-time grant ceiling enforced always (positive, at most 24h; CLI included); not a legal period |
| `INSTEADLY_RETENTION_ENABLED` | `false` | Stage 5B retention/account-deletion workers; requires a reviewed policy file; production also requires the approval record and final legal versions; keep off while using the provisional export-only artifact |
| `INSTEADLY_RETENTION_POLICY_FILE` | — | retention+export policy JSON path; also wires owner export while workers stay off; required when retention is enabled; the only committed artifact is provisional/not-owner-reviewed `deploy/phase6c/retention-policy.provisional.json` |
| `INSTEADLY_RETENTION_APPROVAL_FILE` | — | owner/counsel approval record matching the policy and final terms/privacy versions plus the deletion-confirmation decision; required for production export and the data-deletion worker (the Stage 2 provider-first sign-in/account deletion request stays available); no approval is committed; strict JSON, unknown/missing fields fail startup |
| `INSTEADLY_RETENTION_TICK` | `30s` | scheduled retention tick |
| `INSTEADLY_RETENTION_BATCH` | `100` | bounded retention batch size (1..1000) |
| `INSTEADLY_ACCOUNT_DELETION_TICK` | `30s` | account-deletion data worker tick |
| `INSTEADLY_METRICS_ENABLED` | `false` | separate loopback-only Prometheus-text listener serving `/metrics` and the `/readyz` storage/migration/backup readiness check; no alert provider, route, thresholds or on-call is shipped |
| `INSTEADLY_METRICS_ADDR` | `127.0.0.1:9090` | loopback-only metrics/readiness listener address |
| `INSTEADLY_BACKUP_MARKER_FILE` | — | owner path written by the backup scripts only after success (encrypted wrapper after the off-site put); the non-secret timestamp marker is mode `0644` and its directory must be service-readable/traversable; exposes its age on `/readyz` and `/metrics`; requires `INSTEADLY_METRICS_ENABLED=true` and `INSTEADLY_BACKUP_MAX_AGE`; without it `/readyz` is `503`/`not_configured` |
| `INSTEADLY_BACKUP_MAX_AGE` | — | owner-supplied positive backup-age threshold required with `INSTEADLY_BACKUP_MARKER_FILE`; no default is committed; a missing/stale/unconfigured marker monitor makes `/readyz` fail |
| `INSTEADLY_RATE_LIMITS_ENABLED` | `false` | in-process HTTP rate limits (not a security boundary; existing durable caps remain); the bucket map is bounded and production requires explicit proxy/class values |
| `INSTEADLY_RATE_LIMITS_JSON` | — | per-class rate-limit overrides; unknown classes fail startup; production requires every class to be explicit (no final production values are committed) |
| `INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES` | — | comma-separated IP/CIDR list whose `X-Forwarded-For` is trusted only when it is the immediate peer; empty trusts no proxy; required for production rate limits; owner supplies the reverse-proxy addresses |

Stage 4B uses the `INSTEADLY_CALL_TRANSCRIPT_*` prefix for its new gate so enabling the
call-request transcript cannot silently activate the legacy C7 post-call recording
transcript flag above. The recorder remains untouched and audio stays off for call
requests. For compatibility with the approved plan wording, the plan-named pair
`INSTEADLY_TRANSCRIPT_ENABLED=true` + `INSTEADLY_TRANSCRIPT_RETENTION=<duration>` is also
accepted for 4B capture; the legacy flag alone keeps its original C7 meaning and does not
enable call-request capture.
| `INSTEADLY_GIGGY_API_KEY` | — | **secret**; required when `tts.provider=giggy` or `stt.provider=giggy` |
| `INSTEADLY_GIGGY_API_BASE_URL` | `https://api.giggy.ai` | absolute **https** origin |
| `INSTEADLY_GIGGY_TTS_VOICE` | `912cc55b-d819-5eda-9d89-df2ec59bb565` | Giggy voice UUID (`Adler B.`) |
| `INSTEADLY_GIGGY_TTS_MODE` | `fast` | `fast` (signed MP3, cheaper default) or `streaming` (progressive PCM) |
| `INSTEADLY_NOTIFY_PROVIDER` | `off` | `off` (no notifier/worker), `log`, `webhook` |
| `INSTEADLY_NOTIFY_WEBHOOK_URL` | — | **secret**; required when provider is `webhook` |
| `INSTEADLY_NOTIFY_WEBHOOK_CHANNEL` | `email` | `email`, `sms` |

Stripe mode additionally requires `INSTEADLY_HTTP_PUBLIC_URL` (Checkout success/cancel URLs
are absolute) and is the only configuration that mounts the signed webhook route. The stub
payments provider and `auth.mode=off` remain the zero-configuration defaults. Firebase mode, its credential/
reviewed-legal requirements and all open external gates are documented in
[docs/identity.md](docs/identity.md); Stage 7B's production Postgres/HTTPS/Admin startup
gates and blocked owner actions are in
[docs/runbooks/auth-production-readiness.md](docs/runbooks/auth-production-readiness.md).
No Firebase project, provider, Apple Service ID, authorized domain, reCAPTCHA/phone quota,
Admin credential or reviewed legal version is committed or claimed.

Secrets are never logged; startup logs and `/healthz` use a sanitized summary. `.env`
is git-ignored and must never be committed. Only `INSTEADLY_*` names are read: the
unprefixed `TWILIO_*` variables in an existing `.env` must be mirrored (or exported) as
`INSTEADLY_TWILIO_*`. Twilio setup, the public tunnel, and the live-call test are described
in [docs/twilio.md](docs/twilio.md).

Configuring a provider whose adapter does not exist yet fails fast with a clear
`not implemented (lands in chunk Cx)` error instead of a half-wired process.

Giggy TTS and STT setup, their REST fast/streaming TTS / live-WebSocket STT / batch (mode=fast)
protocols, and the TTS 24→16 kHz conversion are described in [docs/giggy.md](docs/giggy.md).
DeepSeek dialogue setup, its OpenAI-compatible protocol with DeepSeek's request deltas, and
the non-temporary 402 billing note are described in [docs/deepseek.md](docs/deepseek.md).

## Payments / Stripe (MVP)

**MVP path (on `main`):** one-time **call packs** + expiring credits (Phase 6D / Stage 7C engineering). Default local path is stubs: `INSTEADLY_PAYMENTS_PROVIDER=stub`, `INSTEADLY_CALL_PACKS_MODE=disabled` (or leave unset). Legacy C6 `Order.MarkPaid` / `INSTEADLY_STRIPE_PRICE_ID` Checkout is **not** the customer pack path.

**Parked wrong turn:** Stripe **Billing / Invoicing / subscriptions** experiment lives only on `wip/stripe-billing-experiment` (`fa5260b`). **Do not merge** it into MVP; do not configure Billing products for the app.

Point to existing runbooks (do not invent flows):
- Contracts: [`docs/credits.md`](docs/credits.md)
- Live pack readiness / owner inputs: [`docs/runbooks/stripe-live.md`](docs/runbooks/stripe-live.md)
- Stage plan history: [`docs/plans/7c-stripe-live.md`](docs/plans/7c-stripe-live.md) (engineering already on main; live gates still owner-blocked)

**Local run + deferred payments:** `make run` or `go run ./cmd/insteadly` (or `make build-go` + `./bin/insteadly`) with zero Stripe config; hit `/healthz`. **Payments stay deferred** until the service and phone-call path work; enabling test/live packs is owner-gated and not this stage.

## Development

| Command | What it does |
|---|---|
| `make build` | build the SPA and `bin/insteadly` with the bundle embedded (`webembed`); needs Node |
| `make build-go` | backend-only build (placeholder SPA); no Node, used by `make verify` |
| `make web` | `cd web && npm ci && npm run build && npm test` (Vite build + Vitest) |
| `make web-build` | `cd web && npm ci && npm run build` (no tests) |
| `make web-e2e` | build the embedded binary and run Playwright/axe against loopback (one-time `cd web && npx playwright install chromium`) |
| `make run` | `go run ./cmd/insteadly` |
| `go run ./cmd/insteadly-preflight` | read-only Stage 5C local readiness report (no mutation/live provider call; owner gates print open) |
| `make test` | `go test -race -count=1 ./...` |
| `make test-postgres` | `go test -tags postgres -count=1 ./...`; **requires Docker** (testcontainers `postgres:16-alpine`), not part of `verify` |
| `make cover` | tests with coverage + one-line total |
| `make live-test` | **opt-in** real Twilio call (`-tags live`); needs a public tunnel, credentials and credit |
| `make live-test-giggy` | **opt-in** real Giggy smoke (`-tags live`); needs `LIVE_GIGGY=1` and `GIGGY_API_KEY` |
| `make live-test-deepseek` | **opt-in** real DeepSeek smoke (`-tags live`); needs `LIVE_DEEPSEEK=1` and `DEEPSEEK_API_KEY` |
| `make live-test-m0` | **opt-in** real Giggy+DeepSeek, no-phone full-chain M0 loop (`-tags live`); needs `LIVE_GIGGY=1`, `LIVE_DEEPSEEK=1`, `GIGGY_API_KEY`, `DEEPSEEK_API_KEY` |
| `make live-test-m1` | **opt-in** real Giggy+DeepSeek, no-phone M1 loop (`-tags live`); same gates as `live-test-m0` |
| `make live-test-m0-phone` | **deferred** real-phone M0 (`-tags live`); needs `LIVE_M0_PHONE=1`, `LIVE_TWILIO=1`, `LIVE_GIGGY=1`, `LIVE_DEEPSEEK=1`, `GIGGY_API_KEY`, `DEEPSEEK_API_KEY`, `TEST_PHONE`, Twilio config, a tunnel and an **upgraded** Twilio account; rings a real phone |
| `make live-test-m1-phone` | **deferred** real-phone M1 (`-tags live`); same gates as `live-test-m0-phone` (plus `LIVE_M1_PHONE=1` and optionally `LIVE_M1_IVR=1` + `TEST_IVR_PHONE`); rings a real phone |
| `make verify` | `lint` + `test` + `check-deps` + `build-go` (Go-only, no Node/Docker/credentials) |
| `make lint` | gofmt check + `go vet` (+ `golangci-lint` when installed) |
| `make check-deps` | fails if `internal/core` imports an adapter (hexagon guard) |
| `make fmt` | `gofmt -w .` |
| `make clean` / `make clean-data` | remove `bin/` / `data/` |

Dependencies (Go): `github.com/coder/websocket` v1.8.15 (Twilio and Telnyx Media Streams and
Giggy live STT WebSocket), `github.com/jackc/pgx/v5` v5.13.0 (Postgres driver/pool, C5),
and `github.com/stripe/stripe-go/v87` v87.1.0 (Checkout + signed webhooks, C6). C6 also
promotes `golang.org/x/crypto` v0.58.0 to a direct dependency for bcrypt. **C7 adds no
module dependency** (Telnyx/OpenAI/recorder/notifier use only stdlib + the existing
`coder/websocket`). Stage 6 adds `github.com/hajimehoshi/go-mp3` v0.3.4 (pure Go, no cgo) to
decode the fast TTS MP3 artifact; MP3 test fixtures are committed and never generated at
test/runtime. The standalone doctors/facilities importer adds
`github.com/xuri/excelize/v2` v2.11.1 (XLSX input, pure Go, no cgo); it is not imported by
the server.
`github.com/testcontainers/testcontainers-go` v0.45.0 and its Postgres module are
**test-only** and build-tagged `postgres`. No ORM and no second SQL driver. Frontend
dependencies are pinned in `web/package-lock.json` (React 19, Vite 8, TypeScript 7, Vitest
5); there is no router, state library, or ORM. A further dependency needs a plan-level
decision.

### Layout

```
cmd/insteadly/            process entrypoint (config -> app -> http.Server; drains runner
                          before HTTP shutdown)
cmd/insteadly-doctors-import/
                          standalone download/validate/import CLI for the unverified
                          doctors/facilities landing schema
internal/core/domain/     pure types + order state machine (stdlib only)
internal/core/ports/      the six+1 port contracts the core consumes
internal/core/agent/      answered-call loop: greeting, M0 gate, STT, tools, TTS
internal/core/runner/     single-attempt call runner: claim, dial, events, Finish, Hangup
internal/core/scheduler/  eligibility loop, windows, retries, callback requeue
internal/core/events/     in-process order-status hub (runner/scheduler → SSE)
internal/core/recorder/   recording-flag resolution, WAV/transcript capture + persistence (C7)
internal/core/transcript/ 4B owner transcript service, sequence/retention, translation worker + SSE hub
internal/adapters/translator/{fake,llm}/ deterministic test fake and provider-gated real translator
internal/core/notify/     terminal-outcome → notification worker with dedupe (C7)
internal/core/auth/       register/login/logout, opaque sessions, sha256-at-rest
internal/core/catalogue/  read-only pack/market resolver (effective windows, market fallback)
internal/core/validity/   deterministic calendar-month pack expiry contract
internal/core/config/     env loader, validation, secret-safe summary
internal/doctors/         standalone doctors/facilities landing pipeline + Postgres
                          store (not wired into the app)
internal/adapters/        implementations: storage/local, storage/postgres, stub,
                          telephony/{twilio,telnyx}, stt/giggy, tts/giggy,
                          dialogue/{openai,deepseek}, notify/{log,webhook},
                          password/bcrypt, payments/{stub,stripe},
                          catalogue/embedded (read-only seed)
internal/app/             composition root (the only core+adapters importer)
internal/httpapi/         JSON API, public catalogue/markets, auth/checkout/webhook routes,
                          middleware, error envelope
internal/publicsite/      SSR public site: content JSON, templates, SEO/indexability, assets
web/                      React+TS+Vite SPA; embedded only under the webembed build tag
```

Dependency law (enforced by `make check-deps`):

```
cmd → internal/app, internal/httpapi, internal/core/config
internal/app → core/{agent,runner,config,ports,domain} + adapters  (composition root only)
internal/httpapi → core/{ports,domain,config} + app
internal/adapters/* → core/{ports,domain}
internal/core/agent → core/{ports,domain} + stdlib/log/slog
internal/core/runner → core/agent + core/{events,ports,domain} + stdlib/log/slog
internal/core/scheduler → core/{events,ports,domain} + stdlib/log/slog
internal/core/events → internal/core/domain + stdlib
internal/core/auth → core/{ports,domain} + stdlib only (no bcrypt)
internal/core/config → stdlib only (no pgx/stripe-go/bcrypt; adapters parse their settings)
internal/core/catalogue → core/{domain,ports} + stdlib
internal/core/validity → stdlib only
internal/core/ports → internal/core/domain
internal/core/domain → stdlib only
internal/publicsite → core/{config,catalogue,ports,domain} + stdlib/x/text (never app/adapters)
internal/adapters/catalogue/* → core/{domain,ports}
```

## CI/CD

GitHub Actions runs on every push to `main`, every pull request, and on demand
([ci.yml](.github/workflows/ci.yml)):

| Job | Checks |
|---|---|
| **Lint & format** | `gofmt -l`, `go vet`, `make check-deps` (hexagon guard), golangci-lint |
| **Test (race)** | `go test -race -count=1` with coverage; `coverage.out` uploaded as an artifact |
| **Build & smoke test** | `make build` (sets up Node, builds the SPA with `webembed`), boots the binary against a temp data dir, checks `/healthz` and a real order create; uploads the binary on `main` |
| **Web browser & accessibility** | installs Playwright chromium and runs `make web-e2e` against the embedded binary on loopback (content, no-JS, consent, allowlist, axe, mobile/RTL) |

Releases ([release.yml](.github/workflows/release.yml)) are cut from `v*` tags: the
workflow re-runs the tests, cross-compiles `linux/{amd64,arm64}` and `darwin/{amd64,arm64}`
with the tag as `main.version`, writes `checksums.txt`, smoke-tests the Linux artifact, and
publishes a GitHub release (marked pre-release when the tag contains `-`). Deployment is
deliberately not automated yet — the deployment target is still open (DESIGN.md §6.5), so
the release artifact is the delivery boundary for now.

```bash
git tag v0.1.0
git push origin v0.1.0
```

Action versions are pinned to immutable release tags and kept current by
[Dependabot](.github/dependabot.yml) (weekly, grouped; also watches Go modules).
Lint rules live in [.golangci.yml](.golangci.yml). To reproduce CI locally: `make verify`
(and `make cover`). CI needs only the default `GITHUB_TOKEN` (`contents: read`; `contents:
write` for releases).

## Roadmap

| Chunk | Delivers | Status |
|---|---|---|
| C0 | foundation: hexagon skeleton, config, local storage, stubs, HTTP API | ✅ |
| C1 | Twilio telephony adapter (webhooks, Media Streams, µ-law→PCM16, DTMF) | 🔵 code complete; live audio blocked by Twilio trial |
| C2 | Mistral STT / TTS / dialogue adapters | ✅ code complete; live smoke passed |
| C3 | call runner + agent engine, end-to-end M0 walk | ✅ code complete; real-Mistral no-phone gate passed; real phone blocked by Twilio trial |
| C4 | conversation: VAD/turn-taking, barge-in, IVR, hold, outcome repair | ✅ code complete; real-Mistral no-phone gate passed; real phone blocked by Twilio trial |
| C5 | orchestration: Postgres order store, scheduler, status SSE, place-call | ✅ code complete; make verify + test-postgres green |
| C6 | web app (React+TS registration/order form/dashboard), Stripe payments, cookie auth | ✅ code complete; make verify + npm build/test + webembed + test-postgres green; Twilio/live-phone + Q5 deployment blockers remain |
| C7 | swapability (Telnyx + OpenAI), recording/transcript flags end-to-end, notifications | ✅ code complete; make verify + swapability + recording-matrix + test-postgres green; no live Telnyx/OpenAI call |

See [PROGRESS.md](PROGRESS.md) for the authoritative status and session log.
