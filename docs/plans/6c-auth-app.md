# Stage 6C — Real Firebase auth, authenticated shell and personal dashboard

**Status:** planned (not started) · 2026-12-19
**Base:** `main` after 6B merges (planning base `112fe14`) · branch `phase6/auth-app`
**Scope source:** `docs/plans/mvp-phase6.md` §0, §4, §5.1, §5.2; consumes the contract in
`docs/plans/6b-design-public.md`.
**Out of scope:** Stripe/pack pricing and credit checkout work (6D); mock directory, calls,
transcripts, outcomes and appointments (6E); notification/Resend delivery (6F); final legal
text, real directory, telephony and live payments.

This stage makes Firebase the real customer identity and replaces the legacy order landing
with a shell and dashboard that 6D/6E/6F build on. It does not create data shown on the
dashboard: every section reads an existing owner-scoped API and renders honest
loading/empty/error states until later stages seed the content.

**Dependency:** do not start until 6B has merged the shared design system and the reviewed
provisional legal pages. Consume the classes/tokens documented after merge (the `ds-*`
component vocabulary, `docs/design/design-system.md`); do not add a second token sheet, a
CSS framework or copies of public-site layout rules. The 6B legal gate must be live before
any auth screen can become usable; do not fake "reviewed" documents.

## 1. Verified inputs and blockers

| Input | Verified state | Consequence for this plan |
|---|---|---|
| Firebase project | `insteadly-2b9ad`; Email/Password and Google IDPs enabled; authorized domains include `Insteadly.org`. | Email/password and Google are expected to work end-to-end; verify with real accounts on the live domain. |
| Apple | IDP enabled but reports client ID `Insteadly.org` and an empty appleSignInConfig; no Apple key/team/service-ID details. | Apple cannot complete. Do not invent credentials. Keep the client path ready, surface a method-specific error (for example from `auth/operation-not-allowed`/provider configuration failures) and report the exact live error. While blocked, the owner may omit `apple` from `INSTEADLY_AUTH_METHODS` so the live UI does not advertise a broken button; record that choice. |
| Phone | IDP enabled, SMS region `AT` allowed; `sendVerificationCode` returns `BILLING_NOT_ENABLED` because Firebase billing is disabled. | The real Firebase phone path stays, but live phone verification is blocked. This stage ships the config-gated test-only fallback below and reports the billing blocker; a local test pass cannot be presented as live phone verification. |
| Admin SDK | Credentials provisioned at `/etc/insteadly/firebase-adminsdk.json`; the service account has `firebaseauth.admin`. | Wire the host path through `INSTEADLY_FIREBASE_CREDENTIALS_FILE`; verify `firebase.credentials_configured=true` in startup logs; never commit or print the file. |
| Legal | 6B supplies provisional reviewed documents under identity `Dohn Doe, Foobar GmbH`. | Auth becomes usable only once `RequiredLegalDocuments` returns the published set. Keep the fail-closed gate and record document versions; do not describe provisional documents as final compliance. |
| Live host | Currently `INSTEADLY_ENVIRONMENT=development`, `INSTEADLY_AUTH_MODE=off`, no Firebase Admin credentials. | 6C switches the live host to `auth.mode=firebase` with the provisioned credentials. Keep the production-mode startup gate tested separately; see §3.1 for the environment-label sequencing. |

## 2. What already exists (do not rebuild it)

- Go has a working Firebase identity stack: `internal/core/auth/firebase.go` (exchange,
  opaque app sessions, legal acceptances, identity sync, deletion/export re-authentication)
  and the HTTP handlers in `internal/httpapi/identity.go`/`auth.go`. `/api/v1/auth/me`,
  `/api/v1/auth/firebase/exchange`, consents, account deletion, export, verified-phone
  middleware and the scheduler's phone check are already implemented and tested.
- The SPA already has a Firebase SDK wrapper (`web/src/auth/firebase.ts`), auth/providers,
  legal consent pages, account delete/export, and owner-scoped route guards. It has **no
  app shell**, no password-reset UI and no email-verification UI. `/app/` renders
  `dashboard/Dashboard.tsx`, which is the legacy `OrderForm`/`OrderList`/`OrderDetail` UI.
- The customer pages each render their own topbar/back links and their own `<main>`; the
  legacy `/app/support` route is the staff/operator audited-support tool and is a dead end
  for a normal customer.
- Firebase tokens are in memory only; the durable session is the HttpOnly cookie. Keep that.
- Identity sync replaces phone state from Firebase claims, and an absent phone clears a
  previously verified phone. The test-phone fallback therefore cannot just write the real
  `phone_verified` field: the next sign-in would erase it.
