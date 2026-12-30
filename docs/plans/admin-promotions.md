# Stage 2 — Admin Promotions tab and promo-code creation

**Status:** implementation plan, 2026-12-30. Planning only; no feature code in this stage.
**Branch/base:** `feat/admin-promotions` from `main` `005cfea`; worktree
`/Users/q/Insteadly/.local/admin-run`. Never touch the stale primary checkout or its
uncommitted files. Preserve the kickoff edits already in `docs/plans/README.md`.
**Scope source:** the "User roles, admin page and promo codes" kickoff in
[README.md](README.md) and the Stage 1 decisions in [admin-users.md](admin-users.md).
Merge authority is granted for this run.
**Out of scope:** redemption/activation on the payments section, crediting points, any
promo-activation endpoint, live payments/provider traffic, Stripe product or pricing
changes, new dependencies, custom promo codes, edit/delete/revoke actions, promo credit
expiry policy, and unrelated refactors.

## 1. Decisions

1. A promo code is a small immutable record owned by the promotions use case: points,
   an activation deadline, and a total activation limit. "Points" are the existing
   spendable credits, 1:1. Stage 2 stores the points value only; it creates no credit
   lot, ledger entry, balance change or payment.
2. The admin supplies only points, the activate-before date and the activation limit.
   The code is generated and owned by the server, cannot be supplied or changed by the
   client, and is not editable after creation. No custom-code field or endpoint is added.
3. An activation — the Stage 3 redemption action on the payments section — is one user
   activating one code once. The per-user rule and the total limit are durable data-model
   rules prepared in Stage 2 and enforced by the Stage 3 transaction. Stage 2 creates no
   activations.
4. The activation deadline is an exclusive, unambiguous UTC instant derived from a
   date-only admin input. It is not a credit expiry and is never inferred from the
   browser or server local timezone. See §4.
5. Stage 2 prepares the credit-grant link needed by Stage 3 without implementing any
   credit behavior: an activation has a required one-to-one credit-lot link and the
   credit-lot source constraint admits `promo`. Stage 3 still needs an owner decision
   for the granted credits' expiry; that is a policy value, not a schema shape.
6. Admin authorization and auditing reuse Stage 1: the admin middleware, the role read
   from storage on every request, and the append-only `operator_audit_events` table.
   No client-supplied role/actor/owner, second audit table, or admin audit UI is added.
7. A code is accepted only while the server clock is strictly before its deadline.
   Creation also requires the deadline to be in the future. A code whose deadline has
   passed remains listed as expired but cannot be created with an already-past deadline.
8. There is no update/revoke/delete operation in this stage. A code is immutable once
   created. Mistakes therefore cannot be corrected in Stage 2; that is an explicit scope
   boundary, not an implicit revoke feature.
9. A code has no "unlimited" sentinel. The activation limit is a positive integer and
   defaults to `1` when omitted. Zero, negative, fractional and non-numeric values are
   invalid.

## 2. Data model and migration

Add `0020_promo_codes.sql` next to `0019_account_roles.sql`. The migration is additive,
seeds no rows and changes no existing data. It creates the activation model now so Stage
3 can grant credits and enforce both limits without rewriting these tables.

`promo_codes`:

- `id text PRIMARY KEY` — opaque ID following the existing random-ID convention.
- `code text NOT NULL` — canonical generated code; `UNIQUE`; a format check for the
  generator alphabet/length in §3.
- `points integer NOT NULL CHECK (points > 0)` — spendable credits granted per
  activation. No credit lot is created here.
- `activate_before timestamptz NOT NULL` — exclusive UTC activation deadline. Stored as
  an instant, not a date string, so Stage 3 can compare directly and a future exact-time
  input would not need a table rewrite.
- `activation_limit integer NOT NULL DEFAULT 1 CHECK (activation_limit > 0)`.
- `activations_used integer NOT NULL DEFAULT 0` with
  `CHECK (activations_used >= 0 AND activations_used <= activation_limit)`. This is the
  monotonic total-limit counter maintained in the same transaction as an activation; it
  prevents deletion/scrubbing of an activation row from freeing a used slot. Stage 2
  always writes `0`.
