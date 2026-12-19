# Insteadly — MVP Phase 7: Full Production Launch

**Status:** active production assignment for the team · prepared 2026-12-19
**Live site inspected:** <https://insteadly.org> (2026-12-19, Europe/Brussels time)
**Current live artifact:** the Phase 6F demo on `origin/main` / `8aeb4f9` —
`environment=development`, `demo.mode=mock`, Firebase auth with the test-phone
fallback, Stripe test mode, the mock directory/call runner, and provisional legal pages.
**Start source:** `origin/main` (`8aeb4f9`, which includes the Phase 6 final evidence).
The demo's live release branch is historical; build production from current main.
**Do not use the primary checkout as the working checkout:** `/Users/q/Insteadly` is on
an old main with unrelated uncommitted B2B subscription-billing work. Leave it untouched.
Use a new worktree from `origin/main`.
**Do not redesign the product from zero.** The Phase 6 redesign is the production visual
baseline. Keep it; remove demo/test-only surfaces and make it real.

**Operator now confirmed by the owner:** **Insteadly S.r.l.**, registered office
**Via Campania 38A, 80017 Melito di Napoli (NA), Italy**. The owner also confirmed that
Firebase should be used for phone verification and that **Stripe must go to live
production mode**, with everything real.

**Legal work product for this phase:** [docs/legal/README.md](../legal/README.md) and the
documents beside it (privacy, terms, cookies, imprint, subprocessors, call consents,
retention and refund/withdrawal policy). These are final-form drafts that must be completed
with the missing company registration fields and reviewed by Italian/EU counsel before
publication.

**Email:** the current live verified contact/sender is **contact@insteadly.org**; Resend
has `insteadly.org` verified for sending and receiving and the `contact@insteadly.org`
inbox exists. Use that as the production default unless the owner confirms that the
earlier **insteadly@job-adapter.com** address should remain the public legal/support
contact. Confirm the choice before publishing legal documents or notification emails.

**Initial market:** the live site currently advertises its existing initial market and
call language. The team must confirm that the catalogue/market data, directory, legal
cover and call language all refer to the same market before enabling it; it must not enable
a market by a flag alone. The owner must confirm the initial market and the launch locale
set (see §2). The product remains international by design.

---

## 1. What is already working (do not rebuild it)

The live site, inspected in a browser, now has:

- a redesigned public site with a real brand, hero, navigation, pricing, safety, how-it-
  works, markets, about, help and legal pages;
- the new authenticated app shell and **personal dashboard** (not the legacy order
  dashboard), with overview, practice search, call cards, requests, credits, appointments,
  notifications, account and privacy;
- email/password, Google, Apple and phone methods in the client config, with Firebase auth
  and legal-consent screens actually working;
- account email verification, password reset, session, sign-out and account/privacy pages;
- a working credits ledger, purchase history, packs with 5/€3.99/1 month,
  10/€6.99/3 months and 20/€12.99/6 months, test-mode Checkout, receipts and refund history;
- the call-card form, deterministic assistant, request/call/transcript/outcome/appointment
  screens in the mocked flow, and a durable notification centre;
- Resend delivery with `contact@insteadly.org` and a verified domain;
- the Phase 6 design and evidence. **Keep the visual quality and layout.**

Everything above is **demo/test evidence, not production evidence**. The live host is still
in development mode; the design and code are largely reusable.

## 2. What is not ready for production (verified 2026-12-19)

