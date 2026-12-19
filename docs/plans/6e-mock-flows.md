# Stage 6E — Mock-backed customer flows

**Status:** 6E1 merged (`cd2ee51`); 6E2 implemented on `phase6/mock-flows-2` (PR open) · 2026-12-19
**Base:** clean worktree `/Users/q/Insteadly-phase6` on `main` `112fe14`.
**Scope source:** `docs/plans/mvp-phase6.md` §0, §5.4, §5.5; composition rules from
`docs/plans/6c-auth-app.md` §3.5/§5 and `docs/plans/6d-payments-test.md` §2–§3; email
boundary from `docs/plans/6f-email-launch.md`.
**Branches:** `phase6/mock-flows-1` and `phase6/mock-flows-2` (see §11).
**Stage exit:** both PRs merged. 6E1 alone is an intermediate, reviewable PR and is not a
complete stage.

This stage makes search, the call-card form + assistant, requests, live transcript,
outcome and appointment usable end-to-end with **clearly labelled dummy data and a
non-dialling call runner**. It does not implement auth/shell (6C), real or test Stripe
purchases (6D), Resend (6F), a real directory, telephony, live legal documents or
production readiness.

## 1. Verified starting point and the gap

Verified in this worktree:

- `internal/app/app.go` composes the shipping product with the embedded catalogue (market
  disabled, all gates false), a real directory store, `directory.Service.AllowSynthetic`
  false, `callcard.Service.Legal=nil`, `calls.Service.Consent=nil`, no transcript consent
  and no call runner unless `calls.enabled`. This is correct fail-closed behaviour and
  stays the default.
- `internal/httpapi/e2e_account_fixture_test.go` already proves the useful shape:
  `cataloguefixture` + `directoryfixture` + `AllowSynthetic`, `intakefake`, a fake
  `calls.Runner` that advances the durable attempt to finished and emits utterances, the
  **real** scheduler finalising credits/appointments/notifications, the **real**
  transcript service, and `legalfake.New()` for a separate call/transcript consent scope.
  The fixture is test-only and manually composed; it is the blueprint, not a component to
  import from production.
- The synthetic directory dataset has two practices and a JSON-backed reader
  (`internal/adapters/directory/fixture`). Production visibility requires verified,
  non-synthetic records, a valid E.164 phone, hours and provenance. `AllowSynthetic` is the
  only switch admitting `synthetic_fixture` records.
- Call-card requirements return `ready:false` until a separate call/transcript consent
  source returns complete documents. Confirmation stores the consent snapshot. The scheduler
  and transcript service re-check the snapshot against the current scope.
- Calls require an enabled market with all gates, a supported call language, the durable
  dialing switch, a verified phone (`scheduler.go` currently reads the raw
  `user.PhoneVerified`) and a credit reservation. Only the `de` call profile is certified;
  `en` requests created from the existing test market would be rejected as
  `call_language_unsupported`.
- `internal/publicsite` has no call/transcript consent pages or method. The public site's
  privacy/terms set is the account-creation scope and must not absorb the call scope.
- 6C adds the isolated test-phone fallback: `INSTEADLY_AUTH_TEST_PHONE_FALLBACK`, a separate
  store marker (client `phone_test_verified`) and `RequireVerifiedPhone` accepting it only
  while the flag is on. Real calls must continue to require the real provider-verified
  phone. 6D adds `INSTEADLY_CATALOGUE_MODE=payment_test` (only with development +
  `call_packs.mode=test`), the only source that enables at-vienna with all gates.
- 6F owns real email delivery and the email provider. Its plan expects the 6E mock flow to
  produce mock call outcomes while notifications are enabled.

The gap is a **production-importable, config-only mock composition** plus a labelled
first-run dataset. Today nothing selectable by config supplies the directory, assistant,
consent, runner or transcript translation.

## 2. One switch and the hard boundary

Add one dev-only switch:

- `INSTEADLY_DEMO_MODE` → `config.Demo.Mode`; values `off` (default) and `mock`.
  Any other value is a config error. `Summary` prints only the mode name.
