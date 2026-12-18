# Insteadly MVP — Implementation Brief for Planning, Coding & Review Agents

**Audience:** the agent team that plans, implements, tests and reviews the MVP.
**Status:** starting brief and scope authority for implementation planning · 2026-12-18
**Repository:** public; read the public-repo rule in §2.3 before writing any file.
**Companions:**
[MVP product definition](README.md) ·
[high-level implementation plan](implementation-plan.md) ·
[SEO & LLM visibility](seo-and-llm-visibility.md) ·
[project README](../../README.md) ·
[PROGRESS](../../PROGRESS.md)

This brief sets the goal and the MVP. It does not prescribe every technical decision. The
team turns it into a detailed implementation plan, architecture, code, tests and reviews.
Where this brief and an older current-state document disagree, this brief and the product
definition win for the MVP; if anything remains unclear, raise it instead of guessing.

---

## 1. Detailed goal

**Goal:** ship an MVP that lets a person who cannot, should not or does not want to handle a
phone call in a clinic's language get a medical appointment request handled by an AI voice
assistant.

The complete user outcome:

1. The person discovers Insteadly through a search engine or an AI answer engine, opens a
   public page in their language, and chooses a supported country/city.
2. They create an account with email, Google or Apple, verify a phone number, and accept the
   legal/consent documents.
3. They find a doctor/practice by specialty or name, or ask for **any suitable practice**.
4. They complete a call card by form or by talking to the website assistant. The assistant
   may fill a draft; the user reviews and explicitly confirms it, including authorization to
   book for the patient and consent to the call/transcript.
5. They buy a call pack (5, 10 or 20 calls) through Stripe. The pack's size, price and
   expiry are shown before payment.
6. The system schedules the request within the practice's hours and preferences, then an AI
   calls the practice in the practice's configured language, discloses that it is an AI,
   works only from the approved card, and negotiates an appointment.
7. The user follows the call as a live translated transcript in their own language.
8. They see a structured outcome (appointment booked, callback needed, or failed/aborted with
   a reason) and, when booked, the appointment in their dashboard.
9. They can see upcoming visits and call history, manage their account, and delete their
   account/data. Support can diagnose a request with audited, minimal access.

Operationally, the MVP must be safe to run: payments and credits are correct and
reconciled, expired credits are enforced, personal/health data is protected, public pages
are discoverable and measurable, and no real clinic is called or real charge taken until the
required gates are passed.

The product is **international by design**. Country, city, timezone, phone prefix, language,
currency, legal documents, directory, pricing/validity, caller ID, data region and providers
are market configuration. The initial rollout may activate a small set of markets, but no
market, city, language, timezone or prefix may be hard-coded in the core or UI.

---

## 2. Commercial parameters and repository rules

### 2.1 Call packs (the only committed commercial numbers)

| Pack | Price | Validity | Base unit |
|---|---:|---|---|
| 5-call pack | **€3.99** | **1 month** | **5 call credits** |
| 10-call pack | **€6.99** | **3 months** | **10 call credits** |
| 20-call pack | **€12.99** | **6 months** | **20 call credits** |

- All three packs are in scope for the initial catalogue. Prices are in EUR initially.
- The pricing catalogue (pack size, price, currency, tax treatment, validity period and
  Stripe price ID) is server-owned, versioned and market-aware. It must never be hard-coded
  in the client. Changing a price or validity period must not require a new client build.
- Payment is a **one-time Stripe Checkout purchase** of a pack. No subscriptions, trials,
  coupons, affiliate credit or recurring billing are in the MVP.
- A purchase creates its own expiring **credit lot**; the number of credits, purchase time
  and expiry are recorded. Use the earliest-expiring eligible lot first. Different packs have
  different validity periods; a user can hold several lots.
- Validity starts at successful purchase and is measured in **calendar months**. Default
  technical interpretation: valid through the end of the corresponding local calendar day
  one/three/six months later, clamping to the last day of a shorter month; persist the
  resulting expiry instant in UTC and display it in the user's locale/market timezone.
  The planning team must turn that into exact deterministic rules, user-facing terms and
  tests (month-end, leap year, DST, timezone). Credits reserved before expiry remain valid
  for that scheduled call. Unused credits expire.
