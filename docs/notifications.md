# Notifications (C7)

C7 gives the `ports.Notifier` port its first adapters and a small core worker that turns a
terminal order outcome into one outbound notification. There is no real email/SMS provider:
the adapters are `log` (no side effect) and `webhook` (one HTTP POST). A durable outbox,
retries, and webhook signing are later seams.

## Configuration

```bash
INSTEADLY_NOTIFY_PROVIDER=off            # default: no notifier, no worker, App.Notify == nil
INSTEADLY_NOTIFY_PROVIDER=log            # structured log only
INSTEADLY_NOTIFY_PROVIDER=webhook
INSTEADLY_NOTIFY_WEBHOOK_URL=https://…   # secret; required for webhook
INSTEADLY_NOTIFY_WEBHOOK_CHANNEL=email   # email | sms (default email)
```

`notify.provider=off` is the zero-config behavior: `App.Notify` stays nil and no worker is
started, so the process behaves exactly as before C7. The webhook URL is a secret and is
redacted from startup logs/`/healthz` (never its value); `/healthz` reports only
`notify=<provider>`.

## Adapters

`internal/adapters/notify/log`

- `New(log *slog.Logger)`.
- `Send` logs the non-secret envelope at `Info`: order id, channel, recipient, subject, and
  the body's **length**. The body is not logged because it can carry patient context.

`internal/adapters/notify/webhook`

- `New(url, channel string, log *slog.Logger)` (plus `NewWithClient` for tests).
- `Send` POSTs `{"order_id","channel","to","subject","body"}` as JSON with a bounded timeout
  (10 s default). A non-2xx response is a retryable error for the caller; the response body
  is never retained or logged. Transport errors are sanitized so the secret URL (including
  its path) never lands in a log line.
