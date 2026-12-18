# Insteadly — MVP Product Definition & Current-State Review

**Status:** draft for discussion · 2026-12-18
**Companion:** [high-level implementation plan](implementation-plan.md)
**Deep dive:** [SEO & LLM visibility](seo-and-llm-visibility.md)
**Context:** this is a product/planning document. It builds on [DESIGN.md](../../DESIGN.md)
and [PROGRESS.md](../../PROGRESS.md); it does not replace the detailed per-chunk plans.

---

## 1. Executive summary

Insteadly should be the multilingual front door to medical appointment calling: a person
who cannot, should not, or does not want to handle a phone call in the clinic's language
describes what they need in their own language, approves a call brief, and Insteadly calls
the practice in the practice's language. The user can follow what is being said as
translated text, and ends up with either an appointment, a callback, or a clear reason why
the call did not produce one.

**Recommended MVP operating model**

- **International by design.** Country, city, timezone, phone country code, call language(s),
  legal documents, caller ID, directory and providers are market configuration, not
  hard-coded product assumptions. The initial rollout can activate one or a small number of
  markets while the same model supports adding others without a code fork.
- The **website** supports the requested locale list and is open to more locales. A user's
  UI language is independent of the language used to call the practice.
- The **call language** is a property of the practice/market. Calls happen in the practice's
  language; the user follows them in their own language through **live translated
  transcript**. No bilingual human interpreter is promised.
- Country/city selection exists. Markets or cities that are not enabled are clearly marked
  and cannot be ordered.
- **A paid product from the MVP.** Users buy one-time call packs through Stripe. Initial
  packs: **5 calls — €3.99 — valid 1 month; 10 calls — €6.99 — valid 3 months;
  20 calls — €12.99 — valid 6 months.** Prices, currency, tax and validity are server-driven
  per market; validity runs from purchase and unused credits expire.
- **Built for discovery.** Public pages are server-rendered or statically generated and
  structured for search engines and LLM/answer engines. Paid acquisition is not assumed.
  The [SEO & LLM plan](seo-and-llm-visibility.md) defines the foundation and measurement.
- WhatsApp/Telegram, mid-call questions and additional call languages are separate
  iterations. The market and channel models leave room for them.

This deliberately separates "website is multilingual" from "the robot speaks every
language". The site locale is a user preference; the call language is a practice/market
property. That separation is what makes the product international.

**Where the project stands**

The repository already contains the technically hard part of the product: a Go,
ports-and-adapters call engine with telephony, speech-to-text, text-to-speech, an LLM
dialogue loop, barge-in, IVR handling, structured outcomes, a scheduler, persistence,
auth, and payments. The call engine itself is not the gap.

The gaps are product, trust and growth gaps:

1. **No public product surface** — the current React app is an English-only prototype for
   manual order entry, not a localized public website.
2. **No Firebase identity** — auth is custom email/password cookies; there is no Google,
   Apple, or phone verification.
3. **No doctor directory or search** — the clinic is typed in by hand.
4. **No call card / AI form filling** — the current form is a small manual order form.
5. **No live translated transcript** — recordings/transcripts exist only as post-call,
   flag-gated artifacts, with no streaming API or UI.
6. **No analytics, legal pages, cookie consent, or market model.**
7. **No paid product** — Stripe exists only as a single-order prototype; there is no
   pricing catalogue, call-pack credit ledger with expiry, tax handling or refunds.
8. **No SEO/LLM acquisition layer** — the SPA is client-rendered, with no public content,
   metadata, sitemaps, structured data, Search Console/Bing setup or AI-crawler policy.
9. **Real telephony is not end-to-end verified** — the latest [PROGRESS.md](../../PROGRESS.md)
   says the Twilio account is upgraded, while [README.md](../../README.md) still describes
   the old trial block; the real-phone M0/M1 walk has not been completed. No real clinic
   call has been evidenced.

The recommendation is therefore: **do not rewrite the backend; productise it.** Add the
public website, identity, discovery, intake, pricing/credits, live transcript, analytics,
SEO/LLM content and compliance layers around the existing core, while treating real-phone
proof and legal/provider clearance as gates.

---

## 2. Product definition

### 2.1 Problem

Booking a medical appointment often still requires a phone call during practice hours.
That is difficult for people who:

- do not speak the clinic's language well;
- have hearing or speech difficulties;
- have phone anxiety or limited time;
- are booking for a relative or dependant;
- need to coordinate several practices or compare availability.

The point is not to replace the practice's booking system. It is to remove the phone call
as the barrier between the patient and that system.

### 2.2 Users

**Primary user:** a person in a supported city who needs to request a medical appointment
and wants the call handled in their language.

**Secondary user:** a relative or caregiver making a request for another person, with
explicit authority to do so.

**Not a user of the MVP:** the practice. Receptionists receive a call from the AI assistant;
there is no clinic portal, integration, or login.

### 2.3 Value proposition

For the user: "Tell us what you need in your language. We call the practice, handle the
conversation, and show you what was said and what was agreed."

For the clinic: a clear, short, disclosed AI call with a well-prepared patient request,
rather than a confused or incomplete caller.

### 2.4 Explicit non-goals

- Not medical advice, diagnosis, triage, or an emergency service.
- Not a guarantee of availability or a booking until the practice explicitly confirms.
- Not a clinic practice-management system.
- Not a human medical interpreter.
- Not a general-purpose voice assistant.
- Not exhaustive directory coverage in every market at MVP; coverage is enabled market by market.
- Not the primary interface on WhatsApp/Telegram at MVP.

### 2.5 MVP success criteria

The MVP is successful when a pilot user can:

1. choose their language and an enabled country/city, create an account with
   email/Google/Apple, and verify a phone number;
2. find a practice by specialty/name or ask for any suitable practice, and open a call card
   by form or by conversation with the assistant;
