# Stage 7E PR1 — production notifications evidence

**Scope:** Stage 7E PR1 code only (PR [#56](https://github.com/artemidius/Insteadly/pull/56), branch `phase7/notifications-production`). This evidence covers the review-fix commits `b9a332e`, `d77e721`, `f1ad62b` and `01bc285` on top of `03c81fa`; production notifications remain **fail-closed** and no live email, provider call, production host or production database operation was performed.

## What is implemented (code, not approval)

- Explicit production enablement gate: the unchanged 7A legal gate runs first, then a strict approval record must match the final versioned policy, templates, confirmation catalog and final terms/privacy versions; sender, hash key, public origin, Resend API and webhook secrets are also required. A configuration flag alone opens nothing.
- Versioned per-category classification (`optional_service` / `required_confirmation`), channel defaults and approved templates. No final notification copy, sender identity, public contact confirmation or legal text is committed.
- Generic per-category preferences across policy categories (including new optional confirmations), with the legacy four booleans kept as compatibility projections. `credit_expiring` and `credit_expired` are independently classified/controlled.
- Opaque AES-GCM authenticated unsubscribe/preference tokens, confirming GET, RFC 8058 one-click POST, queued-mail cancellation and account-side reversal of an unsubscribe where the policy permits. Required confirmations ignore opt-out attempts and have no unsubscribe token.
- Validated `confirmation_catalog` artifact: approved trigger, terminal status, category/template kind and delay select status-specific confirmations and copy. Approved `withdrawal_status` entries must share one delay so the one ordered status cursor cannot block a later shorter-delay status. Enablement state is stored atomically with source watermarks; first enablement happens at service start before the first tick, failed start sync retries with the retained start timestamp, concurrent first starts are serialized, and re-enablement after a disabled period resets the cursor while a deployment over an existing store adopts its existing source cursor instead of resetting it.
- Signed Resend/Svix bounce/complaint webhook with keyed suppression, plus pending provider-id feedback so early signed events are applied after the outbox row stores the provider id/hash. Queued rows for the same current recipient are suppressed; a changed email does not lose unrelated mail. Pending provider-id records are read with keyset pagination across all pages per pass; no TTL/retention period is invented while the retention decision is open.
- Migration `0017_notifications_production.sql` adds the new confirmation kinds, pending provider feedback table and per-category preferences. Preflight/runbooks/docs updated.

## Local verification (all observed on this host, 2026-12-20)

| Command | Result |
|---|---|
| `gofmt -l .` | clean |
| `go vet ./...` | pass |
| `go test -count=1 ./...` | pass |
| `go test -race -count=1 ./...` | pass |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./...` | pass (testcontainers; all packages) |
| `CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore/...` | pass |
| `cd web && npm run typecheck && npm test -- --run && npm run build` | pass (26 files, 158 tests; Vite build pass) |
| `cd web && npx playwright test` | pass (full suite, 130 tests, loopback fixtures only) |
| `CGO_ENABLED=0 go build -trimpath ./cmd/insteadly` and webembed build | pass |
| `go list -deps ./internal/core/...` adapter check | pass (core imports no adapter) |

`make` itself is currently unavailable on this host because the Xcode 16.2 command-line shim breaks the `make` binary; the equivalent commands above were run directly.

New regression tests cover: enablement remove/re-add, first-enable before the first tick, existing-store cursor adoption (local and Postgres), failed Start sync retrying with the start timestamp, serialized concurrent first starts, rejection of mixed withdrawal-status delays, pending provider-id pagination beyond 100 rows, mixed `credit_expiring`/`credit_expired` classification/defaults and per-kind unsubscribe, generic optional/required new categories and unsubscribe reversal through API/UI, approved status-specific catalog kind/delay/copy, catalog validation failures, early signed feedback, queued-row suppression, signed feedback replay, the required-category UI using effective state, and preference legend labels no longer colliding with notification card copy (the pilot e2e duplicate-text regression).

## Production host facts and blocked rows

Production host/database facts were **not** rechecked because this PR performs no host or database operation; the plan's 2026-12-20 fixed host facts remain the baseline (production Postgres 1–16/44-table baseline before this unreleased migration, local plain backups, old demo service, provisional legal content and provisional policy artifacts). No production migration was applied, no service was restarted and no store was copied.

| Required input / exit item | Status |
|---|---|
| 7A final legal/counsel gate and final terms/privacy versions | **BLOCKED** — no counsel approval; shipped legal content remains provisional |
| Final notification policy, approved classification, confirmation catalog, copy/template versions and sender/footer identity | **BLOCKED** — no approved production artifact committed |
| Resend production domain/sender/SPF/DKIM/DMARC and live bounce/complaint webhook configuration | **BLOCKED** — no live provider call or secret installed by this PR |
| Production notification hash key, Resend API key and webhook signing secret | **BLOCKED** — presence-only inputs; no values in this evidence |
| Production store/7A legal gate, controlled live send and acceptance evidence | **BLOCKED** — production remains disabled |
| Post-deletion confirmation legal decision | **BLOCKED** — safe default remains no post-deletion email |

No real email was sent, no Resend endpoint was called, and no production credentials, host changes, legal approval, retention period or final copy were invented. The live host and production database were not touched.

---

# Stage 7E PR2 — support intake, staff access and audit evidence

**Scope:** Stage 7E PR2 code only. Production support remains **fail-closed** (`support.enabled`
still refused in production, 7A legal gate unchanged); no real email, mailbox send, staff
identity/credential, host operation, production migration or production database access was
performed.

## What is implemented (code, not approval)

- Authenticated owner support intake (`/app/support-requests`, `GET/POST
  /api/v1/support/requests`) with fixed safe category codes, optional 2000-character
  message, strict 8 KiB JSON and a durable `SR-` receipt; duplicate idempotency keys return
  the same receipt. No attachments, no free-text search, no bulk export. Customer notice
  copy is not built into the code: the owner/counsel supplies a versioned artifact via
  `INSTEADLY_SUPPORT_NOTICE_FILE`; production refuses unapproved/provisional artifacts,
  and the committed fixture is explicitly provisional/non-production.
  (`GET /api/v1/support/requests` carries the configured notice, or none.)
- Operator email/post intake (`insteadly-support request intake`) with source/evidence for
  the current public contact `contact@insteadly.org`; the CLI never sends mail and prints no
  message content. The owner must confirm the address/monitor and approve production copy.
- Staff queue (`GET /api/v1/support/queue`, `/queue/{id}`) lists metadata for an active
  operator without message content; message content needs an expiring, scoped,
  different-actor `support_request`/`message` JIT grant and every allowed/denied read is
  audited and fails closed if audit cannot be written. Fixed-code status actions
  (`under_review`, `resolved`, `closed`) are audited; replies remain on the owner-designated
  mailbox and there is no money route.
- Migration `0018_support_requests.sql` adds owner-scoped requests, operator evidence,
  append-only request events and the new grant subject/scope, with DB length/label checks
  and append-only triggers. Support-request events are classified as retained
  `support_audit`, counted in the account-deletion proof, covered by the content-free
  audit-summaries export scope, and have no request-row foreign key so a later approved
  request deletion cannot remove retained audit. Local/Postgres stores implement the same
  contract.
- `support_request` retention class: fail-closed policy requires the explicit
  `support_request.retain=true` shape (no period or deletion choice invented), is
  proof-counted as retained on account deletion, and is included in the versioned owner
  export (format version `2`) only when `include_support_requests=true`; the provisional
  fixture keeps that `false`. The `support_intake` rate-limit class is added.
- Support UI/API, `insteadly-support` request commands, API/architecture docs and the
  support-access/retention runbooks are updated. Production support gates and all 7A
  gates remain open; no staff account/credential or mailbox is created.

## Local verification (all observed on this host, 2026-12-20)

| Command | Result |
|---|---|
| `gofmt -l .` | clean |
| `go vet ./...` | pass |
| `go test -count=1 ./...` | pass |
| `go test -race -count=1 ./...` | pass |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./...` | pass (testcontainers; all packages) |
| `CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore/...` | pass |
| `cd web && npm run typecheck && npm test -- --run && npm run build` | pass (27 files, 165 tests; Vite build pass) |
| `cd web && npx playwright test` | pass (full suite, 131 tests, loopback fixtures only) |
| `CGO_ENABLED=0 go build ./...` and the `-tags webembed` binary build | pass |
| `go list -deps ./internal/core/...` adapter check | pass (core imports no adapter) |

`make` itself is unavailable on this host because the Xcode 16.2 command-line shim breaks
the `make` binary; the direct commands above are the equivalents. No production host,
database, mailbox or provider was contacted.

New regression tests cover: owner-scoped intake with optional empty/bounded message and
duplicate idempotency receipts, strict JSON/body limits, cross-user isolation and no
queue/message IDOR, allowlist-only queue metadata, message content only through an
expiring/revoked `support_request`/`message` grant, allowed/denied audit rows with
fail-closed audit failure, operator email/post intake and fixed-code status transitions,
no message content in logs/audit, the new `support_intake` rate class with `Retry-After`,
the support-request retention class (retained with proof, no invented period), export
opt-in scope with format version 2, Postgres append-only request-event and grant-scope
constraints, CLI intake/list/status, the account intake page and staff queue/message UI
(including axe checks in the pilot e2e).

Second review round (same PR, branch updated) fixed and covered: the customer notice now
requires an explicitly versioned artifact and production refuses the provisional fixture
(core parse/gate + app startup tests; e2e asserts the fixture is `provisional`); operator
intake/status writes and their operator audit row are atomic with duplicate-retry audit
tests in the core fake, local store and Postgres; support-request events are classified as
`support_audit`, counted in deletion proof, exported under the explicit audit-summary
scope, and survive request-row deletion in Postgres; the staff UI clears request/message
state on every subject switch, ignores stale async results, gates rendering on the current
matching active grant, and has switching, failed-fetch and expired-grant tests.

Third review round (same PR, branch updated) fixed and covered: operator-audit owner
resolution for `support_request` subjects now falls back to the retained request-event
`request_id` -> `user_id` mapping in Postgres and local storage, so grant/message-read
operator audit remains in owner proof/export after request-row deletion (dedicated
Postgres and local export + account-deletion-proof tests); allowed atomic intake/status
writes (including duplicate retries) emit `insteadly_support_access_total`, with a
content-free metric test. `go test -count=1 ./...`, race, Postgres, backuprestore, web
typecheck/165 tests/build and Playwright 131 were rerun after these fixes.

## Blocked owner/counsel inputs

| Required input / exit item | Status |
|---|---|
| Named production support operators/roles, mailbox owner and monitoring | **BLOCKED** — no staff identity or credential created |
| Owner confirmation of `contact@insteadly.org` and approved intake notice/copy | **BLOCKED** — only a provisional/non-production fixture exists; no approved notice is committed; address confirmation is an owner gate |
| Escalation/SLA, message-access approvers, refund/credit correction authority | **BLOCKED** — no contact, threshold or authority invented |
| Final support-request retention period, on-account-deletion choice, export scope and legal holds | **BLOCKED** — class is retained without an invented period; export defaults off |
| 7A final legal gate and production support enablement | **BLOCKED** — unchanged fail-closed refusal |

---

# Stage 7E PR3 — retention, export and deletion enablement evidence

**Scope:** Stage 7E PR3 code only. Production retention/export/deletion remain
**fail-closed** behind absent owner/counsel inputs; the 7A legal gate is unchanged and
still runs first. No real email, provider call, production host operation, production
database access or destructive production run was performed.

## What is implemented (code, not approval)

- The blanket production retention refusal is replaced by a strict approval gate:
  `INSTEADLY_RETENTION_APPROVAL_FILE` names an owner/counsel record with
  `policy_version`, `terms_version`, `privacy_version`, `deletion_confirmation`,
  `approved_by` and `approved_at`. The composition root matches the policy version and
  the final 7A terms/privacy versions; missing, provisional, malformed, unknown-field or
  mismatched inputs fail startup. A configuration flag alone opens nothing. Development
  test fixtures keep their explicit non-production behavior.
- The approval record records the deletion-confirmation decision. Only
  `deletion_confirmation: "none"` (no post-deletion email) is implemented; pre-deletion
  receipt and short-lived encrypted-recipient designs are refused as not implemented
  because no approved template/trigger or copy is committed. The provider-first deletion
  never sends a completion email and does not depend on email availability.
- The approved support-request class follows the explicit `support_request.retain`
  boolean for account deletion: `true` retains with proof, `false` deletes only the
  owner's request rows, while support-request events and operator audit remain retained
  `support_audit` and are still counted/exported per the explicit audit-summary scope.
  Scheduled retention still has no support-request period. No period, export scope or
  on-deletion choice was invented.
- Owner export format version is `3`; it records the explicit reviewed `export_scope`
  booleans used for the document. The synchronous, bounded, fresh-reauth, owner-only
  export and no server-side copy behavior is unchanged. Support requests remain included
  only when `include_support_requests` is explicitly true.
- The `insteadly-retention` CLI applies the same production approval and 7A legal gate
  before planning/running/deletion status. Preflight reports approval-file presence and
  approval policy version only (no content). The account privacy UI renders export and
  deletion controls only when the server reports the operation configured, otherwise a
  safe unavailable state without a dead button; the account support link does the same.
  Client config reports presence-only `operations` flags.
- Gate refusals use synthetic fixtures; no policy, approval record, final period, legal
  notice, confirmation copy or production credential is committed. No new migration was
  needed for this PR.

## Local verification (observed on this host, 2026-12-20)

| Command | Result |
|---|---|
| `gofmt -l .` | clean |
| `go vet ./...` | pass |
| `go test -count=1 ./...` | pass |
| `go test -race -count=1 ./...` | pass |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./...` | pass (testcontainers; all packages) |
| `CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore/...` | pass |
| `cd web && npm run typecheck && npm test -- --run && npm run build` | pass (27 files, 168 tests; Vite build pass) |
| `cd web && npx playwright test` | pass (131 tests, loopback fixtures only) |
| `CGO_ENABLED=0 go build ./...` and `CGO_ENABLED=0 go build -tags webembed -trimpath -o bin/insteadly ./cmd/insteadly` | pass |
| `go list -deps ./internal/core/...` adapter check | pass (core imports no adapter) |

`make` itself is unavailable on this host because the Xcode 16.2 command-line shim
breaks the `make` binary; the equivalent commands above were run directly.

New regression coverage: approval JSON strictness; missing/provisional/mismatched
policy, legal, approver and timestamp refusals; unsupported deletion-confirmation
designs refusing the gate; service operations refusing a mismatched gate and allowing
Export/Plan/RunRetention/ProcessDeletions with a matching gate; support-request
account-deletion deletion vs retention with surviving audit proof under a matching gate
(local and Postgres); export scope metadata and version `3` for both false and true
scope combinations; client-config operation presence; account/privacy unavailable states
and the provider-first deletion-only availability contract; CLI/preflight approval
handling.

Review fixes (same PR): added a synthetic final-legal approved composition test through
`App.New` that opens the production retention gate and exercises export, retention,
account deletion and support-request deletion; added an approved production CLI plan/run
test and a mismatched-approval composition refusal test; added matching-gate coverage for
all service operations and put the support deletion tests behind a matching gate; added
false/true export-scope assertions and preflight approval presence/version/error tests;
and made the account-deletion boundary explicit in code, UI contract, API/architecture
docs and tests: `operations.account_deletion` advertises the Stage 2 provider-first
request (available with identity, leaves data deletion pending), while
`operations.account_export` and the data-deletion worker require the policy/approval/legal
gate. The tests use synthetic local/test fixtures only; no production host, database,
mailbox or provider was contacted.

## Blocked owner/counsel inputs

| Required input / exit item | Status |
|---|---|
| Final versioned retention policy, periods, legal-acceptance deletion choice and export scope | **BLOCKED** — no final policy or approval record committed |
| Final 7A terms/privacy versions and counsel sign-off | **BLOCKED** — shipped legal content remains provisional |
| Deletion-confirmation legal decision / approved receipt design and copy | **BLOCKED** — only the safe no-post-deletion-email decision is implemented |
| Production retention/export enabled path and any destructive production drill | **BLOCKED** — no production credentials, host access or data touched |

---

# Stage 7E PR4 — store, migrations, secrets and backups evidence

**Scope:** Stage 7E PR4 code only. Production is not enabled: no production migration,
restore, credential installation/rotation, backup timer/key/destination change or host
operation was performed. The production database/host facts were not rechecked; the
plan's 2026-12-20 baseline remains production Postgres 18 `insteadly_prod` at 1–16/44
tables with local plain 14-day backups, the old demo/local service and provisional legal
artifacts.

## What is implemented (code, not approval)

- `cmd/insteadly-migrate` controlled operator path: read-only `--check` requires the exact
  compiled migration set (`1,2,4,...,18`; reserved version 3 absent), exact table count
  (47 public base tables including `schema_migrations`) and zero clean-store markers;
  read-only `--clean-store` prints counts only; explicit `--apply` requires a recorded
  baseline with its exact table count and a clean store, applies only pending compiled
  migrations transactionally, and re-verifies the exact final set, table count and clean
  store. It refuses unknown applied sets and table-count drift rather than guessing.
- Read-only `Store.CleanStoreCounts` counts demo/test accounts, test-mode purchases,
  demo-seeded credit lots/ledger rows, call cards/requests/appointments/notifications and
  synthetic directory practices/doctors. It selects no row content and never mutates.
- `ExpectedMigrationVersions`/`ExpectedTableCount`/`ExpectedTableCountForVersions` record
  the exact compiled and production-baseline sets; `insteadly-preflight` now reports the
  expected/applied table count and clean-store state and fails on set, table-count or
  clean-store drift.
- Production app startup and Postgres operator CLIs no longer auto-migrate. The 7A legal
  gate runs before storage is opened; production then calls the read-only
  `Store.VerifyProductionReady` (exact compiled set, table count and clean-store markers)
  and refuses otherwise. Development/test keeps startup migration behavior. Tests cover
  production app startup and all Postgres CLI open paths against the 1-16/44 baseline
  (refuse without applying), the compiled clean store (start/open), a dirty store, table
  count drift and the legal gate preceding storage.
- `pg-backup-encrypted.sh` / `pg-restore-encrypted.sh` add owner-supplied authenticated
  encryption and off-site command capability. The owner supplies
  `INSTEADLY_BACKUP_CRYPT_CMD` and `INSTEADLY_BACKUP_OFFSITE_CMD`; the crypt command must
  provide `encrypt`/`verify`/`decrypt` with authenticated ciphertext (AEAD or a verified
  MAC bound to the ciphertext). The wrappers verify the ciphertext before upload and
  before decrypt/restore; tampered, wrong-key and missing-key restores fail closed with no
  target change and no temporary plaintext. Encryption method/key custody, destination,
  final retention and restore approval remain owner/ops gates and no value is invented.
  Plain local backup/restore scripts remain as interim support and are not claimed as the
  production exit. `pg-restore.sh` adds `--require-empty`; the encrypted wrapper always
  fetches from off-site, verifies, decrypts into a private temp directory and restores
  only into a fresh empty target.
- Production runbooks updated: [production-migration.md](../../runbooks/production-migration.md)
  (controlled checks and order), [backup-restore.md](../../runbooks/backup-restore.md)
  (plain interim vs encrypted/off-site capability plus the Postgres 18 production restore
  drill recipe), [secrets.md](../../runbooks/secrets.md) (ownership, presence/verification
  and rotation without values), plus pilot/auth/cleanup expected-set references.
- Local backup/restore tests now target genuinely separate fresh databases (the prior DSN
  helper could silently reuse the source database) and verify the authenticated
  encrypted/off-site path including tamper, wrong-key, missing-key, missing-command,
  non-empty-target and no-secret-output refusals.

## Local verification (all observed on this host, 2026-12-20)

| Command | Result |
|---|---|
| `gofmt -l .` | clean |
| `go vet ./...` | pass |
| `go test -count=1 ./...` | pass |
| `go test -race -count=1 ./...` | pass |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./...` | pass (testcontainers; includes Postgres 18 production startup/CLI migration-guard tests) |
| `CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore/...` | pass (Postgres 16 local test image; plain and authenticated encrypted/off-site restore drills plus tamper/wrong-key/missing-key refusals) |
| `cd web && npm run typecheck && npm test -- --run && npm run build` | pass (27 files, 168 tests; Vite build pass) |
| `cd web && npx playwright test` | pass (131 tests, loopback fixtures only) |
| `CGO_ENABLED=0 go build ./...` and `-tags webembed` binary build | pass |
| `go list -deps ./internal/core/...` adapter check | pass (core imports no adapter) |

Local synthetic Postgres 18 migration checks (temporary containers, no production
credentials or data; automated by `cmd/insteadly-migrate`, `internal/app` and the CLI
packages): applying migrations 1–16 and `schema_migrations` confirmed 44 tables;
`insteadly-migrate --apply` moved the set to 1–18 with 47 tables and zero clean-store
counts; `--check` returned `migration_check=ok`. A seeded demo/test account made
`--clean-store`, `--check` and `--apply` refuse. Production app startup and every Postgres
CLI open path refused the 1–16/44 baseline without applying migrations, opened the clean
1–18/47 store, and refused the dirty store and table-count drift; the legal gate ran before
storage. This is local synthetic evidence, not the production migration.

The local host's `pg_dump` is Postgres 16, so the local backuprestore harness uses a
Postgres 16 container; the production restore recipe in
[backup-restore.md](../../runbooks/backup-restore.md) requires Postgres 18 client tools
and a fresh Postgres 18 target and remains an owner-authorized drill. Local testcontainers
are not production restore evidence.

## Production host facts and blocked rows

| Required input / exit item | Status |
|---|---|
| Owner authorization for the production migration window; production Postgres DSN/role | **BLOCKED** — no production migration/DSN credential used or created |
| Confirm production baseline 1–16/44 and clean-store counts | **BLOCKED** — not rechecked; requires the owner-authorized read-only checks |
| Apply 0017/0018 and verify exact 1–18/47 | **BLOCKED** — not run against production |
| Backup encryption method/key custody, off-site destination, final retention | **BLOCKED** — configured as owner-supplied command capability only; no key/destination/retention invented |
| Production Postgres 18 restore drill and restore approval | **BLOCKED** — recipe only; no production restore performed |
| Production timer coverage of `insteadly_prod`, backup age/alerting and final retention | **BLOCKED** — owner/ops inputs; current local plain 14-day backup remains interim |
| Production secret installation/rotation (Postgres, Firebase, Resend, Stripe, notification hash key, backup/off-site credentials) | **BLOCKED** — no credential installed, rotated or printed by this PR |

No production host, database, backup destination, key or credential was touched. No
production migration or restore was run, and 7E remains open.

---

# Stage 7E PR5 — monitoring, readiness and rate limits evidence

**Scope:** Stage 7E PR5 code only. Production is **not** enabled: no alert provider,
alert destination, on-call owner, threshold, monitoring account, trusted-proxy address,
nginx/host change or final production rate-limit value was chosen or installed. No
production host, database, monitoring account, alert or backup timer was touched; the
plan's 2026-12-20 host facts were not rechecked. Metrics/readiness, backup age and rate
limits remain default-off production paths behind the owner/ops gates below.

## What is implemented (code, not approval)

- The separate loopback metrics listener now serves `GET /readyz` beside `/metrics`
  (only when `INSTEADLY_METRICS_ENABLED=true` with a loopback address). Readiness returns
  fixed JSON check codes and `backup_age_seconds`: the configured store is pinged;
  Postgres requires the exact compiled applied migration set (drift returns `503`/`drift`,
  else `unavailable`/`unchecked` when storage is down); local storage reports migrations
  as `not_applicable`. A missing backup marker configuration returns `503` with
  `backup=not_configured`; green readiness (`200 status=ok`) always asserts backup
  freshness as well as storage/migration health. `/healthz` is unchanged as the API
  liveness/provider summary. No row data, email, token, path or secret is returned.
- Backup freshness is observable: the plain backup script writes an RFC3339 UTC success
  marker after `pg_dump`; the encrypted wrapper suppresses the inner marker and writes it
  only after encryption verification and the off-site put. Failures leave the previous
  marker (or none). The marker is a non-secret timestamp and is explicitly written mode
  `0644` so a service user such as `insteadly` can read it when a root backup timer writes
  it; the runbooks require a dedicated root-owned, service-traversable marker directory
  (not the root-only backup/secret directory) and a cross-user `sudo -u insteadly test -r`
  check. The service reads `INSTEADLY_BACKUP_MARKER_FILE` with the owner-supplied
  `INSTEADLY_BACKUP_MAX_AGE` (positive threshold required with the marker; marker requires
  the metrics listener). `/readyz` reports `backup=ok/stale/missing/not_configured` and
  `/metrics` exposes fixed `insteadly_backup_last_success_timestamp_seconds` and
  `insteadly_backup_age_seconds` gauges (missing marker: timestamp `0`, age `NaN`). No
  marker path, threshold, timer change or alert route is committed.
- Rate limits are proxy-aware and bounded. `INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES` is an
  explicit comma-separated IP/CIDR list; `X-Forwarded-For` is honored only when the
  immediate peer matches it, is parsed right-to-left so a client-supplied prefix cannot
  select the bucket, and malformed/oversized headers fall back to the peer. Untrusted
  peers ignore the header entirely; authenticated requests stay user-keyed. The bucket
  map is capped at 10000 entries with expired sweeping and batch eviction of the
  nearest-reset entries. A limited request is the existing clean JSON `429` with
  `rate_limited` and `Retry-After`; limits remain non-security-boundary with durable
  call/credit caps. In production, enabling rate limits refuses a missing trusted-proxy
  list or a missing explicit value for any class (`auth`, `account`, `intake`, `checkout`,
  `export`, `support`, `support_intake`, `transcript`, `general`); no final value is
  invented.
- `insteadly-preflight` reports `backup.marker_file_configured`, `backup.max_age` and
  `rate_limits.trusted_proxies_configured` (presence/state only). README/API/architecture
  docs and the
  [logs-metrics-alerts](../../runbooks/logs-metrics-alerts.md),
  [monitoring-rate-limits](../../runbooks/monitoring-rate-limits.md),
  [production-account-ops](../../runbooks/production-account-ops.md) and
  [backup-restore](../../runbooks/backup-restore.md) runbooks document the enablement
  order, alert classes and remaining owner gates. No alert provider or thresholds are
  shipped.

## Local verification (all observed on this host, 2026-12-20)

| Command | Result |
|---|---|
| `gofmt -l .` | clean |
| `go vet ./...` | pass |
| `go test -count=1 ./...` | pass (all packages; includes preflight) |
| `go test -race -count=1 ./...` | pass |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./...` | pass (synthetic containers; includes real Postgres readiness DB-down/migration-drift) |
| `CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore/...` | pass (includes marker mode 0644 and success/failure/off-site-failure checks) |
| `go test -count=1 ./cmd/insteadly-preflight` | pass; a temporary local-store smoke printed `local_preflight=ok` with the new backup/trusted-proxy presence lines |
| `cd web && npm run typecheck && npm test -- --run && npm run build` | pass (27 files, 168 tests; Vite build pass) |
| `cd web && npx playwright test` | pass (131 tests, loopback fixtures only) |
| `CGO_ENABLED=0 go build -trimpath ./...` and the `-tags webembed` binary build | pass |
| `go list -deps ./internal/core/...` adapter check | pass (core imports no adapter) |

`make` itself remains unavailable on this host because the Xcode 16.2 command-line shim
breaks the `make` binary; the equivalent direct commands were run. E2E evidence images
that the suite regenerated were restored rather than committed.

New regression tests cover: trusted-proxy parsing (IP/CIDR, IPv6, hostname/malformed/
zone/empty entry refusal), trusted and untrusted peers, right-to-left chain handling that
ignores a spoofed prefix, IPv6 client buckets, malformed-header peer fallback, `429`
`rate_limited`/`Retry-After`, bounded bucket eviction and expiry cleanup; monitoring
config defaults/validation and the production trusted-proxy/per-class gate; local readiness
with backup age `ok`/`stale`/`missing`, the new `not_configured` `503` case, backup gauge
values and the missing-marker `NaN`, migration-drift/store-down check codes, and a real
Postgres container proving initial `ok`, exact-set drift `503`, recovery, then closed-pool
storage `503`; backup script marker mode `0644` plus marker written only on plain success
and encrypted off-site success and absent on failed dump/off-site put; and preflight
presence output. All are local synthetic evidence, not a production alert, proxy, backup,
readiness or rate-limit acceptance.

## Production host facts and blocked rows

| Required input / exit item | Status |
|---|---|
| Alert destination/provider, on-call owner, thresholds, log/metric retention and monitoring dependencies | **BLOCKED** — no provider, route, threshold or name invented or installed |
| Monitoring account/scrape path, live scrape and one received/acknowledged test alert | **BLOCKED** — no monitoring account or live alert was created |
| Production backup marker path, service-readable marker directory/ownership, `INSTEADLY_BACKUP_MAX_AGE`, timer environment change and encrypted off-site target | **BLOCKED** — code/script capability, mode contract and owner threshold only; current local plain 14-day backup remains interim |
| Trusted reverse-proxy addresses and the nginx `X-Forwarded-For` overwrite change | **BLOCKED** — no host/nginx configuration was touched |
| Final production per-class rate-limit values | **BLOCKED** — no production value was committed; all classes must be supplied by owner/ops |
| Production monitoring/readiness/rate-limit enablement and the 7E exit criteria | **BLOCKED** — production remains disabled and 7E remains open |

No production host, database, monitoring account, alert route, proxy configuration,
backup timer, key or credential was touched. No production rate limit, alert, readiness or
backup-age claim is made.

## Review fixes (request changes on PR #60)

- The backup marker is now explicitly mode `0644` (a non-secret UTC timestamp) in both
  scripts, so a root backup timer can write it while the `insteadly` service user reads it.
  The runbooks now require a dedicated root-owned, service-traversable marker directory
  (not the root-only backup or secret/config directory), document that backup data/keys
  must not live there, and add the cross-user `sudo -u insteadly test -r <marker>` check.
  The backuprestore tests assert the mode `0644` contract for plain and encrypted success;
  the actual host directory ownership check remains an owner-runbook check because this
  repo does not create host users/directories.
- `/readyz` now returns `503` with `backup=not_configured` when no marker is configured;
  green readiness always asserts backup freshness. A regression test covers the
  not-configured case, alongside the existing `ok`/`stale`/`missing` cases. Marker path and
  max-age threshold remain explicit owner/ops inputs with no defaults.
- No production host, user, directory, alert route, monitoring account, backup timer,
  proxy address or rate-limit value was changed. The full Go/Postgres/backuprestore/
  preflight/web/e2e verification was rerun after these fixes; results are recorded above.
