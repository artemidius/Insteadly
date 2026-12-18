# MVP Phase 0/1 — Stage 1 public foundation (Phase 1A)

**Status:** revised after review · ready for approval · 2026-12-18
**Branch:** `feat/mvp-phase1`, base `5dd7f5d`; inputs landed as `e93ce31` (stage list) and
`cce9d84` (`docs/mvp` inputs).
**Scope:** the whole Phase 0/1 phase, delivered as two separately reviewable stages. This
document is the implementation plan for **Stage 1 now**; it defines the boundary and handoff
for **Stage 2 next** without making Stage 1 depend on it.
**Inputs:** [MVP brief](../mvp/agent-team-brief.md) ·
[product definition](../mvp/README.md) ·
[high-level plan](../mvp/implementation-plan.md) ·
[SEO & LLM plan](../mvp/seo-and-llm-visibility.md) ·
[project README](../../README.md) · [PROGRESS](../../PROGRESS.md) ·
[recorded stage list](README.md).

This plan treats the supplied brief as scope authority. It does not close any Phase 0 gate:
live telephony, legal/provider clearance, Firebase/Apple, Stripe test mode, directory,
deployment and Search Console/Bing remain externally gated. The code below is deliberately
buildable without them.

---

## 0. Stage boundary

| Stage | Delivered here | Not in this stage |
|---|---|---|
| **Stage 1 — Phase 1A** (branch `feat/mvp-phase1`) | Server-rendered public site, reviewed English locale/content model, i18n/RTL infrastructure, legal/consent page scaffolding and consent UI, SEO/LLM/indexability foundation, server-owned read-only pack catalogue and market model, public pricing page, noindex authenticated SPA boundary, public analytics facade and allowlist | Firebase Auth, phone verification, accounts, server-side consent records, SPA client routing/auth screens |
| **Stage 2 — Phase 1B** (next plan) | Firebase email/Google/Apple sign-in, server-side ID-token verification and session exchange, phone verification state, account area, deletion request, versioned legal/consent acceptance records, SPA routes and i18n/RTL | Payments, directory, call cards, calls/transcripts, notifications, admin/support portal |
| **Later phases** | Stripe test-mode pack checkout and expiring credit ledger, directory/search, call requests, appointments, live transcript, pilot operations | Everything explicitly out of MVP |

Stage 1 must be independently mergeable and reviewable: the existing cookie-auth SPA remains
the only app, the existing API and call engine are untouched, and the public site does not
call Firebase, Stripe, telephony or any live provider.

**Working constraint:** the primary checkout `/Users/q/Insteadly` contains unrelated
uncommitted Stripe Billing/Invoicing work. This plan is based only on the clean worktree and
branch above. No code, data or plan content from that work is in scope.

---

## 1. Current state and Phase 0 gate assessment

### 1.1 Verified code facts

Verified in this worktree at the plan base and inputs:

- **Backend:** Go modular monolith/hexagon (`internal/core`, `internal/ports`,
  `internal/adapters`, `internal/app` composition root). Existing tests include a
  dependency guard: `make check-deps` fails if core imports an adapter. The call
  engine, scheduler, telephony, speech, dialogue, storage, auth and payments are already
  implemented to the prototype level described in the README/PROGRESS.
- **HTTP surface:** `internal/httpapi/server.go` registers JSON API routes, provider
  webhooks and `/healthz`, then a `GET /` SPA fallback. Unknown `/api/` and `/webhooks/`
  paths are deliberately not masked by the SPA. There is no public SSR route, no
  robots/sitemap, no content layer and no market model.
- **Web app:** `web/` is React 19.3.1 + TypeScript 7 + Vite 8 with Vitest; there is no
  router, i18n library, analytics, Firebase SDK, legal UI or market selector. `App.tsx`
  switches between login, register and dashboard by component state. It is English-only.
  The production bundle is embedded only with the `webembed` tag; `make verify` uses the
  Node-free placeholder.
- **Root route:** the SPA is served at `/` and falls back to `index.html` for client paths.
  There is no `.firebase` client config in this branch (the product definition mentions a
  snippet, but Stage 2 must supply it through build/environment configuration).
- **Auth:** custom email/password + opaque cookie sessions. No Firebase SDK or Admin
  dependency, no ID-token exchange, no phone verification. `auth.mode=off` remains the
  zero-configuration default; cookie mode is the prototype owner-scoping path.
- **Payments:** the prototype has a single `INSTEADLY_STRIPE_PRICE_ID` configuration and
  `Order.MarkPaid` as the payment grant. There is no pack catalogue, version/effective
  dates, market/currency/tax treatment, credit lots or public pricing page. The Stripe
  adapter and its tests are fake-server/httptest evidence; there is no live charge
  evidence.
- **Market/legal/SEO/analytics:** no market/currency/locale model, legal pages, consent
  UI, analytics facade, sitemap, robots, canonical/hreflang, JSON-LD or indexability gate.
  No directory data. `docs/mvp` now supplies the scope inputs; it is not implementation.
- **CI/tooling:** CI runs Go lint, race tests and build/smoke via `make verify`/`make
  build`; no browser suite. Node is needed only for `make web`, `make web-build` and
  `make build`. Postgres-tagged tests need Docker and are separate. No live-provider tests
  are in the normal suite (they are build-tag gated).
- **Docs/status:** README reports the prototype and deployment target as open;
  PROGRESS reports the latest live gates and also the real-phone blockers. The README's
  Twilio trial statement and PROGRESS's upgraded-account statement are not reconciled.
  No real clinic call is evidenced.

### 1.2 Phase 0 gate register

Status below is what this session can evidence. None of these gates is closed by this plan.

| Gate / input | Status now | What is missing / owner | Stage 1 treatment |
|---|---|---|---|
| **G0 real-phone gate** | **OPEN** | Real M0/M1 phone walk has not been completed; a current public tunnel, owned caller ID and controlled destination are operator tasks. No live call is made in this planning or implementation run. | Out of scope; no code or docs claim it passed. |
| **G1 legal/provider clearance** | **OPEN** | No legal entity/address/contact, counsel review, DPIA-equivalent assessment, DPAs or provider decision in evidence. | Legal pages are review-gated drafts; no production launch; no health data in code/tests. |
| **D9 Firebase/Apple** | **OPEN** | No Firebase client config or server credentials in this branch; no Apple Developer/Service ID evidence; phone-auth provider/quota setup is external. | Stage 1 adds no Firebase dependency/route. Stage 2 uses emulators/test credentials until production setup is approved. |
| **D4 Stripe test mode / G4** | **OPEN** | The Stripe CLI test key is expired and no Stripe MCP tool is exposed in this session. There is no test-mode purchase/refund evidence. | Stage 1 does not call Stripe, create products/prices or assume API access. `stripe_price_id` stays `null` in the seed; no checkout. |
| **D5 directory / G2** | **OPEN** | No licensed/provenance-tracked sample, hours or telephone review. | No directory, specialty or practice pages; only a market-availability page. |
| **Deployment/OPS (Q5)** | **OPEN** | No production target/domain/DNS decision; no production secret manager. | Local verification only; no production deployment claim. |
| **Search Console / Bing (GROW-4)** | **OPEN** | No verified domain or owner access in this environment. | Stage 1 provides verification tags/files and sitemap/robots artifacts; verification itself remains an owner gate. |
| **Pricing/credit/tax (D4/D11/D12)** | **PARTIAL** | The three pack facts, validity periods and the brief's default expiry rule (§3.6) and documented credit-consumption default (§4.1) are now specified for implementation. Final consumer/legal wording, exact numeric caps, tax treatment, refunds/chargebacks and Stripe Price IDs are not approved. | Pack facts/validity, the deterministic expiry contract and the documented credit default are implemented/displayed from the brief; `tax_treatment=pending_review`; no purchase, tax or refund claim. |
| **D3 rendering/URL decision** | **DECIDED BY THIS PLAN** | Owner may reject the proposal; otherwise Stage 1 implements it. | Go SSR public site at `/{locale}/...`; existing SPA at `/app/`; see §3. |
| **Content/locale review** | **PARTIAL** | `en` is the only locale and is marked reviewed per the task default; the five marketing pages are editorially reviewed in the Stage 1 PR from the owner-authored brief (not legal sign-off). Help/About and legal/counsel review remain open. | `en` is the only locale in the manifest; exact indexable set is home/how-it-works/pricing/markets/safety; Help/About and legal pages stay `reviewed:false`, noindex. |
| **SEO/LLM measurement (D13)** | **OPEN** | Training-crawler policy, Search Console/Bing, GA4 property and prompt-panel baseline are owner decisions/actions. | Provisional crawler policy and verification hooks; GA4 off by default; prompt baseline not claimed. |

**No fake gate.** Stage 1 may be merged as code while these gates remain open, but it must
not say the site/market is launched, that Search Console/Bing are verified, that Stripe is
configured, or that a real phone/call gate passed. The gate register in PROGRESS stays
authoritative and must not be edited to imply closure.

### 1.3 What can be built without the external gates

Phase 0's code-buildable items are the rendering/URL decision, the server-owned read-only
catalogue/market model, the public site/content/locale architecture, the SEO/indexability
machinery and the consent/analytics contract. Stage 1 implements those. The external gates
above are prerequisites for launch/ordering/public claims, not for this code.

---

## 2. Chosen architecture

### 2.1 Decision

**Server-render the public pages in the Go binary** with `html/template` from embedded,
locale-scoped structured content. Keep the existing React SPA unchanged as the authenticated
app. Serve both from the same origin:

