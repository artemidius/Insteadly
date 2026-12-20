# Stage 7E — Production account operations

**Status:** engineering plan only, 2026-12-20. This plan does not enable production
notifications, support, retention/deletion, the Postgres store, backups, monitoring or
rate limits, and it records no legal/counsel approval. The 7E exit gate is open.
**Branch/base:** `phase7/production-ops` from `origin/main` `df8d007` (after merged
7A/7B/7C). Work only in `/Users/q/Insteadly-phase7`; never use `/Users/q/Insteadly`.
**Host update (2026-12-20):** production Postgres 18 `insteadly_prod` now has migrations
0015 and 0016 applied (verified applied set 1–16, 44 tables). The live service still runs
the old 6F demo/local store; backups remain local plain 14-day with a verified restore;
Resend remains staged. The plan reflects this baseline.
**Inputs:** [Phase 7 production plan](mvp-phase7-production.md) §5.5–§5.6 and the 7E exit
gate; [7A](7a-legal-decisions.md), [7B](7b-firebase-auth.md), [7C](7c-stripe-live.md);
[notifications](../notifications.md); [internal retention policy](../legal/data-retention-policy.md);
the [operations runbooks](../runbooks/README.md).

## 1. Fixed host facts and blockers

The following host facts were established before this plan (2026-12-20). Verify them again
before any operation; they are not code state and not production acceptance evidence.

| Fact | Consequence for 7E |
|---|---|
| Production Postgres 18 is active with database `insteadly_prod`. The verified production applied migration set is **1–16** with **44 tables** (migrations 0015/0016 are applied). The live service does not use it yet. | 7E must take a backup, confirm the 1–16/44-table baseline, apply only subsequent 7E migrations with the release, and verify the exact compiled set. Do not reapply or edit 0015/0016. The database is not yet serving production traffic. |
| A daily backup timer writes **local plain** dumps under `/var/backups/insteadly`, retains 14 days, and one restore drill has been verified. It is **not encrypted at rest and not off-site**. | The current arrangement does not meet the production backup requirement. The 14-day period is an owner setting, not an approved legal backup period. Do not describe these backups as encrypted or off-site. |
| The Resend API key is installed in the root-only `/etc/insteadly/secrets.env`. | Presence only. It does not prove the production sender/domain, SPF/DKIM/DMARC, a webhook signing secret, or owner-approved notification copy. |
| The live host still runs the old 6F demo/local-store service. | The production Postgres store is not live. Do not copy the demo/local store into production or point demo mode at `insteadly_prod`. Switching the host is the coherent production launch, not a 7E feature flag. |
| The 7A legal pages and the provisional notification/retention policy artifacts remain provisional and counsel-unapproved; production startup still refuses the legal gate. | 7E cannot be production-enabled or marked complete before the 7A/legal gate closes. No 7E work may bypass that gate. |

**Owner/ops inputs still missing — do not invent them:**

| Input | Needed for | Not inventable |
|---|---|---|
| Final notification policy and confirmation catalog: categories, channel defaults, which messages are optional vs mandatory, approved copy/template versions, sender/footer identity, public contact and the legal position on unsubscribe/one-click, and the exact required confirmations and timing (withdrawal, support, account deletion, etc.) | Production email enablement, preferences/unsubscribe and confirmation emails | Final wording, mandatory/optional classification, legal notices, unsubscribe rules, sender/contact confirmation, mailbox/support address |
| Named production support operators and roles; mailbox owner; escalation/SLA; who may read ticket messages or health data; who may authorize refunds/credit corrections | Staff allowlist, ticket access, audit, escalation and correction workflow | Staff identities, credentials, permissions, escalation contacts, refund authority |
| Final retention schedule for every class (transcripts, call health, support requests, notifications, email suppressions, legal acceptances and their account-deletion choice, data-rights records, support audit, financial records, backups), legal-hold rules, and export scope choices | The approved retention policy file, scheduled workers, export and account deletion | Periods, retention-on-deletion choices, export scope, hold rules, financial/health retention periods |
| Final legal/counsel sign-off for the 7A pack, DPIA/ROPA/DPAs/TIAs and any legally required confirmation/notice text | Production legal gate and notification/retention obligations | Legal approval and notices |
| Backup encryption/key custody, off-site destination, final backup retention and restore approval | Encrypted/off-site backups and a production restore drill | Encryption method/keys, destination, retention, restore authorization |
| Alert destination/provider, on-call owner, alert thresholds, log/metric retention, monitoring dependencies and production rate-limit values | Production monitoring, alert delivery and limits | On-call names, thresholds, destinations, monitoring accounts |
| Production Postgres DSN/role (if not already installed), migration/backup window and authorization to apply migrations or reuse the database; clean-store decision | Postgres migration and cutover | Database credentials, maintenance window, clean-store/database authorization |
| Production secret inventory/rotation owners and the Resend webhook signing secret (plus the email hash key if absent) | Secret rotation, email feedback webhook and notification send | Secret values, rotation schedule, ownership |

