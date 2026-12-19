# Stage 5B operations runbooks

These runbooks document the local/test-operable Stage 5B controls. They do **not** close
the production gates: deployment, data region, secret store, production backup storage,
encryption/off-site copies, monitoring/alert routing, trusted-proxy IP semantics and
distributed limits remain open owner gates. No runbook command uses real user/health
data, real credentials or a live provider.

| Runbook | Use |
|---|---|
| [retention-deletion.md](retention-deletion.md) | Reviewed policy, dry-run, holds, applied runs, deletion proof |
| [incident-kill-switch.md](incident-kill-switch.md) | Stop dialing, cancel active calls, stop workers, revoke support |
| [support-access.md](support-access.md) | Staff allowlist, JIT grants, audit, audited restrictions |
| [abuse-response.md](abuse-response.md) | Per-user call/checkout restrictions, holds, evidence, recovery |
| [backup-restore.md](backup-restore.md) | Local backup/restore scripts and the restore drill |
| [logs-metrics-alerts.md](logs-metrics-alerts.md) | Loopback metrics, log redaction, alert queries/thresholds |
| [secrets.md](secrets.md) | Secret inventory, presence checks, rotation and no-secret-in-logs |

All operator CLI mutations require `--actor` and `--reason`; audit and proof rows store
safe codes/counts only, never content, emails, tokens or provider payloads.