- public content: `/` and `/{locale}/...` — Go SSR, content in the initial HTML;
- authenticated app: `/app/` (and the existing legacy `/dashboard`, `/orders` return paths)
  — the existing React SPA, always `noindex`;
- JSON API: existing `/api/v1/...` routes, unchanged, plus two public read-only catalogue /
  market endpoints;
- catalogue/market facts: a new pure-core domain/resolver behind a read port, with an
  embedded read-only source in Stage 1.

This is an **SSR** choice, not a build-time SSG pipeline. Marketing pages are effectively
static and cacheable; the pricing page is rendered per request from the same server-owned
catalogue that checkout will later use. No second frontend framework, Node SSG step or
JavaScript data fetch is added for public content. The Go hexagon and all call-engine code
stay intact.

### 2.2 Why this is the smallest sound path

- It adds no runtime framework or service. The public site compiles into the existing
  binary and works in a Go-only build; only the existing SPA still needs Node.
- Content is in the initial HTML by construction. JavaScript is only progressive
  enhancement (consent, small interactions); the site is readable with JS disabled.
- The public pricing page can use the same Go resolver as the future checkout, so a price or
  validity change never requires a client build. Stage 1's source is embedded; the port
  leaves room for a later database-backed source without changing pages.
- The same cookie/session/SSE model and origin are preserved; there is no CORS or cross-site
  auth redesign and no rewrite of the SPA.
- The public layer is directly testable with `httptest` and Go's HTTP stack, without a
  browser, and its templates/content can be validated in CI.

Rejected alternatives:

- **Astro/Vike/Next/Remix public site:** adds a second framework and build/runtime,
  duplicates styling and content, and (for Next/Remix) risks rewriting the existing SPA.
- **React SSG with the existing Vite app:** would either bake prices into the build (stale
  between rebuilds) or need client-side price fetching (fails the initial-HTML
  requirement).
- **Serving public pages from the SPA:** client-only public pages fail the requirement.
- **Separate public-site origin:** breaks the same-origin session/SSE model or needs a CORS
  redesign and splits canonical/consent behavior.

### 2.3 Routes, URL scheme and indexability boundary

All public pages are HTTPS on one canonical host. The locale is a prefix; page slugs are
stable, lowercase, hyphenated and currently shared across locales (English slugs). No page
exists only as a client-rendered shell.

| Route | Stage 1 behaviour |
|---|---|
| `GET /` | `302` to `/{defaultLocale}/` (`/en/`); not an IP/Accept-Language redirect |
| `GET /{locale}` | `301` to `/{locale}/` |
| `GET /{locale}/` | Localized home page |
| `GET /{locale}/{page}` | Localized public page; page set in §4 |
| `GET /{locale}/markets/{marketId}` | Reserved for future enabled/reviewed markets; not generated in Stage 1 |
| `GET /robots.txt` | Host-root robots; per-locale sitemaps are listed in `/sitemap.xml` (crawlers read robots only at the host root, not under a locale) |
| `GET /sitemap.xml`, `GET /sitemaps/{locale}.xml` | Sitemap index and per-locale sitemap; generated only for indexable, reviewed content |
| `GET /site/assets/*` | Public CSS/JS assets embedded in the Go binary |
| `GET /app`, `GET /app/`, `GET /app/*` | Existing React SPA; `noindex,nofollow`; app is served by same-origin Go |
| `GET /dashboard`, `GET /orders` | Existing SPA paths kept for existing checkout/return compatibility; `noindex,nofollow` |
| `GET /assets/*` | Existing SPA build assets |
| `/api/v1/*`, `/webhooks/*`, `/healthz` | Existing Go API/webhook/health routes, unchanged |
| unmatched GET | Public 404 (JSON error envelope remains for unmatched `/api/`/`/webhooks/`); no SPA fallback for public URLs |

- Locale tags in URLs are lowercased BCP 47 tags (`en`); the registry holds the canonical
  tag, direction and review state. Unknown locale or unknown page returns 404.
- `/en` and `/en/pricing/` are canonicalized (trailing-slash rules); a page has one
  canonical URL. Unknown query strings do not create content variants and are excluded
  from canonical/analytics.
- **No IP or `Accept-Language` redirects.** The language switcher is a visible link set;
  each locale version is independently crawlable. The default-locale root redirect is a
  fixed default, not user-directed.
- **Fallback:** a page missing from the content source is 404. A present but unreviewed
  page may be served only as a noindex draft; it is never indexable. Do not serve
  mixed-language fallback content. `/` redirects to the default locale.
- The SPA app entry moves from `/` to `/app/`. This is the one intentional URL behaviour
  change; existing API routes and checkout return paths keep working (see §6.4).
- `/en/markets/{marketId}` and specialty/practice pages are not generated in Stage 1:
  unavailable markets and unreviewed/directory-less thin pages must not be indexed or
  advertised as orderable.

**Indexability gate** (implemented server-side and tested):

A public HTML response is indexable only when **all** of these hold:

1. the locale is present and `reviewed:true`;
2. the page is present and `reviewed:true` (legal/high-stakes pages additionally require
   the applicable owner/counsel sign-off);
3. the page is listed in the release indexability allowlist
   (`content/indexable.json`, §4.1) — a reviewed flag alone is not enough;
4. a canonical site origin is configured as an absolute URL (`INSTEADLY_PUBLIC_SITE_ORIGIN`);
5. the request host matches the configured origin host; and
6. the page is not the public 404 or an app/private/legacy path.

Availability of a page in the source, `reviewed:true`, and the release allowlist are
separate gates: validation fails if the allowlist names a missing or unreviewed page, so a
draft cannot be indexed by flipping one flag. Otherwise the response is `noindex,nofollow`,
has no canonical/hreflang, is omitted from sitemaps and is not linked from navigation. With
no origin configured, the default is
fail-closed: noindex pages, `robots.txt` disallows all and no sitemap is served. A host
mismatch (for example a preview/staging host) is likewise noindex/disallowed. This is also
the emergency indexability kill switch.

Public indexable pages carry a self-referencing absolute canonical, `hreflang` links only
to indexable locale variants (including self) and an `x-default` to the default-locale page
when it exists. No hreflang/canonical link points at a draft, missing or noindex page. The
sitemap contains only indexable pages, with `lastmod` from the reviewed content metadata.
`robots.txt` is intentionally **host-root**; per-locale sitemaps are the localized
artifacts. The app/legacy paths are not disallowed in robots (the `noindex` must be seen);
`/api/`, `/webhooks/` and `/healthz` are disallowed as non-content.

**Crawler policy:** data-driven in the public-site content, with an initial conservative
group set: allow search/answer agents (for example `Googlebot`, `Bingbot`, `OAI-SearchBot`,
`ChatGPT-User`, `PerplexityBot`, `Claude-User`) to public content; disallow training-only
agents (for example `Google-Extended`, `GPTBot`, `ClaudeBot`, `CCBot`) until the owner
explicitly approves a training policy; wildcard agents may read public content but not
`/api/`, `/webhooks/` or `/healthz`. The exact list and the training decision are D13 owner
gates; changing the data changes robots without a code change. The policy is not a security
boundary — private pages remain authenticated and `noindex`.

**SEO/LLM foundation:** server HTML, metadata (title/description/OG/Twitter), canonical,
hreflang/x-default, robots/sitemap, `Organization`/`WebSite`/`BreadcrumbList`/`Service`
JSON-LD only where truthful, and Search Console/Bing verification meta hooks from
configuration. Do not fabricate ratings, reviews, credentials, addresses or `sameAs`
profiles. Legal identity fields stay empty until the owner supplies them. `Product`/`Offer`
JSON-LD is **not** emitted while packs are not purchasable; it arrives with the later
checkout stage, when price/availability can be truthful. There are no Stage 1 articles or
fake FAQ rich results. `llms.txt` is optional for non-Google systems and is not an MVP
requirement; do not rely on it for Google Search. Search Console/Bing verification,
sitemap submission, AI-crawler access testing and the prompt-panel baseline are external
owner actions and are reported as open gates.

### 2.4 Content, i18n and RTL

Content is **data**, layout is code. This keeps adding a locale a content/review task, not a
code fork.

```text
internal/publicsite/
  site.go, content.go, render.go, seo.go   # Go SSR handler, loaders, renderer, metadata
  content/locales.json                     # default locale + {code, dir, reviewed}
  content/indexable.json                   # explicit Stage 1 indexable page-id allowlist
  content/legal-identity.json              # owner-supplied values; empty until approved
  content/crawler-policy.json              # robots groups
  content/en/messages.json                 # chrome/Ui strings
  content/en/pages/*.json                  # home, how-it-works, pricing, markets, ...
  content/en/legal/*.json                  # privacy, terms, cookies, imprint, subprocessors
  templates/...                            # html/template layout + block fragments
  assets/site.css, assets/site.js          # progressive enhancement only
```

A page document has `id`, `slug`, `locale`, `title`, `description`, `reviewed`, `updated`,
optional `version`/`effective_date` (legal), `nav`/order, and a list of typed blocks.
Allowed blocks are small and validated: heading, paragraph, list, note, table, links, and
the catalogue-driven `pack_table`. Content is rendered with auto-escaping through
`html/template`; **no raw HTML/Markdown block** is accepted, so no Markdown parser is added.
The loader validates unknown fields/blocks, missing message keys, duplicate IDs/slugs,
unresolved `{{legal.*}}` tokens and required legal-identity fields when a legal page is
`reviewed`, and manifest/locale completeness. A draft legal page whose identity fields are
missing renders a visible draft notice, never raw placeholders, and stays noindex/unlinked.
An unreviewed page cannot be in the sitemap or hreflang and is not linked in navigation.
High-stakes/legal content never relies on machine translation alone.

