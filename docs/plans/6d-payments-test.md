# Stage 6D — Stripe test-mode purchase, credits, receipts and purchase history

**Status:** planned (not started) · 2026-12-19
**Base:** clean worktree `/Users/q/Insteadly-phase6` on `main` `112fe14`.
**Scope source:** `docs/plans/mvp-phase6.md` §0 and §5.3; Stage 6B pricing contract
(`docs/plans/6b-design-public.md` §4/§8); Stage 6C auth/phone fallback (`docs/plans/6c-auth-app.md` §3.5).
**Branch:** `phase6/payments-test` (squash merge when the owner accepts the evidence).

This stage makes the **complete pack purchase flow usable in Stripe test mode**: public
pricing entry → authenticated checkout → signed webhook → one purchase/credit lot/grant
entry → expiry and balance → receipt and purchase-history rows in `/app/credits`. It does
**not** implement live payments, final tax/consumer terms, subscriptions, refund policy or
real money. The confirmed pack sizes, prices and validity periods are the commercial
contract and stay unchanged. Stage 6E owns mock directory/call data; Stage 6C owns phone
verification and its test-mode fallback.

## 1. Verified starting point and real gaps

The Stage 3B code is substantial and should be reused, not rebuilt:

- `internal/core/credits` already implements server-catalogue checkout, idempotent
  purchases, one expiring lot per purchase, the append-only ledger, derived balances,
  expiry materialisation, refunds/chargebacks, `TestMode`, owner purchase/ledger views and
  signed-webhook fulfilment (`events.go`). Prices, currency and amounts are server-derived.
- `internal/adapters/payments/stripe/pack.go` already creates one-time test-mode Checkout
  Sessions from the server Price ID (fixed quantity 1, client metadata, `sk_test_` guard,
  Managed Payments disabled as the documented test-account workaround), verifies the
  separate endpoint signature, normalises paid/refund/dispute events and reads receipts.
- `internal/httpapi` already mounts `POST /api/v1/credits/checkout`, the owner balance/
  ledger/purchases endpoints and `POST /webhooks/payments/stripe/credits` (only when
  `call_packs.mode=test`). Checkout requires a session **and** server-verified phone.
- `web/src/credits/CreditsPage.tsx` already renders packs/market selection, Buy, polling
  for a pending purchase, test-mode banner, balance/lots/expiry, ledger, purchase history,
  refund states, receipt links and keyboard/mobile tests.
- `docs/credits.md` records a completed real test-mode purchase/refund run. The three test
  Price IDs in the shipping seed belong to the same test account, and the host already has
  the signed test webhook endpoints.
- Stage 6C's plan defines the test-only phone fallback this stage consumes:
  `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` (default false, refused in production), a separate
  `test_phone_verified_at` marker and `POST /api/v1/account/test-phone-verification`.
  Checkout's gate accepts that marker only while the flag is enabled and the environment
  is non-production. Do not build a second fallback or set the real verified-phone field.

The gaps are:

1. **No config-selectable test catalogue.** `internal/app/app.go` always composes the
   embedded shipping seed. That seed is deliberately fail-closed: at-vienna is disabled
   with all gates false and all packs are `tax_treatment=pending_review`, so
   `packPurchasable`/`Checkout` refuses. The only enabled-market catalogue is
   `internal/adapters/catalogue/fixture`, which is test/fixture-only and must not be
   imported by the app. `cmd/insteadly-credits` also hard-codes the shipping seed.
2. **No catalogue mode in config.** There is no enum/guard distinguishing shipping from a
   payment-test catalogue, and no app-startup check that such a source is impossible in
   production.
3. **The public pricing page is not a purchase entry.** 6B is replacing the copy and
   cards, but its contract only promises a generic `/app/credits` CTA. There is no
   per-pack preset, and the shipping/default renderer must not offer a Buy action when
   Checkout would refuse.
4. **No pack preselection in the credits page.** A visitor arriving from pricing cannot
   land on the chosen pack; they must find it in the table.
5. **Test-only market availability could masquerade as a launched market.** Enabling the
   test market's gates makes public market projections report it as available. In this
   test composition that is a payment-test fact, not a claim that the service, directory
   or calls are live. The renderer needs a test-mode marker and honest copy.