- Existing verification: Vitest/RTL component tests, Go identity/config/HTTP tests, and
  the Playwright account fixture (fake Firebase network + fake Go provider) in
  `web/e2e/account-auth.spec.ts`. Extend these rather than building a parallel test stack.

## 3. Authentication

### 3.1 Configuration and live rollout

- Production-ready auth configuration: `auth.mode=firebase`, the public
  `INSTEADLY_FIREBASE_*` web values, `INSTEADLY_AUTH_METHODS` (password, google, apple when
  usable, phone for verification), and the host credentials file. `auth.mode=off` and the
  legacy cookie UI are not customer paths; production config validation already refuses
  them.
- Legal must be ready in production: the startup gate already requires
  `RequiredLegalDocuments` to succeed and zero legacy password users. Verify these on the
  production-config run rather than bypassing them.
- The host currently runs `INSTEADLY_ENVIRONMENT=development`; production mode refuses
  test-mode call packs and Stage 5 notifications/support. Do not flip the live environment
  flag in a way that silently breaks the existing test-mode checkout CTA before 6D/6F;
  either keep the live label at development while running the production-mode gate in
  verification, or coordinate the label change with 6D/6F and record exactly what is live.
  In all cases auth is Firebase mode, legal is enforced at exchange/client, and the account
  UI must never show an auth-off fallback in production.
- Deployment inputs: set the credentials path, public Firebase web config and methods on
  the host service environment. Do not commit the service-account JSON, API secrets or
  host paths containing secrets. The Firebase API key is a public browser identifier but
  should still come from deployment config, not the repository.

### 3.2 Sign-in, sign-up, providers and errors

- Restyle the existing Firebase sign-in/sign-up forms into a shared auth layout using the
  design-system components: brand header, one H1, accessible error region, busy/disabled
  states, provider buttons, legal links and a clear link back to the public site. No app
  shell on auth/consent screens.
- Keep the existing server exchange: Firebase ID token → server verifies claims → legal
  versions checked → opaque cookie session. Keep the `return` allowlist and the
  popup-closed / invalid-credential / account-conflict / consent-required handling.
- Add error mappings for the missing provider cases: popup blocked, unauthorized domain,
  account exists with a different provider, Apple configuration failures, and phone
  billing/phone-unavailable failures. Show reviewed messages and keep provider-internal
  details out of the UI. The Apple configuration path must not look like a generic network
  failure.
- Add a clearly labelled "Forgot password?" sign-in action opening a new
  `/app/forgot-password` route. Call Firebase `sendPasswordResetEmail`; show the same
  success message whether or not the address exists (no account enumeration); use a
  same-origin continue URL back to sign-in; map rate-limit/network errors. No server
  password-reset endpoint is needed in Firebase mode; the existing Go password-login
  endpoints stay legacy-only/404 in Firebase mode.

### 3.3 Email verification

- Password sign-up sends Firebase's verification email (`sendEmailVerification`, with a
  same-origin continue URL) after the account is created; the account is not silently
  dropped if sending fails, and the user gets a resend action.
- Add `/app/verify-email` (auth layout) with resend and "I've verified — refresh" actions.
  Refresh re-reads the Firebase user and calls the existing `identitySync` with a fresh ID
  token so the server's `email_verified` becomes authoritative. Because Firebase users are
  in memory, resend/refresh after a reload reuses `ReauthPanel` to reauthenticate.
- Unverified password accounts are routed to this page after sign-up/sign-in and unverified
  accounts see a persistent "Verify your email" banner in the shell. They may continue to
  the app: this stage does not add a new server-side email-verified gate. The existing
  server-side requirement for verified email before outbound notification email remains
  (used by 6F).
- Do not store ID/refresh tokens to make resends survive reloads; keep the current
  in-memory model and the existing token-persistence regression tests.

### 3.4 Legal consent gating

- Keep the server-enforced consent rule at session creation: sign-up checkboxes collect the
  current required versions, sign-in routes `consent_required` to `/app/consent`, and the
  exchange records server-owned versions/dates. Never bypass the gate when 6B legal content
  is unavailable; auth screens show the legal-unavailable state instead.
- Carry the consent flow into the new auth design using the same checkboxes, version,
  effective-date and document-link components. Preserve the pending-identity flow and the
  allowlisted return path.
- For signed-in users whose accepted versions go stale, keep the current "accept current
  versions" action in Account/Privacy and show the current/accepted versions there. The
  hard gate remains session creation/exchange; do not add a new per-request legal
  middleware in this stage.

### 3.5 Test-only phone-verification fallback (required decision)