| Area | Verified live/current state | Production requirement |
|---|---|---|
| Environment | Host runs `environment=development`; the public client reports `demo.mode=mock` | `environment=production`, demo mode off, no mock composition |
| Legal | Public pages are titled **“(provisional)”**; operator is the placeholder **Dohn Doe, Foobar GmbH**; no final VAT/REA/PEC/share-capital fields | Final Insteadly S.r.l. legal pages reviewed by counsel; all provisional labels removed |
| Firebase billing/phone | Project billing is **disabled**; test phone marker `+43000000000` is used; UI says “Test mode — no SMS was sent” | Enable Blaze/billing; real Firebase phone/SMS verification; remove test-phone fallback and test-marker UI |
| Apple | Apple provider is enabled, but the evidence says no Apple key/team/Service ID is configured; the button reports not configured | Apple Service ID/key and real Apple sign-in end-to-end |
| Sessions | Live demo uses in-memory/local session store; a service restart signs users out; host uses local storage | Production Postgres, durable sessions, migrations, restart-safe login |
| Stripe | Only `call_packs.mode=test` exists; production refuses test mode; no live-mode code; checkout shows “Test mode”; test Price IDs only | Implement and test a real live call-pack mode; live keys, webhook, live Price IDs, tax, receipts, reconciliation |
| Live payments | No real charge, no live refund/withdrawal path | Owner-approved live package purchase and refund; a consumer withdrawal path as applicable |
| Directory/search | Demo directory only; synthetic/dummy numbers; production search fails closed; demo labels on the app | Real sourced/licensed practice data, opening hours, phones, specialties, provenance; production search and “any” path |
| Calls | `demo.mode=mock`; stub telephony/speech/dialogue/translator; no real outbound call; no live translated transcript | Real telephony, caller ID, provider credentials, call consent, real transcript/translation, real outcomes/appointments |
| Providers | Twilio/Giggy/DeepSeek/OpenAI are code-capable but no production call chain is active; health-data approvals are not recorded | Final provider selection, signed DPAs, transfer assessment, health-data approval; live call test |
| Call consent | The user-side call/transcript consent is provisional; no evidence of clinic-side consent for transcription/recording | Local-law review (especially recording/transcription), AI disclosure at call start, clinic consent handling before transcript capture |
| Email/notifications | Resend is wired in development, but code explicitly refuses notifications in production; notification policy is provisional | Production-safe notification enablement, production policy, bounce/complaint handling, verified sender |
| Support/retention | Code explicitly refuses support and retention/account-deletion workers in production; no production staff | Implement production-safe support path, staff credentials/runbook, retention, export and account deletion |
| Storage/ops | Local storage; no production Postgres, off-host backup, production monitoring/alert routing or backup restore evidence; secrets exist on host | Postgres, backup/restore drill, encrypted/off-site backup, monitoring, rate limits, secrets rotation, on-call/kill switch |
| Analytics/SEO | `analytics.provider=off`; Search Console/Bing/measurement not evidenced; public site English only | GA4 consent, Search Console/Bing, prompt baseline, production indexing evidence; locale plan |
| Locales | Only English is reviewed/published; the original 21-language requirement is not met | Owner confirms launch locales; reviewed UI/legal translations before enabling any language |
| Demo data | Live account has demo labels, seeded requests/appointments, 12 demo credits, test purchases, test phone | Clean production store; no demo/test accounts, grants, purchases or labels; remove demo seed route from production |
| Design | Redesigned and acceptable; do not redo | Remove demo banners from customer flows and keep the production visual quality |

The **real production gap** is not "finish the UI." It is: legal identity and consent, real
phone/auth, live payment mode, real data/providers, production data/services, and
production operations.

---

## 3. Owner inputs and decisions required

The owner has already given the company name/address, chosen Firebase for phone, and
directed live Stripe. The following must be supplied/authorized before the corresponding
gate can close. The team should inspect first and ask for only what is still missing in one
consolidated message.