- `created_by text NOT NULL REFERENCES users(id) ON DELETE RESTRICT` — the admin actor.
- `created_at timestamptz NOT NULL`.
- Index `(created_at DESC, id DESC)` for the newest-first admin listing. The unique code
  index is the collision guard. No index for a client-supplied search, since there is no
  search endpoint.

`promo_code_activations`:

- `promo_code_id text NOT NULL REFERENCES promo_codes(id) ON DELETE RESTRICT`.
- `user_id text NOT NULL REFERENCES users(id) ON DELETE RESTRICT`.
- Primary key `(promo_code_id, user_id)` — one user can activate a code at most once.
- `activated_at timestamptz NOT NULL`.
- `credit_lot_id text NOT NULL UNIQUE REFERENCES credit_lots(id) ON DELETE RESTRICT` —
  every activation has exactly one promo credit lot. Required, not nullable: an
  activation without its granted credits is not a valid committed state. Stage 3 creates
  the lot and activation in one transaction; the link is the audit/reconciliation anchor.
- Index on `(user_id, activated_at DESC)` for owner data/export paths. The primary key
  covers "how many consumers" and "already used" checks by code.

Prepare the credit-grant shape in the same migration by widening the existing
`credit_lots` source check to admit `promo` (alongside `purchase`/`admin_grant`) and
extending its shape check: a `promo` lot has no purchase, and still has explicit grant
actor/reason text. This is a constraint-only, additive change; no existing lot is
rewritten and no credit service behavior changes in Stage 2. `credit_lots.expires_at`
remains the single expiry authority for granted credits.

The domain adds a promo-code model (ID, canonical code, points, deadline, limit, used
count, creator, created time) and a constant for the new credit source. The existing
`AdminStore` port and both local/Postgres implementations gain the promo create/list
methods so the same admin service keeps the actor check and audit rule. Stage 2 adds no
new store backend, table for audit, or config switch.

Migration expectations must be updated with the code: compiled versions become 1–20
(version 3 still absent) and the base table count becomes **49** (two new tables; the
credit-lot constraint change adds no table). Update every recorded prefix expectation,
the migration-gap fixtures and the setup/verification checks that currently name 0019
and 47. Production application remains an operator action.

## 3. Code generation and uniqueness

- Generate 12 characters from the Crockford Base32 alphabet
  (`0123456789ABCDEFGHJKMNPQRSTVWXYZ`, 32 symbols) using the existing crypto/rand
  convention. That is 60 bits of randomness, excludes the ambiguous I/L/O/U letters, and
  is long enough that enumeration is not a useful strategy. Coverage of the per-activation
  rate limit belongs to Stage 3; Stage 2 does not create a public lookup oracle.
- Store and return the canonical form: uppercase, no separators. Stage 3 may accept
  lowercase and strip spaces/hyphens when normalizing user input, but it must look up the
  canonical stored value. Stage 2 never accepts a caller's code candidate.
- The unique database constraint is authoritative. The service generates, asks the store
  to insert the code and its audit row atomically, and retries the whole attempt on a
  code-uniqueness conflict with a small fixed bound (five attempts). A collision must be
  distinguishable from other insert failures (for example by the code constraint name),
  and must not create a partial promo row or a stray audit row. Exhaustion is an internal
  error, not a user-editable-code path.
- The code is immutable and is never derived from an ID, date, points value or sequence.
  Do not send it to logs, error messages, trailers or audit metadata. The admin create
  response and the admin-only listing are the only readers in this stage. Copyable display
  in the UI is sufficient; no public lookup, share URL or redemption route is added.

## 4. "Activate before" date semantics

The admin enters a calendar date `D` (`YYYY-MM-DD`). That date denotes the **exclusive
start of `D` in UTC**: the stored deadline is `D` at `00:00:00Z`. A code is activatable
only while `now < deadline`; it cannot be activated on or after `D`. It is not inclusive
of the selected day. "Activate before 2027-01-01" means the last open instant is just
before 2027-01-01 00:00 UTC; an admin who intends "through January 1" enters January 2.
The admin UI must state this rule next to the date field.

This is deliberately a UTC date rather than a server-local, browser-local,
market-local or DST-aware end of day:

- The API accepts and returns date-only strings. The server parses them with UTC date
  semantics, stores the instant in `activate_before`, and compares using UTC; it never
  uses `time.Local`, the database session timezone, `CURRENT_DATE`, or a browser-provided
  offset. The conversion is identical in every process timezone and on DST days.