- **Locale registry:** BCP 47 code, `dir` (`ltr`/`rtl`), review flag and default locale.
  Initial registry contains **only `en`**. Per the task default, `en` is marked
  `reviewed:true` and is the only eligible indexable locale; any other locale added later
  starts `reviewed:false` until owner review. D2 variant choices remain open.
- **Chrome strings** are keyed message catalogs; page text is in locale page documents.
  Validation requires every message key/page for a locale; all pages use the same
  semantic layout. The language switcher only links reviewed page variants.
- **Formatting:** server-side prices/dates/numbers go through one locale formatter. Promote
  the already-present indirect `golang.org/x/text` to a direct dependency for CLDR
  number/currency formatting; no new module download. Dates/times use locale data in the
  registry; phone/address display is E.164/data-driven. The SPA's Stage 2 surfaces use
  `Intl` and the same locale registry.
- **RTL:** `lang`/`dir` are emitted from the registry; CSS uses logical properties
  (`margin-inline`, `padding-inline`, `inset-inline`) and no left/right-only layout.
  Text alignment/direction is inherited. Fonts are system stacks (no external font
  network). Stage 1 tests synthesize an RTL fixture to prove rendering; **Arabic is not
  published or indexable** until reviewed.
- **Legal identity and placeholders:** `legal-identity.json` has empty owner fields
  (`entity_name`, registered address, contact email; additional fields only as counsel
  specifies). No legal entity, address, email or VAT ID is invented. Legal pages using
  those fields stay `reviewed:false`, noindex, unlinked and outside sitemaps until owner/
  counsel supplies and approves them. Legal document `version` values are recorded in the
  content when approved; Stage 2 can use those versions for acceptance records. The
  imprint is required only if the applicable market/counsel says so; the page is a
  conditional template.

### 2.5 Same-origin SPA and Go API coexistence

- The existing SPA remains built by Vite and embedded by `webembed`. The new Go router
  mounts its built handler for `/app/` and legacy `/dashboard`/`/orders`; the SPA's relative
  `/api` calls and same-origin cookies keep working. The SPA index and placeholder get a
  `noindex,nofollow` meta tag, and the HTTP wrapper also sets `X-Robots-Tag` on every app
  response.
- No CORS, new session store, cookie change or SSE change. `SameSite=Lax` cookies are
  same-origin. The public site never sets an application cookie; it may receive the SPA
  cookie if the browser already has one, but does not read or log it. Existing owner
  scoping for orders remains unchanged.
- The existing checkout success/cancel URLs (`/dashboard`, `/orders`) remain served by the
  SPA so existing Stripe/prototype flows are not broken; they are noindex and not linked
  from public content. The public site has no purchase action in Stage 1.
- Vite development still serves the SPA at 5173 with its existing proxies. The public site
  runs in the Go binary (8080); README development instructions distinguish the two.
- Stage 1 adds no client router. Stage 2 will introduce app routes under `/app/*`; the
  specific minimal router/i18n implementation is a Stage 2 decision and must not alter the
  public URL scheme. The Stage 1 app entry is `/app/`.
- Route registration preserves existing API/webhook error behavior: explicit API/webhook
  routes win; unmatched `/api/`/`/webhooks/` paths still return the JSON 404 envelope, not
  public HTML. Add tests for this precedence.

### 2.6 Security, privacy, data handling and ownership

- **No personal/health data on public pages.** Stage 1 public pages accept no form data
  (only a client-side consent preference); no directory, account, call card, transcript or
  payment data exists there. Tests use inert content.
- **Analytics is optional and consent-gated.** No GA4 script/config is loaded before
  explicit consent. The public facade has no-op and GA4 adapters; GA4 is off by default and
  no measurement property/ID is supplied in this run. No user IDs, names, phone numbers,
  reasons, free text, transcripts or search queries; no health data. Page events use the
  canonical path/page ID without query strings. Unknown events are dropped. The event and
  property allowlist is versioned; Stage 2 may extend it for account events without
  weakening public rules. A reviewed cookie policy and privacy page must exist before GA4
  can be enabled; the runtime refuses to emit analytics config otherwise.
  **Decision:** the public analytics facade/allowlist is in Stage 1 because the consent
  UI, SEO measurement foundation and public-page events are public-site concerns; account-
  linked and server-side analytics are deferred to Stage 2/later. This split avoids adding
  identity solely to measure public pages.
- **Legal consent:** Stage 1 records only the browser's analytics preference locally
  (`localStorage`, versioned; not a server record and not a GDPR consent record for account
  processing). Versioned legal/account consent records are Stage 2, built from the legal
  document versions in the content.
- **URLs/logs:** public URLs have no query/identifiers; the existing access logger records
  method/path/status, not query strings or bodies, and the new public handler adds no
  query logging. No raw crawler IP/user-agent logging is added in Stage 1.
- **Headers/CSP:** public responses set `Content-Type`/charset, `X-Content-Type-Options:
  nosniff`, `Referrer-Policy: strict-origin-when-cross-origin`, `frame-ancestors 'none'`/
  `X-Frame-Options`, and a CSP that permits self assets. Inline JSON-LD uses a per-response
  nonce; there are no inline event handlers. GA4 domains are not allowed in CSP until
  analytics is configured and consented. HTML is `Cache-Control: no-cache`; public assets
  can be cached/ETag. The SPA and existing API keep their current headers unless a tested
  noindex header is added.
- **Secrets:** none of the new public env values are secret. Firebase service-account
  credentials, Stripe keys and telephony credentials are not part of Stage 1 and must never
  be committed. .env remains ignored; startup summary never prints secrets.
- **Authorization:** public Site and API endpoints are read-only and unauthenticated; the
  existing API's owner scoping tests remain. No new write endpoints, uploads, search
  inputs or user-generated content. `noindex`/robots are not access controls; the SPA's
  authentication remains the access control for app data.
- **Safe content:** no diagnosis/medical advice, no guarantee of availability/booking, no
  fabricated reviews/credentials, no real-time clinic availability claim, clear AI use and
  emergency limitation. The site states the service is not yet orderable while no market
  is enabled.

**Ownership and review authority** (no admin UI in Stage 1; changes go through reviewed
data/PRs):

| Area | Accountable owner |
|---|---|
| Page copy, English locale sign-off, review flags | Product owner; designated editor/reviewer |
| Legal documents, legal identity/address/contact, imprint requirement, versions | Product owner + counsel; never invented by engineering |
| Pack facts, validity periods, tax treatment, Stripe Price IDs | Product owner; engineering only encodes/validates the approved values |
| Market gates/enablement, call languages, directory source, data region | Product owner after the market gate; no code special-case |
| Crawler/training policy, Search Console/Bing, GA4 property/privacy review | Product owner; engineering provides the hook/configuration |
| Site origin/domain/DNS/production deployment | Product owner/operator; engineering validates configuration |
| Code, schema, tests, migrations, public API contract | Engineering; reviewed by the agent team/PR reviewer |
| Existing user/order ownership and owner-scoping | Unchanged: existing API/service owners; public site has no user data |

No production page may claim legal/company facts until the owner supplies them. No public
repo content may include internal commercial analysis; the only committed commercial facts
are the three pack facts in §3.2.

---

## 3. Server-owned pack catalogue and market configuration

Stage 1 is **read-only public delivery**. No checkout, payment, credit ledger or market
ordering is added. The old `Order`/`MarkPaid` prototype remains separate and is not used by
the public pricing page.

### 3.1 Domain contract

New pure-core types in `internal/core/domain/catalogue.go`:

```go
type TaxTreatment string
const (
    TaxTreatmentPending   TaxTreatment = "pending_review"
    TaxTreatmentInclusive TaxTreatment = "inclusive"
    TaxTreatmentExclusive TaxTreatment = "exclusive"
)

type PackOffer struct {
    OfferID        string       // stable family id, e.g. calls-5
    MarketID       *string      // nil = market-agnostic default
    Credits        int          // call credits in the pack
    PriceMinor     int64        // integer minor units; e.g. 399 = EUR 3.99
    Currency       string       // ISO 4217, e.g. EUR
    ValidityMonths int          // calendar months; 1, 3 or 6 in the seed
    TaxTreatment   TaxTreatment
    StripePriceID  *string      // null until a Stripe Price exists; never public
    Version        string       // offer version
    EffectiveFrom  time.Time    // inclusive, UTC
    EffectiveUntil *time.Time   // exclusive, UTC; nil = open-ended
    Enabled        bool
}

type MarketGates struct {
    DirectoryVerified     bool
    CallLanguagesVerified bool
    LegalConsentApproved  bool
    CallerIDReady         bool
    DataResidencyApproved bool
    PaymentTaxReady       bool
    ContentLocaleReviewed bool
}

type Market struct {
    ID                    string            // stable slug, e.g. at-vienna
    CountryCode           string            // ISO 3166-1 alpha-2
    City                  string
    CitySlug              string
    Timezone              string            // IANA
    PhoneCountryCode      string            // E.164 prefix
    CallLanguages         []string          // BCP 47; empty until approved
    Currency              string            // ISO 4217
    LegalDocumentVersions map[string]string // e.g. privacy -> version; empty until approved
    DirectorySource       *string
    DataRegion            *string
    Gates                 MarketGates
    Enabled               bool
}

type CatalogueSnapshot struct {
    Schema  int          // supported schema = 1
    Version string       // snapshot version
    Packs   []PackOffer
    Markets []Market
}
```

New read port in `internal/core/ports/catalogue.go`:

```go
type CatalogueSource interface {
    Snapshot(ctx context.Context) (domain.CatalogueSnapshot, error)
}
```

