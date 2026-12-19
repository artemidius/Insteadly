# Retention, holds and account deletion

## Policy gate (fail-closed)

Retention and account-deletion jobs are off unless **all** of these hold:

1. `INSTEADLY_RETENTION_ENABLED=true` and `INSTEADLY_RETENTION_POLICY_FILE` names an
   owner/counsel-reviewed JSON file. No period is committed; a missing period, missing
   version, unknown key, unsupported ISO-8601 unit, `support_audit.retain=false`,
   `financial_records.purge=true` or missing explicit export-scope booleans fails startup.
2. The policy's `transcript_segments.mode` is `record_expiry`; transcript deletion uses
   the existing reviewed `retention_expires_at` clock, not a second period.
3. Holds are honored. `*` is only a hold wildcard, never a period.

Supported policy duration units: weeks, days, hours, minutes, seconds (`P30D`, `PT24H`).
Calendar months/years are refused (no fixed duration). The export section is explicit:

```json
"export": {"include_support_audit_summaries": false, "include_third_party_speech": false}
```

Both choices are legal-review items; the shipped code requires them but does not invent
a decision. `include_support_audit_summaries` exposes content-free staff audit summaries
with the staff identifier reduced to role. `include_third_party_speech` controls
practice-spoken transcript segments.

Config: `INSTEADLY_RETENTION_TICK`, `INSTEADLY_RETENTION_BATCH`,
`INSTEADLY_ACCOUNT_DELETION_TICK`. Retention/deletion are refused in production while the
deployment and legal gates remain open.

## Plan and apply

Use a reviewed policy file and the configured store. Env is read by `config.Load`; DSNs
are never printed.

```bash
# Read-only: no run row, no mutation. Counts exclude held users/classes.
go run ./cmd/insteadly-retention plan
go run ./cmd/insteadly-retention plan --user <user-id>

# Apply after review. Requires explicit --apply plus actor and reason.
go run ./cmd/insteadly-retention run --apply --actor <a> --reason <r>
```

Expected output: `dry_run=true policy_version=<v>` and per-class
`class=<c> action=delete|retain candidates=<n> held=<bool>`; an applied run prints
`claimed=true run_id=<id>` and per-class `deleted=<n>`. `claimed=false` means another
worker holds the durable lease; retry later. Runs are bounded, leased and resumable.

Classes: transcript; call_health (cards including standalone cards with no request,
requests, candidates, consents, attempts, appointments); notifications (events, in-app,
preferences, outbox); email_suppressions (keyed hash only); legal_acceptances (period
and explicit account-deletion retain/delete choice); data_rights_records (completed
export audit rows; deletion proof is retained while the request exists); identity_session
(operational expiry cleanup of sessions and identity-token uses; no policy period);
support_audit and financial_records are retained in this stage. Financial purge is
code-disabled. Account deletion retains email_suppressions on purpose (keyed hashes only;
no per-user hold/block) and records a retained proof step; scheduled retention still
applies their reviewed period.

## Holds

Hold management is privacy-admin-only and reuses the support operator allowlist
(`support_operators`). The `--actor` must be an active `privacy_admin` row; missing,
revoked, non-privacy-admin and self actors are denied. `hold list` also requires the actor.

```bash
go run ./cmd/insteadly-retention hold add --user <id> --class <class|*> \
  --reason-code <safe-code> --ticket <ref> [--until <RFC3339>] --actor <a> --reason <r>
go run ./cmd/insteadly-retention hold list [--all] --actor <a>
go run ./cmd/insteadly-retention hold release --id <hold-id> --actor <a> --reason <r>
```

An active hold blocks the affected class for both scheduled retention and account
deletion. Held users/classes are never mutated; deletion remains pending/blocked.

## Account deletion

Stage 2 stays the entry point (`POST /api/v1/account/deletion-requests`, fresh ID token
+ `confirm:true`, provider deletion first, tombstone, session revocation; irreversible).
After `identity_deleted_at` exists, the data worker (or the operator CLI) claims the
request, cancels/waits for active calls through existing owner-cancel semantics, deletes
transcript/call-health/notifications/legal-acceptances per policy, cancels pending email,
keeps financial records with `request_id` references detached (`ON DELETE SET NULL`),
keeps the tombstoned user, support audit, email_suppressions and deletion proof. It
never calls the identity provider and cannot be cancelled.

```bash
go run ./cmd/insteadly-retention deletion status --user <id>
```

Output is state/counts only: `data_state=pending|running|blocked|completed`, policy
version, attempts, and per-step `state=done|blocked|retained|failed` with
`rows_deleted`/`rows_retained`/`error_class`. Hold or active-call blocks show a safe
`error_class` such as `legal_hold` or `active_calls`.

## Recovery and rollback

- A failed/held class never silently completes deletion; fix the hold/call and let the
  next tick or `ProcessDeletions` retry. Replays are idempotent; proof keeps the maximum
  per-class counts.
- Stale leases expire after two minutes and are reclaimed; a stranded run is visible via
  `retention_runs`.
- To stop activity: set `INSTEADLY_RETENTION_ENABLED=false` (or stop the process), keep
  the schema/binary, and follow [backup-restore.md](backup-restore.md) if restoration is
  approved. Do not roll back to an older binary after deletions began without a
  compatibility review; do not delete financial/audit records to ease rollback.
