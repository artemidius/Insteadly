# Insteadly MVP — SEO & LLM Visibility Plan

**Status:** draft for review · 2026-12-18
**Companions:** [MVP product definition](README.md) · [high-level implementation plan](implementation-plan.md)
**Scope:** acquisition through organic search and AI answer engines for the MVP. It does not
promise rankings or citations; it specifies the public content, technical foundation and
measurement needed to compete for them.

---

## 1. Why this is in the MVP

Many people will first describe their need to a search engine or an AI assistant ("find a
dermatologist who accepts new patients", "who can call a doctor for me", "book a doctor
appointment in my language"). Both channels need the same foundation:

1. public, crawlable, accurate pages that answer real questions;
2. a consistent set of facts about the product, price, markets, process and limits;
3. credible third-party sources that mention/cite the service;
4. measurement of what is discovered and converted.

Google's current guidance is explicit that its generative AI features are grounded in
Search and that **optimising for generative AI search is SEO**: the same quality, technical
and content fundamentals apply. "AEO" and "GEO" are labels, not separate ranking systems. The
plan therefore does not rely on special AI-only tricks.

For non-Google LLM/answer systems, visibility also depends on their crawlers, retrieval and
third-party citations. There is no universal ranking control. The practical approach is:
make the facts easy to find, allow the relevant crawlers to read public content, earn
mentions where it matters, and measure prompts.

---

## 2. Principles

- **Public pages must have their content in the initial HTML** (server-rendered or
  statically generated). A client-only SPA is not an acceptable foundation for the public
  SEO/LLM layer.
- **Quality over page count.** Create genuinely useful, unique content. Do not mass-generate
  a page for every query variant or locale. Google treats scaled content abuse as spam, and
  it is a poor long-term strategy.
- **One canonical truth.** Product name, description, pricing, supported markets, process,
  safety/limitations, contact and legal identity must agree across the website, structured
  data, third-party listings and app.
- **Index only what is ready.** A locale or market page should not be indexable until its
  content (and legal/high-stakes content) has been reviewed. Thin auto-translated pages hurt
  the whole domain.
- **Trust first for a health-adjacent product.** Be explicit about what Insteadly is and is
  not, how AI is used, how data is protected, who is behind it and how the directory is
  sourced. Do not invent reviews, credentials, medical claims or availability.
- **Measure, don't guess.** Set a baseline for classic search and LLM prompts before
  launch, then review monthly. Rankings/citations are influenced by many factors and can
  change; treat them as a program, not a one-off task.

---

## 3. Technical foundation

### 3.1 Rendering and hosting

- Public landing, pricing, markets, specialties, help, trust and legal pages are built with
  **SSG or SSR** and deliver meaningful HTML without executing JavaScript.
- The authenticated app (dashboard, call-card assistant, checkout, transcripts) is
  **noindex,nofollow** and not part of the content site; private/health data must never be
  indexed.
- **Recommended MVP shape:** a statically generated public content layer plus the existing
  React SPA for the authenticated app, served on the same origin. This keeps the current
  app and session/SSE model and avoids a full framework rewrite. If the team prefers a
  single React SSR/SSG framework, decide that in Phase 0; the requirement is the same.
- Do not rely on dynamic rendering as a workaround. Google can process JavaScript, but
  content availability for other crawlers and for LLM/answer systems is more reliable with
  server-rendered HTML. JavaScript SEO best practices still apply where JS is used.
- Keep the public site fast: optimised images, subsetted fonts for the supported scripts,
  minimal third-party scripts, no layout-shifting cookie walls. Core Web Vitals (LCP, INP,
  CLS) are a launch gate on mobile.
- Google's guidance notes that the site must be indexed and eligible for Search snippets,
  and that a site must be included in Search generative AI features in Search Console to be
  eligible. Verify/opt in where required.

### 3.2 URLs, languages and markets

- One canonical HTTPS host; one URL per piece of content; lowercase, hyphenated slugs.
- Use a locale prefix and market/city path where content is market-specific, for example
  `/{locale}/...` or `/{locale}/{country}/{city}/...`. The exact scheme is a Phase 0
  decision, but it must be consistent and stable.
- **hreflang** for every published locale/market version, including self-reference and an
  `x-default`; canonical URLs must be self-referencing; never hreflang a noindex or missing
  page.
- Do not auto-redirect users by IP to a locale. Offer a visible language/market switcher;
  each version must be crawlable independently.
- `noindex` for:
  - the authenticated app and account pages;
  - checkout/payment confirmation and transcript pages;
  - internal search results, filtered listing combinations and thin directory pages;
  - unpublished markets, unreviewed locales and staging/preview deployments;
  - duplicate or parameterised URLs.
- Keep `robots.txt` consistent with noindex: do not block a URL in robots.txt and also
  expect its noindex to be seen. Use one mechanism deliberately.
- Sitemap indexes per locale and section, generated from the same content source, with
  last-modified dates. Submit to Google Search Console and Bing Webmaster Tools.
- Keep locale content genuinely localized: translations, local units/phone formats, local
  emergency guidance, local legal entity/terms where required. No mixed-language pages.

### 3.3 Metadata, structured data and social

- Per page: unique title, meta description, H1, canonical, robots, Open Graph/Twitter
  cards, image alt text and favicon/site name.
- JSON-LD structured data where it is truthful and applicable:
  - `Organization` and `WebSite` with the legal entity/contact and `sameAs` profiles;
  - `BreadcrumbList`;
  - `Service`/offer information for the call service and `Product`/`Offer` for packs
    (actual price, currency, availability, matching the pricing page);
  - `Article` for editorial/guide content with author/reviewer and dates.
- Structured data is not required for Google's generative AI surfaces and there is no
  special "AI schema". It is still useful for rich results and machine understanding; keep
  it accurate and validated. Do not add fake ratings, review counts or medical claims.
- Use the content structure humans need: descriptive headings, short sections, tables for
  prices/comparisons, a clear answer near the top, and a short "what this does not do"
  section. This is good content design, not a magic AI format.

### 3.4 Crawler access

- Verify that Googlebot, Bingbot and public page fetchers can reach the site through CDN,
  WAF, bot protection and hosting. Test with crawl tools and server logs.
- Explicitly allow search/answer crawlers that the business wants to reach public content.
  Typical examples include Googlebot/Bingbot, `OAI-SearchBot`, `GPTBot`,
  `ChatGPT-User`, `PerplexityBot` and `ClaudeBot`; verify the current list and policy for
  each provider. `Google-Extended` controls Google's generative AI training/use separately
  from Search; decide that policy deliberately.
- Keep crawler access off the authenticated app, APIs, transcripts, checkout and private
  account data. Robots rules are not a security boundary; authorization must still enforce
  access.
- An optional `llms.txt`/markdown/publisher-context endpoint is low-cost for systems that
  choose to use it. Google says it does not use these files and they neither help nor hurt
  Search visibility. Do not treat `llms.txt` as a substitute for a crawlable site.

### 3.5 Search Console and analytics

- Verify the domain in Google Search Console and Bing Webmaster Tools; submit sitemap
  indexes; check coverage, hreflang, canonical, Core Web Vitals and security issues.
- Use Search Console's AI-feature reporting (AI Overviews/AI Mode) where available to see
  queries/pages; enable generative AI inclusion per current Google guidance.
- Track organic sessions and conversions in the analytics abstraction (see product
  definition §8). Search Console query data is not the same as analytics; keep both.
- Add server-side crawler-log monitoring for AI/search bots and unexpected crawling.
- Avoid putting health data, account identifiers or transcript content in URLs, query
  parameters, analytics or search-console-visible pages.

---

## 4. Content and information architecture

### 4.1 MVP public pages

Start with a small, high-quality set rather than a large generated site:

- Home: what Insteadly does, who it is for, how it works, supported markets/languages,
  pricing entry point, trust/safety and AI disclosure.
- How it works: call card → consent → call → live translated transcript → outcome.
- Pricing: packs, what a "call" means, validity/refunds, payment/tax notes, FAQ.
- Markets/cities: only enabled markets; a clear waitlist/unavailable message for others.
- Specialties: only specialties with real directory coverage; a short explanation of what
  availability means (we call to confirm; no real-time availability claim).
- Practice/doctor pages **only if** the directory data licence and quality allow it; every
  page must have enough unique public information to be useful (not a stub by city ×
  specialty combination).
- Help/safety: what the service is not, emergencies, medical-advice limits, how AI and
  human support work, how to cancel/delete/export data.
- Company/about: legal entity, team, contact, editorial/medical review policy, sources.
- Legal: privacy, terms, cookie policy, subprocessors, security/trust.
- Optionally, a small number of genuinely useful guides (e.g., how to prepare for a call
  with a practice). Do not build a content farm.

### 4.2 Content quality and trust

- Write for the user's actual job-to-be-done and language. Use first-hand product
  experience, real process details and transparent limitations; avoid commodity summaries
  that any AI could generate.
- Use AI tools only as drafting aids. Human review is required; no unreviewed mass
  publication. Check facts, dates and local rules.
- Health-adjacent content: no diagnosis/advice; cite official sources where relevant;
  medical review by a qualified person if medical claims are made; show author/reviewer
  and review date. Follow applicable advertising/medical-claims rules per market.
- Show the legal entity and real contact details. Use only genuine testimonials/reviews
  with consent; never fabricate ratings or credentials.
- State directory provenance and limitations. Do not imply that a practice is "available"
  before the call confirms it.
- Keep content current. Assign an owner and review cadence; prices, market availability and
  policies change.

### 4.3 Programmatic pages

- Localized market/specialty/practice pages can be generated from structured data, but only
  when the dataset is sufficient and the page adds unique information. Enforce a quality
  gate; otherwise noindex or do not generate it.
- Do not create pages for every query variation or every locale combination. Google's
  guidance warns that scaled content created primarily for rankings is abusive and
  ineffective long-term.
- Review directory licensing before exposing practice data publicly.

### 4.4 Third-party authority

LLMs and search systems draw on discussion, directories, press and comparison content as
well as the site itself. For the MVP:

- Keep the same facts everywhere (name, description, pricing, markets, contact, legal
  entity).
- Seek authentic listings: startup/health-tech directories, local business/professional
  directories where appropriate, partner pages, relevant press and community mentions.
- Correct outdated third-party data; respond to legitimate comparisons/listings.
- No bought links, fake reviews, inauthentic mentions or undisclosed paid placements.
  Google's guidance warns that such mentions are not a reliable route to visibility.
- Maintain a simple press/fact sheet and assets for partners; link to canonical pages.

---

## 5. LLM / answer-engine visibility

### 5.1 What to do

1. **Be crawlable and indexed.** Clean HTML, no accidental blocking, sitemap and Search
   Console setup. Most answer engines retrieve from an index or the live web.
2. **Publish canonical facts in machine-readable and human-readable form.** Product name,
   what it does, who it is for, all-in pricing, how it works, restrictions, supported
   languages/markets, contact and privacy. Keep a stable `/about`, `/pricing`, `/how-it-works`
   and FAQ/help set.
3. **Support entity recognition.** `Organization`, `WebSite`, `sameAs`, consistent NAP-like
   details, legal entity and named people. Avoid different descriptions on different
   profiles.
4. **Create citable content.** Specific answers and clear "who/what/where/how much" facts
   are easier to quote than marketing slogans. State limitations and safety plainly.
5. **Earn third-party citations.** Many answer engines quote sources independent of the
   brand. Press, directories, expert/community mentions and partner pages matter. This is
   an ongoing PR/content task, not a schema switch.
6. **Measure prompts.** Maintain a fixed panel of buyer-intent prompts per market/language
   and major assistant. Record whether Insteadly is mentioned, cited, linked and how it is
   described. Review weekly/monthly; fix factual errors.
7. **Measure referrals.** Track visits from AI surfaces (often via referrer or UTM), brand
   search, direct traffic and conversion. Add an optional, consented "how did you hear about
   us?" field at signup/after purchase; do not attach health data.
8. **Evaluate paid AI placements** only after the organic/measurement baseline; they are
   not an MVP requirement.

### 5.2 What not to do

- Do not create separate spam pages for every query variation, auto-translate hundreds of
  unreviewed pages, or publish generic AI-generated articles at scale.
- Do not buy fake mentions or reviews; do not make medical or availability claims you
  cannot substantiate.
- Do not rely on `llms.txt`, "chunking", keyword stuffing or secret AI-only markup. Google
  explicitly says it ignores `llms.txt` and that there is no special schema for its
  generative AI features. `llms.txt` may be useful to other systems; it is optional.
- Do not hide content behind JavaScript, login or consent walls when it is meant to be
  discoverable.
- Do not assume a single citation or ranking is permanent; answer surfaces and models
  change.

### 5.3 Prompt and measurement baseline (MVP)

Create a small dashboard/spreadsheet before launch:

- Query/prompt sets by market and language, e.g.:
  - "How can I book a doctor appointment without calling?"
  - "Is there a service that calls clinics for me?"
  - "Can someone call a doctor in [language] for me?"
  - "How much does an AI medical appointment call service cost?"
  - "[brand] — what is it, how does it work, where is it available?"
- Assistants: Google AI features/Search, ChatGPT Search, Perplexity, Copilot/Bing, Gemini,
  Claude (where each has web access). Re-run on a fixed cadence and record
  mention/citation/link/description errors.
- Sources: Search Console (queries, pages, AI features), Bing Webmaster, analytics
  referrals, server crawler logs, brand-search trend, direct traffic, third-party listing
  checks.
- Baseline before launch, even if it is zero. Revisit after content/SEO improvements.

---

## 6. MVP acceptance criteria

- Public pages are server-rendered or statically generated and contain their content in the
  initial HTML; authenticated/private pages are noindex and not crawlable as content.
- One canonical host and URL scheme; canonical, hreflang and `x-default` are correct for
  every published locale; unreviewed locales/markets are noindex or absent.
- Search Console and Bing Webmaster Tools are verified; sitemap indexes are submitted; no
  critical coverage/security/hreflang errors after ramp-up.
- Core Web Vitals pass on mobile for the main public templates, or a dated remediation plan
  exists before launch.
- JSON-LD validates; product/price, organization, breadcrumb and service facts match the
  visible page. No fabricated ratings/claims.
- The public content set (home, how it works, pricing, markets/specialties, help/safety,
  about/trust, legal) is live in the released locales and has passed content review.
- AI/search crawler access is intentional and logged; no private page is exposed.
- The prompt panel baseline exists and is reviewed on a schedule; a named owner exists for
  content and SEO.
- SEO and LLM referrals/outcomes are visible in analytics or the measurement sheet; organic
  and AI-assisted signups can be compared without exposing health data.
- No thin, auto-translated or programmatically duplicated pages are indexable.

---

## 7. Execution plan mapping

- **Phase 0:** decide the rendering/hosting model, URL/locale scheme; verify domain/Search
  Console/Bing; keyword and prompt baseline; content inventory and ownership; legal/medical
  review process; initial market/locale readiness list.
- **Phase 1:** build the SSG/SSR public foundation; metadata, sitemaps, canonical, hreflang,
  robots, structured data, core public pages, pricing page, analytics/Search Console and
  AI-crawler policy.
- **Phase 2:** directory-driven pages with quality gates; market/specialty content; initial
  third-party listings/press outreach; prompt panel.
- **Phase 3:** publish and iterate while calls go live; watch indexation, conversions and
  citations; fix factual/technical issues.
- **Phase 4:** pilot review; prioritize highest-intent queries/markets; set a sustainable
  content/PR cadence. Measure contribution to signups/purchases, not just traffic.
- **Ongoing (not an MVP completion item):** content production, PR, partnership pages,
  reviews and AI-surface measurement. Do not promise rankings/citations.

**Not in MVP:** large-scale programmatic content, multi-language content farms, paid AI
placements, advanced SEO tools, Wikipedia/database entries (unless organically eligible)
and technical SEO for markets not yet enabled.

---

## 8. Risks and mitigations

| Risk | Mitigation |
|---|---|
| Thin/mass-produced translations or query pages indexed, harming the domain | Quality gates, human review, noindex unreviewed locales, cap programmatic templates |
| Client-side rendering hides content from crawlers/LLMs | SSG/SSR for public pages and HTML checks in CI |
| Health claims or misleading availability claims | Editor/medical review, disclaimers, no implied real-time availability, legal review |
| No control over LLM answers/citations | Measure prompt panel, publish accurate facts, earn authentic citations, avoid hacks |
| AI crawler policy blocks desired visibility | Explicit allow rules for public content, CDN/WAF tests, logs |
| Payment/pricing pages become SEO prizes but are inaccurate | Server-driven price catalog, automated consistency checks, structured data validated |
| Locale explosion creates inconsistent facts | Locale readiness gate; canonical fact source; hreflang only for reviewed versions |
| SEO work delays the core product | Time-box MVP foundation, use a small page set, prioritize technical and trust pages |

---

## 9. Related decisions

- **D3** (rendering): public pages need SSG/SSR; the authenticated app can stay SPA.
- **D13** (LLM visibility/crawler policy): allow public search/answer crawlers as set by
  provider policy; keep private pages blocked; publish consistent facts; measure prompts.

---

## 10. Sources and current guidance

Accessed 2026-12-18. Search/AI guidance changes; re-check before implementation.

- [Google Search Central — Optimizing your website for generative AI features on Google Search](https://developers.google.com/search/docs/fundamentals/ai-optimization-guide?hl=en)
- [Google Search Central — Creating helpful, reliable, people-first content](https://developers.google.com/search/docs/fundamentals/creating-helpful-content)
- [Google Search Central — Spam policies (including scaled content abuse)](https://developers.google.com/search/docs/essentials/spam-policies)
- [Google Search Central — SEO Starter Guide](https://developers.google.com/search/docs/fundamentals/seo-starter-guide)
- [Google Search Central — Structured data general guidelines](https://developers.google.com/search/docs/appearance/structured-data/sd-policies)
- [Google Search Console](https://search.google.com/search-console/about)
- [Bing Webmaster Tools](https://www.bing.com/webmasters/about)
- [IETF draft — LLM context discovery](https://datatracker.ietf.org/doc/draft-arsentev-llm-context-discovery/) (not a standard; not used by Google Search)