6. **The live path is only proven with a synthetic/fake Stripe endpoint in normal tests.**
   The real test-mode fixture run and the host webhook endpoint exist, but the complete
   public-pricing → auth → checkout → webhook → receipt/history/expiry journey must be
   exercised with the host's configured test endpoint.

No database migration is expected; the existing purchase/lot/ledger schema carries the
flow. Reuse the existing pack adapter, webhook, ledger and tests unless a real defect is
found.

## 2. Test-only boundary (hard rules)

The only valid payment-test composition is:

- `INSTEADLY_ENVIRONMENT=development`
- `INSTEADLY_CALL_PACKS_MODE=test`
- `INSTEADLY_CATALOGUE_MODE=payment_test` (new, default `shipping`)
- a test-mode `sk_test_…` Stripe key, the separate pack webhook secret and a public URL
  (the existing call-pack validation already enforces the key prefix and required values).

Rules:

- `call_packs.mode=test` remains refused when `environment=production`; there is still no
  `live` value. `catalogue.mode=payment_test` is also refused in production. The app
  composition must independently refuse both (defence in depth), and tests must prove it.
- The shipping seed remains unchanged and fail-closed. This stage must not flip its gates,
  tax treatment or market enablement. The test source must derive its pack facts from that
  seed, not duplicate prices/credits/validity or use another Price ID.
- The test catalogue is selectable only through configuration at startup. There is no
  request parameter, feature toggle, admin route or public API that can enable it.
- Test tax treatment (`inclusive`) is a test booking convenience, not a tax decision. It
  must never be displayed as final consumer tax wording or copied into the shipping seed.
- This deployment stays **development** with test keys. Do not claim final-production
  payment readiness, live tax, live receipts/invoices or consumer terms. The token `test`
  must remain visible in the credits UI and on the pricing entry while this mode is active.
- The test catalogue is not 6E's mock directory/call fixture. `calls.enabled` and real
  telephony stay out of this stage; do not place calls or imply a real market/directory is
  open. Public market rendering in this mode must be labelled as a test market (or omit
  the live-availability claim) rather than advertising Vienna as launched.
- No secret, key or webhook signing value is copied into the repository, docs, logs,
  screenshots or commits. Use `/etc/insteadly/secrets.env` on the host and presence checks
  only.

## 3. Catalogue mode and composition

### 3.1 Config surface

Add a small `Catalogue` config section mirroring `CallPacks`:

- `INSTEADLY_CATALOGUE_MODE` → `catalogue.mode`, values `shipping` (default) and
  `payment_test`; reject anything else under the existing strict env registry.
- `payment_test` is allowed only in development, only with `call_packs.mode=test`, and
  only with the test-mode key/secret/public-URL requirements. Fail config loading and
  `app.New` with clear errors when the combination is incomplete or production is
  selected. Log only the mode name in the config summary.
- Keep the shipping seed as the default source. `cmd/insteadly-credits` must load the same
  mode as the server so `inspect`, `expire` and `reconcile` operate on the same catalogue
  and purchase market data.

### 3.2 Test catalogue adapter

Add a production-importable but config-gated test source under
`internal/adapters/catalogue/paymenttest` (names may be adjusted to match 6B/6E; do not
make `internal/app` import the `fixture` package):

