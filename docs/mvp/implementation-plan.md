# Insteadly — MVP High-Level Implementation Plan

**Status:** draft for review · 2026-12-18
**Companion:** [MVP product definition and current-state review](README.md)
**Deep dive:** [SEO & LLM visibility](seo-and-llm-visibility.md)
**Purpose:** sequence the work, expose dependencies and gates, and define enough scope for
detailed per-workstream plans to be written next. It is not the detailed plan itself and
does not commit to API signatures, schema or dates.

---

## 1. Approach

1. **Productise the existing core, do not rewrite it.** The Go hexagon already owns
   telephony, speech, dialogue, scheduling, persistence and auth. Add product modules and
   replace prototype surfaces around it.
2. **Deliver vertical slices.** Each phase should end in something demonstrable by a user
   or operator, with acceptance tests and, where relevant, a live gate.
3. **Market-agnostic, launch small.** Encode country/city, timezone, phone prefix, call
   language, legal documents, directory and caller ID as per-market data. The initial
   rollout can activate a small number of markets, but the same code must serve any market;
   UI locale is independent of call language. Do not fork or hard-code for a market.
4. **Two hard gates before real clinic calls:** (a) a real-phone call passing the full
   stack, and (b) legal/privacy/provider clearance. Test numbers are fine before (a);
   partner clinics only after (b).
5. **Keep providers swappable and tests honest.** Fake providers for normal tests; live
   provider tests explicitly gated; never make a live call without operator intent.
6. **Do not build deferred features yet.** Keep seams for WhatsApp/Telegram and mid-call
   questions (see product definition §6.5), but no channel adapters or messaging platform
   in the MVP.
7. **Use the confirmed pack parameters.** Payments are in the MVP as one-time packs;
   pack size, price and validity are server data. Keep them consistent across the pricing
   page, checkout, ledger, account UI and terms. This repository is public: keep internal
   commercial analysis out of committed files.
8. **Make discovery a product requirement.** Public pages are SSR/SSG with content in the
   initial HTML; SEO/LLM facts, technical foundations and prompt measurement ship with the
   website, not as a later marketing retrofit.
9. **No live money before its gate.** Use Stripe test mode and admin-issued pilot credits
   until payment, tax, refund and credit paths pass; then enable live payments.

---

## 2. Workstreams

| # | Workstream | Primary outcome | Depends on | Reuses |
|---|---|---|---|---|
| W1 | Product, legal & provider qualification | Decisions, DPIAs/DPAs, legal content ownership, provider choices | — | DESIGN, existing provider adapters |
| W2 | Web platform, i18n & design | Public SSR/SSG content, app shell and localized design | D1/D2/D3 | React SPA, existing API client |
| W3 | Identity & accounts | Firebase sign-in, phone verification, account lifecycle | Firebase project, D9 | Cookie session core, user store |
| W4 | Directory & discovery | Curated initial-market data, search, practice hours, provenance | D5, data source | New domain/API module |
| W5 | Call card & intake | Form + AI-assisted draft, validation, confirmation, consent | W4, domain model | Dialogue adapters, existing order UI concepts |
| W6 | Calling & orchestration | Request → candidate → scheduled call → confirmed outcome | W5, real-phone gate, provider/legal clearance | Runner, scheduler, agent, telephony adapters |
| W7 | Live transcript & translation | Authorized live text in the user's language | W6, transcript policy | STT final results, agent text, recorder |
| W8 | Pricing, payments & credits | Pack size/price/validity, Stripe Checkout, expiring credit lots, tax/refunds | D4/D11/D12, W3 | Existing Stripe adapters, Postgres |
| W9 | Notifications & analytics | User notified; funnel, credit state and product metrics measured | W3/W6/W8 | Existing notify port, new event paths |
| W10 | Production & operations | Secure, observable, supportable pilot service | Deployment decision | Postgres store, config, CI/CD |
| W11 | SEO, content & LLM visibility | Indexable public content, Search Console, crawler policy, prompt baseline | D13, W2 | New content layer; existing site assets |

Some workstreams overlap deliberately. W1/W4's data curation, W11's content and translation
effort have long external lead times and should start early. W8 must be ready before charging
users; W11 must be part of Phase 1 because SSR/SSG affects the web stack.

---

## 3. Phased plan

### Phase 0 — Prove, decide and unblock

**Objective:** remove the unknowns that can invalidate later work before building on them.

Work:

- Reconcile the telephony status in README/PROGRESS with reality. Refresh the caller-ID
  configuration (the local `.env` number is reported stale).
