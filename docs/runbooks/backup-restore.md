# Backup and restore

Scripts: `scripts/ops/pg-backup.sh`, `scripts/ops/pg-restore.sh`. They read the DSN from
an environment variable (or a private libpq service entry), never echo it and never put
the DSN in argv. Production storage, encryption, off-site copies and restore approval
remain owner gates; this stage proves only a local/test drill.

## Scripts

```bash
# Backup to an explicit owner-supplied path. Env DSN name defaults to
# INSTEADLY_PG_BACKUP_DSN; --service uses a private service entry instead.
INSTEADLY_PG_BACKUP_DSN='<dsn>' scripts/ops/pg-backup.sh --file /secure/backup.dump

# Restore requires --confirm. A non-empty target is refused without it and is reported
# when confirmed; use a fresh target wherever possible.
INSTEADLY_PG_RESTORE_DSN='<dsn>' scripts/ops/pg-restore.sh \
  --file /secure/backup.dump --confirm
```

The restore script uses `pg_restore --no-owner --no-privileges --exit-on-error` and adds
`--clean --if-exists` only after reporting a confirmed non-empty target. Scripts print
only safe completion/refusal messages. The DSN must not be passed as a command argument.

## Local restore drill

```bash
make test-backup-restore
```

This starts synthetic local Postgres containers, migrates the source, inserts synthetic
rows, dumps through `pg-backup.sh`, restores through `pg-restore.sh` into a fresh database,
and verifies the exact migration set `{1,2,4,5,6,7,8,9,10,11,12,13}` and synthetic row counts.
It also checks that restore without `--confirm` is refused, a missing env DSN fails
closed, and no script output contains the DSN/password. It uses no production credentials
or data.

## Verification queries (synthetic/local targets)

```sql
SELECT version FROM schema_migrations ORDER BY version;
SELECT count(*) FROM users;
-- Add the owner-approved row-count/sample checks for the relevant tables.
```

Expected: migrations `1,2,4,5,6,7,8,9,10,11,12,13` (version 3 absent); synthetic row counts match
the source snapshot.

## Production gates (open)

Production backup storage/target, encryption at rest/in transit, off-site and retention
policy, scheduled runs, access control, restore approval and a production restore drill
are owner/ops decisions not implemented or claimed here. After restoring, keep the new
schema/binary or forward-fix; do not delete financial/audit records to ease rollback.
