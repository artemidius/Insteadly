# Insteadly — MVP Phase 6: Launch Completion

**Status:** active assignment for a fresh agent-team run · 2026-12-19
**Live URL:** <https://insteadly.org>
**Owner outcome:** a fully functional, designed Insteadly customer experience — not
another gated/unusable demo and not "code complete." This pass may use mock data, a placeholder
legal identity, Resend email and Stripe test mode so the whole product surface can be finished
now; real legal data, the real directory, live telephony and live payments follow in the next
passes.
**Start source:** the live release branch `origin/release/deploy-2026-12-19` (one commit
ahead of `origin/main`). Merge it into main first and preserve its live-deployment fix.
**Primary checkout:** `/Users/q/Insteadly` is stale and has unrelated uncommitted work.
Do not use it as the working checkout and do not destroy its changes. Work from a clean
worktree based on the live release branch.
**Plan file location:** this file lives in the primary checkout at
`/Users/q/Insteadly/docs/plans/mvp-phase6.md`; add it to the working branch before starting.

This plan supersedes the "MVP implementation complete / demo" acceptance. The previous team
delivered code, tests, and a conservative demo deployment. The owner has now looked at the
live site and rejected that as the product: the app is not usable, accounts are off,
payments are information-only, there is no useful personal page, and the visual design is
not acceptable. This wave exists to make the real product live.

Read this plan first, then the existing docs listed in §1. Where older documents call
something an owner-only gate or a demo default, this plan makes it a required launch outcome
(subject to real credentials/legal approvals). Do not keep carrying a gate forward as a
reason to stop.

---

## 0. THIS PASS — owner update (2026-12-19)

The owner has explicitly relaxed the following external inputs for this pass. **If any
other part of this plan conflicts with this section, this section wins for this pass.**

- **Firebase is connected through the Firebase MCP**, project `insteadly-2b9ad`, and
  email/password, Google and Apple providers are enabled in the console. The MCP environment
  reports **billing is disabled** on the project. The Go server is still `auth.mode=off` and
  has no Admin credentials. Use MCP where it helps; obtain/provision server Admin credentials
  and phone-auth capability. Phone verification may require enabling billing (or an approved
  alternative); report that exact blocker if it cannot be enabled.
- **Legal is placeholder for this pass.** Use **"Dohn Doe, Foobar GmbH"** and provisional legal
  documents to unlock auth/consent, and keep the content cleanly replaceable/versioned. Real
  legal identity and reviewed documents will be provided later. Do not describe the
  placeholder as final compliance.
- **Email:** use the configured **Resend account** with product sender
  **Insteadly <contact@insteadly.org>** and public contact **contact@insteadly.org**
  (owner update, 2026-12-19: the `insteadly.org` domain is verified in Resend with sending
  and receiving enabled and the `contact@insteadly.org` inbox exists; the earlier kickoff
  sender is superseded). Email production/legal setup is later; implement and test the
  integration now where possible.
- **Mock data is allowed.** Use realistic mock directory, practices, call cards, calls,
  transcripts/outcomes and appointments so the whole product can be clicked through and
  reviewed. Keep mock fixtures clearly separate from real data; never place real calls to
  mock numbers, never use real patient data, and make the data easy to replace.
- **Payments:** make the full purchase UX work now using **Stripe test mode** (the existing
  test pack flow). Real live payments/real legal/tax stay for the next pass. Do not take
  real money in this pass. The pricing page must no longer be information-only; test
  Checkout, credit grants, expiry, balance, purchase history and receipts must work.
- **Calls/real providers:** mock/test call data and mock call outcomes are acceptable for
  this pass. Do not cold-call real clinics. Production telephony, real directory and live
  transcripts stay for the next pass.
- **This pass is not claimed as the final production launch.** It is the fully designed and
  functional customer-facing product built on mock/test data where real external inputs are
  still pending.

**This pass's acceptance (the practical Definition of Done):**

1. The public site is redesigned to the old placeholder's visual quality or better and is
   live on https://insteadly.org; no duplicate headings, raw/unstyled pages or "coming soon".