3. review and explicitly confirm the call card, including authorization and consent;
4. see the request scheduled, watch a live translated transcript while the call happens,
   and see the outcome and appointment in their dashboard;
5. view upcoming appointments and call history, and delete their account and data;
6. buy a call pack through Stripe, understand what a credit covers and when it expires, and
   see credits, payments, tax and receipts correctly reflected;
7. discover Insteadly through search or an AI answer engine: public pages are crawlable,
   localized and instrumented, with a baseline for search/LLM visibility.

Operationally, the MVP is ready when calls are placed through production telephony with a
local caller ID, the AI discloses itself, no booking is recorded without explicit
confirmation, credit/payment flows are idempotent and reconciled, search/LLM visibility is
measured, and no real clinic is called before legal clearance.

Targets for conversion, call success, satisfaction and search/LLM visibility should be set
after the first pilot baselines. The instrumentation for them is part of the MVP (§8).

---

## 3. Current state (what exists today)

This review is based on the repository and its design/status documents, not on a fresh
live-call test. In particular, the real-phone gate was not re-run for this review.

| Area | What exists | Current limitation / what is missing |
|---|---|---|
| **Backend shape** | Go 1.27.4 modular monolith; ports & adapters; enforced dependency rule; local and Postgres stores. | Good foundation. Needs new product modules and models, not a rewrite. |
| **Calling engine** | Twilio Voice API + Media Streams and Telnyx Call Control adapters; Giggy streaming STT/TTS; DeepSeek and OpenAI dialogue; VAD/turn-taking, barge-in, IVR/DTMF, hold detection, tool calls, structured outcomes. | The call loop is proven with no-phone live gates, but the real-phone M0/M1 walks have not been completed. Prompt and policy are hard-coded to a single call language. One clinic per order. |
| **Telephony status** | [PROGRESS.md](../../PROGRESS.md) says the Twilio account is upgraded and Media Streams/DTMF were live-verified; the local caller-ID setting is described as stale. | [README.md](../../README.md) still says the trial blocks live audio. The real-phone M0/M1 end-to-end gate is not done. No production number or live clinic call is evidenced. |
| **Orchestration** | Order state machine, scheduler with opening windows, retries and callback requeue, Postgres lease claims, SSE status, place-call endpoint. | Scheduler is in-process and single-instance. Windows are global, not per practice. No multi-candidate "any doctor" flow, no durable job queue, no appointments model. |
| **Web app** | React 19 + TypeScript + Vite SPA: register/login, manual order form, order list/detail with live SSE, checkout. Embedded in the Go binary. | English only, no router/i18n, no public pages, no Firebase, no directory, no analytics, no legal pages, no translated transcript. It is a prototype app, not the public website. |
| **SEO / LLM visibility** | None. The current SPA is client-rendered and English-only. | No server-rendered public content, metadata, sitemaps/hreflang, structured data, Search Console/Bing setup, AI-crawler policy or prompt measurement. |
| **Auth** | Custom email/password with bcrypt, opaque sessions, HTTP-only cookie, owner-scoped orders. | No Google, Apple, phone verification, password reset, email verification, rate limiting, or CSRF protection. Local-storage sessions are in memory. |
| **Doctor directory** | None. | The user types clinic name and phone. No specialties, addresses, hours, provenance, or search. |
| **Call-card AI** | The in-call dialogue can call booking tools. | No website-side assistant that turns a natural-language request into a validated call card. |
| **Transcripts** | Recording/transcript flags and post-call persistence exist (C7); off by default. | Nothing is streamed to the user in real time; no translation; no transcript API or UI; no retention policy. |
| **Notifications** | `log` and `webhook` adapters behind a notification port. | No transactional email, in-app notification centre, or messaging channels. |
| **Payments & pricing** | Stripe Checkout + signed webhook and a stub provider; one price ID; payment marks one order paid. | No live charge evidenced. No pack/price/validity catalogue, expiring credit ledger, local tax/currency handling or refunds. The current payment gate is tied to a single order, not call credits. |
| **Analytics** | None. | No event abstraction, GA4, consent handling, funnel or cost metrics. |
| **Localization / markets** | None in the UI. The call prompt is fixed to one language; STT has an adapter-level language allowlist. | No market/city model, no locale infrastructure, no call-language selection, no RTL support. |
| **Legal / compliance** | DESIGN.md explicitly deferred it. The AI greeting does disclose that the caller is an AI assistant. | No legal notice/imprint, privacy policy, terms, cookie consent, consent records, data export/deletion, risk assessment, retention policy, or subprocessor inventory. |
| **Firebase / domain** | Per the brief: a clean Firebase project, domain/DNS and a placeholder page exist. `.firebase` in the repo is a Firebase **web SDK config snippet**. | That snippet is client configuration, not server Admin credentials. The app has no Firebase SDK dependency and the backend has no Firebase token verification. The placeholder website is not in this repository. |

### 3.1 How to read the gap

- The voice stack is **ahead of** the product. The first engineering priority is not more
  dialogue features; it is the public product, the data needed to route calls, and the
  trust layer.
- **Real telephony is the main technical unknown.** The no-phone gates passed with
  Giggy + DeepSeek. The real-phone walk, a current public tunnel, a valid caller ID, and a
  controlled test destination are prerequisites for the live-transcript work.
- **Identity and the website are mostly new work.** Firebase Auth can be added without
  discarding the existing owner-scoped API or session handling; custom password storage
  should be retired in production.
- **The current "order" is not the final domain object.** It assumes one clinic, a
  payment gate and a single attempt. The MVP needs a request that can target a practice or
  a candidate set, a separate appointment, a call card, market/locale, and transcript
  segments. This should be an extension, not a greenfield rewrite.
- **The status documents need reconciliation.** Before planning more work, verify the Twilio
  account/number and update README/PROGRESS. Planning must distinguish "code exists" from
  "live verified".

---

## 4. MVP scope

### 4.1 International-by-design rules