Engineering can build and test the mechanics behind explicit gates. Until these inputs are
supplied and recorded, the correct behavior is a refusal, a disabled workflow or an open
gate — not a production claim.

## 2. What is true in the code and runbooks today

- **Notifications:** the Stage 5A durable service
  ([service](../../internal/core/notifications/service.go),
  [policy](../../internal/core/notifications/policy.go),
  [templates](../../internal/core/notifications/template.go)) has event/outbox state,
  preferences, retries, leases, idempotency and keyed suppression. It handles only
  `call_outcome`, `credit_expiring` and `credit_expired`; there are no confirmation
  categories, no unsubscribe/List-Unsubscribe surface and no live bounce/complaint
  webhook. `ApplyEmailFeedback` is an internal seam. The Resend sender is a development
  provider. Production notifications are explicitly refused in
  [config](../../internal/core/config/config.go) and [app composition](../../internal/app/app.go).
  The legacy C7 notify path is unrelated and stays off.
- **Support:** the Stage 5A service
  ([service](../../internal/core/support/service.go), [HTTP routes](../../internal/httpapi/support.go),
  migration `0010_support_audit.sql`) is a staff-only, GET-only, least-privilege read path
  with a DB operator allowlist, just-in-time grants, append-only audit and audited
  restrictions. There is no customer support intake/ticket queue and no writes from the
  support UI. Production support is refused; staff identity/provisioning is an owner gate.
- **Retention/export/deletion:** the Stage 5B service
  ([service](../../internal/core/dataprivacy/service.go), [policy loader](../../internal/core/dataprivacy/policy.go),
  [export](../../internal/core/dataprivacy/export.go), migration
  `0011_retention_deletion.sql`) has fail-closed policy parsing, holds, bounded leased
  workers, account-deletion state/proof, financial FK detach and a synchronous
  owner-only export. The committed files
  (`deploy/phase6c/retention-policy.provisional.json`,
  `deploy/phase6f/notifications-policy.provisional.json`) are provisional. Production
  retention/deletion workers are refused; no final policy, periods or export choices are
  committed.
- **Store/migrations:** Postgres auth/sessions and the production Postgres/HTTPS gates
  exist from 7B. Migrations are embedded and applied in filename order; the compiled
  release includes through `0018` (7E PR1 notifications and PR2 support migrations), which
  produces 1–18 with **47** public base tables including `schema_migrations`. The
  production database still has the verified 1–16/44 baseline; the live host is still on
  local storage. Stage 7E PR4 adds the controlled operator command
  ([insteadly-migrate](../../cmd/insteadly-migrate/main.go)) with read-only `--check` and
  `--clean-store` plus explicit `--apply`, exact compiled migration-set and table-count
  verification, and a count-only clean-store refusal for demo/test data. It does not run
  a production migration. Production service startup and Postgres operator CLIs no longer
  auto-migrate; they verify the exact compiled set/table count/clean store and refuse
  otherwise, and the 7A legal gate runs before storage is opened. `insteadly-preflight`
  remains read-only and now reports the applied/expected table count and clean-store
  state.
- **Operations:** migration `0011` provided the loopback metrics registry and in-process
  rate-limit middleware; both are off by default. `/healthz` is a liveness/provider
  summary, not a storage/migration readiness check. Stage 7E PR5 adds `/readyz` on the
  same loopback metrics listener (store ping, exact Postgres migration set, owner-supplied
  backup marker age; unconfigured/missing/stale backup monitoring fails readiness so green
  readiness asserts backup freshness), backup success-marker/age gauges with owner-supplied
  service-readable marker path (mode 0644) and max-age threshold, explicit trusted-proxy
  `X-Forwarded-For` handling (right-to-left,
  spoofed prefixes ignored, malformed/oversized fallback to the peer), and a bounded
  in-process bucket map. Production rate limits refuse a missing trusted-proxy list or
  an unset per-class value; metrics, readiness, backup age and rate limits remain
  default-off and no alert provider, threshold, on-call owner, monitoring account,
  trusted-proxy address or final production rate-limit value is committed. The existing
  plain backup/restore scripts ([backup](../../scripts/ops/pg-backup.sh),
  [restore](../../scripts/ops/pg-restore.sh)) remain interim local support; Stage 7E PR4
  adds the owner-supplied authenticated encryption/off-site wrapper capability
  ([encrypted backup](../../scripts/ops/pg-backup-encrypted.sh),
  [encrypted restore](../../scripts/ops/pg-restore-encrypted.sh)) with ciphertext
  verification before upload/decrypt and a synthetic local authenticated restore drill. The production Postgres 18 restore recipe is documented but
  not executed, and encryption method/key custody, off-site destination, final retention
  and restore approval remain open owner/ops gates. The host facts above are the real
  production state.
