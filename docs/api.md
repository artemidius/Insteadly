# HTTP API

Base URL in development: `http://127.0.0.1:8080`. All bodies are JSON
(`Content-Type: application/json; charset=utf-8`). Field names are `snake_case`;
timestamps are RFC 3339.

## Conventions

- Every response carries `X-Request-Id`. Send your own to correlate logs; otherwise one
  is generated.
- Success responses return the resource directly (no wrapper).
- Errors use one envelope:

  ```json
  {"error": {"code": "bad_request", "message": "field \"clinic.name\" is required"}}
  ```

  | HTTP | `code` | Meaning |
  |---|---|---|
  | 400 | `bad_request` | malformed JSON, unknown field, validation failure |
  | 404 | `not_found` | no such order (malformed IDs count as missing) |
  | 405 | — | wrong method (stdlib ServeMux default body) |
  | 401 | `unauthorized` | missing/expired session, bad login, or a missing/invalid API key |
  | 404 | `not_found` | no such order, or an order owned by another user (deliberately identical) |
  | 409 | `conflict` / `already_scheduled` | email already registered, order ID already exists, or the order cannot be scheduled again |
  | 413 | `payload_too_large` | request body over the route limit (1 MiB orders, 64 KiB webhooks) |
  | 501 | `not_implemented` | auth is off / payments are not configured |
  | 500 | `internal` | unexpected failure (details only in logs) |

## `GET /healthz`

Liveness plus the wired providers. Never contains secrets.

```json
{
  "status": "ok",
  "version": "dev",
  "uptime_seconds": 12,
  "providers": {
    "telephony": "stub", "stt": "stub", "tts": "stub",
    "dialogue": "stub", "storage": "local",
    "auth": "off", "payments": "stub"
  }
}
```

## Public catalogue and markets (MVP Stage 1)

These read-only endpoints need no authentication, accept `GET`/`HEAD`, and return
`Cache-Control: no-store`. They never expose `stripe_price_id`, market gates, legal
document versions, directory source, data region or payment configuration. Errors use the
same envelope; a supplied market that is unknown or not enabled is `404`.

### `GET /api/v1/public/catalogue`

Optional query `market={market-id}` (no market = the market-agnostic default). Only active,
enabled offers are returned. `tax_treatment` is `pending_review` in the Stage 1 seed; the
SSR pricing page suppresses tax wording while it is pending. `market` is `null` without a
query. There is no purchase/checkout endpoint in this stage.

```json
{
  "catalogue_version": "2026-12-18.1",
  "market": null,
  "packs": [
    {
      "offer_id": "calls-5",
      "credits": 5,
      "price": { "amount_minor": 399, "currency": "EUR" },
      "validity_months": 1,
      "tax_treatment": "pending_review",
      "version": "2026-12-18.1",
      "effective_from": "2026-12-18T00:00:00Z",
      "effective_until": null
    }
  ]
}
```

The seed has `calls-5`/5 credits/€3.99/1 month, `calls-10`/10/€6.99/3 months and
`calls-20`/20/€12.99/6 months, all in EUR with the tax treatment above. An empty active set
returns `"packs": []`, never an invented price.

### `GET /api/v1/public/markets`

Lists the public market projection; disabled candidate markets stay listed with
`available:false`. `available` means enabled with every market gate true. During the
Stage 7F temporary checkout-only launch `at-vienna` additionally reports
`checkout_available:true` while `available` stays `false`; no other market can use that
exception.

```json
{
  "markets": [
    {
      "id": "at-vienna", "country_code": "AT", "city": "Vienna", "city_slug": "vienna",
      "timezone": "Europe/Vienna", "phone_country_code": "+43", "currency": "EUR",
      "call_languages": [], "available": false,
      "checkout_available": true
    }
  ]
}
```

The Stage 1 seed contains only this disabled candidate; ordering is unavailable.

## Authentication (C6)

User auth is **opt-in**. With the default `INSTEADLY_AUTH_MODE=off`, every order route
behaves exactly as in C5 (unauthenticated, `user_id` empty) and the auth/checkout routes
return `501 not_implemented`. `INSTEADLY_AUTH_MODE=cookie` is the legacy development/test
password path. `INSTEADLY_AUTH_MODE=firebase` adds the Stage 2 identity/account surface
below; production refuses `off` and `cookie`.

| Method/Path | Auth | Request | Response |
|---|---|---|---|
| `POST /api/v1/auth/register` | none | `{"email","password"}` | `201 {"user":{…}}` + `Set-Cookie` |
| `POST /api/v1/auth/login` | none | `{"email","password"}` | `200 {"user":{…}}` + `Set-Cookie` |
| `POST /api/v1/auth/logout` | session | — | `204` + cleared cookie + revoked session |
| `GET /api/v1/auth/me` | session | — | `200 {"user":{…}}` |

- Registration normalizes the email to lowercase and requires an `@`-shaped address and a
  password of 8–72 bytes. All violations are reported in one `400 bad_request`. A taken
  email is `409 conflict`.
- Login failures (unknown email and wrong password alike) are the same
  `401 unauthorized {"error":{"code":"unauthorized","message":"invalid email or password"}}`
  so the endpoint is not an account-existence oracle.
