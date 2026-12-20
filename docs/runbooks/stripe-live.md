# Stripe live pack readiness and consumer withdrawal/refund (Stage 7C)

This runbook is for the **owner-supervised** live pack enablement and the explicit
withdrawal/refund workflow after the Stage 7C blockers are supplied. Stage 7C PR1 adds the
live engineering path, PR2 the legal-gated withdrawal request/hold, and PR3 the explicit
provider refund execution and reconciliation. Live mode is still not enabled, no live
key/Price/tax setting exists in the repository, no live charge or refund has been made,
and production checkout remains unavailable until the gates below close. Readiness is not
legal, tax, accountant or counsel approval.

## Owner inputs (all explicit, no defaults)

Set only after the matching decision is recorded:

| Input | What the owner must supply |
|---|---|
| `INSTEADLY_STRIPE_SECRET_KEY` | A least-privilege restricted live key (`rk_live_…`) for the app. A full-access `sk_live_…` key is accepted but is not required or recommended. A test key is rejected in live mode. Business verification complete. |
| `INSTEADLY_STRIPE_CREDITS_LIVE_WEBHOOK_SECRET` | Signing secret for the production pack endpoint; distinct from the test endpoint secret. |
| `INSTEADLY_HTTP_PUBLIC_URL` | HTTPS production origin used for Checkout return URLs and the webhook URL. |
| `INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5/10/20` | Three live one-time EUR Price IDs for the existing 5/€3.99/1 month, 10/€6.99/3 months and 20/€12.99/6 months offers. Do not create new prices or alter credits/validity. |
| `INSTEADLY_CALL_PACKS_TAX_TREATMENT` | Accountant-approved `inclusive` or `exclusive`. `pending_review` is refused. |
| `INSTEADLY_CALL_PACKS_STRIPE_TAX` | Explicit `enabled`/`disabled` decision; enabling also needs registrations and the approved product tax code. |
| `INSTEADLY_CALL_PACKS_PRODUCT_TAX_CODE` | Approved Stripe product tax code when Stripe Tax is enabled. |
| `INSTEADLY_CALL_PACKS_INVOICE_CREATION` | Explicit `enabled`/`disabled` decision after the accountant confirms the required invoice/receipt format, including any Italian e-invoice requirement. |
| `INSTEADLY_CALL_PACKS_TAX_DISPLAY` | Final owner/counsel-approved customer tax display text. No final copy is invented in code. |
| `INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE` | Required for the 7F temporary checkout-only launch: owner-approved customer notice that calls are not yet available and credits cannot be used until the 7D call launch, with the refund/withdrawal route. No copy is invented in code. |

### Restricted live key (least privilege)

The app accepts a restricted live key (`rk_live_…`) in live mode; test mode still requires
`sk_test_…`, and a test-scoped key is rejected in live mode. The key prefix never selects
the mode: `call_packs.mode=live`, `catalogue.mode=live`, the live webhook secret and the
adapter's `livemode` checks still decide.

Create a restricted live key with only the permissions the deployment uses:

- Checkout Sessions: write (create/retrieve hosted Checkout);
- PaymentIntents: read (checkout/refund target verification);
- Charges: read and refund write (charge/refund state and explicit refunds);
- Refunds: read/write (execution, event reconciliation, refund listing);
- Disputes, Invoices and Prices/Products: read (reconciliation and live Price/readiness);
- Webhook Endpoints, Tax Settings/Tax Registrations and Account: read for the owner's
  read-only `live-check` (or use a separate least-privilege operator key for that check).

The runtime app key does not need account-wide write access beyond checkout/refund
operations. Do not use an unrestricted key merely to make `live-check` pass, and never
print or commit any key. The adapter uses the SDK `StripeClient` with the SDK's current API
version, creates Checkout without `payment_method_types` (Stripe decides methods), requires
signed webhooks, and applies tax/invoice settings only from explicit approved inputs.

Under the 7F temporary launch authorization the separate temporary withdrawal gate and
the scoped at-vienna/three-offer checkout resolver are used; the final `INSTEADLY_WITHDRAWALS_ENABLED` gate stays separate and the public market remains call-unavailable.

Live mode also requires `INSTEADLY_CALL_PACKS_MODE=live`,
`INSTEADLY_CATALOGUE_MODE=live`, production environment, Firebase auth, Postgres storage,
`auth.mode=firebase` and the Stage 7A production legal gate. The legal gate remains ahead
of live startup; do not add a bypass.

## Webhook endpoint and events

Configure the production endpoint `POST https://<origin>/webhooks/payments/stripe/credits`
with the live signing secret above. Subscribe to:

- `checkout.session.completed`
- `checkout.session.async_payment_succeeded`
- `checkout.session.async_payment_failed`
- `checkout.session.expired`
- `charge.succeeded`
- `charge.refunded`
- `charge.dispute.created`
- `charge.dispute.closed`
- `refund.created`
- `refund.updated`
- `refund.failed`

The handler rejects bad signatures and wrong-mode (`livemode`) events. Unknown events are
acknowledged. Refund events carry no card data; the adapter links them through the
`purchase_id`/`withdrawal_request_id` metadata of the explicit refund. Stripe's Refund
object has no `livemode` field, so the signed event `livemode`, the parent PaymentIntent
and the mode-stamped purchase are checked instead.

## Read-only readiness check

After setting the config, run:

```text
insteadly-credits live-check
```

