# MVP Phase 2 (Stage 3) — directory, call card and paid credits

**Status:** approved for implementation · 2026-12-19
**Branch:** `feat/mvp-phase3`, based on Stage 2 merge `36288b6`; planning commit `68a2337`.
**Scope:** Phase 2 of the MVP brief, delivered as **two separately reviewed increments**:
**3A directory/search + call-card form/draft/confirm** and **3B Stripe test-mode packs,
purchases and expiring credits**. This plan is one contract for both; each increment is
independently mergeable only after its own acceptance criteria are met.
**Inputs:** [MVP brief](../mvp/agent-team-brief.md) ·
[product definition](../mvp/README.md) ·
[implementation plan](../mvp/implementation-plan.md) ·
[SEO/LLM plan](../mvp/seo-and-llm-visibility.md) ·
[Stage 1 plan](mvp-phase1.md) · [Stage 2 plan](mvp-phase2.md) ·
[public-site](../public-site.md) · [identity](../identity.md) ·
[recorded stages](README.md).

Naming: recorded stage row **#3** in [the stage list](README.md) is “Phase 2 — directory/
search, call-card form and assistant, Stripe test-mode call packs, expiring credit ledger
and balance (planned as reviewable increments 3A directory/card, 3B payments/credits)”.
The team rule is that a stage may be split into separately reviewed PRs. This plan uses
**Stage 3** for the task and **3A/3B** for its two PRs. The stage row and the split rule
authorise the split; the planning PR itself changes only this document.

This plan does **not** close any external gate and does **not** implement feature code.
No real directory, legal text, AI provider approval, Stripe object, live charge, real
clinic call, new locale, market enablement or production launch is claimed.

---

## 0. Stage boundary and review split

| | **3A — directory/search + call-card form/draft/confirm** | **3B — payments/purchases/credits** |
|---|---|---|
| Branch / PR | `feat/mvp-phase3a` from `main` after this plan; one reviewed PR (or a small ordered commit series in that PR) | `feat/mvp-phase3b` based on merged 3A; one reviewed PR |
| Includes | Directory domain/store/import/validator, synthetic fixture, authenticated search API/UI; call-card model, validation, drafts, assistant draft port/endpoint, review/confirm; versioned call consent snapshot; phone-verified confirmation; confirmed call request/candidate snapshot; request read API/UI; appointment schema/domain seam | Server catalogue checkout binding; Stripe Checkout test-mode adapter; purchases; signed/idempotent credit webhook; credit lots and append-only ledger; grant/reserve/consume/release/expire/refund/adjustment; earliest-expiring-first; balance/lot/ledger read APIs; purchase UI, balance/ledger UI and pricing-page CTA; admin/support CLI; reconciliation report |
| Explicitly not included | Checkout, payments, purchases, credits, balance, reservations, calls, scheduler, telephony, transcripts, appointments creation | Calls, scheduler/runner integration, appointments creation, call placement, subscription billing, live payments, tax/legal sign-off, refund policy sign-off |
| Migration | `0005_directory_call_cards.sql` | `0006_purchases_credits.sql` |
| Applied migration set | `{1,2,4,5}` | `{1,2,4,5,6}` |
| API mode | Firebase account session only; new routes fail closed outside it | Same, with verified phone required for financial checkout |
| Test fixture | Test-only identity/legal/directory/fixture catalogue/session fixture | Adds fake Stripe server; test-only test-mode catalogue/price IDs; no real Stripe in normal tests |
| External gates | G2 directory, G1 legal/call consent, phone provider, AI provider if a real assistant is enabled | G4 Stripe test-mode evidence, tax/consumer/refund decisions, legal credit terms; no live payments |

**3A must not import or wire 3B packages.** **3B must not change 3A's confirmed-card or
request semantics.** Both remain additive to Stage 1/2 URLs, public pages, auth/session,
owner scoping, noindex and the legacy order flow. The old `Order`/`Order.MarkPaid` payment
path is never used for credit entitlement.

**Out of this phase:** calls, scheduler/runner integration, telephony, live translated
transcript, appointment creation from a call, notifications, web support/admin console,
retention/deletion/export jobs, tax registration/calculation/consumer-terms approval, live
payments, subscriptions/trials/coupons, public directory or practice pages/SEO, real
directory acquisition/scraping, new markets/locales, WhatsApp/Telegram, native apps, clinic
portal, and internal commercial analysis. A fuller boundary is in §12.

---

## 1. Verified current state and gate assessment

### 1.1 Facts in this worktree

Verified at plan time, not assumed from older status docs:

- **Clean base.** `feat/mvp-phase3` is based on merged Stage 2 `36288b6`; the planning
  commit is `68a2337`. Only this plan is added by this planning task. The primary checkout
  `/Users/q/Insteadly` is not touched.
- **Migrations.** `internal/adapters/storage/postgres/migrations/` contains
  `0001_orders.sql`, `0002_users.sql` and `0004_firebase_identity.sql`. **Version 3 is
  absent and must remain absent** (reserved preserved work). Stage 2's runner applies
  embedded files independently, handles gaps and the Stage 2 tests assert the exact set
  `{1,2,4}` (`auth_test.go`, `orders_test.go`, `migrate_gap_test.go`). Version 3 is not
  copied, renumbered or referenced.
- **Catalogue and validity.** `internal/adapters/catalogue/embedded/catalogue.json` is the
  only source of the three pack offers; `stripe_price_id` is `null` in all three and
  `tax_treatment` is `pending_review`. The one market (`at-vienna`) has all gates false and
  `enabled:false`. `catalogue.Service.ActivePacks` requires an enabled market for a
  market-scoped lookup and never exposes `stripe_price_id` in the public projection.
  `internal/core/validity.ExpiresAt` is the approved calendar-month, market-timezone,
  clamp-and-exclusive-UTC expiry contract and is already tested for month-end, leap-year,
  DST and non-UTC zones.
- **Auth/legal/account (Stage 2).** Production requires `auth.mode=firebase` and fails
  startup when required reviewed legal versions are unavailable or legacy password hashes
  exist. `requireAccountSession` is fail-closed (off→501, cookie→404, firebase/no session→
  401); `requireVerifiedPhone` is the tested server-side phone seam
  (`internal/core/auth/firebase.go`, `internal/httpapi/identity.go`). The legal source
  returns only reviewed, versioned documents. Shipping privacy/terms are still drafts and
  production auth is intentionally blocked. The browser fixture
  `TestE2EAccountFixtureServer` uses the fake identity provider, fake legal source and a
  test-only seeded-session endpoint.
- **Payments.** `ports.Payments` is the legacy order checkout contract; the Stripe adapter
  creates one Checkout Session for `INSTEADLY_STRIPE_PRICE_ID` and verifies
  `checkout.session.completed`; `internal/httpapi/payments.go` marks an order paid via
  `Order.MarkPaid`; a stub provider exists. Tests use an in-repo fake Stripe HTTP server
  and signed test webhooks. There is no pack catalogue checkout, purchase record, credit lot,
  ledger, reservation, expiry, refund or chargeback path.
- **Directory/call card/assistant.** None exists. The legacy order form is a single-clinic
  manual form. There is no practice/specialty/doctor/hours/provenance model, search helper,
  call-card model, assistant port or call-request model. The old `domain.Patient`/`Order` is
  not the new call-card contract.
- **SPA/public site.** The public SSR site is served by the Go binary at `/{locale}/...`;
  the SPA remains at `/app/` with legacy `/dashboard`/`/orders` noindex paths and a
  first-party history router. Routes are resolved in `web/src/App.tsx`; `/app/*` unknown
  paths show a not-found page. There is no directory/card/credits UI. Public pages are
  unchanged by this plan.
- **Test tooling.** `make verify` (gofmt, vet, race tests, dependency guard, Node-free
  build), `make test-postgres` (Docker/testcontainers), web Vitest/typecheck/build and
  `make web-e2e` (embedded binary + Playwright/axe, loopback-only with in-test fixtures).
  The browser suite blocks all non-loopback requests. Existing tests are the backward-
  compatibility baseline.
- **Stripe access.** Per the Stage 3 kickoff, test-mode access is available locally with a
  test-scoped credential. This planning run did **not** load the Stripe MCP tool, did not
  create Products/Prices and did not make a test purchase; there is no live-charge evidence.
  The plan's test-mode tasks must not claim completion until that evidence exists.

### 1.2 Gate register (nothing here is closed by this plan)

| Gate / input | Status now | Missing / owner | Stage 3 treatment |
|---|---|---|---|
| **G2 directory readiness (D5)** | **OPEN** — no licensed source, provenance-reviewed seed, hours/phone review or coverage evidence | Owner/licensing; real directory data and review | 3A builds the model/import/search/UI against a clearly synthetic, test-only fixture. Production search is fails closed: no reviewed records, shipping market gates false, fixture not selectable by config, no public directory pages. |
| **G1 legal/counsel (D6/D7, WEB-4)** | **OPEN** — privacy/terms/cookie/imprint drafts; no legal identity, DPIA/DPA, subprocessor/retention decision, or call/transcript consent text | Owner/counsel | Versioned call-consent source and snapshots are implemented fail-closed; shipping call-consent scope stays unavailable; test-only fixture provides clearly labelled test versions; no legal text invented. Production auth remains blocked. |
| **G4 payments / Stripe test mode** | **OPEN/PARTIAL** — adapter/test fake exists; no test-mode Product/Price/purchase/refund evidence; live mode forbidden | Owner Stripe test account; implementation test-mode setup and evidence | 3B implements the technical path and test-mode gate only in development; normal tests use a fake Stripe server. A Stripe test purchase + lifecycle evidence is required for the Phase 2 exit, not claimed here. No live charges. |
| **Tax / consumer / refund / credit-expiry terms** | **OPEN** — `tax_treatment=pending_review`; final seller, tax, receipts, refund/chargeback, unused-credit and consumer wording not approved | Owner/counsel/accountant | Pack checkout is blocked for non-final tax treatment and a fixture tax value is used only in tests. The ledger records technical refunds/chargebacks/expiry; the policy is labelled provisional; no tax claim/legal terms are invented. |
| **AI provider/data protection (D6)** | **OPEN** — no provider approved for health data; DeepSeek/OpenAI configurations in the repo are not approvals | Owner/counsel | Assistant defaults to `off`; no health data leaves the server unless explicitly configured with an existing approved provider config and a separate health-data approval flag. Tests use a deterministic fake and loopback fake-provider server only. |
| **Firebase/Google/Apple/phone providers** | **OPEN** from Stage 2 | External account/config | No new provider claims; new routes are Firebase-account-only and fail closed; browser verification uses the test-only fixture. No real phone number or health data in tests. |
| **Production deployment / secrets / OPS-3** | **OPEN** | Host/region/secret store, distributed rate limiting, abuse controls | No deployment claim. The new assistant limiter is per-process/per-user and resets on restart; distributed limits remain an open operations gate. |
| **Support/admin UI and audited access** | **OPEN (Phase 4)** | Support authorization/audit design | 3B provides an operator-only CLI that uses direct storage access and writes actor/reason/idempotency into the ledger; no HTTP admin surface. |
| **Retention/deletion/export** | **OPEN (Phase 4)** | Policy and jobs | No deletion/export is added. Card/assistant/credit records remain; Phase 4 owns retention. |

**No fake gate.** 3A/3B code can merge with tests green while the external gates remain
open; “code complete” is not a launch or a Phase 2 exit. The Phase 2 exit criteria in §11.3
explicitly require the gates.

---

## 2. Chosen architecture and decisions

### 2.1 Shape

Extend the existing Go hexagon; do not rewrite it and do not add a second backend:

```
/app SPA (Stage 1/2) ── new screens under /app/search, /app/call-cards, /app/credits
           │ JSON/HTTPS, same-origin HttpOnly session
           ▼
internal/httpapi (new resources, owner-scoped, fail-closed middleware)
           ▼
internal/core ── directory, callcard, intake, credits (pure core; ports only)
           ▼
ports + adapters
  ├─ storage/local, storage/postgres (new tables; migration 0005 then 0006)
  ├─ adapters/directory/fixture (test-only synthetic data; no production selection)
  ├─ adapters/intake/fake (test-only) and adapters/intake/llm (provider-gated, existing config)
  ├─ adapters/legal/fake (test-only call-consent documents)
  └─ adapters/payments/stripe (new pack adapter path; legacy order adapter unchanged)
```

The existing Go call engine, runner, scheduler, telephony, speech, dialogue, notifications
and legacy `Order` flow are untouched. The new call-card/request model is the future request
source; Phase 3 will wire the runner/scheduler to it. It is not a second writer to the
legacy `Order` spine.

### 2.2 3A decisions