- Recommended credit-consumption rule (document it in the product terms): one credit is
  consumed per **connected call to one practice**; no-answer, busy, pre-connect-failed and
  system-failed attempts within the bounded retry policy do not consume a credit. A request
  for "any suitable practice" may spend one credit per connected practice, under a
  user-set maximum. Enforce hard per-call duration and retry caps.
- Prices and validity are shown before purchase, at checkout, in the account balance, and in
  the legal terms. A user must see the expiry date of each lot. Expired credits cannot be
  reserved or consumed.
- Stripe Checkout handles card data; card data must never reach Insteadly. Webhooks must be
  signature-verified and idempotent. Purchase state, credit lots, tax, receipts, refunds and
  chargebacks must be recorded and reconciled with Stripe.

### 2.2 Public-repo rule

This repository is **public**. The only commercial facts committed here are the pack
numbers in §2.1 (and the public product mechanism around them). Do **not** commit internal
pricing analysis, commercial strategy or internal financial targets anywhere in the repo,
including docs, code comments, commit messages and PR descriptions. Do not put such material
in generated docs. If analysis is needed, it belongs outside the repository. Follow this rule even in tests and example data:
use only the pack numbers above.

### 2.3 Existing commercial state

- The owner already has a Stripe account.
- The current code has a Stripe Checkout adapter for a single order price and marks one
  order paid. That is a prototype; it is **not** the call-pack entitlement model.
- There is no live-charge evidence. Use Stripe test mode; do not enable live payments until
  the payment gate and the owner's approval.
- Pricing and validity must be server data. Do not infer them from internal commercial
  assumptions; none are part of this repository.

---

## 3. MVP: required scope

The authoritative requirements, including IDs, are in the
[MVP product definition](README.md). This section is the team's build checklist.

### 3.1 Public website and discovery

- Public, responsive, accessible, localized site with the requested locales and room for
  more; language switcher; RTL support; locale-aware dates, times, phone formats and prices.
- Country/city selection backed by a market model. Only enabled markets can be ordered.
- Firebase Auth: email/password, Google, Apple; phone verification before calling.
- Legal notice/imprint where required, privacy policy, terms, cookie policy, pricing/credit/
  expiry/refund terms, consent manager; analytics must respect consent.
- Public score/SEO/LLM foundation: server-rendered or statically generated public pages with
  content in the initial HTML, canonical localized URLs, hreflang/x-default, per-locale
  sitemaps, robots, metadata, truthful structured data, Search Console/Bing verification,
  crawler policy and a baseline for search/LLM visibility. Authenticated/private pages must
  be noindex.
- Public content set: home, how it works, pricing (incl. validity), markets/specialties,
  safety/limitations, help, about/trust, legal. Use reviewed locales only; do not index thin
  or unreviewed translations.
- Public pricing page driven by the same server catalogue as checkout.

### 3.2 Identity and accounts

- Firebase ID token verification/exchange in the Go API; map Firebase UID to internal user;
  retain the existing application session/owner-scoping model if that is the chosen design.
- Server-side enforcement of phone verification. Do not trust a client-asserted flag.
- Account area, logout, deletion, data export. Legal/consent versions recorded.
- No production password storage after the Firebase migration; keep legacy cookie/dev paths
  only where needed for tests.

### 3.3 Directory, search and call card

- Curated, licensed, provenance-tracked directory data for each initial market; practices,
  doctors, specialties, addresses, phones, languages and opening hours.
- Search by specialty/name/location; a clear "any suitable practice" path; no implied
  real-time availability.
- Call-card model and UI: requester/patient, reason, preferences, exclusions, notes,
  language, authorization, consent. Form and conversational AI filling; user must confirm.
- The website assistant returns a validated draft, not a submitted request. Validate
  structured output, rate-limit, handle emergencies and medical-advice limits, and never
  log sensitive free text into analytics.

### 3.4 Pricing, payments and credits

- Server-side price catalogue + public pricing page; Stripe Checkout; signed, idempotent
  webhooks; credit lots with expiry; append-only ledger; balance; reservation, consumption,
  release, expiry, refund and adjustment entries; item/request/call linkage.
- User-visible pack validity and lot expiry. Expired credits cannot be used. Earliest-expiring
  lot first. Purchases/reservations/consumption/expiry/refunds are reconcilable with Stripe.
- Tax, receipts/invoices, refunds/chargebacks, consumer terms and credit-expiry terms.
- Replace the old per-order payment gate with credit entitlement. The old `Order.MarkPaid`
  path must not gate credit purchases; payment, credit and call state stay separate.