- The listing returns the same date-only string derived from the stored UTC instant. The
  UI renders that string as entered and labels it UTC; it must not run it through a
  local-time `Date`/formatter that could shift the displayed day. The created timestamp
  may use the existing timestamp formatter because it is a real instant.
- Invalid calendar dates, timestamps, offsets and bare numbers are rejected. The input is
  strict: date-only, no time component.
- Creation requires the deadline instant to be strictly after the server's current UTC
  time. Stage 3 must still re-check the deadline at activation time because it can pass
  between creation and activation. A top-level domain predicate used by both stages is
  the single boundary rule.
- Stage 3's activation comparison must be exactly `now.Before(deadline)`; equality is
  closed. Tests cover one nanosecond before, equality and after with a fixed clock.

The deadline is an activation deadline only. It does not set the expiry of the granted
credits. The credit lot expiry is a separate Stage 3 value governed by §10.

## 5. Limit and activation semantics

- `activation_limit` is the maximum number of distinct successful activations for the
  code. The per-user rule is the activation primary key; the total rule is the guarded
  `activations_used` counter plus the check that it never exceeds the limit.
- Stage 2 writes no activation rows and does not expose activation. The listing shows
  `activations_used` (currently zero) and the limit so the Stage 3 UI can reuse the shape.
- The Stage 3 transaction described in §10 must claim a slot and insert the activation in
  the same transaction as the credit grant. Replays, duplicate clicks, concurrent
  attempts by the same user, and a race for the last slot must not consume more than one
  slot or grant credits twice.
- The counter is monotonic for accounting: deleting or scrubbing an activation record must
  not make an old slot available again. No deletion/scrub path is added in this stage.
- A code past its deadline remains listed and keeps its usage; creation rejects a past
  deadline. There is no "expired means deleted" cleanup in this stage.

## 6. Admin API and service

All routes stay under `/api/v1/admin` and use the existing admin middleware chain:
session plus storage-backed role re-check, refusal of suspended/deletion-requested and
non-admin accounts, no-store/no-sniff response handling, and the existing account
rate-limit class. The admin service also re-checks the actor, so the store is not an
authorization boundary. Unauthenticated requests are 401; authenticated non-admins 403.
There is no new public, payments or redemption route in this stage.

| Method/path | Purpose |
|---|---|
| `GET /api/v1/admin/promotions` | Bounded newest-first promo-code list. |
| `POST /api/v1/admin/promotions` | Validate and create one promo code. |

Create input, decoded strictly with unknown fields rejected: `points` (required positive
integer), `activate_before` (required `YYYY-MM-DD`), `activation_limit` (optional positive
integer; omitted means `1`, explicit null is invalid). A `code`, `id`, `created_by`,
`activations_used`, or any other field is rejected rather than ignored. Integer fields
must be integral JSON numbers within the storage range; fractional/string values are
invalid. The actor comes only from the session. The created response is `201` with the
same promo-code shape used by the list.

List query: `limit` (default 25, 1–100) and an opaque `cursor`; ordered by
`(created_at DESC, id DESC)` with a stable cursor like the Users tab. List response:
`{ "promo_codes": [...], "next_cursor": "" }`. Each promo code carries `id`, `code`,
`points`, `activate_before` (date-only UTC string), `activation_limit`,
`activations_used` and `created_at` (RFC 3339). The creator id is available in storage
for the audit/account record but is not needed by the tab. The list never needs to expose
the user/activation rows.

The core service owns generation, date conversion, defaulting, validation, collision
retry and audit construction; the store owns the atomic insert/list and the final unique
constraint. HTTP owns only strict decoding, status mapping and response encoding. A
store or audit failure on create returns no 201 and leaves no promo row; a list failure
leaves no partial page. Stable validation errors stay content-free and never echo the
generated code.

## 7. Audit

Reuse `OperatorAuditEvent` and `operator_audit_events` exactly as Stage 1 does. Each
successful creation writes one row in the same database transaction as the promo insert:

- actor kind/role `admin`, actor id from the session, action `promo.code.create`, subject
  type `promo_code`, subject id = promo id, outcome `allowed`, fixed reason code
  `promo_code_created`;