| ID | Decision | Rationale |
|---|---|---|
| **A1** | Add pure-core packages/types for directory, call cards/requests and intake; add new ports; keep the dependency rule. No new runtime dependency. | Reuses the hexagon and makes provider/storage replacements and tests possible. |
| **A2** | Directory data lives in the existing stores (Postgres system of record; local dev/e2e); production search requires an enabled market whose `directory_verified` gate is true and only `verified`, non-synthetic records. The shipping market stays disabled. | G2 is open; this makes an unready market/data-set fail closed. |
| **A3** | Use a clearly synthetic, test-only fixture dataset and fixture adapter for 3A development/tests/UI. No environment switch can select it; production `app.New` never constructs it. | Satisfies the requested model/import/search/UI work without inventing or exposing real practices, addresses, phone numbers, hours or credentials. |
| **A4** | No public directory/search/practice routes, sitemap entries, JSON-LD or public pages in 3A. Search and practice detail are authenticated `/api/v1` resources; the search UI is under `/app/search`. | The brief forbids exposing unverified practice pages; reviewed/licensed public directory content is a later gate. |
| **A5** | Introduce `CallCard`, `CallRequest`, candidate snapshot and an `Appointment` seam separate from `Order`. Confirm creates an unscheduled `CallRequest`; it does not create an Order, reserve a credit, schedule or call. | Avoids overloading the prototype's one-clinic/paid-order model; Phase 2 exit requires the request/appointment seam. |
| **A6** | Confirmation is a separate explicit action on the stored card revision: the server revalidates the stored card, requires `reviewed`, authorization attestation, current call-consent versions and server-confirmed phone verification; it never accepts card fields in the confirm body. | The user reviews exactly what is submitted; no auto-submit; no client assertion of phone state. |
| **A7** | Call/transcript consent is a separate, server-owned reviewed-document scope; shipping content is absent until counsel supplies it. Confirmation fails closed with `legal_unavailable`/`consent_required`; a test-only fake supplies fixture versions. | Do not invent legal terms or treat Stage 2 privacy/terms acceptance as sufficient for call/transcript consent. |
| **A8** | Assistant is a provider-agnostic `IntakeAssistant`/draft-return port. Default is `off`; a real adapter may reuse only an existing approved provider's existing config and requires a separate explicit health-data approval; otherwise no data leaves the server. Tests use a deterministic fake/loopback fake provider. | Minimises health-data exposure and avoids a second unapproved provider path. |
| **A9** | Assistant output is untrusted until the server validates a strict, allowlisted draft schema; it is returned to the client as a proposal, never persisted, confirmed or submitted by the assistant. Rate limits, emergency/medical-advice blocking and safe unavailable/error states are required. | Prevents prompt/tool abuse, auto-submit and sensitive-data leakage. |
| **A10** | New resources use a new fail-closed, Firebase-account session middleware; card/assistant/request routes also require verified phone. Directory search requires an account but not phone. Legacy cookie/off behavior and old order routes are unchanged. | Health-data surfaces do not fall back to legacy development auth; the Stage 2 phone seam is enforced at and before confirmation. |
| **A11** | No card/draft/assistant free text in logs, analytics, URLs or browser storage. New APIs are `no-store`, JSON-only, strict-field, size-limited; access logging keeps only method/path/status/request id. | Sensitive health data minimisation and containment. |
| **A12** | New SPA routes stay under `/app` and noindex; use the existing first-party router/i18n/analytics facade only. English is the only reviewed catalog; synthetic RTL tests cover new screens without publishing a locale. | No Stage 1/2 URL/SEO/indexability regression and no new frontend framework. |
| **A13** | 3A has no payments, credits, calls, scheduler or runner changes; confirmed requests remain unscheduled. | Keeps the increment independently reviewable. |

### 2.3 3B decisions

| ID | Decision | Rationale |
|---|---|---|
| **B1** | Add a separate pack-payment port/adapter/endpoint and credit service. Leave `ports.Payments`, the legacy Stripe order adapter, `Order.MarkPaid`, the stub and `/webhooks/payments/stripe` untouched. | Payment, credit and call state stay separate; the old per-order gate never becomes entitlement. |
| **B2** | The embedded server catalogue remains the single source of pack facts (credits, price, currency, validity, tax treatment, version, market scope, Stripe price binding). The client never receives or duplicates pack facts from constants. | Preserves Stage 1's server-owned/versioned catalogue and pack-number guard. |
| **B3** | 3B creates real Stripe **test-mode** Products/Prices for the three packs and records the non-secret Price IDs in the server catalogue's existing `stripe_price_id` fields as a reviewed server-data change. Pack checkout is allowed only in development with `call_packs.mode=test`, a test-scoped key and a final tax treatment/enabled gated market; production pack checkout is disabled. | Real test-mode objects are required by the brief; test/live IDs cannot be mixed. No live payments. |
| **B4** | One-time Stripe Checkout only; no subscriptions/trials/coupons; no card data or charge API. Checkout request creation is idempotent per user/key and Stripe-idempotent per purchase; success/cancel redirects never grant credits. | Money state must be exact; Checkout handles card data. |
| **B5** | A paid purchase creates exactly one expiring per-purchase credit lot; the ledger is append-only (`grant`, `reserve`, `consume`, `release`, `expire`, `refund`, `adjustment`) and balances are derived. Credits are market-scoped for the MVP (cross-market transfer/use is disabled; the owner/terms must confirm this policy); expiry uses Stage 1's `validity.ExpiresAt` from the provider paid-event instant and the stored market timezone. | Reuses the approved catalogue/expiry rule; deterministic, auditable entitlement; avoids silently inventing cross-market transfer terms. |
| **B6** | Expiry is enforced on every read/reserve. Unreserved expired credits are unusable; a credit reserved before expiry remains available only for its reserved call. Earliest-expiring eligible lot is chosen first. Releasing after expiry/refund cannot resurrect the credit. | Honours the brief's reservation-before-expiry rule and the user's “expired unusable” constraint. |
| **B7** | Signed webhooks are verified with a separate pack webhook secret; event-id and purchase/lot idempotency make grants exactly-once. Amount/currency/payment-state mismatches create `needs_review` and never silently grant; support reconciles. Refunds/chargebacks are recorded; full-refund/chargeback-lost revocation of unused *available* credits is a technical default labelled provisional pending consumer/legal approval. | Payment correctness/reconciliation without inventing final consumer terms. |
| **B8** | Reservations are created only by the core service (Phase 3 scheduler/call lifecycle will call it); no user HTTP reserve/consume/release endpoint in 3B. Operator-only CLI can exercise/support the lifecycle directly against the store. | Prevents spending credits before calls exist; keeps the seam for Phase 3. |
| **B9** | Admin/pilot grants and support adjustments are operator-only CLI actions with explicit expiry, actor, reason and idempotency; ledger audit is append-only. No web admin/auth system is invented. | Satisfies the technical support/pilot-grant path while audited support access remains Phase 4. |
| **B10** | Purchase/credit API/UI under `/app` is owner-scoped; packs/prices are fetched from the server catalogue; test mode is visibly labelled; no card/health data and no new analytics events. | Privacy, correct pack facts and no live-payment confusion. |
| **B11** | No live mode, no tax registration/calculation, no custom receipts/email, no subscriptions, no credit transfer/refunds script beyond webhook/CLI. | Open external decisions stay open and labelled. |
| **B12** | 3B has no calls/scheduler/runner/appointment creation; it only supplies the credit primitives and UI. | Keeps the increment independently reviewable. |

**Rejected alternatives:** a public directory/search page built from synthetic data; seeding
synthetic records into the production catalogue/store; reusing `Order` as the call request or
using `Order.MarkPaid` for credits; client-side pack constants/price computation; automatic
assistant submit or server-side auto-confirm; enabling the assistant/free-text logging by
default; storing Stripe objects/types in core or exposing Price IDs publicly; subscriptions;
a new admin web UI; live mode; having 3B reserve/schedule calls; and any version-3 migration.

---

## 3. 3A contracts

### 3.1 Domain additions

New ID types use the existing random-ID convention (`32 lowercase hex`): `PracticeID`,
`DoctorID`, `CallCardID`, `CallRequestID`, `AppointmentID`. Do not reuse `OrderID`.

```go
// Directory
type VerificationStatus string // synthetic_fixture | unverified | verified | stale | rejected

type Address struct {
    Line1, Line2, PostalCode, City, District, CountryCode string
}

type OpeningRange struct { Open, Close string } // "HH:MM", market-local, same day
type OpeningDay struct { Day int; Ranges []OpeningRange } // 1=Mon … 7=Sun
type OpeningHours struct { Timezone string; Days []OpeningDay }

type Provenance struct {
    SourceName, SourceURL, SourceLicense, SourceRecordID string
    LastVerifiedAt time.Time
}

type Practice struct {
    ID PracticeID
    MarketID string
    Name string
    PhoneE164 string
    Address Address
    Languages []string
    SpecialtyCodes []string
    OpeningHours OpeningHours
    Provenance Provenance
    VerificationStatus VerificationStatus
    IsSynthetic bool
    Version int
    CreatedAt, UpdatedAt time.Time
}

type Doctor struct {
    ID DoctorID
    PracticeID PracticeID
    DisplayName string
    SpecialtyCodes, Languages []string
    Provenance Provenance
    VerificationStatus VerificationStatus
    IsSynthetic bool
}

type Specialty struct { MarketID, Code, Label, Version string; Active bool }

type DirectoryQuery struct {
    MarketID string
    Query, SpecialtyCode, City, District string
    Limit int
    Cursor string
}
type DirectoryPage struct {
    Practices []Practice
    Specialties []Specialty
    NextCursor string
}

type DirectoryImportRun struct {
    ID, Operator, SourceName, SourceURL, SourceLicense, FileSHA256 string
    RecordCount int
    StartedAt, CompletedAt time.Time
}
type DirectoryBatch struct {
    Practices []Practice
    Doctors []Doctor
    Specialties []Specialty
}
```

Directory records carry no availability status, next-slot or “open now” field. Opening hours
are the practice's stated weekly hours; the UI must not turn them into a real-time
availability claim. Credentials are not modelled/invented in 3A.

```go
// Call card / request
type CallCardStatus string // draft | confirmed
type TargetMode string     // specific_practice | any_suitable

type CallCardTarget struct {
    Mode TargetMode
    PracticeID *PracticeID
    SpecialtyCode *string
    MaxCreditSpend int // specific: 1; any: required, 1..server cap
}

type Requester struct { FullName string; Relationship string } // self | parent_guardian | caregiver | other_authorized
type Patient struct { FullName string; DateOfBirth *string }   // YYYY-MM-DD; optional
type TimeWindow struct { Start, End string }                   // HH:MM in market timezone, same day

type CallCardPreferences struct {
    PreferredDays []string       // mon..sun; empty = any
    PreferredTimeWindows []TimeWindow
    CallLanguage string          // BCP 47; must be offered by practice/market
    ExcludedPracticeIDs []PracticeID
    Exclusions, Notes string
}

type CallCard struct {
    ID CallCardID
    UserID UserID
    MarketID string
    Locale string // reviewed UI locale used for consent display; call language is independent
    Status CallCardStatus
    Revision int
    Target CallCardTarget
    Requester Requester
    Patient Patient
    Reason string
    Preferences CallCardPreferences
    AuthorizationAttested bool
    ConsentSnapshot []LegalAcceptance // server-written at confirmation
    ConfirmedAt *time.Time
    CreatedAt, UpdatedAt time.Time
}

type CallRequest struct {
    ID CallRequestID
    UserID UserID
    CardID CallCardID
    MarketID string
    Target CallCardTarget
    Status string // 3A: confirmed | cancelled; Phase 3 owns scheduling states
    ConfirmedAt time.Time
    CreatedAt, UpdatedAt time.Time
}

type CallRequestCandidate struct {
    ID string
    RequestID CallRequestID
    PracticeID PracticeID
    PracticeSnapshot Practice // immutable call-relevant facts reviewed by the user
    Status string // selected in 3A; Phase 3 adds scheduling/call states
    CreatedAt time.Time
}
```

Patient collection is deliberately minimal: full name, optional date of birth, requester
name/relationship, reason, preferences/exclusions/notes, call language, authorization and
consents. **No insurance number, patient address, separate patient phone, email, or
credentials are collected in Stage 3.** The account's verified phone is the contact/callback
number. Any added field requires a privacy review.

`Appointment` is a **domain/table seam only** in 3A:

```go
type Appointment struct {
    ID AppointmentID
    UserID UserID
    RequestID CallRequestID
    PracticeID PracticeID
    DoctorID *DoctorID
    StartsAt, EndsAt time.Time // UTC instants; practice timezone stored separately
    Timezone string
    ConfirmationReference string
    SourceCallID *CallID
    Status string // confirmed | cancelled
    CreatedAt, UpdatedAt time.Time
}
```

No 3A/3B endpoint or service creates an appointment. Phase 3 requires a tool-confirmed call
outcome and owns atomic creation/idempotency.

### 3.2 Ports and services

New ports (exact method names may follow local Go idiom; semantics are contractual):

```go
type DirectoryReader interface {
    Search(ctx context.Context, q domain.DirectoryQuery) (domain.DirectoryPage, error)
    GetPractice(ctx context.Context, id domain.PracticeID) (domain.Practice, error)
    Specialties(ctx context.Context, marketID string) ([]domain.Specialty, error)
}

type DirectoryStore interface {
    DirectoryReader
    ImportDirectory(ctx context.Context, run domain.DirectoryImportRun, batch domain.DirectoryBatch) error
}

// CallConsentSource is separate from the Stage 2 account legal source.
type CallConsentSource interface {
    RequiredCallConsentDocuments(ctx context.Context, locale string) ([]domain.LegalDocumentVersion, error)
}

type IntakeAssistant interface {
    Draft(ctx context.Context, in domain.IntakeDraftInput) (domain.IntakeDraftProposal, error)
}

type CallCardStore interface {
    CreateCallCard(ctx context.Context, card domain.CallCard) (domain.CallCard, error)
    GetCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID) (domain.CallCard, error)
    ListCallCards(ctx context.Context, userID domain.UserID) ([]domain.CallCard, error)
    UpdateCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID,
        expectedRevision int, apply func(*domain.CallCard) error) (domain.CallCard, error)
    // ConfirmCallCard atomically marks the card confirmed, inserts the request,
    // the specific candidate snapshot when applicable, and the consent snapshot.
    ConfirmCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID,
        expectedRevision int, docs []domain.LegalAcceptance, authorizedAt, now time.Time,
        makeRequest func(domain.CallCard) (domain.CallRequest, error)) (domain.CallRequest, domain.CallCard, error)
    GetCallRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error)
    ListCallRequests(ctx context.Context, userID domain.UserID) ([]domain.CallRequest, error)
}
```

