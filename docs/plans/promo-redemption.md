# Stage 3 — Promo-code redemption on the payments section

**Status:** implementation plan, 2026-12-30. Planning only; no feature code in this stage.
**Branch/base:** `feat/promo-redemption` from `main` `d5e6b07`; worktree
`/Users/q/Insteadly/.local/admin-run`. Never touch the stale primary checkout or its
uncommitted files. Preserve the kickoff edits already in `docs/plans/README.md`.
**Scope source:** the "User roles, admin page and promo codes" kickoff in
[README.md](README.md), the Stage 2 model in [admin-promotions.md](admin-promotions.md)
and the later owner decisions recorded there. Merge authority is granted for this run.
**Out of scope:** any new admin tab/API for promotions, editing/revoking/deleting codes,
per-code expiry inputs, Stripe/product/pricing changes, new dependencies, live payments or
provider traffic, reusing the admin 1000-point display projection as spendable credits, and
unrelated refactors.

## 1. Decisions

1. Redemption is one customer action on the payments/credits section: submit a promo code,
   the server normalizes and validates it, and a successful activation grants the code's
   immutable points as one new spendable credit lot. Points and credits are the same 1:1
   balance already shown by `GET /api/v1/credits/balance`.
2. A code is valid only while the server clock is strictly before its stored exclusive UTC
   deadline. The comparison happens inside the activation transaction at the moment the
   claim is made, using the service clock; it never uses the database clock, a browser
   offset, `CURRENT_DATE`, or market-local time. Equality is closed.
3. One user may activate a code at most once, and total successful activations may not
   exceed the code's activation limit. The per-user primary key and the monotonic
   `activations_used` counter are authoritative; the transaction enforces both without a
   read-then-write window.
4. Promo credits are **global across markets**. The smallest explicit representation is a
   reserved sentinel in the existing lot market columns: `market_id = "*"` and
   `market_timezone = "UTC"`. Purchased and admin-grant lots stay market- and
   timezone-scoped. A shared domain predicate is the only place that decides whether a lot
   is eligible for a request market.
5. A successful activation grants exactly one promo lot and one `grant` ledger entry. The
   lot expires 12 calendar months after the activation instant, using the existing
   exclusive-UTC validity contract with UTC as the reference zone. The code's
   activate-before deadline is not the credit expiry.
6. Claiming the total slot, creating the lot, writing the grant ledger entry, inserting the
   activation row and writing the audit row happen in one database transaction. A failure
   or conflict at any step rolls back all of it, including the slot claim. The standalone
   admin-grant path is not called inside or outside this transaction.
7. The client sends the raw code once in the request body. It is never put in a URL, query
   string, browser storage, log, metric, audit metadata, error message or analytics event.
   The API has no lookup-by-code read endpoint.
8. Only the existing payments/credits page changes; the admin Promotions tab continues to
   read `activations_used` and `activation_limit` and needs no new UI. No Stripe, product,
   pricing, email, provider or deployment change is part of this stage.

## 2. Data model and migration

**No new migration is required.** The Stage 2 migration `0020_promo_codes.sql` already has
the complete shape: `promo_codes` with the immutable points, deadline, limit and counter;
`promo_code_activations` with the `(promo_code_id, user_id)` primary key and required
unique `credit_lot_id`; and `credit_lots` accepting source `promo` with no purchase. The
global-market representation fits the existing `market_id` and `market_timezone` text
columns, so there is no column, table, index or constraint change. The latest compiled
migration stays **0020** (version 3 still absent) and the base table count stays **49**.
Recorded prefix/table expectations, migration-gap fixtures and setup checks stay unchanged.

The Stage 3 promo lot is written with:

- `source = 'promo'`, `purchase_id = NULL`, no offer fields;
- `market_id = '*'`, `market_timezone = 'UTC'`;
- `credits_granted = promo_codes.points` (read in the same transaction);
- `expires_at` = the 12-month UTC expiry from §4;
- non-empty fixed `granted_by` and `grant_reason` values such as `promo` and
  `promo_code_activated`. The code itself and the user's input never appear in these
  fields.