- **Runbooks:** [retention-deletion](../runbooks/retention-deletion.md),
  [support-access](../runbooks/support-access.md),
  [production-migration](../runbooks/production-migration.md),
  [backup-restore](../runbooks/backup-restore.md),
  [logs-metrics-alerts](../runbooks/logs-metrics-alerts.md),
  [monitoring-rate-limits](../runbooks/monitoring-rate-limits.md),
  [production-account-ops](../runbooks/production-account-ops.md),
  [secrets](../runbooks/secrets.md), [incident-kill-switch](../runbooks/incident-kill-switch.md)
  and [demo-deployment](../runbooks/demo-deployment.md) document the current behavior and
  open gates. They must be updated with the real production procedures, not only local
  test recipes.

## 3. Decisions

1. **Enable through an approved record, not by deleting a refusal.** Replace the blanket
   production refusals only with narrow gates that require a final legal state and an
   owner/counsel approval record matching the policy/template/version being used. Use the
   existing 7C withdrawal-approval pattern. Missing, provisional or mismatched approval
   data must fail startup; a config flag alone never proves approval. Keep the 7A legal
   gate ahead of all of this.
2. **Engineering supplies mechanics; the owner/counsel supplies policy.** Periods, copy,
   mandatory/optional classification, legal notices, staff identity, thresholds and alert
   recipients are versioned artifacts supplied outside the code. No production default
   copy, period, staff account or legal claim may be added in this stage. Development/test
   fixtures remain explicitly non-production.
3. **Separate optional service email from required confirmations.** Optional service
   notifications (`call_outcome`, credit expiry, and any approved additions) remain
   preference-controlled. Mandatory confirmations are a distinct, approved category with
   fixed triggers, channels and timing. Each category's classification comes from the
   approved policy; the code must not decide that a message is "transactional" or
   unsubscribable on its own. No notification contains health, card, transcript, practice,
   doctor, appointment or free-text content.
4. **Unsubscribe must be real and safe.** For categories the policy marks optional, add
   an in-email preference/unsubscribe link and one-click unsubscribe headers. The token is
   opaque and signed; no raw user ID, email address or content appears in the URL, logs or
   audit rows. Saving email-off cancels queued mail for that category. Confirmation
   categories are excluded only when the approved policy explicitly says so.
5. **No post-deletion email without an explicit legal decision.** The provider-first
   account deletion scrubs/tombstones the account email before the data worker runs, so a
   completion email would require retaining that email for a new purpose. The safe default
   is no post-deletion email. If counsel requires a receipt, the approved design must send
   a pre-deletion receipt or use an explicitly approved short-lived encrypted recipient
   record; no hidden retention and no invented wording. The deletion itself must not depend
   on email availability.
6. **Support stays minimal and least privilege.** Add an authenticated support intake
   with a bounded, optional message and a durable in-account receipt; staff list metadata
   through the existing allowlist and read message content only through a scoped,
   audited, expiring grant. No free-text search, bulk export, attachments or unapproved
   staff. `contact@insteadly.org` is the current public contact in the 6F/7A material; the
   owner must confirm that address and name who monitors the mailbox before production
   copy is published. Refund/credit corrections use audited
   operator tooling, not a new support-agent money path.
7. **Retention stays fail-closed and financial records are never purged by the worker.**
   The final schedule, holds, legal-acceptance deletion choice and export scope are
   owner/counsel decisions. Add the new support-request class and any new confirmation
   records to the policy/export/deletion paths without setting a period. Account deletion
   remains provider-first, blocks under active calls/holds, preserves financial/audit
   records, detaches financial request references and proves what was deleted/retained.
8. **Production is a clean, migrated Postgres store — not the demo store.** Take a backup,
   apply the release's remaining migrations and verify the exact set, then verify the
   database has no demo/test accounts, purchases, credits or seeded rows. Never copy the
   local/demo store into `insteadly_prod`. The store switch, demo removal and final launch
   remain the coherent 7F cutover; 7E must not enable a partial production composition.
9. **Ops must be production-grade, not local-test evidence.** The current plain local
   backup, loopback-only metrics with no alert route, and disabled/in-process rate limits
   are not sufficient. Add encrypted off-site backups with a tested restore, a
   readiness/alert path with an owner-supplied destination, and proxy-aware rate limits.
   Destinations, keys, thresholds, on-call and final retention are owner/ops inputs.
10. **Out of scope:** final 7A legal drafting/publication, 7B auth, 7C money movement, 7D
    directory/calls, 7F demo removal/SEO/locales; new prices/subscriptions; new
    channels; staff credential creation; committing secrets or production copy.

## 4. Engineering work

### 4.1 Production notifications, preferences and confirmations

- **Enablement gate.** Replace the blanket production refusals in
  `internal/core/config` and `internal/app` with explicit production gates for
  notifications. Require an enabled, final policy file, matching approved approval record
  and final legal/consent versions, plus the existing sender, hash key, public origin and
  Resend key. Refuse provisional versions, missing approved templates, unknown
  categories or mismatched versions. The 7A production legal gate must still run.
