# MVP Phase 1B — Stage 2 identity, consent and account

**Status:** revised, ready for approval · 2026-12-18
**Branch:** `feat/mvp-phase2`, based on merged Stage 1 `46c23a4`; planning started in `a22341e`.
**Revision note:** uses Postgres migration version 4 because version 3 is reserved by
preserved work outside this branch; new account routes use a dedicated fail-closed
session middleware rather than the legacy `auth.mode=off` passthrough.
**Scope:** Phase 1B only: Firebase Auth (email/password, Google, Apple), server-side
ID-token verification and application-session exchange, server-enforced phone
verification, account/profile/logout/deletion request, versioned legal acceptance
records, and the minimal SPA routing/i18n/RTL and consent-gated signup/phone analytics
needed for those screens.
**Inputs:** [MVP brief](../mvp/agent-team-brief.md) ·
[product definition](../mvp/README.md) ·
[implementation plan](../mvp/implementation-plan.md) ·
[SEO & LLM plan](../mvp/seo-and-llm-visibility.md) ·
[Stage 1 plan](mvp-phase1.md) · [public-site](../public-site.md) ·
[recorded stages](README.md).

This plan does not close any external gate. Firebase project/provider setup, Apple,
authorized domains, reCAPTCHA/phone quotas, Admin credentials, legal sign-off and
production deployment all remain external and are recorded in §10.2.

---

## 0. Stage boundary

| In Stage 2 | Not in Stage 2 |
|---|---|
| Firebase client sign-in for email/password, Google and Apple when configured; phone verification/linking via Firebase; server-side Admin SDK token verification; opaque app-session exchange; UID→internal-user mapping | Payments, call packs, credits, checkout or Stripe work |
| Server-authoritative phone state; phone-protected route seam for later call requests | Directory/search, call cards, calls, transcripts, appointments |
| Account area showing verified identity, phone state and legal acceptance; logout; account deletion request with immediate Firebase-user deletion and session revocation | Notifications, transactional email, support/admin UI or audit console |
| Versioned, fail-closed legal acceptance records with a test-only fixture | Data export; complete deletion of orders/transcripts/other data (Phase 4) |
| Minimal SPA history router, keyed English messages, `dir`/logical CSS and RTL test seam; `/app/*` routes | New locales/translations; redesign of the existing order UI |
| Allowlisted, consent-gated `signup_completed` and `phone_verified` analytics events using the Stage 1 facade/preference | New product analytics, server-side event sink, GA4 property setup, Firebase Analytics |
| Admin SDK verifier port/adapter and an in-memory fake for normal tests; optional gated emulator smoke | Live Firebase/Google/Apple credentials or real phone numbers |

Stage 2 must remain independently mergeable and reviewable. It does not change the Go
hexagon, the call engine, the Stage 1 public SSR pages/URLs, or the legacy order flow.

**Explicitly not in this stage:** payments/call packs/credits, directory/search, call
cards, calls/transcripts/appointments, notifications/email, support or admin console,
data export, complete deletion of order/call data, new markets or locales, and any
production deployment or live-provider credential.

---

## 1. Verified current state and gate assessment

### 1.1 Facts in this worktree

- **Auth:** `auth.mode` is `off` (default) or `cookie`. Cookie mode is custom
  email/password with bcrypt hashes and opaque cookie sessions (`internal/core/auth`,
  `ports.AuthStore`, `storage/{local,postgres}`). `httpapi` registers
  `/api/v1/auth/{register,login,logout,me}`; `sessionAuth` and `ownsOrder` currently
  gate owner scoping on `auth.mode == "cookie"`. `domain.User` is
  `{ID, Email, PasswordHash, CreatedAt}` and `domain.Session` stores only the token
  hash.
- **Persistence:** Postgres migration `0002_users.sql` has `users(email UNIQUE,
  password_hash NOT NULL)` and `sessions`; migrations run automatically and are
  guarded by `schema_migrations`. The local adapter stores users in
  `auth/users.json` and sessions in memory.
- **Stage 1 boundary:** the SPA is served at `/app/` and legacy `/dashboard`/`/orders`
  with `X-Robots-Tag: noindex, nofollow`; public URLs are unchanged. The public site
  has a locale registry (`en` reviewed only), content validation that requires
  `version` and `effective_date` for a reviewed legal page, legal pages currently
  `reviewed:false` with no version/effective date, a consent-gated analytics facade
  (`insteadly.consent.v1`) and an explicit indexability gate.
- **SPA:** React + Vite with no router, no i18n library and no Firebase SDK. `App.tsx`
  switches between legacy login/register and the order dashboard by component state.
  `AuthProvider` bootstraps `/auth/me`; order screens have their own tests.
- **External state:** no Firebase client config is committed in this branch; the
  primary checkout has only a public browser snippet in `.firebase`, which is not
  copied. No Firebase project, provider, Apple Service ID, authorized-domain,
  reCAPTCHA/phone quota or Admin credential evidence exists here. On this machine
  Java 21.0.11 and Node/npm are present; `firebase-tools` is **not installed**.
- **Tests:** Go dependency guard `make check-deps`, race suite in `make verify`,
  Postgres tag tests behind Docker, Vitest, and Playwright/axe against the embedded
  binary. Existing auth tests cover legacy cookie behavior and must keep passing.

### 1.2 Gate register (nothing here is closed by this plan)

| Gate / input | Status now | What is missing / owner | Stage 2 treatment |
|---|---|---|---|
| **Firebase project and browser config** | **OPEN** | A clean project, allowed Auth providers, authorized domains and the public client values; the primary-checkout `.firebase` is a browser snippet only | Injected through non-secret env vars and served at runtime (§5.2); no snippet is committed |
| **Admin credentials / secret store** | **OPEN** | Service account (or ADC) with Auth permissions, mounted/kept outside the repo; production secret-manager choice | Env/ADC contract; normal tests use a fake verifier; no credentials in tests |
| **Email/password provider** | **OPEN** | Enabled in the Firebase project with the intended password policy and authorized domains | Method only advertised when configured; passwords are handled only by Firebase, never stored by Insteadly |
| **Google provider** | **OPEN** | OAuth consent screen, authorized origins/redirect URIs, enabled provider | Method only advertised when configured; no fake success |
| **Apple provider (D9)** | **OPEN** | Apple Developer account, Service ID, Team ID/Key ID/private key, return domains, scopes | Method only advertised when configured; no fake success |
| **Phone provider / reCAPTCHA / quota** | **OPEN** | Phone provider enablement, quota/plan limits, reCAPTCHA site key + authorized domains, test phone numbers for emulator | UI/server contract and fake/emulator coverage; no real numbers |
| **Authorized domains** | **OPEN** | `localhost` for dev and the production origin; custom auth domain if used | Configuration/console gate; server can only advertise configured methods |
| **Legal identity, counsel review, document versions (G1)** | **OPEN** | Entity/address/contact, privacy/terms approval, versions and effective dates, DPIA/DPA/subprocessors | Acceptance records implemented; deployment fails closed until required reviewed versions exist |
| **Production deployment / origin** | **OPEN** | Production host, TLS, secret manager, deployment region | No deployment claims; guards are testable locally |
| **Legacy production database cutover** | **OPEN** | No production users are evidenced; any pre-existing legacy password rows need a decision | Production guard refuses legacy password hashes; dev/test compatibility documented |
| **Firebase Auth emulator smoke** | **PARTIAL / optional** | Java 21 and Node/npm exist; `firebase-tools` is absent. Admin SDK recognises `FIREBASE_AUTH_EMULATOR_HOST`; a smoke needs a pinned emulator CLI download | Optional gated target, not in `make verify`; fake verifier is the normal test path |
| **GA4 / analytics configuration** | **OPEN** | Property, reviewed cookie/privacy pages and consent setup | Events only via the Stage 1 facade; provider off unless already configured |
| **Complete data deletion / export** | **OPEN (Phase 4)** | Retention/deletion policy, order/transcript/credit data, support process | Only identity deletion + request record in Stage 2 |

No statement in this plan closes an open gate. A deployment in `production` with missing
Firebase or legal inputs must fail to start rather than fake availability.

---

## 2. Chosen architecture and decisions

