# Identity, consent and account (MVP Stage 2, Phase 1B)

**Status:** Stage 2 implementation on `feat/mvp-phase2`; [PR #29](https://github.com/artemidius/Insteadly/pull/29) open. This is
**not** a production launch and closes **no** external gate. The approved contract is
[plans/mvp-phase2.md](plans/mvp-phase2.md).

## Scope implemented

- Firebase Web sign-in for the configured email/password, Google and Apple methods, with a
  test fake and a Firebase Admin SDK verifier adapter.
- Server-side ID-token verification, one-time token-hash exchange and the existing opaque
  HttpOnly application session. Raw ID/refresh tokens are never stored or logged.
- Server-authoritative phone state from verified token claims, an account sync route and a
  tested phone-enforcement seam for later calling routes.
- Account, logout, versioned legal acceptance and deletion request. Deletion removes the
  provider identity immediately, revokes all app sessions, tombstones the email/phone and
  leaves order/call/transcript deletion to Phase 4.
- Reviewed, fail-closed legal document requirements; no legal text or identity was invented.
- Minimal history router, keyed English messages, logical RTL-ready auth/account layouts,
  consent-gated `signup_completed` and `phone_verified` analytics.
- Postgres migration `0004_firebase_identity.sql`, local/Postgres identity stores and tests.

Out of scope: payments/call packs/credits, directory/search, call cards, calls,
transcripts, appointments, notifications/email, support/admin, data export, complete
deletion of order/call data, new markets/locales, live provider credentials and production
deployment.

## Auth modes and configuration

`cookie` is a **legacy development/test** path. Production requires `firebase`; `off` and
`cookie` are refused there. In firebase mode no password hasher is constructed, `app.Auth`
is nil and `/api/v1/auth/{register,login}` answer `404 not_found`.

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_ENVIRONMENT` | `development` | `development` or `production`; production requires firebase auth, Postgres storage and an `https://` public origin. |
| `INSTEADLY_AUTH_MODE` | `off` | `off`, legacy `cookie`, or `firebase`. |
| `INSTEADLY_AUTH_METHODS` | `password` | Comma list of `password,phone,google,apple`; deduplicated; non-empty in firebase mode. Omit `apple` while its Firebase configuration is incomplete. |
| `INSTEADLY_FIREBASE_PROJECT_ID` | empty | Required Admin SDK project/audience in firebase mode. |
| `INSTEADLY_FIREBASE_API_KEY` | empty | Public browser API key; required in firebase mode; never logged and not emitted by `Summary`. |
| `INSTEADLY_FIREBASE_AUTH_DOMAIN` | empty | Required public Firebase Auth domain. |
| `INSTEADLY_FIREBASE_APP_ID` | empty | Required public Firebase app id. |
| `INSTEADLY_FIREBASE_CREDENTIALS_FILE` | empty | Optional server credentials path. Empty means ADC. Path/contents never logged or committed. |
| `FIREBASE_AUTH_EMULATOR_HOST` | unset | Standard Admin SDK selector; development/test only. Production refuses it. |

The standard `GOOGLE_APPLICATION_CREDENTIALS` is read only by the Admin SDK under its
normal ADC semantics. `.firebase` is not used by the app, is not committed and is not a
source of runtime configuration. No service-account JSON, API secret, `.env` or credential
is in the repository.

Production startup fails if required legal versions are unavailable, if Firebase config or
methods are missing, if the emulator host is set, if storage is not Postgres, if
`http.public_url` is missing/not an `https://` origin, if a configured Firebase Admin
credentials file is unreadable, or if legacy password hashes remain. Admin initialization
is mandatory and aborts startup on failure; an empty credentials path deliberately selects
ADC. The shipped privacy/terms pages remain drafts, so production firebase startup is
intentionally refused until the legal gate is closed.

## Stage 7B PR 2 — production session, cookie and Admin gates

Stage 7B PR 2 adds the production startup gates for durable sessions and secure cookies
without enabling production auth or changing session names/TTLs. Production requires
`INSTEADLY_STORAGE_PROVIDER=postgres` with a DSN and an `https://`
`INSTEADLY_HTTP_PUBLIC_URL`; both are enforced by config validation and by the composition
root, and the existing Postgres `AuthStore` is used for users and sessions (no parallel
session-store selector). The exchange/register/logout cookies keep `HttpOnly`,
`SameSite=Lax` and become `Secure` from the HTTPS public origin; logout and revocation
still clear them.

The Firebase Admin path stays mandatory. `FIREBASE_AUTH_EMULATOR_HOST` is refused in
production; a configured `INSTEADLY_FIREBASE_CREDENTIALS_FILE` must be readable; empty
means ADC; Admin SDK initialization failure aborts startup. The startup log keeps the
redacted `firebase.credentials_configured` summary and never logs the file path,
contents, email or key. Authorized domains remain provider-console state and are not
proven by these checks.

Postgres session durability is covered by the tagged tests
`TestFirebaseSessionSurvivesStoreReopen` and
`TestPostgresSessionSurvivesHandlerRestart` (close/reopen the store and handler, the same
session authenticates, logout stays revoked), plus the local process-restart recipe in
[runbooks/session-restart-drill.md](runbooks/session-restart-drill.md). Owner readiness,
exact owner actions and the cleanup procedure are in
[runbooks/auth-production-readiness.md](runbooks/auth-production-readiness.md) and
[runbooks/demo-test-account-cleanup.md](runbooks/demo-test-account-cleanup.md). Real SMS
(Firebase billing), Apple configuration, the production Postgres DSN/backup, authorized
domains and the test-account cleanup remain blocked owner actions; production auth was not
enabled and no production migration/restart drill was claimed.

## HTTP contract

| Method/path | Auth | Result |
|---|---|---|
| `GET /api/v1/public/client-config` | none | Non-secret locales, auth methods, reviewed client Firebase config, required legal versions and analytics bootstrap; `no-store`. |
| `POST /api/v1/auth/firebase/exchange` | ID-token body | Verifies the token, requires current legal acceptance, consumes a one-time token hash, upserts by Firebase UID, creates the app session and returns `{user, created}`. |
| `POST /api/v1/auth/logout` | session | Revokes the current app session and clears the cookie (`204`). |
| `GET /api/v1/auth/me` | session | Returns the session user (never password hash, Firebase UID, source or status). |
| `POST /api/v1/account/identity-sync` | dedicated account session | Updates only the session user from verified claims; no session or user creation. |
| `GET /api/v1/account/consents` | dedicated account session | Current reviewed documents, this user's acceptances and `up_to_date`. |
| `POST /api/v1/account/legal-acceptances` | dedicated account session | Records server-owned current versions; stale/missing/unknown versions are `409 consent_required`. |
| `POST /api/v1/account/deletion-requests` | dedicated account session + fresh ID token | `{"confirm":true,"id_token":"…"}`; deletes provider identity, revokes all sessions and returns `202`. |

The exchange body is JSON only and unknown fields are rejected:
`{"id_token":"…","accepted_legal":[{"document_id":"privacy","version":"…"}]}`.
The ID token is only a POST body value, never a URL/query value. Auth/account responses are
`Cache-Control: no-store`; body limits remain 16 KiB. There is no CORS.

The account routes use **`requireAccountSession`**, never the legacy off-mode passthrough:

| Mode/state | Result |
|---|---|
| `off` | `501 not_implemented` |
| `cookie` | `404 not_found` |
| `firebase`, no/invalid session | `401 unauthorized` |
| `firebase`, `app.Identity` missing | `501 not_implemented` |
| `firebase`, valid session | handler runs as the session user |

`sessionAuth` remains mode-aware for orders, `/auth/me` and `/auth/logout`: cookie uses the
legacy service, firebase uses the identity service, and off keeps the existing order
passthrough. The existing order ownership scoping and Stage 1 cookie tests remain active.

Error codes include `identity_token_invalid`, `identity_incomplete`, `reauth_required`,
`identity_token_reused`, `consent_required`, `account_conflict`, `identity_mismatch`,
`account_deletion_pending`, `legal_unavailable`, `identity_provider_unavailable` and
`phone_verification_required`.

## Identity and phone rules

- Mapping is by **Firebase UID only**. No email auto-link. A legacy/Firebase email collision
  is `account_conflict`.
- Exchange order: verify token, validate claims, load required legal, reject deletion-pending,
  check legal acceptance (before consuming), consume SHA-256 token hash, upsert by UID,
  record newly required acceptances, create the opaque session.
- The same ID token cannot issue a second session. The SPA force-refreshes before requests;
  a replay is first reconciled with `/auth/me`, then retried once with a fresh token.
- Phone is verification/linking, not a primary Stage 2 sign-in method. The server reads
  `phone_number` from the verified token and the provider phone remains authoritative. A sync
  with no provider phone clears `phone_verified`, `phone_verified_at` and the stored
  `phone_number`; a real provider phone is authoritative and account deletion clears it.
  The SPA sends no phone/verification boolean to Insteadly, reauthenticates Firebase in
  memory, syncs before linking, force-refreshes and syncs after the code is accepted, and
  shows verified only after the server response. A mismatched Firebase account is signed out.
- `FirebaseService.RequireVerifiedPhone` plus `requireVerifiedPhone` is the tested
  enforcement seam for later phone-protected routes. No call-request route is added.

## Stage 6C — Firebase customer app (test-only phone marker removed in Stage 7B)

The customer SPA is Firebase-only. `/app/` is the personal dashboard behind a shared shell
(Overview, Find a practice, Call cards, Requests, Credits, Appointments, Notifications,
Help and an account menu for Account, Privacy & data and Sign out). Auth/consent screens use
the shared design-system auth layout and never render the shell. The old cookie-mode
login/register and legacy order form/list/detail UI are removed from the SPA; the server
cookie mode, order API and their tests remain for compatibility/tooling. `/dashboard` and
`/orders` redirect to `/app/`; `/app/support` stays a direct staff-only route with no
customer navigation link.

- Legal gating is unchanged: the exchange requires current reviewed versions and the 6B
  fail-closed legal source still blocks sign-in when unavailable. Accepted versions remain
  server-owned and are shown in `/app/privacy`.
- Password sign-up sends Firebase's verification email; unverified accounts are routed to
  `/app/verify-email` and see a persistent shell banner. They may continue to the app; no
  new server-side email-verified gate was added. Forgot-password uses
  `sendPasswordResetEmail` with a same-origin sign-in continue URL and a generic success
  message.
- A 401 `unauthorized` from an authenticated API clears the stale AuthProvider user and lets
  the route guard redirect to sign-in; `reauth_required` and `identity_token_invalid` are
  not treated as ordinary session expiry.
- **Stage 7B PR 1 removed the isolated test-phone fallback.** The
  `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` setting, `auth.test_phone_fallback` client field,
  `POST /api/v1/account/test-phone-verification`, `phone_test_verified` user field,
  "Test mode — no SMS is sent" panel and `test_phone_verified_at` marker no longer exist;
  a stale `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` value fails configuration loading as an
  unknown setting. The removed endpoint answers `404 not_found` in every mode.
  `RequireVerifiedPhone`, the call scheduler and the client phone gate accept only the
  provider-owned verified phone. Migration `0013_drop_test_phone_verification.sql` clears
  test-only phone numbers that never had provider verification and drops the 0012 marker
  column; `0012_test_phone_verification.sql` stays in migration history.
- The live host was not changed by the Stage 6C implementation pass. Live auth, Apple's
  incomplete provider configuration and Firebase billing for phone verification remain
  owner/deployment actions; this pass records the blockers rather than claiming live
  verification.

## Deletion boundary

`POST /account/deletion-requests` requires an explicit confirmation and a fresh token for
the same UID (`auth_time` no older than 10 minutes; otherwise `reauth_required`). The
durable request is created first, the Firebase user is deleted, then local identity fields
are scrubbed, the email is replaced by a unique non-deliverable tombstone, and all sessions
are revoked. Provider failure keeps the session so the request can be retried. Orders/calls/
transcripts remain linked by internal user ID for Phase 4. Complete deletion, retention,
export and support processes remain Phase 4; deletion cannot be cancelled.

## Legal source and persistence

`internal/publicsite` reads `internal/publicsite/content/consent-required.json`
(`{"schema":1,"locales":{"en":["privacy","terms"]}}`) and the reviewed legal page JSON.
A required document is returned only when the locale/page is reviewed and versioned; any
missing/unreviewed/unversioned required document makes the whole set unavailable. The
shipped drafts therefore produce `ErrLegalUnavailable`, not a partial list. The test-only
`internal/adapters/legal/fake` uses visibly named fixture versions and cannot be selected
by config.

Acceptance records store the server's document/version/effective date, locale and clock at
`(user_id, document_id, document_version)`. Old versions remain; an acceptance can never be
recorded for an unreviewed/unversioned document. The Stage 1 analytics preference
(`insteadly.consent.v1`) is separate from legal acceptance.

Migration `0004_firebase_identity.sql` is additive: nullable legacy password, Firebase
identity columns/checks, legal acceptances, one-time token hashes and deletion requests.
Version 3 is reserved outside this branch; the applied set at Stage 2 was `{1,2,4}`, and
through Stage 7B it is `{1,2,4,5,6,7,8,9,10,11,12,13}`. The runner applies versions
independently, and a tagged test applies a later synthetic version 3 after 4 without
re-applying 4. Local storage persists identity/acceptance/deletion state in
`auth/users.json`; sessions and token-use rows remain in memory for development.

## SPA, i18n and analytics

Stage 6C routes: `/app/` (personal dashboard), `/app/sign-in`, `/app/sign-up`,
`/app/forgot-password`, `/app/verify-email`, `/app/consent`, `/app/account`, `/app/privacy`,
the customer sections under the shell, `/app/support` as a direct staff-only route, a slim
unknown `/app/*` not-found, and `/dashboard`/`/orders` redirects to `/app/`. Return paths are
allowlisted to same-origin app/legacy paths. The router uses history push/pop and moves
focus to the route heading. `off` and legacy `cookie` modes are explicit fail-closed
screens; only Firebase sessions render the customer app.

The client initializes the modular Firebase Web SDK lazily from client-config with
**in-memory persistence**; the HttpOnly app cookie is the durable session. ID/refresh tokens
are never written to localStorage/sessionStorage or URLs. Sign-up checkboxes use server
titles/versions/effective dates and reviewed paths, are unchecked by default and gate every
create/provider button. Consent-required exchanges keep the pending token in memory and
retry after acceptance. Deletion confirmation, reauthentication, post-delete state and
logout are covered by unit and browser tests.

English is the only compiled reviewed catalog. The i18n seam filters server locales by both
reviewed and compiled catalogs, applies `lang`/`dir`, formats dates with `Intl`, and is tested
with a synthetic RTL fixture. New auth/account CSS uses logical properties; no RTL locale is
published.

The Stage 1 analytics facade allowlist is bumped to `2026-12-18.2` with
`signup_completed` (`locale`, `method` restricted to `password|google|apple|phone`) and
`phone_verified` (`locale`). The SPA loads the facade only when client-config offers GA4,
reuses `insteadly.consent.v1`, tracks nothing while unset/rejected/off, and sends no user
ID, email, phone, UID or free text. Tests cover the off/unset/rejected cases and the
allowlist/value constraints; the browser suite checks no GA request before consent and only
the allowlisted signup event after acceptance.

## Verification

Expected commands (from `/Users/q/Insteadly-mvp`, with the working GNU make; `/usr/bin/make`
is broken by the local Xcode 16.2/macOS 26 issue, so the CommandLineTools path is prepended):

```bash
PATH=/Library/Developer/CommandLineTools/usr/bin:$PATH make verify
go test -race -count=1 \
  ./internal/core/auth/... ./internal/core/config/... ./internal/publicsite/... \
  ./internal/adapters/identity/... ./internal/adapters/legal/... \
  ./internal/adapters/storage/local/... ./internal/httpapi/... ./internal/app/...
PATH=/Library/Developer/CommandLineTools/usr/bin:$PATH make test-postgres
cd web
npm ci
npm test
npm run typecheck
npm run build
cd ..
PATH=/Library/Developer/CommandLineTools/usr/bin:$PATH make web-e2e
```

The normal suite uses only fakes/test fixtures and loopback browser mocks. The browser auth
fixture is a `_test.go` process with the fake identity provider, fixture legal source and a
test-only seeded-session endpoint; the production routes never expose it. No live Firebase,
Google, Apple, phone, reCAPTCHA, GA4, Stripe or telephony call is made by this stage's
verification.

The optional real-Admin-SDK Auth-emulator smoke is **not run**: `firebase-tools` is absent
(Java 21 is present). It remains optional and requires a pinned `firebase-tools`/emulator
and a separate tagged test; the fake verifier is the normal test seam. The Admin adapter's
claim mapping is unit-tested without keys/signature tests.

## Rollback and open gates

Before production users: revert the Stage 2 commits/redeploy; the migration is additive and
development can return to `cookie` mode. After Firebase users exist, a rollback to a
password-only binary is not a supported auth rollback; forward-fix/redeploy. Do not switch
production to `cookie` or `off`. No automatic down migration or auto-link runs.
`CountLegacyPasswordUsers` must be zero before enabling production firebase mode; any
legacy rows need an explicit operator-reviewed link/removal. Deletion is irreversible and
the request row is the Phase 4 reconciliation anchor.

All external gates remain open: Firebase project/providers/authorized domains, Google OAuth,
Apple Developer/Service ID/key/domains, phone provider/reCAPTCHA/quota, Admin credentials
and production secret manager, legal identity/counsel/versions/effective dates, production
host/TLS/deployment region, GA4/privacy review, rate limiting/abuse controls, the optional
emulator tooling, and all later-phase functions. This stage closes none of them.

## Stage 3A phone and auth application

Stage 3A adds no identity provider or phone-verification mechanism. The tested
`requireVerifiedPhone` seam is now applied to the call-card, assistant and call-request
routes in addition to the existing account surface; directory search requires an account
session but not a verified phone. Every new route is Firebase-account-only and fails
closed in `off`/`cookie` modes (`501`/`404`) and without a session (`401`); a missing
identity service is `501`. The phone flag remains server-owned. Browser verification uses
the existing test-only seeded-session fixture; the real phone/Firebase providers and
production auth remain open because legal/provider gates are unchanged.


## Staff support access (MVP Stage 5A)

Support reads reuse the existing Firebase account/session and pass through the same
fail-closed account middleware; there is no separate staff password, API key or admin
portal. A DB allowlist (`support_operators`, managed only by `cmd/insteadly-support`)
grants the `support_agent` or `privacy_admin` role. Content access additionally requires
an active, scoped, expiring grant for a different staff actor, created by an active
privacy admin with actor/reason/ticket and an expiry at or below
`INSTEADLY_SUPPORT_MAX_GRANT_TTL` (default 1h). No self-grant; no free-text user search;
the staff read routes are GET plus the fixed-code status action; operator/audit tables are
not linked to subject rows so audit survives account deletion. Allowed and denied
authenticated reads are audited content-free, and an audit failure fails the read. Stage
7E PR2 adds owner-scoped support intake/receipts; staff queue metadata is content-free and
the message needs a `support_request`/`message` grant (see
[runbooks/support-access.md](runbooks/support-access.md)). Production staff accounts,
allowlist provisioning, privacy-admin operators, mailbox owner and credentials remain
owner/security gates; support defaults off and is fail-closed in production without the
Stage 7E approval/7A legal gates in this increment. See
[notifications](notifications.md).

## Account deletion data job, export and restrictions (MVP Stage 5B)

Stage 2 stays the entry point and contract: explicit `confirm:true`, fresh (<=10 minute)
Firebase ID token for the same UID, provider identity deletion first, tombstone email,
session revocation and irreversibility. The 5B data worker only runs after
`identity_deleted_at` exists and never calls the identity provider. It cancels/waits for
active calls through the existing owner-cancel semantics, then deletes transcript, call
health and notification data per the owner/counsel policy, honors legal holds and leaves
the request pending/blocked until resolved. Financial records (`purchases`, `credit_lots`,
`credit_reservations`, `credit_ledger_entries`, processed Stripe-event fences) are
retained; deleting a call request detaches only `request_id` (`ON DELETE SET NULL`).
The tombstoned user row, support audit, email suppressions (keyed hashes only) and deletion
proof are retained. Legal acceptances follow the policy's explicit `on_account_deletion`
choice; no default is invented.

`POST /api/v1/account/exports` is owner-only and requires a fresh token for the same UID
plus explicit confirmation. It returns a versioned JSON attachment synchronously with
`Cache-Control: no-store` and `X-Content-Type-Options: nosniff`; no server-side content
copy is stored, only a content-free audit row (format/size/counts/state). Export scope
includes owner-visible account, legal, notification, call-card/request/transcript,
purchase/credit and (only when the reviewed policy allows) support-audit summaries with
staff identifiers reduced to role. Third-party speech in transcripts is likewise an
explicit reviewed flag. Secrets, provider payloads, internal actor/reason fields and other
users' data are excluded. A missing/invalid token or confirm is 400/401/403; an oversized
export is a bounded 413; a store failure is 503. Pending/deleted accounts cannot export.
The export UI reuses the existing reauth panel and a confirmation step and stores no copy.

Audited per-user restrictions (`calls`/`checkout`) are operator-only (privacy admin),
reversible/expiring and never HTTP-writable. See [docs/runbooks/support-access.md](docs/runbooks/support-access.md)
and [docs/runbooks/retention-deletion.md](docs/runbooks/retention-deletion.md). Live gates
(legal periods/export scope, production staff/credentials, production backup/monitoring)
remain open.