New pure resolver service `internal/core/catalogue`:

```go
type Service struct { Source ports.CatalogueSource }

func (s *Service) ActivePacks(ctx context.Context, marketID string, at time.Time) (domain.CatalogueSnapshot, []domain.PackOffer, error)
func (s *Service) PublicMarkets(ctx context.Context, at time.Time) (domain.CatalogueSnapshot, []domain.Market, error)
```

The handler supplies `now` through an injectable clock (`now func() time.Time`, default
`time.Now`) so effective windows can be tested deterministically. The resolver uses UTC
comparisons against `[EffectiveFrom, EffectiveUntil)`. The adapter is the only place that
contains the seed data; the server/UI never infer pack prices from code.

### 3.2 Data contract and committed seed

File: `internal/adapters/catalogue/embedded/catalogue.json`, loaded by a new embedded
adapter implementing `ports.CatalogueSource`. The seed is the **only** place the pack
numbers live. Values are the only committed commercial facts:

| Offer | Credits | Price (minor units) | Currency | Validity | Tax treatment now | Stripe price ID | Version | Effective |
|---|---:|---:|---|---:|---|---|---|---|
| `calls-5` | 5 | 399 | EUR | 1 month | `pending_review` | `null` | `2026-12-18.1` | from `2026-12-18T00:00:00Z`, open |
| `calls-10` | 10 | 699 | EUR | 3 months | `pending_review` | `null` | `2026-12-18.1` | from `2026-12-18T00:00:00Z`, open |
| `calls-20` | 20 | 1299 | EUR | 6 months | `pending_review` | `null` | `2026-12-18.1` | from `2026-12-18T00:00:00Z`, open |

`market_id` is `null` for all three (market-agnostic default). Validity months are
interpreted by the deterministic expiry contract in §3.6; no expiry instant exists until a
purchase instant exists. `enabled:true` means the offer is in the active catalogue for
display; a later checkout must still require an enabled market, a non-empty Stripe Price ID
and approved tax treatment. `tax_treatment`
is deliberately `pending_review`; the public page must not print an inclusive/exclusive tax
claim until the owner/tax review sets a final value. The seed contains no VAT rate, refund
or credit-rule values; the documented default credit-consumption rule is reviewed page copy
(§4.1), not a price/validity value. Do not add any other unconfirmed commercial
information.

The embedded seed also contains one candidate market record:

- `id: "at-vienna"`, `country_code: "AT"`, `city: "Vienna"`, `city_slug: "vienna"`,
  `timezone: "Europe/Vienna"`, `phone_country_code: "+43"`, `currency: "EUR"`;
  `call_languages: []`, `legal_document_versions: {}`, `directory_source: null`,
  `data_region: null`; every gate `false`; `enabled: false`.

The candidate is from the project README; it is **not** an enabled market and must not be
offered for ordering. The page may show it as unavailable through the market projection.
No market-specific packs are seeded. Add a market only through reviewed data after every
gate passes.

Validation (adapter load + resolver tests, fail fast at startup):

- supported schema; non-empty IDs/versions; positive credits/price/validity; ISO 4217
  currency; valid tax enum;
- `effective_until` nil or after `effective_from`; no overlapping effective windows for the
  same offer/market scope;
- `enabled` requires all market gates true; `disabled` markets stay unavailable;
- a market-specific offer's currency matches its market; market currency is a valid code;
- duplicate `(offer_id, market_id, version)` and active-window overlaps are rejected;
- public projections never include `stripe_price_id`, gate booleans, legal versions,
  directory source, data region or payment configuration;
- a market-specific active offer overrides a market-agnostic offer with the same
  `offer_id`; an active but disabled winning offer suppresses that offer (no silent
  fallback). If a market is requested and is unknown/not enabled, the public catalogue
  returns 404; no market query returns the market-agnostic default set.
- a missing active offer set is an explicit empty catalogue (the pricing page shows a
  neutral availability message), never an invented price.

**Change process/versioning:** append a new offer version with a new effective window and
`effective_until` on the prior version; never rewrite an effective historical price in
place. A changed price that needs a different Stripe Price object must get a new ID when
checkout is implemented. Path/version changes are reviewed data changes. In Stage 1 the
only runtime requirement is a server rebuild/redeploy (no client build); the port allows a
later database-backed source to make changes without a page/client rebuild.

### 3.3 Public API contract

New read-only routes, no authentication, no CORS, GET/HEAD only, same error envelope
`{"error":{"code":...,"message":...}}`:

`GET /api/v1/public/catalogue` (optional `market={market-id}`)

```json
{
  "catalogue_version": "2026-12-18.1",
  "market": null,
  "packs": [
    {
      "offer_id": "calls-5",
      "credits": 5,
      "price": { "amount_minor": 399, "currency": "EUR" },
      "validity_months": 1,
      "tax_treatment": "pending_review",
      "version": "2026-12-18.1",
      "effective_from": "2026-12-18T00:00:00Z",
      "effective_until": null
    }
  ]
}
```

`GET /api/v1/public/markets`

```json
{
  "markets": [
    {
      "id": "at-vienna",
      "country_code": "AT",
      "city": "Vienna",
      "city_slug": "vienna",
      "timezone": "Europe/Vienna",
      "phone_country_code": "+43",
      "currency": "EUR",
      "call_languages": [],
      "available": false
    }
  ]
}
```

- Only active, enabled offers are returned; `available` is `enabled && all gates`.
  `stripe_price_id` and internal gate/legal/directory/data-region fields are never returned.
- If `market` is supplied and is unknown or not enabled, return 404; the market page uses
  the markets endpoint to show "not yet available". No `market` query returns the default
  catalogue with `market:null`.
- `tax_treatment` is exposed so the page never hardcodes a tax claim; the UI suppresses tax
  wording while it is `pending_review`.
- No write/checkout/order endpoint is added for packs. The existing order endpoints remain
  the legacy prototype and are not linked from public pricing. The public pricing page is
  rendered from the same resolver directly (SSR), not by browser fetch.
- Set `Cache-Control: no-store` on the public read endpoints for price freshness; HTML is
  `no-cache`. No user/session data is read or logged by these endpoints.

### 3.4 Configuration contract

Add a small `PublicSite` block to the existing strict `INSTEADLY_*` config registry. All
values are non-secret; unknown env names continue to fail startup.

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_PUBLIC_SITE_ORIGIN` | empty | Absolute public origin, no path/query/fragment, e.g. `https://example.org`. `https` required except loopback `http` for local/test. Empty = fail-closed noindex/no sitemap; production must set it. |
| `INSTEADLY_GOOGLE_SITE_VERIFICATION` | empty | Owner-supplied Search Console meta token; omitted when empty. |
| `INSTEADLY_BING_SITE_VERIFICATION` | empty | Owner-supplied Bing verification meta token; omitted when empty. |
| `INSTEADLY_PUBLIC_ANALYTICS_PROVIDER` | `off` | `off` or `ga4`; no GA4 config is emitted unless explicitly enabled. |
| `INSTEADLY_PUBLIC_GA4_MEASUREMENT_ID` | empty | Required only when provider is `ga4`; public identifier, never a secret. |

```go
// internal/core/config
type PublicSite struct {
    Origin                 string // canonical site origin; empty => noindex
    GoogleSiteVerification string // owner-supplied meta token; empty allowed
    BingSiteVerification   string // owner-supplied meta token; empty allowed
    AnalyticsProvider      string // "off" | "ga4"
    GA4MeasurementID       string // public id; required only for ga4
}
```

`INSTEADLY_HTTP_PUBLIC_URL` remains the existing telephony/Stripe webhook origin and is not
reused as the canonical site origin. `launch` requires an explicit site origin. Content
locale/default and review flags live in `content/locales.json` and page documents, not env.
If analytics is `ga4`, required legal pages (privacy/cookie policy) must be reviewed; the
handler/validator refuses to emit the tracker otherwise. No Stripe, Firebase or telephony
settings are added.

### 3.5 Migration strategy

**No SQL migration in Stage 1.** No Postgres schema/store changes; the seed is embedded and
read behind the new port. Stage 2 owns its Firebase user mapping migration in its own plan.
Stage 3/later can add database-backed catalogue/market tables seeded from this data and
swap the adapter without changing the public pages/API. Rollback of Stage 1 is a code/data
revert; no persisted state is created.

### 3.6 Deterministic pack expiry contract (catalogue/validity foundation)

The brief's default rule in §2.1 is now a specified Stage 1 foundation, not an open question.
New pure-core package `internal/core/validity` (stdlib only):

```go
// ExpiresAt returns the exclusive UTC expiry instant for a pack purchased at
// purchasedAt in marketTimezone, valid for validityMonths calendar months.
func ExpiresAt(purchasedAt time.Time, marketTimezone string, validityMonths int) (time.Time, error)
```

Algorithm, in order:

1. Require a positive `validityMonths` and load the market's IANA timezone
   (`time.LoadLocation`; invalid zone/month is an error). The instant `purchasedAt` is
   converted to that location; it is never truncated to UTC.
2. Take the **local calendar date** `Y/M/D` of the purchase instant in the market timezone.
3. Add `validityMonths` calendar months to `Y/M`, clamping `D` to the last day of the target
   month (`min(D, daysInMonth(targetY, targetM))`). Do not use UTC day arithmetic or
   month-length approximations; explicit clamping handles Jan 31 → Feb 28/29, Aug 31 → Feb
   28/29, and shorter months.
