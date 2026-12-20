# Call-pack purchases and expiring credits (MVP Stage 3B)

Stage 3B implements **test-mode** call-pack checkout, purchases, one expiring credit lot
per purchase, an append-only credit ledger, reservations, derived balances and operator
credit operations. It adds no calls, scheduler/runner integration, appointment creation,
subscriptions, trials, coupons, card-data handling or live payments. The legacy
`ports.Payments` order path and `Order.MarkPaid` remain unchanged and are never used for
credit entitlement.

## Configuration and gates

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_CALL_PACKS_MODE` | `disabled` | `disabled`, `test` or `live`. `test` is development-only; `live` is production-only. Each active mode uses its own key, webhook secret and catalogue binding and never falls back to the other; `disabled` refuses leftover live-only pack inputs. |
| `INSTEADLY_CATALOGUE_MODE` | `shipping` | `shipping`, `payment_test` or `live`. `payment_test` is development-only and requires test pack mode with a test key/webhook/public URL and `calls.enabled=false`. `live` is production-only and requires live pack mode; both overlays are refused in the wrong environment. |
| `INSTEADLY_STRIPE_SECRET_KEY` | unchanged | Existing secret. `test` requires `sk_test_…`; `live` accepts a live-scoped `sk_live_…` or least-privilege restricted `rk_live_…` key. Test-scoped keys are rejected in live and live keys in test; restricted test keys remain unsupported. The prefix never selects a mode. |
| `INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET` | empty | Separate test pack webhook secret; required in test mode. |
| `INSTEADLY_STRIPE_CREDITS_LIVE_WEBHOOK_SECRET` | empty | Separate live pack webhook secret; required in live mode and must differ from the test secret. |
| `INSTEADLY_HTTP_PUBLIC_URL` | unchanged | Required to derive Checkout success/cancel URLs. Live mode requires an HTTPS origin. |
| `INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5/10/20` | empty | Three explicit, distinct live `price_…` bindings for the existing offers. Missing, duplicate or embedded test Price IDs are refused; Price IDs are never exposed in a public/owner projection. |
| `INSTEADLY_CALL_PACKS_TAX_TREATMENT` | empty | Explicit `inclusive` or `exclusive` in live; `pending_review` and empty are refused. |
| `INSTEADLY_CALL_PACKS_STRIPE_TAX` | empty | Explicit `enabled` or `disabled` owner choice. Stripe Tax is never inferred; enabling it also requires the approved product tax code below. |
| `INSTEADLY_CALL_PACKS_INVOICE_CREATION` | empty | Explicit `enabled` or `disabled` owner/accountant choice for Stripe Checkout invoice creation. |
| `INSTEADLY_CALL_PACKS_PRODUCT_TAX_CODE` | empty | Approved Stripe product tax code; required when `INSTEADLY_CALL_PACKS_STRIPE_TAX=enabled`. |
| `INSTEADLY_CALL_PACKS_TAX_DISPLAY` | empty | Explicit owner/counsel-approved live tax display text; required in live and rendered on pricing/credits. No default or final copy is invented by code. |
| `INSTEADLY_WITHDRAWALS_ENABLED` | `false` | Final consumer-withdrawal legal gate. Disabled means the final gate is off; enabling requires the explicit approval record below; config alone is never legal approval. Live pack mode requires either this final gate or the separate Stage 7F temporary gate selected by the launch authorization, so a live key/Price setup alone cannot expose live checkout. |
| `INSTEADLY_WITHDRAWALS_APPROVAL_FILE` | empty | Required owner/counsel approval record when the final gate is enabled. Strict JSON: `policy_version`, `terms_version`, `calculation_version`, `withdrawal_window_days`, `approved_by`, `approved_at` (RFC3339). It must match the final (non-provisional) published refund/withdrawal policy and terms versions; the code does not create this record. Do not set it for the Stage 7F temporary path, whose coverage lives in the launch authorization. |
| `INSTEADLY_LAUNCH_AUTHORIZATION_FILE` | empty | Stage 7F production-only strict owner launch authorization. No default; rejected outside production. It pins the legal pages/versions/identity, temporary note resolutions, market/offer IDs, deferred controls and optional temporary withdrawal coverage. See [the launch-authorization runbook](runbooks/launch-authorization.md). |

Checkout additionally requires an active server-catalogue offer with a non-null test
`stripe_price_id`, final tax treatment (`inclusive`/`exclusive`) and an enabled market with
all gates true. That rule lives in one shared `catalogue.PackPurchasable` helper used by
checkout and the public pricing renderer. The shipping seed keeps
`tax_treatment=pending_review` and the at-vienna market disabled, so shipping pricing
renders no per-pack Buy action. The development-only `payment_test` catalogue derives
every offer fact from the shipping seed and applies only the test overlay (inclusive tax,
the at-vienna test market with all gates true and the certified call language `de`). It is
not the test-only `fixture` package; the fixture shares the same overlay with its broader
language list and its own version marker. The production composition never imports the
fixture. Real test-mode Price IDs are server-only catalogue data and are never exposed in
a public/owner projection.

Normal tests use an in-repo fake Stripe HTTP server and signed synthetic webhooks. No real
Stripe/Firebase/telephony/LLM network request is made by `make verify`,
`make test-postgres` or `make web-e2e`.

## Purchase and ledger contracts

- A validated paid Checkout event creates exactly one `purchase` lot and one `grant`
  ledger entry. Replays and different paid events for the same purchase grant once.
- Expiry is the exclusive UTC instant from the Stage 1 `validity.ExpiresAt` contract using
  the provider paid-event instant and the stored market timezone. Credits are market-scoped.
- Ledger kinds are `grant`, `reserve`, `consume`, `release`, `expire`, `refund` and signed
  `adjustment`. Balances are derived from the append-only ledger plus lot/purchase state;
  there is no mutable remaining column.
- Reserve chooses the earliest-expiring eligible active lot in the request's market and
  creates one reservation. Expired/refunded lots are never reserve-eligible; a reserved
  credit may be consumed after lot expiry only by its reservation. Release after expiry or a
  full refund/lost chargeback appends a paired `expire` entry and never restores
  availability.
- An owner-scoped expiry sweep materializes due available credits. The operator CLI can
  sweep one user or all due users with explicit actor/reason.
- Full refunds and lost chargebacks revoke unreserved available credits; partial refunds are
  recorded and flagged on the purchase without automatic credit changes. Chargeback-open
  records the dispute without revoking credits. The consumer/refund/chargeback policy is a
  provisional technical default; final terms are an open gate.
- Checkout is idempotent per user/idempotency key; a reused key for another offer/market is
  `409`. A purchase has one Stripe Checkout Session; the server never accepts a client
  price/amount/session.
- Payment mismatches (currency, amount, provider references, tax treatment) mark the
  purchase `needs_review` and never grant automatically. Support reconciles.
- Every ledger write and webhook processing is idempotent; credit writes serialize per user
  in the store transaction. Postgres uses an owner row lock; local storage uses a single
  store lock for development/e2e.

## HTTP routes

All credit routes are owner-scoped, same-origin, strict JSON, `Cache-Control: no-store`.
Auth mode matrix: `off` → `501`, cookie → `404`, Firebase without a session → `401`. A
missing identity/credits service → `501`/`503`. Checkout requires the server-verified phone.
See [api.md](api.md) for the full table. The separate pack webhook
`POST /webhooks/payments/stripe/credits` is mounted only in an active test or live pack
mode with its mode-specific signature secret; bad signatures and wrong-livemode events
are `400`, unknown/ignored events are acknowledged.

No reservation/consume/release HTTP endpoint exists in 3B. Those primitives are called by
the core service (Phase 3 call lifecycle) and the operator CLI.

## Operator CLI

`cmd/insteadly-credits` uses direct store/DB access and is not mounted in the HTTP app.
Every write requires explicit `-actor`, `-reason` and `-idempotency-key` (reserve also
requires a confirmed call request owned by the user; consume/release require the
reservation id). Commands:

```text
insteadly-credits grant -user <id> -credits <n> -market <id> -timezone <tz> \
  -expires-at <RFC3339> -actor <actor> -reason <reason> -idempotency-key <key>
