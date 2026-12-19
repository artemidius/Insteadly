# Logs, metrics and alerts

## Metrics listener

Off by default. Enabled only with `INSTEADLY_METRICS_ENABLED=true` and a loopback
`INSTEADLY_METRICS_ADDR` (default `127.0.0.1:9090`; non-loopback fails startup). It is a
separate listener serving `/metrics` as Prometheus text with no external dependency and
no secrets. No alert route/provider is deployed in this stage.

```bash
INSTEADLY_METRICS_ENABLED=true INSTEADLY_METRICS_ADDR=127.0.0.1:9090 \
  <run the insteadly service>
curl -fsS http://127.0.0.1:9090/metrics
```

Fixed low-cardinality families only: HTTP requests by route class/status class; call
attempts; completed requests by outcome; notification events by kind; email deliveries by
kind/result; outbox pending/oldest age; credit expiry; translation pending age;
retention/deletion job results; support access results; payment events; purchases needing
review. Values are fixed enums/counts. Never add user/request/subject IDs, emails, free
text or unbounded labels. Metrics are best-effort observability, not a billing record.

## Logs

Structured slog text/JSON with request IDs stays. Request logs include method/path/status/
duration/request_id only. New retention/deletion/support/export paths log safe error
classes/counts, never emails, recipient hashes, transcript/card text, reasons, provider
payloads, tokens or secrets. Errors returned to clients use stable codes; unexpected
storage errors are logged without payload values. Tests assert sentinel values are absent.

## Alert queries and owner-set thresholds

Thresholds are operational values the owner sets; none are committed as legal/retention
periods. Example PromQL/SQL starting points:

- Notification backlog/failures: pending outbox rows/oldest age above owner threshold;
  email delivery failures by kind.
- Stalled call requests/expired leases: requests in calling/scheduled with stale
  `lease_until`; call attempts/outcomes anomalies.
- Provider error ratios and translation lag: `insteadly_translation_pending_age_seconds`,
  call/outcome metrics.
- Retention/deletion failure/backlog: `insteadly_retention_jobs_total{result="failed"}`,
  `insteadly_deletion_jobs_total{result="failed"}`, pending/blocked
  `account_deletion_requests`, running `retention_runs` without completion.
- Purchase needs-review/ledger mismatch: `insteadly_purchases_needs_review`,
  `insteadly-credits report` counts.
- Backup marker age: owner backup marker age and restore-drill evidence (not shipped).
- Support denial spikes: `insteadly_support_access_total{result="denied"}`.
- Disk/DB health: owner database/disk metrics (not shipped).

Production alert routing, on-call ownership, retention of metrics/logs and monitoring
dependencies remain open owner gates. No live alert is claimed.
