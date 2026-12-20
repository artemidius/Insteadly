# Retention, holds and account deletion

## Policy gate (fail-closed)

Retention and account-deletion jobs are off unless **all** of these hold:

1. `INSTEADLY_RETENTION_ENABLED=true` and `INSTEADLY_RETENTION_POLICY_FILE` names an
   owner/counsel-reviewed JSON file. No reviewed period is committed; a missing period,
   missing version, unknown key, unsupported ISO-8601 unit, `support_request.retain=false`,
   `support_audit.retain=false`, `financial_records.purge=true` or missing explicit
   export-scope booleans fails startup.
   The only committed policy artifact is provisional and not owner-reviewed (see below).
2. The policy's `transcript_segments.mode` is `record_expiry`; transcript deletion uses
   the existing reviewed `retention_expires_at` clock, not a second period.
3. Holds are honored. `*` is only a hold wildcard, never a period.

Supported policy duration units: weeks, days, hours, minutes, seconds (`P30D`, `PT24H`).
Calendar months/years are refused (no fixed duration). The export section is explicit:

```json
"export": {"include_support_audit_summaries": false, "include_support_requests": false, "include_third_party_speech": false}
```

Both choices are legal-review items; the shipped code requires them but does not invent
a decision. `include_support_audit_summaries` exposes content-free staff audit summaries
with the staff identifier reduced to role. `include_support_requests` controls the owner's
own support requests (including the owner-supplied message); it stays `false` in the
provisional fixture. `include_third_party_speech` controls practice-spoken transcript
segments.

Config: `INSTEADLY_RETENTION_TICK`, `INSTEADLY_RETENTION_BATCH`,
`INSTEADLY_ACCOUNT_DELETION_TICK`. Retention/deletion are refused in production while the
deployment and legal gates remain open.

## Provisional export-only policy (Stage 6C)

`deploy/phase6c/retention-policy.provisional.json` is a schema-valid, clearly provisional
artifact whose version is `phase6c-provisional-not-owner-reviewed-1`. Its periods are
placeholders, all export scope choices are explicitly `false`, and
`legal_acceptances.on_account_deletion` is conservatively `retain`; none of this is
owner/counsel-reviewed retention or legal text.

Setting `INSTEADLY_RETENTION_POLICY_FILE` to the deployed copy of that artifact while
`INSTEADLY_RETENTION_ENABLED=false` loads the policy and wires `DataPrivacy`, so the
owner-scoped `POST /api/v1/account/exports` route can return the export instead of
`503 export_unavailable`. It does **not** start the retention or account-deletion data
workers; keep them off until the owner/counsel policy review is complete. If the policy
path is missing or invalid, startup still fails closed.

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
support_request, support_audit and financial_records are retained in this stage; the
support-request class has no approved period or account-deletion choice yet. Support-request
event history is counted under support_audit in the deletion proof (and its
`include_support_audit_summaries` export remains content-free). Operator audit for a
support request remains owner-resolvable after a request row is deleted via the retained
event history's request/user mapping. Financial purge is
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
With `INSTEADLY_RETENTION_ENABLED=false` (the Stage 6C export-only configuration) the data
worker does not run: Stage 2 still deletes the provider identity immediately, tombstones
the email and revokes sessions, while the remaining data-deletion steps stay pending for a
later reviewed retention pass. When the worker is enabled after review, after
`identity_deleted_at` exists the data worker (or the operator CLI) claims the request,
cancels/waits for active calls through existing owner-cancel semantics, deletes
transcript/call-health/notifications/legal-acceptances per policy, cancels pending email,
keeps financial records with `request_id` references detached (`ON DELETE SET NULL`),
keeps the tombstoned user, support requests (retained proof in this stage), support audit,
email_suppressions and deletion proof. It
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