- **Policy and categories.** Extend the policy schema for per-category classification
  (optional service vs required confirmation), approved template/version and channel
  defaults. Define the approved confirmation catalog (which triggers must email, when, and
  whether the receipt is also in-app). Cover the 7C withdrawal receipt/status and the
  support intake receipt only when approved; do not add a confirmation the owner/counsel
  did not require. Final wording is supplied by the approved artifact or a reviewed
  change; production code must not contain a default final template. In-app receipts stay
  available even when email is disabled.
- **Preference/unsubscribe.** Keep the in-account notification preferences. Add an
  opaque signed unsubscribe/preferences token for optional email, a GET confirmation page
  and one-click POST handling with `List-Unsubscribe`/`List-Unsubscribe-Post`. A
  preference change must cancel queued email for that category and be reflected in the
  account. Add email footer/preferences-link copy only from the approved template.
  Mandatory confirmations are unaffected only when the approved policy says so.
- **Resend launch and feedback.** Enable the production `resend` sender only with a
  verified domain/sender, an installed API key, a real email hash key and a public origin.
  Add a signed Resend bounce/complaint webhook (new webhook signing secret), map provider
  message IDs through `ApplyEmailFeedback`, suppress future sends and update outbox state.
  Unknown events are acknowledged; malformed/unsigned events do nothing. Never log
  recipients, subjects, bodies, provider payloads or secrets. Keep idempotency keys and
  retry/backoff behavior. No normal test sends real email.
- **Triggers and integrity.** Derive confirmation events from committed withdrawal,
  deletion and support state with fixed dedupe keys and watermarks (or a durable post-commit
  enqueue); never send inside the payment/deletion transaction. A replay or later status
  change must not duplicate a confirmation. For account deletion follow Decision 5; do not
  retain the scrubbed email silently. Do not backfill historical events.
