# Backup and restore

Scripts: `scripts/ops/pg-backup.sh`, `scripts/ops/pg-restore.sh`,
`scripts/ops/pg-backup-encrypted.sh`, `scripts/ops/pg-restore-encrypted.sh`. Scripts read
the DSN from an environment variable (or a private libpq service entry), never echo it and
never put the DSN in argv. Production encryption/key custody, the off-site destination,
final retention, scheduled-run ownership and restore approval remain **open owner/ops
gates**; this stage proves the capability with synthetic local commands and a local drill,
not a production restore.

## Plain local backups (interim only)

The existing daily host backup is a **local plain** dump under `/var/backups/insteadly`
with a 14-day period and one verified restore. It is not encrypted at rest and not
off-site, so it does **not** meet the production backup exit. The plain scripts remain for
local/test use only until the owner gates close; do not describe them as production-ready.

```bash
# Backup to an explicit owner-supplied path. Env DSN name defaults to
# INSTEADLY_PG_BACKUP_DSN; --service uses a private service entry instead.
INSTEADLY_PG_BACKUP_DSN='<dsn>' scripts/ops/pg-backup.sh --file /secure/backup.dump

# Restore requires --confirm. A non-empty target is refused without it and is reported
# when confirmed; use a fresh target wherever possible. --require-empty refuses any
# non-empty target even with --confirm (used by the encrypted wrapper for drills).
INSTEADLY_PG_RESTORE_DSN='<dsn>' scripts/ops/pg-restore.sh \
  --file /secure/backup.dump --confirm --require-empty
```

The restore script uses `pg_restore --no-owner --no-privileges --exit-on-error` and adds
`--clean --if-exists` only after reporting a confirmed non-empty target. Scripts print
only safe completion/refusal messages. The DSN must not be passed as a command argument.

## Encrypted/off-site wrapper (capability; gates open)

The owner supplies two executable commands; this repository supplies no method, key,
credential or destination value:

| Variable | Owner-supplied command contract |
|---|---|
| `INSTEADLY_BACKUP_CRYPT_CMD` | `encrypt <plaintext-file> <encrypted-file>`, `verify <encrypted-file>`, or `decrypt <encrypted-file> <plaintext-file>`. Encryption must be authenticated (AEAD, or encrypt-then-MAC/verified MAC bound to the ciphertext). `verify` must authenticate the artifact and exit non-zero on tamper, wrong key or missing key without writing plaintext. The command owns the chosen encryption method and key custody; it must read key material from its own protected custody, never argv/logs. |
| `INSTEADLY_BACKUP_OFFSITE_CMD` | `put <local-file> <label>` or `get <label> <local-file>`. The command owns the off-site destination and credentials. |

The backup wrapper runs the existing plain backup into a private temporary directory,
encrypts it, calls the crypt command's `verify` mode on the ciphertext, places the
authenticated encrypted local copy at `--file`, then copies that artifact off-site. The
plaintext temp is removed on every exit path; the local encrypted copy may remain only if
owner retention allows it. The restore wrapper always fetches the encrypted artifact
**from off-site** by label, verifies its authentication before decrypting, decrypts it
into a private temporary directory and restores with `--require-empty` into a fresh
target. A tampered artifact, wrong key or missing key fails closed before restore and
leaves no temporary plaintext. Neither wrapper prints the DSN, keys, destination or other
secret values.

## Backup success marker and backup age (owner threshold)

The owner sets `INSTEADLY_BACKUP_MARKER_FILE` to an owner-chosen path. The plain backup writes
one UTC RFC3339 timestamp there only after `pg_dump` succeeds; the encrypted wrapper
suppresses that inner marker and writes the marker only after encryption, verification
and the off-site put all succeed. A failed backup leaves the previous marker unchanged
and creates none on a first run.

**Ownership/mode contract:** the marker is a non-secret timestamp and the scripts
explicitly write it mode `0644` so a service user such as `insteadly` can read it even
when a root backup timer writes it. The marker's parent directory must be searchable by
the service user. Use a dedicated root-owned directory that is readable/traversable by
the service group (for example `root:insteadly 0750`, or `root:root 0755`), never the
root-only backup artifact directory or a root-only secret/config directory, and do not
put backup dumps, keys or secrets in that directory. The service user only needs to
traverse the directory and read the timestamp; the directory should not be writable by
the service. If the timer instead runs as the service user, the same directory
requirement still applies.

