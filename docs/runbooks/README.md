# Stage 5 operations runbooks

These runbooks document the local/test-operable Stage 5B operations controls and the
Stage 5C owner-run SEO/LLM measurement and pilot-readiness checks. They do **not** close
the production gates: deployment, data region, secret store, production backup storage,
encryption/off-site copies, monitoring/alert routing and thresholds, owner-supplied
trusted-proxy addresses and production rate-limit values, distributed limits, Search
Console/Bing/GA4/crawler verification, review of content/locales, email/provider
credentials, support credentials, payments and all carried Stage 3/4 live gates remain
open owner gates. No runbook command uses real user/health data, real credentials or a
live provider.

| Runbook | Use |
|---|---|
| [retention-deletion.md](retention-deletion.md) | Reviewed policy, dry-run, holds, applied runs, deletion proof |
| [incident-kill-switch.md](incident-kill-switch.md) | Stop dialing, cancel active calls, stop workers, revoke support |
| [support-access.md](support-access.md) | Owner support intake/receipts, `contact@insteadly.org` operator mailbox intake, staff queue, JIT message grants, audit and audited restrictions |
| [abuse-response.md](abuse-response.md) | Per-user call/checkout restrictions, holds, evidence, recovery |
| [backup-restore.md](backup-restore.md) | Plain local scripts (interim), encrypted/off-site wrapper capability and the Postgres 18 production restore drill recipe |
| [logs-metrics-alerts.md](logs-metrics-alerts.md) | Loopback metrics/readiness, backup-age marker, log redaction, alert classes/queries and owner thresholds |
| [monitoring-rate-limits.md](monitoring-rate-limits.md) | Production enablement order for loopback readiness, backup age, trusted-proxy client IPs, bounded per-class rate limits and owner alert gates |
| [production-account-ops.md](production-account-ops.md) | Stage 7E order of enablement, secret/input presence checks, rollback and open owner/counsel gates |
| [secrets.md](secrets.md) | Secret inventory, presence checks, rotation and no-secret-in-logs |
| [seo-measurement.md](seo-measurement.md) | Owner-run Search Console/Bing/GA4/crawler/referral measurement; no live calls |
| [pilot-readiness.md](pilot-readiness.md) | Open gates, sign-off owners and read-only preflight (`cmd/insteadly-preflight`) |
| [pilot-smoke.md](pilot-smoke.md) | Deterministic loopback end-to-end pilot journey and expected observations |
| [demo-deployment.md](demo-deployment.md) | Live demo at insteadly.org: host/runtime, build/install, verification, auth-off state, the Stage 6F development Resend/provisional-policy host delta and owner gates |
| [production-migration.md](production-migration.md) | Controlled read-only migration/clean-store checks, explicit apply, production baseline and expected compiled set/table count |
| [auth-production-readiness.md](auth-production-readiness.md) | Stage 7B production auth gates, owner readiness matrix, exact owner actions and cutover order; no production auth enabled |
| [session-restart-drill.md](session-restart-drill.md) | Local Postgres session-restart proof and manual process-restart recipe; production drill remains blocked |
| [demo-test-account-cleanup.md](demo-test-account-cleanup.md) | Blocked owner-authorized cleanup of the synthetic Firebase test identity and fresh-store demo-data pre-check |
| [stripe-live.md](stripe-live.md) | Stage 7C PR1–PR3 live pack inputs (including least-privilege restricted `rk_live_` app key), webhook events, read-only readiness check, explicit withdrawal/refund execution and reconciliation, blocked owner/counsel gates; no live mode or live refund enabled |
| [withdrawals.md](withdrawals.md) | Stage 7C PR2/PR3 withdrawal legal-gate inputs, operator approve/execute workflow, signed refund events, provider refund rows and reconciliation; blocked counsel/notification/live-acceptance gates; no real provider refund call |
| [launch-authorization.md](launch-authorization.md) | Stage 7F-PR1 production-only owner launch-authorization file, temporary legal publication labels, §4.1 note resolutions and the separate temporary withdrawal gate; no owner record or deployment |
| [notifications-production.md](notifications-production.md) | Stage 7E PR1 production notification approval/legal gate, versioned policy/category/template classification, preferences and one-click unsubscribe, signed Resend feedback and confirmation triggers; fail-closed while owner/counsel inputs are absent |

Operator CLI mutations require the documented actor and safe reason/evidence inputs; audit
and proof rows store safe codes/counts only, never content, emails, tokens or provider
payloads. Support request commands use `--actor` plus fixed safe codes and an evidence
reference (see [support-access.md](support-access.md)).