- **Launch safety.** Keep the existing kill switch (disable notifications and restart;
  cancel a user's queued mail). A failed email must not roll back the underlying
  withdrawal, deletion or support action. Tests cover failure after provider acceptance and
  retry with the same key.

### 4.2 Support intake, staff, access and audit

- **Intake.** Add an authenticated owner-scoped support request record and a minimal
  account UI: fixed safe category codes, an optional bounded message, clear approved notice
  about what not to send, and a durable in-account receipt. No attachments. Email/post
  requests can be recorded by an operator with source/evidence, mirroring the 7C
  withdrawal intake pattern. Do not store free-text messages in logs, metrics, audit
  metadata or tickets. Add a rate-limit class and strict JSON/size limits.
- **Staff queue and access.** Extend the existing operator allowlist, JIT grant and
  append-only audit to support-request metadata and message reads. Staff can see the queue
  metadata with an active operator role; reading a message needs an approved scoped,
  expiring grant for a different actor. Every allowed/denied read is audited in the same
  step and fails closed if audit cannot be written. Add status/close actions with safe
  reason codes; replies go through the owner-designated mailbox (or a later approved
  in-account reply feature), not a new unauthenticated write path. No bulk export or
  free-text search.
- **Corrections.** Document the owner-approved refund/credit correction workflow using
  the existing `insteadly-credits` adjust/withdrawal commands with actor, reason and
  idempotency key. Support agents are read-only unless the owner explicitly grants a
  separate operator role; no support HTTP route moves money.
- **Retention/export.** Add a `support_request` retention class and, when the approved
  export scope permits, include the owner's own requests in the versioned export. Add the
  class to account-deletion handling. Staff audit and financial records keep their
  separate retention rules.
- **Runbook.** Extend [support-access.md](../runbooks/support-access.md) with intake,
  mailbox ownership, queue/grant use, expiry/revocation, escalation, safe reply handling,
  correction workflow and the blocked owner inputs.

### 4.3 Retention, export and account deletion

- **Production gate.** Require the final policy, matching approval record, approved export
  scope and final legal versions before the production retention/deletion worker or export
  path is enabled. The provisional artifacts stay non-production. Remove the blanket
  refusal only after this gate exists; keep the policy parser fail-closed.
- **Policy additions.** Add the support-request class and any new confirmation records to
  the policy schema/validation. No new period has a default. Keep the explicit
  `transcript_segments.mode=record_expiry`, legal-acceptance account-deletion
  `retain`/`delete` choice, retained support audit and code-disabled financial purge.
  Calendar-month/year units remain unsupported unless a later reviewed decision changes
  the parser.
- **Workers and proof.** Verify scheduled plan/apply, holds, active-call blocking,
  provider-first identity deletion, the data worker's per-class proof, financial record
  retention with detached request references, and non-deletable support audit. Ensure the
  account/privacy UI offers no operation that fails in production: export/deletion/support
  controls render only for configured operations, otherwise use the approved unavailable
  state with no dead button.
- **Export.** Bump the export format version for any content-shape change. Include support
  requests only per the approved export scope and keep third-party speech/support-audit
  summaries controlled by explicit policy choices. Preserve the synchronous bounded
  export and fresh-reauth requirement; do not store an unapproved export copy.
- **Deletion confirmation.** Implement only the counsel-approved confirmation behavior
  from Decision 5. Record the decision and legal version; do not promise an email the code
  cannot safely deliver after the account email is scrubbed.
- **Verification.** Use real Postgres tests for policy parsing, holds, retention and
  deletion, and a restored production-copy drill for destructive verification. No real
  customer data, no invented periods and no production credentials in tests.

### 4.4 Production Postgres store, migrations and clean-store checks

- **Migration path.** Add a controlled operator migration path (for example a migration
  command with a read-only `--check` and an explicit `--apply`) or use the release's
  existing controlled path; do not rely on the demo service to migrate `insteadly_prod`.
  Print only safe migration versions/status. Keep migrations transactional, serialized and
  idempotent. `insteadly-preflight` remains read-only.
- **Order of operations.** With owner authorization: take a verified backup; confirm the
  applied set is 1–16 and the 44-table baseline; apply only the release's subsequent 7E
  migrations (0015/0016 are already applied); verify the applied set and expected table
  count match the compiled release; run the clean-store and preflight checks. Do not apply
  0015/0016 again, serve traffic or switch the host in this step.
- **Clean store.** Add a read-only clean-store check (counts only, no content) for
  production: zero demo/test accounts, zero test-mode purchases, zero demo-seeded
  requests/appointments/notifications/credits and no synthetic/test data. The 7C live-mode
  store guard remains a second defense. If the database is not clean, stop and let the
  owner choose a fresh database; do not delete data without backup and approval. Never
  copy `/var/lib/insteadly` data into production.
- **Migration history.** 0015/0016 are merged 7C migrations and are already applied to
  production (verified set 1–16, 44 tables); they must not be edited or reapplied. Assign
  new 7E migrations the next available versions and update the migration-gap,
  expected-set, preflight and backup/restore tests; keep reserved version 3 absent. If a
  revision mismatch is found, add a follow-up migration instead of editing a merged/applied
  file.
- **Compatibility.** The production host is Postgres 18. At minimum verify migrations and
  a restore drill on that major version; local testcontainers do not substitute for the
  production-version drill. Keep the 7B production Postgres/HTTPS gates and do not add a
  7E bypass.

### 4.5 Secrets

- Inventory the production names (Postgres DSN, Firebase credentials, Resend key and
  webhook signing secret, notification hash key, backup/restore env names, future
  telephony/AI/payment keys) with presence/permission checks only. Never print values.
- Keep `/etc/insteadly/secrets.env` root-only and loaded only by the service's systemd
  environment; verify with `systemctl show insteadly -p EnvironmentFiles`, never
  `-p Environment`. Separate non-secret config stays in `insteadly.env`.
- Confirm or generate the notification hash key once; rotate only with an owner-approved
  plan because suppression hashes change. Add the Resend webhook secret. Install/verify the
  production DSN without printing it. Remove any secret accidentally placed in git, logs,
  backups, command lines or evidence; record only the safe incident/rotation evidence.
- Update [secrets.md](../runbooks/secrets.md) with production ownership, rotation and
  verification. Do not create or rotate real credentials in this plan/PR.

### 4.6 Backups and restore

- Keep the daily timer but do not treat the current local plain copy as production-ready.
  Add owner-selected encryption at rest and an off-site copy for every production dump;
  protect access to keys and the destination. The local copy may remain only if it is also
  encrypted and the approved retention allows it. No secrets in dumps.
- Take verified backups before migrations and before the production cutover. Confirm the
  timer actually covers `insteadly_prod`, and record success/failure and backup age.
  Owner sets final retention (the current 14 days is not approved merely by existing).
- Restore drill: restore an **encrypted off-site** copy into a fresh empty target on the
  production Postgres major version, verify the exact migration set and owner-approved
  row/smoke checks, then discard it. Never restore over the live database without explicit
  approval. Record operator, date, artifact, migration set, counts and observed commands;
  no personal data or secrets. Add the expected migration set to the local
  `test-backup-restore` test and runbook.
- Update [backup-restore.md](../runbooks/backup-restore.md) to distinguish the current
  verified local drill from the still-open encrypted/off-site production drill. Use the
  backup to recover, then forward-fix; do not delete financial/audit records for rollback.

### 4.7 Monitoring, health and alerting

- Enable the loopback metrics listener and the owner-approved scrape/monitoring path.
  Keep `/healthz` as a safe liveness/provider summary. Add a loopback-only readiness check
  (for example `GET /readyz` on the metrics listener) that returns 503 when the configured
  store is unreachable or the applied migration set differs from the compiled set; expose
  no row data, email, tokens or secrets. Test DB-down and migration-drift cases.
- Make backup freshness observable (success marker/age) and alert on failure/staleness in
  addition to the existing HTTP, outbox, call, translation, retention/deletion, support,
  payment and credit metrics. Owner sets thresholds; do not add unbounded labels or
  content. Document the alert classes and the exact owner route.
- Use the existing [logs-metrics-alerts.md](../runbooks/logs-metrics-alerts.md) queries and
  add production checks for service down, readiness failing, disk, backup age, email
  backlog/failures, deletion blocked/failed, payment `needs_review`, support audit failures
  and proxy/webhook reachability. Logs for new support/notification/webhook paths must be
  content-free; test sentinel absence.
- Owner must supply the alert destination, on-call ownership and thresholds, then receive
  and acknowledge one real test alert. No alert route is claimed until that is observed.

### 4.8 Rate limits

- Add explicit trusted-proxy configuration for the host reverse proxy. Trust client-IP
  headers only when the immediate peer is an approved proxy address; configure nginx to
  overwrite `X-Forwarded-For` from `$remote_addr` rather than trust the client. Authenticated
  requests remain user-keyed. Add tests for trusted/untrusted peers, spoofed chains, IPv6,
  and `Retry-After`.
- Enable production limits with owner/ops-approved values, including the support-intake
  class, auth, checkout, export, support and transcript classes. Fix the unbounded bucket
  map (bounded eviction/cleanup) before enabling; never log the key. In-process limits are
  acceptable for the current single process, but document that multiple instances need a
  distributed limiter. Per-user call and credit caps remain in force.
- A 429 must be a clean JSON error with `Retry-After`; verify through the production proxy,
  not only a direct loopback request. Do not treat a rate limit as a security boundary or
  use a shared loopback key for anonymous clients.

### 4.9 Runbooks and evidence

- Add a production account-operations runbook covering order of enablement, exact env
  presence checks, secrets, migration/backup window, clean-store verification, approved
  policy/template installation, notification launch and rollback, support staff onboarding,
  retention dry-run/enable, deletion/export verification, monitoring checks and incident
  kill switches. Update the linked runbooks and `docs/runbooks/README.md`.
- Add `docs/evidence/phase7e/README.md` with commit, commands/results, host facts rechecked,
  safe config/presence output and explicit blocked rows. Never include secrets, emails,
  message bodies, health data or provider payloads.

## 5. Tests and evidence

No normal test may send real email, contact Resend, use production credentials, touch the
production host/database or process real personal/health data. Fake Resend/HTTP servers and
synthetic fixtures are mandatory.

- **Standard gates:** `gofmt -l .` clean, `go vet ./...`, `go test ./...`,
  `go test -race -count=1 ./...`, `make verify`, `make test-postgres`,
  `make test-backup-restore` (updated expected migration set), and for web changes
  `cd web && npm run typecheck && npm test && npm run build` plus the relevant Playwright
  specs. Report exact commands/results.
- **Gates/config:** production refuses missing/provisional/mismatched notification and
  retention approvals, missing final legal content and missing secrets; an explicit
  synthetic approved fixture demonstrates the implemented production path without
  weakening the 7A legal gate. A config flag alone cannot enable anything. Unknown env
  values still fail strictly.
- **Notifications:** approved/refused policy and template versions; optional vs required
  category handling; signed unsubscribe token (no raw identifier) and one-click POST;
  preference cancellation; provider feedback signature/idempotency/suppression; retries
  and stable idempotency; no duplicate/backfill; no post-deletion email retention leak;
  no health/content/secrets in state, logs, URLs or audit. Fake Resend server only.
- **Support:** ownership/IDOR, bounded message and strict JSON, rate limits, durable
  receipt, staff allowlist/JIT grant/expiry/revocation, append-only audit, no cross-user
  or bulk access, no content in logs/audit, mailbox/operator intake, retention/export of
  the new class. Web accessibility for the intake and staff views.
- **Retention/deletion/export:** gate refusal and approved fixture; all existing policy
  checks; support class; holds and wildcard; active-call block; provider-first deletion;
  per-class proof; legal-acceptance choice; financial retention/detachment; support-audit
  retention; export bounds and versioned scope; no data in logs. Run against real Postgres
  and a restored-copy deletion drill where practical.
- **Store/migrations:** exact migration set (including new 7E versions and 0015/0016),
  gap/reserved-version rules, clean-store check with synthetic demo/test rows (must fail),
  preflight mismatch, migration ordering and rollback notes. Verify the production-version
  restore/migration drill separately from local testcontainers.
- **Ops:** backup encryption/off-site wrapper with a fake destination, restore from the
  encrypted copy into a fresh target, no secret output; readiness DB-down/migration-drift;
  trusted-proxy/rate-limit tests including spoofing and 429 behavior; backup-age alert
  signal; kill switches stop workers without data loss.
- **Evidence:** record exact local results and the observed blocked refusals. For
  production evidence, record only what was actually observed after approvals: real email
  delivery, webhook event, staff support/audit, deletion/export/retention, encrypted
  restore, alert delivery, migration/clean store and rate limits. Label local fakes and
  restored-copy drills as such.

## 6. Production enablement and exact 7E exit criteria

**Engineering completion (code/runbooks ready; production still blocked):**

1. The blanket production refusals for notifications, support and retention are replaced
   by precise final-legal/approval gates; startup refuses provisional, missing or
   mismatched inputs; the 7A legal gate is unchanged. Tests cover refusal and an explicit
   synthetic approved path.
2. Notification code implements approved copy/version enforcement, optional/confirmation
   categories, preference/unsubscribe, signed Resend feedback, deduplicated triggers and
   failure isolation. Support intake/staff/access/audit is implemented and tested.
   Retention/export/deletion supports the final policy shape and support class without
   built-in periods or financial purge.
3. Controlled migration/clean-store checks, backup encryption/off-site capability and
   updated restore tests, readiness/alerts, trusted-proxy rate limits, production secrets
   procedures and the updated runbooks exist and pass the test gates above.
4. No real credential, provider send, production host change or legal/counsel claim was
   made by the implementation PRs. Evidence records every still-open input.

**Production 7E exit (all must be observed; not met today):**

1. Every §1 owner/counsel input needed for these paths is supplied and version-recorded;
   the final 7A legal gate is open, with no provisional legal pages, policies or
   templates; the coherent production launch is authorized. Production is not enabled
   piecemeal on the demo host.
2. `insteadly_prod` is the production service store (Postgres/HTTPS gates from 7B),
   starting from the verified 1–16/44-table 0015/0016 baseline; a verified backup exists
   before any subsequent 7E migration or cutover; the applied set and table count exactly
   match the release's compiled set including 0015/0016 and 7E migrations; a read-only
   clean-store check shows no demo/test accounts, test-mode purchases, demo credits or
   seeded data; the demo/local store was not copied.
3. A real production email is delivered through Resend to an owner-controlled verified
   address from the approved sender, with observed SPF/DKIM/DMARC and sender-domain
   verification. A real signed bounce/complaint webhook event is accepted and suppresses
   future mail (or an equivalent observed provider event proves the path). An optional
   email's one-click unsubscribe/preference change is observed and stops queued mail. All
   required confirmations are delivered per the approved catalog and wording; no health
   or transcript content appears.
4. A controlled production account creates a support intake; the durable receipt is
   visible; a named, active owner-authorized staff account reads it through the approved
   JIT grant; the allowed/denied audit rows exist and survive; grant expiry/revocation
   works. The owner-designated mailbox/escalation and refund/credit correction workflow is
   recorded. No unapproved staff account exists.
5. On the production-equivalent data path, export works for the controlled account with
   fresh reauth; account deletion completes provider-first and its data worker removes the
   approved health/transcript/notification classes, honors holds, retains financial
   records with detached references and proves the result. Retention dry-run and a
   destructive run on an isolated restored copy (or another approved non-customer method)
   are observed with the final policy; no financial/audit data is purged. The account/
   privacy page offers no operation that is unavailable in production. The deletion
   confirmation behavior matches the recorded legal decision.
6. An encrypted-at-rest, off-site production backup exists and is restored into a fresh
   target on the production Postgres major version; the exact migration set and approved
   smoke/count checks pass; the existing local plain timer is not used as the acceptance
   evidence. Access, key custody and final retention are recorded.
7. Monitoring and readiness are active; `/healthz`, loopback readiness, backup-age,
   outbox/retention/deletion/payment checks are observed; an alert is actually delivered
   to the owner's route and acknowledged; on-call/thresholds/log retention are recorded.
   The kill switches for notifications, support, retention/deletion and dialing are tested
   with no data loss.
8. Required production secrets are present with root-only/least-privilege permissions,
   including the Postgres DSN and Resend webhook signing secret; presence checks, rotation
   ownership and no-secret-in-logs/backups/evidence are recorded. No value is printed.
9. Production rate limits are enabled with trusted-proxy client IP handling; observed
   behavior includes per-class 429/`Retry-After` through the real proxy, rejection of a
   spoofed client header and unattested-IP handling. Per-user call/credit caps remain.
10. The production evidence file records the commit/artifact, date, host, migration set,
    exact commands and redacted results for the above. If any item is absent or blocked,
    7E remains open; do not claim completion from code, tests, configuration, a local
    drill or a demo host.

## 7. PR split

Each PR is separately reviewable, has its own tests/evidence and does not enable
production by itself. Migration numbers are the next unused versions at implementation
time; do not edit merged/applied migrations.

| PR | Scope | Main files | Exit evidence |
|---|---|---|---|
| **7E-PR1 — Production notifications** | Production enablement/approval gate, policy/category/template versions, optional/required classification, preference/unsubscribe and one-click, signed Resend feedback webhook, confirmation triggers, production-path tests and runbook. No final copy unless approved. | `internal/core/notifications`, `internal/core/config`, `internal/core/domain/notify*`, `internal/adapters/email/resend`, `internal/adapters/email` feedback route, `internal/app`, `internal/httpapi`, notification store/migration, `cmd/insteadly-notify`, web preferences, docs | Fake Resend/config/gate/trigger/unsubscribe/feedback tests; production refusal while inputs absent; no real send |
| **7E-PR2 — Support intake, staff access and audit** | Authenticated support request/ticket schema and UI, operator mailbox intake, staff queue with allowlist/JIT grant/audit, status actions, support retention class, CLI/runbook. No staff identities or credential creation. | `internal/core/support`, new support domain/ports/storage, migration, `internal/httpapi`, `cmd/insteadly-support`, web support/account, export/retention integration, docs | Ownership/rate-limit/audit/grant/revocation/IDOR tests; no content leakage |
| **7E-PR3 — Retention, export and deletion enablement** | Production policy approval gate, support-request class, export version/scope, deletion/confirmation behavior per legal decision, workers/UI gating, tests and runbook. No final periods/choices invented. | `internal/core/dataprivacy`, `internal/core/config`, `internal/app`, `internal/httpapi`, storage deletion/export, `cmd/insteadly-retention`, docs | Gate refusals + approved synthetic fixture; Postgres retention/deletion/export tests; no financial purge |
| **7E-PR4 — Store, migrations, secrets and backups** | Controlled migration/clean-store checks, expected-set update, backup encryption/off-site capability and restore test, production secrets/runbook, Postgres-version drill recipe. No production migration/credentials in the PR. | `cmd/` migration/preflight, `internal/adapters/storage/postgres`, `scripts/ops`, backup tests, docs/runbooks | Exact migration set and clean-store refusal tests; restore from encrypted copy; no secrets |
| **7E-PR5 — Monitoring, readiness and rate limits** | Loopback readiness check, backup-age signal/alerts docs, metrics/alert enablement path, trusted-proxy client IP + bounded rate limiter, production defaults/runbook. No alert provider chosen here. | `internal/app`, `internal/httpapi` rate-limit/middleware, `internal/core/ratelimit`, metrics/readiness, scripts/docs | DB-down/migration-drift, spoofing/429/Retry-After, backup age and kill-switch tests |

The actual production migration, service cutover, secret installation/rotation, backup
timer/encryption/off-site setup, alert routing and live acceptance are owner-authorized
host operations after the PRs and approvals — not additional code PRs.

## 8. Exact owner/counsel actions to close 7E

- **Owner/counsel, legal:** close the 7A legal gate; approve the final notification policy,
  confirmation catalog and copy; decide optional vs mandatory and unsubscribe/one-click
  obligations; approve all required confirmation wording/timing and the account-deletion
  confirmation design; approve the final retention schedule, export scope, legal holds and
  financial/health retention; record DPIA/ROPA/DPA/TIA and provider approvals as required.
- **Owner, support:** name staff accounts/roles, mailbox owner/monitoring, escalation/SLA,
  health-data/message access approvers and refund/credit correction authority; authorize
  the initial support onboarding and audit review.
- **Owner/ops, store and secrets:** confirm the production DSN/role and secret file
  permissions; install/generate the notification hash key and Resend webhook secret;
  authorize the backup/migration window and clean-store check; authorize the production
  store cutover through 7F.
- **Owner/ops, backups and monitoring:** choose encryption/key custody, off-site target,
  final backup retention and restore approval; choose the alert provider/route, on-call,
  thresholds, monitoring/log retention and production rate-limit values; receive and
  acknowledge a test alert.
- **Owner, email:** confirm the production sender/public contact and approve a live email
  delivery test; confirm the domain/SPF/DKIM/DMARC and Resend feedback setup. Do not send
  real mail before the approved test.

No row in this list may be replaced by an invented value. Until the required rows are
supplied, keep the corresponding production path disabled and record the exact blocker.

## 9. Risks and mitigations

- **Removing a refusal by accident exposes an unapproved production path.** Replace each
  refusal with explicit approval-record/legal gates and tests for refusal, mismatch and a
  synthetic approved path; never add a bypass flag.
- **Invented copy, periods or staff create legal/operational commitments.** Keep all such
  values in approved artifacts; no production default templates, periods or identities in
  code. Review version mismatches at startup and in tests.
- **A deletion confirmation email conflicts with email scrubbing.** Decide the legal
  requirement before implementing; default to no post-deletion email and no silent
  recipient retention. Do not make deletion availability depend on email.
- **Support messages may contain health data.** Bounded intake, approved notice, no
  attachments, least-privilege JIT access, content-free audit/logs and a finalized
  retention class. Owner/counsel must approve what support may read and how long it stays.
- **The current backup is local plain data.** Do not count it as the production backup
  exit. Encrypt, copy off-site, restrict access and restore from that copy; keep the
  existing timer only as an interim copy until the approved setup is observed.
- **Rate limits behind a proxy can all share one bucket or trust a spoofed header.**
  Configure the trusted proxy explicitly, overwrite client IP at nginx, test spoofing and
  bound memory; document the single-process limitation.
- **Migrations or destructive retention on the wrong store.** Use the explicit migration
  path, exact expected sets, backup-before-migrate, clean-store checks and isolated
  restored-copy drills. Never copy the demo store or restore over live data without
  approval.
- **Owner gates remain open.** A green local suite, a local/plain restore or a plan is not
  production evidence. Keep 7E open and record the concrete blocker.