```bash
# Example owner setup for a root backup timer and service user/group insteadly.
sudo install -d -o root -g insteadly -m 0750 /var/lib/insteadly-monitoring
# Use this path in both environments:
#   INSTEADLY_BACKUP_MARKER_FILE=/var/lib/insteadly-monitoring/backup.marker
# After the first approved backup writes the timestamp, verify as the service user:
sudo -u insteadly test -r /var/lib/insteadly-monitoring/backup.marker && \
  echo "service can read backup marker"
stat -c '%a %U:%G %n' /var/lib/insteadly-monitoring/backup.marker
# Expected marker mode 0644 (ownership may be root:root from the timer).
```

Do not point the marker inside `/var/backups/insteadly` while that directory is
root-only `0700`, or inside `/etc/insteadly`: the service user cannot traverse those
directories and `/readyz` would report `backup=missing`.

The service reads the same marker path plus the owner-supplied
`INSTEADLY_BACKUP_MAX_AGE` (a positive duration; no default is committed) when the
loopback metrics listener is enabled. `/readyz` reports backup `ok`, `stale`, `missing`
or `not_configured`; a missing marker, stale marker or unconfigured marker monitor returns
`503`, so green readiness always asserts backup freshness. `/metrics` exposes
`insteadly_backup_last_success_timestamp_seconds` and `insteadly_backup_age_seconds`.
The marker path, threshold, marker-directory ownership, backup timer environment and
alert route are owner/ops gates; this repository does not install or change the timer.
The full enablement order and alert classes are in
[logs-metrics-alerts.md](logs-metrics-alerts.md) and
[monitoring-rate-limits.md](monitoring-rate-limits.md).

```bash
# Owner-supplied environment for the backup timer (path is site-specific).
INSTEADLY_BACKUP_MARKER_FILE=<owner-chosen-service-readable-marker-path> \
INSTEADLY_BACKUP_CRYPT_CMD=<owner-supplied-encryption-command> \
INSTEADLY_BACKUP_OFFSITE_CMD=<owner-supplied-off-site-command> \
INSTEADLY_PG_BACKUP_DSN='<dsn>' \
scripts/ops/pg-backup-encrypted.sh \
  --file /secure/insteadly/insteadly_prod.dump.enc --offsite-label insteadly_prod-<label>

# Service environment (owner supplies the max age).
INSTEADLY_METRICS_ENABLED=true
INSTEADLY_BACKUP_MARKER_FILE=<owner-chosen-service-readable-marker-path>
INSTEADLY_BACKUP_MAX_AGE=<owner-chosen-duration>
```

```bash
# Environment includes the service/owner secret store; the commands own keys/destination.
INSTEADLY_BACKUP_CRYPT_CMD=<owner-supplied-encryption-command> \
INSTEADLY_BACKUP_OFFSITE_CMD=<owner-supplied-off-site-command> \
INSTEADLY_PG_BACKUP_DSN='<dsn>' \
scripts/ops/pg-backup-encrypted.sh \
  --file /secure/insteadly/insteadly_prod.dump.enc --offsite-label insteadly_prod-<label>

INSTEADLY_BACKUP_CRYPT_CMD=<owner-supplied-encryption-command> \
INSTEADLY_BACKUP_OFFSITE_CMD=<owner-supplied-off-site-command> \
INSTEADLY_PG_RESTORE_DSN='<fresh-target-dsn>' \
scripts/ops/pg-restore-encrypted.sh --offsite-label insteadly_prod-<label> --confirm
```

Use the same environment-file discipline as the service (`/etc/insteadly/secrets.env`
stays root-only and is loaded by systemd). Verify only paths with
`systemctl show insteadly -p EnvironmentFiles`, never `-p Environment`. No secret value,
key, DSN, personal data or provider payload belongs in command output, tickets or
`docs/evidence`.

## Local restore drill

```bash
make test-backup-restore
```

This starts synthetic local Postgres containers (Postgres 16 for the local harness), migrates the
source, inserts synthetic rows, dumps through `pg-backup.sh`, restores through
`pg-restore.sh` into a fresh database, and verifies the exact compiled migration set
`{1,2,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20}` (version 3 absent), **49** public base
tables (including `schema_migrations`) and synthetic row counts. The same drill also
exercises the encrypted/off-site wrapper with fake owner-supplied encryption and
destination commands, removes the local encrypted copy before restore, restores from the
off-site encrypted artifact into a fresh target, verifies the exact set/table count/rows,
and proves the wrapper refuses a non-empty target and missing owner commands. It also
checks that restore without `--confirm` is refused, a missing env DSN fails closed,
tampered ciphertext, wrong-key and missing-key restores fail before touching the target
or leaving temporary plaintext, and no script output contains the DSN/password/key. It
also verifies the success marker is written only after the plain dump or the encrypted
off-site put and is absent after failures. It
uses no production credentials or data and is still local synthetic evidence, not the
production drill.