It uses GET/list calls only: it verifies the live key by checking live-mode Price objects,
checks the three Price bindings (active, one-time, EUR, exact unit amount, matching tax
behaviour and approved product tax code), inspects the live pack webhook endpoint and its
event subscription, and reports account tax settings/registrations and receipt/invoice
settings for the accountant. It prints no key or webhook secret, creates nothing, charges
nothing and performs no refund. A non-ready report exits non-zero. Presence of settings is
not approval.

## Consumer withdrawal/refund execution (owner/counsel gate required)

The consumer withdrawal function stays closed until the explicit legal gate
(`INSTEADLY_WITHDRAWALS_ENABLED` plus an approval record matching final policy/terms
versions) is open. Stage 7F adds a separate temporary owner-authorized gate over the
temporary published policy/terms and structured policy window with
`counsel_reviewed:false`; it is selected only by the launch authorization (leave
`INSTEADLY_WITHDRAWALS_ENABLED` off and do not set `INSTEADLY_WITHDRAWALS_APPROVAL_FILE`
for the temporary launch). See [launch-authorization.md](launch-authorization.md) and
[withdrawals.md](withdrawals.md). The final gate is unchanged. While neither gate is
open, the account routes and operator commands refuse and no UI action is shown. Do not
enable live checkout while the digital-withdrawal decision is unresolved.

With the gate open and the owner-approved inputs above:

1. **Request/receipt** (`withdrawal-intake` for email/post or the authenticated account
   route) creates the durable request and holds unused credits. Approval and execution are
   separate and explicit.
2. **Approve** `withdrawal-approve` fixes the server-calculated amount and keeps the hold.
   It never calls Stripe.
3. **Execute** only after reviewing the receipt and provider target:

   ```text
   insteadly-credits withdrawal-refund -user <owner> -request <request-id> \
     -actor <operator> -reason <reason> -idempotency-key <operator-key> -confirm
   ```

   (`withdrawal-execute` is an alias.) The command prints the purchase, request, approved
   amount/currency, stored PaymentIntent target and provider status. It refunds only the
   original PaymentIntent with purchase/request/attempt metadata; it never accepts an
   amount/currency/PaymentIntent from the operator. A durable attempt is committed before
   the provider call (and the call is bounded by a timeout). A failed/canceled provider
   result keeps the hold for an explicit new attempt with a new provider idempotency key
   and a new operator idempotency key, or `withdrawal-reject` abandonment; pending keeps
   the hold until a signed refund event settles it. An ambiguous API error/timeout keeps
   the attempt in progress and blocks abandonment; retry the same attempt/key or let a
   signed success settle it. Definitive pre-create validation/permission/4xx failures mark
   a fresh attempt failed (no refund was sent), so a corrected attempt or reject is
   possible; on a reused in-progress/submitted attempt they do not release the hold because
   an earlier same-key call may have succeeded. Repeating the same operator key
   replays/conflicts rather than starting another provider attempt; an uncertain retry
   must reuse the same operator key. The provider call is bounded by the 30s command timeout; verify Postgres
   `statement_timeout` and `idle_in_transaction_session_timeout` are disabled or above 30s
   before live use. `-confirm` is required and the command refuses a test/live mismatch.
4. **Confirm** from signed refund events and `insteadly-credits withdrawal-inspect`; the
   account page shows request status and `provider_refund_status`. A provider-confirmed
   success cancels only the unused credits through one idempotent ledger entry. Stage 7E
   PR1 implements approved withdrawal receipt/status confirmation triggers, but email
   confirmation remains blocked on the approved 7E notification policy, sender and legal
   wording gate and is not promised here.
5. **Reconcile** with `insteadly-credits reconcile`. It is read-only and mode-scoped. It
   lists provider refunds by PaymentIntent and reports local-refund/provider-missing,
   provider-success/local-settlement and credit-cancellation gaps (plus the existing
   session/charge/dispute/receipt checks). It never auto-refunds. `withdrawal-inspect`
   shows the request events, durable refund attempts and provider refund rows without
   mutating them.

The account route/UI, operator approval/execution and provider events all require the
same mode-stamped purchase. A live event never mutates a test purchase and vice versa.
No live refund or live acceptance is run by the engineering branch; only the owner-approved
controlled live purchase/refund after all gates may do so.

## Blocked until supplied (do not invent)

- Stripe live account verification, live secret key and live pack webhook signing secret.
- Three live Price IDs matching the existing offers; no new prices, credits or validity.
- Accountant-approved tax treatment, Stripe Tax decision/registrations/product tax code,
  receipt/invoice format and details.
- Final 7A legal identity/documents and production legal gate.
- An enabled 7D market with all gates including `payment_tax_ready`; with no market the
  live pricing page correctly shows no Buy action and live Checkout is unavailable.
- Production notifications (7E), a clean production store with no test purchases/credits
  and backup/retention evidence (7E/7F).
- Counsel's digital-withdrawal function, wording, window/partial-use/rounding and
  immediate-performance decision; the live checkout gate must not be enabled while these
  are unresolved.
- Owner approval for a controlled live purchase and subsequent live refund.

The live store guard refuses to start over any `test`-mode purchase. Emergency disable:
set `INSTEADLY_CALL_PACKS_MODE=disabled` (and remove the live pack inputs from the active
environment); do not delete financial/credit records. Disabling pack mode or the
withdrawal gate stops new actions but keeps purchases, credits, withdrawal requests and
provider refund records for reconciliation/audit.

No live charge, live refund, live mode activation or production deployment was performed
by Stage 7C PR1–PR3. Live acceptance remains blocked on the owner/counsel/tax/live-account
gates in the plan §1/§6.
