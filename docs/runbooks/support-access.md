# Support access, audit and restrictions

Support is a staff-only, read-only path with no HTTP write/admin portal and no free-text
user search. Staff use the existing Firebase session plus the DB allowlist; a privacy
admin creates a scoped, expiring grant for a **different** staff actor. Production staff
accounts, IdP flow and credentials remain an owner gate.

```bash
# Bootstrap the first privacy admin only when no operator exists. Recorded in audit.
go run ./cmd/insteadly-support operator add --user <id> --role privacy_admin \
  --actor <a> --reason <r> --bootstrap
go run ./cmd/insteadly-support operator add --user <id> --role support_agent \
  --actor <a> --reason <r>
go run ./cmd/insteadly-support operator revoke --user <id> --actor <a> --reason <r>

go run ./cmd/insteadly-support grant create --operator <id> \
  --subject-type call_request|purchase|credit_lot --subject <id> \
  --scope metadata|transcript|credits --ticket <ref> --expires-at <RFC3339> \
  --actor <a> --reason <r>
go run ./cmd/insteadly-support grant list --actor <a>
go run ./cmd/insteadly-support grant revoke --grant <id> --actor <a> --reason <r>

# Privacy-admin audit listing; content-free rows only.
go run ./cmd/insteadly-support audit list --actor <a> --limit 50
```

Grants are scoped, expiring (TTL ceiling from `INSTEADLY_SUPPORT_MAX_GRANT_TTL`, at most
24h), no self-grant, and every read (allowed or denied) appends a content-free audit row
in the same service step. Audit is append-only (Postgres trigger rejects UPDATE/DELETE;
local file is append-only) and survives account deletion; its retention period is an open
policy gate. Never put transcript/card text, emails or secrets in a ticket or audit row.

## Audited restrictions

```bash
go run ./cmd/insteadly-support restrict --user <id> --scope calls|checkout \
  --reason-code <safe-code> --ticket <ref> [--until <RFC3339>] --actor <a> --reason <r>
go run ./cmd/insteadly-support release --user <id> --scope calls|checkout \
  --actor <a> --reason <r>
```

Only an active privacy admin may restrict/release; the target must exist and differ from
the actor; the reason code/ticket are validated safe identifiers and the audit row stores
the code, not free text. `calls` makes the scheduler defer/no-dial with the safe blocked
reason `account_restricted`; `checkout` refuses new credit checkouts with
`403 account_restricted`. Existing calls/credits follow their existing rules. Expiry or
release restores eligibility.

Production support remains disabled/refused in production until credentials and the
operating model are owner-approved.