This exists only because Firebase billing is disabled and the existing test-mode checkout
still requires a verified phone. It is deliberately isolated and must never become a
production verification method.

- **Config:** add `Auth.TestPhoneFallback` from
  `INSTEADLY_AUTH_TEST_PHONE_FALLBACK`, default false. `validateAuth` refuses true when
  `environment=production`; it is meaningful only with `auth.mode=firebase` and the phone
  method advertised. Startup logs a warning when enabled. The public client config exposes
  `auth.test_phone_fallback` only when enabled; `Summary`/docs show the flag (not secrets).
- **Client:** `PhoneVerification` keeps the real `linkWithPhoneNumber`/reCAPTCHA/SMS path
  exactly as it is. When the real send fails with the provider's billing/phone error, show
  the actual limitation (including the billing signal when present) and, only when
  configured, a visually separate "Test mode — no SMS is sent" panel with an explicit
  "Verify test phone without SMS" action. Never auto-substitute; the real path stays
  visible and default. The account/UI phone gates use a shared helper that treats a
  test-verified phone as satisfied only while the flag is enabled.
- **API:** `POST /api/v1/account/test-phone-verification` (account session, strict JSON,
  E.164 phone) returns 404 unless the flag is enabled and auth mode is Firebase; it calls
  an isolated service method (`internal/core/auth/testphone.go`) that records the phone and
  a **separate** `test_phone_verified_at` marker. The real provider-owned
  `phone_verified_at` is never set by this path. Expose the marker read-only as
  `phone_test_verified` to the client.
- **Persistence:** a normal Firebase sign-in would clear a transient phone override.
  Add the marker to user persistence (local JSON record, additive Postgres migration
  `0012_*`, scan/update/delete paths). A Firebase sync with no provider phone preserves the
  marker/phone; a real provider phone replaces it; account deletion clears it. The marker
  is ignored unless the flag is enabled, so turning the flag off makes test verification
  inert.
- **Gate:** `RequireVerifiedPhone` accepts real provider verification, or the test marker
  only while the flag is enabled and the environment is non-production. The background
  call runner's real-call check continues to require the real `PhoneVerified` state, so a
  test-verified account can complete test-mode checkout/customer setup but can never
  authorize a real call.
- **Removal:** delete the endpoint/service method/UI block/config flag/client field and the
  additive column in a follow-up. With the flag off there is no registered behavior, no
  client exposure and no production path.

### 3.6 Session, sign-out and security

- Keep the HttpOnly session cookie as the durable session; bootstrap through `/api/v1/auth/me`
  and keep session TTL/cookie behavior unchanged. On a 401 `unauthorized` from an
  authenticated API, notify AuthProvider so route guards clear the stale user and redirect
  to sign-in with the current return path; do not treat `reauth_required` or
  `identity_token_invalid` as an ordinary session expiry.
- Sign-out from the shell account menu calls the server logout (revokes the opaque session),
  signs out Firebase and clears pending identity, then lands on sign-in. Keep existing
  regression tests that no Firebase token reaches localStorage/sessionStorage.
- Preserve the existing reauth-required flows for account deletion and export. Keep all
  owner-scoped API calls; the dashboard/shell must not fetch staff-support endpoints.

## 4. Authenticated app shell

- New shell components under `web/src/shell/`: brand link, primary navigation, account menu
  (account email, Account, Privacy & data, Sign out), Help link, responsive mobile
  navigation, and a shared `PageHeader`. The shell owns the single `<main id="main">` and
  skip link; pages stop rendering their own `<main>` and duplicate topbar navigation.
- Navigation: Overview (`/app/`), Find a practice (`/app/search`), Call cards
  (`/app/call-cards`), Requests (`/app/requests`), Credits (`/app/credits`), Appointments
  (`/app/appointments`), Notifications (`/app/notifications`); account menu also reaches
  `/app/account` and `/app/privacy`; Help links to the reviewed public `/<locale>/help`
  page. Every customer route must be reachable from the shell (including the account menu),
  not only by URL.
- **Do not add a Support nav item.** `/app/support` is the staff/operator tool and dead-ends
  for customers; leave it as a direct, non-navigation route (outside the customer shell or
  visibly staff-only) and do not put it in the account menu. Use the public Help/contact
  path instead. Do not add links to data that only 6E/6F will supply unless the destination
  is a usable empty/loading/error state in this pass.
- Layout/a11y: one H1 per page through `PageHeader`, focus moves to the route heading,
  `aria-current` on the active item, keyboard-operable mobile nav and account menu (Escape
  closes, focus returns), visible focus, logical CSS properties, no nested landmarks, no
  horizontal overflow at 320/390px. Reuse design-system buttons/cards/notices rather than
  duplicating styles.
