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
```

SQL for backlogs that are not metrics (owner database access only):

```sql
SELECT data_state, count(*) FROM account_deletion_requests GROUP BY data_state;
SELECT state, count(*) FROM retention_runs WHERE completed_at IS NULL GROUP BY state;
SELECT count(*) FROM call_requests
 WHERE status = 'calling' AND (lease_until IS NULL OR lease_until < now());
```

Backup marker age and disk/DB health are owner-supplied production monitoring/backup
markers and are not shipped by this repo. Production alert routing, on-call ownership,
retention of metrics/logs and monitoring dependencies remain open owner gates. No live
alert is claimed.
