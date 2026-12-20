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
- `INSTEADLY_BACKUP_CRYPT_CMD` / `INSTEADLY_BACKUP_OFFSITE_CMD` (Stage 7E PR4
  owner-supplied executable paths for the authenticated encrypted/off-site backup
  wrapper; the crypt command must provide `encrypt`/`verify`/`decrypt` with authenticated
  ciphertext (AEAD or verified MAC bound to the ciphertext). The encryption method, key
  custody and off-site destination belong to those owner commands, not this repository.
  They are configuration paths, not key values, and remain gated)
- The migration command uses the same `INSTEADLY_STORAGE_PROVIDER=postgres` and
  `INSTEADLY_POSTGRES_DSN` as the service; see
  [production-migration.md](production-migration.md). The migration command never needs a
  second DSN name and never prints it.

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
[ -n "${INSTEADLY_BACKUP_CRYPT_CMD:-}" ] && echo "backup encryption command: present" || echo "backup encryption command: absent"
[ -n "${INSTEADLY_BACKUP_OFFSITE_CMD:-}" ] && echo "backup off-site command: present" || echo "backup off-site command: absent"
[ -x "${INSTEADLY_BACKUP_CRYPT_CMD:-/nonexistent}" ] && echo "backup encryption command: executable" || echo "backup encryption command: not executable"
[ -x "${INSTEADLY_BACKUP_OFFSITE_CMD:-/nonexistent}" ] && echo "backup off-site command: executable" || echo "backup off-site command: not executable"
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


## Production ownership, verification and rotation (Stage 7E PR4)

This PR installs and rotates **no** credential. The owner/ops owner of each secret records
the secret-store entry, who may read it, the rotation owner/schedule and the verification
result outside git. The repository only names variables and checks presence.

- **Service loading:** `/etc/insteadly/secrets.env` remains root-only (`root:root 0600`)
  and is loaded by the systemd unit. `/etc/insteadly/insteadly.env` holds non-secret config
  and stays `root:insteadly 0640`. Verify loaded paths only:
  `systemctl show insteadly -p EnvironmentFiles`. Never run `systemctl show insteadly
  -p Environment`, which can print values. Never copy `secrets.env` to a backup, ticket or
  second path.
- **Postgres/migration:** the production DSN is the service secret
  `INSTEADLY_POSTGRES_DSN`. The controlled migration and preflight commands require
  `INSTEADLY_STORAGE_PROVIDER=postgres` and read that same secret; no DSN is passed in
  argv/history. A migration/restore operator uses the service environment or an equivalent
  owner-approved secret-store injection. Rotation follows the owner store with a bounded
  migration/restore window and verified reconnect; do not print or commit the DSN.
- **Encrypted/off-site backup:** the owner supplies `INSTEADLY_BACKUP_CRYPT_CMD` and
  `INSTEADLY_BACKUP_OFFSITE_CMD` and their configuration. The encryption method and key
  custody, off-site destination/credentials and final retention are owner/ops gates. Keys,
  passphrases, destination credentials and wrapped backup artifacts are never in code,
  logs, command arguments, evidence or git. The crypt command must read its key material
  from protected custody and authenticate the ciphertext; tampered, wrong-key or
  missing-key restores fail before decryption and leave no temporary plaintext. The
  off-site command owns destination credentials. Rotate by the owner process and re-run
  the Postgres 18 restore drill in
  [backup-restore.md](backup-restore.md) after key/destination changes.
- **Notification/email:** `INSTEADLY_RESEND_API_KEY`,
  `INSTEADLY_RESEND_WEBHOOK_SECRET` and `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY` stay
  root-only. Webhook-secret rotation is done at the provider and then restarted; a wrong
  secret fails signed feedback closed. Hash-key rotation changes suppression hashes and
  invalidates old unsubscribe tokens; it needs an owner-reviewed migration (not done
  here). Do not rotate these while rotating backup keys unless the owner plan says so.
- **Firebase/Stripe/telephony/AI:** the service-account file path
  (`INSTEADLY_FIREBASE_CREDENTIALS_FILE`), Stripe live keys/webhook secrets and other
  provider keys remain owned by their provider/owner. Presence checks must not read or
  print file contents or values. No production credential is created, installed or rotated
  by this PR.

Before/after the authorized production migration window, verify only presence and
permission outcomes through the safe checks above and the service's sanitized startup
summary. The current host still has the old demo/local service and local plain backups;
the production migration, encrypted/off-site backup setup, credential installation and
restore drill remain owner-authorized operations.