- Retire the legacy landing in the Firebase customer flow: `/app/` is the new dashboard and
  `/dashboard*`/`/orders*` redirect to `/app/`. Delete the old order form/list/detail UI
  and its tests from the SPA; the Go order API remains for compatibility. The old
  cookie-mode SPA login/register/order screens are not part of the Firebase customer app;
  keep the server-side cookie mode only for its existing tests/tooling and update docs to
  point local work at Firebase/fakes. `auth.mode=off`/legacy states must remain explicit
  fail-closed screens, never silently render the customer app.

## 5. Personal dashboard (`/app/`)

- Build from existing APIs only: `creditBalance`, `creditPurchases`, `listCallRequests`,
  `appointments`, `notifications`, `listCallCards` as needed. No new dashboard endpoint and
  no mock/sample rows in this stage. Fetch independently so one failure does not blank the
  page; each section has loading, empty, error-with-retry and populated states.
- Content: greeting/identity (email, verification prompt), available credit total and
  nearest lot expiry, purchase history, active requests/calls with status, recent outcomes
  linking to the request detail/transcript, next upcoming appointment, recent unread
  notifications, and account/privacy status links. Primary actions: Find a practice, New
  call card, Buy credits. Phone-gated sections show a clear "verify your phone" action and
  link to Account instead of an API 403.
- Do not recreate order tables or checkout in this stage. The credits/purchases UI is 6D's
  existing page; 6E's seeded requests/appointments and 6F's notifications must appear here
  by simply changing API data.

## 6. Account, privacy and existing pages

- Split the existing Account page into `/app/account` (email and verification state,
  resend/verify link, phone verification via real + gated test path, locale, sign-out) and
  `/app/privacy` (current/accepted legal versions with re-accept, data export, deletion,
  and links to the public privacy/cookies/terms/imprint/subprocessors pages). Reuse the
  existing reauth panels and API calls; keep deletion/export confirmation and error
  handling. Both pages are linked from the shell.
- Wrap Search, call cards, requests, credits, appointments and notifications in the shell.
  Remove their page-local topbars/back navigation, duplicated `<main>` elements and
  route-specific "back to app" links; keep their flow logic and APIs unchanged. Replace
  headings with the shared `PageHeader` so the shell has one consistent page title and
  focus target. Do not restyle staff support as a customer feature.

## 7. Tests

- **Go** (`make verify`, plus `go test -race -count=1 ./...` and Postgres tests where
  available): config parsing and the production refusal of the test-phone flag; client
  config exposure only when enabled; endpoint 404/disabled versus session/valid-phone
  success; marker persistence across a sign-in sync, real-phone replacement and deletion;
  `RequireVerifiedPhone` behavior with the flag on/off and real-call safety; legal gates
  unchanged. Exercise the production-mode startup config including legal readiness and
  zero legacy users.
- **Vitest/RTL** (`cd web && npm run typecheck && npm test && npm run build`): auth error
  mapping (password reset, verification, Apple/phone/blocked popup/unauthorized domain),
  forgot-password generic success, verify-email resend/refresh/reauth/skip, phone fallback
  visibility/label/real-path retention, session-expiry handling, sign-out, shell nav route
  coverage (no Support), legacy redirects, one-H1/focus behavior, dashboard
  loading/empty/partial-error/populated states and phone gating, and the Account/Privacy
  split. Keep the token-persistence and consent tests.
- **Playwright** (`make build` then `cd web && npm run test:e2e`): extend the fake Firebase
  network fixture for `accounts:sendOobCode` (verification/reset) and assert the flows;
  sign-in/sign-up/consent to the new dashboard; seeded-session shell navigation to every
  customer route; account menu sign-out; mobile navigation, keyboard/Escape, axe with no
  serious/critical violations, no horizontal overflow; Help hover/link to the public page
  and absence of Support. Exercise the test-phone flag only in a dedicated fixture/config,
  never the live/default fixture. Keep the existing account/credential/token-persistence
  assertions.
- **Browser/live evidence:** real email/password sign-up and sign-in, verification email,
  password reset, consent recorded, reload/session persistence and sign-out; Google
  sign-in with an owner-approved real account; Apple attempt with the exact error; phone
  real-send attempt with `BILLING_NOT_ENABLED` and the fallback only in a local/test
  process. Capture desktop (1440px) and mobile (390px/320px) screenshots for dashboard,
  sign-in, sign-up, account and privacy, inspect console/network, and record commands and
  results in `docs/evidence/phase6c/`. Do not claim Apple or live phone success.
