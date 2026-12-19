# Phase 6F — local implementation verification

**Branch:** `phase6/email-launch` (clean worktree `/Users/q/Insteadly-wt-email-launch`, base
`origin/main` `da53ad8`) · **PR:** [PR #46](https://github.com/artemidius/Insteadly/pull/46)
**Date:** 2026-12-19 (Europe/Vienna)
**Environment:** development/test only. **No host deployment, production flip, live Resend
call, real email, real user data or credential was used.** The real host deployment,
preflight/live checks and owner-approved live email are owner actions recorded separately
in `deployment.md` after deployment.

## Commands and results

| Command | Result |
|---|---|
| `go test -race -count=1 ./internal/adapters/email/resend ./internal/core/config ./internal/core/notifications ./internal/app ./internal/httpapi ./internal/publicsite ./cmd/insteadly-preflight` | **PASS** — adapter request/response/classification/redaction tests, config/secret validation, real-adapter outbox retry/permanent tests, composition, preflight and public legal identity. |
| `DEVELOPER_DIR=/Library/Developer/CommandLineTools make verify` | **PASS** — gofmt, `go vet`, full `-race -count=1` Go suite, dependency guard and Node-free `build-go`. Optional `golangci-lint` was not installed and was skipped. |
| `cd web && npm run typecheck` | **PASS**. |
| `cd web && npm test` | **PASS — 151 Vitest tests**, including the new `email_available=true` notification preference persistence case and the request-transcript subtitle copy. |
| `cd web && npm run build` | **PASS** — Vite production bundle. |
| `cd web && npx playwright test e2e/notifications.spec.ts` | **PASS** — the fake-sender account fixture reports email available, toggles email on/off, saves, reloads and persists; no console errors or unexpected failed same-origin requests (EventSource closes on navigation are ignored). |
| `cd web && npm run test:e2e` | **PASS — 115 Playwright tests** (Chromium; loopback fixtures only). This includes the existing pilot fake-email assertions. |
| `DEVELOPER_DIR=/Library/Developer/CommandLineTools make build` | **PASS** — embedded-SPA `bin/insteadly`; rerun after verify/Playwright so the local artifact is deployable, not the placeholder. |

The machine's `/usr/bin/make` is broken while `xcode-select` points at Xcode 16.2; the
documented workaround (`DEVELOPER_DIR=/Library/Developer/CommandLineTools`) was used for the
repository's `make verify`/`make build` targets.

## Scope covered locally

- Resend adapter `internal/adapters/email/resend`: fixed template, bearer header, stable
  idempotency header, bounded bodies, no redirect following, safe error classification
  (`invalid_request`, `auth_failed`, `provider_rejected`, `timeout`, `rate_limited`,
  `provider_unavailable`, `network`, `invalid_response`) and no secret/recipient/subject/
  body/provider-body in errors or logs.
- Configuration: `notifications.email_provider=resend` only with a registered secret
  `INSTEADLY_RESEND_API_KEY`; key presence (not value) in config summary and preflight;
  display-name sender support (`Insteadly <contact@insteadly.org>`); production refusal
  unchanged; `fake` remains unselectable.
- Composition: `buildEmailSender` wires the Resend adapter with no stub fallback; the 6E
  demo and 6D `payment_test` composition/guards were left intact.
- The provisional, **not owner/counsel reviewed** fixture
  `deploy/phase6f/notifications-policy.provisional.json` (`PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed`)
  defaults in-app on/email off; the policy loader tests parse it without treating it as
  reviewed.
- Legal/public contact is `contact@insteadly.org`; product sender is
  `Insteadly <contact@insteadly.org>`. No old contact address remains in operative docs.
- Notification page/API preference coverage for `email_available=true`; in-app list,
  mark-read and open links continue to be covered by the existing suite.

## Not verified here (owner actions)

- Host backup/env/secret/secret-presence checks, 6F binary install, systemd restart,
  read-only preflight and `/healthz` version check.
- Live browser journey on desktop/mobile, redacted screenshots, and one owner-approved
  live email from `contact@insteadly.org` through the worker with the generic template.
- Production readiness is **not** claimed: the live host remains
  `INSTEADLY_ENVIRONMENT=development`, the notification policy is provisional and
  unreviewed, notifications/email are refused in production, and there is no live
  bounce/complaint webhook. The remaining blockers are those listed in the 6F plan §10.
