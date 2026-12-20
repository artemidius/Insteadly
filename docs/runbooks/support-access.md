# Support intake, access, audit and restrictions

Support combines a customer-owned intake with a staff-only, least-privilege read path.
There is no staff credential or identity creation, no free-text search, no bulk export, no
attachment path and no support HTTP route that moves money. Production support remains
refused until the owner supplies the staff identities, mailbox owner, escalation/SLA,
message-access approvers and retention decisions. Support is off by default and is refused
in production even when `INSTEADLY_SUPPORT_ENABLED=true`.

## Customer intake and receipts

An authenticated owner can submit a support request from the account UI
(`/app/support-requests`) or `POST /api/v1/support/requests`:

- fixed category codes: `account`, `call`, `credits`, `technical`, `privacy`, `other`;
- an **optional, bounded message** (at most 2000 characters; control characters refused);
- no attachments, no user/role/category aliases, strict JSON and an 8 KiB body bound;
- a durable in-account receipt (id + `SR-` receipt reference) returned for a new or
  duplicate idempotency key;
- the `support_intake` rate class (`429` + `Retry-After` when enabled).

The UI has no built-in customer notice copy. A versioned notice artifact is supplied by
the owner/counsel and loaded with `INSTEADLY_SUPPORT_NOTICE_FILE`; without it the intake
UI shows no notice. Specifying an unapproved/provisional artifact in production is refused
at startup. The repository's only fixture is
`deploy/phase7e/support-notice.provisional.json`
(`phase7e-provisional-not-owner-reviewed-1`, status `provisional`): it is for local/dev
tests only and is never a production default. `GET /api/v1/support/requests` returns only
the caller's own requests, newest first, with their own message and (when configured) the
versioned notice. Cross-user ids are never returned. No message is stored in logs, metrics
or audit metadata.

## Operator mailbox intake (no send)

`contact@insteadly.org` is the current public contact in the 6F/7A material. The owner
must confirm that address and name who monitors the mailbox before any production copy is
published. This repository has no mailbox credentials and never sends a reply or copies
mail to an unapproved mailbox. Operators record a request they received in the designated
mailbox after verifying ownership (registered email/purchase reference as appropriate):

```bash
# Source must be email or post; evidence is a safe operator reference, not message copy.
go run ./cmd/insteadly-support request intake \
  --user <owner-id> --category privacy|call|credits|technical|account|other \
  --source email|post --evidence <message-id-or-post-ref> \
  --idempotency-key <unique-key> --actor <active-operator-id> \
  [--message-file <path>|--message <text>]
```

The actor must be an active support operator; the target user must exist. `--message-file`
is preferred so message text does not enter shell history or process arguments. The
message is bounded and stored only on the request record; the CLI prints only the request
id, receipt, category, status and source. Duplicate idempotency keys return the same
request. No mail is sent. The operator audit row is written atomically with the request
and its event; an audit failure commits nothing. Duplicate retries are still audited.

## Staff queue, grants and message access

Staff use the existing Firebase session plus the DB allowlist (`support_operators`). An
active operator may list the queue metadata without message content:

```bash
go run ./cmd/insteadly-support request list --actor <active-operator-id> [--limit 50]
```

Queue metadata shows id, receipt, category, status, source, `has_message` and timestamps.
It never includes the message or operator evidence. Reading queue metadata and one
request's metadata is audited (`support.request.queue.read` / `support.request.read`);
a failed audit append fails the read closed.

Message content requires a separate, scoped, expiring grant for a **different** actor.
A privacy admin creates it with the existing CLI, using subject type `support_request`
and scope `message`:

```bash
go run ./cmd/insteadly-support grant create --operator <staff-id> \
  --subject-type support_request --subject <request-id> --scope message \
  --ticket <ref> --expires-at <RFC3339> --actor <privacy-admin-id> --reason <r>
go run ./cmd/insteadly-support grant list --actor <privacy-admin-id>
go run ./cmd/insteadly-support grant revoke --grant <id> \
  --actor <privacy-admin-id> --reason <r>
```

