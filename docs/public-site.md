# Public site, catalogue and SEO foundation (MVP Stage 1)

**Status:** Stage 1 (Phase 1A) code complete on `feat/mvp-phase1`; review pending.
This is not a Phase 0 exit and not a production launch. The approved contract is
[plans/mvp-phase1.md](plans/mvp-phase1.md) and the scope inputs are under
[mvp/](mvp/).

## Stage 6B update (2026-12-19)

Stage 6B replaces the flat document renderer with the shared design system and a
structured public content vocabulary. `help` and `about` are reviewed and indexable; the
five legal pages are reviewed, versioned, effective-dated and **provisional**, remain
noindex, and are linked from the footer. The placeholder operator identity
("Dohn Doe, Foobar GmbH") lives only in `content/legal-identity.json`. Optional analytics
stays off while privacy/cookies are provisional. Pack cards still come only from the
server-side catalogue, and the pack-fact guard still passes. The earlier Stage 1 bullets
below describe the foundation and remain historical context where they say Help/About and
legal were unreviewed. See [docs/design/design-system.md](design/design-system.md).

## What is implemented

- **Go SSR public site** at `/en/...`, rendered from embedded structured JSON content and
  `html/template` in the same binary. No Node/SSG step and no client data fetch are needed
  for public content.
- **English-only reviewed set:** `home`, `how-it-works`, `pricing`, `markets`, `safety`
  are reviewed and indexable. `help`, `about` and the legal drafts (`privacy`, `terms`,
  `cookies`, `imprint`, `subprocessors`) are `reviewed:false`, noindex, unlinked and
  outside sitemaps/hreflang.
- **Double indexability gate** in `internal/publicsite`: reviewed locale + reviewed page
  + page id in `content/indexable.json` + absolute configured
  `INSTEADLY_PUBLIC_SITE_ORIGIN` + matching request host. A review flag alone cannot index
  a page; an allowlist entry that is missing/unreviewed fails content validation. With no
  origin (or a host mismatch) the site is fail-closed: noindex and robots disallow all.
- **i18n/RTL infrastructure:** locale registry with code/name/dir/reviewed, keyed chrome
  messages, per-locale page documents, locale-aware price formatting via `x/text`, and
  logical CSS properties. A synthetic RTL fixture is tested; Arabic is not published.
- **Consent UI and public analytics facade:** consent dialog in the footer, keyboard
  accessible, versioned local preference, no analytics loaded by default. The facade has
  no-op/GA4 adapters and a versioned event/property allowlist. GA4 config is refused until
  the privacy and cookie pages are reviewed. Stage 2 bumps the allowlist to
  `2026-12-18.2` with the SPA-only `signup_completed`/`phone_verified` events; it does not
  change the public consent UI.
- **Server-owned read-only catalogue:** versioned pack offer and market types, an embedded
  seed, effective-window resolution, market/gate validation, and a public API projection
  that never exposes Stripe Price IDs, gates, legal versions, directory source or data
  region.
- **Deterministic expiry contract** (`internal/core/validity`): validity is calendar months
  in the market timezone, clamped to the last day of the target month; expiry is the first
  instant of the following local date, stored as UTC, exclusive. DST and skipped-midnight
  zones are resolved by local-date semantics, not fixed 24-hour arithmetic.
- **SEO artifacts:** title/description/OG/Twitter, self-canonical, hreflang + x-default for
  indexable reviewed variants, host-root `robots.txt`, sitemap index and per-locale
  sitemaps (reviewed pages only, `lastmod` from content), data-driven crawler policy, and
  truthful JSON-LD (`WebSite`, `BreadcrumbList`, `Service`; `Organization` only from
  supplied legal identity). No `Product`/`Offer`, ratings, reviews or legal identity is
  invented.
- **SPA boundary:** the existing React SPA is served at `/app/`; legacy `/dashboard` and
  `/orders` remain for checkout return compatibility. App responses get
  `X-Robots-Tag: noindex, nofollow` and the SPA index/placeholder carry a noindex meta
  tag. Stage 2 adds only /app auth/account routes on top of this boundary; API, auth,
  webhook and call-engine behavior remains compatible.
- **Public read-only API:** `GET /api/v1/public/catalogue` (optional `market`) and
  `GET /api/v1/public/markets`; no authentication, no writes, `Cache-Control: no-store`.
  See [api.md](api.md).