insteadly-credits adjust -user <id> -lot <id> -credits <signed> -actor <actor> \
  -reason <reason> -idempotency-key <key>
insteadly-credits inspect -user <id>
insteadly-credits expire [-user <id>] -actor <actor> -reason <reason>
insteadly-credits reserve -user <id> -request <id> -actor <actor> -reason <reason> \
  -idempotency-key <key>
insteadly-credits consume -user <id> -reservation <id> [-call <id>] -actor <actor> \
  -reason <reason> -idempotency-key <key>
insteadly-credits release -user <id> -reservation <id> -actor <actor> -reason <reason> \
  -idempotency-key <key>
insteadly-credits reconcile [-user <id>]
insteadly-credits live-check
insteadly-credits withdrawal-inspect -user <id> [-request <id>]
insteadly-credits withdrawal-intake -user <id> -purchase <id> -source email|post \
  -evidence <reference> -actor <actor> -reason <reason> -idempotency-key <key>
insteadly-credits withdrawal-approve -user <id> -request <id> -actor <actor> \
  -reason <reason> -idempotency-key <key>
insteadly-credits withdrawal-reject -user <id> -request <id> -actor <actor> \
  -reason <reason> -idempotency-key <key>
```

The withdrawal commands require the open legal gate and never execute a provider refund.
`withdrawal-approve` fixes the server-calculated amount and keeps the hold; PR3 adds the
separate provider refund execution/reconciliation command.

`reconcile` requires test or live pack mode and compares local purchases with the matching
Stripe mode state; live mode first refuses a store containing any test purchase. It
retrieves the Checkout Session, its PaymentIntent, latest Charge, invoice and any recorded
Dispute individually, so real non-expanded Stripe responses populate refunded
amount/receipt/dispute status rather than relying on expanded fixtures. When no local
dispute id is recorded but the provider Charge is disputed, it lists disputes by
PaymentIntent/Charge and surfaces the provider state, so a missed dispute webhook cannot
reconcile clean. It never mutates credits. `live-check` is read-only: it inspects the live key's Price
objects (active, one-time, EUR, exact amount, tax behaviour and approved product tax
code), the live pack webhook endpoint/events, tax settings/registrations and account
receipt settings for the accountant. It prints no keys or secret values, never creates a
charge/refund/tax setting and does not treat settings as legal/tax approval. There is no
HTTP admin surface. A stronger
audited support access design, approval workflow and admin console remain Phase 4.

## Migration and rollback

Migration `0006_purchases_credits.sql` is additive and depends on `0005`; it seeds no rows
and contains no Price IDs or card data. Stage 3B applied `{1,2,4,5,6}`; Stage 4A added
`0007_call_requests_scheduling.sql`; Stage 4B adds `0008_transcript_segments.sql` for the
set at that point `{1,2,4,5,6,7,8}`; version 3 stays absent. Later stages add `0009`–`0016`
(see [architecture.md](architecture.md)). Stage 7C PR1's
`0014_purchase_mode.sql` stamps every existing purchase as `test`, requires an explicit
`test`/`live` mode on new inserts and adds the provider-hosted invoice URL column. PR2's
`0015_withdrawals.sql` adds the withdrawal requests, append-only request events and
individual provider refund records without changing existing tables. PR3's
`0016_withdrawal_refund_attempts.sql` adds durable per-attempt provider refund execution
rows (attempt number, stable provider idempotency key, state, provider refund id) so an
in-flight or ambiguous provider call can be tracked across retries and cannot be abandoned
while money may still move. Rolling back code
disables pack mode/withdrawals and keeps purchased/lot/ledger/withdrawal rows for
reconciliation and audit (never drop them to roll back evidence). No down migration exists.

## Stage 6D payment-test catalogue and public purchase entry

`INSTEADLY_CATALOGUE_MODE` selects `shipping` (default) or `payment_test`. The latter is
accepted only with `INSTEADLY_ENVIRONMENT=development`, `INSTEADLY_CALL_PACKS_MODE=test`,
a `sk_test_…` key, the separate pack webhook secret, `INSTEADLY_HTTP_PUBLIC_URL` and
`INSTEADLY_CALLS_ENABLED=false`. Config loading and `app.New` both refuse it in production
or with an incomplete combination. It is selectable only at startup: no request, route,
feature toggle or admin API enables it. `cmd/insteadly-credits` uses the same mode so
inspect/expire/reconcile read the same catalogue and purchase market data as the server.

The payment-test source wraps `catalogue/embedded` and copies the snapshot, then overlays
final `inclusive` tax for the three active offers, enables at-vienna with all gates and
only the certified `de` call language, and suffixes the catalogue version with
`-payment-test`. Missing expected offers or the expected market fail startup. The shipping
seed remains unchanged and fail-closed. The test composition does not enable calls or a
real directory; Stage 6E owns any mock directory/call composition.

The public pricing page renders a per-pack **Buy** link only when the shared purchasability
rule says Checkout would accept the pack. The server-generated target is
`/app/credits?pack=<offer_id>` (and `market=<id>` only when needed to disambiguate);
content JSON still cannot supply URLs or queries. While `payment_test` is selected, pricing
shows a test-mode notice and the markets page labels the test market; there is no
Product/Offer JSON-LD. The default/shipping pricing page keeps its page-level
`/app/credits` CTA but renders no per-pack Buy action.

`/app/credits` validates `pack` and optional `market` from the URL after the server packs
load, preselects the matching market/pack, highlights and focuses the Buy control, and
never auto-opens Checkout. Unknown pack values are explained and ignored. The owner
purchase history shows pack credits/validity, status, amount/tax, refunded amount, date and
the provider receipt link only when supplied.

The separate pack webhook handles `checkout.session.completed`,
`checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`,
`checkout.session.expired`, `charge.succeeded`, `charge.refunded`,
`charge.dispute.created`, `charge.dispute.closed`, and (from PR3)
`refund.created`, `refund.updated`, `refund.failed`. `charge.succeeded` only updates
receipt/tax metadata and never grants a second lot. The host test-mode endpoint must
subscribe to this set; the live readiness check requires the refund events too.

Local verification in Stage 6D uses the in-repo loopback fake Stripe server and signed
synthetic events. The real test-mode host purchase/refund evidence remains an owner
deployment action; this branch does not deploy or claim live-mode/tax/legal readiness.

## Managed Payments and tax test-mode gate

The Stripe test account has Managed Payments enabled by default, which rejects the
catalogue test Prices because the Products do not have a final product tax code. The
test-mode `PackAdapter` therefore sets `managed_payments[enabled]=false` when creating a
test Checkout Session. This is a **test-mode account workaround only**: it is not a tax
decision, no product tax code is invented, and final tax treatment, Managed Payments/live
mode, receipts and consumer terms remain open gates. The shipping catalogue keeps
`tax_treatment=pending_review`; production checkout stays disabled.

## Stage 7C PR1 — live pack core and mode isolation

Stage 7C PR1 adds the live-mode engineering path without enabling live mode. The shipping
seed and payment-test overlay are unchanged; the production-importable
`internal/adapters/catalogue/live` source derives from the same shipping seed, replaces
only the three Price bindings and live tax treatment, rejects missing/extra offers and
never enables a market. The live catalogue therefore remains unpurchasable until 7D and
the owner gates exist: live pricing still renders no Buy action.

The pack adapter is explicitly test or live. It rejects wrong-mode keys (test keys in
live mode, live keys in test mode) and accepts a least-privilege restricted `rk_live_…`
key for the live app; it checks live Checkout sessions, Charges, Disputes, PaymentIntents,
invoices and webhook events for matching `livemode`, verifies the live Price amount/currency/one-time/tax
behaviour and approved product tax code before creating Checkout, sets Automatic Tax and
invoice creation only from explicit owner inputs (with required billing-address collection
for Automatic Tax) and keeps the test-only Managed Payments workaround out of live. Live
webhooks require the live secret and a live-mode event; test webhooks require test mode.

Every new purchase is stamped with `test` or `live`; owner history/status, operator
inspection and reconciliation are scoped to the active mode, a cross-mode event is
acknowledged without mutation, and a live production composition refuses to start over a
store containing any test purchase. The public pricing page uses the live catalogue
without test notices or test-market labels; credits render the approved tax display only
from the explicit server input and keep the test banner/provisional note only for test
mode. The public refund/withdrawal link stays as provided by 7A; no withdrawal route or
consumer refund function is added by this PR.

**Still blocked:** Stripe live business verification, live key/webhook secret, three live
Price IDs, accountant-approved tax treatment/Stripe Tax/registrations/product tax code and
receipt/invoice configuration, the live 7A legal gate, a 7D-enabled market, production
notifications/store cleanup (7E/7F), counsel's withdrawal/digital-function decisions and
owner approval for a controlled live purchase/refund. No live mode, live key, live Price,
tax setting, charge, refund or live provider call is enabled or claimed. See
[docs/evidence/phase7c/README.md](evidence/phase7c/README.md) and
[docs/runbooks/stripe-live.md](runbooks/stripe-live.md).

## Stage 7C PR2 — consumer withdrawal request and credit hold

The consumer withdrawal workflow is implemented behind an explicit legal gate. By default
no route is mounted and no button is rendered; the 7A public policy link is unchanged. The
final gate opens only from `INSTEADLY_WITHDRAWALS_ENABLED` plus an approval record whose
policy, terms and calculation versions match the final published legal pages. The shipped
refund/withdrawal policy is still provisional, so the function stays closed. Stage 7F adds
a separate temporary owner-authorized gate over the temporary published policy/terms and
the structured published policy window, selected only by the launch authorization; the
final gate remains unchanged. No counsel approval, final wording or legal conclusion is
created by this code.

Records (migration `0015_withdrawals.sql`, local and Postgres stores):

- `withdrawal_requests`: owner-scoped request and durable receipt reference, channel
  (`account`, `email`, `post`), source evidence for operator intake, status, idempotency
  key, policy/terms/calculation versions, timestamps and the calculated inputs/amount
  (`granted`, `unused`, `consumed`, `expired` credits, captured gross, prior refunds and
  refund amount). A partial unique index permits one active request per purchase.
- `withdrawal_request_events`: append-only audit trail with actor, actor kind, action,
  reason and timestamp; no card or health data. It survives account deletion through the
  same restricted financial-record references as purchases.
- `provider_refund_records`: individual provider refund row (provider refund id, amount,
  currency, status, timestamps, request/purchase links), separate from the cumulative
  `purchases.refunded_amount_minor`. PR2 writes no provider refund; PR3 owns execution.

Lifecycle:

1. **Request / receipt.** An authenticated owner submits only the purchase id, an
   idempotency key and a fresh Firebase reauth token (`POST
   /api/v1/credits/purchases/{id}/withdrawal-requests`). Ownership is enforced by locking
   the user and looking up both user and purchase id; a cross-user id is `404`. Duplicate
   keys return the same request/receipt; a different active request or a conflicting
   purchase is `409`. Operator email/post intake uses the same records and workflow with
   source/evidence and actor. The request creates an in-account receipt immediately; email
   delivery remains the 7E gate.
2. **Hold.** While a request is active (`received`, `under_review`, `manual_review`,
   `approved`), new reservations cannot use that purchase's lot. Existing reservations must
   consume/release before approval. `GET /credits/balance` reports held credits separately
   from available/reserved. The hold is a status flag and does not change the ledger.
3. **Approval / calculation.** An explicit operator command (`withdrawal-approve`) fixes
   the amount. It materializes due expiry, requires no open reservation on the lot, blocks
   `needs_review`/open/chargeback-lost/refunded purchases, and records:
   `unused = ledger-derived available at approval`, `consumed = consumed credits`,
   `expired = expired credits`, and
   `refund = min(floor(captured_gross * unused / granted), captured_gross - prior_refunds)`.
   `calculation_version=pro-rata-floor-v1`; tax rates/registrations are never synthesized.
   A zero amount closes the request with `closed_no_refund` and releases the hold. Approval
   never calls a provider and never cancels credits.
   `refunded` and `closed_no_refund` are final: a later request for that purchase is a
   conflict and creates no second receipt. A `rejected` request is the only terminal case
   that may be re-requested with a new client idempotency key (the UI shows the action only
   for that case).
4. **Provider-confirmed result.** Only a recorded provider-success result for the
   approved amount/currency closes the request as `refunded` and appends one idempotent
   `refund` ledger entry for the unused credits (capped by still-available credits, keyed
   by the request). A failed/pending result keeps the hold; a pending or succeeded provider
   refund blocks rejection/abandonment so a later provider success cannot be lost. Only a
   failed/canceled result permits an explicit reject that closes the request and releases
   the hold. Full-refund/lost-chargeback webhook revocation and this cancellation are
   idempotent in either order. PR2 alone exposed no Stripe Refund call; PR3 adds the
   explicit operator execution command and signed refund-event handling below.
   Operator approve/reject idempotency keys are stored on the append-only audit event and
   deduped durably. Every successful operator decision—including a no-op approve/reject on
   an already-decided request—records and consumes its key; the same key/request/actor/action
   replays, and reuse for another request/action conflicts. A call that returns a state or
   blocked error does not consume a key. Every operator/provider lifecycle path enforces the
   active purchase mode before early returns or mutations.

Operator CLI: `withdrawal-inspect`, `withdrawal-intake`, `withdrawal-approve` and
`withdrawal-reject`, all requiring the enabled gate. No amount is accepted from the CLI.
The withdrawal runbook documents the owner/counsel inputs and blocked state.

## Stage 7C PR3 — refund execution and reconciliation

PR3 adds the only code that can move refunded money, still behind the explicit withdrawal
legal gate and the owner/counsel/Stripe inputs. Approval (`withdrawal-approve`) remains
separate: it fixes the server amount and hold and never calls Stripe. Execution is a second
explicit operator action (`withdrawal-refund`, alias `withdrawal-execute`) that requires
`-confirm`, a `test` or `live` pack mode matching the purchase, an approved request, the
stored PaymentIntent and the open gate. It prints the purchase, request, approved amount,
currency, original-method target (the stored PaymentIntent) and provider status. No HTTP or
customer route can execute a refund, and live mode never auto-refunds.

- **Stripe Refunds adapter.** `PackAdapter.CreatePackRefund` refunds only the purchase's
  stored PaymentIntent (original method; no alternative destination, transfer or card
  data). It verifies the purchase/adapter mode, PaymentIntent `livemode`, currency,
  refundable state, a positive captured `amount_received`, the amount cap against captured
  funds, and requires the returned refund id/amount/currency/status and matching parent
  PaymentIntent (a response without one is rejected). Stripe's Refund object has no
  `livemode` field; the signed event `livemode`, the parent PaymentIntent and the purchase
  mode are checked instead. Metadata carries `purchase_id`, `withdrawal_request_id` and
  `withdrawal_refund_attempt_id`. The provider idempotency key comes from the durable
  attempt: attempt 1 uses `pack-refund:<request-id>`, a new attempt after a terminal
  failed/canceled result uses `pack-refund:<request-id>:<attempt-number>`, and a retry of
  an uncertain (API timeout) attempt reuses that same attempt/key. A reused Stripe key
  returns the stored result, so a failed refund is never retried with the old key.
  Definitive pre-create failures (local validation/PaymentIntent read or a provider 4xx
  rejection before a refund is created) are distinguishable via
  `ports.ErrRefundNotSubmitted`; on a fresh attempt they mark the attempt failed so a
  corrected attempt or rejection is possible. On a reused `in_progress`/`submitted` attempt
  the definitive-failure shortcut is never applied: an earlier timed-out/5xx same-key call
  may have succeeded (and a same-key retry can receive a 4xx while the original is still
  processing), so the attempt stays unresolved until a provider result/signed event
  resolves it. Network/timeout and post-create failures remain ambiguous and retain the
  attempt.
- **Signed refund events.** The pack webhook normalizes `refund.created`, `refund.updated`
  and `refund.failed` (provider refund id, amount, currency, status, PaymentIntent and
  purchase/request metadata). Live mode requires the live secret and a live event; a
  wrong-mode event is acknowledged without mutation. Unknown events are acknowledged.
  Refund metadata without a withdrawal request is ignored for credit mutation (an
  out-of-band dashboard refund is reconciled, not converted into a withdrawal). Events with
  an unknown/mismatched request, wrong amount/currency or non-approved state do not cancel
  credits. Duplicate event ids are fenced by `processed_stripe_events`; duplicate refund
  ids/status updates are idempotent.
- **Durable attempt, release safety and retries.** Each explicit execution commits a
  durable `withdrawal_refund_attempts` row under the user lock before the provider call.
  `withdrawal-approve` and `withdrawal-refund` remain separate, but the provider call now
  runs while that user lock is held: a concurrent dispute/`needs_review` change cannot race
  past the pre-check to reach the provider. The attempt is `in_progress` during the call
  and after an ambiguous provider API error/timeout; `withdrawal-reject` and every other
  release path refuse while an attempt is `in_progress`, `submitted` (provider pending) or
  `succeeded`, or while a provider refund row is pending/succeeded. A later signed provider
  success still settles the request and cancels unused credits; an uncertain retry reuses
  the same attempt and provider idempotency key. Only a provider-confirmed
  `failed`/`canceled` result is terminal and permits an explicit new attempt (new provider
  key) or abandonment. Each new attempt stores its operator idempotency key: repeating the
  same `withdrawal-refund -idempotency-key` replays/conflicts instead of starting another
  provider attempt, so a new explicit attempt requires a new operator key. An uncertain
  retry of an `in_progress`/`submitted` attempt must reuse the same operator key; a
  differing key is a conflict rather than being silently left unrecorded. Provider refund
  rows are also terminal-status sticky: a late unordered `pending`/`refund.created` event
  after a terminal failed/canceled row never reopens it; only a provider-confirmed success
  may prevail over a terminal failure. The CLI bounds the execution call with a 30-second
  timeout; a timeout is an ambiguous result, not a failure that releases the hold. The
  provider call intentionally runs inside the bounded per-user transaction (the CLI limits
  it to 30s): operators must keep Postgres `statement_timeout` and
  `idle_in_transaction_session_timeout` disabled or above 30s; the local store holds its
  in-process lock for the same bounded call. An open dispute,
  `needs_review`/chargeback-lost/refunded purchase or missing stored PaymentIntent blocks
  execution before any provider call.
- **Provider result and credits.** A provider-confirmed `succeeded` refund closes the
  request as `refunded` and appends one idempotent `refund` ledger entry keyed by the
  request for the unused credits (capped by still-available credits). Pending/failed/
  canceled results keep the `approved` hold and append no credit cancellation. A failed
  provider call returns an error and is audited without consuming the operator key; a
  provider-returned failed/canceled result consumes no successful-execution key and can be
  retried with a new explicit action/new provider attempt key or abandoned with
  `withdrawal-reject`, which releases the hold. A provider API error or pending/failed
  result is never treated as a successful refund, and no credit is restored because none
  was cancelled before provider success.
- **Financial rows.** `provider_refund_records` stores the provider refund id, amount,
  currency, status, timestamps and request/purchase/user links; `Purchase.RefundedAmountMinor`
  remains the cumulative charge-level amount. The operator `withdrawal-inspect` output and
  owner withdrawal receipt remain read-only.
- **Reconciliation.** `reconcile` (mode-scoped, read-only) lists refunds by the stored
  PaymentIntent through the adapter and now reports each withdrawal request, durable refund
  attempt, local provider refund row and provider refund match/mismatch, including
  local-refund/provider-missing, provider-success/local-settlement gaps, missing credit
  cancellation, amount/currency/status/refund-id differences and unresolved
  `in_progress`/`submitted` attempts (so a stuck/ambiguous attempt is visible). It never
  auto-refunds or mutates credits.
  The existing session/charge/dispute/receipt checks remain. `live-check` also requires
  the `refund.created`, `refund.updated` and `refund.failed` webhook subscriptions.
- **UI/API.** The owner withdrawal list adds `provider_refund_status`
  (`pending`/`succeeded`/`failed`/`canceled`) derived deterministically from all server
  rows: a confirmed success always wins, a pending row wins over a terminal failure, then
  the most recently updated failed/canceled row with provider refund id as tie-breaker.
  The account page shows a "Refund status" column; provider refund ids and amounts stay
  internal. The customer still sees the request status (received/under review/approved/
  refunded/etc.). Email confirmation remains blocked on 7E and the legal gate.

Tests use only the in-repo fake Stripe server and signed synthetic events: execution
idempotency, confirmation, failure/retry/abandonment, event ordering and duplicates,
cross-mode purchases/events, amount/currency mismatches, refusal before provider calls,
financial rows and reconciliation mismatches. No real Stripe call, live charge, live
refund, live key, live Price, tax setting or production enablement was performed. The
limited live acceptance remains **blocked** on owner/counsel/tax/live-account gates.

## Test-mode evidence

The three test-mode Products/Prices were created and verified by the owner before merge
(one-time EUR, matching the server catalogue) and their non-secret Price IDs are recorded
in `internal/adapters/catalogue/embedded/catalogue.json`.

**Operator test-mode purchase/refund run (post-merge, 2026-12-19):** a real Stripe-hosted
Checkout test purchase completed for the 5-call pack (€3.99): checkout session
`cs_test_a0vRHEf6wCYaq3QnJDQWedPJi1Cw2i9ol26YnHWzIrpVJjMyE4vuf0paim`, payment intent
`pi_1UoCNOV05U9fZyxlYMTQzo4u`, purchase `0ab421796077c18fc68ac867fea36a58`. The forwarded
signed webhook granted exactly one lot of 5 credits and a grant ledger entry; the UI showed
the purchase paid, receipt and expiry. A full test refund `re_1UoCO6V05U9fZyxlIWZEKi5l`
(€399) was then created; the forwarded `charge.refunded` webhook marked the purchase/lot
refunded, reduced available credits to 0 and added the refund ledger entry. No live mode,
live charge, real card data or real user was used. **Dispute evidence remains unrun, so G4
is not fully closed; tax/consumer/refund/credit-expiry terms and legal approval remain
open.**

### Gated real test-mode fixture runbook (§9.6)

The normal Playwright fixture always uses the in-repo fake Stripe server. A **test-only**
env-gated mode in `internal/httpapi/e2e_account_fixture_test.go` serves the same SPA/API,
fixture identity/legal/test catalogue and seeded-session endpoint, but constructs the real
test-mode `PackAdapter` with env-supplied keys and **no fake BaseURL**. The selector is
`INSTEADLY_E2E_REAL_STRIPE=1` and is read only inside that `*_test.go` process; it is not a
production config setting (the strict production registry rejects it, and production
composition cannot select the fixture). Normal `make web-e2e` runs fake/loopback-only.

Required local secrets (never committed, echoed or logged):
`INSTEADLY_STRIPE_SECRET_KEY=sk_test_...` and
`INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET`. For `stripe listen` forwarding, use the signing
secret printed by the CLI (or a test-mode webhook endpoint secret configured for the same
fixture URL).

```bash
# Terminal 1 — start the test-only fixture with the real test-mode adapter.
# Keys come from the local secret environment; do not print them.
export INSTEADLY_E2E_ACCOUNT_FIXTURE=1
export INSTEADLY_E2E_ACCOUNT_PORT=18082
export INSTEADLY_E2E_REAL_STRIPE=1
# INSTEADLY_STRIPE_SECRET_KEY and INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET must be set
# in this process (sk_test_... only; the adapter rejects live/restricted-live keys).
go test -tags webembed ./internal/httpapi \
  -run '^TestE2EAccountFixtureServer$' -count=1 -timeout 0

