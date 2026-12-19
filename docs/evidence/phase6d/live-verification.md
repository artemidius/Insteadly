# Phase 6D live Stripe test-mode verification

**Live URL:** <https://insteadly.org>  
**Artifact:** `7ea314d-phase6d`  
**Environment:** `development`, `call_packs.mode=test`, `catalogue.mode=payment_test`,
`payments.provider=stub` (the separate test-mode pack adapter performs the purchase).
**Date:** 2026-12-19  
**Account:** synthetic test account `ps.sborets+insteadly-phase6@gmail.com` (the owner
alias; verified for the test). The phone is the isolated Stage 6C test-verified number;
the SMS/real-phone path remains blocked by Firebase billing (`BILLING_NOT_ENABLED`).
**Card:** Stripe's documented test card only (`4242 4242 4242 4242`); no real money, no
real card data, no live-mode key or webhook.

## Observed live flow

1. `GET /en/pricing` shows the visible test-mode notice and three server-generated Buy
   targets: `/app/credits?pack=calls-5`, `?pack=calls-10`, `?pack=calls-20`.
   `GET /en/markets` labels Vienna as "Test market — not open for live calls".
2. Signed-out Buy clicked from the public pricing page goes to
   `/app/sign-in?return=%2Fapp%2Fcredits%3Fpack%3Dcalls-5`; after email/password sign-in
   it lands on `/app/credits?pack=calls-5` with the 5-call Buy button focused. The phone
   gate is satisfied by 6C's test-verified marker (shown as "Test mode — no SMS was sent").
3. Buy opens Stripe-hosted **test** Checkout for "Insteadly 5-call pack", €3.99, 5 call
   credits, valid 1 month. The 4242 test card succeeds and returns to
   `/app/credits?checkout=success&purchase=e06cb5b74e7720be8faf8340958355d6`.
4. The signed test webhook grants exactly one lot/one grant:
   - purchase `e06cb5b74e7720be8faf8340958355d6`, Checkout session
     `cs_test_a0210Z7sn62hMs3aeodwuXyu6uypz5xBnoPMjPxxx0cVyQoKzlG7p3Pyw6`,
     payment intent `pi_1UoNcEV05U9fZyxlTJXASp03`;
   - status Paid, €3.99, 5 credits, expiry `2027-01-20T00:00:00Z` (Europe/Vienna display
     "Jan 20, 2027, 12:00 AM" — the exclusive end of the one-month validity), receipt link
     `https://pay.stripe.com/receipts/...`, one `grant` ledger row.
5. A Stripe test refund was issued (`re_1UoNd6V05U9fZyxlPQqmme3T`, €3.99). The signed
   `charge.refunded` event marked the purchase Refunded, set the lot to Refunded with 0
   available, made the balance 0, and added a `refund` ledger row of 5 credits. The
   receipt link remains on the purchase-history row.
6. A second test purchase of the 10-call pack succeeded:
   purchase `591e48a330acf221d2bab2265cdc6571`, status Paid, €6.99, 10 credits, expiry
   `2027-03-20T00:00:00Z`, receipt link present, one `grant` ledger row. The final test
   account balance is 10 available credits; the purchase history shows the paid 10-call
   pack and the refunded 5-call pack side by side.

The live page has no console errors; the only failing request observed in the broader 6C
verification was the intentionally disabled notifications endpoint (`503`) until Stage 6F
enables it.

## Evidence files

- [live pricing/purchase runtime state](live-credits-paid-and-refunded.jpg) — full credits
  page after the paid 10-call and refunded 5-call purchases (test-mode banner, balance,
  lots/expiry, history, receipts, ledger).
- [Stripe-hosted test Checkout](live-stripe-test-checkout.jpg) — the 5-call pack in Stripe
  test mode before card entry (no card details shown).
- Local fixture evidence from the stage branch remains in this directory:
  `local-pricing-*`, `local-preselected-pack-*`, `local-fake-stripe-checkout-*`,
  `local-post-purchase-*`, `local-refund-*`, `local-expiry-*`, and `README.md`.

## Not claimed

- No live-mode payment, real charge, invoice/tax setup or consumer-tax approval.
- No real call or real directory: calls remain off in this stage; Stage 6E owns the mock
  call flow.
- `payments.provider` remains `stub` for the retired legacy order flow; the pack flow is
  the separate test-mode adapter with the test key and signed pack webhook.
