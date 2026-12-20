# Stage 7C — Stripe live call packs and consumer withdrawal/refund

**Status:** engineering plan only, 2026-12-19. No live Stripe mode, live key, Price ID,
tax setting, receipt/invoice configuration, legal approval, live charge or live refund is
created by this plan. Production checkout stays disabled until the gates in §1 and §6
exist. The existing development/test pack mode must keep working.
**Branch/base:** `phase7/stripe-live` from `origin/main` `2a6af35` (includes merged 7A/7B);
PR1 merged `b74ef36`; PR2 is delivered on `phase7/stripe-withdrawal` from `b74ef36`.
Work only in `/Users/q/Insteadly-phase7`; never use `/Users/q/Insteadly`.
**Delivery status (2026-12-20):** PR1 merged (live pack core/mode isolation). PR2
(withdrawal request/credit lifecycle) implemented behind the closed legal gate: migration
`0015`, service/ports, account API/UI, operator CLI, tests and docs (PR
[#53](https://github.com/artemidius/Insteadly/pull/53)). PR3 (refund execution/signed
refund events/reconciliation/status UI) is implemented in
[PR #54](https://github.com/artemidius/Insteadly/pull/54) against fake Stripe only, with
no live refund; a least-privilege restricted live key (`rk_live_…`) is now accepted for
the live app. All §1/§6 inputs remain **BLOCKED** and production/live checkout remains
disabled; live acceptance is not performed. See
[evidence](../evidence/phase7c/README.md).
**Inputs:** [Phase 7 plan](mvp-phase7-production.md) §5.2 and the 7C exit gate;
[refund and withdrawal policy](../legal/refund-and-withdrawal-policy.md);
[Stage 7A decisions](7a-legal-decisions.md); Stage 6D
[plan](6d-payments-test.md)/[credits contracts](../credits.md); the Stage 6D code.

## 1. Fixed inputs and blockers

The business owner has directed Stripe live production mode and "everything real". That
direction is not evidence that any credential, Price, tax registration or approval exists.
The following are **not available** and must not be invented, simulated in production, or
represented as complete:

| Missing input | Consequence |
|---|---|
| Stripe live account business verification, live secret key, live pack webhook endpoint/signing secret | No live Checkout, signed live webhook or provider reconciliation. No live-mode acceptance test. |
| Three live Price IDs (5/€3.99/1 month, 10/€6.99/3 months, 20/€12.99/6 months) | No live binding. Do not reuse the test Price IDs, create new prices, or alter credits/validity. |
| Tax treatment (inclusive/exclusive), Stripe Tax decision, tax registrations, product tax code; accountant approval; receipt/invoice business details and required format | No approved tax application, tax display, invoice or receipt configuration. Do not turn on Stripe Tax or print a tax claim. |
| Business owner approval for a controlled live charge and subsequent live refund | No live purchase/refund. The 7C exit gate cannot be demonstrated. |
| Counsel's final decision on the digital-withdrawal function, withdrawal-information wording, 14-day/window and partial-use calculation rules, rounding, and the checkout immediate-performance request/acknowledgment | No customer withdrawal function may be exposed and no final consent wording exists. Mechanics can be built behind the gate. |
| Final 7A legal identity/documents and the production legal gate | Production startup is still intentionally refused. Live mode must not bypass that gate. |
| An enabled market (7D) with real directory/call/legal/tax gates including `payment_tax_ready` | Even with live packs configured, checkout has no valid market and the pricing page must show no Buy action. Do not enable a market to make 7C purchasable. |
| Production notification delivery (7E) | A withdrawal request can have a durable in-account receipt and audit record, but the policy's confirmation without undue delay cannot be promised by email until 7E enables production notifications. |
| A clean production store and retention/backup decisions (7E/7F) | No test purchases, test lots or demo data may be present in production. |

Only the non-blocked engineering in §4 is planned here. Sections 6 and 9 list the exit
condition and the exact owner/counsel actions.

## 2. What is true in the code today

- `call_packs.mode` has only `disabled` and `test`; `validateCallPacks` refuses `test` in
  production and requires `sk_test_`. `catalogue.mode` has only `shipping` and
  `payment_test`. The shipping seed carries **test** Price IDs and
  `tax_treatment=pending_review`; the test catalogue overlay enables a test market. There
  is no production-usable pack path.
- `stripe.PackAdapter` is mode-aware: it rejects wrong-mode keys (and still rejects
  restricted test keys), accepts a least-privilege restricted live key (`rk_live_…`) for
  live, uses the separate pack webhook secret, and creates one-time Checkout Sessions. It
  hard-disables Managed Payments as a test-account workaround. It checks Stripe
  object/event `livemode` and retrieves/validates a live Price before charging. (This
  bullet describes the pre-PR1 code; PR1+PR3 implement the corrected behavior.)
- Webhooks normalize checkout, charge, refund and dispute events. The pack endpoint is
  mounted only for `call_packs.mode=test`; there is no live mode and no individual refund
  record.
- `credits.Service` uses a boolean `TestMode`. Purchases, lots, ledger entries and
  processed events are not stamped with a test/live mode. Owner purchase history therefore
  cannot distinguish a test purchase from a live one. The production composition does not
  have a guard against a recycled demo database.
- Paid events grant exactly one expiring lot/credit entry; replays and mismatches are
  already fenced/idempotent. Full refunds and lost chargebacks revoke available credits.
  Expiry, reservations, balance and the append-only credit ledger exist. Refund *creation*
  does not: there is no withdrawal/refund request model, credit hold, partial-use
  calculation, Stripe Refunds call, refund row or refund reconciliation.
- The operator CLI requires test mode for `reconcile`; the separate legacy
  `ports.Payments`/orders path and the primary checkout's B2B billing work are unrelated
  and remain out of scope.
- The public pricing and credits UI show test notices only when the test catalogue/mode is
  selected. Production currently fails the Stage 7A legal gate before any customer flow.
  There is no production-safe withdrawal entry point; 7A deliberately left only the
  public policy link.

## 3. Decisions

1. **One explicit mode, enforced from both ends.** The configured pack mode is
   `disabled`, `test` or `live`; a mode never falls back to another. `test` requires a
   test-scoped key and test catalogue. `live` requires a live-scoped key and an explicit
   live catalogue binding. A key prefix alone never selects the mode, and a wrong key
   prefix is rejected by both configuration and the adapter. Restricted keys remain
   unsupported. Test mode remains development-only; live mode is production-only.
2. **Live commerce is an overlay on the existing three offers.** It must preserve the
   exact credits, prices, currency, validity, effective windows and one-time nature. It
   adds no Product/Price, subscription, trial, coupon, clinic/B2B plan or market.
3. **Owner inputs are explicit and fail closed.** Live Price IDs, tax treatment, Stripe
   Tax enablement and receipt/invoice choices have no defaults and no test values. Missing
   or contradictory inputs prevent live composition; a `pending_review` tax treatment is
   never a live value. A config value does not prove accountant approval; that approval is
   a separately recorded runbook gate.
4. **The live catalogue does not enable a market.** Market purchasability stays behind
   the existing shared `PackPurchasable`/market gates. Live pricing can be prepared, but
   Buy and checkout remain unavailable until 7D/owner gates exist.
5. **Money and credits are mode-isolated.** Every new purchase carries its payment mode.
   Live customer reads, operator views and reconciliation default to live purchases only;
   test views keep showing test purchases. Cross-mode events can never grant, refund or
   mutate a purchase. A live-mode production composition refuses to start over a store
   containing any test-mode purchase.
6. **A refund never creates a second credit effect.** A withdrawal request holds the
   purchase's unused credits. Credits are cancelled only after the provider confirms a
   successful refund; retries, duplicate webhooks and provider success followed by a local
   failure are idempotent. No automatic live refund is implemented in 7C; approval and
   execution are explicit operator actions after the owner/counsel gates.
7. **The legal gate is separate from the engineering gate.** Mechanics, records and tests
   may exist while the customer function is unavailable. Final legal text, the decision
   about the digital withdrawal function, immediate-performance acknowledgments and tax
   display remain counsel/owner inputs. No draft text is turned into a final checkbox or
   claim.
8. **No legacy or stale scope is pulled in.** Do not touch or merge the primary checkout's
   B2B subscription billing, the legacy order checkout, or add new prices/plans.

## 4. Engineering work

### 4.1 Configuration, environment and mode guards

Extend `internal/core/config/{config.go,env.go}` and the strict env registry. Proposed
new live inputs (names to be finalised in PR 1, all explicit, no defaults):

| Input | Contract |
|---|---|
| `INSTEADLY_CALL_PACKS_MODE=live` | Production only; requires the live catalogue and live prerequisites. |
| `INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5/10/20` | One non-empty `price_...` per offer; three distinct bindings; none may be an embedded test Price ID. |
| `INSTEADLY_CATALOGUE_MODE=live` | Production-only live catalogue source, requiring live pack mode. |
| `INSTEADLY_CALL_PACKS_TAX_TREATMENT` | Explicit `inclusive` or `exclusive`; `pending_review` and an empty value are refused in live. |
| `INSTEADLY_CALL_PACKS_STRIPE_TAX` | Explicit on/off owner input. Automatic Tax is set only when explicitly enabled; never inferred from the tax treatment or a Price. |
| `INSTEADLY_CALL_PACKS_INVOICE_CREATION` (and the receipt/invoice setting record) | Explicit owner/accountant input; no invoice/receipt format is invented. |
| `INSTEADLY_WITHDRAWALS_ENABLED` (+ approved policy/legal version records) | Separately introduced with the withdrawal workflow; empty/off means no route and no UI, not a fake flow. |

Validation must cover, and test, all cross-combinations: production + test mode; live key
with test mode; test key with live mode; live mode without an HTTPS public URL, live
webhook secret, all three Price IDs or explicit tax/receipt inputs; `catalogue.mode=live`
without live pack mode; and test catalogue with live mode. Production `live` must continue
to hit the 7A legal gate afterwards. Keep the existing disabled/test behaviour, including
the dev/e2e fake Stripe composition, unchanged. Secrets remain redacted in summaries and
errors.

Add an owner/operator **read-only live readiness check** (not a charge): verify the key's
live mode and the three Price objects (active, one-time, EUR, exact unit amounts, tax
behaviour matching the configured treatment, approved product tax code where applicable),
and inspect the live webhook endpoint/events. It reports account-level tax/receipt
settings for the accountant; it must not claim legal/tax approval from their presence.
Run it with a fake Stripe server in tests; do not call real Stripe during this work.

### 4.2 Live catalogue, pricing and tax

- Add a production-importable, config-gated live catalogue source under
  `internal/adapters/catalogue` (not `fixture`). It derives from the embedded shipping
  seed, replaces only the three Price bindings and live tax treatment with explicit owner
  inputs, and leaves prices, credits, validity, effective windows, markets and gates
  untouched. It must reject missing/extra expected offers and must not enable at-vienna or
  any future market. The shipping seed and payment-test overlay stay unchanged.
- Add shared application composition for the live source in
  `internal/adapters/catalogue`, `internal/app/app.go` and the credits CLI so pricing,
  checkout and operations read the same facts. Never expose Price IDs in a public/owner
  projection.
- Make the public pricing/renderer understand the live mode without a test notice. Preserve
  the existing no-Buy state when no enabled market has all gates. Add the owner/counsel-
  approved tax display to pricing and checkout; the current generic
  `pending_review`/"Added at checkout" strings are not approved final tax copy. In live
  mode live tax treatment must render; there must be no test-mode notice or test-market
  label. The payment mode, not an environment guess, controls test-only rendering.
- Keep the public refund/withdrawal hyperlink from 7A. Do not add a fake withdrawal button
  or an account action that always fails.
- Receipts/invoices: when explicitly approved, set Stripe Checkout Invoice Creation and
  capture the Stripe-hosted invoice/receipt identifiers and amounts. Otherwise capture the
  Charge receipt only when Stripe provides it. Do not generate invoices/receipts or
  business/tax details locally. The accountant must confirm the required format,
  including any Italian e-invoice requirement; do not assume Stripe-hosted invoices
  satisfy it. Display "view receipt/invoice" only from actual provider data.

### 4.3 Stripe adapter, prices and signed live webhooks

Refactor `internal/adapters/payments/stripe/pack.go` (and its tests; the legacy
`stripe.go` order adapter stays separate) to be mode-aware:

- `PackConfig` carries the explicit mode and tax/invoice choices. A live adapter rejects
  test-scoped keys and accepts `sk_live_` or a least-privilege restricted `rk_live_` key; a
  test adapter still rejects live-scoped and restricted-test keys. Every Checkout Session,
  Charge, Dispute, PaymentIntent and Event object is checked for `livemode` matching the
  mode; `event.Livemode` is mandatory for live webhooks. Stripe's Refund object has no
  `livemode` field, so its signed event livemode, parent PaymentIntent and mode-stamped
  purchase are checked instead. The webhook secret alone is not proof of mode.
- Before a live Checkout is created, retrieve the configured Price and verify its
  amount/currency/type/tax behaviour and approved tax code against the server catalogue
  snapshot. Fail the checkout on mismatch rather than charging a wrong amount. Keep test
  Price behaviour working for the test composition.
- Keep one-time Checkout, fixed quantity 1, server Price ID, no coupons/subscriptions/
  card data, idempotency key derived from the purchase, and metadata for the purchase
  identity. In live mode do not apply the test-only Managed Payments workaround. Set
  Automatic Tax and invoice creation only from explicit approved inputs; collection of the
  billing address needed for tax is then required. No tax-inclusive/exclusive value or
  registration is derived in code.
- Extend normalized events with provider/refund identifiers and amounts needed for
  individual refunds. Subscribe to and handle the live event set: Checkout completed/
  async success/async failure/expired, charge succeeded/refunded, dispute created/closed,
  and refund created/updated/failed as needed for withdrawal reconciliation. Unknown events
  remain acknowledged. Preserve existing paid-event validation, idempotency and `needs_review`
  behaviour; do not regrant on duplicate or out-of-order events.
- Extend `PackPaymentInspection` (and the operator reconciler) with provider refund rows
  (id, amount, status) and invoice details. Keep reconciliation read-only.
- Add a refund execution port in PR 3: create a refund for the stored PaymentIntent with a
  stable request-derived idempotency key and provider metadata. Refunds go only to the
  original method; no alternative transfer/card path, no raw card data.

### 4.4 App composition and production customer path

- Compose test/live/disabled exactly once in `internal/app/{app.go,providers.go}`. Set the
  credits service's mode, build the matching catalogue and Stripe adapter, validate price
  bindings and mount `POST /webhooks/payments/stripe/credits` for both active modes. The
  webhook handler must not require the test literal. Keep the production legal gate ahead
  of any live startup and do not add a bypass.
- Replace the boolean/ambiguous mode in `internal/core/credits` with an explicit mode and
  make `Packs` expose `test_mode` only for test mode. Live owner purchase history/status,
  operator inspection and reconciliation return live records only; test mode continues to
  show test records. A live event must never mutate a test purchase (and vice versa).
- Add a migration (next version after 0013) that stamps every purchase with its mode.
  Existing rows are test rows: live mode did not exist and the only checkout code so far
  was test mode. New inserts require the mode. Cover the migration in the gap/expected-set
  tests, the preflight expected set and local-store compatibility (legacy local records
  without a mode are test records).
- Add a live-mode production store guard/preflight that fails if any test-mode purchase
  exists. This is what prevents a recycled demo database from serving live checkout with
  test credits; 7E/7F still own the clean production database and data-removal evidence.
- Customer UI in `web/src/credits` (and API types): show test banners/test purchase history
  only from the test mode server flag. In live mode no test banner, test-market label or
  test purchase appears. Test mode's development banner and test purchase history remain.
  Replace hard-coded provisional/refund language only with the final approved 7A/7C
  content; do not leak a "provisional" customer claim into the live path.
- Extend `cmd/insteadly-credits` to select the same catalogue/mode, to reconcile live
  purchases with live Stripe, to report mode-scoped counts and to expose the read-only
  live check. Do not let a live command silently operate on test records.
- Update `internal/publicsite/{site.go,render.go}` so Checkout-enabled live pricing uses
  live facts without test notices and still requires an enabled gated market. Keep the
  public-site tax display behind approved content.

**Known dependency:** because no market is enabled, live pricing after this work still
renders no Buy action and live Checkout returns unavailable. The 7C exit gate's
"pricing page purchasable" cannot be met until 7D/owner market enablement; do not work
around it.

### 4.5 Consumer withdrawal/refund workflow

This is the main 7C feature and stays behind an explicit legal gate. It reuses the existing
purchase, credit lot, ledger, reservation and purchase-refund state rather than creating a
second entitlement path.

**Exposure and legal gate.** Introduce a withdrawal configuration plus a check that the
published refund/withdrawal policy and any required legal versions are final and that the
owner/counsel approval record exists. Until then the account route is not mounted and no
button is shown; the public policy contact and link stay as 7A provided. The exact digital
withdrawal-function requirement, notices, 14-day/window rules, partial-use/rounding
method, retention of records and immediate-performance acknowledgment remain counsel
gates. Do not write final copy from this plan. The safe default is that live checkout also
remains disabled while a required decision is unresolved.

**Records.** Add, via a new migration and both storage implementations:

- an owner-scoped withdrawal/refund request with a receipt reference, request source
  (account, email, post), status, approved policy/terms versions, timestamps, calculated
  unused/consumed credit counts, currency/amount and calculation version;
- a provider refund record (Stripe refund ID, amount, status, timestamps, request and
  purchase links) separate from the cumulative `purchases.refunded_amount_minor`, so
  individual refunds can be audited/reconciled;
- an append-only request-event/audit trail with actor, action, timestamp and reason. Audit
  records must not contain card data or health data and must survive account deletion as
  financial records. Reuse `operator_audit_events` for operator actions where it fits;
  do not rewrite or delete history.

**Submission and identity.** Add authenticated, account-scoped routes (for example
`POST /api/v1/credits/purchases/{id}/withdrawal-requests` and a read of the caller's own
requests). The purchase is looked up by both user ID and purchase ID; a cross-user ID is
not found, never merely forbidden/leaked. Require the same account identity and a fresh
Firebase ID-token reauthentication (the shared fresh-reauth rule used by account
deletion), in addition to ownership; consider the purchase's verified-phone history as the
existing checkout gate, but do not trust a client phone/amount flag. Reject body-supplied
amounts, Stripe IDs, credits or user IDs. The body supplies only the purchase target, a
client idempotency key and the reauth evidence. A duplicate submission returns the same
request/receipt; a conflicting active request or purchase is a conflict. Serialise per
user with the existing credit lock. Rate-limit and audit submissions.

An operator may record an equivalent request received by email/post against a purchase
after verifying ownership through the registered email and purchase reference; it uses the
same records and workflow with source/evidence and operator actor. This is required by the
policy's alternative withdrawal channels, not a substitute for the account function.

**Immediate acceptance and receipt.** On submission create the durable request and an
in-account receipt: reference, purchase, date, status, policy/version and what happens
next (counsel-approved wording only). The customer sees it immediately; email delivery is
a 7E dependency and must not be promised by this stage. A repeated request cannot create a
second receipt/refund.

**Eligibility and fees.** Accept a valid request within the period and on the conditions
approved by counsel; outside-window or disputed/`needs_review` cases route to manual
review, not a silent rejection. Chargeback-open/lost cases follow the existing dispute
state and are not automatically refunded through the consumer flow. Service-error refunds
remain the policy's contact route; the per-purchase flow is the consumer withdrawal path.
The code stores the policy version under which each request is assessed.

**Credit hold and calculation.** While a request is active, no new reservations may use
that purchase's lot; existing reservations must settle (consume/release) before approval,
so a call in flight cannot be refunded and still consume the credit. Show the held
credits separately from available/reserved credits. At approval, materialise due expiry,
require no open reservation on the lot, and compute:
  unused credits = the lot's ledger-derived available credits at that point;
  consumed credits = credits already consumed;
  expired credits are not unused refundable credits;
  the unused share = the actual captured gross amount paid (including tax) × unused /
    granted, never more than the remaining unrefunded amount, after deducting prior
    refunds; a hold is an availability flag and does not itself change the ledger;
  no refund for already connected/consumed calls or failed attempts that did not consume a
    credit (they remain credits).
The exact period, permitted deductions, tax treatment and rounding rule are the
counsel/accountant gate. Implement deterministic integer arithmetic for the chosen rule,
record every input used, and treat the result as a proposal until approved. Do not
synthesise VAT rates, registrations or tax amounts. If no amount is due, close the request
with the recorded reason and no provider refund; no credits are cancelled without the
approved rule.

**Approval, credits and refund execution.** Approval and execution are separate explicit
operator actions (after the owner/counsel gates), not automatic in live mode. Approval
fixes the amount and hold; execution creates the Stripe refund for the stored PaymentIntent
with the request idempotency key and metadata. Only a provider-confirmed successful refund
causes the unused credits to be cancelled through the append-only credit ledger (one
idempotent `refund` entry tied to the request/lot, actor and reason recorded); a full
refund/chargeback webhook may already have removed some/all, so both paths must be
idempotent and never double-cancel. A failed/declined provider refund keeps the hold for
retry; if it is abandoned, the hold is released and the request closed with the failure
audited. No credit is restored because no credit was cancelled before success. A refund
success neither creates credits nor changes the purchase into a second grant. Open
disputes/chargebacks and `needs_review` purchases block the withdrawal refund path.
Refund amounts, provider refund IDs and status are stored in the financial refund record.

**Customer-visible confirmation and email.** The request status and receipt are visible in
the account page with the withdrawal request list/history and the existing purchase
history. A customer sees whether the request is received/under review/refunded/rejected
and the provider-confirmation status. Email confirmation and any durable-medium notice
are blocked on 7E's production notification enablement and the legal requirement; do not
bypass the production refusal to send them.

**Reconciliation.** Extend the reconciler to list/retrieve refunds by PaymentIntent and
compare each local refund/request to Stripe: existence, amount, currency, status, refund
ID, purchase/mode, provider-success vs local settlement and the corresponding cancelled
credits. Add a `withdrawals`/refund section to the operator reconcile command (read-only,
mode-scoped). Reconciliation must detect a provider-success/local-cancel gap and a
local-refund/provider-missing gap; it never auto-refunds. Existing charge/dispute/receipt
checks remain. Run it against a fake server in tests and only against live Stripe after
owner approvals.

**Immediate-performance and checkout disclosures.** If counsel requires an express request
to begin and acknowledgment of the loss of the withdrawal right, implement it as a
purchase-scoped, versioned acceptance at checkout; do not add a checkbox now. The
mechanism should snapshot the approved document/version/effective date/time and be
required server-side before a live Checkout is created. The scope and exact text are a
counsel blocker. Likewise, if the account function is legally mandatory, the live checkout
gate must require it; the business owner must not enable live checkout merely by setting
the key/price env values.

### 4.6 Operator commands and runbook

Extend `cmd/insteadly-credits` with read-only `withdrawal` inspection and explicit
`approve`/`refund` (or equivalent) commands, requiring actor, reason and idempotency key.
The server computes the amount; the operator cannot supply an arbitrary refund amount.
The live-refund command must require an explicit confirmation flag and print the purchase,
request, amount, currency, original-method/refund target and provider status. It must not
run with test mode/live mode mismatched. Add a runbook for the business owner:
owner inputs, Stripe account/tax/invoice setup, webhook events, live readiness check,
withdrawal legal gate, controlled live purchase/refund approval and reconciliation. No
real charge/refund is executed by this engineering work.

## 5. Tests and evidence

**No real provider is contacted by tests.** Use in-repo fake Stripe HTTP servers plus
synthetically signed webhooks; live-looking test keys target the fake base URL only. No
real Stripe charge, refund, tax call, Firebase operation or production host change.

Targeted coverage:

- **Config:** accept only the valid live production combination; reject live/test key
  cross-use, missing Price IDs, duplicate/test Price IDs, pending tax, missing
  tax/receipt inputs, live mode in development, test mode in production, live catalogue
  without live packs, non-HTTPS public URL, missing live webhook secret and legacy strict
  unknown-env values. Verify secrets are redacted and existing test/disabled/demo configs
  still pass. Verify live still meets the 7A production legal refusal.
- **Catalogue/public site:** live overlay preserves the exact three offers/facts, does not
  enable markets, replaces only owner bindings, rejects bad seeds; live pricing has no
  test notice/test market, test pricing keeps both; Buy stays absent without a gated
  market; tax display is only rendered from approved input. Shipping seed stays unchanged.
- **Stripe adapter:** fake-server Checkout shape and idempotency in live/test; key-prefix
  rejection; `livemode` rejection for every handled object/event; signed live webhook
  accepted, test event rejected; Price validation/currency/amount/tax-behaviour failures;
  Automatic Tax/invoice creation only when configured; test-only Managed Payments
  workaround does not leak into live; no subscriptions/coupons; receipt/invoice capture
  only from provider data. Test mode continues to work.
- **Credits/events:** live purchases get the live mode; test purchases get test; cross-mode
  events cannot grant/refund; replay, out-of-order, expiry, full/partial refund, disputes,
  mismatch-to-`needs_review` and idempotent single grant still hold. Owner history shows
  only the current mode. Migration backfill, new required mode, local legacy compatibility
  and the live-mode "no test purchases" store guard are covered. Reconcile is read-only and
  mode-scoped.
- **Withdrawal:** legal-gate off means no route/UI; cross-user IDs are not found; stale/
  missing reauth rejected; duplicate/idempotent submission returns one receipt; conflicting
  active request rejected; new reservations blocked during hold and calls must settle;
  unused/consumed/expired/partial-use calculations; tax/prior-refund caps and rounding rule
  tested with integers; approval cannot refund; refund retries use one idempotency key;
  duplicate webhooks and API-response/webhook ordering produce one provider refund and
  one credit cancellation; refund failure keeps/releases hold as specified; success
  cancels only unused credits; open disputes/needs_review block; email/post source record
  works with operator audit; audit append-only; reconciliation detects local/provider
  mismatches; no card/health data in records.
- **HTTP/web:** response/status mapping, strict JSON, no owner-supplied amounts/IDs, rate
  limit and no-store; receipt rendered; status transitions; test-mode banner still shown
  with test mode but absent in live; no test purchase UI in live; no fake withdrawal
  button when disabled; accessible confirmation/receipt. Use Vitest and the existing
  browser/e2e patterns only for non-production development fixtures; do not claim a live
  browser journey.
- **Migrations/storage:** Postgres migration tests and expected sets (new migration plus
  the existing reserved-version rule), local/Postgres parity for requests/holds/refunds/
  events, and real-Postgres tests if available. Update preflight expected migration set.
- **Evidence:** add `docs/evidence/phase7c/README.md` with branch/commit, exact commands
  and results, fake-Stripe test output, Postgres/browser evidence actually observed, and
  explicit "blocked" records for every §1 input. Update `docs/credits.md`,
  `docs/api.md`/runbooks and `docs/plans/README.md` status only for what was truly done.
  No real live purchase/refund evidence may be recorded without the approvals; record the
  expected live-gate refusal instead. Production startup remains refused by the legal
  gate in this run.

## 6. Production enablement and 7C exit gate (blocked now)

Enablement is a separate, owner-supervised operation after all of the following exist:

1. Final 7A legal identity/documents pass, counsel's withdrawal/digital-function and
   immediate-performance decisions, final approved consumer disclosure/tax display, and
   the 7C withdrawal calculation/rounding approval recorded. Final policy versions are
   published and not provisional.
2. Stripe live mode is activated and business-verified; the live secret key, live pack
   webhook endpoint/signing secret, all three live Price IDs matching the existing
   offers/prices (no new prices) and the required webhook event subscription exist.
3. Accountant-approved tax treatment/Stripe Tax/registrations/product tax code and
   receipt/invoice configuration exist; invoices are adequate for the required format;
   the account's receipt/invoice details are correct. No unapproved tax is shown/applied.
4. 7D has a genuinely enabled market with all market gates (including payment tax) and the
   real directory/call/legal gates; the live pricing page then shows a real Buy action.
5. 7E/7F provide production notification delivery, a fresh production store with no test
   purchases/credits/demo data, backup/retention and operations.
6. The owner approves a controlled live purchase and its refund. Use a real live charge
   and refund only in that approved acceptance, then reconcile purchases, credits,
   refunds, tax/receipts and Stripe. Record evidence without secrets.
7. Only then set live mode/inputs, run the read-only readiness check, confirm the
   withdrawal gate and enable the production checkout. Keep the emergency disable path
   documented (turn pack mode/checkout off; do not delete financial/credit records).

The 7C exit gate is **not met** now: live keys/Prices/tax/account data, counsel decisions,
market enablement, production notifications and owner charge/refund approval are absent.
Engineering completion means the code and tests are ready; it does not mean live Stripe or
a consumer can be charged.

## 7. Delivery split (recommended)

7C is too large for one reviewable PR. Use three PRs, each with its own tests and evidence;
do not enable live mode until all required PRs and external gates are complete.

| PR | Scope | Main files | Exit evidence |
|---|---|---|---|
| **7C-PR1 — Live pack core and mode isolation** | Config/env/live catalogue, live key/livemode guards, Price verification, signed live webhook, Checkout/tax/invoice capture, app/webhook composition, purchase mode stamp/filter/guard, test UI removal in live, public pricing live/tax gates, read-only live check, docs/tests. No withdrawal. | `internal/core/config`, `internal/core/domain/credits.go`, `internal/core/ports/credits.go`, `internal/core/credits/{service.go,events.go}`, new live catalogue source, `internal/adapters/payments/stripe/pack.go`, `internal/app/{app.go,providers.go}`, `internal/httpapi/{server.go,credits.go}`, storage/migration, `internal/publicsite`, `web/src/credits`, `cmd/insteadly-credits`, docs | Fake-Stripe and config tests; mode isolation; production legal gate still refuses; no real call/charge |
| **7C-PR2 — Withdrawal request/credit lifecycle** | Legal-gated authenticated request, reauth/ownership, idempotency/receipt, email/post operator intake, hold, approved calculation, audit/event/financial schema, API/UI, operator approval; no Stripe refund execution/movement. | `internal/core/credits`, new withdrawal domain/ports, storage + migration, `internal/httpapi`, `web/src/credits`, `cmd/insteadly-credits`, legal content/version integration, docs | Tests for gate, IDOR, idempotency, holds/calculation/credit cancellation policy boundaries, audit; no refund provider call |
| **7C-PR3 — Refund execution and reconciliation** | Stripe Refunds port/adapter, signed refund events, explicit approval/execute command, provider-confirmed credit cancellation, financial refund rows, extended reconciliation, withdrawal status UI wiring, live runbook/live acceptance evidence (only after approvals). | `internal/adapters/payments/stripe/pack.go`, ports, withdrawal service/storage, `cmd/insteadly-credits`, `web/src/credits`, HTTP/API, docs/evidence | Fake-server refund idempotency/failure/ordering and reconciliation tests; no real refund |

If review pressure requires more granularity, split PR2 into "request/receipt/hold" and
"operator approval/calculation" without changing the gates; PR3 remains the only code that
moves money. PRs must not touch the primary checkout's B2B/subscription work.

## 8. Risks and mitigations

- **Legal exposure from an invented withdrawal function or terms.** Keep the function
  hidden until counsel supplies the exact decisions/text; gate at route and startup;
  never treat a config flag as counsel approval. Do not fall back to "non-refundable".
- **Tax under/overcharge or wrong invoice.** Require explicit owner/accountant inputs,
  matching Price tax behaviour, no automatic Stripe Tax without approval, no invented
  registrations/rates, read-only readiness checks and a pre-enablement review. Receipts/
  invoices are provider data, not locally invented.
- **Live/test mixing and stale demo data.** Explicit mode + key prefix + livemode +
  purchase mode + filtered reads + cross-mode event guards + production-store guard.
  Backfill assumption is safe only because test was the sole existing mode; 7E/7F still
  clean the database and prove absence of demo/test credits.
- **Double refunds/grants or credits lost on provider failure.** Idempotency keys, user
  locks, one active request, provider-confirmed cancellation, idempotent ledger keys,
  read-only reconciliation, failure holds and explicit manual retries. Do not auto-retry
  with a new key.
- **Withdrawal while a call is in flight.** Hold blocks new reservations; approval waits
  for existing reservations to settle; dispute/needs-review states block the withdrawal
  refund path.
- **No market / no purchasable live flow.** 7C code alone cannot make the pricing page
  purchasable; 7D/owner enablement is a hard dependency. Do not bypass market gates or
  enable a market by flag.
- **Confirmation not delivered.** In-app receipt/audit is available, but policy
  confirmation may require email; 7E production notifications are refused today. This can
  block the 7C exit until resolved.
- **Testability vs production guard.** Production-only live mode plus the 7A legal gate
  prevents a full successful production app boot in tests. Test the builders/adapters in
  isolation with fake Stripe and assert the production refusal; do not add a production
  bypass for tests. The approved live acceptance is the only complete live proof.
- **Legacy/stale billing scope creep.** Leave the legacy order adapter and stale B2B work
  untouched; one-time packs only.

## 9. Exact owner/counsel actions needed to close 7C

**Owner/business (Stripe and operations):** activate and verify the live Stripe account;
provide the live secret key and the live pack webhook signing secret for the production
endpoint; create/confirm the three live Prices with the existing amounts/credits/validity;
provide tax treatment, Stripe Tax decision, tax registrations, product tax code and
accountant approval; configure receipt/invoice details and the required invoice format;
subscribe the webhook to the required events; approve a controlled live purchase and live
refund; enable the initial market only after 7D gates; enable production notification
delivery (7E); provide a clean production store and backups.

**Counsel:** confirm whether an in-account digital withdrawal function is mandatory and
its exact form/content; approve the withdrawal notice/confirmation wording, 14-day/window
and partial-use/rounding rules, any service-refund handling, retention/financial records,
the immediate-performance request/acknowledgment (if required), and the public tax display.
No final legal text may be invented while those decisions are open.

Engineering cannot resolve any row in §1. Until they are supplied, the correct outcome is
an implemented, tested, disabled workflow with documented blockers — not a live charge, a
live refund, or a production-enabled checkout.
