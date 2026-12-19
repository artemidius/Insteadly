# Insteadly design system

**Status:** introduced in Stage 6B (2026-12-19). This is the shared visual foundation for the
server-rendered public site and the React app. Stage 6C can consume the tokens and opt-in
classes without adding a CSS framework or component library.

## Source of truth

- Tokens and opt-in components: `internal/publicsite/assets/design-system.css`.
- The SSR site serves that file at `/site/assets/design-system.css` and links it before
  `internal/publicsite/assets/site.css`.
- `web/src/styles.css` imports the same file first. `web/vite.config.ts` allows Vite to read
  the file outside the `web/` root.
- `site.css` owns element composition and public-page layout. It contains no `:root` token
  declarations, so the shared sheet is the only source of core token values.
- `docs/design/placeholder-baseline/` is the recovered visual floor and stays untouched.

The shared sheet contains `:root` tokens and `.ds-*` opt-in classes only. It deliberately
has no element-level selectors or app layout rules, so importing it in the SPA cannot
restyle existing screens just because they use plain `button`, `input` or `table`
elements.

## Tokens

### Brand and feedback

| Token | Value | Use |
|---|---|---|
| `--ink` | `#1f2933` | Primary text |
| `--muted` | `#5f6b7a` | Secondary text |
| `--line` | `#d9e1ea` | Borders and dividers |
| `--paper` | `#f5f7fa` | Page background |
| `--accent` | `#2457c5` | Primary actions and highlights |
| `--accent-dark` | `#1b4297` | Hover and strong accent text |
| `--card`, `--surface`, `--surface-raised` | `#ffffff` | Cards and raised surfaces |
| `--surface-sunken` | `#eef2f7` | Quiet background areas |
| `--accent-tint`, `--accent-tint-strong` | `#e8effc`, `#d7e3fa` | Accent backgrounds |
| `--success`, `--success-tint` | `#057a55`, `#e7f6ef` | Success states |
| `--warning`, `--warning-tint` | `#8a5a00`, `#fff4e0` | Warning and provisional states |
| `--error`, `--error-tint` | `#b42318`, `#fdecea` | Error states |
| `--focus-ring` | `#b45309` | Keyboard focus outlines |
| `--selection`, `--selection-ink` | `#d7e3fa`, `#0b1f4b` | Text selection |

The accent on white and muted text on paper pass WCAG AA contrast. The scheme is light only,
matching the baseline.

### Typography, spacing and shape

- `--font-sans`: `"Inter", "Segoe UI", system-ui, ...`; no font request and no dependency.
- Fluid scale: `--text-xs` through `--text-display`, with `clamp()` for display and section
  sizes. Line-height and tracking are tokens (`--leading-*`, `--tracking-*`).
- `--space-1` to `--space-24` on a 4px base.
- `--radius-sm` to `--radius-pill`, `--shadow-xs` to `--shadow-dialog`.
- Layout widths: `--content-narrow`, `--content-width`, `--page-width`.
- Layer order: `--z-header`, `--z-dialog`, `--z-toast`.
- Motion: `--duration-fast`, `--duration-base`, `--duration-slow`, `--ease-standard`.

Components use logical properties (`margin-inline`, `padding-block`, `inset-inline-*`,
`text-align: start`) so the same markup works when an RTL locale is reviewed later.

## Components and page patterns

All classes are opt-in. The public templates use them; the SPA currently consumes the tokens
and its existing layout rules, not the public-site composition.

- Buttons: `.ds-button`, `--primary`, `--secondary`, `--quiet`, `--block`.
- Inputs: `.ds-input`, `.ds-select`, `.ds-textarea`, `.ds-field`, `.ds-field__label`,
  `.ds-field__help`, `.ds-field__error`.
- Surfaces and feedback: `.ds-card`, `.ds-card--interactive`, `.ds-badge` (with success,
  warning and error variants), `.ds-pill`, `.ds-table`, `.ds-dialog`, `.ds-toast`.
- States: `.ds-state` with `--success`, `--error`, `--empty`, `--loading`.
- Navigation and focus: `.ds-nav`, `.ds-nav__link`, `.ds-footer`, `.ds-focus-ring`,
  `.ds-visually-hidden`.
- Page composition: `.ds-eyebrow`, `.ds-display`, `.ds-display__accent`, `.ds-lead`,
  `.ds-actions`, `.ds-section`, `.ds-section__header`, `.ds-card-grid`, `.ds-feature-card`,
  `.ds-steps`, `.ds-step`, `.ds-pricing-grid`, `.ds-price-card`, `.ds-trust-band`,
  `.ds-cta-band`, `.ds-faq`, `.ds-legal`, `.ds-notice` (`--info`, `--warning`,
  `--provisional`).

