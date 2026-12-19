# Stage 6B — Shared design system and redesigned SSR public site

**Status:** implemented; PR open (owner visual approval pending) · 2026-12-19
**Base:** clean worktree `/Users/q/Insteadly-phase6` on `main` `06a0949`.
**Scope source:** `docs/plans/mvp-phase6.md` §0 (owner update) and §4 (design brief).
**Visual floor:** the recovered placeholder at `docs/design/placeholder-baseline/`
(`index.html`, `style.css`, `favicon.svg`). Keep the recovery file untouched; use its
palette, hero treatment, brand mark and typography as the minimum quality bar, not its
"coming soon" or location/status copy.

This stage delivers a reusable design system and the redesigned **server-rendered public
site**. It does not implement auth, payments, the React app-shell redesign or mock call
data. Those are 6C–6E. The React SPA only adopts the shared tokens/classes in this stage so
the next stage can build the app on the same foundations.

## 1. What the current code does (constraints the plan is built on)

Verified in this worktree:

- `internal/publicsite/templates/page.html` renders `<h1>{{.Title}}</h1>` and then the blocks.
  The home block list starts with a level-2 heading carrying the same text as the page title,
  which is the duplicate H1/H2 the owner sees.
- The renderer is a flat typed-block stream (`heading`, `paragraph`, `note`, `list`,
  `table`, `links`, `pack_table`, `market_table`, `credits_cta`). `site.css` is a small
  document-oriented stylesheet; there is no component vocabulary, page hero, card grid or
  CTA treatment.
- Reviewed/published content is currently `home`, `how-it-works`, `pricing`, `markets`,
  `safety`. `help`, `about` and all five legal pages are unreviewed; `legal-identity.json`
  is empty. `indexable.json` contains only the five marketing pages.
- Pricing says "information only", "not yet orderable" and carries no entry CTA. Home,
  markets and how-it-works contain similar internal-gate copy. `credits_cta` already links
  to the existing `/app/credits` route.
- The SEO double gate (reviewed locale + reviewed page + indexable allowlist + configured
  origin + matching host), canonical/hreflang/JSON-LD, robots/sitemap, legal-consent gate,
  consent storage (`insteadly.consent.v1`, version 1) and analytics allowlist all live in
  `seo.go`, `legal.go`, `site.js` and `analytics.js`. Preserve these mechanics.
- `site.js` is progressive enhancement only; the public content must remain readable with
  JavaScript disabled. Consent uses `#consent-dialog`, `#consent-open-footer`,
  `data-consent-open`, `#consent-accept`, `#consent-reject`, `#consent-close` and
  `[data-cta-id]`; existing tests depend on these hooks.
- `internal/publicsite/pack_guard_test.go` scans production code and web source for pack
  prices/credit counts and fails on duplicates. Price and validity copy must stay
  server-rendered from the catalogue.

## 2. Design system

### 2.1 Tokens

One canonical token sheet shared by the SSR site and the SPA:

- Keep the recovered brand palette: `--ink #1f2933`, `--muted #5f6b7a`,
  `--line #d9e1ea`, `--paper #f5f7fa`, `--accent #2457c5`, `--accent-dark #1b4297`.
  Keep those variable names so the SPA's existing declarations adopt them without a
  rename.
- Add semantic tokens: surfaces/cards, accent tints, success, warning, error, focus ring,
  selection; spacing scale (4px base); radii; shadows; layout widths; z-index for header,
  dialog and toast; motion durations. Use CSS `clamp()` for the display/heading scale.
- Typography: `"Inter", "Segoe UI", system-ui, ...` stack with no third-party font request
  and no new dependency. Set fluid type, line-height and tracking tokens.
- Light scheme only for this pass (`color-scheme: light`), matching the baseline. Reset
  control appearance; no default browser-styled inputs/buttons/tables.
- Define contrast-safe defaults; accent-on-white and muted-on-paper must pass WCAG AA.
  Shared tokens must use logical properties so RTL keeps working.

### 2.2 Components (opt-in classes)

Define reusable classes for: buttons (primary, secondary, quiet/link), inputs, selects,
textareas, field labels/help/error, cards, badges/pills, tables, dialogs, toasts, nav,
footer, focus rings and success/error/empty/loading states. Also provide page-level patterns
the public site needs: eyebrow, display heading with accent span, lead copy, hero actions,
section header, step grid, feature cards, pricing cards, trust band, CTA band, FAQ,
legal document layout and a notice/callout with info/warning/provisional variants.

