# Insteadly — Progress Register

> Purpose: every new session reads this file first to learn where the project stands.
> **Contract:** [DESIGN.md](DESIGN.md) is the source of truth. Chunk plans derive from it;
> if a plan and the design conflict, the design wins — stop and flag it, don't guess.
>
> **Status legend:** ⬜ planned (not started) · 🔵 in progress · ✅ done (exit criteria met) · ⛔ blocked.

---

## Status at a glance (update every session)

- **MVP (autonomous run):** Stage 1 public foundation merged as PR #28 (`46c23a4`);
  Stage 2 Firebase identity merged as PR #29 (`36288b6`); Stage 3A directory/call cards
  merged as PR #30 (`3661e64`); Stage 3B Stripe test-mode packs/credits merged as PR #31
  (`920f51c`). Real Stripe test-mode purchase and full refund were verified after merge
  (dispute evidence remains unrun). **Stage 4A scheduling/calls/credits/outcomes/
  appointments is merged as [PR #32](https://github.com/artemidius/Insteadly/pull/32)
  (`8bf1034`)** (migration `0007_call_requests_scheduling.sql`; applied set
  `{1,2,4,5,6,7}`; no version 3). **Stage 4B owner-only live translated transcript and
  migration `0008_transcript_segments.sql` merged as
  [PR #33](https://github.com/artemidius/Insteadly/pull/33) (`e53d6bd`)** (applied set
  `{1,2,4,5,6,7,8}`; no version 3). Stage 4 is complete. **Stage 5A notifications +
  audited support merged as [PR #34](https://github.com/artemidius/Insteadly/pull/34)
  (`c257b03`)** (migrations `0009`, `0010`; applied set `{1,2,4,5,6,7,8,9,10}`; version 3
  stays absent). **Stage 5B retention/export/delete/operations merged as
  [PR #35](https://github.com/artemidius/Insteadly/pull/35) (`f7a248c`)** (migration
  `0011_retention_deletion.sql`; applied set `{1,2,4,5,6,7,8,9,10,11}`; version 3 stays
  absent). **Stage 5C SEO/LLM launch measurement + pilot readiness merged as
  [PR #36](https://github.com/artemidius/Insteadly/pull/36) (`bee5612`)** (no migration).
  **All MVP implementation increments (Stages 1–5) are merged; Stage 5 is code complete.**
  No pilot or production launch is claimed: real-phone, G3a/b/c, legal/provider/policy,
  live email, staff credentials, live payment/tax/dispute, production
  deployment/backup/monitoring, Search Console/Bing/GA4/content review and pilot
  sign-offs remain open.
- **Live demo:** <https://insteadly.org> is deployed (2026-12-19) on the existing nginx/TLS
  host. `/en/` is the real public site, `/app/` is the embedded SPA, `/healthz` is 200;
  `/` redirects to `/en/`. Demo mode only: auth off, local storage, stub providers,
  scheduler/calls/packs/transcript/notifications/support/retention/metrics/rate limits off.
  Accounts are disabled (`/app/` shows the safe sign-in-disabled state); enabling them
  requires legal review plus Firebase Admin/auth configuration. The live public site and
  SPA are no longer placeholders. See
  [docs/runbooks/demo-deployment.md](docs/runbooks/demo-deployment.md).
- **Phase 6 Stage 6B (design system + redesigned public site):** merged as
  [PR #40](https://github.com/artemidius/Insteadly/pull/40) (`b4e2bfe`). Adds the shared
  `design-system.css` (SSR + SPA tokens), redesigned public header/footer/hero/cards/steps/
  FAQ/CTA, reviewed Help/About (indexable), and reviewed/versioned/effective-dated
  **provisional** legal pages with placeholder operator `Dohn Doe, Foobar GmbH`
  (`contact@insteadly.org`). Provisional legal pages stay noindex; optional analytics
  stays off until they are non-provisional. No auth, Stripe, mock call data or new locale.
  `make verify` PASS; 124 Vitest tests PASS; 98 Playwright tests PASS. No deploy/live smoke
  was run in that PR.
- **Phase 6 Stage 6C (Firebase auth, app shell and personal dashboard):** implemented on
  `phase6/auth-app`; [PR #41](https://github.com/artemidius/Insteadly/pull/41) open; live deployment is an owner action. Adds the Firebase-only
  customer shell and data-driven `/app/` dashboard, Account/Privacy split, forgot-password
  and verify-email flows, shared `ds-*` auth layout, and the retired legacy order/cookie SPA
  UI (`/dashboard` and `/orders` redirect to `/app/`; `/app/support` stays direct-only with no
  customer navigation link). Adds the isolated, default-off, production-refused
  `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` marker (migration `0012_test_phone_verification.sql`)
  for the Firebase billing blocker; it never sets provider verification or authorizes a real
  call. `make verify` PASS; Postgres-gated Go tests PASS; 137 Vitest tests PASS; 110
  Playwright tests PASS; embedded `make build` PASS. No host deployment, production flip,
  live provider verification, Stripe/mock-data/Resend/final-legal work is claimed. Live
  email/Google, Apple configuration and phone billing remain owner/deployment checks
  recorded in `docs/evidence/phase6c/`.
- **Phase 6 Stage 6E1 (demo directory/search, call cards + assistant, provisional call consent):**
  merged as [PR #44](https://github.com/artemidius/Insteadly/pull/44) (`cd2ee51`). Adds
  `INSTEADLY_DEMO_MODE` (`off`/`mock`, production-refused), the labelled demo directory,
  deterministic demo assistant, separate provisional call/transcript consent scope and the
  persistent Demo data notice. 6E1 deliberately kept calls off.
- **Phase 6 Stage 6E2 (mock calls/transcript/outcomes/appointments + first-run demo):**
  merged as [PR #45](https://github.com/artemidius/Insteadly/pull/45) (`da53ad8`) and live
  verified on 2026-12-19 through the demo composition. Adds the non-dialling mock runner
  (attempt store + transcript sink only), deterministic demo translator, forced mock
  call composition (real scheduler/transcript/appointment/credit/notification
  finalisation), the demo-only 6C test-phone gate, live transcript SSE reuse, the
  idempotent owner-scoped `POST /api/v1/demo/seed`, dashboard seed-once/retry, the demo
  Playwright fixture/spec and `docs/evidence/phase6e/`. Shipping composition stays
  fail-closed; no Resend/email, real provider or final legal claim is made. The live
  evidence is in `docs/evidence/phase6f/live-verification.md`.
- **Phase 6 Stage 6D (Stripe test-mode purchase, credits, receipts and purchase history):**
  merged as [PR #43](https://github.com/artemidius/Insteadly/pull/43) (`7ea314d`) and live
  verified on 2026-12-19 (test purchases, refund, credits, receipts and purchase
  history). Adds
  `INSTEADLY_CATALOGUE_MODE` (`shipping` default, `payment_test` development-only and
  production-refused), the payment-test catalogue adapter derived from the shipping seed
  (inclusive test tax, at-vienna test market, certified `de` language only), the shared
  purchasability rule, public pricing per-pack Buy entries with test-mode/test-market
  notices, CreditsPage pack/market preselection and richer purchase history. The
  `charge.succeeded` receipt/tax metadata path is covered; the shipping seed stays
  fail-closed and calls stay disabled. `make verify` PASS; 144 Vitest tests PASS; 112
  Playwright tests PASS; embedded `make build` PASS. No live-mode payment, live tax or
  consumer-terms approval, or final-production claim is made; the test purchase/refund
  evidence is in `docs/evidence/phase6d/live-verification.md`.
- **Phase 6 Stage 6F (Resend transactional email and launch evidence):** merged as
  [PR #46](https://github.com/artemidius/Insteadly/pull/46) (`ddcf5d2`) and live
  deployed/verified on 2026-12-19 as `ddcf5d2-phase6f`. Adds the
  config-selectable Resend sender (`INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=resend` plus
  the secret `INSTEADLY_RESEND_API_KEY`), presence-only key reporting in the preflight
  and config summary, the checked-in provisional/not-owner-reviewed notification policy
  `deploy/phase6f/notifications-policy.provisional.json`, and notification-preference
  tests for `email_available=true`. Product sender `Insteadly <contact@insteadly.org>`;
  public contact `contact@insteadly.org` (Resend domain `insteadly.org`). The live host
  remains `environment=development`; production notifications/email are now gated by
  the Stage 7E approval/7A legal inputs and remain fail-closed without them. The
  owner-approved live email was delivered from `contact@insteadly.org`; the complete
  record and remaining 6C/6D/6E blockers are in
  `docs/evidence/phase6f/live-verification.md`.
- **Phase:** C0 ✅; **C1 code complete** (live audio + outbound DTMF blocked by Twilio
  trial); **C2 ✅** (Mistral adapters, fake suites green, live smoke passed); **C3 ✅ code
  complete** (call runner + agent engine v0; real-Mistral no-phone live gate passed);
  **C4 ✅ code complete** (streaming VAD/turn-taking, barge-in with Twilio `clear`/`mark`,
  deterministic IVR, hold detection, bounded structured-outcome repair; real-Mistral
  no-phone M1 live gate passed); **C5 ✅ code complete** — Postgres order/scheduler store
  (migrations, `FOR UPDATE`, `SKIP LOCKED`), in-process scheduler (windows, bounded
  concurrency, retry backoff, history-preserving callback requeue), order-status SSE hub +
  endpoint, and the API-key-gated place-call eligibility endpoint. **C6 ✅ code complete** —
  React+TS SPA (register/login, order form, dashboard with SSE), cookie auth (opaque tokens,
  sha256-at-rest, bcrypt), owner-scoped orders, Stripe Checkout + signed webhook + stub
  simulate, `webembed` SPA serving, and the `0002_users` migration. **C7 ✅ code complete** —
  Telnyx Call Control + Media Streams (second telephony adapter), OpenAI Chat Completions
  (alternative Dialogue provider), recording/transcript flags end-to-end
  (`internal/core/recorder`, two mono WAVs + batch transcript via `ports.BlobStore`), and
  notifications (`internal/core/notify` + `notify/{log,webhook}`, `notify.provider=off` by
  default). No port/domain change and no new module dependency; Twilio untouched; every test
  uses in-repo fake HTTP/SSE/WebSocket servers (no live call, no Telnyx/OpenAI account).
  **The full C0–C7 roadmap is code complete.** DESIGN's **real-phone M0 and M1 exits**
  remain blocked by the Twilio trial stripping `<Stream>` (and, for M1, by the unproven
  outbound-DTMF path plus the need for controlled IVR/hold destinations).
- **Giggy adapters: live-verified.** Stage 4 merged as PR #22 (`0dde76b`); the gated real
  live smoke **PASSED**: `LIVE_GIGGY=1 make live-test-giggy` → `TestLiveGiggy` PASS (12.3 s,
  real TTS produced 218 canonical frames → real live STT final contains "guten" → real
  batch STT transcript contains "guten"). TTS uses REST `/v1/text-to-speech`
  (`mode=streaming`, `pcm_24000`) at `Close`; the STT handshake tolerates
  `generation_updated` before `ready`; default voice is `Adler B.`
  (`912cc55b-d819-5eda-9d89-df2ec59bb565`). Stages 1–4 merged (PR #19–#22).
- **Provider switch (Giggy speech + DeepSeek dialogue): COMPLETE and live-verified.** Stage 5
  (DeepSeek dialogue) merged as PR #23; Stage 6 (Giggy TTS modes + STT fast) merged as PR #24
  (`INSTEADLY_GIGGY_TTS_MODE` defaults to `fast` via 303 → keyless signed-MP3 GET → pure-Go
  `go-mp3` decode; `streaming` stays progressive 24 kHz PCM; `TranscribeFile` uses
  `mode=fast`; dep `github.com/hajimehoshi/go-mp3` v0.3.4); Stage 7 retired Mistral and
  switched the active stack to **Giggy STT/TTS + DeepSeek dialogue** (PR #25: Mistral
  config/env/wiring, adapter packages, live harnesses, Makefile target and docs removed —
  git history keeps them; M0/M1 integration fakes use loopback Giggy + DeepSeek servers;
  phone harnesses gate on `LIVE_GIGGY`/`LIVE_DEEPSEEK` + `GIGGY_API_KEY`/`DEEPSEEK_API_KEY`;
  gated `TestLiveDeepSeek` added). Stage 8 (PR #26) raised `audioFeedBuffer` 64→512 so the
  Giggy 10 s STT handshake cannot overflow, paced the M0 live feed, and strengthened the
  DeepSeek smoke script. PR #27 makes the M0 live harness wait for both greeting marks before
  the caller speaks. `make verify` green.
  **Live gates (real keys) after these merges:** `TestLiveGiggy` PASS (both TTS modes +
  batch STT fast; fast 219 frames, streaming 214); `TestLiveDeepSeek` PASS (`capture_info` →
  `finish_call` aborted); `TestLiveM0NoPhone` PASS (`outcome=aborted attempts=1 outbound=536
  hangups=1`); `TestLiveM1NoPhone` PASS (`outcome=aborted attempts=1 clears=1
  outbound_frames=203`).
- **MVP Phase 1 Stage 1 (Phase 1A): merged as [PR #28](https://github.com/artemidius/Insteadly/pull/28) (`46c23a4`).**
  Adds the Go SSR public site at `/en/...`, the reviewed English set
  (`home`, `how-it-works`, `pricing`, `markets`, `safety`) behind the review +
  release-allowlist + origin/host indexability gate, Help/About and legal drafts noindex/
  unlinked, i18n/RTL infrastructure, consent UI + off-by-default public analytics facade,
  host-root robots/per-locale sitemaps/JSON-LD, server-owned read-only pack/market catalogue,
  deterministic calendar-month expiry contract, public read-only catalogue/markets API, and
  the SPA move to `/app/` with legacy `/dashboard`/`/orders` return paths. Local verification:
  `make verify`, the Stage 1 Go race target, `cd web && npm ci && npm test && npm run build`,
  embedded `make build`, and `make web-e2e` (Playwright/axe, loopback only). **No external
  gate is closed:** legal identity/counsel and document review, owner contact for Help/About,
  final consumer/tax/credit wording, GA4 property/privacy review, Search Console/Bing
  verification/submission, canonical origin/domain/DNS/deployment, Firebase/Apple, Stripe
  test mode, directory data and the real-phone M0/M1 gates remain open. Stage 1 adds no
  purchase/checkout, Firebase, directory/call-card or call/transcript behavior. See
  `docs/public-site.md` and `docs/plans/mvp-phase1.md`.
- **MVP Phase 1 Stage 2 (Phase 1B): merged as [PR #29](https://github.com/artemidius/Insteadly/pull/29) (`36288b6`).**
  Adds Firebase Web/Admin identity, server-side ID-token
  verification + one-time hash exchange for the existing opaque session, UID-only user
  mapping, server-authoritative phone sync/verification with a future-route enforcement
  seam, versioned legal acceptance, account/logout/deletion request (immediate provider
  deletion + all-session revocation + email/phone tombstone), reviewed-legal fail-closed
  startup, migration `0004_firebase_identity` (applied set `{1,2,4}`), and the minimal SPA
  router/i18n/RTL/auth/account/phone/deletion surfaces with consent-gated
  `signup_completed`/`phone_verified` analytics. Legacy `auth.mode=cookie` remains a
  development/test compatibility path; production requires Firebase and refuses legacy
  hashes and unavailable legal versions. The optional Admin-SDK emulator smoke was not run
  (`firebase-tools` absent). All Firebase/Google/Apple/reCAPTCHA/Admin-credential/legal/
  GA4/deployment gates remain open; no live provider is called by this stage. See
  [docs/identity.md](docs/identity.md). Verification evidence is in the pull request and
  the dated session log below.
- **MVP Phase 2 Stage 3A (directory/search + call-card form/draft/assistant/confirm): merged as [PR #30](https://github.com/artemidius/Insteadly/pull/30) (`3661e64`).**
  Adds the directory domain/store/import/search, synthetic test-only
  fixture, call-card drafts/validation/explicit consent/phone-gated confirmation, confirmed
  `CallRequest` + candidate snapshot/policy, appointment seam, authenticated `/api/v1`
  routes and `/app/search`, `/app/call-cards*`, `/app/requests*` screens, migration
  `0005_directory_call_cards` (applied set `{1,2,4,5}`; version 3 remains absent), and a
  test-only browser fixture/journeys. Production search/confirmation are fail-closed
  (shipping market/directory gate and separate call-consent scope unavailable); assistant
  defaults `off` and real provider use needs explicit health-data approval. No purchases,
  credits, Stripe checkout/webhooks, ledger, calls, scheduler or appointment creation is
  added. G1/G2/D6/phone/Firebase/deployment gates remain open. See
  [docs/directory-and-call-cards.md](docs/directory-and-call-cards.md).
- **MVP Phase 2 Stage 3B (Stripe test-mode packs, purchases and expiring credits): merged as [PR #31](https://github.com/artemidius/Insteadly/pull/31) (`920f51c`).**
  Adds a separate pack payment port/adapter/webhook
  (legacy `Order.MarkPaid` and `/webhooks/payments/stripe` untouched), server-catalogue
  test Price bindings, idempotent one-time Checkout, purchases with one expiring
  per-purchase lot, append-only grant/reserve/consume/release/expire/refund/adjustment
  ledger, earliest-expiring-first market-scoped reservations, derived balance/ledger/
  purchases APIs, `/app/credits` UI, public pricing CTA and the operator-only
  `cmd/insteadly-credits` CLI/reconciliation report. Migration
  `0006_purchases_credits` is additive; applied set `{1,2,4,5,6}`; version 3 remains
  absent. Production pack checkout remains disabled (market disabled, tax pending);
  normal tests use the in-repo fake Stripe server. **Real Stripe test-mode purchase and
  full refund evidence were run after merge (purchase `0ab421796077c18fc68ac867fea36a58`,
  refund `re_1UoCO6V05U9fZyxlIWZEKi5l`); dispute evidence is still unrun. G4 is not fully
  closed; tax/consumer/refund/credit-expiry terms, legal, production auth, G1/G2, AI
  provider and real-phone gates remain open.** See
  [docs/credits.md](docs/credits.md).
- **Current chunk:** release/deployment — **live demo at <https://insteadly.org>**. All MVP
  implementation stages are merged and Stage 5 is code complete. The public site and SPA
  are deployed; accounts remain disabled in the safest demo mode. Remaining work is
  owner-gate exercise and sign-off, not additional MVP code: live/legal/provider/payment/
  phone/email/staff/retention/backup/monitoring/Search Console and pilot gates.
- **First action of the next session:** review the live demo and the owner gates in
  `docs/runbooks/demo-deployment.md`; enable accounts only after legal review and Firebase
  Admin/auth configuration. Do not claim a pilot or production launch from code/tests/
  preflight. Use `docs/runbooks/pilot-readiness.md` and `docs/runbooks/pilot-smoke.md`;
  keep all open gates explicit.
- **Blockers:** real-phone M0/M1 have NOT been run end-to-end yet (Twilio is operational
  now; Media Streams + outbound DTMF were live-verified on the upgraded account). What the
  phone walk still needs: operator availability, a current public tunnel, the account's
  owned Twilio caller ID (the `.env` `TWILIO_PHONE_NUMBER` is stale), and (for M1) a
  controlled IVR/hold destination. All MVP implementation stages are code complete; the
  current open gates are listed in the status above. Historical C5/C6/C7 constraints were
  superseded by later stages: the Stage 3B call-pack test-mode purchase and full refund
  are verified (dispute unrun); the legacy C6 Order path still uses stub/fake Stripe; the
  Stage 5 notification outbox/retry, rate limits, metrics, retention/deletion, support/
  audit and export are implemented. Local-storage sessions are in memory; production
  distributed limits/deployment and the multi-instance runner draining remain open.
  Operational: `golangci-lint` absent locally (optional; CI installs v2.15.0; the /tmp
  v2.15.0 binary was run with 0 issues); `/usr/bin/make` broken by the Xcode 16.2/macOS 26
  issue — use `/Library/Developer/CommandLineTools/usr/bin/make`. Build/test commands may
  need a `/tmp` GOCACHE/GOMODCACHE/GOPATH in this sandbox (`~/Library/Caches/go-build`,
  `~/go/pkg/mod`, and `~/go/pkg/sumdb` are not writable here). Postgres-tagged tests need
  `CGO_ENABLED=0` while Xcode clang is broken. `make build` now needs Node/npm (the SPA is
  embedded); `make verify` uses the Node-free `make build-go`. Known pre-existing flaky
  test: `TestM1IntegrationHoldResumeWithoutSTT` (historically the legacy fake-Mistral WS
  harness; now the Giggy + DeepSeek integration harness) can flake under high-count parallel
  `-race` runs; it is unrelated to C5–C7 and should get a dedicated stabilization ticket.

---

## Chunk roadmap

| Chunk | Milestone | What it delivers | Plan file | Status |
|---|---|---|---|---|
| **C0** | M0 | Foundation: Go module, hexagon skeleton (domain, all 6 port contracts, config loader, local storage adapter, stub providers, composition root, HTTP API). Zero external deps, zero credentials. | [plans/01-foundation.md](plans/01-foundation.md) | ✅ |
| **C1** | M0 | Twilio telephony adapter (voice-api): webhooks, Media Streams WebSocket, µ-law→PCM16, DTMF. | [plans/02-twilio-telephony.md](plans/02-twilio-telephony.md) | 🔵 code complete; live audio blocked by Twilio trial |
| **C2** | M0 | Mistral adapters for STT / TTS / Dialogue (raw WS/JSON APIs, no Go SDK exists). | [plans/03-mistral-ai.md](plans/03-mistral-ai.md) | ✅ code complete; live smoke passed |
| **C3** | M0 | Call runner + agent engine v0; end-to-end walk: dial owner's mobile, speak through the whole Mistral chain. M0 exit. | [plans/04-m0-e2e.md](plans/04-m0-e2e.md) | ✅ code complete; real-Mistral no-phone gate passed; real phone blocked by Twilio trial |
| **C4** | M1 | Conversation: streaming VAD/turn-taking, barge-in, playback clear/marks, deterministic IVR, hold detection, bounded structured-outcome repair. | [plans/05-conversation.md](plans/05-conversation.md) | ✅ code complete; real-Mistral no-phone gate passed; real phone blocked by Twilio trial |
| **C5** | M2 | Orchestration: order store on Postgres, scheduler (windows, retries, callback re-scheduling), status API + SSE, place-call. | [plans/06-orchestration.md](plans/06-orchestration.md) | ✅ code complete; make verify + test-postgres green |
| **C6** | M3 | Web app (React+TS): registration, payments (Stripe), order form, dashboard. | [plans/07-web-app.md](plans/07-web-app.md) | ✅ code complete; make verify + npm build/test + webembed + test-postgres green; no real Stripe charge; Twilio/live-phone + Q5 deployment blockers remain |
| **C7** | M4 | Swapability proof + hardening: Telnyx Call Control + Media Streams (second telephony adapter), OpenAI dialogue (alternative AI provider), recording/transcript flags end-to-end, notifications. | [plans/08-swapability.md](plans/08-swapability.md) | ✅ code complete; make verify + swapability + recording-matrix + test-postgres green; no live Telnyx/OpenAI call |

Chunk plans are written **one chunk ahead** in the same style as the C0 plan (scope,
preconditions, exact contracts, steps with verify commands, test plan, definition of done).
C4's plan (`plans/05-conversation.md`) is approved and implemented; its no-phone live gate is
the only remaining C4 exit evidence. The real-phone M0/M1 exits still wait on the Twilio
account upgrade (and, for M1, controlled IVR/hold destinations).

---

## Session log (most recent first)

### 2026-12-19 — Stage 6F Resend email and launch preparation (Europe/Vienna)

- Implemented the 6F code/config/test/docs portion from clean `origin/main` (`da53ad8`) on
  branch `phase6/email-launch`; copied the approved plan to
  `docs/plans/6f-email-launch.md`. No host deployment, production flip, live Resend call,
  real email or real user data was performed; the owner handles deployment and live
  verification.
- Added `internal/adapters/email/resend` implementing `ports.EmailSender`: fixed template
  (from/to/subject/text/optional html), bearer API key, stable outbox ID as Resend
  `Idempotency-Key`, disabled redirects, bounded bodies, Resend message ID parsing, safe
  error classes and no secret/recipient/subject/body/provider-body in errors or logs.
- Added `notifications.email_provider=resend` and secret `INSTEADLY_RESEND_API_KEY`
  (registered, trimmed/rejecting whitespace/control, required only for resend), safe
  presence-only summary/preflight fields, sender validation supporting
  `Insteadly <contact@insteadly.org>`, and app composition wiring with no stub fallback.
  Production notification/support refusal and the 6E demo/6D payment_test guards are kept.
- Added the development-only, not owner/counsel reviewed
  `deploy/phase6f/notifications-policy.provisional.json`
  (`PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed`, in-app on/email off) and updated
  policy-loader comments and notification docs. Added
  `docs/evidence/phase6f/local-verification.md` (live deployment evidence is an owner
  action).
- Updated legal identity/public contact to `contact@insteadly.org` and the product sender
  to `Insteadly <contact@insteadly.org>` in operative docs; added README env/status,
  PROGRESS/plan row, notifications docs, demo-deployment and secrets runbook updates.
- Fixed the request-detail subtitle that contradicted the live transcript (`requests_body`
  now says the final transcript appears below when captured) with a web test expectation.
- Tests: focused `go test -race` (resend/config/notifications/app/httpapi/publicsite/preflight)
  PASS; `DEVELOPER_DIR=/Library/Developer/CommandLineTools make verify` PASS (full race
  suite, dep guard, Node-free build; golangci-lint absent); web typecheck, 151 Vitest tests
  and Vite build PASS; full Playwright 115 tests PASS (including the fake-sender
  `email_available=true` toggle/save/reload persistence check); final
  `make build` PASS (embedded SPA, run after verify/e2e). No console errors or unexpected
  failed same-origin requests in the notification check.
- **Remaining owner actions:** deploy the 6F artifact with the documented host base
  env/policy/secret drop-in, run preflight and live desktop/mobile verification, record
  redacted screenshots and the owner-approved live email evidence in
  `docs/evidence/phase6f/deployment.md`, and open PR/merge accordingly. No production
  readiness is claimed.

### 2026-12-19 — Stage 6B shared design system and redesigned public site (Europe/Vienna)

- Implemented the approved 6B plan from clean `origin/main` (`112fe14`) on branch
  `phase6/design-public`; the plan file was committed first as
  `docs/plans/6b-design-public.md`.
- Added `internal/publicsite/assets/design-system.css` with brand/semantic tokens, fluid
  type, logical-property components, opt-in `.ds-*` classes and reduced-motion handling.
  The SSR layout links it before `site.css`; `web/src/styles.css` imports the same file
  (with Vite `server.fs.allow`) and no longer redeclares core tokens. Contract tests guard
  tokens, components, the layout order, the SPA import and the absence of duplicated tokens.
- Rebuilt the SSR public site around one page-title H1, page header treatment (eyebrow,
  accent title line, lead, actions), structured cards/steps/FAQ/CTA/notice blocks,
  grouped header/footer navigation, language switcher, brand icon and the existing consent
  dialog with its IDs, storage key/version and CTA hooks preserved. Public actions validate
  against reviewed page IDs or `/app/`, `/app/sign-in`, `/app/sign-up`, `/app/credits`.
- Rewrote all marketing/Help/About content and added reviewed, versioned,
  effective-dated provisional legal pages with the exact placeholder identity
  `Dohn Doe, Foobar GmbH` and contact `contact@insteadly.org`. Legal pages are noindex
  and footer-linked; Help/About are indexable; analytics remains off while privacy/cookies
  are provisional. Pack cards remain server-rendered from `ActivePacks`; the pack-fact guard
  still passes. No auth, Stripe, mock data or new locale was added.
- Updated Go and web tests plus Playwright lists/loops for Help/About, legal pages,
  no-JS 320px navigation, mobile/RTL overflow, pricing CTA hrefs and visual evidence.
- Verification: `go test -race ./internal/publicsite/...` PASS; `make verify` PASS
  (race suite, dependency guard, Node-free build; optional golangci-lint skipped because
  not installed); `cd web && npm ci && npm run typecheck && npm test && npm run build` PASS
  (124 tests); `make build` PASS; `cd web && npm run test:e2e` PASS (98 Playwright tests,
  including axe, no-JS, mobile/RTL and visual capture). Manually inspected the final site
  in Chrome at 1440, 768, 390 and 320px; 17 screenshots live under
  `docs/evidence/phase6b/`. No console errors or failed same-origin requests were observed.
- **Remaining exit gate:** owner visual approval of the home/pricing desktop+mobile set.
  The live smoke/publish step runs after merge/deploy and was not performed here.

### 2026-12-19 — Live demo deployed at insteadly.org (Europe/Vienna)

- Built the embedded SPA from clean `origin/main` (`9680a02`) with `make build` (not a
  verification build), verified `/` → `/en/`, `/en/` real site, `/app/` embedded SPA and
  `/healthz` locally, then cross-compiled the Linux binary with the same `webembed` tag.
- Deployed to the existing owner-managed nginx/TLS host as systemd service `insteadly`,
  replacing only the `insteadly.org` placeholder vhost. The domain/DNS already pointed at
  the host; no DNS change was needed. The old vhost and placeholder are backed up in
  `/var/backups/insteadly-20261219/`. Other sites on the host were untouched.
- Live runtime is the safest demo: `environment=development`, `auth.mode=off`, local
  storage, stub payments/telephony/dialogue/STT/TTS, and calls/scheduler/packs/transcript/
  notifications/support/retention/metrics/rate limits off. No live provider or real data.
- Auth-off `/app/` initially called `/api/v1/auth/me` and produced a 501 console error.
  Fixed the SPA to skip the auth probe when the server says auth is off, added a frontend
  regression assertion, rebuilt/redeployed. Verified live `/app/` has no console errors and
  only successful requests. Screenshots/runbook recorded under `docs/evidence/` and
  `docs/runbooks/demo-deployment.md`.
- **Not a pilot or production launch.** Accounts remain disabled; enabling them requires
  owner legal review plus Firebase Admin/auth configuration. Live email, Stripe,
  telephony/speech/dialogue/translation, support staff, retention/backup/monitoring,
  Search Console/GA4 and all carried live/pilot gates remain open.

### 2026-12-19 — MVP Stage 5C merged; Stage 5 code complete ([PR #36](https://github.com/artemidius/Insteadly/pull/36), Europe/Vienna)

- Merged [PR #36](https://github.com/artemidius/Insteadly/pull/36) (`bee5612`) after
  independent approval and green CI. Implemented 5C only on `feat/mvp-phase5c` from merged 5B (`f7a248c`), with **no
  migration** (version 3 still absent), no product/payment/call/credit/transcript/
  notification/support/retention behavior change and no indexability or public-content
  change. Only the reviewed English Stage 1 pages remain indexable.
- Added tests locking the reviewed/noindex boundary: private `/app` routes
  (`notifications`, `appointments`, `support`, account/export and API) are noindex/
  no-store or robots-disallowed and absent from sitemaps, hreflang, JSON-LD, robots allow
  rules and public navigation; unreviewed locale fixtures stay noindex/unlisted; origin/
  host fail-closed behavior remains.
- Added owner-run [SEO measurement](docs/runbooks/seo-measurement.md) and
  [prompt-baseline](docs/seo/prompt-baseline.md) templates (Search Console/Bing/GA4/
  crawler/referral/prompt steps, no guarantees, no live calls, no health/PII), the
  read-only `cmd/insteadly-preflight` report (local `OpenReadOnly`/Postgres migration
  read helpers; no migration or provider call; owner gates printed open), and the
  isolated deterministic pilot smoke (`web/e2e/pilot.spec.ts`) with a pilot-only fixture
  mode (fake email capture, staff/grant fixture, synthetic retention policy, mutable
  clock, synthetic active-attempt/deletion-block and kill-switch hooks). It covers the
  synthetic purchase/call/appointment, exact notification/email/preferences/bounce,
  support/transcript/audit/denial, export/IDOR, credit-expiry+retention+hold/financial
  retention, provider-once deletion with session revocation/active-call wait/proof/idempotence
  and the actor/reason-gated dialing switch.
- Added [pilot readiness and sign-off owners](docs/runbooks/pilot-readiness.md) and
  [pilot smoke checklist](docs/runbooks/pilot-smoke.md), runbook command/link checks,
  and updated README/stage register/public-site/architecture docs. No pilot or production
  launch is claimed; every live/legal/provider/payment/phone/retention/support/backup/
  monitoring/SEO gate remains open.
- Evidence: `make verify` PASS (race suite, dependency guard, Node-free build; its
  optional golangci-lint step was skipped because the binary was not installed);
  targeted 5C race tests PASS; `make test-postgres` PASS; `npm test` 122 tests PASS;
  `npm run typecheck` and `npm run build` PASS; `make web-e2e` 59 tests PASS (including 7
  pilot tests); pinned `golangci-lint v2.15.0` 0 issues. No live Search Console/Bing/GA4/
  crawler/email/Stripe/telephony/LLM/Firebase/backup call was made.

### 2026-12-19 — MVP Stage 5B retention/export/delete + operations merged (Europe/Vienna)

- Merged [PR #35](https://github.com/artemidius/Insteadly/pull/35) (`f7a248c`) after
  independent review fixes and green CI. Implemented 5B only on `feat/mvp-phase5b`: `0011_retention_deletion.sql` (holds/runs/
  deletion state+steps/export audit/restrictions/retention lease, nullable request FKs
  with `ON DELETE SET NULL`, scan indexes; no seeds/periods/version 3) and the applied set
  `{1,2,4,5,6,7,8,9,10,11}`. Stage 5A notification/support semantics, call/credit/
  transcript rules and legacy Order behavior are unchanged.
- Added `internal/core/dataprivacy` (fail-closed versioned owner/counsel policy with
  explicit export-scope flags, dry-run plan, bounded leased retention, holds, account-
  deletion data state machine/proof, synchronous owner export) with local/Postgres stores.
  Stage 2 provider-first deletion is extended, never re-called; active calls are cancelled
  and waited; financial rows are retained and request references detached.
- Added `POST /api/v1/account/exports` (fresh reauth + confirm, versioned attachment,
  no-store/nosniff, audit row without content, no server copy) and the account export UI;
  audited reversible call/checkout restrictions enforced in scheduling/checkout; default-
  off in-process HTTP rate limits with `429`/`Retry-After`; optional loopback metrics
  listener with fixed labels; backup/restore scripts and `make test-backup-restore` local
  drill; `cmd/insteadly-retention`, support `restrict|release|audit list`, and read-only
  `insteadly-credits report`; runbooks under `docs/runbooks/`.
- Evidence is recorded on [PR #35](https://github.com/artemidius/Insteadly/pull/35). Live gates remain open: retention/export legal
  periods and scope, production staff/credentials, production backup/encryption/off-site/
  restore and monitoring/alerting, trusted-proxy/distributed limits, real email/provider,
  Firebase/phone/telephony/LLM/translation/Stripe/GA4 live runs. No 5C/SEO/pilot work, real
  data, credentials or production operation is added.

### 2026-12-19 — MVP Stage 5A notifications + audited support merged (Europe/Vienna)

- Merged [PR #34](https://github.com/artemidius/Insteadly/pull/34) (`c257b03`) after
  independent review fixes and green CI. Implemented Stage 5A only: `0009_notifications.sql` (events, preferences, in-app read
  model, email outbox, keyed suppressions, source watermarks/lease, source scan indexes)
  and `0010_support_audit.sql` (staff allowlist, JIT grants, append-only content-free
  audit with an UPDATE/DELETE trigger); applied set `{1,2,4,5,6,7,8,9,10}`, no version 3.
- Added `internal/core/notifications` exact event sweeps, reviewed-policy loader, owner
  preferences/in-app reads, retry/lease/idempotent email worker, keyed suppression
  feedback and fixed generic templates; `internal/adapters/email/{log,fake}` only (fake
  test-only, never config-selectable); local/Postgres notification stores and sources;
  optional periodic `ExpireDueAll` wiring (off by default).
- Added `internal/core/support` allowlist + JIT grant authorization, no self-grant,
  TTL ceiling, least-privilege metadata/credit/transcript views and audit-before-return;
  local/Postgres support stores and append-only audit; GET-only no-store/nosniff HTTP
  routes; owner notification routes; `cmd/insteadly-support` and `cmd/insteadly-notify`;
  notification centre/preferences, appointments view and staff support view in the SPA.
- At that stage notifications/email/support defaulted off and were refused in production;
  Stage 7E PR1 later replaces only the notification refusal with explicit approval/7A
  legal gates (support stays refused). No live email
  provider/domain/credential, staff account/credential, provider webhook, 5B retention/
  export/delete/ops, 5C SEO/pilot, legal/consent/retention period or hard-coded policy
  default is added. Legacy Order notify, call/credit/transcript semantics, public
  indexability and prior tests are unchanged. Evidence is recorded on the 5A PR; live
  gates remain open.

### 2026-12-19 — MVP Stage 4B merged; Stage 4 complete (Europe/Vienna)

- Merged [PR #33](https://github.com/artemidius/Insteadly/pull/33) (`e53d6bd`); all four
  CI jobs were green and the independent review approved after the live-ordering fix.
  Implemented Stage 4B only: `TranscriptSegment`/translation-state domain, `TranscriptStore`
  + `Translator`/`TranscriptSink` ports, owner-only `internal/core/transcript` service
  (bounded queue/overflow marker, per-request sequence, retention read filter, translation
  lease/retry worker, snapshot-first hub), deterministic test translator fake and
  provider-gated OpenAI/DeepSeek translator adapter, optional non-blocking agent
  final-utterance sink (playback-confirmed assistant text and accepted final STT only),
  `0008_transcript_segments.sql`, local/Postgres stores, owner transcript JSON + SSE routes,
  and the `/app/requests/:id` transcript panel with machine-translation labels/states.
- Migration 0008 is additive; current applied set `{1,2,4,5,6,7,8}`, version 3 absent. No
  4A scheduling/credit/outcome/appointment/cancel semantics changed; no legacy Order rows,
  no audio/recorder, no transcript text in logs/URLs/storage/analytics, no Stage 5
  deletion/export/notifications/support work.
- Stage 4B env uses `INSTEADLY_CALL_TRANSCRIPT_ENABLED`/`INSTEADLY_CALL_TRANSCRIPT_RETENTION`
  because the plan's `INSTEADLY_TRANSCRIPT_ENABLED` name already controls the legacy C7
  recording transcript; the plan-named pair is accepted as an alias only when retention is
  also configured. Translator defaults `off`; real use requires explicit health-data
  approval plus existing provider configuration. Shipping composition still has capture off
  and no reviewed retention/call-consent scope.
- Verification: `make verify` green with CI-pinned golangci-lint v2.15.0 (0 issues), full
  race suite, dependency guard and Node-free build; 4B targeted race green;
  `make test-postgres` green (Docker testcontainers); web `npm test` (21 files / 110 tests),
  `npm run typecheck`, `npm run build` green; `make web-e2e` green (51 Playwright/axe tests,
  including the 4B transcript journey). All live/provider/real-phone/G3a/b/c/G1/G2/D6/G4
  and legal/retention/support gates remain open and unrun; no live translation/provider
  call or real clinic call was made.

### 2026-12-18/19 — MVP Stage 4A merged (Europe/Vienna)

- Stage 4A call-request scheduling, existing-engine reuse through the `call_attempts`
  composition, credit reserve/consume/release, structured outcomes, tool-confirmed
  appointments, owner cancellation, durable kill switch, APIs/SSE/UI and migration
  `0007_call_requests_scheduling.sql` merged as PR #32 (`8bf1034`). The final code passed
  all four CI jobs and multiple independent review rounds covering provider trust
  boundaries, durable cancel precedence, crash-safe two-phase finalization, recovery,
  reservation eligibility, profile/timezone persistence, legacy JSON and no 4B scope.
- Open gates unchanged: real-phone M0/M1, G3a/b/c, G1 legal/call consent, D6/provider
  approval, G2 directory, G4 terms/refund/dispute, production auth/deployment,
  retention/support. Stage 4B live translated transcript and migration 0008 remain to be
  implemented; no gate is closed by 4A.

### 2026-12-18/19 — MVP Stages 1–3 merged and Stage 3B real Stripe test-mode verification (Europe/Vienna)

- Completed the autonomous team increments: Stage 1 public foundation merged as PR #28
  (`46c23a4`); Stage 2 Firebase identity/consent/account merged as PR #29 (`36288b6`);
  Stage 3A directory/call cards merged as PR #30 (`3661e64`); Stage 3B test-mode packs,
  purchases, expiring lots/ledger and credits UI merged as PR #31 (`920f51c`). The primary
  checkout's unrelated uncommitted work was never read or modified; every migration
  assertion uses the exact non-contiguous set and no version-3 file was created.
- Each stage was implemented and reviewed through the team process; all four CI jobs
  (lint, race tests, build/smoke, browser/axe) passed on each final PR head. Local
  verification included `make verify`, `make test-postgres` (Docker/testcontainers), SPA
  tests/typecheck/build, and `make web-e2e` (48 tests at 3B, including fake-Stripe
  purchase/refund/chargeback journeys, axe, mobile, synthetic RTL and keyboard coverage).
- Stage 3B real gated Stripe test-mode run (after review, using the test-scoped credential):
  test-mode Products/Prices were active, one-time EUR, `livemode=false`; a real
  Stripe-hosted Checkout purchase completed for the 5-call pack (checkout session
  `cs_test_a0vRHEf6wCYaq3QnJDQWedPJi1Cw2i9ol26YnHWzIrpVJjMyE4vuf0paim`, payment intent
  `pi_1UoCNOV05U9fZyxlYMTQzo4u`, purchase `0ab421796077c18fc68ac867fea36a58`). The signed
  webhook granted exactly one lot/5 credits with a grant ledger entry and receipt; the UI
  showed `Purchase confirmed`. A full test refund
  `re_1UoCO6V05U9fZyxlIWZEKi5l` (€399) was forwarded via `charge.refunded`; the purchase/lot
  became Refunded, available credits 0, and a refund ledger entry appeared. Managed
  Payments was disabled per test session because the account defaults to it and the test
  Products have no tax code (final tax/Managed Payments/live setup remains open).
- The real run exposed and fixed two integration defects before merge: real Stripe
  reconciliation had relied on an expanded fake shape (now explicitly retrieves
  PaymentIntent/Charge/Dispute), and the test Checkout needed
  `managed_payments[enabled]=false`. The Reviewer re-reviewed both. No live mode, live
  charge, real card data or real user was used. **Dispute evidence is still unrun; G4 is
  not fully closed.** The Stage 3B real fixture/listener were stopped after use.
- Next: Stage 4 scheduling, calls, appointments and live translated transcript. Open gates
  remain legal/identity, G1/G2, tax/consumer/refund/credit-expiry, production
  auth/deployment, real phone, AI provider/data protection and full Phase 4 deletion.

### 2026-12-18/19 — MVP Stage 2 (Phase 1B) identity/consent/account session (Europe/Vienna)

- Implemented `docs/plans/mvp-phase2.md` on `feat/mvp-phase2` from the merged Stage 1 line;
  no primary-checkout work was read or touched and no `.firebase`/credential was copied.
- Server: identity/legal ports and domain, local/Postgres identity stores, Admin SDK
  verifier adapter + test fake, fixture legal source, `FirebaseService` exchange/sync/
  consent/deletion, strict config/Firebase env, fail-closed production app checks, and the
  Stage 2 HTTP surface. The dedicated `requireAccountSession` is used only by
  `/api/v1/account/*`; legacy off-mode order passthrough, cookie mode and Stage 1 public
  URLs are preserved. `auth.mode=firebase` wires no password hasher and legacy password
  routes return `404`.
- Data: migration `0004_firebase_identity.sql` only; applied set is `{1,2,4}` (version 3
  reserved/untouched). Tagged tests cover the Stage 1→4 path and a later synthetic 3
  applying after 4 without re-applying 4.
- Legal/account: required privacy+terms manifest, reviewed-only source, fixture-only data,
  server-owned acceptance records, production legal/legacy-password guards, UID-only and
  email-conflict rules, one-time token hashes, provider deletion before local scrub, all-
  session revocation, tombstones and Phase 4 boundary.
- Web: minimal history router, keyed English i18n/RTL seam, in-memory Firebase Web SDK,
  sign-in/sign-up/consent/account/phone/deletion screens, 404/guard states, consent-gated
  `signup_completed`/`phone_verified`, logical CSS. Browser coverage uses a test-only Go
  fixture with the fake identity provider resolver, fixture legal source, seeded app
  sessions and intercepted Firebase endpoints; no live provider is contacted.
- Verification (all final runs):
  - `PATH=/Library/Developer/CommandLineTools/usr/bin:$PATH make verify` → green
    (`gofmt`/`go vet`; golangci-lint optional target skipped because the binary is not
    installed locally; full race suite; core dependency guard; Node-free build).
  - `CGO_ENABLED=0 go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...`
    → `0 issues` (the local `/usr/bin/make` lint target skips when no binary is installed).
  - targeted `go test -race -count=1` for core auth/config/publicsite, identity/legal
    adapters, local storage, httpapi and app → ok.
  - `PATH=/Library/Developer/CommandLineTools/usr/bin:$PATH make test-postgres` → green
    (Docker/testcontainers; migration, identity, race, deletion and legacy auth tests).
  - `cd web && npm test && npm run typecheck && npm run build` → 90 tests green (after the
    review follow-up; `npm ci` was run before the follow-up), typecheck clean, bundle built.
  - `PATH=/Library/Developer/CommandLineTools/usr/bin:$PATH make web-e2e` → 37 browser
    tests green (existing public suite + new auth/account/analytics/axe/RTL cases;
    loopback-only).
  - Optional Firebase Auth emulator smoke was **not** run: `firebase-tools` is absent
    (Java 21 is present). It remains optional and needs a pinned emulator CLI.
- PR #29 review follow-up: sign-in/sign-up now refresh client-config before entering
  `/app/consent`; legal checkbox state is keyed by `document_id`+`version`; account
  acceptance refreshes config+consents after a `consent_required` conflict and requires a
  new explicit click; terminal consent retries after email/password sign-up best-effort
  delete the just-created Firebase identity (Google/Apple are not deleted). Added tests for
  version changes, refresh paths, account conflict refresh, terminal cleanup, invalid
  analytics `method`, phone quota/reCAPTCHA UI and phone-number log absence. Final SPA
  suite: 90 tests; browser suite: 37 tests.
- Environment note repeated: `/usr/bin/make` is broken by the local Xcode 16.2/macOS 26
  issue; the documented working `/Library/Developer/CommandLineTools/usr/bin/make` was
  used. `golangci-lint` is not installed globally; the CI-pinned v2.15.0 binary was run
  through `go run` with `CGO_ENABLED=0` because Xcode clang is unavailable.
- Open gates remain exactly those in [docs/identity.md](docs/identity.md), including
  Firebase project/providers/authorized domains, Google/Apple/phone/reCAPTCHA, Admin
  credentials/secret manager, legal/counsel versions, GA4 review, production deployment
  and rate limiting. No live gate was closed; PR: https://github.com/artemidius/Insteadly/pull/29.

### 2026-12-17 — Live-gate robustness (Stage 8) session (Europe/Vienna)

- Implemented `docs/plans/live-gate-fixes.md` on `feat/live-gate-fixes` from `main`
  (`22d818d`). The plan file is committed with the PR.
- Listener: `audioFeedBuffer` 64 → 512 (~10.24 s @ 50 fps) in
  `internal/core/agent/listen.go`; the comment now names Giggy's 10 s STT handshake timeout,
  so a first utterance started during the handshake cannot overflow inbound consumption.
  This is the only product-code change.
- Tests: added `TestListenerSlowHandshakeDoesNotOverflow` (blocked handshake, 127 accepted
  frames > the old 64-frame queue; asserts one contiguous ordered feed window) and updated
  the stale "64-frame queue" comment in `TestListenerDelayedHandshakeDrainsEveryAcceptedFrame`.
- Live harnesses: M0 runs `run.Run` in a goroutine and feeds frames paced at 20 ms/frame via
  the shared `feedPacedWhileRunning` helper; `TestLiveDeepSeek` now asks the model to end the
  call as `aborted` and asserts `res.Outcome.Kind == domain.OutcomeAborted`.
- `docs/plans/README.md` Stage-8 row left `pending` for the Orchestrator to mark merged;
  `internal/app/data/` remains untracked and was not committed.
- Commands run:
  - `go test -race -count=1 ./internal/core/agent/` → ok (includes the new slow-handshake test).
  - `go vet ./...` → clean.
  - `go test -race -count=1 -run 'TestLiveM0NoPhone|TestLiveDeepSeek' -tags '' ./internal/app` → ok (no tests to run; compile-only).
  - `go test -tags live -count=1 -run '^$' ./internal/app` → ok (compile-only; no live call).
  - `make verify` → green: gofmt/vet clean, golangci-lint skipped (not installed), race tests
    all packages, `OK: core imports no adapters`, `build-go`.
  - No-env boot (`env -i` with a temp local dir, `GET /healthz`) → 200 `status:ok`, all
    providers `stub` except `storage:local`/`auth:off`/`notify:off`.
- No real provider traffic and no live-test run was performed in this stage.
- Remaining: open the PR against `main`; the Orchestrator reruns the live gates after merge
  and marks the Stage-8 row merged.

### 2026-12-17 — Retire Mistral, switch to Giggy + DeepSeek (Stage 7) session (Europe/Vienna)

- Implemented `docs/plans/provider-switch.md` on `feat/provider-switch` from `main`
  (`5427a56`). The plan file is committed with the PR.
- Config: removed `Config.Mistral`, the Mistral structs/validation/`Summary` keys, the nine
  `INSTEADLY_MISTRAL_*` registry entries/defaults, and the Mistral base-URL trim. Enums are now
  STT/TTS `{stub, giggy}` and dialogue `{stub, openai, deepseek}`. Removed the Mistral config
  tests; kept the Giggy-key-required cases and dropped only the two "mistral tts/stt without
  giggy key" blocks.
- Wiring: `buildSTT(cfg.STT, cfg.Giggy, log)`, `buildTTS(cfg.TTS, cfg.Giggy, log)`,
  `buildDialogue(cfg.Dialogue, cfg.OpenAI, cfg.DeepSeek, log)`; removed the Mistral cases and
  imports. `app_test` now covers Giggy+DeepSeek wiring and missing-key rejection.
- Integration fakes: removed `fakeMistral`; `integrationHarness` now holds `speech *giggyFake`
  + `chat *fakeDeepSeek`. The new loopback DeepSeek SSE server serves `/chat/completions` and
  parses only messages/tools. `giggyFake` gained `sttFinals` (per-connection final) and
  `ttsDelay` (streaming path only); the M1 barge-in test runs on Giggy streaming TTS while the
  other M1 tests stay on fast. Dropped the Mistral `context_bias` hint assertion; the STT
  language check now reads the Giggy start frame.
- Deleted `internal/adapters/{stt,tts,dialogue}/mistral` (42 files),
  `internal/app/mistral_live_test.go`, and `docs/mistral.md`; removed `live-test-mistral` and
  added `live-test-deepseek`.
- Live harnesses: M0/M1 no-phone use real `ttsgiggy` (fast) + `sttgiggy` + `dialoguedeepseek`,
  gated on `LIVE_GIGGY`/`LIVE_DEEPSEEK` + `GIGGY_API_KEY`/`DEEPSEEK_API_KEY`. The phone
  harnesses assert `stt=giggy`, `tts=giggy`, `dialogue=deepseek` and document the
  `INSTEADLY_*` operator exports. Added `internal/app/deepseek_live_test.go` with the gated
  `TestLiveDeepSeek` smoke (chat → one `capture_info` tool call → tool result → `finish_call`
  outcome) and the moved `captureInfoLiveTool`/`liveOutcomeSchema` helpers.
- Docs: README (active stack, enums, env table, live targets, deps, adapter tree),
  `docs/architecture.md` (provider list, retired-Mistral section, history rows), DESIGN
  Stage-7 note, `docs/agent.md` live recipe, PROGRESS; `docs/plans/README.md` Stage-7 row left
  `pending` for the Orchestrator.
- Commands run:
  - `go test ./internal/core/config/...` → ok.
  - `go test ./internal/app/ -run 'TestM0Integration|TestM1Integration|TestGiggySwapability|TestIntegrationSession' -count=1` → ok.
  - `go test ./internal/app/ -count=1 -race` → ok.
  - `go vet -tags live ./internal/app/...` → clean (compile-only; no live run).
  - `make verify` (working `/Library/Developer/CommandLineTools/usr/bin/make`) → green:
    gofmt check, `go vet`, golangci-lint skipped (not installed), race tests all packages,
    `OK: core imports no adapters`, `build-go`.
  - No real provider traffic and no live-test run was performed in this stage.
- Remaining: open the PR against `main`; the Orchestrator runs the gated live tests after merge
  and marks the Stage-7 row merged. `internal/app/data/` remains untracked and was not
  committed.

### 2026-12-17 — Giggy TTS modes + STT fast (Stage 6) session (Europe/Vienna)

- Implemented `docs/plans/giggy-tts-modes.md` on `feat/giggy-tts-modes` from `main`
  (`1c5128b`). The plan file is committed with the PR.
- Config: `GiggyTTS.Mode`, default `fast`, `INSTEADLY_GIGGY_TTS_MODE` (verbatim enum), enum
  validation, `Summary()` exposes `giggy.tts.mode`, and `buildTTS` passes the mode.
- TTS adapter: `Config.Mode` (`""` → `fast`, invalid rejected); mode-derived output format
  (`fast` → `mp3_24000_160`, `streaming` → `pcm_24000`). Fast flow is 303 → stop redirects →
  fresh keyless `GET Location` → bounded (8 MiB) pure-Go MP3 decode (stereo 16-bit LE,
  left channel, 24 kHz check) → existing resampler/framer/emit. Streaming PCM path and
  `audio.go` are unchanged; `Abort`/`Close`/caps/lifecycle are shared.
- STT: `TranscribeFile` uses `mode=fast` (fixed constant; no new config knob).
- Tests: config default/override/invalid/Summary; fast fake suite (body, keyless artifact
  GET, 200/missing-Location/artifact-non-2xx/oversize/wrong-rate/malformed mapping, abort
  during GET, mode validation); streaming suite pinned to `Mode:"streaming"`; fixture decode
  test (24 kHz, stereo `L==R`, duration ±10%); app integration default fast 303+MP3 and a
  streaming variant; gated live smoke loops both TTS modes (edited only).
- Dep: `github.com/hajimehoshi/go-mp3` v0.3.4. Committed fixture
  `internal/adapters/tts/giggy/testdata/fast_mono_24k.mp3` (0.504 s mono 24 kHz 160 kbps
  sine, generated once with ffmpeg/libmp3lame; exact command in `testdata/README.md`).
- Docs: `docs/giggy.md`, `README.md` env table/provider notes/deps; plan amendment for the
  fixture generator; `docs/plans/README.md` Stage-6 row intentionally left `pending`.
- Commands run:
  - `go test ./internal/core/config/ -run Giggy -count=1` → ok.
  - `go test ./internal/adapters/tts/giggy/ -race -count=1` → ok.
  - `go test ./internal/adapters/stt/giggy/ -race -count=1` → ok.
  - `go test ./internal/app/ -run Giggy -count=1 -race` → ok.
  - `go vet -tags live ./internal/app` → ok.
  - `CGO_ENABLED=0 go build ./...` → ok.
  - `make verify` (working `/Library/Developer/CommandLineTools/usr/bin/make`; `/usr/bin/make`
    is broken by the Xcode 16.2/macOS 26 issue) → green: lint (go vet; golangci-lint absent),
    race test all packages, `check-deps`, `build-go`.
  - No-env boot smoke (clean env, temp dir, `bin/insteadly`): `/healthz` → status ok, all
    providers `stub`; shutdown clean.
- Remaining: open the PR against `main`; no real provider traffic or live smoke was run.
  `internal/app/data/` remains untracked and was not committed.

### 2026-12-17 — Giggy live smoke pass (Orchestrator, Europe/Vienna)

- Ran the gated live smoke after merging Stage 4 (PR #22, `0dde76b`):
  `LIVE_GIGGY=1 make live-test-giggy` → `TestLiveGiggy` **PASS** (12.3 s): real Giggy TTS
  produced 218 canonical frames → real live STT final contained "guten" → real batch STT
  transcript contained "guten". No secrets/transcripts logged.
- Earlier live runs (pre-fix) exposed the WS `stream-input` 503 and the STT handshake order
  (`generation_updated` queued/processing before `ready`); both fixed in Stage 4. Cloudflare
  TTS WS 503 is bypassed by REST `mode=streaming` `pcm_24000` + the existing resampler.
- Real-phone M0/M1 remain: Twilio works now, but a working dialogue provider is still needed
  (Mistral returned 402 billing earlier) and the phone harnesses require all three AI
  providers to be `mistral`.

### 2026-12-17 — Giggy Stage 4 (live-protocol fixes) session (Europe/Vienna)

- Implemented `docs/plans/giggy-live-fixes.md` on `feat/giggy-live-fixes` from `main` @
  `a97446a` (PR pending; plan file committed with the PR). Constraints honored: no
  port/domain change, no new Go deps, no edits to telephony/Twilio, dialogue, runner/agent,
  scheduler, web UI, or the Mistral adapters; `INSTEADLY_*` only in app config; default tests
  all fake (loopback `httptest` HTTP for TTS, WS for STT); the gated live smoke was **not**
  run; the stray untracked `internal/app/data/` was left out.
- **TTS (`internal/adapters/tts/giggy`):** `Speak` is now I/O-free (voice resolution only);
  text accumulates in a mutex-guarded buffer; `Close` POSTs one `/v1/text-to-speech` request
  (`xi-api-key`, JSON `text`/`voice_id`/`mode:"streaming"`/`output_format:"pcm_24000"`) and
  streams the raw little-endian int16 mono 24 kHz `audio/pcm` body to EOF through the
  unchanged `decodeInt16LE` → resampler → framer pipeline. An odd trailing byte is carried
  across reads; odd total body → `ProtocolError`; non-2xx → `APIError`. `Abort` before `Close`
  never POSTs; during streaming it cancels the request without flushing. Removed the WS
  `stream-input` path and the `coder/websocket` import from this package (dep stays for STT).
  Tests rewritten to an HTTP fake server covering path/headers/body, voice default/override,
  request-at-Close, split-`FeedText` equivalence, progressive chunking, errors, deadlines,
  and abort/close/feed races.
- **STT (`internal/adapters/stt/giggy`):** `handshake` now loops until `ready`, tolerating
  `generation_updated` (queued/processing) and other benign frames with a generation-UUID
  fence; `transcription`/`final`/`error`/`credits_*` before `ready` stay `ProtocolError`.
  Fake server script emits the real sequence; added a positive tolerance test and a
  `generation_updated` UUID-mismatch negative.
- **Voice default:** `912cc55b-d819-5eda-9d89-df2ec59bb565` (`Adler B.`) in the TTS adapter,
  config `defaults()`, config test, `docs/giggy.md`, and the README env table.
- **Integration fake (`internal/app/giggy_integration_test.go`):** TTS fake is now an HTTP
  handler at exact `/v1/text-to-speech` streaming a PCM body; assertions check method/path/
  auth/JSON body; STT fake emits `generation_created` → `generation_updated`(queued) →
  `generation_updated`(processing) → `ready`. Full fake chain still books and finishes.
- **Docs:** `docs/giggy.md` rewritten for REST TTS/raw body/post-at-Close/handshake/voice/
  caveats; `README.md` voice default + protocol wording; `docs/architecture.md` Giggy
  paragraph; `docs/plans/README.md` Stage-4 row left **pending**.
- **Files:** `internal/adapters/tts/giggy/{adapter,errors,realtime}.go`,
  `internal/adapters/tts/giggy/{abort,helpers,integration,race,realtime}_test.go`,
  `internal/adapters/stt/giggy/{realtime.go,realtime_test.go}`,
  `internal/app/giggy_integration_test.go`, `internal/core/config/{env.go,config_test.go}`,
  `docs/giggy.md`, `README.md`, `docs/architecture.md`, `PROGRESS.md`,
  `docs/plans/README.md`, `docs/plans/giggy-live-fixes.md`.
- **Commands and observed results:**
  - `go test ./internal/adapters/tts/giggy/ -race -count=5` → ok (after the rewrite;
    `-count=1` also run first, ok).
  - `go test ./internal/adapters/stt/giggy/ -race -count=3` → ok.
  - `go test ./internal/core/config/ -run Giggy -count=1` → ok.
  - `go test ./internal/app/ -run Giggy -count=5 -race` → ok.
  - `/Library/Developer/CommandLineTools/usr/bin/make verify` → PASS (gofmt, `go vet`,
    golangci-lint skipped/not installed, `go test -race -count=1 ./...` all ok,
    "OK: core imports no adapters", `build-go` ok). `/usr/bin/make` still fails via the
    Xcode 16.2 `xcodebuild -find make` abort.
  - no-env boot: `env -i ./bin/insteadly` then `GET /healthz` → 200
    `{"status":"ok",…,"providers":{"…","stt":"stub","tts":"stub"}}`; logged
    `giggy.tts.voice:912cc55b-d819-5eda-9d89-df2ec59bb565`.
- **What remains:** the Orchestrator runs the gated live smoke
  (`LIVE_GIGGY=1 GIGGY_API_KEY=… make live-test-giggy`, explicit approval) after merge and
  marks the `docs/plans/README.md` Stage-4 row merged. No real Giggy traffic was generated
  in this session.

### 2026-12-17 — Giggy Stage 3 session (Europe/Vienna)

- **Stage 3 merged (PR #21)** on `feat/giggy-integration`: `TestGiggySwapabilityFullChain`
  drives the real `ttsgiggy` + `sttgiggy` adapters through the real `agent` + `runner` against
  in-repo fake Giggy WebSocket servers (fake telephony + hand-rolled booked dialogue) — caller
  canonical audio → live STT final → dialogue → stream-input TTS → canonical outbound audio →
  booked/finished. Giggy STT/TTS swapability is proven with fake servers, zero real traffic.
- **Gated live smoke ready but not yet run:** `make live-test-giggy` (`TestLiveGiggy`,
  `//go:build live`) needs `LIVE_GIGGY=1` + `GIGGY_API_KEY` and explicit approval, then confirms
  the fake-pinned TTS settings/`isFinal`, STT `generation_created`/`ready`/`input_complete`/
  final ordering, and the batch flow against production. Not part of `make verify`.
- Docs finalized: `docs/giggy.md` (integration test, gated smoke, limits & costs, protocol
  caveats), `README.md` `live-test-giggy` row, `docs/architecture.md` provider list + Giggy
  section. No port/domain change, no new Go deps, and no telephony/Twilio, dialogue,
  runner/agent, scheduler, web UI, or Mistral adapter edits.
- **Real-phone M0/M1 still need live runs** — Twilio works now but Mistral credit is blocked;
  this run covers Giggy for STT/TTS only.

### 2026-11-17 — C7 conductor session (Europe/Vienna)

- Ran the final multi-agent flow (no Kimi — exhausted): Architect
  (`deepseek-official/deepseek-v4-pro`) → Coder (`deepseek-official/deepseek-flash`) →
  Reviewer (`deepseek-official/deepseek-v4-pro`). Merged PR #14 (`feat/c7-swapability`) via
  squash; `main` = `bf0ef47`.
- **C7 → ✅ code complete; the full C0–C7 roadmap is code complete.** Delivered: Telnyx Call
  Control + Media Streams (second telephony adapter), OpenAI Chat Completions (alternative
  Dialogue provider), recording/transcript flags end-to-end (`internal/core/recorder`: master
  gate + per-order overrides, two mono WAVs + batch transcript via `ports.BlobStore`), and
  notifications (`internal/core/notify` worker + `notify/{log,webhook}`).
- **Constraints honored:** Twilio untouched (`git diff main...HEAD -- …/telephony/twilio`
  empty); no live phone/real-provider call; zero new module deps (`go mod tidy` clean); no
  port/domain drift (`git diff main -- internal/core/domain internal/core/ports` empty);
  every test uses in-repo fake HTTP/SSE/WebSocket servers.
- **Conductor verification (observed):** `make verify` PASS (gofmt/vet/race/check-deps
  "OK: core imports no adapters"/`build-go`); swapability + 8-row recording matrix
  `-race -count=10` PASS; `go mod tidy` clean. Reviewer verdict: **APPROVE** (9 §14
  deviations accepted; 4 non-blocking nits; the only stress flake was the pre-existing
  `TestM1IntegrationHoldResumeWithoutSTT`, unrelated to C7).
- **Status:** C7 ✅. Remaining work is external (Twilio account upgrade for real-phone
  M0/M1; Q5 deployment target) + the documented C8 hardening seams (durable notification
  outbox, Postgres/S3 blobs, River, per-clinic windows, CSRF/reset/email-verify/rate-limit).

### 2026-11-17 — C7 coder session (Europe/Vienna)

- Implemented `plans/08-swapability.md` §10 steps 1–11 on `feat/c7-swapability` (PR #14,
  not merged). No Twilio file was modified, no live call was placed, and no Telnyx/OpenAI
  account or key was used or read.
- **Step 1 — config:** `config.Telnyx` (`api_key`, `connection_id`, `from_number`,
  `ring_timeout_seconds`, optional `webhook_public_key`), `config.OpenAI`
  (`api_key`/`base_url`/`dialogue_model`), `config.Notify`/`NotifyWebhook`; env registry +
  defaults + validation; `dialogueProviders = {mistral, stub, openai}` while STT/TTS keep
  `{mistral, stub}`; secret-safe `Summary` (`telnyx.api_key`, `openai.api_key`,
  `notify.webhook.url` redacted; connection id/from/base url/model/channel visible).
- **Step 2 — `internal/core/recorder`:** verbatim `Policy`/`Decision`/`Resolve` (recording
  is the master gate), 44-byte PCM16 16 kHz mono WAV writer, teeing `ports.CallSession`
  (inbound relay + outbound `SendAudio` append, every method forwarded incl.
  `StreamReady`), `sync.Once` best-effort finalize, blob keys
  `<callID>-{inbound,outbound}.wav` / `<callID>-transcript.txt`, `TranscribeFile` over raw
  inbound PCM with `Language:"de"`. Flags off ⇒ identical session, no goroutine, zero bytes.
- **Step 3 — runner seam:** optional `runner.Config.Recorder`; one wrap immediately after a
  successful `Dial`, using the claimed order. No other runner/agent change.
- **Step 4 — `internal/adapters/telephony/telnyx`:** Call Control REST (`POST /v2/calls`,
  `streaming_start`, `send_dtmf`, `hangup` with `90018` idempotency), call-control webhook
  handler + normalization, bidirectional Media Streams server (start/media/dtmf/mark/stop),
  self-contained G.711 + 8↔16 kHz codec, Ed25519 webhook + WS-handshake verification
  (fail closed; optional public key), capability checks (unguessable path +
  `call_control_id`/`connection_id`). Fake REST + loopback WS tests, including a full fake
  call.
- **Step 5 — `internal/adapters/dialogue/openai`:** Chat Completions SSE (text, fragmented
  tool calls, `finish_call` outcome, truncation/error/interrupt/control), OpenAI request
  field `max_completion_tokens`, loopback-http guard. Fake SSE tests.
- **Step 6 — `internal/adapters/notify/{log,webhook}`:** log envelope with a redacted body;
  single JSON POST with bounded timeout, sanitized URL-free errors, configured channel as
  default.
- **Step 7 — `internal/core/notify`:** hub subscriber, reacts only to
  `finished` + non-nil `Outcome`, dedupe `(OrderID, Attempts)` with bounded FIFO, recipient
  resolution (user email → patient phone → empty email), fixed non-secret summaries,
  best-effort bounded `Send` (log, no infinite retry).
- **Step 8 — wiring:** `buildTelephony` telnyx, `buildDialogue` openai, `buildNotifier`,
  `buildRecorder` (always wired so per-order overrides work); `App.Notify` + notify worker
  lifecycle (`Start` starts worker then scheduler; `Close` stops scheduler → runner →
  worker → hub); `/healthz` gains `notify`.
- **Step 9 — integration:** `internal/app/swapability_test.go` boots the real Telnyx
  telephony + real OpenAI dialogue through the real runner/agent with a log notifier and
  recording on (deterministic fake STT/TTS, fake Telnyx REST, loopback media-stream WS,
  fake OpenAI SSE; dial → answered → canonical audio → dialogue tools → booked), asserting
  the two WAVs, transcript contents, raw transcript PCM, and a fired notification.
  `internal/app/recording_matrix_test.go` covers every §7.4 row through the real runner +
  recorder + local storage and asserts the exact blob set.
- **Verification (observed):** `make verify` → PASS (gofmt clean, `go vet`, race suite,
  `check-deps` `OK: core imports no adapters`, `build-go`); `go test -race -count=10` on
  recorder/notify/telnyx/openai/app → PASS; `CGO_ENABLED=0 go test -tags postgres
  -count=1 ./...` → PASS (Docker/testcontainers); `go mod tidy` + `git diff --exit-code --
  go.mod go.sum` → clean; `git diff main -- internal/core/domain internal/core/ports` →
  empty; golangci-lint v2.15.0 → 0 issues; Twilio package suite unchanged and green.
- **Plan deviations (recorded in plan §14):** Telnyx webhook signatures are Ed25519
  (`telnyx-signature-ed25519`/`telnyx-timestamp`, `{ts}|{body}`), not
  HMAC-SHA256/`X-Telnyx-Signature`, plus an optional
  `INSTEADLY_TELNYX_WEBHOOK_PUBLIC_KEY`; media-stream marks are provider echoes, not local;
  `streaming_start` must set `stream_bidirectional_mode=rtp` /
  `stream_bidirectional_codec=PCMU`; `openai.base_url` allows a path (its documented default
  is `https://api.openai.com/v1`); the transcript header's `outcome=` is empty at capture
  time because the terminal outcome is persisted after the call; unexpected inbound Telnyx
  calls are hung up.
- **Not done (intentionally):** no live Telnyx/OpenAI call, no Twilio change, no durable
  outbox/webhook signing, no Postgres/S3 blob store, no CSRF/reset/email-verify/rate limit,
  no Q5 deployment. C7 stays 🔵 until the conductor's final verification.

### 2026-11-17 — C6 conductor session (Europe/Vienna)

- Ran the multi-agent flow for C6 (Kimi exhausted — no Kimi used): Architect
  (`deepseek-official/deepseek-v4-pro`) → Coder (`deepseek-official/deepseek-flash`) →
  Reviewer (`deepseek-official/deepseek-v4-pro`). Merged PR #13 (`feat/c6-web-app`) via
  squash.
- **C6 → ✅ code complete.** React+TS+Vite SPA (register/login, order form, dashboard with
  SSE) served from the single Go binary behind `//go:build webembed`; opaque-session cookie
  auth (sha256-at-rest, bcrypt behind `ports.PasswordHasher`); owner-scoped orders; Stripe
  Checkout + signed webhook + `stub` simulate, both driving the idempotent `Order.MarkPaid`;
  `0002_users` migration; `Runner.Run` remains the only dial path; the C5 `POST /call` +
  `INSTEADLY_API_KEY` path is byte-for-byte unchanged.
- **New dependencies (plan-justified):** `github.com/stripe/stripe-go/v87 v87.1.0` +
  `golang.org/x/crypto` promoted to direct (+ `shopspring/decimal` indirect). Frontend npm
  (react/vite/vitest/testing-library); no router/state lib/Playwright.
- **Conductor verification (observed):** `make verify` → PASS (gofmt/vet/race/check-deps
  "OK: core imports no adapters"/`build-go`); no-env boot `/healthz`
  `{auth:"off",payments:"stub",storage:"local",…}`, unauth `POST /api/v1/orders` 201, SPA
  placeholder at `/`, `POST /api/v1/auth/register` 501 (auth off) — all as designed.
  Reviewer verdict: **APPROVE** (binding no-Twilio constraint verified — zero telephony/
  twilio/runner/scheduler/agent changes; 13 §14 amendments judged correct; 4 non-blocking
  nits). `npm ci && npm run build && npm test` (31 Vitest), `-tags webembed` build, and
  `-tags postgres` tests (Docker) all green per the Coder + Reviewer.
- **Status:** C6 → ✅. DESIGN's real-phone M0/M1 exits remain blocked by the Twilio trial +
  unproven outbound DTMF + controlled IVR/hold destinations. C6 deployment blockers (no
  real Stripe charge, CSRF/reset/email-verify/rate-limit are C7, in-memory local sessions,
  Q5 deployment open) are documented, not code-complete blockers.

### 2026-11-17 — C6 implementation session (Europe/Vienna)

- Implemented [plans/07-web-app.md](plans/07-web-app.md) end to end on `feat/c6-web-app`
  in the §9 order 1–14, **without running any live-phone/Twilio test and without reading
  any secret/`.env` value or Stripe key**. PR **#13** against `main`
  (<https://github.com/artemidius/Insteadly/pull/13>); not merged. §14 of the plan records
  the dated implementation amendments (additive `PaymentEvent.Reference`, bcrypt
  constructor error, adapter-local local-user record, health provider names, Stripe
  success/cancel URL derivation, Node-requiring `make build` + `build-go`, GET-only SPA
  fallback, v87 `stripe.Client` backends, TS7 worked, Playwright skipped, auth-off checkout
  501, Postgres test-helper truncation).
- **Domain/ports (additive only):** `domain.UserID`/`NewUserID`/`User`/`Session` (password
  hash and token hash never serialized); `Order.UserID`/`PaidAt`/`PaymentReference` +
  idempotent `Order.MarkPaid` (spine transitions unchanged); `domain.PaymentEvent.Reference`
  (additive, carries the Stripe session id); new `ports.AuthStore` + `ports.PasswordHasher`.
- **New core package:** `internal/core/auth` — register/login/logout/authenticate, 256-bit
  opaque tokens, `sha256`-at-rest, injectable clock/TTL, one validation error listing every
  register problem, identical `ErrBadCredentials` for unknown email/wrong password.
- **Adapters:** `password/bcrypt` (cost validated 4–31, default 12; malformed hash verifies
  false, not error); local `AuthStore` (`auth/users.json` 0600 atomic, in-memory sessions);
  Postgres `AuthStore` + `migrations/0002_users.sql` (users/sessions, `ON DELETE CASCADE`,
  `orders.user_id/paid_at/payment_reference`, owner index, partial unique payment-reference
  index) and `row.go`/`orders.go` column round-trips; `payments/stripe` (v87
  `stripe.Client`, Checkout Session with `metadata.order_id`/`client_reference_id`, signed
  `checkout.session.completed` with API-version tolerance, test-only BaseURL backends) and
  `payments/stub` (simulate URL + trivial webhook).
- **Config:** `auth.{mode,session_ttl,cookie_name,bcrypt_cost}` and
  `payments.{provider,stripe.{secret_key,webhook_secret,price_id}}`, strict enums/validation
  (stripe mode requires keys, price, and an https public URL), secret-safe `Summary`
  (`stripe.secret_key`/`webhook_secret` redacted, never values), no-env defaults
  `auth.mode=off`/`payments.provider=stub`.
- **HTTP:** `register/login/logout/me`; `sessionAuth` passthrough when off; owner-scoped
  create/list/get/events/checkout/simulate with non-owner `404`; `POST /{id}/checkout`
  (`{"redirect_url"}`); stub simulate `303` → `/dashboard?order=<id>` driving `MarkPaid`;
  signed `POST /webhooks/payments/stripe` (bad signature `400`, unknown order `200`,
  duplicate no-op); SPA mounted last as **GET-only** with `/api`/`/webhooks` misses 404;
  C5 `POST /{id}/call` + `INSTEADLY_API_KEY` unchanged; health now names `auth`/`payments`.
- **Composition/lifecycle:** `App.Payments` (stub|stripe) and `App.Auth` wired;
  `buildStorage` additionally returns the `AuthStore`; `buildPasswordHasher`/
  `buildPayments` builders; shutdown order unchanged.
- **Web app (`web/`):** React 19 + TypeScript 7 + Vite 8 + Vitest 5 SPA with `api.ts`/
  `types.ts` (snake_case API verbatim), one `AuthProvider`, Register/Login, OrderForm,
  OrderList, OrderDetail with `EventSource` live status, CheckoutButton, Dashboard; no
  router/state library. `web/embed.go` (`//go:build webembed`) embeds `all:dist`;
  `web/noembed.go` placeholder; `web/serve.go` SPA file/fallback handler; Vite dev proxy
  `/api`, `/webhooks`, `/healthz` → `127.0.0.1:8080`. `.gitignore` now excludes
  `web/node_modules/` and `web/dist/`.
- **Make/CI:** `make web`, `make web-build`, `make build` (npm + `-tags webembed`),
  `make build-go` (Node-free, used by `verify`); CI build job and release workflow use
  `actions/setup-node@v7.1.0`, release cross-compiles with `webembed`.
- **Tests added:** domain `MarkPaid` idempotency/spine; user/session JSON redaction; auth
  service register/login/logout/expiry/validation/token hashing; bcrypt; local auth
  persistence/reopen/expiry; Postgres-gated users/sessions/cascade/migration/ownership/
  payment-reference/`MarkPaid`; Stripe fake-server checkout + signed/ tampered webhooks +
  validation; stub payments; config auth/payments env/validation/redaction; HTTP cookie
  attributes/401/409/501/ownership/checkout/simulate/Stripe webhook replay; app wiring +
  `m3_integration_test.go` (cookie register → create → stub checkout → `MarkPaid` →
  scheduler → booked, SSE sequence; auth-off C5 flow); web serve placeholder/fallback; 31
  Vitest tests across api/auth/order components.
- **Observed verification (this sandbox, `/tmp` caches, `CGO_ENABLED=0` for tagged builds):**
  - `/Library/Developer/CommandLineTools/usr/bin/make verify` → **PASS** (gofmt clean,
    `go vet`, `go test -race -count=1 ./...` all green incl. `web`, `check-deps`
    `OK: core imports no adapters`, Node-free `build-go`).
  - `cd web && npm ci && npm run build && npm test` → **PASS** (tsc 7.0.2 + Vite 8.3.8
    build: `dist/index.html` 0.50 kB, CSS 3.55 kB, JS 233.71 kB; Vitest **7 files / 31
    tests passed**).
  - `CGO_ENABLED=0 go build -tags webembed ./cmd/insteadly` → **PASS** (20 MB binary
    embedding the real `dist/`).
  - `go test -race -count=10 ./internal/core/auth ./internal/httpapi ./internal/app` →
    **PASS** (1.3 s / 17.2 s / 20.9 s).
  - `CGO_ENABLED=0 go test -tags postgres -count=1 ./...` → **PASS** with Docker Engine
    29.7.2 (testcontainers `postgres:16-alpine`; postgres adapter 13.6 s, app 8.7 s).
  - `go mod tidy` stable; `go.mod` adds `github.com/stripe/stripe-go/v87 v87.1.0` and
    promotes `golang.org/x/crypto v0.58.0` to direct; only new indirect
    `github.com/shopspring/decimal v1.4.0`; `go.sum` +4 lines.
  - `/tmp/golangci-lint-2.15.0-darwin-arm64/golangci-lint run --timeout=5m` → **0 issues**
    (cache-write warnings only, sandbox).
  - No-env untagged boot: `/healthz` 200 `{auth:off,payments:stub,...}`, unauthenticated
    `POST /api/v1/orders` **201**, `GET /` 200 placeholder ("web app not built"),
    `POST /auth/register` **501**.
  - Webembed boot: `GET /` 200 real `index.html`, asset 200, `/dashboard?order=…` 200
    (SPA fallback), `/api/v1/nope` 404. Cookie mode: register 201 + session cookie, `me`
    200, create 201 with `user_id`, checkout 200 `{"redirect_url":…/simulate}`, simulate
    **303** → `/dashboard?order=<id>`, order `paid` with `paid_at` and
    `payment_reference=stub/<id>`, logout 204, `me` after logout 401.
  - No live phone/Twilio test was run; no `.env` or secret value was read, printed, or
    committed. The only Stripe HTTP traffic used an in-repo fake `httptest` server.
- **Status:** C6 is **🔵 code complete pending the conductor's final verification/merge**.
  DESIGN's real-phone exits, real Stripe charges (test mode not required), notifications,
  per-clinic hours (Q3), River, refunds/subscriptions, recording persistence, CSRF/password
  reset/rate limiting, and Q5 deployment remain out of scope/blocked.

### 2026-11-17 — C5 conductor session (Europe/Vienna)

- Ran the multi-agent flow for C5: Architect (started `kimi-code/k3.1-pro`, which failed 3×
  — likely a Kimi-side limit — then `deepseek-official/deepseek-v4-pro`) → Coder
  (`deepseek-official/deepseek-flash`) → Reviewer (`deepseek-official/deepseek-v4-pro`).
  Merged PR #12 (`feat/c5-orchestration`) via squash.
- **C5 → ✅ code complete.** Postgres order/scheduler store (embedded migrations +
  `pg_advisory_xact_lock`, `OrderStore.Update` = `SELECT … FOR UPDATE` tx, `SchedulerStore`
  `FOR UPDATE SKIP LOCKED`), in-process scheduler (fake-clock-tested windows/CET-CEST,
  retry backoff, history-preserving `callback_needed`/`failed` requeue, bounded concurrency,
  `Close`), order-status SSE hub + `GET /api/v1/orders/{id}/events`, and the API-key-gated
  idempotent `POST /api/v1/orders/{id}/call` eligibility endpoint.
- **New dependencies (plan-justified):** `github.com/jackc/pgx/v5 v5.13.0` (runtime) and
  `github.com/testcontainers/testcontainers-go v0.45.0` + `modules/postgres` (test-only,
  `//go:build postgres`). `make verify` stays Docker-free.
- **Conductor verification (observed):** `make verify` → PASS (gofmt/vet/race/check-deps
  "OK: core imports no adapters"/build); `golangci-lint v2.15.0` → 0 issues (Reviewer);
  `CGO_ENABLED=0 go test -tags postgres -count=1 ./internal/adapters/storage/postgres/
  ./internal/app/` → ok (testcontainers `postgres:16-alpine`; CGO off due to the broken
  Xcode clang — documented env workaround); `go mod tidy` no drift; domain/ports diff
  additive-only; scheduler never mutates to `dialing` (runner's `scheduled→dialing` +
  `Attempts++` stays the sole dial fence). Reviewer verdict: APPROVE (10 §14 amendments
  judged correct; 2 non-blocking nits + one pre-existing flaky
  `TestM1IntegrationHoldResumeWithoutSTT` filed as a separate follow-up).
- **Status:** C5 → ✅. DESIGN's real-phone M0/M1 exits remain blocked by the Twilio trial +
  unproven outbound DTMF + controlled IVR/hold destinations. C5 deployment blockers (no
  River, placeholder API-key auth, single-process scheduler, untested multi-instance
  draining) are documented, not code-complete blockers.

### 2026-11-17 — C5 implementation session (Europe/Vienna)

- Implemented [plans/06-orchestration.md](plans/06-orchestration.md) end to end on
  `feat/c5-orchestration` in the §7 order 1–13, **without running any live phone/Mistral
  test** and without reading any secret/`.env` value. PR #12 against `main`; not merged.
  Branch/PR details are reported to the conductor; §14 of the plan records the dated
  implementation amendments (Hub struct vs interface, exhausted-outcome rewrite,
  Claim/wall-clock due re-check + fake-clock test alignment, pool close in
  `App.CloseStorage`, single-Update place-call, SSE overrun-on-close, attempt-history
  length after busy→booked, test tag split, internal `buildStorage` signature).
- **Domain/ports (additive only):** `Order.NextAttemptAt` + `AttemptHistory`,
  `AttemptRecord`, `Order.Schedule` (paid→scheduled), `Order.Requeue` (finished →
  scheduled with history append, guardrails for callback/retryable-failed); unchanged
  `Transition`/`Finish`/spine table. New `ports.SchedulerStore`
  (`ListEligible`/`Claim`/`Release`) + `ports.ErrNotEligible`; a claim is a lease, never a
  status change.
- **New core packages:** `internal/core/events` (bounded in-process hub; slow subscriber
  dropped/closed and counted; nil-safe publisher; `Close`/unsubscribe idempotent) and
  `internal/core/scheduler` (injectable `Clock`/`FakeClock`; config windows with DST-safe
  Europe/Vienna math; tick loop + deterministic `RunOnce`/`Wait`; atomic lease claims;
  paid→scheduled via `Schedule`; bounded `Runner.Run` concurrency; outcome→retry table;
  linear backoff advanced to the next window; `callback_needed` requeue at `callback_at`;
  cap → terminal `failed/attempts_exhausted`; release on every exit; `Close` cancels and
  waits in-flight attempts). The scheduler never mutates an order to `dialing`.
- **Runner:** optional `Events events.Publisher`; publishes dialing/ringing/in_call/finished
  after the corresponding persisted transitions; nil publisher is a no-op. The exactly-once
  claim, single `Dial`, one `Finish`, one `Hangup`, and duplicate-dial fence are unchanged
  (existing `TestRunAtomicClaimRejectsConcurrentDuplicate` still proves one dial).
- **Adapters:** local store implements `SchedulerStore` with an in-memory lease map
  (+json-persisted `next_attempt_at`/`attempt_history`); new
  `internal/adapters/storage/postgres` (pgx v5 only) with embedded
  `0001_orders.sql`, advisory-lock + `schema_migrations` migration runner, JSONB
  `Order` mapping, `Create/Get/List/Update` (`SELECT … FOR UPDATE` transaction), and
  `ListEligible`/`Claim` (`FOR UPDATE SKIP LOCKED`)/`Release`. Blobs stay on the local
  adapter via a composite `ports.Storage`.
- **Config:** `storage.provider=postgres` + `INSTEADLY_POSTGRES_DSN` (secret),
  scheduler params (`enabled/tick/max_attempts/max_concurrent/lease/backoffs/windows`),
  `INSTEADLY_API_KEY` (secret) + `INSTEADLY_API_IDEMPOTENCY_TTL`; new duration setter;
  strict windows JSON validation; redacted `postgres.dsn` in `Summary`; `config` remains
  stdlib-only (no pgx). No-env boot unchanged (`storage: local`, scheduler enabled).
- **HTTP:** `POST /api/v1/orders/{id}/call` is an **eligibility** endpoint
  (`created→paid→scheduled(now)`, `202`, `Location`, constant-time Bearer auth when a key
  is configured, in-process `(order,key)` idempotency with TTL, 409 on repeats); no
  synchronous dial path. `GET /api/v1/orders/{id}/events` streams a full-order snapshot
  then live `order` events, `retry: 3000`, 15 s `: ping`, flush per event, overrun ends the
  stream with `event: error`/`overrun`. SSE subscribes only; it never publishes.
- **Composition/lifecycle:** `App.Events`/`App.Scheduler`, `App.Start(ctx)` (idempotent,
  no-op when disabled), `App.Close(ctx)` = scheduler → runner → hub, and
  `App.CloseStorage()` for the Postgres pool last. `cmd/insteadly` starts the scheduler
  before serving and shuts down scheduler → runner → hub → HTTP → pool.
- **Tests added:** domain Schedule/Requeue guardrails + history ordering; events hub
  delivery/drop/close; local scheduler store; runner publisher event sequence
  (success/failure/shutdown abort); scheduler fake-clock retry table, cap, callback,
  windows/DST/quiet, concurrency cap, lease release, Close; config defaults/env/validation/
  redaction; HTTP auth/202/409/idempotent replay/TTL/SSE snapshot+live+heartbeat+overrun+
  disconnect; Postgres-gated (`//go:build postgres`) adapter round-trip/JSONB/row-lock/
  migration/claim-contention/SKIP-LOCKED/lease tests and app-level Postgres composition +
  scheduler retry; untagged `m2_integration_test.go` (local + fake telephony/agent) driving
  create → real place-call → scheduler → busy retry → booked, plus callback requeue and
  SSE status sequence.
- **Observed verification (this sandbox, `/tmp` caches; `CGO_ENABLED=0` for tagged tests):**
  - `/Library/Developer/CommandLineTools/usr/bin/make verify` → **PASS** (gofmt clean,
    `go vet`, `go test -race -count=1 ./...` all green, `check-deps` OK: core imports no
    adapters, `CGO_ENABLED=0` build OK). The target reports golangci-lint as a PATH skip;
    `/tmp/golangci-lint-2.15.0-darwin-arm64/golangci-lint run --timeout=5m` → **0 issues**.
  - `make cover` → total **83.3 %** statements (events 94.0 %, scheduler 84.6 %,
    httpapi 84.4 %, runner 94.3 %, app 78.4 %, config 96.7 %, domain 96.3 %, local 83.1 %;
    the Postgres adapter has no default-tag tests by design). Tagged coverage:
    postgres adapter **73.6 %**, app **82.8 %**.
  - `go test -race -count=10 ./internal/core/scheduler ./internal/core/events
    ./internal/core/runner ./internal/httpapi ./internal/app` → **PASS** (scheduler 1.7 s,
    events 1.8 s, runner 4.8 s, httpapi 12.0 s, app 18.3 s). One earlier identical stress
    run hit a transient 10 s loopback WebSocket read timeout in the pre-existing M0 fake
    Mistral harness; the two subsequent full runs (app alone and the combined command)
    passed, and no C5 test was involved.
  - `go test -tags postgres -count=1 ./internal/adapters/storage/postgres/ ./internal/app/`
    → **PASS** with Docker Engine 29.7.2 (testcontainers `postgres:16-alpine`): adapter
    3.2 s, app 4.1 s. This includes concurrent claim contention (exactly one winner),
    `SKIP LOCKED` locked-row exclusion, migration idempotence, JSONB fidelity, and the
    Postgres-backed scheduler busy→booked retry.
  - `go mod tidy` + `git diff --exit-code -- go.mod go.sum` → **clean**; `go.mod` pins
    `pgx/v5 v5.13.0`, `testcontainers-go v0.45.0` and its Postgres module (test-only,
    `//go:build postgres`); no other direct dependency. `go vet -tags live ./...` clean.
  - `git diff main -- internal/core/domain/order.go internal/core/ports/storage.go` →
    **additive only** (new fields/type/methods + new port; no changed existing behavior).
    `git diff --check main...HEAD` clean. No live phone/Mistral test was run; no secret was
    read or logged (`postgres.dsn` and `api.key` stay out of `Summary`).
- **Status:** C5 is 🔵 code complete pending the conductor's final verification/merge.
  DESIGN's real-phone exits, per-clinic opening hours (Q3), River, payments, recording
  persistence, web UI, and real user auth remain out of scope/blocked as before.

### 2026-11-17 — C4 conductor live-gate session (Europe/Vienna)

- Ran the multi-agent flow for C4: Architect (`kimi-code/k3.1-pro`) → Coder
  (`deepseek-official/deepseek-flash`) → Reviewer (`kimi-code/k3.1-pro`). Merged PR #6
  (`feat/c4-conversation`) and follow-ups PR #7 (live pacing), PR #8 (live script), PR #9
  (greeting barge), PR #10 (VAD barge tuning), PR #11 (outbound accounting) via squash.
- **Real-Mistral no-phone M1 live gate PASS (observed):** `LIVE_MISTRAL=1 make live-test-m1`
  → `TestLiveM1NoPhone` **PASS** (11.7 s): `outcome=aborted`, `attempts=1`, `clears=2`,
  `outbound_frames=79` — proves streaming VAD, a real barge-in with `clear`/history
  reconciliation during the greeting, a real STT final, and a terminal `finish_call` outcome.
  Satisfies plan §8's C4 code-complete gate.
- **Live-gate debugging (conductor-instrumented, multiple iterations):** the gate exposed a
  live-harness burst-feed bug (instant frame delivery overflowed the 64-frame utterance
  queue → paced to 20 ms/frame), a script bug (first utterance finished the call instead of
  eliciting a reply), a greeting-barge restructure, and — measured via real TTS frame RMS —
  a genuine VAD tuning bug: the barge onset required 5 consecutive frames each passing
  `flux >= 0.04`, which real speech never produces (spectral flux only spikes at transitions,
  and real speech has ~3–4-frame loud runs with consonant dips). Fixed by dropping the
  per-frame flux requirement for the barge path and `BargeInFrames` 5→3, keeping the higher
  0.024/4×-noise threshold for echo asymmetry. All recorded in `plans/05-conversation.md`
  §3.7/§13.
- **Status:** C4 → ✅ code complete. DESIGN's real-phone M1 exit remains blocked by the
  Twilio trial + unproven outbound DTMF + controlled IVR/hold destinations; the
  `live-test-m1-phone` harness compiles/skips and is ready for the upgraded-account run.
- **Environment:** no new env keys/deps; the real `MISTRAL_API_KEY` was read only for the
  no-phone live gate (value never printed). Builds used a `/tmp` GOCACHE/GOMODCACHE.

### 2026-11-17 — C4 implementation session (Europe/Vienna)

- Implemented [plans/05-conversation.md](plans/05-conversation.md) end to end on
  `feat/c4-conversation`, **without running any live test** (per explicit instruction) and
  without reading any secret/`.env` value. PR #6 against `main`; not merged.
- **Conversation engine (`internal/core/agent/`):** new `audio_features.go` (stdlib PCM16
  decode, DC-removed RMS/ZCR, Hann+Goertzel 39-bin grid + 350/440/480/620 probes, spectral
  flux/flatness, strong-tone/peak tests), `vad.go` (adaptive noise floor, 60 ms onset,
  300 ms bounded pre-roll, 700 ms hangover, 15 s forced boundary, barge thresholds),
  `listen.go` (continuous pump; one STT worker per utterance; bounded live feed; one
  closing/pending final; malformed/overflow failures), `speak.go` (bounded text segments;
  one TTS generation per segment; mark wait; ack timeout), `bargein.go` (bounded 2 s
  `Abort`+`ClearAudio`, join ordering, confirmed-only rollback), `ivr.go` (German/English
  menu parser, unique target only, one digit/menu, loop/ambiguity/step/timeout dead ends),
  `hold.go` (3 s tone/cadence/music slate), `recovery.go` (fixed controls, two per call,
  45 s stall, tool-consistency/empty/invalid repair), plus `control.go` (mark/DTMF router),
  prompt greeting-disclosure variants, and a full agent/state-machine rewrite. The C3
  `gate.go`/`transcribe.go` and their tests were replaced.
- **Ports/domain/adapters:** added `EventPlaybackMark`+`PlaybackID`, required
  `CallSession.ClearAudio`/`MarkPlayback`, `DialogueSession.Interrupt`/`SendControl`,
  `SpeechStream.Abort`; updated stubs, all fakes, and live-tagged files. Twilio now sends
  ordered `clear`/`mark` with a playback epoch, queue purge, residual-encoder reset, and
  inbound-mark normalization. Mistral TTS realtime/offline gained non-flushing `Abort`;
  Mistral dialogue gained history rollback/reopen and system-role control turns.
- **Runner:** separate capacity-64 post-answer DTMF/mark relay with overflow-as-error; the
  terminal channel stays capacity-one/independent. Pre-answer playback marks are contract
  errors. Agent outcomes (incl. direct `ivr_dead_end`) still win; one `Finish`/`Hangup`.
- **Tests:** new DSP/VAD/listen/speaker/barge/IVR/hold/recovery/control suites, Twilio
  clear/mark/epoch/concurrency tests, Mistral interrupt/control/abort tests, stub lifecycle
  tests, runner relay tests, a C3-compatible booked M0 chain adapted to streaming, and
  `internal/app/m1_integration_test.go` covering streaming turns, barge confirmed history,
  IVR digit→booked and ambiguity dead end, hold/no-STT/resume/timeout, invalid-outcome
  repair, booked-without-confirmation repair, and recovery exhaustion. Live harnesses
  `TestLiveM1NoPhone`/`TestLiveM1Phone` compile and SKIP without gates.
- **Observed verification (this sandbox, `/tmp` GOCACHE/GOMODCACHE):**
  - `/Library/Developer/CommandLineTools/usr/bin/make verify` → **PASS** (gofmt, `go vet`,
    `go test -race -count=1 ./...` all green, `check-deps` OK: core imports no adapters,
    `CGO_ENABLED=0 go build ./cmd/insteadly` OK). `make verify` reports golangci-lint as a
    PATH skip; the `/tmp` v2.15.0 binary run separately reports **0 issues**.
  - `make cover` → total **87.3 %** statements: agent **89.4 %**, runner **93.0 %**, Twilio
    **83.9 %**, dialogue/mistral **89.2 %**, tts/mistral **87.9 %**, app **81.4 %**, stub
    **87.7 %**, stt/mistral **84.5 %**, config 96.5 %, domain 93.8 %, httpapi 88.7 %,
    storage 81.7 %.
  - `go test -race -count=10 ./internal/core/agent ./internal/core/runner
    ./internal/adapters/telephony/twilio ./internal/adapters/dialogue/mistral
    ./internal/adapters/tts/mistral ./internal/app` → **PASS** (agent 104.6 s; others
    3.0–15.7 s).
  - `go test -tags live -run 'TestLiveM1(NoPhone|Phone)$' ./internal/app` → both **SKIP**
    (no `LIVE_MISTRAL`/`LIVE_M1_PHONE` gates set). `go vet -tags live ./...` → clean.
  - `go list -m all` → only the main module + `github.com/coder/websocket v1.8.15`;
    `go mod tidy && git diff --exit-code -- go.mod go.sum` → unchanged.
  - `git diff main -- internal/core/config internal/httpapi docs/api.md` → empty. No new
    `INSTEADLY_*`/`Summary()` keys, no public call endpoint, no new module dependency.
  - GitHub Actions PR #6 CI (run 44147234745): **Lint & format pass**, **Test (race) pass**,
    **Build & smoke test pass**. A first CI attempt exposed a platform-specific exact-frame
    assumption in the M0 integration streaming assertion; commit `99d6200` now asserts the
    actual contract (one contiguous ordered pre-roll+live STT window through the hangover).
- **Deviations/decisions** are recorded in `plans/05-conversation.md` §13 (no replay pacer;
  wall-clock IVR wait; hold classification in assistant mode; Twilio ordered item queue;
  recovery always rolls back before control; music-hold synthetic fixture; unchanged
  config/API/module surfaces). No live test was run and no secret was read.
- **Post-review corrections (PR #6 review):** fixed all five blockers and both contract
  gaps — (1) STT end-of-input now closes the feed channel so every already-accepted frame
  is drained before `Close`; (2) IVR purpose/imperative evidence is option-local
  (hard-punctuation clauses + nearest-digit partitions; `terminvergabe` added); (3) human
  speech and confirmed hold clear the post-digit IVR wait; (4) the runner fails on
  control-relay overflow even if the agent raced to a valid outcome; (5) a segment is
  confirmed only after at least one nonempty canonical frame was sent (`errNoPlaybackAudio`
  otherwise); (6) listener/dialogue cleanup gets a fresh bounded budget at Run exit; (7)
  hold cadence requires the same dominant probe, two similar on-bursts, and an internal off
  gap. New regression tests:
  `TestUtteranceWorkerDrainsQueuedFramesBeforeClose`,
  `TestUtteranceWorkerSlowFeedStillDrainsAcceptedFrames`,
  `TestListenerDelayedHandshakeDrainsEveryAcceptedFrame`,
  `TestIvrOfficeHoursMenuDoesNotPressAppointmentDigit`,
  `TestIvrOptionLocalPurposeSelectsOnlyTheMatchingDigit`,
  `TestIvrHumanActivityCancelsPostDigitTimeout`,
  `TestRunnerControlOverflowNeverPersistsAValidOutcome`,
  `TestPlayerRequiresNonemptyPlaybackAudio`,
  `TestRunSilentSynthesisDoesNotUnlockTools`,
  `TestRunCleanupBudgetIsFreshAtExit`,
  `TestHoldDetectorCadenceRequiresSimilarSameProbeBursts`. The previously observed M0
  integration drop was stress-run `-race -count=100` (PASS) and listener feed/end races
  `-race -count=100` (PASS). Dated details are in `plans/05-conversation.md` §13.
- **Post-fix verification (observed):** `make verify` PASS; `make cover` total **87.5 %**
  (agent 89.6 %, runner 94.1 %, Twilio 83.7 %, dialogue 89.2 %, tts 87.9 %, app 81.4 %);
  required `-race -count=10` PASS (agent 112.2 s, app 15.0 s, others 2.4–5.8 s); live M1
  tests SKIP/SKIP; `go vet -tags live ./...` clean; golangci-lint v2.15.0 **0 issues**;
  `go.mod`/`go.sum`, config/httpapi/api drift, and `git diff --check` unchanged/clean.
- **Post-merge live-gate pacing fix (harness only):** the conductor's first
  `TestLiveM1NoPhone` run on merged `main` (`750dffe`) failed with
  `agent: utterance queue overflow`. The live harness had burst-written the whole ~600-frame
  synthesized caller utterance; the 64-frame STT worker queue cannot drain during a real
  0.6–0.9 s WebSocket handshake. Real telephony feeds 20 ms/frame. `m1_live_test.go` now uses
  `feedPacedWhileRunning` (one frame per 20 ms, stops on `runDone`) for both scripted
  utterances; `sendFrames` remains the instant burst for credential-free integration tests.
  No production VAD/queue/`audioFeedBuffer` change. Dated details in
  `plans/05-conversation.md` §13.
- **Post-merge live-gate script fix (test content only):** the re-run on `92d8cdf` failed
  because the first scripted utterance instructed the model to book AND abort, so the real
  model returned `finish_call(aborted)` with no assistant text; there was no assistant audio
  to barge (`clears=0`, greeting-only outbound). `first` is now exactly
  `"Guten Tag. Ich möchte bitte einen Termin vereinbaren."`; the abort instruction stays only
  in the `second` barge utterance. `awaitAudioGrowth` now needs only
  `liveReplyGrowthFrames = 5` new frames (100 ms), so a short-but-real reply is not rejected.
  No production change. Dated details in `plans/05-conversation.md` §13.
- **CI deflake (test only):** PR #8's first CI run exposed the post-review
  `TestIvrHumanActivityCancelsPostDigitTimeout` using a 60 ms menu window; under CI
  scheduling the human final could arrive after the timeout. The window is now 1 s with a
  1.2 s post-turn wait (the invariant is stale-timer clearing, not tight timing); the test
  passed `-race -count=100` locally. No production change.
- **Post-merge live-gate barge-target fix (test content only):** the `b114c4f` gate run
  reached the barge step but observed `clears=0`. Both STT finals were correct, but the real
  assistant reply was short (~2.9 s) and quiet, so the acoustic barge onset did not confirm
  before it finished (STT also dropped the initial "Stopp"). `TestLiveM1NoPhone` now barges
  during the fixed ~8.8 s greeting: it waits only for the first audible greeting frame (not
  the two marks), then feeds one paced
  `"Stopp, Stopp! Bitte beenden Sie den Anruf jetzt mit dem Ergebnis abgebrochen, …"`
  utterance. The test asserts aborted/attempts=1/clears>=1/non-silent audio/one hangup and
  drops the model-reply `awaitMarks`/`awaitAudioGrowth` gating. Production barge is
  unchanged; the synthetic M1 scenario still covers it. Dated details in
  `plans/05-conversation.md` §13.
- **Barge-onset VAD tuning (production change, conductor-authorized):** the `35d3512` gate
  still saw `clears=0`; measured real-TTS frames showed why. Real speech has only 3–4 loud
  consecutive frames before consonant/phoneme dips (e.g. RMS 0.0046, 0.0373, 0.0946, 0.0897,
  0.0366, 0.0035, …), and spectral flux spikes only at transitions, so the old
  “5 consecutive flux-qualified frames” barge rule was unreachable in practice. Barge onset
  now requires **3 consecutive frames / 60 ms** above `max(normal, 4·noise, 0.024)` with
  flatness/tone checks and **no per-frame flux**; normal listening onset still requires flux.
  `BargeInFrames` default 5→3; the stronger energy floor retains asymmetry (still no AEC).
  The live cue now starts with measured speech energy: `"Guten Tag. Bitte beenden Sie den
  Anruf jetzt mit dem Ergebnis abgebrochen, …"`. Added
  `TestVADBargeFiresOnSteadyLoudVoicedFramesWithoutFlux` and
  `TestVADBargeFiresOnMeasuredSpeechProfile`; updated synthetic barge/listener thresholds.
  Dated §3.7 + §13 notes. No live test run.
- **Live outbound-audio accounting (test harness only):** the `d56ec91` gate run confirmed
  the tuned barge works (`clears >= 1`, terminal `aborted`) but failed on `"no real outbound
  audio"`: `integrationSession.ClearAudio` correctly clears the queued `sentAudio` slice, and
  the live test sampled it after the barge clear. `SendAudio` now also maintains cumulative
  `sentAudioTotal`/`sentAudioNonZero`/`sentAudioBadLen` that `ClearAudio` never resets; the
  live test asserts those, and a credential-free
  `TestIntegrationSessionOutboundAccountingSurvivesClear` regression covers the semantics. No
  production change. Dated details in `plans/05-conversation.md` §13.
- **Status:** C4 → 🔵 code complete pending the conductor's next `make live-test-m1` run
  with the tuned barge onset and cumulative outbound accounting. Real-phone M1 remains
  blocked by the Twilio trial/outbound-DTMF/controlled IVR+hold prerequisites; C1 and the
  real-phone M0 exit remain blocked as before.


### 2026-11-17 — C3 conductor live-gate session (Europe/Vienna)

- Ran the multi-agent flow for C3: Architect (`kimi-code/k3.1-pro`) → Coder
  (`deepseek-official/deepseek-flash`) → Reviewer (`kimi-code/k3.1-pro`). Merged PR #3
  (`feat/c3-call-runner-agent`), PR #4 (`fix/c3-live-gate`), and PR #5
  (`fix/c3-cleanup-timeout`) via squash.
- **Real-Mistral no-phone live gate PASS (observed):** `LIVE_MISTRAL=1 make live-test-m0`
  → `TestLiveM0NoPhone` **PASS** (32.3 s): 591 scripted canonical frames → real STT final →
  dialogue `capture_info` → `finish_call` → real TTS; `patient.reason == "Kontrolle"`
  persisted, terminal `aborted`, `attempts=1`, 756 non-silent 640-byte outbound frames, one
  hangup. Satisfies plan §8 exit criterion 5.
- **Live-gate debugging (conductor-instrumented):** the first live runs exposed three real
  bugs, each fixed by the Coder and merged: (1) STT/TTS realtime readers waited for a
  provider close frame after `transcription.done`/`speech.audio.done`; (2) the scripted
  utterance + missing German→field mapping made the model skip `capture_info`; (3) the agent
  `CleanupTimeout` (5 s) was tighter than the adapters' 15 s `finalDrainLimit`. All recorded
  in `plans/04-m0-e2e.md` §13.
- **Status:** C3 → ✅ code complete. DESIGN's real-phone M0 exit remains blocked by the
  Twilio trial (`<Stream>` stripped); `live-test-m0-phone` compiles/skips and is ready for
  the upgraded-account run.
- **Environment:** no new env keys/deps; the real `MISTRAL_API_KEY` was read only for the
  no-phone live gate (value never printed). Builds used a `/tmp` GOCACHE/GOMODCACHE in this
  sandbox.

### 2026-11-17 — C3 implementation session (Europe/Vienna)

- Implemented [plans/04-m0-e2e.md](plans/04-m0-e2e.md) end to end **without running any
  live test** (per explicit instruction). Committed on `feat/c3-call-runner-agent` and PR #3
  opened against `main`; **not merged**.
- **New core packages:**
  - `internal/core/agent/`: `agent.go` (Config/New/Engine/Run, turn loop, limits),
    `gate.go` (bounded PCM16LE RMS/pre-roll/start/min/silence/max utterance delimiter),
    `transcribe.go` (one STT stream per utterance, 20 ms/frame replay, exactly one final),
    `speak.go` (lazy TTS, verbatim text, concurrent `SendAudio` drainer, Close ordering),
    `tools.go` + `booking_tools.go` (strict tool schemas/decoding/results, per-call
    proposal/confirmation/capture/escalation state, booked-outcome consistency),
    `prompt.go` (fixed German policy + deterministic order JSON + greeting),
    `schema.go` (canonical outcome schema), `errors.go`; 92.9 % statements covered.
  - `internal/core/runner/`: `runner.go` (claim `scheduled→dialing`/attempts++, one
    call-lifetime `Dial`, event-driven transitions, optional `StreamReady`, agent handoff),
    `events.go` (post-answer relay + stable sentinels), `outcome.go` (outcome precedence and
    fixed fallbacks), `shutdown.go` (active-call cancellation/wait); 90.3 % covered.
- **Wiring/lifecycle:** `internal/app` constructs one stateless agent + one runner, exposes
  `App.Agent`/`App.Runner`, and `App.Close` drains the runner. `cmd/insteadly` closes the
  runner **before** `http.Server.Shutdown` on both the signal and listener-error paths.
  No new HTTP route, env key, `Summary` key, or module dependency.
- **Tests:** exhaustive core fakes (no adapter imports); `internal/app/m0_integration_test.go`
  composes the real C2 STT/TTS/dialogue adapters against loopback fake WS/SSE Mistral
  servers plus fake telephony and proves the booked chain (dial/events/statuses → canonical
  inbound → STT final → propose/confirm execution + exact results → streamed dialogue/TTS →
  non-silent canonical outbound → booked Finish/Hangup/attempts=1), plus
  callback_needed/failed/aborted and remote busy/no-answer variants.
- **Live harnesses (compile/skip only; NOT run):** `m0_live_test.go`
  (`TestLiveM0NoPhone`, double-gated on `LIVE_MISTRAL=1` + `MISTRAL_API_KEY`) and
  `m0_phone_live_test.go` (`TestLiveM0Phone`, additionally `LIVE_M0_PHONE=1` +
  `LIVE_TWILIO=1` + `TEST_PHONE` + full Twilio/tunnel config). New Makefile targets
  `live-test-m0` and `live-test-m0-phone`; both excluded from `verify`/CI.
- **Automated verification (observed):**
  - `/Library/Developer/CommandLineTools/usr/bin/make verify` → gofmt/vet clean,
    `go test -race -count=1 ./...` all packages `ok`, `OK: core imports no adapters`,
    binary built.
  - `golangci-lint v2.15.0` (from `/tmp`) → **0 issues**.
  - `make cover` → **87.0 %** total; **agent 92.9 %**, **runner 90.3 %**.
  - `go test -race -count=10 ./internal/core/agent ./internal/core/runner ./internal/app`
    → green.
  - `go test -tags live -count=1 -run 'TestLiveM0(NoPhone|Phone)$' -v ./internal/app`
    → both **SKIP** without gates.
  - `go mod tidy` + `git diff --exit-code -- go.mod go.sum` → no drift; still exactly
    `github.com/coder/websocket v1.8.15`.
  - `git diff main -- internal/core/domain internal/core/ports internal/httpapi docs/api.md`
    → empty.
  - No-env boot: `/healthz` 200 (`stub`/`local`), `POST /api/v1/orders` 201 `created`,
    `POST /api/v1/orders/abc/call` → 404 (no call route), SIGTERM → `shutting down`,
    exit 0.
- **Deviations (also in plan §13):** no live test was run (conductor runs the no-phone
  gate), so C3 is 🔵 not ✅; test-only constructor knobs `agent.Config.Sleep`,
  `agent.Config.CleanupTimeout`, and `runner.Config.ReadinessTimeout`; an active run
  canceled by `Runner.Close` returns both `ErrClosed` and `context.Canceled`; the gate
  discards sub-minimum noise and keeps listening, while the "please repeat" prompt is for
  an empty **final transcript**; `App` exposes both `Agent` and `Runner`.
- **Environment:** no new `.env`/`INSTEADLY_*` keys and no new module dependencies; the
  real key/phone/Twilio config were not read, and no live test or phone call was run. The
  sandbox needed `GOCACHE=/tmp/insteadly-go-cache` for Go builds/tests.
- **Post-review fixes (PR #3):** added `agent.LimitError`/`agent.IsLimit` so listen/
  silence timeout, repeated empty transcript, max turns, max tool rounds, and the agent's
  own max-call duration map to `failed/other` (provider deadlines stay `failed/error`);
  made the post-answer relay cancelable and drain-until-channel-close with an awaited
  shutdown on every exit (stack-trace leak test); fixed the `StreamReady` timer so events
  cannot reset the 20 s bound; rejected JSON `null`/wrong-type optional tool arguments and
  raw invalid UTF-8 in `capture_info`; wrapped the lost same-`Get` claim race with
  `domain.ErrInvalidTransition`; asserted the exact integration STT byte sequence and
  broader log hygiene; fixed the docs `.env` wording, plan whitespace, and the live-test
  failure text. New tests include `TestRunAgentConversationLimitsMapToFailedOther`,
  `TestRunProviderDeadlineIsFailedError`, `TestRunClaimLostAfterGetWrapsInvalidTransition`,
  `TestRunReadinessTimeoutNotResetByEvents`, `TestEventRelayShutdownStopsBlockedDrain`,
  `TestEventRelayDrainsUntilChannelClose`, `TestRunSilentHangupDoesNotLeakRelay`,
  `TestOptionalToolFieldsRejectNullAndWrongTypes`,
  `TestCaptureInfoRejectsNullAndInvalidUTF8`, and the agent limit assertions. No live test
  was run; C3 remains 🔵.
- **Post-review verification (observed):** `make verify` green (gofmt/vet, all race tests
  `ok`, `OK: core imports no adapters`, binary built); `golangci-lint v2.15.0` → **0
  issues**; `make cover` → **87.3 %** total, **agent 93.3 %**, **runner 93.2 %**;
  `go test -race -count=10 ./internal/core/agent ./internal/core/runner ./internal/app` →
  green; both live tests **SKIP**; `go mod tidy` no drift (still only
  `github.com/coder/websocket v1.8.15`); contract drift empty; `git diff --check
  main...HEAD` clean (plan whitespace fixed).
- **Live-gate follow-up (conductor's live run on `main` = `da3741d` failed):** fixed two
  independent causes on `fix/c3-live-gate` without running any live test:
  1. the STT/TTS realtime readers waited for a provider close frame after
     `transcription.done`/`speech.audio.done`, which with a ~9 s utterance produced
     `stt close: context deadline exceeded`; both now treat `done` as terminal (emit final /
     flush tail, `CloseNow`, return), with fake-socket regression tests that keep the
     connection open after `done`;
  2. the live scripted utterance was ambiguous (STT heard "Grundkontrolle") and the model
     skipped `capture_info`; the script now uses the explicit "Der Grund lautet Kontrolle"
     phrasing and the prompt lists the German→`capture_info` field mapping.
  Recorded in `plans/04-m0-e2e.md` §13; C3 remains 🔵 until the conductor's re-run passes.
- **Live-gate follow-up verification (observed):** `make verify` green (gofmt/vet, all race
  tests `ok`, `OK: core imports no adapters`, binary built); `go test -race -count=10
  ./internal/adapters/stt/mistral ./internal/adapters/tts/mistral ./internal/core/agent
  ./internal/core/runner ./internal/app` green; both live tests **SKIP**;
  `golangci-lint v2.15.0` → **0 issues**; `go mod tidy` no drift; contract drift empty;
  `make cover` → **87.4 %** total.
- **Residual live-gate fix (diagnostic run on `main` = `d6d7425` passed the chain but
  exposed a timeout ordering bug):** the agent's default `CleanupTimeout` was 5 s, shorter
  than the STT/TTS adapters' 15 s `finalDrainLimit`, so provider-latent end-of-input drain
  could be preempted with a bare `context deadline exceeded` → `failed/error`. The agent
  default is now **20 s** with a comment requiring it to exceed the adapter's 15 s bound;
  the runner's 5 s cleanup timeout (hangup/finalization only) is unchanged.
  `TestConfigDefaultsAndValidation` asserts the resolved zero-config timeout is ≥ 15 s.
  Recorded in `plans/04-m0-e2e.md` §13; no live test was run; C3 remains 🔵 pending the
  conductor's re-run.
- **Cleanup-timeout fix verification (observed):** `make verify` green (gofmt/vet, all race
  tests `ok`, `OK: core imports no adapters`, binary built); `go test -race -count=10
  ./internal/core/agent ./internal/core/runner ./internal/app` green; both live tests
  **SKIP**; `golangci-lint v2.15.0` → **0 issues**; `go mod tidy` no drift; contract drift
  empty; `git diff --check main...HEAD` clean.

### 2026-11-17 — C2 implementation session (Europe/Vienna)

- Implemented [plans/03-mistral-ai.md](plans/03-mistral-ai.md) end to end; committed on
  `feat/c2-mistral-ai` (PR opened in this session).
- **New packages** `internal/adapters/{stt,tts,dialogue}/mistral`:
  - `stt/mistral`: `adapter.go` (Config/New), `realtime.go` (WS client, bounded audio
    queue, cumulative partials, final-on-close), `batch.go` (multipart WAV→transcript),
    `wav.go`, `language.go`, `errors.go` + fake-server tests.
  - `tts/mistral`: `adapter.go`, `realtime.go`, `offline.go`, `audio.go` (float32 LE 24 kHz
    → 15-tap anti-alias + 3:2 polyphase → PCM16 16 kHz, 640-byte framing), `sse.go`,
    `errors.go` + unit/fake tests.
  - `dialogue/mistral`: `adapter.go`, `protocol.go`, `session.go` (history, pending calls,
    one-turn-at-a-time), `stream.go` (SSE, fragmented tool calls), `outcome.go`
    (finish_call), `sse.go`, `errors.go` + unit/fake tests.
- **Config/wiring:** nested `config.Mistral` + 8 new `INSTEADLY_MISTRAL_*` entries, strict
  validation, secret-safe `Summary`; `internal/app` wires all three with aliases
  `sttmistral`/`ttsmistral`/`dialoguemistral`. `make live-test-mistral` target (excluded
  from `verify`).
- **Automated verification (observed):**
  - `/Library/Developer/CommandLineTools/usr/bin/make verify` → gofmt/vet clean,
    `go test -race -count=1 ./...` all packages `ok`, `OK: core imports no adapters`,
    binary built.
  - `go test -race -count=10 ./internal/adapters/{stt,tts,dialogue}/mistral` → green.
  - `make cover` → **83.9 %** total; mistral packages **stt 83.9 %**, **tts 85.2 %**,
    **dialogue 89.5 %**.
  - `go mod tidy` + `git diff --exit-code -- go.mod go.sum` → no dependency drift.
  - `git diff main -- internal/core/domain internal/core/ports` → empty (no contract drift).
  - `go test -tags live -run '^TestLiveMistral$' ./internal/app` without gates → SKIP.
- **Live smoke (user-authorized):** `LIVE_MISTRAL=1 make live-test-mistral` →
  **PASS** — TTS `Guten Tag.` → 40 canonical 640-byte frames → realtime STT final transcript
  containing `guten` → one dialogue `capture_info` call (not executed). The plan's #1 risk
  (raw `pcm` float32 LE mono 24 kHz encoding) was **confirmed correct on the first attempt**.
- **Amendments (also in the plan §13):** Mistral closes both realtime WebSockets without a
  clean `1000` close frame after `speech.audio.done` / `transcription.done`; the TTS and STT
  readers now treat any close after `done` as success. Transport robustness only — not a
  PCM/model/message-shape mismatch.
- **Docs:** README status/config/layout/roadmap, `docs/architecture.md`, new
  `docs/mistral.md`, PROGRESS, `plans/03-mistral-ai.md` §13 amendments.
- **Environment:** key present under unprefixed `MISTRAL_API_KEY` (value never read/printed);
  app reads only `INSTEADLY_MISTRAL_API_KEY`. No new module deps.

### 2026-11-17 — C1 implementation session (Europe/Vienna)

- Implemented [plans/02-twilio-telephony.md](plans/02-twilio-telephony.md); automated
  checks are green. Committed on `feat/c1-twilio-telephony` (PR opened in this session).
- **New package** `internal/adapters/telephony/twilio`: `adapter.go` (New/Dial/registry/
  Handler), `client.go` (REST create/update/end, APIError), `session.go` (CallSession,
  ordered events, queues, Hangup, reaper, `StreamReady`), `stream.go` (Media Streams
  WebSocket, start validation, µ-law frames), `webhook.go` (voice/status/stream-status
  routes, signature gate), `twiml.go`, `signature.go`, `audio.go`, plus unit + fake-Twilio
  integration tests.
- **Wiring/config:** `App.Webhooks` mounted by `httpapi` only for twilio;
  `INSTEADLY_HTTP_PUBLIC_URL` and `INSTEADLY_TWILIO_RING_TIMEOUT_SECONDS` (default 0 =
  Twilio's ~60 s, opt-in); strict validation; `Summary` keys. One dependency:
  `github.com/coder/websocket v1.8.15`; `go.sum` added. CI cache path → `go.sum`.
- **Automated verification (observed):**
  - `make verify` → gofmt/vet clean, `go test -race` all packages `ok`,
    `OK: core imports no adapters`, binary built.
  - `golangci-lint v2.15.0` (copied to `/tmp`) → **0 issues**.
  - `make cover` → **84.1 %** total statements; twilio package **83.8 %**.
  - `go test -tags live -run TestLiveCall ./internal/app` without `LIVE_TWILIO` → skipped.
- **Boot matrix (observed):** stub boots and serves orders (healthz `telephony=stub`);
  twilio + public URL boots (healthz `telephony=twilio`, unsigned status webhook 403);
  missing public URL and `sip-trunk` fail with the expected `config:`/`not implemented`
  errors.
- **Live retry (01:02, user available):** the call rang and was answered, then completed;
  the live test failed at "Media Stream never attached" as designed. Twilio's trial
  substitution of `<Stream>` is the only reason no audio plays — a real call path is
  working.
- **Live Twilio verification (real calls, trial account):** dialing → ringing → answered →
  status callbacks → TwiML fetch → completed all worked; the TwiML fetch carries **no**
  `X-Twilio-Signature` (status callbacks do), so the voice route accepts an unsigned fetch
  only for a known call ID + matching `AccountSid`/`CallSid`. No Media Stream ever attached
  and Twilio emitted no stream-status callback: a **trial account strips `<Stream>`**
  (documented in the trial TwiML reference). The live test now fails explicitly when
  `StreamReady()` never fires. **Live audio is blocked on an account upgrade**, not on
  code.
- **Trial Calls API finding:** trial accounts reject optional Calls parameters
  (`Invalid or disallowed parameters ... trial accounts have limited parameter access`).
  The adapter now sends only `To`, `From`, `Url`, `StatusCallback`, and repeated
  `StatusCallbackEvent`; `Method`/`StatusCallbackMethod`/`Record` are omitted and
  `Timeout` is opt-in.
- **Deviations from the plan** (all recorded in the plan's Amendments):
  ring-timeout default 0 instead of 30; unsigned TwiML fetch guard; `statusCallback`
  diagnostic route accepts unsigned requests; µ-law 0x7f canonicalization in the test;
  `LIVE_TWILIO`/`LIVE_DTMF` instead of `INSTEADLY_LIVE_*` (strict config rejects them);
  `StreamReady()` test hook.
- **Docs:** README status/config/dependency/roadmap, `docs/architecture.md`,
  `docs/api.md`, new `docs/twilio.md`, Makefile `live-test`.
- **Environment:** cloudflared **2026.11.0** was downloaded to `/tmp` (not installed);
  its quick tunnel, including a WSS probe, worked. Twilio account is **Trial**; the shared
  trial number works for outbound calls, but `<Stream>` is blocked.

### 2026-11-17 — C1 planning session (Europe/Vienna)

- Wrote [plans/02-twilio-telephony.md](plans/02-twilio-telephony.md): full C1 plan
  (scope, preconditions, Twilio→port mapping, exact routes/events/audio pipeline,
  implementation steps, test matrix, exit criteria, risks). No C1 code written.
- Decisions recorded in the plan (rationale there):
  - **Dependency:** `github.com/coder/websocket` **v1.8.15** (pure Go, zero transitive
    deps, MIT) — Go has no stdlib WebSocket server. Pin it and switch CI caching to
    `go.sum`.
  - **No legacy-env fallback:** C1 keeps the C0 rule that only `INSTEADLY_*` variables are
    read. The unprefixed Twilio names in `.env` must be mirrored/exported by the user
    (`TEST_PHONE` stays test-only). This keeps `TestNonInsteadlyEnvIgnored` valid.
  - **Outbound DTMF:** Twilio Media Streams has no outbound `dtmf` message; plan uses the
    call-update/TwiML `<Play digits>` + stream-reconnect path, with an explicit live-test
    decision gate (fallback: `ErrDTMFUnsupported`, move to C4). Inbound DTMF is direct.
  - **Config:** add `INSTEADLY_HTTP_PUBLIC_URL` (public https origin for webhooks) and
    `INSTEADLY_TWILIO_RING_TIMEOUT_SECONDS` (default 30). Webhook routes:
    `/webhooks/telephony/twilio/{voice,status,stream,stream-status}/{callID}`.
  - **Live verification** needs a public HTTPS/WSS tunnel and costs trial credit, so it
    requires explicit user approval; if blocked, C1 must not be marked ✅.
- Pre-plan verification (observed): `go test -count=1 ./...` → all packages `ok`; Go
  **1.27.4 darwin/arm64**; `cloudflared`, `ngrok`, and the Twilio CLI are **absent**;
  `go.sum` absent; `.env` has `TWILIO_ACCOUNT_SID`, `TWILIO_AUTH_TOKEN`,
  `TWILIO_PHONE_NUMBER`, `TEST_PHONE` (names only, values never read); remote
  `origin git@github.com:artemidius/Insteadly.git`, branch `main`.
- Twilio docs re-checked 2026-11-17 (Media Streams message set, `<Connect>/<Stream>`,
  `<Play digits>`, Call resource/status callbacks, webhook signatures); sources are listed
  in the plan. No design conflict found.
- Nothing committed; `.env`, `bin/`, `data/` untouched.

### 2026-11-17 — CI/CD session (Europe/Vienna)

- Added GitHub Actions CI/CD; no application behaviour changed except one lint-driven
  error-wrapping fix.
  - `.github/workflows/ci.yml`: on push to `main`, PRs, manual — **lint** (gofmt, go vet,
    hexagon guard, golangci-lint), **test** (`-race`, coverage artifact), **build** +
    live smoke test (healthz + order create); binary artifact on `main`.
  - `.github/workflows/release.yml`: on `v*` tags — tests, cross-compile
    `linux/{amd64,arm64}` + `darwin/{amd64,arm64}`, SHA-256 checksums, artifact smoke
    test (version match), `gh release create` (auto pre-release for hyphenated tags).
  - `.github/dependabot.yml`: weekly grouped updates for GitHub Actions and Go modules.
  - `.golangci.yml`: golangci-lint v2 config (standard set + errorlint, misspell, nilerr,
    nolintlint, unconvert, wastedassign; gofmt/goimports formatters).
  - `Makefile`: `verify` (lint+test+check-deps+build) and `cover`; `.gitignore`:
    `coverage.out`, `dist/`; README: CI/CD section + badges.
- Fix: local storage now wraps malformed-ID errors with `%w: %w` (errorlint), so the
  message reads `order <id>: not found: invalid order id ...`.
- **Verification (local):** actionlint 1.7.12 → clean; golangci-lint 2.15.0 → **0
  issues**; gofmt clean; `go vet` clean; `make check-deps` → OK; `go test -race` all
  packages green, **83.8 %** statement coverage; `make build VERSION=citest`; CI smoke
  script green (healthz 200, order 201, 32-hex id); release cross-compile produced four
  static binaries + checksums (`file(1)` verified ELF/Mach-O targets).
- Pinned action versions (checked via GitHub API on 2026-11-17): `actions/checkout`
  v7.0.1, `actions/setup-go` v7.0.0, `actions/upload-artifact` v7.0.2,
  `golangci/golangci-lint-action` v9.3.0, `golangci-lint` v2.15.0.
- Deployment is intentionally **not** automated: DESIGN.md §6.5 (deployment target) is
  still open, so release artifacts are the CD boundary for now.
- Not committed/pushed in this session (no request yet).

### 2026-11-16 — C0 implementation session (Europe/Vienna)

- Implemented [plans/01-foundation.md](plans/01-foundation.md) end to end; all §7 exit
  criteria met. No commits made (`.env`, `data/`, `bin/` stay untracked/ignored).
- **Toolchain:** `brew install go` → **go1.27.4 darwin/arm64** (`/opt/homebrew/bin/go`).
  Module `github.com/artemidius/insteadly`, `go 1.27.4`, **zero external requires**.
- **Files created:** `go.mod`, `.gitignore`, `Makefile`, `README.md`,
  `docs/{architecture,api}.md`, `cmd/insteadly/main.go`,
  `internal/core/{domain,ports,config}/…`, `internal/adapters/storage/local/…`,
  `internal/adapters/stub/…`, `internal/app/{app,providers,logger}.go`,
  `internal/httpapi/{server,orders}.go`, plus `*_test.go` in every package with logic.
- **Verification (commands + observed results):**
  - `go vet ./...` → clean. `go test -race -count=1 ./...` → all packages `ok`
    (domain, config, local storage, stub, app, httpapi).
  - `/Library/Developer/CommandLineTools/usr/bin/make lint` → gofmt clean, vet clean,
    `golangci-lint not installed — skipped`.
  - `make check-deps` → `OK: core imports no adapters`.
  - `make build` → `bin/insteadly` (built with `-trimpath`, `CGO_ENABLED=0`).
  - Live smoke with **no `INSTEADLY_*` env**: `/healthz` → 200 `status:ok`, providers
    stub/local; `POST /api/v1/orders` → 201 + `Location` + 32-hex id, status `created`;
    list length 1; `GET /api/v1/orders/<id>` → `created`; `data/orders/<id>.json` exists
    with mode `0600`; unknown id → 404; `DELETE /api/v1/orders` → 405; unknown JSON field
    / oversized body covered by tests; SIGTERM → `shutting down`, exit code 0.
  - Negative startup: `INSTEADLY_TELEPHONY_PROVIDER=twilio` → exit 1
    `not implemented (lands in chunk C1)`; `INSTEADLY_STORAGE_PROVIDER=bogus` → exit 1
    validation; `INSTEADLY_NOPE=1` → exit 1 `unknown variable`;
    `INSTEADLY_RECORDING_ENABLED=yes` → exit 1 bool parse error.
- **Deviations from the plan (deliberate, small):**
  1. `internal/app` is split into `app.go` / `providers.go` / `logger.go`, and
     `internal/httpapi` into `server.go` / `orders.go`, to keep files smaller (user
     request). Package boundaries and dependency law are exactly as planned.
  2. Local-storage read paths map a malformed order ID to `ports.ErrNotFound` (such an
     ID can never exist), so the API answers 404 without duplicating the ID regex.
  3. Added `README.md`, `docs/architecture.md`, `docs/api.md` (user asked for docs; the
     plan's tree did not list them).
- **Environment notes:** `golangci-lint` still absent (optional);
  `/usr/bin/make` is broken by the Xcode 16.2/macOS 26 incompatibility
  (`xcodebuild ... -find make` → exit 34304) — use the CommandLineTools `make` or
  `brew install make`. The smoke-test `data/` directory was removed afterwards.
- **Next:** write `plans/02-twilio-telephony.md`, then start C1.

### 2026-11-16 — planning session (Europe/Vienna)

- DESIGN.md finalized (2026-11-16): Go hexagon backend, Twilio + Mistral, milestones M0–M4.
  Status per design: design only, no code written.
- Created [plans/01-foundation.md](plans/01-foundation.md): detailed C0 implementation plan
  (module path, exact directory tree, verbatim Go contracts for domain + all six ports,
  config surface with `INSTEADLY_` env prefix, local storage adapter spec, stub providers,
  composition root, HTTP API, full test matrix, exit criteria with smoke commands).
- Created this PROGRESS.md (register + update protocol).
- Environment verified (names only, values never printed):
  - **Go is NOT installed** on this machine (`go: command not found` everywhere checked) →
    `brew install go` is C0 step 0. Record the installed version here when done.
  - `golangci-lint` not installed (optional; `make lint` works without it).
  - `.env` contains: `TWILIO_ACCOUNT_SID`, `TWILIO_AUTH_TOKEN`, `TWILIO_PHONE_NUMBER`,
    `TEST_PHONE`. **Missing:** `MISTRAL_API_KEY` — required before C2's real Mistral calls.
  - No git commits, no git remote. Node 26 present (irrelevant until C6).
- Nothing implemented yet. Next: C0 per the plan.

---

## Environment facts every session needs

- **Workspace:** `/Users/q/Insteadly` — project name **Insteadly** (i-n-s-t-e-a-d-l-y).
- **Module path:** `github.com/artemidius/insteadly` — one word after the final slash:
  `artemidius/` + `insteadly`. A doubled `in` (`ininsteadly`) is the wrong spelling and must
  never be typed.
- **Go toolchain:** go1.27.4 darwin/arm64 at `/opt/homebrew/bin/go`; module directive
  `go 1.27.4`. C1 adds exactly one module, **`github.com/coder/websocket` v1.8.15** (pure
  Go, zero transitive deps); `go.sum` has two lines. Keep the dependency list this short;
  any further dependency is a plan-level decision.
- **Twilio account:** currently **Trial**. Status callbacks/TwiML fetch work; the trial
  strips `<Stream>` (no live audio until upgrade) and rejects optional Calls parameters
  (`Method`, `Timeout`, `Record`, `StatusCallbackMethod`, ...). The TwiML `Url` fetch is
  **unsigned**; status callbacks are signed. Live-test flags are `LIVE_TWILIO=1` and
  `LIVE_DTMF=1` (unprefixed so strict config ignores them).
- **make:** use `/Library/Developer/CommandLineTools/usr/bin/make` (the `/usr/bin/make`
  shim is broken by the Xcode 16.2/macOS 26 issue); `golangci-lint` optional/absent
  (CI installs v2.15.0 itself).
- **CI/CD:** GitHub Actions — `ci.yml` (push/PR/manual: lint, race tests, build+smoke),
  `release.yml` (`v*` tags: cross-compiled binaries + checksums + GitHub release),
  Dependabot weekly. Local parity: `make verify` / `make cover`; CI-only linter:
  `golangci-lint` per `.golangci.yml`.
- **Binary / command dir:** `cmd/ininsteadly` is wrong — correct is `cmd/insteadly`, binary
  `bin/insteadly`.
- **Config:** env prefix `INSTEADLY_`, dots→underscores (e.g. `INSTEADLY_TELEPHONY_PROVIDER`);
  precedence real env > `.env` > defaults; unknown `INSTEADLY_*` vars are a startup error
  (strict mode). Secrets are never logged and never printed.
- **Canonical audio:** PCM16 LE mono 16 kHz everywhere inside the core (`domain.FrameBytes`
  = 640 B = 20 ms). All codec conversion happens inside adapters.
- **C6 web toolchain:** Node v26.4.0 + npm 11.17.0 (no pnpm). `web/` pins React 19.3.1,
  Vite 8.3.8, TypeScript 7.0.2 (native compiler works with `@vitejs/plugin-react` 6.3.0 —
  no TS5 fallback needed), Vitest 5.1.0, Testing Library, jsdom. `package-lock.json` is
  committed; `web/node_modules/`/`web/dist/` are gitignored. `make build` embeds the SPA
  (`-tags webembed`) and needs Node; `make verify` uses `make build-go` and does not.
- **C6 auth/payments defaults:** `auth.mode=off` and `payments.provider=stub`; cookie mode
  is `INSTEADLY_AUTH_MODE=cookie`, Stripe is `INSTEADLY_PAYMENTS_PROVIDER=stripe` plus the
  three `INSTEADLY_STRIPE_*` settings and an https `INSTEADLY_HTTP_PUBLIC_URL`. Local
  sessions are in-memory; Postgres persists users/sessions. No real Stripe charge or
  Twilio/live-phone run has been performed.
- **Credentials:** `.env` must never be committed (it is git-ignored). The app reads it only
  through the registry of `INSTEADLY_*` names; the **unprefixed** Twilio names already in
  `.env` are not read (C1 decision — mirror/export them as `INSTEADLY_TWILIO_*`). `TEST_PHONE`
  is read only by the build-tagged live test. `MISTRAL_API_KEY` (unprefixed) is present in
  `.env`; the app reads only `INSTEADLY_MISTRAL_API_KEY`, and only the build-tagged
  `LIVE_MISTRAL=1` smoke reads `MISTRAL_API_KEY` directly.
- **Tunnel:** `cloudflared` 2026.11.0 works from `/tmp` (quick tunnel; HTTP + WSS verified);
  it is **not installed** globally. The tunnel URL must equal `INSTEADLY_HTTP_PUBLIC_URL`
  (scheme + host, no trailing slash) or Twilio webhook signatures fail with 403.
- **C1 webhook surface:** `/webhooks/telephony/twilio/{voice,status,stream,stream-status}/{callID}`,
  mounted only when `telephony.provider=twilio`. Status callbacks require a valid
  `X-Twilio-Signature`; Twilio does **not** sign the TwiML `Url` fetch (verified live), so
  the voice route requires a known call ID plus matching `AccountSid`/`CallSid`. The WSS
  handshake is validated by AccountSID + call ID + media format. Trial accounts strip
  `<Stream>`; live audio needs an upgraded account.
- **C3 execution surface:** `internal/core/runner.Runner.Run` is the only invocation path;
  there is **no** public place-call/status endpoint. `internal/core/agent` owns the M0
  energy/silence gate (640 B frames, RMS≥500, 200 ms pre-roll, 30-frame end silence,
  15 s max utterance, 20 s listen timeout) and exactly four executed tools; `finish_call`
  stays adapter-intercepted. The full rules live in `docs/agent.md`. The credential-free
  fake-Mistral chain is the CI proof; `make live-test-m0` (real Mistral, no phone) is the
  remaining C3 gate and `make live-test-m0-phone` stays deferred behind the Twilio upgrade.

---

## Update protocol (obligatory for every session)

1. **Session start:** read DESIGN.md → this file → the current chunk's plan (see roadmap
   table). Check the roadmap and session log for where work stopped.
2. **During work:** follow the current plan exactly. Deviations are allowed only with a
   reason; log them in the session entry — do not silently edit a plan that is being
   implemented. Plans become read-only once implementation of that chunk starts; amend via
   a dated "Amendments" subsection inside the plan file if unavoidable.
3. **Session end (always):**
   - append a session log entry (date, timezone; what was done; files changed; exact
     commands run + observed results; what remains);
   - update "Status at a glance";
   - update the chunk table row: 🔵 when starting a chunk, ✅ when its exit criteria are met
     (with the evidence), ⛔ with the concrete reason if blocked;
   - record new environment facts (installed tools/versions, new `.env` key *names only*).
4. **Chunk done:** mark ✅, then write the next chunk's plan file before writing any code
   for it (same structure as `plans/01-foundation.md`).
5. **Never:** commit unless the user asks; force-push or rewrite history; print or copy
   secrets; read `.env` values into logs.

---

## Conventions (stable decisions, see also C0 plan §5)

- Errors wrap with `%w`; sentinels live in `ports`/`domain`. Logs via `log/slog`, snake_case
  keys, `request_id` on every HTTP log line. JSON field names snake_case, timestamps RFC3339.
- The core (`internal/core`) never imports adapters — enforced by `make check-deps`.
- Only `internal/app` (composition root) imports both core and adapters.
- `make` targets: `build`, `run`, `test` (with `-race`), `lint`, `check-deps`, `fmt`,
  `clean`, `clean-data`. `golangci-lint` optional.

---

## Open design questions (DESIGN.md §6) — where they get resolved

| # | Question | Resolve in |
|---|---|---|
| 1 | Dialogue tool surface + outcome JSON schema | C2/C3 (adapters + agent engine) |
| 2 | Scheduler semantics (retries/backoff; reception-hours source) | C5 |
| 3 | Clinic directory (praxisplan.at, licensing, freshness) | C5/C6 |
| 4 | Payments provider confirmation (Stripe assumed) | before C6 |
| 5 | Deployment target (EU region preferred) | before C7 |
| 6 | Compliance gate (EU AI Act, GDPR, TKG, abuse prevention) | before production, per design |
| 7 | Coarse `DialogueEngine` port — adopt now or later | **Resolved in C3:** not adopted; the fine-grained STT/TTS/Dialogue ports were sufficient. Revisit only for a real managed-pipeline adapter. |

