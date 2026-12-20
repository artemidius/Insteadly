# Production auth readiness (Stage 7B)

**Status:** Stage 7B engineering (PR 1 fallback removal, PR 2 gates/tests/runbooks) is
implemented. Production auth is **not enabled**, no production credential was created,
and no provider/owner gate below is closed by this document. The authoritative plan is
[`docs/plans/7b-firebase-auth.md`](../plans/7b-firebase-auth.md); current blocked evidence
is in [`docs/evidence/phase7b/README.md`](../evidence/phase7b/README.md).

## Startup gates (fail-closed)

Production startup now refuses to start unless all of these hold. Do not weaken these
checks or route around them for tests; a development fixture may use the port directly,
but production code uses the same gate.

| Gate | Production requirement | Where enforced |
|---|---|---|
| Auth mode | `INSTEADLY_AUTH_MODE=firebase` (off/cookie refused) | config + composition |
| Durable sessions | `INSTEADLY_STORAGE_PROVIDER=postgres` and a non-empty `INSTEADLY_POSTGRES_DSN` | config + composition |
| Secure origin | `INSTEADLY_HTTP_PUBLIC_URL` is an `https://` origin (not empty, no path/query/credentials) | config + composition |
| Firebase browser config | project id, public API key, auth domain, app id and at least one method | config + composition |
| Firebase emulator | `FIREBASE_AUTH_EMULATOR_HOST` refused | config + composition |
| Firebase Admin | configured credentials file must be readable; empty means ADC; Admin initialization must succeed or startup aborts | composition |
| Session cookies | `Secure`, `HttpOnly`, `SameSite=Lax`; logout/revocation clears them; no name/TTL change | HTTP auth |
| Legal gate | reviewed legal identity and required legal versions; shipped provisional content still refuses production | composition |
| Legacy identities | zero legacy password-hash users | composition |

The startup log summary keeps the redacted `firebase.credentials_configured` flag and
never prints the credentials file, contents, service-account email or key. The mandatory
Admin SDK initialization still aborts startup when credentials/ADC are unavailable.

These gates do not prove provider-console state. Authorized domains, Apple, phone
billing/SMS region and Google OAuth origins remain owner-verified external state.

## Owner readiness matrix

| Input | State before production auth | Evidence needed |
|---|---|---|
| Firebase web config + Admin credentials | Host may have a project/config, but this pass created and printed nothing. `firebase.credentials_configured`/Admin initialization must be checked by the owner. | Startup log shows `auth.mode=firebase`, environment `production`, `storage.provider=postgres`, `firebase.credentials_configured=true` (or deliberate ADC) and no secret values. |
| Reviewed legal identity and legal versions | **Blocked** — shipped pages/identity are provisional | Owner/counsel-approved content and `legal.ready=true`; production legal gate passes. |
| Production Postgres DSN, database and backup | **Blocked** — no production DSN/host arrangement was supplied | Fresh non-demo Postgres database, backup/restore readiness, migrations through `0018` (47 tables; baseline 1–16/44 before the owner-authorized window), restart drill. See [production-migration.md](production-migration.md) and [backup-restore.md](backup-restore.md). |
| Google / email/password on the production origin | Partially configured; production-origin smoke not recorded | Real sign-in and email-action smoke on `https://insteadly.org`. |
| Authorized domains / Google OAuth origins | **Unverified** | Firebase Authentication → Settings → Authorized domains and Google Cloud OAuth origins/redirect URIs match the production host/auth domain; confirm with real Google sign-in and an email-action link. |
| Apple | **Blocked** — Apple provider configuration missing | Apple Developer Service ID/key/team + Firebase Apple provider, then a real Apple sign-in; production config currently refuses `apple`, so adding it also requires an intentional code change. |
| Phone/SMS | **Blocked** — Firebase billing disabled (`BILLING_NOT_ENABLED`) | Blaze billing, Phone provider, reCAPTCHA/authorized domains and launch-market SMS region; one owner-approved real SMS send/verify; production config currently refuses `phone`, so adding it also requires an intentional code change. The temporary checkout launch does not require phone verification. |
| Demo/test identity cleanup | **Blocked** — owner authorization/backup absent | Run [demo-test-account-cleanup.md](demo-test-account-cleanup.md) with approval. |