## Postgres 18 production restore drill recipe (owner-authorized)

**Never restore over `insteadly_prod` or any live database without explicit separate
approval.** This recipe restores an encrypted off-site copy into a fresh empty target on
the production Postgres major version (18), verifies it, then discards it. It requires a
verified encrypted/off-site backup label, restore approval, the owner-supplied encryption
and off-site commands, and the Postgres 18 client tools (`pg_restore`, `psql`) on the
operator path.

1. **Approve and prepare.** Record the operator, date, backup label/date, target service
   entry and restore approval. Create a **fresh empty** database on Postgres 18 (not the
   live database). Use a private libpq service entry so no DSN appears in argv.
2. **Verify the target major version and emptiness** (read-only):

   ```bash
   psql -X "service=<fresh-target-service>" -tAc "SHOW server_version_num"
   psql -X "service=<fresh-target-service>" -tAc \
     "SELECT count(*) FROM information_schema.tables
      WHERE table_schema = 'public' AND table_type = 'BASE TABLE'"
   ```

   Expected: `server_version_num` is Postgres 18 (`>= 180000`) and the table count is `0`.
   Stop if the target is not empty or is not the production major version.
3. **Fetch, decrypt and restore** through the wrapper, which uses the fresh target and
   `--require-empty`:

   ```bash
   INSTEADLY_BACKUP_CRYPT_CMD=<owner-supplied-encryption-command> \
   INSTEADLY_BACKUP_OFFSITE_CMD=<owner-supplied-off-site-command> \
   scripts/ops/pg-restore-encrypted.sh \
     --offsite-label <verified-encrypted-backup-label> --confirm \
     --service <fresh-target-service>
   ```

   The wrapper prints only safe completion/refusal messages. Do not restore over the live
   service database.
4. **Verify the exact restored state**:

   ```bash
   psql -X "service=<fresh-target-service>" -tAc \
     "SELECT string_agg(version::text, ',' ORDER BY version) FROM schema_migrations"
   psql -X "service=<fresh-target-service>" -tAc \
     "SELECT count(*) FROM information_schema.tables
      WHERE table_schema = 'public' AND table_type = 'BASE TABLE'"
   psql -X "service=<fresh-target-service>" -tAc \
     "SELECT count(*) FROM schema_migrations WHERE version = 3"
   ```

   Expected: `1,2,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20`; **49** public base tables
   (including `schema_migrations`); and `0` for reserved version 3. If the compiled release
   has advanced, update the expected set/table count with the release and rerun.
5. **Owner-approved row/smoke checks.** Run only the owner-approved count-only or synthetic
   smoke queries for the restored copy (for example `SELECT count(*) FROM users`,
   `purchases`, `call_requests`, `appointments`, `credit_lots`, `notification_events`,
   `support_requests`, `withdrawal_requests`). Compare against the approved source
   snapshot/ticket. Do not select or record emails, message bodies, health data, tokens,
   payment details or other personal data in the drill record.
6. **Discard and record.** Drop the fresh target only after approval, then record
   operator/date, artifact label (not content), migration set, table count, owner-approved
   counts, observed safe commands and any failure. No secrets or personal data in
   `docs/evidence`. Never delete financial/audit records from the live database for
   rollback.

## Verification queries (synthetic/local targets)

```sql
SELECT version FROM schema_migrations ORDER BY version;
SELECT count(*) FROM information_schema.tables
WHERE table_schema = 'public' AND table_type = 'BASE TABLE';
SELECT count(*) FROM users;
-- Add the owner-approved row-count/sample checks for the relevant tables.
```

Expected: migrations `1,2,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20` (version 3 absent),
49 public base tables including `schema_migrations`, and synthetic row counts matching the
source snapshot.

## Production gates (open)

Production backup storage/target, encryption method and key custody, off-site destination,
retention policy, access control, timer coverage of `insteadly_prod`, backup age/success
alerting, restore approval and a production restore drill are owner/ops decisions not
closed by this implementation. After restoring, keep the new schema/binary or
forward-fix; do not delete financial/audit records to ease rollback. The current local
plain 14-day backup described in [demo-deployment.md](demo-deployment.md) is interim and
does not meet the production exit.