- Namespace shared component classes (`ds-*` or equivalent) and make them opt-in.
- Do **not** put element-level selectors or SPA layout rules in the shared sheet. The SSR
  `site.css` owns element composition and page-specific layout; this prevents importing the
  sheet in the SPA from unexpectedly restyling existing app screens.
- Use the existing favicon as the brand mark, decorative inline SVG where an icon is
  needed (`aria-hidden="true"`), and CSS for visual polish. No icon/UI library.
- Include hover, active, disabled, focus-visible, error and success states, plus
  `prefers-reduced-motion` handling.

### 2.3 Single source and sharing

- Canonical file: `internal/publicsite/assets/design-system.css`, served by the existing
  embedded asset handler at `/site/assets/design-system.css`.
- `templates/layout.html` links it before `site.css`.
- `web/src/styles.css` imports the same file (relative path) first; add
  `server.fs.allow` to `web/vite.config.ts` if Vite's dev server needs the parent path.
  Remove the SPA's duplicate core token declarations so the shared file is the only source;
  leave existing React layout rules in place for 6C.
- Add a guard test that the shared sheet contains the required tokens/components and that
  `web/src/styles.css` imports it. Document tokens, class names and markup examples in
  `docs/design/design-system.md` so 6C can consume them.
- Do not add a CSS framework, Tailwind, a component library or React primitives in this
  stage.

## 3. SSR rendering and content model

### 3.1 One H1 and a structured content vocabulary

- The page template renders exactly one H1 from the page's own title. No block can emit an
  H1 (`heading` stays levels 2–4). Remove the duplicate home heading from content and add a
  test that every public page has one H1 and no section heading repeats the page title.
- Add the minimum structured presentation needed to replace the flat document stream:
  an optional page header treatment (eyebrow/title accent/lead/actions), structured
  card/step/FAQ blocks, a CTA block and a provisional-legal notice. Keep strict JSON
  validation, unknown-type rejection, token resolution and HTML escaping. No Markdown or
  raw HTML in content.
- Actions/links may target reviewed page IDs plus an explicit allowlist of existing app
  paths (`/app/`, `/app/sign-in`, `/app/sign-up`, `/app/credits`). Reject arbitrary URLs;
  labels stay in locale content/messages.
- Preserve the existing `[data-cta-id]` hooks by attaching them to the new hero/pricing
  CTAs where analytics events are meaningful.
- Keep the generic renderer for legal/help/legal-style prose, but wrap it in the designed
  page/header/article components.

### 3.2 Chrome, localization, accessibility, SEO and consent

- Header: brand icon + wordmark, primary nav, sign-in/get-started actions, language
  switcher. Footer: grouped product/company/legal links, the existing app link, cookie
  settings and footer note. Navigation must be usable at 320/390px and by keyboard, and
  usable without JavaScript; add a visible focus style and `aria-current="page"`.
- Footer must link all reviewed legal pages and the reviewed help/about pages even though
  those are not primary-nav items. Primary nav remains the five reviewed marketing pages.
- All copy comes from `content/**` (page blocks/messages). Add message keys for the header
  actions, footer groups, legal version label, provisional notice, pricing CTA and any new
  aria labels; extend the required-message-key validation. No user-facing hard-coded copy
  in templates.
- Keep semantic landmarks (`header`, `nav`, `main#main`, `footer`), the skip link,
  `<html lang dir>`, the language switcher and `aria-current`. Use logical CSS properties
  and test RTL. Add reduced-motion handling.
- Keep the existing SEO gate unchanged: canonical/hreflang/OG/JSON-LD only for indexable
  pages on the configured host; noindex for legal pages; robots/sitemaps generated from the
  allowlist. Add `help` and `about` to `indexable.json`; keep the provisional legal pages
  out of it and out of the sitemap. Do not add Product/Offer JSON-LD while real checkout is
  not live.
- Keep the consent dialog and its keyboard/focus behavior, storage key/version, analytics
  facade, CTA events and CSP nonce behavior. Only restyle the dialog and update the
  now-inaccurate "legal must be reviewed" copy. The public site must still work with JS off.

## 4. Page redesign

All pages get the designed header, hero/page header, consistent section spacing, cards or
prose as appropriate, a CTA and the consistent footer. No page may look like an unstyled
document.