# Terminal 2 — forward Stripe test-mode events to the separate pack webhook.
stripe listen --forward-to 127.0.0.1:18082/webhooks/payments/stripe/credits
```

Then seed a test-only verified session and open the credits screen:

```text
http://127.0.0.1:18082/__e2e/seed-session?email=<synthetic-email>&uid=<synthetic-uid>&phone=verified
http://127.0.0.1:18082/app/credits
```

Choose a pack, complete the **Stripe-hosted test Checkout** in the browser with Stripe
test-card data (Stripe handles the card; Insteadly stores no card data), return to
`/app/credits`, and verify: the purchase is `paid`, exactly one expiring lot and one
`grant` entry exist, the balance/ledger/expiry show the server values, and replaying the
same event does not double-grant. The success URL alone never grants.

To exercise the full-refund path, refund the purchase's recorded test PaymentIntent from
the operator environment (find it in the test fixture purchase record/Stripe test
Dashboard; never print the key):

```bash
stripe refunds create --payment-intent pi_test_...
```

Confirm the signed `charge.refunded` event changes the purchase to `refunded` and revokes
unreserved available credits in the balance/ledger. The operator reconciliation report can
be run in a clean environment without the fixture selector:

```bash
env -u INSTEADLY_E2E_REAL_STRIPE \
  INSTEADLY_CALL_PACKS_MODE=test \
  INSTEADLY_CATALOGUE_MODE=payment_test \
  INSTEADLY_STRIPE_SECRET_KEY=sk_test_... \
  INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_... \
  INSTEADLY_HTTP_PUBLIC_URL=http://127.0.0.1:18082 \
  go run ./cmd/insteadly-credits reconcile