| ID | Decision | Rationale |
|---|---|---|
| **S2-D1** | Verify Firebase ID tokens **server-side** with the Firebase Admin SDK for Go (`firebase.google.com/go/v4`) behind a `ports.IdentityProvider`; use `VerifyIDTokenAndCheckRevoked` for exchange/sync/deletion. | Signature, issuer, audience, expiry and revocation are handled by the provider-approved SDK; it also deletes Firebase users and supports the Auth emulator. A hand-written JWT verifier would have to reimplement key/revocation/delete logic. |
| **S2-D2** | Add `auth.mode=firebase`; keep `cookie` only as a clearly non-production legacy mode. Add `environment=development|production`; production requires `firebase` and refuses `off`/`cookie`. In firebase mode the Go app wires **no** password hasher and legacy register/login return `404`; no self-hosted password path is active. | Retires the password path without rewriting the hexagon or breaking the existing dev/test suite. The production guard is testable. |
| **S2-D3** | Map by **Firebase UID** only. Keep the internal random user ID and existing owner-scoping. Do not auto-link by email; an email already owned by another internal user is a conflict. | Email claims can be unverified/changed; silent linking would be account takeover. Existing prototype users are dev/test data. |
| **S2-D4** | Exchange a verified ID token for the **existing opaque HttpOnly app session**. Never store the raw ID token; store only a SHA-256 hash for one-time exchange/integrity. The app session, not Firebase, is the durable credential. | Preserves Stage 1 session/ownership behavior, logout revocation and the cookie contract; reduces token exposure. |
| **S2-D5** | Phone verification is a Firebase client phone-link flow; the **server**, not the client, reads the verified `phone_number` claim and records verified state. A dedicated session-owned sync endpoint does the update and checks the token belongs to the signed-in user. | A client boolean or unauthenticated phone field must never be able to grant verified state. |
| **S2-D6** | Required legal versions are a server-owned, reviewed data source. Consent/acceptance is stored per user/document/version. Production startup fails if required reviewed versions are unavailable; dev starts in an explicit unavailable state unless a test-only fixture is injected. | Matches the Stage 1 review gates without inventing legal text/identity or letting an unreviewed draft become an acceptance target. |
| **S2-D7** | Deletion **immediately deletes the Firebase user**, revokes all app sessions and stores a deletion request; email/phone fields are scrubbed. Complete deletion of orders/transcripts/etc. remains Phase 4. | "Delete my account" removes the sign-in identity now; the request record gives Phase 4 a durable link for the rest. |
| **S2-D8** | The SPA gets public Firebase Auth config at runtime from `GET /api/v1/public/client-config`, populated from non-secret server config. Only auth-relevant fields are exposed; `.firebase` is never committed or served. | No build-time secrets/client rebuild needed; one source for auth, legal, locale and analytics bootstrap. |
| **S2-D9** | Add a tiny first-party history router and keyed message lookup; add **no** router/i18n runtime dependency. Only the Firebase Web SDK is a new SPA dependency. | The app has no nested/parameterised routes or pluralisation framework; the smallest correct implementation is a few first-party lines. |
| **S2-D10** | Reuse the Stage 1 analytics facade, allowlist and local consent preference. Add only `signup_completed` and `phone_verified`, with no user ID, email, phone or free text. | Keeps consent behavior and the privacy boundary in one place; no second tracker or consent store. |
| **S2-D11** | In production, refuse to start in firebase mode if required reviewed legal versions are unavailable or if legacy password hashes remain. Legacy `cookie` mode stays for development/test only. | Makes the two most dangerous states fail closed instead of relying on operator memory. |

**Rejected alternatives:** custom JWT parsing (risk and maintenance); trusting the
client's `emailVerified`/`phoneNumber`; issuing a Firebase session cookie and keeping
Firebase as the app session (would change the cookie/ownership model and conflict with
Stage 1 logout semantics); auto-linking legacy accounts by email; storing only a
deletion request (the account would remain usable); retaining a production password
login "temporarily"; React Router/i18next or a new state framework; sending signup/phone
events to Firebase Analytics (bypasses the Stage 1 consent facade); committing
`.firebase` or a service-account JSON.

---

## 3. Identity domain, ports and service contract

### 3.1 Domain additions

Extend `domain.User` without removing the legacy fields/tests. `PasswordHash` and
`FirebaseUID` are never serialised; `AuthSource`/`Status` are internal.

```go
type AuthSource string
const (
    AuthSourceLegacyPassword AuthSource = "legacy_password"
    AuthSourceFirebase       AuthSource = "firebase"
)

type UserStatus string
const (
    UserActive            UserStatus = "active"
    UserDeletionRequested UserStatus = "deletion_requested"
)

type User struct {
    ID              UserID
    Email           string      // server-derived; normalized lowercase
    EmailVerified   bool        // from the verified token only
    PhoneNumber     string      // E.164; from the verified token only
    PhoneVerified   bool        // authoritative server state
    PhoneVerifiedAt *time.Time  // internal audit
    FirebaseUID     string      // internal mapping; json:"-"
    PasswordHash    string      // legacy mode only; json:"-"
    AuthSource      AuthSource  // internal
    Status          UserStatus  // internal
    CreatedAt       time.Time
    UpdatedAt       time.Time
}
```

Existing JSON fields `id`, `email`, `created_at` remain; new public fields are
`email_verified`, `phone_number` (omitempty), `phone_verified`. No `firebase_uid`,
password hash, status or source is exposed.

```go
type FirebaseUserInput struct {
    FirebaseUID     string
    Email           string
    EmailVerified   bool
    PhoneNumber     string
    PhoneVerified   bool
    PhoneVerifiedAt *time.Time
}

type VerifiedIdentity struct {
    UID            string    // Firebase UID, required
    Email          string    // required for this stage's account creation
    EmailVerified  bool
    PhoneNumber    string    // only when Firebase has a verified phone
    SignInProvider string    // password | google.com | apple.com | phone
    AuthTime       time.Time
    IssuedAt       time.Time
    ExpiresAt      time.Time
}

type LegalDocumentVersion struct {
    ID            string // privacy, terms, ...
    Version       string
    EffectiveDate string // YYYY-MM-DD, reviewed content
    Title         string // server-provided label from reviewed content
    Path          string // public page path, e.g. /en/legal/privacy
}

type LegalAcceptance struct {
    DocumentID    string
    Version       string
    EffectiveDate string
    Locale        string
    AcceptedAt    time.Time
}

type AccountDeletionRequest struct {
    UserID            UserID
    RequestedAt       time.Time
    IdentityDeletedAt *time.Time
}
```

### 3.2 Ports (new; existing `AuthStore`/`PasswordHasher` stay)

```go
// core/ports/identity.go
type IdentityProvider interface {
    // Verifies signature, issuer, audience, expiry, and provider revocation/disabled
    // state. It must not return a raw token on error.
    VerifyIDToken(ctx context.Context, rawIDToken string) (domain.VerifiedIdentity, error)
    // DeleteUser is idempotent; a missing user is success for this workflow.
    DeleteUser(ctx context.Context, uid string) error
}

type IdentityStore interface {
    GetUserByFirebaseUID(ctx context.Context, uid string) (domain.User, error)
    // Upsert creates a user (created=true) or synchronises an existing one by UID.
    // Email conflicts return a distinct conflict error; no email-based merge.
    UpsertFirebaseUser(ctx context.Context, in domain.FirebaseUserInput) (domain.User, bool, error)
    // UpdateFirebaseIdentity updates an existing user only; it never creates one.
    UpdateFirebaseIdentity(ctx context.Context, userID domain.UserID, in domain.FirebaseUserInput) (domain.User, error)
    // RecordLegalAcceptance is append-only/idempotent for the same user/doc/version.
    RecordLegalAcceptance(ctx context.Context, userID domain.UserID, doc domain.LegalDocumentVersion, locale string, at time.Time) error
    ListLegalAcceptances(ctx context.Context, userID domain.UserID) ([]domain.LegalAcceptance, error)
    // ConsumeIdentityToken inserts the SHA-256 hash; ErrConflict means replayed.
    ConsumeIdentityToken(ctx context.Context, tokenHash string, expiresAt, now time.Time) error
    // CompleteIdentityDeletion atomically marks the request, scrubs identity fields,
    // sets the user status and revokes all sessions.
    CompleteIdentityDeletion(ctx context.Context, userID domain.UserID, at time.Time) error
    CreateOrGetDeletionRequest(ctx context.Context, userID domain.UserID, at time.Time) (domain.AccountDeletionRequest, error)
    CountLegacyPasswordUsers(ctx context.Context) (int, error)
}

type LegalDocumentSource interface {
    // Returns only reviewed, versioned required documents. Missing/unreviewed/
    // unversioned required documents must return ErrLegalUnavailable, not a partial list.
    RequiredLegalDocuments(ctx context.Context, locale string) ([]domain.LegalDocumentVersion, error)
}
```

`domain.FirebaseUserInput` carries `FirebaseUID`, `Email`, `EmailVerified`,
`PhoneNumber`, `PhoneVerified`, `PhoneVerifiedAt`. `IdentityStore` implementations are
the same local/Postgres stores; the existing `AuthStore` contract is not widened, so
existing fakes/tests keep compiling. `ports` also defines sentinel errors for
`ErrIdentityTokenInvalid`, `ErrIdentityTokenReused`, `ErrIdentityProviderUnavailable`,
`ErrLegalUnavailable`, `ErrConsentRequired`, `ErrAccountConflict`,
`ErrIdentityMismatch`, `ErrReauthRequired` and `ErrAccountDeletionPending`.

A new pure-core `internal/core/auth/firebase.go` service (same package as the existing
legacy service, reusing its token generation/hash helpers) owns:

```go
type FirebaseService struct { /* sessions, identity, provider, legal, ttl, now */ }

func (s *FirebaseService) Exchange(ctx context.Context, idToken string,
    accepted []domain.LegalDocumentVersion) (user domain.User, rawSession string,
    created bool, err error)
func (s *FirebaseService) Authenticate(ctx context.Context, rawSession string) (domain.User, error)
func (s *FirebaseService) Logout(ctx context.Context, rawSession string) error
func (s *FirebaseService) SyncIdentity(ctx context.Context, userID domain.UserID,
    idToken string) (domain.User, error)
func (s *FirebaseService) Consents(ctx context.Context, userID domain.UserID,
    locale string) (required []domain.LegalDocumentVersion,
    accepted []domain.LegalAcceptance, err error)
func (s *FirebaseService) AcceptLegal(ctx context.Context, userID domain.UserID,
    accepted []domain.LegalDocumentVersion, locale string) error
func (s *FirebaseService) RequestDeletion(ctx context.Context, userID domain.UserID,
    idToken string) error
```

