# Stripe live pack readiness (Stage 7C PR1)

This runbook is for the **owner-supervised** live pack enablement after the Stage 7C
blockers are supplied. Stage 7C PR1 only adds the engineering path: live mode is not
enabled, no live key/Price/tax setting exists in the repository, no live charge or refund
has been made, and production checkout remains unavailable until the gates below close.
Readiness is not legal, tax, accountant or counsel approval.

## Owner inputs (all explicit, no defaults)

Set only after the matching decision is recorded:

| Input | What the owner must supply |
|---|---|
| `INSTEADLY_STRIPE_SECRET_KEY` | Account-specific live secret (`sk_live_…`); business verification complete. A restricted key is unsupported. |
| `INSTEADLY_STRIPE_CREDITS_LIVE_WEBHOOK_SECRET` | Signing secret for the production pack endpoint; distinct from the test endpoint secret. |
| `INSTEADLY_HTTP_PUBLIC_URL` | HTTPS production origin used for Checkout return URLs and the webhook URL. |
| `INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5/10/20` | Three live one-time EUR Price IDs for the existing 5/€3.99/1 month, 10/€6.99/3 months and 20/€12.99/6 months offers. Do not create new prices or alter credits/validity. |
| `INSTEADLY_CALL_PACKS_TAX_TREATMENT` | Accountant-approved `inclusive` or `exclusive`. `pending_review` is refused. |
| `INSTEADLY_CALL_PACKS_STRIPE_TAX` | Explicit `enabled`/`disabled` decision; enabling also needs registrations and the approved product tax code. |
| `INSTEADLY_CALL_PACKS_PRODUCT_TAX_CODE` | Approved Stripe product tax code when Stripe Tax is enabled. |
| `INSTEADLY_CALL_PACKS_INVOICE_CREATION` | Explicit `enabled`/`disabled` decision after the accountant confirms the required invoice/receipt format, including any Italian e-invoice requirement. |
| `INSTEADLY_CALL_PACKS_TAX_DISPLAY` | Final owner/counsel-approved customer tax display text. No final copy is invented in code. |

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

The handler rejects bad signatures and wrong-mode (`livemode`) events. Unknown events are
acknowledged. Refund execution/reconciliation and the consumer withdrawal workflow are
PR2/PR3 and are not enabled by this runbook.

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
environment); do not delete financial/credit records.

No live charge, live refund, live mode activation or production deployment was performed
by Stage 7C PR1.