```

This PR does **not** run the real purchase/refund; the owner runs the gated evidence after
review. No real Stripe object, charge or card data is created by normal tests.

Open gates that remain open: G4 Stripe test-mode purchase/refund evidence; tax/consumer/
refund/credit-expiry terms; legal review; production auth/legal identity; G1 call consent;
G2 real directory; real phone verification provider; AI provider/data-protection approval;
deployment/secret store/distributed limits. Code completion is not a Phase 2 exit.

## Stage 4A call-request integration

Migration `0007_call_requests_scheduling.sql` adds one-outstanding-reservation and unique
call-ID constraints and the scheduler integration. Stage 4A's applied set was
`{1,2,4,5,6,7}`; Stage 4B adds the additive `0008_transcript_segments.sql` (set at that
point `{1,2,4,5,6,7,8}`) without changing any credit semantics or ledger rule; version 3 remains
absent.

- The calls scheduler reserves one credit when the next attempt is scheduled (for its
  stable `CallID`), before the attempt becomes runnable, and holds it through any allowed
  window wait/backoff. A request that cannot reserve enters `needs_credits` and is retried;
  it never dials without a durable reservation. `Reserve` accepts only `confirmed` or
  `needs_credits`, rejects a second outstanding reservation or an already-used call ID, and
  enforces the card's consumed-credit `max_credit_spend`. The request ownership, eligible status
  and call-link recheck happen inside the per-user lock/transaction; owner pre-dial cancel uses
  the same user lock and releases any outstanding request reservation.
- The scheduler is the sole orchestrator of the existing `Consume`/`Release` primitives and
  writes no ledger rows itself. Deterministic keys are `call-reserve:<attempt>`,
  `call-consume:<attempt>` and `call-release:<attempt>`. Finalization and crash recovery
  are idempotent and use the unique appointment/reservation fences.
- **Exact charge rule:** one credit per connected call. Connected booked/callback outcomes
  and connected non-system conversational failures consume. A connected abort consumes only
  for trusted connected sources `consumer`, `far_end` (practice) or `agent` (or an
  engine/provider-classified connected abort). Connected aborts with unknown/empty source
  and trusted `system`/`operator`/`runner_shutdown`/`kill_switch` sources release as a
  system-failed/unattributed result. Pre-connect failure (busy, no-answer, rejected before
  answer, dial/provider failure, no usable session), runner operational error,
  `failed/error`/timeout/abandoned attempt and invalid booked-outcome validation release.
  No-answer, busy, pre-connect failure and system-failed remain the free classes. There is
  **no free consumer-abort default**: a connected owner cancellation consumes because the
  call connected, unless final consumer/legal terms later change this deliberately.
- Callback is terminal and does not reserve another credit. Owner pre-dial cancellation
  releases any reservation and places no call. A connected consumer-cancelled in-flight
  call consumes; a not-connected cancellation releases. The operator switch and all kill-
  switch/runner-shutdown aborts release.
- **Late owner cancel precedence:** the cancel fence is decided before the credit step and
  is serialized with owner cancel under the same per-user lock/transaction. A durable
  owner cancel converts only a retryable/non-terminal attempt into
  `completed/aborted` with source `consumer`; terminal engine outcomes keep their own
  outcome, source and credit treatment (booked/callback consume; trusted terminal
  system/operator/runner-shutdown/kill-switch/consumer aborts follow the table above;
  connected terminal non-system failures such as `rejected` on a specific practice
  consume; system-failed terminals and `appointment_invalid` release). Finalization
  persists a durable crediting plan before the credit step, commits the idempotent
  consume/release, and only then writes the request/attempt finalization; owner cancel is
  blocked while any attempt for the request is crediting. Recovery resumes the plan and
  re-applies the idempotent credit action, so a failure after the plan or after the credit
  commit leaves recoverable work and never marks an attempt finalized without its ledger
  action or double-applies it. A late cancel never rewrites a terminal outcome. A provably
  never-dialed attempt releases its reservation and follows the pre-connect retry policy;
  only an attempt that may have connected terminalizes without retry.
- Final consumer/tax/refund/credit-term approval remains **open**; the rule above is the
  approved Stage 4A technical default and is not a legal sign-off or a Phase 3 exit.


## Stage 5A scheduled credit-expiry notifications

The existing reservation/consume/release/expiry rules are unchanged. When
`INSTEADLY_CREDIT_EXPIRY_INTERVAL` is positive, the notification loop calls the existing
`ExpireDueAll` before deriving `credit_expired`/optional `credit_expiring` events from
the resulting ledger facts and currently available lots. The default is off; when off, no
expiry or reminder is claimed. No new expiry rule or legal period is added. See
[notifications](notifications.md).

## Stage 5B financial retention and operator report

Financial records remain retained in 5B; financial purge is code-disabled and the policy
loader refuses `financial_records.purge=true`. Migration `0011_retention_deletion.sql`
detaches only the call-request reference from `credit_reservations` and
`credit_ledger_entries` (`ON DELETE SET NULL`), so a health call request can be deleted
while purchases, lots, reservations, ledger rows and processed Stripe-event fences stay
for reconciliation and idempotency. Credit reserve/consume/release/expiry semantics are
unchanged. Account data deletion keeps financial rows and the tombstoned user row; the
owner export includes an owner projection of purchases, lots/balance, ledger and
reservations without internal actor/reason/idempotency fields or other users' data.

`insteadly-credits report` is a read-only PII-free operator summary (purchases by status/
tax/refund/dispute, needs-review, ledger grant/reserve/consume/release/expire/refund/
adjustment counts and credits, lots and lots approaching an owner-supplied `--horizon`,
and a simple paid-purchase-without-lot reconciliation mismatch count). It calls no payment
provider. Existing reconcile behavior and the open tax/dispute/refund/credit-term gates
are unchanged. See [docs/runbooks/retention-deletion.md](docs/runbooks/retention-deletion.md).