The existing `auth.Service` remains wired only for legacy `cookie` mode. In firebase
mode `app.Auth` is `nil`; a new `app.Identity` field holds the Firebase service. HTTP
session middleware selects the service by mode.

### 3.3 Verifier adapter and fake

New adapter `internal/adapters/identity/firebase`:

- Builds an Admin SDK app with `INSTEADLY_FIREBASE_PROJECT_ID`, ADC by default or
  `INSTEADLY_FIREBASE_CREDENTIALS_FILE` when set. `FIREBASE_AUTH_EMULATOR_HOST` is read
  by the Admin SDK for the emulator; production rejects it at config validation.
- Calls `VerifyIDTokenAndCheckRevoked`, then extracts `UID`, `email`,
  `email_verified`, `phone_number`, `firebase.sign_in_provider`, `auth_time`, `iat`,
  `exp`. It validates required presence/types and E.164 phone format, and maps
  invalid/expired/revoked/disabled to `ErrIdentityTokenInvalid`; transport/provider
  failures map to `ErrIdentityProviderUnavailable`. Errors never include the token.
- `DeleteUser` calls Admin `DeleteUser`; Firebase `USER_NOT_FOUND` is treated as
  success for the deletion workflow.
- No live key/signature tests in the normal suite. The claim-to-`VerifiedIdentity`
  mapping gets unit tests; signature/revocation/deletion get the optional emulator
  smoke in §9.5. A thin adapter plus the fake is the normal test seam.

New fake `internal/adapters/identity/fake` (imported by tests/fixture servers only; no
config path can select it): a token→claims map with helpers to return invalid/revoked/
disabled/provider-unavailable and to observe `DeleteUser` calls. Tests use opaque
strings as fake tokens. The production `app.New` always builds the Admin adapter in
firebase mode.

### 3.4 Exchange algorithm (server-side, exact order)

1. Require a fresh ID token; verify through `IdentityProvider` (including revocation/
   disabled check). Reject missing/invalid with `401 identity_token_invalid`.
2. Validate claims: non-empty UID, non-empty email, valid phone E.164 if present.
   Reject incomplete identities with `400 identity_incomplete`. The client never
   supplies email, phone, UID or a verified flag.
3. Load the required reviewed legal versions for the default reviewed locale from
   `LegalDocumentSource`. If unavailable, return `503 legal_unavailable` (production
   would not have started; dev shows unavailable).
4. Look up the internal user by UID. If found and `status=deletion_requested`, return
   `403 account_deletion_pending`. A UID found with `auth_source=firebase` may be
   synchronised; if not found, the user will be created only after acceptance checks.
5. Determine the required documents. A required version is satisfied only if an
   acceptance record for the same `(user, document, version)` already exists, or the
   request's `accepted_legal` contains that exact `document_id`+`version`. Missing/
   mismatched required acceptance returns `409 consent_required` **before** consuming
   the token or creating the user, so the client can accept and retry.
6. Consume the one-time token hash (`SHA-256(rawIDToken)`, stored with the token's
   `exp`). If it already exists, return `409 identity_token_reused`. Do not consume on
   a `consent_required` response.
7. Upsert the internal user by UID, synchronising email/`email_verified`/phone state
   from the verified claims. Email already owned by another internal user returns
   `409 account_conflict`; never merge. Set `auth_source=firebase`,
   `password_hash=nil`, active status.
