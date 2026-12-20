# Logs, metrics and alerts

## Metrics and readiness listener

Off by default. Enabled only with `INSTEADLY_METRICS_ENABLED=true` and a loopback
`INSTEADLY_METRICS_ADDR` (default `127.0.0.1:9090`; non-loopback fails startup). It is a
separate loopback-only listener serving `/metrics` as Prometheus text with no external
dependency and no secrets, plus the `/readyz` loopback readiness check. `/healthz` stays
the API liveness/provider summary and is **not** a storage/migration readiness check. No
alert provider, destination, dashboard, on-call rotation or monitoring account is shipped
by this repository.

```bash
INSTEADLY_METRICS_ENABLED=true INSTEADLY_METRICS_ADDR=127.0.0.1:9090 \
  <run the insteadly service>
curl -fsS http://127.0.0.1:9090/metrics
curl -fsS http://127.0.0.1:9090/readyz
```

`/readyz` returns `200` with `{"status":"ok","checks":{...}}` when the configured checks
pass and `503` when one fails. `checks` contains fixed codes only: `storage`
(`ok`/`unavailable`), `migrations` (`ok`/`drift`/`unchecked`/`unavailable`/
`not_applicable`) and `backup` (`ok`/`stale`/`missing`/`unconfigured`/
`not_configured`). `backup_age_seconds` is present only when a readable marker exists. It
never returns row data, emails, tokens, file paths or secrets.

- **Storage:** read-only ping of the configured store. Local storage checks its directory;
  Postgres pings the pool.
- **Migrations:** for Postgres only, the applied `schema_migrations` set must exactly
  match the compiled set. Local storage reports `not_applicable`. Migration drift returns
  `503` and does not auto-migrate.
- **Backup:** required for green readiness; see below. Missing, stale or unconfigured
  backup monitoring returns `503`; a `200`/`status=ok` response always includes
  `backup=ok`.

## Backup success marker and age signal

The backup scripts write a success marker when the owner sets
`INSTEADLY_BACKUP_MARKER_FILE`: the plain script after a completed dump, and the
encrypted wrapper only after the off-site put succeeds. The marker contains one UTC
RFC3339 timestamp and is replaced atomically; a failed backup leaves the previous marker
in place (or creates none).

The service reads the same marker path plus the owner-supplied
`INSTEADLY_BACKUP_MAX_AGE` threshold (for example `26h`; this is an owner value, not a
committed default). Configuring the marker requires `INSTEADLY_METRICS_ENABLED=true` and
a positive max age; the marker and threshold are validated at startup. There is no
"ready without a backup monitor" state:

- With no marker configured, `/readyz` returns `503` with `backup=not_configured`.
- `/readyz` reports `backup=ok` only while the marker age is within the threshold;
  a missing/unreadable marker is `missing`, an older marker is `stale`, and both return
  `503`.
- `/metrics` exposes `insteadly_backup_last_success_timestamp_seconds` and
  `insteadly_backup_age_seconds`. A missing/unreadable marker sets the timestamp gauge to
  `0` and the age gauge to `NaN`.

The backup scripts create the non-secret timestamp marker mode `0644` so the service user
(for example `insteadly`) can read it even when a root backup timer writes it; the
marker's parent directory must also be searchable by that user. See
[backup-restore.md](backup-restore.md) for the ownership/path contract and cross-user
check. The marker path, threshold, marker directory ownership, backup timer environment
update and production alert route remain owner/ops gates. The repository does not install
a timer or change host config.

## Logs

Structured slog text/JSON with request IDs stays. Request logs include method/path/status/
duration/request_id only. New retention/deletion/support/export paths log safe error
classes/counts, never emails, recipient hashes, transcript/card text, reasons, provider
payloads, tokens or secrets. Errors returned to clients use stable codes; unexpected
storage errors are logged without payload values. Tests assert sentinel values are absent.

## Alert queries and owner-set thresholds

Thresholds are operational values the owner sets; none are committed as legal/retention
periods. These queries use the emitted fixed-label families (enable the feature that emits
each family; e.g. call/notification metrics appear only while those workers are active):

