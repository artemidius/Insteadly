# Phase 7B — production auth gates, Postgres session durability and blocked-state evidence

**Branch:** `phase7/firebase-auth-gates` · **Base:** `origin/main` `d8b96a2` (PR 1 merged) · **Implementation commit:** `b9c9520` (this evidence file is a follow-up commit)
**Date:** 2026-12-19 (Europe/Vienna)
**Environment:** local development/test only. **No production auth was enabled, no host
was deployed, no production credential was created or printed, no SMS was sent, no Apple
configuration was invented, no production database migration ran and no demo/test account
was deleted.**

This pass implements PR 2 of [`docs/plans/7b-firebase-auth.md`](../../plans/7b-firebase-auth.md):
the production Postgres/HTTPS startup gates, production Firebase Admin/emulator checks,
secure-cookie regression coverage, Postgres session-restart tests, owner readiness,
cleanup runbook and local session drill. The 7B exit gate remains open.

## Commands and results

`make` on this machine is affected by the broken Xcode shim (`make: error: xcodebuild ...
-find make`). The Makefile targets were run through
`/Library/Developer/CommandLineTools/usr/bin/make`; the underlying commands are unchanged.

| Command | Result |
|---|---|
| `gofmt -l .` | **clean** |
| `go vet ./...` | **PASS** |
| `/Library/Developer/CommandLineTools/usr/bin/make check-deps` | **PASS** — `OK: core imports no adapters` |
| `go test ./... -count=1` | **PASS** — full Go suite after the PR 2 code/docs changes |
| `go test -race -count=1 ./...` | **PASS** — via `make verify` |
| `/Library/Developer/CommandLineTools/usr/bin/make verify` | **PASS** — gofmt/vet/check-deps, race Go suite, `build-go` |
| `/Library/Developer/CommandLineTools/usr/bin/make test-postgres` | **PASS** — Docker/testcontainers `postgres:16-alpine`; all tagged packages green |
| `CGO_ENABLED=0 go test -tags postgres -count=1 -run '^TestFirebaseSessionSurvivesStoreReopen$' -v ./internal/adapters/storage/postgres` | **PASS** |
| `CGO_ENABLED=0 go test -tags postgres -count=1 -run '^TestPostgresSessionSurvivesHandlerRestart$' -v ./internal/httpapi` | **PASS** |
| `go test ./internal/httpapi -run 'TestSecureCookieWhenPublicURLIsHTTPS|TestProductionHTTPSExchangeCookieAndLogout' -count=1 -v` | **PASS** — `Secure`, `HttpOnly`, `SameSite=Lax`; logout clears |
| Local process-restart drill per [session-restart-drill.md](../../runbooks/session-restart-drill.md) | **PASS** — local Postgres container + test HTTP process; exchange `200`, same `/api/v1/auth/me` user after process restart, logout `204`, `/api/v1/auth/me` `401` after another restart |
| `go test ./internal/app ./internal/core/config -run 'TestProductionAppRefusesLocalStorageAndMissingHTTPSOrigin|TestProductionRequiresPostgresSessionsAndHTTPSOrigin|TestProductionFirebaseAdminCredentialsGate|TestProductionRequiresFirebaseAndRejectsEmulator|TestProductionAppFailsClosedOnProvisionalLegalContent' -count=1 -v` | **PASS** — production startup refusal evidence below |

Web/Playwright tests were not rerun: PR 2 changes no web source, Playwright spec, fixture
or bundle. The browser-facing PR 1 fallback removal was verified in PR 1; no production
browser smoke is claimed here.

## Production startup refusal (current blocked state)

The production gates now refuse local storage, a missing/insecure public origin, the
emulator and an unreadable configured Admin credentials file. In the normal suite the
production legal gate is exercised directly because a production composition now also
requires Postgres; the shipped provisional legal content still refuses production.

Observed focused test output (synthetic values only). The registration-field names in
this captured output predate the owner decision of 2026-12-20, which removed those fields
from the public site and production gate; the legal pages still refuse production. See
[docs/evidence/phase7a/README.md](../phase7a/README.md).