- It wraps `catalogue/embedded`, copies the snapshot and applies only the payment-test
  overlay: final `inclusive` tax treatment for the three active offers, `at-vienna`
  enabled with every gate true and only call languages that have a certified profile (for
  this pass `de`; Stage 6E's demo composition requires this), and a clearly suffixed
  catalogue version (for example `…-payment-test`). It must reject a seed where the
  expected market or offers are absent rather than silently enabling nothing. The
  test-only `catalogue/fixture` may keep its broader language list; the
  production-importable payment-test source must not advertise an uncertified call
  language.
- Reuse the transformation already proven by `internal/adapters/catalogue/fixture`; move
  the common overlay into the new source (or share one helper) and make the fixture delegate
  to it with its fixture-specific version/marker. Avoid two copies that can drift.
- Assert in tests that the test source's offer IDs, credits, prices, currency, validity,
  Stripe Price IDs and effective windows equal the shipping seed; only tax treatment and
  market/test version differ. The shipping source must still report at-vienna disabled,
  every gate false and every pack `pending_review`.
- The test source is passed consistently to the credits service, public site/price renderer
  and the other catalogue consumers, exactly as the shipping source is today. Do not create
  a second hidden credit-only catalogue path. Because enabling the gates can expose market
  availability to directory/call-card code, document and verify that this composition does
  not enable calls or a real directory; 6E must supply its own tested mock composition.

### 3.3 Public purchasability

Extract the current `packPurchasable` predicate (pack enabled, non-pending tax,
non-empty Stripe Price ID, enabled market with all gates) into a shared catalogue helper
used by both the credits service and the public-site renderer, so pricing and Checkout
cannot disagree. Pass the app's payment state (Checkout enabled/test mode) to the public
site renderer as a small composition option, not as another env variable read by templates.

## 4. Product flow and UI changes

### 4.1 Public pricing entry (coordinate with 6B)

- Keep the 6B designed pricing cards and server-rendered pack facts. For each purchasable
  pack render a clear **Buy** action whose server-generated target is
  `/app/credits?pack=<offer_id>` (and `market=<id>` only when needed to disambiguate).
  Hrefs are built from active catalogue offers and validated/escaped; never accept raw
  URLs from content JSON. Update the 6B action allowlist to permit this generated
  app path/query.
- If Checkout is not actually available (shipping/default, disabled payments, no
  purchasable market), render no Buy action — keep the honest neutral pricing state. This
  is the fail-closed behaviour; do not turn an information page into a dead Buy button.
- While `payment_test` is selected, show a clearly visible test-mode notice on pricing
  (and the test-market label on markets) sourced from a message key, not hard-coded
  template text. Do not add Product/Offer JSON-LD: this is still test mode.
- Signed-out clicks go through the existing 6C SPA auth redirect. Confirm that signing
  in/up preserves the return path including `?pack=…` and lands back on the credits page.
  Cart/auto-checkout is not introduced; the buyer reviews pack, price, validity and tax
  before pressing Buy.

### 4.2 Credits page

- Read and validate `pack` (and optional `market`) from the URL after packs load. Only an
  `offer_id` present in the server response may preselect; select the matching market if
  one is supplied/available, highlight and focus the selected pack's Buy control, and keep
  the normal explicit Buy click. Do not auto-open Checkout on page load. Unknown/invalid
  values are ignored or explained without breaking the page.
- Keep the existing test banner (`test_mode` from the packs endpoint), phone-required
  notice, success/pending/cancel/refund/failed states, balance, lots/expiry, ledger,
  purchase history and receipt link. Show enough history detail to be useful (pack
  credits/validity, status, amount/tax when known, refunded amount, date, receipt link).
  Do not invent a receipt/invoice when the provider has not supplied one.
- The receipt/tax metadata path must be verified against the real test-mode webhook
  event set. `checkout.session.completed` grants the credits/lot; receipt and tax
  metadata may arrive on `charge.succeeded`. Ensure the test endpoint subscribes to the
  events the handler needs (including refunds/disputes) and that a paid purchase eventually
  shows its receipt after refreshes. Fix the adapter/UI only if the real payload exposes a
  genuine gap; synthetic fake-payment tests alone are not acceptance.
- Reuse the existing `credits_test_mode_banner`/notice styling and the 6B design-system
  components. Do not add a second payments UI or redesign the page.

### 4.3 Auth and phone gate (coordinate with 6C)

- 6D must not add another phone-verification fallback or bypass. `POST /credits/checkout`
  keeps `requireVerifiedPhone` and owner scoping unchanged.
- Use 6C's `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` path for the live browser purchase, or a
  genuinely verified test account. The marker is accepted only while 6C's flag is enabled
  in development; keep it separate from the real provider-verified phone and from every
  real-call check. If the fallback is not available, report that as the blocker and rely
  on the existing test fixture's verified-session path for non-live checks. A click on Buy
  must never be enabled for a user the server would reject merely because the UI hid the
  gate. Never enable the fallback in production and never treat it as a payment-test
  bypass.

## 5. Test plan

**Go (`go test -race` on the focused packages, then `make verify` and the relevant
`make` suites):**

- Config: default `shipping`; `payment_test` accepted only with development + call-pack
  test + test key/secret/public URL; rejected in production, with live keys, with call
  packs disabled, and for unknown values; summary logs the modes without secrets. Guard
  tests prove the production env registry/`app.New` cannot select the test source.
- Catalogue: test adapter derives identical offer facts from the shipping seed, applies
  the test-only tax/market overlay, rejects missing expected entries, and leaves the
  shipping seed fail-closed. Fixture and test adapter share the transform if refactored.
- App/composition: test mode wires the test source, pack adapter and pack webhook; default
  remains shipping with no pack webhook/checkout; production refuses both test selections;
  pack price binding validation still fails when a test Price ID is absent.
- Credits/HTTP: keep all existing purchase/webhook/ledger/expiry/refund/idempotency tests;
  add the test-catalogue happy path, owner purchase history/receipt projection, receipt/tax
  metadata arriving via charge events, and the shipping-mode refusal. Exercise the same
  routes the SPA uses, not just service methods. CLI tests for the selected catalogue mode.
- Public site: pricing pack CTA contains the server offer ID and points to the allowed
  app route/query only when a purchasable market exists; shipping/default has no Buy CTA;
  test-mode notice/test-market copy appears only in the test composition; pack facts stay
  server-rendered and `pack_guard_test.go` still passes; no Offer JSON-LD.
- Web (`npm run typecheck`, `npm test`, `npm run build`): CreditsPage tests for valid/unknown
  `pack` query preselection, no auto-checkout, market selection, test banner, receipt and
  purchase-history rendering, phone-gate state. Router/auth tests that signing in retains
  `/app/credits?pack=…` as the return path.

**Playwright (`make build`, `cd web && npm run test:e2e`):**

- Update the existing credits spec to start from the public pricing CTA, follow the auth
  return path and land on the preselected pack (where the fixture supports it), then
  complete the fixture purchase, verify grant/balance/history/receipt, replay/refund and
  a11y/mobile/RTL. Keep the fake-Stripe fixture as the normal CI path.
- Add an expiry scenario using the existing fixture clock (`/__e2e/clock`): buy/grant,
  advance past the purchase validity, reload and verify the lot is expired, available
  balance excludes it and an `expire` ledger entry exists. This is the deterministic
  expiry proof; do not add a production clock override just to age a real purchase.
- Keep the gated real-Stripe fixture (`INSTEADLY_E2E_REAL_STRIPE=1`, test keys) as a local
  rehearsal before the host run; normal tests must remain loopback/fake only.

## 6. Live/browser verification and evidence

No live Stripe key and no real card. Use the existing test account, the three test Prices
already in the seed and the host's test webhook endpoints.

1. **Preconditions (host):** deploy the 6D build; set development environment, call-pack
   test mode, the new payment-test catalogue mode and the existing test-key/webhook
   configuration via the host's env/secret store (`/etc/insteadly/secrets.env`; never
   print values). Confirm the shipping seed is what production config would use and the
   test webhook endpoint is enabled in Stripe test mode with the event set the handler
   needs. Restart and verify `/api/v1/public/markets`/pricing report the test market and
   the credits page shows test mode.
