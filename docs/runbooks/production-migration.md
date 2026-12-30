# Production migration and clean-store checks (Stage 7E PR4)

**Status:** controlled operator path implemented; **no production migration was run and
production remains blocked** by the open owner/counsel/ops gates. This recipe is for the
owner-authorized production migration window. Use the same non-secret config and root-only
secret environment as `insteadly.service`; never put a DSN, key or secret in argv, shell
history, logs, tickets or evidence.

Scripts/commands: `cmd/insteadly-migrate`, `cmd/insteadly-preflight`,
[backup-restore.md](backup-restore.md). The verified production baseline is Postgres 18
database `insteadly_prod` with applied migrations **1–16** and **44** public base tables
(including `schema_migrations`). The compiled release in this branch is **1–20** with
**49** tables: `0017_notifications_production.sql` adds `email_feedback_pending`,
`0018_support_requests.sql` adds `support_requests` and `support_request_events`,
`0019_account_roles.sql` adds `users.role` and `users.suspended_at` (columns only), and
`0020_promo_codes.sql` adds `promo_codes` and `promo_code_activations` and widens the
credit-lot source shape for the future promo grant.
Version 3 stays reserved and absent. Do not edit or reapply merged/applied migrations
0015/0016; a later correction is a follow-up migration.

## What the commands do

`insteadly-migrate` requires `storage.provider=postgres`. It opens the configured
Postgres store and never prints row data, DSNs or secrets.

**Production startup and operator CLIs do not auto-migrate.** The service and the
Postgres operator CLIs (`insteadly-retention`, `insteadly-support`, `insteadly-notify`,
`insteadly-calls`, `insteadly-credits`, `insteadly-directory-import`) verify the exact
compiled migration set, table count and clean-store state and refuse when anything
differs; only `insteadly-migrate --apply` mutates migrations in production. The service
runs the 7A legal gate before opening storage, so provisional legal content cannot cause a
production schema mutation. Development/test storage keeps its startup migration behavior.

| Command | Behavior |
|---|---|
| `insteadly-migrate --check` | Read-only. Requires the exact compiled migration set and table count, the reserved version 3 absent, and a clean store. Prints versions/counts and exits non-zero on drift. |
| `insteadly-migrate --clean-store` | Read-only. Prints only demo/test marker counts (zero required) and exits non-zero when any is non-zero. |
| `insteadly-migrate --apply` | Explicit mutation. Requires a recorded baseline (or the already-compiled set) with its exact table count and zero clean-store markers; applies only pending compiled migrations transactionally, then re-verifies the exact compiled set, table count and clean store. It refuses an unknown applied set, a wrong baseline table count or a dirty store. |

Clean-store checks cover demo/test accounts, test-mode purchases, demo-seeded credit lots
and ledger rows, demo-seeded call cards/requests/appointments/notifications and synthetic
directory practices/doctors. Counts only: no row content is selected or printed.

## Read-only baseline checks (required before `--apply`)

Run with the production service environment loaded by the owner:

```bash
./insteadly-migrate --clean-store
```

Confirm `clean_store.clean=true` and every count `0`. Then confirm the recorded baseline
with the owner-supplied private libpq service entry (no DSN in argv):

```bash
psql -X "service=<owner-supplied-production-service>" \
  -c "SELECT version FROM schema_migrations ORDER BY version"
psql -X "service=<owner-supplied-production-service>" \
  -c "SELECT count(*) FROM information_schema.tables
      WHERE table_schema = 'public' AND table_type = 'BASE TABLE'"
```

Expected: migrations `1,2,4,5,6,7,8,9,10,11,12,13,14,15,16` (version 3 absent) and **44**
tables. Do not continue if the set or count differs, if `schema_migrations` is missing, or
if any clean-store count is non-zero. Stop and let the owner choose a fresh database;
never delete data without a backup and explicit approval.

## Owner-authorized apply

1. Confirm the owner authorization, migration window and the verified encrypted/off-site
   backup taken before migration ([backup-restore.md](backup-restore.md)). Do not start
   without a verified backup. Production startup/CLIs will refuse the old baseline until
   this controlled step succeeds; they never apply pending migrations themselves.
2. Apply only the release's pending migrations with the explicit flag:

   ```bash
   ./insteadly-migrate --apply
   ```

   It prints `migrations.applied_before`, `migrations.tables_before`,
   `migrations.applied_after`, `migrations.tables_after` and the clean-store counts. It
   refuses to apply from an unrecorded set or a table-count mismatch.
3. Verify the final exact state and readiness report:

   ```bash
   ./insteadly-migrate --check
   ./insteadly-preflight
   ```

   Expected: applied set
   `1,2,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20`, `migrations.tables=49`,
   `migrations.version3_present=false`, `clean_store.clean=true` and
   `local_preflight=ok`. `insteadly-preflight` also verifies the table count and clean-store
   markers; it does not serve traffic, switch the host or enable production.
4. Record the safe operator/date/commands/results and leave the service cutover, demo
   removal and production enablement to the separate approved 7F launch. This step does not
   point the live service at `insteadly_prod`.

## Rollback and failure handling

Migrations are transactional and serialized. If the exact set/table count is wrong, if
the store is not clean, or if any check fails, stop; do not edit an applied migration or
delete data to force a match. Restore the verified backup into a fresh target only under
explicit restore approval, then forward-fix with a reviewed follow-up migration. Use the
backup to recover; never delete financial or audit records to ease rollback. See
[backup-restore.md](backup-restore.md) for the production Postgres 18 restore drill recipe.

## Open gates

The production migration window/authorization, Postgres DSN/role, clean-store decision,
backup encryption/key custody, off-site destination, final backup retention and restore
approval remain owner/ops inputs. This repository does not invent them, install or rotate
credentials, or claim the production migration or launch happened.