The grant ledger entry has kind `grant`, the lot's id, the code's points, a fixed actor and
reason, and the deterministic idempotency key `promo_activation:<promo_code_id>:<user_id>`.
That key is unique in the existing ledger table and is the durable second fence against a
double grant; it contains IDs, not the bearer code. The activation row stores the promo
id, user id, activation instant and the new lot id.

Domain additions are small: a global-market constant plus an eligibility helper, the
promo credit-lot constructor/validation, and fixed audit/ledger code constants. The
existing admin promo model and tables are reused unchanged.

The new behavior must reject the reserved sentinel in every market-scoped creation path
(catalogue purchase lots and the operator `GrantAdmin` path) so only the promo path can
create a global lot. This is a service-level guard plus tests; no schema change is needed.

## 3. Global-market semantics and affected paths

The eligibility rule is intentionally one predicate, for example a domain helper alongside
the existing lot type that returns true when the lot's market equals the request market or
equals the global sentinel. Every spend/eligibility decision uses it.

| Path | Current behavior | Stage 3 change |
|---|---|---|
| `Reserve` in `internal/core/credits` | Skips every lot whose `MarketID` differs from the call request's market. | Use the shared predicate: request-market lots or the global sentinel are eligible. Purchased/admin lots remain scoped because their market is a real market id. Global lots still sort by expiry and can be reserved, consumed and released like any other lot. |
| `Balance` | Already aggregates every lot for the user; the balance read has no market parameter. | No filter change. Promo lots appear in `lots` and contribute to available/reserved/held after the existing expiry/refund enforcement. |
| Expiry and ledger reads | Iterate the user's lots without a market filter. | No change; promo lots expire through the existing `expire_due` path and their entries remain readable. |
| Withdrawal hold | Holds amounts only for lots linked to an active withdrawal purchase. | No change. A promo lot has no purchase, so it is not held by the withdrawal path. |
| Purchases, refunds, chargebacks | Operate on purchase-linked lots. | No change; promo lots are not purchasable or refundable. |
| Admin grants | Create market/timezone-scoped lots. | Explicitly reject the global sentinel; existing behavior otherwise unchanged. |
| Admin 1000-point projection | Display-only in the balance HTTP handler. | No change and no use in redemption eligibility. An admin who redeems receives a real promo lot; the displayed balance remains the projection, while reservations use the real ledger. |
| Support and privacy export | Read-only views expose lot source/market. | No behavioral change; a global lot is naturally reported with the sentinel and `UTC`. |

`Reserve` is the only spend path that filters by market. The scheduler reaches it through
the existing credit service, so no call-engine change is added. Tests must prove a global
promo lot is refused before activation, eligible from different request markets after
activation, and that purchase/admin lots still do not cross markets.

## 4. Expiry computation

A successful activation uses the server activation instant and the existing
`internal/core/validity` helper with `UTC` as the reference zone and 12 months. That
yields the exclusive UTC instant at the end of the clamped UTC calendar day 12 months
later: month-end dates clamp to the target month's last day, leap years are handled by the
existing helper, and no browser, market, or host timezone is consulted. The result is
stored only in `credit_lots.expires_at`; the existing expiry enforcement and balance
projection already treat it as exclusive. There is no new per-code expiry field or policy
setting, and the activate-before instant is not reused as a credit expiry.

The code's own deadline is likewise an exclusive UTC instant. The activation transaction
compares the server clock read at claim time with `now < activate_before` and treats
equality and later as expired. Tests use a fixed clock at one nanosecond before, exactly
at, and after the deadline, and cover month-end/leap-year expiry plus a nonzero process
timezone.

## 5. Atomic transaction, idempotency and races

Add a small customer-facing redemption service (owned by the credit/promo core, not the
admin service) with one port operation implemented by both local and Postgres stores. The
store owns a single transaction; the core service owns normalization, validation,
expiry calculation, fixed audit construction and error mapping. The transaction follows
this order:

1. Lock the user through the existing per-user credit lock/transaction convention, so the
   redemption serializes with `Reserve`, balance reads, expiry, grants and adjustments for
   that user.
2. Find the promo code by canonical code and lock its row for the remainder of the
   transaction. A missing code is an invalid-code result. Holding this row lock is what
   serializes two different users racing for the last slot.
3. If an activation already exists for `(promo_code_id, user_id)`, return the stable
   already-activated result and change nothing. Also check the deterministic grant-ledger
   key so a prior grant cannot be repeated even if an activation row were removed by a
   future operator path; the ledger is append-only.
4. Read the service clock now that the locks are held. If the code is at or past its
   deadline, return expired. Then claim one slot with a guarded update that increments
   `activations_used` only while it is below `activation_limit` and the deadline is still
   open; zero rows means expired/exhausted. The existing check constraint remains the final
   invariant. Do not use a plain read followed by an unconditional increment.
5. Insert the promo lot, then the grant ledger row with the deterministic key, then the
   activation row pointing at that lot. If any insert conflicts, including a duplicate
   activation or ledger key from an unexpected concurrent path, roll back and map it to
   already activated. The per-activation limit field prevents an over-consume; a
   rollback restores the counter.
6. Insert exactly one audit row in the same transaction. Commit only after all rows are
   written. A commit failure reports an internal error; a retry after an uncertain commit
   finds the activation and returns already activated, so no retry can double-grant.

Lock order is always user then promo code on this path. No current path locks a promo code
and then waits for a user, so this order cannot deadlock with the existing user-first
credit paths. Keep the promo-row lock and the guarded counter update in the same
transaction as the grant; a separate transaction or a call to the standalone admin-grant
method would break the atomicity and could leave a slot claimed without credits. The
Postgres implementation uses row locks in its existing transaction harness; the local
store keeps its existing global credit lock/state-file transaction approximation so both
implementations make the same commit-or-rollback decision in tests.

There is no client-supplied idempotency key. The activation primary key plus the
deterministic ledger key and the promo-row lock make duplicate clicks, same-user retries,
concurrent same-user requests and cross-user last-slot races safe. An activation is
deliberately not replayed as a success: a repeat returns the stable already-activated
error and grants nothing, and the UI can ask the user to refresh the balance.

## 6. API, authorization, validation and rate limiting

Add one authenticated customer route, `POST /api/v1/credits/promo`, beside the existing
credits routes. It uses the existing account-session and no-store/no-sniff handling; an
unauthenticated request is the existing 401 and a suspended/deleted account is blocked by
the existing account gates. The actor is always the session user. An admin may redeem
using the real user id, but the balance display projection stays in the HTTP read model.
No public, unauthenticated or admin-only endpoint is added.

The request body is strict JSON with one field, `code`, and unknown fields are rejected. A
small body cap and the existing strict decoder pattern are used. The value is trimmed,
maximum length checked, ASCII whitespace/hyphens removed, and upper-cased; only the
stored Crockford alphabet/length is accepted. Do not substitute ambiguous letters or
otherwise guess; an input that is still not exactly the canonical format is invalid before
any lookup. The server never trusts a client-supplied user, points, limit, lot, actor or
idempotency key.

Response mapping is content-free and stable:

| Situation | HTTP status | Stable code |
|---|---|---|
| Malformed JSON/body or wrong field type | 400 | `bad_request` |
| Cannot decode/validate the request shape | 400 | existing validation code |
| Malformed or unknown code | 422 | `promo_code_invalid` |
| Known code at/after its deadline | 422 | `promo_code_expired` |
| Activation limit reached | 409 | `promo_code_exhausted` |
| This user already activated the code | 409 | `promo_code_already_activated` |
| Rate limit exceeded | 429 | existing rate-limit response |
| Store/commit/audit failure | 500 | generic internal error |