| Item | Owner/team input | Needed for |
|---|---|---|
| Company registration | VAT number, tax code if different, REA number and court, share capital, PEC, legal representative (and DPO/DP contact if appointed) | Imprint/legal notice, contracts, counsel review, Stripe live/business verification |
| Legal sign-off | Italian/EU counsel review of the final privacy/terms/cookies/imprint/subprocessors/consents and the retention schedule; local consumer and call-recording advice for the initial market | Removing `provisional`, enabling production auth/payments/calls |
| Firebase | Enable Blaze/billing; verify phone auth/reCAPTCHA; the host Admin service account exists; confirm quota | Real SMS verification and production auth |
| Apple | Apple Developer Team/Service ID/key and Firebase Apple configuration | Real Apple sign-in |
| Stripe live | Live secret key, live webhook secret, live Price IDs for all three packs, tax registrations/settings, business verification, receipt/invoice details; owner approval for a live test charge/refund | Live payments and reconciliation |
| Real directory | Approved/licensed source for real practices (name, specialty, phone, hours, address, languages, provenance, last-verified date); initial-market coverage | Production search and call candidates; market enablement |
| Telephony | Twilio or Telnyx production account (verify the account is not restricted/trial and can use the needed media streams/DTMF), a working local caller ID for the initial market, verified WSS/webhook path, account permission for the destination country | Real outbound calls |
| AI/speech | Final provider decision (the current code can use Twilio/Telnyx telephony, Giggy STT/TTS and OpenAI/DeepSeek dialogue/translation); signed DPAs, transfer assessments and health-data approval; confirm whether the AI providers may process health data. Do not treat a config flag as approval. | Real dialogue, transcription and translation |
| Email | Confirm `contact@insteadly.org` as production sender/contact; DMARC/SPF/DKIM, Resend production, bounce/complaint webhook | Production notifications |
| Real test | Owner-approved live payment/refund and a controlled test call destination; a consenting test practice/partner for a real booking path | Live acceptance without cold-calling clinics |
| Support | Named production support operator(s)/accounts, escalation and refund/credit workflow | Production support and account lifecycle |
| Ops | Production Postgres/host arrangement, backups/off-site retention, secrets rotation, alert routing/on-call, initial production data region | Production operations |
| SEO/analytics | Search Console and Bing property access/tokens, GA4 property, consent review; owner-approved prompt baseline | Discoverability and measurement |
| Launch scope | Confirm initial market and launch locales (English is the only reviewed locale today; the original list was 21 languages) and whether B2B clinic subscriptions are out of scope | Final production content and scope |
| AI/provider legal decision | DeepSeek (PRC) for special-category health data is a high-risk transfer; recommend OpenAI API with EU data residency (or another EEA processor) unless counsel explicitly approves DeepSeek with a DPIA/TIA. Giggy is a US provider; DPA/SCC analysis required. | Health-data-compliant call stack |

**Nothing in this list may be replaced by invented details in production.** The legal pack
uses the real company name/address and placeholders only for the missing fields. Do not
publish `Dohn Doe, Foobar GmbH` or the provisional legal pages.

---

## 4. Legal and compliance work

Use [docs/legal/README.md](../legal/README.md) as the source pack. The production team must:

1. Replace every placeholder with the owner-provided company data and update the site's
   legal identity content so it renders the final legal notice.
2. Have Italian/EU counsel review privacy, terms (including sale/withdrawal), cookie
   policy, imprint, subprocessors and both call consents. Get specific local advice on
   call transcription/recording and clinic-side notice for the initial market.
3. Implement the consent design: separate acceptance of the final Terms/Privacy at account
   creation; separate, explicit, granular consent for processing health/special-category
   data and for AI call transcription/translation at call-card confirmation; separate
   consent handling for call recipients before transcription; no bundled “all purposes”
   consent; recorded document versions.
4. Implement a consumer withdrawal/refund path and the information required by the Italian
   Consumer Code (including the 2026 amendments). Provide the withdrawal function and the
   model withdrawal form in the account and Terms. Check with counsel whether a digital
   withdrawal function is mandatory for this service and exact digital-content/service
   rules. Do not rely on “non-refundable” language alone.
