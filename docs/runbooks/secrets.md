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
- `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY` (keyed HMAC for bounce/suppression hashes
  and the derived unsubscribe-token encryption key)
- `INSTEADLY_RESEND_API_KEY` (Resend transactional email key; required when
  `notifications.email_provider=resend`; never printed, committed or returned to a browser)
- `INSTEADLY_RESEND_WEBHOOK_SECRET` (Resend/Svix `whsec_...` feedback-signature secret;
  required for the production feedback route; never printed, committed or returned)
- `INSTEADLY_PG_BACKUP_DSN` / `INSTEADLY_PG_RESTORE_DSN` (owner-provided backup/restore
  connection env names; scripts never echo them)

Notification/support/retention/metrics credentials for production are **not** created or
configured by the repository. The development composition can select
`notifications.email_provider=resend` with `INSTEADLY_RESEND_API_KEY`; the 6F/7A public
contact material is `contact@insteadly.org`, but the owner must confirm the production
sender and monitoring address. Stage 7E PR1 adds the separate
`INSTEADLY_RESEND_WEBHOOK_SECRET` and the notification approval file path
(`INSTEADLY_NOTIFICATIONS_APPROVAL_FILE`). Production notifications still fail closed
until the approved policy/approval, final legal versions and all secrets exist; approval
and policy files are not secrets but are owner/counsel versioned artifacts. Support
credentials/production allowlist and production monitoring/backup secrets remain open
owner gates.

## Presence checks (no values)

```bash
[ -n "${INSTEADLY_POSTGRES_DSN:-}" ] && echo "postgres dsn: present" || echo "postgres dsn: absent"
[ -n "${INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY:-}" ] && echo "email hash key: present" || echo "email hash key: absent"
[ -n "${INSTEADLY_RESEND_API_KEY:-}" ] && echo "resend api key: present" || echo "resend api key: absent"
[ -n "${INSTEADLY_RESEND_WEBHOOK_SECRET:-}" ] && echo "resend webhook secret: present" || echo "resend webhook secret: absent"
[ -n "${INSTEADLY_NOTIFICATIONS_APPROVAL_FILE:-}" ] && echo "notification approval path: present" || echo "notification approval path: absent"
```

Never echo, log, paste into tickets or commit a value. `.env` is ignored; use the
production secret store with least privilege and rotation. Preflight/runbooks report
presence/status only. If a secret may have leaked, rotate it in the owner secret store,
restart the process and preserve safe audit/log evidence (no secret values).

## Rotation and no-secret-in-logs

- Rotate at the provider/secret-store boundary; this repo has no production rotation
  automation. Email hash-key rotation changes suppression hashes and invalidates
  previously issued unsubscribe tokens; an owner-reviewed migration would be needed for
  old suppression rows (not done here). Rotate the Resend webhook secret with the
  provider and restart; a wrong secret makes signed feedback fail closed.
- Logs/errors/tests must not contain secret values. `internal/core/config.Summary`
  redacts secret keys; operator CLIs print presence/status only. Runbook and backup
  scripts never print the DSN.