2. Real Firebase sign-up/sign-in works for email/password, Google and Apple on the live site
   (placeholder legal documents are acceptable for this pass); sign-out, session and account
   pages work. Phone verification works if billing/verification can be enabled; otherwise
   report the exact blocker and keep the rest of the auth flow usable.
3. A signed-in user lands on the new personal dashboard and app shell, not the legacy order
   form. The dashboard shows credits/expiry, purchases, requests/calls, transcripts,
   appointments, notifications and account/privacy with working navigation and mock data.
4. The public pricing page is purchasable in Stripe test mode and the complete test purchase
   → credit grant → expiry → personal-page purchase history flow works.
5. Search, call card (form + assistant), request/call statuses, transcript, outcome and
   appointment screens are fully usable with mock data; no "not available"/"not orderable"
   screens in the customer flow.
6. Email uses the Resend integration and the specified sender; test sends to owner-approved
   addresses and error handling are verified.
7. The redesign and product flows pass browser checks and the relevant tests, are deployed
   to the live site, and screenshots/evidence are recorded. No placeholder/unavailable state
   remains in the core customer flow.

The longer-term final-live requirements in §2–§7 remain the target for subsequent passes:
real legal data, live payments/tax, real directory, real telephony, live transcript/booking,
production Postgres/secrets/backups, notifications/retention/support and final sign-offs.
Do not close or fake those gates while doing this pass; just do not let them block the
customer-facing product now.

---

## 1. What is actually live now (verified 2026-12-19)

| Area | Current live state | Why it is not the product |
|---|---|---|
| Public site | Server-rendered English pages at `/en/`, SPA at `/app/`, `/` redirects to `/en/` | Looks like an unstyled document; the home page repeats the same heading as H1 and H2; no hero/CTA quality; the owner rejects the look |
| Accounts | `INSTEADLY_AUTH_MODE=off`. `/app/sign-in` says "Sign-in is not available — user accounts are not configured for this deployment" | No sign-up, sign-in, personal account or protected app |
| Client config | `/api/v1/public/client-config` reports `auth.mode=off`, `available=false`, `methods=[]`, `legal.ready=false` | The frontend cannot offer any auth method |
| Pricing | `/en/pricing` is "information only"; all three packs are listed but not purchasable; market gates are false; tax treatment is `pending_review`; catalogue Price IDs are test-mode | No payments, no credits, no purchase completion |
| Personal app | `/app/` still renders the legacy order-form `Dashboard` (`web/src/dashboard/Dashboard.tsx`), not the new product dashboard | Even after login, the user would not land on a useful personal page |
| Payments code | Only a test-mode pack flow exists (`INSTEADLY_CALL_PACKS_MODE` has no live mode and production rejects test mode) | Live payments are a code task, not merely an env change |
| Directory | Production search is fail-closed; the shipping catalogue only has a disabled candidate; the directory used in tests is a synthetic fixture | No real doctors/practices to search |
| Calls | `INSTEADLY_CALLS_ENABLED=false`; scheduler, telephony, speech, dialogue and translation are stubs on the host; no provider secrets are on the host | No real outbound call, transcript or booking |
| Notifications/support/retention | Disabled; some production paths are explicitly refused by code and need real infrastructure | No live email, no production account deletion/retention, no real support operation |
| Deployment | nginx/TLS host; systemd service; local storage; config in `/etc/insteadly/insteadly.env` | Demo topology; not production Postgres/secrets/backups |
| Design | Raw system styling in `web/src/styles.css` and the public site CSS; no shared app shell; old order UI mixed with newer pages | Owner's main visual complaint; must be redesigned, not lightly polished |
| SEO/LLM | Some technical SEO exists; no Search Console/Bing/GA4 completion | The designed site must preserve and verify what exists |
| Localization | Only English is reviewed; the requested locale list is not shipped | Must be resolved/completed per the owner's launch-locale decision |
| Git/branches | The live release commit `2618f00` is not merged to `origin/main`; the live worktree is `/Users/q/Insteadly-mvp` | New work must start from the release state so the live auth-off fix and deployment record are not lost |