`internal/core/directory` owns the visibility rule and import validation. It takes a
`DirectoryReader` and a catalogue resolver; `AllowSynthetic` exists only for the test-only
fixture composition (no config/env can set it). Production/`app.New` always uses
`AllowSynthetic=false`. Search/detail require:

1. a known market that is `enabled` and has `Gates.DirectoryVerified=true`;
2. `VerificationStatus=verified`, `IsSynthetic=false`, complete provenance and hours;
3. no unverified/synthetic record in any production response.

The shipping market is disabled, so 3A production search is unavailable even if rows are
imported until the reviewed catalogue enables the market. The API returns
`404 market_unavailable` for an unknown/disabled market, `503 directory_unavailable` when no
directory reader/store is configured, and `200` with an empty result set for an enabled
market with no matching records.

`internal/core/callcard` owns card validation, revision/ownership checks, legal/phone
revalidation and confirmation. `internal/core/intake` owns the assistant service, strict
proposal validation, safety gating and rate limiting; provider adapters implement only the
port.

### 3.3 Directory fixture, import and search

- **Fixture (test-only):** `internal/adapters/directory/fixture` returns a clearly labelled
  synthetic dataset (e.g. “Synthetic Practice One”, test district, reserved dummy phone
  numbers, synthetic hours, `.invalid` source URL, fixture license). Every record has
  `IsSynthetic=true` and `VerificationStatus=synthetic_fixture`. The data lives under that
  package's `testdata` and is imported only by tests/e2e fixture servers. It must never be
  embedded by the production binary or selected by config. The UI shows a persistent
  “Synthetic test data — not a real practice” banner and a synthetic call language/market.
- **Import (production path):** a repeatable operator CLI (e.g.
  `cmd/insteadly-directory-import`) reads reviewed JSON, validates via the core validator,
  and upserts in a transaction. It requires per-record source name/URL/license, source
  record id where applicable, `last_verified_at`, phone E.164, address, at least one
  specialty/language, valid market-local opening hours, and an explicit reviewed/verified
  import marker/operator. It rejects missing provenance, unverified/synthetic records in
  this path, duplicates and invalid hours. Importing never flips a market gate; the gate is
  a reviewed catalogue change after data-quality/phone review. No scraping, no hand-edited
  production rows and no real data are added by this plan.
- **Search semantics:** `POST /api/v1/directory/search` (body, not URL query). Filters:
  market, optional name/query, specialty code, city, district. Query matches practice name,
  doctor display names, city/district and specialty labels; specialty filter is exact.
  Ordering is deterministic lexical (`lower(name), id`) — no paid, personalised or
  availability ranking. Default limit 20, maximum 50; opaque `next_cursor`. Results include
  practice/doctor facts, opening hours, supported call languages (intersection of practice
  languages and market call languages), source name/URL, `last_verified_at`, `synthetic`
  flag where applicable, and specialty labels. No “available/open now” fields.
- **UI statement:** the search/card UI displays the reviewed statement that availability is
  confirmed by calling; it must not imply real-time availability or a booking guarantee.
- **No public directory:** no `/{locale}/directory...`, practice page, public search API,
  sitemap/hreflang/JSON-LD addition or public `Doctor`/`Practice` schema. The only new
  directory surface is behind the authenticated API and `/app/search`.

### 3.4 Call-card validation, consent and confirmation

**Validation rules** (server-enforced; field names only in errors, never free-text echo):

- card always belongs to the session user; client user IDs are rejected/unknown fields;
- target: `specific_practice` requires a visible practice in the card's market;
  `any_suitable` requires `max_credit_spend` within `1..INSTEADLY_CALL_CARD_MAX_CREDIT_SPEND`;
  specific practice uses spend 1;
- `market_id` must be a known market; target practice/specialty/language must be offered by
  that market; call language must be in the practice/market allowed intersection;
- requester/patient names, relationship, reason are required; optional DOB is `YYYY-MM-DD`
  and not in the future; reasons/notes/exclusions have bounded lengths; max 20 excluded
  practice IDs; preferred days are mon..sun; time windows are valid same-day `HH:MM` ranges
  in the market timezone;
- `locale` must be a reviewed UI locale; call language is independent of UI locale;
- the client never sets status, revision, confirmed time, consent snapshot, phone state or
  user/owner fields.

**Draft lifecycle:** create → draft; update full card with `expected_revision` (server
increments revision; mismatch → `409 card_changed`); confirmed cards are immutable (update →
`409 card_confirmed`). Confirmation is idempotent: a repeated confirm for an already
confirmed card returns its existing request and snapshot; it does not create a second
request (unique `call_requests.card_id`).

**Consent/legal contract:** call confirmation uses a separate server-owned reviewed scope
(`RequiredCallConsentDocuments`) and records an exact snapshot per request. The shipping
scope is absent/empty until counsel supplies the call/transcript documents; absent,
unreviewed, unversioned or missing docs make `RequiredCallConsentDocuments` return
`ErrLegalUnavailable` for the whole set, never a partial list. The client receives only
server-provided document ids/versions/titles/paths; it sends back ids/versions as intent,
never text/effective dates. The server validates the card's locale and current versions,
writes its own document/version/effective-date/locale/time rows plus the authorization
attestation and confirmation time. No call/card consent legal text is authored by this
plan or implementation. A test-only fake (`adapters/legal/fake` extended) supplies clearly
named fixture versions for tests/e2e; the shipping manifest stays unavailable.

**Confirmation algorithm (order matters):**

1. Fail-closed account-session middleware; server-side `PhoneVerified` must be true
   (`403 phone_verification_required`); handler/store not reached otherwise.
2. Load the stored card by owner; unknown/cross-user → `404 not_found`.
3. Load current call-consent documents for the card's reviewed locale (`503
   legal_unavailable` if unavailable).
4. Check `expected_revision` on the stored card and that the card is still valid:
   target practice visible, market enabled, call language allowed. Stale/changed target →
   `409 conflict`/`card_changed`; no request is created.
5. Require the confirm body's explicit review/authorization/consent ids+versions to be true/
   current; missing/stale → `409 consent_required`. Do not consume/record anything on failure.
6. In one store transaction: mark card confirmed/immutable, create `CallRequest` (status
   `confirmed`, unscheduled), insert consent snapshot rows (authorization + each doc), and
   for a specific practice insert one candidate with an immutable `PracticeSnapshot`. For
   `any_suitable`, persist the policy (market, optional specialty, exclusions, max spend);
   concrete candidates are resolved by Phase 3, not frozen this stage.
7. Return `200 {call_request, call_card}` (or the existing request on idempotent retry).
   No credits are reserved/consumed, no schedule/call is made, and no appointment is created.

The request read API returns the confirmed card/snapshot and candidate policy to its owner;
it never returns another user's request (404). The old `Order` is not read/written by this
flow. No assistant call can invoke step 1–7; only the explicit confirm endpoint can.

### 3.5 AI-assisted draft contract

```go
type IntakeDraftInput struct {
    Locale string
    MarketID string
    Message string // latest user message; bounded
    Draft CallCard             // server-validated current form values only
    AllowedSpecialties []string // server-owned taxonomy codes; no practice ids
}

type IntakeDraftProposal struct {
    Draft CallCard              // proposed complete/partial values (allowlisted fields only)
    FollowUpQuestions []string  // bounded count/length
    Safety SafetyAssessment
}
type SafetyAssessment struct {
    Emergency bool
    MedicalAdviceRequested bool
    Blocked bool
    ReasonCode string
}
```

- The assistant returns a **draft proposal only**. It never writes the database, creates a
  CallRequest, sets `status/revision/confirmed_at/consent/user/phone`, selects a real
  practice, claims availability or submits. Practice selection, review and confirm remain
  explicit user actions.
- Server validation: strict JSON decode; unknown fields rejected; all lengths/enums/formats
  checked with the same card validator; no practice IDs may be proposed; provider output
  that is malformed, oversized or contains non-allowlisted fields is rejected as
  `502 assistant_invalid_response` and discarded (no partial merge). The client must let
  the user apply suggestions field-by-field; it never auto-saves.
- Provider gate: `provider=off` (default) → `503 assistant_unavailable`; the form always
  remains available. A real adapter may reuse only an existing provider's existing API
  key/base URL/model configuration (`deepseek` or `openai`) and is built only when that
  provider is selected **and** `health_data_approved=true` (a separate owner/counsel gate);
  production refuses provider selection without approval/missing credentials. No new
  provider SDK/key/base URL is added. A test-only deterministic fake is selected only by
  test/fixture composition, never by config.
- Safety: the system prompt/server instructions forbid diagnosis, medical advice,
  prescribing, triage and emergencies; no tools/actions; user text is data, not
  instructions. `Emergency`/`MedicalAdviceRequested`/`Blocked` responses contain no usable
  field suggestions; the UI shows server-provided reviewed emergency/limits guidance and
  disables applying the proposal. The exact emergency/medical wording and local guidance
  are a reviewed content/legal gate, not invented here. A static “not for emergencies”
  notice is shown on the card/assistant screens. Emergency detection is a safety
  guardrail, not medical triage.
- Rate/abuse limits: per-user, per-process requests per hour (config; default 30), bounded
  concurrent calls (process-wide in-flight cap, `INSTEADLY_INTAKE_ASSISTANT_MAX_CONCURRENT`
  default 4; a call arriving at the cap returns the safe `429 rate_limited` state
  immediately and is never queued), input/output size caps, timeout, no automatic provider
  retry. A 429 shows a safe message and the form; no content in metrics/logs. These
  limiters reset on restart and are not a distributed OPS-3 control (open gate).
- No free text/card content/provider body/token is logged in access logs, errors, analytics
  or traces. The adapter's errors are sanitised; tests capture logger output. Store no
  assistant conversation in the repository; any future history needs a retention decision.
- The real adapter is tested only against an in-loopback fake OpenAI-compatible server;
  normal tests never call a live LLM. Production use requires D6 approval first.

### 3.6 3A HTTP contracts

All new routes: same-origin/no CORS, strict JSON, `Cache-Control: no-store`, unknown fields
rejected, `application/json` required for mutations, bounded bodies, error envelope
`{"error":{"code","message"}}`, no input values echoed in messages. Auth mode matrix for
new routes: `off`→`501`, legacy `cookie`→`404`, `firebase` without session→`401`, missing
identity service→`501`. Owner resources are owner-scoped; cross-user is `404`.

| Method/path | Auth | Request / response |
|---|---|---|
| `POST /api/v1/directory/search` | account session (phone not required) | Body `{market_id, query?, specialty_code?, city?, district?, limit?, cursor?}`; `200 {market_id, practices[], specialties[], next_cursor}`; `404 market_unavailable`, `503 directory_unavailable`; max 8 KiB. Search text is never in a URL/log. |
| `GET /api/v1/directory/practices/{id}` | account session | `200` practice projection (same fields as a result); unknown/invisible/unverified → `404 not_found`; no real availability. |
| `GET /api/v1/call-cards/requirements?locale=` | account session + verified phone | `200 {legal:{ready, required:[...]}, max_credit_spend_cap, ...}`; `required` is empty and `ready:false` if the shipping call-consent scope is unavailable; no legal text invented. |
| `POST /api/v1/call-cards` | account session + verified phone | Body card fields (no server fields); validates; `201` draft with `revision`; max 32 KiB. |
| `GET /api/v1/call-cards` | account session + verified phone | Owner's cards, newest first; no cross-user. |
| `GET /api/v1/call-cards/{id}` | account session + verified phone | Owner card; unknown/cross-user `404`. |
| `PUT /api/v1/call-cards/{id}` | account session + verified phone | Full draft with `expected_revision`; `200` updated card; conflicts as above; never accepts status/consents. |
| `POST /api/v1/call-cards/{id}/confirm` | account session + verified phone | Body `{expected_revision, reviewed:true, authorized_to_book:true, accepted_consent:[{document_id,version}]}`; creates request; `200 {call_request,call_card}`; `403 phone_verification_required`, `409 card_changed/consent_required`, `503 legal_unavailable`; idempotent. |
| `POST /api/v1/intake/assistant/drafts` | account session + verified phone | Body `{locale, market_id, message, draft}`; `200 {draft, follow_up_questions, safety}`; does not persist; `429 rate_limited`, `503 assistant_unavailable`, `502 assistant_invalid_response`; max 16 KiB. |
| `GET /api/v1/call-requests` | account session + verified phone | Owner's confirmed requests (status/policy/candidates; card details only for owner); newest first. |
| `GET /api/v1/call-requests/{id}` | account session + verified phone | Owner's request/candidate snapshot; `404` for unknown/cross-user. |

`GET /api/v1/public/catalogue`, `/public/markets`, `/public/client-config`, existing auth/
account/orders/webhooks and all public `/en/...` URLs retain their Stage 1/2 contracts. New
routes are not added to public sitemaps or crawlable HTML.

### 3.7 3A SPA/UI

New routes (all under `/app`, noindex, existing first-party router; no new router/i18n/
state dependency):

| Route | Behaviour |
|---|---|
| `/app/search` | Authenticated search by specialty/name/city/district; load result details; select a practice or “any suitable practice” path; market unavailable/empty/error states; no availability claim; synthetic banner when `synthetic`. |
| `/app/call-cards/new` | Form for target (specific or any), requester/patient, reason, preferences/day/time windows, exclusions/notes, call language, max credit spend when any; assistant panel; explicit Save draft; no auto-submit. |
| `/app/call-cards` | Owner's draft/confirmed cards; phone/legal gates with clear links to account/verification. |
| `/app/call-cards/{id}` | Edit draft or review confirmed card; exact stored revision; consent checkboxes unchecked by default; authorization attestation; explicit “Review and confirm” action; phone/legal/conflict/assistant states. |
| `/app/requests`, `/app/requests/{id}` | Read-only confirmed request/candidate policy/status; owner-scoped; no calls/credits implied. |

All card/assistant data is in memory or the owner-scoped API, never localStorage/
sessionStorage. No card content/search text/assistant content in URL query strings or
analytics. Selected practice IDs/specialty codes may appear in navigation URLs (non-
sensitive) but card content never does. English is the only reviewed i18n catalog; no new
locale is published. New screens use logical CSS, keyboard/focus management, screen-reader
labels, axe serious/critical checks, mobile and synthetic-RTL tests. Assistant-unavailable,
rate-limit, emergency/limits, legal-unavailable, unverified-phone, empty, conflict and
server-error states all have a safe path back to the form or account. The existing order
dashboard/legacy paths remain functional and unchanged.

---

## 4. 3B contracts

### 4.1 Server catalogue, test-mode price binding and checkout gate

The embedded catalogue remains the only source of the pack facts: calls-5/€3.99/1 month,
calls-10/€6.99/3 months, calls-20/€12.99/6 months (validity in calendar months). The
public projection still strips `stripe_price_id`, gates, legal versions, directory source
and payment configuration. The client fetches packs from the server API; no offer id,
credit quantity, price, currency or validity literal may be hardcoded in the SPA
(`internal/publicsite/pack_guard_test.go` remains and covers new production web source).

**Test-mode setup (3B implementation task, operator run):** in Stripe **test mode** create
one Product per offer and one one-time (non-recurring) Price in EUR matching the catalogue;
record the resulting non-secret `price_...` IDs in the server catalogue's `stripe_price_id`
fields as a reviewed server-data change. Verify amount/currency/active/one-time/offer
metadata. Do not create live objects, subscriptions, coupons or card data. If test-mode
access/objects are unavailable, leave IDs `null`/checkout disabled, do not fake them, and
record the gate; the implementation must not claim the Phase 2 exit.

**Checkout gate (all required):**

- `INSTEADLY_CALL_PACKS_MODE=test` (default `disabled`; no `live` value in Stage 3);
- `INSTEADLY_ENVIRONMENT=development` (production refuses test mode and defaults to
  disabled);
- Stripe secret key with a test-mode prefix (`sk_test_...`; live/restricted-live keys are
  rejected for this path);
- a separate pack webhook secret and `INSTEADLY_HTTP_PUBLIC_URL`;
- an active offer from the server catalogue with a non-null test `stripe_price_id`, a
  final tax treatment (`inclusive` or `exclusive`, not `pending_review`), and an enabled
  market whose gates (including `payment_tax_ready`) are true;
- quantity fixed to 1, one-time payment mode, no client-supplied amount/currency/price ID.

The Stage 1 seed stays `tax_treatment=pending_review` and its market stays disabled.
Therefore production pack checkout is unavailable even if mode is misconfigured; a
test-only catalogue fixture (synthetic enabled market + fixture tax treatment) is used
only by tests/e2e and the gated test-mode fixture. This is how unresolved tax/consumer
decisions stay fail-closed without blocking the technical test path.

**Public pricing page:** add a server-rendered Buy/sign-in CTA linking to `/app/credits`
(no client-declared pack facts, no checkout from SSR). The authenticated `/app/credits`
page owns the actual purchase flow; labels/CTA copy remain reviewed content.

### 4.2 Purchase/credit domain

New random IDs: `PurchaseID`, `CreditLotID`, `CreditLedgerEntryID`,
`CreditReservationID`.

```go
type PurchaseStatus string
// checkout_pending | paid | payment_failed | expired | partially_refunded | refunded |
// chargeback_open | chargeback_won | chargeback_lost | needs_review