- Sessions are opaque 256-bit tokens. Only `sha256(token)` is stored server-side; the raw
  token is an `HttpOnly`, `SameSite=Lax` cookie (`INSTEADLY_AUTH_COOKIE_NAME`, default
  `insteadly_session`). `Secure` is set iff `INSTEADLY_HTTP_PUBLIC_URL` is `https://`.
  The cookie lifetime is `INSTEADLY_AUTH_SESSION_TTL` (default `24h`).
- In `cookie` mode, `POST /api/v1/orders` sets `user_id` from the session, and
  `GET /orders`, `GET /orders/{id}`, `GET /orders/{id}/events`, and checkout routes are
  scoped to that user. Another user's order answers `404` (never `403`), so order IDs are
  not leaked. `user_id`, `paid_at`, and `payment_reference` are server-assigned and rejected
  in the create body.
- `POST /api/v1/orders/{id}/call` is **unchanged**: it is the `INSTEADLY_API_KEY`-gated
  dev/ops eligibility endpoint, not the user payment path.

```bash
curl -s -c /tmp/insteadly-cookies -X POST http://127.0.0.1:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"you@example.test","password":"correct horse battery"}'
curl -s -b /tmp/insteadly-cookies http://127.0.0.1:8080/api/v1/auth/me
```

Local-storage sessions are in memory, so restarting a `local`-storage process logs everyone
out. The Postgres store keeps users and sessions durable.

## Identity, account and consent (MVP Stage 2)

The full identity/legal/deletion contract, env matrix and fail-closed gates are in
[identity.md](identity.md). The new surface is:

| Method/path | Auth | Request/result |
|---|---|---|
| `GET /api/v1/public/client-config` | none | Runtime locales/auth methods/Firebase public config/legal versions/analytics plus presence-only account operations (`operations.account_export`, `account_deletion`, `support_intake`) used to render unavailable states instead of dead controls; `no-store`; no credentials or user data. `account_deletion` advertises the Stage 2 provider-first deletion request when Firebase identity is configured and is independent of the retention approval gate; `account_export` advertises the gated privacy service. |
| `POST /api/v1/auth/firebase/exchange` | ID token in JSON body | `{"id_token","accepted_legal":[…]}`, `200 {"user","created"}` plus the existing `Set-Cookie`; errors `400/401/409/503`. |
| `POST /api/v1/account/identity-sync` | `requireAccountSession` | `{"id_token"}`; `200 {"user"}`; never creates a user or changes the session. |
| `GET /api/v1/account/consents` | `requireAccountSession` | `{"ready","current","accepted","up_to_date"}`; `503 legal_unavailable` if the reviewed source is unavailable. |
| `POST /api/v1/account/legal-acceptances` | `requireAccountSession` | `{"accepted_legal":[…]}`, current-version validation, append-only record; returns the consents object. |
| `POST /api/v1/account/deletion-requests` | `requireAccountSession` + fresh token | `{"confirm":true,"id_token"}`; deletes the provider identity, revokes all sessions and returns `202 {"deletion":{"status":"requested"}}`. |

The four `/api/v1/account/*` routes use the dedicated fail-closed `requireAccountSession`:
`off` → `501`, legacy `cookie` → `404`, firebase without a session → `401`, missing
`app.Identity` → `501`; the handler and store are not reached on any failure. Auth/account
responses are `no-store`. The existing `/auth/me`, `/auth/logout`, orders and checkout routes
remain mode-aware; order ownership uses the session user. In firebase mode `app.Auth` is nil,
no password hasher is built and `/auth/register`/`/auth/login` answer `404 not_found`.
`/auth/me` and exchange return `email_verified`, optional `phone_number` and
`phone_verified`; password hashes, Firebase UID, auth source and status are never emitted.
The ID token is accepted only in the POST body, never in a URL; all new bodies are strict
JSON with the existing 16 KiB cap and no CORS.

`requireVerifiedPhone` is the tested seam for later phone-protected routes
(`403 phone_verification_required`). No Stage 2 call-request route is added. `off`-mode order
passthrough and unchanged Stage 1 public-site URLs remain.

## MVP Stage 6C — app shell and isolated test phone marker (removed in Stage 7B)

The customer SPA is Firebase-only (email/password, Google, and Apple when the provider is
usable), with the shared `ds-*` auth layout and app shell. The legacy cookie login/register
and order UI were removed from the SPA; `/api/v1/auth/register`, `/api/v1/auth/login`, the
order API and cookie-mode server behavior remain for compatibility/tooling. Password
sign-up sends Firebase's verification email; forgot-password uses
`sendPasswordResetEmail` with a same-origin continue URL and a generic success response.

The isolated Stage 6C test-phone fallback was removed in Stage 7B PR 1: the
`test_phone_fallback` client field, the `phone_test_verified` user field,
`POST /api/v1/account/test-phone-verification`, the "Test mode — no SMS is sent" panel and
the local/Postgres `test_phone_verified_at` marker no longer exist. The endpoint answers
`404 not_found` in every mode. Postgres migration `0013_drop_test_phone_verification.sql`
clears test-only phone numbers that never had provider verification and drops the 0012
marker column. The historical 6C record remains in
[docs/evidence/phase6c/README.md](evidence/phase6c/README.md).

## Checkout and payments (C6)

`POST /api/v1/orders/{id}/checkout` (session, owner) starts a payment and returns
`{"redirect_url": "…"}`. The SPA navigates to that URL.