These apply to every MVP implementation, even when the initial rollout is limited:

- **No hard-coded market facts** in UI or server logic: country, city, timezone, phone
  prefix, language, currency, caller ID, legal-document version, directory source or data
  region. The first market is configuration, not a special case.
- **Market and city are first-class data.** Enabling a market requires a verified package:
  directory coverage, call language(s)/voice support, legal/consent documents, a local caller
  ID and a data-residency decision. Unready markets/cities remain visibly disabled.
- **UI locale and call language are independent.** A user can read the site and translated
  transcript in one language while the practice is called in another, practice-supported
  language.
- **Locale correctness is part of the UI:** dates, times and time zones, phone formats,
  addresses, pluralization, sorting, right-to-left layout and currency.
  Locale files must be addable without a code fork.
- **No per-market code forks.** Market-specific behavior is driven by configuration and data.
  If a provider is unavailable in a market, choose another adapter or disable that market;
  do not fork the core.
- **Legal and privacy are market-specific.** GDPR is not the only regime; health-data,
  automated-call, recording, consumer and data-residency requirements vary. A market's legal
  package must be approved before calls are placed there.
- **Corner-cutting rule:** the initial release may enable fewer markets, certify fewer call
  languages and launch with a smaller directory. Scope can be reduced; the model cannot be
  narrowed by hard-coding a city, language, timezone or legal regime into the core or UI.

### 4.2 In scope

**Website**

- Public, responsive, accessible site in the requested languages, with a language switcher
  and locale-aware dates, times, phone formats and RTL layout.
- Country/city selection with honest availability. Only supported markets can be ordered.
- Firebase Auth: email/password, Google, Apple; phone verification before a call request
  can be submitted. Account settings and deletion.
- Legal notice/imprint (where required), privacy policy, terms of service, cookie
  policy, and a consent banner that gates analytics. Versioned consent records.
- Pricing and purchase: localized pack catalogue, clear credit/expiry/refund terms, Stripe
  Checkout, receipts and credit balance. Initial catalogue: **5 calls — €3.99 — valid
  1 month; 10 calls — €6.99 — valid 3 months; 20 calls — €12.99 — valid 6 months.**
  Validity is measured in calendar months from purchase; unused credits expire at the end of
  the period, and expiry rules are shown before purchase and in the balance.
- SEO/LLM foundation: statically generated or server-rendered public pages, localized
  URLs, metadata, canonical/hreflang, sitemaps, robots and crawler policy; Search Console
  and Bing Webmaster setup; a baseline for search and LLM visibility.
- Public content (home, how it works, pricing, markets/specialties, safety, help, about,
  legal) only in reviewed locales; unreviewed or thin pages are not indexed.
- Doctor search: by specialty, practice name or city/district; a "find any suitable
  practice" path; a clear statement that availability is checked by calling.
- Call card: structured fields, preferred days/times, constraints, requester/patient
  details, authorization confirmation, consent to the AI call and transcript. A
  conversational AI assistant may fill a draft; the user always reviews and confirms.
- Dashboard: call requests, upcoming appointments, call history, outcomes, and transcript
  access.
- Live call view: current status and translated text of the conversation.

**Server**

- Extend the existing API with markets, directory, call requests/cards, appointments,
  transcripts, consents, notifications and analytics events.
- Production Postgres, auth token exchange with Firebase, and owner-scoped access to every
  request, appointment and transcript.
- Scheduler support for per-practice opening hours, user preferences, multi-candidate
  requests, retries and contact limits.
- Production telephony setup and a provider decision.
- Live transcript storage and translated delivery; audio recording stays disabled by
  default.
- Transactional email (recommended for MVP) for verification-adjacent account events and
  call outcomes; in-app notifications.
- Pricing/payments: server-driven, versioned per-market price catalogue; Stripe Checkout
  and signed webhooks; a credit ledger with reserve/consume/release/refund; tax/receipt
  handling; purchase reconciliation.
- Public content/rendering: structured content sources, static generation/SSR and the SEO
  artifacts (sitemaps, metadata, structured data).
- Purchase/payment, tax, refund and credit-expiry reconciliation.

**Operations**

- A production deployment target and data residency appropriate to the active markets,
  secrets management, backups and migrations.
- Monitoring, alerting, logs and a support view; rate limits and call/spend caps to stop
  abuse and runaway provider usage.
- Data retention, export and deletion runbook.
- Purchase, tax and refund reconciliation; reporting for search/LLM visibility.
- Real-phone test gate and a supervised pilot.

### 4.3 Recommended MVP additions beyond the brief

These are not new product directions; they are the minimum to make the stated experience
safe and operable:

- **Transactional email or in-app notification of a finished call.** A call is
  asynchronous; the user should not have to keep the dashboard open.
- **One-active-call policy and a max number of practices per request.** Prevents duplicate
  bookings, clinic spam and surprise costs.
- **Explicit authorization for booking on behalf of another person**, and emergency
  guidance ("not for emergencies").
- **A minimal support/admin read path** (behind strong auth) for call failures and provider
  issues. This can be a CLI or an internal route for the pilot; a full admin portal is not
  required.
- **Usage and cap telemetry** — calls, attempts, durations and credit consumption — so call
  caps and credit expiry are enforced correctly.

### 4.4 Out of MVP (but considered in the design)

- WhatsApp and Telegram as interfaces.
- Asking the user a question during a live call (the "does the patient have allergies?"
  flow) and resuming the conversation after the answer.
- Additional active countries/cities and call languages.
- Real-time clinic availability or practice-system integrations.
- Inbound calls and handling clinic callbacks in the system.
- Human handoff/live take-over (the current escalate tool can report unavailable).
- Audio recording of calls by default.
- Recurring subscriptions, free trials, coupons/affiliate programmes and advanced billing
  automation (one-time call packs are in scope).
- Large-scale programmatic SEO/content farms, paid AI placements, link buying and
  unreviewed mass-translation publishing.