4. The pack is valid through the end of that clamped local calendar day. The expiry instant
   is the **first instant in the market timezone whose local calendar date is the following
   day** (equivalently, the start of the next local calendar day, resolved with the zone's
   DST rules), converted to UTC. The expiry is exclusive; a reservation/credit rule later
   must respect it. A zone whose local midnight is skipped is resolved by that "first
   instant of the next local date" definition, not by assuming 24 hours.
5. Zone data comes from the IANA database available to Go; the binary may blank-import
   `time/tzdata` so production does not depend on host zone files. No client/browser may
   compute expiry.

This function does not create a credit lot, purchase, reservation, ledger or checkout and
does not grant entitlement. It is the catalogue/validity foundation that the later credit-
lot code must call and persist (expiry stored in UTC, displayed in the user's locale/market
timezone). The product-default rule is fixed for implementation; final consumer/legal terms
and their wording remain subject to review (see §7.2).

Fixed-fixture tests (no sleeps, no current clock; expected values are UTC instants):

| Purchase (local, market) | Months | Clamped target local date | Expiry (UTC) | Proves |
|---|---:|---|---|---|
| 2026-01-31 12:00 Europe/Vienna | 1 | 2026-02-28 | `2026-02-28T23:00:00Z` (2026-03-01 00:00 CET) | month-end clamp |
| 2024-01-31 12:00 Europe/Vienna | 1 | 2024-02-29 | `2024-02-29T23:00:00Z` (2024-03-01 00:00 CET) | leap year |
| 2026-08-31 12:00 Europe/Vienna | 6 | 2027-02-28 | `2027-02-28T23:00:00Z` (2027-03-01 00:00 CET) | short-month clamp |
| 2026-03-15 12:00 Europe/Vienna | 1 | 2026-04-15 | `2026-04-15T22:00:00Z` (2026-04-16 00:00 CEST) | DST spring offset |
| 2026-10-15 12:00 Europe/Vienna | 1 | 2026-11-15 | `2026-11-15T23:00:00Z` (2026-11-16 00:00 CET) | DST fall offset |
| 2026-01-31 12:00 America/New_York | 1 | 2026-02-28 | `2026-03-01T05:00:00Z` (2026-03-01 00:00 EST) | non-UTC zone |
| 2026-01-31T23:30:00Z Australia/Sydney | 1 | 2026-03-01 | `2026-03-01T13:00:00Z` (2026-03-02 00:00 AEDT) | local date, not UTC date |
| 2026-01-31 00:01 and 23:59 Europe/Vienna | 1 | 2026-02-28 | both `2026-02-28T23:00:00Z` | time-of-day independence |

Also assert errors for an unknown timezone and non-positive months, and that the returned
value has UTC location and no dependence on the caller's location. Test both a DST-start and
a DST-end zone date so offset changes cannot silently shift the expiry by an hour.

---

## 4. Public pages, content source, consent and locale decisions

### 4.1 Stage 1 page set (English)

| Page | Path | Content / behaviour | Stage 1 review/indexable state |
|---|---|---|---|
| Home | `/en/` | What Insteadly is, who it is for, process, AI disclosure, limitations, links to currently reviewed pages only (how/pricing/markets/safety); no unconfirmed pack numbers hardcoded | `reviewed:true`; **indexable** |
| How it works | `/en/how-it-works` | Call card → consent → call → live translated transcript → outcome described as the product process; no availability guarantee | `reviewed:true`; **indexable** |
| Pricing | `/en/pricing` | Server-rendered pack table from the catalogue: credits, price, 1/3/6-month validity, documented default credit-consumption rule (below), no purchase/tax/refund claim | `reviewed:true`; **indexable**; final consumer/legal wording review-gated |
| Markets | `/en/markets` | Availability from the market projection; Austria/Vienna candidate shown as not yet available/no ordering; no child market pages for disabled markets | `reviewed:true`; **indexable**; no order CTA |
| Safety | `/en/safety` | Not medical advice/emergency service; AI disclosure; no guaranteed booking/availability; limitations | `reviewed:true`; **indexable** |
| Help | `/en/help` | FAQ/answer-orientated content and support/data-rights paths only when owner supplies contact/legal details | `reviewed:false`; **noindex now**; requires owner contact/legal identity |
| About/trust | `/en/about` | What Insteadly is, how AI is used, legal identity/contact only from approved data; no invented team/credentials/reviews | `reviewed:false`; **noindex now**; requires owner legal identity |
| Legal — privacy | `/en/legal/privacy` | Versioned policy; review-gated placeholders | `reviewed:false`; **noindex**; legal owner/counsel required |
| Legal — terms | `/en/legal/terms` | Final consumer terms including pricing, validity, credit/expiry and refund only when approved | `reviewed:false`; **noindex**; legal owner/counsel; final terms review-gated |
| Legal — cookies | `/en/legal/cookies` | Accurate cookie/consent description; required before any GA4 enablement | `reviewed:false`; **noindex**; legal owner/counsel required |
| Legal — imprint | `/en/legal/imprint` | Conditional on market/counsel requirement; owner supplies entity/address | `reviewed:false`; **noindex**; legal owner/counsel required |
| Legal — subprocessors | `/en/legal/subprocessors` | Draft inventory only when owner/counsel approves; no invented vendors | `reviewed:false`; **noindex**; legal owner/counsel required |

**Stage 1 indexable page set (exact):** `home`, `how-it-works`, `pricing`, `markets`, `safety`.
These five pages are `reviewed:true` in the content and are the only page IDs listed in
`content/indexable.json`; all other pages are `reviewed:false` and remain noindex/unlinked/
outside sitemaps and hreflang. This set is a named subset of the seven marketing pages.
The owner-authored brief is the factual source for this English copy, and the Stage 1 PR
review is the editorial review; that is **not** a human legal sign-off. Help and About/trust
are deliberately excluded: indexing them without owner contact/legal identity would make
them untrustworthy. They can be authored and reviewed later by adding the required owner
details, setting `reviewed:true` and adding them to the release allowlist in a separate
reviewed change. Legal, imprint and subprocessors pages remain drafts until owner/counsel
sign-off. No page can become indexable by flipping a single review flag: the allowlist must
also name it, and validation rejects an allowlist entry that is missing or unreviewed.

**Pricing-page credit copy (documented product default, from brief §2.1).** The pricing page
includes, as the current product rule:

- one credit is consumed per connected call to one practice;
- no-answer, busy, pre-connect-failed and system-failed attempts within the bounded retry
  policy do not consume a credit;
- an "any suitable practice" request may spend one credit per connected practice, under a
  maximum set by the user; and
- hard per-call duration and retry caps apply.

This is the documented product default, not a final contractual term. The page must label
it as the current product rule and keep the final consumer/legal wording review-gated; exact
numeric duration/retry caps are not specified in the brief and must not be invented. It must
not add purchase, tax or refund claims (no Buy/Checkout, no "VAT included", no refund
promise). If owner/legal review cannot support a phrase, the affected phrase stays
review-gated and is not silently omitted from the page plan; the page must not overstate an
unconfirmed term.

Public 404 is a simple localized page (noindex) and is not in sitemaps. Auth screens are not
added in Stage 1 (existing cookie-auth screens remain in the app at `/app/`). Specialty
pages, practice/doctor pages and review-gated market child pages are deferred until real
directory coverage/quality gates exist. The public footer/navigation links only to pages
that are currently reviewed; legal links appear once published.

**No page may contain an unresolved legal placeholder in reviewed content.** Until the legal
identity and counsel sign-off exist, legal pages are drafts (noindex, unlinked, visible
draft notice) and are excluded from hreflang/sitemap. This is intentional and must be
reported as an open gate, not hidden with fabricated legal text. The pricing page displays
the confirmed pack facts, validity and the documented default credit-consumption rule;
final consumer/legal wording and tax/refund/purchase claims remain review-gated and are not
presented as final terms.

### 4.2 Content source and authoring workflow

- Each page/locale is a JSON content document with typed blocks, metadata and a review
  flag. `en` is the only locale now; adding a locale means adding
  `locales.json`/messages/pages and leaving `reviewed:false` until the owner/editor
  approves. A missing page is 404, not a mixed-language fallback. Completeness/validation
  fails in tests/startup if keys/blocks/tokens/IDs are wrong.
- For the five Stage 1 English marketing pages, the owner-authored brief is the factual
  source and the Stage 1 PR review is the editorial review; the release allowlist records
  the approved set. That is not human legal sign-off. The content owner/editor must still
  review legal/high-stakes pages, Help/About once owner contact/legal identity exists, and
  any future locale/page. No auto-published machine translation; translation is drafting
  assistance only.
- Legal documents have an explicit version/effective date when approved. Stage 2 uses those
  versions for consent snapshots; the market config's `legal_document_versions` stays empty
  until the same approved values exist.
- Copy is factual and trust-oriented: no medical claims, no implied real-time availability,
  no fake reviews/credentials, no invented legal entity/address/contact, no "book now"
  action while no market is enabled. The site states the service is not yet orderable in
  any enabled market.
- No programmatic/thin pages in Stage 1. Do not create city × specialty combinations without
  real unique directory content.

### 4.3 Consent UI and analytics facade

**Decision:** public analytics facade + allowlist + consent UI ship in Stage 1. Account-linked
and server-side analytics ship with Stage 2/later; the public facade is framework-agnostic
JavaScript served from `/site/assets/`, with no-op and GA4 adapters. GA4 is `off` by default
and has no property/ID in this run. This is the smallest split: public-page measurement and
cookie consent do not need identity, while identity events need Stage 2.

- Consent UI is keyboard-accessible, uses clear Accept/Reject choices of equal prominence
  (no dark patterns), is reopenable from the footer as "Cookie settings", and is a
  progressive enhancement (content is still readable with JS disabled). If no optional
  tracker is configured, the banner need not display; preferences still work when analytics
  is later configured.