- Run the real-phone M0/M1 gates against an owned mobile/IVR test destination with a
  current public tunnel. Confirm Media Streams, barge-in/clear, DTMF, outcome and hangup.
  This is the first gate, not a later nice-to-have.
- Confirm decisions D1–D13 from the product definition, including locale variants, the
  public rendering/hosting model, pack/credit/expiry rules and the LLM/crawler policy.
- Firebase setup: choose the project plan, enable email/Google/Apple/phone providers,
  configure authorized domains and reCAPTCHA/phone quotas, create the backend service
  account in the secret store. Confirm Apple Developer/Service ID availability.
- Legal: name the legal entity and counsel; start the DPIA-equivalent risk assessment and
  subprocessor inventory; obtain DPAs; decide whether transcription/reason data may go to
  the current AI providers; define retention and deletion policy. Add Stripe/payment/tax
  processing, consumer/withdrawal terms and credit rules. Agree the initial market(s) and
  legal-document versions.
- Directory: choose the data source(s) per initial market, check licensing/terms, create
  a first sample of verified records with opening hours and provenance. Do not start
  scraping.
- Choose a telephony provider for production after the live gate and a market-local
  caller-ID check. Keep the second adapter.
- Choose the production deployment target/region with data residency appropriate to the
  initial market(s), including whether separate per-market regions will be needed; choose the
  runner topology and secret manager.
- Pricing/payment foundation: use the confirmed pack facts (5 calls/€3.99/1 month; 10
  calls/€6.99/3 months; 20 calls/€12.99/6 months), credit rule and expiry semantics.
  Verify Stripe tax/currency handling for the first markets; configure Stripe test mode,
  product/price objects, receipt/refund settings and a test-mode purchase/refund path. Do
  not charge users yet.
- Discovery/SEO foundation: decide the SSR/SSG stack and URL/locale scheme; verify the domain
  in Google Search Console and Bing Webmaster Tools; define the reviewed locale/market set;
  establish a keyword and prompt baseline; inventory the initial public content and its
  owner/review process; decide the AI-crawler/training policy.
- Define the analytics event dictionary, consent approach and the pilot's baseline metrics,
  including payment, credit/expiry and SEO/LLM metrics.

**Exit gate**

- One real-phone call traverses dial → media stream → STT → dialogue → TTS → hangup with a
  structured outcome; DTMF/IVR path demonstrated on a controlled destination.
- Legal/provider plan is clear enough to authorise a supervised partner-clinic call.
- Firebase and Apple dependencies are confirmed or have an explicit fallback decision.
- A sample directory with real provenance and hours exists; the deployment target is agreed.
- The confirmed pack facts, credit rule and expiry semantics are recorded and agreed.
  Stripe test mode is configured and a test purchase/refund path is verified.
- The public rendering/URL scheme is chosen; Search Console/Bing are verified; the initial
  reviewed locale/market list, prompt baseline and public content plan exist.

**Indicative effort:** 2–3 engineer-weeks plus external lead time (legal, Apple, provider
accounts, directory access, content review). External lead time is likely the dominant
constraint.

---

### Phase 1 — Public foundation: site, identity, legal, analytics, SEO

**Objective:** put a trustworthy, discoverable and shareable product shell online without yet
placing calls.

Work:

- Implement the Phase 0 rendering decision. Build the public content layer as SSR/SSG with
  meaningful HTML in the initial response, and keep the existing React/TypeScript/Vite SPA
  for the authenticated app. Replace the placeholder rather than maintaining two
  frontends. Do not ship indexable pages client-only.
- Build the public page set: home, how it works, pricing, markets/specialties, help/safety,
  about/trust, legal and auth screens. Add the app shell with routing and market/city
  selection.
- Build the technical SEO foundation: consistent localized URL scheme, canonical tags,
  hreflang/x-default, per-locale sitemaps, robots, per-page metadata, truthful JSON-LD,
  noindex rules for app/private/search pages, and a documented AI/search crawler policy.
  Verify Search Console and Bing Webmaster Tools; submit sitemaps; enable Google generative
  AI inclusion where required; establish the prompt/visibility baseline.
- Add the server-side, versioned price catalogue and a public pricing page (read-only;
  purchase arrives in Phase 2). Show pack size, price, validity/expiry and what a call
  credit covers. The public price must come from the same catalogue as checkout, not a
  client constant.
- Add localization infrastructure for the requested locales; decide proposed codes/variants
  from D2; implement language switching, fallback, RTL, localized dates/times/phone formats.
  Create a translation workflow and completeness checks. Human-review legal/high-stakes
  content.