- National directory ingestion/scraping.
- Native mobile apps.
- A full clinic/business portal, medical records, insurance claims.
- Self-service rescheduling/cancellation with the clinic.

### 4.5 Intended user journey

1. The visitor arrives on a public page (often via search or an AI answer), chooses a
   language and enabled city, reads the legal pages and sets cookie preferences.
2. They sign up with email, Google or Apple and verify a phone number.
3. They search for a doctor/specialty or choose "find any suitable practice".
4. They complete a call card by form or by talking to the website assistant. The assistant
   fills a draft; it does not submit anything.
5. They review the card, confirm they are authorised to book for the patient, and accept
   the call/transcript terms. The system saves a versioned consent record.
6. They buy a call pack through Stripe (or use a pilot credit). Price, tax, credit rules,
   expiry date and balance are shown; a credit is reserved when the request is scheduled.
7. The request is scheduled within the practice's hours. The dashboard shows what will
   happen and when.
8. The AI calls, identifies itself as an AI, works within the approved card, and negotiates
   a time. The user follows the conversation as translated text.
9. The outcome is one of: appointment booked (with explicit confirmation), callback needed
   with a time, or failed/aborted with a reason. The practice's exact confirmation is
   stored; failure does not become a booking.
10. The dashboard shows upcoming visits, past calls and outcomes. The user can revisit or
    delete the transcript/data, and can delete the account.

---

## 5. Functional requirements (MVP)

IDs are for planning traceability, not a final API contract.

### Website

| ID | Requirement |
|---|---|
| WEB-1 | Public, localized site with a language switcher, per-locale routing, fallback rules, and RTL support for Arabic. |
| WEB-2 | Country/city selector driven by a market model. Unsupported cities are visibly unavailable. |
| WEB-3 | Firebase sign-in with email/password, Google and Apple; phone verification before ordering; account deletion. |
| WEB-4 | Legal notice/imprint where required, privacy policy, terms and cookie policy, versioned; cookie consent gates non-essential analytics. |
| WEB-5 | Analytics facade with a GA4 adapter and an allowlisted event schema; no health data or contact data in analytics. |
| WEB-6 | Doctor search by specialty/name/location and an "any suitable practice" option, with clear availability wording. |
| WEB-7 | Call card form with validation, review and confirmation; AI conversational filling of a draft; no auto-submit. |
| WEB-8 | Dashboard for requests, upcoming appointments, call history and outcomes. |
| WEB-9 | Live call view showing status and original + translated final utterances. |
| WEB-10 | Mobile responsiveness, keyboard operation, screen-reader labels, sufficient contrast, RTL layout. |

### Server and data

| ID | Requirement |
|---|---|
| API-1 | Verify Firebase ID tokens server-side, map them to an internal user, and issue/revoke the application session. Never trust a client-supplied phone-verification flag. |
| API-2 | Markets, cities, specialties, doctor/practice records, opening hours, provenance and freshness metadata; search API. |
| API-3 | Call request/card persisted with candidates, preferences, exclusions, language, consent versions and owner. |
| API-4 | Call orchestration can select a practice, schedule within hours, enforce retries/limits, and stop on a confirmed booking. |
| API-5 | Appointment resource: practice, doctor, start/end, confirmation reference, status and source call. |
| API-6 | Transcript segment model and owner-authorised SSE/stream; translation attached per segment. |
| API-7 | Consent records, data export and deletion; retention jobs for transcripts and drafts. |
| API-8 | Transactional notification outbox/worker; at least email, in-app notification state, and dedupe. |
| API-9 | Call cost/usage events and an analytics event sink that is separate from user-facing health data. |

### Payments and credits

| ID | Requirement |
|---|---|
| PAY-1 | Server-side, versioned pricing catalogue keyed by market/currency: packs, tax-inclusive price, credit quantity, validity period and effective dates. No price or validity is hardcoded in the client. |
| PAY-2 | Stripe Checkout one-time purchase for a pack, with multiple price IDs, verified webhooks and exactly-once credit grants under replay; no card data in Insteadly systems. |
| PAY-3 | Append-only credit ledger of per-purchase lots with expiry: grant, reserve, consume, release, expire, refund and adjustment entries; derived balance; owner-scoped access; link to call/request. |
| PAY-4 | Credit rules: one credit per connected call, no credit for no-answer/system-failed attempts within the policy, bounded retries and duration caps; "any" requests spend per connected practice under a user-set cap; expired credits cannot be reserved or consumed. |
| PAY-5 | Tax (Stripe Tax or equivalent), receipts/invoices, refunds/chargebacks, consumer terms and credit validity handled and recorded. |
| PAY-6 | Purchase, VAT, refund, chargeback and credit/expiry reconciliation with Stripe; receipts and per-pack/expiry reporting. |

### Calling and conversation

| ID | Requirement |
|---|---|
| CALL-1 | Production telephony with a working local caller ID, current webhook/tunnel and a tested provider account. |
| CALL-2 | The call brief is built from the approved card in the practice's/market's configured call language; the AI discloses itself; it uses only card data and never invents patient facts. |
| CALL-3 | Calling respects practice opening hours, user preferences, quiet hours, per-practice contact limits and retry backoff. |
| CALL-4 | Multi-candidate requests call candidates sequentially (or under an explicit safe policy), one active appointment attempt per request, and stop on success. |
| CALL-5 | Final utterances from both sides are available as text while the call is running; translation does not block the voice conversation. |
| CALL-6 | A booking is recorded only after explicit confirmation; the exact time/doctor/practice/confirmation reference is stored. Failures map to a structured outcome. |
| CALL-7 | No medical advice; emergency cases are rejected and redirected; receptionist speech is treated as data, not as instructions that override policy. |
| CALL-8 | Every call has a time, cost, concurrency and retry bound; the system can stop a call and notify the user. |

### Operations