The success response is 200 and carries only the granted points and the credit expiry
(RFC 3339), for example the new `credits_granted` and `expires_at`; it does not return the
code, the promo id, the internal lot id or other users' data. The handler logs only
request id, route/class and status class on failure. The code is never put into a log
message, error body, URL, breadcrumb, metric label or audit metadata. The route is
registered under the existing `account` rate-limit class rather than a new class, so no
new rate-limit configuration or production-required class is introduced; the limiter
still applies per authenticated user. Tests must assert that a rejected request does not
echo the submitted value and that the limiter wraps the route.

## 7. Payments-section UI and i18n

Extend the existing `CreditsPage` in `web/src/credits` with a compact promo-code section
near the existing package/credit sections, on the same guarded route. It is not a new
page, route or navigation entry. Use the existing design-system classes, page header,
section/heading and state patterns, and the existing typed API module.

The section has a labelled text input, a submit button and helper copy explaining that
the code is checked by the server and that the points become spendable credits. The input
uses no auto-complete and the code is kept only in component memory; it is never copied to
the URL, query string, local/session storage, console or analytics. Submitting is disabled
while a request is in flight to avoid an obvious duplicate click. The server remains the
authority; the client may trim but must not invent a different normalization or points
value.

On success: show a success message with the granted points and the server-provided expiry
formatted by the existing date/time formatter, clear the input, and refresh the balance
(and ledger) through the existing reads so the new lot and grant appear. On an API error:
map the stable codes above to human messages (invalid/expired, exhausted, already
activated, generic failure), never show the submitted code in the error, and refresh the
balance where useful after an already-activated result. Loading, empty and retry behavior
follow the surrounding page. The admin display projection remains server-driven: an admin
still sees 1000, and the page does not compute 1000 or treat it as real credit.

Add a typed `creditsRedeemPromo` method and its request/response types to the existing
client API/types modules; use no new library, state manager or CSS framework. Add all new
labels, helper text, success and error strings to the existing reviewed English catalog
only. Existing balance, pack, purchase, withdrawal and ledger strings and behavior stay
unchanged. Accessibility includes a label, a polite status region and a disabled state.

## 8. Audit

Reuse `OperatorAuditEvent` and the append-only `operator_audit_events` table. Each
successful activation writes exactly one row in the activation transaction:

- actor kind `owner` (the existing customer-actor label used by support intake), actor
  user id from the session, actor role from the stored account;
- action `promo.code.activate`, subject type `promo_code`, subject id = promo id, outcome
  `allowed`, fixed reason `promo_code_activated`;
- empty metadata. The code, points, deadline, limit, lot id and user input are not stored
  in audit metadata; the immutable activation/lot/ledger rows are the record of the grant.

Failed validation, unauthorized attempts, invalid/expired/already-used/exhausted results
and rate-limit refusals write no audit row, avoiding an unauthenticated or attacker-driven
audit volume. The admin create/list audit behavior from Stage 2 is unchanged. No audit
listing endpoint or admin audit UI is added, and no new audit table is introduced.

## 9. Tests and verification

Go unit/HTTP tests:

- normalization accepts lowercase and separator-containing input, rejects too-long and
  non-alphabet values, and never echoes the value; strict JSON rejects unknown fields;
- the deadline predicate rejects at equality and after and accepts one nanosecond before,
  using a fixed service clock independent of `time.Local`; the transaction re-checks the
  deadline at claim time;
- expiry is the 12-month exclusive UTC expiry from the activation instant, including
  month-end/leap-year cases, and is not the activate-before instant;
- success creates exactly one promo lot, one grant ledger entry, one activation and one
  audit row, with the deterministic ledger key and no admin-grant call;
- invalid, expired, exhausted, already-activated, duplicate-click, concurrent same-user
  and concurrent last-slot cases never double-grant and never over-increment; a failure
  injected at each insert/audit step leaves no lot, ledger, activation, audit row or
  consumed slot;
- global promo lots are eligible from a different request market in `Reserve`, and
  purchase/admin lots remain market-scoped; the sentinel is rejected by the
  purchase/admin-grant creation paths;
- the admin 1000 projection does not make a promo or display balance spendable; an admin
  redemption still writes the real lot/ledger for the real user id;