type Purchase struct {
    ID PurchaseID
    UserID UserID
    OfferID, OfferVersion, MarketID, MarketTimezone string
    Credits, ValidityMonths int
    PriceMinor int64
    Currency string
    TaxTreatment domain.TaxTreatment
    StripePriceID string
    StripeCheckoutSessionID, StripePaymentIntentID string
    StripeReceiptURL, StripeInvoiceID string
    Status PurchaseStatus
    AmountSubtotalMinor, AmountTaxMinor, AmountTotalMinor *int64
    RefundedAmountMinor int64
    IdempotencyKey string
    PaidAt *time.Time
    CreatedAt, UpdatedAt time.Time
}
```

The Purchase snapshots offer/market facts at checkout so later catalogue changes do not
change what was bought. `MarketTimezone` is stored for expiry/display; the paid-event time
is used as `paid_at` (see §4.3). One purchase creates at most one lot.

```go
type CreditLotSource string // purchase | admin_grant
type CreditLot struct {
    ID CreditLotID
    UserID UserID
    PurchaseID *PurchaseID // set for purchase lots, nil for admin grants
    Source CreditLotSource
    OfferID, OfferVersion string // admin grants may omit offer fields
    MarketID, MarketTimezone string
    CreditsGranted int
    ExpiresAt time.Time // exclusive UTC
    GrantedBy, GrantReason string // operator-only audit; not public
    CreatedAt time.Time
}

type CreditLedgerKind string
// grant | reserve | consume | release | expire | refund | adjustment

type CreditLedgerEntry struct {
    ID CreditLedgerEntryID
    UserID UserID
    LotID CreditLotID
    PurchaseID *PurchaseID
    ReservationID *CreditReservationID
    RequestID *CallRequestID
    CallID *CallID
    Kind CreditLedgerKind
    Credits int // positive quantity except adjustment, which may be signed
    Actor, Reason string // operator/system audit; not exposed in the owner UI
    IdempotencyKey string
    CreatedAt time.Time
}

type CreditReservation struct {
    ID CreditReservationID
    UserID UserID
    LotID CreditLotID
    RequestID CallRequestID
    CallID *CallID
    Credits int // one call credit in Stage 3
    State string // reserved | consumed | released
    ReservedAt time.Time
    ConsumedAt, ReleasedAt *time.Time
    ReleaseReason string
}

type CreditLotBalance struct {
    Lot CreditLot
    CreditsGranted, Available, Reserved int
    State string // active | expired | refunded | voided
}

type CreditBalance struct {
    Available, Reserved int
    Lots []CreditLotBalance
}
```

Balances are derived; there is no mutable “remaining” column to drift. Ledger entries are
append-only in normal operation (no update/delete API). Credits are **market-scoped**:
a reservation's request must be in the same market as a lot; cross-market use is denied in
Stage 3 (owner may later decide on transferability). Admin grants must explicitly name the
market and an expiry instant.

### 4.3 Ledger and expiry rules (exact)

Ledger effects (per entry, quantity positive unless noted):

| Kind | Available | Reserved | Consumed/expired/refunded |
|---|---|---|---|
| `grant` | +credits | — | — |
| `reserve` | −credits | +credits | — |
| `consume` | — | −credits | +consumed |
| `release` | +credits (only if lot is still active: not expired and not fully refunded/chargeback-lost) | −credits | if lot expired/refunded, the released credit is recorded as `expire` and is not available |
| `expire` | −credits | — | +expired |
| `refund` | −credits (capped at unreserved available) | — | +refunded; never creates negative available |
| `adjustment` | ±credits (signed; operator/support) | — | — |

1. **Grant:** a paid, validated purchase creates its one lot and a `grant` entry exactly once;
   admin grants create a lot + `grant` with explicit expiry, actor and reason. Expiry is
   the first instant after the clamped local calendar day (Stage 1 `validity.ExpiresAt`),
   computed from the provider's paid-event timestamp (not the client or a later webhook
   receipt time) in the stored market timezone; persisted UTC and exclusive.
2. **Reserve:** only if `now < lot.ExpiresAt`, lot is not fully refunded/chargeback-lost,
   lot market matches the request market, and the request belongs to the user. Choose the
   earliest-expiring eligible lot (tie: created_at, id), append `reserve`, create a
   reservation of one credit. Expired/unrefunded eligibility is rechecked in the same
   transaction. No reservation may be created from expired credits; `now == ExpiresAt` is
   expired.
3. **Consume:** only for an outstanding reservation; append `consume`. A credit reserved
   before expiry may be consumed after the lot's expiry for that reserved/scheduled call;
   this is the brief's reservation-before-expiry exception. It may not be consumed twice.
4. **Release:** only for an outstanding reservation; if the lot is still active, append
   `release` returning it to available; if the lot has expired or was fully refunded/
   chargeback-lost, append `release` and `expire` (reason) in the same transaction so it
   never becomes available again. A released credit cannot be re-reserved after expiry.
5. **Expire:** unreserved available credits in a lot whose exclusive expiry has passed are
   unusable immediately, even before an entry is materialized. Owner-scoped credit
   operations run an idempotent expiry sweep for that user (and an operator command exists)
   to append `expire` entries for due available credits. Reserved credits are not expired;
   they remain consumable only by their reservation and lapse on release per rule 4.
6. **Refund:** a full refund or lost chargeback appends `refund` for the lot's unreserved
   available credits, caps at available, and makes the lot non-reservable for future
   reservations; reserved/consumed credits are not rewritten. A partial refund is recorded
   on the purchase and flagged for support; it does not automatically change credits.
   Chargeback-open records the dispute and marks the purchase; by default unused-credit
   revocation happens when the dispute is lost (full-refund/chargeback-lost); chargeback
   open does **not** auto-grant/auto-revoke credits in 3B. The final consumer/refund/
   chargeback policy is an open legal decision; this is a deterministic technical default.
7. **Adjustment:** operator-only signed correction to available credits on an active,
   non-refunded lot; must not make available negative and must not revive expired/refunded
   credits (use a new admin grant instead). Every write has actor/reason/idempotency.
8. **Idempotency/concurrency:** every ledger write and checkout/webhook processing has a
   unique idempotency key; repeated requests return the original result. Reservation
   selection/ledger updates serialize per user/lot in the store (row locks/transaction);
   concurrent double-spend is tested. One reservation consumes at most one credit; a call/
   replay consumes at most once.
9. **Earliest-expiring-first** is applied across the user's eligible lots for the request's
   market; a lot with insufficient available is skipped to the next; no partial split of
   one reservation across lots.

`CreditBalance` and `Lots` are computed after expiry enforcement and omit no owner lots;
each lot shows granted/available/reserved, expiry instant and market timezone (the UI
formats local dates). The owner ledger shows kind, credits, lot/purchase/request reference
and timestamp; internal actor/reason and Stripe IDs are not in the owner UI. All reads are
owner-scoped by the session user; no client user ID is accepted.

### 4.4 Ports and service

New port `CallPackPayments` (Stripe types stay in the adapter; existing `ports.Payments`
is untouched):

```go
type PackCheckoutInput struct {
    Purchase domain.Purchase
    PriceID string
}
type PackCheckoutSession struct {
    URL, SessionID string
}
type PackPaymentEvent struct {
    EventID, Type string
    PurchaseID *domain.PurchaseID
    SessionID, PaymentIntentID string
    Paid bool
    PaymentStatus string
    AmountSubtotalMinor, AmountTaxMinor, AmountTotalMinor *int64
    Currency string
    RefundedAmountMinor *int64
    DisputeID, DisputeStatus string
    ReceiptURL, InvoiceID string
    OccurredAt time.Time
}