**Owner update received 2026-12-19:** email, Google and Apple sign-in are now enabled in the
Firebase console and the Firebase MCP is connected. This is a useful prerequisite, but it
does **not** activate accounts: the Go server is still in `auth.mode=off`, legal readiness
is false, and the host has no Firebase Admin credentials. Firebase project billing is
currently disabled in the MCP environment; phone verification may depend on enabling it.
The pass-specific exceptions are in §0.

The previous implementation is substantial: identity, credits, directory, call cards,
scheduling, transcripts, retention, notifications, support, SEO and a postgres store exist
in some form, often behind gates or with synthetic fixtures. Reuse them. The gap is
production functionality, real data, real providers, real design and a clean final product.

---

## 2. Final launch Definition of Done (future passes; this pass uses §0)

**For this pass, §0 is the acceptance list. The final-launch Definition of Done below
remains the goal after the owner supplies real legal/data/live providers.**

**Done means an owner or customer, in a fresh browser, can use https://insteadly.org without
developer help.** A green test suite, a merged PR, a test-mode checkout, a staging URL, a
feature flag, or a "code complete" note is not acceptance.

Required live journey:

1. Open the site and see a finished, branded, responsive public website. The home page looks
   like a real product, not raw documentation. The old placeholder's quality is the visual
   floor, not a template to restore.
2. Sign up / sign in with **email+password, Google and Apple**. Email verification and
   password reset work. **Phone verification works** and is required before booking/paying.
3. After sign-in, land on a **real personal page** (new dashboard), not the legacy order form.
   From there, navigate to doctor search, call cards, requests/calls, appointments, credits/
   purchases, notifications, account/privacy, and sign out.
4. Find a real doctor/practice by specialty/name, or choose "any suitable practice", from a
   real directory with provenance and opening hours.
5. Complete a call card by form or the conversational assistant, review/confirm it, including
   authorization and call/transcript consent.
6. Buy one of the existing packs with **live Stripe checkout**:
   - 5 calls — €3.99 — valid 1 month
   - 10 calls — €6.99 — valid 3 months
   - 20 calls — €12.99 — valid 6 months

   The price/validity/tax display, receipt, credit grant, expiry, balance and purchase history
   all work in the personal page.
7. Submit/schedule a call. A **real production outbound call** goes through the chosen
   telephony provider, with the AI disclosure, correct call language, approved call brief,
   live translated transcript in the user's language, bounded retries and credit handling.
8. The call ends in an accurate structured outcome and, when confirmed, an appointment
   appears in the personal page. There is no false "booked" state.
9. The user receives in-app and email notification of important events (call outcome,
   appointment/needs action). Account export and deletion work. Credits and purchases
   reconcile.
10. Legal pages are final and reviewed (not drafts): privacy, terms, cookies, legal
    notice/imprint where required, subprocessors, call/transcript consent, retention and
    notification policy. Required consents are recorded and versioned.
11. The live service runs with production Postgres, protected secrets, backups with a tested
    restore, monitoring/alerts, rate limits, TLS and the required WebSocket/realtime path.
    No stub providers, no local storage as the system of record, no demo env switches.
12. Search Console/Bing and basic analytics/consent are configured or explicitly reported
    as owner-account blockers; the redesign preserves technical SEO and improves the page
    quality. No core flow says "not available in this deployment", "not yet orderable" or
    "coming soon".
13. The owner has visually reviewed the key screens (desktop + mobile) and approved them.

**Not Done if any of the following is true:** accounts still need a developer to switch on;
checkout is test-mode-only; no live purchase has succeeded; the personal page is absent or
shows the old order form; no real call has completed the full chain; a required provider is
still a stub; legal pages are drafts/noindex; live host still has demo flags; no owner
visual approval; the site is only functional on localhost; or the team has a list of
remaining owner gates that could have been closed with the launch kit.

---

## 3. Owner launch kit — obtain this at kickoff

The owner will provide what is missing. The team should first inspect what already exists
(the workspace, `.firebase` client config, host `/etc/insteadly/insteadly.env`, existing
Stripe test access, the primary `.env`, Firebase MCP, Resend MCP, and host SSH). Then request
only the missing items in **one** consolidated message.