- Consent state is stored locally with a schema/version; it is not an account consent record.
  Default before a choice is reject/no tracking. Analytics loads only after affirmative
  consent and only when a valid configured provider exists and required legal pages are
  reviewed.
- **Allowlist (Stage 1 public events):** `page_view` (canonical page id/path/locale; no
  query), `language_changed` (from/to reviewed locale), `pricing_viewed` (locale,
  catalogue version), `cta_clicked` (allowlisted CTA id, locale). Unknown event names or
  properties are dropped. No user IDs, emails, phone numbers, names, reasons, transcript or
  free-text search; no health data; no IP/query-string enrichment by the facade. No consent
  decision is sent to analytics.
- The event dictionary/allowlist is versioned data/code; tests assert unknown events are
  dropped and requests contain only allowed fields. GA4 script/connect domains are added to
  CSP only when configured; no third-party request occurs before consent.
- Legal cookie policy must be reviewed before enabling GA4. Search Console/Bing are not
  analytics; their external setup remains open.

### 4.4 Initial locale and market decision

- **Locale:** `en` only and marked reviewed per the task default; English is the only
  locale eligible for indexability. D2 variants/codes for all other requested locales remain
  owner decisions; they are not published or indexed. The registry supports `rtl` and
  additional BCP 47 tags without code changes.
- **Market:** market model is market-agnostic. Austria/Vienna from the README is the
  candidate initial market, recorded with all gates false and `enabled:false`; it is shown
  as unavailable and cannot be ordered. UI locale is independent of call language;
  `call_languages` is empty until the market/legal/provider review approves them.
- **No hardcoded market/city/language/currency/phone/legal values** in UI or server code.
  A synthetic enabled market and a synthetic RTL locale are used only inside tests to prove
  the model; they are never shipped as production data.
- Ordering is unavailable until every market gate passes. A market-specific catalogue
  endpoint returns 404 while the market is disabled. The markets page must not imply
  ordering or availability.

### 4.5 Accessibility, mobile and RTL baseline

- Semantic landmarks (`header`/`nav`/`main`/`footer`), one H1/page, visible focus, skip link,
  keyboard-operable navigation/consent, descriptive link text, form/label semantics where
  present, sufficient contrast, no reliance on color alone, reduced-motion support, zoom to
  200%, and no horizontal overflow at mobile widths.
- CSS uses logical properties and is tested in RTL; direction is set from the locale
  registry. Fonts are system stacks; no blocking third-party font/CSS. Images (if any) have
  dimensions/alt text and are local. Consent UI does not shift layout excessively.
- AJAX/JS is not required for content, navigation, metadata or pricing table; the public
  pages must remain meaningful with JS disabled. The SPA's existing UI is not redesigned
  here; its Stage 2 i18n/RTL work uses the same registry.
- Core Web Vitals are checked manually on the main public templates during implementation
  (Lighthouse/mobile); no field-data claim is made. Automated accessibility checks are a
  baseline, not a substitute for a manual keyboard/screen-reader review.

---

## 5. Delivery task breakdown, files and compatibility

Each commit must compile and keep `make verify` green; the public site is not mounted until
the routing commit so earlier changes are additive. The commits can be squashed only by the
normal review/merge process; do not combine unrelated stages.

| # | Commit intent | Likely files/areas | Tests/evidence |
|---|---|---|---|
| 1 | `feat(catalogue): add pack/market domain, effective-date resolver and expiry contract` | `internal/core/domain/catalogue.go`; `internal/core/ports/catalogue.go`; `internal/core/catalogue/service.go`; new `internal/core/validity/expiry.go`; tests | Unit tests for seed schema/effective windows/market fallback/validation; fixed-fixture expiry month-end/leap/DST/non-UTC tests; `go test ./internal/core/...` |
| 2 | `feat(catalogue): embed the read-only seed and wire it in the app` | new `internal/adapters/catalogue/embedded/{catalogue.json,catalogue.go}` + tests; `internal/app/app.go`/`providers.go`; `go.mod`/`go.sum` only if needed | Adapter load/validation tests; `app.New` wiring test; no route change yet |
| 3 | `feat(config): add public-site origin, verification and analytics settings` | `internal/core/config/config.go`, `env.go`, tests; README config table later | Env/default/validation tests; strict unknown-env behavior preserved |
| 4 | `feat(api): expose read-only public catalogue and market endpoints` | `internal/httpapi/public.go` (or equivalent), `internal/httpapi/server.go`; tests | Contract tests: exact pack facts, no internal fields, 404 for disabled market, error envelope, no auth |
| 5a | `feat(publicsite): add locale/content model and SSR renderer` | new `internal/publicsite/{site,content,render}.go`, templates, content schema, test fixtures | Loader/validation/render tests; synthetic RTL fixture |
| 5b | `feat(publicsite): add reviewed English marketing pages` | `content/en/pages/*.json`, `content/indexable.json`, templates/nav/footer, `assets/site.css`; page tests | Raw-HTML content checks; no-JS readability; links/review gate; exact allowlist/indexable-set tests |
| 6 | `feat(publicsite): add server-rendered pricing from the catalogue` | pricing content/template block; resolver call; tests | Same resolver as API; exact pack facts; documented default credit-consumption rule present; no Buy/checkout/tax/refund claim; final legal wording review-gated |
| 7 | `feat(publicsite): add legal/consent page scaffolding and consent UI` | legal page JSON, `legal-identity.json`, `site.js`, templates; tests | Draft/noindex/unlinked legal pages; unreviewed-token validation; keyboard-accessible consent UI |
| 8 | `feat(publicsite): add SEO artifacts and the indexability gate` | `seo.go`, canonical/hreflang/sitemap/robots/JSON-LD, crawler policy, tests | Origin/host/locale/page gates; XML/JSON-LD parse tests; crawler policy tests |
| 9 | `feat(analytics): add consent-gated facade and allowlist` | `assets/analytics.js`/allowlist, config injection, CSP hooks, browser/unit tests | No requests before consent; unknown events dropped; no sensitive fields |
| 10 | `feat(http): mount the public site at root and serve the SPA under /app` | `internal/httpapi/server.go`; route precedence/404 behavior; `web/index.html` and placeholder noindex; README quickstart; tests | Root redirect, public route, app/legacy noindex, API/webhook precedence, SPA handler tests; Go-only placeholder |
| 11 | `test(web): add Playwright public-site/accessibility checks` | `web/playwright.config.ts`, `web/e2e/*.ts`, `web/package.json`/lock, `Makefile` target, `.github/workflows/ci.yml` | Browser tests listed in §6; no live network |
| 12 | `docs: record public-site, catalogue/API, SEO/accessibility and gate evidence` | new `docs/public-site.md`; `docs/api.md`, `docs/architecture.md`, `README.md`, `PROGRESS.md`; plan/README stage status as appropriate | Documentation matches code; open gates recorded, not closed |

**New dependencies (plan-level decisions):**

- **Go:** promote existing indirect `golang.org/x/text` to direct for locale-aware
  number/currency formatting in SSR; it is already in `go.mod`/`go.sum`, so no new module
  is downloaded. No new runtime Go module is added for SSR/content.
- **Web test-only:** add `@playwright/test` and `@axe-core/playwright` dev dependencies and
  a Playwright browser install. Justification: jsdom/Go tests cannot validate consent
  request gating, keyboard/focus behavior, mobile layout/RTL overflow or rendered
  accessibility. These packages are not shipped in the app bundle, and tests make no live
  provider calls. Stage 1 adds no runtime frontend dependency (no router/i18n/Firebase).
- **Stage 2 only:** Firebase JS SDK/Admin SDK and the minimal app router/i18n decision are
  deferred; no Firebase dependency lands in Stage 1.

### 5.1 Possible file/area map

- New: `internal/core/domain/catalogue.go`, `internal/core/ports/catalogue.go`,
  `internal/core/catalogue/`, `internal/core/validity/`, `internal/adapters/catalogue/embedded/`,
  `internal/publicsite/` (Go, content, templates, assets, tests), `docs/public-site.md`,
  `web/playwright.config.ts`, `web/e2e/`.
- Edited: `internal/core/config/{config.go,env.go}` and tests; `internal/app/app.go` (and
  provider wiring if needed); `internal/httpapi/{server.go,new public handler}` and tests;
  `web/index.html`/Go placeholder noindex; `web/package.json`/lock; `Makefile`;
  `.github/workflows/ci.yml`; `README.md`, `docs/api.md`, `docs/architecture.md`,
  `PROGRESS.md`.
- Unchanged: call engine (`internal/core/agent|runner|scheduler|recorder|notify`), telephony,
  speech/dialogue adapters, storage, auth service, existing payments/order handlers and
  Postgres migrations. No rewrite of the Go engine.
- The public site must not import `internal/app` or adapters; it receives the catalogue
  port/service and config. `internal/httpapi` remains the HTTP composition point. Update the
  documented dependency law accordingly; `make check-deps` continues to protect core.

### 5.2 Migration and backward compatibility

- **No database migration or data backfill.** Existing local/Postgres stores and migrations
  are untouched. The old order payment gate remains for the prototype; no new pack flow
  reuses it.
- **Existing API:** all `/api/v1/...` routes, auth cookie behavior, owner scoping, order
  endpoints, webhooks and health response remain. New endpoints are additive and read-only.
  Public handlers must tolerate a nil catalogue for hand-built `&app.App{}` test fixtures
  (e.g. return the normal error/empty state), while `app.New` always wires the embedded
  source; this keeps the existing API tests independent of the new module.