- The app also exposes `demo.mode="mock"` in `/api/v1/public/client-config` so the 6C
  shell and 6C dashboard can render a persistent **Demo data** notice. No demo data is
  served without an account session; there is no auth bypass, public demo endpoint or
  request parameter that enables the mode.

`demo.mode=mock` is refused when `environment=production`, by both `config.Validate()` and
`app.New` (defence in depth). It is also refused when the 6D dependency is absent:

- `catalogue.mode` must be `payment_test` and the configured catalogue must be the one
  passed to all consumers (public site, credits, directory, call cards, calls). **6E adds
  no second catalogue and never flips the shipping seed.** 6D's own guards (development,
  `call_packs.mode=test`, test Stripe key/webhook/public URL) still apply; the demo recipe
  therefore includes those values. If 6D's mode is not available, 6E cannot start.
- 6D's payment-test overlay must advertise only call languages that have a certified
  profile. This pass has only `de`. Coordinate a small change so `payment_test` exposes
  `at-vienna.call_languages=["de"]` (the test-only `fixture` may keep its broader list).
  The demo composition validates this and fails startup with an actionable message if an
  uncertified language is advertised, instead of offering a call language that can only
  fail later.

The demo composition is fixed by the mode, not by a growing set of booleans:

- **Directory:** the production-importable demo reader, `AllowSynthetic=true`.
- **Assistant:** the deterministic demo assistant instead of an external provider.
- **Consent:** the provisional call/transcript scope (below).
- **Calls/transcript (6E2):** the mock runner, the real scheduler, the real transcript
  service, a short demo-only retention, demo pacing and a demo translator.
- **Notifications:** when notifications are not otherwise configured, the existing
  notifications service with a checked-in provisional in-app-only policy and no email
  sender. When 6F later enables its own dev notification configuration, that configured
  policy/sender is used; 6E adds no email provider.
- **Real-provider refusals:** with the mode on, reject non-`stub`/non-off telephony, STT,
  TTS and dialogue, the real translator provider, and the OpenAI/DeepSeek intake provider.
  No audio recording. This prevents a misplaced credential or provider choice from
  producing real egress when the UI promises mock data. 6F's email provider is a later,
  deliberate change to this guard.
- The mode never changes auth, account legal requirements, pricing or 6D checkout. The
  documented browser demo uses 6C's Firebase auth and (while SMS is billing-blocked)
  6C's test-phone fallback. The test-verified phone is labelled as test data, not as a
  verified real number.

The mode is easy to remove: switching it off restores the existing shipping composition;
there is no migration, public route or request-time selector. Demo writes still land in
the configured owner-scoped store, so **never point demo mode at a database/storage
directory that will become production data**; use a separate demo data directory/DB and
discard it when switching off. This operational rule belongs in the runbook.

## 3. Mock directory and "any suitable practice"

Create a production-importable source under `internal/adapters/directory/demo` with its
own embedded JSON dataset. Extract the dataset-independent JSON reader and synthetic-label
validation now duplicated in `internal/adapters/directory/fixture` into a shared
non-test package (`internal/adapters/directory/synthetic` or equivalent); `fixture` becomes
a thin wrapper over its existing dataset, so the two datasets cannot drift in search or
visibility logic. `internal/app` imports only the demo package, never `fixture`.

Dataset decision:

- 6–8 practices in at-vienna, at least two per active specialty (start with the existing
  `general_medicine`, `pediatrics`, `dermatology`), two doctors each, realistic hours and
  de/en display languages, with `de` available for calls after the 6D call-language
  coordination. This gives "any suitable" real candidate choice.
- Every practice/doctor keeps `verification_status=synthetic_fixture` and
  `synthetic=true`, provenance source "Insteadly demo dataset", a `.invalid` source URL,
  a "Demo data only — not a real directory" licence, fixed verification dates and a
  dataset version. Phones use a documented reserved dummy block, pass the E.164 check for
  display, and are **never** passed to a dialer or shown as real contact data. Use
  obviously demo names (`Demo ...`), not real doctors, practices, addresses or numbers.
- The data is in-memory, read-only and never imported into the real directory store. It
  only exists when the mode is on. Search paging, specialty/city filtering and doctor
  matching reuse the existing service.

