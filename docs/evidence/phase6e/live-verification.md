# Stage 6E2 live verification (loopback only)

Date: 2026-12-19 (Europe/Vienna). No host deployment was performed. No real provider,
telephony, STT/TTS, dialogue, translator, Stripe or email call was made. All values below
are local/fake test values; no secrets, session cookies or real patient data are recorded.

## Production refusal

Command (fake/non-secret values only):

```sh
INSTEADLY_ENVIRONMENT=production \
INSTEADLY_AUTH_MODE=firebase INSTEADLY_AUTH_METHODS=password \
INSTEADLY_FIREBASE_PROJECT_ID=demo-insteadly \
INSTEADLY_FIREBASE_API_KEY=public-demo-key \
INSTEADLY_FIREBASE_AUTH_DOMAIN=demo-insteadly.firebaseapp.com \
INSTEADLY_FIREBASE_APP_ID=1:123456:web:demo \
INSTEADLY_PUBLIC_SITE_ORIGIN=https://example.test \
INSTEADLY_DEMO_MODE=mock INSTEADLY_CATALOGUE_MODE=payment_test \
INSTEADLY_HTTP_PUBLIC_URL=https://example.test ./bin/insteadly
```

Observed: exit 1,
`config: demo.mode=mock is refused in production`.
The app-level refusal is also covered by `TestStage6EDemoCompositionRefusesUnsafeConfigs`.

## Loopback real binary smoke (demo recipe; accounts off)

```sh
INSTEADLY_ENVIRONMENT=development INSTEADLY_DEMO_MODE=mock \
INSTEADLY_CATALOGUE_MODE=payment_test INSTEADLY_CALL_PACKS_MODE=test \
INSTEADLY_STRIPE_SECRET_KEY=sk_test_local_demo_only \
INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_local_demo_only \
INSTEADLY_HTTP_PUBLIC_URL=https://example.test \
INSTEADLY_HTTP_ADDR=127.0.0.1:18090 \
INSTEADLY_STORAGE_LOCAL_DIR=<disposable /tmp demo dir> \
INSTEADLY_AUTH_MODE=off \
INSTEADLY_TELEPHONY_PROVIDER=stub INSTEADLY_STT_PROVIDER=stub \
INSTEADLY_TTS_PROVIDER=stub INSTEADLY_DIALOGUE_PROVIDER=stub \
INSTEADLY_TRANSLATOR_PROVIDER=off INSTEADLY_INTAKE_ASSISTANT_PROVIDER=off \
INSTEADLY_PUBLIC_SITE_ORIGIN=http://127.0.0.1:18090 ./bin/insteadly
```

Observed:

- `/healthz` → 200 (`auth: off`, all speech/dialogue providers `stub`).
- `/api/v1/public/client-config` → `demo.mode=mock`, `auth.mode=off`.
- `POST /api/v1/demo/seed` without a session → 501 (account middleware; the route exists
  only in demo mode). With `INSTEADLY_AUTH_MODE=off` accounts are disabled, so seeding is
  not usable from this smoke; the authenticated seed is exercised by the browser fixture
  (`INSTEADLY_E2E_DEMO=1`, test-only identity provider on loopback).
- The demo composition forces `calls.enabled`, the mock runner, the real scheduler,
  transcript capture with a 24h demo retention, the demo translator and the in-app-only
  notification policy. The durable dialing switch is enabled only with that mock runner;
  no real telephony adapter is composed for calls.

Phone/fallback state: the loopback binary used auth off (no accounts, no test marker).
The browser demo fixture used 6C's test-only phone marker; the Go gate accepts it only
when `demo.mode=mock` and the 6C fallback flag is on, and the real call path never does.
No real verified phone is claimed. SMS/provider verification remains the known 6C
billing-blocked owner gate.

## Browser fixture

`INSTEADLY_E2E_DEMO=1` starts a separate loopback fixture (port 18085) that shares the
production-importable demo directory, assistant, mock runner and translator with the
test-only auth provider/local test database. It is not the default synthetic fixture.
Playwright specs: `web/e2e/mock-flows.spec.ts` (journey + idempotent seed/phone gate) and
`web/e2e/mock-flows-evidence.spec.ts` (screenshots under `docs/evidence/phase6e/`).
All requests are loopback-only; the specs assert no console/page errors and no external
request host.

## Screenshots

Desktop 1440×900 and mobile 390×844 captured for: triggered dashboard with seeded data,
search, call card/assistant, provisional consent, request live transcript, and
booked outcome/appointment. See the `*-desktop.png` / `*-mobile.png` files in this
directory.

## Commands and observed results

- Focused Go: `go test ./internal/core/config ./internal/core/auth ./internal/core/calls ./internal/core/transcript ./internal/adapters/calls/... ./internal/adapters/translator/... ./internal/app ./internal/httpapi -count=1` → all PASS.
- `make verify` → gofmt/vet/check-deps PASS, full race-enabled Go suite PASS, `build-go` PASS.
- `cd web && npm run typecheck && npm test` → typecheck PASS, 150 Vitest tests PASS.
- `cd web && npm run build` → PASS.
- `make build` (after verify) → embedded binary PASS.
- `cd web && npx playwright test e2e/mock-flows.spec.ts` → 2 PASS.
- `cd web && npx playwright test e2e/mock-flows-evidence.spec.ts` → 1 PASS (12 screenshots).
- `cd web && npm run test:e2e` → 115 Playwright tests PASS (including existing suites).
- `go test ./internal/app -run TestStage6EDemoSeedCreatesLabelledDataIdempotently` → PASS
  (one grant, one completed seeded request/transcript/appointment/in-app notification,
  one draft card, no purchases; repeat seed is idempotent).