```text
=== RUN   TestProductionAppFailsClosedOnProvisionalLegalContent
    identity_test.go:117: production startup refused: production legal gate: legal identity incomplete: vat_number (missing), tax_code (missing), rea_number (missing), registration_court (missing), share_capital (missing), pec (missing), legal_representative (missing); en/call-consent: provisional; en/call-transcript-consent: provisional; en/cookies: provisional; en/health-data-consent: provisional; en/imprint: provisional; en/privacy: provisional; en/refund-and-withdrawal: provisional; en/subprocessors: provisional; en/terms: provisional; account-creation required set en/privacy: provisional; account-creation required set en/terms: provisional; call-consent required set en/call-consent: provisional; call-consent required set en/health-data-consent: provisional; call-consent required set en/call-transcript-consent: provisional
--- PASS: TestProductionAppFailsClosedOnProvisionalLegalContent
=== RUN   TestProductionAppRefusesLocalStorageAndMissingHTTPSOrigin
    identity_test.go:137: production startup refused: config: production requires storage.provider=postgres (durable sessions)
    identity_test.go:147: production startup refused: config: production requires http.public_url with an https origin (secure cookies)
--- PASS: TestProductionAppRefusesLocalStorageAndMissingHTTPSOrigin
=== RUN   TestProductionFirebaseAdminCredentialsGate
--- PASS: TestProductionFirebaseAdminCredentialsGate
PASS
=== RUN   TestProductionRequiresPostgresSessionsAndHTTPSOrigin
    config_test.go:923: production local-storage startup refused: config: production requires storage.provider=postgres (durable sessions)
    config_test.go:933: production missing HTTPS startup refused: config: production requires http.public_url with an https origin (secure cookies)
--- PASS: TestProductionRequiresPostgresSessionsAndHTTPSOrigin
=== RUN   TestProductionRequiresFirebaseAndRejectsEmulator
--- PASS: TestProductionRequiresFirebaseAndRejectsEmulator
PASS
```

The expected production refusal is intentional while the legal/owner/postgres gates remain
open. No production startup success is claimed.

## Local process restart drill result

Runnable commands are in [session-restart-drill.md](../../runbooks/session-restart-drill.md).
The local drill used a disposable `postgres:16-alpine` container on loopback, a local test
HTTP process (test-only fixture identity/legal providers and an `http://` origin), and
restarted that process twice. Synthetic values only; no production data or credential:

```text
exchange: {"user":{"id":"ecdc4bc71577fa4b4b12faf4a9afc2f0","email":"alice@example.test","email_verified":true,"phone_verified":false,...},"created":true}
me-before-restart: same user id ecdc4bc71577fa4b4b12faf4a9afc2f0
me-after-restart:  same user id ecdc4bc71577fa4b4b12faf4a9afc2f0
logout-status: 204
me-after-logout-restart: 401
```

The drill server is intentionally test-only (build tag `postgres`, skipped unless
`INSTEADLY_POSTGRES_DRILL=1`) and is not a production server. This is local test evidence,
not a production restart drill.

## What PR 2 added

- **Production gates:** `Config.ValidateProductionGates()` (called by `Config.Validate`
  and `app.New`) requires `storage.provider=postgres` with a DSN and an `https://`
  `http.public_url` in production.
- **Firebase Admin:** production requires a readable configured Admin credentials file (or
  deliberate ADC), refuses `FIREBASE_AUTH_EMULATOR_HOST`, and keeps the mandatory Admin
  initialization; initialization failure aborts startup. The redacted summary keeps
  `firebase.credentials_configured` and never prints the path/contents/key.
- **Secure cookies:** exchange/register/logout tests assert `Secure`, `HttpOnly`,
  `SameSite=Lax` and clearing on logout; cookie name/TTL unchanged.
- **Durable sessions:** `TestFirebaseSessionSurvivesStoreReopen` (service + store reopen)
  and `TestPostgresSessionSurvivesHandlerRestart` (HTTP exchange, handler/store teardown,
  `/api/v1/auth/me` with the same cookie, logout/reopen remains `401`).
- **Local drill:** [session-restart-drill.md](../../runbooks/session-restart-drill.md)
  includes the automated commands and a manual process restart against a local Postgres
  container using the test-only drill server. The production restart drill is blocked on
  the production DSN.
- **Documentation:** [auth-production-readiness.md](../../runbooks/auth-production-readiness.md)
  (owner readiness matrix, exact owner actions, cutover order) and
  [demo-test-account-cleanup.md](../../runbooks/demo-test-account-cleanup.md) (blocked,
  audited, fresh-store pre-check and provider cleanup; no deletions performed).

## Still blocked (not solved by PR 2)

- **Phone/SMS:** Firebase Blaze billing remains disabled; the provider returns
  `BILLING_NOT_ENABLED`. No real SMS was sent and `phone` must not be listed as ready.
- **Apple:** Apple Developer Service ID/team/key and Firebase Apple provider configuration
  remain missing. No Apple method is advertised as ready.
- **Production Postgres:** no production DSN, host database, backup arrangement or
  production migration/restart drill. Only local ephemeral container tests ran.
- **Owner/legal inputs:** reviewed legal identity/documents; authorized domains and Google
  OAuth console verification on the production host; production Admin credentials/ADC
  verification; cleanup authorization and backup.
- **Demo/test account cleanup:** not performed; see the blocked cleanup runbook.

The 7B exit gate is not met. Production auth remains fail-closed and must not be enabled
until the owner inputs exist and the real production evidence is recorded.