- Enter the Firebase client configuration through build/environment configuration (the web
  config is public, but server credentials are not). Add the Firebase SDK and the
  server-side Admin SDK in the Go API.
- Implement Firebase auth UI for email/password, Google and Apple. Add the backend
  token-verification/exchange endpoint that creates/updates the internal user and issues the
  existing application session. Retire custom password registration/login from production.
- Add phone verification via Firebase; enforce verified phone before a call request.
  Ensure the verification is checked server-side, not claimed by the client.
- Implement the account area: profile, language, phone state, logout, account deletion
  request. Keep the existing owner-scoping rules.
- Ship legal notice/imprint where required, privacy policy, terms (including pricing,
  credit and refund terms), cookie policy and consent UI. Version the documents and record
  accepted versions. Gate non-essential analytics until consent.
- Add a frontend analytics abstraction with GA4 plus no-op/test adapters; wire a small,
  allowlisted event set. Do not send names, phone numbers, reasons, free-text search or
  transcripts.
- Add market/city data to the API and expose availability. Only supported markets can be
  ordered; unsupported ones explain that clearly.
- Add public content quality/trust requirements: accurate facts, no medical advice,
  transparent AI and availability wording, medical/editorial review where relevant, and no
  auto-published translations. Only reviewed locales/markets are indexable.
- Accessibility, Core Web Vitals and mobile behavior verified with keyboard, screen reader,
  RTL and performance checks.

**Exit gate**

- A new user can load the site in every supported locale, choose a supported city, read the
  legal pages, consent, create an account with each auth method, verify a phone, and request
  account deletion (complete deletion across all data is a Phase 4 exit).
- Public pages have their content in the initial HTML; canonical/hreflang/sitemaps/robots and
  JSON-LD validate; only reviewed locales are indexable; the app is noindex.
- Search Console and Bing are verified, sitemaps are submitted, the AI/search crawler policy
  is tested, and a prompt/visibility baseline exists.
- The public page set and read-only pricing page are live and human-reviewed; the pricing
  page reads the server catalogue.
- Analytics fires only after consent and the event allowlist passes review; no sensitive
  fields are present.
- Legal reviewer sign-off on the pages and consent flow for the enabled market(s).
- Existing API auth tests plus new Firebase/session tests pass; no production password
  storage path remains active.

**Likely new dependencies:** a client router, an i18n library, Firebase JS SDK, a server
Firebase Admin library and SSG/SSR tooling/content rendering for the public layer. Exact
library choices belong in the detailed plan. Do not introduce a second state-management or
data-fetching framework without a concrete need.

---

### Phase 2 — Directory, call card and paid credits

**Objective:** let a user find a practice, create a validated/consented request and buy
call credits — still without auto-dialling.

Work:

- Add directory domain/API: specialties, practices, doctors, addresses, phones, languages,
  opening hours, source URL, last-verified date. Seed the initial market(s) with a
  repeatable import/curation process; no hand-edited production rows.
- Expose search by specialty, name, city/district, plus an "any suitable practice" option.
  Define ranking and limits. Always state that availability is confirmed by calling.
- Model the call card: requester vs patient, reason, preferences, exclusions, notes,
  language, authorization, consent. Validate all required fields and save draft/confirmed
  states with versioned consent.
- Build the call-card UI with review and confirmation. Build the server-side intake assistant:
  it accepts the user's language/draft and suggests field values, asks follow-up questions,
  and returns a validated draft. The user must confirm; there is no auto-submit.
- Make the assistant safe: tool/schema-validated output, size and rate limits, no secrets,
  emergency/medical-advice handling, clear "review required" UX, and no training/analytics
  use of sensitive free text.
- Implement pricing/payments: Stripe Checkout for one-time packs from the server catalogue;
  success/cancel handling; signed, idempotent webhook purchase records; a credit ledger of
  expiring per-purchase lots (grant/reserve/consume/release/expire/refund/adjustment);
  admin/pilot credit grants; pack terms and credit/expiry display. Tax/receipts/refunds are
  configured in Stripe and tested. Use the earliest-expiring lot first.
- Build the purchase UI: pricing page Buy buttons, Checkout redirect/return, balance and
  ledger view, expiry dates, what a credit covers and the no-answer/retry rule. User sets a
  maximum credit spend for an "any suitable practice" request.
- Define the call-request model and candidate policy. Replace the old payment gate with
  credit entitlement (purchased or admin-granted for the pilot). Introduce the appointment
  concept at the domain level so Phase 3 can create it atomically.
- Ensure every request and purchase is owner-scoped and appears in the dashboard with its
  status.

