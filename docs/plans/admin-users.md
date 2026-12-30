# Stage 1 — Account roles, admin access and the Users tab

**Status:** implementation plan, 2026-12-30. Planning only; no feature code in this stage.
**Branch/base:** `feat/admin-users` from `main` `3b7983b`; worktree `/Users/q/Insteadly/.local/admin-run`.
Never touch the stale primary checkout or its uncommitted files; leave the kickoff edits in
`docs/plans/README.md` as they are.
**Scope source:** the "User roles, admin page and promo codes" kickoff in
[README.md](README.md). Merge authority is granted for this run.
**Out of scope:** the Stage 2 Promotions tab and any promo-code storage/API; promo redemption;
live payments, Stripe product/pricing changes, provider traffic, new dependencies, and unrelated
refactors.

## 1. Decisions

1. A user's role is an account property, not an auth-provider claim, a support-staff allowlist
   entry or an overload of the existing account-lifecycle `status`. Add `role` and a separate
   suspension marker to `users`; `status` keeps its current `active`/`deletion_requested`
   meaning.
2. The server is the only authority. The role is read from storage on every authenticated
   request; the Account-menu entry and client route are visibility only. No client-supplied
   role, no Firebase custom claim, and no role cache in the session.
3. Admin access and support access stay separate. Being an admin does not add a
   `support_operators` row or grant the support queue, a JIT grant or transcript access. Those
   existing staff paths remain unchanged.
4. Admin mutations reuse the existing append-only `operator_audit_events` table and
   `OperatorAuditEvent` model. No second audit table or admin audit UI is added.
5. Suspension is reversible access suspension. It is not deletion, does not change credits or
   call data, and does not use the lifecycle `status`.
6. An admin's displayed points are a read projection: `GET /api/v1/credits/balance` reports
   available `1000` for an admin. Real credit eligibility, reservation, consumption, refunds,
   ledger, purchases and withdrawals keep using the real ledger. The projection must not live in
   `internal/core/credits` or any spend path.
7. "Current users" means accounts that are not deletion-requested/tombstoned. Suspended accounts
   are current and listed. Stats are operational, not a finance reconciliation: see §6.
8. The first admin is seeded by an operator CLI after the owner's normal account exists. There is
   no admin-creation API, env auto-promotion or seed UI.

## 2. Data model and migration

Add `0019_account_roles.sql` (0018 is the current latest):

- `users.role text NOT NULL DEFAULT 'user'` with a check for `user`/`admin`.
- `users.suspended_at timestamptz NULL`; null means not suspended.
- Indexes for the admin list and the "is there another active admin?" check, including a
  created-at ordering index for current-user listing.
- The migration is additive and seeds no rows. Existing accounts become `user` and active.
- It adds columns, not tables: the compiled migration version set becomes 1–19 (version 3 still
  absent) and the expected base-table count stays **47**. Update the compiled-set/table-count
  expectations and store verification alongside the migration.

Domain `User` gains a `Role` type (`user`, `admin`) and an internal suspension timestamp. Role is
serialized (the SPA needs it for the menu); suspension stays an internal/admin-read field. The
Postgres and local stores select/scan both fields with safe defaults for existing local JSON
records. All identity/profile upserts must preserve role and suspension; they may not reset them.
Existing account deletion still tombstones the identity and marks the status, but the account is
excluded from admin listing and cannot authenticate, so a stale role cannot act.

`OperatorAuditEvent` is reused as-is. Admin actions use fixed action/reason codes, actor kind
`admin` (or `operator` for the seed CLI), no free-text reason or personal data, and subject type
`user`. The existing append-only trigger and subject-scan index are sufficient.

## 3. Admin identification and enforcement

- Return `role` in the existing `user` JSON used by `/api/v1/auth/me` and the auth responses. The
  role comes from the stored account, never from the request body.
- Add an admin-only middleware beside the account middleware. It runs after
  `requireAccountSession` and re-checks the loaded user: role `admin`, not suspended, not
  deletion-requested. Non-admin authenticated requests get a stable 403; unauthenticated requests
  get 401; auth-off/cookie modes fail closed as they already do for account routes. The check is
  server-side on every request, so demotion/suspension takes effect on the next request even if
  the SPA still shows the old menu.
