# Monitoring, readiness and rate limits — production enablement

**Status:** engineering path only. Production is not enabled by this repository, and no
alert provider, alert destination, on-call owner, threshold, monitoring account, trusted
proxy address or final production rate-limit value is committed. Those are explicit
owner/ops inputs. This runbook describes the order for enabling and checking the path
after the owner supplies them and the 7A legal gate is open.

## Code behaviour

- `/readyz` is served only on the separate loopback metrics listener
  (`INSTEADLY_METRICS_ENABLED=true`, loopback `INSTEADLY_METRICS_ADDR`). It pings the
  configured store, requires the exact compiled Postgres migration set, and checks the
  owner-supplied backup marker age. A missing marker configuration is
  `backup=not_configured` and `503`; green readiness (`200 status=ok`) always asserts
  backup freshness as well as storage/migration health. Details and fixed check codes
  are in [logs-metrics-alerts.md](logs-metrics-alerts.md).
- `/healthz` remains the API liveness/provider summary; it is not a readiness check.
- Backup scripts write `INSTEADLY_BACKUP_MARKER_FILE` only after success (the encrypted
  wrapper after the off-site put) and the service reads it with the owner-supplied
  `INSTEADLY_BACKUP_MAX_AGE` threshold. The marker is a non-secret timestamp written mode
  `0644`; its directory must be searchable by the service user (see
  [backup-restore.md](backup-restore.md)).
- HTTP rate-limit keys use the authenticated user ID when present, otherwise the client
  IP. `X-Forwarded-For` is honored only when the immediate peer is listed in the explicit
  `INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES` IP/CIDR list. The list is walked right-to-left;
  a client-supplied leading chain is ignored, and malformed/oversized headers fall back
  to the peer address. With an empty list no proxy header is trusted.
- The in-process bucket map is bounded (`10000` buckets; expired entries are swept and
  the nearest-reset entries are evicted in a batch when the cap is reached). It is still
  a single-process limiter: multiple instances need a distributed limiter.
- A limited request returns `429` with the clean JSON error code `rate_limited` and a
  `Retry-After` header. Rate limits are not an authorization boundary; durable call and
  credit caps remain enforced.
- When rate limits are enabled in production, startup refuses a missing
  `INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES` list and refuses a missing explicit limit for
  any class (`auth`, `account`, `intake`, `checkout`, `export`, `support`,
  `support_intake`, `transcript`, `general`). The values are owner/ops inputs; no
  production value is built in. In-process operational defaults remain only for
  development/test and explicit owner configuration.

## Owner/ops inputs (all required before production enablement)

| Input | Why it is a gate |
|---|---|
| Alert destination/provider, on-call owner, thresholds and monitoring/log retention | Alert delivery and operational response; not committed by the code |
| Monitoring account/scrape path and monitoring dependencies | A loopback listener is not a live scrape or alert route |
| Backup marker path, a service-readable marker directory and `INSTEADLY_BACKUP_MAX_AGE` | The age threshold, location and root-timer-to-service-user permission contract are site-specific; no marker bundle or secret belongs there |
| Trusted reverse-proxy IP/CIDR list and the corresponding nginx vhost change | IP attribution must match the real immediate peer |
| Final per-class rate-limit values (including `support_intake`, `auth`, `checkout`, `export`, `support`, `transcript`) | No final production value may be invented |
| Window to deploy, test the proxy path, receive a test alert and roll back | Host operations remain owner-authorized |

## Enablement order

1. **Close the owner inputs.** Record the alert route/on-call/thresholds, monitoring
   account, backup marker path/directory permissions/max age, proxy address and every
   per-class limit value. Do not enable piecemeal before the legal gate and the other 7E
   inputs are recorded.
2. **Update nginx first (owner host operation, not done here).** The application must see
   the real client address; nginx must overwrite the inbound header from `$remote_addr`
   instead of trusting a client-supplied value. Example owner snippet (placeholder values
   are intentional):

   ```nginx
   # In the insteadly.org server block, for the proxied application location.
   proxy_set_header X-Forwarded-For $remote_addr;
   proxy_set_header X-Real-IP $remote_addr;
   ```

   Do not use a client-preserving append pattern as the production trust model. Validate
   with `nginx -t` and reload only after the owner approves; skip this step if the host
   does not use nginx.
3. **Enable and check the loopback listener.** Set
   `INSTEADLY_METRICS_ENABLED=true` and a loopback `INSTEADLY_METRICS_ADDR`, then verify
   `/metrics` and `/readyz` from the host itself. Confirm `storage=ok`, the expected
   `migrations` state and the backup check before adding alerts. Until the marker is
   configured and fresh, `/readyz` correctly returns `503`/`backup=not_configured` (or
   `missing`/`stale`).
4. **Configure backup-age monitoring.** Create a dedicated marker directory that the
   service user can traverse and that is not writable by that user (for example
   `root:insteadly 0750`), set `INSTEADLY_BACKUP_MARKER_FILE` in the service and backup
   timer environments and `INSTEADLY_BACKUP_MAX_AGE` in the service environment. Run an
   owner-approved backup through the approved wrapper, verify as the service user that
   the mode-`0644` marker is readable (`sudo -u insteadly test -r <marker>`), verify
   `insteadly_backup_last_success_timestamp_seconds` / `insteadly_backup_age_seconds`,
   and confirm a missing marker makes `/readyz` fail.
5. **Enable rate limits with owner values.** Set
   `INSTEADLY_RATE_LIMITS_ENABLED=true`, `INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES=<owner
   proxy IP/CIDR>` and a complete owner-supplied `INSTEADLY_RATE_LIMITS_JSON`. Verify
   through the real proxy, not only a direct loopback request, that a limited class
   returns `429` with `Retry-After` and a safe `rate_limited` body, that two different
   client IPs do not share a bucket, and that a client-supplied `X-Forwarded-For` prefix
   does not select the bucket. Also verify that a request whose peer is not in the
   trusted list ignores `X-Forwarded-For` even when the header is present.
6. **Configure and prove alerting.** Install the owner's rules for service down,
   readiness failing, disk, backup failure/age, email backlog/failures, deletion
   blocked/failed, payment `needs_review`, support audit failures and proxy/webhook
   reachability. Receive and acknowledge one real test alert. Until that is observed, no
   alert route is claimed.
7. **Record evidence.** Record only safe presence/state output and observed results, no
   secrets, emails, tokens, message bodies, health data or provider payloads.

## Rollback and incidents

- Rate limits: set `INSTEADLY_RATE_LIMITS_ENABLED=false` and restart the service (an
  owner host operation). This does not remove durable call/credit caps or authorization.
  If a trusted-proxy list is wrong, do not widen it ad hoc; correct the proxy address and
  retest through the real proxy.
- Monitoring/readiness: disabling the metrics listener removes `/metrics` and `/readyz`
  without changing product behavior; keep the owner's other monitoring in place and
  record the gap. Enabling the listener only on loopback avoids exposing it publicly.
- Backup marker: an alert on a missing/stale marker is an operational signal. Do not
  delete the marker to silence it; repair the backup/off-site path and let a successful
  run replace it.
- Use [incident-kill-switch.md](incident-kill-switch.md) for dialing and worker stops.
  **Never delete financial or audit rows for rollback**; recover from a verified backup
  and forward-fix (see [backup-restore.md](backup-restore.md)).

No production values, host changes, monitoring account, alert provider or live test are
claimed by this runbook or by the code PR.
