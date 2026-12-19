# Stage 7B — Firebase production auth, durable sessions and production accounts

**Status:** engineering plan, 2026-12-19. PR 1 (fallback/marker removal) is merged as
`d8b96a2`; PR 2 implements the production Postgres/HTTPS/Admin startup gates, durable
session tests, owner readiness and cleanup runbooks and 7B evidence on
`phase7/firebase-auth-gates`. Production auth is **still not enabled**: real SMS/phone
billing, Apple, the production Postgres DSN/backup, authorized domains and the demo/test
account cleanup remain blocked owner actions. No production credential was created, no
real SMS was sent, no Apple configuration was invented, and no production host, database
or Firebase project was changed.
**Branch/base:** PR 2 branch `phase7/firebase-auth-gates` from `origin/main` `d8b96a2`
(includes merged PR 1 and 7A). Work only in `/Users/q/Insteadly-phase7`; do not use
`/Users/q/Insteadly`.
**Inputs:** [Phase 7 production plan](mvp-phase7-production.md) §5.1 and the 7B exit gate;
[Stage 6C auth plan](6c-auth-app.md); [docs/identity.md](../identity.md); the Phase 6C live
evidence; [demo-deployment runbook](../runbooks/demo-deployment.md).

## 1. Fixed inputs and blockers

The owner confirmed Firebase for phone verification and real production auth. The
following are **not available** and are not assumed by this plan:

| Item | State | Consequence for 7B |
|---|---|---|
| Firebase Blaze billing / real SMS | Billing disabled; phone send returns `BILLING_NOT_ENABLED`; the live demo used the test marker. | Real phone verification and the 7B exit gate remain blocked. Do not send real SMS or call that gate done. |
| Apple Developer Service ID/key/team and Firebase Apple provider configuration | Not configured; current Firebase provider reports client ID `Insteadly.org` with an empty Apple config. | Apple sign-in remains blocked. The client path stays; no Apple configuration is invented and no Apple method is advertised as ready. |
| Production Postgres DSN, host database and backup arrangement | Not available. | Production session migration, production restart drill and production cleanup remain blocked. The adapter work and a local real-Postgres test can still proceed. |
| Production authorized domains / OAuth console verification | Not verified for the production host. | Owner/operator action in Firebase/Google; the app cannot prove authorized-domain state from repo configuration. |

The merged 7A legal gate still applies: reviewed legal versions are required and
production startup must continue to fail closed while the legal identity/documents remain
provisional. Nothing here changes that gate or enables production auth.

## 2. What is true in the code today

- The 6C fallback is part of the shipping binary, not just a test fixture:
  `config.Auth.TestPhoneFallback` (`internal/core/config/config.go`), its env registry entry
  (`env.go`), `FirebaseService.ConfigureTestPhoneFallback`/`VerifyTestPhone`
  (`internal/core/auth/testphone.go`), `PhoneTestVerified` in the user model,
  `SetTestPhoneVerified` in the identity port, local and Postgres stores, migration
  `0012_test_phone_verification.sql`, HTTP
  `POST /api/v1/account/test-phone-verification`, the `auth.test_phone_fallback` client
  config field, and the `TestPhonePanel`/`phone_test_verified` client branches.
- `RequireVerifiedPhone`, the call scheduler and `PhoneVerifiedForCall` have explicit
  test-marker branches (`AllowTestPhone`, `demoAllowTestPhone`). Demo mode uses this marker.
- `internal/adapters/storage/postgres` already implements durable users and sessions with
  hashed tokens and expiry. `buildStorage` selects it for auth only when
  `storage.provider=postgres`. That adapter is not currently required in production.
- Production currently refuses `auth.mode != firebase`, an incomplete Firebase web
  configuration, the emulator, unavailable legal documents and legacy password users. It
  does **not** fail closed on local storage or an insecure cookie origin. Secure cookies
  are only derived from an `https://` `http.public_url` (`internal/httpapi/auth.go`), which
  production does not currently require.