5. Complete a **DPIA** for health/special-category data, AI and voice, a **ROPA/Art. 30
   record**, a DPO-necessity assessment, DPAs with every processor, and a transfer impact
   assessment for non-EEA providers. The repository's legal drafts do not substitute for
   these. The team must publish only the reviewed outcome.
6. Register legal-acceptance and consent versions; ensure owner export and erasure honor
   legal/financial retention. Keep financial records as required and detach them from
   erased call data.
7. AI transparency: every call identifies the assistant as AI at the start; the service
   tells the practice if the call is transcribed/recorded and handles refusal; do not
   record/store audio unless lawfully covered and separately approved. The app labels
   machine translations and AI outputs. Keep the earlier no-medical-advice/no-emergency
   limits.
8. Implement the cookie/analytics consent gate; no GA4 script before acceptance; update
   the cookie policy to match the final production cookies/storage.
9. Remove every “provisional”/draft label only after the owned, dated counsel/owner
   sign-off is recorded.

The legal drafts use **contact@insteadly.org** as the contact. Role aliases may be added
later, but do not publish an address that does not exist.

---

## 5. Engineering and operations requirements

### 5.1 Firebase/auth production

- Enable Firebase billing (Blaze) and configure real phone/SMS verification. Remove
  `INSTEADLY_AUTH_TEST_PHONE_FALLBACK`, the test-phone marker `+43000000000`, the test
  button/UI, and any production path that accepts a test phone. The real phone gate must
  be provider-verified.
- Configure Apple Service ID/key and test Apple sign-in, Google sign-in and email/password
  end-to-end on the production domain. Keep email verification and password reset.
- Use production Firebase Admin credentials on the host. Add production authorized
  domains/OAuth redirects. Do not keep the development auth/test fallback.
- Move sessions to Postgres with durable TTL, restart-safe login, revocation and secure
  cookies. Verify sign-in survives a service restart.
- Remove/disable the synthetic test account and its demo data from production. Enable real
  account deletion, export and legal-version records.

### 5.2 Stripe live mode and credits

- The existing code supports only `disabled`/`test` pack modes; production refuses test.
  Implement and carefully review a **live mode** (config, app composition, HTTPAPI/Stripe
  adapter, webhook, tests) with live-key guards and no accidental test-key acceptance.
- Create live Stripe products/Prices matching the existing packs:
  - 5 calls — €3.99 — valid 1 month
  - 10 calls — €6.99 — valid 3 months
  - 20 calls — €12.99 — valid 6 months
  Keep the prices/validity as the current commercial contract. Apply Stripe Tax/live tax
  treatment after owner/accountant approval; display tax-inclusive pricing as applicable.
- Live Checkout, signed live webhook, idempotent purchase/credit grant, expiry,
  receipts/invoices, refunds, chargebacks and reconciliation. Remove “Test mode” banners
  and test-mode purchase history from customer production.
- Implement the consumer withdrawal/refund workflow and credit revocation/reporting
  required by counsel. Test both a live purchase and an approved live refund, then
  reconcile against Stripe. No real charge before owner approval and legal readiness.
- Do not sell subscriptions or clinic B2B plans in this production launch unless the owner
  separately approves that scope. The primary checkout's uncommitted B2B billing work is
  unrelated and must not be merged by accident.

### 5.3 Real directory and market enablement

- Replace the mock directory with real, sourced, licensed data. Every callable record must
  have a verified name, specialty, phone number, address, opening hours, languages,
  provenance and last-verified date. Remove dummy labels/numbers and the demo seeder.
- Enable the initial market only after directory, call language, caller ID, legal/tax,
  consent, data region and locale gates are genuinely satisfied. Search and the “any
  suitable practice” path must run against real records.
- Confirm call language(s) and voice support. Do not enable a market by a feature flag
  alone; preserve the current fail-closed market gate design.

### 5.4 Real calls, transcripts and outcomes