**This pass:** do not wait for real legal text, a real directory, telephony or live Stripe
approval. Use the §0 placeholders/mocks/test mode to finish the customer-facing product. The
real launch-kit items below are for the following pass.

| Item | What the team needs | Status |
|---|---|---|
| Firebase web project | Project `insteadly-2b9ad`; MCP connected; web config exists | Available; billing disabled (phone auth may need it) |
| Firebase providers | Email/password, Google, Apple enabled in console; phone verification **must be enabled**; authorized domains and OAuth redirects configured | Email/Google/Apple enabled; phone/server verification open |
| Firebase Admin | Service-account/Admin credentials for the Go server; phone-auth/reCAPTCHA and quota/billing as needed | Required; request from owner / try MCP-supported provisioning; do not invent |
| Apple | Apple Developer Service ID/key and Firebase Apple provider configuration (required to make Apple sign-in truly work in production) | Confirm with owner |
| Legal | Legal entity name/address/contact, VAT/registration details, counsel/DPO review, final document versions and retention/consent decisions | **This pass: placeholder `Dohn Doe, Foobar GmbH`; real data later** |
| Stripe | Live-mode secret key, live webhook secret, live Price IDs for the three packs, tax/consumer/refund settings, business verification, receipt/invoice details; owner-approved live test card/charge | **This pass: Stripe test mode**; live details/test authorization later |
| Directory | Licensed/approved source for real practice/doctor data for the initial market; at least one useful specialty and verified phones/hours; provenance; approval to call those practices | **This pass: mock data allowed**; real source later |
| Telephony | Twilio or Telnyx live account, local caller ID, verified production webhook/WSS path, SMS/verify settings if relevant; provider DPA/health-data position | **This pass: mock/test calls**; real provider later |
| AI/speech | Valid Giggy/DeepSeek/OpenAI credentials; health-data/DPA approval; translator provider and approval; intake-assistant approval | **This pass: mock/test data allowed**; real provider/approvals later |
| Email | Transactional email provider, sending domain, SPF/DKIM/DMARC, credentials; notification policy/consents | **This pass: Resend with product sender `Insteadly <contact@insteadly.org>` and public contact `contact@insteadly.org`; `insteadly.org` domain verified** |
| Launch locale | Confirm launch locale set. At minimum English; if the initial market's language is required, provide reviewed translations/legal review. The full 21-locale program must not be silently launched. | Owner decision |
| Live verification | A controlled test phone destination and, for the booking path, a consenting test practice/partner; owner approval for one live payment and one live call; use no real patient data | **This pass: test/mock; live verification later** |
| Search/analytics | Search Console/Bing verification tokens, GA4 property (if used), consent/privacy review | Owner accounts |
| Hosting | Existing host, domain, TLS and SSH deployment access; no DNS move needed unless something changes | Available (`docs/runbooks/demo-deployment.md`) |

Rules: no credentials in git, docs, logs or commits; put them in the host secret store
(root-only) and verify file permissions. Never cold-call medical practices for testing. Do
not make a live charge without the owner's approved test procedure and reversal plan. Ask for
one consolidated launch kit, not drip-fed requests.

---

## 4. Design brief (the owner's top complaint)

The old placeholder was **not** a complete product, but its visual quality was much better
than the current site. Its HTML/CSS is backed up on the host at
`/var/backups/insteadly-20261219/www-insteadly.org/` (`index.html`, `style.css`,
`favicon.svg`). Recover it and use it as the **visual floor**.

Use its visual language, not its temporary copy:

- Brand icon + "Insteadly" wordmark; clean top bar.
- Existing palette: `--ink #1f2933`, `--muted #5f6b7a`, `--line #d9e1ea`,
  `--paper #f5f7fa`, `--accent #2457c5`, `--accent-dark #1b4297`.
- Soft blue radial-gradient page background; generous whitespace; `Inter`/system sans;
  large balanced headline; accented second line; one clear lead paragraph; clear CTA.
