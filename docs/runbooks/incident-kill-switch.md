# Incident and kill switch

The durable dialing switch is the existing `call_control` singleton (absence means
dialing disabled). No HTTP admin surface exists. All mutations require actor/reason.

```bash
go run ./cmd/insteadly-calls status
go run ./cmd/insteadly-calls disable --actor <a> --reason <r>
go run ./cmd/insteadly-calls cancel-active --actor <a> --reason <r>
# Re-enable only after the incident owner clears the cause:
go run ./cmd/insteadly-calls enable --actor <a> --reason <r>
```

`status` prints whether dialing is enabled, whether active-call cancellation is set and
the actor/reason/updated time. `disable` stops new dials at the next gate; `cancel-active`
cancels in-flight attempts with the operator abort cause using existing credit rules.
Safe expected behavior: no new call request is dialed while disabled; already-finished
outcomes/credits are unchanged.

## Other incident levers

- **Notifications/email:** set `INSTEADLY_NOTIFICATIONS_ENABLED=false` and restart to stop
  the dispatcher/email worker; `go run ./cmd/insteadly-notify cancel --user <id> --actor
  <a> --reason <r>` cancels one user's queued email (owner-scoped). Production email is
  fail-closed behind the Stage 7E approval/7A legal gates and Resend webhook/API inputs;
  do not enable it during an incident. Optional-category one-click unsubscribe remains
  available through the signed `/unsubscribe` page. Never paste recipients, tokens,
  provider payloads or secrets into tickets or logs.
- **Retention/deletion:** set `INSTEADLY_RETENTION_ENABLED=false` and restart to stop
  scheduled workers (manual CLI runs still require explicit `--apply`). Place a
  `retention_holds` row before any destructive action you want to block; see
  [retention-deletion.md](retention-deletion.md).
- **Support access:** `go run ./cmd/insteadly-support grant revoke --grant <id> --actor
  <a> --reason <r>`; revoke the staff operator with `operator revoke`. Production staff
  accounts/credentials remain an owner gate.
- **Abuse controls:** restrict a user's `calls` or `checkout` scope; see
  [abuse-response.md](abuse-response.md).
- **Metrics/alerting:** this stage ships a loopback listener only; no alert route is
  deployed. Use [logs-metrics-alerts.md](logs-metrics-alerts.md) queries with the owner's
  production monitoring once it exists.

## Evidence preservation

Do not delete data or rotate evidence while investigating. Capture: request IDs, safe
status/outcome categories, proof/audit counts, metrics snapshots, the operator commands
and actor/reason used, and the affected time window. Never copy transcript/card text,
emails, tokens, provider payloads or secrets into tickets/logs. Health data stays in the
owner-scoped store; support transcript access needs a privacy-admin grant and audit.

## Escalation (owner actions, not performed by this repo)

- Provider/telephony account suspension or number rotation.
- Firebase/user identity deletion or session revocation (Stage 2 path or production owner
  action).
- Stripe/tax/refund/dispute handling and customer communication.
- Production backup/restore, secret rotation and deployment changes.
- Legal/counsel decisions on holds, export scope and retention policy.
