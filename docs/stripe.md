# Stripe Billing and Invoicing

This document records the Stripe integration plan for Insteadly and the backend slice
implemented from it. It is the reference for the recurring-revenue path; the MVP product
definition in [`docs/mvp/README.md`](mvp/README.md) still describes the earlier one-time
call-pack strategy.

## Business context and decisions

- **Business:** Insteadly, an Austrian direct B2B SaaS. The AI voice assistant phones
  clinics and books medical appointments; clinics pay Insteadly.
- **Stripe products:** Billing and Invoicing.
- **Collection surface:** the web app, using Stripe-hosted Checkout and the Stripe
  Customer Portal. Checkout is not rebuilt as a custom payment form.
- **Pricing assumption used for the plan:** a flat monthly clinic plan in EUR, not
  per-seat or usage-based. The price itself is deliberately not hard-coded; it is a
  Stripe Price id in `INSTEADLY_STRIPE_SUBSCRIPTION_PRICE_ID`.
- **Lifecycle:** Stripe-hosted Checkout creates the subscription, the Customer Portal
  lets clinics update/cancel, and Stripe handles renewal, Smart Retries, and dunning.
- **Sales-led deals:** annual/net-terms clinic deals can be sent as standalone invoices
  through the Invoicing API. Stripe Quotes are the recommended next step for multi-phase
  sales-led contracts.