- The old hero headline — "We'll make the call, you get the appointment." — is a strong
  starting point. Replace the "Coming soon" status with real actions (Sign in / Get started).
  Do not restore "coming soon" or the old placeholder's location/status copy.
- The public site must feel like a product, not a documentation dump: intentional type scale,
  spacing, cards, sections, buttons, hover/focus states and a consistent footer.

Required design work:

1. **Design system:** colors, typography, spacing, radii, shadows, buttons, inputs, selects,
   cards, badges, tables, dialogs, toasts, nav, footer, focus rings and error/success states.
   Share the tokens between the SSR public site and the SPA so they do not drift.
2. **Public site:** home (hero + primary CTA + how it works + trust/safety + pricing entry),
   how it works, pricing, markets, safety, help/about, legal pages, sign-in/sign-up. Fix the
   duplicated H1/H2 and the raw/unstyled look. Keep SEO semantics and metadata.
3. **Authenticated app:** a complete app shell (brand, primary navigation, account menu,
   responsive mobile navigation) across the new product routes. The default `/app/` is the
   new **personal dashboard**, not the legacy order form. Retire or redirect the old order UI.
4. **Personal dashboard:** greeting/identity, credit balance and expiry, next appointment,
   active requests/calls, recent outcomes, primary actions (find doctor, new call card, buy
   credits), and clear empty/loading/error states.
5. **Screens:** sign-in/sign-up/verify-phone, consent, doctor search/results, call-card form
   and AI assistant, call-card review, requests/call detail and live transcript, credits/
   purchase, appointments, notifications, account/privacy, support. Make them feel like one
   product.
6. **Quality:** responsive desktop/mobile, keyboard accessible, visible focus, semantic
   headings, sufficient contrast, RTL support where applicable, no layout breakage. Measure
   with axe/Lighthouse where possible. Do not accept default browser-style forms or tables.
7. **Design evidence:** document the tokens/components and capture desktop + mobile
   screenshots for key pages. The owner must approve the visual direction before final
   launch acceptance. Iterate if the owner still calls it a mess.

The existing favicon is the brand mark. Do not wait for a designer to appear; the team owns
this.

---

## 5. Functional requirements and known code gaps

These are production outcomes, not speculative features. Verify each against the current
code and implement what is missing.

### 5.1 Authentication and accounts

**For this pass:** use the placeholder legal documents and connect Firebase auth to the live
site. Phone verification is required by the product but may need billing; attempt it and
report the exact blocker rather than silently dropping it. The final production run still
uses reviewed legal data and the full provider configuration.

- Run the server in `INSTEADLY_ENVIRONMENT=production` with `INSTEADLY_AUTH_MODE=firebase`
  and the required Firebase Admin credentials. Legal readiness must be true; do not bypass
  the legal gate with a fake "reviewed" flag.
- Email/password, Google and Apple sign-in end-to-end in the live site. Enable Firebase
  providers, authorized domains, OAuth redirects, Apple Service ID/key and any reCAPTCHA
  needed. Test real accounts on the live domain.
- Phone verification: enable Firebase phone auth, link/verify phone, enforce verified phone
  server-side before payment/booking, and verify the client/server state. The current host
  has not configured this.
- Add whatever auth UX is missing: **password reset**, email verification (where used),
  clear error handling, sign-out, session persistence, re-authentication for sensitive
  actions, account deletion/export. The code currently has no password-reset flow.
- Replace the "Sign-in is not available" state with the actual branded auth pages. Do not
  keep auth-off fallbacks in production.
- Legal acceptance/consent recorded with document versions; required after sign-in.

### 5.2 Personal page and app shell

- The current `/app/` default is the legacy `Dashboard` with the old order form. Replace
  it with the real personal dashboard and a persistent app navigation shell across all new
  routes. Hide the legacy order UI behind a redirect or remove it from customer navigation.
- Personal page must show: credit balance with expiry, purchase/receipt history, upcoming
  appointments, current/queued requests and statuses, call history/outcomes, call cards,
  transcripts, notifications, profile/phone/legal versions, account export/delete.