- Select and configure the production telephony provider (Twilio or Telnyx), a real local
  caller ID for the initial market, the public HTTPS/WSS webhook path, and the STT/TTS/
  dialogue/translation providers. Use real credentials; remove stub/default providers from
  the production call path.
- Enable production calls only with a reviewed transcript-retention value. The current
  production code refuses calls without transcript capture with retention. Implement
  production transcript storage/retention, owner-only access and live translated display.
- Before a call can be transcribed/recorded, implement the approved AI/transcription
  disclosure and call-recipient consent handling. If the practice refuses, do not
  transcribe/record and handle the call safely. Confirm the legal position for the initial
  market (notably call-recording/transcription consent) with counsel.
- Make health-data approvals explicit and evidence-backed, not just config flags. Treat
  DeepSeek/PRC processing as a formal legal/transfer gate; prefer an EEA-resident AI
  provider if it meets the product requirements.
- Complete an end-to-end live test: real request → real call to the owner-approved
  controlled destination → consent → transcribed conversation → live translated transcript
  → accurate outcome → confirmed appointment (with a consenting practice) → credit
  consumption → owner notification. Do not cold-call clinics.
- Remove all demo outcomes/“DEMO-” references and the demo-only call runner/translator.
  Ensure the AI says it is AI, uses only the approved call card, does not give medical
  advice, and escalates emergency cases.

### 5.5 Production account operations, email and support

- The current config/app refuses notifications, support and retention/account-deletion in
  production. Implement production-safe versions, with reviewed policies and real
  credentials. Do not simply delete the refusals.
- Send production email through Resend with `contact@insteadly.org`; implement DMARC/SPF/
  DKIM verification, bounce/complaint handling, idempotency and the production notification
  policy. Ensure notification content contains no unnecessary health data.
- Enable retention (including transcript/call health-data expiry), owner export, account
  deletion and financial-record retention per the approved schedule. Remove provisional
  policies and demo seeds.
- Provide the minimal audited support path (staff accounts, least privilege, operator
  audit) and a documented refund/credit correction process. The user account/privacy page
  must not offer an operation that fails in production.
- Verify notifications and deletion with real production-style data, not just fakes.

### 5.6 Production data, secrets and operations

- Move the live service from local storage to Postgres. Run the existing migrations,
  verify the applied version set and create a fresh production store without demo data.
  Do not point demo mode at the production database.
- Store secrets in the host secret file/secret manager only; rotate/confirm credentials;
  ensure no secrets are in git/logs. Use the existing host `/etc/insteadly` layout and
  systemd drop-ins, with proper permissions.
- Production HTTPS/WSS, proxy headers, rate limits, call/credit caps, monitoring, alerts,
  logs, backup schedule, encrypted/off-site backups and a tested restore. Verify restart
  and rollback. Enable trusted-proxy/distributed rate limits if they remain needed.
- Remove all production use of: `demo.mode=mock`, test-phone fallback, payment-test
  catalogue, call_packs `test`, stub providers, development Firebase emulator, demo store.
- The production environment must pass the application's production gates rather than
  bypass them. Any needed production enablement code (live payments, notifications,
  support, retention) must be implemented, tested and reviewed.
- Use the host/domain already live for insteadly.org; keep TLS. Hetzner is the hosting
  provider; list it accurately in subprocessors. No production data in the old demo store.

### 5.7 Visibility, analytics and locales

- Search Console and Bing Webmaster ownership/sitemap; GA4 after privacy/cookie review;
  prompt baseline and organic/referral measurement per the existing runbook. Analytics
  must be consent-gated and must not contain health or transcript data.
- Keep the production redesign crawlable, indexed correctly, /app noindex, valid metadata,
  JSON-LD, sitemap and robots. Fix any SEO regression found. 
- The site currently has only English reviewed. The original requested locale list was much
  larger. The owner must decide the production launch locales. Add a locale only after UI,
  legal and high-stakes content are translated/reviewed, with locale metadata, hreflang,
  RTL and support. Do not auto-publish machine translations. Do not claim the full
  international language list is ready until this work is done.