- Provider methods are advertised solely from `auth.methods`. The client hides a method
  when it is absent; the live 6C configuration listed `apple`, which produced a visible
  Apple button that failed with a configuration message. The app has no automatic check of
  Firebase's authorized domains or Apple provider configuration.
- The live demo account still has the test phone marker and seeded demo data. That local
  demo store must not become the production store. The synthetic Firebase user and demo
  records still need an owner-approved cleanup after the production database exists.

## 3. Decisions

1. **Delete the test-phone fallback from the product entirely.** No replacement flag, no
   "test mode" UI, no client field, no product endpoint and no persistence of a test
   marker. The real Firebase phone link/send/verify path is the only phone path. With the
   strict env registry, a stale `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` setting must fail
   configuration loading rather than be silently accepted. This intentionally removes
   the non-production demo's test-phone shortcut; do not restore it to keep that demo
   workflow alive.
2. **`auth.methods` is the only method-availability surface.** It is an availability list,
   not a wish list: list a method only when it is enabled in Firebase and has passed a
   live smoke on the production origin. The SPA continues to render only listed methods;
   there is no second `apple_ready`/`phone_ready` flag. Remove `apple` now while its
   provider configuration is missing, and omit `phone` until Blaze and a real send are
   verified. Do not put a disabled/broken Apple button in the production UI.
3. **Production sessions are Postgres sessions.** Because the existing storage selector
   wires the same `AuthStore` for every store, add a production startup gate requiring
   `INSTEADLY_STORAGE_PROVIDER=postgres` (and a DSN). Do not add a parallel session-store
   selector. Local blobs in Postgres mode remain out of this stage; session durability is
   the 7B requirement.
4. **Production cookies stay secure.** Require an `https://` `http.public_url` in
   production so the existing HttpOnly/Secure/SameSite cookie attributes are guaranteed.
   Keep cookie TTL, logout/revocation and session hashing unchanged.
5. **Provider-console readiness is proven by live evidence, not repo switches.** Apple,
   authorized domains and phone billing are external state. Record the exact owner actions
   below; do not add code that claims they are configured and do not treat an error message
   as approval.
6. **Engineering and production cutover are separate.** This stage lands code, tests and a
   drill recipe. It does not flip the host to production, deploy a production Postgres DSN,
   enable phone billing, configure Apple or delete the live demo account. Those remain
   blocked/owner actions.
7. **Out of scope:** 7C payments, 7D directory/calls, 7E notifications/support/retention/
   backup operations and 7F launch cleanup. Demo mode, demo seeding and the client demo
   banner stay non-production-only and are not removed here. Full account export/deletion
   data handling remains 7E; 7B only verifies real identities, sessions and the absence of
   test accounts in production.

## 4. Engineering work

### 4.1 Remove the fallback and its marker (first, self-contained PR)

- **Configuration:** delete `Auth.TestPhoneFallback`, its env registry entry, validation
  and `auth.test_phone_fallback` summary line. Remove its config tests. Add a test that an
  old `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` value is rejected as an unknown Insteadly
  setting, and that no config/client-config summary exposes a fallback indicator.
- **Core auth and domain:** delete `internal/core/auth/testphone.go`; remove the service
  fields and `ConfigureTestPhoneFallback`/`VerifyTestPhone` calls in `app.go`; remove the
  marker fields from `domain.User`; simplify `RequireVerifiedPhone` and
  `PhoneVerifiedForCall` to require the provider-owned verification state. A Firebase sync
  with no provider phone clears both the verified flag and the stored phone number; a real
  provider phone remains authoritative.