- All new pages must be reachable from the shell, not only by typing a URL. Remove dead
  links and report "not implemented" states. Use real API data with empty/loading/error
  states. Ensure owner scoping everywhere.
- Onboarding for a new user: sign-up → phone verification → consent → personal dashboard.
  The dashboard must be useful before the first purchase.

### 5.3 Payments and credits (live mode required, except this pass)

**For this pass:** complete the purchase UI and the credits/expiry/purchase-history flow
using the existing Stripe test-mode pack path. No real charges. Live-mode implementation,
real legal/tax and live-price configuration are the next pass.

- The current pack payment flow is test-mode only. `INSTEADLY_CALL_PACKS_MODE` has no live
  value, test mode is refused in production, and the shipping catalogue has test Price IDs
  and `pending_review` tax treatment. Implement and test a real production payment mode,
  including the config/app/httpapi/Stripe changes and tests. Do not just add a flag without
  production safeguards.
- Live Stripe Products/Prices for the three packs; live Checkout; signed live webhook;
  idempotent purchase/lot/credit grant; expiry; receipts/invoices; refund/chargeback handling;
  reconciliation with Stripe. Use the existing webhook/ledger code as the basis.
- Pricing page: replace "information only" with working Buy actions when the market/payment
  gates are truly satisfied. Show pack size, price, validity, what a credit covers, taxes and
  terms before purchase. After checkout, return to the personal page with the new balance.
- The confirmed pack facts (5/€3.99/1 month, 10/€6.99/3 months, 20/€12.99/6 months) are the
  commercial contract; do not change them without owner approval. One credit per connected
  call, expiry and retry behavior are already specified in the product docs; keep them.
- Do not enable live payments until legal/consumer terms and tax treatment are approved.
  Do not accept card data on our servers. Use owner-approved live test purchase and refund.

### 5.4 Directory, search and call cards

**For this pass:** use realistic mock directory/practice data so search, call cards and the
whole customer flow are usable. Keep it clearly separate from real data and do not call any
listed mock number. Real sourced data is the next pass.

- Replace the synthetic directory fixture with real, sourced, licensed practice/doctor data
  for the initial market. Every record needs source, last-verified date, phone, opening hours
  and specialty(s); start with a useful real set and an "any suitable practice" path.
- Import/curation must be repeatable in production. Do not enable the production market
  merely by flipping booleans; directory, call language, caller ID, legal, tax, data region
  and content-locale gates must each be genuinely satisfied.
- Enable real search and "any" requests in production. No "no results because tests only."
- Call card form and the AI intake assistant must work in production with the approved
  provider/health-data setting. The user must review and confirm; no auto-submit.
- Callers can see practice phone/hours and understand that availability is confirmed by call.

### 5.5 Calls, transcripts and outcomes

**For this pass:** complete the customer-facing call/request/transcript/outcome flow with
mock/test call data and test providers; no real clinic calls. Production telephony, live
translation and real outcomes are the next pass.

- Enable production calls: choose and configure Twilio or Telnyx, a working local caller ID,
  real provider credentials, public HTTPS/WSS webhook path, telephony→STT→dialogue→TTS→
  translation providers, and the call-language profile for the initial market.
- Production calls require transcript capture with the reviewed retention value. Enable the
  live transcript, owner-only access and translation. Confirm the translator/provider health-
  data approvals. The demo's all-stub config is not acceptable for launch.
- End-to-end: call card → scheduled request → live call → AI disclosure → live translated
  transcript → structured outcome → appointment (only after explicit confirmation) →
  credit consume/release/expiry → notification. Test with the real chain.
- Owner-approved live test calls: one to a controlled destination (telephony/audio/DTMF/
  transcript) and one supervised booking journey with a consenting practice/test line. Never
  cold-call clinics. Record real evidence.
- Keep the existing safety rules, no-medical-advice and emergency handling.

### 5.6 Notifications, support, retention and account lifecycle

**For this pass:** implement/test the Resend email integration and make the personal-page
notification/account flows usable. The production code refusals and full retention/support
operations are next-pass work; do not silently leave the account page broken, but do not
claim production readiness for those systems.