- no free-text reason, no personal fields beyond actor id, and no generated code, points
  value, limit or date in the audit metadata. The immutable promo row is the record of
  those values. Failed validation, unauthorized requests and code-collision attempts do
  not write an audit row;
- list is a read and is not audited in this stage. No audit-listing endpoint or admin UI
  is added. Activation auditing belongs to Stage 3.

The local store may approximate transaction/audit locking with its existing lock and JSON
pattern, but it must not append the audit row if the promo insert fails. Postgres must
commit or roll back both rows together.

## 8. Promotions tab and i18n

- `/app/admin` keeps its route and admin-only guard. Turn the current single Users tab
  into a real tab shell with `Users` (default, existing behavior) and `Promotions`.
  Existing Users loading, pagination, actions, dialogs and failure states remain
  unchanged; switching tabs must not add admin API calls for non-admin visitors.
- The Promotions tab is a creation form plus the newest-first list. Inputs: points,
  activate-before date, activation limit pre-filled with `1`. There is no code input.
  Client validation mirrors the server (positive integers, required date, positive
  limit) but the server remains authoritative. The date field uses a plain date value,
  displays the UTC rule and does not convert the chosen day through the browser's local
  timezone; the server must re-check the future deadline.
- On success, show the server-generated code prominently in a success region, clear the
  form back to defaults and refresh the list. The list shows code, points, activate-before
  date with UTC wording, limit, activations used (for example `0 / 1`) and created time.
  It has loading, empty, error/retry and previous/next states consistent with the Users
  tab. No edit/revoke/delete, no custom-code field, no redemption action and no fake
  Stage 3 button.
- Use the existing design-system classes, page header, dialog/table/state patterns and
  typed API response types. Add creation/list methods in the existing client API module;
  no new library, state manager or CSS framework.
- Add the new labels, helper text, validation, success, columns, paging and state
  strings to the existing reviewed English catalog only. Points must be described as the
  same 1:1 points/credits; the UI must not imply a second currency or a paid price.
  Preserve the existing Users strings and accessibility labels.

## 9. Tests and verification

Go unit/HTTP tests: date-only parsing/conversion is UTC and independent of
`time.Local`; invalid dates are rejected; the boundary predicate is open one nanosecond
before the deadline and closed at equality and after; creation rejects an already-past or
equal deadline; limits default to 1 and reject non-positive/fractional values; generation
uses the stated alphabet/length; a collision retry succeeds without duplicate rows or
audit rows; creation writes exactly one audit event; list ordering/cursors/limits and
`activations_used=0`; admin-only 401/403, no-store/no-sniff and rate-limit composition;
unknown/client-supplied fields including `code` are rejected; malformed bodies never
create rows; no credit lots or ledger rows are created by create/list. Existing Users
routes and middleware tests must still pass.

Storage tests: local store round-trip, audit rollback/absence on failed create, stable
paging and atomically unique creation. Postgres-gated tests reuse the throwaway database
harness: migration 0020 applies, compiled versions 1–20 and 49 tables, existing 0019
users/roles remain intact, code uniqueness, both activation FKs, the per-user primary key,
the required/unique credit-lot link, the `activations_used <= activation_limit` check,
and acceptance of a `promo` credit lot/source while existing purchase/admin-grant shapes
still hold. Exercise an audit-plus-promo transaction and a duplicate code insert; these
are schema/storage checks, not an activation endpoint. If the Postgres environment is
unavailable, report the gate as unrun rather than substituting a claim.

Vitest/RTL: default Users tab and switching to Promotions; admin-only rendering and no
promotions API call for non-admins; create form defaults limit to 1, validates fields,
sends the date string unchanged, submits, shows the server-generated code and refreshes;
list columns, used/limit, loading/empty/error/retry and paging; server errors are shown
without a success state; the selected date is not shifted by a non-UTC browser timezone
(the UI must display the date-only value); all new i18n keys exist; existing Users tests
stay green. Extend the existing admin Playwright fixture with an admin creating and
seeing one code in the tab if the seeded-admin harness supports it, using no live
provider or payment credentials.

Run the narrowest tests first, then the existing Go and web suites. Do not claim a
production migration, a live promo redemption or credit granting from these tests; those
remain unrun until Stage 3 and its owner decisions.

## 10. How Stage 3 consumes the model