- **Ports/storage:** remove `SetTestPhoneVerified`; remove `test_phone_verified_at` from
  local JSON records and Postgres queries. Keep `0012_test_phone_verification.sql` in
  migration history. Add `0013_drop_test_phone_verification.sql` that first clears
  `phone_number` only for rows whose marker is set and `phone_verified_at` is null, then
  drops the column (`IF EXISTS`). This is deliberately irreversible data removal and needs
  the backup/review step in 7E/ops before a production apply. Update the migration-gap
  tests, expected migration-set tests and preflight expected set; the new set includes
  `{1,2,4,5,6,7,8,9,10,11,12,13}` and still excludes reserved version 3.
- **HTTP/config surface:** remove the `test-phone-verification` route, handler, middleware,
  request type and rate-limit wiring from `server.go`/`identity.go`; remove
  `TestPhoneFallback` from `clientAuthConfig`; remove the `phone_test_verified` user field
  from the API JSON. The removed route must be absent/404 in every mode. Keep real phone
  error mapping (including the billing limitation) but remove any "verify without SMS"
  action.
- **Calls/demo composition:** remove `calls.Service.AllowTestPhone`,
  `demoAllowTestPhone`, `PhoneVerifiedForCall`'s marker argument and the demo wiring that
  sets them. Calls always require provider phone verification. Demo tests use a fake
  identity claim with a verified provider phone (the test fake can still issue claims);
  mock calls must not accept a product test marker.
- **Web:** delete `web/src/account/TestPhonePanel.tsx`; remove the test-fallback branches
  and `phone_test_verified` type field from `PhoneVerification`, `phoneGate`, dashboard,
  API types, i18n (`phone_test_*`, `account_phone_test_verified`), styles and component
  tests. Keep the shared phone-required state based only on the server's verified phone.
  Remove `web/src/api.ts`'s test-phone call. Do not add a replacement test button.