## Exact owner actions (not performed here)

- **Apple:** in Apple Developer, create/update the Services ID for the production web
  app, enable Sign in with Apple, create the key and record Service ID, Team ID and Key
  ID. Set the Apple return URL to the Firebase Auth handler shown in the Firebase
  console (`https://<project>.firebaseapp.com/__/auth/handler`; use the console value).
  In Firebase Authentication → Sign-in method → Apple, enable Apple and enter the Service
  ID, Team ID, Key ID and `.p8` key. Add `apple` to `INSTEADLY_AUTH_METHODS` only after a
  real Apple sign-in on the production origin succeeds; production config currently
  refuses `apple`, so that also requires an intentional code change.
- **Phone/SMS:** enable Blaze billing, enable the Phone provider, verify
  reCAPTCHA/authorized domains for the production host and confirm the SMS region covers
  the launch market. Send and verify one real SMS to an owner-controlled number after
  approval. Add `phone` to `INSTEADLY_AUTH_METHODS` only after that observed success and an intentional code change (production config currently refuses `phone`/`apple`).
- **Authorized domains:** in Firebase Authentication → Settings → Authorized domains,
  add `insteadly.org` (and any other production hostname actually served), ensure the
  production Auth domain is `INSTEADLY_FIREBASE_AUTH_DOMAIN`, and make Google Cloud OAuth
  origins/redirect URIs match the production host and Firebase Auth handler. Verify with
  real Google sign-in and an email-action link on the production origin.
- **Firebase Admin:** confirm the production service-account file is readable by the
  service unit and has the required Firebase Auth Admin permission; verify startup
  reports it without logging secrets. Do not create a credential in this pass.
- **Postgres:** supply the production DSN/database/host arrangement and backup/restore
  readiness. Run the controlled migration path in
  [production-migration.md](production-migration.md) (baseline 1–16/44; compiled target
  1–18/47) with a verified encrypted/off-site backup, confirm the exact applied set and
  table count, then run the production restart drill. Do not use the demo service to
  migrate or point old demo data at `insteadly_prod`; the demo mode selector is retired in
  the 7F PR2 code.
- **Cleanup authorization:** confirm the synthetic Firebase test identity may be deleted
  or disabled and authorize demo-data cleanup after backup. Do not treat the owner's
  Google account as a test account.

## Cutover order (after the owner inputs exist)

1. Close the legal and owner approvals; never enable auth while the legal gate refuses.
2. Create the fresh production Postgres store, take the backup, apply migrations through
   `0013`, and configure the production DSN.
3. Deploy with `INSTEADLY_ENVIRONMENT=production`, `auth.methods` limited to methods that
   passed a live smoke, the production `https://` public origin, Postgres, Firebase Admin
   credentials/ADC, and no emulator host. Remove the old
   `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` variable: strict config rejects it.
4. Verify startup refuses any missing gate and, once complete, logs the sanitized
   production summary. Confirm `/api/v1/public/client-config` is `available=true` and
   `legal.ready=true`.
5. Perform the real sign-in/action smokes (email/password, Google, password reset, email
   verification, phone if approved, Apple if approved), the account/session restart
   check, logout, export and deletion boundary. Record redacted commands/results in
   `docs/evidence/phase7b/`; do not record cookies, tokens, secrets or personal data.
6. Complete [demo-test-account-cleanup.md](demo-test-account-cleanup.md) only after
   authorization and backup, then record the post-check.

## Explicitly not claimed

No production auth was enabled, no production DSN or credential was created or printed,
no SMS was sent, no Apple configuration was invented, no production migration was run,
and no demo/test account was deleted. The automated Postgres session tests and the local
drill in [session-restart-drill.md](session-restart-drill.md) are test evidence only.
