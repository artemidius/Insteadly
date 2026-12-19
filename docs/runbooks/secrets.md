# Secrets

Secrets are injected by the environment/owner secret store, never committed and never
printed. This file lists names and safe presence checks only; no values.

## Existing and Stage 5A/5B secret names

- `INSTEADLY_POSTGRES_DSN` (DB connection string)
- `INSTEADLY_TWILIO_ACCOUNT_SID`, `INSTEADLY_TWILIO_AUTH_TOKEN`
- `INSTEADLY_TELNYX_API_KEY`
- `INSTEADLY_GIGGY_API_KEY`, `INSTEADLY_DEEPSEEK_API_KEY`, `INSTEADLY_OPENAI_API_KEY`
- `INSTEADLY_STRIPE_SECRET_KEY`, `INSTEADLY_STRIPE_WEBHOOK_SECRET`,
  `INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET`
- `INSTEADLY_FIREBASE_CREDENTIALS_FILE` (private service account file)
- `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY` (keyed HMAC for bounce/suppression hashes)
- `INSTEADLY_RESEND_API_KEY` (Resend transactional email key; required when
  `notifications.email_provider=resend`; never printed, committed or returned to a browser)
- `INSTEADLY_PG_BACKUP_DSN` / `INSTEADLY_PG_RESTORE_DSN` (owner-provided backup/restore
  connection env names; scripts never echo them)

Notification/support/retention/metrics credentials for production are **not** created or
configured in this stage. The development composition can select `notifications.email_provider=resend`
with `INSTEADLY_RESEND_API_KEY`; the product sender is
`Insteadly <contact@insteadly.org>`. Production notifications are still refused, and
support credentials/production allowlist and production monitoring/backup secrets remain
open owner gates.

## Presence checks (no values)

```bash
[ -n "${INSTEADLY_POSTGRES_DSN:-}" ] && echo "postgres dsn: present" || echo "postgres dsn: absent"
[ -n "${INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY:-}" ] && echo "email hash key: present" || echo "email hash key: absent"
[ -n "${INSTEADLY_RESEND_API_KEY:-}" ] && echo "resend api key: present" || echo "resend api key: absent"
```

Never echo, log, paste into tickets or commit a value. `.env` is ignored; use the
production secret store with least privilege and rotation. Preflight/runbooks report
presence/status only. If a secret may have leaked, rotate it in the owner secret store,
restart the process and preserve safe audit/log evidence (no secret values).

## Rotation and no-secret-in-logs

- Rotate at the provider/secret-store boundary; this repo has no production rotation
  automation. Email hash-key rotation changes suppression hashes; an owner-reviewed
  migration would be needed for old suppression rows (not done here).
- Logs/errors/tests must not contain secret values. `internal/core/config.Summary`
  redacts secret keys; operator CLIs print presence/status only. Runbook and backup
  scripts never print the DSN.