- Admin/pilot credit grants and a support path for purchase/credit issues.
- No bare `charge` API on card data; Stripe Checkout/webhooks only.

### 3.5 Calls, transcripts and outcomes

- Use the existing Go call engine (telephony, STT/TTS, dialogue, runner, scheduler).
  Parameterize the call brief/policy/voice/formats by the market/practice language. Do not
  hard-code a language or market.
- Per-practice opening hours, user preferences, quiet hours, retry/backoff, contact limits,
  multi-candidate sequential orchestration, one active call per request, bounded attempts,
  idempotency, duration caps and a kill switch.
- Production telephony path, local caller ID, current webhook/public URL, signature
  verification, provider selection and operational runbook.
- Call the practice in the configured language; AI disclosure; use only card facts; no
  medical advice; emergency handling; treat receptionist speech as data, not instructions.
- Structured outcomes and an appointment resource; record a booking only after explicit
  confirmation. A failure is never represented as a booking.
- Final utterances from both sides stream as text to the owner; translation is asynchronous
  and does not block the call; original + translated text; eligibility/retention enforced;
  audio recording off by default. Do not expose model reasoning/tool internals.
- Preserve the design seam for the next iteration: the agent may need to ask the user a
  question during a call, via the website dialog or a future WhatsApp/Telegram channel. Do
  not build those channels now.

### 3.6 Dashboard, notifications and operations

- Dashboard: requests, upcoming appointments, call history/outcomes, transcripts, credits,
  payment/expiry details.
- Transactional email + in-app notifications for call outcomes and credit expiry where
  useful; no WhatsApp/SMS in the MVP.
- Minimal support/admin read path with audit for call/transcript/credit issues.
- EU/active-market-appropriate deployment, Postgres, migrations, backups/restore, secrets,
  structured logs/metrics/alerts, rate limits, call/credit caps, abuse controls,
  retention/deletion/export, kill switch and incident runbook.
- Accessibility, mobile, RTL, Core Web Vitals, error/empty states, end-to-end smoke tests.

### 3.7 Market and language readiness

- Market configuration: country, city, timezone, phone country code, call language(s),
  currency, legal-document versions, directory source, pricing catalogue, data region,
  payment/tax setup, enabled status.
- A market is enabled only when directory coverage, call languages/voices, legal/consent
  package, local caller ID, data-residency decision, payment/tax setup and content-locale
  review are approved.
- UI locale is independent of call language. A user reads in one language and the practice
  is called in another; live translation bridges them.
- The requested locale list is a seed; adding a locale must not require a code fork. Only
  reviewed locales/markets are indexable.
- Initial locale/variant questions (e.g. codes `ch`/`sw` and pt/sr/zh/ar variants) remain
  product-owner decisions; do not invent answers.

### 3.8 Explicitly out of MVP

WhatsApp/Telegram interfaces and mid-call question/resume flow; additional markets/call
languages beyond the initial enabled set; recurring subscriptions/trials/coupons/affiliate
programme; large-scale programmatic SEO/content farms; paid AI placements/link buying;
inbound calls/callback handling; real-time clinic availability; human takeover; native
mobile apps; clinic portal; medical records/insurance; self-service rescheduling with
clinics; audio recording; and internal commercial analysis in the repo.

---

## 4. Technical starting points and constraints

These are constraints and starting facts, not a detailed architecture. The planning team
owns the detailed design.

- **Do not rewrite the core.** Use the existing Go modular monolith / hexagon, ports,
  adapters, runner, scheduler, storage, telephony and speech/dialogue contracts. Add the
  product modules around it. Preserve the dependency law.
- **Gateway/API:** the existing Go HTTP API; Postgres is the system of record. Firebase is
  for Auth/Analytics, not the application database.
- **Web:** the current React + TypeScript + Vite SPA is a prototype and can remain the
  authenticated app. Public SEO/LLM pages must be SSR/SSG with content in initial HTML;
  recommended MVP shape is a statically generated public content layer plus the existing
  SPA on the same origin. The team decides the exact technical plan before Phase 1.
- **Identity:** Firebase Auth for the stated methods; verify ID tokens server-side and
  exchange/validate for the application session. Apple setup is an external dependency.
- **Payments:** Stripe Checkout + signed webhooks; no card data; server-side price/validity
  catalogue; expiring credit lots. Do not add subscriptions.
