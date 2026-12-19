# Phase 6C evidence — auth, app shell and dashboard

**Branch:** `phase6/auth-app` (clean worktree, base `main` `b4e2bfe`)
**Environment:** development/test only. No host deployment, no production flip and no live
provider verification were performed in this pass.

> **Stage 7B PR 1 update (2026-12-19):** the isolated test-phone fallback was removed from
> the product: the config flag, client field, `POST /api/v1/account/test-phone-verification`,
> `phone_test_verified` field, UI panel and `test_phone_verified_at` marker are gone;
> migration `0013_drop_test_phone_verification.sql` clears test-only phone numbers and drops
> the 0012 marker column. The 6C statements below remain as history and are not a current
> contract.

## Commands and results

| Command | Result |
|---|---|
| `DEVELOPER_DIR=/Library/Developer/CommandLineTools make verify` | **PASS** — gofmt/vet/golangci, Go tests with `-race -count=1`, dependency check and `build-go`. |
| `make test-postgres` (with `CGO_ENABLED=0`, Docker `postgres:16-alpine`) | **PASS** — including migration set `{1,2,4,5,6,7,8,9,10,11,12}` and the additive `0012_test_phone_verification.sql`. |
| `cd web && npm run typecheck` | **PASS**. |
| `cd web && npm test` | **PASS — 137 Vitest tests**. |
| `cd web && npm run build` | **PASS** — Vite production bundle. |
| `make build` | **PASS** — embedded SPA artifact; rerun after verify so `bin/insteadly` is deployable, not a placeholder. |
| `cd web && npm run test:e2e` | **PASS — 110 Playwright tests** (Chromium; loopback fixtures only). |

The machine's `/usr/bin/make` is broken while `xcode-select` points at Xcode 16.2; the
documented workaround (`DEVELOPER_DIR=/Library/Developer/CommandLineTools`) was used. The
commands themselves are the repository's `make verify`/`make build` targets.

## Screenshots

All screenshots are captured by `web/e2e/auth-app-evidence.spec.ts` at 1440×900, 390×844
and 320×720 (desktop, mobile, mobile-320). The spec asserts no page errors, no failed
requests after setup, no horizontal overflow at each width and one H1 per screen.

- Sign-in: `sign-in-desktop.png`, `sign-in-mobile.png`, `sign-in-mobile-320.png`
- Sign-up: `sign-up-desktop.png`, `sign-up-mobile.png`, `sign-up-mobile-320.png`
- Dashboard: `dashboard-desktop.png`, `dashboard-mobile.png`, `dashboard-mobile-320.png`
- Account: `account-desktop.png`, `account-mobile.png`, `account-mobile-320.png`
- Privacy & data: `privacy-desktop.png`, `privacy-mobile.png`, `privacy-mobile-320.png`

The evidence fixture uses the shared fake Firebase network plus the test-only Go account
fixture. Console/network checks and axe (no serious/critical violations) are part of the
account-auth, call-card, credits, notifications, requests and pilot specs, which all pass.
The test-phone flag is exercised only on its own fixture/port; a separate assertion confirms
the default fixture does not expose `auth.test_phone_fallback`.

## Not verified live (owner actions / blockers)

- The live host was **not** changed. It remains `INSTEADLY_AUTH_MODE=off` and
  `INSTEADLY_ENVIRONMENT=development`; the 6C deployment inputs are recorded in
  [the demo runbook](../../runbooks/demo-deployment.md).
- Real email/password and Google sign-in, real verification email, password reset,
  consent recording, reload/session persistence and sign-out were not exercised against
  live Firebase in this pass. The Playwright fake-network flows cover them locally and do
  not claim live success.
- **Apple:** the verified Firebase inputs report client ID `Insteadly.org` with an empty
  `appleSignInConfig`. No Apple credentials were invented; the client maps provider
  configuration failures to a method-specific message. Apple is not claimed to work.
- **Phone:** Firebase reports `BILLING_NOT_ENABLED` for `sendVerificationCode` while billing
  is disabled. Real Firebase phone verification stays the default path but is not claimed.
  The isolated `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` stays off by default, is refused in
  production and never sets provider verification or authorizes a real call.
- Legal pages remain 6B provisional documents; the server-side fail-closed legal gate stays
  in place and the live legal gate must be verified after deployment. No final legal text
  was added in this stage.
- Out of scope and not claimed: Stripe live/test checkout changes, mock call data,
  transcripts/appointments seeding and Resend email delivery.