**Exit gate**

- A pilot user can search, select a specific practice or "any", complete the card by form
  or assistant, review it, and confirm. The confirmed request is persisted with its consent
  snapshot and candidates.
- Unsupported city, no results, incomplete card and assistant failure are handled without
  dead ends.
- Directory records have provenance and hours; a data-quality review has been done.
- The request/appointment model is ready for the runner and scheduler.
- A user can buy a pack in Stripe test mode; the webhook is idempotent, credits are granted
  exactly once into an expiring lot, the ledger/balance/expiry are visible, and an
  admin/test reservation, consumption, release, expiry and refund path is exercised.
- Tax/receipt/refund configuration is verified in test mode; the pricing page, terms and
  credit rules read from the server and match checkout.

**Indicative effort:** 3–4 engineer-weeks plus directory curation and translation work.
Directory source access, payment/tax setup and data quality can take longer than the code.

---

### Phase 3 — Calls, appointments and live translated transcript

**Objective:** complete the user journey end to end, with production telephony and a
transcript the user can follow while the call is happening.

Work:

- Build the call brief from the approved card in the practice's/market's configured call
  language. The initial rollout may certify a single call language for its first market(s),
  but the prompt, policy, voice and locale-specific formats must be parameterized rather
  than hard-coded. The policy must use only approved facts and keep the existing AI
  disclosure and safety rules.
- Extend scheduling for per-practice opening hours, user preferred windows, quiet hours,
  retry/backoff, contact limits and per-user/global caps. The global windows remain a fallback,
  not the product model.
- Implement multi-candidate orchestration: sequential attempts, one active call per request,
  stop on a confirmed booking, bounded attempts, callback handling, idempotency and clear
  terminal states. A failure must never be represented as a booking.
- Integrate the credit ledger with scheduling and the call lifecycle: reserve the
  earliest-expiring eligible credit at scheduling, consume on the defined connected-call
  event, release on no-answer/system failure, block expired lots, and honour a reservation
  made before expiry for its scheduled call. Enforce the user's maximum for "any suitable
  practice" requests and the hard duration/retry caps. Ensure one call consumes at most one
  credit and replays are idempotent.
- Integrate the existing runner/agent with the new request/card/appointment model. Verify
  the exact confirmed time, doctor/practice and confirmation reference before creating the
  appointment.
- Complete the production telephony path: current caller ID, public HTTPS/WSS endpoint,
  provider webhook signatures, operational runbook, and a controlled kill switch.
- Emit final conversation segments from both sides. Add a translator port and adapter; do not
  block the voice turn loop on translation. Persist original and translated text with
  sequence, timing and retention metadata.
- Add an owner-authorized stream/API for transcript segments and status. Keep it separate
  from internal tool/model data. Ensure the live view works with the chosen session model.
- Add retention jobs and deletion paths for transcripts. Audio recording remains off by
  default.
- Validate with fake providers and a controlled IVR test line first; then a supervised
  partner-clinic call after the Phase 0 legal gate. Measure latency, outcome accuracy and
  cost. Add a repeatable live transcript test without making live calls in normal CI.

**Live-call gates for this phase**

- G3a: full stack to a controlled test line with real telephony and speech providers;
  transcript segments appear live and are translated within the agreed latency target.
- G3b: supervised call to a consenting partner practice; the appointment/fallback outcome
  is verified against the practice's own record. No clinic is called by the automated system
  without legal clearance, and no unannounced pilot calls are made.
- G3c: one end-to-end dashboard journey from confirmed card to appointment record.

**Exit gate**

- A confirmed request can be scheduled and called with a production caller ID. The user sees
  live translated text, receives a correct structured outcome, and sees the appointment (or
  failure) in the dashboard.
- Duplicate calls/bookings, credit reserve/consume/release/expiry, retry limits and caps
  are tested; the ledger reconciles with call outcomes.
- Legal sign-off covers the real call path and transcript handling.

**Indicative effort:** 3–5 engineer-weeks. Live provider behavior, translation latency and
legal review are the main uncertainties.

---

### Phase 4 — Pilot readiness and operations

**Objective:** make the MVP safe and supportable for a limited group of real users.

Work:

- Finish the dashboard: upcoming appointments, call history, outcome detail, transcripts
  with clear machine-translation labeling, retry/callback state.
- Implement transactional email and in-app notifications for important events (call
  scheduled, appointment booked, callback/needs action, call failed). Reuse the existing
  notify worker/port; add an email adapter with templates. Confirm sender domain, SPF/DKIM
  and consent.