`AllowSynthetic=true` is set only by this demo composition (or tests). The service's
`Visible`/`visibleDoctors` rules and the UI `synthetic` labels remain the separation
mechanism. Update the field comment and the existing production-composition test to state
that demo mode is the only env-selectable path and production refuses it.

"Any suitable practice" needs no new product mode: it already uses
`CallCardTarget{Mode: any_suitable}`, the resolver's market/call-language/visibility
filtering and exclusion list, and the scheduler's frozen candidate snapshots. Verify
specific-practice, any-suitable, specialty-filtered, excluded-candidate and no-candidate
paths with the demo data. The assistant and any-suitable flow never choose a concrete
practice; the server/scheduler resolves candidates. The call card keeps the existing
"user reviews and confirms" rule; there is no auto-submit.

Because 6D's test catalogue enables the market for payments, its public projection may
look available. 6D's test-mode marker remains; 6E adds the **Demo data** label in the
authenticated directory/call surfaces and never claims that Vienna is live. The public
marketing copy remains 6B's concern.

## 4. Call-card assistant

Add a production-importable deterministic assistant under
`internal/adapters/intake/demo` (no LLM, no network, no API key/health-data approval).
It reuses the same `ports.IntakeAssistant` contract and the real `intake.Service`
(validation, rate limit, timeout, server-owned fields, no persistence/confirmation).

Decision: keyword/structure-based proposals on the current draft — default
`any_suitable`, use `de` for the demo call language, map a short bounded list of
specialty words (`Haut`/skin → dermatology, `Kinder`/child → pediatrics, general/GP →
general medicine), preserve server-validated requester/patient/reason fields, return a
follow-up question when DOB is missing, and never return a practice ID or a server-owned
field. Emergency/safety wording produces the existing safety response, not advice. The
response is labelled as a demo assistant in the UI; the user still edits and confirms.

The existing assistant UI/API is reused. The demo provider is selected only by the mode;
a configured external intake provider is refused. The assistant cannot read the real
directory store for a specific practice in the demo path except through the normal
directory service. No patient data leaves the process.

## 5. Provisional call/transcript consent scope

The call-card confirmation, scheduler and transcript gates need a separate reviewed scope.
Add a content-driven provisional scope without touching the account-creation scope:

- Two new legal pages under `internal/publicsite/content/en/legal/`:
  `call-consent` and `call-transcript-consent`, using 6B's `provisional` mechanism,
  placeholder identity **Dohn Doe, Foobar GmbH**, explicit "provisional / not final legal"
  copy, version `phase6-provisional-1` (or the 6B placeholder version), effective date,
  reviewed+provisional flags and noindex. They cover the AI assistant disclosure,
  appointment authority, call handling and transcript capture/owner access/retention.
- A separate manifest/service method (`RequiredCallConsentDocuments`) mapping the locale
  to those two IDs. Do **not** add them to `consent-required.json`; account sign-up must
  keep requiring only privacy/terms. Reuse the existing fail-closed validation: missing,
  draft, unversioned, non-legal or duplicate documents fail the whole scope.
- Wire `CallCardService.Legal`, `Calls.Consent` and `Transcript.Consent` to this source
  **only** in the demo composition. The shipping composition keeps all three absent and
  the existing legal-unavailable behaviour. The new pages are linked from the legal/footer
  navigation and are clearly placeholders until real review replaces their versions.

This makes `GET /api/v1/call-cards/requirements` ready, lets confirmation record the
snapshot and keeps the real scheduler/transcript consent checks intact. Acceptance of the
provisional scope is not a claim that final legal documents exist. Replace versions/pages
and wire the reviewed scope for real calls in the next pass.

## 6. Mock call runner, live transcript, outcomes and appointments (6E2)

Add a production-importable `calls.Runner` implementation under
`internal/adapters/calls/demo`. It is constructed with only the call-attempt backend, the
transcript sink, a clock and test-settable pacing — **no telephony, STT, TTS, dialogue or
recorder dependency**. This structural absence, not a runtime branch, is the guarantee
that it cannot dial.

Behaviour:

- Advance the durable attempt through `dialing → ringing → in_call → finished` using the
  store's transitions, with short pacing (roughly a couple of seconds total; zero pacing
  in Go tests) so the browser can observe the calling state.
- Emit a fixed, bounded German demo script through `transcript.Service.EmitTranscript`:
  AI/demo disclosure, request for an appointment, practice response, confirmation. It
  uses the selected practice name and generic wording, not the user-entered patient name,
  real practice data or health details; the final confirmation matches the outcome. No
  audio is stored. Add a deterministic demo translator for the same known lines, used only
  by the demo transcript composition, so the owner sees both original and translated
  text; no real translation provider is contacted.
- Return a `booked` outcome with a complete future slot (next weekday, 30 minutes) derived
  from the attempt/practice timezone, the selected practice name and a demo doctor, and a
  `DEMO-…` confirmation reference. The **real** scheduler's `appointmentFromAttempt`
  validates it and creates the one appointment, consumes/retains the credit according to
  the existing rule, and publishes the outcome. The mock runner does not write
  appointments, credits or notifications itself.
- Every interactive demo call deterministically books. Non-booked outcomes
  (callback/no-answer/invalid) remain exercised by existing service tests and can be
  added to seed history later; there is no hidden UI outcome selector. This keeps the
  user flow predictable.
- A demo run may never fall back to the real runner. In demo mode `app.New` does not
  construct `CallsAgent`/`CallsRunner` or a real call path, does not construct real
  telephony for this flow, and wires the mock runner as `calls.Service.Runner`. Enable the
  durable dialing switch and the scheduler loop for the demo; with no real runner and only
  stub providers, the switch cannot place a call. Reject non-stub providers as above.
- Phone gate: consume the single shared verification predicate established by 6C instead
  of adding a second fallback. In the calls scheduler, allow the 6C test marker **only**
  when `demo.mode=mock` and 6C's fallback flag is enabled; otherwise the existing real
  `PhoneVerified` requirement remains. The real call path (mode off or any real runner)
  never accepts the test marker. This is the explicit "test-verified phone may use mock
  calls, never real calls" rule; test both sides and the real-runner composition.

The existing transcript service/hub, SSE endpoint, request status SSE, scheduler
finalisation, appointment validation, credit ledger and notification service are reused;
no parallel demo call pipeline is created. The requirement/policy remains: calls only
after explicit call-card confirmation, no medical advice, existing safety responses.

## 7. First-run demo dashboard data

6C builds the dashboard from existing owner-scoped APIs and deliberately adds no sample
rows. 6E adds a **per-user, idempotent** seed so a signed-in demo user's first visit is
useful. It is owner-scoped store data created through real services, not API response
fake rows.