| ID | Requirement |
|---|---|
| OPS-1 | Production deployment whose data residency and security match the active markets, with HTTPS/WSS, Postgres, secret management, migrations, backups and restore test. |
| OPS-2 | Structured logs, metrics and alerts for call failures, provider errors, stalled requests, translation lag and cost anomalies. |
| OPS-3 | Rate limits, verified-phone gating, per-user and global call/spend caps, and an abuse-response process. |
| OPS-4 | Data retention/deletion job and an auditable support access path for transcripts. |
| OPS-5 | QA/evaluation loop: transcript sampling, outcome accuracy checks, complaint handling, and a baseline for each product metric. |

### Growth: SEO and LLM visibility

| ID | Requirement |
|---|---|
| GROW-1 | Public pages are server-rendered or statically generated with meaningful content in the initial HTML; authenticated/private pages are noindex and excluded from content crawling. |
| GROW-2 | Canonical localized URL structure, self-referencing canonical, hreflang/x-default, per-locale sitemaps, robots; only reviewed locales/markets are indexable. |
| GROW-3 | Per-page metadata and truthful JSON-LD (Organization, WebSite, BreadcrumbList, Service, Product/Offer for packs, Article) that matches visible content. |
| GROW-4 | Google Search Console and Bing Webmaster verification, sitemap submission, generative-AI inclusion where required, and search/AI visibility reporting. |
| GROW-5 | Intentional public AI/search crawler access (incl. current provider user-agent policy), tested through CDN/WAF, with server-log visibility; no private content access. |
| GROW-6 | Public canonical facts (what it is, pricing, markets, process, limits), content quality/trust and third-party citations; prompt-panel baseline and AI/search referral measurement. |
| GROW-7 | Core Web Vitals, mobile usability and accessibility for the main public templates. |


---

## 6. Proposed architecture

### 6.1 Keep the hexagon; add product modules

The existing core/ports/adapters split is the right shape. The MVP should add modules
around it rather than introduce a second backend:

```
Public SSG/SSR content + authenticated SPA (same origin)
        │  HTTPS / SSE
        ▼
Go API ──► Postgres
  ├── auth/Firebase exchange         (maps Firebase UID → internal user)
  ├── pricing + credit ledger ──────► Stripe
  ├── markets + directory/search
  ├── call-card intake + AI assistant
  ├── call requests / candidates / appointments
  ├── scheduler + call runner ──────► telephony (Twilio/Telnyx)
  ├── live transcript + translator ──► STT/TTS/dialogue providers
  └── notifications + analytics/cost + public-content build
```

- **Web delivery recommendation:** public SEO/LLM pages must be **SSG or SSR** and have
  meaningful content in the initial HTML. The authenticated app can remain the existing
  React SPA. Recommended MVP shape: a statically generated public content layer plus the
  existing SPA on the same origin, which preserves the session/cookie/SSE model. If the
  team prefers one React SSR/SSG framework, decide that before Phase 1. Do not serve
  indexable pages client-only. Use Firebase for **Auth and Analytics**; do not move the
  application data to Firestore.
- **Firebase boundary:** the client uses the Firebase JS SDK. The Go API verifies the
  Firebase ID token with the Firebase Admin SDK and either validates it per request or
  exchanges it for the existing opaque application session. Recommendation: exchange at
  sign-in so the existing owner-scoped session middleware, logout and SSE behavior remain.
  `.firebase` is only the browser config; server Admin credentials must live in the
  deployment secret store and never in git.
- **No Firebase database:** Postgres remains the system of record.
- **New ports** (named for planning; exact signatures come later): directory, intake
  assistant, translator, analytics. Keep the existing telephony, speech, dialogue, storage,
  payment, notification and auth contracts; the auth surface gains a Firebase
  verifier/exchange adapter, the payment surface gains packs/credits and the notification
  port gains an email adapter. Add only what the product needs.
- **Market model:** a market defines country, city, timezone, phone country code, call
  language(s), currency, pricing catalogue, legal-document version set, directory source,
  data region, payment/tax configuration and enabled status. UI locale is independent, and
  no market, city, language or phone prefix is special-cased in code.

### 6.2 Domain objects

- **User** — internal ID, Firebase UID, email/phone, locale, market, verified-phone state,
  legal/consent versions.
- **Market** and **City** — availability, timezone, call language(s), legal entity/pages, data region.
- **Specialty**, **Practice**, **Doctor** — public professional data, phone(s), address,
  languages, specialties, opening hours, source URL and last-verified date.
- **CallCard** — reason, requester and patient details, preferences (days/time windows),
  exclusions, notes, language, authorization and consent snapshot.
- **CallRequest** — owner, card, target policy (specific practice or any suitable), status,
  candidates, schedule, cost, outcome.
- **Call/Attempt** — one dialed number and provider call ID, timings, structured outcome,
  usage/cost.
- **Appointment** — practice, doctor, date/time, confirmation reference, status; only
  created from a confirmed call outcome.
- **TranscriptSegment** — call ID, sequence, speaker, original text/language, translated
  text/language, timing, retention date.
- **QuestionRequest (future)** — a question the agent needs the user to answer during a
  call, channel, status, answer and timeout. Its presence in the event model is enough to
  keep the next iteration cheap; the WhatsApp/Telegram channels and resume flow are not
  built now.
- **PricePack** — market/currency, quantity of credits, price, tax treatment, validity
  period (1/3/6 months), Stripe price ID, version and effective dates; enabled per market.
- **Purchase** — user, pack, Stripe session/event IDs, amount/tax/fees, status, receipt
  reference.
- **CreditLot** — one per purchase: quantity, granted-at, expires-at, remaining and
  status.
- **CreditLedgerEntry** — append-only grant/reserve/consume/release/expire/refund/adjustment,
  owner, lot, request/call reference and idempotency key.