- **Stage 2 identity integration:** `content/consent-required.json` names privacy + terms as
  the required account set. Until those pages are reviewed and versioned, the legal source
  fails closed and the SPA blocks Firebase sign-in. The server-owned reviewed legal pages
  remain the single source; no legal text/identity was invented. The new
  `GET /api/v1/public/client-config` provides reviewed locales, auth methods, legal
  versions and the analytics bootstrap. Details: [identity.md](identity.md).

## Routes

| Route | Behaviour |
|---|---|
| `GET /` | `302` to `/en/` |
| `GET /{locale}` | `301` to `/{locale}/` |
| `GET /{locale}/` | localized home |
| `GET /{locale}/{page}` | reviewed or draft page from content (unknown = public 404) |
| `GET /robots.txt` | host-root crawler policy; fail-closed when no origin/host match |
| `GET /sitemap.xml`, `/sitemaps/{locale}.xml` | reviewed/indexable content only |
| `GET /site/assets/*` | embedded public CSS/JS/favicon assets |
| `GET /app`, `/app/*` | existing SPA, noindex |
| `GET /dashboard`, `/orders` | legacy SPA return paths, noindex |
| `GET /assets/*` | SPA build assets, noindex header |
| `/api/v1/*`, `/webhooks/*`, `/healthz` | unchanged API/webhook/health; unknown API/webhook paths stay JSON 404 |

Locale tags are lowercase BCP 47; unknown locale/page is a localized noindex 404.
No IP or `Accept-Language` redirects. Query strings do not create content variants and
are omitted from canonical/analytics. `/en/pricing/` redirects to `/en/pricing`.

## Catalogue and seed

The only committed pack facts are in
`internal/adapters/catalogue/embedded/catalogue.json`:

| Offer | Credits | Price (minor units) | Currency | Validity | Tax now | Stripe Price ID |
|---|---:|---:|---|---:|---|---|
| `calls-5` | 5 | 399 | EUR | 1 month | `pending_review` | `null` |
| `calls-10` | 10 | 699 | EUR | 3 months | `pending_review` | `null` |
| `calls-20` | 20 | 1299 | EUR | 6 months | `pending_review` | `null` |

The seed has one disabled candidate market (`at-vienna`, AT/Vienna, Europe/Vienna, +43,
EUR, all gates false). No market is enabled, so the service is not orderable. The public
markets page shows the candidate as not yet available. The pricing page renders the same
resolver output as the API, shows the documented current credit-consumption rule (one
credit per connected practice call; no-credit failures within the bounded retry policy;
"any suitable practice" spending under a user maximum; hard caps) and makes no purchase,
tax or refund claim. Final consumer/legal wording and tax treatment remain review-gated.

`internal/core/validity.ExpiresAt` is the Stage 1 foundation for the later credit-lot
ledger. It creates no purchase, lot, reservation or entitlement.

## Configuration

Non-secret public-site settings, validated by the strict `INSTEADLY_*` loader:

| Env | Default | Notes |
|---|---|---|
| `INSTEADLY_PUBLIC_SITE_ORIGIN` | empty | absolute canonical origin, no path/query/fragment; https except loopback http for local/test. Empty = fail-closed noindex/no sitemap. |
| `INSTEADLY_GOOGLE_SITE_VERIFICATION` | empty | owner-supplied Search Console meta token |
| `INSTEADLY_BING_SITE_VERIFICATION` | empty | owner-supplied Bing meta token |
| `INSTEADLY_PUBLIC_ANALYTICS_PROVIDER` | `off` | `off` or `ga4`; GA4 emission also requires reviewed privacy + cookie pages |
| `INSTEADLY_PUBLIC_GA4_MEASUREMENT_ID` | empty | public id, required only for `ga4` |

`INSTEADLY_HTTP_PUBLIC_URL` remains the telephony/Stripe webhook origin and is not the
canonical site origin. Content locale/review flags live in content JSON, not env.

## Tests and verification

- Go: `make verify`, the race target in [plans/mvp-phase1.md §6.3](plans/mvp-phase1.md),
  and package tests under `internal/core/{catalogue,validity}`, `internal/adapters/catalogue`,
  `internal/publicsite`, `internal/httpapi`, `internal/core/config` and `internal/app`.
- Web: `cd web && npm ci && npm test && npm run build`; Stage 2 adds router/i18n/Firebase
  auth/account tests and a browser auth fixture.
