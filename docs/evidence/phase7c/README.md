# Phase 7C PR1 evidence — live pack core and mode isolation

- **Branch:** `phase7/stripe-live`
- **Base:** `origin/main` `2a6af35` (includes merged 7A/7B)
- **Implementation:** PR [#51](https://github.com/artemidius/Insteadly/pull/51) (initial commit `c3f19cc` plus review-fix commit on the branch)
- **Plan:** [docs/plans/7c-stripe-live.md](../../plans/7c-stripe-live.md) §4, §5 and §7 PR1
- **Worktree:** `/Users/q/Insteadly-phase7` only; `/Users/q/Insteadly` was not used.

## What PR1 delivers

Mode-aware config/env (`disabled`/`test`/`live`), the production-only live catalogue
overlay, live Price/tax/receipt gates, a mode-aware Stripe pack adapter with live key,
`livemode` and Price verification, signed live webhooks, app composition and webhook mount,
purchase mode stamping/filtering and the live-store guard, public pricing/credits live
rendering without test notices, migration `0014_purchase_mode.sql`, the read-only
`insteadly-credits live-check`, storage updates, docs and tests.

**Not in this PR:** the consumer withdrawal/refund request workflow (7C-PR2), Stripe refund
execution and individual-refund reconciliation (7C-PR3), live mode activation, deployment,
live credentials/Price IDs/tax/receipt configuration, live charges or refunds. No new
prices, subscriptions, trials, coupons, B2B plans or markets were added. The legacy order
checkout and the stale checkout's B2B billing work were not touched.

## Commands actually run and observed results

| Command | Result |
|---|---|
| `go test -race -count=1 ./...` | Passed (all Go packages, including the fake-Stripe adapter and config/catalogue/credits/HTTP suites) |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./internal/adapters/storage/postgres` | Passed, including migration 0014 backfill/required-mode/constraint coverage |
| `CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore` | Passed with the 0014 expected migration set |
| `go test ./internal/adapters/payments/stripe -count=1` | Passed (fake Stripe HTTP servers; synthetic signed webhooks; no real provider traffic) |
| `go test ./cmd/insteadly-credits -run TestCLIReconcile -count=1` | Passed: test and live reconcile against a fake Stripe server, mode-scoped test reads, live-store guard and no local-store mutation |
| `CGO_ENABLED=0 GOFLAGS= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --timeout=5m` | Passed: 0 issues |
| `go test -race -count=1 ./...` (review follow-up) | Passed after the reconcile/mode-gate/lint fixes |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./internal/adapters/storage/postgres` (review follow-up) | Passed |
| `cd web && npm run typecheck` | Passed |
| `cd web && npm test` | Passed: 26 test files, 150 tests |
| `cd web && npm run build` | Passed |
| `cd web && npx playwright test e2e/credits.spec.ts --reporter=list` | Passed: 7 tests (test-mode purchase/receipt/refund flow still works) |
| `cd web && npx playwright test e2e/public-content.spec.ts --reporter=list` | Passed: 18 tests |
| `gofmt -l .` and `go vet ./...` | No findings |

The embedded binary for Playwright was built with the Makefile's equivalent command
`CGO_ENABLED=0 go build -tags webembed -trimpath -ldflags "-X main.version=dev-phase7c" -o bin/insteadly ./cmd/insteadly`
(the host's `make` shim invokes the broken Xcode toolchain before Go).

All Stripe tests use in-repo fake HTTP servers and synthetic signed webhooks. No real
Stripe/Firebase/telephony/LLM/email/provider request or production host change was made.

## Blocked inputs (not supplied, not invented, not simulated in production)

| Missing input | Status and consequence in this PR |
|---|---|
| Stripe live account business verification, live secret key, live pack webhook endpoint/signing secret | **BLOCKED** — no live Checkout, signed live webhook acceptance or provider reconciliation was run. Config/adapter fail closed without them. |
| Three live Price IDs (5/€3.99/1 month, 10/€6.99/3 months, 20/€12.99/6 months) | **BLOCKED** — no live binding was created. Test Price IDs are rejected; no price/credit/validity change. |
| Tax treatment, Stripe Tax decision, tax registrations, product tax code, accountant approval, receipt/invoice business details and required format | **BLOCKED** — no tax setting, invoice or receipt configuration is enabled or claimed. Live composition requires explicit values and `live-check` only reports settings; it does not approve them. |
| Owner approval for a controlled live charge and subsequent live refund | **BLOCKED** — no live purchase/refund was made; the 7C exit gate is not demonstrated. |
| Counsel's digital-withdrawal function, withdrawal wording, 14-day/window and partial-use/calculation/rounding rules, immediate-performance request/acknowledgment | **BLOCKED** — no withdrawal route, UI or final copy was added; PR2/PR3 are out of scope. The 7A public policy link stays. |
| Final 7A legal identity/documents and the production legal gate | **BLOCKED** — production startup remains intentionally refused; live mode does not bypass the 7A gate. |
| An enabled 7D market with all gates including `payment_tax_ready` | **BLOCKED** — the live catalogue enables no market; live pricing renders no Buy action and live Checkout is unavailable. No market was enabled for this PR. |
| Production notification delivery (7E) | **BLOCKED** — no email confirmation is promised or sent. |
| Clean production store, retention/backup decisions (7E/7F) | **BLOCKED** — no production store was used. The live composition refuses to start over any store containing a test purchase. |

## Review follow-up

- `insteadly-credits reconcile` now accepts test or live mode, builds the adapter with
  `PackConfig.Mode` from the configured mode, uses mode-scoped reads and the live-store
  guard, remains read-only, and has fake-Stripe tests for both modes.
- Removed the unused `newFakePackStripeForHTTP` test wrapper that failed golangci-lint.
- A disabled pack mode now refuses leftover live-only pack inputs, and the public tax
  display is rendered only with `publicsite.Options.Live` plus an explicit value.

## Explicit non-actions

- Live mode was not enabled; no live key, live Price ID, tax setting, receipt/invoice
  setting, deployment or production configuration was created or printed.
- No real Stripe call, real payment, live charge, real refund or real provider traffic.
- No subscriptions, B2B plans, coupons, trials, new prices or extra markets.
- No stale-checkout B2B billing work was touched.