- The current config explicitly refuses notifications, support and retention/account-deletion
  workers in production. Implement the production-safe versions and remove the refusal only
  after real infrastructure/policies are in place.
- Add a live transactional-email provider (with domain authentication, sender, retries,
  idempotency, unsubscribe/consent where required), in-app notifications and preferences.
  Notification content must avoid unnecessary health details.
- Enable retention, account export and deletion. Account deletion must be available from the
  personal page and actually complete; keep financial records per legal requirements.
- Provide a minimal production support/operator path (audited access, grant/refund/credit
  corrections, incident handling). Do not build a large admin portal; owner must supply
  staff credentials/accounts and policy.
- Confirm all policies/retention values with the owner/counsel.

### 5.7 Production operations

- Move the live system from local storage to Postgres. Apply the migrations, run the
  preflight, verify data, and test a backup/restore drill. No real data without backups.
- Switch the production process off demo configuration: no stub providers, no test pack
  mode, no development environment, no local session-only state, no disabled scheduler on
  the path we claim works. Use the real providers only after their gates are satisfied.
- Secure secrets in a protected env/secret file (root-only) or secret manager; never in git.
  Verify permissions. Correctly prefix runtime credentials (`INSTEADLY_*`).
- Monitoring, alerting, logs, rate limits, call/credit caps, TLS renewal, systemd health,
  graceful restarts and rollback. Nginx must support the required HTTPS/WSS paths. The
  public site, API and host remain on the existing domain/TLS; no DNS move unless required.
- Update deployment/runbooks and document the production config (without secrets).
- Keep the public site SEO-valid while redesigning: correct headings, metadata, canonical,
  sitemap, robots, noindex on app/private pages. Verify Search Console/Bing and analytics/
  consent or report owner-account blockers. No unreviewed locale indexing.

---

## 6. Stages

The team may add detail or split a stage into smaller PRs, but must not stop after a partial
stage. Each stage ends with live evidence, not just tests.

**For this pass, execute the §0 acceptance list.** The live-provider/production exits in 6E/6F
(real telephony, real directory, live Stripe, etc.) are the following pass; do not claim the
final production launch in this pass.

| Stage | Objective | Exit criteria |
|---|---|---|
| **6A — Release integration & launch kit** | Merge the live release branch into main; bring this plan into the working branch; inspect existing credentials; send the owner one consolidated list of missing launch-kit items; confirm legal/launch-market/locale decisions | Release branch merged; working branch clean; launch kit status recorded; no unaddressed missing input silently deferred |
| **6B — Design system + public site** | Recover the old visual baseline; implement the design system, home and public pages; fix duplicate headings and raw styling | Owner approves desktop/mobile screenshots; public site looks finished; brand/CTAs/semantics/SEO preserved; no placeholder copy |
| **6C — Auth + personal app** | Complete production Firebase auth (email, Google, Apple, phone), password reset/email verification, legal-gated session; build the app shell and personal dashboard; retire legacy order landing | Live sign-up/sign-in with each provider, phone verification, personal dashboard and all nav sections work with real accounts; legacy order landing gone from customer flow |
| **6D — Payments + credits live** | Implement production pack checkout mode; live Stripe wiring, tax/terms/receipts/refunds; purchase UI; personal credit/expiry history | Owner-approved live purchase and refund succeed; credits/expiry/reconciliation correct; pricing page is purchasable; no test-only path |
| **6E — Directory + calls + transcripts** | Real directory, market enablement, production providers, real call chain, live transcript, appointments/outcomes, credit consumption, notifications/email | Real live call completes; transcript/outcome/appointment appear; real search works; email works; owner-approved booking path verified |
| **6F — Production hardening + launch acceptance** | Postgres, secrets, backups/restore, monitoring, rate limits, retention/account deletion, support path, SEO/analytics verification, final full-journey test | Every §2 Definition-of-Done item is checked on https://insteadly.org; owner visual and functional sign-off; no demo flags or owner-gate leftovers |

Stages may overlap where dependencies allow (design and owner requests can start while auth/
payment plumbing lands), but each must satisfy its exit gate before being marked complete.
The team must send the owner the launch-kit list early; do not wait until 6D to discover a
missing Apple/Stripe/legal input.