| Page | Required result |
|---|---|
| Home | Hero with the "We'll make the call, you get the appointment." idea (one H1, accent line), lead, primary sign-up CTA and secondary pricing/how-it-works links; steps; what the service does/does not do; trust/safety points; pricing entry; final CTA. Remove duplicated title heading and all availability/gate boilerplate. |
| How it works | Clear step-by-step journey (call card/consent → call with AI disclosure → live transcript → confirmed outcome), credit/validity facts, clear CTA to the app. |
| Pricing | Server-rendered pack cards from `ActivePacks` with price/credits/validity; a clear per-pack and page-level entry CTA to the working `/app/credits` route (and sign-up in the header); styled credit rules/validity sections. No hard-coded pack facts; no "information only"/"not orderable"; no Purchase/Offer schema until 6D. Keep the neutral no-packs state. |
| Markets | Launched-market presentation without internal gate jargon or "coming soon"/"not yet available" language; source market facts from the catalogue; do not claim a market is open unless the catalogue gates say so. Coordinate final availability wording with 6E. |
| Safety | Designed AI-disclosure, limitations, emergency/medical-advice and consent/privacy content; clear CTA. |
| Help and About | Review, publish and footer-link both pages; designed FAQ/help content and product/company story; no unfinished-page copy. Make them indexable. |
| Legal | All five documents rendered in the legal layout with a visible provisional banner, version and effective date. |
| 404 / consent dialog | Same designed system; readable and accessible; preserve current behaviors. |

Remove "coming soon", "not orderable", "not available in this stage", "information only",
"draft" and internal review/gate wording from public copy. Keep honest product limits
(AI disclosure, no medical advice, not an emergency service, no guaranteed appointment).

## 5. Provisional legal documents

- Fill `content/legal-identity.json` with clearly marked placeholders. The entity name is
  exactly **"Dohn Doe, Foobar GmbH"**; address and contact are placeholder values too.
  Identity lives only in this file so replacing it is a one-file change.
- Add a `provisional` flag to legal pages. Set privacy, terms, cookies, imprint and
  subprocessors to reviewed/published, versioned (e.g. `phase6-placeholder-1`) and
  effective-dated, with `provisional: true`. Rewrite each document as plain-language
  provisional content for the current product, with the identity via the existing
  `{{legal.*}}` tokens. Remove "not published/not indexed/draft" copy and replace it with
  the banner text: provisional, placeholder operator details, not final legal/compliance
  approval, to be replaced before final launch. Title/description must not imply finality.
- Because `RequiredLegalDocuments` keys off reviewed + versioned + dated, this makes the
  privacy/terms set available to 6C's consent gate as §0 allows. Keep the fail-closed
  validator; add `provisional` validation (provisional legal docs require version/date and
  a notice).
- Keep provisional legal pages **noindex** (not in `indexable.json`) and linked from the
  footer. Keep optional analytics off while privacy/cookies are provisional: extend
  `analyticsAllowed` to require non-provisional reviewed legal pages. This preserves the
  consent behavior and avoids enabling analytics under placeholder terms. When final
  legal docs arrive, clearing `provisional`, inserting reviewed identity and versions, and
  adding legal IDs to the allowlist is the deliberate handoff.
- Update fixture builders (`reviewFixtureLegal`, analytics/e2e fixtures) to set
  `provisional: false` when they need to exercise the final-legal analytics path. Add tests
  that shipped content is provisional, all five docs render with the banner/identity, and
  identity replacement flows through without raw tokens.

## 6. Test plan

**Go (`go test -race ./internal/publicsite/...`, then `make verify`):**
- Update tests that pin old copy/structure: `TestStage1ReviewedContentSet`,
  `TestIndexablePagesRenderInitialHTML`, `TestPricingIsServerRenderedFromCatalogue`,
  `TestIndexabilityGate`, legal tests and `TestConsentAndAnalyticsAreOffByDefault`.
- New/expanded assertions: one H1 on every public page and no duplicate H2 title; no banned
  copy on reviewed pages; every expected page (help/about/legal) renders/links correctly;
  hero and pricing CTAs point to allowed `/app/...` routes; pricing cards still come only
  from `ActivePacks`; help/about become indexable while provisional legal stays noindex and
  absent from sitemaps; canonical/hreflang/OG/JSON-LD behavior unchanged; legal banner,
  version/effective date and placeholder identity render; analytics stays off with
  provisional legal and turns on only when fixtures clear the flag; required message keys
  validated; raw HTML still escaped; consent markup/IDs/version unchanged; assets
  (including the new stylesheet) cache/ETag correctly. Keep `pack_guard_test.go` passing.
- Add a design-system contract test (shared file contains required tokens/components,
  layout links it, SPA imports it, no duplicate core token source).

**Vitest/Build (`cd web && npm ci && npm run typecheck && npm test && npm run build`):**
- No React behavior changes planned; all existing Vitest suites must stay green with the
  shared CSS import. Add a small `web/src/design-system.test.ts` drift guard if the CSS
  import needs a regression check. The production build must bundle the shared sheet.

