# Directory and call cards (MVP Stage 3A)

**Status:** implemented on `feat/mvp-phase3a`, in review. This is code complete for the
3A increment only. No external gate is closed and no production launch, real directory,
legal consent, AI-provider health-data approval or phone-provider claim is made.

3A delivers the directory model/store/import/search, the call-card form/draft/assistant
proposal/validation/consent/phone-gated confirmation flow, the confirmed request and
candidate snapshot seam, and the appointment table/domain seam. It does **not** implement
3B payments, credits, Stripe checkout/webhooks, balance/ledger or an operator credits CLI.

## Data and migration

- Migration `0005_directory_call_cards.sql` is additive. Applied set after 3A is
  **`{1,2,4,5}`**. Version 3 is still absent and must remain absent (reserved work); no
  `0003_*` file is created or renamed. The migration/runner tests assert the exact set and
  keep the gap test proving a later synthetic 3 applies without re-running 4/5.
- Tables: `directory_specialties`, `directory_practices`, `directory_doctors`,
  `directory_import_runs`, `call_cards`, `call_requests`, `call_request_candidates`,
  `call_request_consents`, `appointments`. No rows are seeded by SQL.
- Cards/requests/candidates/consents are health data. They live only in the owner-scoped
  store; they are never in logs, analytics, URLs or browser storage. No retention/deletion
  policy is implemented here (Phase 4).
- `appointments` and `domain.Appointment` are a seam only. No 3A write path creates an
  appointment; Phase 3 owns tool-confirmed appointment creation/idempotency.

## Directory

- `internal/core/directory` owns the visibility rule: a known market must be `enabled`
  with `DirectoryVerified=true`, and a visible record must be `verified`, non-synthetic,
  have complete provenance and valid opening hours. Import validation is separate and
  rejects unverified/synthetic records, missing provenance/licence, bad phone/hours and
  duplicate records.
- `internal/adapters/directory/fixture` is the clearly synthetic test-only dataset. Every
  record is labelled `synthetic_fixture`/`IsSynthetic=true`, uses reserved dummy phone
  numbers and a `.invalid` source URL. It is imported only by tests and the test-only
  browser fixture; no environment setting selects it and `internal/app` never constructs
  it. Production `app.New` uses `AllowSynthetic=false`.
- `POST /api/v1/directory/search` is authenticated (account session, phone not required),
  body-only (search text is never in a URL or log), strict JSON, `no-store`, max 8 KiB,
  deterministic lexical order (`lower(name), id`), filtered and paginated with an opaque
  cursor. Results carry stated hours, provenance, supported call languages, specialty
  labels and the synthetic flag; there are no "open now"/availability fields.
- `cmd/insteadly-directory-import` is the operator-only reviewed import path. It reads a
  strict JSON batch, validates through the core validator, and upserts in one transaction
  using the configured local/Postgres storage. Importing never flips a market gate.
- There is no public directory, practice page, sitemap/JSON-LD addition or public search
  API. The only directory surface is the authenticated API and `/app/search`.
- **G2 directory remains open:** no real licensed directory data/provenance/phone/hours
  review exists. The shipping market stays disabled, so production search fails closed.

## Call cards and confirmation

- Card fields: target (`specific_practice` with spend 1 or `any_suitable` with spend
  `1..INSTEADLY_CALL_CARD_MAX_CREDIT_SPEND`), requester, patient (minimal fields only),
  reason, bounded preferences (days, same-day time windows, call language, exclusions,
  notes), reviewed UI locale and independent call language.
- Draft lifecycle: create → draft revision 1; update with `expected_revision` increments
  the revision (`409 card_changed` on mismatch); confirmed cards are immutable
  (`409 card_confirmed`); one request per card (`call_requests.card_id` unique).
- Confirmation is a separate explicit action on the stored revision. It revalidates the
  card, requires `reviewed` + `authorized_to_book` + the current call-consent document
  ids/versions, and is idempotent on retry. The server writes the authorization and legal
  snapshot rows; the client never supplies text, effective dates, status, revision,
  consent, owner or phone state.
- Call/transcript consent is a separate server-owned scope
  (`ports.CallConsentSource`). The shipping source is absent, so confirmation fails closed
  with `503 legal_unavailable` and requirements report `ready:false`. `adapters/legal/fake`
  supplies clearly named fixture versions only for tests/e2e. No legal text is invented.
- A confirmed specific-practice card freezes an immutable `Practice` candidate snapshot;
  an `any_suitable` card stores its policy (market, specialty, exclusions, max spend,
  call language) and no candidates. Phase 3 resolves concrete candidates.
- Confirmation creates **no Order, credit reservation, schedule, call or appointment**.
  The legacy `Order`/`Order.MarkPaid` path is untouched. Owner queries are session-scoped;
  cross-user reads are `404`.

## Assistant

- `ports.IntakeAssistant` is provider-agnostic. The deterministic
  `adapters/intake/fake` is test-only. The real `adapters/intake/llm` reuses the existing
  `openai`/`deepseek` API key, base URL and dialogue model; it is constructed only when
  `INSTEADLY_INTAKE_ASSISTANT_PROVIDER` selects that provider **and**
  `INSTEADLY_INTAKE_ASSISTANT_HEALTH_DATA_APPROVED=true` and the existing key is present.
  The default is `off`; tests use loopback fake providers only. No live LLM calls.