- Put admin operations in a small core admin service (role changes, suspension changes, user
  summaries and the bootstrap operation) with a new port implemented by Postgres and local
  stores. Wire it as an `App` dependency. The HTTP layer owns only validation, status mapping,
  no-store/no-sniff headers and JSON envelopes.
- Reuse the existing rate-limit class for account reads/writes rather than adding a limiter or
  dependency. No new public/unauthenticated admin surface.

## 4. Suspension semantics

Suspend sets `suspended_at`; unsuspend clears it. Both are audited. Neither changes the lifecycle
`status`, the email, the role, credits, purchases, calls or the support allowlist.

While suspended, the account cannot sign in/exchange a Firebase token and every existing
session-authenticated endpoint fails, including account, credits, call/directory, notifications
and support-intake routes. Enforcement happens in the shared Firebase `Authenticate` and
`Exchange` paths (and the equivalent legacy path if it can still reach an account), before an
admin surface is considered. Public pages, public catalogue/market reads and provider webhooks
are unaffected. The session record is not deleted; the per-request check is what blocks access,
and an unexpired session can work again after unsuspend. This stage does not automatically cancel
already-scheduled/in-flight calls or issue refunds: those remain the existing operator cancel and
credit tools. Unsuspend deliberately does not restore a deleted account.

The SPA handles the dedicated suspended error by clearing its local user and showing an explicit
sign-in message instead of a generic failure. A suspended admin has no admin access until
unsuspended by another active admin.

## 5. Admin-only API

All are under `/api/v1/admin`, require the admin middleware, return no-store/no-sniff JSON, accept
the session user as the actor, and never accept a role, actor, balance or stats value from the
client.

| Method/path | Purpose |
|---|---|
| `GET /api/v1/admin/users` | Paged current-user list with the Users-tab fields; bounded limit and stable cursor ordered by registration date. |
| `POST /api/v1/admin/users/{id}/promote` | Set role `admin`. |
| `POST /api/v1/admin/users/{id}/demote` | Set role `user`. |
| `POST /api/v1/admin/users/{id}/suspend` | Set the suspension marker. |
| `POST /api/v1/admin/users/{id}/unsuspend` | Clear the suspension marker. |

Actions are idempotent: a request that changes nothing returns success without a new audit row.
Missing/deleted targets are 404. Self-demotion/self-suspension and removing or suspending the
last eligible admin are conflicts with stable error codes. Promotion of a suspended user is
allowed but still cannot sign in until unsuspended. There is no API to enumerate audit rows or to
create the first admin. No Users-tab detail/export endpoint is needed.

## 6. Users-tab data

Each row is built by the admin store from the existing tables, not from client-side enumeration:

- identity: id, email, role, suspended state, registration date (`users.created_at`);
- calls made: count of the user's `call_attempts` that actually entered the call path
  (`started_at IS NOT NULL`), not scheduled/preparing/cancelled attempts and not legacy C5
  orders. Attempts not placed are not calls made;
- money spent: per-currency sums of live-mode purchases that were paid, using the recorded total
  less recorded refunds; checkout-pending, failed, expired and test-mode purchases are excluded.
  Currencies are never added across each other. This is a simple recorded lifetime-net-spend
  view, not a chargeback/tax/finance reconciliation.

A single bounded query per page (with aggregate subqueries, not per-row N+1 calls) and the
existing owner indexes keep the tab usable. The local store mirrors the same definitions for
development/tests. The API returns integer minor amounts plus currency and dates; the SPA formats
them with the existing locale/date helpers and `Intl.NumberFormat`, so no second currency table
or pricing rule is added.

## 7. Promote/demote safeguards and audit

Keep these checks in the admin service, with the final guard and mutation in one transaction:

- Actor must be an authenticated, active, unsuspended admin (middleware plus service check).
- Target must be a current account; self-role changes and self-suspension are refused.
- A role change or suspension may not remove the last eligible admin. "Eligible" means role
  `admin`, lifecycle active and not suspended; this also prevents a deletion-requested admin
  from counting as cover. Promote/demote/suspend lock or otherwise serialize the affected rows in
  Postgres, and the last-admin count is evaluated in the same transaction as the change and
  audit row. Tests cover two concurrent demotions/suspensions.