- Route: `POST /api/v1/demo/seed`, registered only when `demo.mode=mock`; 404 otherwise.
  Requires an account session and the same phone gate as call-card operations (real or
  6C's test-verified marker). No request body; no client-supplied IDs or amounts.
- The shell/dashboard calls it once when `demo.mode=mock`, then refetches the existing
  dashboard APIs. If seeding is blocked by an unverified phone, show 6C's existing
  verify-phone action; do not bypass the gate.
- Seeder: under a per-user single-flight lock, find/reuse its marker (a deterministic
  `demo-seed:<userID>` note/marker and idempotency keys), so repeated/concurrent calls
  produce one dataset. It:
  1. grants a clearly labelled demo credit lot (idempotent key, market/timezone from the
     catalogue, expiry in the future; this is a **demo grant, not a purchase** — no fake
     receipt/purchase history, which stays 6D's real test-mode purchase);
  2. creates and confirms one call card through the real service for the demo practice
     (requester/patient names `Demo Requester`/`Demo Patient`, an obviously demo reason,
     accepted provisional consent scope), then waits for the real scheduler + mock runner
     to complete it;
  3. verifies the resulting request, attempt/transcript, booked outcome, appointment,
     consumed credit and in-app notification. The runner emits the transcript as part of
     execution; wait for the transcript snapshot with a bounded timeout so a first visit
     never shows a half-written record. The notification is produced by the existing
     service/worker from the real event (the provisional policy defaults to in-app, no
     email); if the worker is not configured, use the service's existing sweep/run API,
     not a second notification path;
  4. leaves a labelled draft call card as well as the completed one, so both lists have
     content.
- Do not seed purchases, refunds, receipt URLs, real email, a real verified phone, real
  directory records or anything labelled as real. Do not seed a support/staff view. Demo
  history is deleted with the user's data; switching the mode off does not silently merge
  it into a real environment (see the separate-data rule).
- All generated records carry obvious demo markers: names/reasons above, `Demo Doctor` as
  needed, `DEMO-` confirmation reference, a demo notification policy version, and the
  global shell banner. The transcript script uses generic wording, never the entered
  patient name. Full seed content lives in one `demo_data.go` (plus the embedded JSON
  directory), so replacing names/amounts/dates is a single-file change.

The dashboard then shows credits/expiry, the completed request/outcome/transcript, the
upcoming appointment, the draft card and an unread in-app notification via 6C's existing
sections. 6D's purchase history appears only after an actual test-mode purchase; 6F's
email appears only after 6F enables it.

## 8. Customer UI changes

- 6C shell: add the persistent **Demo data** notice when the client config reports mock
  mode, with "not real practices; use sample details only; do not enter real patient
  information". 6C owns the shell; coordinate the component slot and do not add a second
  shell.
- Search: reuse existing synthetic banners, update the copy to "Demo data — not real
  practices" and label demo phone/hours as display-only. Keep `any_suitable`, specific
  practice and exclusion controls. No real contact action.
- Call card + assistant: label the demo assistant and demo mode; show the provisional call
  consent documents and checkboxes returned by requirements; keep review/confirm, no
  auto-submit. Make the phone-gated action link to 6C verification when needed.
- Requests/transcript/outcome/appointment: keep the existing pages; ensure they display
  the mock runner's live transcript (SSE), status transitions, booked outcome and
  appointment without unavailable/error states once the call completes. Show the
  `DEMO-` reference and demo labels. No transcript for an unconsented/unverified user.
- Dashboard: add the one-time seed call + refresh after it succeeds; show the demo notice;
  no new aggregate endpoint, no fabricated rows, no purchase/Stripe UI in 6E.
- Error handling: demo seed failure is a small non-blocking notice with retry; the rest
  of the dashboard still loads. 404/off behavior stays for non-demo mode.

Use the shared design-system classes/tokens from 6B and i18n keys; no new UI library or
token sheet.

## 9. Cross-stage contracts

| Stage | 6E needs | 6E must not do |
|---|---|---|
| 6B | Shared tokens/classes; provisional legal page mechanism, identity and noindex/analytics-off behavior; footer legal links. | Rebuild the public design, add legal text as final, or enable analytics on provisional pages. |
| 6C | Firebase auth, shell, dashboard and account/phone UI; `INSTEADLY_AUTH_TEST_PHONE_FALLBACK`; a shared verification predicate and the server test marker; client config extension. | Implement auth, shell, a second phone fallback, or treat the test marker as real verification. |
| 6D | `INSTEADLY_CATALOGUE_MODE=payment_test` (the only enabled at-vienna source) with `call_languages` limited to certified profiles (`de`), test-mode Stripe and the existing purchase UI. | Add another catalogue, bypass 6D's test guards, or fake purchase/receipt rows. |
| 6F | It may later enable its configured notifications/email provider in this dev demo. | Add Resend or real email in 6E; 6E's provisional policy keeps email off. |

The documented demo recipe is development-only: `auth.mode=firebase`, 6C test-phone
fallback while SMS is unavailable, `catalogue.mode=payment_test`, `call_packs.mode=test`
with test keys, `demo.mode=mock`, public site origin, loopback/local storage. It is not a
production configuration.

## 10. Tests and evidence

**Go (`go test ./...`, `make verify`, targeted package tests):**

- Config: parse/default/unknown values; production refusal; mode requires 6D's
  payment_test catalogue; independent `app.New` refusal; `Summary`/client-config mode only;
  shipping default still has `AllowSynthetic=false`, no call-consent wiring and no demo
  runner/assistant. Real-provider selections are refused under the mode.
- Directory: shared reader keeps fixture tests green; demo dataset labels/provenance/
  reserved numbers/version; demo visibility only with the mode; production service hides
  it; search/pagination/specialty/doctor; any-suitable candidate resolution, exclusion and
  call-language filtering; no-candidate path.
- Assistant: deterministic fields/specialty mapping/follow-ups; no practice ID or
  server-owned field; no network; safety response; unconfigured external provider refused.
- Consent: manifest validation and fail-closed cases; requirements ready only in demo;
  confirmation records both docs; shipping still fails closed; account required-legal set
  unchanged; provisional pages render, are noindex and carry the placeholder identity.
- 6E2 runner/flow: attempt state transitions; zero telephony dependency; transcript
  utterances/translation; booked outcome → real scheduler → appointment + credit rule +
  notification; any-suitable and specific paths; deterministic clock/pacing; no real
  runner constructed; production/test-phone gate both positive and negative (test marker
  works only with demo + 6C flag; real path never); SSE live transcript and status events;
  owner scoping; seed idempotency/concurrency, verified-phone gate, no purchases created,
  demo route 404 when off.
- Keep all existing 3A/4A/4B/5A tests and `make verify` green. Do not weaken the guards;
  add the new allowed composition explicitly.

**Vitest/RTL:** demo banner and seed-once/retry behavior in the shell/dashboard; labels in
search/call card/assistant/consent/transcript/appointment; loading/empty/error states;
no real-contact affordance; phone gate uses 6C's helper. Reuse existing call card/request
tests; no new npm dependency.

**Playwright (`make build`, `make web-e2e`, `npm run test:e2e`):** add a separate demo
fixture server/config (do not repurpose the existing synthetic fixture semantics) that
shares the production-importable mock components but uses the test-only auth provider and
test database. The spec signs in as a demo user, triggers the first-run seed, and walks
search → call card → assistant → consent → confirm → live request/transcript →
outcome/appointment → dashboard. Assert demo labels, the provisional consent, `any
suitable` and specific practice, no external network, no console errors, no failed
same-origin requests, and no real dial. Extend existing shell/accessibility/mobile checks.
The Go app.New tests prove the real composition; the browser fixture must exercise the same
components, not old `e2efixture` call hooks. Existing Playwright specs remain.

**Screenshots/live evidence:** capture desktop 1440×900 and mobile 390×844 for dashboard
(first-run seeded), search, call card/assistant/consent, request in progress with live
transcript, outcome and appointment; save under `docs/evidence/phase6e/`. Check console and
network (only loopback). Record exact commands/results, including a production-mode startup
smoke showing `demo.mode=mock` is refused. Run the loopback real binary with the documented
demo recipe and 6C/6D settings; report the phone-fallback/real-phone state honestly. Any
host/live deployment is through the combined 6F release or owner request, never with
`environment=production`; record the live URL smoke separately. No secrets, session cookies
or real patient data in evidence.

## 11. Implementation split

The stage is two reviewable PRs; both are planned and both must land before 6E exit.

**6E1 — demo directory/search + call cards + assistant.**
Config switch and production/6D guards; shared synthetic reader + demo dataset;
`AllowSynthetic` demo wiring; demo assistant; provisional call-consent pages/manifest and
call-card `Requirements`/confirmation wiring; shipping-composition regression tests;
client demo flag, demo banner labels and search/call-card/assistant UI. Calls remain off:
6E1 must refuse/avoid enabling the call runner (no real calls are possible). It can create
and show a confirmed queued request, but it is not a complete 6E.

**6E2 — mock calls/transcript/outcomes/appointments + first-run demo.**
Mock runner + demo translator; scheduler/transcript/notification demo composition; phone
gate for 6C's test-verified marker only; live transcript SSE; outcome/appointment display
through the existing real finalisation; `/api/v1/demo/seed`; dashboard seed-once/refresh;
Playwright demo fixture/spec; screenshots/live evidence and docs. It removes the 6E1
interim "no calls" restriction and forces the demo call scheduler.

## 12. Likely files

- `internal/core/config/{config.go,env.go}` + config tests.
- `internal/app/{app.go,demo.go,demo_seed.go,demo_data.go}` (or equivalent demo
  composition/seeder package), `internal/app/demo_test.go`; embedded demo notification
  policy.
- `internal/adapters/directory/synthetic/*` (extracted reader/validation),
  `internal/adapters/directory/fixture/*` (delegate), `internal/adapters/directory/demo/*`
  and its JSON dataset.
- `internal/adapters/intake/demo/*`; `internal/adapters/calls/demo/*`;
  `internal/adapters/translator/demo/*` (6E2).
- `internal/publicsite/{legal.go,content.go}`, `content/en/legal/call-consent.json`,
  `call-transcript-consent.json`, `content/call-consent-required.json`;
  publicsite/legal tests.
- `internal/core/calls/{scheduler.go,service.go}` (shared phone predicate/allow-test flag
  only), `internal/core/auth` (shared predicate; 6C owns its implementation) and tests.
- `internal/httpapi/{server.go,demo.go,identity.go,client config}` (seed route, demo
  client flag); `internal/httpapi/e2e_account_fixture_test.go` or a new demo fixture.
- `web/src/types.ts`; `web/src/shell/*` notice; `web/src/dashboard/*` seed call;
  `web/src/directory/SearchPage.tsx`; `web/src/callcards/*`; `web/src/requests/*`,
  `web/src/appointments/*`; i18n messages; tests.
- `web/playwright.config.ts`, `web/e2e/support.ts`, new `web/e2e/mock-flows.spec.ts`,
  visual-evidence additions.
- `docs/evidence/phase6e/*`, `PROGRESS.md`, runbook/demo-deployment update,
  `docs/plans/README.md` status.

## 13. Risks and mitigations

- **Mock data mistaken for real or leaks into production.** Production refusal at config
  and app; `.invalid`/reserved numbers; `synthetic` flags + UI banners; separate demo
  store/DB; no imports into the real directory store; README/runbook rule. Do not claim
  live availability or final compliance.
- **Accidental real dial.** Mock runner has no telephony port; demo composition never
  builds the real calls runner; non-stub providers refused; production mode refused;
  tests assert no dialer/provider is invoked. The durable dialing switch is enabled only
  alongside the mock runner.
- **Test-verified phone used for real calls.** Share 6C's predicate; accept the marker only
  in demo mode with 6C's flag; the real call path and real runner never accept it. Both
  positive and negative gates are tested. Live SMS billing remains a reported blocker.
- **6D coupling/guard drift.** Require `payment_test` rather than enabling the shipping
  seed; fail startup when the catalogue or call language is wrong; keep 6D's Stripe/test
  guards. If payment_test is not merged, 6E is blocked, not silently falling back.
- **Demo data persists into a later real environment.** Explicitly separate
  storage/DB and discard after demo; switching off is not a purge. Never point mode at a
  production database. Document the runbook.
- **Seed races/partial data/credit invariants.** Per-user single-flight, idempotent
  markers/keys, re-use the real call-card/scheduler/transcript/notification services,
  bounded wait for completion, and tests for repeated/concurrent seed calls. Do not
  hand-write ledger/appointment rows.
- **Live transcript timing flakiness.** Fixed short script/pacing, SSE snapshot-first
  tests, zero pacing in Go tests, explicit browser waits; no timing-only assertions in CI.
- **6F email expectations.** 6E supplies in-app-only provisional notifications; 6F adds
  email deliberately. Do not add Resend or real mail here. If 6F enables email under the
  demo mode, it must update the guard and tests explicitly.
- **Legal placeholder treated as final.** Separate manifest, `provisional` pages, noindex,
  explicit copy, versioned; account signup scope unchanged. Replace before real calls.
- **Browser fixture diverges from production.** Shared adapters/composition helper;
  app.New composition tests plus a demo fixture using the same components; no test-only
  calls/drive hooks in the 6E spec.

## 14. Out of scope

No auth/shell rewrite, no phone implementation or parallel fallback, no Stripe purchase
logic or real money, no Resend/email provider, no final legal/tax/consumer text, no real
directory or telephony, no production storage/ops, no support/admin expansion, and no
claim of final launch readiness. Final real providers and production gates remain the
next pass; 6F handles the combined deploy and real email.
