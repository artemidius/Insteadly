# Stage B — Stripe MVP docs wrap-up + stub boot check

**Status:** planned · 2026-12-24  
**Base:** `origin/main` `98bb0dc` (post hide-signup) · branch `docs/stripe-mvp-notes`  
**Decision:** Documentation and boot verification only. **No** new Stripe product/code features, **no** merge of Billing, **no** new Prices, **no** live keys/secrets in git, **no** telephony live calls.

## Approach

Clarify the **current** payments story so the team stops chasing the wrong Stripe surface, then prove the default stub service still boots.

1. **README (primary deliverable)** — Add a short, skimmable section (prefer near Quickstart or after the existing payments/env notes; do **not** rewrite the long C6/3B history). Cover only:
   - **(a) MVP path on `main`:** one-time **call packs** + expiring credits (Phase 6D / Stage 7C engineering). Default local path is stubs: `INSTEADLY_PAYMENTS_PROVIDER=stub`, `INSTEADLY_CALL_PACKS_MODE=disabled` (or leave unset). Legacy C6 `Order.MarkPaid` / `INSTEADLY_STRIPE_PRICE_ID` Checkout is **not** the customer pack path.
   - **(b) Parked wrong turn:** Stripe **Billing / Invoicing / subscriptions** experiment lives only on `wip/stripe-billing-experiment` (`fa5260b`). **Do not merge** it into MVP; do not configure Billing products for the app.
   - **(c) Point to existing runbooks** — do not invent flows:
     - Contracts: [`docs/credits.md`](../credits.md)
     - Live pack readiness / owner inputs: [`docs/runbooks/stripe-live.md`](../runbooks/stripe-live.md)
     - Stage plan history: [`docs/plans/7c-stripe-live.md`](7c-stripe-live.md) (engineering already on main; live gates still owner-blocked)
   - **(d) Local run + deferred payments:** `make run` or `go run ./cmd/insteadly` (or `make build-go` + `./bin/insteadly`) with zero Stripe config; hit `/healthz`. **Payments stay deferred** until the service and phone-call path work; enabling test/live packs is owner-gated and not this stage.
2. **Optional docs pointer** — README is already ~640 lines. Prefer **one** compact README section. Only add a tiny `docs/` stub (e.g. one-paragraph pointer at the top of `docs/credits.md` or a 10-line `docs/stripe-mvp.md`) if a second landing link is clearly useful; default is **README only**.
3. **Coder boot evidence** — With default stubs (no `.env` Stripe keys required for the check; do not print secrets), build/run the binary, `curl` `/healthz`, and record pass/fail + a one-line response summary in the PR body (and optionally a single line under Test plan in this file after the run). No permanent evidence dump under `docs/evidence/` unless an existing pattern already requires it for this kind of docs PR.
4. **Out of scope / do not touch** — payment adapter code, catalogue Prices, Billing merge, live Checkout, webhooks against real Stripe, Firebase enablement, telephony, new env vars, secrets.

## Files (expected)

| Area | Paths |
|---|---|
| Plan (this file) | `docs/plans/stripe-mvp-notes.md` |
| Plans index | `docs/plans/README.md` (Stage B row → in progress / done when merged) |
| Primary | `README.md` — short “Payments / Stripe (MVP)” section + links |
| Optional | at most one small pointer in `docs/credits.md` or `docs/stripe-mvp.md` |
| Do not edit | `internal/adapters/payments/**`, pack catalogue seeds, `docs/runbooks/stripe-live.md` content (link only), Billing branch |

## Risks

- **Two Stripe surfaces on main** confuse readers: legacy `INSTEADLY_PAYMENTS_PROVIDER` / single `INSTEADLY_STRIPE_PRICE_ID` (orders) vs call-pack path (`INSTEADLY_CALL_PACKS_*`, credits webhook). README must name both and mark packs as MVP customer path.
- **Billing branch name** looks “more official” than packs; explicit “do not merge / not MVP” wording is the point of this stage.
- **Local `.env`** may already hold keys; boot check must still work with stubs and must **never** log or commit secrets.
- **README bloat** — keep the new section ≤ ~25–40 lines; link out instead of pasting runbook tables.
- Scope creep into live-check, tax, or withdrawal enablement — refuse; those stay owner gates in existing runbooks.

## Test plan

1. `make build-go` (or `go build -o bin/insteadly ./cmd/insteadly`) succeeds on the branch.
2. Start with defaults: `INSTEADLY_PAYMENTS_PROVIDER` unset/stub, no pack live/test mode required — e.g. `./bin/insteadly` or `make run` on a free port if 8080 is busy.
3. `curl -sS -o /tmp/insteadly-healthz.json -w "%{http_code}" http://127.0.0.1:8080/healthz` → **200**; body is JSON health (sanitized; no secrets).
4. Stop the process; no Stripe network calls required for this check.
5. Docs-only review: links in the new README section resolve; no secret material; `wip/stripe-billing-experiment` called out as parked.
6. Optional: `make verify` if cheap; not required to prove the boot claim if build + `/healthz` already pass.

## Coder handoff

- Branch from `origin/main` @ `98bb0dc`.
- Implement README section first; boot `/healthz` before opening PR.
- PR title suggestion: `docs: Stripe MVP path notes and stub boot check`.
- PR body: paste `/healthz` status code + short JSON keys observed (not full noisy dump); state “no payment adapter code change”.
