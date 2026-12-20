# Phase 7C evidence

## PR3 — explicit Stripe refund execution, events and reconciliation

- **Branch:** `phase7/stripe-refunds`
- **Base:** `origin/main` `f603212` (includes merged 7C-PR1 `b74ef36` and PR2 `#53`)
- **Plan:** [docs/plans/7c-stripe-live.md](../../plans/7c-stripe-live.md) §4.3/§4.5/§4.6, §5 and §7 PR3
- **Worktree:** `/Users/q/Insteadly-phase7` only; `/Users/q/Insteadly` was not used.
- **PR:** [#54 — Stage 7C PR3: explicit Stripe refund execution and reconciliation](https://github.com/artemidius/Insteadly/pull/54)

### What PR3 delivers

The Stripe Refunds port/adapter and explicit operator execution for approved consumer
withdrawals, signed `refund.created`/`refund.updated`/`refund.failed` events, provider
refund rows, provider-confirmed credit cancellation through the existing idempotent
ledger path, failed/pending hold behavior, extended read-only reconciliation, owner
`provider_refund_status` API/UI wiring, tests, runbooks and this evidence. It also adds
the prerequisite restricted-live-key support: live mode accepts a least-privilege
`rk_live_…` app key (and still accepts `sk_live_…`), while test mode requires
`sk_test_…` and test-scoped keys are rejected in live mode.

**Not in this PR / not done:** no live Stripe call, live charge, live refund, live
Product/Price, tax/accountant/counsel approval, production enablement, market enablement
or legal text. Approval and execution remain separate; only an explicit
`withdrawal-refund -confirm` (or alias `withdrawal-execute -confirm`) can call Stripe.
No full-access key is required or recommended. All §1/§6 gates remain blocked.

### Commands actually run and observed results

| Command | Result |
|---|---|
| `go test -race -count=1 ./...` | Passed (all Go packages; includes new fake-Stripe refund execution/events/reconciliation, core execution/retry/abandonment/ordering/mismatch/cross-mode, CLI and HTTP tests) |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./internal/adapters/storage/postgres` | Passed (ephemeral Postgres testcontainer; migration `0016_withdrawal_refund_attempts.sql` expected-set and durable attempt lifecycle coverage; existing withdrawal/provider-refund parity remains green) |
| `CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore` | Passed with the expected migration set including `0016` |
| `go test ./internal/adapters/payments/stripe ./internal/core/credits ./cmd/insteadly-credits ./internal/httpapi ./internal/core/config ./cmd/insteadly-preflight -count=1` | Passed (focused PR3 and preflight suites) |
| `cd web && npm run typecheck` | Passed |
| `cd web && npm test -- --reporter=dot` | Passed: 26 files, 156 tests (adds provider refund status UI test) |
| `cd web && npm run build` | Passed |
| `gofmt -l .` | No files listed |
| `CGO_ENABLED=0 go vet ./...` | Passed |
| `CGO_ENABLED=0 go build ./...` | Passed |
| `CGO_ENABLED=0 go build -tags webembed -trimpath -ldflags "-X main.version=dev-phase7c-pr3" -o bin/insteadly ./cmd/insteadly` | Passed (web bundle built first) |
| `go list -deps ./internal/core/...` adapter check | `OK: core imports no adapters` (equivalent of `make check-deps`; the host `make` shim invokes the broken Xcode toolchain, so the direct commands were used) |

All Stripe tests use in-repo fake HTTP servers and synthetic signed webhooks. No real
Stripe/Firebase/telephony/LLM/email/provider request, live key, live Price, tax call, live
charge, live refund or production host change was made. No live browser journey is claimed.

### PR3 test coverage map

- **Adapter/execution:** stored-PaymentIntent target, per-attempt idempotency key (attempt
  1 stable; new key only after a terminal failed/canceled result), `purchase_id`/
  `withdrawal_request_id`/`withdrawal_refund_attempt_id` metadata, required matching parent
  PaymentIntent in the response, captured `amount_received` cap, amount/currency/mode/
  livemode/PI-state/response validation, no alternative destination, no card fields, signed
  refund event normalization and wrong-livemode rejection, refund listing for reconciliation.
- **Service/operator:** approval never calls the provider; execution requires `-confirm`;
  exact provider input; durable attempt committed before the provider call and provider
  call made while the user lock is held (concurrent reject waits; purchase-state change
  cannot race past the pre-check); ambiguous API error/timeout keeps an `in_progress`
  attempt and blocks reject; later signed success settles and cancels unused credits;
  uncertain retry reuses the same attempt/key; provider-confirmed failed/canceled creates a
  new attempt/key on explicit retry or permits reject/abandonment; success closes the
  request and appends one refund ledger entry; open dispute/needs_review-style block;
  cross-mode purchase/event refusal; missing stored PI block.
- **Webhooks/order:** pending→succeeded, duplicate event id, different event id for the
  same provider refund, late `charge.refunded` after provider success, wrong amount/
  currency/no-request events and no credit mutation; `processed_stripe_events` fence.
- **Reconciliation:** matching local/provider refunds reconcile clean; local refund missing
  at provider, provider success without local settlement, status/amount/currency/refund-id
  differences and missing credit cancellation are reported; read-only.
- **CLI:** `withdrawal-refund` requires `-confirm`, prints purchase/request/amount/currency/
  original-method target/provider status, uses the durable attempt key, replays without a
  second provider call, failed result exits with hold retained, bounded provider timeout
  leaves the attempt in progress and blocks reject; realistic fake-Stripe cache test proves
  a reused failed key returns the cached failed refund while a new attempt key creates a
  new refund; `reconcile` prints withdrawal/provider-refund/attempt detail and counts.
- **HTTP/UI:** `provider_refund_status` in the owner withdrawal list changes pending→
  succeeded, no provider refund id leak, deterministic multi-row selection (success beats
  pending/failed; pending beats failed; latest terminal row as tie-break), account table
  "Refund status" renders pending/confirmed/failed labels, gate-closed route/UI behavior
  remains.

### Review follow-up (2026-12-20)

All five findings from the PR #54 review were fixed on the same branch with regression
tests:

1. **[blocker] Durable refund attempt/lease.** Migration
   `0016_withdrawal_refund_attempts.sql` adds per-request attempts with number, provider
   idempotency key, state, provider refund id and audit actor/reason. Phase 1 commits the
   attempt under the user lock before any provider call; phase 2 rechecks the purchase
   state, calls the provider while holding the lock and records the result in the same
   transaction. `withdrawal-reject` (and every release path) refuses while an attempt is
   `in_progress`/`submitted`/`succeeded` or a provider row is pending/succeeded. An
   ambiguous API error/timeout leaves the attempt `in_progress` and the hold retained; a
   later signed success still settles the request and cancels unused credits. Tests cover
   concurrent reject, API-timeout-then-reject, purchase-state change during the call, and
   later signed success settlement.
2. **[major] Per-attempt provider idempotency key.** A terminal failed/canceled attempt
   permits a new explicit attempt with a new key (`pack-refund:<request-id>:<attempt>`);
   uncertain retries reuse the same attempt/key. The core retry test now uses distinct
   provider refund ids and asserts distinct attempt keys. A realistic fake Stripe server
   caches responses by idempotency key and proves a reused failed key would return the
   cached failed Refund, while the new attempt key creates the successful refund.
3. **[minor] Deterministic provider status.** `SelectProviderRefund`/`WithdrawalRefundStatus`
   prefer confirmed success, then pending, then the latest failed/canceled row with provider
   refund id tie-break; HTTP and CLI both use it. Tests cover success hiding a newer failed
   row, pending beating failed, and terminal-only selection.
4. **[minor] Refund response/PaymentIntent checks.** The adapter now requires the returned
   parent PaymentIntent, verifies it matches the stored one, requires a positive captured
   `amount_received` and caps the refund against captured funds rather than PI.Amount.
   Tests cover missing/mismatched PaymentIntent and captured-amount mismatches.
5. **[minor] Bounded CLI provider call.** `withdrawal-refund` uses a 30-second command
   context timeout (test-overridable) for the provider call; the timeout leaves the attempt
   in progress and blocks rejection. A fake hung-provider test verifies the deadline.

Full Go race suite, Postgres-tagged storage tests (migration `0016`), backuprestore-tagged
tests, web typecheck/tests (26 files, 156 tests)/build, `gofmt`, `go vet` and Go/webembed
builds were rerun after these fixes and passed. No real provider call, live refund or
legal/live gate was enabled.

### Re-review follow-up (2026-12-20)

All five findings from the second PR #54 review were fixed on the same branch with tests:

1. **[major] Definitive pre-create failures no longer wedge the attempt.** The adapter wraps
   local validation/PaymentIntent-read failures and provider 4xx create rejections with
   `ports.ErrRefundNotSubmitted`; network/timeout/5xx/post-create failures remain
   ambiguous. `ExecuteWithdrawalRefund` marks a `not submitted` attempt `failed` (audited
   `refund_attempt_failed`) so a corrected new attempt or reject/abandonment is possible.
   Real-adapter tests cover PaymentIntent-currency validation before any POST, retry after
   correction, and reject after the definitive failure; adapter tests cover 4xx versus 5xx
   classification.
2. **[major] Terminal provider rows are sticky.** `providerRefundRowTransitionAllowed`
   prevents a late unordered `pending` event from reopening a failed/canceled row (and
   never downgrades success); only an unreported provider success may prevail over a
   terminal failure. `retry_after_failed`-style coverage verifies a late
   `refund.created`/pending event leaves the attempt and row failed, hold retained, and
   rejection possible.
3. **[minor] Bounded DB transaction documented and verified.** The intentional lock-held
   30s provider call is documented in the runbooks/credits docs; a Postgres test reads
   `statement_timeout` and `idle_in_transaction_session_timeout` and requires them disabled
   (0) or above 30s. The local store's equivalent in-process lock is bounded by the same
   command timeout.
4. **[minor] Operator idempotency key persisted on attempts.** Migration 0016 now stores
   `operator_idempotency_key` with a unique partial index; a new attempt records the key,
   the same key replays a terminal failed/canceled attempt (or conflicts when reused on a
   different request/actor), and a new explicit attempt requires a new operator key. Tests
   cover same-key replay (no second provider call/attempt) and new-key retry.
5. **[minor] Reconciliation reports unresolved attempts.** Attempts in `in_progress`
   produce `withdrawal_refund_attempt_in_progress:<id>` mismatches and `submitted` attempts
   without a pending/succeeded provider row produce
   `withdrawal_refund_attempt_provider_missing:<id>`; tests cover the in-progress wedge.

After these fixes the full Go race suite, Postgres-tagged tests (migration 0016),
backuprestore-tagged tests, preflight tests, web typecheck/tests (26 files, 156 tests)/build,
`gofmt`, `go vet` and Go/webembed builds all passed again. No live provider call, live
refund or legal/live gate was enabled.

### Third re-review follow-up (2026-12-20)

- **[blocker] Reused ambiguous attempts keep their unresolved state.** Phase 1 carries the
  `reusedAttempt` flag into Phase 2. A definitive pre-create failure (or pre-call
  purchase-state block) on a reused `in_progress`/`submitted` attempt no longer marks it
  failed, because the earlier same-key provider call may have succeeded; the attempt stays
  blocking release until a provider result or signed success. Regression tests cover
  ambiguous-error-then-definitive-failure with a later signed success, and a blocked retry
  of a reused ambiguous attempt.
- **[major] Operator key on uncertain retry.** Reusing an uncertain attempt requires the
  same operator idempotency key; a differing key is a conflict and never reaches the
  provider or gets left unrecorded. Tests cover the differing-key conflict and the
  same-key reuse path.
- **Submitted-attempt reconciliation test.** Core test inserts a submitted attempt with a
  provider refund id but no provider row and asserts
  `withdrawal_refund_attempt_provider_missing:<id>`.
- **Migration 0016 in-place edits.** PR #54 has never been merged or deployed; no durable
  store is known to have applied any prior 0016 revision. The production Postgres was last
  checked at applied set 1–14 before PR2/PR3, and all 0016 test runs used ephemeral
  testcontainers. If any durable store is found to have applied an earlier 0016 revision,
  add a follow-up migration (0017) instead of editing 0016 again.

Full Go race/Web/Postgres/backuprestore/preflight tests, `gofmt`, `go vet` and builds were
rerun after these fixes and passed. No real provider call, live refund or legal/live gate
was enabled.

### Blocked inputs (not supplied, not invented, not simulated in production)

| Missing input | Status and consequence in this PR |
|---|---|
| Owner/counsel withdrawal approval record and final policy/terms versions, digital-withdrawal function decision, wording/window/partial-use/rounding/immediate-performance rules | **BLOCKED** — the legal gate remains closed by default; no route/UI/operator command executes and no final copy/approval is invented. |
| Stripe live account business verification, live key, live pack webhook endpoint/signing secret | **BLOCKED** — no live Checkout/live webhook/live refund acceptance. The restricted `rk_live_` app key path is code-tested only against fake Stripe. |
| Three live Price IDs and production-usable live catalogue | **BLOCKED** — no live Product/Price created or rebound; live pricing still has no Buy action until 7D gates. |
| Tax treatment, Stripe Tax decision/registrations/product tax code, accountant approval, receipt/invoice format/details | **BLOCKED** — no tax/invoice setting enabled, no tax claim or receipt invented. |
| Owner approval for a controlled live purchase and subsequent live refund | **BLOCKED** — no live money movement or live acceptance evidence; reconcile/live-check were fake-tested only. |
| Final 7A legal identity/documents and production legal gate | **BLOCKED** — production startup remains refused; live mode does not bypass it. |
| Enabled 7D market with real directory/call/legal/tax gates | **BLOCKED** — no market enabled; live Checkout remains unavailable. |
| Production notifications (7E), clean production store, backup/retention decisions (7E/7F) | **BLOCKED** — only the durable in-account receipt and audit rows exist; no email promise and no production store used. |

## PR2 — withdrawal request/credit lifecycle

- **Branch:** `phase7/stripe-withdrawal`
- **Base:** `origin/main` `fb5c3d4` (includes merged 7C-PR1 `b74ef36`)
- **Plan:** [docs/plans/7c-stripe-live.md](../../plans/7c-stripe-live.md) §4.5, §4.4/§4.6 withdrawal parts and §7 PR2
- **PR:** [#53 — Stage 7C PR2: withdrawal request and credit lifecycle](https://github.com/artemidius/Insteadly/pull/53)
- **Worktree:** `/Users/q/Insteadly-phase7` only; `/Users/q/Insteadly` was not used.

### What PR2 delivers

The legally gated consumer withdrawal request and credit lifecycle: config/env and an
explicit approval-record gate (`INSTEADLY_WITHDRAWALS_ENABLED`,
`INSTEADLY_WITHDRAWALS_APPROVAL_FILE`), approval validation against the final published
refund/withdrawal policy and terms, migration `0015_withdrawals.sql`, local/Postgres
request/receipt/audit/provider-refund storage, owner-scoped submission with fresh Firebase
reauth and purchase ownership, idempotency/conflict handling, email/post operator intake,
credit hold and balance display, server-side unused/partial-use/expiry/prior-refund
calculation and approval, provider-result credit cancellation seam (no provider call),
operator inspection/approval/rejection CLI, account API/UI that stay unmounted/hidden
while the gate is closed, tests and docs.

**Not in this PR:** Stripe Refund execution, refund webhooks/reconciliation, any provider
money movement or live acceptance (7C-PR3). No live Stripe request, charge, refund, tax
call, production enablement, final legal text, counsel/legal/tax approval or production
configuration was created. The shipped policy remains provisional, so the withdrawal
route/UI and live checkout remain disabled. No withdrawal button/route is exposed.

### Commands actually run and observed results

| Command | Result |
|---|---|
| `go test -race -count=1 ./...` | Passed (all Go packages, including new withdrawal gate/ownership/idempotency/hold/calculation/audit/no-provider-call tests and HTTP IDOR/reauth/unmounted-route tests) |
| `CGO_ENABLED=0 go test -tags postgres -count=1 ./internal/adapters/storage/postgres` | Passed, including migration 0015 expected-set coverage and local/Postgres withdrawal record/hold/provider-result parity |
| `CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore` | Passed with expected migration set including 0015 |
| `go test ./internal/core/config ./internal/core/credits ./internal/httpapi ./internal/publicsite ./internal/app ./cmd/insteadly-credits -count=1` | Passed (focused gate, legal-policy finality, service, HTTP and CLI suites) |
| `cd web && npm run typecheck` | Passed |
| `cd web && npm test` | Passed: 26 test files, 155 tests (includes hidden-when-gated, receipt-rendering, terminal-action, accessible-name and idempotency-rotation credits UI tests) |
| `cd web && npm run build` | Passed |
| `gofmt -l .` | No files listed |
| `CGO_ENABLED=0 go vet ./...` | Passed |

No real provider was contacted. All Go tests use local storage/fakes; the Postgres suite
uses the existing ephemeral testcontainer. No live browser journey is claimed: the UI
tests assert the gated-off state and the receipt list from server data only.

### PR2 test coverage map

- Gate/legal: disabled gate leaves no route/records; enabled gate refuses provisional or
  non-final policy/terms or a version mismatch; CLI/app refuse the shipped provisional
  policy; live mode requires the gate.
- Ownership/IDOR: cross-user purchase submission and request read are `404`; cross-user
  HTTP submission is `404`; owner lists contain only own requests.
- Reauth/idempotency: missing and stale Firebase reauth rejected; duplicate key returns the
  same receipt; conflicting active request rejected; body-supplied amounts rejected.
- Hold/settlement: new reservations blocked; balance exposes held separately; approval
  waits for an open reservation to consume/release; approval does not refund or cancel.
- Calculation: all-unused, partial-use floor rounding, expired credits excluded, prior
  refund cap, captured tax gross, zero-amount close without a provider refund.
- Provider result seam: succeeded cancels only unused credits once (duplicate/ordering
  idempotent with the full-refund webhook), failed keeps the hold until explicit close,
  amount-mismatch refused; no provider method/port call is made.
- Audit: append-only request events with actor/kind/action/reason; email/post source
  record; no card/health fields.
- Storage/migration: 0014→0015 migration sets, provider refund uniqueness, active-request
  uniqueness, local/Postgres parity.

### Independent review follow-up (2026-12-20)

All seven review findings were fixed on this branch with regression tests:

1. **Pending provider refunds cannot be abandoned.** `RejectWithdrawal` now refuses while a
   provider refund for that request is `pending` or `succeeded` (the hold stays); only a
   `failed`/`canceled` result can be explicitly closed. Tests cover pending→reject blocked,
   pending→success cancellation and pending→failed→reject release.
2. **Operator/provider lifecycle mode scoping.** `ApproveWithdrawal` and
   `RejectWithdrawal` load the purchase and enforce `modeVisible` before any early return or
   mutation; `RecordProviderRefund` does the same before recording a result or appending a
   credit-refund entry. Cross-mode approve/reject/provider/read tests assert no mutation.
3. **Database append-only audit.** Migration `0015` adds the same update/delete trigger as
   `operator_audit_events`; a Postgres test proves UPDATE and DELETE on
   `withdrawal_request_events` fail and the event count is unchanged.
4. **Operator idempotency is durable and auditable.** Approve/reject keys are stored on the
   append-only event with a unique partial index; same key/request/actor/action replays,
   any other reuse conflicts, and the key is visible in the audit record. Tests cover
   replay, same-key different action/request conflict and event-key audit.
5. **Web key rotation.** The account client clears a consumed withdrawal key after a
   successful submission, so a request re-submitted after a terminal rejection uses a fresh
   key. A UI test performs two submissions and asserts distinct keys.
6. **Accessible actions and gate coverage.** Each `Request withdrawal` button now includes
   the offer and purchase in its accessible name; the open-gate test asserts both buttons
   by name and enabled state.
7. **Local/Postgres ordering parity.** The local transaction lists provider refund records
   oldest-first like Postgres; a local test inserts out of order and checks both the tx and
   store views.

Related UI hardening: terminal `refunded`/`closed_no_refund` requests no longer show a
request button the server rejects (rejected requests allow a new request), unapproved receipts
show "Pending approval" rather than €0.00, and amounts appear only for approved/refunded
requests. The full Go race suite, Postgres-tagged tests, backuprestore tests, web
typecheck/tests (26 files, 155 tests), web build, `gofmt -l .` and `go vet ./...` were rerun
after these fixes and passed. No new provider call or legal/live gate was enabled.

### Second independent review follow-up (2026-12-20)

Four remaining findings were fixed on this branch with tests:

1. **Final `closed_no_refund` is enforced server-side.** `createWithdrawal` now conflicts on
   both terminal final outcomes, `refunded` and `closed_no_refund`, so a repeated request
   cannot create a second receipt/refund. `rejected` remains the one documented
   re-requestable terminal case and the UI shows the action only for it (consistent with
   `docs/credits.md` and the runbook). Tests: a core expired-lot approval closes
   `closed_no_refund` and a fresh-key resubmission conflicts with one receipt; a rejected
   request can be re-requested; a direct HTTP API test with a fresh key after
   `closed_no_refund` returns `409 withdrawal_conflict` and the list still has one receipt.
2. **Migration 0015 in-place edit confirmed safe for this unmerged PR.** PR2 was never
   merged; the production Postgres was checked at PR1 with applied set `1–14`; no durable
   store is known to have applied the earlier 0015 branch revision (all migrations in this
   work ran in ephemeral testcontainers). If any durable store is found to have applied the
   earlier 0015 revision, add a follow-up migration instead of editing 0015 again. This
   confirmation is recorded here.
3. **Postgres idempotency regression assertion.** The Postgres withdrawal test now replays
   an approve with the same key, rejects reuse for another action and rejects reuse on a
   second request, exercising the SQL event lookup and unique index.
4. **No-op decisions consume their keys.** A no-op approve/reject on an already-decided
   request now writes an append-only `approved_noop`/`rejected_noop` audit event with the
   supplied key. Every successful operator decision (transition or no-op) records and
   consumes its key; reuse for another request/action conflicts. Calls that return a state
   or blocked error do not consume a key. Core tests cover both no-op paths and key reuse.

The full Go race suite, Postgres-tagged tests, backuprestore-tagged tests, web
typecheck/tests (26 files, 155 tests), web build, `gofmt -l .` and `go vet ./...` were run
after these fixes and passed. No legal/live gate or provider refund execution was enabled.

### Blocked inputs (not supplied, not invented, not simulated in production)

| Missing input | Status and consequence in this PR |
|---|---|
| Counsel's final digital-withdrawal function decision, receipt/status wording, 14-day/window and partial-use/calculation/rounding rule, immediate-performance request/acknowledgment | **BLOCKED** — the workflow, proposed calculation version and wording stay behind the gate; no final copy/approval is invented. The shipped policy is provisional, so the route and UI are unmounted/hidden. |
| Explicit owner/counsel approval record matching final policy/terms versions | **BLOCKED** — no approval file was created. The gate refuses the shipped content and live composition requires the approved gate. |
| Stripe refund execution, signed refund events, reconciliation and any live refund | **BLOCKED** — intentionally PR3; PR2 has no Refund API call or refund command. |
| Email confirmation of a withdrawal (7E production notifications) | **BLOCKED** — only the durable in-account receipt is created; no email is promised or sent. |
| Final 7A legal identity/documents and production legal gate | **BLOCKED** — production startup remains intentionally refused; live mode does not bypass the gate. |
| Stripe live account/key/Price IDs/tax/accountant/receipt approval, controlled live purchase/refund | **BLOCKED** — no live credentials, Price, tax setting, charge or refund exists or was claimed. |
| Enabled 7D market, production store/retention/backups, live acceptance | **BLOCKED** — no market/store was enabled and no live browser or provider journey was run. |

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