8. Record any newly required acceptances using the **server's** document/version/
   effective-date values (the client's matching strings are only proof of intent).
9. Create the existing opaque app session (32-byte token, SHA-256 hash at rest, TTL
   from `auth.session_ttl`) and return the raw session only in the Set-Cookie header.
10. Respond `200 {"user": {...}, "created": true|false}`. Never return the ID token.

Request body (JSON only; unknown fields rejected):

```json
{"id_token": "<Firebase ID token>",
 "accepted_legal": [{"document_id": "privacy", "version": "..."}]}
```

The application session is independent of the Firebase ID token. `Authenticate`
resolves the hash via the existing session store, loads the user, rejects
`status=deletion_requested`, and applies expiry defense in depth. Logout deletes only
the current session hash.

**Replay/retry behavior:** the same ID token cannot issue a second session after a
successful exchange. The SPA uses `getIdToken(true)` before each exchange; on
`identity_token_reused` it calls `/auth/me` once (response may have been lost after the
cookie was set); if still unauthenticated it obtains a fresh token. The server does not
accept a client-supplied nonce or claim as a substitute for token verification.

### 3.5 Identity sync and phone verification contract

`POST /api/v1/account/identity-sync` is protected by the firebase-only
`requireAccountSession` middleware (§5.4) and **only** updates the currently signed-in
user; it never issues a session or creates a user:

1. Verify the supplied ID token as in §3.4.
2. Resolve the session user; require `identity.UID == user.FirebaseUID`; mismatch is
   `409 identity_mismatch` and must not change any data.
3. Consume the one-time token hash (same table).
4. Update email/`email_verified`/phone fields from the verified claims. A phone claim
   is authoritative: present means verified; absent means clear the verified state and
   number. Email conflicts return `409 account_conflict`.
5. Return the updated user envelope. No cookie/session change.

Phone flow (client + server): the SPA shows the server's `phone_verified` state. If it
is false, the user signs in to Firebase for the current tab (reauthentication after a
reload), calls sync once with a fresh token to confirm UID ownership, then uses the
Firebase Web SDK's link-phone flow. After the code is accepted, it force-refreshes the
ID token and calls sync again. It displays "verified" only after the server response
says `phone_verified:true`. It never sends a phone number to Insteadly and never sends
`phone_verified`. A mismatched Firebase account is rejected before the phone is linked
(or at sync) and the SPA signs that Firebase user out on the error.

### 3.6 Deletion algorithm and boundary

`POST /api/v1/account/deletion-requests` is protected by the firebase-only
`requireAccountSession` middleware (§5.4), explicitly confirmed with JSON
`{"confirm": true, "id_token": "..."}`, and requires a fresh verified ID token for the
same UID plus a Firebase `auth_time` no older than **10 minutes** (`401 reauth_required`
otherwise; the client reauthenticates with the Firebase SDK). No reason/free text is
collected.

1. Verify the session and token, check UID and auth time.
2. Create/get the durable deletion request row (`requested`).
3. Delete the Firebase user immediately. Treat "not found" as success. If deletion
   fails, return `503 identity_provider_unavailable`; keep the session and allow retry.
4. Atomically set the request's `identity_deleted_at`, set `status=deletion_requested`,
   scrub the internal `email` to a unique non-deliverable tombstone and clear phone/
   phone-verification fields, and revoke **all** app sessions. The original email is
   not retained in the user row; order/call rows remain linked by internal user ID for
   Phase 4. The Firebase UID mapping may remain until Phase 4.
5. Return `202 {"deletion":{"status":"requested"}}`. The SPA clears local auth state,
   signs out the Firebase user, and returns to a public page explaining that sign-in is
   disabled and remaining-data deletion completes under the Phase 4 policy.

Complete deletion of orders, transcripts, credits, notifications, analytics identifiers
and other data, plus any retention/export process, is explicitly **Phase 4**. A
deletion failure after Firebase deletion is resolved by the durable request record and
Phase 4 reconciliation, not by recreating the identity. Re-registration with the same
email creates a new internal user (the tombstone releases the unique email); old data
is not merged. Deletion cannot be cancelled in Stage 2.

### 3.7 Enforcement seam

Add `FirebaseService.RequireVerifiedPhone(user)` (or an equivalent pure-core guard)
and an HTTP wrapper `requireVerifiedPhone` that returns `403
phone_verification_required` unless the server's `PhoneVerified` state is true. No
Stage 2 call-request route exists; the seam is tested with a dummy protected handler so
Phase 2 call-card/request endpoints can use it. All authorization remains by session
user; account routes take no user ID from the client.

---

## 4. Persistence, migration and compatibility

### 4.1 Postgres migration `0004_firebase_identity.sql`

Additive, one new embedded migration; `0001`/`0002` are untouched. **Postgres version 3
is reserved by preserved work outside this branch and is absent from Stage 2.** Do not
add another version 3, renumber this migration, or include/modify the preserved
migration. Stage 2 uses version 4, so its applied set is `{1,2,4}`. Existing migration
tests change from a count of 2 to a count of 3 and must assert the exact version set
`{1,2,4}` rather than a contiguous maximum. No details of the preserved work are
copied here.

```sql
ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;
ALTER TABLE users
    ADD COLUMN firebase_uid       text,
    ADD COLUMN email_verified     boolean NOT NULL DEFAULT false,
    ADD COLUMN phone_number       text,
    ADD COLUMN phone_verified_at  timestamptz,
    ADD COLUMN auth_source        text NOT NULL DEFAULT 'legacy_password',
    ADD COLUMN status             text NOT NULL DEFAULT 'active',
    ADD COLUMN updated_at         timestamptz NOT NULL DEFAULT now();

ALTER TABLE users ADD CONSTRAINT users_auth_source_check
    CHECK (auth_source IN ('legacy_password', 'firebase'));
ALTER TABLE users ADD CONSTRAINT users_status_check
    CHECK (status IN ('active', 'deletion_requested'));
ALTER TABLE users ADD CONSTRAINT users_firebase_password_check
    CHECK (auth_source <> 'firebase' OR password_hash IS NULL);
ALTER TABLE users ADD CONSTRAINT users_firebase_uid_required
    CHECK (auth_source <> 'firebase' OR firebase_uid IS NOT NULL);
ALTER TABLE users ADD CONSTRAINT users_phone_verified_check
    CHECK (phone_verified_at IS NULL OR phone_number IS NOT NULL);
CREATE UNIQUE INDEX users_firebase_uid_uniq ON users (firebase_uid)
    WHERE firebase_uid IS NOT NULL;

CREATE TABLE legal_acceptances (
    user_id          text NOT NULL REFERENCES users(id),
    document_id      text NOT NULL,
    document_version text NOT NULL,
    effective_date   date NOT NULL,
    locale           text NOT NULL,
    accepted_at      timestamptz NOT NULL,
    PRIMARY KEY (user_id, document_id, document_version)
);

CREATE TABLE identity_token_uses (
    token_hash  text PRIMARY KEY,       -- sha256 hex; never the raw ID token
    expires_at  timestamptz NOT NULL,
    created_at  timestamptz NOT NULL
);
CREATE INDEX identity_token_uses_expires_idx ON identity_token_uses (expires_at);

CREATE TABLE account_deletion_requests (
    user_id             text PRIMARY KEY REFERENCES users(id),
    requested_at        timestamptz NOT NULL,
    identity_deleted_at timestamptz,
    updated_at          timestamptz NOT NULL
);
```

Migration-runner check: the runner checks each embedded version independently, so a
database at `{1,2}` applies 4 and ends at `{1,2,4}`; if a later reviewed change adds
version 3, it applies 3 after 4 and leaves 4 applied. Extract the file loop into an
unexported helper taking an `fs.FS` (production still passes the embedded FS) so a
test can apply `{1,2,4}`, then add a synthetic version 3 and assert only 3 is newly
applied. Also run a Postgres test from the Stage 1 schema asserting the set is
`{1,2,4}`. The Stage 2 tests prove the runner handles the version gap; any later
version-3 SQL must be reviewed against the 0004 schema when it is merged.

Existing rows backfill as `auth_source=legacy_password`, `status=active`, no Firebase
UID. No email auto-link. `email` remains unique, so a legacy active user and a Firebase
user with the same email conflict until the legacy row is explicitly linked or removed
(§4.3). Existing `sessions` are unchanged; deleting a user still cascades sessions, and
deletion explicitly revokes them first. `scanUser` must handle nullable
`password_hash`; the API never emits it.

Indexes/filters use UTC instants; deletion timestamps and token expiry are UTC.
`identity_token_uses` rows are pruned opportunistically on exchange/sync (delete where
`expires_at < now`); no new worker is added. `legal_acceptances` is append-only in
normal operation; Phase 4 owns retention/deletion policy. No raw ID token, Firebase
refresh token, email, phone or token-bearing request body is stored in logs.

### 4.2 Local adapter

`storage/local` implements the new `IdentityStore` with the existing JSON/in-memory
style. `localUser` gains optional Firebase/identity/status/tombstone fields; old
`users.json` files load with zero values. Sessions and token-use rows remain memory
only; deletion request rows are persisted alongside users so the development flow can
be retried. `CountLegacyPasswordUsers` counts non-empty legacy hashes. Existing
local auth tests continue in cookie mode; new tests cover UID lookup/creation, email
conflict, acceptance idempotency, replay, phone sync, and deletion/session revocation.

### 4.3 Legacy retirement, existing test users and cutover

- `auth.mode=cookie` keeps the legacy register/login/users/sessions and the existing
  tests. Its docs/config label is "legacy development/test only". Production rejects it.
- In `auth.mode=firebase`, `app.New` builds **no bcrypt hasher** and the legacy
  register/login handlers return `404 not_found` without touching a password service.
  `/auth/me` and `/auth/logout` use the Firebase session service. `/api/v1/orders`
  remains and its owner scoping uses the same session user.
- Existing local/Postgres prototype users are not auto-migrated. On a shared email,
  Firebase exchange returns `account_conflict`. For dev/test, they can remain in
  cookie mode. If a developer needs to move one dev user, an operator-reviewed manual
  link (never an endpoint) is: verify the Firebase account's email, then set
  `firebase_uid`, `auth_source='firebase'`, `password_hash=NULL`,
  `email_verified=true` on that one legacy row (or the equivalent local JSON edit).
  This preserves order ownership by internal user ID. Production has no legacy users;
  any legacy password hashes cause startup refusal (§5.1), so the cutover is:
  inspect `users` for `auth_source='legacy_password'`/non-null `password_hash`, decide
  whether those test rows can be removed or explicitly linked, then deploy firebase
  mode. No automatic cleanup or auto-link runs.
- Old binaries against migration 0004: additive columns/nullable password keep reads
  mostly compatible, but the old handler would still accept password login. That
  rollback is not a supported production security state; see §10.3. Stage 2 does not
  touch or depend on the reserved version 3.

### 4.4 Owner scoping

`ownsOrder`, `/auth/me`, `/auth/logout` and all new account routes use the session
user for both cookie and firebase modes. No new route accepts a client user ID. Tests
cover cross-user denial for order reads/updates and account resources; the internal
random user ID remains the only owner key. Legacy auth-off behavior is unchanged.

---

## 5. HTTP, configuration and runtime bootstrap

### 5.1 Configuration contract

Add to the strict `INSTEADLY_*` registry; unknown `INSTEADLY_*` names still fail.
`FIREBASE_AUTH_EMULATOR_HOST` and ADC's `GOOGLE_APPLICATION_CREDENTIALS` follow their
standard SDK meaning and are read outside the `INSTEADLY_` namespace.

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_ENVIRONMENT` | `development` | `development` or `production`. Production requires `auth.mode=firebase`. |
| `INSTEADLY_AUTH_MODE` | `off` | Add `firebase` to the existing `off`/`cookie` enum. `cookie` is legacy dev/test; production rejects `off`/`cookie`. |
| `INSTEADLY_AUTH_METHODS` | `password` | Comma list from `password,phone,google,apple`; deduplicated; non-empty in firebase mode. `phone` is a verification/link capability, not a primary sign-in method. Missing methods are not advertised and have no fake success. |
| `INSTEADLY_FIREBASE_PROJECT_ID` | empty | Required in firebase mode; Admin SDK project/audience. |
| `INSTEADLY_FIREBASE_API_KEY` | empty | Public browser API key; required in firebase mode. Never logged. |
| `INSTEADLY_FIREBASE_AUTH_DOMAIN` | empty | Public Firebase Auth domain; required in firebase mode. |
| `INSTEADLY_FIREBASE_APP_ID` | empty | Public Firebase app id; required in firebase mode. |
| `INSTEADLY_FIREBASE_CREDENTIALS_FILE` | empty | Optional path to the server service-account JSON; empty means ADC. Secret path; file contents never logged. Preferred production: secret-mounted file or ADC. |
| `FIREBASE_AUTH_EMULATOR_HOST` | unset | Standard Auth emulator selector; development/test only. Production startup refuses it. Server exposes it to the browser only in non-production. |
| Existing `INSTEADLY_AUTH_SESSION_TTL`/`COOKIE_NAME` | unchanged | Session/cookie lifetime/name used by both modes. |

`config.Auth` gains the method list; add a `Firebase` struct and `Environment`.
`Config.Validate`/`app.New` enforce:
- production + (auth mode != firebase) is an error;
- firebase mode requires project id, API key, auth domain, app id, and non-empty
  methods; production refuses the emulator host;
- production + firebase mode fails if required legal versions are unavailable and if
  `CountLegacyPasswordUsers()>0`;
- in firebase mode no bcrypt hasher is constructed.
No public Firebase config or credential is emitted in `Config.Summary`; only
project id, mode, environment and whether credentials are configured may appear.
Unknown/missing provider config never silently falls back to a fake provider.

The browser config source mapping from the primary-checkout snippet is:
`apiKey→INSTEADLY_FIREBASE_API_KEY`, `authDomain→INSTEADLY_FIREBASE_AUTH_DOMAIN`,
`projectId→INSTEADLY_FIREBASE_PROJECT_ID`, `appId→INSTEADLY_FIREBASE_APP_ID`.
`storageBucket`, `messagingSenderId` and `measurementId` are not needed for Auth and
Firebase Analytics is not used. The snippet file itself is never copied.

### 5.2 Public runtime client config

`GET /api/v1/public/client-config` (unauthenticated, GET/HEAD, `no-store`, no CORS)
returns non-secret bootstrap data. It is the SPA's single runtime source; no secret or
server credential is included. It tolerates a nil PublicSite in hand-built test apps by
returning the mode and unavailable legal/auth data.

```json
{
  "locales": [{"code": "en", "dir": "ltr", "reviewed": true}],
  "default_locale": "en",
  "auth": {
    "mode": "firebase",
    "available": true,
    "methods": ["password", "phone"],
    "firebase": {
      "project_id": "...",
      "api_key": "...",
      "auth_domain": "...",
      "app_id": "...",
      "emulator_host": null
    }
  },
  "legal": {
    "ready": true,
    "required": [
      {"document_id": "privacy", "version": "...", "effective_date": "YYYY-MM-DD",
       "title": "Privacy policy", "path": "/en/legal/privacy"}
    ]
  },
  "analytics": {"provider": "off", "measurement_id": ""}
}
```

- `auth.available` is true only for a fully configured mode whose legal/prerequisite
  state permits exchange. In firebase mode, missing legal versions or Firebase config
  yield `available:false` and no Firebase client config; the SPA shows a blocked state
  and never initializes sign-in. In cookie mode it reports `mode:"cookie"` for the
  legacy SPA path; `off` mode reports `available:false`.
- `firebase.emulator_host` is populated only outside production and only when the
  server uses the emulator; production always omits it.
- `locales` contains only reviewed locales from the Stage 1 registry; the SPA
  intersects these with its compiled reviewed catalogs and never invents a translation.
- `legal.required` is emitted only when all required documents are reviewed and
  versioned. `${title}`/`${path}` come from reviewed content; no legal text is baked
  into the SPA.
- `analytics` reuses the Stage 1 gate (GA4 only when configured and privacy + cookies
  are reviewed); it is off by default. The SPA uses it only to load the existing facade.

### 5.3 API surface

| Method/path | Auth | Contract |
|---|---|---|
| `GET /api/v1/public/client-config` | none | §5.2; no user data; no-store |
| `POST /api/v1/auth/firebase/exchange` | none; body ID token | §3.4; JSON only; sets the existing session cookie; `200 {user, created}`; errors `400/401/409/503` |
| `POST /api/v1/auth/logout` | session | Existing route; revokes current session; same 204/cookie clear |
| `GET /api/v1/auth/me` | session | Existing route; returns user with new `email_verified`, `phone_number`, `phone_verified` fields |
| `POST /api/v1/account/identity-sync` | `requireAccountSession` (firebase) | §3.5; JSON `{id_token}`; `200 {user}`; no session change |
| `GET /api/v1/account/consents` | `requireAccountSession` (firebase) | `200 {ready,current:[LegalDocumentVersion],accepted:[LegalAcceptance],up_to_date}`; `503 legal_unavailable` if the source is unavailable |
| `POST /api/v1/account/legal-acceptances` | `requireAccountSession` (firebase) | JSON `{accepted_legal:[{document_id,version}]}`; validates current server versions, records append-only, returns the same consents object; `409 consent_required`/`503 legal_unavailable` |
| `POST /api/v1/account/deletion-requests` | `requireAccountSession` (firebase) + recent ID token | §3.6; JSON `{confirm:true,id_token}`; `202 {deletion:{status:"requested"}}`; `401/409/503` |
| Legacy `POST /api/v1/auth/register`, `/login` | none | `501` in off mode (existing), active in cookie mode, `404 not_found` in firebase mode; no password service in firebase mode |
| Existing orders routes | session | Unchanged contract; owner scoping extended to firebase sessions |

`consent_required` responses include no legal details; the SPA re-reads client-config
for the current versions. Unknown JSON fields, non-JSON bodies where required and
requests over the existing 16 KiB auth body limit are rejected. New mutation endpoints
require `Content-Type: application/json`; no CORS is enabled. The ID token appears
only in the POST body, never a URL or query. The four account routes are wrapped by
the dedicated `requireAccountSession` middleware in §5.4, not by the legacy
`sessionAuth` passthrough.

The user object used by `/auth/me`, exchange and sync is (phone fields omitted when
absent; no password hash, Firebase UID, source or status):

```json
{"user": {"id": "…", "email": "user@example.test", "email_verified": true,
  "phone_number": "+43123456789", "phone_verified": true,
  "created_at": "2026-12-18T00:00:00Z"}}
```

`GET /account/consents` and a successful `POST /account/legal-acceptances` return:

```json
{"ready": true, "current": [
  {"document_id": "privacy", "version": "…", "effective_date": "YYYY-MM-DD",
   "title": "Privacy policy", "path": "/en/legal/privacy"}],
 "accepted": [{"document_id": "privacy", "version": "…", "effective_date": "YYYY-MM-DD",
   "locale": "en", "accepted_at": "2026-12-18T00:00:00Z"}],
 "up_to_date": true}
```

### 5.4 Session middleware and status behavior

- `sessionAuth` remains the legacy/order wrapper and is mode-aware: `cookie` uses
  `app.Auth`; `firebase` uses `app.Identity`; `off` remains a passthrough for the
  existing order API. `requireAuthConfigured` accepts both session modes and returns
  `501 not_implemented` only when auth is off. In `off` mode existing order routes keep
  their current unauthenticated passthrough (and existing checkout/payment responses);
  `/auth/me` and `/auth/logout` still return `501`. The passthrough is not reused for
  the Stage 2 account routes.
- Add `requireAccountSession(next http.HandlerFunc) http.HandlerFunc` and use it for
  all four `/api/v1/account/*` routes. It checks the mode and resolves a session before
  any handler or store access, and never falls back to `sessionAuth`:

  | `auth.mode` / state | New account-route behavior |
  |---|---|
  | `off` | `501 not_implemented`; handler and data access are not reached |
  | `cookie` | `404 not_found`; the legacy compatibility mode does not expose the Stage 2 account API |
  | `firebase`, no/expired/invalid session | `401 unauthorized`; handler and data access are not reached |
  | `firebase`, `app.Identity` missing | `501 not_implemented`; fail closed |
  | `firebase`, valid session | resolve the user (reject `deletion_requested`) and call the handler |

  It authenticates only through `app.Identity` (no legacy `Auth`/password service).
- Cookie attributes/name/TTL and `Secure` behavior remain as Stage 1. `SameSite=Lax`;
  no cross-origin cookie or SSE change. Auth/account responses get `Cache-Control:
  no-store`.
- `/auth/me` in a signed-out cookie/firebase session is `401`; after logout the revoked
  cookie is `401`. `off` mode's auth routes are `501`; its existing order routes stay
  passthrough exactly as today.
- In firebase mode, `app.Auth` is nil; a legacy route never dereferences it. Tests
  assert `404` without password hashing and that no bcrypt hasher is built.
- Errors map through the stable envelope: validation `400 bad_request`; invalid/
  expired/revoked token `401 identity_token_invalid`; missing/recent-auth
  `401 reauth_required`; replay `409 identity_token_reused`; consent
  `409 consent_required`; account conflict `409 account_conflict`; UID mismatch
  `409 identity_mismatch`; provider/legal outage `503 identity_provider_unavailable`/
  `503 legal_unavailable`; limit `413`. Unexpected errors stay `500 internal` and
  log only method/path/request-id plus a provider-safe error code. Never log tokens,
  email, phone, claims or request bodies.

---

## 6. Legal and consent contract

### 6.1 Required versions source

Add `internal/publicsite/content/consent-required.json`:

```json
{"schema": 1, "locales": {"en": ["privacy", "terms"]}}
```

The proposed minimum account set is privacy + terms, confirmed by the owner/counsel
before production; cookies remain the analytics-consent/privacy prerequisite and
imprint remains market/counsel-conditional, not silently invented. The source reads
this manifest and the reviewed locale/page documents. It returns a document only when
the locale/page is `reviewed:true` and the legal page has both `version` and
`effective_date` (already enforced by Stage 1 content validation). Missing, unreviewed
or unversioned required documents make `RequiredLegalDocuments` return
`ErrLegalUnavailable` for the whole set — never a partial list. Content-load validation
rejects duplicate/unknown required page IDs; it must allow the listed legal pages to
remain drafts so the fail-closed state is representable. No legal text, identity or
sign-off is added by this stage.

The existing `publicsite` content is the single source. A small exported method on
`publicsite.Site` (or a thin legal adapter around the same loaded content) satisfies
`ports.LegalDocumentSource`; the public site is not rewritten.

Account acceptance is locale-scoped rather than market-scoped in Stage 2: no market is
enabled and account creation does not select an orderable market. The Stage 1 market
model's `legal_document_versions` stays data for the later market/ordering gate; this
stage does not invent market versions or enable ordering.

### 6.2 Fail-closed production and development behavior

- **Production:** `app.New` validates that required versions are available before
  serving. If not, startup fails with a clear legal gate error; it does not serve
  sign-up or record acceptance. This is intentional while `privacy`/`terms` remain
  `reviewed:false`.
- **Development/test without a fixture:** the app may start, but `client-config`
  reports `legal.ready:false` and `auth.available:false`; exchange and acceptance
  return `503 legal_unavailable`; the SPA shows a reviewed English blocked message and
  does not initialize sign-in. Existing signed-in sessions can still log out/delete;
  phone sync is identity-only and does not invent legal consent.
- **Test-only fixture:** `internal/adapters/legal/fake` returns clearly named test
  versions (for example `fixture-privacy-1`/`fixture-terms-1`) and test titles/paths.
  It is imported only by tests and the E2E fixture server; there is no environment
  switch that selects it. The browser fixture shows the versions as fixture data. No
  fixture value is shipped in `content/`.
- When an existing user's current required version changes, exchange returns
  `409 consent_required` (token not consumed), and the account page shows
  `up_to_date:false`; the user can accept current versions through
  `POST /account/legal-acceptances`. Old records remain. No acceptance can be recorded
  for an unreviewed/unversioned document.

### 6.3 Record shape

A record is `(user_id, document_id, document_version, effective_date, locale,
accepted_at)` with primary key `(user_id, document_id, document_version)`. The server
uses its own current document/version/effective-date, locale from the reviewed locale
(default `en`) and its clock. The client sends only matching IDs/versions to indicate
acceptance; it cannot supply effective dates, titles or legal text. The record is
append-only/idempotent; no update/delete endpoint exists. Acceptance is separate from
the Stage 1 local analytics preference (`insteadly.consent.v1`) and is not a cookie
consent record. Analytics remains a local preference and is not stored as a legal
acceptance.

---

## 7. SPA contracts

### 7.1 Routes

Use a small history router; server routing already sends `/app/*` and legacy paths to
the SPA. No public URL changes. All app paths remain noindex app responses (new auth/
account API responses are `no-store`).

| Path | Behavior |
|---|---|
| `/app/` | Dashboard when signed in; otherwise `/app/sign-in` (preserve an allowlisted return path) |
| `/app/sign-in` | Firebase sign-in (or legacy login in cookie mode); signed-in users go to the return path or `/app/` |
| `/app/sign-up` | Firebase create-account with legal acceptance; new users only |
| `/app/consent` | Legal-version acceptance step for a signed-out/pending identity; no token in URL/storage |
| `/app/account` | Account/profile, phone state, consent status, logout and deletion |
| `/dashboard`, `/orders` | Existing legacy dashboard return paths; same auth guard and noindex |
| unknown `/app/*` | Slim app not-found page; link back to `/app/` |
| `/` and `/{locale}/...` | Unchanged Stage 1 public site |

Post-sign-in redirects accept only same-origin app/legacy paths (`/app/...`,
`/dashboard...`, `/orders...`), never an absolute/external URL. The router updates
`history.pushState`; `popstate` is handled; focus moves to the new main heading.

### 7.2 Auth client and flows

- Add only the Firebase Web SDK (`firebase` modular imports). Initialize lazily from
  `client-config`; use `inMemoryPersistence` so Firebase refresh/ID tokens are never
  persisted in localStorage/IndexedDB. The HttpOnly app cookie is the only durable
  session. The Firebase user may stay in memory for the current tab (needed for
  phone-link/re-auth); a reload reauthenticates for those flows.
- Requests to Insteadly contain only `id_token` and accepted legal IDs/versions. No
  email, phone, UID or verified boolean is sent. All displayed identity/phone state
  comes from `/auth/me` or sync responses. Every ID token is treated as single-use:
  the client force-refreshes between exchange and sync calls and does not reuse one
  token for two requests.
- Sign-up collects the legal checkboxes first, then calls the Firebase
  sign-up/provider popup. Google/Apple use popup auth; missing methods are not shown.
  The SPA force-refreshes an ID token before exchange. The server's `created` flag
  drives `signup_completed`; a replayed-token response is resolved by the `/auth/me`
  check in §3.4.
- Sign-in for an existing account may return `409 consent_required`; the SPA enters
  `/app/consent` with the pending token in memory, shows current required documents,
  and retries after all acceptances are checked. The server did not consume that
  token; the client may retry it once or force-refresh. No token is put in a URL.
- Phone is verification/linking, not a primary sign-in method in Stage 2: accounts
  are created with email/password, Google or Apple; an account with no email claim is
  rejected rather than inferred. On a terminal sign-up exchange failure, the SPA
  signs out and, for an identity it just created with email/password, best-effort
  deletes that Firebase user rather than leaving an orphan pretending to be an app
  account.
- Provider availability comes from `client-config.auth.methods`; a missing provider is
  absent with an explanation, never a mocked success. Firebase errors map to safe
  messages; raw tokens/UIDs are not logged.
- Logout calls the app endpoint, clears the in-memory Firebase user (`signOut`) and
  navigates to `/app/sign-in`. Existing legacy Login/Register components remain only
  for cookie mode; production never routes to them. `off` mode shows a disabled state
  rather than a sign-in form.
- Email verification is not a Stage 2 requirement; the server's `email_verified` claim
  is displayed truthfully. No email-sending/notification flow is added.

### 7.3 Legal/consent UI

- Sign-up and `/app/consent` render one required checkbox per server-required
  document, linking to the server-provided reviewed path and showing the version/
  effective date. Checkboxes are unchecked by default; continue is disabled until all
  are checked. The UI uses server titles/paths and does not duplicate legal text.
- If `legal.ready` is false, sign-up/sign-in/exchange are blocked with an English
  reviewed message and no legal acceptance is possible. In the fixture, test versions
  are visibly fixture data. The account page shows accepted versions and current
  status; a session user can accept current versions via the account endpoint.
- The account page does not claim legal sign-off. Deletion wording states that
  sign-in is removed immediately and that remaining data deletion follows the later
  retention process; the exact wording is part of the Stage 2 English review gate and
  must not promise immediate total erasure.

### 7.4 Phone UI

Account shows `phone_number`/`phone_verified` from the server. For an unverified user:
show an E.164 international phone input (no hardcoded country prefix), a clear
reCAPTCHA/phone-verification area, a code field and accessible status/error messages.
Use the Firebase Web SDK's link-phone flow with a `RecaptchaVerifier`; reauthenticate
the current app user first when Firebase state is not in memory. Call
`/account/identity-sync` before linking to confirm the Firebase UID belongs to the
signed-in app user, then after linking with a force-refreshed token. Show success only
when the server reports verified. Missing phone provider/reCAPTCHA/quota is an explicit
unavailable/error state. No real phone number is used in tests; emulator/test numbers
only. `phone_verified` is fired only on a server-confirmed false→true transition.

### 7.5 Account, i18n/RTL and existing order UI

- Account shows the read-only verified email/verification state, phone state, legal
  acceptance/current versions, a locale preference if more than one reviewed locale
  exists, logout and the deletion confirmation. No editable display name, patient or
  health fields are added in Stage 2. The locale preference is a client preference
  (versioned local storage), not a new server profile field.
- Add `web/src/i18n` with reviewed keyed English messages and a locale registry; only
  codes present in both the server reviewed list and a compiled reviewed catalog are
  used. English is the only published catalog; no machine/unreviewed translation is
  served. The SPA sets `<html lang>`/`dir` from the registry and uses `Intl` for dates;
  phone is displayed as E.164. A synthetic test-only RTL catalog/direction proves the
  new auth/account layouts with logical CSS properties. No RTL locale is published;
  enabling one later requires auditing the existing order UI too.
- Do not redesign orders. The dashboard keeps its form/list/detail and SSE behavior;
  add only the account link and session-aware routing. Legacy cookie mode retains its
  old auth components and does not expose the Firebase account/phone UI; the account
  link is shown only for a firebase-session account. Vitest/Playwright tests cover
  routes, guards, legal blocks, phone reauth, deletion confirmation, keyboard/focus
  and axe serious/critical issues; the public Stage 1 browser suite remains green.

### 7.6 Analytics events

Bump the Stage 1 allowlist version and add, with value constraints:

| Event | Allowed properties | Firing rule |
|---|---|---|
| `signup_completed` | `locale`, `method` in `password|google|apple|phone` | Only after exchange returns `created:true` and the app session is established; never for an existing sign-in |
| `phone_verified` | `locale` | Only after a server-confirmed false→true phone transition |

The SPA loads the same `/site/assets/analytics.js` facade only when `client-config`
offers GA4, reads the same versioned consent preference, and tracks nothing while
off/rejected/unset. Add shared consent helpers or use the same key; do not create a
second consent key. The Vite dev proxy gains `/site` so the same-origin facade is
available in development (production is already same-origin). Events contain no user
ID, email, phone, UID, name, reason, call/health data or free text. The server does not
receive these events; product analytics is not an execution dependency.

---

## 8. Delivery task breakdown

Each commit should compile and keep `make verify` green. Commit messages are intent
labels; squash only through normal review. Likely files are shown; not all are
exhaustive.

| # | Commit intent | Likely files/areas | Test evidence |
|---|---|---|---|
| 1 | `feat(identity): add user/identity/consent domain and ports` | `internal/core/domain/user.go`, `user_test.go`; `internal/core/ports/identity.go`, `legal.go`; sentinel errors | Domain JSON/immutability tests; compile |
| 2 | `feat(storage): add Firebase identity migration and Postgres store` | `storage/postgres/migrations/0004_firebase_identity.sql`; `storage/postgres/{auth,identity}.go`; migration tests/helper | Postgres-tagged round trip, unique/constraints, nullable password, acceptance/replay/deletion; applied set `{1,2,4}` (count 3) and gap test for a later 3 |
| 3 | `feat(storage): support identity/consent/deletion in the local store` | `storage/local/auth.go`; local tests | Existing cookie tests plus UID/email conflict, acceptance, replay, deletion, legacy count |
| 4 | `feat(identity): add Firebase Admin verifier adapter and test fake` | new `adapters/identity/firebase/`, `adapters/identity/fake/`; `go.mod`/`go.sum` | Claim mapping, error mapping, fake behavior; no live creds |
| 5 | `feat(legal): expose reviewed required legal versions and fixture` | `internal/publicsite/content/consent-required.json`; `content.go`/`site.go`; new `adapters/legal/fake`; tests | Missing/unreviewed/unversioned fails closed; fixture isolated; Stage 1 content tests remain |
| 6 | `feat(auth): add Firebase exchange/session/sync/consent/deletion service` | `internal/core/auth/firebase.go` + tests | Exchange ordering, consent-before-consume, replay, UID sync, phone claims, deletion, clock; no password hasher path |
| 7 | `feat(config): add environment, Firebase and auth-method settings` | `internal/core/config/{config,env}.go` + tests | Strict env, production guards, emulator rejection, summary redaction |
| 8 | `feat(api): add client config, exchange, sync, consents and deletion routes` | `internal/httpapi/{server,auth,identity}.go` + tests | HTTP status/body/cookie, owner scoping, legacy 404, account mode matrix/no passthrough, no raw-token logs, no-store, body limits |
| 9 | `feat(app): wire Firebase identity and fail-closed production checks` | `internal/app/{app,providers}.go` + tests | Mode wiring, `app.Auth` nil in firebase, no hasher, legal/legacy guards, existing app tests |
| 10 | `feat(web): add tiny router, reviewed i18n and Firebase client bootstrap` | `web/src/{router,i18n,auth/firebase,api,types}`, `App.tsx`, `main.tsx`, package/lock | Router/guard/i18n/RTL unit tests; existing Login/Register tests |
| 11 | `feat(web): add Firebase sign-in/sign-up and legal consent screens` | `web/src/auth/*`, legal UI, styles; tests | Methods from config, legal checkboxes, blocked state, consent-required retry, no token in storage |
| 12 | `feat(web): add phone verification and account/deletion UI` | `web/src/account/*`, phone/reauth modules, styles; tests | Server-confirmed phone, UID mismatch, recent-auth deletion, logout, axe/focus |
| 13 | `feat(analytics): add consent-gated signup/phone events` | `internal/publicsite/assets/analytics.js`/`site.js`; SPA analytics wrapper; allowlist tests | Off/rejected zero events; unknown props/value dropped; allowlist version/events; no sensitive fields |
| 14 | `test(e2e): add account/auth browser coverage and auth fixture server` | `web/e2e/*`, `web/playwright.config.ts`, Go fixture test, `Makefile`/CI | Seeded account route, legal blocked/required, deletion confirmation, noindex, no non-loopback requests, axe |
| 15 | `docs: record Stage 2 auth, consent, config, migration and gates` | new `docs/identity.md`; `docs/api.md`, `docs/architecture.md`, `README.md`, `PROGRESS.md`, `docs/public-site.md` | Docs match code; every gate remains open; migration/cutover/rollback recorded |

**New dependencies (only these runtime libs):** Go `firebase.google.com/go/v4` (Admin
SDK) and Web `firebase` (modular Auth SDK). No router/i18n library, no new state/data
framework, no `firebase-tools` package dependency. Test-only optional emulator tooling
is not installed by the repo. `make check-deps` must still pass; core imports only
ports/domain/stdlib.

---

## 9. Test plan

### 9.1 Go unit and contract tests

- **Domain/ports:** user JSON excludes password hash, Firebase UID, status/source;
  new fields visible/omitted correctly; auth-mode constants; legal document
  validation; sentinel error mapping.
- **Service:** verify-before-consent ordering; consent required leaves token unused;
  accepted exact versions only; server-side effective date; existing acceptance
  idempotent; token replay/expiry; existing user vs new user; `created` flag; email
  conflict and no merge; deletion-pending block; phone claim sets/clears state; sync
  UID mismatch; deletion recent-auth, provider failure, all sessions revoked, email
  tombstone; session expiry/revoked cookie.
- **Fake/provider seam:** fake verifier rejects invalid/revoked/disabled tokens and
  provider outage; DeleteUser observation; Admin adapter claim mapping and error
  mapping; no raw token in errors.
- **Config/app:** production requires firebase and legal readiness; production rejects
  emulator host and legacy password hashes; firebase mode builds no password hasher,
  leaves `app.Auth` nil and legacy routes `404`; existing default/off/cookie app tests
  remain. Strict unknown `INSTEADLY_*` env behavior.
- **Legal:** required manifest validation; missing/unreviewed/unversioned required
  docs fail closed; dev unavailable state; fixture isolated; no fixture values in
  shipped content; analytics gate still requires reviewed privacy/cookies.
- **HTTP:** client-config shapes and no secrets; exchange Set-Cookie and exact user
  envelope; `consent_required`/`identity_token_reused`/`account_conflict`/
  `identity_mismatch`/`reauth_required`/`legal_unavailable` codes; unknown fields and
  non-JSON rejected; body limit; `Cache-Control: no-store`; legacy routes; `/me` in
  cookie/firebase; **account-route mode matrix** (`off`→501, `cookie`→404,
  `firebase` without session→401, missing `app.Identity`→501) proving no handler or
  store mutation occurs; existing `off` order-route passthrough and `off` auth-route
  501 behavior preserved; order ownership denial; account routes use only the session
  user (no client user ID), a token for another UID on sync/deletion returns
  `409 identity_mismatch` with no data change, and consents reveal only the owner;
  logs contain no email/phone/token (capture logger output).
- **Backward compatibility:** existing core auth, local/Postgres auth, HTTP auth and
  app tests; legacy cookie register/login/logout/me; order API including off-mode
  passthrough; Stage 1 public-site tests (allowlist version updates only where
  intentionally changed).

### 9.2 Postgres integration (Docker, build tag)

`make test-postgres` (or the tagged command below) must cover migration 0004 from a
Stage 1 schema, round trips, unique Firebase UID, email conflict, null password,
acceptance idempotency, one-time token conflict (including concurrent attempts),
deletion request transition/session revocation, and `CountLegacyPasswordUsers`.
Existing migration/ownership tests stay; expected applied set is `{1,2,4}` (three
rows). Add the non-contiguous runner test that applies `{1,2,4}`, then adds a synthetic
version 3 and proves only 3 is newly applied; assert the version set, not merely a
count, so a later `{1,2,3,4}` deployment remains covered. No production database or
credentials are used; the preserved version-3 migration is not touched.

### 9.3 Web unit tests

Vitest with mocked `firebase/auth` and fetch:

- router paths/guards/return paths; legacy `/dashboard`/`/orders`; unknown `/app/*`;
- mode selection (firebase/cookie/off) and missing-method states;
- legal blocked state, unchecked-by-default checkboxes, consent-required retry,
  no ID token in localStorage/sessionStorage/URL;
- provider popups, sign-up `created` handling, replay `/auth/me` recovery;
- phone pre-link UID confirmation, post-link sync, server-confirmed success, quota/
  recaptcha failure, UID mismatch sign-out;
- deletion confirmation, reauth-required, idempotent 202, post-delete state;
- keyed messages and locale registry (English only published), synthetic RTL fixture,
  `dir` propagation, logical CSS/no overflow smoke; no unreviewed catalog loads;
- analytics events only after consent, allowed props/value constraints, no PII.

### 9.4 Browser / accessibility / RTL

Playwright against the embedded binary (existing suite) plus a test-only auth fixture
server that wires the fake identity provider and legal fixture (and a test-only seeded
session endpoint outside production routes). All non-loopback requests remain blocked.

- signed-out routes and the legal-unavailable state; sign-up checkboxes/links and
  keyboard path; no consent wall on public content (Stage 1 suite);
- signed-in account view with seeded session: verified/unverified phone states, logout,
  deletion confirmation and post-delete redirect; noindex header and no public URL
  changes; legacy dashboard paths;
- axe serious/critical checks on sign-in, sign-up, consent, account and deletion;
  focus after route change; mobile and synthetic RTL no horizontal overflow; console
  and failed-request assertions;
- analytics: no GA request before consent; reject no events after reload; accept only
  allowlisted signup/phone events; no event without consent;
- the fixture server is a Go test process only; no fake auth path is selected by
  production config.

### 9.5 Optional Firebase Auth emulator smoke (evaluated, not normal CI)

Evaluation: Java 21 and Node/npm are available, `firebase-tools` is absent, and the
Admin SDK itself reads `FIREBASE_AUTH_EMULATOR_HOST` (including emulator token
verification). This makes an opt-in smoke feasible after obtaining a pinned
`firebase-tools`; it is not required for Stage 2 merge and cannot replace the real
provider/Apple/authorized-domain/reCAPTCHA gates. Planned flow: start the Auth
emulator for a demo project, create an email/password test user via the emulator REST
API, verify its ID token through the real Admin adapter, exchange it through the real
Go handler with a fake legal source/real store, test replay/revocation/deletion, and
optionally exercise the Web SDK with `connectAuthEmulator`/test phone numbers. No
Google/Apple sign-in is faked.

```bash
# after a pinned firebase-tools is available; example only, not in make verify
npx --yes firebase-tools@<PIN> emulators:start --only auth --project demo-insteadly
# another shell; TestFirebaseEmulator* lives behind the firebase_emulator tag
FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 INSTEADLY_FIREBASE_PROJECT_ID=demo-insteadly \
  go test -tags firebase_emulator -count=1 -run '^TestFirebaseEmulator' \
    ./internal/adapters/identity/firebase/... ./internal/httpapi
```

The target/version pin and exact emulator test are implementation work; this planning
run did not install or run the emulator. The normal suite must pass without it.

### 9.6 Exact commands

Run from `/Users/q/Insteadly-mvp`:

```bash
make verify
go test -race -count=1 \
  ./internal/core/auth/... ./internal/core/config/... ./internal/publicsite/... \
  ./internal/adapters/identity/... ./internal/adapters/legal/... \
  ./internal/adapters/storage/local/... ./internal/httpapi/... ./internal/app/...
make test-postgres

cd web
npm ci
npm test
npm run typecheck
npm run build
cd ..

# one-time browser install; then the existing + new browser suite
(cd web && npx playwright install chromium)
make web-e2e
```

`make verify` runs lint, race tests, dependency guard and the Node-free build. Expected
evidence: all commands green, no live Firebase/Google/Apple/GA4/Stripe/telephony
requests, no credentials, no real phone numbers or health data (tests use inert
synthetic users/numbers/tokens), and legacy tests still green. The emulator smoke is
reported separately and is not claimed unless actually run.

---

## 10. Risks, open gates, rollback and DoD

### 10.1 Risks and mitigations

| Risk | Mitigation |
|---|---|
| Stolen/replayed ID token minting a session | Short-lived Firebase token, server verification with revocation/disabled check, one-time-token hash, immediate logout/delete revocation; no token persistence. Residual bearer-token theft before first use is documented. |
| Password path survives in production | Production mode guard; no hasher/service wiring; legacy routes 404; DB check forbids firebase rows with password hashes; operator check/startup refusal for legacy hashes. |
| Unreviewed legal text becomes an acceptance target | Reviewed+version+effective-date source; production startup fails; dev blocks; test fixture is compile/test-only; no legal identity/text invented. |
| Legacy accounts silently merged by email | UID-only mapping; explicit email conflict; no auto-link; dev-only operator link procedure. |
| Phone flag is trusted from client | Only verified-token claims; sync is session-owned and UID-checked; UI displays server state; enforcement seam uses `PhoneVerified`. |
| Account deletion appears to erase everything | Explicit boundary/UI wording; immediate Firebase identity deletion + sessions revoked + email/phone scrub; Phase 4 owns remaining data. |
| Firebase/Admin/retry outages | Fail closed: legal/provider errors are 503, never a fake success; client can retry with fresh token/session. |
| Provider config missing/Apple unavailable | Methods are config-gated and absent when not configured; every external setup is in §10.2; no mocked provider success. |
| ID token/email/phone in logs or repo | No body logging; adapters strip tokens; tests assert logger output; no `.firebase`, service-account JSON or credentials committed. |
| Migration/cutover surprises | Additive migration, old users remain legacy/dev; production refuses legacy hashes; rollback/forward-fix documented; Postgres tests run. |
| New dependency/route bloat | Admin SDK only on server; Firebase Web SDK only on client; no router/i18n/state framework; no scope beyond the stage. |

### 10.2 Open gates

- **Firebase Auth project/providers:** project existence/plan, email/password,
  Google OAuth consent/origins, Apple Developer/Service ID/key/domains (D9), phone
  provider/quota/plan limits, reCAPTCHA site key/domains, authorized domains for
  localhost and the real site. All **OPEN**.
- **Credentials:** production service account/ADC and secret-manager choice; no
  credential in this branch or test suite. **OPEN**.
- **Legal (G1):** entity/address/contact, privacy/terms/cookie/imprint text and
  versions, DPIA/DPA/subprocessors, retention/deletion policy. **OPEN**; production
  therefore cannot start in firebase mode yet.
- **Emulator tooling:** `firebase-tools` absent; optional smoke not run. **PARTIAL**.
- **Production:** host/origin/DNS, TLS, deployment region and secret store. **OPEN**.
- **Analytics:** GA4 property and reviewed cookie/privacy basis; events are off by
  default and do not require GA4 to operate. **OPEN**.
- **Rate limiting / abuse controls (OPS-3):** not added in Stage 2; the exchange and
  account routes rely on token verification, session auth, body limits and no-CORS.
  A limiter/abuse process remains a later operations gate. **OPEN**.
- **Later phases:** complete data deletion/export/retention, orders/transcripts/
  credits, support, notifications and live providers. Explicitly outside this stage.

### 10.3 Rollback and cutover

- **Code rollback before production users:** revert the Stage 2 commits/redeploy the
  previous binary; migration 0004 is additive. Development can use `auth.mode=cookie`
  (legacy) while reverting or fixing.
- **After Firebase users exist:** rolling back to a password-only binary is not a
  supported auth rollback because those users have no password hashes. The supported
  recovery is a forward fix/redeploy of a Firebase-capable binary; the opaque sessions
  remain valid according to their TTL, and account deletion is irreversible. Do not
  switch a production deployment to `cookie` or `off` (the guard refuses it).
- **Schema:** no automatic down migration; if a development database must be reverted,
  use a reviewed manual down script or recreate it. Production cutover must first
  resolve any legacy password rows (`CountLegacyPasswordUsers == 0`), using explicit
  dev/test linking or removal; no auto-link.
- **Legal/feature rollback:** unset/invalidate a required reviewed legal version (new
  reviewed content) or stop serving firebase mode; production then fails closed rather
  than weakening acceptance. Disabling a provider/removing its method removes the UI
  path but does not delete existing identities.
- **Deletion rollback:** cannot be undone. The durable request row is the Phase 4
  reconciliation anchor.

### 10.4 Stage 2 definition of done

- `make verify`, the targeted race packages, `make test-postgres`, SPA
  test/typecheck/build and `make web-e2e` pass with no live credentials; the optional
  emulator smoke is either run and recorded or reported as not run with its
  prerequisite; existing Stage 1 tests remain green.
- Migration `0004_firebase_identity.sql` applies from a Stage 1 schema; tests assert the
  applied set `{1,2,4}` (count 3) and prove a later synthetic version 3 applies after 4
  without re-running 4. The preserved version-3 migration is untouched and no preserved
  work is copied.
- A server-side verified Firebase ID token maps to one internal user by UID and
  exchanges for the existing opaque app session; repeated tokens are rejected; logout
  revokes the session; deleted/disabled provider users cannot exchange; no raw token
  is stored/logged. Email/Google/Apple paths are config-gated; phone is verified from
  the token claim via the session-owned sync endpoint, and the future-route phone
  enforcement seam is tested.
- `auth.mode=firebase` in production refuses `off`/`cookie`, legacy password hashes,
  missing Firebase config and unavailable required legal versions; in firebase mode no
  password hasher or legacy password route is active. Existing cookie-mode tests still
  pass as the documented dev/test compatibility path.
- The account area, logout, legal acceptance/status and deletion request work; deletion
  removes the Firebase user, revokes all sessions, releases the email via tombstone and
  records the request, while order/transcript/etc. deletion remains explicitly Phase 4.
- The four `/api/v1/account/*` routes use `requireAccountSession` and fail closed: `off`
  501, `cookie` 404, `firebase` without a session 401, with no handler/store access; the
  legacy off-mode order passthrough and off-mode auth 501 behavior are unchanged; tests
  cover the mode matrix and no-IDOR/cross-UID denial.
- Legal acceptance records store only server-validated user/document/version/effective
  date/locale/time; no unreviewed legal text is invented; the production block is
  tested. The dev/test fixture is test-only and the UI behaves safely when versions are
  unavailable.
- SPA routes are small, keyboard-accessible, noindex, English-reviewed only, with
  keyed messages and tested RTL/logical-CSS direction; no unreviewed translation is
  published; existing order behavior is preserved.
- Only `signup_completed`/`phone_verified` are added, only after consent and only via
  the Stage 1 facade/preference, with no PII/health data; allowlist/value tests pass.
- README/API/architecture/PROGRESS and a new identity/consent document record the
  actual code, migration, rollback and every open external gate. No claim closes
  Firebase/Apple/Google/reCAPTCHA/legal/deployment gates; Stage 2 is not a production
  launch.

### 10.5 Requirement traceability

| Requirement | Stage 2 status |
|---|---|
| WEB-3 Firebase auth/phone/account deletion | Server verification/exchange, config-gated browser methods, phone state, account/logout/deletion request implemented; external provider setup open; complete data deletion Phase 4 |
| API-1 Firebase token verification/exchange | Admin SDK port/adapter + fake; server-side session exchange, replay and revocation tests |
| WEB-4/API-7 legal/consent | Versioned reviewed-source acceptance records and fail-closed production; no legal sign-off claimed; other consent/retention later |
| WEB-5 analytics | Consent-gated allowlisted signup/phone events via Stage 1 facade; GA4 setup open |
| WEB-10 accessibility/RTL | New auth/account screens keyboard/axe/English/RTL-seam tested; no unreviewed locale published |
| Existing cookie auth/order ownership | Preserved in dev/test compatibility mode; owner scoping extended to Firebase sessions |
| Payments/directory/call cards/calls/transcripts/notifications | Not in this stage |