- **Existing SPA:** the React components, API client, auth and SSE behavior are unchanged.
  The SPA is served by the same handler at `/app/` and the legacy paths; its existing tests
  and build must pass. Checkout success/cancel URLs `/dashboard` and `/orders` still resolve
  to it and get `noindex`. The old `/` app entry is replaced by the public root; update the
  README quickstart and add a visible app link. This is the only user-facing entry change.
- **Vite dev:** the SPA remains at 5173 with its existing `/api`/`/webhooks` proxies; the
  public site is run via the Go binary. No CORS or cookie path changes.
- **Go-only builds:** public pages and metadata are embedded Go assets and work in
  `make build-go`; the SPA placeholder remains for the app path and is noindexed. Node is
  still needed only for the real SPA/web tests.
- **Tests:** extend existing server/web tests rather than deleting them. Add explicit tests
  that the API/webhook error envelope is not replaced by public HTML, that the SPA still
  serves its paths, and that the legacy checkout return paths still work.
- **Stage 2 seam:** the public site/app can link to `/app/`; Stage 2 adds its auth/account/
  consent routes under `/app/*` without changing public URLs. The content manifest's legal
  versions and the market model are the inputs for Stage 2 consent records.

---

## 6. Test plan

All normal tests are fake/emulator-free (no live provider/credential) and run without
Stripe, Firebase, telephony, directory, Search Console or GA4 accounts. No test uses real
health/personal data. Go tests use `httptest` and embedded fixtures; browser tests must
abort/block any non-loopback request.

### 6.1 Unit/integration/SSR checks

- **Catalogue/domain:** exact seed facts; schema/duplicate/overlap validation; effective
  window boundaries (`at < from`, `at == from`, `at == until`), `enabled`/gates; market
  fallback/override; disabled market 404; missing active offers; public projection excludes
  Stripe/internal fields; clock injection. A guard test checks the pack numbers are sourced
  from the seed and not duplicated in public-site/SPA client code. Validity tests cover the
  full fixed-fixture matrix in §3.6 (month-end clamping, leap year, DST spring/fall,
  local-not-UTC date, non-UTC zones, invalid zone/months).
- **Content/i18n:** JSON schema/block/message validation; unresolved tokens; missing keys/
  pages; duplicate slugs; review flags; adding an RTL fixture emits `lang`/`dir` and no
  indexability; legal identity partial/empty keeps legal pages draft; no placeholder text in
  a reviewed page. The release allowlist must exactly equal the five-page Stage 1 set in
  §4.1; naming an unreviewed/missing page fails validation, and a page with `reviewed:true`
  but absent from the allowlist is still noindex. Help/About/legal remain non-indexable.
- **SSR HTML:** for each of the five Stage 1 indexable pages (`home`, `how-it-works`,
  `pricing`, `markets`, `safety`) the raw response contains title/description/H1/main
  content/navigation/footer in the initial HTML, with correct canonical/hreflang/x-default;
  no JS required. `Content-Type` is HTML/charset; `Cache-Control` is correct; 404/redirects
  are status-correct. Pricing HTML uses the same resolved pack facts as the API, contains
  the documented default credit-consumption rule (both credit and no-credit cases plus the
  user maximum and hard caps), and contains no purchase/checkout/tax/refund claim. Page with
  no active packs shows the neutral state.
- **SEO artifacts:** robots group/policy output; host-root robots with per-locale sitemaps;
  sitemap XML/index parse and inclusion/exclusion; `lastmod`; noindex pages absent; hreflang
  only to indexable versions; JSON-LD parses and contains only truthful fields; no
  `Product`/`Offer`, ratings or invented legal identity while not applicable. Sitemap and
  hreflang contain exactly the five-page allowlist; Help/About/legal records are absent.
- **Indexability/noindex:** origin unset, host mismatch, locale/page `reviewed:false`,
  allowlist exclusion, legal draft, public 404 and app/legacy paths all produce noindex and
  no sitemap/hreflang; a reviewed page missing from the allowlist and a draft present in it
  both fail closed; app responses carry `X-Robots-Tag`; root/app/legacy route behavior;
  `robots.txt` does not block app noindex paths; API/webhook JSON 404 precedence.
- **Security/privacy:** no public response leaks internal catalogue fields; no query
  strings in canonical/analytics payloads; no third-party script before consent; unknown
  analytics events/properties dropped; no request/response logs containing secret values;
  CSP/headers present; public pages accept no unauthenticated write.
- **Backward compatibility:** existing `internal/httpapi`, `internal/app`, `web` and
  package tests; checkout return paths; existing API contract; no Postgres/tag changes.

### 6.2 Browser/accessibility/RTL checks

Playwright against the embedded binary built by `make build` (local loopback only; block
all non-loopback requests; no real GA4/Firebase/Stripe/telephony):

- content visible with JavaScript disabled on the five reviewed pages
  (home/how-it-works/pricing/markets/safety); Help/About/legal drafts, if previewed, show
  noindex and are not linked; no content hidden behind a consent/login wall;
- consent: with analytics off no tracker/banner request; with a fake/test GA4 config, zero
  analytics requests before a choice, reject yields none after reload, accept yields only
  the allowlisted script/events (intercepted, no network); footer settings reopens it;
- mobile viewport (e.g. 390×844) and desktop: no horizontal overflow, usable nav/consent,
  readable focus states; keyboard tab/Enter/Escape path; skip link;
- RTL: synthesized direction/dir fixture and CSS logical-layout check (no overflow); no
  unreviewed locale is served/indexable;
- automated axe checks on the five reviewed pages and the consent UI (plus draft pages when
  previewed); fail on serious/critical issues; manual keyboard/screen-reader review recorded
  in the PR;
- pricing/consent screenshots for desktop/mobile and RTL evidence; browser console/network
  failure checks.

### 6.3 Commands

Run from `/Users/q/Insteadly-mvp`:

```bash
# Go: dependency guard, full suite and race tests
make verify
go test -race -count=1 ./internal/core/catalogue/... ./internal/core/validity/... \
  ./internal/adapters/catalogue/... ./internal/publicsite/... ./internal/httpapi/... \
  ./internal/core/config/... ./internal/app/...

# SPA build/tests (unchanged SPA, no new runtime deps)
cd web && npm ci && npm test && npm run build
cd /Users/q/Insteadly-mvp

# Embedded SPA binary for app/noindex/browser checks
make build

# One-time browser install; then Stage 1 browser/axe suite
cd web && npx playwright install chromium
cd web && npm run test:e2e
```

Add a `make web-e2e` target that builds the embedded binary and runs the Playwright suite;
CI gets a dedicated Node+Playwright job. Use `/Library/Developer/CommandLineTools/usr/bin/make`
if the macOS `/usr/bin/make` shim fails. Do **not** run `make live-test*` or require
Postgres for this stage. Expected evidence in the PR: all commands green, no non-loopback
browser requests, no console/network failures on public pages, and no credentials used.
Search Console/Bing verification, sitemap submission, crawler-access checks and prompt-panel
baseline are external gates and must be reported separately, not inferred from these tests.

---

## 7. Risks, open gates, rollback and Stage 1 definition of done

### 7.1 Risks and mitigations

| Risk | Mitigation |
|---|---|
| Public SSR becomes a second app/framework | Small data-driven renderer, shared Go binary, no JS framework; page set capped; content is data, layout code only. |
| Root URL change breaks the prototype entry/checkout returns | Keep legacy `/dashboard`/`/orders` serving the SPA; update README and add `/app` app link; test checkout return paths; document the change. |
| Pack facts leak/hardcode into client code | Seed is the only source; contract/guard tests; public page SSR via resolver; no Buy/checkout in Stage 1. |
| Pricing/credit wording is read as final contractual terms | Page labels the rule as the documented product default; final consumer/legal wording stays review-gated; no purchase/tax/refund claims; Terms page remains draft. |
| Expiry differs across month-end/DST/timezone boundaries | Single pure-core contract §3.6 with explicit clamping, local-date semantics and fixed-fixture tests; no client calculation; later ledger must persist its UTC result. |
| Unreviewed legal/locale content gets indexed | Fail-closed page/locale/origin/host gates plus an explicit release allowlist; legal/Help/About drafts unlinked/noindex; tests; origin kill switch; no auto-translation publish. |
| Search Console/Bing/Google/AI visibility claimed without evidence | External gates tracked; Stage 1 reports only artifacts/tests; no rank/citation guarantees. |
| GA4/consent privacy failure | Off by default; no script before consent; allowlist/no IDs; legal cookie policy prerequisite; browser request assertions. |
| Host/origin misconfiguration causes wrong canonical or staging indexation | Configured origin controls canonical; host mismatch noindex/disallow; domain/DNS owner gate; tests. |
| New browser dependency slows CI | Test-only dependency, dedicated job; no runtime bundle impact; local fallback manual browser checks if CI unavailable, with explicit evidence. |
| Status docs diverge again | PR requires README/API/architecture/PROGRESS updates and explicit open-gate evidence. |
| Scope creep into Stage 2/payments/calls | Stage boundary and unchanged files listed; no Firebase/Stripe/call-engine code in Stage 1. |

### 7.2 Open owner gates/questions

- **D1/D2/D9/D10:** approved initial market/call language, locale codes/variants, Firebase
  plan/Apple setup, production telephony provider — open; Stage 1 remains market-agnostic
  and English-only, with AT/Vienna disabled.
- **D4/D11/D12:** tax treatment, refund/chargeback policy, exact numeric duration/retry
  caps, final consumer/legal wording and Stripe Price IDs remain open. The brief's default
  expiry rule is now the implemented contract (§3.6); the documented credit-consumption
  default is shown on pricing (§4.1); pack facts/validity periods are recorded. Legal/
  consumer wording is still review-gated; no payment path exists. Stripe CLI test access is
  unavailable now (expired key/no MCP); configure it only in the later payment stage.