**Playwright (`make build`, `cd web && npm run test:e2e`):**
- Update `e2e/support.ts` lists: indexable pages add help/about; add a provisional-legal
  list. Extend `public-content`, `accessibility` (axe), `content-without-js`, and
  `mobile-rtl` loops to all public pages (including legal), asserting landmarks, one H1,
  no banned copy, no overflow at 390px/RTL and logical properties. Add checks for the
  mobile nav, skip link, consent dialog focus/Escape and pricing CTA hrefs. Existing
  consent/GA4 specs must pass unchanged (with fixture legal marked non-provisional).
- Keep screenshot evidence in `visual-evidence.spec.ts` (desktop 1440×900 and mobile
  390×844) for home, how-it-works, pricing, markets, safety, help, about and one or more
  legal pages; assert no console errors and no failed same-origin requests.

## 7. Browser and visual evidence

1. Before changing templates, capture the current local home/pricing at desktop and mobile
   (and reuse `docs/evidence/live-home.png` as the live "before" reference).
2. After implementation, review the Playwright screenshots and manually inspect in Chrome
   at 320/390/768/1440px: header/nav, hero, section rhythm, cards, pricing CTA, legal banner,
   footer, consent dialog, focus outlines, no horizontal scroll.
3. Copy the approved key screenshots into `docs/evidence/phase6b/` (desktop + mobile home,
   desktop + mobile pricing, legal terms, help/about) and link them from
   `docs/design/design-system.md` / `PROGRESS.md`.
4. Record the exact commands and results, note any skipped checks, and send the home +
   pricing desktop/mobile set to the owner for visual approval (the stage's §4 exit gate).
5. After merge/deploy through the normal release path, repeat a live smoke on
   `https://insteadly.org` (status, one H1, CTA hrefs, canonical/noindex, no console errors)
   and record the live evidence; do not deploy over the live binary with `make verify`.

## 8. Likely files

- `internal/publicsite/assets/design-system.css` (new), `site.css` (rewrite),
  `site.js` (only if nav enhancement is needed), `templates/layout.html`,
  `templates/page.html`, new template partial(s); `render.go`, `content.go` (and `site.go`
  only if asset/route handling needs it).
- `internal/publicsite/content/en/pages/{home,how-it-works,pricing,markets,safety,help,about}.json`,
  `content/en/legal/{privacy,terms,cookies,imprint,subprocessors}.json`,
  `content/en/messages.json`, `content/legal-identity.json`, `content/indexable.json`.
- `web/src/styles.css`, `web/vite.config.ts` (fs allow if needed), possibly
  `web/src/design-system.test.ts`.
- Go tests above; `web/e2e/support.ts` and the public/a11y/mobile/no-JS/visual specs.
- `docs/design/design-system.md`, `docs/evidence/phase6b/*`, `PROGRESS.md`,
  `docs/plans/README.md` status row.

## 9. Risks and mitigations

- **Placeholder legal treated as final.** Mitigate with the provisional flag/banner,
  noindex, analytics-off tests, version/effective metadata and a single identity file.
  Do not claim final compliance or enable optional analytics on placeholder terms.
- **Tests that encode old copy get weakened.** Update expected copy/structure but keep
  the structural guarantees (SEO gate, consent, pack guard, noindex/robots/sitemap).
- **Pack facts duplicated in marketing copy.** Never write prices/credit counts in content;
  render from catalogue and keep the guard test.
- **CTA leads to an unfinished auth/payment flow.** 6B only guarantees a working route to
  the app; coordinate the sign-in/sign-up/credits destinations with 6C/6D. Do not implement
  auth or Stripe here.
- **Shared CSS import drifts or regresses the SPA.** One canonical file; opt-in class-only
  shared components; token-only import in the SPA; contract test; run web typecheck/build/
  Vitest.
- **Schema/template refactor breaks escaping or SEO markup.** Keep strict validation,
  existing tests and `draft`/provisional token resolution; add single-H1/no-duplicate tests.
- **Markets wording.** Do not fabricate enabled markets to satisfy the copy cleanup; agree
  final market status wording with 6E while removing "coming soon"/"not orderable" jargon.
- **Owner visual rejection.** Treat desktop/mobile screenshot approval as a hard exit gate
  and iterate before declaring 6B complete.

## 10. Out of scope

No authentication, account creation, phone verification, Stripe checkout, real payments,
mock call/transcript data, real directory data, SPA app-shell/dashboard redesign, new
locales or final legal text in this stage. The recovered placeholder baseline stays as a
reference artifact.