---

## 6. Stages and exit gates

The team must produce separate stage plans/PRs and evidence. Stages may overlap where
dependencies allow, but the **production switch is one coherent launch**, not a partial
demo. Every stage exit is about the real live service or a documented bottleneck; no
"prepared" feature counts.

| Stage | Scope | Exit evidence |
|---|---|---|
| **7A — Legal + decisions** | Fill final company details; counsel review; publish final legal pack; complete DPIA/ROPA/DPO assessment, DPAs/TIAs, consent design and withdrawal review; finalize owner inputs and provider choices | Counsel/owner approval recorded; final legal docs live with no provisional labels; open production decisions closed or explicitly blocking |
| **7B — Firebase production auth** | Blaze billing; real phone/SMS; Apple Service ID; production Admin/OAuth; remove test phone fallback; Postgres sessions; production accounts | A real SMS verification works; email/password/Google/Apple/phone sign-in work on production; no test marker; login survives restart; test/demo accounts removed |
| **7C — Stripe live** | Live pack mode code guards/config/tests; live Prices/tax; live Checkout/webhook/receipts; refunds/withdrawal function; remove test UI | Owner-approved live purchase + refund/withdrawal; Stripe/credit reconciliation; pricing page purchasable; no test-mode banners |
| **7D — Real directory + calls** | Real sourced directory; market gates; production telephony/caller ID/STT/TTS/dialogue/translation; call/clinic consent; live transcript/outcome/appointment; credit use | Real search result; live controlled call with real transcript; consenting-practice booking outcome; provider legal approvals; no stubs/mock data |
| **7E — Production account operations** | Production notifications/Resend and policy; support/staff workflow; retention, export, deletion; DB migration; secrets; backups/restore; monitoring/rate limits | Real email delivered; staff support/audit works; deletion/export/retention verified; backup restored; monitoring/alerts active; no refused production paths |
| **7F — Launch, visibility and scope** | Remove demo mode/labels/seeds/test data; switch production env; Search Console/Bing/GA4; SEO checks; locale launch decision; final full customer journey; owner sign-off | All §7 criteria checked on https://insteadly.org; fresh production account completes the full journey; no demo/provisional/unavailable core screens; owner approvals |

## 7. Production Definition of Done

A **real customer** (not a test operator) can complete this on `https://insteadly.org`
without any hidden setting:

1. The public site loads with final company/legal pages and no provisional/test/demo labels.
   It is polished, responsive, accessible and carries no fake reviews/results.
2. Sign-up/sign-in with real email/password, Google, Apple and phone verification. All
   methods work in production; no test-phone fallback; email verification/password reset
   work; sessions survive restart.
3. Legal terms/privacy and the separate health-data/call-transcription consents are
   accepted and version-recorded. A consumer can exercise the withdrawal/refund right
   through the implemented flow.
4. The personal dashboard and all navigation show real production data/empty states.
   There is no demo banner, demo credit grant, mock practice, test purchase or old order UI.
5. Real search finds real practices and “any suitable practice” works. A real call is
   placed with a real local caller ID, real providers and the approved disclosure. A live
   translated transcript and an accurate, confirmed outcome/appointment appear. The
   receiving practice can refuse transcription; no audio is stored without approval.
6. A live pack purchase succeeds through Stripe live, grants expiring credits, appears in
   history/receipts and reconciles. A live refund/withdrawal works. No test-mode UI.
7. Production email and in-app notifications work; support/audit works; retention, export
   and account deletion work; financial records are retained as required.
8. Postgres, secrets, backups/restore, monitoring, rate limits and incident controls are
   verified. No local storage, in-memory sessions, demo composition or stub providers are
   in the production path.
9. Search Console/Bing/GA4 and consent are configured, SEO is not regressed, and the owner
   has confirmed the launch locale set. The original full locale list must be completed or
   explicitly deferred by the owner; do not imply it is live.