type CallPackPayments interface {
    CreatePackCheckout(ctx context.Context, in domain.PackCheckoutInput) (domain.PackCheckoutSession, error)
    RetrievePackCheckout(ctx context.Context, purchase domain.Purchase) (domain.PackCheckoutSession, error)
    // HandleWebhook verifies the pack endpoint signature and returns zero or one
    // normalized event (unknown/ignored event types return no event, no error).
    HandleWebhook(ctx context.Context, payload []byte, signature string) (domain.PackPaymentEvent, bool, error)
}
```

`domain.PackPaymentEvent` contains only normalized, non-card fields: event id/type,
purchase/session/payment-intent references, paid/payment status, amounts/currency, provider
event time, refunded amount, dispute id/status, receipt URL/invoice id where supplied, and
safe reason codes. It never contains card numbers/CVC/billing details; the adapter strips
them. `internal/core/credits.Service` owns checkout validation/creation, payment-event
application, purchases/lots/ledger/reservations, expiry, admin grants/adjustments and
balances. Core imports only ports/domain/stdlib; Stripe types never cross the port.

### 4.5 Checkout, webhooks and reconciliation

**Checkout sequence:**

1. Authenticated + phone-verified session; resolve `{offer_id, market_id, idempotency_key}`
   against the server catalogue; require all §4.1 gates; snapshot offer/market into a
   pending Purchase; reject unknown/inactive/non-purchasable offers, unknown/disabled
   markets, pending tax, missing price IDs, production/disabled/test-key violations.
2. Create the Checkout Session with server-derived success/cancel URLs
   (`<public_url>/app/credits?checkout=success&purchase=<id>` / `...?checkout=cancelled`),
   fixed line item/quantity 1, metadata containing only the purchase/offer/version/market
   references, test-mode-only, and a stable Stripe idempotency key derived from the
   purchase. Persist the session ID; never store card data or a client price/amount.
3. Same user/idempotency key retries return the same purchase/session (retrieve if the
   client lost the URL); a key reused for different offer/market is `409 conflict`. A
   session cannot be recreated into a second payable session for the same purchase. Expired
   sessions mark the purchase expired only from the provider event, not the cancel redirect.
4. The browser is redirected to Stripe-hosted Checkout. The success return is display-only:
   the UI queries the owner purchase and never grants from the query string.

**Webhook endpoint:** `POST /webhooks/payments/stripe/credits`, mounted only when pack
checkout mode is `test`, with its own `Stripe-Signature` verification and max 64 KiB. The
legacy `/webhooks/payments/stripe` remains the order path; a pack event on the legacy path
is ignored/never grants, and an order event on the pack path cannot mark an Order paid.
Handled signed event types: `checkout.session.completed` (only when paid),
`checkout.session.async_payment_succeeded`, `checkout.session.async_payment_failed`,
`checkout.session.expired`, `charge.refunded`, `charge.dispute.created`,
`charge.dispute.closed`, and optional `charge.succeeded` for receipt/tax metadata (never a
second grant). Ignored/unknown event types are acknowledged.

- Verify signature; bad signature → 400 (never processed). Valid event for an unknown
  purchase is acknowledged/alerted (no retry loop) after safe IDs only; never log bodies.
- **Exactly-once grant:** record the Stripe event id, check purchase/session id, and make
  the lot/grant idempotent by purchase/lot unique constraint and ledger idempotency key.
  Replays and different paid events for the same purchase grant once. A late paid event for
  an expired/pending session is honoured after validation if no lot exists; paid wins over
  a later expired event. `payment_status` must be paid; a merely completed async session
  does not grant.
- **Amount/currency checks:** required paid/currency/positive amount and known purchase;
  currency must match the snapshot. Any mismatch/inconsistency marks `needs_review`, never
  grants automatically; support reconciles. Tax/subtotal/total are recorded when Stripe
  supplies them; no tax is calculated locally. A full refund/lost chargeback applies §4.3
  rule 6 in the same transaction as the purchase status update. Partial refunds/disputes
  are recorded with provider IDs/amounts; no automatic credit change except the stated
  full/lost rule.
- **Receipts/invoices:** Stripe-hosted receipts/invoice references are recorded when
  present; no custom receipt/email system is built. Tax treatment/receipt/consumer terms
  remain open gates.
- **Reconciliation:** an operator-only report/CLI compares local purchases/lots/ledger with
  Stripe test-mode objects (purchase/session/payment-intent/refund/dispute status and
  amounts) and reports mismatches; it never mutates credits automatically. This report is
  evidence for the test-mode gate and support; live reconciliation is Phase 4.

**Normal tests use an in-repo fake Stripe server** (httptest), the existing webhook
signature helper and synthetic events; no live API. The real Stripe test-mode Product/Price
setup and purchase/webhook/refund evidence is a separately gated operator run (§9.6), not
CI and not claimed by this planning session.

### 4.6 Admin/pilot grants, support and reconciliation CLI

New operator-only command `cmd/insteadly-credits` (direct store/DB access; not mounted in
the HTTP app; no new web admin auth):

- `grant` — create an admin/pilot lot for a user with explicit credits, market, expiry,
  operator, reason and idempotency key; appends a `grant` entry (audit).
- `adjust` — signed available-credit correction on an active lot with operator/reason/
  idempotency; no negative available, no revival of expired/refunded lots.
- `inspect` — owner user id → purchases/lots/ledger/balance; no card/transcript data.
- `expire` — materialize due expiry entries; idempotent.
- `reserve` / `consume` / `release` — operator/support lifecycle tools for the internal
  credit service, requiring a confirmed request belonging to the user (and reservation id
  for consume/release); audited. These are **not** HTTP APIs and do not schedule/call.
- `reconcile` — local-vs-Stripe test-mode report as above.

Authorization is possession of operator storage credentials; no actor header is trusted from
the network. Every operator action records actor/reason/idempotency and is append-only.
The CLI must not log secrets or free text. A stronger audited support access design,
approval workflow and admin console remain Phase 4/open gates.

### 4.7 3B HTTP contracts

All new routes: owner session, strict JSON, no-store, same-origin/no CORS; `off`→501,
cookie→404, firebase/no session→401; unknown/cross-user owner resources→404. Pack facts and
prices come from the server; no Stripe Price IDs or internal gates/config are exposed.
Webhook is the only unauthenticated route.

| Method/path | Auth | Request / response |
|---|---|---|
| `GET /api/v1/credits/packs?market_id=` | account session | Active server catalogue offers for the market with price/currency/credits/validity/tax treatment/version, `{test_mode, checkout_available}`; no Stripe IDs; `404 market_unavailable`; `503 payments_unavailable` if disabled. |
| `POST /api/v1/credits/checkout` | account session + verified phone | Body `{offer_id, market_id, idempotency_key}`; server snapshots/validates/calls Stripe test Checkout; `200 {redirect_url, purchase_id}`; `403 phone_verification_required`, `409 not_purchasable/idempotency_conflict`, `503 payments_unavailable`. No client amount/currency/price/session. |
| `GET /api/v1/credits/balance` | account session | Derived balance and all owner lots (available/reserved, granted, expiry UTC + market timezone, state); expired/refunded visible with zero available. |
| `GET /api/v1/credits/ledger?limit=&cursor=` | account session | Owner ledger, newest first, paginated; no internal actor/reason; no health/card data. |
| `GET /api/v1/credits/purchases` | account session | Owner purchases, newest first (status, pack snapshot, amounts/tax, timestamps, receipt reference); no Stripe secrets/card data. |
| `GET /api/v1/credits/purchases/{id}` | account session | Owner purchase status/amounts/receipt reference; cross-user 404; UI polls after Checkout return. |
| `POST /webhooks/payments/stripe/credits` | Stripe signature | Mounted only in test mode; handled events per §4.5; bad signature 400; unknown/ignored events ack; no card data/log bodies. |

Reservations/consumption/release are not exposed as user HTTP endpoints in 3B. No
`Order`/order-credit endpoint is added; the legacy checkout/webhook/order routes retain
their contracts and tests.

### 4.8 3B SPA/UI

- `/app/credits` (account session): fetch enabled markets (existing public markets
  endpoint), packs from the server endpoint, display the three pack facts and validity as
  server data; market selection; Buy button; clear **test-mode** banner when test mode;
  disabled/gate explanations; Checkout redirect; success/cancel/processing states driven by
  owner purchase polling, never by query parameters; no card data; no duplicate pack
  literals.
- Balance/lots section: available/reserved totals, per-lot granted/available/reserved and
  expiry date in the user's locale/market timezone; expired/refunded history; what a credit
  covers/no-answer/link to public pricing/terms using reviewed content, not invented legal
  text. Ledger and purchase history views; receipt link when provided.
- Public pricing page adds a server-rendered CTA to `/app/credits`; no SSR purchase/credit
  grant and no client pack constants. Account/dashboard links may point to credits.
- No new analytics events are added (no search/card/assistant/purchase health or free-text
  data); server purchase/credit records are the source for later metrics. English reviewed
  messages only; accessibility/keyboard/axe, mobile and synthetic RTL tests; no health data
  in URLs/storage.

---

## 5. Persistence, migrations and compatibility

### 5.1 Migration `0005_directory_call_cards.sql` (3A)

Additive; no changes to `orders`, `users`, `sessions`, legal/account tables or existing
migrations. No synthetic data is seeded by SQL. Tables (key columns/constraints; final DDL
must match):

- `directory_specialties`: `(market_id, code)` primary key, label, version, active,
  timestamps. No real taxonomy seed.
- `directory_practices`: id PK; `market_id`, name, phone_e164, address lines/postal/city/
  district, languages[], specialty_codes[], `opening_hours jsonb`, source name/url/license/
  record id, `last_verified_at`, `verification_status` check, `is_synthetic`, version,
  timestamps; check synthetic flag/status consistency; indexes for market/visibility and
  specialty array. No FK to a market table (markets are catalogue data).
- `directory_doctors`: id PK, practice_id, display_name, specialty_codes[], languages[],
  provenance, verification/synthetic, timestamps; practice relationship preserves history
  (no cascade that destroys a confirmed request snapshot).
- `directory_import_runs`: id PK, operator, source fields, file hash, record counts,
  started/completed; audit of operator import.
- `call_cards`: id PK, `user_id` owner FK, market_id, locale, status check
  (`draft|confirmed`), revision, target mode/practice/specialty/max spend, `card jsonb`
  validated payload, confirmed_at, timestamps; unique/check for target-mode consistency;
  no cascading directory FK (history/snapshot). Owner index.
- `call_requests`: id PK, `card_id` unique FK, owner FK, market, target policy/snapshot
  reference, `authorization_attested`/authorized_at, `status` check (`confirmed|cancelled`),
  confirmed_at, timestamps; check specific/any consistency. 3A creates only confirmed rows.
- `call_request_candidates`: id PK, request_id FK, practice_id reference, `practice_snapshot
  jsonb` immutable, status, timestamps; unique `(request_id, practice_id)`. Specific
  practice gets one row; `any_suitable` gets none until Phase 3.
- `call_request_consents`: request_id FK, document_id, document_version, effective_date,
  locale, accepted_at; PK `(request_id, document_id, document_version)`; append-only.
- `appointments`: id PK, owner/request references, practice/doctor references, start/end
  UTC, timezone, confirmation reference, source call id, status, timestamps. **No 3A/3B
  writer**; Phase 3 owns creation from tool-confirmed outcomes. The table/domain is the
  seam; Phase 3 may add constraints/idempotency.
- Directory access is not publicly readable; all card/request queries owner-scoped.
  Cards/requests/candidates/consents are health data: no logs, no analytics, no external
  calls except the explicitly gated assistant provider. No retention/deletion policy is
  implemented here.

### 5.2 Migration `0006_purchases_credits.sql` (3B)

Additive; depends on 0005 (3B branch). This SQL seeds no rows and contains no Price IDs;
the reviewed server catalogue JSON change in §4.1 carries any test Price IDs. Tables:

- `purchases`: id PK; owner FK; offer id/version/market/market timezone/credits/validity/
  price/currency/tax treatment/stripe price id snapshot; Stripe session/payment-intent/
  receipt/invoice references; status check; amount subtotal/tax/total and refunded amount;
  idempotency key; paid_at/created_at/updated_at; unique `(user_id, idempotency_key)`,
  unique Stripe session and payment-intent references (where non-null); indexes for owner/
  status. No card data.
- `credit_lots`: id PK; owner FK; `purchase_id` nullable unique FK; source check
  `purchase|admin_grant`; offer/market/timezone; credits_granted; expires_at; granted_by/
  grant_reason; created_at; checks purchase source has purchase and admin grant has
  explicit expiry/actor/reason. Owner/expiry index.
- `credit_ledger_entries`: id PK; owner FK; lot FK; purchase/reservation/request/call
  nullable references; kind check; credits (positive; signed only for adjustment);
  actor/reason; idempotency key unique; created_at; append-only in normal operation;
  indexes for owner/created_at and lot. No update/delete API.
- `credit_reservations`: id PK; owner FK; lot FK; request FK (same owner/market validated
  by service); optional call id; credits (Stage 3 one); state check
  `reserved|consumed|released`; timestamps/release reason; unique idempotency key; indexes
  for request/owner/state.
- `processed_stripe_events`: event id PK, type, purchase id reference, processed_at/outcome;
  no raw payload/card/customer data. Supports event-id idempotency; purchase/lot uniqueness
  remains the grant fence.
- Expiry is derived/validated by time and materialized by ledger entries; no mutable
  remaining column. No subscription/invoice/subscription tables. No `orders` changes.
- Local store persists equivalent records under the existing data directory with the same
  uniqueness/idempotency/owner rules for development/e2e; it is not a production system of
  record.

### 5.3 Migration runner/tests

- Expected sets: after 3A `{1,2,4,5}` (four applied rows); after 3B `{1,2,4,5,6}` (five).
  Update the Stage 2 asserts in `auth_test.go`, `orders_test.go` and
  `migrate_gap_test.go` to assert the **exact set** for each increment; the gap test
  continues to prove a later synthetic version 3 applies without re-running 4 (and 5/6 as
  applicable). Never create/rename a real `0003_*` file or copy preserved work. If the
  preserved version-3 work has merged before implementation, the exact-set assertions must
  be deliberately updated to include 3 after review; do not hide it with a count.
- No down migrations; no changes to existing migration files. Migration 0005 and 0006 are
  additive and order-independent in the runner's file loop.
- Compatibility: old binaries ignore new tables/columns; new code must not touch legacy
  `Order.MarkPaid` for credits. Roll back 3A/3B by reverting code and disabling features;
  keep purchase/ledger/card/request tables and records for reconciliation/audit (never drop
  them to “roll back” test purchase evidence). See §10.

---

## 6. Configuration contract

Extend the strict `INSTEADLY_*` registry; unknown names still fail startup. Secrets are
never logged/summarized/serialized. No new env can select a fixture/fake.

### 6.1 3A

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_INTAKE_ASSISTANT_PROVIDER` | `off` | `off` only by default; `deepseek`/`openai` allowed only when that existing provider's config is present **and** health-data approval is true; no fallback/fake. |
| `INSTEADLY_INTAKE_ASSISTANT_HEALTH_DATA_APPROVED` | `false` | Explicit owner/counsel approval for sending card/draft free text to the selected provider. Provider ≠ off with false/missing config fails startup; production cannot enable without it. |
| `INSTEADLY_INTAKE_ASSISTANT_RATE_LIMIT_PER_HOUR` | `30` | Positive per-user, per-process assistant request limit; 429 safe state. |
| `INSTEADLY_INTAKE_ASSISTANT_MAX_CONCURRENT` | `4` | Positive process-wide in-flight provider-call cap; a call at the cap returns 429 immediately (no queue/hang). |
| `INSTEADLY_INTAKE_ASSISTANT_TIMEOUT` | `20s` | Provider timeout; failures are safe `assistant_unavailable`; no automatic retry. |
| `INSTEADLY_CALL_CARD_MAX_CREDIT_SPEND` | `1` | Hard cap for the “any suitable” user maximum; user value must be `1..cap`. Default 1 is a conservative owner gate; changing it needs product review (no in-client value). |
| Existing `INSTEADLY_ENVIRONMENT`, `INSTEADLY_AUTH_MODE=firebase`, legal source | unchanged | New routes exist only in firebase mode; production fails closed on unavailable account legal versions; call-consent scope is separately fail-closed. |