- `payments.provider=stub` (the default): the redirect points at
  `/api/v1/orders/{id}/checkout/simulate`, an authenticated `GET` that drives the same
  `Order.MarkPaid` seam a real webhook uses and answers `303` to
  `/dashboard?order=<id>`. No external payment happens.
- `payments.provider=stripe`: the redirect is a Stripe Checkout Session URL
  (`success_url=<public_url>/dashboard?order=<id>`,
  `cancel_url=<public_url>/orders`). Stripe returns the payer to the dashboard.

```bash
curl -s -b /tmp/insteadly-cookies -X POST \
  http://127.0.0.1:8080/api/v1/orders/<id>/checkout
# {"redirect_url":"/api/v1/orders/<id>/checkout/simulate"}
curl -s -b /tmp/insteadly-cookies -L \
  http://127.0.0.1:8080/api/v1/orders/<id>/checkout/simulate
```

### `POST /webhooks/payments/stripe`

Mounted only when `INSTEADLY_PAYMENTS_PROVIDER=stripe`. Stripe posts the raw JSON body and
a `Stripe-Signature` header. The handler verifies the HMAC signature
(`INSTEADLY_STRIPE_WEBHOOK_SECRET`), maps `checkout.session.completed` to
`domain.PaymentEvent{OrderID, Paid:true, Reference:<session id>}`, and marks the owned order
paid (`Order.MarkPaid`).

- Bad/missing signature → `400 bad_request` (never processed, never a 5xx that Stripe would
  retry).
- A valid event for an unknown order is acknowledged with `200` and logged.
- Duplicates are safe: `MarkPaid` only acts on `created`, and `orders.payment_reference`
  has a partial unique index. A replayed `checkout.session.completed` is a no-op.
- API-version mismatches are tolerated on purpose
  (`ConstructEventWithOptions{...IgnoreAPIVersionMismatch: true}`), so a Stripe account on a
  different account API version does not brick the webhook.

The only production `created → paid` writer is this payment bridge (or the stub simulate
path); the C5 scheduler still lists `paid` orders and `Runner.Run` remains the only dial
path.

## `POST /api/v1/orders`

Creates an order in status `created`. The server assigns `id`, `created_at`,
`updated_at`, and forces the initial status.

Request fields (unknown fields are rejected):

```json
{
  "clinic": {"name": "Praxis Test", "phone": "+431234567"},
  "patient": {
    "full_name": "Max Mustermann",
    "phone": "+436641234567",
    "birth_date": "1985-04-12",
    "insurance_number": "AT-1234",
    "reason": "Kontrolle",
    "preferred_slots": [
      {"start": "2026-11-20T09:00:00Z", "end": "2026-11-20T10:00:00Z"}
    ]
  },
  "recording": {"recording": true, "transcript": true, "audio": false}
}
```

Rules:

- `clinic.name`, `clinic.phone`, `patient.full_name` are required (non-blank).
- `patient.birth_date`, when present, must match `YYYY-MM-DD`.
- every `preferred_slots` entry must have `start` before `end`.
- `id` must be empty; `status` must be empty or `"created"` — the API cannot mint paid
  orders. `user_id`, `paid_at`, and `payment_reference` are server-assigned and rejected
  when present. All violations are reported in one 400.

Response: `201 Created`, `Location: /api/v1/orders/<id>`, and the stored order:

```json
{
  "id": "ad354a4459ffdff6870e77e85bd04ac0",
  "status": "created",
  "clinic": {"name": "Praxis Test", "phone": "+431234567"},
  "patient": {"full_name": "Max Mustermann", "phone": "+436641234567",
              "birth_date": "1985-04-12", "insurance_number": "AT-1234",
              "reason": "Kontrolle", "preferred_slots": [...]},
  "outcome": null,
  "recording": {...},
  "created_at": "2026-11-16T23:40:22.109274+01:00",
  "updated_at": "2026-11-16T23:40:22.109274+01:00",
  "attempts": 0
}
```