### Markup examples

```html
<header class="page-header">
  <p class="ds-eyebrow">Vienna · Medical appointment calls</p>
  <h1 class="ds-display">
    We'll make the call,
    <span class="ds-display__accent">you get the appointment.</span>
  </h1>
  <p class="ds-lead">Insteadly phones medical practices and requests appointments for you.</p>
  <div class="ds-actions">
    <a class="ds-button ds-button--primary" href="/app/sign-up">Get started</a>
    <a class="ds-button ds-button--secondary" href="/en/pricing">See pricing</a>
  </div>
</header>
```

```html
<section class="ds-cta-band">
  <div class="ds-cta-band__copy">
    <h2>Ready to hand over the call?</h2>
    <p>Create an account, build a call card and decide when to confirm the call.</p>
  </div>
  <div class="ds-actions">
    <a class="ds-button ds-button--primary" href="/app/sign-up">Get started</a>
  </div>
</section>
```

```html
<div class="ds-notice ds-notice--provisional" role="note">
  <p class="ds-notice__title">Provisional</p>
  <p>This is a provisional legal document with placeholder operator details.</p>
</div>
```

```html
<label class="ds-field">
  <span class="ds-field__label">Email</span>
  <input class="ds-input" type="email" name="email" autocomplete="email">
  <span class="ds-field__help">We use this only to contact you about your request.</span>
  <span class="ds-field__error" hidden>Enter a valid email address.</span>
</label>
```

## Public-site content vocabulary

The shared design supports the structured public content in
`internal/publicsite/content.go`:

- The page template emits exactly one `<h1>` from the page title (with an optional
  `title_accent` for the two-line home heading). Block headings stay level 2–4.
- `cards`, `steps`, `faq`, `cta`, `notice` and `provisional_notice` blocks add the
  structured presentation; headings, paragraphs, lists, tables, links, pack cards, market
  cards and the pricing CTA remain available for prose.
- Actions and links target reviewed page IDs or the explicit app-path allowlist
  (`/app/`, `/app/sign-in`, `/app/sign-up`, `/app/credits`). Arbitrary URLs are rejected by
  content validation.
- Pack prices, credits and validity are server-rendered from `ActivePacks`; the pack guard
  test still rejects duplicated pack facts outside the catalogue seed and tests.

## Accessibility and behavior

- Semantic landmarks: `header`, `nav`, `main#main`, `footer`; skip link to `#main`.
- Header: brand icon plus wordmark, five primary-nav links, account actions and language
  switcher. Primary navigation remains usable at 320px without JavaScript (no hidden menu
  is required).
- Footer: product, company and legal groups; reviewed Help/About and all five provisional
  legal pages are linked. The existing app link and cookie settings remain.
- Consent dialog: same IDs, storage key/version, focus handling, Escape behavior and
  analytics facade as before. Optional analytics stays off while the legal pages are
  provisional.
- Focus-visible rings, disabled/hover/active states, error/success states and
  `prefers-reduced-motion` handling are part of the shared sheet.
- No auth, payments, call data, new locales or app-shell redesign was added in 6B.

## Verification and visual evidence

- Contract tests: `go test ./internal/publicsite -run 'TestSharedDesignSystemContract|TestAssetsCachingAndProgressiveEnhancement'`
  and `cd web && npx vitest run src/design-system.test.ts`.
- Browser checks: `cd web && npm run test:e2e` after `make build`; the suite covers the
  public pages, no-JS, consent, axe, mobile/RTL overflow and pricing CTA destinations.
- The owner visual gate is the home + pricing desktop/mobile set and the legal/help/about
  evidence below.

![Home desktop](../evidence/phase6b/home-desktop.png)
![Home mobile](../evidence/phase6b/home-mobile.png)
![Pricing desktop](../evidence/phase6b/pricing-desktop.png)
![Pricing mobile](../evidence/phase6b/pricing-mobile.png)
![Legal terms desktop](../evidence/phase6b/legal-terms-desktop.png)
![Legal terms mobile](../evidence/phase6b/legal-terms-mobile.png)
![Help desktop](../evidence/phase6b/help-desktop.png)
![Help mobile](../evidence/phase6b/help-mobile.png)
![About desktop](../evidence/phase6b/about-desktop.png)
![About mobile](../evidence/phase6b/about-mobile.png)

The full 1440×900 and 390×844 set is captured by
`web/e2e/visual-evidence.spec.ts` for home, how-it-works, pricing, markets, safety, help,
about and legal terms. Approved key screenshots are copied to
`docs/evidence/phase6b/`.