2. **Fresh browser journey:** in a private browser, open `https://insteadly.org/en/pricing`,
   choose the 5-call pack's Buy CTA, create/sign in with a synthetic 6C test account, and
   land on `/app/credits?pack=…` with that pack selected. Verify the phone gate is
   server-satisfied via 6C's `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` marker before Buy is
   usable. Confirm pack size, price, validity, tax/test disclosure and terms are shown
   before purchase.
3. **Stripe-hosted test Checkout:** press Buy once, observe redirect to Stripe test-mode
   Checkout showing the correct pack and amount, and pay with the Stripe test card
   `4242 4242 4242 4242`, any future expiry/CVC and a synthetic test email. Never enter a
   real card or copy card data into the app. Confirm the success return is
   `/app/credits?checkout=success&purchase=…`.
4. **Post-payment:** verify the purchase becomes `paid` after the signed test webhook, with
   exactly one credit lot of 5 and one `grant` ledger entry; balance shows 5 available with
   the expiry calculated from the paid instant and the Europe/Vienna calendar rule (one
   calendar month, exclusive UTC instant); the receipt link opens the Stripe test receipt;
   purchase history shows one row with the receipt. Refresh and replay/redeliver the event
   to prove no double grant. Capture the balance/expiry, history, receipt and webhook
   delivery evidence. Repeat for the 10- and 20-call packs in test mode if practical to
   evidence all three grants/validities (still no real money).