C6 adds ownership/payment fields, omitted when empty: `user_id` (cookie-auth owner),
`paid_at`, and `payment_reference` (the provider's opaque payment id).

C5 adds the scheduler fields, omitted when empty:

- `next_attempt_at`: when the next dial is due (scheduled orders; absent means due now).
- `attempt_history`: append-only prior attempts (`number`, `outcome`, `started_at`,
  `ended_at`), written when the scheduler requeues a callback or retryable failure.

## `GET /api/v1/orders`

Returns orders, newest first by `created_at`; an empty store returns `[]` (never `null`).
With `auth.mode=cookie` the list contains only the session user's orders. With
`auth.mode=off` it returns every stored order (the C5 behavior).

## `GET /api/v1/orders/{id}`

Returns one order or `404 not_found`. `{id}` is the 32-lowercase-hex identifier
generated at creation. With `auth.mode=cookie`, another user's order is also
`404 not_found` (ownership is not distinguishable from existence).

```bash
curl -s http://127.0.0.1:8080/api/v1/orders/ad354a4459ffdff6870e77e85bd04ac0 | jq .status
# "created"
```

## `POST /api/v1/orders/{id}/call`

**Makes an order eligible to dial now** — it does not dial synchronously. When
`INSTEADLY_API_KEY` is set, send `Authorization: Bearer <key>`; an empty key disables auth
for development. The call drives `created → paid → scheduled`
(`next_attempt_at = now`) and returns `202 Accepted`; the scheduler claims and runs it on
its next tick.

- Optional `Idempotency-Key` header (≤ 128 chars). Reusing the key for the same order
  returns the stored order with `200` and does not schedule again. The cache is in-process
  with `INSTEADLY_API_IDEMPOTENCY_TTL` (default 10m); it is not durable (C6).
- `404 not_found` if the order does not exist.
- `409 already_scheduled` if it is already paid/scheduled; `409 conflict` for any other
  status (dialing/ringing/in_call/finished).
- `401 unauthorized` for a missing/wrong key when auth is configured.

```bash
curl -s -X POST http://127.0.0.1:8080/api/v1/orders/<id>/call \
  -H 'Authorization: Bearer <key>' -H 'Idempotency-Key: request-1'
```

## `GET /api/v1/orders/{id}/events` (SSE)

A `text/event-stream` for one order. The first `event: order` frame is a full order
snapshot; subsequent frames are order-status events:

```json
{"order_id":"…","status":"scheduled","outcome":null,"attempts":1,"at":"2026-11-17T20:00:00+01:00"}
```

`retry: 3000` is sent once so clients reconnect after 3 s. A `: ping` comment is sent every
15 s. `Last-Event-ID` is accepted but ignored: every (re)connect re-snapshots, so no replay
buffer exists. If a slow client overflows its buffer, the stream ends with
`event: error` / `{"code":"overrun"}` and the client reconnects/re-snapshots. With
`auth.mode=off` the stream is unauthenticated; with `cookie` it requires the session cookie
and returns `404` for another user's order.

```bash
curl -N -b /tmp/insteadly-cookies http://127.0.0.1:8080/api/v1/orders/<id>/events
```

## Telephony webhooks (Twilio)

These routes are **not** part of the JSON API. They exist only when
`INSTEADLY_TELEPHONY_PROVIDER=twilio` and are called by Twilio with
`application/x-www-form-urlencoded` bodies. Status callbacks carry and require
`X-Twilio-Signature`; the TwiML fetch is not signed by Twilio and is instead guarded by
the unguessable call ID plus matching `AccountSid`/`CallSid` form fields. Form bodies over
64 KiB get `413`.

| Method | Path | Response |
|---|---|---|
| `POST` | `/webhooks/telephony/twilio/voice/{callID}` | `200 text/xml` — `<Connect><Stream>` TwiML, or `<Hangup>` for a finished call |
| `POST` | `/webhooks/telephony/twilio/status/{callID}` | `200` empty — call progress callback (`CallStatus`) |
| `POST` | `/webhooks/telephony/twilio/stream-status/{callID}` | `200` empty — stream lifecycle diagnostics |
| `GET` | `/webhooks/telephony/twilio/stream/{callID}` | `101` WebSocket — Media Streams audio |

`{callID}` is the adapter's 32-hex call identifier, not an order ID. These endpoints are
mounted by the same `http.Server` as the JSON API; see [twilio.md](twilio.md) for the
public-URL/tunnel setup and signature troubleshooting.

## MVP Stage 3A — directory, call cards and requests

All Stage 3A routes are same-origin JSON, return `Cache-Control: no-store`, reject unknown
fields and require `Content-Type: application/json` for mutations. Bodies are bounded per
route. Errors use the same envelope; card-field errors name fields only and never echo
values. New resources are owner-scoped and answer `404` for another user's resource.
Auth mode matrix: `off` → `501`, legacy `cookie` → `404`, `firebase` without a session →
`401`; missing identity service → `501`. Call-card, assistant and request routes also
require the server-verified phone (`403 phone_verification_required`). Directory search
requires an account but not a phone. No public directory route or public search API exists.

| Method / path | Auth | Body / response |
|---|---|---|
| `POST /api/v1/directory/search` | account | Body `{market_id, query?, specialty_code?, city?, district?, limit?, cursor?}` (max 8 KiB); `200 {market_id, practices[], specialties[], next_cursor}`, `404 market_unavailable`, `503 directory_unavailable`. Query text is never in a URL/log. |
| `GET /api/v1/directory/practices/{id}` | account | `200` practice projection; unknown/invisible/unverified → `404 not_found`. |
| `GET /api/v1/call-cards/requirements?locale=` | account + verified phone | `200 {legal:{ready, required:[…]}, max_credit_spend_cap, locales}`. Unavailable shipping call consent returns `ready:false` and an empty `required`. |
| `POST /api/v1/call-cards` | account + verified phone | Body card fields (no server fields), max 32 KiB; `201` draft card with `revision`. |
| `GET /api/v1/call-cards` | account + verified phone | `200` owner cards, newest first. |
| `GET /api/v1/call-cards/{id}` | account + verified phone | `200` owner card; cross-user `404`. |
| `PUT /api/v1/call-cards/{id}` | account + verified phone | Full draft + `expected_revision`; `200` updated card; `409 card_changed` / `card_confirmed`. |
| `POST /api/v1/call-cards/{id}/confirm` | account + verified phone | Body `{expected_revision, reviewed:true, authorized_to_book:true, accepted_consent:[{document_id, version}]}`; `200 {call_request, call_card}`; `409 card_changed`/`consent_required`, `503 legal_unavailable`; idempotent. |
| `POST /api/v1/intake/assistant/drafts` | account + verified phone | Body `{locale, market_id, message, draft}` (max 16 KiB); `200 {draft, follow_up_questions, safety}`; `429 rate_limited` (hourly per-user limit or process-wide in-flight cap), `503 assistant_unavailable`, `502 assistant_invalid_response`. Never persists or submits. |
| `GET /api/v1/call-requests` | account + verified phone | `200` owner confirmed requests (status/policy/candidates), newest first. |
| `GET /api/v1/call-requests/{id}` | account + verified phone | `200` owner request/candidate snapshot; cross-user `404`. |

Success resources are returned directly (matching the API convention), except the
documented envelopes for search, requirements, assistant and confirmation. Call-card
responses include only the fields described in `docs/directory-and-call-cards.md`; client
user IDs, phone state, status, revision, consent, authorization and confirmation time are
server-owned. Directory results include stated opening hours, provenance, supported call
languages and specialty labels, never an availability/"open now" claim. The UI states that
availability is confirmed by calling and labels synthetic test data.

No Stage 3A route creates an Order, payment, credit, schedule, call or appointment. The
existing public catalogue/markets, auth/account/orders/webhooks and `/en/...` routes keep
their contracts. See [directory-and-call-cards.md](directory-and-call-cards.md).

**Stage 7F temporary checkout-only scope:** when the production owner launch
authorization is active, every Stage 3A route above (and the call-request/appointment/
transcript routes, the call-specific support reads and `POST /api/v1/orders/{id}/call`)
is replaced by an explicit JSON `404` before session/phone middleware. Calls, scheduler,
transcript capture, call providers, intake/translator providers and GA4 are refused at
startup. The public market table/API keeps `available:false` for `at-vienna`.


## MVP Stage 3B — call packs, purchases and credits

All Stage 3B routes are owner-scoped, same-origin JSON with `Cache-Control: no-store`;
mutations require `Content-Type: application/json` and reject unknown fields. Auth mode
matrix: `off` → `501`, legacy `cookie` → `404`, Firebase without a session → `401`.
Missing credits service → `503 payments_unavailable`. Checkout requires the
server-verified phone (`403 phone_verification_required`), except in the Stage 7F
temporary checkout-only launch where the account session is sufficient. Cross-user or
unknown owner resources are `404`. Pack facts and prices come from the server catalogue;
Stripe Price IDs, internal gates, actor/reason audit fields and Stripe
session/payment-intent IDs are never exposed.

| Method / path | Auth | Body / response |
|---|---|---|
| `GET /api/v1/credits/packs?market_id=` | account | `200 {packs:[{offer_id, credits, price_minor, currency, validity_months, tax_treatment, version}], test_mode (test mode only), checkout_available, tax_display (approved live text only), pre_call_notice (owner-approved temporary notice only)}`; `404 market_unavailable`; `503 payments_unavailable` when pack mode is disabled or a temporary launch lacks the notice. |
| `POST /api/v1/credits/checkout` | account + verified phone (account only in the Stage 7F temporary scope) | Body `{offer_id, market_id, idempotency_key}` (max 8 KiB); `200 {redirect_url, purchase_id}`; `409 not_purchasable` / `idempotency_conflict`; `503 payments_unavailable`. Server snapshots the offer and price; no client amount/currency/price/session is accepted. |
| `GET /api/v1/credits/balance` | account | `200 {available, reserved, held, withdrawals_available, lots:[{id, purchase_id?, source, offer_id?, offer_version?, market_id, market_timezone, credits_granted, available, reserved, held, expires_at, state, created_at}]}`. `held` are unused credits held by an active withdrawal request; `withdrawals_available` is true only when the server legal gate is open. Expired/refunded lots show zero available. |
| `GET /api/v1/credits/ledger?limit=&cursor=` | account | `200 {entries:[{id, lot_id, purchase_id?, reservation_id?, request_id?, call_id?, kind, credits, created_at}], next_cursor}`; newest first, paginated, no actor/reason audit fields. |
| `GET /api/v1/credits/purchases` | account | `200` owner purchases newest first: status, pack snapshot, amounts/tax, refunded amount, timestamps, provider receipt/invoice URLs; no Stripe secrets/session/price IDs or card data. Mode-scoped to the active pack mode. |
| `GET /api/v1/credits/purchases/{id}` | account | `200` owner purchase status/amounts/receipt reference; cross-user `404`. |
| `GET /api/v1/credits/withdrawal-requests` | account + open withdrawal legal gate | Mounted only when the consumer withdrawal legal gate is open (the final approval gate or the Stage 7F temporary launch-authorization coverage matching the temporary published policy/terms). `200` the caller's own receipts newest first: `{id, receipt_reference, purchase_id, status, source, currency, policy_version, terms_version, calculation_version, granted_credits, unused_credits, consumed_credits, expired_credits, captured_gross_minor, prior_refunded_minor, refund_amount_minor, requested_at, approved_at?, closed_at?, provider_refund_status?}`. `provider_refund_status` is the latest local provider refund row (`pending`/`succeeded`/`failed`/`canceled`); provider refund ids/amounts stay internal. Cross-user requests are never returned. Gate closed/unmounted → JSON `404`. |
| `POST /api/v1/credits/purchases/{id}/withdrawal-requests` | account + open withdrawal legal gate + fresh Firebase reauth | Body `{idempotency_key, id_token}` (strict, max 8 KiB); no amount/credit/Stripe/user fields accepted. The purchase is looked up by session user and purchase id (cross-user `404`). Creates the durable request/receipt and credit hold; `201` new or `200` same receipt for a duplicate key. Missing/stale reauth `401 reauth_required`; conflicting active request `409 withdrawal_conflict`; blocked purchase/reservation `409 withdrawal_blocked`. No provider refund is created or executed by these routes. |
| `POST /webhooks/payments/stripe/credits` | Stripe signature | Mounted only when `call_packs.mode=test` or `live`; matching mode-specific pack webhook secret, required matching event/object `livemode`, and max 64 KiB. Bad signature/wrong mode `400`; unknown/ignored events acknowledged; valid signed events handled per the pack contract (including `refund.created`/`refund.updated`/`refund.failed` for the withdrawal refund rows and idempotent credit cancellation). Never touches the legacy order payment path. |

Reservations/consumption/release are **not** user HTTP endpoints in 3B. There is no
`Order` credit conversion or order-credit endpoint. The legacy order checkout, stub and
`/webhooks/payments/stripe` contracts and tests are unchanged. See
[credits.md](credits.md).

## MVP Stage 4A — call-request scheduling, cancellation and appointments

All Stage 4A routes use the same owner account session and server-verified-phone middleware
and are `Cache-Control: no-store`. Auth matrix remains `off` → `501`, legacy `cookie` →
`404`, Firebase without a session → `401`; unverified phone → `403`; missing service →
`503`; cross-user/unknown → `404`. No route accepts a client user ID, actor, abort source,
call ID, outcome, status or credit reservation. No live telephony/LLM/provider is contacted
by the normal suite.

| Method / path | Auth | Contract |
|---|---|---|
| `GET /api/v1/call-requests` | account + verified phone | `200` owner request projections newest first, including `locale`, six-state `status`, safe outcome summary (`kind`, `fail_reason`, `callback_at`, safe `abort_source`), `next_attempt_at`, `attempt_count`, `blocked_reason`, cancel times/actor, candidates with position/attempt count, call summaries and appointment summary. No transcript. |
| `GET /api/v1/call-requests/{id}` | account + verified phone | `200` one owner projection with `calls[]` (id, candidate/practice, attempt number, attempt status, safe outcome, connected, times, public dial-practice snapshot) and `appointment` when booked. Lease, finalization state, reservation, captured health fields, runner error and raw model detail are never returned. |
| `POST /api/v1/call-requests/{id}/cancel` | account + verified phone | Strict body `{}`; no client actor/source. Pre-dial `confirmed`/`needs_credits`/`scheduled` → `200 cancelled` (`cancelled_at`, `cancelled_by=owner`), any pre-dial attempt cancelled and reservation released, no call/charge. `calling` → `202` with durable `cancel_requested_at`; a local active attempt is cancelled with trusted `consumer` cause; final status arrives via SSE as `completed/aborted` and consumes only if connected. Repeated pre-dial/calling cancel is idempotent (`200`/`202`); completed → `409 already_completed`. Cross-user/unknown → `404`. |
| `GET /api/v1/call-requests/{id}/events` | account + verified phone | Owner status SSE. First `event: request` is a full owner projection; subsequent `event: request` frames follow changes; `retry: 3000` and `: ping` every 15s. Reconnect always re-snapshots; no replay; slow subscriber ends with `event: error` `{"code":"overrun"}`. Never carries transcript text. |
| `GET /api/v1/appointments` | account + verified phone | `200` owner appointments newest first: id, request/candidate/practice IDs, practice name snapshot, doctor name, starts/ends, timezone, confirmation reference, source call, status, timestamps. Cross-user data excluded. |
| `GET /api/v1/appointments/{id}` | account + verified phone | `200` one owner appointment; cross-user/unknown → `404`. No appointment create/update/cancel HTTP route. |

Scheduling and credit use are server-owned: the scheduler reserves exactly one credit per
attempt before the attempt becomes runnable and consumes/releases through the Stage 3B
ledger only. One credit is consumed per connected call. Connected trusted
`consumer`/`far_end`/`agent` aborts consume; connected unknown/empty and trusted
`system`/`operator`/`runner_shutdown`/`kill_switch` aborts and pre-connect/system failures
release. There is no free connected consumer-abort default. `callback_needed` is terminal;
no automatic callback is placed. Appointments are written only from a validated
tool-confirmed `booked` outcome. The normal suite uses fake telephony/loopback fixtures;
no real-phone, G3a/b/c, provider or legal gate is closed. See
[docs/plans/mvp-phase4.md](plans/mvp-phase4.md).

## MVP Stage 4B — owner-only live translated transcript

All Stage 4B routes require the same owner account session and server-verified phone as
Stage 4A, are `Cache-Control: no-store`, and are never public. Ownership/feature/consent
checks happen before any SSE header. Cross-user/unknown → `404 not_found`; capture disabled
→ `503 transcript_unavailable`; recorded call/transcript consent absent or no longer
current → `403 transcript_not_consented`. No route accepts a client user ID, speaker,
language, translation text, translation state or sequence. Transcript text never enters
URLs, logs, analytics, localStorage or event names; no transcript text is added to the
Stage 4A request/status projections.

| Method / path | Auth | Contract |
|---|---|---|
| `GET /api/v1/call-requests/{id}/transcript` | account + verified phone | `200` owner snapshot `{request_id, call_language, locale, generated_at, calls:[{call_id, candidate_id, status, started_at, finished_at, transcript_incomplete}], segments:[{id, call_id, seq, speaker, original_text, original_language, translated_text?, translated_language?, translation_state, occurred_at}], next_seq}`. Segments are ordered by per-request `seq`; retained-expired rows are omitted. |
| `GET /api/v1/call-requests/{id}/transcript/stream` | account + verified phone | Snapshot-first SSE: `retry: 3000`, then `event: snapshot` with the complete current transcript, then `event: segment` for new originals and `event: translation` for state/text updates; `: ping` every 15s. `event: end` is sent when the request is terminal (the stream may close after it). Segment/translation frames carry the advisory sequence `id`; `Last-Event-ID` is accepted but never replayed — every reconnect re-snapshots. A dropped subscriber receives `event: error {"code":"overrun"}` before close. |

Capture accepts only playback-mark-confirmed assistant segments and exactly one accepted
final practice STT result per utterance. Partials, empty/discarded speech, audio, prompts,
tool payloads, model reasoning and provider text are never stored. Originals persist before
translation; same-primary-language segments are `not_needed`, a configured/approved
translator queues `pending` work, and a missing translator records `unavailable`. The async
worker leases pending segments, retries within the bounded attempt count and marks terminal
failures `failed`; original text is immutable. A bounded capture-queue overflow records only
the text-free `transcript_incomplete` flag on that call. Retention expiry is read-filtered
here; deletion/export is Stage 5. The shipping composition leaves capture off, has no
reviewed retention value and no call-consent scope; the test-only translator fake is never
selectable by production config. Translator `openai`/`deepseek` reuses existing dialogue
provider configuration and requires the explicit health-data approval flag; no live
translation provider or real clinic call is exercised by the normal suite.


## MVP Stage 5A — notifications and audited support

All Stage 5A routes require the existing fail-closed account session and are
`Cache-Control: no-store`; support routes additionally set
`X-Content-Type-Options: nosniff`. Owner cross-user/unknown ids are `404`. Support routes
staff reads require an active DB allowlist entry plus a just-in-time grant; when support
is disabled or the caller is not staff they answer `404`. No client-supplied user, role,
outcome, grant or subject text is trusted, and no support route moves money, searches
free text, exports in bulk or accepts attachments. Stage 7E PR2 adds authenticated owner
support intake/receipts (`/api/v1/support/requests`) and the staff queue
(`/api/v1/support/queue`); queue metadata needs an active operator role, while message
content needs an active `support_request`/`message` grant for a different actor and is
audited. Production notifications/email/support stay fail-closed without their explicit
approval/legal gates; Stage 7E PR1 adds the token-based `/unsubscribe` page and signed
`/webhooks/email/resend` route (both public, no session).

| Method / path | Auth | Contract |
|---|---|---|
| `GET /api/v1/notifications?limit=&cursor=` | owner account session | Newest-first safe in-app rows: id, kind, safe outcome category, subject type/id, credit expiry if applicable, created/read times. No card/transcript/practice/doctor/reason text. `limit` 1..100; cursor is the last row id. |
| `POST /api/v1/notifications/{id}/read` | owner account session | Idempotent owner-scoped mark-read; cross-user/unknown → `404`; returns the safe row. |
| `GET /api/v1/account/notification-preferences` | owner account session | Effective preferences (saved row or reviewed policy defaults), locale, `email_available`, reviewed locales. Never provider/secret configuration. |
| `PUT /api/v1/account/notification-preferences` | owner account session; strict JSON | Body has exactly the four booleans plus a requested locale. Unknown fields are `400`; an unreviewed locale falls back to the reviewed default. Turning email off cancels queued email for that category. Responses remain no-store. |
| `GET /api/v1/support/requests` | owner account session | The caller's own support requests newest-first (bounded to 100): id, durable receipt reference, fixed safe category, status, source, optional message, created/updated/closed times. When a versioned notice artifact is configured, the response also carries `notice: {version, status, text}`; there is no built-in customer notice and a provisional/unapproved artifact is refused in production. Cross-user requests are never returned; `404` when support is disabled. |
| `POST /api/v1/support/requests` | owner account session + strict JSON (max 8 KiB) | Body `{category, message?, idempotency_key}`; category is `account`, `call`, `credits`, `technical`, `privacy` or `other`; message is optional, bounded to 2000 characters and rejects control characters; no user/category aliases or unknown fields. `201` new receipt, `200` same receipt for a duplicate key. `404` when support is disabled; `400` invalid input; `429`/`Retry-After` via the `support_intake` rate class. No attachments, email send or staff visibility of the message. |
| `GET /api/v1/support/me` | staff session | Current role and the caller's own active grant summaries only; `404` when support is disabled or not staff. |
| `GET /api/v1/support/grants` | staff session | Caller's own grants (subject type/id, scope, times); no other operator's grants or internal staff IDs. |
| `GET /api/v1/support/call-requests/{id}` | staff + active `metadata` or `transcript` grant for that request | Minimal diagnostic projection: status, safe outcome/abort source, timestamps, attempt statuses, credit reserved/consumed counts, transcript segment count/translation states. No card/patient/reason/preferences/practice/doctor text. |
| `GET /api/v1/support/call-requests/{id}/transcript` | staff + active `transcript` grant for that request | Explicit owner-equivalent segment text/translation state for the granted request; audited. No transcript text enters URLs/logs. |
| `GET /api/v1/support/purchases/{id}` | staff + active `credits` grant for that purchase | Purchase amounts/tax/refund/dispute/receipt-reference metadata plus lot/ledger/reservation summary; no card data, Stripe secret or raw provider payload. |
| `GET /api/v1/support/credit-lots/{id}` | staff + active `credits` grant for that lot | Lot grant metadata/expiry/availability and audited ledger summary for a purchase or operator/pilot grant. |
| `GET /api/v1/support/queue?limit=&cursor=` | active operator | Staff support-request metadata newest-first: id, receipt, category, status, source, `has_message` and timestamps. Never message content or operator evidence. The read is audited and fails closed if the audit append fails. `limit` 1..100; no free-text search or bulk export. |
| `GET /api/v1/support/queue/{id}` | active operator | One support-request metadata projection (same content-free fields), audited. Cross-user/unknown/missing ids answer `404`. |
| `GET /api/v1/support/queue/{id}/message` | active operator + active `support_request`/`message` grant for that request | Explicit customer message read; allowed and denied reads are audited. Expired/revoked/missing grants and unknown ids answer `404`; the message never enters URLs, logs or audit metadata. |
| `POST /api/v1/support/queue/{id}/status` | active operator + strict JSON | Body `{status, reason_code}` with fixed transitions: `received -> under_review|resolved|closed`, `under_review -> resolved|closed`, `resolved -> closed`; safe codes `triage`, `handled`, `duplicate`, `withdrawn`, `no_response`, `spam`. Unknown/unsafe values are `400`, invalid transitions `409`, non-staff/unknown `404`; the action is audited. No free-text note or customer reply path. |
| `GET /api/v1/support/audit?limit=&cursor=` | active `privacy_admin` | Append-only content-free audit list; reading it is itself audited. No free-text search. |

If the audit append fails, support reads fail closed (`503`/no content) and the new staff
intake/status writes roll back so no request, event or status commits without its
operator audit row. Operator-only
staff/grant/request-mailbox writes are `cmd/insteadly-support` (including email/post
intake); notification status/cancel is `cmd/insteadly-notify`. Neither command is mounted
over HTTP. No live email provider, mailbox send, staff credential, real support data or
production deployment is claimed.

## MVP Stage 5B — owner export, deletion extension and operations

| Method / path | Auth | Contract |
|---|---|---|
| `POST /api/v1/account/exports` | owner account session + strict JSON + fresh (<=10 minute) same-UID ID token + `confirm:true` | Returns the versioned (`format_version` `"3"`) JSON attachment synchronously with `Cache-Control: no-store`, `Content-Disposition: attachment; filename=insteadly-export-<timestamp>.json` and `X-Content-Type-Options: nosniff`. Owner-scoped from the session only; query/body cannot select a user. Missing confirm `400`; invalid/old token `401`/`403`; pending/deleted account `401`/`403`; oversized bounded export `413`; store failure `503`. The document includes an `export_scope` object mirroring the approved policy choices (`include_support_audit_summaries`, `include_support_requests`, `include_third_party_speech`). In production the path requires the approved retention policy/approval gate and final legal versions. No content is stored server-side; only a content-free audit row (format/byte size/counts/state) is written. |

`POST /api/v1/account/deletion-requests` keeps its Stage 2 contract (fresh token +
`confirm:true`, provider deletion first, tombstone, session revocation, `202
{"deletion":{"status":"requested"}}`). The 5B data job advances only after provider
deletion, never re-calls the provider, cancels/waits for active calls and preserves
financial rows with request references detached. `GET` is not used for export/download.

In-process rate limits (default off; `INSTEADLY_RATE_LIMITS_ENABLED`/`_JSON`) apply to
route classes `auth`, `account`, `intake`, `checkout`, `export`, `support`,
`support_intake`, `transcript` and `general`. Authenticated requests are user-keyed;
anonymous requests use the client IP. Client-IP headers are honored only when the
immediate peer is in the explicit `INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES` IP/CIDR list,
using the rightmost untrusted hop so a spoofed header prefix is ignored. The bucket map
is bounded. A limited request returns `429` with a safe `rate_limited` code and
`Retry-After`; limits are not an authorization boundary and existing durable call/credit
caps remain. Production rate limits require the owner-supplied trusted-proxy list and an
explicit value for every class; no final production values are committed. The loopback
metrics listener (`/metrics`, default off) is a separate listener, not part of this API,
and also serves the loopback `/readyz` readiness check (store ping, exact migration set
and owner-supplied backup marker age; an unconfigured/missing/stale backup monitor is
`503`). Operator paths remain CLI-only: `cmd/insteadly-retention`
(plan/run/hold/deletion status), `cmd/insteadly-support` request list/intake/status/restrict/release/audit list and
`cmd/insteadly-credits report`. Support-request event history is retained support audit
and is included in the account-deletion `support_audit` proof; the owner export's
`include_support_audit_summaries` scope covers those content-free event rows. No operator write path, live provider, production
monitoring/backup or 5C/SEO route is added.
