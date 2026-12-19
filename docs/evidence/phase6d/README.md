# Phase 6D payment-test evidence (local fixture)

This branch was verified locally without live Stripe credentials:

- Focused Go tests (`-race`): config, catalogue adapters, credits, app composition,
  publicsite, httpapi, Stripe pack adapter and the credits CLI PASS.
- `make verify` PASS.
- Web: typecheck, 144 Vitest tests and the production build PASS.
- Playwright: 112 tests PASS, including the loopback fake-Stripe purchase/refund and
  `charge.succeeded` receipt path, signed-out pricing Buy auth return path, fixture-clock
  expiry, accessibility, mobile and RTL checks. The default shipping pricing page renders
  no per-pack Buy action.

Local loopback fixture screenshots (synthetic account, fake Stripe server, redacted):

- `local-pricing-desktop.png`, `local-pricing-mobile.png`: test-mode notice and the
  per-pack Buy entries.
- `local-preselected-pack-desktop.png`, `local-preselected-pack-mobile.png`: the pack
  preselected and focused from `/app/credits?pack=calls-5`.
- `local-fake-stripe-checkout-desktop.png`: the **local fake** Stripe checkout page (not
  Stripe-hosted evidence).
- `local-post-purchase-desktop.png`: paid balance/lot, purchase history with pack
  credits/validity and receipt, grant ledger.
- `local-refund-desktop.png`: refunded test purchase.
- `local-expiry-desktop.png`: fixture-clock expiry with available balance 0, an expired
  lot and an `expire` ledger entry.

Not captured here: the host Stripe test-mode purchase/refund screenshots (Stripe-hosted
test Checkout, signed host webhook delivery, real test-mode receipt) because this branch
was not deployed. The owner runs the Stage 6D inputs and checks in
`docs/runbooks/demo-deployment.md` and saves redacted screenshots in this directory. No
secrets, real card data, live payments or real personal data are recorded.