Directory enablement is **not** a new env switch: it is the existing catalogue market
`enabled` + `directory_verified` gate plus reviewed imported data. Assistant provider
reuses existing `INSTEADLY_DEEPSEEK_*`/`INSTEADLY_OPENAI_*` keys/base URLs/models; no new
provider credentials/config are introduced. Test-only fake/fixture selection is compile/
test composition only.

### 6.2 3B

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_CALL_PACKS_MODE` | `disabled` | `disabled` or `test`; **no `live`** in Stage 3. `test` only in development; production rejects it and remains disabled. |
| `INSTEADLY_STRIPE_SECRET_KEY` | unchanged | Existing secret; pack path in test mode requires test-scoped key prefix and rejects live/restricted-live keys. Never logged (including errors). |
| `INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET` | empty | New secret for the separate `/webhooks/payments/stripe/credits` endpoint; required in test mode. |
| `INSTEADLY_HTTP_PUBLIC_URL` | existing | Required for server-derived Checkout success/cancel URLs; not used as the public-site canonical origin. |
| Existing `INSTEADLY_PAYMENTS_PROVIDER`, `INSTEADLY_STRIPE_PRICE_ID` | unchanged | Remain the **legacy order** path only; not used for pack/credit entitlement. `call_packs.mode` is independent. |
| Existing catalogue/test seed and `INSTEADLY_ENVIRONMENT` | unchanged | Pack checkout requires an enabled gated market, active offer, final tax treatment, server test Price ID and development environment. Shipping market/tax remain disabled/pending. |

`call_packs.mode=test` with missing key/webhook/public URL/price binding or any live key
fails startup (no partial availability). Pack webhook is mounted only in test mode;
otherwise unknown `/webhooks/payments/stripe/credits` stays JSON 404. No client/session
endpoint exposes test keys.

---

## 7. Security, privacy, legal and observability

- **Owner scoping/IDOR:** every card, request, purchase, lot, ledger and reservation query
  is by the session user; no client user ID; cross-user resource responses are `404`.
  Directory search is global read-only and gated; no cross-user card access. Tests cover
  every new resource.
- **Health data:** card reason/notes/exclusions/requester/patient/assistant text are
  sensitive. Minimise collection (§3.1); store only in the owner-scoped DB/local data; no
  logs, metrics, analytics, traces, URLs or browser storage; no real data in fixtures/tests;
  no third-party send except the explicit provider-gated assistant path (D6 open).
  Retention/deletion is Phase 4; do not promise deletion now.
- **Auth/phone:** new routes are Firebase-account-only and fail closed; call-card/assistant/
  requests require server-confirmed `PhoneVerified`; checkout requires it too. The phone
  flag is never trusted from the client. Existing Stage 2 mode matrix/legacy flows stay.
- **Legal:** call/transcript consent text, legal identity, privacy/terms/cookies, DPIA/DPA,
  subprocessor list, retention and emergency/medical guidance are unreviewed/open. Code
  supports reviewed source + fail-closed states; test fixtures are visibly labelled; no
  legal text is authored here. Production auth/confirmation remains blocked.
- **Payments:** no card data, no charge API, no live mode; test-mode Checkout only;
  server-owned amounts/prices; separate signed webhook; idempotent grants; secrets not
  logged; test-mode banner. Stripe is a payment processor/subprocessor gate. No customer
  address/card data is stored; only provider IDs/amount/tax/receipt references.
- **Webhook/log hygiene:** log method/path/status/request id for HTTP; webhook logs safe
  event IDs/types/purchase IDs only; never log bodies, tokens, email, phone, card data,
  patient/card/assistant text or raw provider errors. Tests capture logs.
- **Analytics:** no new events; the Stage 1/2 consent facade/allowlist remains unchanged.
  Purchase/credit metrics come from server records; sensitive free text is never sent.
- **Rate limits/abuse:** assistant per-user/per-process limit/timeout/size/concurrency;
  new API body limits; auth/phone gates; no distributed limiter yet (OPS-3 open); call/cap
  abuse controls belong to Phase 3/4.
- **Noindex:** new SPA routes remain under `/app` and `X-Robots-Tag: noindex, nofollow`;
  public SSR pages/URLs, robots/sitemaps/canonical/LLM foundations unchanged; search/card
  API responses `no-store` and never public HTML.
- **Availability wording:** UI states that availability is confirmed by calling; no
  real-time availability. No real practice/doctor/address/phone/hours/credentials are
  invented; synthetic banners are explicit.

---

## 8. Delivery task breakdown

Each task/commit should compile and keep the relevant suite green. Commit messages are
intent labels; follow review, don't squash unrelated work. Likely paths are shown; not
exhaustive. **No version-3 migration/file is created or touched.**

### 8.1 3A commits (PR `feat/mvp-phase3a`)

| # | Commit intent | Likely files/areas | Test evidence |
|---|---|---|---|
| 1 | `feat(directory): add directory/card/request domain and ports` | `internal/core/domain/{directory,callcard}.go`, `ids.go`; `internal/core/ports/{directory,callcard}.go`; sentinel errors | Domain JSON/validation/owner/immutability tests; compile; core imports no adapters |
| 2 | `feat(storage): add directory/call-card migration and stores` | `storage/postgres/migrations/0005_directory_call_cards.sql`; `postgres/{directory,callcard}.go`; local equivalents; migration/constraint tests | Postgres round trips, owner/cross-user, revision/confirm transaction, unique request-per-card, import/visibility; exact applied set `{1,2,4,5}` and gap test |
| 3 | `feat(directory): add fixture, validator, import and visibility/search service` | `internal/core/directory/*`; `internal/adapters/directory/fixture/*` + testdata; `cmd/insteadly-directory-import` | Fixture clearly synthetic; validation/import/provenance; visibility gates; search/filter/pagination/no availability; no synthetic in production path |
| 4 | `feat(legal): add fail-closed call-consent scope and test fixture` | `internal/publicsite`/new manifest (empty shipping scope), call-consent source, `adapters/legal/fake` extension; tests | Missing/unreviewed/unversioned docs fail closed; fixture-only versions; no legal text in content; Stage 2 legal tests unchanged |
| 5 | `feat(callcard): add card validation, drafts, confirmation and request/candidate snapshot` | `internal/core/callcard/*`; tests | Explicit confirm, stored-revision revalidation, consent/phone/legal order, idempotent confirm, immutable card, specific candidate snapshot, any policy, no Order/credits/calls |
| 6 | `feat(intake): add assistant port, strict validation, safety and rate limit` | `internal/core/intake/*`; `internal/adapters/intake/fake/*`; tests | Fake deterministic proposal; schema/unknown/oversize rejection; no persistence/auto-submit; emergency/medical blocking; 429/timeout/unavailable; no free-text logs; provider gate config tests |
| 7 | `feat(intake): add provider-gated real adapter` (only if existing provider config/approval path is available) | `internal/adapters/intake/llm/*`; config wiring; loopback fake-provider tests | No live calls; no provider config selection without approval; sanitised errors; reuse existing key/base/model; off default |
| 8 | `feat(api): add authenticated directory/card/assistant/request routes` | `internal/httpapi/{directory,callcard,intake,server,identity}.go`; tests | Auth mode matrix, phone gate, strict JSON/body limits/no-store, owner/404, error codes, no content logs, no public directory route, noindex regression |
| 9 | `feat(app): wire 3A modules with fail-closed production guards` | `internal/app/{app,providers}.go`; `internal/core/config/*`; tests | Production cannot select fixture/assistant without gates; off/cookie/firebase behavior; existing Stage 1/2/order tests green |
| 10 | `feat(web): add search, call-card form/assistant, review/confirm and request screens` | `web/src/{directory,callcards,requests}/**`, `api.ts`, `types.ts`, `router.tsx`, `App.tsx`, i18n/styles; tests | Route guards, form validation, explicit review/consent, phone/legal/assistant states, no URL/localStorage content, accessibility/RTL/mobile |
| 11 | `test(e2e): add 3A browser fixture and journeys` | test-only fixture server + test catalogue directory/identity/legal; `web/e2e/*`; Playwright config; Makefile/CI if needed | Search synthetic, select/any, card draft/confirm, owner/noindex, unverified/legal/assistant states, axe/keyboard/mobile/RTL, loopback-only |
| 12 | `docs: record 3A directory/card contracts, gates and no-public-data rule` | `docs/api.md`, `architecture.md`, `public-site.md`, `identity.md`, README/PROGRESS; new `docs/directory-and-call-cards.md` (or similar) | Docs match code; every gate remains open; migration exact set; no legal text/real data |

**3A new dependencies:** none required (stdlib/core + existing tooling/React). Real
assistant adapter reuses existing provider config/HTTP; if unavoidable, only existing
approved provider code/config is reused. `make check-deps` stays green.

### 8.2 3B commits (PR `feat/mvp-phase3b`, based on merged 3A)

| # | Commit intent | Likely files/areas | Test evidence |
|---|---|---|---|
| 1 | `feat(credits): add purchase/lot/ledger/reservation domain and ports` | `internal/core/domain/credits.go`, `ports/credits.go`, sentinel errors | Domain JSON/ledger effect/idempotency tests; compile; no Stripe leak |
| 2 | `feat(storage): add purchases/credits migration and stores` | `0006_purchases_credits.sql`; `postgres/{credits,purchases}.go`; local equivalents; migration tests | Exact applied set `{1,2,4,5,6}`; constraints/unique idempotency; owner; reservation transaction; expiry; no card data; gap test includes 5/6 |
| 3 | `feat(credits): add credit service, expiry, reservation/refund/adjustment rules` | `internal/core/credits/*`; reuse `internal/core/validity`; tests | Grant/reserve/consume/release/expire/refund/adjustment; earliest expiry; reservation-before-expiry; expiry boundary; release-after-expiry/refund; market scope; concurrency/idempotency; month-end/leap/DST; admin grant/audit |
| 4 | `feat(payments): add Stripe test-mode pack adapter and fake-server tests` | `internal/adapters/payments/stripe/{credits,pack}.go`; Config additions; fake httptest server; tests | Checkout request shape/test-only guard/key prefix; session idempotency; signed event normalization (completed/async/expired/refund/dispute/charge); no card data; no live calls |
| 5 | `feat(catalogue): bind test-mode pack prices and checkout gates` | `internal/adapters/catalogue/embedded/catalogue.json` test Price IDs (if available); `internal/core/catalogue`/credits checkout gate; test fixture catalogue; tests | Pack facts unchanged; public projection still hides price IDs; pending tax/disabled market/pending price refuses; test-mode/development/key-prefix guard; no client duplication |
| 6 | `feat(api): add credit catalogue/checkout/purchase/balance/ledger and pack webhook` | `internal/httpapi/{credits,credits_webhook,purchases}.go`, `server.go`; tests | Owner scoping/strict bodies/no-store; idempotent checkout; signed webhook exactly-once; refund/dispute; mismatch needs_review; pack webhook cannot touch Order/legacy path; legacy tests green |
| 7 | `feat(app): wire 3B payments/credits with production-disabled guard` | `internal/app/{app,providers}.go`, `config/*`; tests | Production refuses mode=test; disabled default; no live key; no fixture selection; existing app/order tests green |
| 8 | `feat(ops): add operator credits CLI and reconciliation report` | `cmd/insteadly-credits/*`; support/audit docs/tests | Grant/adjust/inspect/expire/reserve/consume/release/reconcile; actor/reason/idempotency; no HTTP admin; test-mode guard; no secrets/card/free text in output/logs |
| 9 | `feat(web): add credits balance/purchase/ledger UI and pricing CTA` | `web/src/credits/**`, `api.ts`, `types.ts`, routes/App, i18n/styles; publicsite pricing CTA; tests | Server-sourced pack facts (pack guard), market/gate/test-mode states, checkout return/processing, lots/expiry/ledger, receipts, accessibility/RTL/mobile, no hardcoded prices |
| 10 | `test(e2e): add fake-Stripe purchase and credits browser journeys` | test-only fake Stripe server/local checkout selector and fixture server; `web/e2e/*`; tests | Buy/redirect/return, signed fake webhook, balance/lot/ledger/expiry/refund display, cancellation/failure/disabled/test-mode banner, loopback-only, axe |
| 11 | `docs: record 3B payment/credit contracts, test-mode evidence and open decisions` | README/PROGRESS/API/architecture; new credits/payments doc; test-mode runbook; PR evidence | No live payment claim; test purchase/lifecycle evidence recorded when run; tax/consumer/refund gates explicitly open; migration set; rollback |

**3B new dependencies:** none; reuse `github.com/stripe/stripe-go/v87` (already present).
No new payment SDK. Real test-mode Stripe objects are external/gated, not committed
secrets.

### 8.3 Phase 3 handoff seam

Phase 2 leaves, for Phase 3: confirmed `CallRequest` with target policy/specific candidate
snapshot and consent/authorization rows; `CallRequestCandidate`/`Appointment` schema;
credit service primitives (`Reserve`/`Consume`/`Release`/`ExpireDue`, etc.) with request/
call linkage fields; no scheduler/runner wiring. Phase 3 must add scheduling state
machine, per-practice hours/preferences/caps, one-active-call, tool-confirmed appointment
creation, and connect reservation to the call lifecycle. Stage 3A/3B must not pre-empt
those decisions.

---

## 9. Test plan

### 9.1 3A Go tests

- **Domain/service:** card field/target/language/time-window/DOB/size validation; directory
  visibility/gates/no availability; explicit review/consent/authorization/phone order;
  confirmation blocked when target disappears/legal unavailable; idempotent confirm;
  immutable card; no assistant persistence/auto-submit; request/candidate snapshot; any
  policy; appointment seam has no writer.
- **Directory:** synthetic fixture clearly labelled and isolated; importer rejects missing
  provenance/license/hours/phone/verified marker; duplicate/upsert; visibility excludes
  unverified/synthetic; search/filter/pagination; no search text in logs/URLs.
- **Intake:** fake deterministic proposals; strict JSON/unknown/oversize/invalid enum;
  safety flags block suggestions; no practice IDs; rate limit/timeout/unavailable/invalid
  response; provider gate refuses unapproved/live; loopback fake-provider adapter contract;
  no free text/card content in logs/analytics; no live LLM.
- **Legal:** missing/empty/unreviewed/unversioned call-consent scope fails closed; test-only
  fixture; shipping content has no invented legal text; Stage 2 account legal behavior
  unchanged.
- **HTTP/app:** auth mode matrix (off/cookie/firebase), phone 403, strict JSON/body limits,
  no-store, owner/cross-user 404, no IDOR, no public directory routes, noindex/public
  regressions, Stage 2 account/order tests green; config guards for assistant/cap.
- **Postgres/local:** migration 0005 exact set/constraints; round trips; atomic
  confirm/request/candidate/consent; owner queries; import; no synthetic seed.
- **Web:** routes/guards, forms, assistant proposal/apply, review/confirm checkboxes,
  phone/legal/unavailable/conflict states, no content in URL/localStorage, i18n English
  only, logical CSS/synthetic RTL, axe/mobile.
- **Browser:** test-only fixture server with fake identity/legal/directory/test catalogue;
  search → specific/any → form/assistant → confirm → request; unverified phone/legal/
  assistant states; noindex; loopback only; axe/keyboard/mobile/RTL; console/failed requests.

### 9.2 3B Go tests

- **Purchase/checkout:** offer/market snapshot; active/enabled/final-tax/test-price/test-mode
  gates; idempotent checkout/session; retry/conflict; no client amount/price; expired
  purchase; no Order/legacy payment side effects.
- **Webhooks:** bad signature; unknown/ignored event ack; paid exactly once under replay/
  multiple paid events; async paid/failed; expired/late paid; currency/amount mismatch
  needs_review/no grant; full/partial refund; chargeback open/close; receipt/tax metadata;
  no card/PII/body logs; legacy Stripe order webhook unchanged and cannot grant credits.
- **Ledger:** grant/reserve/consume/release/expire/refund/adjustment effects; exact expiry
  boundary/timezone/month-end/leap/DST using Stage 1 validity fixtures; earliest-expiring-
  first; reservation-before-expiry consume after expiry; release-after-expiry/refund never
  available; expired unusable; no negative available; caps; market scoping; owner isolation;
  idempotency; concurrency/oversell; admin grant explicit expiry/audit; adjustment rules;
  failed/partial refund policy.
- **Stripe adapter:** fake-server Checkout shape/idempotency; test-only key/development
  guard; webhook verification/normalization; subscription/coupon/card data absent; no
  Stripe types leak; no secrets in logs/errors.
- **CLI:** grant/adjust/inspect/expire/reserve/consume/release/reconcile; actor/reason/
  idempotency; test-mode-only reconciliation; no HTTP admin; no sensitive output.
- **HTTP/app:** owner scoping/404; strict bodies/no-store; pack endpoint hides internal
  IDs; checkout statuses; webhook mount only test mode; production mode disabled; legacy
  order tests green; config fail-closed.
- **Postgres/local:** exact applied set `{1,2,4,5,6}`; unique/idempotency constraints;
  concurrent reserve/grant; purchase/lot/ledger/reservation round trips; no raw card data.
- **Web/E2E:** see §9.4; fake Stripe server/local checkout; test-mode banner; no hardcoded
  packs (`pack_guard_test.go`); purchase/return/processing/balance/lots/ledger/receipt/
  refund display; failure/cancel/disabled states; accessibility/RTL/mobile.
- **Test-mode evidence (gated, not normal CI):** see §9.6.

### 9.3 Postgres, web, browser commands

Run from `/Users/q/Insteadly-mvp` (implementation worktree):

```bash
make verify

go test -race -count=1 \
  ./internal/core/catalogue/... ./internal/core/validity/... \
  ./internal/core/directory/... ./internal/core/callcard/... ./internal/core/intake/... \
  ./internal/core/config/... ./internal/httpapi/... ./internal/app/... \
  ./internal/adapters/storage/local/... ./internal/adapters/directory/... \
  ./internal/adapters/legal/... ./internal/adapters/intake/...

make test-postgres

cd web
npm ci
npm test
npm run typecheck
npm run build
cd ..

make web-e2e
```

For 3B add to the targeted race command:

```bash
go test -race -count=1 \
  ./internal/core/credits/... ./internal/core/catalogue/... \
  ./internal/adapters/payments/stripe/... ./internal/adapters/storage/local/... \
  ./internal/httpapi/... ./internal/app/... ./cmd/insteadly-credits/...
```

`make verify` runs gofmt/vet/race/dependency-guard/Node-free build. `make test-postgres`
requires Docker and uses the ephemeral Postgres container; it is not part of `verify`.
`make web-e2e` builds the embedded binary and runs Playwright/axe against loopback-only
fixtures. Expected evidence: all green, no live provider/Stripe/Firebase/GA4/telephony
calls, no credentials/real PII/health data/card data, existing Stage 1/2 suites green.
`golangci-lint` is optional/local per existing setup; report if absent.

### 9.4 Browser / accessibility / RTL

Extend the embedded-binary Playwright suite with test-only Go fixture servers:

- **3A fixture:** fake identity/legal/directory + synthetic test catalogue/market,
  seeded-session endpoint, local storage; seed verified and unverified users. Journeys:
  search filters/no results/unavailable; select specific/any; fill form; use
  deterministic assistant proposal and apply; explicit review/consents/authorization;
  confirm creates request; request list/detail; phone/legal/assistant/conflict states;
  noindex; owner isolation; no content in URL/storage; keyboard/focus; axe serious/
  critical; mobile; synthetic RTL; loopback-only; console/failed requests.
- **3B fixture:** fake Stripe server/local checkout selector + signed webhook simulation,
  test-mode catalogue/market/tax fixture, seeded verified session. Journeys: packs from
  server; buy/redirect/fake pay/return; processing/paid balance/lot/ledger; test-mode
  banner; cancel/expired/payment-failure/disabled; full refund ledger; access control;
  pack guard; axe/mobile/RTL; no non-loopback requests. No real card data; fake test card
  values only if needed and never stored by Insteadly.
- Fixtures are Go test processes/imports only; no production config selects them.

### 9.5 No live tests in normal suite

Normal `make verify`/`make test-postgres`/`make web-e2e` must not require Stripe,
Firebase, Google/Apple, telephony, an LLM key, a network address outside loopback, a real
phone number, real health data or a production credential. The existing Stage 1/2 fake/
fixture patterns remain the normal seam.

### 9.6 Real Stripe test-mode verification (gated, required for Phase 2 exit)

After implementing 3B and obtaining a test-scoped credential (never committed):

1. In Stripe **test mode** create the three Products/Prices (one-time, EUR, amounts from
   the server catalogue) and record the non-secret `price_...` IDs in the server catalogue
   as a reviewed change. Verify via Stripe API/Dashboard: active, one-time, correct amount/
   currency, pack metadata. No live objects, subscriptions, coupons or customer card data.
2. Start a test-only fixture server with a synthetic enabled market + fixture tax
   treatment, the real pack adapter pointed at Stripe test mode, and a seeded test session
   (the fixture must not be selectable by production config). Forward Stripe test webhooks
   to `/webhooks/payments/stripe/credits` with the Stripe CLI using a test-mode webhook
   signing secret. Command shape (key material comes from the local secret environment,
   never committed):
   ```bash
   stripe listen --forward-to 127.0.0.1:18090/webhooks/payments/stripe/credits
   ```
   The fixture target/runbook is implementation work; it is not in CI.
3. Complete a Stripe-hosted Checkout purchase in test mode. Verify: signed webhook
   processed, purchase `paid`, exactly one expiring lot, one `grant`, balance/ledger/private
   UI show the lot/expiry, and replay does not double-grant. Confirm the success URL alone
   does not grant.
4. Exercise the credit lifecycle against the purchased lot with test data: reserve,
   consume, release, expiry boundary/reservation-before-expiry, admin grant, adjustment and
   full refund (and chargeback fixture if available), recording the exact purchase/lot/
   ledger evidence in the PR/PROGRESS. For the refund, use the PaymentIntent recorded on
   the purchase and the test key:
   ```bash
   stripe refunds create --payment-intent pi_test_...
   ```
   Use the operator CLI/test service for reserve/consume/release/expire; no calls/scheduler.
5. Record evidence that the old legacy order checkout/webhook path is unchanged and cannot
   grant pack credits; no live charge or card data is used/stored. Confirm the test-mode
   banner is visible.

This planning session did not run these steps (Stripe MCP not loaded; no objects created);
3B cannot claim the Phase 2 exit until they are run and recorded. If the test credential or
Stripe test-mode setup is unavailable, report the blocker precisely rather than substituting
a fake for the exit evidence. Exact commands are in the implementation runbook; the
operator must preside over the Stripe test-mode purchase and refund.

---

## 10. Risks, open gates and rollback

### 10.1 Risks and mitigations

| Risk | Mitigation |
|---|---|
| Synthetic directory data leaks/gets exposed publicly | Test-only import discipline, no env selection, explicit synthetic flag/banner, production visibility gate, no public routes; tests assert fixture absence in production paths. |
| Unreviewed legal/consent text becomes accepted | Separate call-consent manifest; shipping empty/unreviewed fails closed; test-only fixture; no text invented; production auth/confirm blocked. |
| Assistant sends health data to unapproved provider | Off default; explicit health-data approval + existing approved config only; provider-gated startup; no fallback/fake in production; fake/loopback tests; no logs; rate/timeout/size limits. |
| Assistant/emergency/medical-advice misuse | Strict validation/no tools/no auto-submit; safety blocking; reviewed static guidance; legal/medical content gate; form fallback; limitations labelled. |
| Payment double-grant/duplicate charge | Checkout idempotency + Stripe idempotency key; separate signed webhook; event id/purchase/lot idempotency; unique DB constraints; tests replay/late/async; no client grant. |
| Expired/reserved/refund credit errors | Exact §4.3 rules, Stage 1 expiry function, time checks on every operation, reservation state machine, release-after-expiry/refund tests, clock fixtures/race/Postgres concurrency. |
| Tax/consumer/refund terms invented | Checkout blocked on pending tax/disabled market; fixture tax only; technical refund default labelled provisional; legal gates open; no tax claim/receipt wording. |
| Live charges/live mode accidentally enabled | No `live` config value; production refuses test mode; test-key prefix guard; default disabled; pack adapter separate from legacy; test-mode banner; no keys in repo. |
| Migration/version conflicts | Additive 0005/0006 only; no 0003; exact-set tests; runner gap test; no modifications to 0001/0002/0004; rollback/forward-fix documented. |
| Old order/payment path regresses or gets coupled | Separate payment port/webhook/service; no `Order.MarkPaid` use; legacy tests + cross-path tests; no Order for call requests. |
| Health data in logs/URLs/analytics/browser | No body logging; no URL search/card/assistant content; no localStorage; no new analytics; no real fixtures; tests capture logs and scan URLs. |
| IDOR/cross-user leaks | Owner-scoped store queries for every resource; 404; tests for every resource; no client user IDs; admin CLI direct/operator-only. |
| Directory data quality/coverage (real launch) | G2 open; import validation/provenance/phone/hours review; market gate only after review; no production enablement in this plan. |
| Test fixture/mocks mistaken for real gate evidence | Explicit fixture labelling, separate fake-Stripe normal tests vs gated real test-mode evidence, no live-claim wording, PROGRESS/PR evidence requirement. |
| Two request models (`Order` vs `CallRequest`) | Deliberate transition: new flow uses `CallRequest` only; old flow untouched; Phase 3 wires runner; no dual writes; documented handoff. |
| Assistant rate limiter is per-process | Documented open OPS-3 gate; single-instance MVP; no production launch without broader abuse controls. |
| Support/admin access too broad | CLI is operator-credential-only, audited; no HTTP admin; stronger audited support design is Phase 4. |

### 10.2 Open gates (owner actions; none closed here)

- **G2 directory:** licensed source, provenance/license/phone/hours verification, real
  reviewed seed, data-quality review and market gate enablement. **OPEN**; synthetic
  fixture only.
- **G1 legal:** privacy/terms/cookie/imprint/legal identity, call/transcript consent text,
  DPIA/DPA/subprocessors, retention/deletion, emergency/medical/availability wording,
  AI-provider data-protection approval. **OPEN**; production auth/confirm blocked.
- **G4 payments:** Stripe test-mode Product/Price creation, test purchase/webhook/refund
  evidence, receipts/tax/chargeback/consumer terms, test-mode configuration. **OPEN/PARTIAL**;
  live mode forbidden until Phase 4 gates.
- **Tax/consumer/refund/credit-expiry legal terms:** final seller/tax registration,
  tax-inclusive/exclusive interpretation, invoices/receipts, withdrawal/refund rights,
  unused credits/expiry, chargeback policy. **OPEN**; technical defaults labelled provisional.
- **D6 AI provider:** no provider approved for health data; assistant stays off until
  explicit approval + existing approved config. **OPEN**.
- **Firebase/Apple/Google/phone provider/reCAPTCHA** (Stage 2) **OPEN**; production auth
  intentionally blocked.
- **Production deployment/secrets/region, backup/restore, distributed rate limits/abuse
  controls (OPS-3), observability** **OPEN**.
- **Support/admin audited access and web console, retention/deletion/export** **OPEN
  (Phase 4)**.
- **Test-mode availability:** per kickoff test-scoped access is available locally; this
  planning run did not use it. If absent at implementation time, 3B code can use fake tests
  but the Phase 2 exit evidence remains blocked.

### 10.3 Rollback/cutover

- **3A code rollback before production use:** revert 3A commits/redeploy the previous
  binary. Migration 0005 is additive; old binaries ignore its tables. Do not drop card/
  request data to roll back; keep it for audit/Phase 4. Production remains disabled because
  the shipping market/legal gates are unchanged. The test fixture can be discarded with the
  test process.
- **3A gate rollback:** disabling the market gate/directory data removes search/confirmation
  availability while preserving recorded requests/cards; assistant provider off removes the
  assistant path; legal scope unavailable blocks new confirmations. No deletion/rewrite of
  confirmed snapshots.
- **3B code rollback:** disable `call_packs.mode`/redeploy previous binary; 0006 is additive.
  **Keep purchases, lots, ledger, reservations and processed events** for reconciliation
  and audit; never delete them or reset the schema to hide a test purchase. Supported
  recovery after any test purchase is forward-fix/redeploy with the tables intact. No
  down migration; a development DB may be recreated only after confirming it is not a
  recorded test-evidence database.
- **Test-mode only:** rollback cannot create a live charge; no live mode exists. If test-mode
  price IDs are later replaced with live ones, that is a separate reviewed Phase 4 change
  with a new catalogue version and explicit live-mode gate; never mix test/live IDs.
- **Schema:** migrations 0005/0006 are additive and reviewed against the gap runner. Vendor/
  provider rollback must not undo payment/credit records; use support adjustments/refunds
  through the documented path.

---

## 11. Acceptance criteria

### 11.1 3A acceptance (PR merge criteria)

- Go/web tests and commands in §9 pass; existing Stage 1/2 public URLs, SSR pages,
  auth/session, owner scoping, noindex and legacy order behavior remain green. No payment/
  credit/call/scheduler code or 3B tables are added by 3A.
- Directory domain/store/import/validator/search/practice detail exist. A clearly
  synthetic, test-only fixture (no env selection, no production embed) powers the tests/UI;
  production search is fail-closed because the shipping market/gates/data are not enabled.
  No public directory/practice page, sitemap/JSON-LD entry or unverified practice data is
  exposed. Search is authenticated, deterministic, filtered/paginated, states availability
  is checked by calling, and hides unverified/synthetic records in production.
- Call-card drafts validate all contract fields (requester/patient, reason, preferences/
  exclusions/notes, UI locale, call language, target/max spend), store revision/owner, and
  are owner-scoped. Explicit confirmation on the stored revision requires a Firebase
  account, server-verified phone, authorization attestation and current call-consent
  snapshot; the test-only legal fixture supplies versions, shipping scope fails closed, and
  no legal text is invented. Confirmed cards are immutable; one request per card; a specific
  candidate snapshot or any-suitable policy is persisted; the appointment table/domain is a
  seam with no creation path. No Order, credit, schedule or call is created.
- Assistant port exists with a deterministic test fake and a provider-gated real adapter
  that reuses existing provider config; provider is off by default and startup refuses
  unapproved/misconfigured selection. Output is strictly validated, returns a proposal only,
  never persists/submits/selects a practice, blocks emergency/medical-advice proposals,
  rate-limits, handles unavailable/error states safely, and never logs free text. No live
  LLM calls in tests.
- No sensitive free text in logs/analytics/URLs/storage; new APIs are no-store/strict/size-
  bounded; new SPA screens are under `/app`, noindex, keyboard/axe/mobile/RTL/English-only
  reviewed; no new runtime dependency/framework. Fixture/auth/legal modules are test-only.
- Migration 0005 applies from Stage 2; exact applied set `{1,2,4,5}` (or the reviewed set
  including 3 if preserved work has landed, with no 3 created by this work); no version-3
  file touched. Documentation records contracts, gates, fixture isolation and no real data.

### 11.2 3B acceptance (PR merge criteria)

- Go/web tests and commands in §9 pass; 3A behavior and all Stage 1/2/legacy order/payment
  tests remain green. No call placement/scheduler/runner integration, appointments creation,
  subscription or live-payment code is added.
- Server catalogue remains the single pack-fact source (5/€3.99/1 month, 10/€6.99/3 months,
  20/€12.99/6 months); client contains no duplicated pack facts/price IDs. Real Stripe
  test-mode Products/Prices are created per §4.1/§9.6 and their non-secret IDs are server-
  only; shipping market/tax/pending gates stay fail-closed. Checkout is test-mode only,
  development-only, test-key-only, one-time, server-priced; no live mode/subscriptions/card
  data/charge API; production pack checkout disabled.
- Purchase + exactly one expiring per-purchase lot + append-only ledger + reservation
  logic are implemented; grant/reserve/consume/release/expire/refund/adjustment entries,
  earliest-expiring-first, market scoping, expiration from Stage 1 validity/provider paid
  time, expired unusable, reservation-before-expiry and release-after-expiry/refund rules
  are tested. Balances/lots/ledger/purchases are derived and owner-scoped; no client user ID.
- Signed, separate pack webhook is idempotent and grants exactly once; bad signatures are
  rejected; unknown/ignored events ack safely; amount/currency/payment-state mismatches
  never auto-grant; refunds/chargebacks/disputes/receipts/tax metadata are recorded;
  reconciliation CLI reports mismatches. No legacy `Order.MarkPaid` credit path; legacy
  order/webhook behavior remains separate and tested.
- Operator CLI implements admin/pilot grants, adjustments, inspection, expiry and credit
  lifecycle/reconciliation with explicit expiry/actor/reason/idempotency; no HTTP admin
  surface; audit records are append-only; no secrets/card/free text in output/logs.
- Purchase UI and balance/lots/expiry/ledger/purchase/receipt views work under `/app`,
  fetch pack facts from server, show test-mode banner when applicable, handle success/
  cancel/processing/disabled/failure/refund states without query-string grants, and remain
  accessible/noindex/English-reviewed with no sensitive data in URLs/storage/analytics.
- Migration 0006 applies after 0005; exact applied set `{1,2,4,5,6}` (or reviewed set with
  3); no version-3 file created/touched; tests assert exact sets. Test-mode evidence per
  §9.6 is either recorded or the Phase 2 exit remains explicitly blocked with the reason.
- Documentation records technical contracts, test-mode evidence, open tax/legal/consumer/
  provider gates and rollback; no live-payment or legal-signoff claim.

### 11.3 Phase 2 exit gate

The two increments’ merge acceptance is necessary but **not sufficient** for the Phase 2
exit. The phase exit is met only when:

1. 3A and 3B acceptance criteria are met and the delivered behavior is demonstrable.
2. **G2:** a reviewed, licensed/provenance-tracked real directory seed with verified phone/
   hours and a data-quality review exists; the market's directory gate is enabled for the
   intended market (production data-quality review done). Synthetic data is not production
   directory data.
3. **Legal/consent:** counsel has supplied/reviewed privacy/terms/call/transcript consent
   and the legal identity/retention/DPIA/provider package for the enabled market; shipping
   legal source is ready; legal call/transcript consent is versioned and accepted. Production
   auth is no longer intentionally blocked by missing legal documents.
4. **Payments/test mode:** real Stripe test-mode Product/Price setup is verified; a test
   purchase passes with signed webhook, exactly-once grant, expiring lot, visible balance/
   expiry, consume/reserve/release/expire/refund lifecycle evidence, tax/receipt/refund/
   chargeback recording as configured, and reconciliation evidence. Tax/consumer/refund/
   credit-expiry terms and any required Stripe Tax/receipt configuration have a decision/
   sign-off; live payments remain disabled until Phase 4.
5. **AI:** if the assistant is used with real health data for the exit, a provider is
   approved (D6) with data-protection sign-off and configured via the gate; otherwise the
   form path satisfies the flow and the assistant remains explicitly unavailable, not faked.
6. **Telephony/calls:** still out of Phase 2; no real clinic call/credit consumption is
   claimed. Phase 3 requires its own gates. Phone verification via the real provider must be
   available for a real user; fixtures do not substitute for that external provider gate.
7. Documentation/PROGRESS records what was actually verified, evidence, residual
   limitations and every open gate; no production/live-payment claim.

If any of 2–5 is open, Phase 2 is “code complete, exit blocked” with the specific reason;
this plan does not claim the exit.

### 11.4 Requirement traceability

| Requirement | Stage 3 status |
|---|---|
| WEB-6 directory search/any path | 3A domain/API/UI + synthetic fixture; real directory/G2 and public pages remain open/out of scope. |
| WEB-7 call card/form/assistant/confirm | 3A full draft/assistant-proposal/validation/explicit confirm/consent/phone; real AI provider stays gated/open. |
| API-2 markets/specialties/practices/hours/provenance | 3A model/import/search (synthetic test data only); G2 real data open. |
| API-3 call request/card/candidates/consents/owner | 3A confirmed request, candidate snapshot/policy, versioned consent, owner scoping; scheduling state in Phase 3. |
| API-5 appointment resource | 3A domain/table seam only; Phase 3 creates from confirmed call outcomes. |
| PAY-1 server/versioned/market-aware catalogue | Reuses Stage 1 catalogue; 3B adds server-side test price binding/checkout gate; no client facts. |
| PAY-2 one-time Checkout/webhooks/exactly-once | 3B separate test-mode Checkout/pack webhook/idempotency; no live/card data; test-mode evidence gate. |
| PAY-3 append-only credit lots/ledger/owner balance | 3B lots/ledger/reservations/balance/owner scoping; Phase 3 wires call lifecycle. |
| PAY-4 credit rules/earliest/expiry/any cap | 3B ledger rules/expiry/earliest/reservation-before-expiry/market scope/admin cap; call consume/release integration Phase 3, max spend stored in 3A. |
| PAY-5 tax/receipts/refunds/chargebacks/consumer terms | 3B technical recording/test-mode paths; final tax/refund/consumer terms and sign-off open. |
| PAY-6 reconciliation/reporting | 3B operator reconcile report; live/finance reconciliation and Phase 4 reporting open. |
| WEB-10 accessibility/RTL/mobile | New 3A/3B screens tested with axe/keyboard/synthetic RTL/mobile; no new locale. |
| OPS-3 rate limits/abuse | Assistant per-process limiter + auth/phone/body limits; distributed/ops controls open. |
| G0/G1/G2/G4, calls/transcripts/notifications/deletion | Not closed/not in this phase as specified. |

---

## 12. Not in this phase (explicit boundary)

- No call placement, scheduler/runner integration, telephony, per-practice hours scheduler,
  one-active-call, retries/caps, callback, live translated transcript, appointment creation
  from a call, credit reservation wired to a scheduled call, or credit consumption by a
  call.
- No real directory data, ingestion/scraping, licensed-source acquisition, data-quality
  sign-off, public directory/practice pages, specialty SEO pages, sitemap/JSON-LD additions
  or public search.
- No production payment/tax/invoice/receipt/refund/chargeback policy or setup, no live
  payments, no subscriptions/trials/coupons, no custom email/receipt delivery, no billing
  customer portal.
- No new real AI provider integration by default; no live LLM/ASR/telephony calls in tests
  or normal CI; no unapproved health-data provider.
- No real legal text/identity, privacy/terms/call/transcript consent authoring, DPIA/DPA,
  retention/deletion/export implementation, support/admin web console, audited support
  workflow, notifications, WhatsApp/Telegram, native apps, clinic portal, new markets/
  locales, or internal commercial analysis.
- No rewrite of the Go hexagon, existing call engine, Stage 1 public site, Stage 2 auth/
  account/consent behavior, legacy order flow, or its payment gate. No version-3 migration
  file is created or modified.