Grants are scoped, expiring (TTL ceiling from `INSTEADLY_SUPPORT_MAX_GRANT_TTL`, at most
24h), no self-grant, and every allowed/denied read appends a content-free audit row in
the same service step. Message scope is valid only for a `support_request` subject;
competing scopes are rejected. The authenticated staff UI's `View message` action calls
`GET /api/v1/support/queue/{id}/message`, which is audited and fails closed when the grant
is missing, expired or revoked. Never put message text, evidence, emails or secrets in a
ticket, URL, log, metric or audit row.

Status actions use fixed safe reason codes and are audited atomically with the status
change and event: an operator-audit failure leaves the prior status in place so the same
action can be retried. Duplicate mailbox retries also write an operator audit row:

```bash
go run ./cmd/insteadly-support request status \
  --request <request-id> --status under_review|resolved|closed \
  --reason-code triage|handled|duplicate|withdrawn|no_response|spam \
  --actor <active-operator-id>
```

Valid transitions are `received -> under_review|resolved|closed`,
`under_review -> resolved|closed` and `resolved -> closed`. Invalid transitions are
refused. There is no free-text note or customer reply path.

## Safe replies, escalation and corrections

Replies go through the owner-designated mailbox (or a later owner-approved in-account
reply feature), never a new unauthenticated write path and never an auto-send from this
code. Do not paste message content into a ticket, audit row, chat or incident note; use
the request id and safe codes. The owner must name the escalation path, SLA, on-call
contact and who may authorize escalation before production. No names or thresholds are
invented in the repository.

Refund/credit corrections use the existing audited operator tooling
(`cmd/insteadly-credits` adjust/withdrawal commands) with actor, reason and idempotency
key. Support agents are read-only unless the owner explicitly grants a separate operator
role; no support HTTP route moves money. The correction workflow/authority is an owner
gate (see [withdrawals.md](withdrawals.md) and [abuse-response.md](abuse-response.md)).

## Bootstrap, revocation and audit

```bash
# Bootstrap the first privacy admin only when no operator exists. Recorded in audit.
go run ./cmd/insteadly-support operator add --user <id> --role privacy_admin \
  --actor <a> --reason <r> --bootstrap
go run ./cmd/insteadly-support operator add --user <id> --role support_agent \
  --actor <a> --reason <r>
go run ./cmd/insteadly-support operator revoke --user <id> --actor <a> --reason <r>

# Privacy-admin audit listing; content-free rows only.
go run ./cmd/insteadly-support audit list --actor <a> --limit 50
```

Revoking an operator or grant takes effect on the next request. Audit is append-only
(Postgres triggers reject UPDATE/DELETE on operator audit and support-request events; the
local adapters use append-only audit/event files) and survives account deletion; its
retention period is an open policy gate. Support-request events are immutable, contain
only safe action/reason codes and actor identifiers, and are classified as retained
`support_audit`: they are counted in the account-deletion `support_audit` proof and are
not foreign-key-blocked when an approved future policy deletes the request row. The
request row itself stays in the `support_request` class. Operator-audit owner resolution
falls back to the retained event `request_id` -> `user_id` mapping after a request row is
deleted, so grant/message-read audit remains in the owner's proof and export.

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

## Retention of support requests

The `support_request` class is added to the fail-closed policy schema and the
account-deletion/export paths without inventing a retention period: the current policy
requires `support_request.retain=true`, so the class is proof-counted as retained and is
not deleted by the retention worker or account deletion in this stage. When the reviewed
policy permits it, `include_support_requests=true` includes the owner's own requests
(including their message) in the versioned export; the committed provisional fixture
keeps it `false`. Support-request event rows are retained under
`support_audit` (also controlled by `include_support_audit_summaries` for export).
The final period, on-account-deletion choice, export scope and legal holds remain
owner/counsel inputs (see [retention-deletion.md](retention-deletion.md)). Support audit
and financial records keep their separate retention rules.

## Blocked owner inputs

Production support stays fail-closed until the owner records: named staff accounts/roles,
mailbox owner and monitoring, escalation/SLA and message-access approvers, approved public
contact and notice copy, refund/credit correction authority, and the final support-request
retention/export/deletion policy. No staff identity, credential, escalation contact or
production claim is created by this PR.