- Self-promotion of an already-admin is a no-op; repeated actions are harmless.
- Each effective change writes one content-free audit row atomically with the mutation:
  actor id/role `admin`, action `account.role.promote`/`account.role.demote`/`account.suspend`/
  `account.unsuspend`, subject type `user`, subject id, outcome and fixed reason code. Denied
  last-admin/self attempts may be audited as denied without exposing data; no request reason text
  is stored.
- The local store can keep its current lock/JSON/audit approximation; production atomicity is the
  Postgres path. CLI bootstrap uses the same role guard and writes its own audit event.

## 8. Admin balance projection

Only the existing balance read model changes. For a session user with role `admin`, the handler
sets the displayed `available` to the constant `1000` before serializing; reserved/held/lots can
remain the real read fields. The credits service still receives the real user id and real ledger
for every reservation, call charge, purchase, refund, ledger query and withdrawal. Non-admin
responses are byte-for-byte unchanged. The constant lives in server code, not in the SPA, and the
projection is covered by a test proving an admin cannot spend the displayed points if the real
balance is lower. No admin-only points lot is created, no balance is persisted, and no Stripe or
pricing data changes.

## 9. Routing, menu and UI

- Add `/app/admin` in the existing SPA router behind the Firebase customer guard. The page has an
  admin tab shell with the Users tab only; it does not render a fake Promotions tab or a
  placeholder API. Stage 2 can add the second tab without changing the entry route.
- Add an **Admin** item to the Account menu in `AppShell`, shown only when the loaded user's role
  is `admin`. It is not a primary-nav item and does not depend on the calls feature. Non-admin
  users do not see it; a direct visit renders the same not-found/forbidden state and the API
  remains authoritative.
- Users tab: email, registration date, calls made, money spent, role and suspended state, with
  pagination/empty/loading/error states. Actions expose Suspend/Unsuspend and Promote/Demote
  according to current state, require confirmation for suspension/role changes, disable the
  actor's own role/suspension controls, and refetch after a successful mutation. Server errors
  such as last-admin conflict are shown as the authoritative message.
- Use the existing design-system classes and page header; no new CSS framework or component
  library. Add typed API methods and response types. The balance display stays API-driven: an
  admin sees 1000 because the server said so, not because the SPA special-cases an admin.
- Add all new strings to the existing reviewed English catalog only (the repo has no other
  reviewed client locale): menu label, page/tab titles, columns, action/confirmation labels,
  role/status labels, empty/error/retry and the suspended sign-in message. Dates use the
  existing formatter; money formatting is locale-aware but server-amount-driven.

## 10. Seed mechanism for `ps.sborets@gmail.com`

Use the existing operator-CLI pattern, not a web UI or startup hook. The owner must first have a
normal signed-in account row (the CLI never creates identities). Add a small operator command
(proposed `insteadly-admin`, parallel to `insteadly-support`/`insteadly-credits`) that opens
configured local/Postgres storage, requires the production readiness check where applicable, and
grants the admin role by email or user id with an explicit actor and reason. The first grant may
use a bootstrap flag only when no eligible admin exists; subsequent grants require an active
admin actor. It writes the same audit event and never prints credentials.

Seed recipe: after deploying migration 0019 and after `ps.sborets@gmail.com` signs in once, run
the operator command with that email and bootstrap. The command records the initial grant and
the role becomes effective on the account's next request. No email address is hard-coded in the
application, migration or config; the owner-supplied instruction is an operator action. If the
last admin is ever lost, the no-eligible-admin bootstrap path is the documented recovery; an
existing admin can also promote through the Users tab.

## 11. Tests and verification

