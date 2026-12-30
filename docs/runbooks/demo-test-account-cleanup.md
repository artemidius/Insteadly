# Demo/test-account cleanup (blocked production operation)

**Do not run this yet.** It is an owner-authorized production operation, blocked on the
production Postgres DSN, Firebase owner access, a backup and explicit cleanup authorization.
Stage 7B did not delete or disable any Firebase user, did not run any production SQL and
did not migrate the local demo store. Read the decision and risks in
[`docs/plans/7b-firebase-auth.md`](../plans/7b-firebase-auth.md) §4.3/§5 first.

## Non-negotiable preconditions

- Production uses a **fresh Postgres store** migrated through `0020` (49 tables), not a copy of
  `./data` or the demo database. Demo credits, purchases, requests, appointments,
  transcripts, cards and the old test-phone marker must never be migrated.
- The owner has explicitly authorized deletion or disabling of the synthetic Firebase
  identity and any additional test users named in the evidence. Do not treat the owner's
  personal Google account as a test account.
- A production backup exists and is restorable (see
  [backup-restore.md](backup-restore.md)). Record the backup path/date, never its contents.
- No secret, DSN, service-account file content, token or cookie is printed or committed in
  this procedure. Use the host's secret store or a private env file.

Known synthetic identity from the Phase 6C/6D/6F evidence:

- Firebase test email: `ps.sborets+insteadly-phase6@gmail.com` (owner alias, not the owner's
  personal account). Confirm its Firebase UID and any other test UIDs in the Firebase
  console; record only the explicit identifiers in the operator ticket.

## 1. Read-only pre-check (before any mutation)

On the planned production database, using a read-only connection or `psql` with
`default_transaction_read_only=on`:

```sql
SELECT version FROM schema_migrations ORDER BY version;
-- expect {1,2,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20}; version 3 is reserved and absent

SELECT column_name FROM information_schema.columns
WHERE table_name = 'users' AND column_name = 'test_phone_verified_at';
-- expect zero rows: migration 0013 dropped the marker column

SELECT id, email, firebase_uid, auth_source, status, created_at
FROM users
WHERE lower(email) IN (lower('ps.sborets+insteadly-phase6@gmail.com'));

SELECT count(*) AS demo_credit_lots FROM credit_lots
WHERE granted_by = 'demo-seeder'
   OR grant_reason = 'demo.mode=mock demo grant — not a purchase';

SELECT count(*) AS demo_credit_ledger FROM credit_ledger_entries
WHERE actor = 'demo-seeder'
   OR reason = 'demo.mode=mock demo grant — not a purchase';

SELECT count(*) AS demo_cards FROM call_cards
WHERE card->'preferences'->>'notes' LIKE 'demo-seed:%'
   OR card->>'reason' LIKE 'Demo %';

SELECT count(*) AS demo_appointments FROM appointments
WHERE confirmation_reference LIKE 'DEMO-%';

SELECT id, user_id, status, created_at FROM purchases
ORDER BY created_at DESC LIMIT 20;
```

In Firebase Console → Authentication → Users, search for the synthetic email and any
other test UIDs listed in the operator ticket. Record the UID(s) and current
enabled/disabled state. This is a read-only pre-check.

**Stop if any of the following is true:**

- the migration set is not the expected set, or `test_phone_verified_at` still exists;
- any demo credit/card/appointment marker count is non-zero;
- the `users` row list is non-empty on a store intended to be launched (the fresh
  production store must not contain the synthetic test user);
- there is a purchase that is not clearly an owner-approved test purchase.

A non-fresh store is not repaired by this runbook. Keep it out of production, restore a
fresh backup/database, and complete the reviewed 7E retention/deletion decision with the
explicit row identifiers. Stage 7B does not authorize ad hoc bulk deletion of user,
financial or audit rows and does not provide a substitute for the fresh store.

## 2. Backup

After the pre-check and owner authorization, take and verify a backup before any data
change (owner-supplied production DSN; no DSN in argv):

```sh
INSTEADLY_PG_BACKUP_DSN='<production DSN from the secret store>' \
  scripts/ops/pg-backup.sh --file /secure/insteadly/pre-7b-cleanup.dump
```

Record the backup path, timestamp and operator; do not echo the DSN or dump contents.
Confirm the restore target/approval separately; do not restore over production unless the
owner invokes the incident procedure.

## 3. Remove or disable the synthetic Firebase identity

Use the owner's Firebase Console access (Authentication → Users), not a committed
credential:

1. Search the explicit synthetic email/UID from the ticket.
2. Prefer **disable** first, verify no test workflow still needs it, then delete after the
   owner sign-off. Provider user deletion is irreversible; the owner's personal Google
   account must not be touched.
3. If a matching `users` row exists in the fresh production store, **stop** and handle it
   through the owner-approved account deletion path/7E review rather than deleting SQL
   rows manually.
4. Record the UID, action (disabled/deleted), actor and timestamp in the operator ticket
   (no tokens, cookies, credential contents or personal data beyond the explicit test
   identifier).

Firebase user deletion removes sign-in only. It does not delete local credits, cards,
requests, transcripts, purchases or audit records; those remain the 7E retention/deletion
work.

## 4. Post-check

After the provider action, repeat the read-only SQL checks above. Expected on a fresh
production store: zero rows for the synthetic user, zero demo markers and no test-phone
marker column. In Firebase Console, the synthetic user is absent or disabled as recorded.
Confirm production startup still reports the sanitized auth/storage gates and that no test
account or demo route is exposed (the 6E demo selector and `/api/v1/demo/seed` route are
retired in 7F PR2).

## 5. Rollback / stop conditions

- Database change: stop and restore from the verified backup, or forward-fix under the
  incident/owner process; never delete financial/audit records to ease rollback.
- Provider deletion: irreversible. Prefer disabling until the owner confirms no test or
  support workflow depends on the identity.
- Any unexpected demo rows, test purchases, missing backup, ambiguous account identifier or
  missing owner authorization: **stop and escalate**; do not improvise SQL.

Evidence of the performed cleanup belongs in `docs/evidence/phase7b/` with identifiers
redacted to the explicit test email/UID and no secrets or personal data.