- **Telephony/speech:** Twilio and Telnyx adapters and Giggy/DeepSeek/OpenAI adapters exist.
  Provider selection, local caller ID and real-phone validation are Phase 0 gates. Do not
  assume a provider is production-ready because an adapter exists.
- **Providers and data:** health data is sensitive. Do not send it to unapproved AI
  providers or markets. Minimize data; audio recording off by default; no secrets in git.
- **Current status is not live proof.** README/PROGRESS contain current-state and some
  conflicting telephony statements. Verify before relying on a capability. No real clinic
  call has been evidenced.
- **No live operation during build:** use fake providers, Stripe test mode, emulators and
  test data. Real calls/charges require explicit owner approval and the relevant gates.
- **Repository safety:** never commit credentials, service-account files, real PII or health
  data. The `.firebase` snippet is browser/client configuration, not server Admin
  credentials; server credentials go in the deployment secret store.

---

## 5. Phased delivery and gates

Use the [implementation plan](implementation-plan.md) for the full breakdown. The team
must write its own detailed plan (architecture, tasks, tests, estimates/risks and review
checkpoints) before implementing each phase. Summary:

| Phase | Objective | Exit gate (summary) |
|---|---|---|
| 0 | Prove and unblock: real-phone gate, legal/provider decisions, Firebase/Apple, directory source, deployment, pricing/credit rules, SEO rendering decision | Real-phone call passes; legal/provider path clear; Stripe test mode configured; directory sample; rendering/URL/prompt baseline |
| 1 | Public foundation: SSR/SSG public content, i18n, auth/phone verification, legal/consent, analytics, pricing catalogue/page, SEO/LLM foundations | Site/auth/legal/pricing page live; SSR/initial HTML, Search Console/Bing, sitemaps/structured data/crawler policy; tests |
| 2 | Directory, call card, payments and credits | Search/card confirm; Stripe test purchase; expiring credit lots; pricing/terms match checkout; tax/refund paths tested |
| 3 | Calls, appointments and live translated transcript | Controlled test call, partner-clinic supervised call after legal gate; transcript live; outcome/appointment; credit reserve/consume/release/expiry |
| 4 | Pilot readiness | Live payment after test gates; security/retention/export/deletion; backups/runbooks; SEO/LLM measurement; support; sign-off |

**Required gates:** real-phone validation; legal/privacy/provider clearance; directory
readiness; test-mode and then live payment/refund/tax verification; end-to-end journey;
security/deletion/backup/support. Do not fake or bypass a gate. Report blockers precisely.

---

## 6. Agent-team deliverables

The team works as planning → implementation → tests → review, and should produce:

1. **A detailed technical plan per phase.** Architecture decisions, data models, API
   contracts, migrations, UI routes, security/privacy implications, task breakdown,
   test plan, risks and explicit open questions.
2. **Implementation** in small reviewable changes, following existing patterns; backward
   compatibility or a documented migration; no parallel competing systems.
3. **Tests** at the appropriate layers, including unit, integration with fakes,
   contract/behavior tests, authorization/idempotency/expiry tests and browser E2E for the
   main journeys. Keep live-provider tests explicitly gated.
4. **Review** against the acceptance criteria and security checklist; capture decisions,
   evidence and residual risks in the repo docs (without internal commercial analysis).
5. **Documentation updates:** README/PROGRESS/API/architecture/runbooks as relevant;
   requirement traceability; known limitations and gate status.
6. **Code review artifacts**: clear PR summaries, migration notes, test evidence and
   rollback/operational notes.

Do not implement a feature that is outside the MVP without owner approval. Do not make
legal/medical decisions; flag them. Do not assume missing credentials or infrastructure
exist.

---

## 7. Definition of Done for the MVP

- A user can choose locale/market, authenticate with email/Google/Apple, verify a phone,
  read legal pages, control analytics consent, create an account and request deletion.
- A user can find a practice/specialty or request "any", complete and confirm a call card by
  form or assistant, with authorization and consent.
- A user can buy a pack in Stripe (test and later live after gates), see price/validity and
  receive expiring credits; credits are reserved/consumed/released/expired correctly and
  reconcile with Stripe and the ledger. Prices/validity are server-driven.
- Calls are placed through production telephony in the configured call language, respecting
  hours, preferences, limits, AI disclosure and safety rules. A real-phone gate has been
  demonstrated. No real clinic is called before legal clearance.