- The configured channel is the default; a non-empty `domain.Notification.Channel` (set by
  the worker's recipient resolution) wins.
- No signatures in v1 — a webhook signing secret is a later seam.

Both implement the existing `ports.Notifier` verbatim; there is no port change.

## Worker

`internal/core/notify` is core (imports `domain`, `ports`, `events`, stdlib only):

```go
cfg := notify.Config{
    Events:   hub,              // events.Subscriber (the existing order-status hub)
    Orders:   storage.Orders(), // recipient resolution
    Users:    authStore,        // optional; nil = no email resolution
    Notifier: notifier,
    Logger:   log,
}
worker, err := notify.New(cfg)
go worker.Run(ctx)
```

- **Trigger:** subscribes to the existing `events.Hub` and reacts only to
  `OrderEvent{Status: finished, Outcome != nil}` — the terminal event the runner already
  publishes after `persist`. No runner change was needed.
- **Recipient resolution:** if `order.UserID != ""` and a Users store is configured,
  `GetUser` → `Channel="email"`, `To=user.Email`; else if `order.Patient.Phone` is non-empty
  → `Channel="sms"`, `To=patient.Phone`; else `Channel="email"`, `To=""` (the log notifier
  still records it; the webhook still posts it). A failed user lookup logs and falls back to
  the patient phone.
- **Dedupe:** keyed `(OrderID, Attempts)` with a bounded (2048-entry) FIFO map. A replayed
  terminal event is ignored; a later attempt is a distinct notification.
- **Format:** a fixed, non-secret subject/body from the outcome:
  - `booked` → "Termin bestätigt" + date/doctor/practice;
  - `callback_needed` → "Rückruf erforderlich" + callback time;
  - `failed` → "Anruf fehlgeschlagen" + reason;
  - `aborted` → "Anruf abgebrochen".
  No patient conversation text, payment data, or free-form detail is included.
- **Best-effort:** each `Send` is bounded (15 s); an error is logged and **not** retried
  infinitely. The worker keeps running for later orders.

## Lifecycle

`App.Start` starts the worker (it must subscribe before the scheduler/runner publish the
first terminal event) and then the scheduler, once. `App.Close` stops the scheduler, drains
the runner, then cancels and waits for the notify worker, and only then closes the event
hub, so the worker can still deliver any final finished event. All of this is
idempotent.

`notify.provider=off` builds neither the notifier nor the worker.

## Known limitation

The worker is a normal hub subscriber, and the hub drops a slow subscriber when its bounded
buffer overflows (it closes that subscription). A slow `webhook` endpoint can therefore drop
a `finished` event; the worker then exits its loop as the hub closes the channel. This is
accepted for C7 and is why the `log` notifier is the low-risk choice; a durable outbox with
retry is the next hardening step.

---

## Stage 5A — durable notifications (separate from the C7 Order path)

Stage 5A adds a durable notification module for Stage 4 call requests and credit lots.
The legacy `internal/core/notify` Order/patient-phone/SMS path above is unchanged and is
not used for these events. No SMS/WhatsApp, live email provider, sender domain or
credential is added in this increment. (Stage 6F below adds the development Resend
sender.) Production notifications remain fail-closed behind the explicit Stage 7E
approval and 7A legal gates described below; no approved policy, copy or sender is
committed.

### Event set and exactness

- `call_outcome` — one per call request that reaches terminal `completed`, generated from
  the committed request/outcome (safe category `booked`, `callback_needed`, `failed`,
  `aborted`). Pre-dial `cancelled` never emits. Completed outcomes whose trusted abort
  source is the owner's `consumer` cancellation are suppressed. Attempts/intermediate
  states never emit.
- `credit_expired` — one per lot derived from the actual append-only ledger
  `expire` entry materialized by the existing `ExpireDue*` primitives.
- `credit_expiring` — optional reminder, only when the reviewed policy supplies a positive
  lead and the lot still has available credits. A zero/consumed or refunded lot never
  reminds.

Dedupe keys are fixed: `call_outcome:<request_id>`, `credit_expired:<lot_id>`,
`credit_expiring:<lot_id>:<expires_at_unix>`. Events are derived by idempotent sweeps over
committed state, never inside call/credit finalization. Per-source watermarks prevent
historical backfill; the first enable initializes them to the enable time. The event row
is recorded even when preferences suppress every channel, so a later preference change
does not replay it. A singleton dispatcher lease bounds concurrent sweepers, and event +
channel rows are inserted in one store transaction.

### Policy, preferences and content

`INSTEADLY_NOTIFICATIONS_POLICY_FILE` must point to a notification policy JSON document
when notifications are enabled. It supplies `version`, all four defaults
(`call_outcomes.{email,in_app}`, `credit_expiry.{email,in_app}`) and an optional
ISO-8601 `credit_expiry_reminder_lead`. Missing/invalid/unknown shapes fail closed. **No
owner/counsel-reviewed or production policy file and no legal/consent period is committed
in the repository.** The only committed file is the Stage 6F development fixture
`deploy/phase6f/notifications-policy.provisional.json`, whose version
`PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed` makes its unreviewed status explicit;
it defaults in-app on and email off. Tests use a synthetic fixture clearly labelled as
such.

Preferences are per category/channel and store all four booleans plus a reviewed locale.
Absence of a row uses the policy defaults. Saving email-off cancels queued email for the
category. Effective locale falls back to the reviewed default.

In-app rows hold only id, kind, safe outcome, subject type/id, optional credit expiry and
read state. Email is supplied by a fixed generic server template with a login-requiring
link to the generic app path and no subject IDs, tracking, attachments or health/card/
transcript/practice/doctor/appointment/reason content. Recipient addresses are resolved
only at send time and are never stored in the outbox; a keyed HMAC hash is used for
bounce/suppression mapping.

### Outbox, sender and configuration

`INSTEADLY_NOTIFICATIONS_ENABLED` (default `false`) starts the loop only with a valid
policy. `INSTEADLY_NOTIFICATIONS_TICK` bounds each pass.
`INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER` is `off` (default), `log`, or `resend` (the
Stage 6F development transactional sender); a `fake` sender exists solely in tests and is
never config-selectable. Enabling email also requires
`INSTEADLY_NOTIFICATIONS_EMAIL_FROM` (bare address or display-name form; the product
value is `Insteadly <contact@insteadly.org>`), the secret
`INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY`, and a configured
`INSTEADLY_PUBLIC_SITE_ORIGIN` for generic links. The `resend` provider additionally
requires the secret `INSTEADLY_RESEND_API_KEY`. The log sender performs no network I/O.
`INSTEADLY_CREDIT_EXPIRY_INTERVAL` (default `0`/off) wires the existing periodic
`ExpireDueAll` and gates **both** `credit_expired` and `credit_expiring` derivation; when
off, neither is claimed even if a reviewed reminder lead exists. Source watermarks are
initialized at enablement time before the first `ExpireDueAll`, and a lot whose expiry
predates enablement is treated as historical (its expiry ledger fact is skipped rather
than notified). Enabling either feature in `production` requires the Stage 7E notification approval
gate, the final 7A legal gate and the production sender/webhook/hash inputs described
in [docs/runbooks/notifications-production.md](runbooks/notifications-production.md);
without them startup refuses. The repository supplies none of those approved inputs.

Email delivery is durable at-least-once: claim with a one-minute lease, max 5 attempts,
exponential backoff from one minute capped at six hours, a stable per-message idempotency
key, and terminal `failed`/`suppressed`/`cancelled` states. Send-time re-checks cover
account status, verified email, preference and suppression. A crash after provider
acceptance leaves the row retryable with the same key; the Resend adapter forwards that
outbox ID as Resend's `Idempotency-Key` and the fake deduplicates. Both local
and Postgres stores reclaim an expired `sending` row and terminalize it as `failed` once
max attempts are exhausted (not left stuck). An internal
`ApplyEmailFeedback(providerMessageID, bounce|complaint)` records a keyed suppression and
future sends for that hash are suppressed. Stage 7E PR1 adds the signed Resend
bounce/complaint webhook; see below and the production runbook.

Operator status/cancel is `cmd/insteadly-notify` (`status` counts/oldest by state with no
recipient/body; `cancel --user` with actor/reason, audited). Tests cover no duplicate/
backfill, consumer-abort and opt-out exclusions, retries/leases/max attempts, suppression,
unverified accounts, and absence of content in templates/logs/state.

## Stage 5A — audited support read path

`INSTEADLY_SUPPORT_ENABLED` (default `false`) enables the support routes and the
`/app/support` staff view. It requires the existing Firebase account session and a DB
allowlist (`support_operators`); a privacy admin creates scoped, expiring grants in
`support_access_grants` for a **different** active staff actor. Stage 7E PR2 adds the
owner support intake/receipt (`/app/support-requests`, `/api/v1/support/requests`) with an
optional bounded message (no attachments), operator email/post intake and fixed-code
status actions via `cmd/insteadly-support`, and the staff queue metadata view; message
content needs a `support_request`/`message` grant and is audited. No self-grant, no
free-text user search, no bulk export, no support money route. `INSTEADLY_SUPPORT_MAX_GRANT_TTL`
(default `1h`, positive and at most 24h) is a hard ceiling enforced **always**, including
when support is disabled and in the CLI; it is not a legal retention period. Production
staff accounts/credentials/provisioning, the mailbox owner and approved notice copy remain
owner gates; support is refused in production.

Reads are metadata (call-request diagnostic with no card/patient/reason/practice/doctor/
transcript text), credit-scoped purchase/lot views, or an explicit transcript-scoped view.
Cross-subject/wrong-scope/expired/revoked/inactive-staff/unknown are safe 404s. Every
authenticated allowed **or denied** read — including `/support/me`, `/support/grants` and
non-staff audit-list denials — appends a content-free `operator_audit_events` row in the
same service step; if audit cannot be written the read fails closed with no content.
Audit is insert/list only; Postgres has an UPDATE/DELETE trigger, and the local adapter
writes an append-only JSONL file. Audit IDs are not FKs to subjects/users so rows survive
account deletion. Audit retention is an open policy gate; no period is invented.
`cmd/insteadly-support` provides `operator add|revoke` and `grant create|revoke|list`
(actor/reason required). Bootstrap is initial-only: it works only for the first privacy
admin while no `support_operators` row exists, never after any operator/admin state exists,
and never bypasses the privacy-admin requirement for revoke. Output contains no raw health
data.

## Stage 5B — retention/account deletion and operations affecting notifications

Notification events, in-app rows, preferences and queued email are part of the reviewed
retention policy; `INSTEADLY_RETENTION_*` (default off) drives scheduled cleanup and the
account-deletion worker. Account deletion cancels the user's pending email, deletes
notification/preference/outbox state and prevents further sends for the tombstoned
account; email suppressions remain keyed hashes only and are retained on account deletion
(recorded as a retained proof step, not blocked by a per-user suppression hold), while
scheduled retention still applies their reviewed policy period. Support audit is retained
and append-only.

`POST /api/v1/account/exports` includes the owner's notification preferences/events/in-app
rows (no recipient address/body; the export is owner-only with fresh reauth + confirm).
The support-audit summary inclusion is an explicit reviewed export-policy flag; staff
identifiers are reduced to role when included. Operations added in 5B: default-off
in-process HTTP rate limits (including `support`, `auth`, `account`, `intake`, `checkout`,
`export`, `transcript`, `general` classes; `429` + `Retry-After`, IP never logged),
audited reversible user `calls`/`checkout` restrictions enforced by the existing call
scheduler/checkout service, an optional loopback metrics listener with fixed low-
cardinality labels, and redacted safe logs. Live email/provider, staff credentials,
production monitoring/backup and distributed-limit gates remain open. See
[docs/runbooks/logs-metrics-alerts.md](docs/runbooks/logs-metrics-alerts.md) and
[docs/runbooks/abuse-response.md](docs/runbooks/abuse-response.md).

## Stage 6F — Resend transactional email (development only)

`INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=resend` selects
`internal/adapters/email/resend`, which implements the existing `ports.EmailSender`; no
second sender, retry loop or preference store is added. The adapter `POST`s the fixed
server template to `https://api.resend.com/emails` with `Authorization: Bearer` and the
stable outbox ID as the `Idempotency-Key`. It sends only `from` (the configured sender,
`Insteadly <contact@insteadly.org>` for the product), one `to` recipient, `subject`, `text`
and optional `html`. It disables redirect following, bounds request/response bodies, and
returns Resend's message `id` on success. A 2xx response without an ID is a retryable
`invalid_response`, never a fabricated ID.

Provider failures use only the safe `ports.EmailDeliveryError` classes: 400/422
`invalid_request` and 401/403 `auth_failed` are terminal; other 4xx (and unfollowed 3xx)
are terminal `provider_rejected`; 408 is retryable `timeout`; 429 is retryable
`rate_limited`; 5xx is retryable `provider_unavailable`; transport/context failures are
retryable `network`/`timeout`; malformed JSON or a missing ID is retryable
`invalid_response`. A 401/403 makes the queued row terminal, so rotating the key does not
revive failed rows. The adapter never logs or returns the key, recipient, subject, body or
provider response body. The worker's five-attempt bounded backoff remains the only retry
policy, and context cancellation/timeout is retryable.

`INSTEADLY_RESEND_API_KEY` is the only Resend API credential, read from that exact
environment name and registered with `secret: true`. Config validation fails with a
key-free error when the provider is `resend` without a usable key, and the config
summary/preflight report only presence flags/versions (never secret values). Stage 7E
PR1 adds the separate `INSTEADLY_RESEND_WEBHOOK_SECRET` signing secret, the signed
`POST /webhooks/email/resend` route and the production approval gate. Production still
refuses startup until those approved inputs and the final 7A legal gate exist.

The Stage 6F policy fixture is `deploy/phase6f/notifications-policy.provisional.json`
(version above). It is a development-only, not owner/counsel reviewed fixture: in-app
defaults on, email defaults off and requires the account's explicit preference. The
personal notifications page reports `email_available=true` once a sender is wired; saving
the in-app/email toggles persists through the existing API. Delivery still requires an
active, verified account email, an opted-in preference and no suppression.

Host-side deployment, the separate demo data store, secret-file presence checks and
rollback are documented in [docs/runbooks/demo-deployment.md](runbooks/demo-deployment.md)
and [docs/runbooks/secrets.md](runbooks/secrets.md). The live host remains
`INSTEADLY_ENVIRONMENT=development`; this is not a production launch.

## Stage 7E PR1 — production notification enablement gates

The code now has the mechanics for production notifications, not their approval:
`config`/`app` refuse production notifications unless the 7A legal gate is open and the
versioned final policy, explicit owner/counsel approval record (matching policy,
template, confirmation-catalog and final terms/privacy versions), sender, hash key,
public origin and Resend API/webhook secrets are present. Missing, provisional or
mismatched inputs fail startup; a config flag alone opens nothing. The repository
commits no production policy, approval record, final template copy, sender/public
contact confirmation, retention period or legal approval.

- **Versioned classification.** A production policy must name every category's
  `classification` (`optional_service` or `required_confirmation`), channel defaults
  and template version; templates carry the approved subject/text and version. Optional
  templates include `{{unsubscribe_url}}`; required confirmations exclude it. The code
  follows the approved classification instead of deciding which messages are
  transactional.
- **Preferences and unsubscribe.** Preferences are generic across the policy's
  categories (including new optional confirmations); the API/UI expose each category's
  effective classification and channel state, while the legacy four booleans remain
  compatibility projections. Optional email renders the approved link and the RFC 8058
  `List-Unsubscribe`/`List-Unsubscribe-Post` headers with an opaque AES-GCM
  authenticated token derived from the email hash secret. The token contains no raw
  user ID, address or content. `GET /unsubscribe` only confirms; `POST /unsubscribe`
  (form or one-click) saves email-off for that category and cancels queued mail.
  Required confirmations refuse unsubscribe, ignore opt-out attempts and follow
  approved channel defaults. `credit_expiring` and `credit_expired` are independently
  classified and controlled; the legacy shared flag is only a compatibility projection.
- **Signed feedback.** `POST /webhooks/email/resend` verifies the Svix-style
  `whsec_...` signature and timestamp window, maps `email.bounced`/`email.complained`
  provider message IDs through `ApplyEmailFeedback`, and suppresses the keyed hash.
  Early signed feedback (before the provider id is linked to the outbox row) is held as
  a safe pending provider-id record and applied once linked, so suppression is never
  dropped; queued rows for the same current recipient are suppressed safely. Pending
  records are scanned with keyset pagination across all pages per dispatcher pass, and
  no TTL is invented while the retention decision is open. Unknown events are
  acknowledged; malformed/unsigned requests change nothing. No recipient, subject,
  body, payload or secret is logged or retained.
- **Approved confirmation catalog and triggers.** The versioned policy now carries a
  validated `confirmation_catalog` artifact (`version` matching the top-level catalog
  version plus approved `confirmations` entries with trigger, optional status, kind and
  delay). Fixed triggers are `withdrawal_received` and `withdrawal_status`; statuses,
  timing and status-specific copy/kinds are selected only from that approved artifact.
  Events are derived by committed-state watermarks with fixed dedupe keys
  (`withdrawal_received:<id>`, `withdrawal_status:<id>`), never inside the withdrawal
  transaction, with no backfill. Enablement is tracked atomically with each trigger's
  watermark: first enablement and re-enablement after a disabled period start at
  enablement time, and initial enablement happens at service start before the first
  tick; an existing store's source cursor is adopted on deployment, a failed start-time
  sync retries with the retained start timestamp, and concurrent first starts are
  serialized. Approved `withdrawal_status` entries share one delay so the ordered status
  cursor cannot be blocked by a mixed-delay earlier fact. Absent categories/catalog
  entries disable triggers. Support-intake/deletion confirmations are not added here;
  deletion has the safe no-post-deletion-email default until counsel decides.
- **Tests.** Fake Resend/SMTP-free servers and synthetic policy/approval/legal/trigger
  fixtures cover approved and refused versions, optional vs required behavior, signed
  tokens and one-click cancellation, signed feedback suppression, stable idempotency and
  no content leakage. No normal test sends real email or calls Resend.

The exact owner/counsel inputs, config names, presence checks and rollback steps are in
[the production notifications runbook](runbooks/notifications-production.md). Production
remains disabled today because those inputs and the 7A legal gate are open.
