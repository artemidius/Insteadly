# Phase 7F temporary launch evidence

**Recorded:** 2026-12-21 (Europe/Vienna), after the owner-authorized host operation.
**Status:** Temporary checkout-only launch is live. The controlled live purchase/refund and
the owner's temporary launch acceptance are **pending**; the full 7F/7D/7E/legal exit is
**not complete**. This file is not an owner sign-off and does not claim counsel, tax,
DPIA/ROPA/DPA/TIA or full production acceptance.

## Artifact and environment

- Source: `main` at `902680c` (PR #65, temporary legal version); 7F binary built with
  `-tags webembed`.
- Deployed binary: `/opt/insteadly/bin/insteadly`
  `sha256=29f70e67e860ee0eec5fda55fd9aa5839eeb60a9c65368f6dcb4092026f76a99`.
- Host: `lead-o-nardo-prod`; public origin `https://insteadly.org`; environment
  `production`; service `insteadly.service` active since 2026-12-20 23:47:45 UTC.
- Production config: `/etc/insteadly/insteadly.env` (installed from the staged 7F config);
  secrets remain in the root-only host secret file. No secret, token, card or personal
  data is recorded here.
- Owner launch authorization: `/etc/insteadly/launch-authorization.json`, `owner: Artem`,
  `authorized_at: 2026-12-20T22:40:36Z`, `scope: temporary-checkout-only`,
  `counsel_reviewed: false`. The nine legal pins are `phase7-temporary-1`, effective
  `2026-12-20`; the temporary withdrawal coverage is 14 days, `pro-rata-floor-v1`.
- Store: PostgreSQL `insteadly_prod`; migrations **1–18 / 47 tables**; version 3 absent;
  `clean_store.clean=true` and every demo/test/synthetic-store count zero.
- Backup: `insteadly-pg-backup.timer` active; latest pre-cutover dump
  `insteadly_prod-20261220T224227Z.dump` (local plain, postgres-owned). The owner
  authorization defers encrypted/off-site backups and the production restore drill. No
  backup marker is configured, so readiness is not claimed through `/readyz`.

## Observed checks

- Production preflight passed before cutover with the new legal pins: production config,
  Postgres reachable, 1–18/47, clean store, calls dialing/workers off, notifications/
  support/retention off, metrics/rate limits off, backup marker unset, and
  `owner_gate.signoff=required`. The preflight remains a local preflight only.
- Stripe live readiness check (`insteadly-credits live-check`) passed: live-mode key
  verified; all three live Prices (`calls-5`, `calls-10`, `calls-20`) active, one-time,
  EUR, correct amounts/tax behavior and product tax code; live webhook found, live,
  enabled and event-complete; tax settings active with `exclusive`, AT head office and no
  registrations; receipts/settings checked. No live charge, refund or enablement was
  performed by the check.
- Public/legal: `/healthz`, `/en/pricing`, `/en/legal/terms`,
  `/en/legal/refund-and-withdrawal`, `/app` and the public client config return 200.
  Legal terms/refund show `Version: phase7-temporary-1`, `Effective: 2026-12-20`,
  `noindex,nofollow`, no provisional banner/title/description, and the owner-approved
  exclusive-VAT/refund wording. Imprint still shows Insteadly S.r.l., Via Campania 38A,
  80017 Melito di Napoli (NA), Italy and contact@insteadly.org.
- Pricing shows the three live packs (€3.99/€6.99/€12.99), EUR-exclusive tax display, the
  owner-approved pre-call notice and the 14-day withdrawal link. The markets page and
  public market API report `at-vienna` as not open for requests with
  `checkout_available: true`.
- `/app` is noindex with `X-Robots-Tag: noindex, nofollow`; no app route is in the
  sitemap. `robots.txt` disallows `/api/`, `/webhooks/` and `/healthz`; the English
  sitemap lists only the public English pages.
- Temporary call surface shutdown was observed on the live origin: `/api/v1/call-cards`,
  `/api/v1/calls`, `/api/v1/call-requests`, `/api/v1/appointments`,
  `/api/v1/transcripts`, `/api/v1/directory/search`, `/api/v1/intake` and related routes
  return 404.
- Live browser checks (desktop and 390×844 mobile): pricing, markets, terms and the
  sign-in page load; pricing shows the pre-call notice and packs; markets shows Vienna as
  not open; terms shows the temporary version and no provisional label; sign-in offers
  email/password and Google and no phone. The only console/network failure on the
  unauthenticated sign-in page was the expected 401 from `/api/v1/auth/me`.

| Evidence | File |
|---|---|
| Live pricing, desktop | [live-pricing-desktop.png](live-pricing-desktop.png) |
| Live pricing, mobile | [live-pricing-mobile.jpg](live-pricing-mobile.jpg) |
| Live terms, desktop | [live-terms-desktop.png](live-terms-desktop.png) |

## Owner decision recorded during the launch session

The owner chose to leave the controlled live purchase and temporary launch acceptance
pending. No live purchase, live refund, production account or owner sign-off was
performed. The temporary launch remains live, and the full sign-off stays blocked.

## Pending and blocked at this record

- **Auth/accounts:** no production user account exists yet, so live email/password and
  Google sign-in, email verification, password reset, logout and session survival across a
  restart are not yet demonstrated on the production origin.
- **Checkout/withdrawal:** no controlled live purchase or refund was run. The live Prices,
  webhook, tax settings and checkout configuration are checked, but the live charge,
  signed webhook, credit grant, purchase history, receipt and temporary withdrawal/refund
  path remain unverified end to end.
- **Owner acceptance:** the required temporary owner acceptance is not recorded. The full
  7F/7D/7E/legal sign-off is separate and remains blocked.
- **Rate limits:** the public auth/checkout surface is running with rate limits disabled.
  The 7F plan requires owner/ops values or an explicit owner launch-authorization record
  of the residual risk. The current `deferred_controls` list does not record that risk.
  This needs an owner decision/values or an explicit authorization record before the
  temporary acceptance can be treated as complete.
- **Residual product copy:** the public home page and app sign-in copy still describe the
  upcoming call service while calls and directory are off. The markets/pricing surfaces
  carry the temporary pre-call notice and the call routes are server-side 404. This
  should be accepted or revised in the owner review.
- **Full exit only:** 7D real directory/calls and transcripts, 7E notifications/support/
  retention/export/deletion, encrypted/off-site backups and restore drill, production
  monitoring/alerting, final legal/counsel and DPIA/ROPA/DPA/TIA, GA4/final locales and the
  owner's full production sign-off remain outside this temporary launch.