- Update existing tests that assert the old `/app/` "Insteadly"/order headings, topbar
  links, cookie-mode auth screens and Account layout; keep structural guarantees (one H1,
  legal gate, owner scoping, no token persistence, no staff-support customer links)
  stronger rather than weaker.

## 8. Likely files

- `web/src/App.tsx`, `router.tsx`, `styles.css`, `types.ts`, `api.ts`, `i18n/index.tsx`.
- `web/src/auth/*` (firebase helpers/error mapping, FirebaseSignIn/SignUp, consent,
  reauth, new ForgotPassword/VerifyEmail/AuthLayout), removal of legacy cookie UI if the
  Firebase-only customer flow is adopted.
- New `web/src/shell/*` and `web/src/dashboard/*`; `web/src/account/*` split plus
  `web/src/account/PrivacyPage.tsx` and the isolated test-phone component.
- Existing pages moved under the shell: `directory/SearchPage.tsx`,
  `callcards/*Page.tsx`, `requests/*Page.tsx`, `credits/CreditsPage.tsx`,
  `appointments/AppointmentsPage.tsx`, `notifications/NotificationsPage.tsx`; remove the
  legacy `dashboard/Dashboard.tsx`/`orders/*` UI and their tests.
- Go: `internal/core/config/{config,env}.go` + tests; `internal/core/auth/firebase.go`
  (plus isolated `testphone.go`) + tests; identity store port and local/Postgres
  implementations + additive migration; `internal/httpapi/{identity,auth,server}.go` and
  tests; `internal/app` wiring/validations if the flag is passed to the service.
- Docs/tests: `web/e2e/{account-auth,visual-evidence,accessibility,mobile-rtl}.spec.ts` and
  support constants, `docs/identity.md`, `docs/api.md`, README environment table,
  `docs/runbooks/demo-deployment.md`, `docs/evidence/phase6c/*`, `PROGRESS.md`,
  `docs/plans/README.md` status.

## 9. Risks and mitigations

- **Phone fallback becomes a launch bypass.** Refuse it in production at config
  validation, keep the real path visible, keep the marker separate from provider
  verification, never let it authorize real calls, and verify with tests that disabling the
  flag makes it inert. Report the billing blocker rather than presenting the fallback as
  live verification.
- **Apple silently looks broken.** Do not invent credentials; map the failure to a clear
  method-specific message, record the exact live error, and let the owner decide whether to
  hide the method until configured. Do not claim Apple works.
- **Phone sync erases a transient fallback.** The dedicated marker is preserved across
  sign-in and cleared on real verification/deletion; otherwise test-mode checkout would
  fail again on every sign-in.
- **6B design drift / unstyled app.** Consume the merged shared sheet/classes only; rerun
  the visual/a11y evidence after 6B lands. Do not recreate public-site chrome in the SPA.
- **Legal gate weakened to make the demo work.** Keep 6B legal readiness required and keep
  the server exchange gate; never flip reviewed flags. Placeholder legal remains
  provisional.
- **Shell hides dead ends.** Support remains direct-route only; screens that only become
  useful after 6E/6F show honest empty states and are linked only when usable. The
  dashboard is data-driven so later stages need no navigation redesign.
- **Legacy removal breaks local workflows.** Keep the server cookie/off modes and their
  tests; the Firebase/fake setup becomes the local customer path. Update docs and tests in
  the same change, not by silently 404ing.
- **Owner/ops sequencing with 6D/6F.** Production mode currently refuses test-mode packs
  and notifications/support; coordinate the environment-label cutover and do not leave the
  live test checkout CTA broken while enabling auth.

## 10. Exit criteria and evidence

- 6B design system/legal pages merged and live; Firebase Admin credentials configured; auth
  mode Firebase and legal gate enforced; production-mode startup verification recorded.
- Live email/password and Google sign-in work on the live domain; password reset and email
  verification are exercised with real accounts; consent versions are recorded; session
  reload, sign-out, account and privacy pages work. Apple and phone live blockers are
  reported with exact errors; live phone verification is not claimed while billing is
  disabled (enabling Firebase billing remains the owner action).
- The shell reaches every customer app route; `/app/` is the new dashboard; `/dashboard`
  and `/orders` redirect; Support is absent from customer navigation; legacy order UI is
  gone from the customer flow. No Stripe/mock-data work is claimed here.
- All Go/web/e2e tests and the browser/visual evidence recorded in `docs/evidence/phase6c/`
  pass, with any skipped checks and their reasons stated. `PROGRESS.md`, the plans status
  row and the auth/deployment docs reflect the actual live state and remaining blockers.