- The output is a proposal only: strict allowlisted JSON, unknown fields rejected, no
  practice ids, no specific-practice selection, no server fields. Malformed/oversized
  output is `502 assistant_invalid_response` and discarded without a partial merge. The
  assistant never persists, confirms or submits; the UI applies suggestions field-by-field.
- Safety is a deterministic guardrail (emergency/medical-advice phrases plus provider
  flags), not triage. Blocked responses contain no usable suggestions. The form remains
  available when the provider is off/unavailable/rate-limited. Per-user, per-process
  limits (default 30/hour), a process-wide in-flight cap (default 4 concurrent provider
  calls; excess requests get `429 rate_limited` immediately rather than queuing/hanging)
  and a timeout (default 20s) apply; the limiters reset on restart and are not a
  distributed OPS-3 control.
- No free-text/card/provider body/token is logged. The real adapter's errors are sanitised.

## Configuration (3A)

| Env | Default | Contract |
|---|---|---|
| `INSTEADLY_INTAKE_ASSISTANT_PROVIDER` | `off` | `off`/`openai`/`deepseek`; a real provider needs approval + existing key, else startup fails. |
| `INSTEADLY_INTAKE_ASSISTANT_HEALTH_DATA_APPROVED` | `false` | Explicit health-data approval gate; never implied by the provider config. |
| `INSTEADLY_INTAKE_ASSISTANT_RATE_LIMIT_PER_HOUR` | `30` | Positive per-user, per-process limit; `429 rate_limited` is a safe state. |
| `INSTEADLY_INTAKE_ASSISTANT_MAX_CONCURRENT` | `4` | Positive process-wide in-flight cap; a call at the cap returns `429 rate_limited` immediately (no queue/hang). |
| `INSTEADLY_INTAKE_ASSISTANT_TIMEOUT` | `20s` | Provider timeout; failures are safe `assistant_unavailable`, no automatic retry. |
| `INSTEADLY_CALL_CARD_MAX_CREDIT_SPEND` | `1` | Hard cap for any-suitable max spend; specific practice always uses 1. |

Directory enablement is not a new env switch: it remains the catalogue market's
`enabled` + `directory_verified` gate plus reviewed imported data.

## Open gates (none closed)

- **G2 directory:** licensed source, provenance/phone/hours review, real seed and market
  gate enablement. Synthetic fixture is test-only.
- **G1 legal/call consent:** privacy/terms/cookie/imprint, call/transcript consent text,
  DPIA/DPA, retention/deletion, emergency/medical/availability wording. Shipping call
  consent scope stays unavailable; production auth/confirmation remains blocked.
- **AI D6:** no provider approved for health data; assistant stays off until explicit
  approval + existing approved configuration.
- **Phone/Firebase providers:** server-verified phone enforcement exists, but the real
  provider/verification flow remains open. Browser tests use a test-only seeded session.
- **Production auth/deployment/OPS-3:** Firebase providers and production auth remain
  intentionally blocked by missing legal/provider setup; distributed rate limits and
  deployment/secrets remain open. New resources are Firebase-account-only.
- **Support/admin and retention:** out of scope (Phase 4).

## Verification and rollback

Commands (from `/Users/q/Insteadly-mvp`):

```bash
make verify
go test -race -count=1 ./internal/core/catalogue/... ./internal/core/validity/... \
  ./internal/core/directory/... ./internal/core/callcard/... ./internal/core/intake/... \
  ./internal/core/config/... ./internal/httpapi/... ./internal/app/... \
  ./internal/adapters/storage/local/... ./internal/adapters/directory/... \
  ./internal/adapters/legal/... ./internal/adapters/intake/...
make test-postgres
cd web && npm ci && npm test && npm run typecheck && npm run build
cd .. && make web-e2e
```

The no-env suite uses only loopback/test-only fixtures; no live provider/credential,
Stripe, Firebase, telephony, real clinic data or real health data is used.

Rollback: revert 3A code/deploy the previous binary; migration 0005 is additive and old
binaries ignore its tables. Do not drop card/request/appointment records to roll back;
keep them for audit/Phase 4. Disabling the market gate, removing the assistant provider or
making the call-consent scope unavailable removes the corresponding feature while
preserving recorded requests/cards.

## Stage 4A request scheduling fields and appointments

`call_requests` now carries `locale`, six-state `status`, safe `outcome`, scheduling
`next_attempt_at`/`attempt_count`/`blocked_reason`, request lease fields, and owner-cancel
fields. `call_request_candidates` carries deterministic `position` and `attempt_count`;
`call_attempts` stores one durable attempt per dial, its public dial-practice snapshot and
connection/outcome evidence. The owner APIs return additive projections only; leases,
reservations, raw model detail, captured health fields and runner errors stay internal.
`GET /api/v1/appointments*` exposes owner appointment read models. No appointment write
route exists; only a validated tool-confirmed `booked` outcome creates the single
appointment. The stage remains fixture-only for directory/legal/call execution; no
production availability or "open now" claim is added.