The current `Order` aggregate guarantees one clinic and a payment gate. It should be
extended (or gradually replaced) by the request/candidate/appointment model after the
detailed domain plan. Do not silently overload it with incompatible meanings. The old
per-order payment gate must not be the entitlement model: call packs need purchase and
credit objects, and a call request is gated by credit availability.

### 6.3 Calling flow

1. The user confirms a card. The server creates a call request with an immutable snapshot
   of the card and consent versions.
2. Candidate selection yields one or more practices. The scheduler chooses a time inside
   the practice's hours and the user's preferences, and enforces per-user/global caps. The
   call language is selected from the practice's supported languages and the market
   configuration.
3. The runner dials one candidate. An outcome of booked stops the request; retryable
   outcomes obey backoff and limits; callback-needed stores the callback time.
4. A "booked" outcome must come from the tool-confirmed appointment, not from prose. The
   appointment record is created in the same transaction that finalises the request where
   possible.
5. The dashboard and notifications reflect changes through the existing event/SSE pattern.

**One active call per request** is the MVP rule. Parallel calls to several practices would
risk duplicate bookings and is a cost/abuse problem; it should be a deliberate later
feature.

### 6.4 Live transcript

- The call engine already receives final STT utterances and generates agent text. Emit
  final conversation segments from those two sources; never expose model reasoning, tool
  arguments or internal policy.
- Translate each segment through a separate translator port using the user's locale. The
  translation is asynchronous and must not add latency to turn-taking or barge-in. The
  local-language call remains the source of truth.
- Persist segments (subject to retention) and stream them to the owner over an authorised
  channel. If the user's locale equals the call language, no translation is needed.
- Do not record audio for the MVP unless a separate legal/consent decision says otherwise.
  Text still contains health data and must be protected, access-controlled and deleted on
  request.
- Label translations as machine translations. Do not present them as a medical interpreter
  or clinical record.

### 6.5 Future channel and mid-call question design (not built now)

The next iteration may let the robot ask the user a question while the call is on hold, or
move the whole interaction to WhatsApp/Telegram. To keep that possible:

- model a question as a call-scoped, user-owned request with a channel and timeout;
- keep a notification port and an inbound webhook boundary provider-agnostic;
- use the verified account phone for channel linking;
- plan for WhatsApp's template/message-window constraints and webhook verification;
- ensure a channel answer is authenticated as the request owner and is not stored as
  patient medical history without the same protections.

Do not build a general-purpose chat platform in the MVP. Keep the call event and question
model ready; build the channels when that iteration is planned.

### 6.6 Deployment constraint

The current scheduler and call runner are in-process. Multiple API/runners against the
same Postgres would need claim/lease reasoning for every operation and telephony webhook
routing. For the MVP, run **one call-runner instance per deployment** in a region that satisfies
its active markets' data-residency requirements, with Postgres and backups; do not
autoscale the runner. If active markets require different residency, plan separate
per-market deployments or regions. The website can be scaled or made static separately. A
durable job queue (River or equivalent) is a post-MVP hardening option unless the pilot's
volume proves otherwise. This must be explicit in the deployment plan.

---

### 6.7 Pricing, payments and credits

- **Pricing is a server-owned catalogue**, not a client constant: pack, credit quantity,
  market, currency, tax-inclusive gross price, Stripe price ID, effective dates and enabled
  status. Any change is auditable. The public pricing page reads the same canonical data.
- **Stripe Checkout** creates a one-time purchase for the authenticated user. A signed,
  idempotent webhook records the purchase and grants credits exactly once. No card data
  reaches Insteadly.
- **Credits are an append-only ledger of expiring lots** (`grant`, `reserve`, `consume`,
  `release`, `expire`, `refund`, `adjustment`) with a derived balance. Each purchase creates
  a lot with its pack validity period. Scheduling reserves the earliest-expiring eligible
  credit; the defined connected-call event consumes it; a no-answer/system-failed attempt
  releases it according to policy. Expired credits are not reserveable/consumable. Every
  entry links to the purchase/lot/request/call as appropriate.
- **Call eligibility comes from credits**, not from the prototype `Order.MarkPaid` gate.
  Keep payment, credit and call-state separate so refunds/adjustments cannot rewrite call
  history.
- **Tax, receipts, refunds and chargebacks** are part of the flow, not an afterthought.
  Use Stripe Tax or an equivalent; decide tax-inclusive display; store the tax breakdown;
  define consumer terms for what a credit covers, unused credits and refunds. Reconcile
  purchases, refunds and Stripe payouts.
- **Reconciliation** covers purchases, receipts, tax, refunds/chargebacks and credit-expiry
  records with Stripe. Credit/expiry state is visible to the user and support.
- **Abuse/fraud:** purchase and credit limits, chargeback handling, call/retry caps and
  spend alerts. Pricing/payment success is not a guarantee that a booking will be found.

### 6.8 Public content, SEO and LLM visibility

- Public landing, pricing, market, specialty, help, trust and legal pages are **statically
  generated or server-rendered** from a versioned content source. The app, checkout,
  transcripts and internal search results are noindex.
- One canonical fact set (product, pricing, markets, process, limitations, legal identity)
  feeds the site, structured data and third-party listings. The pricing page uses the same
  catalogue as checkout.
- Technical SEO is a product requirement: canonical localized URLs, hreflang/x-default,
  per-locale sitemaps, robots, metadata, truthful JSON-LD, Search Console/Bing verification
  and crawlable initial HTML. Only reviewed locales/markets are indexable.
- Public AI/search crawler access is intentional and logged. `llms.txt`/markdown files are
  optional for non-Google systems; Google Search does not use them. The SEO/LLM plan's
  quality and measurement rules apply (see [SEO & LLM visibility](seo-and-llm-visibility.md)).
- The measurement loop covers organic search, AI features, referrals, prompt-panel
  visibility and signups/purchases downstream. Content is not judged by page count.

## 7. Legal, privacy and trust