- **Tax:** the plan selects Stripe Tax with VAT collection. The code does **not** enable
  `automatic_tax` yet because it must only be enabled after the Austrian/EU tax
  registrations exist; otherwise Stripe collects no tax while the app looks tax-enabled.
  Complete the [Stripe Tax setup](https://docs.stripe.com/tax/set-up-stripe-tax) and then
  enable it on the Prices, Checkout sessions, and invoices.
- **Environments:** use test mode now and a separate live-mode setup for production.
  Sandboxes are preferable for new development once the plan supports them.

The Stripe implementation planner accepted this guide with the hosted-web,
subscription-Checkout, Customer Portal, recurring-invoice, hosted-invoice, and
webhook-driven reconciliation paths. It returned no dedicated Invoicing blueprint, so the
Invoicing pieces below were checked against current Stripe documentation in addition to
the planner output.

## Existing integration review

Before this change, Insteadly already had a working Stripe **one-time** payment adapter:

- Stripe Checkout Sessions in `payment` mode for one order and one Price id.
- Signature-verified `checkout.session.completed` webhook, raw-body verification, and a
  durable unique payment reference on the order.
- Stub payments that exercise the same domain `MarkPaid` seam for credential-free local
  development.

That is a sound starting point, but it was not a Billing or Invoicing integration. The
main gaps against the plan were:

1. No subscription Checkout, Customer Portal, or Stripe Customer link on the account.
2. No Billing lifecycle events (`customer.subscription.*`), recurring invoice events
   (`invoice.paid`, `invoice.payment_failed`), or local subscription/invoice state.
3. No standalone Invoicing API for net-terms clinic bills.
4. One-time fulfillment treated `checkout.session.completed` as paid without checking
   `payment_status` or handling delayed payment methods. It could fulfill an unpaid SEPA
   or similar session.
5. The one-time webhook treated any metadata-free session as an order reference, which
   would be wrong once subscription sessions carry a user id.
6. No `integration_identifier` on Checkout sessions for Dashboard flow attribution.

## What is implemented

### Subscription checkout

`POST /api/v1/billing/checkout` (cookie-authenticated) creates a hosted Checkout Session
with `mode=subscription` and returns its redirect URL. It:

- uses `INSTEADLY_STRIPE_SUBSCRIPTION_PRICE_ID`;
- passes the account's existing Stripe customer, or creates one from the account email;
- writes `user_id` into session and subscription metadata;
- uses the flexible billing mode and a flow-specific integration identifier;
- redirects success to the dashboard with `billing=success` and cancellation back to the
  dashboard;
- refuses to start a second subscription when a local active/trialing/past-due/unpaid or
  paused subscription is already recorded.

The Stripe customer id is not invented locally: the verified `checkout.session.completed`
webhook records it (and the subscription id/status) on the user.

### Customer Portal

`POST /api/v1/billing/portal` (cookie-authenticated) creates a Stripe Customer Portal
session for the linked customer and returns its redirect URL. A missing customer is a
`409`; the client should start Checkout first.

### Account billing state

A user now has an optional `billing` object in `/api/v1/auth/me` and the user API:

```json
{
  "billing": {
    "customer_id": "cus_...",
    "subscription_id": "sub_...",
    "subscription_status": "active",
    "current_period_end": "2027-01-18T00:00:00Z",
    "latest_invoice_id": "in_...",
    "latest_invoice_status": "paid",
    "latest_invoice_url": "https://invoice.stripe.com/..."
  }
}
```

This is a minimal link/status mirror, not a second billing system. Stripe remains the
source of truth. The store is local JSON in the local adapter and a `users.billing` JSONB
column in Postgres (migration `0003_user_billing.sql`).

### Billing and Invoicing webhook handling

The existing signed endpoint `/webhooks/payments/stripe` now handles both flows. A single
Stripe endpoint can subscribe to the payment and Billing events; the adapters ignore the
events that belong to the other flow.

Handled events:

- `checkout.session.async_payment_succeeded` for one-time payments;
- `checkout.session.completed` for one-time payments **only when**
  `payment_status != unpaid`;
- `checkout.session.completed` for subscription Checkout
  (`customer`, `subscription`, and initial invoice linkage);
- `customer.subscription.created`, `.updated`, `.deleted`;
- `invoice.paid`, `invoice.payment_failed`.

Subscription and invoice state is fetched fresh from Stripe before it is stored, rather
than trusting a potentially old event snapshot. Signature failures return `400`; transient
Stripe lookup failures return `500` so Stripe retries; an unknown local order/account is
acknowledged to stop redelivery. A stored customer mismatch rejects the event.

Still recommended for production: subscribe to `charge.dispute.created`,
`charge.refunded`, and `radar.early_fraud_warning.created`, then resolve the affected
subscription through the Stripe object graph and revoke the appropriate access. The
current slice does not yet act on those risk-side events.

### Standalone Invoicing API

`POST /api/v1/billing/invoices` is a machine endpoint, separate from the customer-facing
Checkout flow. It requires:

- `INSTEADLY_API_KEY` as `Authorization: Bearer ...`;
- an `Idempotency-Key` header (required, not optional);
- JSON:

```json
{
  "user_id": "<32-hex account id>",
  "description": "Clinic pilot — October",
  "amount_cents": 4900,
  "currency": "eur",
  "days_until_due": 30
}
```

It creates or reuses the account's Stripe customer, adds an invoice item, creates an
invoice with `collection_method=send_invoice`, finalizes it, sends it, and returns the
hosted invoice URL. Stripe's customer email is used for delivery. It does **not** enable
Stripe Tax automatically. The customer id and latest invoice state are persisted locally
after creation.

Idempotency keys are scoped by user id and passed to every Stripe call in the chain, so a
retry of the same request returns the same customer, invoice item, and invoice rather than
creating duplicates.

## Configuration

Add these to the deployment's secret/config management (never commit values):

| Variable | Notes |
|---|---|
| `INSTEADLY_PAYMENTS_PROVIDER=stripe` | Activates the Stripe adapter and the signed webhook route |
| `INSTEADLY_STRIPE_SECRET_KEY` | Test-mode or live-mode secret. Prefer a least-privilege key; the MCP connection additionally requires an Agent key before 11 Jan 2027 |
| `INSTEADLY_STRIPE_WEBHOOK_SECRET` | Signing secret for the Stripe webhook endpoint |
| `INSTEADLY_STRIPE_PRICE_ID` | Optional Price id for the existing one-time order Checkout |
| `INSTEADLY_STRIPE_SUBSCRIPTION_PRICE_ID` | Recurring Price id for clinic Billing |
| `INSTEADLY_HTTP_PUBLIC_URL` | Public HTTPS origin used in Checkout/Portal success/cancel URLs |
| `INSTEADLY_API_KEY` | Required for the standalone invoice endpoint |
| `INSTEADLY_AUTH_MODE=cookie` | Required for user-scoped subscription Checkout and Portal |

The one-time Price id is now optional so the same Stripe configuration can be used for
Invoicing-only setups. The order checkout route returns `not_implemented` when its Price id
is absent.

Configure the webhook endpoint in Stripe to send at least:

```
checkout.session.completed
checkout.session.async_payment_succeeded
customer.subscription.created
customer.subscription.updated
customer.subscription.deleted
invoice.paid
invoice.payment_failed
```

## Setup checklist

1. Create one Stripe Product per clinic plan and a recurring Price in EUR; put the Price
   id in `INSTEADLY_STRIPE_SUBSCRIPTION_PRICE_ID`.
2. Create the webhook endpoint for `https://<public-origin>/webhooks/payments/stripe` with
   the event list above, and set its signing secret.
3. Configure the Customer Portal default configuration (update payment method, cancel,
   invoice history, and the intended plan-change rules).
4. Configure Stripe Tax registrations and the tax codes/behaviors on Products and Prices
   before enabling `automatic_tax`. Read
   [Collect taxes for recurring payments](https://docs.stripe.com/billing/taxes/collect-taxes).
5. Set the API key and keep the secret values in the deployment's secret manager.
6. Use test mode first. A test-mode account with charges disabled is suitable for API and
   unit tests, but not for a live launch.

## Not yet built

- Web UI for starting a subscription and opening the portal (the backend endpoints and
  account `billing` state are ready for it).
- Stripe Tax enablement and tax-registration verification.
- Sales-led Quotes, multi-phase subscription schedules, and contract amendments.
- Disputes, refunds, and early-fraud-warning remediation.
- A durable processing/event ledger with compare-and-set for every webhook; Stripe
  retrieval plus idempotent user updates currently provide convergence for the supported
  events, but the event ledger is still required for full replay/outbox guarantees.
- Access-control wiring from subscription status into the calling product itself. The
  state is exposed and stored, but no call entitlement gate reads it yet.