- Add a minimal support/admin read path and access audit for call/transcript issues. Do not
  build a full admin portal for the pilot.
- Add payment and credit operations telemetry: purchases, receipts, tax, refunds/
  chargebacks, credits granted/reserved/consumed/expired, lots approaching expiry and
  unresolved ledger discrepancies. Dashboards for credit usage, expiry and payment
  reconciliation.
- Harden security: rate limits, verified-phone gating, call/spend caps, CSRF/session review,
  input validation, secret handling, no sensitive data in logs, dependency review. Define an
  abuse-response and takedown process.
- Implement data export/deletion and retention jobs across requests, appointments,
  transcripts, notifications, credit/purchase records (subject to financial retention) and
  the Firebase account. Test them, not just code them.
- Set up deployment monitoring, alerting, backups/restore, migration rollback and on-call
  runbooks. Test restoring from backup.
- Take payments live: switch Stripe from test to live only after the test purchase, webhook
  replay, refund, tax and reconciliation paths pass; verify receipt/invoice, chargeback and
  customer-support procedures; publish the credit/expiry/refund policy.
- Finish the SEO/LLM launch: verify final sitemaps/indexation, Search Console/Bing and
  generative-AI inclusion; run the prompt panel; perform initial authentic directory/press/
  listing outreach; review content accuracy/trust and noindex rules; confirm AI crawler
  access in production logs.
- Accessibility, mobile, RTL, browser and loading/empty/error-state review. End-to-end smoke
  tests over the main journey.
- Define the pilot cohort/invite mechanism, success metrics, feedback loop and a process for
  reviewing sampled transcripts and outcome quality.
- Reconcile docs (`README`, `PROGRESS`, API/runbooks) with the deployed reality.

**Exit gate**

- A pilot user completes the full journey; an operator can diagnose and stop a failed request.
- Product metrics, purchase/tax/refund records and credit balances/expiry are visible;
  retention/deletion and access controls have been exercised.
- Live payment, refund/chargeback and reconciliation paths are verified; the credit/refund
  terms are published.
- Search/LLM visibility has a post-launch baseline; public pages are indexable with no
  unintended noindex/private-page exposure; the prompt panel and referral measurement are
  running.
- Backup restore and incident runbooks have been tested.
- The product owner and counsel sign off on pilot launch.

**Indicative effort:** 2–4 engineer-weeks. Notifications, data-rights, payment-operations and
SEO/LLM review can begin in parallel with late Phase 3 testing.

---

### After MVP

Only after pilot evidence should these be planned in detail:

- WhatsApp/Telegram interfaces and mid-call questions (the deferred "allergies" flow).
- Additional call languages and active cities/countries.
- Recurring subscriptions/credits plans and advanced billing automation.
- Paid search/social, paid AI placements, affiliates and a larger content/PR programme.
- Inbound calls/callbacks, real-time availability, clinic-system integrations.
- Calendar sync/reminders; native apps.
- Durable job queue and multi-instance runner/scale architecture; moving static assets to a
  CDN if needed.
- More sophisticated evaluation/experimentation and support tooling.

---

## 4. Critical path

```
Phase 0  real-phone gate + legal/provider + pricing/credit rules + SEO rendering decision
   │
   ├───────────► Phase 1 public SSR/SSG site / auth / legal / SEO / pricing catalogue ──┐
   │                                                                                     │
   └──► Phase 2 directory / call card / payments+credits (overlaps Phase 1 after choices)┤
                                                                                         ▼
                                                          Phase 3 calls + credits + live transcript
                                                                                         │
                                                                                         ▼
                                                                                Phase 4 pilot readiness
```

- **Hard dependency:** Phase 3 cannot serve real clinics without Phase 0's live-phone gate
  and legal/provider clearance.
- **Hard dependency:** Phase 2 needs real directory data; this is an external/data task, not
  just a schema task. Phase 3 needs paid credits and the credit lifecycle to be ready.
- **Soft dependency:** Phase 1 and Phase 2 can overlap after D1–D5 are settled. Payments can
  start once auth and the price catalogue exist; SEO work starts in Phase 1 because it
  determines the rendering stack.
- **Do not fork per market.** Activate a new market only when its directory, legal/consent
  package, call language(s), local caller ID, payment/tax configuration and content review
  are ready. WhatsApp/Telegram, subscriptions and broader market activation are separate
  iterations; the market model must still support them.
- The current scheduler is single-instance. Do not make multi-instance autoscaling a Phase 3
  deliverable; design the deployment around one runner and Postgres.

---

## 5. Reuse map

