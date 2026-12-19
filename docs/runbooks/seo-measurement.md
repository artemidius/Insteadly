# SEO/LLM launch measurement (owner-run)

**Status:** Stage 5C provides tests, templates and owner steps only. This is not a launch
claim, and no code or test in this repository calls Search Console, Bing, GA4, a crawler
log store, an LLM assistant or a rank/citation provider. Search Console/Bing/GA4
property/privacy review, production crawler evidence, the prompt baseline and referral
measurement remain **open owner gates**.

No ranking, indexing, citation, mention or traffic outcome is promised or guaranteed.
Measuring a baseline does not approve new public pages, locales, content programmes,
keyword pages or paid AI placement; those require the reviewed-content and locale gate.

## Boundary that must stay true during measurement

- The reviewed English pages are exactly the Stage 1 allowlist: `home`, `how-it-works`,
  `pricing`, `markets`, `safety`. `help`, `about`, legal drafts and any unreviewed locale
  stay noindex, unlinked and outside sitemaps/hreflang/JSON-LD.
- Private routes (`/app`, `/app/notifications`, `/app/appointments`, `/app/support`,
  account/export actions), `/api/`, `/webhooks/` and `/healthz` are noindex/no-store and
  must not appear in sitemaps, hreflang, JSON-LD, robots allow rules or public navigation.
- `INSTEADLY_PUBLIC_SITE_ORIGIN` must be the production canonical origin for indexability;
  an unset origin or a host mismatch fails closed to noindex and a disallow-all robots.txt.
- No health, call-card, transcript, practice, appointment or user-identifying data enters
  measurement URLs, events, acquisition reports, tickets, prompt sheets or this repository.

## Search Console (owner)

1. Confirm the production canonical origin and that DNS/TLS for it are owned by the
   operator. This is an open deployment gate; do not measure a preview host.
2. Set the owner-supplied meta token in `INSTEADLY_GOOGLE_SITE_VERIFICATION` (public
   token, not a credential) and deploy. An empty token leaves verification unset.
3. In Search Console, verify the domain/property, then submit the host-root sitemap
   `https://<canonical-origin>/sitemap.xml`. Confirm the sitemap index lists only the
   reviewed English sitemap and that unreviewed locales/pages are absent.
4. Review Coverage/Pages, alternate page/hreflang handling, Core Web Vitals and critical
   issues. Record the date, origin, property and reviewer. A zero/empty report is still
   recorded as the baseline.
5. Confirm private paths stay noindex (see the tests/checklist link below) and do not
   submit individual private URLs for indexing.

No Search Console API call, credential or script is part of Stage 5C.

## Bing Webmaster Tools (owner)

1. Set the owner-supplied meta token in `INSTEADLY_BING_SITE_VERIFICATION` and deploy.
2. Verify the site in Bing Webmaster Tools and submit the same host-root sitemap index.
3. Review Index Explorer/Coverage, sitemap status and crawl errors; record the baseline
   date/property/reviewer even when counts are zero.
4. Check that unreviewed pages/locales and private paths are not listed or allowed by
   robots rules. Do not request indexing of unreviewed content.

## GA4, privacy and consent (owner/counsel)

- GA4 is configured off by default (`INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=off`) and the
  existing config refuses GA4 until the privacy and cookie pages are reviewed and the
  consent facade allows it. Do not enable it by editing code or bypassing the gate.
- Before any GA4 property is enabled, owner/counsel review privacy + cookie pages,
  consent mode, cookie/storage behaviour and retention. The reviewed property ID is
  supplied through the existing public config; no credential belongs in this repo.
- Record only the allowlisted, consent-gated events/parameters the existing facade
  permits. No health data, call/transcript/card content, subject IDs in URLs or
  localStorage analytics data. No new tracking pixels, user IDs or cross-site IDs.
- Verify that the public consent UI loads no analytics before consent and that the
  private `/app`/API surfaces send no analytics content.

## Crawler/CDN/WAF evidence (owner/ops)

1. Confirm the production CDN/WAF logs are retained by the operator and available for a
   reviewed window. The repository does not ship a log pipeline or live log access.
2. Check the crawler policy served at `https://<canonical-origin>/robots.txt`: the
   allowlisted agents, training-disallowed agents, API/webhook/health disallows, and the
   single sitemap advertisement. Verify `X-Robots-Tag: noindex, nofollow` on `/app` and
   noindex meta on draft/unreviewed public pages.
3. Review status codes and bot requests for the configured crawlers. Confirm no private
   route content is exposed and no error/redirect loop affects reviewed pages. Record
   the date, log source, query/filter used and reviewer; do not copy raw URLs containing
   query/token/PII values into tickets.

## Referral measurement (owner)

- Use the reviewed GA4 acquisition/referral report (after privacy/consent review) or
  owner-controlled server/CDN aggregates to record organic, assistant/AI-referral and
  direct sources. Record only aggregate sources and landing paths from the reviewed/
  indexable set.
- Do not add tracking parameters containing health data, user IDs or email addresses.
  No paid AI placement, paid links or incentive programme is part of this stage.
- Referral data is an observation, not a ranking or citation guarantee.

## Prompt-panel baseline (owner)

Use [docs/seo/prompt-baseline.md](../seo/prompt-baseline.md). Fixed buyer-intent prompts
are owner-defined per active market/language and assistant; record mention, citation/link,
description accuracy and reviewer in an owner-controlled sheet/export (or a sanitized
reviewed doc) and keep a baseline even when the result is zero. Re-run on an owner-defined
cadence and before/after any reviewed content or locale launch. Do not paste user health
data, transcripts or account identifiers into prompts or results.

## Cadence and evidence record

- Record for each check: date (UTC and local market time), reviewer, canonical origin,
  property/tool, query/filter, baseline or delta, and link to owner-controlled evidence.
- Suggested owner cadence: before any pilot launch, weekly during a pilot, after any
  reviewed content/locale change and at incident review. Cadence is an owner decision.
- Required traceability: [pilot-readiness.md](pilot-readiness.md) keeps the gate and
  sign-off owners; [pilot-smoke.md](pilot-smoke.md) covers the deterministic local smoke.
  The public/private noindex boundary is locked by `make verify` tests. A local smoke or
  a green build is not Search Console/Bing/GA4/crawler evidence.