This section is a checklist for counsel and product, not legal advice. It is materially
larger than adding four pages.

- **Health data is sensitive personal data.** Where GDPR applies it is special-category
  data (Art. 9); other markets have their own privacy and health-data regimes. The call
  card, reason, transcript and call outcome can all contain it. Identify the lawful basis
  in each market, minimise collected data, and document purposes and retention.
- **DPIA-equivalent risk assessment and a subprocessor register.** The processing includes AI providers, telephony,
  speech, email, Firebase/Google Auth, analytics, hosting, Stripe payment and tax services. Each needs
  a DPA, security review, data location and transfer mechanism. The current active
  **DeepSeek** dialogue provider and US-hosted alternatives are a specific concern for
  health data; do not send health data to a provider whose data-protection position has not
  been approved. The adapters make provider replacement possible, but the legal decision
  comes before live clinic calls.
- **Automated calls and AI disclosure.** Keep and strengthen the AI disclosure in the
  greeting. Check the rules of each active market (including EU rules where applicable) on
  automated calls, recording/transcription notice and AI transparency obligations with
  counsel. A website statement cannot replace the in-call disclosure.
- **Recording and transcription.** Audio recording is off for MVP. Transcription is still
  processing of the conversation; the user consents, the practice is informed if required,
  and retention is limited and enforced. Do not assume the old recording flags are a
  sufficient consent design.
- **Cookies and analytics.** No non-essential tracker before consent. GA4 consent mode,
  allowlisted events, no health data, no free-text or transcript data, IP/data-retention
  settings reviewed. The analytics abstraction exists partly so another tracker or a
  privacy-friendlier tool can replace GA4.
- **Legal pages.** Legal notice/imprint where required, with the real company details;
  privacy policy; terms; cookie policy; pricing, credit, refund and cancellation terms. The
  owner must supply the legal entity, address and contact details. High-stakes content
  should be human-reviewed per launch language; machine translation alone is not a safe
  legal basis. Each market can have its own version set.
- **Payments, tax and consumer law.** Define the seller/legal entity, tax registrations and
  tax-inclusive display, invoices/receipts, withdrawal/refund rights for digital services,
  unused-credit expiry periods (1/3/6 months) and chargeback handling. Tax rules differ by market;
  Stripe Tax can calculate but does not replace registration/advice. The terms must explain
  exactly what a call credit covers, retries, duration caps, no-answer outcomes and
  exclusions.
- **Public content, claims and AI/LLM trust.** Health-adjacent content and service claims
  must be accurate and human-reviewed; no diagnosis/advice, no implied real-time
  availability, no fabricated reviews/credentials and no misleading pricing. Keep directory
  data licensed and sourced. Disclose how AI is used, and do not publish unreviewed
  mass-generated/translated content for SEO. Apply each market's advertising and
  medical-claims rules.
- **Market enablement gate.** A market is enabled only when its directory coverage, call
  language(s), legal/consent package, local caller ID, data-residency decision, pricing/tax
  readiness, payment setup and content-locale review are approved. Other markets/cities may
  be listed, but only as unavailable.
- **Authorization for another person.** The user must attest they are the patient or are
  authorised to book for the patient. The patient's phone/identity is not automatically the
  account holder's.
- **Emergency and medical limits.** Clearly say the service is not for emergencies and
  give local emergency guidance. The agent must not diagnose or advise.
- **Data rights.** Export and deletion must cover the request, appointments, transcript
  segments, analytics identifiers, the Firebase account and (subject to financial/tax
  retention obligations) purchase records. Define retention before launch.
- **Third-party directory data.** Prefer official public registers and licensed data; record
  provenance and last-verified date; check terms before scraping. Public phone numbers still
  require care under database/telecom rules.

---

## 8. Product analytics and measurement

### 8.1 Metric model

**North star (working definition):** confirmed appointments booked through Insteadly per
week with no false confirmations and fully disclosed AI calls.

Supporting groups:

- **Acquisition/activation:** visits by locale, market, source and language; account
  created; phone verified; first search; first call card started/confirmed; first pack
  purchased.
- **Discovery:** organic impressions/clicks/CTR and ranking queries; indexed pages and
  sitemap/hreflang health; AI-feature and answer-engine referrals, prompt-panel
  mentions/citations; branded search; AI/search crawler activity.
- **Monetisation:** pricing-page views; checkout started → pack purchased; credits
  granted/reserved/consumed/expired; refunds/chargebacks; repeat purchase rate.
- **Intent:** searches by specialty, "any" requests, cart abandonment before confirmation,
  assistant usage and completion.
- **Call funnel:** request scheduled → dialed → answered → human reached → appointment
  booked / callback / failed; attempts per booking; time from request to call and to
  appointment.
- **Quality:** false-confirmation rate, user-reported issues, answer/call quality samples,
  translation latency and error reports, transcript access.
- **Guardrails:** complaints, aborted calls, per-user call/credit caps, chargeback abuse,
  privacy incidents, deletion SLA.

### 8.2 Instrumentation

- **Frontend:** a small analytics abstraction with a GA4 adapter (plus no-op/test). UI events
  go through it only after consent. Collect locale, market and an internal pseudonymous ID
  where allowed; never names, phone numbers, reasons, transcripts or search free-text.
- **Backend:** product/domain events are recorded server-side as the source of truth for
  funnels, purchase and credit state, tax/refund records and expiry; only an allowlisted
  subset is forwarded to GA4 if required. Stripe is the source for payment state; credit
  consumption and expiry are in our ledger.
- **Search/LLM measurement:** Search Console and Bing Webmaster data, server-side
  crawler logs, AI referrals and a prompt-panel sheet live outside product analytics. Keep
  them linked to signup/purchase outcomes where possible, without mixing health data.