---

## 7. Verification and evidence

- Use the real live site, real accounts, real Stripe live mode, real telephony/speech/dialogue/
  translation and real email for acceptance. Tests with fake providers remain useful for CI
  but do not prove launch.
- Verify in a browser and with curl: no console errors, no failed same-origin/network
  requests, no raw/unformatted pages, no "not available"/"not orderable"/"coming soon"
  states in the product. Capture desktop + mobile screenshots of the main public and app
  screens.
- Real auth checks: email/password signup + sign-in, Google, Apple, phone verification,
  password reset, legal consent, sign-out, session expiry, account export/delete.
- Live payment checks: buy each pack (or at least the initial configured pack), verify
  checkout/tax/display/credits/expiry/receipt, refund and reconcile. Use an owner-approved
  test card and reversal plan.
- Real call checks: controlled number first (Media Streams, DTMF/IVR, live transcript) then
  owner-approved partner/test practice; verify booking confirmation, failure/callback
  outcomes, credit reserve/consume/release/expiry and notifications.
- Data/legal checks: real directory provenance, market gate truth, final legal pages and
  consent versions, retention/account deletion, subprocessor/DPA evidence.
- Production checks: Postgres migration/backup restore, secrets permissions, restart/reboot
  resilience, monitoring alerts, WSS/webhook accessibility, no stub providers, no demo env.
- Run the repo's existing test/lint/build suites plus new tests for all added production
  paths. Do not let `make verify` overwrite the release binary with a placeholder build;
  keep the deployable webembed artifact explicit.
- Update `PROGRESS.md`, runbooks, README and the deployment record with the actual live URL,
  configuration, verification evidence and remaining blockers. No unverified claims.

---

## 8. Boundaries

- **In scope:** everything required to make the existing MVP features fully live and designed
  for the initial market; the code gaps in §5; owner launch-kit items; production operations.
- **Out of scope without separate owner approval:** subscriptions/trials/coupons; WhatsApp/
  Telegram; extra markets/countries; native apps; a large content/SEO farm; paid AI
  placements; a full admin portal; internal commercial analysis in the public repo. Adding
  the full 21-locale translation program is a separate content/legal decision; do not
  silently ship unreviewed translations. The site must remain ready for more locales.
- Do not rewrite the existing Go/React core, replace Postgres with a new store, or introduce
  a new provider abstraction without a concrete need. Reuse and complete what exists.
- Keep the confirmed pack numbers and expiry periods; no pricing/economics strategy or
  internal analysis is to be committed. This repository is public.
- The public site must remain a real, honest product: AI disclosure, no medical advice, no
  implied real-time availability, no fabricated reviews or credentials. **For this pass,
  mock directory/test data is explicitly allowed per §0; keep it clearly labeled and
  replaceable** and never make real calls to it. In the final launch, synthetic records are
  not allowed.

---

## 9. First steps for the team

1. Read this plan, then `docs/mvp/agent-team-brief.md`, `docs/mvp/README.md`,
   `docs/mvp/implementation-plan.md`, `docs/runbooks/demo-deployment.md`,
   `docs/runbooks/pilot-readiness.md`, and the relevant live-branch docs.
2. Merge `origin/release/deploy-2026-12-19` into main and create the clean working branch;
   copy this plan into it. Do not touch the stale primary checkout or the live branch's
   pre-existing fix.
3. Produce the Stage 6A plan and send the owner the consolidated missing launch-kit list.
   Use the connected Firebase MCP, the placeholder legal identity and the Resend sender from
   §0. Start the old visual baseline and the design system immediately; do not wait for
   real legal/directory/providers.
4. Work through 6A–6F. Do not stop at "code complete," "tests green," or "demo deployed."
   The final report must show the live URL, fresh-user journey, screenshots, real auth,
   real payment, real call and real personal-page evidence.
5. Keep the owner informed of blockers early and precisely. Never substitute a fake provider,
   fake legal approval, fake directory data or a disabled feature for a real launch outcome.