Stage 3, on the payments section, normalizes the consumer's code and operates in **one**
store transaction:

1. Find the promo code by canonical code. Check the shared date boundary with the server
   clock and reject a missing/expired code.
2. Claim a total slot with a guarded update of `activations_used` where it is below
   `activation_limit` and `now < activate_before`, returning the code's points and
   deadline. Zero rows means sold out/expired. Do not read-then-write without the guard.
3. Within that same transaction create the credit lot with source `promo`, the code's
   points and the Stage 3 expiry decision, plus its grant ledger entry. Use an
   idempotency key derived from the promo id and user id. The required activation/lot
   link means the lot must exist before the activation row is inserted.
4. Insert the activation row with that `credit_lot_id`, which enforces one user per code.
   A duplicate-key conflict means already activated and must roll the transaction back,
   including the slot claim and the lot. A last-slot race is serialized by the slot
   update; two different users cannot both take the last slot. If any grant/insert fails,
   the slot claim and activation must roll back. Do not call the current standalone
   admin-grant method before or after committing the activation.
5. Commit and audit the activation with the same fixed-code/actor pattern. The code's
   points are immutable, so the activation records the granted lot, not a mutable price.

The per-user primary key, total-limit counter/check, activation-to-lot link and accepted
`promo` source are already present; Stage 3 should need no rewrite of these tables. It
must add its own service/port transaction method (or an equivalent shared transaction
boundary), tests for replay/concurrency and the user-facing error mapping. It must not
reuse the Stage 1 admin display projection as spendable credits.

Owner decisions that remain before Stage 3 can ship: the expiry to pass for promo credit
lots (existing credit lots require an explicit expiry; the activate-before date is not a
substitute), and the market context used to create the lot. Neither changes the Stage 2
promo/activation table shape. If the owner later wants a per-code expiry input, that is a
new additive field and input, not part of this approved set.

## 11. Risks and boundaries

- **Date surprise:** a date-only deadline is UTC and excludes the named day. The UI rule
  and tests must make that explicit; do not silently switch to browser or market time.
- **Credit expiry gaps:** Stage 2 stores points but grants nothing. Stage 3 must not
  invent permanent credits or reuse the activation deadline as the credit expiry without
  the owner's decision.
- **No correction path:** codes are immutable and cannot be revoked in this stage. Wrong
  points/limits remain until Stage 3 adds an explicit owner-approved operation.
- **Limit enforcement is not a schema-only property:** the check/counter and unique keys
  support the invariant, but only the Stage 3 guarded transaction enforces "do not exceed
  the total". Direct SQL or a second write path could break it. Keep one owner/write path.
- **Bearer-secret handling:** the generated code grants value in Stage 3. Do not log it
  or put it in URLs, audit metadata or client error text; Stage 3 must rate-limit and
  normalize the redemption input. Creation/listing remain admin-only and no-store.
- **Migration operations:** the table count changes 47 to 49 and the compiled migration
  set changes, even though existing data is untouched. Update the recorded expectations
  and production verification notes; do not seed a code. Production application stays an
  operator action.
- **No new dependencies and no credit/Stripe scope:** no Stripe, product, pricing,
  payment-provider, live-credit, email, secret or deployment changes. Existing Users tab
  and admin authorization remain the regression baseline. Primary checkout is untouched.

## 12. Expected file map

- Docs: this plan; retain the existing uncommitted `docs/plans/README.md` stage status.
- Storage: new `internal/adapters/storage/postgres/migrations/0020_promo_codes.sql`;
  promo methods in the Postgres and local admin stores; migration/table-count and
  gap-fixture updates; new local and Postgres-gated tests.
- Domain/core: promo-code types, date predicate, source/audit constants and
  `AdminStore` promo methods; create/list/default/retry logic in `internal/core/admin`;
  unit tests. No credit-grant implementation.
- HTTP: promo handlers and route registration beside the Stage 1 admin handlers/tests in
  `internal/httpapi/admin.go` and `internal/httpapi/server.go`; no redemption route.
- Web: typed promo response/input and create/list methods in `web/src/types.ts` and
  `web/src/api.ts`; tab shell and `web/src/admin` Promotions-tab component/tests; new
  strings in `web/src/i18n/index.tsx`; extend the admin e2e fixture.