Go unit/HTTP tests: role defaults and round-trip through both stores; identity sync preserves
role/suspension; `/me` carries role; admin middleware denies unauthenticated, ordinary and
suspended users, and allows only active admins; every admin route returns 403/401 without a
mutation; promote/demote/suspend/unsuspend success, idempotent no-op, self and last-admin guards,
and audit rows; suspension blocks Firebase exchange and an existing session on representative
account/credits/call/support routes, while unsuspend restores an unexpired session and deletion
still wins over suspension; admin display balance is 1000 while real balance, spend eligibility,
ledger and refund paths are unchanged; the CLI bootstrap/existing-admin/audit behavior.
Administrative lists exclude deletion-requested users, include suspended ones, and have stable
pagination.

Postgres integration tests (reuse the existing throwaway-database harness): migration 0019
application, compiled set 1–19 and unchanged 47-table expectation, role/suspension persistence,
aggregate parity for started calls/live net spend (including test-purchase exclusion and
per-currency grouping), atomic audit and the two-writer last-admin race. Run these when the
Postgres test environment is available; they are not replaced by local-store coverage.
Local-store tests cover the same service/list definitions for development.

Vitest/RTL: Account menu shows Admin only for an admin and keeps the existing keyboard/menu
behavior; `/app/admin` is reachable for an admin and fails closed for others; Users tab
renders all columns/states, pagination, confirmations, disabled self controls, refresh after
mutation and API errors; no admin API call is made for a non-admin; credits/dashboard tests show
the admin balance value from the server without a client-side hard-coded 1000; all new i18n keys
exist. Add browser verification of the menu -> Users tab -> action flow with a fake admin
fixture if the existing account e2e harness supports it, using no real provider credentials.

Run the narrowest tests first, then the existing Go and web test suites. Do not claim production
seed, migration application or live admin access as done from unit tests; those remain explicit
operator actions.

## 12. Risks and boundaries

- **Phantom credits:** putting the 1000 projection in the credits core/service would make the
  display spendable. Keep it in the HTTP read model and cover spend eligibility separately.
- **Privilege creep:** admin is not support staff, and support is not admin. Do not reuse the
  support allowlist to implement this role or add support permissions to the admin role.
- **Lockout:** self/last-admin checks must be transactional and tested under concurrency; the CLI
  bootstrap is recovery, not a second web admin path.
- **Stale client state:** a demoted admin can still have the menu open until the next request;
  the server check is the control. The SPA should show the resulting forbidden state rather than
  a broken page.
- **Stats definitions:** calls-made counts started attempts in the current call path; money-spent
  is recorded live net paid spend, not test purchases or a finance ledger. If the owner wants
  legacy order calls, test spend or chargeback adjustments included, that is an explicit
  follow-up, not something to silently guess here.
- **Suspension side effects:** suspension is access-only and does not cancel scheduled calls or
  move money. That is intentional scope; call cancellation/refund remains the existing operator
  tooling.
- **Migration operations:** adding columns changes the expected migration set even though the
  table count is unchanged. Update both expectations and the production verification/operator
  checks; do not add a migration-only failure to startup.
- **No new dependencies:** amount/date formatting uses existing browser APIs and the existing
  design system. No pricing, Stripe, provider, email, secrets or deployment changes are part of
  this stage.

## 13. Expected file map

- Core/domain: `internal/core/domain/user.go`; new admin service under `internal/core/admin`
  and its port under `internal/core/ports`; the existing auth/identity ports get the suspension
  error and profile-preservation contract.
- Storage: new `0019_account_roles.sql` and admin methods under the Postgres and local adapters;
  update the compiled migration/table-count expectations and verification tests.
- HTTP/wiring: `internal/httpapi/admin.go` (handlers and admin middleware), route registration in
  `server.go`, suspension mapping in `identity.go`/`auth.go`, balance projection in
  `credits.go`, suspension checks in the Firebase auth service, and `internal/app/app.go`.
- Operator path: a small `cmd/insteadly-admin` CLI plus its test; no application config hard-codes
  the seed email.
- Web: typed user role and admin response/API methods in `web/src/types.ts` and
  `web/src/api.ts`; route in `web/src/App.tsx`; menu item in `web/src/shell/AppShell.tsx`; new
  `web/src/admin` Users page/tests; strings in `web/src/i18n/index.tsx`; existing balance pages
  stay API-driven. Existing design-system CSS is reused.