- **D13:** final crawler/training policy, Search Console/Bing ownership/verification, GA4
  property and prompt-panel baseline — open; Stage 1 provides hooks/provisional data only.
- **D5/D6/D7/D8:** directory source, AI provider/data-protection decision, transcript/audio
  policy, notifications — later phases; not block Stage 1 code.
- **Legal/content:** legal entity/registered address/contact, counsel review, imprint
  requirement, legal document versions, DPIA/DPA/subprocessor approval — owner/counsel
  gates. The five Stage 1 English marketing pages use the owner-authored brief as factual
  source and the Stage 1 PR review as editorial review; that is not human legal sign-off.
  Help/About and legal/imprint/subprocessors remain drafts/noindex/unlinked until owner
  details and (where needed) counsel sign-off exist. No legal details may be invented.
- **Production:** canonical origin, domain/DNS, deployment region, secret-manager choice,
  staging protection/Search Console/Bing access. Without an origin the site is fail-closed
  noindex.
- **Product:** whether to show unavailable candidate markets on the public markets page
  (Stage 1 default: show as unavailable, no separate market pages), and whether to launch
  English content before any market is enabled. These are owner choices and remain open.

### 7.3 Rollback

- No Stage 1 database/data migrations or irreversible side effects. Revert the offending
  commit or redeploy the previous binary. Reverting the routing commit restores the SPA at
  `/` and removes public routes.
- **Indexability kill switch:** unset `INSTEADLY_PUBLIC_SITE_ORIGIN` (or use a non-matching
  host) and restart; all public pages become noindex and robots disallows. No code rollback
  is needed for an SEO incident. Legal review flags can be turned off in reviewed content;
  analytics can be set to `off`.
- Pricing/visibility issue: revert/mark offers disabled in a new data version; no Stripe
  objects or payments exist in Stage 1. No customer/health data exists in public-site code.
- Stage 2/3 rollbacks remain in their own plans; Stage 1 does not create their data.

### 7.4 Stage 1 definition of done

- The Stage 1 commits are independently reviewable and `make verify`, the full race tests,
  `npm test`/`npm run build`, embedded `make build` and the browser/axe suite pass without
  live providers/credentials; `make check-deps` is green; no Postgres/live test is required.
- The public reviewed pages return meaningful content in the initial HTML without JS;
  raw-HTML tests cover every page; no indexable page is client-only; noindex/app boundaries
  are tested; public 404/redirect behavior and API/webhook precedence are covered.
- The exact Stage 1 indexable set is `home`, `how-it-works`, `pricing`, `markets`, `safety`;
  these are the only entries in `content/indexable.json`. Help, About/trust and the legal
  pages (privacy, terms, cookies, imprint, subprocessors) remain `reviewed:false`, noindex
  and unlinked. The five indexable pages use the owner-authored brief for facts and the
  Stage 1 PR review for editorial review; no human legal sign-off is claimed.
- English is the only locale present/indexable; RTL infrastructure is tested with a
  synthetic fixture; language switching/fallback/review gates work; adding another locale is
  data+review, not a code fork.
- Canonical/self-canonical, hreflang/x-default, per-locale sitemaps, host-root robots,
  metadata, truthful JSON-LD, crawler policy and the origin/review/host/allowlist
  indexability gate are implemented and tested. A review flag alone cannot index a page;
  the allowlist must name it, and drafts in the allowlist fail validation. Legal pages
  remain draft/noindex/unlinked until owner and counsel supply/approve identity and text; no
  legal values are invented.
- The server-owned catalogue/market model, exact seed facts, deterministic expiry contract
  (§3.6) and read-only public API are implemented and tested. The SSR pricing page shows the
  pack facts, validity and documented default credit-consumption rule (both credit and
  no-credit cases, user maximum, hard caps), with final legal wording review-gated and no
  purchase/tax/refund claim. The client never hardcodes pack facts; no Stripe ID/internal
  gates leak; AT/Vienna is unavailable for ordering; no checkout/payment path is added.
- Consent UI gates optional analytics; the facade has no-op/GA4 adapters, no tracker is on
  by default, the event/property allowlist is tested, and no personal/health data, query
  strings or user IDs appear in analytics/URLs/logs. Public responses have the stated
  security headers and the analytics/legal prerequisites.
- Abandoned/unnamed markets, unreviewed locales, thin specialty/practice content and all
  Stage 2/later functionality are absent; the existing SPA/API/call engine and their tests
  remain compatible (apart from the documented root→`/app` entry change).
- README/API/architecture/PROGRESS and a public-site/SEO/analytics document reflect the
  actual code and list every open gate. No contradictory claim (Stripe configured, real
  phone qualified, Search Console verified, legal sign-off, market enabled) is made.
- Stage 1 code is complete but **not a Phase 0 exit or production launch**: real phone,
  legal/provider, Firebase/Apple, Stripe test-mode, directory, deployment, Search Console/
  Bing, legal sign-off and owner content for Help/About/legal pages, and GA4 remain open
  external gates.

### 7.5 Changed assumptions from the brief/recommended shape

1. The PUBLIC layer is Go SSR in the existing binary, not a separately generated static
   content layer; SSR satisfies the requirement and avoids a second framework/build. The
   pricing page is per-request server-rendered so prices/validity do not require a client
   build. The read port leaves room for a DB-backed catalogue later.
2. Content is structured JSON data rendered by Go templates; no Markdown/React SSG
   dependency. Playwright/axe are test-only dependencies.
3. The authenticated SPA moves to `/app/`; legacy `/dashboard` and `/orders` remain for
   existing checkout compatibility and are noindex. Stage 1 adds no router; Stage 2 owns app
   routes and i18n/RTL.
4. Stage 1 includes only the public-site analytics facade/consent UI; server-side/account
   analytics and consent records are Stage 2. GA4 is off and no property/ID is configured.
5. Legal pages are staged as review-gated drafts because no legal entity/address/contact or
   counsel approval exists in this run; Stage 1 records that gate rather than inventing
   legal facts. English is the only eligible/indexable locale. The exact Stage 1 indexable
   marketing set is `home`, `how-it-works`, `pricing`, `markets`, `safety`; Help/About are
   excluded until owner contact/legal identity exists, and legal/high-stakes pages need
   their own review flags.
6. No `Product`/`Offer` JSON-LD is emitted until purchasing exists; the Stage 1 pricing
   page shows confirmed pack facts via `Service`/content but is not a sales offer. The
   documented default credit-consumption rule from the brief is included as product copy;
   the deterministic expiry rule from brief §2.1 is implemented/tested now (§3.6). Final
   consumer/legal wording, exact numeric caps, tax and refund claims remain review-gated.
7. Austria/Vienna is listed only as an unavailable candidate; no child market, specialty or
   practice pages are generated without directory/legal gates. No ordering in Stage 1.
8. The site origin is a new explicit env gate; if unset, indexing is fail-closed. Search
   Console/Bing verification is an owner action, not an implementation claim.
9. The old `Order`/`MarkPaid` prototype remains untouched and reachable only through the
   noindex legacy app paths; the new catalogue is not wired to payments or calls.

---

## 8. Requirement traceability (Stage 1)

| Requirement | Stage 1 status |
|---|---|
| WEB-1 public localized site / switcher / fallback / RTL | Public SSR, `en` only reviewed, switcher/review/fallback rules, RTL infrastructure; more locales owner-gated |
| WEB-2 market/city model, unsupported unavailable | Read-only market model and public availability page/API; orderable selector later; AT/Vienna disabled |
| WEB-3 Firebase auth/phone/account deletion | **Stage 2** |
| WEB-4 legal/imprint/privacy/terms/cookie/consent | Page scaffolding, review-gated drafts, consent UI; account/versioned records **Stage 2** |
| WEB-5 analytics facade/allowlist | Public facade/consent/allowlist; account/server analytics **Stage 2/later** |
| WEB-6/7 directory search/call card | Not in Phase 1; later phases |
| WEB-8/9 dashboard/live call | Existing prototype SPA; later phases |
| WEB-10 accessibility/keyboard/screen-reader/contrast/RTL/mobile | Public templates/consent tested in Stage 1; manual review recorded; app surfaces Stage 2 |
| API-1 Firebase token verification/exchange | **Stage 2** |
| API-2 markets/cities/directory | Read-only market projection now; directory later |
| PAY-1 server price catalogue | Read-only versioned catalogue, public API/SSR page, documented default credit-consumption rule on pricing, deterministic expiry contract (§3.6); checkout/credits later |
| PAY-2..6 Stripe Checkout/webhooks/credits/tax/refunds | Not in Stage 1; no Stripe access assumed |
| GROW-1 initial-HTML public content/private noindex | Stage 1 |
| GROW-2 canonical/hreflang/sitemaps/robots/reviewed-only | Stage 1; verification/submission external |
| GROW-3 truthful JSON-LD | Stage 1 (no Product/Offer until purchase) |
| GROW-4 Search Console/Bing/AI reporting | Hook/artifacts only; owner verification open |
| GROW-5 intentional crawler access tested | Policy/data + tests; production CDN/WAF verification external |
| GROW-6 canonical facts/content quality/measurement baseline | Public canonical fact set + content review gates; prompt baseline owner/later |
| GROW-7 Core Web Vitals/mobile/accessibility | Manual/automated Stage 1 checks; no field-data guarantee |
| Calls/transcripts/notifications/ops | Not Phase 1; untouched/out of scope |