| Existing asset | MVP use | Change needed |
|---|---|---|
| Go hexagon, ports, config, composition root | Backbone for new modules | Add directory, intake, translator, analytics/notification surfaces and pack/credit payment flows; preserve dependency law |
| Telephony adapters (Twilio/Telnyx) | Production calls | Complete live gate; choose provider using market coverage, answer rate and unit cost; locally appropriate caller ID; harden webhooks/tunnels |
| Giggy STT/TTS, DeepSeek/OpenAI dialogue | Call conversations and translation candidate | Decide health-data-approved provider; add transcript event hooks; parameterize the single-language prompt/policy by market and practice |
| Agent/runner | Call execution and outcomes | Feed approved card; emit final conversation segments; support request/appointment linkage |
| Scheduler | Windows/retries/limits | Per-practice hours, multi-candidate/one-active-call policy, caps; keep single-instance for MVP |
| React SPA | Authenticated app shell and dashboard | Keep it for the app; add router/i18n, Firebase auth, directory/search, call-card assistant, transcript view. Public SEO pages are a separate SSR/SSG layer (recommended: static public content + existing SPA, same origin) |
| Auth core + sessions | Retained server session layer | Add Firebase Admin verification/exchange; retire custom password path in production; add security hardening |
| Postgres/local store | System of record | Add migrations for markets/directory/requests/appointments/transcripts/consents/purchases/credits/price catalogue |
| Payments adapters + existing Stripe account | One-time call-pack checkout | Extend beyond one order/price: pack catalogue, Checkout, idempotent webhook, credit ledger, tax/receipts/refunds; replace the single-order payment gate with credit entitlement |
| Recording/transcript flags and blobs | Evidence that transcript capture exists | Do not enable audio; build live segment capture, translation, storage and retention |
| Notify port/worker | Notification backbone | Add email adapter/templates, event wiring, in-app state; messaging later |
| Firebase project and `.firebase` client snippet | Auth + analytics project | Add SDKs, provider configuration and server Admin credentials; do not treat client config as a secret or as backend credentials. Search Console/Bing are separate properties |

---

## 6. Detailed-plan input checklist

Before writing the detailed Phase 1/2 plans, the following must be known or explicitly
assumed:

**Product decisions**
- D1–D13 in the [product definition](README.md#9-decisions-needed-before-detailed-planning).
- Confirm the locale codes/variants and which locales are "reviewed" at launch.
- Pricing: pack catalogue/validity, credit rule, expiry semantics and currency strategy.
- SEO/LLM: public rendering stack, URL/locale scheme, indexable locales/markets, content
  ownership/review, AI-crawler and training policy.
- Pilot cohort size, invite process, and who provides support.
- Retention period for transcripts and drafts, whether call audio will ever be recorded, and
  unused-credit expiry/refund policy.

**External prerequisites**
- Current telephony provider account, owned caller ID, test destination and tunnel.
- Firebase plan/provider enablement, reCAPTCHA/phone-auth quotas, Apple Developer/Service ID.
- Legal entity details, counsel, DPAs, DPIA owner, subprocessor decisions.
- Directory data-source access and licensing; the first curated seed.
- Stripe account/merchant details, tax registrations/tax tool and refund/chargeback
  policy.
- Google Search Console and Bing Webmaster access; domain DNS/hosting; content review and
  translation capacity.
- Production deployment target; email sender/domain.

**Engineering boundaries to fix in detailed plans**
- Exact domain model and migration strategy from the current `Order` to the request /
  appointment model (avoid two competing sources of truth).
- Auth exchange contract and session/revocation semantics.
- Directory schema/search/ranking and data-import/verification procedure.
- Call-card schema, consent snapshot and AI-assistant contract (structured output, limits,
  audit logging, safety).
- Multi-candidate scheduler state machine and idempotency rules.
- Transcript event contract, translation port, latency target, retention and access control.
- Price catalogue/pack/credit-lot schema, Stripe event/idempotency, reserve/consume/release/
  expiry rules, tax/refund/reconciliation and expiry display.
- Public content pipeline, SSR/SSG build, URL/locale/canonical/hreflang/sitemap/structured-data
  contracts, noindex rules and AI-crawler policy; Search Console/Bing and prompt-panel setup.
- Analytics event dictionary, cost-event schema and search/LLM measurement definitions.
- API error/envelope consistency and authorization tests for every new resource.

---

## 7. Verification strategy

| Layer | Normal verification | Live/gated verification |
|---|---|---|
| Domain/core | Unit and integration tests with fake providers; race tests; dependency-rule check | — |
| Auth | Firebase emulator where supported; token-verification contract tests; owner-scoping tests | Real Google/Apple/phone sign-in on staging |
| Directory | Import validation, dedupe, phone/format checks, search tests | Manual review and spot-checks against source |
| Call card/assistant | Schema/validation tests, prompt-injection and emergency cases, rate-limit tests | Staging user walkthroughs |
| Telephony/call loop | Existing fake-server M0/M1 tests; new multi-candidate/outcome tests | Real-phone controlled line; DTMF/IVR; supervised partner clinic |
| Live transcript/translation | Segment/ordering tests, auth tests, translation failure/delay tests | Real call with live translation; latency and accuracy review |
| Web | Vitest/Testing Library; Playwright-style browser E2E if added; HTML-content/SSG, accessibility/keyboard checks | Staging across locales, RTL and mobile; Search Console/Bing and crawler access |
| SEO/LLM | Rendered-HTML checks; canonical/hreflang/sitemap/robots validation; JSON-LD validation; noindex tests; content review | Search Console/Bing, indexing, AI-crawler access, prompt panel and referral baseline |
| Pricing/payments | Unit/integration tests for price/validity catalogue, expiring credit lots, Checkout/webhook replay, expiry clock, tax/refund, owner scoping and reconciliation | Stripe test-mode purchase/refund, then live purchase/refund and reconciliation during pilot |
| Ops | Restore drill, deletion/retention tests, alert checks, payment/refund/tax checks | Pilot incident run |

The following gates are non-negotiable:

1. **G0 — real phone:** a real call passes with the current stack and a valid caller ID.
2. **G1 — legal/provider:** the call and transcript processing path is cleared for pilot use.
3. **G2 — directory:** the launch seed has provenance, hours and phone review.
4. **G3 — end-to-end:** confirmed card → call → translated live transcript → verified outcome
   → appointment; credit reserve/consume/release reconciles.
5. **G4 — payments:** a Stripe test purchase and live-mode purchase (pilot) grant credits
   once; tax/receipt/refund/chargeback, expiry and reconciliation paths are verified.
6. **G5 — pilot:** security, deletion, backups, support, SEO/LLM measurement and credit/
   expiry reporting are exercised.

---

## 8. Risks and mitigations

| Risk | Why it matters | Mitigation |
|---|---|---|
| Health-data processing and provider transfers | GDPR Art. 9/DPIA; DeepSeek/US providers may not be acceptable; blocks launch | Decide providers with counsel, DPAs/transfers first; minimise data; make adapters swappable; audio off |
| Real telephony not proven; caller ID/number issues | No product without a working call; call quality is the value | Phase 0 live gate; market-local caller ID; provider bake-off; controlled IVR and partner-clinic tests |
| Directory data quality/licensing | Search and "any" requests depend on it; wrong numbers waste calls and hurt trust | Curated source with provenance, last-verified dates, import validation, periodic review; no unlicensed scraping |
| False booking / hallucinated confirmation | Wrong appointments are a trust and liability failure | Tool-gated outcomes, exact confirmation reference, invariant in domain/transaction, transcript QA |
| Live translation lag/quality | User cannot follow; translation may delay the call | Async translation, latency target, original + translation, no blocking, labelled machine translation |
| Multi-candidate calls/duplicate bookings/abuse | Clinic spam, cost, reputation | One active call per request, caps, sequential policy, idempotency, verified phone, kill switch |
| Payment/tax/chargeback and consumer-law risk | Refunds, VAT, expiring credits and subscriptions have legal/financial consequences | Stripe Tax, clear credit/expiry/refund terms, reconciliation, chargeback controls, accountant/counsel review, test-mode then live verification |
| Expiry/credit-balance disputes | Users can lose unused credits or misunderstand when a pack expires | Show validity before purchase and in the balance; enforce per-lot expiry with tests; clear terms; support path; optional expiry reminders |
| SEO/LLM content and rendering fail | Client-only pages, thin translations or AI-generated spam can hurt the domain or fail to rank/get cited | SSG/SSR, quality gates, human review, noindex unreviewed locales, small initial page set, Search Console/Bing and prompt measurement |
| LLM visibility is not controllable | Answer engines may ignore or misdescribe the service; rankings/citations change | Accurate canonical facts, authentic third-party mentions, prompt-panel monitoring, no dependence on a single channel |
| Apple/Firebase/phone-auth external dependency | Required auth methods can delay launch | Confirm accounts/quotas in Phase 0; feature/rollout planning for provider readiness; do not silently drop Apple |
| Single-instance scheduler/runner | Restart/shutdown or accidental scaling can lose/duplicate work | Single-runner deployment, Postgres leases, graceful draining, backups; durable queue considered after pilot |
| Multilingual/legal content quality | Machine translation is not sufficient for terms/privacy | Translation workflow, human review for legal/high-stakes content, locale readiness tracked separately |
| Premature expansion (extra markets, channels, subscriptions) | Delays the core loop and spreads compliance risk | Explicit out-of-scope list, phase gates, market-readiness gate, pilot data before expansion |
| Status docs diverging from reality | Wrong planning and false confidence | Reconcile README/PROGRESS after each gate; record evidence and blockers precisely |

---

## 9. Indicative effort and sequencing

The following is **planning-level** effort for one experienced full-stack engineer, excluding
external waiting time and specialist roles:

| Phase | Indicative engineering effort |
|---|---|
| Phase 0 | 2–3 engineer-weeks, plus legal/Apple/provider/directory/content lead time |
| Phase 1 | 3–4 engineer-weeks |
| Phase 2 | 3–4 engineer-weeks, plus directory curation/translation |
| Phase 3 | 3–5 engineer-weeks |
| Phase 4 | 2–4 engineer-weeks |
| **Total** | **~13–20 engineer-weeks**, plus external lead time |

This is not a delivery date. The range can be compressed by parallel work on the web,
directory, content and legal streams, but Phase 3 depends on Phase 0/2 outcomes. Directory
curation, translations, legal review, Apple configuration, provider approvals and content
review often take longer than the code. Content/PR beyond the MVP foundation is excluded.
Re-estimate after Phase 0.

Suggested detailed-plan order:

1. Phase 0 gate plan (small, concrete: phone test, Firebase, provider/legal prerequisites,
   pricing/credit rules, Stripe/tax configuration, SEO rendering decision).
2. Phase 1 vertical slice: localization + Firebase auth + legal/consent + market selection +
   SSG/SSR public/SEO foundation + read-only price catalogue.
3. Phase 2 vertical slice: directory import/search + call-card confirm + payments/credits.
4. Phase 3 then gets its own detailed plan once the request/appointment domain and
   transcript contract are settled.
5. Phase 4 can be planned after the first supervised calls and paid purchases.

---

## 10. Definition of Done for the MVP

- A user can select locale/city, authenticate with email/Google/Apple, verify a phone, read
  legal pages, control analytics consent, create an account, and delete it.
- A user can buy a one-time call pack through Stripe, see the price/tax/credit terms, and
  see credits granted/reserved/consumed/refunded correctly; the ledger reconciles.
- A user can find a practice/specialty or request "any", complete a call card by form or AI
  assistant, and explicitly confirm it.
- The system can schedule and place robust production calls in each enabled market's
  configured call language with a market-local caller ID, respecting practice hours,
  preferences, limits and AI disclosure.
- A user can watch the call as translated text, and the system records only explicitly
  confirmed appointments with the correct details.
- Upcoming appointments and call history are visible; users are notified of important
  outcomes; transcripts are access-controlled and deletable.
- Public pages are SSR/SSG and indexable in reviewed locales; Search Console/Bing, sitemaps,
  structured data, AI-crawler access and the prompt-panel baseline are live; no private page
  is indexable.
- Purchases, tax, refunds, credit lots and expiry reconcile; successful outcomes and funnel
  conversion are measured; there is a support path and an incident/kill-switch runbook.
- Legal, privacy, tax/consumer and provider sign-off exists for the enabled market(s) and
  the real processing path.
- The docs reflect what is actually deployed, and deferred channels/markets/subscriptions
  remain explicitly out of scope.

---

## 11. Immediate next actions

1. Confirm D1–D13, including the pack facts/validity, credit/expiry rules, SEO
   rendering/URL scheme and AI-crawler/training policy.
2. Run the real-phone gate with the current caller ID and a test destination; update the
   status documents.
3. Configure Stripe test mode, products/prices, tax/receipts/refunds and a test purchase
   path; agree the credit/expiry behaviour and telephony provider on coverage/quality/legal
   grounds.
4. Start the Firebase/Apple configuration and the legal/DPIA/DPA/payment-terms workstream.
5. Verify Search Console/Bing, set the keyword/prompt baseline and inventory the initial
   public content; choose a content owner/reviewer.
6. Pick the directory source and produce a small verified seed.
7. Pick the production deployment target and single-runner topology.
8. Write the detailed Phase 0 and Phase 1 plans; then the Phase 2 directory/call-card/payment
   plan. Do not start WhatsApp/Telegram, subscriptions, additional countries or broader
   call-language support until the MVP pilot has evidence.