10. The owner has reviewed the final live screens and the complete customer journey and
    recorded launch sign-off.
11. All demo/test data and test accounts are removed from the production store. The
    production deployment is from a clean, merged branch with recovery instructions.

**Not production-ready if any of these remain:** `demo.mode=mock`, `call_packs.mode=test`,
`auth.test_phone_fallback`, payment-test catalogue, stub providers, placeholder legal
identity/provisional documents, demo-seeded data, mock directory numbers, no real live
payment/call, no production Postgres/backups, or a core page that says test/demo/
provisional/unavailable.

## 8. Verification and evidence

- Deploy only after the full production checks; use the live domain and a clean production
  account. Record artifact/commit, environment, database migration set, host, and date.
- Auth: real provider tests for password/email, Google, Apple, phone (SMS), verification
  email and password reset; session restart survival; account deletion/export.
- Payments: one owner-approved live purchase, one withdrawal/refund and reconciliation.
  Check tax display, receipts, credit grant/expiry, and no card data in our systems.
- Calls: controlled destination first, then a supervised consenting-practice journey;
  verify AI disclosure, clinic consent, live transcript/translation, outcomes, appointment,
  credits, notifications, stop/kill switch. Never cold-call.
- Legal/compliance: counsel sign-off versions, DPIA/ROPA/DPO/DPA/TIA records, final legal
  pages and cookie banner; check no health data/transcript text leaks to logs, URLs,
  analytics or public pages.
- Ops: Postgres migration, backup/restore drill, secrets permissions, alert delivery,
  WSS/webhook reachability, restart/rollback. Confirm no demo store/data.
- SEO: Search Console/Bing verification/sitemap, GA4 consent proof, robots/noindex for app
  and private routes, metadata/JSON-LD, no duplicate headings, public page screenshots.
- Update PROGRESS/README/runbooks and record any remaining owner gate exactly. No
  completion claim based only on tests or configuration.

## 9. Boundaries

- One-time call packs only (5/€3.99/1 month, 10/€6.99/3 months, 20/€12.99/6 months) and
  expiring credits. Do not add subscriptions, clinic B2B plans, coupons or new prices in
  this launch; the primary checkout's uncommitted B2B billing work is not in scope.
- No WhatsApp/Telegram, additional markets, native apps or large content/SEO expansion.
  The existing full locale list requires a reviewed translation program; the owner must
  confirm whether it is part of this launch.
- No new channels/features that are not needed for production. Reuse the Phase 6 design,
  adapters and services; do not rewrite the platform.
- Do not use synthetic directory records, test calls, fake providers, fake users, fake
  legal identity or fake payment success in the live production path.
- Keep the public repository commercial-analysis-free: pack numbers/product mechanics
  only; no internal pricing/economics strategy. Do not commit credentials or personal data.
- Do not make medical claims, guarantee an appointment, or imply a medical relationship.
  Keep AI disclosure, emergency limits and honest outcomes.

## 10. Starting sequence

1. Read this plan and the existing docs (Phase 6 evidence, `docs/runbooks/pilot-readiness.md`,
   `docs/runbooks/demo-deployment.md`, `docs/stripe.md` if relevant to the existing adapter,
   and `docs/legal/README.md`).
2. Create a clean worktree from `origin/main`; do not touch `/Users/q/Insteadly` or its
   uncommitted B2B billing work. Bring this plan and the legal pack into the branch.
3. Send the owner one consolidated list of the company/legal/provider inputs still missing
   from §3. Work on non-blocked items in parallel.
4. Start 7A/7B/7C; do not wait for directory/provider decisions to fix legal, Firebase,
   Stripe live mode or production data architecture.
5. Progress through 7A–7F. Do not claim production at code-complete, tests green, staging,
   mock mode, test payments or disabled gates. The final report must show the real live
   journey and the evidence required by §8.