- Embedded build and browser suite: `make build` then `make web-e2e` (Playwright chromium
  is a one-time local install; the suite blocks all non-loopback requests and covers
  no-JS content, consent, analytics allowlist, a fake-GA4 fixture with reviewed legal pages
  driven through the real consent/analytics JS, keyboard path, axe serious/critical, mobile
  overflow and a synthesized RTL direction). The fake-GA4 fixture is a `_test.go` server
  only; production still refuses GA4 while the shipped privacy/cookie pages are drafts.
  Stage 2 adds a test-only account fixture using the fake legal/identity seam, seeded
  sessions and mocked Firebase endpoints; no live provider, credential, Stripe, Firebase,
  telephony or Search Console access is used.
- Pack-number guard: `internal/publicsite/pack_guard_test.go` scans `internal/publicsite`
  and `web/src` production source for offer ids, credit counts and minor/decimal prices
  derived from the seed, excluding the seed and test/fixture files.

## Open gates (not closed by Stage 1)

- **Legal/counsel:** no legal entity, registered address, contact, DPIA/DPA, subprocessor
  list, imprint requirement or document versions are approved. Legal pages stay drafts.
- **Owner contents:** Help/About require owner contact/legal identity; final pricing,
  credit, expiry, tax and refund wording needs review.
- **SEO/analytics external:** Search Console/Bing verification and sitemap submission,
  GA4 property/privacy review, production crawler/CDN/WAF checks and prompt baseline.
- **Deployment:** canonical domain/DNS, production origin, secret manager, staging
  protection.
- **Other Phase 0 gates:** real-phone M0/M1, Firebase/Apple, Stripe test mode, directory
  data, and any production ordering remain open. No claim in this stage closes them.

Rollback is a code/data revert; Stage 1 adds no schema migration or persistent state.
The emergency indexability switch is unsetting/non-matching `INSTEADLY_PUBLIC_SITE_ORIGIN`
(restart): pages become noindex and robots disallow all.

## Stage 3A boundary (directory and call cards)

Stage 3A adds **no** public directory, practice page, public search API, sitemap entry,
JSON-LD addition, canonical or indexability change. Directory search/practice detail exists
only behind the authenticated `/api/v1` resources and `/app/search`; the new UI stays under
`/app` and remains noindex. Synthetic fixture data is test-only and cannot be selected by
production config. G2 directory/licensing and G1 legal/call-consent gates remain open; no
real practice data or legal text is authored here. See
[directory-and-call-cards.md](directory-and-call-cards.md).

## Stage 5C boundary (SEO/LLM launch measurement and pilot readiness)

Stage 5C adds **no** public pages, markets, locales, indexable content, sitemap entries,
JSON-LD, canonical/hreflang metadata, robots rules or analytics. It does not change the
reviewed English set (`home`, `how-it-works`, `pricing`, `markets`, `safety`), and
`help`, `about`, the legal drafts and unreviewed locale fixtures remain noindex/unlinked
and outside sitemaps/hreflang/JSON-LD. The origin/host gate stays fail-closed.

New tests lock the boundary: the Stage 5A/5B `/app/notifications`,
`/app/appointments`, `/app/support`, account/export and API routes stay noindex/no-store
or robots-disallowed, and no private path appears in sitemap, hreflang, JSON-LD, robots
allow rules or public navigation. Unreviewed locales remain noindex and are not listed.
These tests are not a content or locale approval; a locale is never added by a code or
config flag alone, and adding one requires the reviewed content/legal/locale checklist
(translation, legal/medical/claims review, locale metadata, hreflang/sitemap/allowlist,
RTL/QA, support/legal contact and market enablement).

Owner steps for Search Console, Bing, GA4 (privacy/cookie/consent review required before
enabling), production crawler/CDN/WAF evidence, referral measurement and the prompt-panel
baseline live in [docs/runbooks/seo-measurement.md](runbooks/seo-measurement.md) and
[docs/seo/prompt-baseline.md](seo/prompt-baseline.md). No Search Console/Bing/GA4/crawler/
LLM call is made by this repository or its tests; no ranking/citation/indexing outcome is
guaranteed. Pilot readiness, sign-off owners and the read-only local preflight are in
[docs/runbooks/pilot-readiness.md](runbooks/pilot-readiness.md); the deterministic local
smoke is [docs/runbooks/pilot-smoke.md](runbooks/pilot-smoke.md). All live/legal/provider/
backup/support gates remain open and no pilot or production launch is claimed.