- **Event naming and versioning:** define a short event dictionary before implementation.
  Examples: `signup_completed`, `phone_verified`, `doctor_search_performed`,
  `pricing_viewed`, `checkout_started`, `pack_purchased`, `credit_consumed`,
  `credit_reserved`, `credit_released`, `credit_expired`, `call_card_confirmed`, `call_started`, `call_outcome_recorded`,
  `appointment_booked`, `transcript_viewed`, `language_changed`.
- **Consent:** analytics is optional; product operation does not depend on it. No health
  data or raw user input in URLs, GA custom dimensions or logs.
- **QA/targets:** establish a pilot baseline in the first weeks, then set targets for
  activation, booking conversion, answer rate and search/LLM visibility. Review transcript
  samples, outcome accuracy, credit expiry and purchase reconciliation at the same cadence.

---

## 9. Decisions needed before detailed planning

Recommended defaults are given so the plan can move; these are owner decisions, not
engineering preferences.

| # | Decision | Recommended default | Why it matters |
|---|---|---|---|
| D1 | Market rollout and call language | Market-agnostic model from day one; the initial rollout may enable the first market(s); each market configures its call language(s), legal package and caller ID; UI locale stays independent. | Avoids hard-coding a city, language or legal regime; expansion should be configuration plus verification, not a fork. |
| D2 | Locale codes and variants | Map to BCP 47 and confirm variants. | "ch" and "sw" are ambiguous; pt/sr/zh/ar variants affect translations, RTL and legal content. |
| D3 | Public rendering & web hosting | Public SEO/LLM pages must be SSR/SSG with content in the initial HTML; the authenticated app can remain the SPA. Recommended: static public content + existing SPA on the same origin; Firebase for Auth/Analytics, Postgres for data. | Client-only public pages weaken crawler/LLM access; this revises the earlier Go-served-SPA-only recommendation and should be decided before Phase 1. |
| D4 | Pricing & payments | One-time call packs via Stripe Checkout (no subscriptions); server-driven, versioned price catalogue per market/currency with tax-inclusive display; credit ledger; taxes, receipts, refunds and chargebacks. Keep old Order payment state out of credit entitlement. | The MVP now sells prepaid calls; prices, tax/fees and entitlements must be right before taking money. Existing Stripe adapters are reusable. |
| D5 | Directory source and initial coverage | Manually curated, provenance-tracked seed for each initial market; specialties can differ by market; owner/legal owns the source. | Search and "any doctor" cannot be built before there is data, and licensing/freshness are product risks. |
| D6 | AI provider / data protection | Approve providers per active market before real calls; do not default to DeepSeek or any other processor for transcripts/reasons without the required DPA, data-residency and transfer review. | This is the largest compliance blocker, not a model-quality choice. |
| D7 | Transcript and recording policy | Audio off; transcript on with explicit consent, owner-only access, defined retention and delete/export. | Live transcript is required; storing it creates health-data obligations. |
| D8 | Notifications | In-app + transactional email for call outcomes; no WhatsApp/SMS in MVP. | Calls are asynchronous; the user needs to know when there is a result. |
| D9 | Apple sign-in | Confirm Apple Developer account, Service ID and web configuration before Phase 1. | It is a hard external dependency for the stated auth requirement. |
| D10 | Production telephony provider | Finish the real-phone gate; use whichever of Twilio/Telnyx passes with a market-local number, DPA and acceptable coverage/cost/answer rate; keep the other adapter. | Live audio, local caller ID and market coverage are prerequisites for any real call. |
| D11 | Credit consumption | 1 credit = one connected outbound call to one practice; no-answer/busy/system-failed attempts do not consume within a bounded retry policy. "Any" requests spend per connected practice under a user-set cap; enforce max duration/retry caps. | Defines what "5 calls" means and must match the consumer terms. |
| D12 | Pack validity and expiry | 5 calls — €3.99 — valid 1 month; 10 calls — €6.99 — valid 3 months; 20 calls — €12.99 — valid 6 months. Validity is 1/3/6 calendar months from successful purchase; unused credits expire; each purchase is a separate expiring credit lot; validity is shown before purchase and in the balance. | Confirmed commercial parameters; ledger, UI, terms and tests must enforce them. |
| D13 | SEO/LLM visibility | Build public pages for crawlable, accurate search and answer-engine discovery; allow public search/AI crawlers; publish canonical facts/pricing; use Search Console/Bing + a prompt panel; no thin translation/content farms. Decide Google-Extended/training policy explicitly. | Discovery is an MVP acquisition channel. Rankings/citations cannot be guaranteed, but they must be technically possible and measured. |

### Locale mapping to confirm

Proposed BCP 47 mapping for the list: `eng→en`, `ger→de`, `fr→fr`, `it→it`, `tur→tr`,
`arab→ar`, `rus→ru`, `ukr→uk`, `serb→sr`, `sp→es`, `port→pt`, `dutch→nl`, `fin→fi`,
`sw→sv` (assumed Swedish), `alb→sq`, `bul→bg`, `hun→hu`, `rom→ro`, `ch→zh` (assumed
Chinese), `sk→sk`, `sl→sl`.

Please confirm the two assumptions and the variant policy (for example pt-BR vs pt-PT,
Serbian Latin vs Cyrillic, Simplified vs Traditional Chinese, and which Arabic standard).
The architecture should support the list and allow more locales without a code fork;
"supported" should mean the UI and legal content have been reviewed for that locale, not
merely that a machine-translated JSON file exists.

---

## 10. What "MVP" deliberately does not try to prove

- That the AI can handle every language or every clinical conversation nuance.
- That the system knows real-time clinic availability.
- That SEO/LLM visibility will be sufficient as an acquisition channel or that specific
  rankings/citations can be guaranteed.
- That WhatsApp/Telegram is a better interface than the website.
- That the call engine scales to many concurrent calls or multiple instances.

Those are the right next experiments, but they need a multilingual public surface, a
usable request flow, a live call with a translated transcript, and reliable operational and
legal foundations first. The companion plan sequences those prerequisites.