- **Test-only phone setup:** delete the dedicated test-phone Playwright server/fixture and
  `web/e2e/test-phone.spec.ts`. Move the necessary setup into existing test-only layers:
  the Go e2e fake identity provider can seed a verified phone claim
  (`phone=verified`) for phone-gated flows; extend `web/e2e/firebase-mock.ts` to emulate a
  successful Firebase phone link/send/verify (or use the seeded provider claim where the
  UI's real send is not under test). Remove the `INSTEADLY_E2E_TEST_PHONE_FALLBACK` switch
  from `playwright.config.ts` and the fixture. No product route or UI exists to make tests
  pass.
- **Docs/evidence:** update `README.md`'s env table, `docs/identity.md`,
  `docs/runbooks/demo-deployment.md` and any guides that mention the fallback or the old
  migration set. Keep historical 6C evidence as history; add a 7B note that the fallback
  was removed.

### 4.2 Production session, Admin, cookie and OAuth-domain gates

- **Production config validation:** refuse production startup when
  `storage.provider != postgres` (with `postgres.dsn` required by the existing validation)
  and when `http.public_url` is missing or not an HTTPS origin. This is the existing
  Postgres `AuthStore` wiring, not a new adapter. Existing production-mode test fixtures
  that used local storage must be updated to assert the refusal or use an explicit
  Postgres test composition; do not weaken the gate for tests.
- **Firebase Admin / emulator:** keep the existing mandatory Admin SDK construction and
  the production refusal of `FIREBASE_AUTH_EMULATOR_HOST`. Make the production gate
  explicit that Admin credentials are available (the configured credentials file is
  readable, or ADC is deliberately in use on the host) and that Admin initialization
  failure aborts startup. Preserve the redacted summary
  `firebase.credentials_configured`; never print the path contents, email or key.
- **Secure cookie regression:** keep `secureCookies` tied to the HTTPS public origin; add
  a production-config HTTP test that exchange/register cookies are `Secure`, `HttpOnly`,
  `SameSite=Lax`, and that logout/revocation still clear them. No cookie-name or TTL change.
- **Authorized domains:** remain provider-console state. The production checks can only
  require a valid HTTPS public URL and configured Firebase auth domain; do **not** claim
  they prove Firebase authorized domains. Record the required live smoke (Google and
  email-action flows on the production host) and the owner action in §5.
- **Session durability proof:** add a Postgres-gated test that opens a real Postgres store
  (existing testcontainers harness), creates an account/session through the Firebase
  service or store, closes the store, opens a second store against the same DSN, and
  authenticates the same raw session (and confirms logout/revocation persists). Add the
  service/HTTP-layer variant if practical so the proof covers the encrypted-cookie →
  session-hash path, not only SQL. Add a local runbook drill that signs in against a
  local Postgres-backed instance, restarts the process, and verifies `/api/v1/auth/me`
  still returns the same user. A production restart drill is blocked until the owner
  supplies the production DSN; a local drill is test evidence only.
- **Production accounts:** keep the existing legal-version recording, export/deletion
  routes and revocation behavior; do not expand into 7E retention/export scope. Confirm
  deletion/revocation still work in the Postgres test and that no test marker or demo seed
  route exists in a production composition.

### 4.3 Demo/test account cleanup (blocked production operation)

- The production store must be a fresh Postgres store with the migration set including
  0013, not a copy of the local demo store. Do not migrate `./data`, demo credits, demo
  requests/appointments or the test phone marker.
- Before launch, after a backup and owner authorization, remove/disable the synthetic
  Firebase test identity (`ps.sborets+insteadly-phase6@gmail.com` or any additional test
  users listed in the evidence) and remove any remaining demo records. Use an audited
  operator runbook with a read-only pre-check, explicit account identifiers, backup and
  confirmation. This plan does not delete anything now and does not treat the owner's
  Google account as a test account.
- The cleanup is blocked on the production Postgres DSN, Firebase owner access and backup;
  it is not a feature-code substitute for a fresh store.

## 5. Exact owner actions (not performed here)

- **Apple:** in Apple Developer, create/update the Services ID for the production web app,
  enable Sign in with Apple, create the Sign in with Apple key, and record the Service ID,
  Team ID and Key ID. In the Apple Developer configuration, set the return URL to the
  Firebase Auth handler shown in the Firebase console (for the current project that is
  normally `https://<project>.firebaseapp.com/__/auth/handler`; use the console value). In
  Firebase Console → Authentication → Sign-in method → Apple, enable Apple and enter the
  Service ID, Team ID, Key ID and `.p8` private key. Only after a real Apple sign-in on
  `https://insteadly.org` succeeds, add `apple` to `INSTEADLY_AUTH_METHODS` and record
  evidence.
- **Phone/SMS:** enable Blaze billing on the Firebase project, enable the Phone provider,
  verify reCAPTCHA/authorized domains for the production host and confirm the SMS region
  covers the launch market. Send and verify one real SMS to an owner-controlled test
  number after the owner's approval. Only then add `phone` to `INSTEADLY_AUTH_METHODS`.
  Do not send SMS or claim success while billing is disabled.
- **Authorized domains:** in Firebase Console → Authentication → Settings → Authorized
  domains, add `insteadly.org` (and any other production hostname actually served), ensure
  the production Auth domain is the configured `INSTEADLY_FIREBASE_AUTH_DOMAIN`, and ensure
  the Google OAuth origins/redirect URIs in Google Cloud match the production host and the
  Firebase Auth handler. Verify with a real Google sign-in and an email-action link on the
  production origin. The repository cannot prove these console values.
- **Firebase Admin:** confirm the production service-account file is readable by the
  service unit and has the required Firebase Auth Admin permission; verify startup reflects
  it without logging secrets. Do not create a credential in this pass.
- **Postgres:** supply the production Postgres DSN, database/host arrangement and
  backup/restore readiness. Run migrations through 0013 on a fresh/non-demo database,
  confirm the applied set, then run the real restart-session drill. This is blocked today.
- **Cleanup authorization:** confirm the synthetic Firebase test account(s) may be deleted
  or disabled and authorize the demo-data cleanup after backup; do not use the owner's
  personal Google account as a production test account.

## 6. Tests and evidence

- **Go:** remove fallback tests and add production-gate tests: unknown stale env variable,
  removed endpoint/client field, provider-only phone sync and call gate, demo fixture phone
  via provider claim, migration 0013 data cleanup/drop, production refuses local storage
  and missing HTTPS public URL, emulator refused, Admin initialization required, secure
  cookie behavior. Run `go test ./...`, `go test -race -count=1 ./...`, `make verify`.
- **Postgres:** run the existing testcontainers suite with `make test-postgres`
  (`CGO_ENABLED=0 go test -tags postgres -count=1 ./...`): migration set
  `{1,2,4,...,13}`, marker cleanup, session round-trip and store reopen/restart. Run the
  local process restart drill and record exact commands/results; do not label it a
  production drill.
- **Web:** `cd web && npm run typecheck && npm test && npm run build`. Cover no fallback
  fields/UI/i18n strings, real phone send/verify path, Apple hidden when absent from
  `auth.methods`, Apple configuration error mapping retained, and phone-gated pages using
  only verified provider state.
- **Playwright:** `make build` then `cd web && npm run test:e2e`. Remove the dedicated
  test-phone project; extend the fake Firebase/Go fixture for a provider-verified phone and
  the real phone-link flow. Assert the default client config has no fallback field and no
  test-phone marker; keep sign-in, consent, account, deletion/export, mobile and a11y
  coverage.
- **Live evidence (only when owner inputs exist):** real email/password, Google, password
  reset and email verification on the production origin; real SMS; real Apple sign-in;
  production cookie/restart drill; authorized-domain confirmation. Record artifact/commit,
  environment, date, exact commands, redacted output and what is still blocked in
  `docs/evidence/phase7b/`. Do not claim Apple, SMS, Postgres-production or production
  restart success without observed results. Record the production startup refusal while
  the legal/Postgres/owner gates remain open.

## 7. Risks and mitigations

- **A demo or test workflow silently depends on the marker.** Replace it with a verified
  provider phone in the fake identity fixture; do not reintroduce a product fallback when
  the non-production demo loses its shortcut.
- **A stale host env variable stops startup.** That is the intended strict-env result.
  Remove `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` from the host service environment before
  deploying; do not suppress the unknown-variable check.
- **The Postgres production gate breaks production-mode test fixtures.** Update fixtures
  to assert the refusal or use a real Postgres test composition; never let tests bypass
  the gate by selecting local storage.
- **The drop migration destroys the only record of which phones were test-only.** The
  migration clears the test-only phone numbers before dropping the column. Take a backup
  first and review the row count; it is not a rollback-free change.
- **Manual method readiness can be wrong.** `auth.methods` can list a method that Firebase
  cannot complete. That is why 7B requires a live smoke before listing it and why no
  automatic provider-config probe is treated as approval. A wrong list is a release hold,
  not proof of readiness.
- **Production proof is unavailable.** A green local fixture, local Postgres drill or
  startup refusal is not production evidence. Keep the 7B exit gate open until the real
  Postgres, SMS and Apple owner actions and production-domain checks are observed.

## 8. PR split

The work is too large and too mixed in risk for one reviewable PR:

1. **PR 1 — remove the test-phone fallback and marker:** config/env, auth service/port,
   local/Postgres stores, migration 0013, HTTP/client config/UI/i18n, calls/demo wiring,
   test-fixture replacement, unit/Playwright migration and docs. No production enablement.
2. **PR 2 — production auth/session gates and evidence:** production Postgres and HTTPS
   cookie/Admin checks, Postgres session-restart test and local drill, Apple/phone/authorized
   domain readiness documentation and owner actions, cleanup runbook, 7B evidence. This
   depends on PR 1.

The production database migration, real SMS/Apple verification and demo-account cleanup
are operator actions after those PRs, not additional code PRs. They remain blocked as
listed above. The 7B exit gate is not met until the owner inputs arrive and the live
evidence is recorded; until then production startup must remain fail-closed and production
auth must not be enabled.