```promql
# HTTP route-class error/latency-independent volume
sum by (class, status_class) (increase(insteadly_http_requests_total[5m]))

# Notification events, email deliveries and backlog/oldest age
sum by (kind) (increase(insteadly_notification_events_total[15m]))
sum by (kind, result) (increase(insteadly_email_deliveries_total[15m]))
insteadly_email_outbox_pending
insteadly_email_outbox_oldest_age_seconds

# Call attempts/outcomes (owner thresholds; no user labels)
sum by (outcome) (increase(insteadly_call_requests_completed_total[15m]))
sum by (status) (increase(insteadly_call_attempts_total[15m]))

# Translation lag
insteadly_translation_pending_age_seconds

# Retention/deletion job failures, support denials
increase(insteadly_retention_jobs_total{result="failed"}[15m])
increase(insteadly_deletion_jobs_total{result="failed"}[15m])
sum(increase(insteadly_support_access_total{result="denied"}[5m]))

# Payment events needing review and the current purchase count
sum by (type, result) (increase(insteadly_payment_events_total[15m]))
insteadly_purchases_needs_review

# Credit expiries materialized by the existing expiry sweep
increase(insteadly_credit_expiry_total[1h])

# Backup freshness: owner supplies the threshold (seconds) and route
insteadly_backup_last_success_timestamp_seconds == 0
insteadly_backup_age_seconds > <owner-threshold-seconds>
time() - insteadly_backup_last_success_timestamp_seconds > <owner-threshold-seconds>
```

Use the monitoring platform's own target/probe series for service-down and HTTP
reachability checks (for example `up{job="insteadly"} == 0` and a `/readyz` HTTP probe).
Those series and the alert destination belong to the owner's monitoring platform.

SQL for backlogs that are not metrics (owner database access only):

```sql
SELECT data_state, count(*) FROM account_deletion_requests GROUP BY data_state;
SELECT state, count(*) FROM retention_runs WHERE completed_at IS NULL GROUP BY state;
SELECT count(*) FROM call_requests
 WHERE status = 'calling' AND (lease_until IS NULL OR lease_until < now());
```

## Production alert classes and the still-open owner route

The owner/ops must choose and record the alert destination/provider, on-call ownership,
thresholds, log/metric retention and monitoring dependencies, and must receive and
acknowledge at least one real test alert before any production alert route is claimed.
No provider, threshold, on-call name or monitoring account is committed here. The alert
classes that need owner-set rules are:

- service down / scrape target or `/readyz` probe failing;
- readiness failing (`storage` unavailable, migration drift, backup `missing`/`stale`);
- disk/database capacity or health (owner-supplied monitoring);
- backup job failure and backup age beyond the owner threshold;
- email outbox backlog/failures;
- account-deletion blocked/failed and retention job failures;
- payment `needs_review`;
- support audit failures/denials;
- reverse-proxy/webhook reachability.

## Enablement order (owner-authorized; not performed by this repo)

1. Record the owner/ops inputs: alert route/on-call/thresholds/retention, monitoring
   account/scrape path, backup marker path and max age, final production rate-limit
   values and trusted-proxy addresses.
2. Install and verify the owner's loopback scrape and HTTP probe for `/metrics` and
   `/readyz`, then enable `INSTEADLY_METRICS_ENABLED=true` with a loopback address. Until
   the backup marker is configured and fresh, `/readyz` correctly returns `503`.
3. Create the service-readable marker directory, set `INSTEADLY_BACKUP_MARKER_FILE` in
   the service and backup-timer environments and `INSTEADLY_BACKUP_MAX_AGE` in the
   service environment, then run an approved backup and verify the marker as the service
   user plus the gauges.
4. Add the owner's alert rules for the classes above using the owner's thresholds.
5. Receive and acknowledge one real test alert; record the date, route and observed
   result in evidence. Until that is observed, the alert route remains an open gate.

See [monitoring-rate-limits.md](monitoring-rate-limits.md) for the rate-limit and
trusted-proxy enablement path, and [backup-restore.md](backup-restore.md) for the backup
wrapper. Monitoring dependencies, log/metric retention and every live alert remain open
owner gates.