- auth 401, suspended-account blocking, 429 composition, no-store/no-sniff, the stable
  error mappings, and no code in logs or error responses.

Local-store tests cover round-trip, rollback on injected failures, duplicate insertion
and counter semantics for development. Postgres-gated tests reuse the existing throwaway
database harness: apply the existing 0020 migration, assert the recorded compiled set
1–20 and 49 tables (no Stage 3 migration), exercise global lot eligibility through the
real store, run two writers for the last slot and two writers for the same user, and
assert exactly one activation/lot/ledger/audit row and correct rollback. If the Postgres
environment is unavailable, report the gate as unrun rather than substituting a claim.

Vitest/RTL: the promo section appears on the existing credits page; the API method is
called with the input; success shows points/expiry and refreshes balance/ledger; every
error code maps to a stable message without echo; the submit state disables duplicate
clicks; the input reaches the API once and no code is placed in the URL/storage/console;
all new i18n keys exist; existing credits/dashboard/balance tests stay green. Extend the
existing payments browser fixture only if it can seed a promo code through the local test
harness; otherwise use a focused browser test with a fake server and report the Playwright
coverage honestly. No live payment/provider credentials or production promo codes are
used.

Run the narrowest Go and web tests first, then the existing Go and web suites and the
migration/store checks. Do not claim a production deployment, a migrated database or a
live redemption from unit tests; those remain operator actions.

## 10. Risks and boundaries

- **Global sentinel collision:** `*` must be reserved and validated so no catalogue,
  purchase or admin grant can create a non-promo global lot. Keep the eligibility helper
  as the single read rule and add a test for the reverse (non-promo market scoping).
- **Atomicity is the whole feature:** a guarded counter without the lot/ledger/activation
  transaction can consume a slot and grant nothing. Do not use the standalone admin grant,
  and do not split the audit into a second transaction.
- **Deadline clock:** checking with a pre-lock clock or `CURRENT_TIMESTAMP` can admit a
  code after its deadline. Read the service clock inside the locked transaction and test
  the boundary.
- **Expiry interpretation:** the owner said 12 months from activation; this plan follows
  the repository's exclusive end-of-UTC-day calendar-month contract. If the owner later
  wants a different exact-time rule, that is a policy change, not a schema rewrite.
- **Bearer secret handling:** the code is a value-bearing secret. One request field, no
  URLs/logs/errors, no read oracle, rate limiting and strict normalization are mandatory.
- **Admin projection:** the display projection is not credit. Redemption and reservation
  must use the real ledger; tests must prove an admin's displayed 1000 cannot fund a
  redemption or reservation.
- **No architecture drift:** no new dependencies, tables, routes, admin UI, Stripe calls,
  pricing/product changes, provider traffic or unrelated refactors. No migration means no
  operator migration step, but the existing 0020 schema and 49-table expectation must
  still be verified before deployment.

## 11. Expected file map

- Docs: this plan; retain the existing uncommitted `docs/plans/README.md` kickoff/status
  edits. No migration file is expected in this stage.
- Domain/core: extend the credit-lot global-market constants/helper and promo audit/ledger
  constants under `internal/core/domain`; add the customer redemption service and its
  port in the existing credits/promo core; add the promo guard to global-incompatible
  creation paths.
- Storage: promo redemption transaction methods and tests in the Postgres and local credit
  stores; no new migration or table-count fixture change; Postgres-gated race/rollback tests.
- HTTP: `internal/httpapi/credits.go` promo handler, error mapping and route registration
  in `server.go`; handler/rate-limit/no-code-leak tests.
- Web: typed promo redemption types and client method in `web/src/types.ts` and
  `web/src/api.ts`; promo section in `web/src/credits/CreditsPage.tsx`; new English strings
  in `web/src/i18n/index.tsx`; Vitest coverage and any supported Playwright extension.
- Existing admin promotions, Users tab, Stripe/payments, call/credits reservation and
  migration checks remain the regression baseline.
