# Production account operations — 7E enablement order

**Status:** engineering runbook only. The 7E production gate is **open**: the 7A legal
gate, final policies/approvals, owner support staff, backup encryption/off-site/key
custody, production secrets, monitoring/alert route and production rate-limit values
remain owner/ops/counsel inputs. No production notification, support, retention/deletion,
Postgres store, backup destination, monitoring account, alert or rate limit is claimed as
enabled by this document.

This runbook gives the safe order. Each linked runbook owns the detailed commands and
explicit gates; no secret value, alert destination, threshold, on-call name, staff
identity, final period or production rate-limit value is invented here.

## Required inputs before any production step

- [ ] 7A legal gate and final legal pages/policies/templates are approved (unchanged and
      ahead of every other gate).
- [ ] Final notification policy/confirmation catalog/templates/copy and sender/public
      contact are approved ([notifications-production.md](notifications-production.md)).
- [ ] Final retention schedule, export scope, holds and deletion-confirmation decision are
      approved ([retention-deletion.md](retention-deletion.md)).
- [ ] Named support operators/roles, mailbox owner/monitoring, escalation/SLA and
      data-access authority are recorded ([support-access.md](support-access.md)).
- [ ] Backup encryption/key custody, off-site destination, final retention and restore
      approval are recorded ([backup-restore.md](backup-restore.md)).
- [ ] Alert destination/provider, on-call, thresholds, log/metric retention, monitoring
      account/scrape path, backup marker path/service-readable directory/max age,
      trusted-proxy addresses and final production per-class rate-limit values are
      recorded
      ([monitoring-rate-limits.md](monitoring-rate-limits.md)).
- [ ] Production Postgres DSN/role, migration/backup window, database authorization and
      clean-store decision are recorded ([production-migration.md](production-migration.md)).
- [ ] Production secret ownership/rotation, notification hash key, Resend webhook signing
      secret and any missing Firebase/backup credentials are recorded
      ([secrets.md](secrets.md)).

If a required input is absent, keep the corresponding path disabled and record the exact
blocker. A green local suite, a plan, a config flag or a local drill is not approval.

## Safe enablement order (owner-authorized host operations)

1. **Secrets presence and permissions.** Confirm names only; never print values.
   Verify the service reads the root-only environment file with
   `systemctl show insteadly -p EnvironmentFiles` (never `-p Environment`). Use the
   presence checks in [secrets.md](secrets.md) rather than echoing environment values.
2. **Store and migrations.** Reconfirm the production baseline and clean-store state
   read-only, take and verify an approved backup, then apply only the release's pending
   migrations through `insteadly-migrate --apply`; verify the exact compiled set and
   table count. The production service does not auto-migrate
   ([production-migration.md](production-migration.md)).
3. **Backup timer and monitoring.** Enable the owner-approved encrypted/off-site backup
   and success marker path, confirm the marker and age, then verify monitoring/readiness
   and the owner's alert route with one received and acknowledged test alert
   ([backup-restore.md](backup-restore.md), [logs-metrics-alerts.md](logs-metrics-alerts.md)).
4. **Notifications.** Install the approved versioned policy/templates/copy and approval
   record; enable only after the 7A legal gate, sender/domain, SPF/DKIM/DMARC, webhook
   secret and preferences path are verified
   ([notifications-production.md](notifications-production.md)).
5. **Support.** Record the owner-approved operator allowlist (no credentials created by
   the repo), mailbox ownership and access process, then enable support and verify an
   allowed/denied audited read ([support-access.md](support-access.md)).
6. **Retention, export and deletion.** Run the read-only/limited dry-run and an isolated
   restored-copy destructive drill, confirm no financial/audit purge, then enable the
   approved policy path after counsel/owner approval
   ([retention-deletion.md](retention-deletion.md)).
7. **Rate limits through the real proxy.** Apply the owner-approved nginx header
   overwrite, trusted-proxy list and complete per-class values; verify `429`/`Retry-After`
   and spoof resistance through the real proxy
   ([monitoring-rate-limits.md](monitoring-rate-limits.md)).
8. **Coherent production cutover (7F).** Do not enable partial production on the demo
   host or copy the demo/local store into `insteadly_prod`. The store switch and final
   launch remain the coherent 7F cutover after all gates.

## Safe presence checks (no values printed)

The exact host paths and service accounts are owner facts, not committed values. Use the
same read-only checks as [secrets.md](secrets.md), for example:

```bash
systemctl show insteadly -p EnvironmentFiles
[ -n "${INSTEADLY_POSTGRES_DSN:-}" ] && echo "postgres dsn: present" || echo "postgres dsn: absent"
[ -n "${INSTEADLY_RESEND_WEBHOOK_SECRET:-}" ] && echo "resend webhook secret: present" || echo "resend webhook secret: absent"
[ -n "${INSTEADLY_BACKUP_MARKER_FILE:-}" ] && echo "backup marker path: configured" || echo "backup marker path: absent"
[ -n "${INSTEADLY_BACKUP_MAX_AGE:-}" ] && echo "backup max age: configured" || echo "backup max age: absent"
[ -n "${INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES:-}" ] && echo "trusted proxies: configured" || echo "trusted proxies: absent"
# After an approved backup, verify the service user can read the non-secret mode-0644 marker:
sudo -u insteadly test -r "${INSTEADLY_BACKUP_MARKER_FILE:-/nonexistent}" && echo "backup marker: service-readable" || echo "backup marker: not service-readable"
```

Do not print the values. `insteadly-preflight` prints presence/state only (including
`backup.marker_file_configured`, `backup.max_age` and
`rate_limits.trusted_proxies_configured`) and marks external owner gates open.
`INSTEADLY_RATE_LIMITS_JSON` values are owner operational values, not secrets, but keep
them in the non-secret service config and review them as production policy.

## Rollback and incident switches

- Stop dialing/cancel active calls, stop notification/support/retention workers and revoke
  support grants with the documented switches in
  [incident-kill-switch.md](incident-kill-switch.md); no data loss is expected from a
  worker stop.
- Disable a path by its explicit flag (for example `notifications.enabled=false`,
  `support.enabled=false`, `retention.enabled=false`, `rate_limits.enabled=false`) and
  restart only as an owner-authorized host operation; do not edit committed defaults or
  delete audit/financial rows.
- Recover from a verified backup and forward-fix; never restore over the live database or
  delete financial/audit records for rollback
  ([backup-restore.md](backup-restore.md)).

## Evidence and open gates

Record only safe, observed results in `docs/evidence/phase7e/README.md` (commit/artifact,
date, host, migration set, commands and redacted output) after the owner-authorized
operation actually happens. Label local fakes and synthetic drills as local. Until every
production item in the 7E exit criteria is observed, 7E remains open and this runbook
does not claim enablement.