- A user can follow a live translated transcript; only explicitly confirmed appointments are
  recorded; outcomes and failure states are accurate.
- Upcoming appointments, call history, outcomes, transcripts, credits/expiry and account
  management are visible. Users are notified of important events.
- Public pages are SSR/SSG, indexable in reviewed locales, search/AI-crawler accessible and
  instrumented (Search Console/Bing, sitemaps, structured data, prompt baseline); private
  pages are noindex. Search/LLM visibility is measured, not guaranteed.
- Security/privacy/retention/export/deletion, backups/restore, abuse controls, support access
  and incident/kill-switch runbooks are exercised.
- Legal, privacy, tax/consumer and provider sign-off exists for the enabled market(s).
- The repo contains only the confirmed pack numbers for commercial data and no internal
  commercial analysis.
- Documentation reflects what is actually deployed.

---

## 8. Testing and review requirements

- Follow the repository's existing test conventions and verification commands. Before
  claiming completion, run the narrowest relevant test, then the project lint/typecheck/
  build/test as documented in [README](../../README.md). Report exact commands and observed
  results.
- Use fake providers for the normal suite. Use Stripe test mode, Firebase emulators where
  supported, and test data. Do not put live credentials in CI.
- Test at least:
  - authorization/ownership on every new resource; no IDOR;
  - Stripe webhook signatures, replay/idempotency, purchase grant exactly once, refunds;
  - credit lots: grant, reserve, consume, release, expiry, refund, adjustments, earliest-
    expiring-first, month-end/leap/DST/timezone cases, expired/declined reservation,
    reservation-before-expiry;
  - market/locale config, no hard-coded city/language/price/pack;
  - Firebase token/phone verification server-side and owner scoping;
  - call outcomes (booked only after confirmation), scheduler windows/limits/retries,
    multi-candidate sequencing, one active call, kill switch;
  - transcript ordering/translation delay/failure, access control, retention/deletion;
  - SEO outputs: initial HTML content, canonical/hreflang, sitemap/robots, JSON-LD,
    noindex of private pages, no sensitive data in analytics/URLs;
  - accessibility/RTL/mobile and error states;
  - payment/tax/refund/expiry reconciliation and support-runbook exercise.
- Review criteria: architecture fit, security/privacy, correctness, maintainability, tests,
  migrations, docs, public-repo hygiene and requirement traceability. Reviewers should
  block on unresolved gate failures, sensitive data leaks or scope that contradicts this
  brief.

---

## 9. Open decisions and escalation

Decisions D1–D13 are in the [product definition](README.md#9-decisions-needed-before-detailed-planning).
The team must not silently resolve them. In particular:

- the initial market(s) and reviewed locale set (none is hard-coded in this repo);
- locale codes/variants (`ch`, `sw`, pt/sr/zh/ar variants);
- the exact expiry day-boundary/timezone semantics and terms (the default is defined in §2);
- credit-consumption/retry edge cases and the "any" request cap;
- directory sources/licensing, Apple account, telephony provider and production deployment
  region;
- legal/tax/medical review and content translations;
- any ambiguity in current docs or code.

Escalate blockers early. Do not substitute mocks for a blocked real gate without saying so.
Do not ask for or commit internal commercial analysis. The pack facts in §2.1 are the
commercial contract for the MVP; any change to them is a product-owner decision.

---

## 10. Recommended reading order and first steps

1. Read this brief.
2. Read the [MVP product definition](README.md) and [implementation plan](implementation-plan.md).
3. Read the [SEO & LLM visibility plan](seo-and-llm-visibility.md).
4. Read the [project README](../../README.md), [PROGRESS](../../PROGRESS.md), current
   [architecture](../../docs/architecture.md) and [API](../../docs/api.md) documents, and
   inspect the relevant code/tests. The current-state documents describe the prototype;
   some statements may be stale — verify.
5. Check the current branch and working tree; do not touch untracked user files.
6. Write the detailed plan for Phase 0/1 (or the requested phase), including architecture,
   data/API/UI contracts, tests, risks and open decisions.
7. Implement in reviewable increments. Keep credentials and personal/health data out of
   the repo, use test modes, and report exact verification evidence.

The public repo must remain safe to publish. When in doubt, omit internal commercial
analysis and ask the product owner.