5. **Expiry evidence:** the live page proves the stored expiry date/display; the Playwright
   fixture clock test proves due expiry materialises `expire` entries and removes
   availability. Do not wait or fake a real clock on the host.
6. **Negative/adjacent checks:** cancel Checkout and confirm no lot; refund a test purchase
   in Stripe test mode and confirm the signed refund event marks the purchase refunded and
   revokes available credits; confirm production config refuses the test catalogue; check
   console/network errors, mobile/RTL layout and the 6C phone-gate behavior.
7. Save redacted screenshots and exact commands/results under `docs/evidence/phase6d/`
   (pricing entry, preselected pack, Stripe test Checkout, post-purchase balance/expiry,
   history/receipt, refund and expiry fixture). Record test IDs, not secrets or real
   personal data. Update `docs/credits.md`, `PROGRESS.md`, the deployment runbook and the
   stage record with the observed result and remaining live-mode/tax/legal blockers.

## 7. Likely files

- `internal/core/config/{config.go,env.go}` and config tests: catalogue mode, guards,
  summary, strict env.
- `internal/adapters/catalogue/paymenttest/*` (new), `internal/adapters/catalogue/fixture`
  (delegate/share), `internal/adapters/catalogue/embedded` tests only (guard the seed).
- `internal/core/catalogue/*` shared purchasability helper; `internal/core/credits/*` use
  the helper and add/retain tests; `internal/adapters/payments/stripe/pack.go` only for a
  real receipt/event gap found during verification.
- `internal/app/{app.go,providers.go}` and tests: source selection, production guards,
  pack adapter/webhook wiring.
- `cmd/insteadly-credits/main.go` and tests: same catalogue mode.
- `internal/httpapi/{credits.go,server.go}` tests/wiring if the real event or public
  contract needs a fix.
- `internal/publicsite` pricing/market rendering, content message keys, action allowlist,
  tests; coordinate template edits with 6B.
- `web/src/credits/CreditsPage.tsx`, `web/src/api.ts`/`types.ts` only if the contract
  changes, `web/src/i18n/index.tsx` test notice/pack copy, `web/src/router` tests,
  `web/e2e/credits.spec.ts` and support.
- `docs/plans/6d-payments-test.md` (this plan), `docs/credits.md`,
  `docs/runbooks/demo-deployment.md`, `docs/evidence/phase6d/*`, `PROGRESS.md`.

## 8. Risks and mitigations

- **Shipping seed accidentally relaxed or copied.** Guard tests and code review keep it
  fail-closed; the test adapter derives pack facts and is rejected in production by both
  config and composition guards.
- **Test mode presented as a live product.** Visible test-mode notices, test-market
  labelling, no Offer schema, test key prefix enforcement, host stays development, and an
  explicit statement that live payments/tax/legal remain next-pass work.
- **Enabling gates opens non-payment surfaces.** Calls stay disabled and no directory/call
  mock is added; document the boundary and verify no real call path; 6E owns any mock
  directory/call composition.
- **Phone verification blocks the live test.** Resolve with 6C's
  `INSTEADLY_AUTH_TEST_PHONE_FALLBACK`/test phone in development; never add a second
  bypass, enable it in production, or weaken `requireVerifiedPhone`.
- **Pricing and Checkout disagree.** One shared purchasability helper; pricing renders Buy
  only when Checkout would accept; default pricing stays neutral.
- **Fake Stripe tests hide a real webhook/receipt gap.** The host test endpoint is part of
  the acceptance evidence; verify event subscriptions, signature, replay idempotency and
  receipt/tax metadata with a real Stripe test purchase. Existing test identity/order data
  must not leak.
- **Concurrent 6B/6C edits.** Keep 6D changes to CTA/preselection/test-state and the
  payments boundary; do not rewrite 6B's design or 6C's auth/phone screens.

## 9. Out of scope

Live-mode Stripe, live Prices/Products, live webhook secrets, real tax/consumer terms,
invoices/refunds policy, subscriptions/trials/coupons, real charges, changing the pack
numbers or validity, mock directory/call data (6E), phone verification or auth
implementation (6C), Resend email/receipt email sending (6F), production Postgres/secrets
and any final-production claim. The shipping catalogue remains the fail-closed default
throughout.
